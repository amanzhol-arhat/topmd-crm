package service

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

func TestJWTManagerSignAndVerify(t *testing.T) {
	baseNow := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	svc := NewAuthService(nil, "super-secret-key-for-tests-32-bytes!", time.Hour)
	svc.now = func() time.Time { return baseNow }

	uid, err := ParseUUID("00000000-0000-4000-8000-000000000101")
	if err != nil {
		t.Fatalf("parse uuid: %v", err)
	}
	want := Principal{
		UserID:         uid,
		OrganizationID: "rakhat",
		Role:           RoleClinicOperator,
	}

	token, exp, err := svc.SignToken(want)
	if err != nil {
		t.Fatalf("SignToken failed: %v", err)
	}
	if !exp.Equal(baseNow.Add(time.Hour)) {
		t.Fatalf("exp = %v, want %v", exp, baseNow.Add(time.Hour))
	}

	got, err := svc.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}
	if got.OrganizationID != want.OrganizationID || got.Role != want.Role || FormatUUID(got.UserID) != FormatUUID(want.UserID) {
		t.Fatalf("got principal %+v, want %+v", got, want)
	}

	t.Run("expired token rejected", func(t *testing.T) {
		expiredSvc := NewAuthService(nil, "super-secret-key-for-tests-32-bytes!", time.Hour)
		expiredSvc.now = func() time.Time { return baseNow.Add(2 * time.Hour) }
		if _, err := expiredSvc.VerifyToken(token); err == nil {
			t.Fatal("expected expired token to fail")
		}
	})

	t.Run("wrong secret rejected", func(t *testing.T) {
		other := NewAuthService(nil, "different-secret-key-for-tests-32b!", time.Hour)
		other.now = func() time.Time { return baseNow }
		if _, err := other.VerifyToken(token); err == nil {
			t.Fatal("expected token signed with different secret to fail")
		}
	})

	t.Run("tampered payload rejected", func(t *testing.T) {
		parts := strings.Split(token, ".")
		fakePayload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"00000000-0000-4000-8000-000000000101","org_id":"ndda","role":"clinic_admin","iat":1,"exp":9999999999}`))
		tampered := parts[0] + "." + fakePayload + "." + parts[2]
		if _, err := svc.VerifyToken(tampered); err == nil {
			t.Fatal("expected tampered token to fail")
		}
	})

	t.Run("alg none rejected", func(t *testing.T) {
		parts := strings.Split(token, ".")
		noneHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
		forged := noneHeader + "." + parts[1] + "."
		if _, err := svc.VerifyToken(forged); err == nil {
			t.Fatal("expected alg=none token to fail")
		}
	})
}

func TestPIIMasking(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	tests := []struct {
		name     string
		phone    *string
		ig       *string
		wantName string
		wantPh   *string
		wantIG   *string
	}{
		{
			name:     "standard kz phone",
			phone:    strPtr("+77015550134"),
			wantName: "Пациент …0134",
			wantPh:   strPtr("+7 ••• ••• 0134"),
		},
		{
			name:     "formatted kz phone",
			phone:    strPtr("+7 (707) 222-10-40"),
			wantName: "Пациент …1040",
			wantPh:   strPtr("+7 ••• ••• 1040"),
		},
		{
			name:     "instagram only without phone",
			phone:    nil,
			ig:       strPtr("@aru_k"),
			wantName: "Пациент …",
			wantPh:   nil,
			wantIG:   strPtr("@••••"),
		},
		{
			name:     "short phone fallback",
			phone:    strPtr("123"),
			wantName: "Пациент …",
			wantPh:   strPtr("+7 ••• ••• ••••"),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := MaskDisplayName(tc.phone); got != tc.wantName {
				t.Errorf("MaskDisplayName = %q, want %q", got, tc.wantName)
			}
			gotPh := MaskPhone(tc.phone)
			if (gotPh == nil) != (tc.wantPh == nil) || (gotPh != nil && *gotPh != *tc.wantPh) {
				t.Errorf("MaskPhone = %v, want %v", gotPh, tc.wantPh)
			}
			gotIG := MaskIGUsername(tc.ig)
			if (gotIG == nil) != (tc.wantIG == nil) || (gotIG != nil && *gotIG != *tc.wantIG) {
				t.Errorf("MaskIGUsername = %v, want %v", gotIG, tc.wantIG)
			}
		})
	}
}

func TestParseOrganizationSettingsFailClosed(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "enabled", raw: `{"support_access": true}`, want: true},
		{name: "disabled", raw: `{"support_access": false}`, want: false},
		{name: "missing key defaults false", raw: `{"timezone":"Asia/Almaty"}`, want: false},
		{name: "empty json defaults false", raw: ``, want: false},
		{name: "corrupt json defaults false", raw: `{bad`, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseOrganizationSettings([]byte(tc.raw)).SupportAccess
			if got != tc.want {
				t.Errorf("SupportAccess = %v, want %v", got, tc.want)
			}
		})
	}
}

type stubAuthStore struct {
	user sqlc.User
	err  error
}

func (s *stubAuthStore) GetUserByEmail(context.Context, string) (sqlc.User, error) {
	return s.user, s.err
}

func (s *stubAuthStore) GetUserByID(context.Context, sqlc.GetUserByIDParams) (sqlc.User, error) {
	if s.err != nil {
		return sqlc.User{}, s.err
	}
	return s.user, nil
}

func (s *stubAuthStore) GetOrganizationByID(context.Context, string) (sqlc.Organization, error) {
	return sqlc.Organization{ID: s.user.OrganizationID, Name: "Test Org"}, nil
}

func TestAuthenticateTokenChecksLiveUserState(t *testing.T) {
	uid, _ := ParseUUID("00000000-0000-4000-8000-000000000101")
	store := &stubAuthStore{
		user: sqlc.User{
			ID:             uid,
			OrganizationID: "rakhat",
			Email:          "operator@rakhat.kz",
			Role:           string(RoleClinicOperator),
			IsActive:       true,
			TokenVersion:   2,
		},
	}
	svc := NewAuthService(store, "super-secret-key-for-tests-32-bytes!", time.Hour)
	tok, _, err := svc.SignToken(Principal{
		UserID:         uid,
		OrganizationID: "rakhat",
		Role:           RoleClinicOperator,
		TokenVersion:   2,
	})
	if err != nil {
		t.Fatalf("SignToken: %v", err)
	}

	if _, err := svc.AuthenticateToken(context.Background(), tok); err != nil {
		t.Fatalf("active matching token should pass, got %v", err)
	}

	store.user.IsActive = false
	if _, err := svc.AuthenticateToken(context.Background(), tok); err == nil {
		t.Fatal("expected inactive user token to be rejected")
	}

	store.user.IsActive = true
	store.user.TokenVersion = 3
	if _, err := svc.AuthenticateToken(context.Background(), tok); err == nil {
		t.Fatal("expected stale token_version to be rejected")
	}

	store.user.TokenVersion = 2
	store.user.Role = string(RoleClinicAdmin)
	if _, err := svc.AuthenticateToken(context.Background(), tok); err == nil {
		t.Fatal("expected mismatched role to be rejected")
	}

	store.err = pgx.ErrNoRows
	if _, err := svc.AuthenticateToken(context.Background(), tok); err == nil {
		t.Fatal("expected missing user to be rejected")
	}
}
