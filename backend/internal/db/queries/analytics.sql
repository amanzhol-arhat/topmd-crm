-- Агрегаты для раздела «Аналитика» (GET /api/analytics/summary).
-- Каждый запрос считается строго в рамках одной organization_id; сводка по нескольким клиникам собирается в сервисе.

-- name: AnalyticsLeadsByStatus :many
SELECT status, COUNT(*)::int AS lead_count, COALESCE(SUM(amount_kzt), 0)::bigint AS amount_kzt
FROM leads
WHERE organization_id = sqlc.arg(organization_id)
GROUP BY status;

-- name: AnalyticsLeadsByChannel :many
SELECT channel, COUNT(*)::int AS lead_count
FROM leads
WHERE organization_id = sqlc.arg(organization_id)
GROUP BY channel;

-- name: AnalyticsLeadsByType :one
SELECT COUNT(*)::int AS total_count,
       (COUNT(*) FILTER (WHERE status IN ('new', 'cb')))::int AS waiting_count
FROM leads
WHERE organization_id = sqlc.arg(organization_id) AND lead_type = sqlc.arg(lead_type);
