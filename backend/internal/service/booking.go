package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/middlelayer"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Audit actions for 1C booking lifecycle via topmd-middlelayer.
const (
	ActionLeadBook1C       = "lead.book_1c"
	ActionLeadCancel1C     = "lead.cancel_1c"
	ActionLeadReschedule1C = "lead.reschedule_1c"
)

// Domain errors specific to 1C booking lifecycle guards.
var (
	// ErrAlreadyBooked is returned when attempting to book a lead that already has an active 1C appointment.
	ErrAlreadyBooked = errors.New("lead already has an active 1C booking")

	// ErrNoActiveBooking is returned when attempting to cancel or reschedule a lead without an active 1C appointment.
	ErrNoActiveBooking = errors.New("lead has no active 1C booking")
)

// ReschedulePartialError wraps a booking error that occurred after the previous 1C appointment
// was already cancelled during a reschedule. The cancellation is persisted in CRM before returning.
type ReschedulePartialError struct {
	Err                  error
	CancelledExternalRef string
}

func (e *ReschedulePartialError) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("previous 1C booking %s cancelled, rebooking failed: %v", e.CancelledExternalRef, e.Err)
}

func (e *ReschedulePartialError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// BookingStore is the minimal sqlc persistence contract required by BookingService.
type BookingStore interface {
	GetLeadWithContactByID(ctx context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	UpdateLead(ctx context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error)
	CreateLeadEvent(ctx context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error)
	ListLeadEventsByLead(ctx context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error)
	CreateAuditLog(ctx context.Context, arg sqlc.CreateAuditLogParams) (sqlc.AuditLog, error)
}

// BookingTxRunner executes a callback inside a database transaction with a tx-bound BookingStore.
type BookingTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore BookingStore) error) error
}

// PgxBookingTxRunner implements BookingTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxBookingTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxBookingTxRunner builds a BookingTxRunner backed by a pgxpool.Pool.
func NewPgxBookingTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxBookingTxRunner {
	return &PgxBookingTxRunner{pool: pool, queries: queries}
}

// RunInTx starts a pgx.Tx, executes fn with tx-bound sqlc queries, and commits or rolls back.
func (r *PgxBookingTxRunner) RunInTx(ctx context.Context, fn func(txStore BookingStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("booking tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin booking tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit booking tx: %w", err)
	}
	return nil
}

// BookLeadInput specifies operator parameters for POST /api/leads/{id}/book.
type BookLeadInput struct {
	DoctorID    string
	BranchID    string
	Date        string
	Time        string
	PatientName string
	Phone       string
	ServiceName string
	Comment     string
	AmountKZT   *int32
}

// BookLeadResult is returned by POST /api/leads/{id}/book.
type BookLeadResult struct {
	Lead     LeadDetailDTO            `json:"lead"`
	Booking  middlelayer.BookResponse `json:"booking"`
	AuditLog AuditLogDTO              `json:"audit_log"`
}

// CancelBookingInput specifies operator parameters for POST /api/leads/{id}/booking/cancel.
type CancelBookingInput struct {
	Reason       string
	TargetStatus string
}

// CancelBookingResult is returned by POST /api/leads/{id}/booking/cancel.
type CancelBookingResult struct {
	Lead                 LeadDetailDTO              `json:"lead"`
	Cancellation         middlelayer.CancelResponse `json:"cancellation"`
	CancelledExternalRef string                     `json:"cancelled_external_ref"`
	AuditLog             AuditLogDTO                `json:"audit_log"`
}

// RescheduleBookingInput specifies operator parameters for POST /api/leads/{id}/booking/reschedule.
type RescheduleBookingInput struct {
	DoctorID    string
	BranchID    string
	Date        string
	Time        string
	PatientName string
	Phone       string
	ServiceName string
	Comment     string
	Reason      string
	AmountKZT   *int32
}

// RescheduleBookingResult is returned by POST /api/leads/{id}/booking/reschedule.
type RescheduleBookingResult struct {
	Lead                LeadDetailDTO              `json:"lead"`
	Cancellation        middlelayer.CancelResponse `json:"cancellation"`
	Booking             middlelayer.BookResponse   `json:"booking"`
	PreviousExternalRef string                     `json:"previous_external_ref"`
	AuditLog            AuditLogDTO                `json:"audit_log"`
}

// BookingService orchestrates clinic 1C catalog/slot queries and transactional lead booking
// exclusively through the topmd-middlelayer adapter of the caller's own clinic.
type BookingService struct {
	store     BookingStore
	txRunner  BookingTxRunner
	clients   middlelayer.ClientRegistry
	publisher EventPublisher
	logger    *slog.Logger
}

// NewBookingService creates a BookingService. clients resolves the topmd-middlelayer client
// strictly by the authenticated principal's organization_id.
func NewBookingService(
	store BookingStore,
	txRunner BookingTxRunner,
	clients middlelayer.ClientRegistry,
	logger *slog.Logger,
) *BookingService {
	if logger == nil {
		logger = slog.Default()
	}
	return &BookingService{
		store:    store,
		txRunner: txRunner,
		clients:  clients,
		logger:   logger,
	}
}

// SetPublisher attaches an optional realtime EventPublisher for lead.updated events after 1C booking.
func (s *BookingService) SetPublisher(pub EventPublisher) {
	if s != nil {
		s.publisher = pub
	}
}

// clientFor resolves the 1C client for the principal's clinic. RBAC is checked first so non-clinic
// roles always get ErrForbidden; clinics without an integration get ErrIntegrationNotConfigured
// (fail-closed: never routed to another clinic's middlelayer).
func (s *BookingService) clientFor(p Principal) (middlelayer.MiddlelayerClient, error) {
	if s.clients == nil {
		return nil, middlelayer.ErrUpstreamUnavailable
	}
	if !p.Role.IsClinic() {
		return nil, ErrForbidden
	}
	return s.clients.ClientForOrg(p.OrganizationID)
}

// GetCatalog returns 1C branches and doctors via topmd-middlelayer for clinic staff.
func (s *BookingService) GetCatalog(ctx context.Context, p Principal, filter middlelayer.CatalogFilter) (middlelayer.CatalogResponse, error) {
	client, err := s.clientFor(p)
	if err != nil {
		return middlelayer.CatalogResponse{}, err
	}
	return client.GetCatalog(ctx, filter)
}

// GetSlots returns available 1C time slots (Asia/Almaty) for doctorID on date.
func (s *BookingService) GetSlots(ctx context.Context, p Principal, doctorID, date string) (middlelayer.SlotsResponse, error) {
	client, err := s.clientFor(p)
	if err != nil {
		return middlelayer.SlotsResponse{}, err
	}
	if strings.TrimSpace(doctorID) == "" {
		return middlelayer.SlotsResponse{}, fmt.Errorf("%w: doctor query parameter is required", ErrBadRequest)
	}
	if strings.TrimSpace(date) != "" {
		if _, err := middlelayer.ValidateDate(date); err != nil {
			return middlelayer.SlotsResponse{}, err
		}
	}
	return client.GetSlots(ctx, doctorID, date)
}

// BookLead books a 1C appointment via topmd-middlelayer (with idempotencyKey and no auto-retry),
// then atomically updates the lead to status='done', sets external_ref, writes lead_events and audit_logs.
func (s *BookingService) BookLead(ctx context.Context, p Principal, leadID pgtype.UUID, input BookLeadInput) (BookLeadResult, error) {
	if s.store == nil || s.txRunner == nil {
		return BookLeadResult{}, ErrUnauthorized
	}
	client, err := s.clientFor(p)
	if err != nil {
		return BookLeadResult{}, err
	}

	doctorID := strings.TrimSpace(input.DoctorID)
	if doctorID == "" {
		return BookLeadResult{}, fmt.Errorf("%w: doctor_id is required", ErrBadRequest)
	}
	dateStr := strings.TrimSpace(input.Date)
	if _, err := middlelayer.ValidateDate(dateStr); err != nil {
		return BookLeadResult{}, err
	}
	timeStr := strings.TrimSpace(input.Time)
	if _, _, err := middlelayer.ValidateSlotTime(timeStr); err != nil {
		return BookLeadResult{}, err
	}
	if input.AmountKZT != nil && *input.AmountKZT < 0 {
		return BookLeadResult{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
	}

	// Strict tenant isolation: lookup lead exclusively inside caller's organization_id.
	current, err := s.store.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
		ID:             leadID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return BookLeadResult{}, ErrNotFound
		}
		return BookLeadResult{}, fmt.Errorf("get lead for booking: %w", err)
	}

	// Guard against duplicate 1C bookings: an active external_ref must be cancelled or rescheduled first.
	if hasExternalRef(current.ExternalRef) {
		return BookLeadResult{}, ErrAlreadyBooked
	}

	rawPhone := strings.TrimSpace(input.Phone)
	if rawPhone == "" && current.ContactPhone != nil {
		rawPhone = strings.TrimSpace(*current.ContactPhone)
	}
	patientPhone := middlelayer.NormalizePhoneDigits(rawPhone)
	if patientPhone == "" {
		return BookLeadResult{}, fmt.Errorf("%w: patient phone is required for 1C booking", ErrBadRequest)
	}

	patientName := strings.TrimSpace(input.PatientName)
	if patientName == "" {
		patientName = strings.TrimSpace(current.ContactDisplayName)
	}

	rawComment := strings.TrimSpace(input.Comment)
	if rawComment == "" {
		rawComment = strings.TrimSpace(input.ServiceName)
	}
	if rawComment == "" {
		rawComment = strings.TrimSpace(current.Need)
	}
	comment := middlelayer.EnsureBookingCommentMarkers(rawComment)

	leadIDStr := FormatUUID(leadID)
	idempotencyKey := middlelayer.BuildIdempotencyKey(p.OrganizationID, leadIDStr, doctorID, dateStr, timeStr)

	// External call runs before DB tx so Postgres locks are not held across HTTP I/O.
	// MiddlelayerClient.Book strictly forbids automatic retries on uncertain timeouts.
	bookResp, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: idempotencyKey,
		DoctorID:       doctorID,
		BranchID:       strings.TrimSpace(input.BranchID),
		Date:           dateStr,
		Time:           timeStr,
		PatientName:    patientName,
		PatientPhone:   patientPhone,
		ServiceName:    strings.TrimSpace(input.ServiceName),
		Comment:        comment,
		LeadID:         leadIDStr,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		return BookLeadResult{}, err
	}

	externalRef := strings.TrimSpace(bookResp.ExternalRef)
	if externalRef == "" {
		externalRef = strings.TrimSpace(bookResp.AppointmentID)
	}
	if externalRef == "" {
		externalRef = idempotencyKey
	}
	bookResp.ExternalRef = externalRef
	if bookResp.IdempotencyKey == "" {
		bookResp.IdempotencyKey = idempotencyKey
	}

	var result BookLeadResult
	err = s.txRunner.RunInTx(ctx, func(tx BookingStore) error {
		latest, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("reload lead for booking tx: %w", err)
		}
		if hasExternalRef(latest.ExternalRef) {
			return ErrAlreadyBooked
		}

		nextAmount := latest.AmountKzt
		if input.AmountKZT != nil {
			nextAmount = *input.AmountKZT
		}

		nextAssigneeID := latest.AssigneeID
		nextAssigneeLabel := latest.AssigneeLabel
		if !nextAssigneeID.Valid {
			if operator, uErr := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
				ID:             p.UserID,
				OrganizationID: p.OrganizationID,
			}); uErr == nil {
				nextAssigneeID = operator.ID
				nextAssigneeLabel = operator.FullName
			}
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         LeadStatusDone,
			Need:           latest.Need,
			AiSummary:      latest.AiSummary,
			AmountKzt:      nextAmount,
			AssigneeID:     nextAssigneeID,
			AssigneeLabel:  nextAssigneeLabel,
			ExternalRef:    &externalRef,
		})
		if err != nil {
			return fmt.Errorf("update booked lead: %w", err)
		}

		doctorDisplay := strings.TrimSpace(bookResp.DoctorName)
		if doctorDisplay == "" {
			doctorDisplay = doctorID
		}
		eventBody := fmt.Sprintf("Создана запись через topmd-middlelayer: %s, %s %s (ref: %s)",
			doctorDisplay, dateStr, timeStr, externalRef)
		if strings.TrimSpace(bookResp.BranchName) != "" {
			eventBody = fmt.Sprintf("Создана запись через topmd-middlelayer: %s (%s), %s %s (ref: %s)",
				doctorDisplay, strings.TrimSpace(bookResp.BranchName), dateStr, timeStr, externalRef)
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"action":          ActionLeadBook1C,
			"external_ref":    externalRef,
			"appointment_id":  bookResp.AppointmentID,
			"idempotency_key": idempotencyKey,
			"doctor_id":       doctorID,
			"doctor_name":     bookResp.DoctorName,
			"branch_id":       bookResp.BranchID,
			"branch_name":     bookResp.BranchName,
			"date":            dateStr,
			"time":            timeStr,
			"timezone":        middlelayer.TimezoneAlmaty,
			"from_status":     latest.Status,
			"to_status":       LeadStatusDone,
			"deduplicated":    bookResp.Deduplicated,
		})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Запись в 1С",
			Body:           eventBody,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create book lead event: %w", err)
		}

		auditRow, err := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionLeadBook1C,
			EntityType:     "lead",
			EntityID:       leadIDStr,
		})
		if err != nil {
			return fmt.Errorf("create booking audit log: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after booking: %w", err)
		}

		result = BookLeadResult{
			Lead: LeadDetailDTO{
				LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(latest), false),
				Timeline: toLeadEventDTOs(events),
			},
			Booking: bookResp,
			AuditLog: AuditLogDTO{
				ID:             FormatUUID(auditRow.ID),
				OrganizationID: auditRow.OrganizationID,
				UserID:         FormatUUID(auditRow.UserID),
				Action:         auditRow.Action,
				EntityType:     auditRow.EntityType,
				EntityID:       auditRow.EntityID,
				CreatedAt:      auditRow.CreatedAt.Time.UTC(),
			},
		}
		return nil
	})
	if err != nil {
		return BookLeadResult{}, err
	}

	// Log metadata only — never log patient phone, name, or upstream secrets.
	s.logger.Info("lead booked in 1c",
		"lead_id", leadIDStr,
		"code", result.Lead.Code,
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"external_ref", externalRef,
		"doctor_id", doctorID,
		"date", dateStr,
		"time", timeStr,
	)

	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, p.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(result.Lead.LeadDTO, false))
	}

	return result, nil
}

// CancelBooking cancels an active 1C appointment via topmd-middlelayer (with its own idempotencyKey),
// clears external_ref, updates status, and atomically records lead_events + audit_logs.
func (s *BookingService) CancelBooking(ctx context.Context, p Principal, leadID pgtype.UUID, input CancelBookingInput) (CancelBookingResult, error) {
	if s.store == nil || s.txRunner == nil {
		return CancelBookingResult{}, ErrUnauthorized
	}
	client, err := s.clientFor(p)
	if err != nil {
		return CancelBookingResult{}, err
	}

	targetStatus := strings.ToLower(strings.TrimSpace(input.TargetStatus))
	if targetStatus != "" {
		if !IsValidLeadStatus(targetStatus) || targetStatus == LeadStatusDone {
			return CancelBookingResult{}, fmt.Errorf("%w: invalid target_status for booking cancellation", ErrBadRequest)
		}
	}
	reason := strings.TrimSpace(input.Reason)

	current, err := s.store.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
		ID:             leadID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CancelBookingResult{}, ErrNotFound
		}
		return CancelBookingResult{}, fmt.Errorf("get lead for cancel booking: %w", err)
	}

	oldExternalRef := trimmedExternalRef(current.ExternalRef)
	if oldExternalRef == "" {
		return CancelBookingResult{}, ErrNoActiveBooking
	}

	var patientPhone string
	if current.ContactPhone != nil {
		patientPhone = middlelayer.NormalizePhoneDigits(*current.ContactPhone)
	}

	leadIDStr := FormatUUID(leadID)
	cancelKey := middlelayer.BuildCancelIdempotencyKey(p.OrganizationID, leadIDStr, oldExternalRef)

	// External call runs before DB tx so Postgres locks are not held across HTTP I/O.
	cancelResp, err := client.Cancel(ctx, middlelayer.CancelRequest{
		AppointmentID:  oldExternalRef,
		IdempotencyKey: cancelKey,
		PatientPhone:   patientPhone,
		Reason:         reason,
	})
	if err != nil {
		return CancelBookingResult{}, err
	}

	var result CancelBookingResult
	err = s.txRunner.RunInTx(ctx, func(tx BookingStore) error {
		latest, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("reload lead for cancel booking tx: %w", err)
		}
		if !hasExternalRef(latest.ExternalRef) {
			return ErrNoActiveBooking
		}

		nextStatus := targetStatus
		if nextStatus == "" {
			if latest.Status == LeadStatusDone {
				nextStatus = LeadStatusWork
			} else {
				nextStatus = latest.Status
			}
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         nextStatus,
			Need:           latest.Need,
			AiSummary:      latest.AiSummary,
			AmountKzt:      latest.AmountKzt,
			AssigneeID:     latest.AssigneeID,
			AssigneeLabel:  latest.AssigneeLabel,
			ExternalRef:    nil,
		})
		if err != nil {
			return fmt.Errorf("update lead after cancel booking: %w", err)
		}

		eventBody := fmt.Sprintf("Отменена запись в 1С (ref: %s)", oldExternalRef)
		if nextStatus != latest.Status {
			eventBody += fmt.Sprintf("; этап: %s → %s", LeadStatusLabel(latest.Status), LeadStatusLabel(nextStatus))
		}
		if reason != "" {
			eventBody += fmt.Sprintf("; причина: %s", reason)
		}

		meta := map[string]any{
			"action":                 ActionLeadCancel1C,
			"cancelled_external_ref": oldExternalRef,
			"idempotency_key":        cancelKey,
			"from_status":            latest.Status,
			"to_status":              nextStatus,
		}
		if reason != "" {
			meta["reason"] = reason
		}
		metaBytes, _ := json.Marshal(meta)

		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Отмена записи в 1С",
			Body:           eventBody,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create cancel booking lead event: %w", err)
		}

		auditRow, err := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionLeadCancel1C,
			EntityType:     "lead",
			EntityID:       leadIDStr,
		})
		if err != nil {
			return fmt.Errorf("create cancel booking audit log: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after cancel booking: %w", err)
		}

		result = CancelBookingResult{
			Lead: LeadDetailDTO{
				LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(latest), false),
				Timeline: toLeadEventDTOs(events),
			},
			Cancellation:         cancelResp,
			CancelledExternalRef: oldExternalRef,
			AuditLog: AuditLogDTO{
				ID:             FormatUUID(auditRow.ID),
				OrganizationID: auditRow.OrganizationID,
				UserID:         FormatUUID(auditRow.UserID),
				Action:         auditRow.Action,
				EntityType:     auditRow.EntityType,
				EntityID:       auditRow.EntityID,
				CreatedAt:      auditRow.CreatedAt.Time.UTC(),
			},
		}
		return nil
	})
	if err != nil {
		return CancelBookingResult{}, err
	}

	s.logger.Info("lead booking cancelled in 1c",
		"lead_id", leadIDStr,
		"code", result.Lead.Code,
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"cancelled_external_ref", oldExternalRef,
		"status", result.Lead.Status,
	)

	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, p.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(result.Lead.LeadDTO, false))
	}

	return result, nil
}

// RescheduleBooking cancels the current 1C appointment and creates a new 1C appointment via
// topmd-middlelayer (each step with its own idempotencyKey). If cancellation succeeds but the
// subsequent booking fails, the cancellation is persisted truthfully in CRM before returning
// a ReschedulePartialError wrapping the booking failure.
func (s *BookingService) RescheduleBooking(ctx context.Context, p Principal, leadID pgtype.UUID, input RescheduleBookingInput) (RescheduleBookingResult, error) {
	if s.store == nil || s.txRunner == nil {
		return RescheduleBookingResult{}, ErrUnauthorized
	}
	client, err := s.clientFor(p)
	if err != nil {
		return RescheduleBookingResult{}, err
	}

	doctorID := strings.TrimSpace(input.DoctorID)
	if doctorID == "" {
		return RescheduleBookingResult{}, fmt.Errorf("%w: doctor_id is required", ErrBadRequest)
	}
	dateStr := strings.TrimSpace(input.Date)
	if _, err := middlelayer.ValidateDate(dateStr); err != nil {
		return RescheduleBookingResult{}, err
	}
	timeStr := strings.TrimSpace(input.Time)
	if _, _, err := middlelayer.ValidateSlotTime(timeStr); err != nil {
		return RescheduleBookingResult{}, err
	}
	if input.AmountKZT != nil && *input.AmountKZT < 0 {
		return RescheduleBookingResult{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
	}
	reason := strings.TrimSpace(input.Reason)

	current, err := s.store.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
		ID:             leadID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RescheduleBookingResult{}, ErrNotFound
		}
		return RescheduleBookingResult{}, fmt.Errorf("get lead for reschedule: %w", err)
	}

	oldExternalRef := trimmedExternalRef(current.ExternalRef)
	if oldExternalRef == "" {
		return RescheduleBookingResult{}, ErrNoActiveBooking
	}

	rawPhone := strings.TrimSpace(input.Phone)
	if rawPhone == "" && current.ContactPhone != nil {
		rawPhone = strings.TrimSpace(*current.ContactPhone)
	}
	patientPhone := middlelayer.NormalizePhoneDigits(rawPhone)
	if patientPhone == "" {
		return RescheduleBookingResult{}, fmt.Errorf("%w: patient phone is required for 1C booking", ErrBadRequest)
	}

	patientName := strings.TrimSpace(input.PatientName)
	if patientName == "" {
		patientName = strings.TrimSpace(current.ContactDisplayName)
	}

	rawComment := strings.TrimSpace(input.Comment)
	if rawComment == "" {
		rawComment = strings.TrimSpace(input.ServiceName)
	}
	if rawComment == "" {
		rawComment = strings.TrimSpace(current.Need)
	}
	comment := middlelayer.EnsureBookingCommentMarkers(rawComment)

	leadIDStr := FormatUUID(leadID)
	cancelKey := middlelayer.BuildCancelIdempotencyKey(p.OrganizationID, leadIDStr, oldExternalRef)
	bookKey := middlelayer.BuildRescheduleBookIdempotencyKey(p.OrganizationID, leadIDStr, oldExternalRef, doctorID, dateStr, timeStr)

	// Step 1: Cancel previous 1C appointment with its own idempotencyKey.
	cancelResp, err := client.Cancel(ctx, middlelayer.CancelRequest{
		AppointmentID:  oldExternalRef,
		IdempotencyKey: cancelKey,
		PatientPhone:   patientPhone,
		Reason:         reason,
	})
	if err != nil {
		return RescheduleBookingResult{}, err
	}

	// Step 2: Book new 1C appointment with a distinct idempotencyKey (no auto-retry).
	bookResp, err := client.Book(ctx, middlelayer.BookRequest{
		IdempotencyKey: bookKey,
		DoctorID:       doctorID,
		BranchID:       strings.TrimSpace(input.BranchID),
		Date:           dateStr,
		Time:           timeStr,
		PatientName:    patientName,
		PatientPhone:   patientPhone,
		ServiceName:    strings.TrimSpace(input.ServiceName),
		Comment:        comment,
		LeadID:         leadIDStr,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		// Previous appointment is already cancelled in 1C; persist that state truthfully in CRM.
		s.persistPartialRescheduleCancel(ctx, p, leadID, leadIDStr, oldExternalRef, cancelKey, doctorID, dateStr, timeStr, reason, err)
		return RescheduleBookingResult{}, &ReschedulePartialError{
			Err:                  err,
			CancelledExternalRef: oldExternalRef,
		}
	}

	newExternalRef := strings.TrimSpace(bookResp.ExternalRef)
	if newExternalRef == "" {
		newExternalRef = strings.TrimSpace(bookResp.AppointmentID)
	}
	if newExternalRef == "" {
		newExternalRef = bookKey
	}
	bookResp.ExternalRef = newExternalRef
	if bookResp.IdempotencyKey == "" {
		bookResp.IdempotencyKey = bookKey
	}

	var result RescheduleBookingResult
	err = s.txRunner.RunInTx(ctx, func(tx BookingStore) error {
		latest, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("reload lead for reschedule tx: %w", err)
		}

		nextAmount := latest.AmountKzt
		if input.AmountKZT != nil {
			nextAmount = *input.AmountKZT
		}

		nextAssigneeID := latest.AssigneeID
		nextAssigneeLabel := latest.AssigneeLabel
		if !nextAssigneeID.Valid {
			if operator, uErr := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
				ID:             p.UserID,
				OrganizationID: p.OrganizationID,
			}); uErr == nil {
				nextAssigneeID = operator.ID
				nextAssigneeLabel = operator.FullName
			}
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         LeadStatusDone,
			Need:           latest.Need,
			AiSummary:      latest.AiSummary,
			AmountKzt:      nextAmount,
			AssigneeID:     nextAssigneeID,
			AssigneeLabel:  nextAssigneeLabel,
			ExternalRef:    &newExternalRef,
		})
		if err != nil {
			return fmt.Errorf("update rescheduled lead: %w", err)
		}

		doctorDisplay := strings.TrimSpace(bookResp.DoctorName)
		if doctorDisplay == "" {
			doctorDisplay = doctorID
		}
		var eventBody string
		if strings.TrimSpace(bookResp.BranchName) != "" {
			eventBody = fmt.Sprintf("Перенесена запись в 1С: отменена %s, создана %s (%s), %s %s (ref: %s)",
				oldExternalRef, doctorDisplay, strings.TrimSpace(bookResp.BranchName), dateStr, timeStr, newExternalRef)
		} else {
			eventBody = fmt.Sprintf("Перенесена запись в 1С: отменена %s, создана %s, %s %s (ref: %s)",
				oldExternalRef, doctorDisplay, dateStr, timeStr, newExternalRef)
		}
		if reason != "" {
			eventBody += fmt.Sprintf("; причина: %s", reason)
		}

		meta := map[string]any{
			"action":                 ActionLeadReschedule1C,
			"previous_external_ref":  oldExternalRef,
			"external_ref":           newExternalRef,
			"appointment_id":         bookResp.AppointmentID,
			"cancel_idempotency_key": cancelKey,
			"book_idempotency_key":   bookKey,
			"doctor_id":              doctorID,
			"doctor_name":            bookResp.DoctorName,
			"branch_id":              bookResp.BranchID,
			"branch_name":            bookResp.BranchName,
			"date":                   dateStr,
			"time":                   timeStr,
			"timezone":               middlelayer.TimezoneAlmaty,
			"from_status":            latest.Status,
			"to_status":              LeadStatusDone,
			"deduplicated":           bookResp.Deduplicated,
		}
		if reason != "" {
			meta["reason"] = reason
		}
		metaBytes, _ := json.Marshal(meta)

		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Перенос записи в 1С",
			Body:           eventBody,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create reschedule lead event: %w", err)
		}

		auditRow, err := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionLeadReschedule1C,
			EntityType:     "lead",
			EntityID:       leadIDStr,
		})
		if err != nil {
			return fmt.Errorf("create reschedule audit log: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after reschedule: %w", err)
		}

		result = RescheduleBookingResult{
			Lead: LeadDetailDTO{
				LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(latest), false),
				Timeline: toLeadEventDTOs(events),
			},
			Cancellation:        cancelResp,
			Booking:             bookResp,
			PreviousExternalRef: oldExternalRef,
			AuditLog: AuditLogDTO{
				ID:             FormatUUID(auditRow.ID),
				OrganizationID: auditRow.OrganizationID,
				UserID:         FormatUUID(auditRow.UserID),
				Action:         auditRow.Action,
				EntityType:     auditRow.EntityType,
				EntityID:       auditRow.EntityID,
				CreatedAt:      auditRow.CreatedAt.Time.UTC(),
			},
		}
		return nil
	})
	if err != nil {
		return RescheduleBookingResult{}, err
	}

	s.logger.Info("lead booking rescheduled in 1c",
		"lead_id", leadIDStr,
		"code", result.Lead.Code,
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"previous_external_ref", oldExternalRef,
		"external_ref", newExternalRef,
		"doctor_id", doctorID,
		"date", dateStr,
		"time", timeStr,
	)

	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, p.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(result.Lead.LeadDTO, false))
	}

	return result, nil
}

func (s *BookingService) persistPartialRescheduleCancel(
	ctx context.Context,
	p Principal,
	leadID pgtype.UUID,
	leadIDStr string,
	oldExternalRef string,
	cancelKey string,
	doctorID string,
	dateStr string,
	timeStr string,
	reason string,
	bookErr error,
) {
	var updatedDTO *LeadDTO
	txErr := s.txRunner.RunInTx(ctx, func(tx BookingStore) error {
		latest, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return err
		}

		nextStatus := latest.Status
		if nextStatus == LeadStatusDone {
			nextStatus = LeadStatusWork
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         nextStatus,
			Need:           latest.Need,
			AiSummary:      latest.AiSummary,
			AmountKzt:      latest.AmountKzt,
			AssigneeID:     latest.AssigneeID,
			AssigneeLabel:  latest.AssigneeLabel,
			ExternalRef:    nil,
		})
		if err != nil {
			return err
		}

		eventBody := fmt.Sprintf("Предыдущая запись в 1С отменена (%s), но новая запись (%s, %s %s) не создана",
			oldExternalRef, doctorID, dateStr, timeStr)
		if errors.Is(bookErr, middlelayer.ErrBookTimeoutUncertain) {
			eventBody += " — таймаут 1С, проверьте расписание вручную перед повтором"
		}
		if reason != "" {
			eventBody += fmt.Sprintf("; причина переноса: %s", reason)
		}

		meta := map[string]any{
			"action":                 ActionLeadCancel1C,
			"cancelled_external_ref": oldExternalRef,
			"cancel_idempotency_key": cancelKey,
			"reschedule_partial":     true,
			"attempted_doctor_id":    doctorID,
			"attempted_date":         dateStr,
			"attempted_time":         timeStr,
			"from_status":            latest.Status,
			"to_status":              nextStatus,
		}
		if reason != "" {
			meta["reason"] = reason
		}
		metaBytes, _ := json.Marshal(meta)

		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Отмена записи в 1С",
			Body:           eventBody,
			Metadata:       metaBytes,
		}); err != nil {
			return err
		}

		if _, err := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionLeadCancel1C,
			EntityType:     "lead",
			EntityID:       leadIDStr,
		}); err != nil {
			return err
		}

		dto := leadAndContactToDTO(updated, contactFromDetailRow(latest), false)
		updatedDTO = &dto
		return nil
	})
	if txErr != nil {
		s.logger.Warn("failed to persist partial reschedule cancellation",
			"lead_id", leadIDStr,
			"organization_id", p.OrganizationID,
			"cancelled_external_ref", oldExternalRef,
		)
		return
	}

	s.logger.Warn("reschedule partially completed: old 1c booking cancelled, new booking failed",
		"lead_id", leadIDStr,
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"cancelled_external_ref", oldExternalRef,
		"doctor_id", doctorID,
		"date", dateStr,
		"time", timeStr,
	)

	if s.publisher != nil && updatedDTO != nil {
		_ = s.publisher.PublishEvent(ctx, p.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(*updatedDTO, false))
	}
}

func trimmedExternalRef(ref *string) string {
	if ref == nil {
		return ""
	}
	return strings.TrimSpace(*ref)
}

func hasExternalRef(ref *string) bool {
	return trimmedExternalRef(ref) != ""
}
