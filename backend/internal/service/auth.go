package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/crypto/bcrypt"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Role enumerates RBAC roles enforced across TopMD CRM.
type Role string

const (
	RoleClinicOperator Role = "clinic_operator"
	RoleClinicAdmin    Role = "clinic_admin"
	RoleTopMDTeam      Role = "topmd_team"
	RoleTopMDSupport   Role = "topmd_support"
)

// IsValid reports whether the role is one of the known RBAC roles.
func (r Role) IsValid() bool {
	switch r {
	case RoleClinicOperator, RoleClinicAdmin, RoleTopMDTeam, RoleTopMDSupport:
		return true
	default:
		return false
	}
}

// IsClinic reports whether the role belongs to a clinic tenant.
func (r Role) IsClinic() bool {
	return r == RoleClinicOperator || r == RoleClinicAdmin
}

// RequiresPIIMasking reports whether patient PII must be masked in API responses for this role.
func (r Role) RequiresPIIMasking() bool {
	return r == RoleTopMDSupport
}

// Sentinel domain errors mapped to HTTP status codes by the transport layer.
var (
	ErrUnauthorized          = errors.New("unauthorized")
	ErrForbidden             = errors.New("forbidden")
	ErrNotFound              = errors.New("not found")
	ErrBadRequest            = errors.New("bad request")
	ErrSupportAccessDisabled = fmt.Errorf("%w: organization has disabled support access", ErrForbidden)
)

// Principal represents the authenticated caller stored in request context.
type Principal struct {
	UserID         pgtype.UUID
	OrganizationID string
	Role           Role
	TokenVersion   int32
}

type principalCtxKey struct{}

// WithPrincipal attaches an authenticated Principal to ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalCtxKey{}, p)
}

// PrincipalFromContext extracts the authenticated Principal from ctx.
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalCtxKey{}).(Principal)
	return p, ok
}

// OrganizationSettings parses relevant security flags from organizations.settings JSONB.
type OrganizationSettings struct {
	SupportAccess bool `json:"support_access"`
}

// ParseOrganizationSettings parses organizations.settings JSONB with fail-closed defaults.
func ParseOrganizationSettings(raw []byte) OrganizationSettings {
	var s OrganizationSettings
	if len(raw) == 0 {
		return s
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return OrganizationSettings{}
	}
	return s
}

// AuthStore is the minimal sqlc persistence contract required by AuthService.
type AuthStore interface {
	GetUserByEmail(ctx context.Context, email string) (sqlc.User, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	GetOrganizationByID(ctx context.Context, id string) (sqlc.Organization, error)
}

// OrganizationSummary describes a tenant organization accessible to the authenticated user.
type OrganizationSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// UserProfile is the safe public representation of an authenticated user (never includes password_hash).
type UserProfile struct {
	ID                      string                `json:"id"`
	OrganizationID          string                `json:"organization_id"`
	OrganizationName        string                `json:"organization_name"`
	Email                   string                `json:"email"`
	FullName                string                `json:"full_name"`
	Role                    Role                  `json:"role"`
	PIIMasked               bool                  `json:"pii_masked"`
	MustChangePassword      bool                  `json:"must_change_password"`
	AccessibleOrganizations []OrganizationSummary `json:"accessible_organizations,omitempty"`
}

// LoginResult is returned on successful authentication.
type LoginResult struct {
	Token     string
	ExpiresAt time.Time
	User      UserProfile
}

// AuthService manages password verification, HS256 JWT issuance/validation, and caller lookup.
type AuthService struct {
	store  AuthStore
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// DefaultTokenTTL is the default lifetime of a session JWT/cookie.
const DefaultTokenTTL = 24 * time.Hour

// NewAuthService creates a new AuthService.
func NewAuthService(store AuthStore, secret string, ttl time.Duration) *AuthService {
	if ttl <= 0 {
		ttl = DefaultTokenTTL
	}
	return &AuthService{
		store:  store,
		secret: []byte(secret),
		ttl:    ttl,
		now:    func() time.Time { return time.Now().UTC() },
	}
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type jwtClaims struct {
	Sub   string `json:"sub"`
	OrgID string `json:"org_id"`
	Role  Role   `json:"role"`
	TV    int32  `json:"tv,omitempty"`
	Iat   int64  `json:"iat"`
	Exp   int64  `json:"exp"`
}

func effectiveTokenVersion(v int32) int32 {
	if v <= 0 {
		return 1
	}
	return v
}

// Login authenticates a user by email and password and issues a signed JWT.
func (s *AuthService) Login(ctx context.Context, email, password string) (LoginResult, error) {
	if s.store == nil || len(s.secret) == 0 {
		return LoginResult{}, ErrUnauthorized
	}

	normalizedEmail := strings.ToLower(strings.TrimSpace(email))
	if normalizedEmail == "" || password == "" {
		return LoginResult{}, ErrUnauthorized
	}

	user, err := s.store.GetUserByEmail(ctx, normalizedEmail)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LoginResult{}, ErrUnauthorized
		}
		return LoginResult{}, fmt.Errorf("lookup user by email: %w", err)
	}

	if !user.IsActive {
		return LoginResult{}, ErrUnauthorized
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return LoginResult{}, ErrUnauthorized
	}

	return s.IssueSessionForUser(ctx, user)
}

// IssueSessionForUser signs a fresh session JWT and builds the public UserProfile for an active user.
func (s *AuthService) IssueSessionForUser(ctx context.Context, user sqlc.User) (LoginResult, error) {
	if s.store == nil || len(s.secret) == 0 {
		return LoginResult{}, ErrUnauthorized
	}
	if !user.IsActive {
		return LoginResult{}, ErrUnauthorized
	}

	role := Role(user.Role)
	if !role.IsValid() {
		return LoginResult{}, ErrUnauthorized
	}

	org, err := s.store.GetOrganizationByID(ctx, user.OrganizationID)
	if err != nil {
		return LoginResult{}, fmt.Errorf("lookup organization: %w", err)
	}

	principal := Principal{
		UserID:         user.ID,
		OrganizationID: user.OrganizationID,
		Role:           role,
		TokenVersion:   effectiveTokenVersion(user.TokenVersion),
	}
	token, expiresAt, err := s.SignToken(principal)
	if err != nil {
		return LoginResult{}, err
	}

	return LoginResult{
		Token:     token,
		ExpiresAt: expiresAt,
		User: UserProfile{
			ID:                      FormatUUID(user.ID),
			OrganizationID:          user.OrganizationID,
			OrganizationName:        org.Name,
			Email:                   user.Email,
			FullName:                user.FullName,
			Role:                    role,
			PIIMasked:               role.RequiresPIIMasking(),
			MustChangePassword:      user.MustChangePassword,
			AccessibleOrganizations: s.resolveAccessibleOrganizations(ctx, role, org),
		},
	}, nil
}

// AuthenticateToken verifies the JWT cryptographically and validates live user state
// (active flag, role match, and token_version) against the persistence store.
func (s *AuthService) AuthenticateToken(ctx context.Context, token string) (Principal, error) {
	p, err := s.VerifyToken(token)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	if s.store == nil {
		return Principal{}, ErrUnauthorized
	}

	user, err := s.store.GetUserByID(ctx, sqlc.GetUserByIDParams{
		ID:             p.UserID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Principal{}, ErrUnauthorized
		}
		return Principal{}, fmt.Errorf("lookup user for token: %w", err)
	}

	if !user.IsActive {
		return Principal{}, ErrUnauthorized
	}

	role := Role(user.Role)
	if !role.IsValid() || role != p.Role {
		return Principal{}, ErrUnauthorized
	}

	if effectiveTokenVersion(user.TokenVersion) != effectiveTokenVersion(p.TokenVersion) {
		return Principal{}, ErrUnauthorized
	}

	p.TokenVersion = effectiveTokenVersion(user.TokenVersion)
	return p, nil
}

// Me returns the active profile for an authenticated Principal.
func (s *AuthService) Me(ctx context.Context, p Principal) (UserProfile, error) {
	if s.store == nil {
		return UserProfile{}, ErrUnauthorized
	}

	user, err := s.store.GetUserByID(ctx, sqlc.GetUserByIDParams{
		ID:             p.UserID,
		OrganizationID: p.OrganizationID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return UserProfile{}, ErrUnauthorized
		}
		return UserProfile{}, fmt.Errorf("lookup user by id: %w", err)
	}

	if !user.IsActive {
		return UserProfile{}, ErrUnauthorized
	}

	role := Role(user.Role)
	if !role.IsValid() || role != p.Role {
		return UserProfile{}, ErrUnauthorized
	}
	if effectiveTokenVersion(user.TokenVersion) != effectiveTokenVersion(p.TokenVersion) {
		return UserProfile{}, ErrUnauthorized
	}

	org, err := s.store.GetOrganizationByID(ctx, user.OrganizationID)
	if err != nil {
		return UserProfile{}, fmt.Errorf("lookup organization: %w", err)
	}

	return UserProfile{
		ID:                      FormatUUID(user.ID),
		OrganizationID:          user.OrganizationID,
		OrganizationName:        org.Name,
		Email:                   user.Email,
		FullName:                user.FullName,
		Role:                    role,
		PIIMasked:               role.RequiresPIIMasking(),
		MustChangePassword:      user.MustChangePassword,
		AccessibleOrganizations: s.resolveAccessibleOrganizations(ctx, role, org),
	}, nil
}

func (s *AuthService) resolveAccessibleOrganizations(ctx context.Context, role Role, ownOrg sqlc.Organization) []OrganizationSummary {
	if role.IsClinic() {
		return []OrganizationSummary{{ID: ownOrg.ID, Name: ownOrg.Name}}
	}

	lister, ok := s.store.(interface {
		ListOrganizations(ctx context.Context) ([]sqlc.Organization, error)
	})
	if !ok {
		return nil
	}

	orgs, err := lister.ListOrganizations(ctx)
	if err != nil {
		return nil
	}

	out := make([]OrganizationSummary, 0, len(orgs))
	for _, org := range orgs {
		if role == RoleTopMDSupport && !ParseOrganizationSettings(org.Settings).SupportAccess {
			continue
		}
		out = append(out, OrganizationSummary{
			ID:   org.ID,
			Name: org.Name,
		})
	}
	return out
}

// SignToken creates an HS256-signed JWT for the given Principal.
func (s *AuthService) SignToken(p Principal) (string, time.Time, error) {
	if len(s.secret) == 0 {
		return "", time.Time{}, errors.New("jwt secret is not configured")
	}
	if !p.UserID.Valid || p.OrganizationID == "" || !p.Role.IsValid() {
		return "", time.Time{}, ErrUnauthorized
	}

	now := s.now()
	exp := now.Add(s.ttl)

	headerBytes, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal jwt header: %w", err)
	}
	claimsBytes, err := json.Marshal(jwtClaims{
		Sub:   FormatUUID(p.UserID),
		OrgID: p.OrganizationID,
		Role:  p.Role,
		TV:    effectiveTokenVersion(p.TokenVersion),
		Iat:   now.Unix(),
		Exp:   exp.Unix(),
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("marshal jwt claims: %w", err)
	}

	enc := base64.RawURLEncoding
	signingInput := enc.EncodeToString(headerBytes) + "." + enc.EncodeToString(claimsBytes)
	sig := s.signHS256(signingInput)
	return signingInput + "." + enc.EncodeToString(sig), exp, nil
}

// VerifyToken validates an HS256 JWT and returns the embedded Principal.
func (s *AuthService) VerifyToken(token string) (Principal, error) {
	if len(s.secret) == 0 || token == "" {
		return Principal{}, ErrUnauthorized
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return Principal{}, ErrUnauthorized
	}

	enc := base64.RawURLEncoding
	headerBytes, err := enc.DecodeString(parts[0])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	var hdr jwtHeader
	if err := json.Unmarshal(headerBytes, &hdr); err != nil {
		return Principal{}, ErrUnauthorized
	}
	if hdr.Alg != "HS256" || (hdr.Typ != "" && hdr.Typ != "JWT") {
		return Principal{}, ErrUnauthorized
	}

	sig, err := enc.DecodeString(parts[2])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	expectedSig := s.signHS256(parts[0] + "." + parts[1])
	if !hmac.Equal(sig, expectedSig) {
		return Principal{}, ErrUnauthorized
	}

	claimsBytes, err := enc.DecodeString(parts[1])
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	var claims jwtClaims
	if err := json.Unmarshal(claimsBytes, &claims); err != nil {
		return Principal{}, ErrUnauthorized
	}

	if claims.Exp <= s.now().Unix() {
		return Principal{}, ErrUnauthorized
	}
	if claims.OrgID == "" || !claims.Role.IsValid() {
		return Principal{}, ErrUnauthorized
	}

	userID, err := ParseUUID(claims.Sub)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}

	return Principal{
		UserID:         userID,
		OrganizationID: claims.OrgID,
		Role:           claims.Role,
		TokenVersion:   effectiveTokenVersion(claims.TV),
	}, nil
}

func (s *AuthService) signHS256(input string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte(input))
	return mac.Sum(nil)
}

// FormatUUID returns the canonical lowercase hyphenated UUID string, or "" if invalid.
func FormatUUID(u pgtype.UUID) string {
	if !u.Valid {
		return ""
	}
	b := u.Bytes
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ParseUUID parses a canonical UUID string into pgtype.UUID.
func ParseUUID(raw string) (pgtype.UUID, error) {
	var u pgtype.UUID
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return u, fmt.Errorf("%w: empty uuid", ErrBadRequest)
	}
	if err := u.Scan(trimmed); err != nil || !u.Valid {
		return pgtype.UUID{}, fmt.Errorf("%w: invalid uuid", ErrBadRequest)
	}
	return u, nil
}
