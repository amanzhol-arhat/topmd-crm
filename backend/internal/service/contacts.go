package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Audit action constants written to audit_logs.
const (
	ActionPIIRevealPhone = "pii.reveal_phone"
)

// ContactStore is the minimal sqlc persistence contract required by ContactService.
type ContactStore interface {
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
	ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	GetContactByID(ctx context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error)
	GetContactByIDForUpdate(ctx context.Context, arg sqlc.GetContactByIDForUpdateParams) (sqlc.Contact, error)
	UpdateContact(ctx context.Context, arg sqlc.UpdateContactParams) (sqlc.Contact, error)
	ListContactsWithStatsFiltered(ctx context.Context, arg sqlc.ListContactsWithStatsFilteredParams) ([]sqlc.ListContactsWithStatsFilteredRow, error)
	ListLeadsByContact(ctx context.Context, arg sqlc.ListLeadsByContactParams) ([]sqlc.Lead, error)
	ListDialogsByContact(ctx context.Context, arg sqlc.ListDialogsByContactParams) ([]sqlc.ListDialogsByContactRow, error)
	ListLeadEventsByContactAndActions(ctx context.Context, arg sqlc.ListLeadEventsByContactAndActionsParams) ([]sqlc.ListLeadEventsByContactAndActionsRow, error)
	CreateContactEvent(ctx context.Context, arg sqlc.CreateContactEventParams) (sqlc.ContactEvent, error)
	ListContactEventsByContact(ctx context.Context, arg sqlc.ListContactEventsByContactParams) ([]sqlc.ListContactEventsByContactRow, error)
	CreateAuditLog(ctx context.Context, arg sqlc.CreateAuditLogParams) (sqlc.AuditLog, error)
	ListAuditLogsByOrg(ctx context.Context, arg sqlc.ListAuditLogsByOrgParams) ([]sqlc.AuditLog, error)
}

// ContactTxRunner runs fn inside a single database transaction (pgx.Tx) bound to a ContactStore.
type ContactTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore ContactStore) error) error
}

// ContactDTO is the API representation of a contact with optional PII masking applied.
type ContactDTO struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	DisplayName    string    `json:"display_name"`
	Phone          *string   `json:"phone"`
	IGUsername     *string   `json:"ig_username"`
	Language       string    `json:"language"`
	LastFilial     *string   `json:"last_filial"`
	PIIMasked      bool      `json:"pii_masked"`
	CreatedAt      time.Time `json:"created_at"`
}

// AuditLogDTO is the API representation of a row in audit_logs.
type AuditLogDTO struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organization_id"`
	UserID         string    `json:"user_id"`
	Action         string    `json:"action"`
	EntityType     string    `json:"entity_type"`
	EntityID       string    `json:"entity_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// RevealContactResult is returned by POST /api/contacts/:id/reveal.
type RevealContactResult struct {
	Contact  ContactDTO  `json:"contact"`
	AuditLog AuditLogDTO `json:"audit_log"`
	Reason   string      `json:"reason"`
}

// ContactService enforces tenant isolation, support_access checks, PII masking, and reveal auditing.
type ContactService struct {
	store    ContactStore
	txRunner ContactTxRunner
	logger   *slog.Logger
}

// NewContactService creates a ContactService.
func NewContactService(store ContactStore, logger *slog.Logger) *ContactService {
	if logger == nil {
		logger = slog.Default()
	}
	return &ContactService{
		store:  store,
		logger: logger,
	}
}

// SetTxRunner attaches the transaction runner required by UpdateContact.
func (s *ContactService) SetTxRunner(r ContactTxRunner) {
	if s != nil {
		s.txRunner = r
	}
}

// MaskPhone masks a phone number into "+7 ••• ••• 0134" format, preserving only the last 4 digits.
func MaskPhone(phone *string) *string {
	if phone == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*phone)
	if trimmed == "" {
		return nil
	}
	last4 := extractLast4Digits(trimmed)
	var masked string
	if last4 != "" {
		masked = "+7 ••• ••• " + last4
	} else {
		masked = "+7 ••• ••• ••••"
	}
	return &masked
}

// MaskDisplayName replaces a patient's name with "Пациент …0134" (or "Пациент …" when no phone exists).
func MaskDisplayName(phone *string) string {
	if phone != nil {
		if last4 := extractLast4Digits(*phone); last4 != "" {
			return "Пациент …" + last4
		}
	}
	return "Пациент …"
}

// MaskIGUsername hides an Instagram handle without revealing characters of the username.
func MaskIGUsername(handle *string) *string {
	if handle == nil || strings.TrimSpace(*handle) == "" {
		return nil
	}
	masked := "@••••"
	return &masked
}

// MaskExternalChatID masks a channel-specific external chat identifier (which may contain a phone or @handle).
func MaskExternalChatID(channel string) string {
	ch := strings.TrimSpace(channel)
	if ch == "" {
		return "••••"
	}
	return ch + ":••••"
}

func extractLast4Digits(s string) string {
	digits := make([]rune, 0, len(s))
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return ""
	}
	return string(digits[len(digits)-4:])
}

// ToContactDTO converts a sqlc.Contact into a DTO, applying PII masking when masked is true.
func ToContactDTO(c sqlc.Contact, masked bool) ContactDTO {
	dto := ContactDTO{
		ID:             FormatUUID(c.ID),
		OrganizationID: c.OrganizationID,
		DisplayName:    c.DisplayName,
		Phone:          copyStringPtr(c.Phone),
		IGUsername:     copyStringPtr(c.IgUsername),
		Language:       c.Language,
		LastFilial:     copyStringPtr(c.LastFilial),
		PIIMasked:      masked,
		CreatedAt:      c.CreatedAt.Time.UTC(),
	}
	if masked {
		dto.DisplayName = MaskDisplayName(c.Phone)
		dto.Phone = MaskPhone(c.Phone)
		dto.IGUsername = MaskIGUsername(c.IgUsername)
	}
	return dto
}

// ListContacts returns contacts visible to principal, newest activity first, with per-contact lead stats.
//   - clinic_operator / clinic_admin: strictly principal.OrganizationID (requestedOrgID is ignored), unmasked,
//     search by name, phone (any formatting), Instagram and filial.
//   - topmd_support: only clinics with organizations.settings.support_access == true, strictly PII masked;
//     search never touches PII (only filial), so a phone search cannot be used as an oracle.
//   - topmd_team: forbidden (no access to clinic patient PII).
func (s *ContactService) ListContacts(ctx context.Context, p Principal, filter ListContactsFilter) ([]ContactListItemDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}

	var (
		orgIDs    []string
		masked    bool
		searchPII bool
	)
	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		orgIDs = []string{p.OrganizationID}
		searchPII = true
	case RoleTopMDSupport:
		resolved, err := s.resolveSupportOrgs(ctx, filter.RequestedOrgID)
		if err != nil {
			return nil, err
		}
		orgIDs = resolved
		masked = true
	default:
		return nil, ErrForbidden
	}

	query := strings.TrimSpace(filter.Query)
	phoneDigits := ""
	if searchPII {
		phoneDigits = phoneSearchDigits(query)
	}

	out := make([]ContactListItemDTO, 0)
	for _, orgID := range orgIDs {
		rows, err := s.store.ListContactsWithStatsFiltered(ctx, sqlc.ListContactsWithStatsFilteredParams{
			OrganizationID: orgID,
			Query:          query,
			SearchPii:      searchPII,
			PhoneDigits:    phoneDigits,
		})
		if err != nil {
			return nil, fmt.Errorf("list contacts for org %s: %w", orgID, err)
		}
		for _, r := range rows {
			out = append(out, contactListRowToDTO(r, masked))
		}
	}

	if len(orgIDs) > 1 {
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].activityAt().After(out[j].activityAt())
		})
	}
	return out, nil
}

// GetContact returns the patient card visible to principal: contact fields plus all leads,
// dialogs, 1C bookings and the history of data corrections.
// Clinic users cannot see other organizations' contacts (returns ErrNotFound).
// topmd_support always receives a PII-masked card and only when target org allows support_access.
func (s *ContactService) GetContact(ctx context.Context, p Principal, contactID pgtype.UUID, requestedOrgID string) (ContactDetailDTO, error) {
	if s.store == nil {
		return ContactDetailDTO{}, ErrUnauthorized
	}

	switch p.Role {
	case RoleClinicOperator, RoleClinicAdmin:
		c, err := s.store.GetContactByID(ctx, sqlc.GetContactByIDParams{
			ID:             contactID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ContactDetailDTO{}, ErrNotFound
			}
			return ContactDetailDTO{}, fmt.Errorf("get contact by id: %w", err)
		}
		return s.buildContactDetail(ctx, s.store, c, false)

	case RoleTopMDSupport:
		c, err := s.findSupportContact(ctx, contactID, requestedOrgID)
		if err != nil {
			return ContactDetailDTO{}, err
		}
		return s.buildContactDetail(ctx, s.store, c, true)

	default:
		return ContactDetailDTO{}, ErrForbidden
	}
}

// RevealContact unveils full PII (display_name, phone, ig_username) for topmd_support
// after verifying support_access and synchronously writing an audit_logs entry.
func (s *ContactService) RevealContact(ctx context.Context, p Principal, contactID pgtype.UUID, requestedOrgID, reason string) (RevealContactResult, error) {
	if s.store == nil {
		return RevealContactResult{}, ErrUnauthorized
	}
	if p.Role != RoleTopMDSupport {
		return RevealContactResult{}, ErrForbidden
	}

	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return RevealContactResult{}, fmt.Errorf("%w: reason is required to reveal PII", ErrBadRequest)
	}

	contact, err := s.findSupportContact(ctx, contactID, requestedOrgID)
	if err != nil {
		return RevealContactResult{}, err
	}

	auditRow, err := s.store.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
		OrganizationID: contact.OrganizationID,
		UserID:         p.UserID,
		Action:         ActionPIIRevealPhone,
		EntityType:     "contact",
		EntityID:       FormatUUID(contact.ID),
	})
	if err != nil {
		return RevealContactResult{}, fmt.Errorf("write pii reveal audit log: %w", err)
	}

	// Log metadata only — never log patient phone, name, or Instagram handle.
	s.logger.Info("pii revealed",
		"audit_id", FormatUUID(auditRow.ID),
		"organization_id", auditRow.OrganizationID,
		"user_id", FormatUUID(auditRow.UserID),
		"action", auditRow.Action,
		"entity_type", auditRow.EntityType,
		"entity_id", auditRow.EntityID,
	)

	return RevealContactResult{
		Contact: ToContactDTO(contact, false),
		AuditLog: AuditLogDTO{
			ID:             FormatUUID(auditRow.ID),
			OrganizationID: auditRow.OrganizationID,
			UserID:         FormatUUID(auditRow.UserID),
			Action:         auditRow.Action,
			EntityType:     auditRow.EntityType,
			EntityID:       auditRow.EntityID,
			CreatedAt:      auditRow.CreatedAt.Time.UTC(),
		},
		Reason: trimmedReason,
	}, nil
}

// ListAuditLogs returns recent audit_logs for a clinic_admin's own organization.
func (s *ContactService) ListAuditLogs(ctx context.Context, p Principal, limit int32) ([]AuditLogDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}
	if p.Role != RoleClinicAdmin {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	rows, err := s.store.ListAuditLogsByOrg(ctx, sqlc.ListAuditLogsByOrgParams{
		OrganizationID: p.OrganizationID,
		Limit:          limit,
	})
	if err != nil {
		return nil, fmt.Errorf("list audit logs: %w", err)
	}

	out := make([]AuditLogDTO, 0, len(rows))
	for _, r := range rows {
		out = append(out, AuditLogDTO{
			ID:             FormatUUID(r.ID),
			OrganizationID: r.OrganizationID,
			UserID:         FormatUUID(r.UserID),
			Action:         r.Action,
			EntityType:     r.EntityType,
			EntityID:       r.EntityID,
			CreatedAt:      r.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func (s *ContactService) resolveSupportOrgs(ctx context.Context, requestedOrgID string) ([]string, error) {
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

func (s *ContactService) findSupportContact(ctx context.Context, contactID pgtype.UUID, requestedOrgID string) (sqlc.Contact, error) {
	orgIDs, err := s.resolveSupportOrgs(ctx, requestedOrgID)
	if err != nil {
		return sqlc.Contact{}, err
	}

	for _, orgID := range orgIDs {
		c, err := s.store.GetContactByID(ctx, sqlc.GetContactByIDParams{
			ID:             contactID,
			OrganizationID: orgID,
		})
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return sqlc.Contact{}, fmt.Errorf("get support contact: %w", err)
		}
	}
	return sqlc.Contact{}, ErrNotFound
}

func copyStringPtr(src *string) *string {
	if src == nil {
		return nil
	}
	v := *src
	return &v
}
