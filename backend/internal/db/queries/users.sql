-- name: GetUserByEmail :one
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at
FROM users
WHERE id = $1 AND organization_id = $2;

-- name: ListUsersByOrg :many
SELECT id, organization_id, email, password_hash, full_name, role, is_active, created_at
FROM users
WHERE organization_id = $1
ORDER BY created_at ASC, email ASC;

-- name: CreateUser :one
INSERT INTO users (organization_id, email, password_hash, full_name, role, is_active)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at;

-- name: UpsertUserByEmail :one
INSERT INTO users (id, organization_id, email, password_hash, full_name, role, is_active)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (email) DO UPDATE
SET organization_id = EXCLUDED.organization_id,
    password_hash = EXCLUDED.password_hash,
    full_name = EXCLUDED.full_name,
    role = EXCLUDED.role,
    is_active = EXCLUDED.is_active
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at;

-- name: UpdateUserActive :one
UPDATE users
SET is_active = $3
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, email, password_hash, full_name, role, is_active, created_at;
