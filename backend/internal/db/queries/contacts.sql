-- name: GetContactByID :one
SELECT id, organization_id, display_name, phone, ig_username, language, last_filial, created_at
FROM contacts
WHERE id = $1 AND organization_id = $2;

-- name: GetContactByPhone :one
SELECT id, organization_id, display_name, phone, ig_username, language, last_filial, created_at
FROM contacts
WHERE organization_id = $1 AND phone = $2;

-- name: GetContactByIGUsername :one
SELECT id, organization_id, display_name, phone, ig_username, language, last_filial, created_at
FROM contacts
WHERE organization_id = $1 AND ig_username = $2;

-- name: ListContactsByOrg :many
SELECT id, organization_id, display_name, phone, ig_username, language, last_filial, created_at
FROM contacts
WHERE organization_id = $1
ORDER BY created_at DESC;

-- name: CreateContact :one
INSERT INTO contacts (organization_id, display_name, phone, ig_username, language, last_filial)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, organization_id, display_name, phone, ig_username, language, last_filial, created_at;

-- name: UpsertContactByID :one
INSERT INTO contacts (id, organization_id, display_name, phone, ig_username, language, last_filial)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (id) DO UPDATE
SET display_name = EXCLUDED.display_name,
    phone = EXCLUDED.phone,
    ig_username = EXCLUDED.ig_username,
    language = EXCLUDED.language,
    last_filial = EXCLUDED.last_filial
WHERE contacts.organization_id = EXCLUDED.organization_id
RETURNING id, organization_id, display_name, phone, ig_username, language, last_filial, created_at;

-- name: UpsertContactByPhone :one
INSERT INTO contacts (organization_id, display_name, phone, ig_username, language, last_filial)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (organization_id, phone) DO UPDATE
SET display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE contacts.display_name END,
    ig_username = COALESCE(EXCLUDED.ig_username, contacts.ig_username),
    language = CASE WHEN EXCLUDED.language <> '' THEN EXCLUDED.language ELSE contacts.language END,
    last_filial = COALESCE(EXCLUDED.last_filial, contacts.last_filial)
RETURNING id, organization_id, display_name, phone, ig_username, language, last_filial, created_at;

-- name: UpsertContactByIGUsername :one
INSERT INTO contacts (organization_id, display_name, phone, ig_username, language, last_filial)
VALUES ($1, $2, $3, $4, $5, $6)
ON CONFLICT (organization_id, ig_username) DO UPDATE
SET display_name = CASE WHEN EXCLUDED.display_name <> '' THEN EXCLUDED.display_name ELSE contacts.display_name END,
    phone = COALESCE(EXCLUDED.phone, contacts.phone),
    language = CASE WHEN EXCLUDED.language <> '' THEN EXCLUDED.language ELSE contacts.language END,
    last_filial = COALESCE(EXCLUDED.last_filial, contacts.last_filial)
RETURNING id, organization_id, display_name, phone, ig_username, language, last_filial, created_at;

-- name: UpdateContact :one
UPDATE contacts
SET display_name = $3,
    phone = $4,
    ig_username = $5,
    language = $6,
    last_filial = $7
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, display_name, phone, ig_username, language, last_filial, created_at;

-- name: DeleteContact :exec
DELETE FROM contacts
WHERE id = $1 AND organization_id = $2;
