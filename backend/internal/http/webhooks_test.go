package httpapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/adapters"
	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type httpWebhookFakeStore struct {
	mu       sync.Mutex
	orgs     map[string]sqlc.Organization
	users    map[string]sqlc.User
	contacts map[string]sqlc.Contact
	leads    map[string]sqlc.Lead
	events   map[string][]sqlc.LeadEvent
	dialogs  map[string]sqlc.Dialog
	messages map[string][]sqlc.Message
	tasks    map[string]sqlc.Task
	nextSeq  int
}

func newHTTPWebhookFakeStore() *httpWebhookFakeStore {
	s := &httpWebhookFakeStore{
		orgs:     make(map[string]sqlc.Organization),
		users:    make(map[string]sqlc.User),
		contacts: make(map[string]sqlc.Contact),
		leads:    make(map[string]sqlc.Lead),
		events:   make(map[string][]sqlc.LeadEvent),
		dialogs:  make(map[string]sqlc.Dialog),
		messages: make(map[string][]sqlc.Message),
		tasks:    make(map[string]sqlc.Task),
		nextSeq:  10,
	}
	addUser := func(id, orgID, email, name string, role service.Role) {
		uid, _ := service.ParseUUID(id)
		s.users[id] = sqlc.User{
			ID:             uid,
			OrganizationID: orgID,
			Email:          email,
			FullName:       name,
			Role:           string(role),
			IsActive:       true,
			TokenVersion:   1,
		}
	}
	addUser("00000000-0000-4000-8000-000000000101", "rakhat", "operator@rakhat.kz", "Оператор 1", service.RoleClinicOperator)
	addUser("00000000-0000-4000-8000-000000000103", "ndda", "operator@ndda.kz", "Оператор NDDA", service.RoleClinicOperator)
	addUser("00000000-0000-4000-8000-000000000104", "topmd_internal", "team@topmd.kz", "Команда TopMD", service.RoleTopMDTeam)
	addUser("00000000-0000-4000-8000-000000000105", "topmd_internal", "support@topmd.kz", "Поддержка TopMD", service.RoleTopMDSupport)
	s.orgs["rakhat"] = sqlc.Organization{
		ID:       "rakhat",
		Name:     "Клиника «Рахат»",
		Settings: []byte(`{"timezone":"Asia/Almaty","working_hours":"08:00-20:00","support_access":true}`),
	}
	s.orgs["ndda"] = sqlc.Organization{
		ID:       "ndda",
		Name:     "NDDA",
		Settings: []byte(`{"timezone":"Asia/Almaty","working_hours":"09:00-19:00","support_access":true}`),
	}
	s.orgs["topmd_internal"] = sqlc.Organization{
		ID:       "topmd_internal",
		Name:     "TopMD",
		Settings: []byte(`{"timezone":"Asia/Almaty","support_access":false}`),
	}
	return s
}

func (f *httpWebhookFakeStore) nextUUID() pgtype.UUID {
	f.nextSeq++
	var b [16]byte
	b[14] = byte(f.nextSeq >> 8)
	b[15] = byte(f.nextSeq)
	b[6] = 0x40
	b[8] = 0x80
	return pgtype.UUID{Bytes: b, Valid: true}
}

func (f *httpWebhookFakeStore) RunInTx(_ context.Context, fn func(txStore service.WebhookStore) error) error {
	return fn(f)
}

func (f *httpWebhookFakeStore) GetUserByEmail(_ context.Context, email string) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if u.Email == email {
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) GetUserByID(_ context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[service.FormatUUID(arg.ID)]
	if !ok || u.OrganizationID != arg.OrganizationID {
		return sqlc.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (f *httpWebhookFakeStore) GetOrganizationByID(_ context.Context, id string) (sqlc.Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	o, ok := f.orgs[id]
	if !ok {
		return sqlc.Organization{}, pgx.ErrNoRows
	}
	return o, nil
}

func (f *httpWebhookFakeStore) ListOrganizations(_ context.Context) ([]sqlc.Organization, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sqlc.Organization, 0, len(f.orgs))
	for _, o := range f.orgs {
		out = append(out, o)
	}
	return out, nil
}

func (f *httpWebhookFakeStore) GetContactByID(_ context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.contacts[service.FormatUUID(arg.ID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.Contact{}, pgx.ErrNoRows
	}
	return c, nil
}

func (f *httpWebhookFakeStore) GetContactByPhone(_ context.Context, arg sqlc.GetContactByPhoneParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			return c, nil
		}
	}
	return sqlc.Contact{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) GetContactByIGUsername(_ context.Context, arg sqlc.GetContactByIGUsernameParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.IgUsername != nil && arg.IgUsername != nil && *c.IgUsername == *arg.IgUsername {
			return c, nil
		}
	}
	return sqlc.Contact{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) UpsertContactByPhone(_ context.Context, arg sqlc.UpsertContactByPhoneParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.Phone != nil && arg.Phone != nil && *c.Phone == *arg.Phone {
			f.contacts[k] = c
			return c, nil
		}
	}
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[service.FormatUUID(id)] = c
	return c, nil
}

func (f *httpWebhookFakeStore) UpsertContactByIGUsername(_ context.Context, arg sqlc.UpsertContactByIGUsernameParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, c := range f.contacts {
		if c.OrganizationID == arg.OrganizationID && c.IgUsername != nil && arg.IgUsername != nil && *c.IgUsername == *arg.IgUsername {
			f.contacts[k] = c
			return c, nil
		}
	}
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[service.FormatUUID(id)] = c
	return c, nil
}

func (f *httpWebhookFakeStore) CreateContact(_ context.Context, arg sqlc.CreateContactParams) (sqlc.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	c := sqlc.Contact{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		DisplayName:    arg.DisplayName,
		Phone:          arg.Phone,
		IgUsername:     arg.IgUsername,
		Language:       arg.Language,
		LastFilial:     arg.LastFilial,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.contacts[service.FormatUUID(id)] = c
	return c, nil
}

func (f *httpWebhookFakeStore) LockLeadOrgSequence(_ context.Context, _ string) error { return nil }

func (f *httpWebhookFakeStore) NextLeadCodeNumber(_ context.Context, orgID string) (int32, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	maxNum := int32(1000)
	for _, l := range f.leads {
		if l.OrganizationID != orgID {
			continue
		}
		var n int32
		if _, err := fmt.Sscanf(l.Code, "L-%d", &n); err == nil && n > maxNum {
			maxNum = n
		}
	}
	return maxNum + 1, nil
}

func (f *httpWebhookFakeStore) GetLeadByID(_ context.Context, arg sqlc.GetLeadByIDParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	l, ok := f.leads[service.FormatUUID(arg.ID)]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	return l, nil
}

func (f *httpWebhookFakeStore) GetLeadByCode(_ context.Context, arg sqlc.GetLeadByCodeParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.leads {
		if l.OrganizationID == arg.OrganizationID && l.Code == arg.Code {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) FindRecentActiveLeadByContact(_ context.Context, arg sqlc.FindRecentActiveLeadByContactParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.leads {
		if l.OrganizationID == arg.OrganizationID && l.ContactID == arg.ContactID &&
			(l.Status == service.LeadStatusNew || l.Status == service.LeadStatusWork || l.Status == service.LeadStatusCB) &&
			!l.CreatedAt.Time.Before(arg.CreatedAt.Time) {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) FindLatestLeadByContact(_ context.Context, arg sqlc.FindLatestLeadByContactParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.leads {
		if l.OrganizationID == arg.OrganizationID && l.ContactID == arg.ContactID {
			return l, nil
		}
	}
	return sqlc.Lead{}, pgx.ErrNoRows
}

func (f *httpWebhookFakeStore) CreateLead(_ context.Context, arg sqlc.CreateLeadParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	now := time.Now().UTC()
	l := sqlc.Lead{
		ID:             id,
		Code:           arg.Code,
		OrganizationID: arg.OrganizationID,
		ContactID:      arg.ContactID,
		Channel:        arg.Channel,
		LeadType:       arg.LeadType,
		Status:         arg.Status,
		Need:           arg.Need,
		AiSummary:      arg.AiSummary,
		AmountKzt:      arg.AmountKzt,
		AssigneeLabel:  arg.AssigneeLabel,
		CreatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
		UpdatedAt:      pgtype.Timestamptz{Time: now, Valid: true},
	}
	f.leads[service.FormatUUID(id)] = l
	return l, nil
}

func (f *httpWebhookFakeStore) UpdateLead(_ context.Context, arg sqlc.UpdateLeadParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := service.FormatUUID(arg.ID)
	l, ok := f.leads[k]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.Status = arg.Status
	l.Need = arg.Need
	l.AiSummary = arg.AiSummary
	l.AmountKzt = arg.AmountKzt
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	f.leads[k] = l
	return l, nil
}

func (f *httpWebhookFakeStore) TouchLeadUpdatedAt(_ context.Context, arg sqlc.TouchLeadUpdatedAtParams) (sqlc.Lead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := service.FormatUUID(arg.ID)
	l, ok := f.leads[k]
	if !ok || l.OrganizationID != arg.OrganizationID {
		return sqlc.Lead{}, pgx.ErrNoRows
	}
	l.UpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	f.leads[k] = l
	return l, nil
}

func (f *httpWebhookFakeStore) ListLeadEventsByLead(_ context.Context, arg sqlc.ListLeadEventsByLeadParams) ([]sqlc.ListLeadEventsByLeadRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return leadEventRows(f.events[service.FormatUUID(arg.LeadID)]), nil
}

func (f *httpWebhookFakeStore) CreateLeadEvent(_ context.Context, arg sqlc.CreateLeadEventParams) (sqlc.LeadEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ev := sqlc.LeadEvent{
		ID:        f.nextUUID(),
		LeadID:    arg.ID,
		ActorType: arg.ActorType,
		Kind:      arg.Kind,
		Body:      arg.Body,
		Metadata:  arg.Metadata,
		CreatedAt: pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	k := service.FormatUUID(arg.ID)
	f.events[k] = append(f.events[k], ev)
	return ev, nil
}

func (f *httpWebhookFakeStore) GetDialogByExternalChatID(_ context.Context, arg sqlc.GetDialogByExternalChatIDParams) (sqlc.Dialog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := arg.OrganizationID + "|" + arg.Channel + "|" + arg.ExternalChatID
	d, ok := f.dialogs[k]
	if !ok {
		return sqlc.Dialog{}, pgx.ErrNoRows
	}
	return d, nil
}

func (f *httpWebhookFakeStore) UpsertDialogByExternalChat(_ context.Context, arg sqlc.UpsertDialogByExternalChatParams) (sqlc.Dialog, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := arg.OrganizationID + "|" + arg.Channel + "|" + arg.ExternalChatID
	d, ok := f.dialogs[k]
	if !ok {
		d = sqlc.Dialog{
			ID:             f.nextUUID(),
			OrganizationID: arg.OrganizationID,
			Channel:        arg.Channel,
			ExternalChatID: arg.ExternalChatID,
		}
	}
	d.ContactID = arg.ContactID
	d.LeadID = arg.LeadID
	d.State = arg.State
	d.LastMessage = arg.LastMessage
	d.LastMessageAt = arg.LastMessageAt
	f.dialogs[k] = d
	return d, nil
}

func (f *httpWebhookFakeStore) CreateMessage(_ context.Context, arg sqlc.CreateMessageParams) (sqlc.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := sqlc.Message{
		ID:         f.nextUUID(),
		DialogID:   arg.ID,
		SenderType: arg.SenderType,
		Body:       arg.Body,
		CreatedAt:  pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	k := service.FormatUUID(arg.ID)
	f.messages[k] = append(f.messages[k], m)
	return m, nil
}

func (f *httpWebhookFakeStore) CreateTask(_ context.Context, arg sqlc.CreateTaskParams) (sqlc.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextUUID()
	t := sqlc.Task{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		LeadID:         arg.LeadID,
		Scope:          arg.Scope,
		Title:          arg.Title,
		AssigneeLabel:  arg.AssigneeLabel,
		DueAt:          arg.DueAt,
		IsDone:         arg.IsDone,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	f.tasks[service.FormatUUID(id)] = t
	return t, nil
}

func (f *httpWebhookFakeStore) ListTasksByLead(_ context.Context, arg sqlc.ListTasksByLeadParams) ([]sqlc.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]sqlc.Task, 0)
	for _, t := range f.tasks {
		if t.OrganizationID == arg.OrganizationID && t.LeadID == arg.LeadID {
			out = append(out, t)
		}
	}
	return out, nil
}

type sseFrame struct {
	ID    string
	Event string
	Data  string
}

func readSSEFrame(r *bufio.Reader) (sseFrame, error) {
	var frame sseFrame
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return frame, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if frame.Event != "" || frame.Data != "" {
				return frame, nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "id:") {
			frame.ID = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		} else if strings.HasPrefix(line, "event:") {
			frame.Event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			frame.Data = strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		}
	}
}

func newTestWebhookRouter(source, secret string) (http.Handler, *service.AuthService, *httpWebhookFakeStore) {
	store := newHTTPWebhookFakeStore()
	broker := adapters.NewMemoryRealtimeBroker()
	dedup := adapters.NewMemoryDedupStore()
	realtimeSvc := service.NewRealtimeService(broker, store, slog.Default())
	webhookSvc := service.NewWebhookService(store, store, dedup, realtimeSvc, source, slog.Default())
	authSvc := service.NewAuthService(store, "test-jwt-secret-crm7", service.DefaultTokenTTL)

	router := NewRouter(RouterOptions{
		Auth:          authSvc,
		Webhooks:      webhookSvc,
		Realtime:      realtimeSvc,
		WebhookSecret: secret,
		Source:        source,
	})
	return router, authSvc, store
}

func signTestToken(t *testing.T, authSvc *service.AuthService, userUUID, orgID string, role service.Role) string {
	t.Helper()
	u, err := service.ParseUUID(userUUID)
	if err != nil {
		t.Fatalf("parse test user uuid: %v", err)
	}
	tok, _, err := authSvc.SignToken(service.Principal{
		UserID:         u,
		OrganizationID: orgID,
		Role:           role,
	})
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return tok
}

func TestWebhooks_SecretAndIdempotencyAndSimulator(t *testing.T) {
	const secret = "super-secret-webhook-key"
	router, _, _ := newTestWebhookRouter("fixtures", secret)

	body := `{"event_id":"evt-http-1","organization_id":"rakhat","channel":"wa","external_chat_id":"chat-1","display_name":"Алия","phone":"+77015550134","message":"Хочу записаться"}`

	cases := []struct {
		name           string
		headerSecret   string
		wantStatus     int
		wantDuplicate  bool
		checkDuplicate bool
	}{
		{
			name:         "missing X-Webhook-Secret returns 401",
			headerSecret: "",
			wantStatus:   http.StatusUnauthorized,
		},
		{
			name:         "wrong X-Webhook-Secret returns 401",
			headerSecret: "wrong-secret",
			wantStatus:   http.StatusUnauthorized,
		},
		{
			name:           "valid secret processes event first time",
			headerSecret:   secret,
			wantStatus:     http.StatusOK,
			wantDuplicate:  false,
			checkDuplicate: true,
		},
		{
			name:           "repeat event_id is idempotently ignored",
			headerSecret:   secret,
			wantStatus:     http.StatusOK,
			wantDuplicate:  true,
			checkDuplicate: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/webhooks/omnichannel", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tc.headerSecret != "" {
				req.Header.Set(WebhookSecretHeader, tc.headerSecret)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if tc.checkDuplicate {
				var res service.WebhookResult
				if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
					t.Fatalf("decode response: %v", err)
				}
				if res.DuplicateEvent != tc.wantDuplicate {
					t.Fatalf("duplicate_event = %v, want %v", res.DuplicateEvent, tc.wantDuplicate)
				}
			}
		})
	}

	// Dev simulator available in fixtures mode.
	simReq := httptest.NewRequest(http.MethodPost, "/api/dev/simulate-webhook", strings.NewReader(`{"kind":"voice","is_night":true}`))
	simReq.Header.Set("Content-Type", "application/json")
	simRec := httptest.NewRecorder()
	router.ServeHTTP(simRec, simReq)
	if simRec.Code != http.StatusOK {
		t.Fatalf("simulate status = %d, want 200 (body: %s)", simRec.Code, simRec.Body.String())
	}

	// Dev simulator disabled (404) in http mode, and empty secret fails closed (503).
	prodRouter, _, _ := newTestWebhookRouter("http", "")
	prodSim := httptest.NewRequest(http.MethodPost, "/api/dev/simulate-webhook", strings.NewReader(`{}`))
	prodSimRec := httptest.NewRecorder()
	prodRouter.ServeHTTP(prodSimRec, prodSim)
	if prodSimRec.Code != http.StatusNotFound {
		t.Fatalf("prod simulate status = %d, want 404", prodSimRec.Code)
	}

	prodWh := httptest.NewRequest(http.MethodPost, "/api/webhooks/omnichannel", strings.NewReader(body))
	prodWh.Header.Set(WebhookSecretHeader, secret)
	prodWhRec := httptest.NewRecorder()
	prodRouter.ServeHTTP(prodWhRec, prodWh)
	if prodWhRec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured webhook secret status = %d, want 503", prodWhRec.Code)
	}
}

type pipeResponseWriter struct {
	header      http.Header
	pw          *io.PipeWriter
	statusCh    chan int
	wroteHeader bool
	statusCode  int
	mu          sync.Mutex
}

func newPipeResponseWriter() (*pipeResponseWriter, *io.PipeReader) {
	pr, pw := io.Pipe()
	return &pipeResponseWriter{
		header:   make(http.Header),
		pw:       pw,
		statusCh: make(chan int, 1),
	}, pr
}

func (w *pipeResponseWriter) Header() http.Header { return w.header }

func (w *pipeResponseWriter) WriteHeader(code int) {
	w.mu.Lock()
	if !w.wroteHeader {
		w.wroteHeader = true
		w.statusCode = code
		w.statusCh <- code
	}
	w.mu.Unlock()
}

func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *pipeResponseWriter) Flush() {}

func (w *pipeResponseWriter) Close() {
	_ = w.pw.Close()
}

func TestSSE_TenantIsolationAndSupportPIIMasking(t *testing.T) {
	const secret = "sse-test-secret"
	router, authSvc, _ := newTestWebhookRouter("fixtures", secret)

	rakhatTok := signTestToken(t, authSvc, "00000000-0000-4000-8000-000000000101", "rakhat", service.RoleClinicOperator)
	nddaTok := signTestToken(t, authSvc, "00000000-0000-4000-8000-000000000103", "ndda", service.RoleClinicOperator)
	supportTok := signTestToken(t, authSvc, "00000000-0000-4000-8000-000000000105", "topmd_internal", service.RoleTopMDSupport)
	teamTok := signTestToken(t, authSvc, "00000000-0000-4000-8000-000000000104", "topmd_internal", service.RoleTopMDTeam)

	// topmd_team must receive 403 Forbidden.
	teamReq := httptest.NewRequest(http.MethodGet, "/api/events/stream", nil)
	teamReq.Header.Set("Authorization", "Bearer "+teamTok)
	teamRec := httptest.NewRecorder()
	router.ServeHTTP(teamRec, teamReq)
	if teamRec.Code != http.StatusForbidden {
		t.Fatalf("topmd_team SSE status = %d, want 403", teamRec.Code)
	}

	// topmd_support requesting org with support_access=false must receive 403.
	supDeniedReq := httptest.NewRequest(http.MethodGet, "/api/events/stream?organization_id=topmd_internal", nil)
	supDeniedReq.Header.Set("Authorization", "Bearer "+supportTok)
	supDeniedRec := httptest.NewRecorder()
	router.ServeHTTP(supDeniedRec, supDeniedReq)
	if supDeniedRec.Code != http.StatusForbidden {
		t.Fatalf("support denied SSE status = %d, want 403", supDeniedRec.Code)
	}

	// Open 3 live in-process SSE streams (zero TCP sockets, works in any sandbox/CI):
	// 1. rakhat operator (intentionally passing ?organization_id=ndda to prove client org is ignored!)
	// 2. ndda operator
	// 3. topmd_support on rakhat (must receive PII-masked events)
	openStream := func(target, token string) (*bufio.Reader, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		req := httptest.NewRequest(http.MethodGet, target, nil).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+token)
		pw, pr := newPipeResponseWriter()

		done := make(chan struct{})
		go func() {
			defer close(done)
			defer pw.Close()
			router.ServeHTTP(pw, req)
		}()

		status := <-pw.statusCh
		if status != http.StatusOK {
			cancel()
			_ = pr.Close()
			<-done
			t.Fatalf("SSE %s status = %d, want 200", target, status)
		}

		reader := bufio.NewReader(pr)
		first, err := readSSEFrame(reader)
		if err != nil || first.Event != "connected" {
			cancel()
			_ = pr.Close()
			<-done
			t.Fatalf("expected connected frame on %s, got %+v err=%v", target, first, err)
		}

		cleanup := func() {
			cancel()
			_ = pr.Close()
			<-done
		}
		return reader, cleanup
	}

	rakhatReader, rakhatClose := openStream("/api/events/stream?organization_id=ndda", rakhatTok)
	defer rakhatClose()

	nddaReader, nddaClose := openStream("/api/events/stream", nddaTok)
	defer nddaClose()

	supportReader, supportClose := openStream("/api/events/stream?organization_id=rakhat", supportTok)
	defer supportClose()

	postWebhook := func(payload map[string]any) {
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/api/webhooks/omnichannel", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(WebhookSecretHeader, secret)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("post webhook status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
	}

	// Step 1: Fire webhook for NDDA.
	postWebhook(map[string]any{
		"event_id":         "evt-ndda-isolated-1",
		"organization_id":  "ndda",
		"channel":          "wa",
		"external_chat_id": "ndda-chat-1",
		"display_name":     "Секретный Пациент NDDA",
		"phone":            "+77059998877",
		"message":          "Вопрос для NDDA",
	})

	// Step 2: Fire webhook for Rakhat with PII across name, phone, @ig, external_chat_id, need, and message body.
	postWebhook(map[string]any{
		"event_id":         "evt-rakhat-isolated-1",
		"organization_id":  "rakhat",
		"channel":          "wa",
		"external_chat_id": "wa-77015550134",
		"display_name":     "Айгуль Нурланова",
		"phone":            "+77015550134",
		"ig_username":      "@aigul_kz",
		"message":          "Здравствуйте, я Айгуль, мой номер +7 (701) 555-01-34 и инста @aigul_kz",
		"need":             "Айгуль просит запись к кардиологу, тел 8 707 999 88 77",
		"escalate":         true,
	})

	// NDDA stream MUST receive only ndda event.
	nddaFrame, err := readSSEFrame(nddaReader)
	if err != nil {
		t.Fatalf("read ndda frame: %v", err)
	}
	if nddaFrame.Event != service.EventLeadCreated || !strings.Contains(nddaFrame.Data, `"organization_id":"ndda"`) {
		t.Fatalf("unexpected ndda frame: %+v", nddaFrame)
	}

	// Rakhat stream MUST receive ONLY rakhat event (NDDA event must NEVER appear!).
	rakhatFrame, err := readSSEFrame(rakhatReader)
	if err != nil {
		t.Fatalf("read rakhat frame: %v", err)
	}
	if strings.Contains(rakhatFrame.Data, "ndda") || strings.Contains(rakhatFrame.Data, "Секретный Пациент") {
		t.Fatalf("TENANT LEAK: rakhat stream received ndda event: %s", rakhatFrame.Data)
	}
	if rakhatFrame.Event != service.EventLeadCreated || !strings.Contains(rakhatFrame.Data, `"organization_id":"rakhat"`) {
		t.Fatalf("unexpected rakhat frame: %+v", rakhatFrame)
	}

	// Support stream on rakhat MUST receive strictly PII-masked payloads across ALL 3 event types
	// (lead.created, dialog.message, dialog.state_changed) — zero raw name/phone/@ig/external_chat_id!
	forbiddenPII := []string{
		"Айгуль", "Нурланова", "+77015550134", "77015550134", "wa-77015550134",
		"(701) 555-01-34", "707 999 88 77", "@aigul_kz", "aigul_kz",
	}
	wantEvents := []string{
		service.EventLeadCreated,
		service.EventDialogMessage,
		service.EventDialogStateChanged,
	}
	for _, wantEv := range wantEvents {
		supFrame, err := readSSEFrame(supportReader)
		if err != nil {
			t.Fatalf("read support frame (%s): %v", wantEv, err)
		}
		if supFrame.Event != wantEv {
			t.Fatalf("support SSE event = %q, want %q (data: %s)", supFrame.Event, wantEv, supFrame.Data)
		}
		for _, leak := range forbiddenPII {
			if strings.Contains(supFrame.Data, leak) {
				t.Fatalf("PII LEAK (%s): support SSE stream contained unmasked %q: %s", wantEv, leak, supFrame.Data)
			}
		}
		if !strings.Contains(supFrame.Data, `"pii_masked":true`) {
			t.Fatalf("expected pii_masked=true in support SSE frame (%s): %s", wantEv, supFrame.Data)
		}
		switch wantEv {
		case service.EventLeadCreated:
			if !strings.Contains(supFrame.Data, "+7 ••• ••• 0134") {
				t.Fatalf("expected masked phone in lead.created frame: %s", supFrame.Data)
			}
		case service.EventDialogMessage, service.EventDialogStateChanged:
			if !strings.Contains(supFrame.Data, `"external_chat_id":"wa:••••"`) {
				t.Fatalf("expected masked external_chat_id in %s frame: %s", wantEv, supFrame.Data)
			}
		}
	}
}

// leadEventRows adapts stored fake events to the ListLeadEventsByLead row type (CRM-19 actor_name).
func leadEventRows(evs []sqlc.LeadEvent) []sqlc.ListLeadEventsByLeadRow {
	out := make([]sqlc.ListLeadEventsByLeadRow, 0, len(evs))
	for _, e := range evs {
		out = append(out, sqlc.ListLeadEventsByLeadRow{
			ID: e.ID, LeadID: e.LeadID, ActorType: e.ActorType, ActorID: e.ActorID,
			Kind: e.Kind, Body: e.Body, Metadata: e.Metadata, CreatedAt: e.CreatedAt,
		})
	}
	return out
}
