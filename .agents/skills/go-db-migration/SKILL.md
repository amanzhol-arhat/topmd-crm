---
name: go-db-migration
description: Создание миграций PostgreSQL (goose), SQL-запросов для sqlc и сидера демо-данных. Использовать при любых изменениях схемы БД.
---
# Процедура: Миграция БД и sqlc

1. Сверь изменения с `docs/DB_SCHEMA.sql`.
2. Создай миграцию в `backend/migrations/YYYYMMDDHHMMSS_<name>.sql` с секциями `-- +goose Up` и `-- +goose Down`.
3. Все доменные таблицы (`contacts`, `leads`, `dialogs`, `tasks`, `projects`, `kb_items`) обязаны иметь `organization_id TEXT NOT NULL REFERENCES organizations(id)`.
4. Добавь SQL-запросы в `backend/internal/db/queries/<domain>.sql` с аннотациями `-- name: <FuncName> :one|:many|:exec`.
5. Запусти `make sqlc` и `./scripts/check-tenancy.sh`.
6. Если менялась схема демо-данных, обнови сидер (`backend/cmd/seed`), сохранив кейсы `rakhat`, `ndda`, `L-1041`…`L-1025`.
