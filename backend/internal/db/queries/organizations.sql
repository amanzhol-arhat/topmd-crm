-- name: GetOrganizationByID :one
SELECT id, name, settings, created_at
FROM organizations
WHERE id = $1;

-- name: ListOrganizations :many
SELECT id, name, settings, created_at
FROM organizations
ORDER BY created_at ASC, id ASC;

-- name: UpsertOrganization :one
INSERT INTO organizations (id, name, settings)
VALUES ($1, $2, $3)
ON CONFLICT (id) DO UPDATE
SET name = EXCLUDED.name,
    settings = EXCLUDED.settings
RETURNING id, name, settings, created_at;
