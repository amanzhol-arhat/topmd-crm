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
