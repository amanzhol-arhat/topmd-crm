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
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

const testPassword = "TopMD2026!"

type fakeSecurityStore struct {
	mu        sync.Mutex
	orgs      map[string]sqlc.Organization
	orgOrder  []string
	users     map[string]sqlc.User // keyed by email
	contacts  map[string]sqlc.Contact
	tasks     map[string]sqlc.Task
	auditLogs []sqlc.AuditLog
	auditSeq  int
	// contactEvents holds the CRM-17 patient data correction history (see contacts_test.go).
	contactEvents []sqlc.ContactEvent
}

func newFakeSecurityStore(t *testing.T) *fakeSecurityStore {
	t.Helper()

	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt hash: %v", err)
	}
	now := pgtype.Timestamptz{Time: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), Valid: true}

	s := &fakeSecurityStore{
		orgs:     make(map[string]sqlc.Organization),
		users:    make(map[string]sqlc.User),
		contacts: make(map[string]sqlc.Contact),
		tasks:    make(map[string]sqlc.Task),
	}

	addOrg := func(id, name string, supportAccess bool) {
		raw, _ := json.Marshal(map[string]any{"support_access": supportAccess})
		s.orgs[id] = sqlc.Organization{ID: id, Name: name, Settings: raw, CreatedAt: now}
		s.orgOrder = append(s.orgOrder, id)
	}
	addOrg("rakhat", "Клиника «Рахат»", true)
	addOrg("ndda", "NDDA", true)
	addOrg("ndda_locked", "NDDA (Без доступа поддержки)", false)
	addOrg("topmd_internal", "TopMD", false)

	addUser := func(id, orgID, email, fullName string, role service.Role, active bool) {
		s.users[email] = sqlc.User{
			ID:             mustTestUUID(t, id),
			OrganizationID: orgID,
			Email:          email,
			PasswordHash:   string(hash),
			FullName:       fullName,
			Role:           string(role),
			IsActive:       active,
			CreatedAt:      now,
		}
	}
	addUser("00000000-0000-4000-8000-000000000101", "rakhat", "operator@rakhat.kz", "Оператор 1 (Айгерим)", service.RoleClinicOperator, true)
	addUser("00000000-0000-4000-8000-000000000102", "rakhat", "admin@rakhat.kz", "Администратор (Рахат)", service.RoleClinicAdmin, true)
	addUser("00000000-0000-4000-8000-000000000103", "ndda", "operator@ndda.kz", "Оператор NDDA (Динара)", service.RoleClinicOperator, true)
	addUser("00000000-0000-4000-8000-000000000104", "topmd_internal", "team@topmd.kz", "Команда TopMD (Архат)", service.RoleTopMDTeam, true)
	addUser("00000000-0000-4000-8000-000000000105", "topmd_internal", "support@topmd.kz", "Поддержка TopMD (Алишер)", service.RoleTopMDSupport, true)
	addUser("00000000-0000-4000-8000-000000000106", "rakhat", "disabled@rakhat.kz", "Уволенный оператор", service.RoleClinicOperator, false)

	strPtr := func(v string) *string { return &v }
	addContact := func(id, orgID, name string, phone, ig *string) {
		s.contacts[id] = sqlc.Contact{
			ID:             mustTestUUID(t, id),
			OrganizationID: orgID,
			DisplayName:    name,
			Phone:          phone,
			IgUsername:     ig,
			Language:       "ru",
			CreatedAt:      now,
		}
	}
	addContact("00000000-0000-4000-8000-000000000301", "rakhat", "Айгуль Нурланова", strPtr("+77015550134"), nil)
	addContact("00000000-0000-4000-8000-000000000302", "rakhat", "Аружан К.", nil, strPtr("@aru_k"))
	addContact("00000000-0000-4000-8000-000000000311", "ndda", "Данияр Серикбаев", strPtr("+77029991026"), nil)
	addContact("00000000-0000-4000-8000-000000000312", "ndda_locked", "Секретный Пациент", strPtr("+77051119988"), nil)

	addTask := func(id, orgID, scope, title string) {
		s.tasks[id] = sqlc.Task{
			ID:             mustTestUUID(t, id),
			OrganizationID: orgID,
			Scope:          scope,
			Title:          title,
			CreatedAt:      now,
		}
	}
	addTask("00000000-0000-4000-8000-000000000801", "rakhat", "clinic", "Перезвонить по ночной заявке L-1041")
	addTask("00000000-0000-4000-8000-000000000804", "ndda", "clinic", "Перезвонить пациенту NDDA по заявке L-1026")
	addTask("00000000-0000-4000-8000-000000000805", "rakhat", "internal", "Настроить маппинг слотов 1С для филиала Тлендиева")
	addTask("00000000-0000-4000-8000-000000000806", "topmd_internal", "internal", "Подключить вебхук сверки перезвонов Binotel")

	return s
}

func mustTestUUID(t *testing.T, s string) pgtype.UUID {
	t.Helper()
	u, err := service.ParseUUID(s)
	if err != nil {
		t.Fatalf("ParseUUID(%q): %v", s, err)
	}
	return u
}

func (s *fakeSecurityStore) GetUserByEmail(_ context.Context, email string) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[email]
	if !ok {
		return sqlc.User{}, pgx.ErrNoRows
	}
	return u, nil
}

func (s *fakeSecurityStore) GetUserByID(_ context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := service.FormatUUID(arg.ID)
	for _, u := range s.users {
		if service.FormatUUID(u.ID) == target && u.OrganizationID == arg.OrganizationID {
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (s *fakeSecurityStore) GetOrganizationByID(_ context.Context, id string) (sqlc.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	org, ok := s.orgs[id]
	if !ok {
		return sqlc.Organization{}, pgx.ErrNoRows
	}
	return org, nil
}

func (s *fakeSecurityStore) ListOrganizations(_ context.Context) ([]sqlc.Organization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.Organization, 0, len(s.orgOrder))
	for _, id := range s.orgOrder {
		out = append(out, s.orgs[id])
	}
	return out, nil
}

func (s *fakeSecurityStore) GetContactByID(_ context.Context, arg sqlc.GetContactByIDParams) (sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.contacts[service.FormatUUID(arg.ID)]
	if !ok || c.OrganizationID != arg.OrganizationID {
		return sqlc.Contact{}, pgx.ErrNoRows
	}
	return c, nil
}

func (s *fakeSecurityStore) ListContactsByOrg(_ context.Context, organizationID string) ([]sqlc.Contact, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.Contact, 0)
	for _, c := range s.contacts {
		if c.OrganizationID == organizationID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *fakeSecurityStore) CreateAuditLog(_ context.Context, arg sqlc.CreateAuditLogParams) (sqlc.AuditLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditSeq++
	id := pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x09, byte(s.auditSeq)}, Valid: true}
	row := sqlc.AuditLog{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		UserID:         arg.UserID,
		Action:         arg.Action,
		EntityType:     arg.EntityType,
		EntityID:       arg.EntityID,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	s.auditLogs = append(s.auditLogs, row)
	return row, nil
}

func (s *fakeSecurityStore) ListAuditLogsByOrg(_ context.Context, arg sqlc.ListAuditLogsByOrgParams) ([]sqlc.AuditLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.AuditLog, 0)
	for i := len(s.auditLogs) - 1; i >= 0; i-- {
		if s.auditLogs[i].OrganizationID == arg.OrganizationID {
			out = append(out, s.auditLogs[i])
			if int32(len(out)) >= arg.Limit {
				break
			}
		}
	}
	return out, nil
}

func (s *fakeSecurityStore) ListTasksByOrgAndScope(_ context.Context, arg sqlc.ListTasksByOrgAndScopeParams) ([]sqlc.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.Task, 0)
	for _, task := range s.tasks {
		if task.OrganizationID == arg.OrganizationID && task.Scope == arg.Scope {
			out = append(out, task)
		}
	}
	return out, nil
}

func (s *fakeSecurityStore) GetTaskByIDAndScope(_ context.Context, arg sqlc.GetTaskByIDAndScopeParams) (sqlc.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[service.FormatUUID(arg.ID)]
	if !ok || task.OrganizationID != arg.OrganizationID || task.Scope != arg.Scope {
		return sqlc.Task{}, pgx.ErrNoRows
	}
	return task, nil
}

func newTestSecurityRouter(t *testing.T) (http.Handler, *fakeSecurityStore) {
	t.Helper()
	store := newFakeSecurityStore(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authSvc := service.NewAuthService(store, "test-jwt-secret-must-be-at-least-32-bytes", time.Hour)
	contactSvc := service.NewContactService(store, logger)
	taskSvc := service.NewTaskService(store)

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Health:   service.NewHealthService(nil, nil, "fixtures"),
		Auth:     authSvc,
		Contacts: contactSvc,
		Tasks:    taskSvc,
	})
	return router, store
}

func loginAs(t *testing.T, router http.Handler, email, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("login(%s) status = %d, want 200; body=%s", email, rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatalf("login response leaked password_hash")
	}

	for _, c := range rec.Result().Cookies() {
		if c.Name == httpapi.SessionCookieName {
			if !c.HttpOnly {
				t.Fatalf("session cookie must be HttpOnly")
			}
			return c
		}
	}
	t.Fatalf("login(%s) did not set %s cookie", email, httpapi.SessionCookieName)
	return nil
}

func TestAuthLifecycle(t *testing.T) {
	router, _ := newTestSecurityRouter(t)

	// Unauthenticated /me fails closed.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/auth/me without cookie = %d, want 401", rec.Code)
	}

	// Wrong password and disabled account fail with 401.
	for _, tc := range []struct {
		email    string
		password string
	}{
		{"operator@rakhat.kz", "wrong-pass"},
		{"unknown@rakhat.kz", testPassword},
		{"disabled@rakhat.kz", testPassword},
	} {
		body, _ := json.Marshal(map[string]string{"email": tc.email, "password": tc.password})
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("login(%s) = %d, want 401", tc.email, rec.Code)
		}
	}

	// Valid login -> /me via cookie -> /me via Bearer -> logout clears cookie.
	cookie := loginAs(t, router, "operator@rakhat.kz", testPassword)

	meReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	meReq.AddCookie(cookie)
	meRec := httptest.NewRecorder()
	router.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/me with cookie = %d, want 200", meRec.Code)
	}
	var meResp struct {
		User service.UserProfile `json:"user"`
	}
	if err := json.Unmarshal(meRec.Body.Bytes(), &meResp); err != nil {
		t.Fatalf("decode /me: %v", err)
	}
	if meResp.User.OrganizationID != "rakhat" || meResp.User.Role != service.RoleClinicOperator {
		t.Fatalf("unexpected /me user: %+v", meResp.User)
	}

	bearerReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	bearerReq.Header.Set("Authorization", "Bearer "+cookie.Value)
	bearerRec := httptest.NewRecorder()
	router.ServeHTTP(bearerRec, bearerReq)
	if bearerRec.Code != http.StatusOK {
		t.Fatalf("GET /api/auth/me with Bearer = %d, want 200", bearerRec.Code)
	}

	logoutRec := httptest.NewRecorder()
	router.ServeHTTP(logoutRec, httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil))
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/logout = %d, want 200", logoutRec.Code)
	}
	cleared := false
	for _, c := range logoutRec.Result().Cookies() {
		if c.Name == httpapi.SessionCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("POST /api/auth/logout did not clear session cookie")
	}
}

func TestTenantIsolationAndRBAC(t *testing.T) {
	router, _ := newTestSecurityRouter(t)

	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	rakhatAdmin := loginAs(t, router, "admin@rakhat.kz", testPassword)
	nddaOp := loginAs(t, router, "operator@ndda.kz", testPassword)
	teamUser := loginAs(t, router, "team@topmd.kz", testPassword)
	supportUser := loginAs(t, router, "support@topmd.kz", testPassword)

	tests := []struct {
		name       string
		cookie     *http.Cookie
		method     string
		path       string
		wantStatus int
	}{
		{
			name:       "rakhat operator cannot access ndda contact by ID",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/contacts/00000000-0000-4000-8000-000000000311",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator cannot spoof org_id query param to read ndda contact",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/contacts/00000000-0000-4000-8000-000000000311?organization_id=ndda",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "ndda operator cannot access rakhat contact by ID",
			cookie:     nddaOp,
			method:     http.MethodGet,
			path:       "/api/contacts/00000000-0000-4000-8000-000000000301",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator can access own contact unmasked",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/contacts/00000000-0000-4000-8000-000000000301",
			wantStatus: http.StatusOK,
		},
		{
			name:       "rakhat operator never gets rakhat internal task by ID",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/tasks/00000000-0000-4000-8000-000000000805",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator never gets topmd internal task by ID",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/tasks/00000000-0000-4000-8000-000000000806",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "rakhat operator never gets ndda clinic task by ID",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/tasks/00000000-0000-4000-8000-000000000804",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "topmd_team forbidden from patient contacts",
			cookie:     teamUser,
			method:     http.MethodGet,
			path:       "/api/contacts",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "topmd_team cannot read clinic task",
			cookie:     teamUser,
			method:     http.MethodGet,
			path:       "/api/tasks/00000000-0000-4000-8000-000000000801",
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "topmd_team can read internal task",
			cookie:     teamUser,
			method:     http.MethodGet,
			path:       "/api/tasks/00000000-0000-4000-8000-000000000805",
			wantStatus: http.StatusOK,
		},
		{
			name:       "topmd_support forbidden from tasks",
			cookie:     supportUser,
			method:     http.MethodGet,
			path:       "/api/tasks",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "topmd_support blocked when org disables support_access",
			cookie:     supportUser,
			method:     http.MethodGet,
			path:       "/api/contacts?organization_id=ndda_locked",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "clinic_operator forbidden from audit logs",
			cookie:     rakhatOp,
			method:     http.MethodGet,
			path:       "/api/audit-logs",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "clinic_admin allowed to inspect own org audit logs",
			cookie:     rakhatAdmin,
			method:     http.MethodGet,
			path:       "/api/audit-logs",
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.AddCookie(tc.cookie)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("%s %s = %d, want %d; body=%s", tc.method, tc.path, rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}

	// Verify list endpoints strictly enforce org & scope boundaries even if client tries ?organization_id=ndda.
	t.Run("rakhat operator list contacts ignores client organization_id", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/contacts?organization_id=ndda", nil)
		req.AddCookie(rakhatOp)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var resp struct {
			Items []service.ContactDTO `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Items) != 2 {
			t.Fatalf("got %d contacts, want 2 rakhat contacts", len(resp.Items))
		}
		for _, item := range resp.Items {
			if item.OrganizationID != "rakhat" {
				t.Errorf("leaked contact from org %q", item.OrganizationID)
			}
			if item.PIIMasked {
				t.Errorf("clinic operator should see unmasked contact")
			}
		}
	})

	t.Run("rakhat operator list tasks returns only rakhat clinic scope", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/tasks?organization_id=ndda", nil)
		req.AddCookie(rakhatOp)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var resp struct {
			Items []service.TaskDTO `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Items) != 1 {
			t.Fatalf("got %d tasks, want 1 clinic task for rakhat", len(resp.Items))
		}
		if resp.Items[0].OrganizationID != "rakhat" || resp.Items[0].Scope != "clinic" {
			t.Fatalf("unexpected task returned: %+v", resp.Items[0])
		}
	})

	t.Run("topmd_team list tasks returns only internal scope", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/tasks", nil)
		req.AddCookie(teamUser)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		var resp struct {
			Items []service.TaskDTO `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(resp.Items) != 2 {
			t.Fatalf("got %d tasks, want 2 internal tasks", len(resp.Items))
		}
		for _, item := range resp.Items {
			if item.Scope != "internal" {
				t.Errorf("leaked non-internal task: %+v", item)
			}
		}
	})
}

func TestSupportPIIMaskingAndRevealAudit(t *testing.T) {
	router, store := newTestSecurityRouter(t)

	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	rakhatAdmin := loginAs(t, router, "admin@rakhat.kz", testPassword)
	supportUser := loginAs(t, router, "support@topmd.kz", testPassword)

	// 1. Support listing contacts receives strictly masked PII and omits orgs with support_access=false.
	listReq := httptest.NewRequest(http.MethodGet, "/api/contacts", nil)
	listReq.AddCookie(supportUser)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/contacts as support = %d, want 200", listRec.Code)
	}
	rawBody := listRec.Body.String()
	for _, forbiddenLeak := range []string{"Айгуль", "Нурланова", "+77015550134", "@aru_k", "Секретный Пациент", "+77051119988"} {
		if strings.Contains(rawBody, forbiddenLeak) {
			t.Fatalf("support list response leaked PII %q: %s", forbiddenLeak, rawBody)
		}
	}

	var listResp struct {
		Items []service.ContactDTO `json:"items"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode support contacts: %v", err)
	}
	if len(listResp.Items) != 3 {
		t.Fatalf("got %d contacts, want 3 (2 rakhat + 1 ndda, excluding ndda_locked)", len(listResp.Items))
	}
	for _, c := range listResp.Items {
		if !c.PIIMasked {
			t.Errorf("contact %s must have pii_masked=true", c.ID)
		}
		if c.ID == "00000000-0000-4000-8000-000000000301" {
			if c.DisplayName != "Пациент …0134" {
				t.Errorf("masked display_name = %q, want %q", c.DisplayName, "Пациент …0134")
			}
			if c.Phone == nil || *c.Phone != "+7 ••• ••• 0134" {
				t.Errorf("masked phone = %v, want +7 ••• ••• 0134", c.Phone)
			}
		}
	}

	// 2. Non-support role calling reveal gets 403.
	revealBody, _ := json.Marshal(map[string]string{"reason": "проверка"})
	opRevealReq := httptest.NewRequest(http.MethodPost, "/api/contacts/00000000-0000-4000-8000-000000000301/reveal", bytes.NewReader(revealBody))
	opRevealReq.AddCookie(rakhatOp)
	opRevealRec := httptest.NewRecorder()
	router.ServeHTTP(opRevealRec, opRevealReq)
	if opRevealRec.Code != http.StatusForbidden {
		t.Fatalf("clinic_operator reveal = %d, want 403", opRevealRec.Code)
	}

	// 3. Support calling reveal without reason gets 400 and writes NO audit log.
	emptyReasonReq := httptest.NewRequest(http.MethodPost, "/api/contacts/00000000-0000-4000-8000-000000000301/reveal", strings.NewReader(`{"reason":"   "}`))
	emptyReasonReq.AddCookie(supportUser)
	emptyReasonRec := httptest.NewRecorder()
	router.ServeHTTP(emptyReasonRec, emptyReasonReq)
	if emptyReasonRec.Code != http.StatusBadRequest {
		t.Fatalf("reveal without reason = %d, want 400", emptyReasonRec.Code)
	}
	if len(store.auditLogs) != 0 {
		t.Fatalf("expected 0 audit logs after invalid reveal, got %d", len(store.auditLogs))
	}

	// 4. Support cannot reveal contact from org with support_access=false.
	lockedReq := httptest.NewRequest(http.MethodPost, "/api/contacts/00000000-0000-4000-8000-000000000312/reveal", strings.NewReader(`{"reason":"инцидент #42","organization_id":"ndda_locked"}`))
	lockedReq.AddCookie(supportUser)
	lockedRec := httptest.NewRecorder()
	router.ServeHTTP(lockedRec, lockedReq)
	if lockedRec.Code != http.StatusForbidden {
		t.Fatalf("reveal on support_access=false org = %d, want 403", lockedRec.Code)
	}
	if len(store.auditLogs) != 0 {
		t.Fatalf("expected 0 audit logs after forbidden reveal, got %d", len(store.auditLogs))
	}

	// 5. Support calling reveal with valid reason returns unmasked PII AND synchronously writes audit_logs.
	validRevealReq := httptest.NewRequest(http.MethodPost, "/api/contacts/00000000-0000-4000-8000-000000000301/reveal", strings.NewReader(`{"reason":"Разбор жалобы по звонку L-1041"}`))
	validRevealReq.AddCookie(supportUser)
	validRevealRec := httptest.NewRecorder()
	router.ServeHTTP(validRevealRec, validRevealReq)
	if validRevealRec.Code != http.StatusOK {
		t.Fatalf("valid reveal = %d, want 200; body=%s", validRevealRec.Code, validRevealRec.Body.String())
	}

	var revealResp service.RevealContactResult
	if err := json.Unmarshal(validRevealRec.Body.Bytes(), &revealResp); err != nil {
		t.Fatalf("decode reveal response: %v", err)
	}
	if revealResp.Contact.PIIMasked {
		t.Errorf("revealed contact should have pii_masked=false")
	}
	if revealResp.Contact.DisplayName != "Айгуль Нурланова" {
		t.Errorf("revealed display_name = %q, want Айгуль Нурланова", revealResp.Contact.DisplayName)
	}
	if revealResp.Contact.Phone == nil || *revealResp.Contact.Phone != "+77015550134" {
		t.Errorf("revealed phone = %v, want +77015550134", revealResp.Contact.Phone)
	}
	if revealResp.AuditLog.Action != service.ActionPIIRevealPhone ||
		revealResp.AuditLog.OrganizationID != "rakhat" ||
		revealResp.AuditLog.UserID != "00000000-0000-4000-8000-000000000105" ||
		revealResp.AuditLog.EntityType != "contact" ||
		revealResp.AuditLog.EntityID != "00000000-0000-4000-8000-000000000301" {
		t.Fatalf("unexpected audit_log returned: %+v", revealResp.AuditLog)
	}
	if len(store.auditLogs) != 1 {
		t.Fatalf("expected 1 persisted audit_log, got %d", len(store.auditLogs))
	}

	// 6. Clinic admin of rakhat sees the audit entry via GET /api/audit-logs.
	auditReq := httptest.NewRequest(http.MethodGet, "/api/audit-logs", nil)
	auditReq.AddCookie(rakhatAdmin)
	auditRec := httptest.NewRecorder()
	router.ServeHTTP(auditRec, auditReq)
	if auditRec.Code != http.StatusOK {
		t.Fatalf("GET /api/audit-logs as clinic_admin = %d, want 200", auditRec.Code)
	}
	var auditResp struct {
		Items []service.AuditLogDTO `json:"items"`
	}
	if err := json.Unmarshal(auditRec.Body.Bytes(), &auditResp); err != nil {
		t.Fatalf("decode audit logs: %v", err)
	}
	if len(auditResp.Items) != 1 || auditResp.Items[0].Action != service.ActionPIIRevealPhone {
		t.Fatalf("expected 1 pii.reveal_phone entry for rakhat admin, got %+v", auditResp.Items)
	}
}

func (s *fakeSecurityStore) ListUserNamesByOrg(_ context.Context, orgID string) ([]sqlc.ListUserNamesByOrgRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.ListUserNamesByOrgRow, 0)
	for _, u := range s.users {
		if u.OrganizationID == orgID {
			out = append(out, sqlc.ListUserNamesByOrgRow{ID: u.ID, FullName: u.FullName})
		}
	}
	return out, nil
}
