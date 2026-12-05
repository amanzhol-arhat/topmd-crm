-- name: GetProjectByID :one
SELECT id, organization_id, name, channel, state, tags, current_status, next_step, created_at
FROM projects
WHERE id = $1 AND organization_id = $2;

-- name: ListProjectsByOrg :many
SELECT id, organization_id, name, channel, state, tags, current_status, next_step, created_at
FROM projects
WHERE organization_id = $1
ORDER BY created_at DESC, name ASC;

-- name: CreateProject :one
INSERT INTO projects (organization_id, name, channel, state, tags, current_status, next_step)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, organization_id, name, channel, state, tags, current_status, next_step, created_at;

-- name: UpsertProject :one
INSERT INTO projects (id, organization_id, name, channel, state, tags, current_status, next_step)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (id) DO UPDATE
SET name = EXCLUDED.name,
    channel = EXCLUDED.channel,
    state = EXCLUDED.state,
    tags = EXCLUDED.tags,
    current_status = EXCLUDED.current_status,
    next_step = EXCLUDED.next_step
WHERE projects.organization_id = EXCLUDED.organization_id
RETURNING id, organization_id, name, channel, state, tags, current_status, next_step, created_at;

-- name: UpdateProject :one
UPDATE projects
SET name = $3,
    channel = $4,
    state = $5,
    tags = $6,
    current_status = $7,
    next_step = $8
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, name, channel, state, tags, current_status, next_step, created_at;

-- name: DeleteProject :exec
DELETE FROM projects
WHERE id = $1 AND organization_id = $2;

-- name: ListProjectsWithCountsByOrg :many
SELECT p.id, p.organization_id, p.name, p.channel, p.state, p.tags, p.current_status, p.next_step, p.created_at,
       (SELECT COUNT(*) FROM leads l
         WHERE l.organization_id = p.organization_id AND l.project_id = p.id)::int AS leads_count,
       (SELECT COUNT(*) FROM leads l
         WHERE l.organization_id = p.organization_id AND l.project_id = p.id
           AND l.status IN ('new', 'work', 'cb'))::int AS active_leads_count,
       (SELECT COUNT(*) FROM tasks t
         WHERE t.organization_id = p.organization_id AND t.project_id = p.id
           AND t.is_done = false AND t.scope = ANY(sqlc.arg(task_scopes)::text[]))::int AS open_tasks_count
FROM projects p
WHERE p.organization_id = sqlc.arg(organization_id)
ORDER BY CASE p.state WHEN 'prod' THEN 0 WHEN 'test' THEN 1 WHEN 'pilot' THEN 2 ELSE 3 END, p.name ASC;

-- name: GetProjectWithCountsByID :one
SELECT p.id, p.organization_id, p.name, p.channel, p.state, p.tags, p.current_status, p.next_step, p.created_at,
       (SELECT COUNT(*) FROM leads l
         WHERE l.organization_id = p.organization_id AND l.project_id = p.id)::int AS leads_count,
       (SELECT COUNT(*) FROM leads l
         WHERE l.organization_id = p.organization_id AND l.project_id = p.id
           AND l.status IN ('new', 'work', 'cb'))::int AS active_leads_count,
       (SELECT COUNT(*) FROM tasks t
         WHERE t.organization_id = p.organization_id AND t.project_id = p.id
           AND t.is_done = false AND t.scope = ANY(sqlc.arg(task_scopes)::text[]))::int AS open_tasks_count
FROM projects p
WHERE p.id = sqlc.arg(id) AND p.organization_id = sqlc.arg(organization_id);
