---
name: qa-ticket-verify
description: Финальная проверка тикета перед сдачей на ручное тестирование: запуск сенсоров, unit-тестов и Playwright E2E.
---
# Процедура: QA Verification

1. Запусти `make check` и убедись, что 0 ошибок в `sqlc`, сенсорах, `go test -race` и `frontend` тестах.
2. Если тикет затрагивает UI или сквозной флоу, прогони `make e2e` (Playwright).
2.5. Проверь `git status` / `git diff`: если менялись миграции, HTTP-роуты или вебхуки — убедись, что обновлены `docs/DB_SCHEMA.sql`, `docs/CONTRACTS.md` и `docs/PROGRESS.md`.
3. Подготовь короткий отчёт для ручного QA:
   - Какие файлы изменены.
   - Какой командой поднять локально (`CRM_SOURCE=fixtures`).
   - 3–5 конкретных кликов для ручной проверки.
