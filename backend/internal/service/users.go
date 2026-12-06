package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"github.com/TopMDHealth/topmd-crm/backend/internal/db/sqlc"
)

// Audit actions for staff management and password lifecycle.
const (
	ActionUserCreate                = "user.create"
	ActionUserUpdate                = "user.update"
	ActionUserChangeRole            = "user.change_role"
	ActionUserDeactivate            = "user.deactivate"
	ActionUserActivate              = "user.activate"
	ActionUserResetPassword         = "user.reset_password"
	ActionAuthChangePassword        = "auth.change_password"
	ActionAuthAcceptInvite          = "auth.accept_invite"
	ActionAuthCompleteResetPassword = "auth.complete_reset_password"
)

// Access-provisioning modes for Variant A (temporary password) and Variant B (one-time link).
const (
	ProvisionModeTemporaryPassword = "temporary_password"
	ProvisionModeInviteLink        = "invite_link"
	ProvisionModeResetLink         = "reset_link"
)

// Token purposes stored in user_action_tokens.
const (
	ActionTokenPurposeInvite        = "invite"
	ActionTokenPurposeResetPassword = "reset_password"
)

// DefaultActionTokenTTL is the default validity window for invite and password-reset links.
const DefaultActionTokenTTL = 24 * time.Hour

const (
	minPasswordRunes = 8
	maxPasswordBytes = 72
	maxFullNameRunes = 120
	maxEmailLen      = 254
)

// Sentinel errors for user management and password flows.
var (
	ErrConflict     = errors.New("conflict")
	ErrTokenInvalid = errors.New("action token invalid or expired")
)

// UserError carries a structured machine code and user-safe message alongside a sentinel base error.
type UserError struct {
	Base    error
	Code    string
	Message string
}

func (e *UserError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Base != nil {
		return e.Base.Error()
	}
	return e.Code
}

func (e *UserError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Base
}

func newUserError(base error, code, message string) error {
	return &UserError{Base: base, Code: code, Message: message}
}

// UserStore is the minimal sqlc persistence contract required by UserService.
type UserStore interface {
	GetUserByEmail(ctx context.Context, email string) (sqlc.User, error)
	GetUserByID(ctx context.Context, arg sqlc.GetUserByIDParams) (sqlc.User, error)
	ListUsersByOrg(ctx context.Context, organizationID string) ([]sqlc.User, error)
	ListActiveUsersByOrg(ctx context.Context, organizationID string) ([]sqlc.User, error)
	CountActiveAdminsByOrg(ctx context.Context, organizationID string) (int64, error)
	CreateUser(ctx context.Context, arg sqlc.CreateUserParams) (sqlc.User, error)
	UpdateUserByAdmin(ctx context.Context, arg sqlc.UpdateUserByAdminParams) (sqlc.User, error)
	UpdateUserPassword(ctx context.Context, arg sqlc.UpdateUserPasswordParams) (sqlc.User, error)
	CreateUserActionToken(ctx context.Context, arg sqlc.CreateUserActionTokenParams) (sqlc.UserActionToken, error)
	InvalidateUserActionTokens(ctx context.Context, arg sqlc.InvalidateUserActionTokensParams) error
	GetUserActionTokenByHash(ctx context.Context, tokenHash string) (sqlc.GetUserActionTokenByHashRow, error)
	ConsumeUserActionToken(ctx context.Context, arg sqlc.ConsumeUserActionTokenParams) (sqlc.UserActionToken, error)
	CreateAuditLog(ctx context.Context, arg sqlc.CreateAuditLogParams) (sqlc.AuditLog, error)
}

// UserTxRunner executes a callback inside a database transaction with a tx-bound UserStore.
type UserTxRunner interface {
	RunInTx(ctx context.Context, fn func(txStore UserStore) error) error
}

// PgxUserTxRunner implements UserTxRunner using pgxpool.Pool and sqlc.Queries.WithTx.
type PgxUserTxRunner struct {
	pool    *pgxpool.Pool
	queries *sqlc.Queries
}

// NewPgxUserTxRunner builds a UserTxRunner backed by a pgxpool.Pool.
func NewPgxUserTxRunner(pool *pgxpool.Pool, queries *sqlc.Queries) *PgxUserTxRunner {
	return &PgxUserTxRunner{pool: pool, queries: queries}
}

// RunInTx starts a pgx.Tx, executes fn with tx-bound sqlc queries, and commits or rolls back.
func (r *PgxUserTxRunner) RunInTx(ctx context.Context, fn func(txStore UserStore) error) error {
	if r == nil || r.pool == nil || r.queries == nil {
		return errors.New("user tx runner is not configured")
	}
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin user tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	if err := fn(r.queries.WithTx(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit user tx: %w", err)
	}
	return nil
}

// StaffUserDTO is the safe public representation of an organization staff member (never includes password_hash).
type StaffUserDTO struct {
	ID                 string     `json:"id"`
	OrganizationID     string     `json:"organization_id"`
	Email              string     `json:"email"`
	FullName           string     `json:"full_name"`
	Role               Role       `json:"role"`
	IsActive           bool       `json:"is_active"`
	MustChangePassword bool       `json:"must_change_password"`
	PasswordUpdatedAt  *time.Time `json:"password_updated_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// CreateStaffInput describes a clinic_admin request to add a staff member.
type CreateStaffInput struct {
	FullName string
	Email    string
	Role     string
	Mode     string // "temporary_password" | "invite_link"
	Password string // optional in temporary_password mode (generated if blank)
}

// CreateStaffResult returns the created staff user plus one-time provisioning credentials.
type CreateStaffResult struct {
	User                 StaffUserDTO `json:"user"`
	Mode                 string       `json:"mode"`
	TemporaryPassword    string       `json:"temporary_password,omitempty"`
	ActionLinkPath       string       `json:"action_link_path,omitempty"`
	ActionTokenExpiresAt *time.Time   `json:"action_token_expires_at,omitempty"`
}

// UpdateStaffInput describes a partial update of a staff member by clinic_admin.
type UpdateStaffInput struct {
	FullName *string
	Role     *string
	IsActive *bool
}

// ResetStaffPasswordInput describes a clinic_admin password reset request.
type ResetStaffPasswordInput struct {
	Mode     string // "temporary_password" | "reset_link"
	Password string // optional in temporary_password mode (generated if blank)
}

// ResetStaffPasswordResult returns the updated user plus one-time reset credentials.
type ResetStaffPasswordResult struct {
	User                 StaffUserDTO `json:"user"`
	Mode                 string       `json:"mode"`
	TemporaryPassword    string       `json:"temporary_password,omitempty"`
	ActionLinkPath       string       `json:"action_link_path,omitempty"`
	ActionTokenExpiresAt *time.Time   `json:"action_token_expires_at,omitempty"`
}

// ChangeOwnPasswordInput holds the current and new password for an authenticated user.
type ChangeOwnPasswordInput struct {
	CurrentPassword string
	NewPassword     string
}

// ActionTokenInfo describes a valid one-time invite/reset link for the public setup page.
type ActionTokenInfo struct {
	Purpose          string    `json:"purpose"`
	Email            string    `json:"email"`
	FullName         string    `json:"full_name"`
	OrganizationName string    `json:"organization_name"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// UserService handles staff administration, self-service password change, and one-time invite/reset tokens.
type UserService struct {
	store      UserStore
	txRunner   UserTxRunner
	auth       *AuthService
	logger     *slog.Logger
	bcryptCost int
	tokenTTL   time.Duration
	now        func() time.Time
}

// NewUserService creates a new UserService.
func NewUserService(store UserStore, txRunner UserTxRunner, auth *AuthService, logger *slog.Logger) *UserService {
	if logger == nil {
		logger = slog.Default()
	}
	return &UserService{
		store:      store,
		txRunner:   txRunner,
		auth:       auth,
		logger:     logger,
		bcryptCost: bcrypt.DefaultCost,
		tokenTTL:   DefaultActionTokenTTL,
		now:        func() time.Time { return time.Now().UTC() },
	}
}

// SetBcryptCost overrides bcrypt cost (intended for fast deterministic unit tests).
func (s *UserService) SetBcryptCost(cost int) {
	if cost >= bcrypt.MinCost && cost <= bcrypt.MaxCost {
		s.bcryptCost = cost
	}
}

// ListStaff returns staff members strictly within the caller's organization_id.
// clinic_admin sees all clinic staff (active and disabled); clinic_operator and topmd_team see only active peers.
func (s *UserService) ListStaff(ctx context.Context, p Principal) ([]StaffUserDTO, error) {
	if s.store == nil {
		return nil, ErrUnauthorized
	}

	var (
		rows []sqlc.User
		err  error
	)
	switch p.Role {
	case RoleClinicAdmin:
		rows, err = s.store.ListUsersByOrg(ctx, p.OrganizationID)
	case RoleClinicOperator, RoleTopMDTeam:
		rows, err = s.store.ListActiveUsersByOrg(ctx, p.OrganizationID)
	default:
		return nil, ErrForbidden
	}
	if err != nil {
		return nil, fmt.Errorf("list staff users: %w", err)
	}

	items := make([]StaffUserDTO, 0, len(rows))
	for _, u := range rows {
		items = append(items, toStaffUserDTO(u))
	}
	return items, nil
}

// CreateStaff adds a new clinic_operator or clinic_admin strictly inside the caller's organization_id.
func (s *UserService) CreateStaff(ctx context.Context, p Principal, in CreateStaffInput) (CreateStaffResult, error) {
	if s.store == nil || s.txRunner == nil {
		return CreateStaffResult{}, ErrUnauthorized
	}
	if p.Role != RoleClinicAdmin {
		return CreateStaffResult{}, ErrForbidden
	}

	fullName, err := validateFullName(in.FullName)
	if err != nil {
		return CreateStaffResult{}, err
	}
	email, err := normalizeAndValidateEmail(in.Email)
	if err != nil {
		return CreateStaffResult{}, err
	}
	role, err := validateClinicStaffRole(in.Role)
	if err != nil {
		return CreateStaffResult{}, err
	}

	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = ProvisionModeTemporaryPassword
	}
	if mode != ProvisionModeTemporaryPassword && mode != ProvisionModeInviteLink {
		return CreateStaffResult{}, newUserError(ErrBadRequest, "invalid_mode", "Неверный способ выдачи доступа")
	}

	var (
		tempPassword  string
		rawToken      string
		tokenHash     string
		tokenExpires  time.Time
		passwordToSet string
	)

	if mode == ProvisionModeTemporaryPassword {
		if in.Password != "" {
			if err := validatePassword(in.Password); err != nil {
				return CreateStaffResult{}, err
			}
			tempPassword = in.Password
		} else {
			tempPassword, err = generateTemporaryPassword(12)
			if err != nil {
				return CreateStaffResult{}, fmt.Errorf("generate temporary password: %w", err)
			}
		}
		passwordToSet = tempPassword
	} else {
		// Unusable random password until the user completes the one-time invite link.
		placeholder, genErr := generateRandomSecret(32)
		if genErr != nil {
			return CreateStaffResult{}, fmt.Errorf("generate placeholder password: %w", genErr)
		}
		passwordToSet = placeholder

		rawToken, tokenHash, genErr = generateActionToken()
		if genErr != nil {
			return CreateStaffResult{}, fmt.Errorf("generate invite token: %w", genErr)
		}
		tokenExpires = s.now().Add(s.tokenTTL)
	}

	pwHash, err := bcrypt.GenerateFromPassword([]byte(passwordToSet), s.bcryptCost)
	if err != nil {
		return CreateStaffResult{}, fmt.Errorf("hash staff password: %w", err)
	}

	var created sqlc.User
	err = s.txRunner.RunInTx(ctx, func(tx UserStore) error {
		if _, lookupErr := tx.GetUserByEmail(ctx, email); lookupErr == nil {
			return newUserError(ErrConflict, "email_exists", "Пользователь с таким email уже существует")
		} else if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return fmt.Errorf("check existing email: %w", lookupErr)
		}

		var createErr error
		created, createErr = tx.CreateUser(ctx, sqlc.CreateUserParams{
			OrganizationID:     p.OrganizationID,
			Email:              email,
			PasswordHash:       string(pwHash),
			FullName:           fullName,
			Role:               string(role),
			IsActive:           true,
			MustChangePassword: true,
		})
		if createErr != nil {
			if isUniqueViolation(createErr) {
				return newUserError(ErrConflict, "email_exists", "Пользователь с таким email уже существует")
			}
			return fmt.Errorf("create staff user: %w", createErr)
		}

		if mode == ProvisionModeInviteLink {
			if _, tokErr := tx.CreateUserActionToken(ctx, sqlc.CreateUserActionTokenParams{
				OrganizationID: p.OrganizationID,
				UserID:         created.ID,
				Purpose:        ActionTokenPurposeInvite,
				TokenHash:      tokenHash,
				ExpiresAt:      pgtype.Timestamptz{Time: tokenExpires, Valid: true},
				CreatedBy:      p.UserID,
			}); tokErr != nil {
				return fmt.Errorf("create invite token: %w", tokErr)
			}
		}

		if _, auditErr := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionUserCreate,
			EntityType:     "user",
			EntityID:       FormatUUID(created.ID),
		}); auditErr != nil {
			return fmt.Errorf("create audit log: %w", auditErr)
		}
		return nil
	})
	if err != nil {
		return CreateStaffResult{}, err
	}

	s.logger.Info("staff user created",
		"organization_id", p.OrganizationID,
		"actor_user_id", FormatUUID(p.UserID),
		"target_user_id", FormatUUID(created.ID),
		"role", created.Role,
		"mode", mode,
	)

	res := CreateStaffResult{
		User: toStaffUserDTO(created),
		Mode: mode,
	}
	if mode == ProvisionModeTemporaryPassword {
		res.TemporaryPassword = tempPassword
	} else {
		res.ActionLinkPath = buildSetPasswordPath(rawToken)
		exp := tokenExpires
		res.ActionTokenExpiresAt = &exp
	}
	return res, nil
}

// UpdateStaff updates full_name, role, or is_active for a staff member strictly within the caller's organization.
func (s *UserService) UpdateStaff(ctx context.Context, p Principal, targetID pgtype.UUID, in UpdateStaffInput) (StaffUserDTO, error) {
	if s.store == nil || s.txRunner == nil {
		return StaffUserDTO{}, ErrUnauthorized
	}
	if p.Role != RoleClinicAdmin {
		return StaffUserDTO{}, ErrForbidden
	}
	if in.FullName == nil && in.Role == nil && in.IsActive == nil {
		return StaffUserDTO{}, newUserError(ErrBadRequest, "empty_update", "Укажите хотя бы одно поле для обновления")
	}

	var updated sqlc.User
	var auditAction string

	err := s.txRunner.RunInTx(ctx, func(tx UserStore) error {
		existing, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
			ID:             targetID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lookup target staff user: %w", err)
		}

		nextFullName := existing.FullName
		if in.FullName != nil {
			validated, vErr := validateFullName(*in.FullName)
			if vErr != nil {
				return vErr
			}
			nextFullName = validated
		}

		nextRole := Role(existing.Role)
		if in.Role != nil {
			validated, vErr := validateClinicStaffRole(*in.Role)
			if vErr != nil {
				return vErr
			}
			nextRole = validated
		}

		nextActive := existing.IsActive
		if in.IsActive != nil {
			nextActive = *in.IsActive
		}

		isSelf := FormatUUID(existing.ID) == FormatUUID(p.UserID)
		if isSelf && !nextActive {
			return newUserError(ErrBadRequest, "cannot_deactivate_self", "Нельзя отключить собственную учётную запись")
		}
		if isSelf && nextRole != RoleClinicAdmin {
			return newUserError(ErrBadRequest, "cannot_demote_self", "Нельзя снять с себя роль администратора")
		}

		wasActiveAdmin := existing.IsActive && Role(existing.Role) == RoleClinicAdmin
		willBeActiveAdmin := nextActive && nextRole == RoleClinicAdmin
		if wasActiveAdmin && !willBeActiveAdmin {
			adminCount, countErr := tx.CountActiveAdminsByOrg(ctx, p.OrganizationID)
			if countErr != nil {
				return fmt.Errorf("count active clinic admins: %w", countErr)
			}
			if adminCount <= 1 {
				return newUserError(ErrBadRequest, "last_active_admin", "В клинике должен оставаться хотя бы один активный администратор")
			}
		}

		updated, err = tx.UpdateUserByAdmin(ctx, sqlc.UpdateUserByAdminParams{
			ID:             existing.ID,
			OrganizationID: p.OrganizationID,
			FullName:       nextFullName,
			Role:           string(nextRole),
			IsActive:       nextActive,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("update staff user: %w", err)
		}

		if existing.IsActive && !nextActive {
			if invErr := tx.InvalidateUserActionTokens(ctx, sqlc.InvalidateUserActionTokensParams{
				UserID:         existing.ID,
				OrganizationID: p.OrganizationID,
			}); invErr != nil {
				return fmt.Errorf("invalidate user action tokens: %w", invErr)
			}
		}

		switch {
		case existing.IsActive && !nextActive:
			auditAction = ActionUserDeactivate
		case !existing.IsActive && nextActive:
			auditAction = ActionUserActivate
		case existing.Role != string(nextRole):
			auditAction = ActionUserChangeRole
		default:
			auditAction = ActionUserUpdate
		}

		if _, auditErr := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         auditAction,
			EntityType:     "user",
			EntityID:       FormatUUID(updated.ID),
		}); auditErr != nil {
			return fmt.Errorf("create audit log: %w", auditErr)
		}

		return nil
	})
	if err != nil {
		return StaffUserDTO{}, err
	}

	s.logger.Info("staff user updated",
		"organization_id", p.OrganizationID,
		"actor_user_id", FormatUUID(p.UserID),
		"target_user_id", FormatUUID(updated.ID),
		"action", auditAction,
		"is_active", updated.IsActive,
		"role", updated.Role,
	)

	return toStaffUserDTO(updated), nil
}

// ResetStaffPassword resets a clinic staff member's password via temporary password (Variant A)
// or single-use reset link (Variant B), immediately invalidating all active sessions.
func (s *UserService) ResetStaffPassword(ctx context.Context, p Principal, targetID pgtype.UUID, in ResetStaffPasswordInput) (ResetStaffPasswordResult, error) {
	if s.store == nil || s.txRunner == nil {
		return ResetStaffPasswordResult{}, ErrUnauthorized
	}
	if p.Role != RoleClinicAdmin {
		return ResetStaffPasswordResult{}, ErrForbidden
	}

	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = ProvisionModeTemporaryPassword
	}
	if mode != ProvisionModeTemporaryPassword && mode != ProvisionModeResetLink {
		return ResetStaffPasswordResult{}, newUserError(ErrBadRequest, "invalid_mode", "Неверный способ сброса пароля")
	}

	var (
		tempPassword  string
		rawToken      string
		tokenHash     string
		tokenExpires  time.Time
		passwordToSet string
		err           error
	)

	if mode == ProvisionModeTemporaryPassword {
		if in.Password != "" {
			if err := validatePassword(in.Password); err != nil {
				return ResetStaffPasswordResult{}, err
			}
			tempPassword = in.Password
		} else {
			tempPassword, err = generateTemporaryPassword(12)
			if err != nil {
				return ResetStaffPasswordResult{}, fmt.Errorf("generate temporary password: %w", err)
			}
		}
		passwordToSet = tempPassword
	} else {
		placeholder, genErr := generateRandomSecret(32)
		if genErr != nil {
			return ResetStaffPasswordResult{}, fmt.Errorf("generate placeholder password: %w", genErr)
		}
		passwordToSet = placeholder

		rawToken, tokenHash, genErr = generateActionToken()
		if genErr != nil {
			return ResetStaffPasswordResult{}, fmt.Errorf("generate reset token: %w", genErr)
		}
		tokenExpires = s.now().Add(s.tokenTTL)
	}

	pwHash, err := bcrypt.GenerateFromPassword([]byte(passwordToSet), s.bcryptCost)
	if err != nil {
		return ResetStaffPasswordResult{}, fmt.Errorf("hash reset password: %w", err)
	}

	var updated sqlc.User
	err = s.txRunner.RunInTx(ctx, func(tx UserStore) error {
		existing, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
			ID:             targetID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("lookup target staff user: %w", err)
		}

		if !existing.IsActive {
			return newUserError(ErrConflict, "user_inactive", "Сначала включите сотрудника, прежде чем сбрасывать пароль")
		}

		if invErr := tx.InvalidateUserActionTokens(ctx, sqlc.InvalidateUserActionTokensParams{
			UserID:         existing.ID,
			OrganizationID: p.OrganizationID,
		}); invErr != nil {
			return fmt.Errorf("invalidate old action tokens: %w", invErr)
		}

		updated, err = tx.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{
			ID:                 existing.ID,
			OrganizationID:     p.OrganizationID,
			PasswordHash:       string(pwHash),
			MustChangePassword: true,
		})
		if err != nil {
			return fmt.Errorf("update staff password: %w", err)
		}

		if mode == ProvisionModeResetLink {
			if _, tokErr := tx.CreateUserActionToken(ctx, sqlc.CreateUserActionTokenParams{
				OrganizationID: p.OrganizationID,
				UserID:         existing.ID,
				Purpose:        ActionTokenPurposeResetPassword,
				TokenHash:      tokenHash,
				ExpiresAt:      pgtype.Timestamptz{Time: tokenExpires, Valid: true},
				CreatedBy:      p.UserID,
			}); tokErr != nil {
				return fmt.Errorf("create reset token: %w", tokErr)
			}
		}

		if _, auditErr := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         p.UserID,
			Action:         ActionUserResetPassword,
			EntityType:     "user",
			EntityID:       FormatUUID(updated.ID),
		}); auditErr != nil {
			return fmt.Errorf("create audit log: %w", auditErr)
		}
		return nil
	})
	if err != nil {
		return ResetStaffPasswordResult{}, err
	}

	s.logger.Info("staff password reset",
		"organization_id", p.OrganizationID,
		"actor_user_id", FormatUUID(p.UserID),
		"target_user_id", FormatUUID(updated.ID),
		"mode", mode,
	)

	res := ResetStaffPasswordResult{
		User: toStaffUserDTO(updated),
		Mode: mode,
	}
	if mode == ProvisionModeTemporaryPassword {
		res.TemporaryPassword = tempPassword
	} else {
		res.ActionLinkPath = buildSetPasswordPath(rawToken)
		exp := tokenExpires
		res.ActionTokenExpiresAt = &exp
	}
	return res, nil
}

// ChangeOwnPassword verifies the caller's current password, updates the password hash,
// increments token_version (revoking all other sessions), and returns a fresh LoginResult.
func (s *UserService) ChangeOwnPassword(ctx context.Context, p Principal, in ChangeOwnPasswordInput) (LoginResult, error) {
	if s.store == nil || s.txRunner == nil || s.auth == nil {
		return LoginResult{}, ErrUnauthorized
	}

	if in.CurrentPassword == "" {
		return LoginResult{}, newUserError(ErrBadRequest, "current_password_required", "Введите текущий пароль")
	}
	if err := validatePassword(in.NewPassword); err != nil {
		return LoginResult{}, err
	}
	if in.NewPassword == in.CurrentPassword {
		return LoginResult{}, newUserError(ErrBadRequest, "password_unchanged", "Новый пароль должен отличаться от текущего")
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(in.NewPassword), s.bcryptCost)
	if err != nil {
		return LoginResult{}, fmt.Errorf("hash new password: %w", err)
	}

	var updated sqlc.User
	err = s.txRunner.RunInTx(ctx, func(tx UserStore) error {
		user, err := tx.GetUserByID(ctx, sqlc.GetUserByIDParams{
			ID:             p.UserID,
			OrganizationID: p.OrganizationID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrUnauthorized
			}
			return fmt.Errorf("lookup current user: %w", err)
		}
		if !user.IsActive {
			return ErrUnauthorized
		}

		if cmpErr := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.CurrentPassword)); cmpErr != nil {
			return newUserError(ErrBadRequest, "invalid_current_password", "Неверный текущий пароль")
		}

		if invErr := tx.InvalidateUserActionTokens(ctx, sqlc.InvalidateUserActionTokensParams{
			UserID:         user.ID,
			OrganizationID: p.OrganizationID,
		}); invErr != nil {
			return fmt.Errorf("invalidate user action tokens: %w", invErr)
		}

		updated, err = tx.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{
			ID:                 user.ID,
			OrganizationID:     p.OrganizationID,
			PasswordHash:       string(newHash),
			MustChangePassword: false,
		})
		if err != nil {
			return fmt.Errorf("update own password: %w", err)
		}

		if _, auditErr := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: p.OrganizationID,
			UserID:         user.ID,
			Action:         ActionAuthChangePassword,
			EntityType:     "user",
			EntityID:       FormatUUID(user.ID),
		}); auditErr != nil {
			return fmt.Errorf("create audit log: %w", auditErr)
		}
		return nil
	})
	if err != nil {
		return LoginResult{}, err
	}

	s.logger.Info("user changed own password",
		"organization_id", p.OrganizationID,
		"user_id", FormatUUID(updated.ID),
	)

	return s.auth.IssueSessionForUser(ctx, updated)
}

// InspectActionToken validates a one-time invite/reset token without consuming it.
func (s *UserService) InspectActionToken(ctx context.Context, rawToken string) (ActionTokenInfo, error) {
	if s.store == nil {
		return ActionTokenInfo{}, ErrTokenInvalid
	}
	trimmed := strings.TrimSpace(rawToken)
	if len(trimmed) < 16 {
		return ActionTokenInfo{}, newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или устарела")
	}

	row, err := s.store.GetUserActionTokenByHash(ctx, HashActionToken(trimmed))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ActionTokenInfo{}, newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или устарела")
		}
		return ActionTokenInfo{}, fmt.Errorf("lookup action token: %w", err)
	}

	if row.UsedAt.Valid || !row.ExpiresAt.Valid || !row.ExpiresAt.Time.After(s.now()) || !row.UserIsActive {
		return ActionTokenInfo{}, newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или уже использована")
	}

	return ActionTokenInfo{
		Purpose:          row.Purpose,
		Email:            row.UserEmail,
		FullName:         row.UserFullName,
		OrganizationName: row.OrganizationName,
		ExpiresAt:        row.ExpiresAt.Time.UTC(),
	}, nil
}

// SetupPasswordWithToken consumes a one-time invite/reset link, sets the user's new password,
// revokes previous sessions, and returns a fresh LoginResult.
func (s *UserService) SetupPasswordWithToken(ctx context.Context, rawToken, newPassword string) (LoginResult, error) {
	if s.store == nil || s.txRunner == nil || s.auth == nil {
		return LoginResult{}, ErrTokenInvalid
	}
	trimmed := strings.TrimSpace(rawToken)
	if len(trimmed) < 16 {
		return LoginResult{}, newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или устарела")
	}
	if err := validatePassword(newPassword); err != nil {
		return LoginResult{}, err
	}

	pwHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), s.bcryptCost)
	if err != nil {
		return LoginResult{}, fmt.Errorf("hash setup password: %w", err)
	}

	tokenHash := HashActionToken(trimmed)
	var updated sqlc.User

	err = s.txRunner.RunInTx(ctx, func(tx UserStore) error {
		row, err := tx.GetUserActionTokenByHash(ctx, tokenHash)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или устарела")
			}
			return fmt.Errorf("lookup action token: %w", err)
		}

		if row.UsedAt.Valid || !row.ExpiresAt.Valid || !row.ExpiresAt.Time.After(s.now()) || !row.UserIsActive {
			return newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или уже использована")
		}

		if _, consumeErr := tx.ConsumeUserActionToken(ctx, sqlc.ConsumeUserActionTokenParams{
			ID:             row.ID,
			OrganizationID: row.OrganizationID,
		}); consumeErr != nil {
			if errors.Is(consumeErr, pgx.ErrNoRows) {
				return newUserError(ErrTokenInvalid, "token_invalid_or_expired", "Ссылка недействительна или уже использована")
			}
			return fmt.Errorf("consume action token: %w", consumeErr)
		}

		if invErr := tx.InvalidateUserActionTokens(ctx, sqlc.InvalidateUserActionTokensParams{
			UserID:         row.UserID,
			OrganizationID: row.OrganizationID,
		}); invErr != nil {
			return fmt.Errorf("invalidate sibling action tokens: %w", invErr)
		}

		updated, err = tx.UpdateUserPassword(ctx, sqlc.UpdateUserPasswordParams{
			ID:                 row.UserID,
			OrganizationID:     row.OrganizationID,
			PasswordHash:       string(pwHash),
			MustChangePassword: false,
		})
		if err != nil {
			return fmt.Errorf("set user password from token: %w", err)
		}

		action := ActionAuthCompleteResetPassword
		if row.Purpose == ActionTokenPurposeInvite {
			action = ActionAuthAcceptInvite
		}
		if _, auditErr := tx.CreateAuditLog(ctx, sqlc.CreateAuditLogParams{
			OrganizationID: row.OrganizationID,
			UserID:         updated.ID,
			Action:         action,
			EntityType:     "user",
			EntityID:       FormatUUID(updated.ID),
		}); auditErr != nil {
			return fmt.Errorf("create audit log: %w", auditErr)
		}

		return nil
	})
	if err != nil {
		return LoginResult{}, err
	}

	s.logger.Info("password configured via action token",
		"organization_id", updated.OrganizationID,
		"user_id", FormatUUID(updated.ID),
	)

	return s.auth.IssueSessionForUser(ctx, updated)
}

func toStaffUserDTO(u sqlc.User) StaffUserDTO {
	dto := StaffUserDTO{
		ID:                 FormatUUID(u.ID),
		OrganizationID:     u.OrganizationID,
		Email:              u.Email,
		FullName:           u.FullName,
		Role:               Role(u.Role),
		IsActive:           u.IsActive,
		MustChangePassword: u.MustChangePassword,
	}
	if u.PasswordUpdatedAt.Valid {
		t := u.PasswordUpdatedAt.Time.UTC()
		dto.PasswordUpdatedAt = &t
	}
	if u.CreatedAt.Valid {
		dto.CreatedAt = u.CreatedAt.Time.UTC()
	}
	return dto
}

func validateFullName(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", newUserError(ErrBadRequest, "full_name_required", "Укажите имя и фамилию сотрудника")
	}
	if utf8.RuneCountInString(trimmed) > maxFullNameRunes {
		return "", newUserError(ErrBadRequest, "full_name_too_long", "Имя сотрудника слишком длинное (максимум 120 символов)")
	}
	return trimmed, nil
}

func normalizeAndValidateEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" || len(email) > maxEmailLen || strings.ContainsAny(email, " \t\r\n") {
		return "", newUserError(ErrBadRequest, "invalid_email", "Укажите корректный email")
	}
	at := strings.IndexByte(email, '@')
	if at <= 0 || at != strings.LastIndexByte(email, '@') || at >= len(email)-1 {
		return "", newUserError(ErrBadRequest, "invalid_email", "Укажите корректный email")
	}
	domain := email[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", newUserError(ErrBadRequest, "invalid_email", "Укажите корректный email")
	}
	return email, nil
}

func validateClinicStaffRole(raw string) (Role, error) {
	role := Role(strings.TrimSpace(raw))
	if role != RoleClinicOperator && role != RoleClinicAdmin {
		return "", newUserError(ErrBadRequest, "invalid_role", "Доступны только роли оператора или администратора клиники")
	}
	return role, nil
}

func validatePassword(raw string) error {
	if utf8.RuneCountInString(raw) < minPasswordRunes {
		return newUserError(ErrBadRequest, "password_too_short", "Пароль должен содержать минимум 8 символов")
	}
	if len([]byte(raw)) > maxPasswordBytes {
		return newUserError(ErrBadRequest, "password_too_long", "Пароль слишком длинный (максимум 72 байта)")
	}
	if strings.TrimSpace(raw) == "" {
		return newUserError(ErrBadRequest, "password_blank", "Пароль не может состоять только из пробелов")
	}
	return nil
}

// HashActionToken returns the lowercase SHA-256 hex digest of a raw one-time action token.
func HashActionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func generateActionToken() (raw string, hash string, err error) {
	raw, err = generateRandomSecret(32)
	if err != nil {
		return "", "", err
	}
	return raw, HashActionToken(raw), nil
}

func generateRandomSecret(byteLen int) (string, error) {
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

const tempPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%"

func generateTemporaryPassword(length int) (string, error) {
	if length < minPasswordRunes {
		length = minPasswordRunes
	}
	maxIdx := big.NewInt(int64(len(tempPasswordAlphabet)))
	out := make([]byte, length)
	for i := 0; i < length; i++ {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		out[i] = tempPasswordAlphabet[n.Int64()]
	}
	return string(out), nil
}

func buildSetPasswordPath(rawToken string) string {
	return "/set-password?token=" + rawToken
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
