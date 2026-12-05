-- name: CreateAuditLog :one
INSERT INTO audit_logs (organization_id, user_id, action, entity_type, entity_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, organization_id, user_id, action, entity_type, entity_id, created_at;

-- name: ListAuditLogsByOrg :many
SELECT id, organization_id, user_id, action, entity_type, entity_id, created_at
FROM audit_logs
WHERE organization_id = $1
ORDER BY created_at DESC
LIMIT $2;
