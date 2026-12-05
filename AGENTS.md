# TopMD CRM — Agentic Harness Manifest

Мультитенантная B2B CRM для клиник Казахстана («Рахат», NDDA) и внутренней команды TopMD Health.
Перед началом задачи прочитай `docs/PRD.md`, `docs/DB_SCHEMA.sql` и релевантный скилл в `.agents/skills/`.

## Стек и структура
- `backend/` — Go 1.23+, `chi`, `pgx/v5`, `sqlc`, `goose`, `valkey-go`
- `frontend/` — React, TypeScript, Vite, Tailwind CSS, `shadcn/ui`
- `docs/` — `PRD.md`, `DB_SCHEMA.sql`, `CONTRACTS.md`
- `scripts/` — детерминированные проверки (сенсоры)

## Жёсткие инварианты (нарушать запрещено)
1. **Локальность данных (РК):** никаких зарубежных облаков и Supabase. Только PostgreSQL + Valkey.
2. **Мультитенантность:** каждый SQL-запрос к доменным таблицам фильтруется по `organization_id` из контекста авторизованного пользователя.
3. **Никакого сырого SQL в `.go`:** все запросы пишутся в `backend/internal/db/queries/*.sql` и генерируются через `sqlc generate`.
4. **Никаких прямых вызовов 1С:** вся работа с 1С идёт строго через адаптер `topmd-middlelayer` с `idempotencyKey`.
5. **Разделение ролей и PII:** клиники не видят `scope = 'internal'`. Для `topmd_support` телефоны маскируются (`+7 ••• ••• 0134`), раскрытие пишется в `audit_logs`.
6. **Документация в `docs/`:** любой тикет, меняющий схему БД, API или интеграции, обязан обновить `docs/DB_SCHEMA.sql` / `docs/CONTRACTS.md` и дописать короткую запись (что сделано, какие файлы) в `docs/PROGRESS.md`.

## Главная команда проверки
Перед завершением любого тикета обязательно прогони `make check`. Задача не считается выполненной, если сенсоры или тесты упали.
