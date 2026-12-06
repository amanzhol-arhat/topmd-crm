package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Lead status constants matching the database CHECK constraint.
const (
	LeadStatusNew    = "new"
	LeadStatusWork   = "work"
	LeadStatusCB     = "cb"
	LeadStatusDone   = "done"
	LeadStatusNoCall = "nocall"
	LeadStatusRef    = "ref"
)

// Lead channel constants matching the database CHECK constraint.
const (
	LeadChannelVoice = "voice"
	LeadChannelWA    = "wa"
	LeadChannelIG    = "ig"
)

// Lead event actor type constants matching the database CHECK constraint.
const (
	ActorTypeBot      = "bot"
	ActorTypeOperator = "operator"
	ActorTypeSystem   = "system"
)

// DefaultManualLeadType is assigned when a lead is created manually via POST /api/leads.
const DefaultManualLeadType = "Вручную"

// LeadDedupWindow defines the lookback interval for merging repeat requests from the same contact.
const LeadDedupWindow = time.Hour

// LeadStore is the minimal sqlc persistence contract required by LeadService.
type LeadStore interface {
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	GetContactByID(ctx context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error)
	UpsertContactByPhone(ctx context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error)
	UpsertContactByIGUsername(ctx context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error)
	CreateContact(ctx context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error)
	GetLeadByID(ctx context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error)
	GetLeadByCode(ctx context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error)
	GetLeadWithContactByID(ctx context.Context, arg sqlc.GetLeadWithContactByIDParams) (sqlc.GetLeadWithContactByIDRow, error)
	ListLeadsWithContactFiltered(ctx context.Context, arg sqlc.ListLeadsWithContactFilteredParams) ([]sqlc.ListLeadsWithContactFilteredRow, error)
	AggregateLeadsFiltered(ctx context.Context, arg sqlc.AggregateLeadsFilteredParams) ([]sqlc.AggregateLeadsFilteredRow, error)
	FindRecentActiveLeadByContact(ctx context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error)
	LockLeadOrgSequence(ctx context.Context, organizationID string) error
	NextLeadCodeNumber(ctx context.Context, organizationID string) (int32, error)
	CreateLead(ctx context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error)
	UpdateLead(ctx context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error)
	TouchLeadUpdatedAt(ctx context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error)
	ListLeadEventsByLead(ctx context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error)
	CreateLeadEvent(ctx context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error)
	ListContactPreviousNamesByOrg(ctx context.Context, organizationID string) ([]sqlc.ListContactPreviousNamesByOrgRow, error)
	// CRM-19: callback, refusal reason, auto-task, actor names and lead from dialog.
	UpdateLeadCallbackAt(ctx context.Context, arg sqlc.UpdateLeadCallbackAtParams) (sqlc.Lead, error)
	UpdateLeadRefusalReason(ctx context.Context, arg sqlc.UpdateLeadRefusalReasonParams) (sqlc.Lead, error)
	CreateTask(ctx context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error)
	RescheduleOpenLeadTask(ctx context.Context, arg sqlc.RescheduleOpenLeadTaskParams) (int64, error)
	GetDialogByID(ctx context.Context, arg sqlc.GetDialogByIDParams) (sqlc.Dialog, error)
	LinkDialogLead(ctx context.Context, arg sqlc.LinkDialogLeadParams) (int64, error)
}

// LeadTxRunner executes a callback inside a database transaction with a tx-bound LeadStore.
type LeadTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore LeadStore) error) error
}

// PgxLeadTxRunner implements LeadTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxLeadTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxLeadTxRunner builds a LeadTxRunner backed by a pgxpool.Pool.
func NewPgxLeadTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxLeadTxRunner {
	return &PgxLeadTxRunner{pool: pool, queries: queries}
}

// RunInTx starts a pgx.Tx, runs fn with queries bound to the transaction, and commits or rolls back.
func (r *PgxLeadTxRunner) RunInTx(ctx context.Context, fn func(txStore LeadStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("lead tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin lead tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit lead tx: %w", err)
	}
	return nil
}

// LeadDTO is the API representation of a lead with its embedded contact.
type LeadDTO struct {
	ID             string     `json:"id"`
	Code           string     `json:"code"`
	OrganizationID string     `json:"organization_id"`
	ProjectID      string     `json:"project_id,omitempty"`
	ContactID      string     `json:"contact_id"`
	Channel        string     `json:"channel"`
	LeadType       string     `json:"lead_type"`
	Status         string     `json:"status"`
	Need           string     `json:"need"`
	AISummary      string     `json:"ai_summary"`
	AmountKZT      int32      `json:"amount_kzt"`
	AssigneeID     string     `json:"assignee_id,omitempty"`
	AssigneeLabel  string     `json:"assignee_label"`
	ExternalRef    *string    `json:"external_ref,omitempty"`
	CallbackAt     *time.Time `json:"callback_at"`
	RefusalReason  *string    `json:"refusal_reason"`
	Contact        ContactDTO `json:"contact"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// LeadEventDTO is the API representation of a timeline entry from lead_events.
type LeadEventDTO struct {
	ID        string          `json:"id"`
	LeadID    string          `json:"lead_id"`
	ActorType string          `json:"actor_type"`
	ActorID   string          `json:"actor_id,omitempty"`
	ActorName string          `json:"actor_name,omitempty"`
	Kind      string          `json:"kind"`
	Body      string          `json:"body"`
	Metadata  json.RawMessage `json:"metadata"`
	CreatedAt time.Time       `json:"created_at"`
}

// LeadDetailDTO is returned for GET /api/leads/{id}, PATCH, and quick actions.
type LeadDetailDTO struct {
	LeadDTO
	Timeline []LeadEventDTO `json:"timeline"`
}

// CreateLeadResult is returned by POST /api/leads and indicates whether a repeat request was merged.
type CreateLeadResult struct {
	LeadDetailDTO
	Deduplicated bool `json:"deduplicated"`
}

// LeadStatusAggregate holds count and sum for a single Kanban status column.
type LeadStatusAggregate struct {
	Count     int   `json:"count"`
	AmountKZT int64 `json:"amount_kzt"`
}

// LeadAggregates holds summary counters for the filtered leads list.
type LeadAggregates struct {
	TotalCount     int                            `json:"total_count"`
	InWorkCount    int                            `json:"in_work_count"`
	InWorkAmountKZ int64                          `json:"in_work_amount_kzt"`
	ByStatus       map[string]LeadStatusAggregate `json:"by_status"`
}

// LeadListResult is returned by GET /api/leads.
type LeadListResult struct {
	Items      []LeadDTO      `json:"items"`
	Aggregates LeadAggregates `json:"aggregates"`
	Page       PageMeta       `json:"page"`
}

// ListLeadsFilter specifies filtering, sorting, and pagination criteria for GET /api/leads.
type ListLeadsFilter struct {
	Channel        string
	Status         string
	Query          string
	RequestedOrgID string
	// Assignee: "" — все, "me" — текущий пользователь, "none" — без ответственного, иначе UUID сотрудника.
	Assignee string
	// Sort: "" / "new" | "old" | "updated" | "amount" | "callback".
	Sort     string
	Limit    int
	HasLimit bool
	Offset   int
}

// CreateLeadInput specifies payload fields for creating (or deduplicating) a lead.
type CreateLeadInput struct {
	ContactID   string
	DisplayName string
	Phone       *string
	IGUsername  *string
	Language    string
	LastFilial  *string
	ProjectID   string
	Channel     string
	LeadType    string
	Status      string
	Need        string
	AISummary   string
	AmountKZT   int32
	ExternalRef *string
}

// UpdateLeadInput specifies partial fields for PATCH /api/leads/{id}.
type UpdateLeadInput struct {
	Status        *string
	Need          *string
	AISummary     *string
	AmountKZT     *int32
	AssigneeID    *string
	AssigneeLabel *string
	ExternalRef   *string
	// RefusalReason is applied when the lead is (or becomes) «Отказ»: spam, duplicate, changed_mind, other.
	RefusalReason *string
}

// QuickActionInput holds optional fields for /done and /nocall quick actions.
type QuickActionInput struct {
	Note        string
	ExternalRef *string
	AmountKZT   *int32
}

// LeadService implements lead CRUD, filtering, aggregates, transactional timeline events,
// 1-hour duplicate merging, RBAC, and PII masking.
type LeadService struct {
	store     LeadStore
	txRunner  LeadTxRunner
	logger    *slog.Logger
	publisher EventPublisher
	now       func() time.Time
}

// NewLeadService creates a LeadService.
func NewLeadService(store LeadStore, txRunner LeadTxRunner, logger *slog.Logger) *LeadService {
	if logger == nil {
		logger = slog.Default()
	}
	return &LeadService{
		store:    store,
		txRunner: txRunner,
		logger:   logger,
		now:      func() time.Time { return time.Now().UTC() },
	}
}

// SetPublisher attaches an optional realtime EventPublisher for lead.created/lead.updated events.
func (s *LeadService) SetPublisher(pub EventPublisher) {
	if s != nil {
		s.publisher = pub
	}
}

// IsValidLeadStatus reports whether status is one of the 6 allowed lead stages.
func IsValidLeadStatus(status string) bool {
	switch status {
	case LeadStatusNew, LeadStatusWork, LeadStatusCB, LeadStatusDone, LeadStatusNoCall, LeadStatusRef:
		return true
	default:
		return false
	}
}

// IsActiveLeadStatus reports whether status counts as "in work" (new, work, cb).
func IsActiveLeadStatus(status string) bool {
	switch status {
	case LeadStatusNew, LeadStatusWork, LeadStatusCB:
		return true
	default:
		return false
	}
}

// IsValidLeadChannel reports whether channel is one of voice, wa, ig.
func IsValidLeadChannel(channel string) bool {
	switch channel {
	case LeadChannelVoice, LeadChannelWA, LeadChannelIG:
		return true
	default:
		return false
	}
}

// LeadStatusLabel returns the Russian display label for a lead stage.
func LeadStatusLabel(status string) string {
	switch status {
	case LeadStatusNew:
		return "Новая"
	case LeadStatusWork:
		return "В работе"
	case LeadStatusCB:
		return "Перезвон"
	case LeadStatusDone:
		return "Записан"
	case LeadStatusNoCall:
		return "Не дозвонились"
	case LeadStatusRef:
		return "Отказ"
	default:
		return status
	}
}

// NormalizePhone normalizes Kazakhstani/international phone strings for consistent contact upsert & dedup.
func NormalizePhone(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	hasPlus := strings.HasPrefix(trimmed, "+")
	digits := make([]rune, 0, len(trimmed))
	for _, r := range trimmed {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) == 0 {
		return ""
	}
	d := string(digits)
	switch {
	case len(d) == 11 && (d[0] == '8' || d[0] == '7'):
		return "+7" + d[1:]
	case len(d) == 10 && !hasPlus:
		return "+7" + d
	case hasPlus:
		return "+" + d
	default:
		return "+" + d
	}
}

// NormalizeIGUsername ensures an Instagram handle is lowercased with a leading '@'.
func NormalizeIGUsername(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	trimmed = strings.TrimPrefix(trimmed, "@")
	if trimmed == "" {
		return ""
	}
	return "@" + strings.ToLower(trimmed)
}

// ListLeads returns filtered leads and aggregates visible to principal.
// - clinic_operator / clinic_admin: strictly principal.OrganizationID, unmasked, full search.
// - topmd_support: only clinics with support_access=true, strictly PII masked, non-PII search.
// - topmd_team: forbidden.
func (s *LeadService) ListLeads(ctx context.Context, p Principal, filter ListLeadsFilter) (LeadListResult, error) {
	if s.store == nil {
		return LeadListResult{}, ErrUnauthorized
	}

	channel := strings.ToLower(strings.TrimSpace(filter.Channel))
	if channel == "all" {
		channel = ""
	}
	if channel != "" && !IsValidLeadChannel(channel) {
		return LeadListResult{}, fmt.Errorf("%w: invalid channel", ErrBadRequest)
	}

	status := strings.ToLower(strings.TrimSpace(filter.Status))
	if status == "all" {
		status = ""
	}
	if status != "" && !IsValidLeadStatus(status) {
		return LeadListResult{}, fmt.Errorf("%w: invalid status", ErrBadRequest)
	}

	query := strings.TrimSpace(filter.Query)

	sortOrder, err := normalizeLeadSortOrder(filter.Sort)
	if err != nil {
		return LeadListResult{}, err
	}

	limit, offset, err := NormalizePageParams(filter.Limit, filter.Offset, filter.HasLimit)
	if err != nil {
		return LeadListResult{}, err
	}

	assigneeFilter := strings.ToLower(strings.TrimSpace(filter.Assignee))
	switch assigneeFilter {
	case "", "none":
	case "me":
		if !p.UserID.Valid {
			return LeadListResult{}, fmt.Errorf("%w: assignee=me requires a user", ErrBadRequest)
		}
		assigneeFilter = FormatUUID(p.UserID)
	default:
		parsed, err := ParseUUID(assigneeFilter)
		if err != nil {
			return LeadListResult{}, fmt.Errorf("%w: invalid assignee", ErrBadRequest)
		}
		assigneeFilter = FormatUUID(parsed)
	}

	var (
		orgIDs    []string
		masked    bool
		searchPII bool
	)

	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		orgIDs = []string{p.OrganizationID}
		masked = false
		searchPII = true
	case RoleTopMDSupport:
		orgIDs, err = s.resolveSupportOrgs(ctx, filter.RequestedOrgID)
		if err != nil {
			return LeadListResult{}, err
		}
		masked = true
		searchPII = false
	default:
		return LeadListResult{}, ErrForbidden
	}

	agg := newEmptyLeadAggregates()
	for _, orgID := range orgIDs {
		aggRows, err := s.store.AggregateLeadsFiltered(ctx, sqlc.AggregateLeadsFilteredParams{
			OrganizationID: orgID,
			Channel:        channel,
			Status:         status,
			AssigneeFilter: assigneeFilter,
			Query:          query,
			SearchPii:      searchPII,
		})
		if err != nil {
			return LeadListResult{}, fmt.Errorf("aggregate leads for org %s: %w", orgID, err)
		}
		mergeLeadAggregateRows(&agg, aggRows)
	}

	multiOrg := len(orgIDs) > 1
	rowLimit := int32(limit)
	rowOffset := int32(offset)
	if multiOrg {
		rowLimit = MultiOrgFetchLimit(limit, offset)
		rowOffset = 0
	}

	items := make([]LeadDTO, 0)
	if offset < agg.TotalCount {
		for _, orgID := range orgIDs {
			rows, err := s.store.ListLeadsWithContactFiltered(ctx, sqlc.ListLeadsWithContactFilteredParams{
				OrganizationID: orgID,
				Channel:        channel,
				Status:         status,
				Query:          query,
				SearchPii:      searchPII,
				AssigneeFilter: assigneeFilter,
				SortOrder:      sortOrder,
				RowLimit:       rowLimit,
				RowOffset:      rowOffset,
			})
			if err != nil {
				return LeadListResult{}, fmt.Errorf("list leads for org %s: %w", orgID, err)
			}
			var aliases contactNameAliases
			if masked && len(rows) > 0 {
				if aliases, err = loadContactNameAliases(ctx, s.store, orgID); err != nil {
					return LeadListResult{}, err
				}
			}
			for _, r := range rows {
				dto := leadRowToDTO(r, masked)
				if masked {
					aliases.redactLead(&dto, r.ContactID, r.ContactPhone)
				}
				items = append(items, dto)
			}
		}

		if multiOrg {
			sort.Slice(items, func(i, j int) bool {
				return leadSortLess(items[i], items[j], sortOrder)
			})
			if offset >= len(items) {
				items = []LeadDTO{}
			} else {
				end := offset + limit
				if end > len(items) {
					end = len(items)
				}
				items = items[offset:end]
			}
		}
	}

	return LeadListResult{
		Items:      items,
		Aggregates: agg,
		Page:       BuildPageMeta(limit, offset, agg.TotalCount, len(items)),
	}, nil
}

// GetLead returns a single lead with its contact, AI summary, and sorted timeline.
// GetLeadByRef resolves a lead by UUID or by its human-readable code (e.g. "L-1041")
// so that deep links like /leads/L-1041 work. Codes are unique only within an
// organization, so the lookup is always scoped to the caller's tenant(s); a lead of
// another clinic resolves to ErrNotFound, exactly like the UUID path.
func (s *LeadService) GetLeadByRef(ctx context.Context, p Principal, ref string, requestedOrgID string) (LeadDetailDTO, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return LeadDetailDTO{}, fmt.Errorf("%w: empty lead reference", ErrBadRequest)
	}
	if leadID, err := ParseUUID(ref); err == nil {
		return s.GetLead(ctx, p, leadID, requestedOrgID)
	}
	if s.store == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}

	code := strings.ToUpper(ref)
	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		lead, err := s.store.GetLeadByCode(ctx, sqlc.GetLeadByCodeParams{
			OrganizationID: p.OrganizationID,
			Code:           code,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return LeadDetailDTO{}, ErrNotFound
			}
			return LeadDetailDTO{}, fmt.Errorf("get lead by code: %w", err)
		}
		return s.GetLead(ctx, p, lead.ID, requestedOrgID)

	case RoleTopMDSupport:
		orgIDs, err := s.resolveSupportOrgs(ctx, requestedOrgID)
		if err != nil {
			return LeadDetailDTO{}, err
		}
		for _, orgID := range orgIDs {
			lead, err := s.store.GetLeadByCode(ctx, sqlc.GetLeadByCodeParams{
				OrganizationID: orgID,
				Code:           code,
			})
			if err == nil {
				return s.GetLead(ctx, p, lead.ID, orgID)
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return LeadDetailDTO{}, fmt.Errorf("get support lead by code: %w", err)
			}
		}
		return LeadDetailDTO{}, ErrNotFound

	default:
		return LeadDetailDTO{}, ErrForbidden
	}
}

func (s *LeadService) GetLead(ctx context.Context, p Principal, leadID pgtype.UUID, requestedOrgID string) (LeadDetailDTO, error) {
	if s.store == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}

	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		row, err := s.store.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return LeadDetailDTO{}, ErrNotFound
			}
			return LeadDetailDTO{}, fmt.Errorf("get lead by id: %w", err)
		}
		events, err := s.store.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         row.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return LeadDetailDTO{}, fmt.Errorf("list lead events: %w", err)
		}
		detail := LeadDetailDTO{
			LeadDTO:  leadDetailRowToDTO(row, false),
			Timeline: toLeadEventDTOs(events),
		}
		return detail, nil

	case RoleTopMDSupport:
		orgIDs, err := s.resolveSupportOrgs(ctx, requestedOrgID)
		if err != nil {
			return LeadDetailDTO{}, err
		}
		for _, orgID := range orgIDs {
			row, err := s.store.GetLeadWithContactByID(ctx, sqlc.GetLeadWithContactByIDParams{
				ID:             leadID,
				OrganizationID: orgID,
			})
			if err == nil {
				events, evErr := s.store.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
					LeadID:         row.ID,
					OrganizationID: orgID,
				})
				if evErr != nil {
					return LeadDetailDTO{}, fmt.Errorf("list support lead events: %w", evErr)
				}
				aliases, aliasErr := loadContactNameAliases(ctx, s.store, orgID)
				if aliasErr != nil {
					return LeadDetailDTO{}, aliasErr
				}
				dto := leadDetailRowToDTO(row, true)
				aliases.redactLead(&dto, row.ContactID, row.ContactPhone)
				timeline := toLeadEventDTOsMasked(events, contactFromDetailRow(row), true)
				for i := range timeline {
					timeline[i].Body = aliases.text(row.ContactID, row.ContactPhone, timeline[i].Body)
					timeline[i].Metadata = aliases.metadata(row.ContactID, row.ContactPhone, timeline[i].Metadata)
				}
				return LeadDetailDTO{
					LeadDTO:  dto,
					Timeline: timeline,
				}, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return LeadDetailDTO{}, fmt.Errorf("get support lead: %w", err)
			}
		}
		return LeadDetailDTO{}, ErrNotFound

	default:
		return LeadDetailDTO{}, ErrForbidden
	}
}

// CreateLead creates a manual lead for the caller's clinic (or merges into an active lead < 1 hour old).
// Strictly enforces RBAC: only clinic_operator and clinic_admin may create leads, strictly in p.OrganizationID.
func (s *LeadService) CreateLead(ctx context.Context, p Principal, input CreateLeadInput) (CreateLeadResult, error) {
	if s.store == nil || s.txRunner == nil {
		return CreateLeadResult{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return CreateLeadResult{}, ErrForbidden
	}

	if strings.TrimSpace(input.LeadType) == "" {
		input.LeadType = DefaultManualLeadType
	}
	return s.IngestLead(ctx, p.OrganizationID, ActorTypeOperator, p.UserID, input)
}

// IngestLead creates or deduplicates a lead within a single transaction.
// Shared between manual API creation (POST /api/leads) and incoming webhooks (omnichannel, telephony).
func (s *LeadService) IngestLead(
	ctx context.Context,
	orgID string,
	actorType string,
	actorID pgtype.UUID,
	input CreateLeadInput,
) (CreateLeadResult, error) {
	if s.store == nil || s.txRunner == nil {
		return CreateLeadResult{}, ErrUnauthorized
	}
	if strings.TrimSpace(orgID) == "" {
		return CreateLeadResult{}, fmt.Errorf("%w: organization_id is required", ErrBadRequest)
	}

	channel := strings.ToLower(strings.TrimSpace(input.Channel))
	if !IsValidLeadChannel(channel) {
		return CreateLeadResult{}, fmt.Errorf("%w: invalid channel", ErrBadRequest)
	}

	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = LeadStatusNew
	}
	if !IsValidLeadStatus(status) {
		return CreateLeadResult{}, fmt.Errorf("%w: invalid status", ErrBadRequest)
	}

	if input.AmountKZT < 0 {
		return CreateLeadResult{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
	}

	leadType := strings.TrimSpace(input.LeadType)
	if leadType == "" {
		leadType = DefaultManualLeadType
	}
	need := strings.TrimSpace(input.Need)
	aiSummary := strings.TrimSpace(input.AISummary)

	var projectUUID pgtype.UUID
	if trimmedProj := strings.TrimSpace(input.ProjectID); trimmedProj != "" {
		parsed, err := ParseUUID(trimmedProj)
		if err != nil {
			return CreateLeadResult{}, err
		}
		projectUUID = parsed
	}

	var explicitContactUUID pgtype.UUID
	if trimmedCID := strings.TrimSpace(input.ContactID); trimmedCID != "" {
		parsed, err := ParseUUID(trimmedCID)
		if err != nil {
			return CreateLeadResult{}, err
		}
		explicitContactUUID = parsed
	}

	var normPhone *string
	if input.Phone != nil {
		if normalized := NormalizePhone(*input.Phone); normalized != "" {
			normPhone = &normalized
		}
	}
	var normIG *string
	if input.IGUsername != nil {
		if normalized := NormalizeIGUsername(*input.IGUsername); normalized != "" {
			normIG = &normalized
		}
	}
	displayName := strings.TrimSpace(input.DisplayName)
	if !explicitContactUUID.Valid && normPhone == nil && normIG == nil && displayName == "" {
		return CreateLeadResult{}, fmt.Errorf("%w: contact_id, phone, ig_username, or display_name is required", ErrBadRequest)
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

	var extRef *string
	if input.ExternalRef != nil {
		if trimmed := strings.TrimSpace(*input.ExternalRef); trimmed != "" {
			extRef = &trimmed
		}
	}

	var result CreateLeadResult
	err := s.txRunner.RunInTx(ctx, func(tx LeadStore) error {
		// Serialize code generation and duplicate lookup per organization inside the transaction.
		if err := tx.LockLeadOrgSequence(ctx, orgID); err != nil {
			return fmt.Errorf("lock lead sequence: %w", err)
		}

		contact, err := resolveOrUpsertContact(ctx, tx, orgID, explicitContactUUID, displayName, normPhone, normIG, language, lastFilial)
		if err != nil {
			return err
		}

		// 1-hour deduplication: if the same contact already has an active lead (new/work/cb)
		// created less than 60 minutes ago, append a timeline event instead of creating a duplicate.
		cutoff := pgtype.Timestamptz{
			Time:  s.now().Add(-LeadDedupWindow),
			Valid: true,
		}
		existingLead, err := tx.FindRecentActiveLeadByContact(ctx, sqlc.FindRecentActiveLeadByContactParams{
			OrganizationID: orgID,
			ContactID:      contact.ID,
			CreatedAt:      cutoff,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find recent active lead: %w", err)
		}

		if err == nil {
			touched, err := tx.TouchLeadUpdatedAt(ctx, sqlc.TouchLeadUpdatedAtParams{
				ID:             existingLead.ID,
				OrganizationID: orgID,
			})
			if err != nil {
				return fmt.Errorf("touch deduplicated lead: %w", err)
			}

			body := fmt.Sprintf("Повторное обращение (%s, канал: %s)", leadType, channel)
			if need != "" {
				body = fmt.Sprintf("%s: %s", body, need)
			}
			metaBytes, _ := json.Marshal(map[string]any{
				"deduplicated": true,
				"channel":      channel,
				"lead_type":    leadType,
				"need":         need,
				"amount_kzt":   input.AmountKZT,
			})
			if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
				ID:             touched.ID,
				OrganizationID: orgID,
				ActorType:      actorType,
				ActorID:        actorID,
				Kind:           "Повторное обращение (склейка)",
				Body:           body,
				Metadata:       metaBytes,
			}); err != nil {
				return fmt.Errorf("create dedup lead event: %w", err)
			}

			events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
				LeadID:         touched.ID,
				OrganizationID: orgID,
			})
			if err != nil {
				return fmt.Errorf("list lead events after dedup: %w", err)
			}

			result = CreateLeadResult{
				LeadDetailDTO: LeadDetailDTO{
					LeadDTO:  leadAndContactToDTO(touched, contact, false),
					Timeline: toLeadEventDTOs(events),
				},
				Deduplicated: true,
			}
			return nil
		}

		// No active duplicate within 1 hour: generate next L-XXXX code and create new lead.
		nextNum, err := tx.NextLeadCodeNumber(ctx, orgID)
		if err != nil {
			return fmt.Errorf("next lead code number: %w", err)
		}
		code := fmt.Sprintf("L-%d", nextNum)

		var (
			assigneeID    pgtype.UUID
			assigneeLabel string
		)
		if actorType == ActorTypeBot {
			assigneeLabel = "Бот"
		}

		created, err := tx.CreateLead(ctx, sqlc.CreateLeadParams{
			Code:           code,
			OrganizationID: orgID,
			ProjectID:      projectUUID,
			ContactID:      contact.ID,
			Channel:        channel,
			LeadType:       leadType,
			Status:         status,
			Need:           need,
			AiSummary:      aiSummary,
			AmountKzt:      input.AmountKZT,
			AssigneeID:     assigneeID,
			AssigneeLabel:  assigneeLabel,
			ExternalRef:    extRef,
		})
		if err != nil {
			return fmt.Errorf("create lead: %w", err)
		}

		body := fmt.Sprintf("Создана заявка %s (%s)", created.Code, leadType)
		if need != "" {
			body = fmt.Sprintf("%s: %s", body, need)
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"channel":    channel,
			"lead_type":  leadType,
			"status":     status,
			"amount_kzt": input.AmountKZT,
		})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             created.ID,
			OrganizationID: orgID,
			ActorType:      actorType,
			ActorID:        actorID,
			Kind:           "Создание заявки",
			Body:           body,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create initial lead event: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         created.ID,
			OrganizationID: orgID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after create: %w", err)
		}

		result = CreateLeadResult{
			LeadDetailDTO: LeadDetailDTO{
				LeadDTO:  leadAndContactToDTO(created, contact, false),
				Timeline: toLeadEventDTOs(events),
			},
			Deduplicated: false,
		}
		return nil
	})
	if err != nil {
		return CreateLeadResult{}, err
	}

	// Log metadata only — never log patient phone, name, or Instagram handle.
	s.logger.Info("lead ingested",
		"lead_id", result.ID,
		"code", result.Code,
		"organization_id", result.OrganizationID,
		"channel", result.Channel,
		"status", result.Status,
		"deduplicated", result.Deduplicated,
	)

	if s.publisher != nil {
		evType := EventLeadCreated
		if result.Deduplicated {
			evType = EventLeadUpdated
		}
		_ = s.publisher.PublishEvent(ctx, result.OrganizationID, evType, buildLeadRealtimePayload(result.LeadDTO, result.Deduplicated))
	}

	return result, nil
}

// UpdateLead partially updates a lead (status, amount_kzt, assignee, need, ai_summary, external_ref)
// inside a pgx.Tx and records a timeline event in lead_events.
func (s *LeadService) UpdateLead(ctx context.Context, p Principal, leadID pgtype.UUID, input UpdateLeadInput) (LeadDetailDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return LeadDetailDTO{}, ErrForbidden
	}

	if input.Status == nil &&
		input.Need == nil &&
		input.AISummary == nil &&
		input.AmountKZT == nil &&
		input.AssigneeID == nil &&
		input.AssigneeLabel == nil &&
		input.ExternalRef == nil &&
		input.RefusalReason == nil {
		return LeadDetailDTO{}, fmt.Errorf("%w: at least one field must be provided", ErrBadRequest)
	}
	if input.RefusalReason != nil {
		normalized := strings.ToLower(strings.TrimSpace(*input.RefusalReason))
		if normalized != "" && !IsValidRefusalReason(normalized) {
			return LeadDetailDTO{}, fmt.Errorf("%w: invalid refusal_reason", ErrBadRequest)
		}
		input.RefusalReason = &normalized
	}

	if input.Status != nil {
		normalized := strings.ToLower(strings.TrimSpace(*input.Status))
		if !IsValidLeadStatus(normalized) {
			return LeadDetailDTO{}, fmt.Errorf("%w: invalid status", ErrBadRequest)
		}
		input.Status = &normalized
	}
	if input.AmountKZT != nil && *input.AmountKZT < 0 {
		return LeadDetailDTO{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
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
			return fmt.Errorf("get lead for update: %w", err)
		}

		nextStatus := current.Status
		if input.Status != nil {
			nextStatus = *input.Status
		}
		nextNeed := current.Need
		if input.Need != nil {
			nextNeed = strings.TrimSpace(*input.Need)
		}
		nextAISummary := current.AiSummary
		if input.AISummary != nil {
			nextAISummary = strings.TrimSpace(*input.AISummary)
		}
		nextAmount := current.AmountKzt
		if input.AmountKZT != nil {
			nextAmount = *input.AmountKZT
		}
		nextExtRef := current.ExternalRef
		if input.ExternalRef != nil {
			trimmed := strings.TrimSpace(*input.ExternalRef)
			if trimmed == "" {
				nextExtRef = nil
			} else {
				nextExtRef = &trimmed
			}
		}

		nextAssigneeID := current.AssigneeID
		nextAssigneeLabel := current.AssigneeLabel
		if input.AssigneeID != nil {
			trimmed := strings.TrimSpace(*input.AssigneeID)
			if trimmed == "" {
				nextAssigneeID = pgtype.UUID{}
				if input.AssigneeLabel == nil {
					nextAssigneeLabel = ""
				}
			} else {
				parsed, err := ParseUUID(trimmed)
				if err != nil {
					return err
				}
				// Ensure the assigned user belongs to the same organization.
				assigneeUser, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
					ID:             parsed,
					OrganizationID: p.OrganizationID,
				})
				if err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return fmt.Errorf("%w: assignee user not found in organization", ErrBadRequest)
					}
					return fmt.Errorf("lookup assignee user: %w", err)
				}
				// CRM-19: only active clinic staff can be responsible for a lead.
				if !assigneeUser.IsActive || !Role(assigneeUser.Role).IsClinic() {
					return fmt.Errorf("%w: assignee must be an active clinic employee", ErrBadRequest)
				}
				nextAssigneeID = assigneeUser.ID
				nextAssigneeLabel = assigneeUser.FullName
			}
		}
		if input.AssigneeLabel != nil {
			nextAssigneeLabel = strings.TrimSpace(*input.AssigneeLabel)
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         nextStatus,
			Need:           nextNeed,
			AiSummary:      nextAISummary,
			AmountKzt:      nextAmount,
			AssigneeID:     nextAssigneeID,
			AssigneeLabel:  nextAssigneeLabel,
			ExternalRef:    nextExtRef,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("update lead: %w", err)
		}

		// CRM-19: refusal reason lives only while the lead is «Отказ»; callback time only while «Перезвонить».
		nextRefusal := current.RefusalReason
		if nextStatus != LeadStatusRef {
			if input.RefusalReason != nil && *input.RefusalReason != "" {
				return fmt.Errorf("%w: refusal_reason is allowed only for status ref", ErrBadRequest)
			}
			nextRefusal = nil
		} else if input.RefusalReason != nil {
			if *input.RefusalReason == "" {
				nextRefusal = nil
			} else {
				reason := *input.RefusalReason
				nextRefusal = &reason
			}
		}
		// UpdateLead SQL already clears callback_at / refusal_reason when the stage leaves «Перезвонить» / «Отказ».
		refusalChanged := ptrString(nextRefusal) != ptrString(current.RefusalReason)
		if nextStatus == LeadStatusRef && ptrString(nextRefusal) != ptrString(updated.RefusalReason) {
			if updated, err = tx.UpdateLeadRefusalReason(ctx, sqlc.UpdateLeadRefusalReasonParams{
				RefusalReason:  nextRefusal,
				ID:             updated.ID,
				OrganizationID: p.OrganizationID,
			}); err != nil {
				return fmt.Errorf("update refusal reason: %w", err)
			}
		}

		statusChanged := nextStatus != current.Status
		assigneeChanged := FormatUUID(nextAssigneeID) != FormatUUID(current.AssigneeID) || nextAssigneeLabel != current.AssigneeLabel
		amountChanged := nextAmount != current.AmountKzt
		needChanged := nextNeed != current.Need

		kind := "Обновление заявки"
		parts := make([]string, 0, 4)
		meta := map[string]any{}

		if statusChanged {
			kind = "Смена этапа"
			parts = append(parts, fmt.Sprintf("Этап: %s → %s", LeadStatusLabel(current.Status), LeadStatusLabel(nextStatus)))
			meta["from_status"] = current.Status
			meta["to_status"] = nextStatus
		}
		if assigneeChanged {
			if !statusChanged {
				kind = "Назначение ответственного"
			}
			parts = append(parts, fmt.Sprintf("Ответственный: %s → %s",
				assigneeLabelOrNone(current.AssigneeLabel), assigneeLabelOrNone(nextAssigneeLabel)))
			meta["assignee_id"] = FormatUUID(nextAssigneeID)
			meta["assignee_label"] = nextAssigneeLabel
			meta["from_assignee_id"] = FormatUUID(current.AssigneeID)
			meta["from_assignee_label"] = current.AssigneeLabel
		}
		if refusalChanged && nextRefusal != nil {
			parts = append(parts, fmt.Sprintf("Причина отказа: %s", RefusalReasonLabel(*nextRefusal)))
			meta["refusal_reason"] = *nextRefusal
		}
		if amountChanged {
			parts = append(parts, fmt.Sprintf("Сумма: %d → %d ₸", current.AmountKzt, nextAmount))
			meta["from_amount_kzt"] = current.AmountKzt
			meta["to_amount_kzt"] = nextAmount
		}
		if needChanged {
			parts = append(parts, "Обновлён запрос пациента")
			meta["need_updated"] = true
		}
		if len(parts) == 0 {
			parts = append(parts, "Данные карточки обновлены")
		}

		metaBytes, _ := json.Marshal(meta)
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           kind,
			Body:           strings.Join(parts, "; "),
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create update lead event: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after update: %w", err)
		}

		contact := contactFromDetailRow(current)
		detail = LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(updated, contact, false),
			Timeline: toLeadEventDTOs(events),
		}
		return nil
	})
	if err != nil {
		return LeadDetailDTO{}, err
	}

	s.logger.Info("lead updated",
		"lead_id", detail.ID,
		"code", detail.Code,
		"organization_id", detail.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"status", detail.Status,
	)

	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, detail.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(detail.LeadDTO, false))
	}

	return detail, nil
}

// TakeLead performs the quick action POST /api/leads/{id}/take:
// sets status='work', assigns the current authenticated user, and logs an event in lead_events.
func (s *LeadService) TakeLead(ctx context.Context, p Principal, leadID pgtype.UUID) (LeadDetailDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return LeadDetailDTO{}, ErrForbidden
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
			return fmt.Errorf("get lead for take: %w", err)
		}

		operator, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
			ID:             p.UserID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrUnauthorized
			}
			return fmt.Errorf("lookup current operator: %w", err)
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         LeadStatusWork,
			Need:           current.Need,
			AiSummary:      current.AiSummary,
			AmountKzt:      current.AmountKzt,
			AssigneeID:     operator.ID,
			AssigneeLabel:  operator.FullName,
			ExternalRef:    current.ExternalRef,
		})
		if err != nil {
			return fmt.Errorf("take lead update: %w", err)
		}

		body := fmt.Sprintf("%s взял(а) заявку в работу (%s → %s)",
			operator.FullName, LeadStatusLabel(current.Status), LeadStatusLabel(LeadStatusWork))
		metaBytes, _ := json.Marshal(map[string]any{
			"action":         "take",
			"from_status":    current.Status,
			"to_status":      LeadStatusWork,
			"assignee_id":    FormatUUID(operator.ID),
			"assignee_label": operator.FullName,
		})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           "Взята в работу",
			Body:           body,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create take lead event: %w", err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after take: %w", err)
		}

		detail = LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(current), false),
			Timeline: toLeadEventDTOs(events),
		}
		return nil
	})
	if err != nil {
		return LeadDetailDTO{}, err
	}

	s.logger.Info("lead taken",
		"lead_id", detail.ID,
		"code", detail.Code,
		"organization_id", detail.OrganizationID,
		"user_id", FormatUUID(p.UserID),
	)
	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, detail.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(detail.LeadDTO, false))
	}
	return detail, nil
}

// MarkLeadDone performs the quick action POST /api/leads/{id}/done:
// sets status='done' inside a transaction and appends a timeline event.
func (s *LeadService) MarkLeadDone(ctx context.Context, p Principal, leadID pgtype.UUID, input QuickActionInput) (LeadDetailDTO, error) {
	return s.applyQuickStatusAction(ctx, p, leadID, LeadStatusDone, "done", "Смена этапа", "Заявка переведена в этап «Записан»", input)
}

// MarkLeadNoCall performs the quick action POST /api/leads/{id}/nocall:
// sets status='nocall' inside a transaction and appends a timeline event.
func (s *LeadService) MarkLeadNoCall(ctx context.Context, p Principal, leadID pgtype.UUID, input QuickActionInput) (LeadDetailDTO, error) {
	return s.applyQuickStatusAction(ctx, p, leadID, LeadStatusNoCall, "nocall", "Смена этапа", "Отмечено «Не дозвонились»", input)
}

func (s *LeadService) applyQuickStatusAction(
	ctx context.Context,
	p Principal,
	leadID pgtype.UUID,
	targetStatus string,
	actionName string,
	eventKind string,
	defaultBody string,
	input QuickActionInput,
) (LeadDetailDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return LeadDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return LeadDetailDTO{}, ErrForbidden
	}
	if input.AmountKZT != nil && *input.AmountKZT < 0 {
		return LeadDetailDTO{}, fmt.Errorf("%w: amount_kzt must be non-negative", ErrBadRequest)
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
			return fmt.Errorf("get lead for %s: %w", actionName, err)
		}

		nextAmount := current.AmountKzt
		if input.AmountKZT != nil {
			nextAmount = *input.AmountKZT
		}
		nextExtRef := current.ExternalRef
		if input.ExternalRef != nil {
			if trimmed := strings.TrimSpace(*input.ExternalRef); trimmed != "" {
				nextExtRef = &trimmed
			}
		}

		updated, err := tx.UpdateLead(ctx, sqlc.UpdateLeadParams{
			ID:             leadID,
			OrganizationID: p.OrganizationID,
			Status:         targetStatus,
			Need:           current.Need,
			AiSummary:      current.AiSummary,
			AmountKzt:      nextAmount,
			AssigneeID:     current.AssigneeID,
			AssigneeLabel:  current.AssigneeLabel,
			ExternalRef:    nextExtRef,
		})
		if err != nil {
			return fmt.Errorf("update lead status (%s): %w", actionName, err)
		}

		body := fmt.Sprintf("%s (%s → %s)", defaultBody, LeadStatusLabel(current.Status), LeadStatusLabel(targetStatus))
		if note := strings.TrimSpace(input.Note); note != "" {
			body = fmt.Sprintf("%s: %s", body, note)
		}
		metaBytes, _ := json.Marshal(map[string]any{
			"action":      actionName,
			"from_status": current.Status,
			"to_status":   targetStatus,
		})
		if _, err := tx.CreateLeadEvent(ctx, sqlc.CreateLeadEventParams{
			ID:             updated.ID,
			OrganizationID: p.OrganizationID,
			ActorType:      ActorTypeOperator,
			ActorID:        p.UserID,
			Kind:           eventKind,
			Body:           body,
			Metadata:       metaBytes,
		}); err != nil {
			return fmt.Errorf("create %s lead event: %w", actionName, err)
		}

		events, err := tx.ListLeadEventsByLead(ctx, sqlc.ListLeadEventsByLeadParams{
			LeadID:         updated.ID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			return fmt.Errorf("list lead events after %s: %w", actionName, err)
		}

		detail = LeadDetailDTO{
			LeadDTO:  leadAndContactToDTO(updated, contactFromDetailRow(current), false),
			Timeline: toLeadEventDTOs(events),
		}
		return nil
	})
	if err != nil {
		return LeadDetailDTO{}, err
	}

	s.logger.Info("lead quick action applied",
		"action", actionName,
		"lead_id", detail.ID,
		"code", detail.Code,
		"organization_id", detail.OrganizationID,
		"user_id", FormatUUID(p.UserID),
		"status", detail.Status,
	)
	if s.publisher != nil {
		_ = s.publisher.PublishEvent(ctx, detail.OrganizationID, EventLeadUpdated, buildLeadRealtimePayload(detail.LeadDTO, false))
	}
	return detail, nil
}

func resolveOrUpsertContact(
	ctx context.Context,
	tx LeadStore,
	orgID string,
	contactID pgtype.UUID,
	displayName string,
	phone *string,
	igUsername *string,
	language string,
	lastFilial *string,
) (sqlc.Contact, error) {
	if contactID.Valid {
		c, err := tx.GetContactByID(ctx, sqlc.GetContactByIDParams{
			ID:             contactID,
			OrganizationID: orgID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return sqlc.Contact{}, ErrNotFound
			}
			return sqlc.Contact{}, fmt.Errorf("lookup contact: %w", err)
		}
		return c, nil
	}

	if phone != nil {
		name := displayName
		if name == "" {
			name = *phone
		}
		c, err := tx.UpsertContactByPhone(ctx, sqlc.UpsertContactByPhoneParams{
			OrganizationID: orgID,
			DisplayName:    name,
			Phone:          phone,
			IgUsername:     igUsername,
			Language:       language,
			LastFilial:     lastFilial,
		})
		if err != nil {
			return sqlc.Contact{}, fmt.Errorf("upsert contact by phone: %w", err)
		}
		return c, nil
	}

	if igUsername != nil {
		name := displayName
		if name == "" {
			name = *igUsername
		}
		c, err := tx.UpsertContactByIGUsername(ctx, sqlc.UpsertContactByIGUsernameParams{
			OrganizationID: orgID,
			DisplayName:    name,
			Phone:          nil,
			IgUsername:     igUsername,
			Language:       language,
			LastFilial:     lastFilial,
		})
		if err != nil {
			return sqlc.Contact{}, fmt.Errorf("upsert contact by ig_username: %w", err)
		}
		return c, nil
	}

	c, err := tx.CreateContact(ctx, sqlc.CreateContactParams{
		OrganizationID: orgID,
		DisplayName:    displayName,
		Phone:          nil,
		IgUsername:     nil,
		Language:       language,
		LastFilial:     lastFilial,
	})
	if err != nil {
		return sqlc.Contact{}, fmt.Errorf("create contact: %w", err)
	}
	return c, nil
}

func (s *LeadService) resolveSupportOrgs(ctx context.Context, requestedOrgID string) ([]string, error) {
	trimmedOrg := strings.TrimSpace(requestedOrgID)
	if trimmedOrg != "" {
		org, err := s.store.GetOrganizationByID(ctx, trimmedOrg)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, ErrNotFound
			}
			return nil, fmt.Errorf("lookup target organization: %w", err)
		}
		if !ParseOrganizationSettings(org.Settings).SupportAccess {
			return nil, ErrSupportAccessDisabled
		}
		return []string{org.ID}, nil
	}

	orgs, err := s.store.ListOrganizations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list organizations: %w", err)
	}
	allowed := make([]string, 0, len(orgs))
	for _, org := range orgs {
		if ParseOrganizationSettings(org.Settings).SupportAccess {
			allowed = append(allowed, org.ID)
		}
	}
	return allowed, nil
}

func newEmptyLeadAggregates() LeadAggregates {
	return LeadAggregates{
		ByStatus: map[string]LeadStatusAggregate{
			LeadStatusNew:    {},
			LeadStatusWork:   {},
			LeadStatusCB:     {},
			LeadStatusDone:   {},
			LeadStatusNoCall: {},
			LeadStatusRef:    {},
		},
	}
}

func mergeLeadAggregateRows(agg *LeadAggregates, rows []sqlc.AggregateLeadsFilteredRow) {
	for _, r := range rows {
		cnt := int(r.LeadCount)
		agg.TotalCount += cnt
		st := agg.ByStatus[r.Status]
		st.Count += cnt
		st.AmountKZT += r.AmountKzt
		agg.ByStatus[r.Status] = st

		if IsActiveLeadStatus(r.Status) {
			agg.InWorkCount += cnt
			agg.InWorkAmountKZ += r.AmountKzt
		}
	}
}

func normalizeLeadSortOrder(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "", "new":
		return "new", nil
	case "old", "updated", "amount", "callback":
		return s, nil
	default:
		return "", fmt.Errorf("%w: invalid sort", ErrBadRequest)
	}
}

func leadSortLess(a, b LeadDTO, sortOrder string) bool {
	switch sortOrder {
	case "old":
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
	case "updated":
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			return a.UpdatedAt.After(b.UpdatedAt)
		}
	case "amount":
		if a.AmountKZT != b.AmountKZT {
			return a.AmountKZT > b.AmountKZT
		}
	case "callback":
		aHas := a.CallbackAt != nil
		bHas := b.CallbackAt != nil
		if aHas != bHas {
			return aHas
		}
		if aHas && bHas && !a.CallbackAt.Equal(*b.CallbackAt) {
			return a.CallbackAt.Before(*b.CallbackAt)
		}
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.After(b.CreatedAt)
	}
	return a.ID > b.ID
}

func computeLeadAggregates(items []LeadDTO) LeadAggregates {
	byStatus := map[string]LeadStatusAggregate{
		LeadStatusNew:    {},
		LeadStatusWork:   {},
		LeadStatusCB:     {},
		LeadStatusDone:   {},
		LeadStatusNoCall: {},
		LeadStatusRef:    {},
	}

	agg := LeadAggregates{
		TotalCount: len(items),
		ByStatus:   byStatus,
	}

	for _, item := range items {
		amt := int64(item.AmountKZT)
		st := byStatus[item.Status]
		st.Count++
		st.AmountKZT += amt
		byStatus[item.Status] = st

		if IsActiveLeadStatus(item.Status) {
			agg.InWorkCount++
			agg.InWorkAmountKZ += amt
		}
	}
	return agg
}

func leadRowToDTO(r sqlc.ListLeadsWithContactFilteredRow, masked bool) LeadDTO {
	contact := sqlc.Contact{
		ID:             r.ContactID,
		OrganizationID: r.OrganizationID,
		DisplayName:    r.ContactDisplayName,
		Phone:          r.ContactPhone,
		IgUsername:     r.ContactIgUsername,
		Language:       r.ContactLanguage,
		LastFilial:     r.ContactLastFilial,
		CreatedAt:      r.ContactCreatedAt,
	}
	need := r.Need
	aiSummary := r.AiSummary
	if masked {
		need = redactContactPIIFromText(need, contact)
		aiSummary = redactContactPIIFromText(aiSummary, contact)
	}
	return LeadDTO{
		ID:             FormatUUID(r.ID),
		Code:           r.Code,
		OrganizationID: r.OrganizationID,
		ProjectID:      FormatUUID(r.ProjectID),
		ContactID:      FormatUUID(r.ContactID),
		Channel:        r.Channel,
		LeadType:       r.LeadType,
		Status:         r.Status,
		Need:           need,
		AISummary:      aiSummary,
		AmountKZT:      r.AmountKzt,
		AssigneeID:     FormatUUID(r.AssigneeID),
		AssigneeLabel:  r.AssigneeLabel,
		ExternalRef:    copyStringPtr(r.ExternalRef),
		CallbackAt:     timestamptzPtr(r.CallbackAt),
		RefusalReason:  copyStringPtr(r.RefusalReason),
		Contact:        ToContactDTO(contact, masked),
		CreatedAt:      r.CreatedAt.Time.UTC(),
		UpdatedAt:      r.UpdatedAt.Time.UTC(),
	}
}

func leadDetailRowToDTO(r sqlc.GetLeadWithContactByIDRow, masked bool) LeadDTO {
	return leadAndContactToDTO(sqlc.Lead{
		ID:             r.ID,
		Code:           r.Code,
		OrganizationID: r.OrganizationID,
		ProjectID:      r.ProjectID,
		ContactID:      r.ContactID,
		Channel:        r.Channel,
		LeadType:       r.LeadType,
		Status:         r.Status,
		Need:           r.Need,
		AiSummary:      r.AiSummary,
		AmountKzt:      r.AmountKzt,
		AssigneeID:     r.AssigneeID,
		AssigneeLabel:  r.AssigneeLabel,
		ExternalRef:    r.ExternalRef,
		CreatedAt:      r.CreatedAt,
		UpdatedAt:      r.UpdatedAt,
		CallbackAt:     r.CallbackAt,
		RefusalReason:  r.RefusalReason,
	}, contactFromDetailRow(r), masked)
}

func contactFromDetailRow(r sqlc.GetLeadWithContactByIDRow) sqlc.Contact {
	return sqlc.Contact{
		ID:             r.ContactID,
		OrganizationID: r.OrganizationID,
		DisplayName:    r.ContactDisplayName,
		Phone:          r.ContactPhone,
		IgUsername:     r.ContactIgUsername,
		Language:       r.ContactLanguage,
		LastFilial:     r.ContactLastFilial,
		CreatedAt:      r.ContactCreatedAt,
	}
}

func leadAndContactToDTO(l sqlc.Lead, c sqlc.Contact, masked bool) LeadDTO {
	need := l.Need
	aiSummary := l.AiSummary
	if masked {
		need = redactContactPIIFromText(need, c)
		aiSummary = redactContactPIIFromText(aiSummary, c)
	}
	return LeadDTO{
		ID:             FormatUUID(l.ID),
		Code:           l.Code,
		OrganizationID: l.OrganizationID,
		ProjectID:      FormatUUID(l.ProjectID),
		ContactID:      FormatUUID(l.ContactID),
		Channel:        l.Channel,
		LeadType:       l.LeadType,
		Status:         l.Status,
		Need:           need,
		AISummary:      aiSummary,
		AmountKZT:      l.AmountKzt,
		AssigneeID:     FormatUUID(l.AssigneeID),
		AssigneeLabel:  l.AssigneeLabel,
		ExternalRef:    copyStringPtr(l.ExternalRef),
		CallbackAt:     timestamptzPtr(l.CallbackAt),
		RefusalReason:  copyStringPtr(l.RefusalReason),
		Contact:        ToContactDTO(c, masked),
		CreatedAt:      l.CreatedAt.Time.UTC(),
		UpdatedAt:      l.UpdatedAt.Time.UTC(),
	}
}

func toLeadEventDTOs(rows []sqlc.ListLeadEventsByLeadRow) []LeadEventDTO {
	return toLeadEventDTOsMasked(rows, sqlc.Contact{}, false)
}

func toLeadEventDTOsMasked(rows []sqlc.ListLeadEventsByLeadRow, c sqlc.Contact, masked bool) []LeadEventDTO {
	out := make([]LeadEventDTO, 0, len(rows))
	for _, r := range rows {
		meta := json.RawMessage(r.Metadata)
		if len(meta) == 0 {
			meta = json.RawMessage(`{}`)
		}
		body := r.Body
		if masked {
			body = redactContactPIIFromText(body, c)
			meta = redactLeadEventMetadataPII(meta, c)
		}
		out = append(out, LeadEventDTO{
			ID:        FormatUUID(r.ID),
			LeadID:    FormatUUID(r.LeadID),
			ActorType: r.ActorType,
			ActorID:   FormatUUID(r.ActorID),
			ActorName: r.ActorName,
			Kind:      r.Kind,
			Body:      body,
			Metadata:  meta,
			CreatedAt: r.CreatedAt.Time.UTC(),
		})
	}
	return out
}

var (
	piiPhoneCandidateRe = regexp.MustCompile(`\+?\d[\d\s\-().]{8,18}\d`)
	piiEmailRe          = regexp.MustCompile(`(?i)\b[a-z0-9._%+-]+@[a-z0-9.-]+\.[a-z]{2,}\b`)
	piiHandleRe         = regexp.MustCompile(`(?i)@[a-z0-9._]{2,64}`)
)

var genericNameStopwords = map[string]struct{}{
	"пациент":      {},
	"пациентка":    {},
	"новый":        {},
	"новая":        {},
	"клиент":       {},
	"клиентка":     {},
	"гость":        {},
	"пользователь": {},
	"неизвестный":  {},
	"patient":      {},
	"unknown":      {},
}

func redactContactPIIFromText(text string, c sqlc.Contact) string {
	if text == "" {
		return text
	}
	out := text
	if c.Phone != nil && strings.TrimSpace(*c.Phone) != "" {
		maskedPhone := ""
		if mp := MaskPhone(c.Phone); mp != nil {
			maskedPhone = *mp
		}
		rawPhone := strings.TrimSpace(*c.Phone)
		out = strings.ReplaceAll(out, rawPhone, maskedPhone)
		if noPlus := strings.TrimPrefix(rawPhone, "+"); noPlus != rawPhone && len(noPlus) >= 7 {
			out = strings.ReplaceAll(out, noPlus, maskedPhone)
			if strings.HasPrefix(noPlus, "7") && len(noPlus) == 11 {
				out = strings.ReplaceAll(out, "8"+noPlus[1:], maskedPhone)
			}
		}
	}
	out = redactPhonesInText(out)

	if c.IgUsername != nil && strings.TrimSpace(*c.IgUsername) != "" {
		maskedIG := "@••••"
		if mi := MaskIGUsername(c.IgUsername); mi != nil {
			maskedIG = *mi
		}
		rawIG := strings.TrimSpace(*c.IgUsername)
		out = replaceCaseInsensitive(out, rawIG, maskedIG)
		bare := strings.TrimPrefix(rawIG, "@")
		if len([]rune(bare)) >= 3 {
			out = replaceWordCaseInsensitive(out, bare, maskedIG)
		}
	}
	out = piiEmailRe.ReplaceAllString(out, "••••@••••")
	out = redactHandlesInText(out)

	if name := strings.TrimSpace(c.DisplayName); name != "" {
		maskedName := MaskDisplayName(c.Phone)
		out = replaceCaseInsensitive(out, name, maskedName)
		for _, rawPart := range strings.Fields(name) {
			part := strings.Trim(rawPart, ".,;:!?()\"'«»")
			if len([]rune(part)) < 3 {
				continue
			}
			if _, skip := genericNameStopwords[strings.ToLower(part)]; skip {
				continue
			}
			out = replaceWordCaseInsensitive(out, part, maskedName)
		}
	}
	return out
}

func redactPhonesInText(text string) string {
	locs := piiPhoneCandidateRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start < last {
			continue
		}
		if start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:start])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) {
				continue
			}
		}
		if end < len(text) {
			next, _ := utf8.DecodeRuneInString(text[end:])
			if unicode.IsLetter(next) || unicode.IsDigit(next) {
				continue
			}
		}
		cand := text[start:end]
		digits := extractDigits(cand)
		isKZPhone := len(digits) == 11 && (digits[0] == '7' || digits[0] == '8')
		isIntlPhone := strings.HasPrefix(cand, "+") && len(digits) >= 10 && len(digits) <= 15
		if !isKZPhone && !isIntlPhone {
			continue
		}
		masked := "+7 ••• ••• ••••"
		if mp := MaskPhone(&cand); mp != nil {
			masked = *mp
		}
		b.WriteString(text[last:start])
		b.WriteString(masked)
		last = end
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

func redactHandlesInText(text string) string {
	locs := piiHandleRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start < last {
			continue
		}
		if start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:start])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
				continue
			}
		}
		b.WriteString(text[last:start])
		b.WriteString("@••••")
		last = end
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

func extractDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func replaceCaseInsensitive(text, needle, replacement string) string {
	if text == "" || needle == "" {
		return text
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(needle))
	if err != nil {
		return strings.ReplaceAll(text, needle, replacement)
	}
	return re.ReplaceAllString(text, replacement)
}

func replaceWordCaseInsensitive(text, word, replacement string) string {
	if text == "" || word == "" {
		return text
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(word))
	if err != nil {
		return text
	}
	locs := re.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		if start < last {
			continue
		}
		if start > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:start])
			if unicode.IsLetter(prev) || unicode.IsDigit(prev) || prev == '_' {
				continue
			}
		}
		if end < len(text) {
			next, _ := utf8.DecodeRuneInString(text[end:])
			if unicode.IsLetter(next) || unicode.IsDigit(next) || next == '_' {
				continue
			}
		}
		b.WriteString(text[last:start])
		b.WriteString(replacement)
		last = end
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

func redactLeadEventMetadataPII(raw json.RawMessage, c sqlc.Contact) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return json.RawMessage(`{}`)
	}
	channel, _ := obj["channel"].(string)
	redactMetadataMap(obj, channel, c)
	encoded, err := json.Marshal(obj)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return encoded
}

func redactMetadataMap(obj map[string]any, channel string, c sqlc.Contact) {
	for k, v := range obj {
		switch typed := v.(type) {
		case string:
			switch strings.ToLower(k) {
			case "external_chat_id":
				obj[k] = MaskExternalChatID(channel)
			case "phone", "contact_phone":
				if mp := MaskPhone(&typed); mp != nil {
					obj[k] = *mp
				} else {
					obj[k] = ""
				}
			case "ig_username", "contact_ig":
				if mi := MaskIGUsername(&typed); mi != nil {
					obj[k] = *mi
				} else {
					obj[k] = ""
				}
			case "display_name", "contact_name":
				if strings.TrimSpace(typed) != "" {
					obj[k] = MaskDisplayName(c.Phone)
				}
			default:
				obj[k] = redactContactPIIFromText(typed, c)
			}
		case map[string]any:
			redactMetadataMap(typed, channel, c)
		}
	}
}
