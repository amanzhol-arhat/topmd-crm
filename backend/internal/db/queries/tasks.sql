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
ORDER BY t.is_done ASC, t.due_at ASC NULLS LAST, t.created_at DESC, t.id DESC;

-- name: ListTasksWithRefsFiltered :many
-- CRM-23: серверная фильтрация и пагинация списка задач.
SELECT t.id, t.organization_id, t.project_id, t.lead_id, t.scope, t.title, t.assignee_id, t.assignee_label, t.due_at, t.is_done, t.created_at,
       COALESCE(p.name, '')::text AS project_name,
       COALESCE(l.code, '')::text AS lead_code
FROM tasks t
LEFT JOIN projects p ON p.id = t.project_id AND p.organization_id = t.organization_id
LEFT JOIN leads l ON l.id = t.lead_id AND l.organization_id = t.organization_id
WHERE t.organization_id = sqlc.arg(organization_id)
  AND t.scope = ANY(sqlc.arg(scopes)::text[])
  AND (
      sqlc.arg(status_filter)::text = ''
      OR (sqlc.arg(status_filter)::text = 'open' AND t.is_done = false)
      OR (sqlc.arg(status_filter)::text = 'done' AND t.is_done = true)
  )
  AND (
      sqlc.arg(assignee_filter)::text = ''
      OR (sqlc.arg(assignee_filter)::text = 'none' AND t.assignee_id IS NULL)
      OR t.assignee_id::text = sqlc.arg(assignee_filter)::text
      OR (
          sqlc.arg(assignee_label_fallback)::text <> ''
          AND t.assignee_id IS NULL
          AND BTRIM(t.assignee_label) = BTRIM(sqlc.arg(assignee_label_fallback)::text)
      )
  )
  AND (
      sqlc.arg(query)::text = ''
      OR t.title ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(p.name, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(l.code, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR t.assignee_label ILIKE '%' || sqlc.arg(query)::text || '%'
  )
ORDER BY t.is_done ASC, t.due_at ASC NULLS LAST, t.created_at DESC, t.id DESC
LIMIT sqlc.arg(row_limit)::integer OFFSET sqlc.arg(row_offset)::integer;

-- name: CountTasksFiltered :one
-- CRM-23: общее число задач по текущим фильтрам (без пагинации).
SELECT COUNT(*)::bigint AS total_count
FROM tasks t
LEFT JOIN projects p ON p.id = t.project_id AND p.organization_id = t.organization_id
LEFT JOIN leads l ON l.id = t.lead_id AND l.organization_id = t.organization_id
WHERE t.organization_id = sqlc.arg(organization_id)
  AND t.scope = ANY(sqlc.arg(scopes)::text[])
  AND (
      sqlc.arg(status_filter)::text = ''
      OR (sqlc.arg(status_filter)::text = 'open' AND t.is_done = false)
      OR (sqlc.arg(status_filter)::text = 'done' AND t.is_done = true)
  )
  AND (
      sqlc.arg(assignee_filter)::text = ''
      OR (sqlc.arg(assignee_filter)::text = 'none' AND t.assignee_id IS NULL)
      OR t.assignee_id::text = sqlc.arg(assignee_filter)::text
      OR (
          sqlc.arg(assignee_label_fallback)::text <> ''
          AND t.assignee_id IS NULL
          AND BTRIM(t.assignee_label) = BTRIM(sqlc.arg(assignee_label_fallback)::text)
      )
  )
  AND (
      sqlc.arg(query)::text = ''
      OR t.title ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(p.name, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(l.code, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR t.assignee_label ILIKE '%' || sqlc.arg(query)::text || '%'
  );

-- name: SummarizeTasksByOrgAndScopes :one
-- CRM-23: сводные счётчики задач (всего, открытые, выполненные, мои открытые, просроченные) без пагинации.
SELECT COUNT(*)::bigint AS total_count,
       COUNT(*) FILTER (WHERE NOT t.is_done)::bigint AS open_count,
       COUNT(*) FILTER (WHERE t.is_done)::bigint AS done_count,
       COUNT(*) FILTER (
           WHERE NOT t.is_done
             AND (
                 (sqlc.arg(my_user_id)::text <> '' AND t.assignee_id::text = sqlc.arg(my_user_id)::text)
                 OR (sqlc.arg(my_full_name)::text <> '' AND t.assignee_id IS NULL AND BTRIM(t.assignee_label) = BTRIM(sqlc.arg(my_full_name)::text))
             )
       )::bigint AS my_open_count,
       COUNT(*) FILTER (
           WHERE NOT t.is_done
             AND t.due_at IS NOT NULL
             AND t.due_at < sqlc.arg(now_at)::timestamptz
       )::bigint AS overdue_count
FROM tasks t
WHERE t.organization_id = sqlc.arg(organization_id)
  AND t.scope = ANY(sqlc.arg(scopes)::text[]);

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
