package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters/omnichannel"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Release action constants for POST /api/dialogs/:id/release.
const (
	DialogReleaseActionBot   = "bot"
	DialogReleaseActionClose = "close"
)

// Lead event kinds written on dialog handoff actions.
const (
	LeadEventKindDialogTakeover = "Перехват диалога у бота"
	LeadEventKindDialogRelease  = "Возврат диалога боту"
	LeadEventKindDialogClose    = "Закрытие диалога"
)

// ErrDialogClosed indicates an operator tried to reply in a closed dialog.
var ErrDialogClosed = errors.New("dialog is closed")

// DialogStore is the minimal tenant-scoped sqlc contract required by DialogService.
type DialogStore interface {
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	GetDialogWithContactByID(ctx context.Context, arg sqlc.GetDialogWithContactByIDParams) (sqlc.GetDialogWithContactByIDRow, error)
	ListDialogsWithContactFiltered(ctx context.Context, arg sqlc.ListDialogsWithContactFilteredParams) ([]sqlc.ListDialogsWithContactFilteredRow, error)
	AggregateDialogsFiltered(ctx context.Context, arg sqlc.AggregateDialogsFilteredParams) ([]sqlc.AggregateDialogsFilteredRow, error)
	UpdateDialogState(ctx context.Context, arg sqlc.UpdateDialogStateParams) (sqlc.Dialog, error)
	UpdateDialogLastMessage(ctx context.Context, arg sqlc.UpdateDialogLastMessageParams) (sqlc.Dialog, error)
	ListMessagesByDialog(ctx context.Context, arg sqlc.ListMessagesByDialogParams) ([]sqlc.Message, error)
	// CRM-19: operator names next to their messages instead of the generic «Оператор».
	ListUserNamesByOrg(ctx context.Context, organizationID string) ([]sqlc.ListUserNamesByOrgRow, error)
	CreateMessage(ctx context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error)
	GetLeadByID(ctx context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error)
	TouchLeadUpdatedAt(ctx context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error)
	CreateLeadEvent(ctx context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error)
	ListContactPreviousNamesByOrg(ctx context.Context, organizationID string) ([]sqlc.ListContactPreviousNamesByOrgRow, error)
}

// DialogTxRunner executes dialog mutations inside a single database transaction.
type DialogTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore DialogStore) error) error
}

// PgxDialogTxRunner implements DialogTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxDialogTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxDialogTxRunner creates a PgxDialogTxRunner.
func NewPgxDialogTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxDialogTxRunner {
	return &PgxDialogTxRunner{pool: pool, queries: queries}
}

// RunInTx runs fn inside a pgx.Tx with tx-bound sqlc queries.
func (r *PgxDialogTxRunner) RunInTx(ctx context.Context, fn func(txStore DialogStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("dialog tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin dialog tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit dialog tx: %w", err)
	}
	return nil
}

// DialogItemDTO is the API representation of a dialog enriched with contact and linked lead summary.
type DialogItemDTO struct {
	ID             string     `json:"id"`
	OrganizationID string     `json:"organization_id"`
	ContactID      string     `json:"contact_id"`
	LeadID         string     `json:"lead_id,omitempty"`
	LeadCode       string     `json:"lead_code,omitempty"`
	LeadStatus     string     `json:"lead_status,omitempty"`
	LeadNeed       string     `json:"lead_need,omitempty"`
	Channel        string     `json:"channel"`
	ExternalChatID string     `json:"external_chat_id"`
	State          string     `json:"state"`
	LastMessage    string     `json:"last_message"`
	LastMessageAt  time.Time  `json:"last_message_at"`
	Contact        ContactDTO `json:"contact"`
}

// DialogMessageDTO is the API representation of a chat message inside a dialog.
type DialogMessageDTO struct {
	ID         string    `json:"id"`
	DialogID   string    `json:"dialog_id"`
	SenderType string    `json:"sender_type"`
	SenderID   string    `json:"sender_id,omitempty"`
	SenderName string    `json:"sender_name,omitempty"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// DialogCounts summarizes dialog states for list headers and sidebar badges.
type DialogCounts struct {
	Total         int `json:"total"`
	Bot           int `json:"bot"`
	NeedOperator  int `json:"need_operator"`
	NightCallback int `json:"night_callback"`
	ClosedByBot   int `json:"closed_by_bot"`
	Closed        int `json:"closed"`
}

// ListDialogsFilter configures GET /api/dialogs filtering and pagination.
type ListDialogsFilter struct {
	Channel        string
	Status         string
	Query          string
	RequestedOrgID string
	Limit          int
	HasLimit       bool
	Offset         int
}

// DialogListResponse is returned by GET /api/dialogs.
type DialogListResponse struct {
	Items             []DialogItemDTO `json:"items"`
	Counts            DialogCounts    `json:"counts"`
	NeedOperatorCount int             `json:"need_operator_count"`
	Page              PageMeta        `json:"page"`
}

// DialogMessagesResponse is returned by GET /api/dialogs/:id/messages.
type DialogMessagesResponse struct {
	Dialog   DialogItemDTO      `json:"dialog"`
	Messages []DialogMessageDTO `json:"messages"`
}

// TakeoverDialogInput holds optional operator context for POST /api/dialogs/:id/takeover.
type TakeoverDialogInput struct {
	Reason string
}

// TakeoverDialogResult is returned by POST /api/dialogs/:id/takeover.
type TakeoverDialogResult struct {
	Dialog        DialogItemDTO `json:"dialog"`
	PreviousState string        `json:"previous_state"`
	BotPaused     bool          `json:"bot_paused"`
	PausedAt      time.Time     `json:"paused_at"`
}

// SendDialogMessageInput carries the operator's reply text.
type SendDialogMessageInput struct {
	Body string
}

// SendDialogMessageResult is returned by POST /api/dialogs/:id/messages.
type SendDialogMessageResult struct {
	Dialog            DialogItemDTO    `json:"dialog"`
	Message           DialogMessageDTO `json:"message"`
	ExternalMessageID string           `json:"external_message_id,omitempty"`
}

// ReleaseDialogInput carries the desired release action ("bot" or "close").
type ReleaseDialogInput struct {
	Action string
	Reason string
}

// ReleaseDialogResult is returned by POST /api/dialogs/:id/release.
type ReleaseDialogResult struct {
	Dialog        DialogItemDTO `json:"dialog"`
	PreviousState string        `json:"previous_state"`
	Action        string        `json:"action"`
	BotPaused     bool          `json:"bot_paused"`
}

// DialogService implements tenant-isolated dialog queries, bot handoff, and operator messaging.
type DialogService struct {
	store     DialogStore
	txRunner  DialogTxRunner
	omni      omnichannel.OmnichannelClient
	publisher EventPublisher
	logger    *slog.Logger
	now       func() time.Time
}

// NewDialogService constructs a DialogService.
func NewDialogService(
	store DialogStore,
	txRunner DialogTxRunner,
	omni omnichannel.OmnichannelClient,
	publisher EventPublisher,
	logger *slog.Logger,
) *DialogService {
	if logger == nil {
		logger = slog.Default()
	}
	if omni == nil {
		omni = omnichannel.UnconfiguredClient{}
	}
	return &DialogService{
		store:     store,
		txRunner:  txRunner,
		omni:      omni,
		publisher: publisher,
		logger:    logger,
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// SetPublisher attaches or replaces the realtime SSE event publisher.
func (s *DialogService) SetPublisher(pub EventPublisher) {
	s.publisher = pub
}

// ListDialogs returns dialogs for the caller's authorized tenant scope with state counts.
func (s *DialogService) ListDialogs(ctx context.Context, p Principal, filter ListDialogsFilter) (DialogListResponse, error) {
	channel, err := normalizeDialogChannelFilter(filter.Channel)
	if err != nil {
		return DialogListResponse{}, err
	}
	state, err := normalizeDialogStateFilter(filter.Status)
	if err != nil {
		return DialogListResponse{}, err
	}
	query := strings.TrimSpace(filter.Query)

	limit, offset, err := NormalizePageParams(filter.Limit, filter.Offset, filter.HasLimit)
	if err != nil {
		return DialogListResponse{}, err
	}

	orgIDs, maskPII, err := s.resolveReadableOrgs(ctx, p, filter.RequestedOrgID)
	if err != nil {
		return DialogListResponse{}, err
	}

	var counts DialogCounts
	for _, orgID := range orgIDs {
		aggRows, err := s.store.AggregateDialogsFiltered(ctx, sqlc.AggregateDialogsFilteredParams{
			OrganizationID: orgID,
			Channel:        channel,
			State:          state,
			Query:          query,
			SearchPii:      !maskPII,
		})
		if err != nil {
			return DialogListResponse{}, fmt.Errorf("aggregate dialogs for org %s: %w", orgID, err)
		}
		mergeDialogAggregateRows(&counts, aggRows)
	}

	multiOrg := len(orgIDs) > 1
	rowLimit := int32(limit)
	rowOffset := int32(offset)
	if multiOrg {
		rowLimit = MultiOrgFetchLimit(limit, offset)
		rowOffset = 0
	}

	items := make([]DialogItemDTO, 0)
	if offset < counts.Total {
		for _, orgID := range orgIDs {
			rows, err := s.store.ListDialogsWithContactFiltered(ctx, sqlc.ListDialogsWithContactFilteredParams{
				OrganizationID: orgID,
				Channel:        channel,
				State:          state,
				Query:          query,
				SearchPii:      !maskPII,
				RowLimit:       rowLimit,
				RowOffset:      rowOffset,
			})
			if err != nil {
				return DialogListResponse{}, fmt.Errorf("list dialogs for org %s: %w", orgID, err)
			}
			var aliases contactNameAliases
			if maskPII && len(rows) > 0 {
				if aliases, err = loadContactNameAliases(ctx, s.store, orgID); err != nil {
					return DialogListResponse{}, err
				}
			}
			for _, row := range rows {
				dto := mapDialogRowToDTO(dialogRowFields(row), maskPII)
				if maskPII {
					dto.LastMessage = aliases.text(row.ContactID, row.ContactPhone, dto.LastMessage)
					dto.LeadNeed = aliases.text(row.ContactID, row.ContactPhone, dto.LeadNeed)
				}
				items = append(items, dto)
			}
		}

		if multiOrg {
			sort.Slice(items, func(i, j int) bool {
				if !items[i].LastMessageAt.Equal(items[j].LastMessageAt) {
					return items[i].LastMessageAt.After(items[j].LastMessageAt)
				}
				return items[i].ID > items[j].ID
			})
			if offset >= len(items) {
				items = []DialogItemDTO{}
			} else {
				end := offset + limit
				if end > len(items) {
					end = len(items)
				}
				items = items[offset:end]
			}
		}
	}

	return DialogListResponse{
		Items:             items,
		Counts:            counts,
		NeedOperatorCount: counts.NeedOperator,
		Page:              BuildPageMeta(limit, offset, counts.Total, len(items)),
	}, nil
}

func mergeDialogAggregateRows(counts *DialogCounts, rows []sqlc.AggregateDialogsFilteredRow) {
	for _, r := range rows {
		cnt := int(r.DialogCount)
		counts.Total += cnt
		switch r.State {
		case DialogStateBot:
			counts.Bot += cnt
		case DialogStateNeedOperator:
			counts.NeedOperator += cnt
		case DialogStateNightCallback:
			counts.NightCallback += cnt
		case DialogStateClosedByBot:
			counts.ClosedByBot += cnt
		case DialogStateClosed:
			counts.Closed += cnt
		}
	}
}

// GetDialogMessages returns dialog metadata and its ordered message history.
func (s *DialogService) GetDialogMessages(
	ctx context.Context,
	p Principal,
	dialogID pgtype.UUID,
	requestedOrgID string,
) (DialogMessagesResponse, error) {
	if !dialogID.Valid {
		return DialogMessagesResponse{}, fmt.Errorf("%w: invalid dialog id", ErrBadRequest)
	}

	orgIDs, maskPII, err := s.resolveReadableOrgs(ctx, p, requestedOrgID)
	if err != nil {
		return DialogMessagesResponse{}, err
	}

	var (
		found    bool
		row      sqlc.GetDialogWithContactByIDRow
		foundOrg string
	)
	for _, orgID := range orgIDs {
		r, err := s.store.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
			ID:             dialogID,
			OrganizationID: orgID,
		})
		if err == nil {
			found = true
			row = r
			foundOrg = orgID
			break
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return DialogMessagesResponse{}, fmt.Errorf("get dialog %s: %w", FormatUUID(dialogID), err)
		}
	}
	if !found {
		return DialogMessagesResponse{}, ErrNotFound
	}

	msgs, err := s.store.ListMessagesByDialog(ctx, sqlc.ListMessagesByDialogParams{
		DialogID:       dialogID,
		OrganizationID: foundOrg,
	})
	if err != nil {
		return DialogMessagesResponse{}, fmt.Errorf("list dialog messages: %w", err)
	}

	rawContact := sqlc.Contact{
		ID:             row.ContactID,
		OrganizationID: row.OrganizationID,
		DisplayName:    row.ContactDisplayName,
		Phone:          row.ContactPhone,
		IgUsername:     row.ContactIgUsername,
		Language:       row.ContactLanguage,
		LastFilial:     row.ContactLastFilial,
		CreatedAt:      row.ContactCreatedAt,
	}

	var aliases contactNameAliases
	if maskPII {
		if aliases, err = loadContactNameAliases(ctx, s.store, foundOrg); err != nil {
			return DialogMessagesResponse{}, err
		}
	}

	staffNames := s.staffNames(ctx, foundOrg)
	msgDTOs := make([]DialogMessageDTO, 0, len(msgs))
	for _, m := range msgs {
		dto := mapDialogMessageToDTO(m, rawContact, row.Channel, row.ExternalChatID, maskPII)
		if maskPII {
			dto.Body = aliases.text(row.ContactID, row.ContactPhone, dto.Body)
		}
		if m.SenderType == MessageSenderOperator {
			dto.SenderName = staffNames[dto.SenderID]
		}
		msgDTOs = append(msgDTOs, dto)
	}

	dialogDTO := mapDialogRowToDTO(dialogGetRowFields(row), maskPII)
	if maskPII {
		dialogDTO.LastMessage = aliases.text(row.ContactID, row.ContactPhone, dialogDTO.LastMessage)
		dialogDTO.LeadNeed = aliases.text(row.ContactID, row.ContactPhone, dialogDTO.LeadNeed)
	}

	return DialogMessagesResponse{
		Dialog:   dialogDTO,
		Messages: msgDTOs,
	}, nil
}

// TakeoverDialog pauses the AI bot via OmnichannelClient, moves the dialog to need_operator,
// records a lead_events entry when linked to a lead, and pushes SSE updates.
func (s *DialogService) TakeoverDialog(
	ctx context.Context,
	p Principal,
	dialogID pgtype.UUID,
	input TakeoverDialogInput,
) (TakeoverDialogResult, error) {
	if !p.Role.IsClinic() {
		return TakeoverDialogResult{}, ErrForbidden
	}
	if !dialogID.Valid {
		return TakeoverDialogResult{}, fmt.Errorf("%w: invalid dialog id", ErrBadRequest)
	}
	if s.txRunner == nil {
		return TakeoverDialogResult{}, errors.New("dialog tx runner is not configured")
	}

	row, err := s.store.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
		ID:             dialogID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TakeoverDialogResult{}, ErrNotFound
		}
		return TakeoverDialogResult{}, fmt.Errorf("load dialog for takeover: %w", err)
	}

	operatorName := s.resolveOperatorName(ctx, p)
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		if row.State == DialogStateClosed {
			reason = "Оператор открыл закрытый диалог из CRM"
		} else {
			reason = "Оператор перехватил диалог из CRM"
		}
	}

	// Call external omnichannel adapter BEFORE opening a DB transaction.
	pauseResp, err := s.omni.PauseBot(ctx, omnichannel.PauseBotRequest{
		OrganizationID: p.OrganizationID,
		Channel:        row.Channel,
		ExternalChatID: row.ExternalChatID,
		OperatorID:     FormatUUID(p.UserID),
		OperatorName:   operatorName,
		Reason:         reason,
	})
	if err != nil {
		return TakeoverDialogResult{}, err
	}

	previousState := row.State
	var (
		updatedRow  sqlc.GetDialogWithContactByIDRow
		updatedLead *sqlc.Lead
	)

	err = s.txRunner.RunInTx(ctx, func(tx DialogStore) error {
		if _, err := tx.UpdateDialogState(ctx, sqlc.UpdateDialogStateParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
			State:          DialogStateNeedOperator,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("update dialog state on takeover: %w", err)
		}

		if row.LeadID.Valid {
			lead, err := tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{
				ID:             row.LeadID,
				OrganizationID: p.OrganizationID,
			})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("touch lead on takeover: %w", err)
			}
			if err == nil {
				updatedLead = &lead
				meta, _ := json.Marshal(map[string]any{
					"dialog_id":        FormatUUID(dialogID),
					"channel":          row.Channel,
					"external_chat_id": row.ExternalChatID,
					"previous_state":   previousState,
					"state":            DialogStateNeedOperator,
					"bot_paused":       pauseResp.BotPaused,
				})
				body := fmt.Sprintf("Оператор %s перехватил диалог у AI-бота (%s → %s).", operatorName, previousState, DialogStateNeedOperator)
				if previousState == DialogStateClosed {
					body = fmt.Sprintf("Оператор %s открыл закрытый диалог заново (%s → %s).", operatorName, previousState, DialogStateNeedOperator)
				}
				if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
					ID:             row.LeadID,
					OrganizationID: p.OrganizationID,
					ActorType:      ActorTypeOperator,
					ActorID:        p.UserID,
					Kind:           LeadEventKindDialogTakeover,
					Body:           body,
					Metadata:       meta,
				}); err != nil {
					return fmt.Errorf("create lead event on takeover: %w", err)
				}
			}
		}

		refreshed, err := tx.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("reload dialog after takeover: %w", err)
		}
		updatedRow = refreshed
		return nil
	})
	if err != nil {
		return TakeoverDialogResult{}, err
	}

	dto := mapDialogRowToDTO(dialogGetRowFields(updatedRow), false)

	s.publishDialogStateChanged(ctx, dto, previousState)
	if updatedLead != nil {
		s.publishLeadUpdated(ctx, *updatedLead, dto.Contact)
	}

	s.logger.Info("dialog taken over by operator",
		"organization_id", p.OrganizationID,
		"dialog_id", dto.ID,
		"channel", dto.Channel,
		"previous_state", previousState,
		"state", dto.State,
		"operator_id", FormatUUID(p.UserID),
	)

	pausedAt := pauseResp.PausedAt
	if pausedAt.IsZero() {
		pausedAt = s.now().UTC()
	}

	return TakeoverDialogResult{
		Dialog:        dto,
		PreviousState: previousState,
		BotPaused:     pauseResp.BotPaused,
		PausedAt:      pausedAt,
	}, nil
}

// SendDialogMessage delivers an operator reply via OmnichannelClient, persists it in messages,
// updates dialog last_message metadata, and publishes a dialog.message SSE event.
func (s *DialogService) SendDialogMessage(
	ctx context.Context,
	p Principal,
	dialogID pgtype.UUID,
	input SendDialogMessageInput,
) (SendDialogMessageResult, error) {
	if !p.Role.IsClinic() {
		return SendDialogMessageResult{}, ErrForbidden
	}
	if !dialogID.Valid {
		return SendDialogMessageResult{}, fmt.Errorf("%w: invalid dialog id", ErrBadRequest)
	}
	if s.txRunner == nil {
		return SendDialogMessageResult{}, errors.New("dialog tx runner is not configured")
	}

	text := strings.TrimSpace(input.Body)
	if text == "" {
		return SendDialogMessageResult{}, fmt.Errorf("%w: message body is required", ErrBadRequest)
	}
	if len([]rune(text)) > 4000 {
		return SendDialogMessageResult{}, fmt.Errorf("%w: message body exceeds 4000 characters", ErrBadRequest)
	}

	row, err := s.store.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
		ID:             dialogID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SendDialogMessageResult{}, ErrNotFound
		}
		return SendDialogMessageResult{}, fmt.Errorf("load dialog for send message: %w", err)
	}
	if row.State == DialogStateClosed {
		return SendDialogMessageResult{}, ErrDialogClosed
	}

	operatorName := s.resolveOperatorName(ctx, p)

	sendResp, err := s.omni.SendMessage(ctx, omnichannel.SendMessageRequest{
		OrganizationID: p.OrganizationID,
		Channel:        row.Channel,
		ExternalChatID: row.ExternalChatID,
		Text:           text,
		OperatorID:     FormatUUID(p.UserID),
		OperatorName:   operatorName,
	})
	if err != nil {
		return SendDialogMessageResult{}, err
	}

	now := s.now().UTC()
	var (
		createdMsg sqlc.Message
		updatedRow sqlc.GetDialogWithContactByIDRow
	)

	err = s.txRunner.RunInTx(ctx, func(tx DialogStore) error {
		msg, err := tx.CreateMessage(ctx, sqlc.CreateMessageParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
			SenderType:     MessageSenderOperator,
			SenderID:       p.UserID,
			Body:           text,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("insert operator message: %w", err)
		}
		createdMsg = msg

		msgAt := now
		if msg.CreatedAt.Valid {
			msgAt = msg.CreatedAt.Time.UTC()
		}
		if _, err := tx.UpdateDialogLastMessage(ctx, sqlc.UpdateDialogLastMessageParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
			LastMessage:    text,
			LastMessageAt:  pgtype.Timestamptz{Time: msgAt, Valid: true},
		}); err != nil {
			return fmt.Errorf("update dialog last message: %w", err)
		}

		refreshed, err := tx.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("reload dialog after send message: %w", err)
		}
		updatedRow = refreshed
		return nil
	})
	if err != nil {
		return SendDialogMessageResult{}, err
	}

	dialogDTO := mapDialogRowToDTO(dialogGetRowFields(updatedRow), false)
	msgDTO := mapDialogMessageToDTO(createdMsg, sqlc.Contact{}, updatedRow.Channel, updatedRow.ExternalChatID, false)
	msgDTO.SenderName = s.staffNames(ctx, p.OrganizationID)[msgDTO.SenderID]

	s.publishDialogMessage(ctx, dialogDTO, msgDTO)

	s.logger.Info("operator sent dialog message",
		"organization_id", p.OrganizationID,
		"dialog_id", dialogDTO.ID,
		"channel", dialogDTO.Channel,
		"message_id", msgDTO.ID,
		"operator_id", FormatUUID(p.UserID),
	)

	return SendDialogMessageResult{
		Dialog:            dialogDTO,
		Message:           msgDTO,
		ExternalMessageID: sendResp.ExternalMessageID,
	}, nil
}

// ReleaseDialog either returns control to the AI bot (action="bot") or closes the dialog (action="close").
func (s *DialogService) ReleaseDialog(
	ctx context.Context,
	p Principal,
	dialogID pgtype.UUID,
	input ReleaseDialogInput,
) (ReleaseDialogResult, error) {
	if !p.Role.IsClinic() {
		return ReleaseDialogResult{}, ErrForbidden
	}
	if !dialogID.Valid {
		return ReleaseDialogResult{}, fmt.Errorf("%w: invalid dialog id", ErrBadRequest)
	}
	if s.txRunner == nil {
		return ReleaseDialogResult{}, errors.New("dialog tx runner is not configured")
	}

	action := strings.ToLower(strings.TrimSpace(input.Action))
	if action == "" {
		action = DialogReleaseActionClose
	}
	var (
		targetState string
		eventKind   string
	)
	switch action {
	case DialogReleaseActionBot:
		targetState = DialogStateBot
		eventKind = LeadEventKindDialogRelease
	case DialogReleaseActionClose:
		targetState = DialogStateClosed
		eventKind = LeadEventKindDialogClose
	default:
		return ReleaseDialogResult{}, fmt.Errorf("%w: action must be 'bot' or 'close'", ErrBadRequest)
	}

	row, err := s.store.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
		ID:             dialogID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ReleaseDialogResult{}, ErrNotFound
		}
		return ReleaseDialogResult{}, fmt.Errorf("load dialog for release: %w", err)
	}

	operatorName := s.resolveOperatorName(ctx, p)
	reason := strings.TrimSpace(input.Reason)
	botPaused := false

	if action == DialogReleaseActionBot {
		resumeResp, err := s.omni.ResumeBot(ctx, omnichannel.ResumeBotRequest{
			OrganizationID: p.OrganizationID,
			Channel:        row.Channel,
			ExternalChatID: row.ExternalChatID,
			OperatorID:     FormatUUID(p.UserID),
			OperatorName:   operatorName,
			Reason:         reason,
		})
		if err != nil {
			return ReleaseDialogResult{}, err
		}
		botPaused = resumeResp.BotPaused
	}

	previousState := row.State
	var (
		updatedRow  sqlc.GetDialogWithContactByIDRow
		updatedLead *sqlc.Lead
	)

	err = s.txRunner.RunInTx(ctx, func(tx DialogStore) error {
		if _, err := tx.UpdateDialogState(ctx, sqlc.UpdateDialogStateParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
			State:          targetState,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("update dialog state on release: %w", err)
		}

		if row.LeadID.Valid {
			lead, err := tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{
				ID:             row.LeadID,
				OrganizationID: p.OrganizationID,
			})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("touch lead on release: %w", err)
			}
			if err == nil {
				updatedLead = &lead
				meta, _ := json.Marshal(map[string]any{
					"dialog_id":        FormatUUID(dialogID),
					"channel":          row.Channel,
					"external_chat_id": row.ExternalChatID,
					"action":           action,
					"previous_state":   previousState,
					"state":            targetState,
				})
				var body string
				if action == DialogReleaseActionBot {
					body = fmt.Sprintf("Оператор %s вернул диалог AI-боту (%s → %s).", operatorName, previousState, targetState)
				} else {
					body = fmt.Sprintf("Оператор %s закрыл диалог (%s → %s).", operatorName, previousState, targetState)
				}
				if reason != "" {
					body = body + " " + reason
				}
				if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
					ID:             row.LeadID,
					OrganizationID: p.OrganizationID,
					ActorType:      ActorTypeOperator,
					ActorID:        p.UserID,
					Kind:           eventKind,
					Body:           body,
					Metadata:       meta,
				}); err != nil {
					return fmt.Errorf("create lead event on release: %w", err)
				}
			}
		}

		refreshed, err := tx.GetDialogWithContactByID(ctx, sqlc.GetDialogWithContactByIDParams{
			ID:             dialogID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("reload dialog after release: %w", err)
		}
		updatedRow = refreshed
		return nil
	})
	if err != nil {
		return ReleaseDialogResult{}, err
	}

	dto := mapDialogRowToDTO(dialogGetRowFields(updatedRow), false)

	s.publishDialogStateChanged(ctx, dto, previousState)
	if updatedLead != nil {
		s.publishLeadUpdated(ctx, *updatedLead, dto.Contact)
	}

	s.logger.Info("dialog released by operator",
		"organization_id", p.OrganizationID,
		"dialog_id", dto.ID,
		"action", action,
		"previous_state", previousState,
		"state", dto.State,
		"operator_id", FormatUUID(p.UserID),
	)

	return ReleaseDialogResult{
		Dialog:        dto,
		PreviousState: previousState,
		Action:        action,
		BotPaused:     botPaused,
	}, nil
}

func (s *DialogService) resolveReadableOrgs(ctx context.Context, p Principal, requestedOrgID string) ([]string, bool, error) {
	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		if strings.TrimSpace(p.OrganizationID) == "" {
			return nil, false, ErrUnauthorized
		}
		return []string{p.OrganizationID}, false, nil

	case RoleTopMDSupport:
		targetOrg := strings.TrimSpace(requestedOrgID)
		if targetOrg != "" {
			org, err := s.store.GetOrganizationByID(ctx, targetOrg)
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, true, ErrNotFound
				}
				return nil, true, fmt.Errorf("get organization for support dialogs: %w", err)
			}
			if !ParseOrganizationSettings(org.Settings).SupportAccess {
				return nil, true, ErrSupportAccessDisabled
			}
			return []string{org.ID}, true, nil
		}

		orgs, err := s.store.ListOrganizations(ctx)
		if err != nil {
			return nil, true, fmt.Errorf("list organizations for support dialogs: %w", err)
		}
		allowed := make([]string, 0, len(orgs))
		for _, org := range orgs {
			if ParseOrganizationSettings(org.Settings).SupportAccess {
				allowed = append(allowed, org.ID)
			}
		}
		return allowed, true, nil

	default:
		return nil, false, ErrForbidden
	}
}

func (s *DialogService) resolveOperatorName(ctx context.Context, p Principal) string {
	if p.UserID.Valid {
		user, err := s.store.GetUserByID(ctx, sqlc.GetUserByIDParams{
			ID:             p.UserID,
			OrganizationID: p.OrganizationID,
		})
		if err == nil && strings.TrimSpace(user.FullName) != "" {
			return user.FullName
		}
	}
	return "Оператор"
}

func (s *DialogService) publishDialogStateChanged(ctx context.Context, d DialogItemDTO, previousState string) {
	if s.publisher == nil {
		return
	}
	_ = s.publisher.PublishEvent(ctx, d.OrganizationID, EventDialogStateChanged, DialogStateRealtimePayload{
		DialogID:       d.ID,
		LeadID:         d.LeadID,
		LeadCode:       d.LeadCode,
		Channel:        d.Channel,
		ExternalChatID: d.ExternalChatID,
		PreviousState:  previousState,
		State:          d.State,
		ContactName:    d.Contact.DisplayName,
	})
}

func (s *DialogService) publishDialogMessage(ctx context.Context, d DialogItemDTO, m DialogMessageDTO) {
	if s.publisher == nil {
		return
	}
	_ = s.publisher.PublishEvent(ctx, d.OrganizationID, EventDialogMessage, DialogMessageRealtimePayload{
		DialogID:       d.ID,
		LeadID:         d.LeadID,
		LeadCode:       d.LeadCode,
		Channel:        d.Channel,
		ExternalChatID: d.ExternalChatID,
		State:          d.State,
		MessageID:      m.ID,
		SenderType:     m.SenderType,
		Body:           m.Body,
		ContactName:    d.Contact.DisplayName,
		ContactPhone:   d.Contact.Phone,
		ContactIG:      d.Contact.IGUsername,
	})
}

func (s *DialogService) publishLeadUpdated(ctx context.Context, l sqlc.Lead, c ContactDTO) {
	if s.publisher == nil {
		return
	}
	leadDTO := LeadDTO{
		ID:             FormatUUID(l.ID),
		Code:           l.Code,
		OrganizationID: l.OrganizationID,
		ProjectID:      FormatUUID(l.ProjectID),
		ContactID:      FormatUUID(l.ContactID),
		Channel:        l.Channel,
		LeadType:       l.LeadType,
		Status:         l.Status,
		Need:           l.Need,
		AISummary:      l.AiSummary,
		AmountKZT:      l.AmountKzt,
		AssigneeID:     FormatUUID(l.AssigneeID),
		AssigneeLabel:  l.AssigneeLabel,
		ExternalRef:    l.ExternalRef,
		Contact:        c,
	}
	_ = s.publisher.PublishEvent(ctx, l.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(leadDTO, false))
}

func normalizeDialogChannelFilter(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "all":
		return "", nil
	case LeadChannelVoice, LeadChannelWA, LeadChannelIG:
		return v, nil
	default:
		return "", fmt.Errorf("%w: invalid dialog channel %q", ErrBadRequest, raw)
	}
}

func normalizeDialogStateFilter(raw string) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "", "all":
		return "", nil
	case DialogStateBot, DialogStateNeedOperator, DialogStateNightCallback, DialogStateClosedByBot, DialogStateClosed:
		return v, nil
	default:
		return "", fmt.Errorf("%w: invalid dialog status %q", ErrBadRequest, raw)
	}
}

func computeDialogCounts(items []DialogItemDTO) DialogCounts {
	counts := DialogCounts{Total: len(items)}
	for _, d := range items {
		switch d.State {
		case DialogStateBot:
			counts.Bot++
		case DialogStateNeedOperator:
			counts.NeedOperator++
		case DialogStateNightCallback:
			counts.NightCallback++
		case DialogStateClosedByBot:
			counts.ClosedByBot++
		case DialogStateClosed:
			counts.Closed++
		}
	}
	return counts
}

type dialogJoinFields struct {
	ID                 pgtype.UUID
	OrganizationID     string
	ContactID          pgtype.UUID
	LeadID             pgtype.UUID
	Channel            string
	ExternalChatID     string
	State              string
	LastMessage        string
	LastMessageAt      pgtype.Timestamptz
	ContactDisplayName string
	ContactPhone       *string
	ContactIgUsername  *string
	ContactLanguage    string
	ContactLastFilial  *string
	ContactCreatedAt   pgtype.Timestamptz
	LeadCode           *string
	LeadStatus         *string
	LeadNeed           *string
}

func dialogRowFields(r sqlc.ListDialogsWithContactFilteredRow) dialogJoinFields {
	return dialogJoinFields{
		ID:                 r.ID,
		OrganizationID:     r.OrganizationID,
		ContactID:          r.ContactID,
		LeadID:             r.LeadID,
		Channel:            r.Channel,
		ExternalChatID:     r.ExternalChatID,
		State:              r.State,
		LastMessage:        r.LastMessage,
		LastMessageAt:      r.LastMessageAt,
		ContactDisplayName: r.ContactDisplayName,
		ContactPhone:       r.ContactPhone,
		ContactIgUsername:  r.ContactIgUsername,
		ContactLanguage:    r.ContactLanguage,
		ContactLastFilial:  r.ContactLastFilial,
		ContactCreatedAt:   r.ContactCreatedAt,
		LeadCode:           r.LeadCode,
		LeadStatus:         r.LeadStatus,
		LeadNeed:           r.LeadNeed,
	}
}

func dialogGetRowFields(r sqlc.GetDialogWithContactByIDRow) dialogJoinFields {
	return dialogJoinFields{
		ID:                 r.ID,
		OrganizationID:     r.OrganizationID,
		ContactID:          r.ContactID,
		LeadID:             r.LeadID,
		Channel:            r.Channel,
		ExternalChatID:     r.ExternalChatID,
		State:              r.State,
		LastMessage:        r.LastMessage,
		LastMessageAt:      r.LastMessageAt,
		ContactDisplayName: r.ContactDisplayName,
		ContactPhone:       r.ContactPhone,
		ContactIgUsername:  r.ContactIgUsername,
		ContactLanguage:    r.ContactLanguage,
		ContactLastFilial:  r.ContactLastFilial,
		ContactCreatedAt:   r.ContactCreatedAt,
		LeadCode:           r.LeadCode,
		LeadStatus:         r.LeadStatus,
		LeadNeed:           r.LeadNeed,
	}
}

func mapDialogRowToDTO(r dialogJoinFields, maskPII bool) DialogItemDTO {
	rawContact := sqlc.Contact{
		ID:             r.ContactID,
		OrganizationID: r.OrganizationID,
		DisplayName:    r.ContactDisplayName,
		Phone:          r.ContactPhone,
		IgUsername:     r.ContactIgUsername,
		Language:       r.ContactLanguage,
		LastFilial:     r.ContactLastFilial,
		CreatedAt:      r.ContactCreatedAt,
	}

	contactDTO := ToContactDTO(rawContact, maskPII)
	externalChatID := r.ExternalChatID
	lastMessage := r.LastMessage
	leadCode := derefString(r.LeadCode)
	leadStatus := derefString(r.LeadStatus)
	leadNeed := derefString(r.LeadNeed)

	if maskPII {
		rawChatID := strings.TrimSpace(r.ExternalChatID)
		externalChatID = MaskExternalChatID(r.Channel)
		lastMessage = redactContactPIIFromText(lastMessage, rawContact)
		leadNeed = redactContactPIIFromText(leadNeed, rawContact)
		if len([]rune(rawChatID)) >= 3 {
			lastMessage = replaceCaseInsensitive(lastMessage, rawChatID, externalChatID)
			leadNeed = replaceCaseInsensitive(leadNeed, rawChatID, externalChatID)
		}
	}

	var lastMessageAt time.Time
	if r.LastMessageAt.Valid {
		lastMessageAt = r.LastMessageAt.Time.UTC()
	}

	return DialogItemDTO{
		ID:             FormatUUID(r.ID),
		OrganizationID: r.OrganizationID,
		ContactID:      FormatUUID(r.ContactID),
		LeadID:         FormatUUID(r.LeadID),
		LeadCode:       leadCode,
		LeadStatus:     leadStatus,
		LeadNeed:       leadNeed,
		Channel:        r.Channel,
		ExternalChatID: externalChatID,
		State:          r.State,
		LastMessage:    lastMessage,
		LastMessageAt:  lastMessageAt,
		Contact:        contactDTO,
	}
}

func mapDialogMessageToDTO(m sqlc.Message, rawContact sqlc.Contact, channel, rawExternalChatID string, maskPII bool) DialogMessageDTO {
	body := m.Body
	if maskPII {
		body = redactContactPIIFromText(body, rawContact)
		if trimmed := strings.TrimSpace(rawExternalChatID); len([]rune(trimmed)) >= 3 {
			body = replaceCaseInsensitive(body, trimmed, MaskExternalChatID(channel))
		}
	}
	var createdAt time.Time
	if m.CreatedAt.Valid {
		createdAt = m.CreatedAt.Time.UTC()
	}
	return DialogMessageDTO{
		ID:         FormatUUID(m.ID),
		DialogID:   FormatUUID(m.DialogID),
		SenderType: m.SenderType,
		SenderID:   FormatUUID(m.SenderID),
		Body:       body,
		CreatedAt:  createdAt,
	}
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// staffNames maps user id → full name for the organization (staff names are not patient PII).
// Best effort: a lookup failure only loses the names, never the messages.
func (s *DialogService) staffNames(ctx context.Context, orgID string) map[string]string {
	rows, err := s.store.ListUserNamesByOrg(ctx, orgID)
	if err != nil {
		s.logger.Warn("list staff names for dialog", "organization_id", orgID, "error", err)
		return nil
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[FormatUUID(r.ID)] = r.FullName
	}
	return out
}
