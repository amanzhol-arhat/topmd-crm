-- name: GetUserByEmail :one
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at
FROM users
WHERE id = $1 AND organization_id = $2;

-- name: ListUsersByOrg :many
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at
FROM users
WHERE organization_id = $1
ORDER BY is_active DESC, created_at ASC, email ASC;

-- name: ListActiveUsersByOrg :many
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at
FROM users
WHERE organization_id = $1 AND is_active = true
ORDER BY full_name ASC, email ASC;

-- name: CountActiveAdminsByOrg :one
SELECT COUNT(*)::bigint AS count
FROM users
WHERE organization_id = $1 AND role = 'clinic_admin' AND is_active = true;

-- name: CreateUser :one
INSERT INTO users (organization_id, email, password_hash, full_name, role, is_active, must_change_password)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at;

-- name: UpsertUserByEmail :one
INSERT INTO users (id, organization_id, email, password_hash, full_name, role, is_active)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (email) DO UPDATE
SET organization_id = EXCLUDED.organization_id,
    password_hash = EXCLUDED.password_hash,
    full_name = EXCLUDED.full_name,
    role = EXCLUDED.role,
    is_active = EXCLUDED.is_active
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at;

-- name: UpdateUserActive :one
UPDATE users
SET is_active = $3,
    token_version = CASE WHEN is_active <> $3 THEN token_version + 1 ELSE token_version END
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at;

-- name: UpdateUserByAdmin :one
UPDATE users
SET full_name = $3,
    role = $4,
    is_active = $5,
    token_version = CASE WHEN role <> $4 OR is_active <> $5 THEN token_version + 1 ELSE token_version END
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at;

-- name: UpdateUserPassword :one
UPDATE users
SET password_hash = $3,
    must_change_password = $4,
    password_updated_at = now(),
    token_version = token_version + 1
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at, token_version, must_change_password, password_updated_at;

-- name: CreateUserActionToken :one
INSERT INTO user_action_tokens (organization_id, user_id, purpose, token_hash, expires_at, created_by)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, user_id, purpose, token_hash, expires_at, used_at, created_by, created_at;

-- name: InvalidateUserActionTokens :exec
UPDATE user_action_tokens
SET used_at = now()
WHERE user_id = $1 AND organization_id = $2 AND used_at IS NULL;

-- name: GetUserActionTokenByHash :one
-- tenancy:global (public one-time invite/reset token lookup by cryptographic SHA-256 hash)
SELECT
    t.id,
    t.organization_id,
    t.user_id,
    t.purpose,
    t.token_hash,
    t.expires_at,
    t.used_at,
    t.created_by,
    t.created_at,
    u.email AS user_email,
    u.full_name AS user_full_name,
    u.role AS user_role,
    u.is_active AS user_is_active,
    u.token_version AS user_token_version,
    o.name AS organization_name
FROM user_action_tokens t
JOIN users u ON u.id = t.user_id AND u.organization_id = t.organization_id
JOIN organizations o ON o.id = t.organization_id
WHERE t.token_hash = $1;

-- name: ConsumeUserActionToken :one
UPDATE user_action_tokens
SET used_at = now()
WHERE id = $1 AND organization_id = $2 AND used_at IS NULL AND expires_at > now()
RETURNING id, organization_id, user_id, purpose, token_hash, expires_at, used_at, created_by, created_at;

-- name: ListUserNamesByOrg :many
-- CRM-19: имена авторов событий таймлайна и сообщений (включая отключённых сотрудников).
SELECT id, full_name
FROM users
WHERE organization_id = $1;
