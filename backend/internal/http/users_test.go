package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
	httpapi "github.com/TopMDHealth/topmd-crm/backend/internal/http"
	"github.com/TopMDHealth/topmd-crm/backend/internal/service"
)

type fakeUsersStore struct {
	*fakeSecurityStore
	tokens   map[string]sqlc.UserActionToken // keyed by token_hash
	userSeq  int
	tokenSeq int
}

func newFakeUsersStore(t *testing.T) *fakeUsersStore {
	t.Helper()
	sec := newFakeSecurityStore(t)
	// Ensure token_version defaults to 1 in test fixture users.
	for email, u := range sec.users {
		u.TokenVersion = 1
		sec.users[email] = u
	}
	return &fakeUsersStore{
		fakeSecurityStore: sec,
		tokens:            make(map[string]sqlc.UserActionToken),
	}
}

func (s *fakeUsersStore) RunInTx(_ context.Context, fn func(txStore service.UserStore) error) error {
	return fn(s)
}

func (s *fakeUsersStore) ListUsersByOrg(_ context.Context, organizationID string) ([]sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.User, 0)
	for _, u := range s.users {
		if u.OrganizationID == organizationID {
			out = append(out, u)
		}
	}
	return out, nil
}

func (s *fakeUsersStore) ListActiveUsersByOrg(_ context.Context, organizationID string) ([]sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sqlc.User, 0)
	for _, u := range s.users {
		if u.OrganizationID == organizationID && u.IsActive {
			out = append(out, u)
		}
	}
	return out, nil
}

func (s *fakeUsersStore) CountActiveAdminsByOrg(_ context.Context, organizationID string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for _, u := range s.users {
		if u.OrganizationID == organizationID && u.Role == string(service.RoleClinicAdmin) && u.IsActive {
			n++
		}
	}
	return n, nil
}

func (s *fakeUsersStore) CreateUser(_ context.Context, arg sqlc.CreateUserParams) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.userSeq++
	id := pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x11, byte(s.userSeq)}, Valid: true}
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	u := sqlc.User{
		ID:                 id,
		OrganizationID:     arg.OrganizationID,
		Email:              arg.Email,
		PasswordHash:       arg.PasswordHash,
		FullName:           arg.FullName,
		Role:               arg.Role,
		IsActive:           arg.IsActive,
		TokenVersion:       1,
		MustChangePassword: arg.MustChangePassword,
		CreatedAt:          now,
	}
	s.users[u.Email] = u
	return u, nil
}

func (s *fakeUsersStore) UpdateUserByAdmin(_ context.Context, arg sqlc.UpdateUserByAdminParams) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := service.FormatUUID(arg.ID)
	for email, u := range s.users {
		if service.FormatUUID(u.ID) == target && u.OrganizationID == arg.OrganizationID {
			if u.Role != arg.Role || u.IsActive != arg.IsActive {
				u.TokenVersion++
			}
			u.FullName = arg.FullName
			u.Role = arg.Role
			u.IsActive = arg.IsActive
			s.users[email] = u
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (s *fakeUsersStore) UpdateUserPassword(_ context.Context, arg sqlc.UpdateUserPasswordParams) (sqlc.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := service.FormatUUID(arg.ID)
	for email, u := range s.users {
		if service.FormatUUID(u.ID) == target && u.OrganizationID == arg.OrganizationID {
			u.PasswordHash = arg.PasswordHash
			u.MustChangePassword = arg.MustChangePassword
			u.PasswordUpdatedAt = pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
			u.TokenVersion++
			s.users[email] = u
			return u, nil
		}
	}
	return sqlc.User{}, pgx.ErrNoRows
}

func (s *fakeUsersStore) CreateUserActionToken(_ context.Context, arg sqlc.CreateUserActionTokenParams) (sqlc.UserActionToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokenSeq++
	id := pgtype.UUID{Bytes: [16]byte{0, 0, 0, 0, 0, 0, 0x40, 0, 0x80, 0, 0, 0, 0, 0, 0x22, byte(s.tokenSeq)}, Valid: true}
	row := sqlc.UserActionToken{
		ID:             id,
		OrganizationID: arg.OrganizationID,
		UserID:         arg.UserID,
		Purpose:        arg.Purpose,
		TokenHash:      arg.TokenHash,
		ExpiresAt:      arg.ExpiresAt,
		CreatedBy:      arg.CreatedBy,
		CreatedAt:      pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true},
	}
	s.tokens[arg.TokenHash] = row
	return row, nil
}

func (s *fakeUsersStore) InvalidateUserActionTokens(_ context.Context, arg sqlc.InvalidateUserActionTokensParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := service.FormatUUID(arg.UserID)
	now := pgtype.Timestamptz{Time: time.Now().UTC(), Valid: true}
	for k, tok := range s.tokens {
		if service.FormatUUID(tok.UserID) == target && tok.OrganizationID == arg.OrganizationID && !tok.UsedAt.Valid {
			tok.UsedAt = now
			s.tokens[k] = tok
		}
	}
	return nil
}

func (s *fakeUsersStore) GetUserActionTokenByHash(_ context.Context, tokenHash string) (sqlc.GetUserActionTokenByHashRow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, ok := s.tokens[tokenHash]
	if !ok {
		return sqlc.GetUserActionTokenByHashRow{}, pgx.ErrNoRows
	}
	var matchedUser sqlc.User
	found := false
	for _, u := range s.users {
		if service.FormatUUID(u.ID) == service.FormatUUID(tok.UserID) && u.OrganizationID == tok.OrganizationID {
			matchedUser = u
			found = true
			break
		}
	}
	if !found {
		return sqlc.GetUserActionTokenByHashRow{}, pgx.ErrNoRows
	}
	org := s.orgs[tok.OrganizationID]
	return sqlc.GetUserActionTokenByHashRow{
		ID:               tok.ID,
		OrganizationID:   tok.OrganizationID,
		UserID:           tok.UserID,
		Purpose:          tok.Purpose,
		TokenHash:        tok.TokenHash,
		ExpiresAt:        tok.ExpiresAt,
		UsedAt:           tok.UsedAt,
		CreatedBy:        tok.CreatedBy,
		CreatedAt:        tok.CreatedAt,
		UserEmail:        matchedUser.Email,
		UserFullName:     matchedUser.FullName,
		UserRole:         matchedUser.Role,
		UserIsActive:     matchedUser.IsActive,
		UserTokenVersion: matchedUser.TokenVersion,
		OrganizationName: org.Name,
	}, nil
}

func (s *fakeUsersStore) ConsumeUserActionToken(_ context.Context, arg sqlc.ConsumeUserActionTokenParams) (sqlc.UserActionToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target := service.FormatUUID(arg.ID)
	now := time.Now().UTC()
	for k, tok := range s.tokens {
		if service.FormatUUID(tok.ID) == target && tok.OrganizationID == arg.OrganizationID {
			if tok.UsedAt.Valid || !tok.ExpiresAt.Valid || !tok.ExpiresAt.Time.After(now) {
				return sqlc.UserActionToken{}, pgx.ErrNoRows
			}
			tok.UsedAt = pgtype.Timestamptz{Time: now, Valid: true}
			s.tokens[k] = tok
			return tok, nil
		}
	}
	return sqlc.UserActionToken{}, pgx.ErrNoRows
}

func newTestUsersRouter(t *testing.T) (http.Handler, *fakeUsersStore, *bytes.Buffer) {
	t.Helper()
	store := newFakeUsersStore(t)
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))
	authSvc := service.NewAuthService(store, "test-jwt-secret-for-crm18-users-32bytes!", time.Hour)
	userSvc := service.NewUserService(store, store, authSvc, logger)
	userSvc.SetBcryptCost(4)
	contactSvc := service.NewContactService(store, logger)
	taskSvc := service.NewTaskService(store)

	router := httpapi.NewRouter(httpapi.RouterOptions{
		Auth:     authSvc,
		Users:    userSvc,
		Contacts: contactSvc,
		Tasks:    taskSvc,
	})
	return router, store, &logBuf
}

func doRequest(t *testing.T, router http.Handler, method, path string, cookie *http.Cookie, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func loginWithPassword(t *testing.T, router http.Handler, email, password string) (*http.Cookie, int) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{
		"email":    email,
		"password": password,
	})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	for _, c := range rr.Result().Cookies() {
		if c.Name == httpapi.SessionCookieName {
			return c, rr.Code
		}
	}
	return nil, rr.Code
}

func TestUsersHTTP_DeactivationImmediatelyInvalidatesActiveJWT(t *testing.T) {
	router, store, _ := newTestUsersRouter(t)

	opCookie := loginAs(t, router, "operator@rakhat.kz", testPassword)
	adminCookie := loginAs(t, router, "admin@rakhat.kz", testPassword)

	// Operator's active session works before deactivation.
	if rec := doRequest(t, router, http.MethodGet, "/api/auth/me", opCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for active operator /auth/me, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodGet, "/api/contacts", opCookie, nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for active operator /contacts, got %d", rec.Code)
	}

	// Admin deactivates operator.
	rec := doRequest(t, router, http.MethodPatch, "/api/users/00000000-0000-4000-8000-000000000101", adminCookie, map[string]any{
		"is_active": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("deactivate operator expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Existing JWT must stop working IMMEDIATELY on every protected route.
	if rec := doRequest(t, router, http.MethodGet, "/api/auth/me", opCookie, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated operator /auth/me expected 401, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodGet, "/api/contacts", opCookie, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("deactivated operator /contacts expected 401, got %d", rec.Code)
	}

	// Deactivated user cannot log in again.
	if _, status := loginWithPassword(t, router, "operator@rakhat.kz", testPassword); status != http.StatusUnauthorized {
		t.Fatalf("deactivated operator login expected 401, got %d", status)
	}

	// Admin re-enables operator; OLD JWT must STILL remain invalid because token_version incremented.
	rec = doRequest(t, router, http.MethodPatch, "/api/users/00000000-0000-4000-8000-000000000101", adminCookie, map[string]any{
		"is_active": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("reactivate operator expected 200, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodGet, "/api/contacts", opCookie, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old JWT after reactivate expected 401, got %d", rec.Code)
	}
	// Fresh login works again.
	freshCookie, status := loginWithPassword(t, router, "operator@rakhat.kz", testPassword)
	if status != http.StatusOK || freshCookie == nil {
		t.Fatalf("fresh login after reactivate expected 200, got %d", status)
	}

	// Verify audit logs recorded deactivate & activate.
	var actions []string
	for _, a := range store.auditLogs {
		actions = append(actions, a.Action)
	}
	joined := strings.Join(actions, ",")
	if !strings.Contains(joined, service.ActionUserDeactivate) || !strings.Contains(joined, service.ActionUserActivate) {
		t.Fatalf("expected user.deactivate and user.activate in audit_logs, got %v", actions)
	}
}

func TestUsersHTTP_VariantA_TempPasswordAndSelfChangePassword(t *testing.T) {
	router, _, logBuf := newTestUsersRouter(t)
	adminCookie := loginAs(t, router, "admin@rakhat.kz", testPassword)

	// Admin creates a new operator with generated temporary password (Variant A).
	rec := doRequest(t, router, http.MethodPost, "/api/users", adminCookie, map[string]any{
		"full_name": "Оператор 2 (Мадина)",
		"email":     "Madina@Rakhat.KZ",
		"role":      "clinic_operator",
		"mode":      "temporary_password",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create staff expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatalf("response must never expose password_hash: %s", rec.Body.String())
	}

	var created service.CreateStaffResult
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal create response: %v", err)
	}
	if created.User.Email != "madina@rakhat.kz" {
		t.Fatalf("expected lowercased email, got %q", created.User.Email)
	}
	if created.TemporaryPassword == "" || !created.User.MustChangePassword {
		t.Fatalf("expected non-empty temporary_password and must_change_password=true, got %+v", created)
	}

	// New operator logs in on two devices.
	session1, status := loginWithPassword(t, router, "madina@rakhat.kz", created.TemporaryPassword)
	if status != http.StatusOK || session1 == nil {
		t.Fatalf("new operator login expected 200, got %d", status)
	}
	session2, status := loginWithPassword(t, router, "madina@rakhat.kz", created.TemporaryPassword)
	if status != http.StatusOK || session2 == nil {
		t.Fatalf("second session login expected 200, got %d", status)
	}

	// Wrong current password rejected with 400.
	rec = doRequest(t, router, http.MethodPost, "/api/auth/password", session1, map[string]any{
		"current_password": "WrongPassword1!",
		"new_password":     "BrandNewPass99!",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("wrong current password expected 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid own password change refreshes current cookie and invalidates session2.
	newSecret := "BrandNewPass99!"
	rec = doRequest(t, router, http.MethodPost, "/api/auth/password", session1, map[string]any{
		"current_password": created.TemporaryPassword,
		"new_password":     newSecret,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("change own password expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var refreshedCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == httpapi.SessionCookieName {
			refreshedCookie = c
		}
	}
	if refreshedCookie == nil {
		t.Fatal("expected refreshed topmd_session cookie after password change")
	}

	// Other active session (session2) is invalidated immediately.
	if rec := doRequest(t, router, http.MethodGet, "/api/auth/me", session2, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old sibling session expected 401 after password change, got %d", rec.Code)
	}
	// Refreshed cookie works and shows must_change_password=false.
	meRec := doRequest(t, router, http.MethodGet, "/api/auth/me", refreshedCookie, nil)
	if meRec.Code != http.StatusOK {
		t.Fatalf("refreshed session /auth/me expected 200, got %d", meRec.Code)
	}
	if !strings.Contains(meRec.Body.String(), `"must_change_password":false`) {
		t.Fatalf("expected must_change_password=false, got %s", meRec.Body.String())
	}

	// Old temporary password can no longer log in; new password works.
	if _, st := loginWithPassword(t, router, "madina@rakhat.kz", created.TemporaryPassword); st != http.StatusUnauthorized {
		t.Fatalf("old temp password login expected 401, got %d", st)
	}
	if _, st := loginWithPassword(t, router, "madina@rakhat.kz", newSecret); st != http.StatusOK {
		t.Fatalf("new password login expected 200, got %d", st)
	}

	// Ensure neither temporary password nor new password ever appeared in logs.
	logs := logBuf.String()
	if strings.Contains(logs, created.TemporaryPassword) || strings.Contains(logs, newSecret) {
		t.Fatalf("passwords leaked into server logs: %s", logs)
	}
}

func TestUsersHTTP_VariantB_InviteAndResetOneTimeLinks(t *testing.T) {
	router, _, logBuf := newTestUsersRouter(t)
	adminCookie := loginAs(t, router, "admin@rakhat.kz", testPassword)

	// Admin creates staff via one-time invite link (Variant B).
	rec := doRequest(t, router, http.MethodPost, "/api/users", adminCookie, map[string]any{
		"full_name": "Оператор 3 (Алия)",
		"email":     "aliya@rakhat.kz",
		"role":      "clinic_operator",
		"mode":      "invite_link",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("invite staff expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created service.CreateStaffResult
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal invite response: %v", err)
	}
	if created.TemporaryPassword != "" {
		t.Fatalf("invite_link mode should not return temporary_password")
	}
	parsedLink, err := url.Parse(created.ActionLinkPath)
	if err != nil || parsedLink.Path != "/set-password" {
		t.Fatalf("unexpected action_link_path: %q", created.ActionLinkPath)
	}
	inviteToken := parsedLink.Query().Get("token")
	if inviteToken == "" {
		t.Fatalf("missing token query param in %q", created.ActionLinkPath)
	}

	// Inspect valid invite token (public endpoint, no cookie).
	inspectRec := doRequest(t, router, http.MethodGet, "/api/auth/action-token?token="+url.QueryEscape(inviteToken), nil, nil)
	if inspectRec.Code != http.StatusOK {
		t.Fatalf("inspect invite token expected 200, got %d: %s", inspectRec.Code, inspectRec.Body.String())
	}
	if !strings.Contains(inspectRec.Body.String(), `"purpose":"invite"`) || !strings.Contains(inspectRec.Body.String(), `"aliya@rakhat.kz"`) {
		t.Fatalf("unexpected inspect payload: %s", inspectRec.Body.String())
	}

	// Complete invite setup -> sets password and returns active session cookie.
	firstPass := "AliyaSecure123!"
	setupRec := doRequest(t, router, http.MethodPost, "/api/auth/setup-password", nil, map[string]any{
		"token":        inviteToken,
		"new_password": firstPass,
	})
	if setupRec.Code != http.StatusOK {
		t.Fatalf("setup-password expected 200, got %d: %s", setupRec.Code, setupRec.Body.String())
	}
	var aliyaCookie *http.Cookie
	for _, c := range setupRec.Result().Cookies() {
		if c.Name == httpapi.SessionCookieName {
			aliyaCookie = c
		}
	}
	if aliyaCookie == nil {
		t.Fatal("expected session cookie after setup-password")
	}

	// Single-use guarantee: reusing invite token returns 410 Gone.
	reuseRec := doRequest(t, router, http.MethodPost, "/api/auth/setup-password", nil, map[string]any{
		"token":        inviteToken,
		"new_password": "AnotherPass123!",
	})
	if reuseRec.Code != http.StatusGone {
		t.Fatalf("reusing invite token expected 410, got %d: %s", reuseRec.Code, reuseRec.Body.String())
	}

	// Admin resets Aliya's password via one-time reset link (Variant B).
	resetRec := doRequest(t, router, http.MethodPost, "/api/users/"+created.User.ID+"/reset-password", adminCookie, map[string]any{
		"mode": "reset_link",
	})
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset-password expected 200, got %d: %s", resetRec.Code, resetRec.Body.String())
	}
	var resetRes service.ResetStaffPasswordResult
	if err := json.Unmarshal(resetRec.Body.Bytes(), &resetRes); err != nil {
		t.Fatalf("unmarshal reset response: %v", err)
	}
	resetParsed, _ := url.Parse(resetRes.ActionLinkPath)
	resetToken := resetParsed.Query().Get("token")
	if resetToken == "" {
		t.Fatalf("missing reset token in %q", resetRes.ActionLinkPath)
	}

	// Existing session AND old password must immediately stop working after reset!
	if rec := doRequest(t, router, http.MethodGet, "/api/auth/me", aliyaCookie, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session after reset expected 401, got %d", rec.Code)
	}
	if _, st := loginWithPassword(t, router, "aliya@rakhat.kz", firstPass); st != http.StatusUnauthorized {
		t.Fatalf("old password after reset expected 401, got %d", st)
	}

	// Completing reset link restores access with new password.
	secondPass := "AliyaReset456!"
	setupRec2 := doRequest(t, router, http.MethodPost, "/api/auth/setup-password", nil, map[string]any{
		"token":        resetToken,
		"new_password": secondPass,
	})
	if setupRec2.Code != http.StatusOK {
		t.Fatalf("setup-password after reset expected 200, got %d: %s", setupRec2.Code, setupRec2.Body.String())
	}
	if _, st := loginWithPassword(t, router, "aliya@rakhat.kz", secondPass); st != http.StatusOK {
		t.Fatalf("login with reset password expected 200, got %d", st)
	}

	// Ensure raw tokens and passwords never leaked into logs.
	logs := logBuf.String()
	for _, secret := range []string{inviteToken, resetToken, firstPass, secondPass} {
		if strings.Contains(logs, secret) {
			t.Fatalf("secret leaked into logs: %s", logs)
		}
	}
}

func TestUsersHTTP_RBAC_TenantIsolationAndSafetyGuards(t *testing.T) {
	router, _, _ := newTestUsersRouter(t)

	rakhatAdmin := loginAs(t, router, "admin@rakhat.kz", testPassword)
	rakhatOp := loginAs(t, router, "operator@rakhat.kz", testPassword)
	nddaOp := loginAs(t, router, "operator@ndda.kz", testPassword)
	teamCookie := loginAs(t, router, "team@topmd.kz", testPassword)
	supportCookie := loginAs(t, router, "support@topmd.kz", testPassword)

	// 1. clinic_admin sees all rakhat users (including disabled) and NEVER ndda/topmd users.
	listRec := doRequest(t, router, http.MethodGet, "/api/users", rakhatAdmin, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("admin list users expected 200, got %d", listRec.Code)
	}
	body := listRec.Body.String()
	if !strings.Contains(body, "operator@rakhat.kz") || !strings.Contains(body, "disabled@rakhat.kz") {
		t.Fatalf("expected rakhat users in admin list: %s", body)
	}
	if strings.Contains(body, "operator@ndda.kz") || strings.Contains(body, "team@topmd.kz") || strings.Contains(body, "password_hash") {
		t.Fatalf("tenant leak or password_hash leak in admin list: %s", body)
	}

	// 2. clinic_operator sees only active peers of own org (for CRM-19/20 dropdowns), cannot mutate.
	opListRec := doRequest(t, router, http.MethodGet, "/api/users", rakhatOp, nil)
	if opListRec.Code != http.StatusOK {
		t.Fatalf("operator list users expected 200, got %d", opListRec.Code)
	}
	if strings.Contains(opListRec.Body.String(), "disabled@rakhat.kz") || strings.Contains(opListRec.Body.String(), "operator@ndda.kz") {
		t.Fatalf("operator list must contain only active own-clinic peers: %s", opListRec.Body.String())
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/users", rakhatOp, map[string]any{
		"full_name": "X", "email": "x@rakhat.kz", "role": "clinic_operator",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("operator create user expected 403, got %d", rec.Code)
	}

	// 3. topmd_support gets 403 on /api/users; topmd_team sees only topmd_internal active users and gets 403 on mutations.
	if rec := doRequest(t, router, http.MethodGet, "/api/users", supportCookie, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("support list users expected 403, got %d", rec.Code)
	}
	teamList := doRequest(t, router, http.MethodGet, "/api/users", teamCookie, nil)
	if teamList.Code != http.StatusOK || strings.Contains(teamList.Body.String(), "rakhat.kz") {
		t.Fatalf("team list users expected 200 without clinic users, got %d: %s", teamList.Code, teamList.Body.String())
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/users", teamCookie, map[string]any{
		"full_name": "X", "email": "x@topmd.kz", "role": "clinic_operator",
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("team create user expected 403, got %d", rec.Code)
	}

	// 4. Cross-tenant isolation: rakhat admin cannot update or reset ndda operator (404).
	const nddaOpID = "00000000-0000-4000-8000-000000000103"
	if rec := doRequest(t, router, http.MethodPatch, "/api/users/"+nddaOpID, rakhatAdmin, map[string]any{
		"is_active": false,
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant PATCH expected 404, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/users/"+nddaOpID+"/reset-password", rakhatAdmin, map[string]any{
		"mode": "temporary_password",
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant reset-password expected 404, got %d", rec.Code)
	}
	// Verify NDDA operator session is untouched.
	if rec := doRequest(t, router, http.MethodGet, "/api/auth/me", nddaOp, nil); rec.Code != http.StatusOK {
		t.Fatalf("ndda operator session should remain valid, got %d", rec.Code)
	}

	// 5. Safety guards: self-deactivation, self-demotion, invalid role, duplicate email.
	const rakhatAdminID = "00000000-0000-4000-8000-000000000102"
	if rec := doRequest(t, router, http.MethodPatch, "/api/users/"+rakhatAdminID, rakhatAdmin, map[string]any{
		"is_active": false,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("self-deactivation expected 400, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodPatch, "/api/users/"+rakhatAdminID, rakhatAdmin, map[string]any{
		"role": "clinic_operator",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("self-demotion expected 400, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/users", rakhatAdmin, map[string]any{
		"full_name": "Bad Role", "email": "bad@rakhat.kz", "role": "topmd_team",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("disallowed role expected 400, got %d", rec.Code)
	}
	if rec := doRequest(t, router, http.MethodPost, "/api/users", rakhatAdmin, map[string]any{
		"full_name": "Duplicate", "email": "operator@rakhat.kz", "role": "clinic_operator",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate email expected 409, got %d", rec.Code)
	}

	// 6. All roles (including topmd_support and topmd_team) can change their own password.
	for name, cookie := range map[string]*http.Cookie{
		"support": supportCookie,
		"team":    teamCookie,
	} {
		rec := doRequest(t, router, http.MethodPost, "/api/auth/password", cookie, map[string]any{
			"current_password": testPassword,
			"new_password":     "RolePassNew99!",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s own password change expected 200, got %d: %s", name, rec.Code, rec.Body.String())
		}
	}
}
