# TopMD CRM — Progress Log

> После завершения каждого тикета дописывайте короткую запись сверху: дата, тикет, что сделано и какие файлы затронуты (см. `AGENTS.md`).

## 2026-12-05 — CRM-1 (TOP-5): Инициализация репозитория, Go/Vite каркас, Docker Compose и CI
- **Утилиты:** проверены `go` (`1.27.3`), `node` (`v26.13.0`), `docker` (`29.9.2` / Compose `v5.6.1`); доустановлены `sqlc` (`1.31.1`) и `goose` (`3.30.2`) через `brew install sqlc goose`.
- **Инфраструктура:**
  - `docker-compose.yml` — `postgres:16-alpine` (`TZ=Asia/Almaty`, порт `5433`) и `valkey/valkey:8-alpine` (порт `6380`) с healthcheck и volumes (порты разведены с локальным Chatwoot на `5432`/`6379` и переопределяются через `POSTGRES_PORT`/`VALKEY_PORT`).
  - `.env.example` — базовые переменные (`PORT`, `CRM_SOURCE=fixtures`, `POSTGRES_PORT`, `VALKEY_PORT`, `DATABASE_URL`, `VALKEY_URL`, `JWT_SECRET`, `MIDDLEWARE_URL`, `SITE_API_KEY`).
  - `Dockerfile` — multi-stage образ (`node:22-alpine` → `golang:1.26-alpine` → `alpine:3.21`, non-root, `/healthz`).
  - `.github/workflows/ci.yml` — `make check`, `npm run build` и сборка/публикация `ghcr.io/topmdhealth/topmd-crm:<sha>`.
- **Backend (`backend/`):**
  - Инициализирован модуль `github.com/TopMDHealth/topmd-crm/backend` (`chi/v5`, `pgx/v5`, `valkey-go`).
  - Структура: `cmd/server`, `cmd/seed`, `internal/http`, `internal/service`, `internal/db/queries`, `internal/db/sqlc`, `internal/adapters`.
  - Настроен `backend/sqlc.yaml` под `pgx/v5` + `internal/db/queries/health.sql` (`HealthPing`), сгенерирован `internal/db/sqlc/*`.
  - Реализованы `GET /healthz` и `GET /api/health` с проверкой Postgres + Valkey и табличными тестами (`internal/http/health_test.go`).
  - В `Makefile` команда `sqlc verify` (требует облачный `grpc.sqlc.dev`) заменена на локальную `sqlc diff`.
- **Frontend (`frontend/`):**
  - React 19 + TypeScript + Vite 6 + Tailwind CSS v4 + `shadcn/ui` (`components.json`, `Button`, `Badge`, `Card`) с дизайн-токенами прототипа `112.html`.
  - Настроены `npm run check` (`tsc --noEmit`), `npm test` (`vitest run`), `npm run build` (`vite build`) и dev-прокси `/healthz`, `/api` → `http://localhost:8080`.
- **Документация и правила:**
  - В `AGENTS.md` добавлено правило стоп-крана при 2 одинаковых падениях подряд.
  - В `docs/CONTRACTS.md` отмечены реализованные `/healthz` и `/api/health`.
- **Команды локального запуска:**
  - Инфраструктура: `make up`
  - Backend: `cd backend && CRM_SOURCE=fixtures go run ./cmd/server`
  - Frontend: `cd frontend && npm run dev`
- **Проверка:**
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).
  - `cd frontend && npm run build` — собрано (`dist/`, 81.73 kB gzip).
  - `docker compose up -d --wait` — `topmd-crm-postgres` (`Asia/Almaty`) и `topmd-crm-valkey` healthy; живой `GET /healthz` вернул `200 OK` (`postgres: ok`, `valkey: ok`).

## 2026-12-05 — Инициализация агентского каркаса (pre-CRM-1)
- Настроен манифест `AGENTS.md` (с симлинками `CLAUDE.md`, `GEMINI.md`) и 6 скиллов в `.agents/skills/` (симлинк `.claude/skills`).
- Усилены детерминированные сенсоры `scripts/check-tenancy.sh` (поблочная проверка `-- name:` и `JOIN`) и `scripts/check-no-raw-sql.sh` (backticks, `-i`, CTE `WITH`).
- Актуализирован `Makefile` (`.PHONY`), добавлены `.gitignore`, `.geminiignore`, `.claudeignore` и стартовые заготовки `docs/CONTRACTS.md`, `docs/PROGRESS.md`.
