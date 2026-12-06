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

-- name: GetContactByIDForUpdate :one
SELECT id, organization_id, display_name, phone, ig_username, language, last_filial, created_at
FROM contacts
WHERE id = $1 AND organization_id = $2
FOR UPDATE;

-- name: ListContactsWithStatsFiltered :many
-- Список пациентов клиники с поиском. ПДн (имя, телефон, Instagram) ищутся только при search_pii = true;
-- phone_digits — запрос, приведённый к цифрам (8 701 555-01-34 → 77015550134), сравнивается с цифрами телефона.
SELECT c.id, c.organization_id, c.display_name, c.phone, c.ig_username, c.language, c.last_filial, c.created_at,
       COALESCE(ls.leads_count, 0)::integer AS leads_count,
       ls.last_lead_at::timestamptz AS last_lead_at
FROM contacts c
LEFT JOIN LATERAL (
    SELECT COUNT(*) AS leads_count, MAX(l.created_at) AS last_lead_at
    FROM leads l
    WHERE l.organization_id = c.organization_id AND l.contact_id = c.id
) ls ON true
WHERE c.organization_id = sqlc.arg(organization_id)
  AND (
      sqlc.arg(query)::text = ''
      OR COALESCE(c.last_filial, '') ILIKE '%' || sqlc.arg(query)::text || '%'
      OR (
          sqlc.arg(search_pii)::boolean
          AND (
              c.display_name ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.phone, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.ig_username, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR (
                  sqlc.arg(phone_digits)::text <> ''
                  AND regexp_replace(COALESCE(c.phone, ''), '[^0-9]', '', 'g') LIKE '%' || sqlc.arg(phone_digits)::text || '%'
              )
          )
      )
  )
ORDER BY COALESCE(ls.last_lead_at, c.created_at) DESC, c.created_at DESC;

-- name: ListLeadsByContact :many
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1 AND contact_id = $2
ORDER BY created_at DESC;

-- name: ListDialogsByContact :many
SELECT d.id, d.organization_id, d.contact_id, d.lead_id, d.channel, d.state, d.last_message, d.last_message_at,
       l.code AS lead_code
FROM dialogs d
LEFT JOIN leads l ON l.id = d.lead_id AND l.organization_id = d.organization_id
WHERE d.organization_id = $1 AND d.contact_id = $2
ORDER BY d.last_message_at DESC;

-- name: ListLeadEventsByContactAndActions :many
-- События записи / отмены / переноса в 1С по всем заявкам пациента (metadata.action = 'lead.book_1c' и т.д.).
SELECT le.id, le.lead_id, l.code AS lead_code, le.actor_type, le.kind, le.body, le.metadata, le.created_at
FROM lead_events le
JOIN leads l ON l.id = le.lead_id
WHERE l.organization_id = sqlc.arg(organization_id)
  AND l.contact_id = sqlc.arg(contact_id)
  AND le.metadata->>'action' = ANY(sqlc.arg(actions)::text[])
ORDER BY le.created_at DESC;

-- name: CreateContactEvent :one
INSERT INTO contact_events (organization_id, contact_id, actor_id, kind, changes)
SELECT c.organization_id, c.id, sqlc.arg(actor_id), sqlc.arg(kind), sqlc.arg(changes)
FROM contacts c
WHERE c.id = sqlc.arg(contact_id) AND c.organization_id = sqlc.arg(organization_id)
RETURNING id, organization_id, contact_id, actor_id, kind, changes, created_at;

-- name: ListContactPreviousNamesByOrg :many
-- Прежние имена пациентов из истории исправлений: для topmd_support они маскируются в старых текстах
-- (таймлайн, ИИ-сводка, сообщения), записанных до исправления имени.
SELECT DISTINCT ce.contact_id, (ch.value->>'from')::text AS previous_name
FROM contact_events ce
CROSS JOIN LATERAL jsonb_array_elements(ce.changes) AS ch(value)
WHERE ce.organization_id = $1
  AND ch.value->>'field' = 'display_name'
  AND COALESCE(ch.value->>'from', '') <> '';

-- name: ListContactEventsByContact :many
SELECT ce.id, ce.organization_id, ce.contact_id, ce.actor_id, ce.kind, ce.changes, ce.created_at,
       COALESCE(u.full_name, '')::text AS actor_name
FROM contact_events ce
LEFT JOIN users u ON u.id = ce.actor_id AND u.organization_id = ce.organization_id
WHERE ce.organization_id = $1 AND ce.contact_id = $2
ORDER BY ce.created_at DESC;
