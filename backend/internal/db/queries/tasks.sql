-- name: GetTaskByID :one
SELECT id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at
FROM tasks
WHERE id = $1 AND organization_id = $2;

-- name: GetTaskByIDAndScope :one
SELECT id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at
FROM tasks
WHERE id = $1 AND organization_id = $2 AND scope = $3;

-- name: ListTasksByOrg :many
SELECT id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at
FROM tasks
WHERE organization_id = $1
ORDER BY is_done ASC, due_at ASC NULLS LAST, created_at DESC;

-- name: ListTasksByOrgAndScope :many
SELECT id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at
FROM tasks
WHERE organization_id = $1 AND scope = $2
ORDER BY is_done ASC, due_at ASC NULLS LAST, created_at DESC;

-- name: ListTasksByLead :many
SELECT id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at
FROM tasks
WHERE organization_id = $1 AND lead_id = $2
ORDER BY created_at DESC;

-- name: CreateTask :one
INSERT INTO tasks (organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: UpsertTask :one
INSERT INTO tasks (id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
ON CONFLICT (id) DO UPDATE
SET project_id = EXCLUDED.project_id,
    lead_id = EXCLUDED.lead_id,
    scope = EXCLUDED.scope,
    title = EXCLUDED.title,
    assignee_id = EXCLUDED.assignee_id,
    assignee_label = EXCLUDED.assignee_label,
    due_at = EXCLUDED.due_at,
    is_done = EXCLUDED.is_done
WHERE tasks.organization_id = EXCLUDED.organization_id
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: UpdateTask :one
UPDATE tasks
SET title = $3,
    assignee_id = $4,
    assignee_label = $5,
    due_at = $6,
    is_done = $7
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: ToggleTaskDone :one
UPDATE tasks
SET is_done = NOT is_done
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: DeleteTask :exec
DELETE FROM tasks
WHERE id = $1 AND organization_id = $2;
