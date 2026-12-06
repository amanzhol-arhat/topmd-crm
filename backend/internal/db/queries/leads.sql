-- name: GetLeadByID :one
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE id = $1 AND organization_id = $2;

-- name: GetLeadWithContactByID :one
SELECT l.id, l.code, l.organization_id, l.project_id, l.contact_id, l.channel, l.lead_type, l.status,
       l.need, l.ai_summary, l.amount_kzt, l.assignee_id, l.assignee_label, l.external_ref, l.created_at, l.updated_at, l.callback_at, l.refusal_reason,
       c.display_name AS contact_display_name, c.phone AS contact_phone, c.ig_username AS contact_ig_username,
       c.language AS contact_language, c.last_filial AS contact_last_filial, c.created_at AS contact_created_at
FROM leads l
JOIN contacts c ON c.id = l.contact_id AND c.organization_id = l.organization_id
WHERE l.id = $1 AND l.organization_id = $2;

-- name: GetLeadByCode :one
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1 AND code = $2;

-- name: ListLeadsByOrg :many
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1
ORDER BY created_at DESC;

-- name: ListLeadsWithContactFiltered :many
SELECT l.id, l.code, l.organization_id, l.project_id, l.contact_id, l.channel, l.lead_type, l.status,
       l.need, l.ai_summary, l.amount_kzt, l.assignee_id, l.assignee_label, l.external_ref, l.created_at, l.updated_at, l.callback_at, l.refusal_reason,
       c.display_name AS contact_display_name, c.phone AS contact_phone, c.ig_username AS contact_ig_username,
       c.language AS contact_language, c.last_filial AS contact_last_filial, c.created_at AS contact_created_at
FROM leads l
JOIN contacts c ON c.id = l.contact_id AND c.organization_id = l.organization_id
WHERE l.organization_id = sqlc.arg(organization_id)
  AND (sqlc.arg(channel)::text = '' OR l.channel = sqlc.arg(channel)::text)
  AND (sqlc.arg(status)::text = '' OR l.status = sqlc.arg(status)::text)
  -- assignee_filter: '' — все, 'none' — без ответственного, иначе UUID сотрудника.
  AND (
      sqlc.arg(assignee_filter)::text = ''
      OR (sqlc.arg(assignee_filter)::text = 'none' AND l.assignee_id IS NULL)
      OR l.assignee_id::text = sqlc.arg(assignee_filter)::text
  )
  AND (
      sqlc.arg(query)::text = ''
      OR l.code ILIKE '%' || sqlc.arg(query)::text || '%'
      OR l.need ILIKE '%' || sqlc.arg(query)::text || '%'
      OR l.ai_summary ILIKE '%' || sqlc.arg(query)::text || '%'
      OR (
          sqlc.arg(search_pii)::boolean
          AND (
              c.display_name ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.phone, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.ig_username, '') ILIKE '%' || sqlc.arg(query)::text || '%'
          )
      )
  )
-- CRM-23: серверная сортировка (sort_order: new | old | updated | amount | callback)
-- и пагинация. Порядок обязан совпадать с service.leadSortLess (слияние организаций поддержки).
ORDER BY
  CASE WHEN sqlc.arg(sort_order)::text = 'old' THEN l.created_at END ASC,
  CASE WHEN sqlc.arg(sort_order)::text = 'updated' THEN l.updated_at END DESC,
  CASE WHEN sqlc.arg(sort_order)::text = 'amount' THEN l.amount_kzt END DESC,
  CASE WHEN sqlc.arg(sort_order)::text = 'callback' THEN l.callback_at END ASC NULLS LAST,
  l.created_at DESC,
  l.id DESC
LIMIT sqlc.arg(row_limit)::integer OFFSET sqlc.arg(row_offset)::integer;

-- name: AggregateLeadsFiltered :many
-- CRM-23: счётчики и суммы по этапам для тех же фильтров, что и ListLeadsWithContactFiltered,
-- но по всей выборке (без пагинации) — шапка канбана и бейджи не зависят от загруженной страницы.
SELECT l.status,
       COUNT(*)::bigint AS lead_count,
       COALESCE(SUM(l.amount_kzt), 0)::bigint AS amount_kzt
FROM leads l
JOIN contacts c ON c.id = l.contact_id AND c.organization_id = l.organization_id
WHERE l.organization_id = sqlc.arg(organization_id)
  AND (sqlc.arg(channel)::text = '' OR l.channel = sqlc.arg(channel)::text)
  AND (sqlc.arg(status)::text = '' OR l.status = sqlc.arg(status)::text)
  AND (
      sqlc.arg(assignee_filter)::text = ''
      OR (sqlc.arg(assignee_filter)::text = 'none' AND l.assignee_id IS NULL)
      OR l.assignee_id::text = sqlc.arg(assignee_filter)::text
  )
  AND (
      sqlc.arg(query)::text = ''
      OR l.code ILIKE '%' || sqlc.arg(query)::text || '%'
      OR l.need ILIKE '%' || sqlc.arg(query)::text || '%'
      OR l.ai_summary ILIKE '%' || sqlc.arg(query)::text || '%'
      OR (
          sqlc.arg(search_pii)::boolean
          AND (
              c.display_name ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.phone, '') ILIKE '%' || sqlc.arg(query)::text || '%'
              OR COALESCE(c.ig_username, '') ILIKE '%' || sqlc.arg(query)::text || '%'
          )
      )
  )
GROUP BY l.status;

-- name: LockLeadOrgSequence :exec
SELECT pg_advisory_xact_lock(hashtext('leads_org:' || sqlc.arg(organization_id)::text))
FROM organizations
WHERE id = sqlc.arg(organization_id)::text;

-- name: NextLeadCodeNumber :one
SELECT (
    GREATEST(
        1000,
        COALESCE(
            MAX(
                CASE
                    WHEN code ~ '^L-[0-9]+$' THEN SUBSTRING(code FROM 3)::integer
                    ELSE 0
                END
            ),
            1000
        )
    ) + 1
)::integer AS next_num
FROM leads
WHERE organization_id = $1;

-- name: TouchLeadUpdatedAt :one
UPDATE leads
SET updated_at = now()
WHERE id = $1 AND organization_id = $2
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: ListLeadsByOrgAndStatus :many
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1 AND status = $2
ORDER BY created_at DESC;

-- name: FindRecentActiveLeadByContact :one
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1
  AND contact_id = $2
  AND status IN ('new', 'work', 'cb')
  AND created_at >= $3
ORDER BY created_at DESC
LIMIT 1;

-- name: FindLatestLeadByContact :one
SELECT id, code, organization_id, project_id, contact_id, channel, lead_type, status,
       need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason
FROM leads
WHERE organization_id = $1
  AND contact_id = $2
ORDER BY (CASE WHEN status IN ('new', 'work', 'cb') THEN 0 ELSE 1 END) ASC, created_at DESC
LIMIT 1;

-- name: CreateLead :one
INSERT INTO leads (
    code, organization_id, project_id, contact_id, channel, lead_type, status,
    need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: UpsertLeadByCode :one
INSERT INTO leads (
    id, code, organization_id, project_id, contact_id, channel, lead_type, status,
    need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
ON CONFLICT (organization_id, code) DO UPDATE
SET project_id = EXCLUDED.project_id,
    contact_id = EXCLUDED.contact_id,
    channel = EXCLUDED.channel,
    lead_type = EXCLUDED.lead_type,
    status = EXCLUDED.status,
    need = EXCLUDED.need,
    ai_summary = EXCLUDED.ai_summary,
    amount_kzt = EXCLUDED.amount_kzt,
    assignee_id = EXCLUDED.assignee_id,
    assignee_label = EXCLUDED.assignee_label,
    external_ref = EXCLUDED.external_ref,
    updated_at = EXCLUDED.updated_at
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: UpdateLead :one
UPDATE leads
SET status = $3,
    need = $4,
    ai_summary = $5,
    amount_kzt = $6,
    assignee_id = $7,
    assignee_label = $8,
    external_ref = $9,
    -- CRM-19: перезвон живёт только в этапе «Перезвонить», причина отказа — только в «Отказ».
    callback_at = CASE WHEN $3 = 'cb' THEN callback_at ELSE NULL END,
    refusal_reason = CASE WHEN $3 = 'ref' THEN refusal_reason ELSE NULL END,
    updated_at = now()
WHERE id = $1 AND organization_id = $2
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: UpdateLeadCallbackAt :one
-- CRM-19: время перезвона (NULL — снять перезвон).
UPDATE leads
SET callback_at = sqlc.narg(callback_at),
    updated_at = now()
WHERE id = sqlc.arg(id) AND organization_id = sqlc.arg(organization_id)
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: UpdateLeadRefusalReason :one
-- CRM-19: причина отказа ('spam', 'duplicate', 'changed_mind', 'other'; NULL — снять).
UPDATE leads
SET refusal_reason = sqlc.narg(refusal_reason),
    updated_at = now()
WHERE id = sqlc.arg(id) AND organization_id = sqlc.arg(organization_id)
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: UpdateLeadStatus :one
UPDATE leads
SET status = $3,
    assignee_id = COALESCE($4, assignee_id),
    assignee_label = CASE WHEN sqlc.arg(assignee_label)::text <> '' THEN sqlc.arg(assignee_label)::text ELSE assignee_label END,
    callback_at = CASE WHEN $3 = 'cb' THEN callback_at ELSE NULL END,
    refusal_reason = CASE WHEN $3 = 'ref' THEN refusal_reason ELSE NULL END,
    updated_at = now()
WHERE id = $1 AND organization_id = $2
RETURNING id, code, organization_id, project_id, contact_id, channel, lead_type, status,
          need, ai_summary, amount_kzt, assignee_id, assignee_label, external_ref, created_at, updated_at, callback_at, refusal_reason;

-- name: DeleteLead :exec
DELETE FROM leads
WHERE id = $1 AND organization_id = $2;

-- name: ListLeadEventsByLead :many
-- actor_name (CRM-19): имя сотрудника-автора события вместо безличного «Оператор».
SELECT le.id, le.lead_id, le.actor_type, le.actor_id, le.kind, le.body, le.metadata, le.created_at,
       COALESCE(u.full_name, '')::text AS actor_name
FROM lead_events le
JOIN leads l ON l.id = le.lead_id
LEFT JOIN users u ON u.id = le.actor_id AND u.organization_id = l.organization_id
WHERE le.lead_id = $1 AND l.organization_id = $2
ORDER BY le.created_at ASC;

-- name: CreateLeadEvent :one
INSERT INTO lead_events (lead_id, actor_type, actor_id, kind, body, metadata)
SELECT l.id, $3, $4, $5, $6, $7
FROM leads l
WHERE l.id = $1 AND l.organization_id = $2
RETURNING id, lead_id, actor_type, actor_id, kind, body, metadata, created_at;

-- name: UpsertLeadEvent :one
INSERT INTO lead_events (id, lead_id, actor_type, actor_id, kind, body, metadata, created_at)
SELECT sqlc.arg(id), l.id, sqlc.arg(actor_type), sqlc.arg(actor_id), sqlc.arg(kind), sqlc.arg(body), sqlc.arg(metadata), sqlc.arg(created_at)
FROM leads l
WHERE l.id = sqlc.arg(lead_id) AND l.organization_id = sqlc.arg(organization_id)
ON CONFLICT (id) DO UPDATE
SET actor_type = EXCLUDED.actor_type,
    actor_id = EXCLUDED.actor_id,
    kind = EXCLUDED.kind,
    body = EXCLUDED.body,
    metadata = EXCLUDED.metadata,
    created_at = EXCLUDED.created_at
RETURNING id, lead_id, actor_type, actor_id, kind, body, metadata, created_at;
