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

// Audit action for 1C booking via topmd-middlelayer.
const ActionLeadBook1C = "lead.book_1c"

// BookingStore is the minimal sqlc persistence contract required by BookingService.
type BookingStore interface {
	GetLeadWithContactByID(ctx context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	UpdateLead(ctx context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error)
	CreateLeadEvent(ctx context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error)
	ListLeadEventsByLead(ctx context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.LeadEvent, error)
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
