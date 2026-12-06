-- name: GetDialogByID :one
SELECT id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at
FROM dialogs
WHERE id = $1 AND organization_id = $2;

-- name: GetDialogWithContactByID :one
SELECT d.id, d.organization_id, d.contact_id, d.lead_id, d.channel, d.external_chat_id, d.state, d.last_message, d.last_message_at,
       c.display_name AS contact_display_name, c.phone AS contact_phone, c.ig_username AS contact_ig_username,
       c.language AS contact_language, c.last_filial AS contact_last_filial, c.created_at AS contact_created_at,
       l.code AS lead_code, l.status AS lead_status, l.need AS lead_need
FROM dialogs d
JOIN contacts c ON c.id = d.contact_id AND c.organization_id = d.organization_id
LEFT JOIN leads l ON l.id = d.lead_id AND l.organization_id = d.organization_id
WHERE d.id = $1 AND d.organization_id = $2;

-- name: GetDialogByExternalChatID :one
SELECT id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at
FROM dialogs
WHERE organization_id = $1 AND channel = $2 AND external_chat_id = $3;

-- name: ListDialogsByOrg :many
SELECT id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at
FROM dialogs
WHERE organization_id = $1
ORDER BY last_message_at DESC;

-- name: ListDialogsWithContactFiltered :many
SELECT d.id, d.organization_id, d.contact_id, d.lead_id, d.channel, d.external_chat_id, d.state, d.last_message, d.last_message_at,
       c.display_name AS contact_display_name, c.phone AS contact_phone, c.ig_username AS contact_ig_username,
       c.language AS contact_language, c.last_filial AS contact_last_filial, c.created_at AS contact_created_at,
       l.code AS lead_code, l.status AS lead_status, l.need AS lead_need
FROM dialogs d
JOIN contacts c ON c.id = d.contact_id AND c.organization_id = d.organization_id
LEFT JOIN leads l ON l.id = d.lead_id AND l.organization_id = d.organization_id
WHERE d.organization_id = sqlc.arg(organization_id)
  AND (sqlc.arg(channel)::text = '' OR d.channel = sqlc.arg(channel)::text)
  AND (sqlc.arg(state)::text = '' OR d.state = sqlc.arg(state)::text)
  AND (
      sqlc.arg(query)::text = ''
      OR COALESCE(l.code, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(l.need, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR (
          sqlc.arg(search_pii)::boolean
          AND (
              d.last_message ILIKE '%' || sqlc.arg(query)::text || '%'
              OR d.external_chat_id ILIKE '%' || sqlc.arg(query)::text || '%'
              OR c.display_name ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.phone, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.ig_username, '') ILIKE '%' || sqlc.arg(query)::text || '%'
          )
      )
  )
ORDER BY d.last_message_at DESC, d.id DESC
LIMIT sqlc.arg(row_limit)::integer OFFSET sqlc.arg(row_offset)::integer;

-- name: AggregateDialogsFiltered :many
-- CRM-23: счётчики по статусам диалогов для тех же фильтров, но по всей выборке (без пагинации).
SELECT d.state,
       COUNT(*)::bigint AS dialog_count
FROM dialogs d
JOIN contacts c ON c.id = d.contact_id AND c.organization_id = d.organization_id
LEFT JOIN leads l ON l.id = d.lead_id AND l.organization_id = d.organization_id
WHERE d.organization_id = sqlc.arg(organization_id)
  AND (sqlc.arg(channel)::text = '' OR d.channel = sqlc.arg(channel)::text)
  AND (sqlc.arg(state)::text = '' OR d.state = sqlc.arg(state)::text)
  AND (
      sqlc.arg(query)::text = ''
      OR COALESCE(l.code, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR COALESCE(l.need, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR (
          sqlc.arg(search_pii)::boolean
          AND (
              d.last_message ILIKE '%' || sqlc.arg(query)::text || '%'
              OR d.external_chat_id ILIKE '%' || sqlc.arg(query)::text || '%'
              OR c.display_name ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.phone, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.ig_username, '') ILIKE '%' || sqlc.arg(query)::text || '%'
          )
      )
  )
GROUP BY d.state;

-- name: CreateDialog :one
INSERT INTO dialogs (organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at;

-- name: UpsertDialog :one
INSERT INTO dialogs (id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (organization_id, channel, external_chat_id) DO UPDATE
SET contact_id = EXCLUDED.contact_id,
    lead_id = EXCLUDED.lead_id,
    state = EXCLUDED.state,
    last_message = EXCLUDED.last_message,
    last_message_at = EXCLUDED.last_message_at
RETURNING id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at;

-- name: UpsertDialogByExternalChat :one
INSERT INTO dialogs (organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (organization_id, channel, external_chat_id) DO UPDATE
SET contact_id = EXCLUDED.contact_id,
    lead_id = COALESCE(EXCLUDED.lead_id, dialogs.lead_id),
    state = EXCLUDED.state,
    last_message = CASE WHEN EXCLUDED.last_message <> '' THEN EXCLUDED.last_message ELSE dialogs.last_message END,
    last_message_at = GREATEST(dialogs.last_message_at, EXCLUDED.last_message_at)
RETURNING id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at;

-- name: UpdateDialogState :one
UPDATE dialogs
SET state = $3
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at;

-- name: UpdateDialogLastMessage :one
UPDATE dialogs
SET last_message = $3,
    last_message_at = $4
WHERE id = $1 AND organization_id = $2
RETURNING id, organization_id, contact_id, lead_id, channel, external_chat_id, state, last_message, last_message_at;

-- name: DeleteDialog :exec
DELETE FROM dialogs
WHERE id = $1 AND organization_id = $2;

-- name: ListMessagesByDialog :many
SELECT m.id, m.dialog_id, m.sender_type, m.sender_id, m.body, m.created_at
FROM messages m
JOIN dialogs d ON d.id = m.dialog_id
WHERE m.dialog_id = $1 AND d.organization_id = $2
ORDER BY m.created_at ASC;

-- name: CreateMessage :one
INSERT INTO messages (dialog_id, sender_type, sender_id, body)
SELECT d.id, $3, $4, $5
FROM dialogs d
WHERE d.id = $1 AND d.organization_id = $2
RETURNING id, dialog_id, sender_type, sender_id, body, created_at;

-- name: UpsertMessage :one
INSERT INTO messages (id, dialog_id, sender_type, sender_id, body, created_at)
SELECT sqlc.arg(id), d.id, sqlc.arg(sender_type), sqlc.arg(sender_id), sqlc.arg(body), sqlc.arg(created_at)
FROM dialogs d
WHERE d.id = sqlc.arg(dialog_id) AND d.organization_id = sqlc.arg(organization_id)
ON CONFLICT (id) DO UPDATE
SET sender_type = EXCLUDED.sender_type,
    sender_id = EXCLUDED.sender_id,
    body = EXCLUDED.body,
    created_at = EXCLUDED.created_at
RETURNING id, dialog_id, sender_type, sender_id, body, created_at;

-- name: LinkDialogLead :execrows
-- CRM-19: привязка созданной из диалога заявки (только если у диалога ещё нет заявки).
UPDATE dialogs
SET lead_id = sqlc.arg(lead_id)
WHERE id = sqlc.arg(id)
  AND organization_id = sqlc.arg(organization_id)
  AND lead_id IS NULL;
