-- name: ListKBItemsByOrg :many
SELECT id, organization_id, category, title, content, updated_at
FROM kb_items
WHERE organization_id = $1
ORDER BY category ASC, title ASC;

-- name: CreateKBItem :one
INSERT INTO kb_items (organization_id, category, title, content)
VALUES ($1, $2, $3, $4)
RETURNING id, organization_id, category, title, content, updated_at;

-- name: DeleteKBItem :exec
DELETE FROM kb_items
WHERE id = $1 AND organization_id = $2;

-- name: ListDocumentsByOrg :many
SELECT id, organization_id, project_id, title, storage_url, allowed_roles, created_at
FROM documents
WHERE organization_id = $1
ORDER BY created_at DESC;

-- name: CreateDocument :one
INSERT INTO documents (organization_id, project_id, title, storage_url, allowed_roles)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, organization_id, project_id, title, storage_url, allowed_roles, created_at;

-- name: DeleteDocument :exec
DELETE FROM documents
WHERE id = $1 AND organization_id = $2;

-- name: ListAutomationRulesByOrg :many
SELECT id, organization_id, name, trigger_type, config, is_active, created_at
FROM automation_rules
WHERE organization_id = $1
ORDER BY created_at DESC;

-- name: CreateAutomationRule :one
INSERT INTO automation_rules (organization_id, name, trigger_type, config, is_active)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, organization_id, name, trigger_type, config, is_active, created_at;

-- name: DeleteAutomationRule :exec
DELETE FROM automation_rules
WHERE id = $1 AND organization_id = $2;
