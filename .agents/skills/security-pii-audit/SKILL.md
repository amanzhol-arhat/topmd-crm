---
name: security-pii-audit
description: Проверка ролевого доступа (RBAC), изоляции клиник, маскирования PII (телефоны/ФИО) и записи в audit_logs по требованиям РК.
---
# Процедура: Security & PII Audit

1. Проверь роли:
   - `clinic_operator` / `clinic_admin`: видит только свою `organization_id` и `tasks.scope = 'clinic'`.
   - `topmd_team`: видит проекты внедрения и `tasks.scope = 'internal'`.
   - `topmd_support`: видит карточки клиник с маскированными телефонами (`+7 ••• ••• 0134`).
2. Проверь, что эндпоинт раскрытия данных (`POST /api/contacts/:id/reveal`) пишет запись в `audit_logs` (`user_id`, `organization_id`, `action`, `entity_id`, `created_at`).
3. Убедись, что секреты (`X-Site-Key`, вебхук-токены) не попадают в логи и ответы API.
4. Запусти `./scripts/check-tenancy.sh` и `cd backend && go test -race ./...`.
