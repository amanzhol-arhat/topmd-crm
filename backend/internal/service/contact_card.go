package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Contact card constants (CRM-17).
const (
	// ActionContactUpdate is written to audit_logs and contact_events when a patient's data is corrected.
	ActionContactUpdate = "contact.update"

	contactNameMaxLen   = 120
	contactFilialMaxLen = 120
)

// Contact fields that may be corrected via PATCH /api/contacts/{id}.
const (
	ContactFieldDisplayName = "display_name"
	ContactFieldPhone       = "phone"
	ContactFieldIGUsername  = "ig_username"
	ContactFieldLanguage    = "language"
	ContactFieldLastFilial  = "last_filial"
)

// ContactLanguages lists the patient communication languages accepted by the API.
var ContactLanguages = []string{"ru", "kk", "en"}

// bookingHistoryActions are lead_events.metadata.action values shown as "записи в 1С" in the patient card.
var bookingHistoryActions = []string{ActionLeadBook1C, ActionLeadCancel1C, ActionLeadReschedule1C}

// piiContactFields are change-history fields whose values must never reach topmd_support.
var piiContactFields = map[string]struct{}{
	ContactFieldDisplayName: {},
	ContactFieldPhone:       {},
	ContactFieldIGUsername:  {},
}

var (
	// ErrContactConflict is returned when the new phone or Instagram already belongs to another patient of the clinic.
	ErrContactConflict = errors.New("contact with the same phone or instagram already exists")
	// ErrContactValidation wraps ErrBadRequest with a human-readable reason safe to show to the operator.
	ErrContactValidation = fmt.Errorf("%w: invalid contact data", ErrBadRequest)
)

// ContactValidationError carries an operator-facing message (in Russian) for a rejected contact update.
type ContactValidationError struct {
	Field   string
	Message string
}

func (e *ContactValidationError) Error() string { return e.Message }

// Unwrap lets errors.Is(err, ErrBadRequest) match validation errors.
func (e *ContactValidationError) Unwrap() error { return ErrContactValidation }

// ListContactsFilter specifies GET /api/contacts parameters.
type ListContactsFilter struct {
	Query          string
	RequestedOrgID string
}

// ContactListItemDTO is a row of the «Контакты» list.
type ContactListItemDTO struct {
	ContactDTO
	LeadsCount int        `json:"leads_count"`
	LastLeadAt *time.Time `json:"last_lead_at"`
}

func (c ContactListItemDTO) activityAt() time.Time {
	if c.LastLeadAt != nil {
		return *c.LastLeadAt
	}
	return c.CreatedAt
}

// ContactDialogDTO is a dialog of the patient shown in the card (without external_chat_id).
type ContactDialogDTO struct {
	ID            string    `json:"id"`
	LeadID        string    `json:"lead_id,omitempty"`
	LeadCode      string    `json:"lead_code,omitempty"`
	Channel       string    `json:"channel"`
	State         string    `json:"state"`
	LastMessage   string    `json:"last_message"`
	LastMessageAt time.Time `json:"last_message_at"`
}

// ContactBookingDTO is a 1C booking / cancellation / reschedule of one of the patient's leads.
type ContactBookingDTO struct {
	ID                  string    `json:"id"`
	LeadID              string    `json:"lead_id"`
	LeadCode            string    `json:"lead_code"`
	Action              string    `json:"action"`
	Kind                string    `json:"kind"`
	Body                string    `json:"body"`
	ExternalRef         string    `json:"external_ref,omitempty"`
	PreviousExternalRef string    `json:"previous_external_ref,omitempty"`
	DoctorName          string    `json:"doctor_name,omitempty"`
	BranchName          string    `json:"branch_name,omitempty"`
	Date                string    `json:"date,omitempty"`
	Time                string    `json:"time,omitempty"`
	Reason              string    `json:"reason,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

// ContactFieldChange is a single corrected field. From/To are null for PII fields when masked.
type ContactFieldChange struct {
	Field  string  `json:"field"`
	From   *string `json:"from"`
	To     *string `json:"to"`
	Masked bool    `json:"masked,omitempty"`
}

// ContactHistoryEventDTO is an entry of the patient data correction history (contact_events).
type ContactHistoryEventDTO struct {
	ID        string               `json:"id"`
	Kind      string               `json:"kind"`
	ActorID   string               `json:"actor_id,omitempty"`
	ActorName string               `json:"actor_name"`
	Changes   []ContactFieldChange `json:"changes"`
	CreatedAt time.Time            `json:"created_at"`
}

// ContactDetailDTO is returned by GET /api/contacts/{id} and PATCH /api/contacts/{id}.
type ContactDetailDTO struct {
	ContactDTO
	Leads    []LeadDTO                `json:"leads"`
	Dialogs  []ContactDialogDTO       `json:"dialogs"`
	Bookings []ContactBookingDTO      `json:"bookings"`
	History  []ContactHistoryEventDTO `json:"history"`
}

// UpdateContactInput holds partial fields for PATCH /api/contacts/{id}. Nil means "keep as is";
// an empty string for phone / ig_username / last_filial clears the value.
type UpdateContactInput struct {
	DisplayName *string
	Phone       *string
	IGUsername  *string
	Language    *string
	LastFilial  *string
}

// PgxContactTxRunner implements ContactTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxContactTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxContactTxRunner builds a ContactTxRunner backed by a pgxpool.Pool.
func NewPgxContactTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxContactTxRunner {
	return &PgxContactTxRunner{pool: pool, queries: queries}
}

// RunInTx starts a pgx.Tx, runs fn with queries bound to the transaction, and commits or rolls back.
func (r *PgxContactTxRunner) RunInTx(ctx context.Context, fn func(txStore ContactStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("contact tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin contact tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit contact tx: %w", err)
	}
	return nil
}

// UpdateContact corrects a patient's name, phone, Instagram, language or filial.
// Only clinic_operator / clinic_admin of the contact's own clinic may do it (others get 403/404).
// In one transaction it locks the contact, applies the change, records the diff in contact_events
// and writes a contact.update entry to audit_logs. A request without real changes writes nothing.
func (s *ContactService) UpdateContact(ctx context.Context, p Principal, contactID pgtype.UUID, input UpdateContactInput) (ContactDetailDTO, error) {
	if s.store == nil {
		return ContactDetailDTO{}, ErrUnauthorized
	}
	if !p.Role.IsClinic() {
		return ContactDetailDTO{}, ErrForbidden
	}
	if s.txRunner == nil {
		return ContactDetailDTO{}, errors.New("contact tx runner is not configured")
	}

	var updated sqlc.Contact
	err := s.txRunner.RunInTx(ctx, func(tx ContactStore) error {
		current, err := tx.GetContactByIDForUpdate(ctx, sqlc.GetContactByIDForUpdateParams{
			ID:             contactID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lock contact: %w", err)
		}

		next, err := applyContactInput(current, input)
		if err != nil {
			return err
		}
		changes := diffContact(current, next)
		if len(changes) == 0 {
			updated = current
			return nil
		}

		updated, err = tx.UpdateContact(ctx, sqlc.UpdateContactParams{
			ID:             current.ID,
			OrganizationID: p.OrganizationID,
			DisplayName:    next.DisplayName,
			Phone:          next.Phone,
			IgUsername:     next.IgUsername,
			Language:       next.Language,
			LastFilial:     next.LastFilial,
		})
		if err != nil {
			if isUniqueViolation(err) {
				return ErrContactConflict
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("update contact: %w", err)
		}

		changesJSON, err := json.Marshal(changes)
		if err != nil {
			return fmt.Errorf("marshal contact changes: %w", err)
		}
		if _, err := tx.CreateContactEvent(ctx, sqlc.CreateContactEventParams{
			ActorID:        p.UserID,
			Kind:           ActionContactUpdate,
			Changes:        changesJSON,
			ContactID:      updated.ID,
			OrganizationID: p.OrganizationID,
		}); err != nil {
			return fmt.Errorf("create contact event: %w", err)
		}

		if _, err := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionContactUpdate,
			EntityType:     "contact",
			EntityID:       FormatUUID(updated.ID),
		}); err != nil {
			return fmt.Errorf("create contact update audit log: %w", err)
		}

		// Metadata only: never log the patient's name, phone or Instagram.
		fields := make([]string, 0, len(changes))
		for _, ch := range changes {
			fields = append(fields, ch.Field)
		}
		s.logger.Info("contact updated",
			"organization_id", p.OrganizationID,
			"user_id", FormatUUID(p.UserID),
			"contact_id", FormatUUID(updated.ID),
			"fields", strings.Join(fields, ","),
		)
		return nil
	})
	if err != nil {
		return ContactDetailDTO{}, err
	}

	return s.buildContactDetail(ctx, s.store, updated, false)
}

// buildContactDetail assembles the patient card. All queries are scoped to c.OrganizationID,
// which was resolved from the caller's tenant (or support_access-checked org) beforehand.
func (s *ContactService) buildContactDetail(ctx context.Context, store ContactStore, c sqlc.Contact, masked bool) (ContactDetailDTO, error) {
	orgID := c.OrganizationID

	leads, err := store.ListLeadsByContact(ctx, sqlc.ListLeadsByContactParams{OrganizationID: orgID, ContactID: c.ID})
	if err != nil {
		return ContactDetailDTO{}, fmt.Errorf("list contact leads: %w", err)
	}
	dialogs, err := store.ListDialogsByContact(ctx, sqlc.ListDialogsByContactParams{OrganizationID: orgID, ContactID: c.ID})
	if err != nil {
		return ContactDetailDTO{}, fmt.Errorf("list contact dialogs: %w", err)
	}
	bookings, err := store.ListLeadEventsByContactAndActions(ctx, sqlc.ListLeadEventsByContactAndActionsParams{
		OrganizationID: orgID,
		ContactID:      c.ID,
		Actions:        bookingHistoryActions,
	})
	if err != nil {
		return ContactDetailDTO{}, fmt.Errorf("list contact bookings: %w", err)
	}
	history, err := store.ListContactEventsByContact(ctx, sqlc.ListContactEventsByContactParams{OrganizationID: orgID, ContactID: c.ID})
	if err != nil {
		return ContactDetailDTO{}, fmt.Errorf("list contact history: %w", err)
	}

	out := ContactDetailDTO{
		ContactDTO: ToContactDTO(c, masked),
		Leads:      make([]LeadDTO, 0, len(leads)),
		Dialogs:    make([]ContactDialogDTO, 0, len(dialogs)),
		Bookings:   make([]ContactBookingDTO, 0, len(bookings)),
		History:    make([]ContactHistoryEventDTO, 0, len(history)),
	}
	// For masked readers also redact names the patient had before a correction.
	var aliases contactNameAliases
	if masked {
		aliases = aliasesFromHistory(c.ID, history)
	}
	for _, l := range leads {
		dto := leadAndContactToDTO(l, c, masked)
		if masked {
			aliases.redactLead(&dto, c.ID, c.Phone)
		}
		out.Leads = append(out.Leads, dto)
	}
	for _, d := range dialogs {
		lastMessage := d.LastMessage
		if masked {
			lastMessage = aliases.text(c.ID, c.Phone, redactContactPIIFromText(lastMessage, c))
		}
		item := ContactDialogDTO{
			ID:            FormatUUID(d.ID),
			LeadID:        FormatUUID(d.LeadID),
			Channel:       d.Channel,
			State:         d.State,
			LastMessage:   lastMessage,
			LastMessageAt: d.LastMessageAt.Time.UTC(),
		}
		if d.LeadCode != nil {
			item.LeadCode = *d.LeadCode
		}
		out.Dialogs = append(out.Dialogs, item)
	}
	for _, b := range bookings {
		dto := bookingRowToDTO(b, c, masked)
		if masked {
			dto.Body = aliases.text(c.ID, c.Phone, dto.Body)
			dto.Reason = aliases.text(c.ID, c.Phone, dto.Reason)
		}
		out.Bookings = append(out.Bookings, dto)
	}
	for _, h := range history {
		out.History = append(out.History, ContactHistoryEventDTO{
			ID:        FormatUUID(h.ID),
			Kind:      h.Kind,
			ActorID:   FormatUUID(h.ActorID),
			ActorName: h.ActorName,
			Changes:   decodeContactChanges(h.Changes, masked),
			CreatedAt: h.CreatedAt.Time.UTC(),
		})
	}
	return out, nil
}

func contactListRowToDTO(r sqlc.ListContactsWithStatsFilteredRow, masked bool) ContactListItemDTO {
	item := ContactListItemDTO{
		ContactDTO: ToContactDTO(sqlc.Contact{
			ID:             r.ID,
			OrganizationID: r.OrganizationID,
			DisplayName:    r.DisplayName,
			Phone:          r.Phone,
			IgUsername:     r.IgUsername,
			Language:       r.Language,
			LastFilial:     r.LastFilial,
			CreatedAt:      r.CreatedAt,
		}, masked),
		LeadsCount: int(r.LeadsCount),
	}
	if r.LastLeadAt.Valid {
		t := r.LastLeadAt.Time.UTC()
		item.LastLeadAt = &t
	}
	return item
}

func bookingRowToDTO(r sqlc.ListLeadEventsByContactAndActionsRow, c sqlc.Contact, masked bool) ContactBookingDTO {
	var meta map[string]any
	_ = json.Unmarshal(r.Metadata, &meta)
	str := func(key string) string {
		if v, ok := meta[key].(string); ok {
			return v
		}
		return ""
	}

	dto := ContactBookingDTO{
		ID:          FormatUUID(r.ID),
		LeadID:      FormatUUID(r.LeadID),
		LeadCode:    r.LeadCode,
		Action:      str("action"),
		Kind:        r.Kind,
		Body:        r.Body,
		ExternalRef: str("external_ref"),
		DoctorName:  str("doctor_name"),
		BranchName:  str("branch_name"),
		Date:        str("date"),
		Time:        str("time"),
		Reason:      str("reason"),
		CreatedAt:   r.CreatedAt.Time.UTC(),
	}
	if dto.ExternalRef == "" {
		dto.ExternalRef = str("cancelled_external_ref")
	}
	dto.PreviousExternalRef = str("previous_external_ref")
	if masked {
		dto.Body = redactContactPIIFromText(dto.Body, c)
		dto.Reason = redactContactPIIFromText(dto.Reason, c)
	}
	return dto
}

// decodeContactChanges parses contact_events.changes; for masked readers PII values are dropped (fail-closed).
func decodeContactChanges(raw []byte, masked bool) []ContactFieldChange {
	var changes []ContactFieldChange
	if err := json.Unmarshal(raw, &changes); err != nil {
		return []ContactFieldChange{}
	}
	out := make([]ContactFieldChange, 0, len(changes))
	for _, ch := range changes {
		if masked {
			if _, isPII := piiContactFields[ch.Field]; isPII || !isKnownContactField(ch.Field) {
				ch.From, ch.To, ch.Masked = nil, nil, true
			}
		}
		out = append(out, ch)
	}
	return out
}

func isKnownContactField(field string) bool {
	switch field {
	case ContactFieldDisplayName, ContactFieldPhone, ContactFieldIGUsername, ContactFieldLanguage, ContactFieldLastFilial:
		return true
	default:
		return false
	}
}

// applyContactInput validates input and returns the contact with the requested fields applied.
func applyContactInput(current sqlc.Contact, input UpdateContactInput) (sqlc.Contact, error) {
	next := current

	if input.DisplayName != nil {
		name := strings.Join(strings.Fields(*input.DisplayName), " ")
		if name == "" {
			return next, &ContactValidationError{Field: ContactFieldDisplayName, Message: "Укажите имя пациента"}
		}
		if utf8.RuneCountInString(name) > contactNameMaxLen {
			return next, &ContactValidationError{Field: ContactFieldDisplayName, Message: fmt.Sprintf("Имя длиннее %d символов", contactNameMaxLen)}
		}
		next.DisplayName = name
	}

	if input.Phone != nil {
		raw := strings.TrimSpace(*input.Phone)
		if raw == "" {
			next.Phone = nil
		} else {
			digits := countDigits(raw)
			if digits < 10 || digits > 15 || strings.IndexFunc(raw, isForbiddenPhoneRune) >= 0 {
				return next, &ContactValidationError{Field: ContactFieldPhone, Message: "Некорректный номер телефона. Пример: +7 701 555 01 34"}
			}
			normalized := NormalizePhone(raw)
			next.Phone = &normalized
		}
	}

	if input.IGUsername != nil {
		raw := strings.TrimSpace(*input.IGUsername)
		if raw == "" {
			next.IgUsername = nil
		} else {
			normalized := NormalizeIGUsername(raw)
			if !isValidIGUsername(normalized) {
				return next, &ContactValidationError{Field: ContactFieldIGUsername, Message: "Некорректный Instagram. Допустимы латиница, цифры, точка и подчёркивание"}
			}
			next.IgUsername = &normalized
		}
	}

	if input.Language != nil {
		lang := strings.ToLower(strings.TrimSpace(*input.Language))
		if !isAllowedContactLanguage(lang) {
			return next, &ContactValidationError{Field: ContactFieldLanguage, Message: "Язык должен быть одним из: ru, kk, en"}
		}
		next.Language = lang
	}

	if input.LastFilial != nil {
		filial := strings.Join(strings.Fields(*input.LastFilial), " ")
		if filial == "" {
			next.LastFilial = nil
		} else {
			if utf8.RuneCountInString(filial) > contactFilialMaxLen {
				return next, &ContactValidationError{Field: ContactFieldLastFilial, Message: fmt.Sprintf("Название филиала длиннее %d символов", contactFilialMaxLen)}
			}
			next.LastFilial = &filial
		}
	}

	if next.Phone == nil && next.IgUsername == nil {
		return next, &ContactValidationError{Field: ContactFieldPhone, Message: "Оставьте хотя бы один способ связи: телефон или Instagram"}
	}
	return next, nil
}

func diffContact(before, after sqlc.Contact) []ContactFieldChange {
	changes := make([]ContactFieldChange, 0, 5)
	add := func(field string, from, to *string) {
		if ptrString(from) == ptrString(to) && (from == nil) == (to == nil) {
			return
		}
		changes = append(changes, ContactFieldChange{Field: field, From: copyStringPtr(from), To: copyStringPtr(to)})
	}
	add(ContactFieldDisplayName, &before.DisplayName, &after.DisplayName)
	add(ContactFieldPhone, before.Phone, after.Phone)
	add(ContactFieldIGUsername, before.IgUsername, after.IgUsername)
	add(ContactFieldLanguage, &before.Language, &after.Language)
	add(ContactFieldLastFilial, before.LastFilial, after.LastFilial)
	return changes
}

func ptrString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// phoneSearchDigits turns a search query that looks like a phone ("8 701 555-01-34", "7015550134")
// into the digits stored in contacts.phone ("77015550134"). Returns "" for non-phone queries.
func phoneSearchDigits(query string) string {
	if query == "" || strings.IndexFunc(query, isForbiddenPhoneRune) >= 0 {
		return ""
	}
	digits := make([]rune, 0, len(query))
	for _, r := range query {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return ""
	}
	d := string(digits)
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	return d
}

// isForbiddenPhoneRune reports characters that cannot appear in a typed phone number.
func isForbiddenPhoneRune(r rune) bool {
	if unicode.IsDigit(r) || unicode.IsSpace(r) {
		return false
	}
	switch r {
	case '+', '-', '(', ')', '.':
		return false
	default:
		return true
	}
}

func countDigits(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsDigit(r) {
			n++
		}
	}
	return n
}

func isValidIGUsername(handle string) bool {
	name := strings.TrimPrefix(handle, "@")
	if name == "" || len(name) > 30 {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '.' && r != '_' {
			return false
		}
	}
	return true
}

func isAllowedContactLanguage(lang string) bool {
	for _, l := range ContactLanguages {
		if l == lang {
			return true
		}
	}
	return false
}

// contactAliasStore loads previous patient names recorded in contact_events.
type contactAliasStore interface {
	ListContactPreviousNamesByOrg(ctx context.Context, organizationID string) ([]sqlc.ListContactPreviousNamesByOrgRow, error)
}

// contactNameAliases maps contact_id → names the patient had before a correction.
// Texts written before the correction (timeline, AI summary, messages) still contain the old name,
// so masking for topmd_support must redact those names too, not only the current one.
type contactNameAliases map[string][]string

func loadContactNameAliases(ctx context.Context, store contactAliasStore, orgID string) (contactNameAliases, error) {
	rows, err := store.ListContactPreviousNamesByOrg(ctx, orgID)
	if err != nil {
		return nil, fmt.Errorf("list previous contact names: %w", err)
	}
	out := make(contactNameAliases, len(rows))
	for _, r := range rows {
		key := FormatUUID(r.ContactID)
		out[key] = append(out[key], r.PreviousName)
	}
	return out, nil
}

// text redacts previous names of the contact from text using the same masked label as the current name.
func (a contactNameAliases) text(contactID pgtype.UUID, phone *string, text string) string {
	if len(a) == 0 || text == "" {
		return text
	}
	for _, name := range a[FormatUUID(contactID)] {
		text = redactContactPIIFromText(text, sqlc.Contact{ID: contactID, DisplayName: name, Phone: phone})
	}
	return text
}

// metadata redacts previous names of the contact from string values of lead_events.metadata.
func (a contactNameAliases) metadata(contactID pgtype.UUID, phone *string, raw json.RawMessage) json.RawMessage {
	if len(a) == 0 {
		return raw
	}
	for _, name := range a[FormatUUID(contactID)] {
		raw = redactLeadEventMetadataPII(raw, sqlc.Contact{ID: contactID, DisplayName: name, Phone: phone})
	}
	return raw
}

// redactLead applies previous-name redaction to a masked lead DTO.
func (a contactNameAliases) redactLead(dto *LeadDTO, contactID pgtype.UUID, phone *string) {
	dto.Need = a.text(contactID, phone, dto.Need)
	dto.AISummary = a.text(contactID, phone, dto.AISummary)
}

// aliasesFromHistory collects previous display names from already loaded contact_events rows.
func aliasesFromHistory(contactID pgtype.UUID, rows []sqlc.ListContactEventsByContactRow) contactNameAliases {
	out := contactNameAliases{}
	key := FormatUUID(contactID)
	for _, r := range rows {
		var changes []ContactFieldChange
		if err := json.Unmarshal(r.Changes, &changes); err != nil {
			continue
		}
		for _, ch := range changes {
			if ch.Field == ContactFieldDisplayName && ch.From != nil && strings.TrimSpace(*ch.From) != "" {
				out[key] = append(out[key], *ch.From)
			}
		}
	}
	return out
}
