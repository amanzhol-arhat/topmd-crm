package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Webhook deduplication TTL in Valkey (SET NX EX 300).
const WebhookDedupTTL = 300 * time.Second

// Lead type and event kind constants for incoming webhooks.
const (
	LeadTypeNightCallback    = "Ночной перезвон"
	LeadTypeBooking          = "Запись"
	LeadTypeOperatorTransfer = "Перевод на оператора"
	LeadEventKindBinotel     = "Сверка с Binotel"
)

// Dialog state constants matching the database CHECK constraint.
const (
	DialogStateBot           = "bot"
	DialogStateNeedOperator  = "need_operator"
	DialogStateNightCallback = "night_callback"
	DialogStateClosedByBot   = "closed_by_bot"
	DialogStateClosed        = "closed"
)

// Message sender types matching the database CHECK constraint.
const (
	MessageSenderPatient  = "patient"
	MessageSenderBot      = "bot"
	MessageSenderOperator = "operator"
)

// DefaultClinicTimezone is the default clinic timezone in Kazakhstan.
const DefaultClinicTimezone = "Asia/Almaty"

// WebhookStore is the minimal tenant-scoped sqlc persistence contract required by WebhookService.
type WebhookStore interface {
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	GetContactByID(ctx context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error)
	GetContactByPhone(ctx context.Context, arg sqlc.GetContactByPhoneParams) (sqlc.Contact, error)
	GetContactByIGUsername(ctx context.Context, arg sqlc.GetContactByIGUsernameParams) (sqlc.Contact, error)
	UpsertContactByPhone(ctx context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error)
	UpsertContactByIGUsername(ctx context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error)
	CreateContact(ctx context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error)
	GetLeadByID(ctx context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error)
	GetLeadByCode(ctx context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error)
	FindRecentActiveLeadByContact(ctx context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error)
	FindLatestLeadByContact(ctx context.Context, arg sqlc.FindLatestLeadByContactParams) (sqlc.Lead, error)
	LockLeadOrgSequence(ctx context.Context, organizationID string) error
	NextLeadCodeNumber(ctx context.Context, organizationID string) (int32, error)
	CreateLead(ctx context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error)
	UpdateLead(ctx context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error)
	TouchLeadUpdatedAt(ctx context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error)
	ListLeadEventsByLead(ctx context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error)
	CreateLeadEvent(ctx context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error)
	GetDialogByExternalChatID(ctx context.Context, arg sqlc.GetDialogByExternalChatIDParams) (sqlc.Dialog, error)
	UpsertDialogByExternalChat(ctx context.Context, arg sqlc.UpsertDialogByExternalChatParams) (sqlc.Dialog, error)
	CreateMessage(ctx context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error)
	CreateTask(ctx context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error)
	ListTasksByLead(ctx context.Context, arg sqlc.ListTasksByLeadParams) ([]sqlc.Task, error)
}

// WebhookTxRunner executes webhook mutations atomically inside a single pgx.Tx.
type WebhookTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore WebhookStore) error) error
}

// PgxWebhookTxRunner implements WebhookTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxWebhookTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxWebhookTxRunner creates a PgxWebhookTxRunner.
func NewPgxWebhookTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxWebhookTxRunner {
	return &PgxWebhookTxRunner{pool: pool, queries: queries}
}

// RunInTx runs fn inside a database transaction with tx-bound sqlc queries.
func (r *PgxWebhookTxRunner) RunInTx(ctx context.Context, fn func(txStore WebhookStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("webhook tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin webhook tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit webhook tx: %w", err)
	}
	return nil
}

// OmnichannelWebhookInput models POST /api/webhooks/omnichannel (omnichannel_topmd).
type OmnichannelWebhookInput struct {
	EventID        string     `json:"event_id"`
	OrganizationID string     `json:"organization_id"`
	Channel        string     `json:"channel"` // wa | ig
	ExternalChatID string     `json:"external_chat_id"`
	DisplayName    string     `json:"display_name"`
	Phone          *string    `json:"phone,omitempty"`
	IGUsername     *string    `json:"ig_username,omitempty"`
	Language       string     `json:"language,omitempty"`
	LastFilial     *string    `json:"last_filial,omitempty"`
	SenderType     string     `json:"sender_type,omitempty"` // patient | bot | operator
	Message        string     `json:"message"`
	State          string     `json:"state,omitempty"` // bot | need_operator | night_callback | closed_by_bot | closed
	Escalate       bool       `json:"escalate,omitempty"`
	Need           string     `json:"need,omitempty"`
	AISummary      string     `json:"ai_summary,omitempty"`
	LeadType       string     `json:"lead_type,omitempty"`
	AmountKZT      int32      `json:"amount_kzt,omitempty"`
	IsNight        bool       `json:"is_night,omitempty"`
	OccurredAt     *time.Time `json:"occurred_at,omitempty"`
}

// VoiceWebhookInput models POST /api/webhooks/voice (HubTalk completed voice call).
type VoiceWebhookInput struct {
	EventID        string     `json:"event_id"`
	OrganizationID string     `json:"organization_id"`
	CallID         string     `json:"call_id"`
	DisplayName    string     `json:"display_name,omitempty"`
	Phone          string     `json:"phone"`
	Language       string     `json:"language,omitempty"`
	LastFilial     *string    `json:"last_filial,omitempty"`
	Transcript     string     `json:"transcript"`
	AISummary      string     `json:"ai_summary"`
	Need           string     `json:"need,omitempty"`
	DurationSec    int32      `json:"duration_sec"`
	AmountKZT      int32      `json:"amount_kzt,omitempty"`
	IsNight        bool       `json:"is_night,omitempty"`
	Escalate       bool       `json:"escalate,omitempty"`
	LeadType       string     `json:"lead_type,omitempty"`
	OccurredAt     *time.Time `json:"occurred_at,omitempty"`
}

// BinotelWebhookInput models POST /api/webhooks/binotel (operator outgoing call reconciliation).
type BinotelWebhookInput struct {
	EventID        string     `json:"event_id"`
	OrganizationID string     `json:"organization_id"`
	CallID         string     `json:"call_id"`
	LeadID         string     `json:"lead_id,omitempty"`
	LeadCode       string     `json:"lead_code,omitempty"`
	Phone          string     `json:"phone,omitempty"`
	OperatorName   string     `json:"operator_name,omitempty"`
	OperatorExt    string     `json:"operator_ext,omitempty"`
	Disposition    string     `json:"disposition,omitempty"` // ANSWERED | NO_ANSWER | BUSY | FAILED
	DurationSec    int32      `json:"duration_sec"`
	Note           string     `json:"note,omitempty"`
	OccurredAt     *time.Time `json:"occurred_at,omitempty"`
}

// SimulateWebhookInput models POST /api/dev/simulate-webhook (CRM_SOURCE=fixtures only).
type SimulateWebhookInput struct {
	Kind           string `json:"kind,omitempty"` // omnichannel | voice | binotel
	OrganizationID string `json:"organization_id,omitempty"`
	Channel        string `json:"channel,omitempty"` // wa | ig | voice
	DisplayName    string `json:"display_name,omitempty"`
	Phone          string `json:"phone,omitempty"`
	IGUsername     string `json:"ig_username,omitempty"`
	Message        string `json:"message,omitempty"`
	Need           string `json:"need,omitempty"`
	AISummary      string `json:"ai_summary,omitempty"`
	AmountKZT      int32  `json:"amount_kzt,omitempty"`
	Escalate       bool   `json:"escalate,omitempty"`
	IsNight        bool   `json:"is_night,omitempty"`
	LeadID         string `json:"lead_id,omitempty"`
	LeadCode       string `json:"lead_code,omitempty"`
	DurationSec    int32  `json:"duration_sec,omitempty"`
	EventID        string `json:"event_id,omitempty"`
}

// DialogDTO is a compact DTO returned by webhook responses.
type DialogDTO struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	ContactID      string    `json:"contact_id"`
	LeadID         string    `json:"lead_id,omitempty"`
	Channel        string    `json:"channel"`
	ExternalChatID string    `json:"external_chat_id"`
	State          string    `json:"state"`
	LastMessage    string    `json:"last_message"`
	LastMessageAt  time.Time `json:"last_message_at"`
}

// MessageDTO is a compact message DTO returned by webhook responses.
type MessageDTO struct {
	ID         string    `json:"id"`
	DialogID   string    `json:"dialog_id"`
	SenderType string    `json:"sender_type"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// WebhookResult is returned by all webhook endpoints and the dev simulator.
type WebhookResult struct {
	Status           string         `json:"status"` // processed | duplicate
	EventID          string         `json:"event_id"`
	Source           string         `json:"source"` // omnichannel | voice | binotel
	DuplicateEvent   bool           `json:"duplicate_event"`
	LeadDeduplicated bool           `json:"lead_deduplicated,omitempty"`
	IsNight          bool           `json:"is_night,omitempty"`
	Lead             *LeadDetailDTO `json:"lead,omitempty"`
	Dialog           *DialogDTO     `json:"dialog,omitempty"`
	Message          *MessageDTO    `json:"message,omitempty"`
	NightTask        *TaskDTO       `json:"night_task,omitempty"`
}

// WebhookService orchestrates incoming webhooks, deduplication, transactional persistence,
// night-lead rules, and Valkey Pub/Sub realtime notifications.
type WebhookService struct {
	store     WebhookStore
	txRunner  WebhookTxRunner
	dedup     adapters.EventDedupStore
	publisher EventPublisher
	logger    *slog.Logger
	now       func() time.Time
	source    string // fixtures | http
}

// NewWebhookService creates a WebhookService.
func NewWebhookService(
	store WebhookStore,
	txRunner WebhookTxRunner,
	dedup adapters.EventDedupStore,
	publisher EventPublisher,
	source string,
	logger *slog.Logger,
) *WebhookService {
	if logger == nil {
		logger = slog.Default()
	}
	if dedup == nil {
		dedup = adapters.NewMemoryDedupStore()
	}
	return &WebhookService{
		store:     store,
		txRunner:  txRunner,
		dedup:     dedup,
		publisher: publisher,
		logger:    logger,
		now:       func() time.Time { return time.Now().UTC() },
		source:    strings.TrimSpace(source),
	}
}

// IsValidDialogState checks whether state matches the DB CHECK constraint.
func IsValidDialogState(state string) bool {
	switch state {
	case DialogStateBot, DialogStateNeedOperator, DialogStateNightCallback, DialogStateClosedByBot, DialogStateClosed:
		return true
	default:
		return false
	}
}

// IsValidMessageSenderType checks whether senderType matches the DB CHECK constraint.
func IsValidMessageSenderType(senderType string) bool {
	switch senderType {
	case MessageSenderPatient, MessageSenderBot, MessageSenderOperator:
		return true
	default:
		return false
	}
}

// HandleOmnichannel processes an incoming WhatsApp/Instagram message or bot escalation webhook.
func (s *WebhookService) HandleOmnichannel(ctx context.Context, input OmnichannelWebhookInput) (WebhookResult, error) {
	if s.store == nil || s.txRunner == nil {
		return WebhookResult{}, ErrUnauthorized
	}

	eventID := strings.TrimSpace(input.EventID)
	orgID := strings.TrimSpace(input.OrganizationID)
	channel := strings.ToLower(strings.TrimSpace(input.Channel))
	externalChatID := strings.TrimSpace(input.ExternalChatID)
	msgBody := strings.TrimSpace(input.Message)

	if eventID == "" {
		return WebhookResult{}, fmt.Errorf("%w: event_id is required", ErrBadRequest)
	}
	if orgID == "" {
		return WebhookResult{}, fmt.Errorf("%w: organization_id is required", ErrBadRequest)
	}
	if channel != LeadChannelWA && channel != LeadChannelIG {
		return WebhookResult{}, fmt.Errorf("%w: omnichannel channel must be wa or ig", ErrBadRequest)
	}
	if externalChatID == "" {
		return WebhookResult{}, fmt.Errorf("%w: external_chat_id is required", ErrBadRequest)
	}
	if input.AmountKZT < 0 {
		return WebhookResult{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
	}

	senderType := strings.ToLower(strings.TrimSpace(input.SenderType))
	if senderType == "" {
		senderType = MessageSenderPatient
	}
	if !IsValidMessageSenderType(senderType) {
		return WebhookResult{}, fmt.Errorf("%w: invalid sender_type", ErrBadRequest)
	}

	explicitState := strings.ToLower(strings.TrimSpace(input.State))
	if explicitState != "" && !IsValidDialogState(explicitState) {
		return WebhookResult{}, fmt.Errorf("%w: invalid dialog state", ErrBadRequest)
	}

	var normPhone *string
	if input.Phone != nil {
		if n := NormalizePhone(*input.Phone); n != "" {
			normPhone = &n
		}
	}
	var normIG *string
	if input.IGUsername != nil {
		if n := NormalizeIGUsername(*input.IGUsername); n != "" {
			normIG = &n
		}
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if normPhone == nil && normIG == nil && displayName == "" {
		return WebhookResult{}, fmt.Errorf("%w: phone, ig_username, or display_name is required", ErrBadRequest)
	}

	// Verify organization exists before consuming dedup key so invalid requests don't poison Valkey.
	org, err := s.store.GetOrganizationByID(ctx, orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WebhookResult{}, ErrNotFound
		}
		return WebhookResult{}, fmt.Errorf("get organization for omnichannel webhook: %w", err)
	}

	// Valkey SET NX EX 300 deduplication by event_id.
	dedupKey := fmt.Sprintf("webhook:omnichannel:%s", eventID)
	acquired, err := s.dedup.AcquireEvent(ctx, dedupKey, WebhookDedupTTL)
	if err != nil {
		return WebhookResult{}, fmt.Errorf("deduplicate omnichannel webhook: %w", err)
	}
	if !acquired {
		s.logger.Info("duplicate omnichannel webhook ignored", "event_id", eventID, "organization_id", orgID)
		return WebhookResult{
			Status:         "duplicate",
			EventID:        eventID,
			Source:         "omnichannel",
			DuplicateEvent: true,
		}, nil
	}

	occurredAt := s.now().UTC()
	if input.OccurredAt != nil && !input.OccurredAt.IsZero() {
		occurredAt = input.OccurredAt.UTC()
	}

	isNight := input.IsNight || IsAfterWorkingHours(occurredAt, org.Settings)
	targetState := explicitState
	if targetState == "" {
		switch {
		case input.Escalate:
			targetState = DialogStateNeedOperator
		case isNight:
			targetState = DialogStateNightCallback
		default:
			targetState = DialogStateBot
		}
	}
	if targetState == DialogStateNightCallback {
		isNight = true
	}

	leadType := strings.TrimSpace(input.LeadType)
	if leadType == "" {
		switch {
		case isNight:
			leadType = LeadTypeNightCallback
		case targetState == DialogStateNeedOperator || input.Escalate:
			leadType = LeadTypeOperatorTransfer
		default:
			leadType = LeadTypeBooking
		}
	}

	need := strings.TrimSpace(input.Need)
	if need == "" {
		need = truncateText(msgBody, 200)
	}
	aiSummary := strings.TrimSpace(input.AISummary)

	language := strings.TrimSpace(input.Language)
	if language == "" {
		language = "ru"
	}
	var lastFilial *string
	if input.LastFilial != nil {
		if trimmed := strings.TrimSpace(*input.LastFilial); trimmed != "" {
			lastFilial = &trimmed
		}
	}

	var (
		res             WebhookResult
		prevDialogState string
		dialogStateDiff bool
	)

	err = s.txRunner.RunInTx(ctx, func(tx WebhookStore) error {
		if err := tx.LockLeadOrgSequence(ctx, orgID); err != nil {
			return fmt.Errorf("lock lead sequence: %w", err)
		}

		contact, err := resolveOrUpsertWebhookContact(ctx, tx, orgID, displayName, normPhone, normIG, language, lastFilial)
		if err != nil {
			return err
		}

		eventKind := "Сообщение в мессенджере"
		if targetState == DialogStateNeedOperator || input.Escalate {
			eventKind = "Эскалация от бота"
		}
		eventMeta, _ := json.Marshal(map[string]any{
			"source":           "omnichannel_topmd",
			"event_id":         eventID,
			"channel":          channel,
			"external_chat_id": externalChatID,
			"dialog_state":     targetState,
			"escalate":         input.Escalate,
			"is_night":         isNight,
		})

		leadRow, leadDedup, err := upsertLeadForWebhook(ctx, tx, webhookLeadParams{
			orgID:       orgID,
			contact:     contact,
			channel:     channel,
			leadType:    leadType,
			need:        need,
			aiSummary:   aiSummary,
			amountKZT:   input.AmountKZT,
			actorType:   ActorTypeBot,
			eventKind:   eventKind,
			eventBody:   buildOmnichannelLeadEventBody(channel, targetState, need),
			eventMeta:   eventMeta,
			dedupCutoff: s.now().UTC().Add(-LeadDedupWindow),
		})
		if err != nil {
			return err
		}

		existingDialog, dErr := tx.GetDialogByExternalChatID(ctx, sqlc.GetDialogByExternalChatIDParams{
			OrganizationID: orgID,
			Channel:        channel,
			ExternalChatID: externalChatID,
		})
		if dErr != nil && !errors.Is(dErr, pgx.ErrNoRows) {
			return fmt.Errorf("lookup dialog: %w", dErr)
		}
		if dErr == nil {
			prevDialogState = existingDialog.State
			dialogStateDiff = existingDialog.State != targetState
		} else {
			dialogStateDiff = true
		}

		lastMsgPreview := truncateText(msgBody, 240)
		if lastMsgPreview == "" {
			lastMsgPreview = truncateText(need, 240)
		}

		dialogRow, err := tx.UpsertDialogByExternalChat(ctx, sqlc.UpsertDialogByExternalChatParams{
			OrganizationID: orgID,
			ContactID:      contact.ID,
			LeadID:         leadRow.ID,
			Channel:        channel,
			ExternalChatID: externalChatID,
			State:          targetState,
			LastMessage:    lastMsgPreview,
			LastMessageAt:  pgtype.Timestamptz{Time: occurredAt, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("upsert dialog: %w", err)
		}

		var msgDTO *MessageDTO
		if msgBody != "" {
			msgRow, err := tx.CreateMessage(ctx, sqlc.CreateMessageParams{
				ID:             dialogRow.ID,
				OrganizationID: orgID,
				SenderType:     senderType,
				SenderID:       pgtype.UUID{},
				Body:           msgBody,
			})
			if err != nil {
				return fmt.Errorf("create message: %w", err)
			}
			m := messageToDTO(msgRow)
			msgDTO = &m
		}

		var nightTaskDTO *TaskDTO
		if isNight {
			tRow, created, err := ensureNightCallbackTask(ctx, tx, org, leadRow, occurredAt)
			if err != nil {
				return err
			}
			if created {
				t := toTaskDTO(tRow)
				nightTaskDTO = &t
			}
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         leadRow.ID,
			OrganizationID: orgID,
		})
		if err != nil {
			return fmt.Errorf("list lead events: %w", err)
		}

		leadDetail := LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(leadRow, contact, false),
			Timeline: toLeadEventDTOs(events),
		}
		dDTO := dialogToDTO(dialogRow)

		res = WebhookResult{
			Status:           "processed",
			EventID:          eventID,
			Source:           "omnichannel",
			DuplicateEvent:   false,
			LeadDeduplicated: leadDedup,
			IsNight:          isNight,
			Lead:             &leadDetail,
			Dialog:           &dDTO,
			Message:          msgDTO,
			NightTask:        nightTaskDTO,
		}
		return nil
	})
	if err != nil {
		return WebhookResult{}, err
	}

	s.publishWebhookEvents(ctx, orgID, res, prevDialogState, dialogStateDiff)

	s.logger.Info("omnichannel webhook processed",
		"event_id", eventID,
		"organization_id", orgID,
		"channel", channel,
		"lead_code", res.Lead.Code,
		"lead_deduplicated", res.LeadDeduplicated,
		"dialog_state", res.Dialog.State,
		"is_night", isNight,
	)

	return res, nil
}

// HandleVoice processes a completed HubTalk voice call webhook.
func (s *WebhookService) HandleVoice(ctx context.Context, input VoiceWebhookInput) (WebhookResult, error) {
	if s.store == nil || s.txRunner == nil {
		return WebhookResult{}, ErrUnauthorized
	}

	eventID := strings.TrimSpace(input.EventID)
	orgID := strings.TrimSpace(input.OrganizationID)
	callID := strings.TrimSpace(input.CallID)
	transcript := strings.TrimSpace(input.Transcript)
	aiSummary := strings.TrimSpace(input.AISummary)

	if eventID == "" {
		return WebhookResult{}, fmt.Errorf("%w: event_id is required", ErrBadRequest)
	}
	if orgID == "" {
		return WebhookResult{}, fmt.Errorf("%w: organization_id is required", ErrBadRequest)
	}
	if input.DurationSec < 0 {
		return WebhookResult{}, fmt.Errorf("%w: duration_sec must be non-negative", ErrBadRequest)
	}
	if input.AmountKZT < 0 {
		return WebhookResult{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
	}

	var normPhone *string
	if n := NormalizePhone(input.Phone); n != "" {
		normPhone = &n
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if normPhone == nil && displayName == "" {
		return WebhookResult{}, fmt.Errorf("%w: phone or display_name is required", ErrBadRequest)
	}
	if callID == "" {
		callID = "voice-" + eventID
	}

	org, err := s.store.GetOrganizationByID(ctx, orgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WebhookResult{}, ErrNotFound
		}
		return WebhookResult{}, fmt.Errorf("get organization for voice webhook: %w", err)
	}

	dedupKey := fmt.Sprintf("webhook:voice:%s", eventID)
	acquired, err := s.dedup.AcquireEvent(ctx, dedupKey, WebhookDedupTTL)
	if err != nil {
		return WebhookResult{}, fmt.Errorf("deduplicate voice webhook: %w", err)
	}
	if !acquired {
		s.logger.Info("duplicate voice webhook ignored", "event_id", eventID, "organization_id", orgID)
		return WebhookResult{
			Status:         "duplicate",
			EventID:        eventID,
			Source:         "voice",
			DuplicateEvent: true,
		}, nil
	}

	occurredAt := s.now().UTC()
	if input.OccurredAt != nil && !input.OccurredAt.IsZero() {
		occurredAt = input.OccurredAt.UTC()
	}

	isNight := input.IsNight || IsAfterWorkingHours(occurredAt, org.Settings)
	leadType := strings.TrimSpace(input.LeadType)
	if isNight {
		leadType = LeadTypeNightCallback
	} else if leadType == "" {
		if input.Escalate {
			leadType = LeadTypeOperatorTransfer
		} else {
			leadType = LeadTypeBooking
		}
	}

	targetState := DialogStateClosedByBot
	switch {
	case isNight:
		targetState = DialogStateNightCallback
	case input.Escalate:
		targetState = DialogStateNeedOperator
	}

	need := strings.TrimSpace(input.Need)
	if need == "" {
		need = truncateText(aiSummary, 200)
	}
	if need == "" {
		need = truncateText(transcript, 200)
	}
	if need == "" {
		need = "Входящий звонок голосового агента"
	}

	language := strings.TrimSpace(input.Language)
	if language == "" {
		language = "ru"
	}
	var lastFilial *string
	if input.LastFilial != nil {
		if trimmed := strings.TrimSpace(*input.LastFilial); trimmed != "" {
			lastFilial = &trimmed
		}
	}

	var (
		res             WebhookResult
		prevDialogState string
		dialogStateDiff bool
	)

	err = s.txRunner.RunInTx(ctx, func(tx WebhookStore) error {
		if err := tx.LockLeadOrgSequence(ctx, orgID); err != nil {
			return fmt.Errorf("lock lead sequence: %w", err)
		}

		contact, err := resolveOrUpsertWebhookContact(ctx, tx, orgID, displayName, normPhone, nil, language, lastFilial)
		if err != nil {
			return err
		}

		eventBody := fmt.Sprintf("Звонок HubTalk (%d сек): %s", input.DurationSec, need)
		if isNight {
			eventBody = fmt.Sprintf("Ночной звонок HubTalk (%d сек): %s", input.DurationSec, need)
		}
		eventMeta, _ := json.Marshal(map[string]any{
			"source":       "hubtalk",
			"event_id":     eventID,
			"call_id":      callID,
			"duration_sec": input.DurationSec,
			"is_night":     isNight,
			"escalate":     input.Escalate,
		})

		leadRow, leadDedup, err := upsertLeadForWebhook(ctx, tx, webhookLeadParams{
			orgID:       orgID,
			contact:     contact,
			channel:     LeadChannelVoice,
			leadType:    leadType,
			need:        need,
			aiSummary:   aiSummary,
			amountKZT:   input.AmountKZT,
			actorType:   ActorTypeBot,
			eventKind:   "Звонок голосового агента",
			eventBody:   eventBody,
			eventMeta:   eventMeta,
			dedupCutoff: s.now().UTC().Add(-LeadDedupWindow),
		})
		if err != nil {
			return err
		}

		existingDialog, dErr := tx.GetDialogByExternalChatID(ctx, sqlc.GetDialogByExternalChatIDParams{
			OrganizationID: orgID,
			Channel:        LeadChannelVoice,
			ExternalChatID: callID,
		})
		if dErr != nil && !errors.Is(dErr, pgx.ErrNoRows) {
			return fmt.Errorf("lookup voice dialog: %w", dErr)
		}
		if dErr == nil {
			prevDialogState = existingDialog.State
			dialogStateDiff = existingDialog.State != targetState
		} else {
			dialogStateDiff = true
		}

		msgBody := transcript
		if msgBody == "" {
			msgBody = aiSummary
		}
		lastPreview := truncateText(aiSummary, 240)
		if lastPreview == "" {
			lastPreview = truncateText(msgBody, 240)
		}

		dialogRow, err := tx.UpsertDialogByExternalChat(ctx, sqlc.UpsertDialogByExternalChatParams{
			OrganizationID: orgID,
			ContactID:      contact.ID,
			LeadID:         leadRow.ID,
			Channel:        LeadChannelVoice,
			ExternalChatID: callID,
			State:          targetState,
			LastMessage:    lastPreview,
			LastMessageAt:  pgtype.Timestamptz{Time: occurredAt, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("upsert voice dialog: %w", err)
		}

		var msgDTO *MessageDTO
		if msgBody != "" {
			msgRow, err := tx.CreateMessage(ctx, sqlc.CreateMessageParams{
				ID:             dialogRow.ID,
				OrganizationID: orgID,
				SenderType:     MessageSenderBot,
				SenderID:       pgtype.UUID{},
				Body:           msgBody,
			})
			if err != nil {
				return fmt.Errorf("create voice transcript message: %w", err)
			}
			m := messageToDTO(msgRow)
			msgDTO = &m
		}

		var nightTaskDTO *TaskDTO
		if isNight {
			tRow, created, err := ensureNightCallbackTask(ctx, tx, org, leadRow, occurredAt)
			if err != nil {
				return err
			}
			if created {
				t := toTaskDTO(tRow)
				nightTaskDTO = &t
			}
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         leadRow.ID,
			OrganizationID: orgID,
		})
		if err != nil {
			return fmt.Errorf("list lead events: %w", err)
		}

		leadDetail := LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(leadRow, contact, false),
			Timeline: toLeadEventDTOs(events),
		}
		dDTO := dialogToDTO(dialogRow)

		res = WebhookResult{
			Status:           "processed",
			EventID:          eventID,
			Source:           "voice",
			DuplicateEvent:   false,
			LeadDeduplicated: leadDedup,
			IsNight:          isNight,
			Lead:             &leadDetail,
			Dialog:           &dDTO,
			Message:          msgDTO,
			NightTask:        nightTaskDTO,
		}
		return nil
	})
	if err != nil {
		return WebhookResult{}, err
	}

	s.publishWebhookEvents(ctx, orgID, res, prevDialogState, dialogStateDiff)

	s.logger.Info("voice webhook processed",
		"event_id", eventID,
		"organization_id", orgID,
		"lead_code", res.Lead.Code,
		"lead_deduplicated", res.LeadDeduplicated,
		"is_night", isNight,
		"duration_sec", input.DurationSec,
	)

	return res, nil
}

// HandleBinotel processes an operator outgoing call reconciliation event from Binotel.
func (s *WebhookService) HandleBinotel(ctx context.Context, input BinotelWebhookInput) (WebhookResult, error) {
	if s.store == nil || s.txRunner == nil {
		return WebhookResult{}, ErrUnauthorized
	}

	eventID := strings.TrimSpace(input.EventID)
	orgID := strings.TrimSpace(input.OrganizationID)
	leadIDStr := strings.TrimSpace(input.LeadID)
	leadCode := strings.TrimSpace(input.LeadCode)
	normPhone := NormalizePhone(input.Phone)

	if eventID == "" {
		return WebhookResult{}, fmt.Errorf("%w: event_id is required", ErrBadRequest)
	}
	if orgID == "" {
		return WebhookResult{}, fmt.Errorf("%w: organization_id is required", ErrBadRequest)
	}
	if input.DurationSec < 0 {
		return WebhookResult{}, fmt.Errorf("%w: duration_sec must be non-negative", ErrBadRequest)
	}
	if leadIDStr == "" && leadCode == "" && normPhone == "" {
		return WebhookResult{}, fmt.Errorf("%w: lead_id, lead_code, or phone is required", ErrBadRequest)
	}

	var parsedLeadID pgtype.UUID
	if leadIDStr != "" {
		u, err := ParseUUID(leadIDStr)
		if err != nil {
			return WebhookResult{}, err
		}
		parsedLeadID = u
	}

	if _, err := s.store.GetOrganizationByID(ctx, orgID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return WebhookResult{}, ErrNotFound
		}
		return WebhookResult{}, fmt.Errorf("get organization for binotel webhook: %w", err)
	}

	dedupKey := fmt.Sprintf("webhook:binotel:%s", eventID)
	acquired, err := s.dedup.AcquireEvent(ctx, dedupKey, WebhookDedupTTL)
	if err != nil {
		return WebhookResult{}, fmt.Errorf("deduplicate binotel webhook: %w", err)
	}
	if !acquired {
		s.logger.Info("duplicate binotel webhook ignored", "event_id", eventID, "organization_id", orgID)
		return WebhookResult{
			Status:         "duplicate",
			EventID:        eventID,
			Source:         "binotel",
			DuplicateEvent: true,
		}, nil
	}

	occurredAt := s.now().UTC()
	if input.OccurredAt != nil && !input.OccurredAt.IsZero() {
		occurredAt = input.OccurredAt.UTC()
	}

	disposition := strings.ToUpper(strings.TrimSpace(input.Disposition))
	if disposition == "" {
		if input.DurationSec > 0 {
			disposition = "ANSWERED"
		} else {
			disposition = "NO_ANSWER"
		}
	}

	var res WebhookResult
	err = s.txRunner.RunInTx(ctx, func(tx WebhookStore) error {
		leadRow, contact, err := resolveLeadForBinotel(ctx, tx, orgID, parsedLeadID, leadCode, normPhone)
		if err != nil {
			return err
		}

		touched, err := tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{
			ID:             leadRow.ID,
			OrganizationID: orgID,
		})
		if err != nil {
			return fmt.Errorf("touch lead for binotel: %w", err)
		}

		opLabel := strings.TrimSpace(input.OperatorName)
		if opLabel == "" {
			if ext := strings.TrimSpace(input.OperatorExt); ext != "" {
				opLabel = "вн. " + ext
			} else {
				opLabel = "Оператор"
			}
		}

		body := fmt.Sprintf("Исходящий звонок оператора (%s): %s, %d сек", opLabel, disposition, input.DurationSec)
		if note := strings.TrimSpace(input.Note); note != "" {
			body = fmt.Sprintf("%s — %s", body, note)
		}

		metaBytes, _ := json.Marshal(map[string]any{
			"source":        "binotel",
			"event_id":      eventID,
			"call_id":       strings.TrimSpace(input.CallID),
			"disposition":   disposition,
			"duration_sec":  input.DurationSec,
			"operator_name": strings.TrimSpace(input.OperatorName),
			"operator_ext":  strings.TrimSpace(input.OperatorExt),
			"direction":     "outgoing",
			"occurred_at":   occurredAt.Format(time.RFC3339),
		})

		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             touched.ID,
			OrganizationID: orgID,
			ActorType:      ActorTypeSystem,
			ActorID:        pgtype.UUID{},
			Kind:           LeadEventKindBinotel,
			Body:           body,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create binotel lead event: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         touched.ID,
			OrganizationID: orgID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after binotel: %w", err)
		}

		leadDetail := LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(touched, contact, false),
			Timeline: toLeadEventDTOs(events),
		}
		res = WebhookResult{
			Status:         "processed",
			EventID:        eventID,
			Source:         "binotel",
			DuplicateEvent: false,
			Lead:           &leadDetail,
		}
		return nil
	})
	if err != nil {
		return WebhookResult{}, err
	}

	if s.publisher != nil && res.Lead != nil {
		_ = s.publisher.PublishEvent(ctx, orgID, EventLeadUpdated, buildLeadRealtimePayload(res.Lead.LeadDTO, false))
	}

	s.logger.Info("binotel webhook processed",
		"event_id", eventID,
		"organization_id", orgID,
		"lead_code", res.Lead.Code,
		"disposition", disposition,
		"duration_sec", input.DurationSec,
	)

	return res, nil
}

// SimulateWebhook generates and processes a realistic webhook event strictly in CRM_SOURCE=fixtures mode.
func (s *WebhookService) SimulateWebhook(ctx context.Context, input SimulateWebhookInput) (WebhookResult, error) {
	if s.source != "fixtures" {
		return WebhookResult{}, ErrForbidden
	}

	orgID := strings.TrimSpace(input.OrganizationID)
	if orgID == "" {
		orgID = "rakhat"
	}

	eventID := strings.TrimSpace(input.EventID)
	if eventID == "" {
		eventID = newSimEventID()
	}

	kind := strings.ToLower(strings.TrimSpace(input.Kind))
	if kind == "" {
		switch strings.ToLower(strings.TrimSpace(input.Channel)) {
		case LeadChannelVoice:
			kind = "voice"
		default:
			kind = "omnichannel"
		}
	}

	switch kind {
	case "omnichannel", "wa", "ig":
		ch := strings.ToLower(strings.TrimSpace(input.Channel))
		if ch == "" {
			if kind == "ig" {
				ch = LeadChannelIG
			} else {
				ch = LeadChannelWA
			}
		}
		name := strings.TrimSpace(input.DisplayName)
		if name == "" {
			name = "Динара Сагынтаева"
		}
		msg := strings.TrimSpace(input.Message)
		if msg == "" {
			msg = "Здравствуйте! Можно записаться на приём к кардиологу завтра утром?"
		}
		need := strings.TrimSpace(input.Need)
		if need == "" {
			need = "Консультация кардиолога (демо-вебхук)"
		}
		amount := input.AmountKZT
		if amount == 0 {
			amount = 14500
		}

		var phonePtr *string
		var igPtr *string
		if ch == LeadChannelIG {
			ig := strings.TrimSpace(input.IGUsername)
			if ig == "" {
				ig = fmt.Sprintf("@sim_%s", shortHexSuffix())
			}
			igPtr = &ig
		} else {
			ph := strings.TrimSpace(input.Phone)
			if ph == "" {
				ph = randomDemoPhone()
			}
			phonePtr = &ph
		}
		extChat := fmt.Sprintf("sim-%s-%s", ch, shortHexSuffix())
		if phonePtr != nil {
			extChat = fmt.Sprintf("sim-%s-%s", ch, strings.TrimPrefix(*phonePtr, "+"))
		} else if igPtr != nil {
			extChat = fmt.Sprintf("sim-%s-%s", ch, strings.TrimPrefix(*igPtr, "@"))
		}

		return s.HandleOmnichannel(ctx, OmnichannelWebhookInput{
			EventID:        eventID,
			OrganizationID: orgID,
			Channel:        ch,
			ExternalChatID: extChat,
			DisplayName:    name,
			Phone:          phonePtr,
			IGUsername:     igPtr,
			SenderType:     MessageSenderPatient,
			Message:        msg,
			Escalate:       input.Escalate,
			Need:           need,
			AISummary:      strings.TrimSpace(input.AISummary),
			AmountKZT:      amount,
			IsNight:        input.IsNight,
		})

	case "voice", "hubtalk":
		name := strings.TrimSpace(input.DisplayName)
		if name == "" {
			name = "Марат Жумабеков"
		}
		phone := strings.TrimSpace(input.Phone)
		if phone == "" {
			phone = randomDemoPhone()
		}
		transcript := strings.TrimSpace(input.Message)
		if transcript == "" {
			transcript = "Пациент: Здравствуйте, хочу записаться к терапевту на 09:00. Бот: Зафиксировал заявку, оператор подтвердит время."
		}
		aiSummary := strings.TrimSpace(input.AISummary)
		if aiSummary == "" {
			aiSummary = "Пациент запросил утренний приём терапевта (симуляция HubTalk)."
		}
		need := strings.TrimSpace(input.Need)
		if need == "" {
			need = "Приём терапевта (HubTalk демо)"
		}
		dur := input.DurationSec
		if dur == 0 {
			dur = 74
		}
		amount := input.AmountKZT
		if amount == 0 {
			amount = 15000
		}
		return s.HandleVoice(ctx, VoiceWebhookInput{
			EventID:        eventID,
			OrganizationID: orgID,
			CallID:         "hubtalk-sim-" + shortHexSuffix(),
			DisplayName:    name,
			Phone:          phone,
			Transcript:     transcript,
			AISummary:      aiSummary,
			Need:           need,
			DurationSec:    dur,
			AmountKZT:      amount,
			IsNight:        input.IsNight,
			Escalate:       input.Escalate,
		})

	case "binotel":
		leadCode := strings.TrimSpace(input.LeadCode)
		if leadCode == "" && strings.TrimSpace(input.LeadID) == "" && strings.TrimSpace(input.Phone) == "" {
			leadCode = "L-1041"
		}
		dur := input.DurationSec
		if dur == 0 {
			dur = 62
		}
		note := strings.TrimSpace(input.Message)
		if note == "" {
			note = "Оператор подтвердил перезвон через Binotel (демо)"
		}
		return s.HandleBinotel(ctx, BinotelWebhookInput{
			EventID:        eventID,
			OrganizationID: orgID,
			CallID:         "binotel-sim-" + shortHexSuffix(),
			LeadID:         strings.TrimSpace(input.LeadID),
			LeadCode:       leadCode,
			Phone:          strings.TrimSpace(input.Phone),
			OperatorName:   "Оператор 1 (Айгерим)",
			OperatorExt:    "101",
			Disposition:    "ANSWERED",
			DurationSec:    dur,
			Note:           note,
		})

	default:
		return WebhookResult{}, fmt.Errorf("%w: unsupported simulate kind %q (use omnichannel, voice, or binotel)", ErrBadRequest, kind)
	}
}

func (s *WebhookService) publishWebhookEvents(
	ctx context.Context,
	orgID string,
	res WebhookResult,
	prevDialogState string,
	dialogStateDiff bool,
) {
	if s.publisher == nil {
		return
	}

	if res.Lead != nil {
		evType := EventLeadCreated
		if res.LeadDeduplicated {
			evType = EventLeadUpdated
		}
		_ = s.publisher.PublishEvent(ctx, orgID, evType, buildLeadRealtimePayload(res.Lead.LeadDTO, res.LeadDeduplicated))
	}

	if res.Dialog != nil && res.Message != nil {
		payload := DialogMessageRealtimePayload{
			DialogID:       res.Dialog.ID,
			LeadID:         res.Dialog.LeadID,
			Channel:        res.Dialog.Channel,
			ExternalChatID: res.Dialog.ExternalChatID,
			State:          res.Dialog.State,
			MessageID:      res.Message.ID,
			SenderType:     res.Message.SenderType,
			Body:           res.Message.Body,
		}
		if res.Lead != nil {
			payload.LeadCode = res.Lead.Code
			payload.ContactName = res.Lead.Contact.DisplayName
			payload.ContactPhone = res.Lead.Contact.Phone
			payload.ContactIG = res.Lead.Contact.IGUsername
		}
		_ = s.publisher.PublishEvent(ctx, orgID, EventDialogMessage, payload)
	}

	if res.Dialog != nil && dialogStateDiff {
		payload := DialogStateRealtimePayload{
			DialogID:       res.Dialog.ID,
			LeadID:         res.Dialog.LeadID,
			Channel:        res.Dialog.Channel,
			ExternalChatID: res.Dialog.ExternalChatID,
			PreviousState:  prevDialogState,
			State:          res.Dialog.State,
		}
		if res.Lead != nil {
			payload.LeadCode = res.Lead.Code
			payload.ContactName = res.Lead.Contact.DisplayName
		}
		_ = s.publisher.PublishEvent(ctx, orgID, EventDialogStateChanged, payload)
	}
}

type webhookLeadParams struct {
	orgID       string
	contact     sqlc.Contact
	channel     string
	leadType    string
	need        string
	aiSummary   string
	amountKZT   int32
	actorType   string
	eventKind   string
	eventBody   string
	eventMeta   []byte
	dedupCutoff time.Time
}

func upsertLeadForWebhook(ctx context.Context, tx WebhookStore, p webhookLeadParams) (sqlc.Lead, bool, error) {
	existingLead, err := tx.FindRecentActiveLeadByContact(ctx, sqlc.FindRecentActiveLeadByContactParams{
		OrganizationID: p.orgID,
		ContactID:      p.contact.ID,
		CreatedAt:      pgtype.Timestamptz{Time: p.dedupCutoff, Valid: true},
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return sqlc.Lead{}, false, fmt.Errorf("find recent active lead for webhook: %w", err)
	}

	if err == nil {
		// Enrich ai_summary / need if previously empty, otherwise touch updated_at.
		nextNeed := existingLead.Need
		if strings.TrimSpace(nextNeed) == "" && strings.TrimSpace(p.need) != "" {
			nextNeed = p.need
		}
		nextSummary := existingLead.AiSummary
		if strings.TrimSpace(p.aiSummary) != "" {
			if strings.TrimSpace(nextSummary) == "" {
				nextSummary = p.aiSummary
			} else if !strings.Contains(nextSummary, p.aiSummary) {
				nextSummary = nextSummary + "\n" + p.aiSummary
			}
		}

		var updated sqlc.Lead
		if nextNeed != existingLead.Need || nextSummary != existingLead.AiSummary {
			updated, err = tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
				ID:             existingLead.ID,
				OrganizationID: p.orgID,
				Status:         existingLead.Status,
				Need:           nextNeed,
				AiSummary:      nextSummary,
				AmountKzt:      existingLead.AmountKzt,
				AssigneeID:     existingLead.AssigneeID,
				AssigneeLabel:  existingLead.AssigneeLabel,
				ExternalRef:    existingLead.ExternalRef,
			})
		} else {
			updated, err = tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{
				ID:             existingLead.ID,
				OrganizationID: p.orgID,
			})
		}
		if err != nil {
			return sqlc.Lead{}, false, fmt.Errorf("update deduplicated webhook lead: %w", err)
		}

		body := fmt.Sprintf("Повторное обращение (%s, канал: %s)", p.leadType, p.channel)
		if p.need != "" {
			body = fmt.Sprintf("%s: %s", body, p.need)
		}
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.orgID,
			ActorType:      p.actorType,
			ActorID:        pgtype.UUID{},
			Kind:           "Повторное обращение (склейка)",
			Body:           body,
			Metadata:       p.eventMeta,
		}); err != nil {
			return sqlc.Lead{}, false, fmt.Errorf("create dedup lead event: %w", err)
		}
		return updated, true, nil
	}

	nextNum, err := tx.NextLeadCodeNumber(ctx, p.orgID)
	if err != nil {
		return sqlc.Lead{}, false, fmt.Errorf("next lead code number: %w", err)
	}
	code := fmt.Sprintf("L-%d", nextNum)

	assigneeLabel := ""
	if p.actorType == ActorTypeBot {
		assigneeLabel = "Бот"
	}

	created, err := tx.CreateLead(ctx, sqlc.CreateLeadParams{
		Code:           code,
		OrganizationID: p.orgID,
		ProjectID:      pgtype.UUID{},
		ContactID:      p.contact.ID,
		Channel:        p.channel,
		LeadType:       p.leadType,
		Status:         LeadStatusNew,
		Need:           p.need,
		AiSummary:      p.aiSummary,
		AmountKzt:      p.amountKZT,
		AssigneeID:     pgtype.UUID{},
		AssigneeLabel:  assigneeLabel,
		ExternalRef:    nil,
	})
	if err != nil {
		return sqlc.Lead{}, false, fmt.Errorf("create webhook lead: %w", err)
	}

	if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
		ID:             created.ID,
		OrganizationID: p.orgID,
		ActorType:      p.actorType,
		ActorID:        pgtype.UUID{},
		Kind:           p.eventKind,
		Body:           p.eventBody,
		Metadata:       p.eventMeta,
	}); err != nil {
		return sqlc.Lead{}, false, fmt.Errorf("create initial webhook lead event: %w", err)
	}

	return created, false, nil
}

func resolveOrUpsertWebhookContact(
	ctx context.Context,
	tx WebhookStore,
	orgID string,
	displayName string,
	phone *string,
	igUsername *string,
	language string,
	lastFilial *string,
) (sqlc.Contact, error) {
	resolvedName := displayName
	if resolvedName == "" {
		switch {
		case phone != nil:
			resolvedName = *phone
		case igUsername != nil:
			resolvedName = *igUsername
		default:
			resolvedName = "Новый пациент"
		}
	}

	if phone != nil {
		c, err := tx.UpsertContactByPhone(ctx, sqlc.UpsertContactByPhoneParams{
			OrganizationID: orgID,
			DisplayName:    resolvedName,
			Phone:          phone,
			IgUsername:     igUsername,
			Language:       language,
			LastFilial:     lastFilial,
		})
		if err != nil {
			return sqlc.Contact{}, fmt.Errorf("upsert webhook contact by phone: %w", err)
		}
		return c, nil
	}

	if igUsername != nil {
		c, err := tx.UpsertContactByIGUsername(ctx, sqlc.UpsertContactByIGUsernameParams{
			OrganizationID: orgID,
			DisplayName:    resolvedName,
			Phone:          nil,
			IgUsername:     igUsername,
			Language:       language,
			LastFilial:     lastFilial,
		})
		if err != nil {
			return sqlc.Contact{}, fmt.Errorf("upsert webhook contact by ig: %w", err)
		}
		return c, nil
	}

	c, err := tx.CreateContact(ctx, sqlc.CreateContactParams{
		OrganizationID: orgID,
		DisplayName:    resolvedName,
		Phone:          nil,
		IgUsername:     nil,
		Language:       language,
		LastFilial:     lastFilial,
	})
	if err != nil {
		return sqlc.Contact{}, fmt.Errorf("create webhook contact: %w", err)
	}
	return c, nil
}

func resolveLeadForBinotel(
	ctx context.Context,
	tx WebhookStore,
	orgID string,
	leadID pgtype.UUID,
	leadCode string,
	normPhone string,
) (sqlc.Lead, sqlc.Contact, error) {
	var (
		lead sqlc.Lead
		err  error
	)

	switch {
	case leadID.Valid:
		lead, err = tx.GetLeadByID(ctx, sqlc.GetLeadByIDParams{
			ID:             leadID,
			OrganizationID: orgID,
		})
	case leadCode != "":
		lead, err = tx.GetLeadByCode(ctx, sqlc.GetLeadByCodeParams{
			OrganizationID: orgID,
			Code:           leadCode,
		})
	default:
		contact, cErr := tx.GetContactByPhone(ctx, sqlc.GetContactByPhoneParams{
			OrganizationID: orgID,
			Phone:          &normPhone,
		})
		if cErr != nil {
			if errors.Is(cErr, pgx.ErrNoRows) {
				return sqlc.Lead{}, sqlc.Contact{}, ErrNotFound
			}
			return sqlc.Lead{}, sqlc.Contact{}, fmt.Errorf("lookup contact by phone for binotel: %w", cErr)
		}
		lead, err = tx.FindLatestLeadByContact(ctx, sqlc.FindLatestLeadByContactParams{
			OrganizationID: orgID,
			ContactID:      contact.ID,
		})
		if err == nil {
			return lead, contact, nil
		}
	}

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Lead{}, sqlc.Contact{}, ErrNotFound
		}
		return sqlc.Lead{}, sqlc.Contact{}, fmt.Errorf("lookup lead for binotel: %w", err)
	}

	contact, err := tx.GetContactByID(ctx, sqlc.GetContactByIDParams{
		ID:             lead.ContactID,
		OrganizationID: orgID,
	})
	if err != nil {
		return sqlc.Lead{}, sqlc.Contact{}, fmt.Errorf("lookup contact for binotel lead: %w", err)
	}
	return lead, contact, nil
}

type orgWorkingHoursSettings struct {
	Timezone     string `json:"timezone"`
	WorkingHours string `json:"working_hours"` // e.g. "08:00-20:00"
}

// IsAfterWorkingHours reports whether occurredAt falls outside the clinic's configured working_hours.
func IsAfterWorkingHours(occurredAt time.Time, rawSettings []byte) bool {
	var cfg orgWorkingHoursSettings
	if len(rawSettings) > 0 {
		_ = json.Unmarshal(rawSettings, &cfg)
	}
	if strings.TrimSpace(cfg.WorkingHours) == "" {
		return false
	}

	startMin, endMin, ok := parseWorkingHoursRange(cfg.WorkingHours)
	if !ok {
		return false
	}

	loc := loadClinicLocation(cfg.Timezone)
	local := occurredAt.In(loc)
	curMin := local.Hour()*60 + local.Minute()
	return curMin < startMin || curMin >= endMin
}

// NextMorning0800 computes the due_at timestamp for a night-callback task (08:00 in clinic timezone).
// If occurredAt is before 08:00 local time (e.g. 02:30), due_at is 08:00 of the same morning;
// otherwise (e.g. 22:40 or explicit night flag), due_at is 08:00 of the next day.
func NextMorning0800(occurredAt time.Time, rawSettings []byte) time.Time {
	var cfg orgWorkingHoursSettings
	if len(rawSettings) > 0 {
		_ = json.Unmarshal(rawSettings, &cfg)
	}
	loc := loadClinicLocation(cfg.Timezone)
	local := occurredAt.In(loc)

	target := time.Date(local.Year(), local.Month(), local.Day(), 8, 0, 0, 0, loc)
	if !local.Before(target) {
		target = target.AddDate(0, 0, 1)
	}
	return target.UTC()
}

func loadClinicLocation(tz string) *time.Location {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		tz = DefaultClinicTimezone
	}
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	// Asia/Almaty is UTC+05:00 permanently since 2024.
	return time.FixedZone("Asia/Almaty", 5*60*60)
}

func parseWorkingHoursRange(spec string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(spec), "-")
	if len(parts) != 2 {
		return 0, 0, false
	}
	startMin, ok1 := parseHHMM(parts[0])
	endMin, ok2 := parseHHMM(parts[1])
	if !ok1 || !ok2 || startMin >= endMin {
		return 0, 0, false
	}
	return startMin, endMin, true
}

func parseHHMM(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func ensureNightCallbackTask(
	ctx context.Context,
	tx WebhookStore,
	org sqlc.Organization,
	lead sqlc.Lead,
	occurredAt time.Time,
) (sqlc.Task, bool, error) {
	existing, err := tx.ListTasksByLead(ctx, sqlc.ListTasksByLeadParams{
		OrganizationID: org.ID,
		LeadID:         lead.ID,
	})
	if err != nil {
		return sqlc.Task{}, false, fmt.Errorf("list tasks for night lead: %w", err)
	}
	for _, t := range existing {
		if t.Scope == TaskScopeClinic && !t.IsDone && strings.Contains(strings.ToLower(t.Title), "ночн") {
			return t, false, nil
		}
	}

	dueAt := NextMorning0800(occurredAt, org.Settings)
	title := fmt.Sprintf("Перезвонить по ночной заявке %s", lead.Code)
	created, err := tx.CreateTask(ctx, sqlc.CreateTaskParams{
		OrganizationID: org.ID,
		ProjectID:      lead.ProjectID,
		LeadID:         lead.ID,
		Scope:          TaskScopeClinic,
		Title:          title,
		AssigneeID:     pgtype.UUID{},
		AssigneeLabel:  "Оператор 1",
		DueAt:          pgtype.Timestamptz{Time: dueAt, Valid: true},
		IsDone:         false,
	})
	if err != nil {
		return sqlc.Task{}, false, fmt.Errorf("create night callback task: %w", err)
	}
	return created, true, nil
}

func buildOmnichannelLeadEventBody(channel, state, need string) string {
	chLabel := "WhatsApp"
	if channel == LeadChannelIG {
		chLabel = "Instagram"
	}
	prefix := fmt.Sprintf("Входящее сообщение (%s)", chLabel)
	if state == DialogStateNeedOperator {
		prefix = fmt.Sprintf("Бот передал диалог оператору (%s)", chLabel)
	}
	if need != "" {
		return fmt.Sprintf("%s: %s", prefix, need)
	}
	return prefix
}

func dialogToDTO(d sqlc.Dialog) DialogDTO {
	var lastAt time.Time
	if d.LastMessageAt.Valid {
		lastAt = d.LastMessageAt.Time.UTC()
	}
	return DialogDTO{
		ID:             FormatUUID(d.ID),
		OrganizationID: d.OrganizationID,
		ContactID:      FormatUUID(d.ContactID),
		LeadID:         FormatUUID(d.LeadID),
		Channel:        d.Channel,
		ExternalChatID: d.ExternalChatID,
		State:          d.State,
		LastMessage:    d.LastMessage,
		LastMessageAt:  lastAt,
	}
}

func messageToDTO(m sqlc.Message) MessageDTO {
	var createdAt time.Time
	if m.CreatedAt.Valid {
		createdAt = m.CreatedAt.Time.UTC()
	}
	return MessageDTO{
		ID:         FormatUUID(m.ID),
		DialogID:   FormatUUID(m.DialogID),
		SenderType: m.SenderType,
		Body:       m.Body,
		CreatedAt:  createdAt,
	}
}

func truncateText(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

func newSimEventID() string {
	return fmt.Sprintf("sim-%d-%s", time.Now().UnixMilli(), shortHexSuffix())
}

func shortHexSuffix() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano()%100000, 16)
	}
	return hex.EncodeToString(b[:])
}

func randomDemoPhone() string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "+77015559901"
	}
	n := (int(b[0])<<8 | int(b[1])) % 9000
	return fmt.Sprintf("+7701555%04d", 1000+n)
}
