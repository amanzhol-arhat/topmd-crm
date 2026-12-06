package service

// CRM-19: operator tools on leads — callback with an automatic task, comments,
// refusal reasons and creating a lead from a dialog that has none.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Refusal reasons for the «Отказ» stage: keep junk (spam, duplicates) apart from real refusals.
const (
	RefusalReasonSpam        = "spam"
	RefusalReasonDuplicate   = "duplicate"
	RefusalReasonChangedMind = "changed_mind"
	RefusalReasonOther       = "other"
)

// Timeline actions (lead_events.metadata.action) added in CRM-19.
const (
	ActionLeadCallback   = "lead.callback"
	ActionLeadComment    = "lead.comment"
	ActionLeadFromDialog = "lead.from_dialog"
)

const (
	maxLeadCommentLength = 2000
	// callbackPastTolerance lets a callback set "for now" survive clock skew and form latency.
	callbackPastTolerance = 5 * time.Minute
	callbackMaxAhead      = 180 * 24 * time.Hour
)

var (
	// ErrDialogHasLead is returned when a lead is requested for a dialog that already has one.
	ErrDialogHasLead = errors.New("dialog already has a lead")
)

// IsValidRefusalReason reports whether reason is one of the supported refusal reasons.
func IsValidRefusalReason(reason string) bool {
	switch reason {
	case RefusalReasonSpam, RefusalReasonDuplicate, RefusalReasonChangedMind, RefusalReasonOther:
		return true
	default:
		return false
	}
}

// RefusalReasonLabel returns the Russian label of a refusal reason.
func RefusalReasonLabel(reason string) string {
	switch reason {
	case RefusalReasonSpam:
		return "Спам"
	case RefusalReasonDuplicate:
		return "Дубль"
	case RefusalReasonChangedMind:
		return "Передумал"
	case RefusalReasonOther:
		return "Другое"
	default:
		return reason
	}
}

func assigneeLabelOrNone(label string) string {
	if strings.TrimSpace(label) == "" {
		return "не назначен"
	}
	return label
}

func timestamptzPtr(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time.UTC()
	return &t
}

// callbackTaskTitle is deterministic so that a rescheduled callback moves the open task
// instead of creating a duplicate. It carries only the lead code (no patient PII).
func callbackTaskTitle(leadCode string) string {
	return "Перезвонить по заявке " + leadCode
}

// SetLeadCallbackInput is the body of POST /api/leads/{id}/callback.
type SetLeadCallbackInput struct {
	CallbackAt time.Time
	Note       string
}

// SetLeadCallback moves the lead to «Перезвонить», stores the callback time and creates
// (or reschedules) a clinic task for the responsible operator — all in one transaction.
func (s *LeadService) SetLeadCallback(ctx context.Context, p Principal, leadID pgtype.UUID, input SetLeadCallbackInput) (LeadDetailDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return LeadDetailDTO{}, ErrForbidden
	}
	if input.CallbackAt.IsZero() {
		return LeadDetailDTO{}, fmt.Errorf("%w: callback_at is required", ErrBadRequest)
	}
	now := time.Now()
	if input.CallbackAt.Before(now.Add(-callbackPastTolerance)) {
		return LeadDetailDTO{}, fmt.Errorf("%w: callback_at must be in the future", ErrBadRequest)
	}
	if input.CallbackAt.After(now.Add(callbackMaxAhead)) {
		return LeadDetailDTO{}, fmt.Errorf("%w: callback_at is too far in the future", ErrBadRequest)
	}
	note := strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(note) > maxLeadCommentLength {
		return LeadDetailDTO{}, fmt.Errorf("%w: note is too long", ErrBadRequest)
	}
	callbackAt := pgtype.Timestamptz{Time: input.CallbackAt.UTC(), Valid: true}

	var (
		detail      LeadDetailDTO
		taskCreated bool
	)
	err := s.txRunner.RunInTx(ctx, func(tx LeadStore) error {
		current, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("get lead for callback: %w", err)
		}
		// A lead with an active 1C booking leaves «Записан» only through the cancel-booking flow.
		if current.Status == LeadStatusDone && current.ExternalRef != nil && strings.TrimSpace(*current.ExternalRef) != "" {
			return fmt.Errorf("%w: cancel the 1C booking before scheduling a callback", ErrBadRequest)
		}

		// The responsible operator gets the task; an unassigned lead goes to whoever schedules the call.
		assigneeID := current.AssigneeID
		assigneeLabel := current.AssigneeLabel
		if !assigneeID.Valid {
			user, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{ID: p.UserID, OrganizationID: p.OrganizationID})
			if err != nil {
				return fmt.Errorf("lookup current user for callback: %w", err)
			}
			assigneeID = user.ID
			assigneeLabel = user.FullName
		}

		if _, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         LeadStatusCB,
			Need:           current.Need,
			AiSummary:      current.AiSummary,
			AmountKzt:      current.AmountKzt,
			AssigneeID:     assigneeID,
			AssigneeLabel:  assigneeLabel,
			ExternalRef:    current.ExternalRef,
		}); err != nil {
			return fmt.Errorf("move lead to callback: %w", err)
		}
		updated, err := tx.UpdateLeadCallbackAt(ctx, sqlc.UpdateLeadCallbackAtParams{
			CallbackAt:     callbackAt,
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("set callback_at: %w", err)
		}

		title := callbackTaskTitle(updated.Code)
		moved, err := tx.RescheduleOpenLeadTask(ctx, sqlc.RescheduleOpenLeadTaskParams{
			DueAt:          callbackAt,
			AssigneeID:     assigneeID,
			AssigneeLabel:  assigneeLabel,
			OrganizationID: p.OrganizationID,
			LeadID:         updated.ID,
			Title:          title,
		})
		if err != nil {
			return fmt.Errorf("reschedule callback task: %w", err)
		}
		if moved == 0 {
			if _, err := tx.CreateTask(ctx, sqlc.CreateTaskParams{
				OrganizationID: p.OrganizationID,
				LeadID:         updated.ID,
				Scope:          "clinic",
				Title:          title,
				AssigneeID:     assigneeID,
				AssigneeLabel:  assigneeLabel,
				DueAt:          callbackAt,
			}); err != nil {
				return fmt.Errorf("create callback task: %w", err)
			}
			taskCreated = true
		}

		body := fmt.Sprintf("Перезвонить %s (Алматы); задача для %s", formatAlmaty(input.CallbackAt), assigneeLabelOrNone(assigneeLabel))
		if note != "" {
			body += ": " + note
		}
		meta := map[string]any{
			"action":      ActionLeadCallback,
			"callback_at": input.CallbackAt.UTC().Format(time.RFC3339),
			"from_status": current.Status,
			"to_status":   LeadStatusCB,
			"assignee_id": FormatUUID(assigneeID),
		}
		metaBytes, _ := json.Marshal(meta)
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Перезвон",
			Body:           body,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create callback lead event: %w", err)
		}

		detail, err = loadLeadDetailInTx(ctx, tx, p.OrganizationID, updated, current)
		return err
	})
	if err != nil {
		return LeadDetailDTO{}, err
	}

	s.logger.Info("lead callback scheduled",
		"lead_id", detail.ID,
		"organization_id", detail.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"task_created", taskCreated,
	)
	s.publishLeadUpdated(ctx, detail)
	return detail, nil
}

// AddLeadComment adds an operator comment to the lead timeline (author and time come from the event).
func (s *LeadService) AddLeadComment(ctx context.Context, p Principal, leadID pgtype.UUID, text string) (LeadDetailDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return LeadDetailDTO{}, ErrForbidden
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return LeadDetailDTO{}, fmt.Errorf("%w: comment is empty", ErrBadRequest)
	}
	if utf8.RuneCountInString(text) > maxLeadCommentLength {
		return LeadDetailDTO{}, fmt.Errorf("%w: comment is too long", ErrBadRequest)
	}

	var detail LeadDetailDTO
	err := s.txRunner.RunInTx(ctx, func(tx LeadStore) error {
		current, err := tx.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("get lead for comment: %w", err)
		}
		metaBytes, _ := json.Marshal(map[string]any{"action": ActionLeadComment})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             current.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Комментарий",
			Body:           text,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create comment event: %w", err)
		}
		updated, err := tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{ID: current.ID, OrganizationID: p.OrganizationID})
		if err != nil {
			return fmt.Errorf("touch lead after comment: %w", err)
		}
		detail, err = loadLeadDetailInTx(ctx, tx, p.OrganizationID, updated, current)
		return err
	})
	if err != nil {
		return LeadDetailDTO{}, err
	}

	// Comment text may contain patient data: log ids only.
	s.logger.Info("lead comment added",
		"lead_id", detail.ID,
		"organization_id", detail.OrganizationID,
		"user_id", FormatUUID(p.UserID),
	)
	s.publishLeadUpdated(ctx, detail)
	return detail, nil
}

// CreateLeadFromDialogInput is the body of POST /api/dialogs/{id}/lead.
type CreateLeadFromDialogInput struct {
	Need string
}

// CreateLeadFromDialog creates a lead for the dialog's patient and links it to the dialog.
// The usual 1-hour duplicate merge applies: if the patient already has a fresh active lead,
// that lead is linked instead (Deduplicated = true).
func (s *LeadService) CreateLeadFromDialog(ctx context.Context, p Principal, dialogID pgtype.UUID, input CreateLeadFromDialogInput) (CreateLeadResult, error) {
	if s.store == nil || s.txRunner == nil {
		return CreateLeadResult{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return CreateLeadResult{}, ErrForbidden
	}

	dialog, err := s.store.GetDialogByID(ctx, sqlc.GetDialogByIDParams{ID: dialogID, OrganizationID: p.OrganizationID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateLeadResult{}, ErrNotFound
		}
		return CreateLeadResult{}, fmt.Errorf("get dialog for lead: %w", err)
	}
	if dialog.LeadID.Valid {
		return CreateLeadResult{}, ErrDialogHasLead
	}

	need := strings.TrimSpace(input.Need)
	if need == "" {
		need = strings.TrimSpace(dialog.LastMessage)
	}
	if need == "" {
		need = "Обращение из диалога"
	}
	if utf8.RuneCountInString(need) > maxLeadCommentLength {
		need = string([]rune(need)[:maxLeadCommentLength])
	}

	res, err := s.CreateLead(ctx, p, CreateLeadInput{
		ContactID: FormatUUID(dialog.ContactID),
		Channel:   dialog.Channel,
		Need:      need,
	})
	if err != nil {
		return CreateLeadResult{}, err
	}
	leadID, err := ParseUUID(res.ID)
	if err != nil {
		return CreateLeadResult{}, err
	}

	err = s.txRunner.RunInTx(ctx, func(tx LeadStore) error {
		linked, err := tx.LinkDialogLead(ctx, sqlc.LinkDialogLeadParams{
			LeadID:         leadID,
			ID:             dialog.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("link dialog lead: %w", err)
		}
		if linked == 0 {
			// Another operator linked a lead in the meantime; the created lead stays in the funnel.
			return ErrDialogHasLead
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"action":    ActionLeadFromDialog,
			"dialog_id": FormatUUID(dialog.ID),
		})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Связь с диалогом",
			Body:           "Заявка привязана к диалогу",
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create dialog link event: %w", err)
		}
		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{LeadID: leadID, OrganizationID: p.OrganizationID})
		if err != nil {
			return fmt.Errorf("list lead events after dialog link: %w", err)
		}
		res.Timeline = toLeadEventDTOs(events)
		return nil
	})
	if err != nil {
		return CreateLeadResult{}, err
	}

	s.logger.Info("lead created from dialog",
		"lead_id", res.ID,
		"dialog_id", FormatUUID(dialog.ID),
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"deduplicated", res.Deduplicated,
	)
	return res, nil
}

func loadLeadDetailInTx(ctx context.Context, tx LeadStore, orgID string, updated sqlc.Lead, current sqlc.GetLeadWithContactByIDRow) (LeadDetailDTO, error) {
	events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
		LeadID:         updated.ID,
		OrganizationID: orgID,
	})
	if err != nil {
		return LeadDetailDTO{}, fmt.Errorf("list lead events: %w", err)
	}
	return LeadDetailDTO{
		LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(current), false),
		Timeline: toLeadEventDTOs(events),
	}, nil
}

func (s *LeadService) publishLeadUpdated(ctx context.Context, detail LeadDetailDTO) {
	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, detail.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(detail.LeadDTO, false))
	}
}

var almatyLocation = func() *time.Location {
	// Kazakhstan moved to a single time zone UTC+5 in 2024; fall back to a fixed zone without tzdata.
	if loc, err := time.LoadLocation("Asia/Almaty"); err == nil {
		return loc
	}
	return time.FixedZone("ALMT", 5*60*60)
}()

func formatAlmaty(t time.Time) string {
	return t.In(almatyLocation).Format("02.01.2006 15:04")
}
