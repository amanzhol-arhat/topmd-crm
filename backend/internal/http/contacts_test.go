package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

// ---------- fakeSecurityStore: CRM-17 contact card methods ----------

func (s *fakeSecurityStore) GetContactByIDForUpdate(ctx context.Context, arg sqlc.GetContactByIDForUpdateParams) (sqlc.Contact, error) {
	return s.GetContactByID(ctx, sqlc.GetContactByIDParams(arg))
}

func (s *fakeSecurityStore) UpdateContact(_ context.Context, arg sqlc.UpdateContactParams) (sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := service.FormatUUID(arg.ID)
	c, ok := s.contacts[key]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.Contact{}, pgx.ErrNoRows
	}
	for otherID, other := range s.contacts {
		if otherID == key || other.OrganizationID != arg.OrganizationID {
			continue
		}
		if sameStringPtr(other.Phone, arg.Phone) || sameStringPtr(other.IgUsername, arg.IgUsername) {
			return sqlc.Contact{}, &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"}
		}
	}
	c.DisplayName = arg.DisplayName
	c.Phone = arg.Phone
	c.IgUsername = arg.IgUsername
	c.Language = arg.Language
	c.LastFilial = arg.LastFilial
	s.contacts[key] = c
	return c, nil
}

func sameStringPtr(a, b *string) bool {
	return a != nil && b != nil && *a == *b
}

type contactStats struct {
	count  int32
	lastAt pgtype.Timestamptz
}

func (s *fakeSecurityStore) listContactsFiltered(arg sqlc.ListContactsWithStatsFilteredParams, stats map[string]contactStats) []sqlc.ListContactsWithStatsFilteredRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := strings.ToLower(arg.Query)
	contains := func(v *string, needle string) bool {
		return v != nil && strings.Contains(strings.ToLower(*v), needle)
	}
	out := make([]sqlc.ListContactsWithStatsFilteredRow, 0)
	for id, c := range s.contacts {
		if c.OrganizationID != arg.OrganizationID {
			continue
		}
		match := q == "" || contains(c.LastFilial, q)
		if !match && arg.SearchPii {
			name := c.DisplayName
			match = contains(&name, q) || contains(c.Phone, q) || contains(c.IgUsername, q)
			if !match && arg.PhoneDigits != "" && c.Phone != nil {
				match = strings.Contains(onlyDigits(*c.Phone), arg.PhoneDigits)
			}
		}
		if !match {
			continue
		}
		st := stats[id]
		out = append(out, sqlc.ListContactsWithStatsFilteredRow{
			ID:             c.ID,
			OrganizationID: c.OrganizationID,
			DisplayName:    c.DisplayName,
			Phone:          c.Phone,
			IgUsername:     c.IgUsername,
			Language:       c.Language,
			LastFilial:     c.LastFilial,
			CreatedAt:      c.CreatedAt,
			LeadsCount:     st.count,
			LastLeadAt:     st.lastAt,
		})
	}
	return out
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (s *fakeSecurityStore) ListContactsWithStatsFiltered(_ context.Context, arg sqlc.ListContactsWithStatsFilteredParams) ([]sqlc.ListContactsWithStatsFilteredRow, error) {
	return s.listContactsFiltered(arg, nil), nil
}

func (s *fakeSecurityStore) ListLeadsByContact(_ context.Context, _ sqlc.ListLeadsByContactParams) ([]sqlc.Lead, error) {
	return []sqlc.Lead{}, nil
}

func (s *fakeSecurityStore) ListDialogsByContact(_ context.Context, _ sqlc.ListDialogsByContactParams) ([]sqlc.ListDialogsByContactRow, error) {
	return []sqlc.ListDialogsByContactRow{}, nil
}

func (s *fakeSecurityStore) ListLeadEventsByContactAndActions(_ context.Context, _ sqlc.ListLeadEventsByContactAndActionsParams) ([]sqlc.ListLeadEventsByContactAndActionsRow, error) {
	return []sqlc.ListLeadEventsByContactAndActionsRow{}, nil
}

func (s *fakeSecurityStore) CreateContactEvent(_ context.Context, arg sqlc.CreateContactEventParams) (sqlc.ContactEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[service.FormatUUID(arg.ContactID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.ContactEvent{}, pgx.ErrNoRows
	}
	seq := len(s.contactEvents) + 1
	ev := sqlc.ContactEvent{
		ID:             pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x0c, byte(seq)}, Valid: true},
		OrganizationID: c.OrganizationID,
		ContactID:      c.ID,
		ActorID:        arg.ActorID,
		Kind:           arg.Kind,
		Changes:        arg.Changes,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC().Add(time.Duration(seq) * time.Millisecond), Valid: true},
	}
	s.contactEvents = append(s.contactEvents, ev)
	return ev, nil
}

func (s *fakeSecurityStore) ListContactEventsByContact(_ context.Context, arg sqlc.ListContactEventsByContactParams) ([]sqlc.ListContactEventsByContactRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListContactEventsByContactRow, 0)
	for i := len(s.contactEvents) - 1; i >= 0; i-- {
		ev := s.contactEvents[i]
		if ev.OrganizationID != arg.OrganizationID || ev.ContactID != arg.ContactID {
			continue
		}
		actorName := ""
		for _, u := range s.users {
			if u.ID == ev.ActorID && u.OrganizationID == ev.OrganizationID {
				actorName = u.FullName
			}
		}
		out = append(out, sqlc.ListContactEventsByContactRow{
			ID:             ev.ID,
			OrganizationID: ev.OrganizationID,
			ContactID:      ev.ContactID,
			ActorID:        ev.ActorID,
			Kind:           ev.Kind,
			Changes:        ev.Changes,
			CreatedAt:      ev.CreatedAt,
			ActorName:      actorName,
		})
	}
	return out, nil
}

func (s *fakeSecurityStore) ListContactPreviousNamesByOrg(_ context.Context, organizationID string) ([]sqlc.ListContactPreviousNamesByOrgRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListContactPreviousNamesByOrgRow, 0)
	for _, ev := range s.contactEvents {
		if ev.OrganizationID != organizationID {
			continue
		}
		var changes []struct {
			Field string  `json:"field"`
			From  *string `json:"from"`
		}
		_ = json.Unmarshal(ev.Changes, &changes)
		for _, ch := range changes {
			if ch.Field == "display_name" && ch.From != nil && *ch.From != "" {
				out = append(out, sqlc.ListContactPreviousNamesByOrgRow{ContactID: ev.ContactID, PreviousName: *ch.From})
			}
		}
	}
	return out, nil
}

// ---------- fakeLeadStore: leads and 1C events of a contact ----------

func (s *fakeLeadStore) ListContactsWithStatsFiltered(_ context.Context, arg sqlc.ListContactsWithStatsFilteredParams) ([]sqlc.ListContactsWithStatsFilteredRow, error) {
	s.leadMu.Lock()
	stats := make(map[string]contactStats)
	for _, l := range s.leads {
		if l.OrganizationID != arg.OrganizationID {
			continue
		}
		key := service.FormatUUID(l.ContactID)
		st := stats[key]
		st.count++
		if !st.lastAt.Valid || l.CreatedAt.Time.After(st.lastAt.Time) {
			st.lastAt = l.CreatedAt
		}
		stats[key] = st
	}
	s.leadMu.Unlock()
	return s.listContactsFiltered(arg, stats), nil
}

func (s *fakeLeadStore) ListLeadsByContact(_ context.Context, arg sqlc.ListLeadsByContactParams) ([]sqlc.Lead, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	out := make([]sqlc.Lead, 0)
	for _, l := range s.leads {
		if l.OrganizationID == arg.OrganizationID && l.ContactID == arg.ContactID {
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *fakeLeadStore) ListLeadEventsByContactAndActions(_ context.Context, arg sqlc.ListLeadEventsByContactAndActionsParams) ([]sqlc.ListLeadEventsByContactAndActionsRow, error) {
	s.leadMu.Lock()
	defer s.leadMu.Unlock()
	out := make([]sqlc.ListLeadEventsByContactAndActionsRow, 0)
	for key, l := range s.leads {
		if l.OrganizationID != arg.OrganizationID || l.ContactID != arg.ContactID {
			continue
		}
		for _, ev := range s.events[key] {
			var meta map[string]any
			_ = json.Unmarshal(ev.Metadata, &meta)
			action, _ := meta["action"].(string)
			for _, a := range arg.Actions {
				if a == action {
					out = append(out, sqlc.ListLeadEventsByContactAndActionsRow{
						ID: ev.ID, LeadID: ev.LeadID, LeadCode: l.Code, ActorType: ev.ActorType,
						Kind: ev.Kind, Body: ev.Body, Metadata: ev.Metadata, CreatedAt: ev.CreatedAt,
					})
				}
			}
		}
	}
	return out, nil
}

type fakeContactTxRunner struct {
	store service.ContactStore
}

func (r fakeContactTxRunner) RunInTx(_ context.Context, fn func(txStore service.ContactStore) error) error {
	return fn(r.store)
}

// ---------- router & helpers ----------

const (
	contactAigul   = "00000000-0000-4000-8000-000000000301" // rakhat, +77015550134, leads L-1041, L-1039
	contactAruzhan = "00000000-0000-4000-8000-000000000302" // rakhat, @aru_k
	contactDaniyar = "00000000-0000-4000-8000-000000000311" // ndda
)

func newContactsTestRouter(t *testing.T) (http.Handler, *fakeLeadStore) {
	t.Helper()
	store := newFakeLeadStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// A 1C booking of L-1039 whose body mentions the patient by name (must be redacted for support).
	bookedLead := "00000000-0000-4000-8000-000000000403"
	store.events[bookedLead] = append(store.events[bookedLead], sqlc.LeadEvent{
		ID:        mustTestUUID(t, "00000000-0000-4000-8000-000000006901"),
		LeadID:    mustTestUUID(t, bookedLead),
		ActorType: service.ActorTypeOperator,
		Kind:      "Запись в 1С",
		Body:      "Айгуль Нурланова записана к терапевту Иванову, 07.12 10:00",
		Metadata: []byte(`{"action":"lead.book_1c","external_ref":"1c-rakhat-1039","doctor_name":"Иванов И.И.",` +
			`"branch_name":"Жетысу","date":"2026-12-07","time":"10:00"}`),
		CreatedAt: pgtype.Timestamptz{Time: store.now.Add(-200 * time.Minute), Valid: true},
	})

	contactSvc := service.NewContactService(store, logger)
	contactSvc.SetTxRunner(fakeContactTxRunner{store: store})

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Health:   service.NewHealthService(nil, nil, "fixtures"),
		Auth:     service.NewAuthService(store, "test-jwt-secret-key-for-crm17-contacts", time.Hour),
		Contacts: contactSvc,
		Leads:    service.NewLeadService(store, store, logger),
	})
	return router, store
}

func doContactRequest(t *testing.T, router http.Handler, cookie *http.Cookie, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

type contactListResponse struct {
	Items []struct {
		ID          string     `json:"id"`
		DisplayName string     `json:"display_name"`
		Phone       *string    `json:"phone"`
		PIIMasked   bool       `json:"pii_masked"`
		LeadsCount  int        `json:"leads_count"`
		LastLeadAt  *time.Time `json:"last_lead_at"`
	} `json:"items"`
}

type contactCardResponse struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Phone       *string `json:"phone"`
	IGUsername  *string `json:"ig_username"`
	Language    string  `json:"language"`
	LastFilial  *string `json:"last_filial"`
	PIIMasked   bool    `json:"pii_masked"`
	Leads       []struct {
		Code string `json:"code"`
	} `json:"leads"`
	Dialogs  []json.RawMessage `json:"dialogs"`
	Bookings []struct {
		LeadCode    string `json:"lead_code"`
		Action      string `json:"action"`
		Body        string `json:"body"`
		ExternalRef string `json:"external_ref"`
		DoctorName  string `json:"doctor_name"`
	} `json:"bookings"`
	History []struct {
		Kind      string `json:"kind"`
		ActorName string `json:"actor_name"`
		Changes   []struct {
			Field  string  `json:"field"`
			From   *string `json:"from"`
			To     *string `json:"to"`
			Masked bool    `json:"masked"`
		} `json:"changes"`
	} `json:"history"`
}

func decodeContactBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode body: %v; body=%s", err, rec.Body.String())
	}
	return out
}

// ---------- tests ----------

func TestContactsAPI_ListSearchAndIsolation(t *testing.T) {
	router, _ := newContactsTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaOp := loginAs(t, router, "operator@ndda.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)
	team := loginAs(t, router, "team@topmd.kz", testPassword)

	tests := []struct {
		name      string
		cookie    *http.Cookie
		query     string
		wantCode  int
		wantNames []string
	}{
		{"rakhat operator sees only own clinic", rakhatOp, "", http.StatusOK, []string{"Айгуль Нурланова", "Аружан К."}},
		{"search by phone typed with 8 and spaces", rakhatOp, "8 701 555 01 34", http.StatusOK, []string{"Айгуль Нурланова"}},
		{"search by phone tail", rakhatOp, "0134", http.StatusOK, []string{"Айгуль Нурланова"}},
		{"search by name is case-insensitive", rakhatOp, "аружан", http.StatusOK, []string{"Аружан К."}},
		{"search by instagram", rakhatOp, "aru_k", http.StatusOK, []string{"Аружан К."}},
		{"ndda operator cannot find rakhat patient", nddaOp, "Айгуль", http.StatusOK, []string{}},
		{"ndda operator cannot find rakhat phone", nddaOp, "+77015550134", http.StatusOK, []string{}},
		{"support PII search is disabled", support, "Айгуль", http.StatusOK, []string{}},
		{"topmd_team is forbidden", team, "", http.StatusForbidden, nil},
		{"anonymous is unauthorized", nil, "", http.StatusUnauthorized, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := "/api/contacts"
			if tc.query != "" {
				path += "?q=" + strings.ReplaceAll(tc.query, " ", "+")
			}
			rec := doContactRequest(t, router, tc.cookie, http.MethodGet, path, nil)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantNames == nil {
				return
			}
			resp := decodeContactBody[contactListResponse](t, rec)
			got := make(map[string]bool)
			for _, it := range resp.Items {
				got[it.DisplayName] = true
			}
			if len(resp.Items) != len(tc.wantNames) {
				t.Fatalf("items = %d (%v), want %v", len(resp.Items), got, tc.wantNames)
			}
			for _, n := range tc.wantNames {
				if !got[n] {
					t.Fatalf("missing %q in %v", n, got)
				}
			}
		})
	}

	t.Run("lead stats are returned for the list", func(t *testing.T) {
		rec := doContactRequest(t, router, rakhatOp, http.MethodGet, "/api/contacts", nil)
		resp := decodeContactBody[contactListResponse](t, rec)
		for _, it := range resp.Items {
			if it.ID == contactAigul && (it.LeadsCount != 2 || it.LastLeadAt == nil) {
				t.Fatalf("Айгуль stats = %d / %v, want 2 leads with last_lead_at", it.LeadsCount, it.LastLeadAt)
			}
		}
	})

	t.Run("support list is masked", func(t *testing.T) {
		rec := doContactRequest(t, router, support, http.MethodGet, "/api/contacts?organization_id=rakhat", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, leak := range []string{"Айгуль", "+77015550134", "aru_k"} {
			if strings.Contains(body, leak) {
				t.Fatalf("support list leaked %q: %s", leak, body)
			}
		}
		if !strings.Contains(body, "+7 ••• ••• 0134") {
			t.Fatalf("support list must contain masked phone: %s", body)
		}
	})
}

func TestContactsAPI_CardHistoryAndIsolation(t *testing.T) {
	router, _ := newContactsTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaOp := loginAs(t, router, "operator@ndda.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)
	team := loginAs(t, router, "team@topmd.kz", testPassword)

	rec := doContactRequest(t, router, rakhatOp, http.MethodGet, "/api/contacts/"+contactAigul, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET card status = %d; body=%s", rec.Code, rec.Body.String())
	}
	card := decodeContactBody[contactCardResponse](t, rec)
	if card.DisplayName != "Айгуль Нурланова" || card.Phone == nil || *card.Phone != "+77015550134" {
		t.Fatalf("unexpected card: %+v", card)
	}
	codes := map[string]bool{}
	for _, l := range card.Leads {
		codes[l.Code] = true
	}
	if len(card.Leads) != 2 || !codes["L-1041"] || !codes["L-1039"] {
		t.Fatalf("card leads = %v, want L-1041 and L-1039", codes)
	}
	if len(card.Bookings) != 1 || card.Bookings[0].LeadCode != "L-1039" ||
		card.Bookings[0].ExternalRef != "1c-rakhat-1039" || card.Bookings[0].DoctorName != "Иванов И.И." {
		t.Fatalf("card bookings = %+v", card.Bookings)
	}
	if card.Dialogs == nil || card.History == nil {
		t.Fatalf("dialogs and history must be arrays, got %s", rec.Body.String())
	}

	isolation := []struct {
		name     string
		cookie   *http.Cookie
		method   string
		path     string
		body     any
		wantCode int
	}{
		{"ndda operator GET rakhat card by direct link", nddaOp, http.MethodGet, "/api/contacts/" + contactAigul, nil, http.StatusNotFound},
		{"ndda operator PATCH rakhat card", nddaOp, http.MethodPatch, "/api/contacts/" + contactAigul, map[string]any{"display_name": "Взлом"}, http.StatusNotFound},
		{"rakhat operator GET ndda card", rakhatOp, http.MethodGet, "/api/contacts/" + contactDaniyar, nil, http.StatusNotFound},
		{"support cannot PATCH", support, http.MethodPatch, "/api/contacts/" + contactAigul, map[string]any{"display_name": "X"}, http.StatusForbidden},
		{"team cannot GET", team, http.MethodGet, "/api/contacts/" + contactAigul, nil, http.StatusForbidden},
		{"team cannot PATCH", team, http.MethodPatch, "/api/contacts/" + contactAigul, map[string]any{"display_name": "X"}, http.StatusForbidden},
		{"invalid uuid", rakhatOp, http.MethodGet, "/api/contacts/not-a-uuid", nil, http.StatusBadRequest},
	}
	for _, tc := range isolation {
		t.Run(tc.name, func(t *testing.T) {
			rec := doContactRequest(t, router, tc.cookie, tc.method, tc.path, tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if strings.Contains(rec.Body.String(), "Айгуль") {
				t.Fatalf("response leaked patient name: %s", rec.Body.String())
			}
		})
	}

	t.Run("support card is masked and bookings are redacted", func(t *testing.T) {
		rec := doContactRequest(t, router, support, http.MethodGet, "/api/contacts/"+contactAigul+"?organization_id=rakhat", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, leak := range []string{"Айгуль", "Нурланова", "+77015550134"} {
			if strings.Contains(body, leak) {
				t.Fatalf("support card leaked %q: %s", leak, body)
			}
		}
		card := decodeContactBody[contactCardResponse](t, rec)
		if !card.PIIMasked || card.Phone == nil || *card.Phone != "+7 ••• ••• 0134" || len(card.Leads) != 2 || len(card.Bookings) != 1 {
			t.Fatalf("unexpected support card: %+v", card)
		}
	})
}

func TestContactsAPI_UpdateWritesHistoryAndAudit(t *testing.T) {
	router, store := newContactsTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	support := loginAs(t, router, "support@topmd.kz", testPassword)

	path := "/api/contacts/" + contactAigul
	rec := doContactRequest(t, router, rakhatOp, http.MethodPatch, path, map[string]any{
		"display_name": "  Айгуль   Нурланқызы ",
		"language":     "kk",
		"last_filial":  "Тлендиева",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH status = %d; body=%s", rec.Code, rec.Body.String())
	}
	card := decodeContactBody[contactCardResponse](t, rec)
	if card.DisplayName != "Айгуль Нурланқызы" || card.Language != "kk" || card.LastFilial == nil || *card.LastFilial != "Тлендиева" {
		t.Fatalf("PATCH did not apply: %+v", card)
	}
	if len(card.Leads) != 2 {
		t.Fatalf("card after PATCH must still show leads, got %d", len(card.Leads))
	}
	if len(card.History) != 1 || card.History[0].Kind != service.ActionContactUpdate || len(card.History[0].Changes) != 3 {
		t.Fatalf("history = %+v, want 1 event with 3 changes", card.History)
	}
	if card.History[0].ActorName != "Оператор 1 (Айгерим)" {
		t.Fatalf("history actor = %q", card.History[0].ActorName)
	}
	nameChange := card.History[0].Changes[0]
	if nameChange.Field != "display_name" || nameChange.From == nil || *nameChange.From != "Айгуль Нурланова" ||
		nameChange.To == nil || *nameChange.To != "Айгуль Нурланқызы" {
		t.Fatalf("name change = %+v", nameChange)
	}

	audit := store.auditLogs[len(store.auditLogs)-1]
	if audit.Action != service.ActionContactUpdate || audit.EntityType != "contact" || audit.EntityID != contactAigul || audit.OrganizationID != "rakhat" {
		t.Fatalf("audit log = %+v", audit)
	}

	t.Run("lead card shows the corrected name", func(t *testing.T) {
		rec := doContactRequest(t, router, rakhatOp, http.MethodGet, "/api/leads/L-1041", nil)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Айгуль Нурланқызы") {
			t.Fatalf("lead card status = %d, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("no-op PATCH writes nothing", func(t *testing.T) {
		auditBefore, eventsBefore := len(store.auditLogs), len(store.contactEvents)
		rec := doContactRequest(t, router, rakhatOp, http.MethodPatch, path, map[string]any{"display_name": "Айгуль Нурланқызы"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		if len(store.auditLogs) != auditBefore || len(store.contactEvents) != eventsBefore {
			t.Fatalf("no-op PATCH must not write audit/history")
		}
	})

	t.Run("phone is normalized and recorded", func(t *testing.T) {
		rec := doContactRequest(t, router, rakhatOp, http.MethodPatch, path, map[string]any{"phone": "8 (701) 555-01-35"})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		card := decodeContactBody[contactCardResponse](t, rec)
		if card.Phone == nil || *card.Phone != "+77015550135" || len(card.History) != 2 {
			t.Fatalf("phone = %v, history = %d", card.Phone, len(card.History))
		}
	})

	t.Run("support sees history without PII values", func(t *testing.T) {
		rec := doContactRequest(t, router, support, http.MethodGet, path+"?organization_id=rakhat", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d; body=%s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		for _, leak := range []string{"Айгуль", "Нурланова", "Нурланқызы", "+77015550134", "+77015550135"} {
			if strings.Contains(body, leak) {
				t.Fatalf("support history leaked %q: %s", leak, body)
			}
		}
		// Old texts written before the correction must not leak the previous name either.
		for _, leadPath := range []string{"/api/leads/L-1039?organization_id=rakhat", "/api/leads?organization_id=rakhat"} {
			leadRec := doContactRequest(t, router, support, http.MethodGet, leadPath, nil)
			if leadRec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d; body=%s", leadPath, leadRec.Code, leadRec.Body.String())
			}
			if strings.Contains(leadRec.Body.String(), "Нурланова") || strings.Contains(leadRec.Body.String(), "Айгуль") {
				t.Fatalf("GET %s leaked previous name: %s", leadPath, leadRec.Body.String())
			}
		}

		card := decodeContactBody[contactCardResponse](t, rec)
		for _, ev := range card.History {
			for _, ch := range ev.Changes {
				isPII := ch.Field == "display_name" || ch.Field == "phone" || ch.Field == "ig_username"
				if isPII && (!ch.Masked || ch.From != nil || ch.To != nil) {
					t.Fatalf("PII change not masked for support: %+v", ch)
				}
				if ch.Field == "language" && (ch.To == nil || *ch.To != "kk") {
					t.Fatalf("non-PII change must stay visible: %+v", ch)
				}
			}
		}
	})
}

func TestContactsAPI_UpdateValidation(t *testing.T) {
	router, store := newContactsTestRouter(t)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	admin := loginAs(t, router, "admin@rakhat.kz", testPassword)

	tests := []struct {
		name      string
		cookie    *http.Cookie
		contact   string
		body      any
		wantCode  int
		wantField string
		wantCode2 string
	}{
		{"empty name", rakhatOp, contactAigul, map[string]any{"display_name": "   "}, http.StatusBadRequest, "display_name", "invalid_contact"},
		{"phone with letters", rakhatOp, contactAigul, map[string]any{"phone": "+7 701 abc"}, http.StatusBadRequest, "phone", "invalid_contact"},
		{"phone too short", rakhatOp, contactAigul, map[string]any{"phone": "12345"}, http.StatusBadRequest, "phone", "invalid_contact"},
		{"bad instagram", rakhatOp, contactAruzhan, map[string]any{"ig_username": "@aru k!"}, http.StatusBadRequest, "ig_username", "invalid_contact"},
		{"unknown language", rakhatOp, contactAigul, map[string]any{"language": "de"}, http.StatusBadRequest, "language", "invalid_contact"},
		{"cannot remove the only contact method", rakhatOp, contactAigul, map[string]any{"phone": ""}, http.StatusBadRequest, "phone", "invalid_contact"},
		{"phone of another patient", rakhatOp, contactAruzhan, map[string]any{"phone": "+77015550134"}, http.StatusConflict, "", "contact_conflict"},
		{"malformed json", rakhatOp, contactAigul, "{", http.StatusBadRequest, "", ""},
		{"admin may fix instagram", admin, contactAruzhan, map[string]any{"ig_username": "Aru_K.Official"}, http.StatusOK, "", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			eventsBefore := len(store.contactEvents)
			rec := doContactRequest(t, router, tc.cookie, http.MethodPatch, "/api/contacts/"+tc.contact, tc.body)
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode != http.StatusOK {
				if len(store.contactEvents) != eventsBefore {
					t.Fatalf("rejected PATCH must not write history")
				}
				var errResp struct {
					Error string `json:"error"`
					Code  string `json:"code"`
					Field string `json:"field"`
				}
				_ = json.Unmarshal(rec.Body.Bytes(), &errResp)
				if errResp.Code != tc.wantCode2 || errResp.Field != tc.wantField || errResp.Error == "" {
					t.Fatalf("error body = %+v, want code %q field %q", errResp, tc.wantCode2, tc.wantField)
				}
			}
		})
	}

	c := store.contacts[contactAruzhan]
	if c.IgUsername == nil || *c.IgUsername != "@aru_k.official" {
		t.Fatalf("instagram must be normalized, got %v", c.IgUsername)
	}
}
