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

-- name: ListTasksWithRefsByOrgAndScopes :many
SELECT t.id, t.organization_id, t.project_id, t.lead_id, t.scope, t.title, t.assignee_id, t.assignee_label, t.due_at, t.is_done, t.created_at,
       COALESCE(p.name, '')::text AS project_name,
       COALESCE(l.code, '')::text AS lead_code
FROM tasks t
LEFT JOIN projects p ON p.id = t.project_id AND p.organization_id = t.organization_id
LEFT JOIN leads l ON l.id = t.lead_id AND l.organization_id = t.organization_id
WHERE t.organization_id = sqlc.arg(organization_id) AND t.scope = ANY(sqlc.arg(scopes)::text[])
ORDER BY t.is_done ASC, t.due_at ASC NULLS LAST, t.created_at DESC;

-- name: GetTaskWithRefsByIDAndScopes :one
SELECT t.id, t.organization_id, t.project_id, t.lead_id, t.scope, t.title, t.assignee_id, t.assignee_label, t.due_at, t.is_done, t.created_at,
       COALESCE(p.name, '')::text AS project_name,
       COALESCE(l.code, '')::text AS lead_code
FROM tasks t
LEFT JOIN projects p ON p.id = t.project_id AND p.organization_id = t.organization_id
LEFT JOIN leads l ON l.id = t.lead_id AND l.organization_id = t.organization_id
WHERE t.id = sqlc.arg(id) AND t.organization_id = sqlc.arg(organization_id) AND t.scope = ANY(sqlc.arg(scopes)::text[]);

-- name: UpdateTaskInScopes :one
UPDATE tasks
SET title = sqlc.arg(title),
    project_id = sqlc.narg(project_id),
    assignee_id = sqlc.narg(assignee_id),
    assignee_label = sqlc.arg(assignee_label),
    due_at = sqlc.narg(due_at),
    is_done = sqlc.arg(is_done)
WHERE id = sqlc.arg(id) AND organization_id = sqlc.arg(organization_id) AND scope = ANY(sqlc.arg(scopes)::text[])
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: ToggleTaskDoneInScopes :one
UPDATE tasks
SET is_done = NOT is_done
WHERE id = sqlc.arg(id) AND organization_id = sqlc.arg(organization_id) AND scope = ANY(sqlc.arg(scopes)::text[])
RETURNING id, organization_id, project_id, lead_id, scope, title, assignee_id, assignee_label, due_at, is_done, created_at;

-- name: DeleteTaskInScopes :execrows
DELETE FROM tasks
WHERE id = sqlc.arg(id) AND organization_id = sqlc.arg(organization_id) AND scope = ANY(sqlc.arg(scopes)::text[]);

-- name: RescheduleOpenLeadTask :execrows
-- CRM-19: перенос открытой авто-задачи «Перезвонить» вместо создания дубля.
UPDATE tasks
SET due_at = sqlc.arg(due_at),
    assignee_id = sqlc.arg(assignee_id),
    assignee_label = sqlc.arg(assignee_label)
WHERE organization_id = sqlc.arg(organization_id)
  AND lead_id = sqlc.arg(lead_id)
  AND title = sqlc.arg(title)
  AND is_done = false;
