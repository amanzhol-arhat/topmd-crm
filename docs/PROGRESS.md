# TopMD CRM — Progress Log

> После завершения каждого тикета дописывайте короткую запись сверху: дата, тикет, что сделано и какие файлы затронуты (см. `AGENTS.md`).

## 2026-12-05 — CRM-5 (TOP-9): Адаптер `topmd-middlelayer` (запись/отмена в 1С с `idempotencyKey` и режим `fixtures`)
- **Адаптер 1С (`backend/internal/adapters/middlelayer/`):**
  - `client.go`: Go-интерфейс `MiddlelayerClient` (`GetCatalog`, `GetAvailability`, `GetSlots`, `Book`, `Cancel`, `GetAppointments`), модели DTO, таймзона `Asia/Almaty` (`+05:00`), детерминированный `BuildIdempotencyKey` (привязан к `lead_id` + слоту), маркеры комментария (`Booked via TopMDHealth`, `Запись через CRM`) и типизированные ошибки (`ErrValidation`, `ErrBookingRejected`, `ErrWarming`, `ErrUpstreamUnavailable`, `ErrBookTimeoutUncertain`, `ErrUnauthorizedUpstream`).
  - `fixtures.go`: потокобезопасный in-memory клиент (`CRM_SOURCE=fixtures`) с демо-данными 3 филиалов и 6 врачей клиники «Рахат», идемпотентностью `idempotencyKey`, резервацией/освобождением слотов и выдачей записей по телефону.
  - `http.go`: боевой HTTP-клиент к `MIDDLEWARE_URL` (`/api/site/*`) с заголовком `X-Site-Key` из `SITE_API_KEY` (без логирования секрета/PII и без старого `AGENT_FUNCTION_SECRET`), обработкой `200 + ok:false`, `400`, `503 warming` и строгим запретом автоматического ретрая на таймауте/обрыве `Book` (1 попытка, редиректы отключены).
- **Сервис и HTTP-слой (`backend/internal/service/booking.go`, `backend/internal/http/booking.go`):**
  - Реализован `BookingService` (`GetCatalog`, `GetSlots`, `BookLead`) с `PgxBookingTxRunner` (`pgx.Tx`): RBAC строго для `clinic_operator`/`clinic_admin`, изоляция по `organization_id` из контекста, вызов `MiddlelayerClient.Book` до транзакции БД (без ретрая), затем в одной транзакции сохранение `external_ref`, перевод заявки в `status = 'done'`, запись события `"Запись в 1С"` в `lead_events` и аудит-записи `action = 'lead.book_1c'` в `audit_logs`.
  - Подключены роуты `GET /api/1c/catalog`, `GET /api/1c/slots?doctor=&date=`, `POST /api/leads/{id}/book` в `backend/internal/http/router.go` и инициализация адаптера (`fixtures`/`http`) в `backend/cmd/server/main.go`.
  - Обновлён `docs/CONTRACTS.md` (эндпоинты `/api/1c/*`, `/api/leads/{id}/book`, контракт `CRM ↔ topmd-middlelayer` и маппинг ошибок).
- **Тесты и проверка (`client_test.go`, `booking_test.go` в `service` и `http`):**
  - Тесты на `fixtures` и `httptest.Server`: `X-Site-Key`, `Asia/Almaty`, `idempotencyKey`, маркеры комментария, `200 + ok:false`, `400`, `503 warming`, гарантия ровно 1 запроса без ретрая при таймауте `Book`, отсутствие секрета/PII в логах.
  - Табличные unit- и HTTP-тесты: запись в `lead_events` + `audit_logs` (`lead.book_1c`), откат транзакции при ошибке, изоляция клиник (`rakhat` vs `ndda` → `404`), RBAC (`topmd_support`/`topmd_team` → `403`).
  - Живое QA в режиме `CRM_SOURCE=fixtures` против `topmd-crm-postgres` + `topmd-crm-valkey`: получены каталог и слоты `doc-therapist-01` (`Asia/Almaty`), создана и записана заявка `L-1042` (`status = 'done'`, `external_ref = '1c-rakhat-20261206-1051'`, событие `"Запись в 1С"` в `timeline`, `lead.book_1c` в `/api/audit-logs`), проверены конфликт занятого слота (`409`), изоляция NDDA (`404`), RBAC (`403`) и `0` утечек PII в логах.
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-05 — CRM-4 (TOP-8): API заявок (CRUD, канбан/список, быстрые действия, таймлайн и склейка дублей за 1 час)
- **SQL-запросы и `sqlc` (`backend/internal/db/queries/leads.sql`, `backend/internal/db/queries/contacts.sql` → `backend/internal/db/sqlc/`):**
  - Добавлены `ListLeadsWithContactFiltered` (фильтрация по `organization_id`, `channel`, `status`, поиск `q` с флагом `search_pii` для исключения утечки PII у `topmd_support`), `GetLeadWithContactByID`, `LockLeadOrgSequence` (`pg_advisory_xact_lock`), `NextLeadCodeNumber`, `TouchLeadUpdatedAt` и `UpsertContactByIGUsername` (плюс сохранение непустых `display_name`/`language` при upsert).
- **Бизнес-логика, транзакции и автосклейка (`backend/internal/service/leads.go`):**
  - Реализован `LeadService` с `PgxLeadTxRunner` (`pgx.Tx` + `sqlc.Queries.WithTx`), `ListLeads` (с агрегатами `total_count`, `in_work_count`, `in_work_amount_kzt` по `new+work+cb` и `by_status`), `GetLead` (карточка + `contact` + отсортированный `timeline`), `CreateLead`/`IngestLead`, `UpdateLead` и быстрые действия `TakeLead`, `MarkLeadDone`, `MarkLeadNoCall`.
  - Автосклейка повторов: при создании заявки (из API или будущих вебхуков) в одной транзакции выполняется нормализация телефона/Instagram, upsert контакта и проверка активной заявки (`new`/`work`/`cb`) того же `contact_id` в той же `organization_id` за последние 60 минут — при совпадении новая карточка не создаётся, событие `"Повторное обращение (склейка)"` дописывается в `lead_events` (`deduplicated: true`); иначе генерируется код `L-XXXX` и пишется стартовое событие.
  - RBAC и PII: `clinic_operator`/`clinic_admin` — полный доступ строго по своей `organization_id` (и проверка `assignee_id` в своей организации); `topmd_support` — только `GET` для клиник с `support_access = true` со строгим PII Masking и без поиска по PII (`search_pii = false`); `topmd_team` → `403`.
- **HTTP-слой, подключение и документация:**
  - Создан `backend/internal/http/leads.go`, подключены роуты `/api/leads`, `/api/leads/{id}`, `/api/leads/{id}/take`, `/api/leads/{id}/done`, `/api/leads/{id}/nocall` в `backend/internal/http/router.go` и `backend/cmd/server/main.go`.
  - Обновлён `docs/CONTRACTS.md` (матрица RBAC и контракты `/api/leads/*`).
- **Тесты и проверка (`backend/internal/service/leads_test.go`, `backend/internal/http/leads_test.go`):**
  - Табличные unit- и HTTP-тесты на фильтры/агрегаты, склейку за 1 час (внутри окна, после 60 мин, для закрытой заявки, между клиниками), откат транзакций при сбое записи `lead_events`, быстрые действия, изоляцию клиник (`rakhat` vs `ndda` → `404`) и PII Masking для `topmd_support`.
  - Живое QA через `curl` против `topmd-crm-postgres` + `topmd-crm-valkey` (57/57 проверок): проверены все фильтры (`channel`, `status`, `q` по коду/ФИО/телефону/запросу), агрегаты `rakhat` (`84 500 ₸`), создание `L-1042` (`201`), склейка повтора по телефону и Instagram (`200`, `deduplicated: true`), несклейка между клиниками и после закрытой заявки (`done`), `/take`, `PATCH`, `/nocall`, `/done`, рост `timeline` в `psql` (`1 → 6`), изоляция (`404`), PII Masking и отсутствие PII в логах.
  - По итогам живого QA дополнительно усилена защита PII: редактирование упоминаний ФИО/телефона/`@ig` в `ai_summary`/`need`/`timeline` для `topmd_support` ([leads.go](backend/internal/service/leads.go)) и замена стандартного access-логгера на `PIISafeRequestLogger` без query-строки ([middleware.go](backend/internal/http/middleware.go), [router.go](backend/internal/http/router.go)).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-05 — CRM-3 (TOP-7): Авторизация (JWT/Cookie), RBAC, изоляция клиник и PII Masking + Audit Log
- **Аутентификация и RBAC (`backend/internal/service/auth.go`, `backend/internal/http/middleware.go`, `backend/internal/http/auth.go`):**
  - Реализованы `POST /api/auth/login` (`bcrypt` + HS256 JWT в HttpOnly SameSite=Lax cookie `topmd_session`), `POST /api/auth/logout` и `GET /api/auth/me` (с проверкой `is_active` и поддержкой fallback `Authorization: Bearer`).
  - `AuthMiddleware` помещает `Principal` (`UserID`, `OrganizationID`, `Role`) в `r.Context()`; клиентский `organization_id` для ролей клиник полностью игнорируется.
  - Реализован `RequireRoles(...)` + сервисный RBAC (defense-in-depth) для ролей `clinic_operator`, `clinic_admin`, `topmd_team`, `topmd_support`.
- **PII Masking, аудит-лог и изоляция задач (`backend/internal/service/contacts.go`, `backend/internal/service/tasks.go`, `backend/internal/http/contacts.go`, `backend/internal/http/tasks.go`):**
  - `GET /api/contacts` и `GET /api/contacts/{id}`: клиники видят строго свою `organization_id` (чужая клиника → `404`), `topmd_support` получает строго маскированные данные (`Пациент …0134`, `+7 ••• ••• 0134`, `@••••`) только для клиник с `organizations.settings.support_access = true` (иначе `403`).
  - `POST /api/contacts/{id}/reveal`: доступен только `topmd_support`, требует непустой `reason`, возвращает полные ФИО/телефон и синхронно пишет запись `action = 'pii.reveal_phone'` в `audit_logs` (в `slog` пишутся только метаданные без PII).
  - `GET /api/tasks` и `GET /api/tasks/{id}`: клиники видят строго `scope = 'clinic'` своей `organization_id`, `topmd_team` — только `scope = 'internal'`.
  - `GET /api/audit-logs`: доступен `clinic_admin` строго по своей `organization_id`.
- **Подключение и конфигурация:**
  - Обновлены `backend/internal/http/router.go`, `backend/cmd/server/main.go` (`JWT_SECRET`, `COOKIE_SECURE`) и `backend/go.mod`.
  - Обновлена документация `docs/CONTRACTS.md` (матрица ролей RBAC, контракты Auth и `POST /api/contacts/{id}/reveal`).
- **Тесты и проверка (`backend/internal/service/auth_test.go`, `backend/internal/http/security_test.go`):**
  - Добавлены юнит-тесты JWT (подпись, срок, подделка payload, `alg=none`), маскирования PII и fail-closed разбора `support_access`.
  - Добавлены табличные HTTP security-тесты: `rakhat` vs `ndda` (`404`), недоступность `tasks.scope='internal'` для клиник, блокировка при `support_access=false` (`403`), маскирование и синхронная запись в `audit_logs` при `reveal`.
  - Проведено живое QA против `topmd-crm-postgres` + `topmd-crm-valkey` (логины `operator@rakhat.kz`, `operator@ndda.kz`, `team@topmd.kz`, `support@topmd.kz`, `admin@rakhat.kz`, проверка `audit_logs` через `psql` и отсутствие PII/секретов в логах сервера).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-05 — CRM-2 (TOP-6): Миграции PostgreSQL (goose), генерация sqlc и сидер демо-данных
- **Миграция и схема БД:**
  - Создана миграция `backend/migrations/20261205160000_init_schema.sql` (`-- +goose Up` / `-- +goose Down`) со всеми 13 таблицами: v1 (`organizations`, `users`, `projects`, `contacts`, `leads`, `lead_events`, `dialogs`, `messages`, `tasks`, `audit_logs`) и заделом v2 (`kb_items`, `documents`, `automation_rules`), индексами (`idx_leads_org_status`, `idx_leads_dedup`, `idx_lead_events_lead` и др.) и уникальными ограничениями `contacts(organization_id, phone)` / `contacts(organization_id, ig_username)`.
  - `docs/DB_SCHEMA.sql` полностью синхронизирован с фактической миграцией; `backend/sqlc.yaml` переключён на `schema: "migrations"`.
  - В `Makefile` добавлен дефолт `DATABASE_URL`, а также таргеты `make migrate-down` и `make seed`.
- **SQL-запросы и `sqlc` (`backend/internal/db/queries/*.sql` → `backend/internal/db/sqlc/`):**
  - Добавлены CRUD и идемпотентные upsert-запросы: `organizations.sql`, `users.sql`, `projects.sql`, `contacts.sql`, `leads.sql`, `dialogs.sql`, `tasks.sql`, `audit_logs.sql`, `v2_foundation.sql`.
  - Все запросы к доменным таблицам и дочерним таблицам (`lead_events`, `messages`) фильтруются по `organization_id` (0 исключений `-- tenancy:global`).
- **Сидер демо-данных (`backend/internal/seed/`, `backend/cmd/seed/main.go`):**
  - Реализован транзакционный идемпотентный сидер на сгенерированном `sqlc.Querier` (без сырого SQL) с `bcrypt`-хэшированием паролей (`golang.org/x/crypto/bcrypt`) и юнит-тестами (`backend/internal/seed/seed_test.go`).
  - Заливает: 3 организации (`rakhat` с филиалами Жетысу / Тлендиева / Абая — Манаса, `ndda`, `topmd_internal`), 5 пользователей всех ролей, 6 проектов, 12 контактов, 12 заявок (`L-1041`…`L-1025`, активные по `rakhat` = `84 500 ₸`), 14 событий таймлайна, 5 диалогов (включая `@aru_k`), 11 сообщений, 7 задач (`4 clinic` + `3 internal`).
- **Команда миграции и сидера:**
  - `make up && make migrate && make seed`
- **Тестовые логины и роли (демо-пароль по умолчанию: `TopMD2026!`, переопределяется через `SEED_DEMO_PASSWORD`):**
  - `operator@rakhat.kz` — `clinic_operator` (`rakhat`)
  - `admin@rakhat.kz` — `clinic_admin` (`rakhat`)
  - `operator@ndda.kz` — `clinic_operator` (`ndda`)
  - `team@topmd.kz` — `topmd_team` (`topmd_internal`)
  - `support@topmd.kz` — `topmd_support` (`topmd_internal`)
- **Проверка:**
  - `make migrate` → `make migrate-down` → `make migrate` — `0` ошибок.
  - Двойной запуск `make seed` подтвердил идемпотентность (0 дублей, проверено через `psql` в `topmd-crm-postgres`).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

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
