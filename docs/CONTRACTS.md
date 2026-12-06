# TopMD CRM — API & Integration Contracts

> Живой документ. Любой тикет, добавляющий или меняющий HTTP-роуты, события или вебхуки, обязан обновить соответствующий раздел (см. `AGENTS.md`).

## 1. Общие правила API

- **Базовый префикс:** `/api`
- **Формат:** JSON (`Content-Type: application/json`)
- **Аутентификация и контекст:**
  - Сессия передаётся через HttpOnly cookie `topmd_session` (`SameSite=Lax`, `Path=/`, `Secure` в HTTPS / при `COOKIE_SECURE=true`) с fallback на заголовок `Authorization: Bearer <jwt>`.
  - Подпись токена: JWT `HS256` (`sub`, `org_id`, `role`, `tv`, `iat`, `exp`, TTL 24h), секрет `JWT_SECRET`.
  - Auth middleware (`AuthenticateToken`) проверяет подпись/срок JWT **и** актуальное состояние пользователя в БД (`is_active = true`, совпадение `role` и `token_version`), затем кладёт `Principal` (`UserID`, `OrganizationID`, `Role`, `TokenVersion`) в `r.Context()`. При отключении пользователя, смене роли или смене/сбросе пароля все старые сессии мгновенно перестают работать (`401 Unauthorized`). Для ролей клиник поле/параметр `organization_id` от клиента полностью игнорируется.
- **Матрица ролей (RBAC):**

| Роль | Контур (`organization_id`) | Контакты / PII | `POST /api/contacts/:id/reveal` | Заявки (`/api/leads/*`) | Задачи (`tasks.scope`) | `GET /api/audit-logs` |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| `clinic_operator` | Строго свой (`r.Context()`) | Своя клиника, без маскирования | `403 Forbidden` | Полный CRUD + быстрые действия по своей клинике | Только `scope = 'clinic'` своей клиники | `403 Forbidden` |
| `clinic_admin` | Строго свой (`r.Context()`) | Своя клиника, без маскирования | `403 Forbidden` | Полный CRUD + быстрые действия по своей клинике | Только `scope = 'clinic'` своей клиники | Своя клиника (`200 OK`) |
| `topmd_team` | Внутренний (`topmd_internal` + проекты внедрения) | `403 Forbidden` (нет доступа к PII пациентов) | `403 Forbidden` | `403 Forbidden` | Только `scope = 'internal'` | `403 Forbidden` |
| `topmd_support` | Клиники с `organizations.settings.support_access = true` | **Строго PII Masking** (`Пациент …0134`, `+7 ••• ••• 0134`, `@••••`) | `200 OK` при валидном `reason` + синхронная запись в `audit_logs` (`403` при `support_access = false`) | Только чтение (`GET`) с PII Masking и без поиска по PII; мутации → `403 Forbidden` | `403 Forbidden` | `403 Forbidden` |

- **Режим источников (`CRM_SOURCE`):**
  - `fixtures` — локальный режим с демо-данными (`rakhat`, `ndda`) без внешних сетевых вызовов.
  - `http` — реальные внешние адаптеры (требует обязательного `JWT_SECRET`).

---

## 2. HTTP-эндпоинты CRM

> Раздел заполняется по мере реализации тикетов.

| Метод | Путь | Роли | Описание | Статус |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | public | Liveness/Readiness проверка коннекта к PostgreSQL (`sqlc HealthPing`) и Valkey (`Ping`); `200 OK` или `503 Service Unavailable` | implemented (CRM-1) |
| `GET` | `/api/health` | public | Алиас `/healthz` под префиксом `/api` | implemented (CRM-1) |
| `POST` | `/api/auth/login` | public | Проверка `email`/`password` (`bcrypt`), установка HttpOnly cookie `topmd_session` (HS256 JWT), возврат `{"user": {...}}` без `password_hash` | implemented (CRM-3) |
| `POST` | `/api/auth/logout` | public | Сброс HttpOnly cookie `topmd_session` (`MaxAge=-1`) | implemented (CRM-3) |
| `GET` | `/api/auth/me` | any authenticated | Текущий профиль пользователя и организации из БД (`is_active`, `role` и `token_version` проверяются на каждый запрос) + `accessible_organizations` (для фильтра клиник у `topmd_support` / `topmd_team`) | implemented (CRM-3, CRM-18, CRM-23) |
| `POST` | `/api/auth/password` | any authenticated | Смена собственного пароля (`current_password`, `new_password` >= 8 символов): обновляет `password_hash`, сбрасывает `must_change_password`, инкрементирует `token_version` (инвалидируя остальные сессии), пишет `audit_logs` (`auth.change_password`) и перевыпускает cookie `topmd_session` | implemented (CRM-18) |
| `GET` | `/api/auth/action-token` | public | Проверка одноразового токена приглашения/сброса пароля (`?token=...`, поиск по SHA-256 хешу в `user_action_tokens`) без его расходования; возвращает `purpose`, `email`, `full_name`, `organization_name`, `expires_at` (`410 Gone` при просроченном/использованном токене) | implemented (CRM-18) |
| `POST` | `/api/auth/setup-password` | public | Завершение приглашения или сброса пароля по одноразовой ссылке (`{"token", "new_password"}`): атомарно погашает токен, обновляет пароль, инкрементирует `token_version`, пишет `audit_logs` и выдаёт HttpOnly cookie `topmd_session` | implemented (CRM-18) |
| `GET` | `/api/users` | `clinic_admin`, `clinic_operator`, `topmd_team` | Список сотрудников строго своей `organization_id` (без `password_hash`): `clinic_admin` видит всех (активных и отключённых), `clinic_operator` и `topmd_team` — только активных коллег своей организации (для выбора ответственного/исполнителя); `topmd_support` → `403` | implemented (CRM-18) |
| `POST` | `/api/users` | `clinic_admin` | Создание сотрудника своей клиники (`clinic_operator` / `clinic_admin`): режим `temporary_password` (Вариант A, генерация/задание временного пароля) или `invite_link` (Вариант B, одноразовая ссылка `/set-password?token=...` на 24ч), `must_change_password = true`, запись в `audit_logs` (`user.create`) | implemented (CRM-18) |
| `PATCH` | `/api/users/{id}` | `clinic_admin` | Обновление `full_name`, `role` (`clinic_operator`/`clinic_admin`), `is_active` сотрудника своей клиники (`404` для чужой); запрещено отключать/разжаловать себя и последнего активного админа; смена роли/статуса инкрементирует `token_version` и гасит токены; запись в `audit_logs` | implemented (CRM-18) |
| `POST` | `/api/users/{id}/reset-password` | `clinic_admin` | Сброс пароля активного сотрудника своей клиники (`404` для чужой) через `temporary_password` (Вариант A) или `reset_link` (Вариант B, 24ч); мгновенно инкрементирует `token_version` (завершая все активные сессии сотрудника) и пишет `audit_logs` (`user.reset_password`) | implemented (CRM-18) |
| `GET` | `/api/contacts` | `clinic_operator`, `clinic_admin`, `topmd_support` | Список пациентов со счётчиком заявок и поиском `?q=` (имя, телефон в любом формате, Instagram, филиал): для клиник — строго своя `organization_id`; для `topmd_support` — только клиники с `support_access = true` (опц. `?organization_id=rakhat`), PII Masking, поиск только по филиалу | implemented (CRM-3, CRM-17) |
| `GET` | `/api/contacts/{id}` | `clinic_operator`, `clinic_admin`, `topmd_support` | Карточка пациента: контакт + все заявки, диалоги, записи в 1С и история исправлений (`404` для чужой клиники; PII Masking для `topmd_support`) | implemented (CRM-3, CRM-17) |
| `PATCH` | `/api/contacts/{id}` | `clinic_operator`, `clinic_admin` | Исправление имени, телефона, Instagram, языка, филиала; запись в `contact_events` и `audit_logs` (`contact.update`) | implemented (CRM-17) |
| `POST` | `/api/contacts/{id}/reveal` | `topmd_support` | Раскрытие полного ФИО/телефона с обязательным `reason` и синхронной записью в `audit_logs` (`action = 'pii.reveal_phone'`) | implemented (CRM-3) |
| `GET` | `/api/tasks` | `clinic_operator`, `clinic_admin`, `topmd_team` | Список задач с серверной фильтрацией (`?status=all\|open\|done&assignee=me\|none\|<uuid>&q=`) и пагинацией (`?limit=50&offset=0`, макс. `200`), сводкой `counts` (`total`, `open`, `done`, `my_open`, `overdue`), `overdue_count` и `page`; клиники видят строго `scope = 'clinic'` своей `organization_id`; `topmd_team` — только `scope = 'internal'` (всех организаций, опц. `?organization_id=`) | implemented (CRM-3, CRM-9, CRM-23) |
| `GET` | `/api/tasks/{id}` | `clinic_operator`, `clinic_admin`, `topmd_team` | Задача по ID с проверкой `organization_id` и `scope` (`404` при попытке клиники прочитать `internal` или чужую клинику, а `topmd_team` — задачу `clinic`) | implemented (CRM-3, CRM-9) |
| `POST` | `/api/tasks` | `clinic_operator`, `clinic_admin`, `topmd_team` | Создание задачи: клиники — только `scope = 'clinic'` в своей организации (`internal` → `403`); `topmd_team` — только `scope = 'internal'` (`clinic` → `403`), `organization_id` из тела валидируется | implemented (CRM-9) |
| `PATCH` | `/api/tasks/{id}` | `clinic_operator`, `clinic_admin`, `topmd_team` | Частичное обновление `title`, `project_id`, `assignee_id`/`assignee_label`, `due_at` (`null` — снять срок), `is_done`; `scope`, `organization_id`, `lead_id` неизменяемы | implemented (CRM-9) |
| `POST` | `/api/tasks/{id}/toggle` | `clinic_operator`, `clinic_admin`, `topmd_team` | Переключение `is_done` в рамках видимых `organization_id` и `scope` (`404` для чужих, `internal` у клиник и `clinic` у `topmd_team`) | implemented (CRM-9) |
| `DELETE` | `/api/tasks/{id}` | `clinic_operator`, `clinic_admin`, `topmd_team` | Удаление задачи (`204 No Content`): `clinic_admin` — любая `scope = 'clinic'` своей клиники; `clinic_operator` — только **своя** (`assignee_id = currentUser`) в `scope = 'clinic'` своей клиники (чужая/неназначенная → `403`); `topmd_team` — `scope = 'internal'`; `topmd_support` → `403`, чужая клиника / чужой `scope` → `404` | implemented (CRM-20) |
| `GET` | `/api/projects` | `clinic_operator`, `clinic_admin`, `topmd_team` | Карточки проектов внедрения со счётчиками `leads_count`, `active_leads_count`, `open_tasks_count`; клиники — только своя организация и только задачи `scope = 'clinic'` в счётчике; `topmd_team` — все организации (опц. `?organization_id=`), счётчик по `clinic` + `internal` | implemented (CRM-9) |
| `POST` | `/api/projects` | `topmd_team` | Создание проекта внедрения в указанной (валидируемой) организации | implemented (CRM-9) |
| `PATCH` | `/api/projects/{id}` | `topmd_team` | Частичное обновление `name`, `channel`, `state`, `tags`, `current_status`, `next_step` | implemented (CRM-9) |
| `GET` | `/api/analytics/summary` | `clinic_operator`, `clinic_admin`, `topmd_team`, `topmd_support` | KPI «Аналитики» (без PII): клиники — своя организация; `topmd_team` — все (опц. `?organization_id=`); `topmd_support` — только `support_access = true` | implemented (CRM-9) |
| `GET` | `/api/audit-logs` | `clinic_admin` | Просмотр последних записей `audit_logs` строго по своей `organization_id` (опц. `?limit=50`, макс. `200`) | implemented (CRM-3) |
| `GET` | `/api/leads` | `clinic_operator`, `clinic_admin`, `topmd_support` | Список заявок с фильтрами `?channel=all\|voice\|wa\|ig&status=&q=&assignee=me\|none\|<user_id>`, серверной сортировкой `?sort=new\|old\|updated\|amount\|callback`, пагинацией `?limit=50&offset=0` (макс. `200`), полными агрегатами (`total_count`, `in_work_count`, `in_work_amount_kzt`, `by_status`) и `page` (`limit`, `offset`, `total`, `has_more`); для `topmd_support` — PII Masking и только клиники с `support_access = true` | implemented (CRM-4, CRM-19, CRM-23) |
| `GET` | `/api/leads/{id}` | `clinic_operator`, `clinic_admin`, `topmd_support` | Детальная карточка заявки с `contact`, `ai_summary` и отсортированным массивом `timeline` (`lead_events`). `{id}` — UUID **или код заявки** (`L-1041`, регистр не важен) для ссылок `/leads/:code`; код ищется только в своей клинике (для поддержки — в клиниках с `support_access`), чужой/несуществующий → `404` | implemented (CRM-4, CRM-25) |
| `POST` | `/api/leads` | `clinic_operator`, `clinic_admin` | Создание ручной заявки (`lead_type = 'Вручную'`, автокод `L-XXXX`, upsert контакта) с автосклейкой повторов того же контакта за 1 час в активную заявку (`new`/`work`/`cb`) внутри `pgx.Tx` | implemented (CRM-4) |
| `PATCH` | `/api/leads/{id}` | `clinic_operator`, `clinic_admin` | Частичное обновление этапа (`new\|work\|cb\|done\|nocall\|ref`), суммы `amount_kzt`, ответственного (только **активный сотрудник клиники** той же `organization_id`), причины отказа `refusal_reason` (только в этапе `ref`), запроса `need`, `ai_summary`, `external_ref` + запись в `lead_events` (с именами «было → стало») в `pgx.Tx` | implemented (CRM-4, CRM-19) |
| `POST` | `/api/leads/{id}/take` | `clinic_operator`, `clinic_admin` | Быстрое действие «Взять в работу»: `status = 'work'`, `assignee_id = currentUser`, `assignee_label = full_name` + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/done` | `clinic_operator`, `clinic_admin` | Быстрое действие «Записан»: `status = 'done'` (опц. `{note, external_ref, amount_kzt}`) + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/nocall` | `clinic_operator`, `clinic_admin` | Быстрое действие «Не дозвонились»: `status = 'nocall'` (опц. `{note}`) + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/callback` | `clinic_operator`, `clinic_admin` | «Перезвонить в…» (`{"callback_at": RFC 3339, "note"?}`): `status = 'cb'`, `callback_at`, задача клиники «Перезвонить по заявке L-XXXX» ответственному (повторный вызов переносит открытую задачу, а не плодит дубли) + `lead_events` в одной `pgx.Tx` | implemented (CRM-19) |
| `POST` | `/api/leads/{id}/comments` | `clinic_operator`, `clinic_admin` | Комментарий к заявке (`{"text"}`, 1–2000 символов) — событие `Комментарий` в `lead_events` с автором и временем; `201` + `LeadDetailDTO` | implemented (CRM-19) |
| `GET` | `/api/1c/catalog` | `clinic_operator`, `clinic_admin` | Каталог филиалов и врачей 1С **своей клиники** через её `topmd-middlelayer` (опц. `?branch_id=&filial=&specialty=&q=`), таймзона `Asia/Almaty`; `501` если 1С клиники не подключена | implemented (CRM-5, CRM-11) |
| `GET` | `/api/1c/slots` | `clinic_operator`, `clinic_admin` | Свободные слоты врача своей клиники через её `topmd-middlelayer` (`?doctor=<id>&date=YYYY-MM-DD`, таймзона `Asia/Almaty`); `501` если 1С клиники не подключена | implemented (CRM-5, CRM-11) |
| `POST` | `/api/leads/{id}/book` | `clinic_operator`, `clinic_admin` | Запись пациента в 1С своей клиники через её `topmd-middlelayer` с `idempotencyKey` и без авторетрая; запрещена при уже существующем `external_ref` (`409 already_booked`); в `pgx.Tx` сохраняет `external_ref`, ставит `status = 'done'`, пишет `lead_events` (`Запись в 1С`) и `audit_logs` (`lead.book_1c`); `501` если 1С клиники не подключена | implemented (CRM-5, CRM-11, CRM-16) |
| `POST` | `/api/leads/{id}/booking/cancel` | `clinic_operator`, `clinic_admin` | Отмена активной записи в 1С через `topmd-middlelayer` (`POST /api/site/cancel`) со своим `idempotencyKey`; очищает `external_ref`, переводит заявку с `done` на `work` (или указанный `target_status`), пишет `lead_events` (`Отмена записи в 1С`) и `audit_logs` (`lead.cancel_1c`) в `pgx.Tx` | implemented (CRM-16) |
| `POST` | `/api/leads/{id}/booking/reschedule` | `clinic_operator`, `clinic_admin` | Перенос активной записи в 1С: отмена старой + создание новой через `topmd-middlelayer`, каждая со своим `idempotencyKey`; в `pgx.Tx` обновляет `external_ref`, пишет `lead_events` (`Перенос записи в 1С`) и `audit_logs` (`lead.reschedule_1c`). При сбое новой записи после успешной отмены старая отмена фиксируется в БД (`previous_cancelled: true`) | implemented (CRM-16) |
| `POST` | `/api/webhooks/omnichannel` | `X-Webhook-Secret` | Приём входящего сообщения WhatsApp/Instagram или эскалации бота (`state = 'need_operator'`) от `omnichannel_topmd` с Valkey-дедупликацией `event_id` (`SET NX EX 300`), автосклейкой за 1 час, ночным правилом и SSE-пушем | implemented (CRM-7) |
| `POST` | `/api/webhooks/voice` | `X-Webhook-Secret` | Приём завершённого звонка `HubTalk` (транскрипт, ИИ-сводка, длительность, ночной перезвон → задача `scope='clinic'` на 08:00 следующего дня) с Valkey-дедупликацией и SSE-пушем | implemented (CRM-7) |
| `POST` | `/api/webhooks/binotel` | `X-Webhook-Secret` | Приём события исходящего звонка оператора из `Binotel` (запись `Сверка с Binotel` в `lead_events` строго в рамках `organization_id` + SSE `lead.updated`) | implemented (CRM-7) |
| `GET` | `/api/events/stream` | `clinic_operator`, `clinic_admin`, `topmd_support` | Server-Sent Events (SSE) поток из Valkey Pub/Sub с изоляцией по каналу `org:<organization_id>:events` (для `topmd_support` — только `support_access = true` и строго PII Masking) | implemented (CRM-7) |
| `POST` | `/api/dev/simulate-webhook` | fixtures-only | Демо-симулятор входящего вебхука (`omnichannel` / `voice` / `binotel`), доступен **только** при `CRM_SOURCE=fixtures` (в `http` возвращает `404`) | implemented (CRM-7) |
| `GET` | `/api/dialogs` | `clinic_operator`, `clinic_admin`, `topmd_support` | Список диалогов (Открытые линии) с фильтрами `?channel=all\|voice\|wa\|ig&status=&q=`, пагинацией `?limit=50&offset=0` (макс. `200`), полными счётчиками `counts`, `need_operator_count` и `page`; для `topmd_support` — PII Masking и только клиники с `support_access = true` | implemented (CRM-8, CRM-23) |
| `GET` | `/api/dialogs/{id}/messages` | `clinic_operator`, `clinic_admin`, `topmd_support` | Детали диалога и история сообщений (`messages` по `created_at ASC`); `404` для чужой клиники; PII Masking для `topmd_support` | implemented (CRM-8) |
| `POST` | `/api/dialogs/{id}/takeover` | `clinic_operator`, `clinic_admin` | Перехват диалога у AI-бота: вызывает `OmnichannelClient.PauseBot`, переводит статус в `need_operator`, пишет событие `Перехват диалога у бота` в `lead_events` (в `pgx.Tx`) и шлёт SSE `dialog.state_changed` (+ `lead.updated`) | implemented (CRM-8) |
| `POST` | `/api/dialogs/{id}/messages` | `clinic_operator`, `clinic_admin` | Отправка ответа оператора через `OmnichannelClient.SendMessage`, сохранение в `messages` (`sender_type = 'operator'`), обновление `last_message`/`last_message_at` и SSE `dialog.message` (`409` если диалог `closed`) | implemented (CRM-8) |
| `POST` | `/api/dialogs/{id}/release` | `clinic_operator`, `clinic_admin` | Возврат диалога боту (`{"action":"bot"}` → `ResumeBot`, `state = 'bot'`) или закрытие (`{"action":"close"}` → `state = 'closed'`) с записью в `lead_events` и SSE `dialog.state_changed` | implemented (CRM-8) |
| `POST` | `/api/dialogs/{id}/lead` | `clinic_operator`, `clinic_admin` | «Создать заявку» из диалога без заявки (опц. `{"need"}`, по умолчанию — последнее сообщение): заявка на пациента и канал диалога (со склейкой за 1 час), привязка `dialogs.lead_id`; `201`/`200` (`deduplicated`), `409` если у диалога уже есть заявка, `404` для чужой клиники | implemented (CRM-19) |

### 2.1. Контракт Auth API

- **`POST /api/auth/login`**
  - Request: `{"email": "operator@rakhat.kz", "password": "..."}`
  - Response `200 OK` (+ `Set-Cookie: topmd_session=<jwt>; Path=/; HttpOnly; SameSite=Lax`):
    ```json
    {
      "user": {
        "id": "00000000-0000-4000-8000-000000000101",
        "organization_id": "rakhat",
        "organization_name": "Клиника «Рахат»",
        "email": "operator@rakhat.kz",
        "full_name": "Оператор 1 (Айгерим)",
        "role": "clinic_operator",
        "pii_masked": false,
        "must_change_password": false,
        "accessible_organizations": [
          { "id": "rakhat", "name": "Клиника «Рахат»" }
        ]
      }
    }
    ```
  - Errors: `400 Bad Request` (битый JSON), `401 Unauthorized` (неверный логин/пароль или `is_active = false`).
- **`POST /api/auth/password`** (любая авторизованная роль)
  - Request: `{"current_password": "...", "new_password": "..."}` (минимум 8 символов, максимум 72 байта, отличен от текущего).
  - Response `200 OK` (+ обновлённая cookie `topmd_session`): `{"user": UserProfile}`. Остальные старые сессии пользователя мгновенно получают `401`.
  - Errors: `400 Bad Request` (`invalid_current_password`, `password_too_short`, `password_unchanged`), `401 Unauthorized`.
- **`GET /api/auth/action-token?token=<raw>`** (public) и **`POST /api/auth/setup-password`** (public)
  - Вариант B (одноразовая ссылка `/set-password?token=...`, TTL 24 ч, в БД хранится только `SHA-256` хеш токена).
  - `POST /api/auth/setup-password`: Request `{"token": "...", "new_password": "..."}` → Response `200 OK` (+ cookie `topmd_session`) `{"user": UserProfile}`. Повторное использование токена или истёкший срок → `410 Gone` (`code: "token_invalid_or_expired"`).
- **Управление сотрудниками (`/api/users/*`, CRM-18)**
  - `GET /api/users` — `{"items": [StaffUserDTO]}` (`id`, `organization_id`, `email`, `full_name`, `role`, `is_active`, `must_change_password`, `password_updated_at`, `created_at`; `password_hash` никогда не отдаётся).
  - `POST /api/users` (`clinic_admin`) — Request `{"full_name", "email", "role": "clinic_operator"|"clinic_admin", "mode": "temporary_password"|"invite_link", "password"?: "..."}` → `201 Created`: `{"user", "mode", "temporary_password"?, "action_link_path"?, "action_token_expires_at"?}`. Errors: `400` (валидация/недопустимая роль), `403`, `409 Conflict` (`email_exists`).
  - `PATCH /api/users/{id}` (`clinic_admin`) — Request `{"full_name"?, "role"?, "is_active"?}` → `200 OK`: `{"user": StaffUserDTO}`. Защиты: `cannot_deactivate_self`, `cannot_demote_self`, `last_active_admin` (`400`), чужая клиника → `404`.
  - `POST /api/users/{id}/reset-password` (`clinic_admin`) — Request `{"mode": "temporary_password"|"reset_link", "password"?: "..."}` → `200 OK`: `{"user", "mode", "temporary_password"?, "action_link_path"?, "action_token_expires_at"?}`. Отключённый сотрудник → `409 Conflict` (`user_inactive`), чужая клиника → `404`.

### 2.2. Контракт PII Masking & Reveal

- **`POST /api/contacts/{id}/reveal`** (только `topmd_support`)
  - Request:
    ```json
    {
      "reason": "Разбор обращения по звонку L-1041",
      "organization_id": "rakhat"
    }
    ```
    (`reason` — обязательная непустая строка; `organization_id` опционален — если не указан, поиск идёт только среди организаций с `settings.support_access = true`).
  - Response `200 OK`: возвращает раскрытый `contact` (`pii_masked: false`), синхронно записанную строку `audit_log` (`action: "pii.reveal_phone"`, `entity_type: "contact"`, `entity_id: "<contact_uuid>"`, `organization_id`, `user_id`, `created_at`) и `reason`.
  - Errors: `400 Bad Request` (пустой `reason` или невалидный UUID), `403 Forbidden` (роль не `topmd_support` или у клиники отключён `support_access`), `404 Not Found`.

### 2.2.1. Контракт карточки пациента (CRM-17, `/api/contacts/*`)

- **`GET /api/contacts?q=<строка>`** → `200 {"items": [ContactListItem]}`
  - `ContactListItem` = поля контакта (`id`, `organization_id`, `display_name`, `phone`, `ig_username`, `language`, `last_filial`, `pii_masked`, `created_at`) + `leads_count` и `last_lead_at` (`null`, если заявок нет). Сортировка: по последнему обращению, затем по дате создания.
  - Поиск для клиник: `ILIKE` по имени, телефону, Instagram и филиалу; запрос, похожий на телефон (`8 701 555 01 34`, `+7 (701) 555-01-34`, `0134`), сравнивается по цифрам (ведущая `8` → `7`). Для `topmd_support` поиск по ПДн отключён (только филиал), чтобы поиск по номеру не работал как оракул.
- **`GET /api/contacts/{id}`** → `200 ContactDetail`:
  ```json
  {
    "id": "…", "organization_id": "rakhat", "display_name": "Айгуль Нурланова", "phone": "+77015550134",
    "ig_username": null, "language": "ru", "last_filial": "Жетысу", "pii_masked": false, "created_at": "…",
    "leads":    [ LeadDTO, … ],
    "dialogs":  [ { "id": "…", "lead_id": "…", "lead_code": "L-1039", "channel": "wa", "state": "bot", "last_message": "…", "last_message_at": "…" } ],
    "bookings": [ { "id": "…", "lead_id": "…", "lead_code": "L-1039", "action": "lead.book_1c|lead.cancel_1c|lead.reschedule_1c", "kind": "Запись в 1С", "body": "…",
                    "external_ref": "1c-rakhat-…", "previous_external_ref": "…", "doctor_name": "…", "branch_name": "…", "date": "2026-12-07", "time": "10:00", "reason": "…", "created_at": "…" } ],
    "history":  [ { "id": "…", "kind": "contact.update", "actor_id": "…", "actor_name": "Оператор 1 (Айгерим)",
                    "changes": [ { "field": "display_name", "from": "Айгуль Нурланова", "to": "Айгуль Нурланқызы" } ], "created_at": "…" } ]
  }
  ```
  - `bookings` — события `lead_events` всех заявок пациента с `metadata.action` из `lead.book_1c`, `lead.cancel_1c`, `lead.reschedule_1c` (новые первыми). `dialogs` не содержат `external_chat_id`.
  - Для `topmd_support`: контакт и заявки маскируются как в `/api/leads`; тексты (`need`, `ai_summary`, `body`, `last_message`, `reason`) редактируются; в `history` для полей `display_name`, `phone`, `ig_username` (и любых неизвестных полей) `from`/`to` = `null`, `masked: true`.
  - Чужая клиника или несуществующий id → `404`; невалидный UUID → `400`; `topmd_team` → `403`.
- **`PATCH /api/contacts/{id}`** (только `clinic_operator`, `clinic_admin` своей клиники)
  - Request (все поля необязательны; отсутствующее поле не меняется, `""` очищает `phone` / `ig_username` / `last_filial`):
    ```json
    { "display_name": "Айгуль Нурланқызы", "phone": "8 701 555 01 35", "ig_username": "@aigul.n", "language": "kk", "last_filial": "Тлендиева" }
    ```
  - Валидация: имя непустое (пробелы схлопываются, ≤ 120 символов); телефон — 10–15 цифр, только `+ - ( ) .` и пробелы, нормализуется к `+7XXXXXXXXXX`; Instagram — латиница, цифры, `.` и `_`, нормализуется к `@lowercase`; `language` ∈ `ru`, `kk`, `en`; филиал ≤ 120 символов; должен остаться хотя бы один способ связи (телефон или Instagram).
  - В одной транзакции: `SELECT … FOR UPDATE` контакта → `UpdateContact` → строка в `contact_events` (`kind = 'contact.update'`, `changes` = список изменённых полей `{field, from, to}`) → `audit_logs` (`action = 'contact.update'`, `entity_type = 'contact'`). Запрос без фактических изменений ничего не пишет. В логи сервера попадают только id и названия полей, без значений.
  - Response `200 ContactDetail` (как в `GET`).
  - Errors: `400 {"error": "<текст для оператора>", "code": "invalid_contact", "field": "phone"}`; `409 {"error": "Пациент с таким телефоном или Instagram уже есть в базе клиники", "code": "contact_conflict"}` (уникальность `contacts(organization_id, phone|ig_username)`); `403` (`topmd_support`, `topmd_team`); `404` (чужая клиника / не найден).
- **Прежние имена и PII Masking:** после исправления имени старые тексты (таймлайн, ИИ-сводка, сообщения диалогов) всё ещё содержат прежнее имя. Поэтому для `topmd_support` прежние имена из `contact_events` (`ListContactPreviousNamesByOrg`) маскируются так же, как текущее, в `GET /api/leads`, `GET /api/leads/{id}`, `GET /api/dialogs`, `GET /api/dialogs/{id}/messages` и карточке пациента.

### 2.3. Контракт Leads API (`/api/leads/*`)

- **`GET /api/leads?channel=all|voice|wa|ig&status=&q=&assignee=&sort=new|old|updated|amount|callback&limit=50&offset=0`**
  - Для `clinic_operator` / `clinic_admin` параметр `organization_id` игнорируется, поиск `q` идёт по `code`, `need`, `ai_summary`, `contact.display_name`, `contact.phone`, `contact.ig_username`.
  - Для `topmd_support` допускается `?organization_id=<org>` (только с `support_access = true`, иначе `403`), контакты возвращаются в режиме PII Masking (`pii_masked: true`), а поиск `q` ограничен не-PII полями (`code`, `need`, `ai_summary`).
  - Пагинация: `limit` по умолчанию `50` (`1..200`), `offset >= 0` (по умолчанию `0`); `aggregates` считаются в SQL по всей отфильтрованной выборке независимо от текущей страницы.
  - Response `200 OK`:
    ```json
    {
      "items": [
        {
          "id": "00000000-0000-4000-8000-000000000401",
          "code": "L-1041",
          "organization_id": "rakhat",
          "project_id": "00000000-0000-4000-8000-000000000201",
          "contact_id": "00000000-0000-4000-8000-000000000301",
          "channel": "voice",
          "lead_type": "Ночной перезвон",
          "status": "new",
          "need": "Приём терапевта и ОАК утром (филиал Жетысу)",
          "ai_summary": "Пациентка звонила в 22:40...",
          "amount_kzt": 15000,
          "assignee_label": "Бот",
          "contact": {
            "id": "00000000-0000-4000-8000-000000000301",
            "organization_id": "rakhat",
            "display_name": "Айгуль Нурланова",
            "phone": "+77015550134",
            "ig_username": null,
            "language": "ru",
            "last_filial": "Жетысу",
            "pii_masked": false,
            "created_at": "2026-12-05T16:33:35Z"
          },
          "created_at": "2026-12-05T15:48:35Z",
          "updated_at": "2026-12-05T15:48:35Z"
        }
      ],
      "aggregates": {
        "total_count": 10,
        "in_work_count": 7,
        "in_work_amount_kzt": 84500,
        "by_status": {
          "new": { "count": 3, "amount_kzt": 37500 },
          "work": { "count": 2, "amount_kzt": 32000 },
          "cb": { "count": 2, "amount_kzt": 15000 },
          "done": { "count": 1, "amount_kzt": 22000 },
          "nocall": { "count": 1, "amount_kzt": 8500 },
          "ref": { "count": 1, "amount_kzt": 0 }
        }
      },
      "page": {
        "limit": 50,
        "offset": 0,
        "total": 10,
        "has_more": false
      }
    }
    ```
  - Errors: `400 Bad Request` (невалидный `channel`/`status`/`assignee`/`sort`/`limit`/`offset`), `401 Unauthorized`, `403 Forbidden`.

- **`GET /api/leads/{id}`**
  - `{id}` — UUID заявки или её код (`L-1041`, `l-1041`). Код уникален только внутри организации, поэтому поиск по коду всегда ограничен `organization_id` пользователя (`topmd_support` — клиниками с `support_access = true` либо `?organization_id=`). Заявка другой клиники и несуществующий код → `404 not found`, как и для UUID. Остальные методы `/api/leads/{id}/*` принимают только UUID.
  - Response `200 OK`: поля заявки (`LeadDTO`) + отсортированный по `created_at ASC` массив `timeline`:
    ```json
    {
      "id": "00000000-0000-4000-8000-000000000401",
      "code": "L-1041",
      "status": "new",
      "contact": { "...": "..." },
      "timeline": [
        {
          "id": "...",
          "lead_id": "00000000-0000-4000-8000-000000000401",
          "actor_type": "bot",
          "kind": "Звонок голосового агента",
          "body": "...",
          "metadata": {},
          "created_at": "2026-12-05T15:48:35Z"
        }
      ]
    }
    ```
  - Errors: `400 Bad Request` (невалидный UUID), `403 Forbidden`, `404 Not Found` (включая попытку прочитать чужую клинику).

- **`POST /api/leads`** (только `clinic_operator`, `clinic_admin`)
  - Request:
    ```json
    {
      "display_name": "Асель Кайратова",
      "phone": "+7 (707) 888-99-00",
      "channel": "wa",
      "need": "УЗИ щитовидной железы",
      "amount_kzt": 11000
    }
    ```
    Также опционально принимаются `contact_id`, `ig_username`, `language`, `last_filial`, `project_id`, `lead_type` (по умолчанию `"Вручную"`), `status` (по умолчанию `"new"`), `ai_summary`, `external_ref`. Поле `organization_id` клиента игнорируется.
  - Поведение и автосклейка (в одной `pgx.Tx`):
    - Телефон нормализуется к формату `+7XXXXXXXXXX` (Instagram-ник — к `@lowercase`), выполняется upsert контакта в `contacts`.
    - Если у того же `contact_id` в той же `organization_id` есть активная заявка (`new`, `work`, `cb`), созданная менее 60 минут назад — новая карточка **не создаётся**, обновляется `updated_at`, дописывается событие `"Повторное обращение (склейка)"` в `lead_events`, возвращается `200 OK` с `"deduplicated": true`.
    - Иначе генерируется следующий код `L-XXXX`, создаётся заявка и стартовое событие `"Создание заявки"`, возвращается `201 Created` с `"deduplicated": false`.
  - Errors: `400 Bad Request`, `403 Forbidden`, `404 Not Found` (если передан несуществующий `contact_id`).

- **`PATCH /api/leads/{id}`** (только `clinic_operator`, `clinic_admin`)
  - Request (любой непустой набор полей):
    ```json
    {
      "status": "cb",
      "amount_kzt": 16000,
      "assignee_id": "00000000-0000-4000-8000-000000000101",
      "need": "УЗИ + анализы"
    }
    ```
  - Валидирует, что `assignee_id` — **активный сотрудник клиники** (`clinic_operator` / `clinic_admin`) той же `organization_id` (`""` снимает ответственного), обновляет заявку и пишет событие в `lead_events` в одной `pgx.Tx`. В событии назначения — имена «было → стало» (`Ответственный: Айгерим → Администратор`), в `metadata` — `from_assignee_*` / `assignee_*`.
  - `refusal_reason` (CRM-19): `spam` | `duplicate` | `changed_mind` | `other` (`""` — снять). Допустим только вместе с `status = 'ref'` или для заявки уже в `ref`, иначе `400`. При выходе из `ref` причина обнуляется, при выходе из `cb` — `callback_at` (это делает SQL `UpdateLead` / `UpdateLeadStatus`, поэтому правило работает для всех путей смены этапа, включая быстрые действия и 1С).
  - Response `200 OK`: `LeadDetailDTO` с обновлённым `timeline`.
  - Errors: `400 Bad Request`, `403 Forbidden`, `404 Not Found`.

- **CRM-19: поля `LeadDTO` и `LeadEventDTO`**
  - `LeadDTO.callback_at` (`string | null`, RFC 3339 UTC) и `LeadDTO.refusal_reason` (`string | null`).
  - `LeadEventDTO.actor_name` — имя сотрудника-автора события (`LEFT JOIN users` в рамках той же организации); пусто для бота/системы. UI показывает его вместо «Оператор». Имена сотрудников — не ПДн пациента и не маскируются для `topmd_support`.
  - `DialogMessageDTO.sender_name` — имя оператора для `sender_type = 'operator'` (в `GET /api/dialogs/{id}/messages` и ответе `POST /api/dialogs/{id}/messages`).

- **`GET /api/leads?assignee=`** (CRM-19): `me` — заявки текущего пользователя, `none` — без ответственного, `<user_id>` — конкретного сотрудника; неверное значение → `400`. Сочетается со `status=`, например «Мои → Перезвон»: `?assignee=me&status=cb`. Сортировка списка (новые / старые / изменённые / сумма / время перезвона) выполняется на клиенте.

- **`POST /api/leads/{id}/callback`** (только `clinic_operator`, `clinic_admin`)
  - Request: `{"callback_at": "2026-12-07T10:00:00Z", "note": "просила после обеда"}`. Время — в будущем (допуск 5 минут) и не дальше 180 дней, иначе `400`.
  - В одной `pgx.Tx`: `status = 'cb'`, `callback_at`; если ответственного нет — им становится текущий пользователь; задача `tasks` (`scope = 'clinic'`, `lead_id`, `due_at = callback_at`, исполнитель = ответственный, заголовок без ПДн: «Перезвонить по заявке L-1041»). Открытая задача с тем же заголовком переносится (`RescheduleOpenLeadTask`), а не дублируется. Событие `Перезвон` в `lead_events` (`metadata.action = 'lead.callback'`).
  - Заявка с активной записью в 1С (`done` + `external_ref`) → `400`: сначала отмена записи.
  - Response `200 OK`: `LeadDetailDTO`. Errors: `400`, `403` (`topmd_support`), `404` (чужая клиника).

- **`POST /api/leads/{id}/comments`** (только `clinic_operator`, `clinic_admin`)
  - Request: `{"text": "Пациентка просит женщину-врача"}` (после `trim` 1–2000 символов).
  - Пишет событие `Комментарий` (`metadata.action = 'lead.comment'`) и обновляет `updated_at`. Текст комментария в логи не попадает. Для `topmd_support` тексты таймлайна, как и раньше, проходят PII-редактирование.
  - Response `201 Created`: `LeadDetailDTO`. Errors: `400`, `403`, `404`.

- **`POST /api/dialogs/{id}/lead`** (только `clinic_operator`, `clinic_admin`)
  - Request (опционально): `{"need": "..."}`; по умолчанию `need` = последнее сообщение диалога.
  - Создаёт заявку через обычный `POST /api/leads`-путь (`contact_id` и `channel` диалога, склейка повторов за 1 час), затем привязывает `dialogs.lead_id` только если он пуст (`LinkDialogLead`) и пишет событие `Связь с диалогом`.
  - Response `201 Created` / `200 OK` (`deduplicated: true`): `CreateLeadResult`. Errors: `404` (чужая клиника), `409` (у диалога уже есть заявка).

- **Быстрые действия** (только `clinic_operator`, `clinic_admin`, в `pgx.Tx` + запись в `lead_events`):
  - `POST /api/leads/{id}/take` — переводит в `status = 'work'`, назначает `assignee_id` / `assignee_label` текущего пользователя.
  - `POST /api/leads/{id}/done` — переводит в `status = 'done'` (опц. тело `{"note": "...", "external_ref": "...", "amount_kzt": 15000}`).
  - `POST /api/leads/{id}/nocall` — переводит в `status = 'nocall'` (опц. тело `{"note": "..."}`).
  - Response `200 OK`: `LeadDetailDTO` с обновлённым `timeline`.

### 2.4. Контракт 1С-записи (`/api/1c/*`, `POST /api/leads/{id}/book`)

- **`GET /api/1c/catalog?branch_id=&filial=&specialty=&q=`** (только `clinic_operator`, `clinic_admin`)
  - Возвращает `{"branches": [...], "doctors": [...], "timezone": "Asia/Almaty", "source": "fixtures"|"http"}`.
- **`GET /api/1c/slots?doctor=<id>&date=YYYY-MM-DD`** (только `clinic_operator`, `clinic_admin`; принимаются также алиасы `doctor_id`/`doctorId`, при пустой `date` берётся текущая дата в `Asia/Almaty`)
  - Возвращает `{"doctor_id", "doctor_name", "branch_id", "branch_name", "date", "timezone": "Asia/Almaty", "slots": [{"start": "09:00", "end": "09:30", "datetime": "...+05:00", "available": true}]}`.
- **Маршрутизация по клинике (CRM-11):** все три эндпоинта выбирают клиент `topmd-middlelayer` строго по `organization_id` авторизованного пользователя (`ClientRegistry.ClientForOrg`). `organization_id` из запроса не принимается; общего клиента «по умолчанию» нет.
- **`POST /api/leads/{id}/book`** (только `clinic_operator`, `clinic_admin`, строгая изоляция по `organization_id` из контекста)
  - Request:
    ```json
    {
      "doctor_id": "doc-therapist-01",
      "date": "2026-12-06",
      "time": "10:00",
      "comment": "Утренний приём терапевта",
      "amount_kzt": 15000
    }
    ```
    (`patient_name`, `phone`, `branch_id`, `service_name`, `amount_kzt` опциональны — телефон и ФИО берутся из контакта заявки; поддерживаются алиасы `doctor`, `slot`).
  - Поведение:
    - Проверяет отсутствие активной записи в 1С (`external_ref` должен быть пуст, иначе `409 Conflict`, `code: "already_booked"`, без обращения к `topmd-middlelayer`).
    - Генерирует детерминированный `idempotencyKey` (`crm:<org_id>:<lead_id>:<doctor_id>:<date>:<time>`) и гарантирует маркеры комментария `Запись через CRM` и `Booked via TopMDHealth`.
    - Выполняет **ровно один** вызов `MiddlelayerClient.Book` (автоматический ретрай при таймауте/обрыве запрещён).
    - При успехе в одной `pgx.Tx` обновляет заявку (`status = 'done'`, `external_ref = appointmentId`), добавляет событие `"Запись в 1С"` в `lead_events` и пишет `action = 'lead.book_1c'` в `audit_logs`.
  - Response `200 OK`: `{"lead": LeadDetailDTO, "booking": BookResponse, "audit_log": AuditLogDTO}`.
- **`POST /api/leads/{id}/booking/cancel`** (только `clinic_operator`, `clinic_admin`, строгая изоляция по `organization_id` из контекста)
  - Request (опционально): `{"reason": "Ошибочно выбрали время", "target_status": "work"}` (`target_status` опционален: `new|work|cb|nocall|ref`, `done` запрещён → `400`; по умолчанию при текущем `done` переводит в `work`, иначе оставляет текущий статус).
  - Поведение:
    - Проверяет наличие активного `external_ref` (иначе `409 Conflict`, `code: "no_active_booking"`, 0 вызовов в 1С).
    - Вызывает `MiddlelayerClient.Cancel` (`POST /api/site/cancel`) с детерминированным `idempotencyKey` (`crm:<org_id>:<lead_id>:cancel:<external_ref>`).
    - При успехе в одной `pgx.Tx` очищает `external_ref = NULL`, обновляет `status`, пишет событие `"Отмена записи в 1С"` в `lead_events` и `action = 'lead.cancel_1c'` в `audit_logs`, шлёт SSE `lead.updated`.
  - Response `200 OK`: `{"lead": LeadDetailDTO, "cancellation": CancelResponse, "cancelled_external_ref": "...", "audit_log": AuditLogDTO}`.
- **`POST /api/leads/{id}/booking/reschedule`** (только `clinic_operator`, `clinic_admin`, строгая изоляция по `organization_id` из контекста)
  - Request: поля как в `POST /api/leads/{id}/book` + опциональное поле `"reason": "Пациент попросил другое время"`.
  - Поведение:
    - Валидирует входные параметры и наличие активного `external_ref` (иначе `400` / `409 no_active_booking`, 0 вызовов в 1С).
    - Выполняет два шага через `topmd-middlelayer` с **разными** `idempotencyKey`:
      1. `Cancel` старой записи (`crm:<org_id>:<lead_id>:cancel:<old_external_ref>`).
      2. `Book` новой записи (`crm:<org_id>:<lead_id>:rebook:<old_external_ref>:<doctor_id>:<date>:<time>`, ровно 1 попытка без авторетрая).
    - Если оба шага успешны: в одной `pgx.Tx` обновляет `external_ref` и `status = 'done'`, пишет событие `"Перенос записи в 1С"` в `lead_events` и `action = 'lead.reschedule_1c'` в `audit_logs`, шлёт SSE `lead.updated`.
    - Если отмена прошла, а новая запись не удалась (`409`/`503`/`504`): в `pgx.Tx` фиксирует факт отмены (`external_ref = NULL`, `done → work`, событие `"Отмена записи в 1С"`, аудит `lead.cancel_1c`) и возвращает ошибку с `"previous_cancelled": true` и `"cancelled_external_ref"`.
  - Response `200 OK`: `{"lead": LeadDetailDTO, "cancellation": CancelResponse, "booking": BookResponse, "previous_external_ref": "...", "audit_log": AuditLogDTO}`.
  - Маппинг ошибок:
    - `400 Bad Request` — ошибка валидации CRM или `topmd-middlelayer` (`code: "validation_error" | "doctor_not_found" | ...`).
    - `403 Forbidden` — роль не `clinic_operator`/`clinic_admin`.
    - `404 Not Found` — заявка не найдена или принадлежит чужой клинике.
    - `501 Not Implemented` — у клиники пользователя не подключена 1С (`code: "integration_not_configured"`, `retry_allowed: false`); запрос не уходит ни в один `topmd-middlelayer`. Тот же ответ у `GET /api/1c/catalog` и `GET /api/1c/slots`.
    - `409 Conflict` — повторная запись при активном `external_ref` (`code: "already_booked"`), отмена/перенос без активной записи (`code: "no_active_booking"`), либо бизнес-отказ 1С (HTTP `200` + `ok: false`, например `"время заняли"`, `retry_allowed: false`).
    - `503 Service Unavailable` — 1С недоступна или прогрев кэша (`warming: true`, `code: "warming"`, `retry_allowed: true`).
    - `504 Gateway Timeout` — таймаут/обрыв при `Book`, исход неопределён (`code: "book_timeout_uncertain"`, `retry_allowed: false`).

### 2.5. Контракт Dialogs API (`/api/dialogs/*`)

- **`GET /api/dialogs?channel=all|voice|wa|ig&status=all|bot|need_operator|night_callback|closed_by_bot|closed&q=&limit=50&offset=0`**
  - Для `clinic_operator`/`clinic_admin` `organization_id` берётся строго из JWT (query-параметр игнорируется).
  - Для `topmd_support` допускается `?organization_id=<org>` (только `support_access = true`, иначе `403`); контакты, `external_chat_id` (`<channel>:••••`), `last_message` и `lead_need` маскируются (`pii_masked: true`), поиск `q` ограничен не-PII полями.
  - Пагинация: `limit` по умолчанию `50` (`1..200`), `offset >= 0`; `counts` и `need_operator_count` считаются по всей отфильтрованной выборке без пагинации.
  - `topmd_team` → `403 Forbidden`.
  - Response `200 OK`:
    ```json
    {
      "items": [
        {
          "id": "00000000-0000-4000-8000-000000000601",
          "organization_id": "rakhat",
          "contact_id": "00000000-0000-4000-8000-000000000303",
          "lead_id": "00000000-0000-4000-8000-000000000403",
          "lead_code": "L-1039",
          "lead_status": "new",
          "lead_need": "Консультация дерматолога в субботу (Абая — Манаса)",
          "channel": "ig",
          "external_chat_id": "ig:@aru_k",
          "state": "bot",
          "last_message": "Давайте на 11:30, пожалуйста.",
          "last_message_at": "2026-12-06T08:10:00Z",
          "contact": { "...": "ContactDTO" }
        }
      ],
      "counts": {
        "total": 4,
        "bot": 1,
        "need_operator": 1,
        "night_callback": 1,
        "closed_by_bot": 1,
        "closed": 0
      },
      "need_operator_count": 1,
      "page": {
        "limit": 50,
        "offset": 0,
        "total": 4,
        "has_more": false
      }
    }
    ```

- **`GET /api/dialogs/{id}/messages`**
  - Response `200 OK`: `{"dialog": DialogItemDTO, "messages": [{"id", "dialog_id", "sender_type": "patient"|"bot"|"operator", "sender_id", "body", "created_at"}]}`.
  - Errors: `400 Bad Request` (невалидный UUID), `403 Forbidden`, `404 Not Found` (включая чужую клинику).

- **`POST /api/dialogs/{id}/takeover`** (только `clinic_operator`, `clinic_admin`)
  - Request (опционально): `{"reason": "Оператор подключился из CRM"}`.
  - Поведение: вызывает `OmnichannelClient.PauseBot` до транзакции БД, затем в одной `pgx.Tx` переводит `dialogs.state = 'need_operator'`, обновляет `leads.updated_at` и пишет событие `Перехват диалога у бота` в `lead_events`, после коммита шлёт SSE `dialog.state_changed` (и `lead.updated`).
  - Response `200 OK`: `{"dialog": DialogItemDTO, "previous_state": "bot", "bot_paused": true, "paused_at": "..."}`.

- **`POST /api/dialogs/{id}/messages`** (только `clinic_operator`, `clinic_admin`)
  - Request: `{"body": "Здравствуйте! Записали вас на субботу в 11:30."}` (также принимается алиас `text`, 1…4000 символов).
  - Поведение: проверяет что диалог не `closed` (иначе `409 Conflict`, `code: "dialog_closed"`), отправляет сообщение через `OmnichannelClient.SendMessage`, затем в `pgx.Tx` сохраняет в `messages` (`sender_type = 'operator'`), обновляет `dialogs.last_message`/`last_message_at` и шлёт SSE `dialog.message`.
  - Response `201 Created`: `{"dialog": DialogItemDTO, "message": DialogMessageDTO, "external_message_id": "..."}`.

- **`POST /api/dialogs/{id}/release`** (только `clinic_operator`, `clinic_admin`)
  - Request (опционально): `{"action": "bot" | "close", "reason": "..."}` (по умолчанию `"close"`).
  - Поведение: при `action = "bot"` вызывает `OmnichannelClient.ResumeBot` и переводит в `state = 'bot'`; при `action = "close"` переводит в `state = 'closed'`. В одной `pgx.Tx` обновляет статус и пишет событие `Возврат диалога боту` / `Закрытие диалога` в `lead_events`, затем шлёт SSE `dialog.state_changed`.
  - Response `200 OK`: `{"dialog": DialogItemDTO, "previous_state": "need_operator", "action": "bot", "bot_paused": false}`.

### 2.6. Контракт Задач, Проектов и Аналитики (CRM-9)

- **Видимость задач** (`organization_id` всегда из контекста, кроме валидируемого `organization_id` у `topmd_team`):

| Роль | Чтение | Создание | `PATCH` / `toggle` | `DELETE` |
| :--- | :--- | :--- | :--- | :--- |
| `clinic_operator` | `scope = 'clinic'` своей организации | только `scope = 'clinic'` своей организации; `project_id`, `lead_id`, `assignee_id` проверяются в той же организации | только видимые задачи, иначе `404` | только **своя** (`assignee_id = currentUser`) в `scope = 'clinic'` (`204`), чужая/неназначенная → `403`, другая клиника/`internal` → `404` |
| `clinic_admin` | `scope = 'clinic'` своей организации | только `scope = 'clinic'` своей организации; `project_id`, `lead_id`, `assignee_id` проверяются в той же организации | только видимые задачи, иначе `404` | только `scope = 'clinic'` своей организации (`204`), иначе `404` |
| `topmd_team` | только `scope = 'internal'` всех организаций (правило CRM-3) | только `scope = 'internal'` (`clinic` → `403`); `organization_id` по умолчанию `topmd_internal`; `lead_id` → `403` | только видимые задачи, задачи `clinic` → `404` | только `scope = 'internal'` (`204`), задачи `clinic` → `404` |
| `topmd_support` | `403` | `403` | `403` | `403` |

- **Нагрузка клиник для `topmd_team`** видна только агрегатами: `open_tasks_count` в `GET /api/projects` (по `clinic` + `internal`) и KPI в `GET /api/analytics/summary`. Строки задач `scope = 'clinic'` (названия, ответственные, сроки) команде не отдаются.

- **`GET /api/tasks?status=all|open|done&assignee=me|none|<uuid>&q=&limit=50&offset=0[&organization_id=]`**
  - Response `200 OK`: `{"items": [TaskDTO], "counts": {"total", "open", "done", "my_open", "overdue"}, "overdue_count": number, "page": {"limit", "offset", "total", "has_more"}}`.
  - `counts` и `overdue_count` считаются по всем видимым задачам пользователя (независимо от страницы и фильтра), а `page.total` — по текущим фильтрам (`status`, `assignee`, `q`). Некорректные `status`/`assignee`/`limit`/`offset` → `400 Bad Request`.

- **`POST /api/tasks`**
  - Request: `{"title": "Перезвонить по L-1041", "scope": "clinic", "organization_id": "rakhat", "project_id": "<uuid>", "lead_id": "<uuid>", "assignee_id": "<uuid>", "assignee_label": "Оператор 2", "due_at": "2026-12-07T09:00:00+05:00"}` (обязателен только `title`; `organization_id` учитывается только для `topmd_team`).
  - Ответственный: `assignee_id` должен быть активным пользователем организации задачи (для `topmd_team` — также своей организации); без `assignee_id` и `assignee_label` ответственным становится текущий пользователь.
  - Response `201 Created`: `TaskDTO` (`id`, `organization_id`, `project_id`, `project_name`, `lead_id`, `lead_code`, `scope`, `title`, `assignee_id`, `assignee_label`, `due_at`, `is_done`, `created_at`).
  - Errors: `400` (пустой/длинный `title`, невалидный `due_at`, проект/заявка/ответственный не из организации задачи, неизвестная организация), `403` (клиника создаёт `internal`, `topmd_team` создаёт `clinic` или передаёт `lead_id`, `topmd_support`).
- **`PATCH /api/tasks/{id}`** — Request (все поля опциональны): `{"title": "...", "project_id": "", "assignee_id": "", "assignee_label": "...", "due_at": null, "is_done": true}`. Пустая строка в `project_id` / `assignee_id` снимает привязку, `due_at: null` или `""` снимает срок. Response `200 OK`: `TaskDTO`.
- **`POST /api/tasks/{id}/toggle`** — без тела, Response `200 OK`: `TaskDTO` с инвертированным `is_done`.
- **`DELETE /api/tasks/{id}`** (`clinic_operator`, `clinic_admin`, `topmd_team`) — безвозвратное удаление задачи в рамках видимых `organization_id` и `scope`; `clinic_operator` может удалить только задачу, назначенную на него (`assignee_id = currentUser`, иначе `403`). Response `204 No Content`, чужая клиника или чужой `scope` → `404`, `topmd_support` → `403`.
- **`GET /api/projects`** — Response `200 OK`: `{"items": [ProjectDTO]}`, где `ProjectDTO` = `id`, `organization_id`, `organization_name`, `name`, `channel` (`voice|wa|ig|analytics|internal`), `state` (`prod|test|pilot|dev`), `tags[]`, `current_status`, `next_step`, `leads_count`, `active_leads_count` (`new|work|cb`), `open_tasks_count` (`is_done = false`, для клиник — только `scope = 'clinic'`), `created_at`. Сортировка: `prod` → `test` → `pilot` → `dev`, затем по имени.
- **`POST /api/projects`** (`topmd_team`) — Request: `{"organization_id": "ndda", "name": "Instagram NDDA", "channel": "ig", "state": "dev", "tags": ["Instagram"], "current_status": "...", "next_step": "..."}` (`name`, `channel` обязательны; `state` по умолчанию `dev`; теги очищаются от пустых и дублей). Response `201 Created`: `ProjectDTO`.
- **`PATCH /api/projects/{id}`** (`topmd_team`) — частичное обновление тех же полей, Response `200 OK`: `ProjectDTO`; `404` если проект не найден.
- **`GET /api/analytics/summary[?organization_id=]`** — Response `200 OK`:
    ```json
    {
      "organization_ids": ["rakhat"],
      "total_leads": 12,
      "done_count": 3,
      "done_percent": 25,
      "night_callbacks": 4,
      "night_callbacks_waiting": 2,
      "in_work_count": 6,
      "in_work_amount_kzt": 84500,
      "by_status": [{"key": "new", "label": "Новая", "count": 3, "amount_kzt": 30000}],
      "by_channel": [{"key": "voice", "label": "Голос", "count": 6, "amount_kzt": 0}],
      "generated_at": "2026-12-06T04:00:00Z"
    }
    ```
  - Формулы (как в прототипе `112.html`): `done_percent = round(done / max(total, 1) × 100)`; `night_callbacks` — заявки `lead_type = 'Ночной перезвон'`, `night_callbacks_waiting` — из них в `new|cb`; `in_work_*` — `new|work|cb`. `by_status` всегда содержит 6 этапов канбана, `by_channel` — `voice`, `wa`, `ig`.
  - Каждый SQL-агрегат считается строго по одной `organization_id`; сводка по нескольким организациям собирается в сервисе. `?organization_id` у клиник игнорируется; у `topmd_team` неизвестная организация → `404`; у `topmd_support` организация без `support_access` → `403`.
  - Фронтенд перезапрашивает сводку на каждое SSE-событие `lead.*` / `dialog.*` (`realtimeTick`), поэтому KPI пересчитываются без перезагрузки страницы.

---

### 2.7. Адреса страниц фронтенда (CRM-25)

SPA-роутер (`frontend/src/lib/router.ts`, `history.pushState`, без сторонних библиотек) понимает пути вида `/<раздел>/<параметр>...?query`. Сервер отдаёт `index.html` на любой путь (`spaFileServer`).

| Адрес | Что открывается |
| :--- | :--- |
| `/leads` | Заявки. Query: `view=list` (по умолчанию канбан), `channel=voice\|wa\|ig`, `org=<organization_id>` (только `topmd_support`); CRM-19: `stage=new\|work\|cb\|done\|nocall\|ref`, `assignee=me\|none\|<user_id>` (только клиники), `sort=old\|updated\|amount\|callback` (по умолчанию — сначала новые) |
| `/leads/:code` | Заявки + карточка заявки `:code` (`L-1041`); те же query. Чужая или несуществующая заявка → «Заявка не найдена» |
| `/contacts` | Контакты (CRM-17): список пациентов; фильтр — строка поиска в шапке (на этом разделе она ищет на месте, без перехода в «Заявки») |
| `/contacts/:id` | Карточка пациента по UUID контакта: заявки (клик → `/leads/:code`), записи в 1С, диалоги, история исправлений, форма «Исправить данные». Query `org=<organization_id>` — только `topmd_support`. Чужой или несуществующий пациент → «Пациент не найден». Из карточки заявки ведёт кнопка «Карточка пациента» |
| `/login?next=<путь>` | Вход; после входа возврат на `next` (только относительные пути приложения, не `//…` и не внешние адреса) |

Открытие и закрытие карточки добавляют запись в историю браузера (работают «назад»/«вперёд»); смена вида и фильтров заменяет текущую запись. Следующие разделы добавляют свои вложенные пути (например, `/tasks/:id`) через `params` из `useAppRouter()`.

## 3. Внешние интеграции (исходящие)

### 3.1. 1С через `topmd-middlelayer`
- **Прямые вызовы 1С запрещены:** вся работа с 1С идёт строго через `MiddlelayerClient` (`backend/internal/adapters/middlelayer/`).
- **Мультитенантная маршрутизация (CRM-11):** `BookingService` получает `middlelayer.ClientRegistry` и для каждого вызова резолвит клиент через `ClientForOrg(principal.OrganizationID)`. Сначала проверяется роль (`403`), затем наличие интеграции: клиника без 1С получает `ErrIntegrationNotConfigured` → `501` (fail-closed, без проксирования в чужой `MIDDLEWARE_URL`).
- **Режимы (`CRM_SOURCE`):**
  - `fixtures` (`NewFixturesRegistry`) — отдельный in-memory `FixturesClient` на каждую клинику со своим каталогом, пулом слотов, `idempotencyKey` и записями:
    - `rakhat` — филиалы «Жетысу», «Тлендиева», «Абая — Манаса», врачи `doc-*`, `external_ref` вида `1c-rakhat-YYYYMMDD-N`;
    - `ndda` — «NDDA — Основной корпус», «NDDA — Диагностика», врачи `ndda-doc-*`, `external_ref` вида `1c-ndda-YYYYMMDD-N`.
    ID врачей и филиалов не пересекаются: врач чужой клиники → `400 doctor_not_found`. `Book` с `organizationId`, не совпадающим с клиникой клиента, отклоняется (`400 organization_mismatch`).
  - `http` (`NewHTTPRegistryFromEnv`) — отдельный `HTTPClient` на каждую клинику:
    - `MIDDLEWARE_URL_<ORG>` + `SITE_API_KEY_<ORG>`, где `<ORG>` — `organization_id` в верхнем регистре (`rakhat` → `RAKHAT`, `topmd_internal` → `TOPMD_INTERNAL`); `organization_id` должен состоять из `[a-z0-9_]`.
    - Старая пара `MIDDLEWARE_URL` + `SITE_API_KEY` допускается только вместе с `MIDDLEWARE_DEFAULT_ORG=<org_id>` и обслуживает ровно эту клинику.
    - Ошибка конфигурации останавливает запуск сервера: нет ключа к адресу, некорректный URL, `MIDDLEWARE_URL` без `MIDDLEWARE_DEFAULT_ORG`, одна клиника задана дважды, суффикс не из `[A-Z0-9_]`. В тексте ошибки только имена переменных, без значений.
    - Если ни одна клиника не настроена, сервер стартует с предупреждением, и все клиники получают `501`.
- **Базовый путь:** `/api/site/*`
  - `GET /api/site/catalog` (`GetCatalog`)
  - `GET /api/site/availability` (`GetAvailability`)
  - `GET /api/site/slots?doctorId=&date=` (`GetSlots`)
  - `POST /api/site/book` (`Book`)
  - `POST /api/site/cancel` (`Cancel`)
  - `GET /api/site/appointments?phone=` (`GetAppointments`)
- **Заголовки и безопасность:**
  - `X-Site-Key` из env `SITE_API_KEY_<ORG>` своей клиники (или `SITE_API_KEY` для `MIDDLEWARE_DEFAULT_ORG`); секреты никогда не логируются; старый утёкший `AGENT_FUNCTION_SECRET` не используется.
  - `X-Timezone: Asia/Almaty` (все даты и слоты обрабатываются в `Asia/Almaty`, `+05:00`).
  - `Idempotency-Key` дублирует поле `idempotencyKey` из JSON-тела на `POST /api/site/book`.
- **Идемпотентность и маркеры комментария (`Book` / `Cancel` / `Reschedule`):**
  - Запись: `crm:<org_id>:<lead_id>:<doctor_id>:<date>:<time>`.
  - Отмена: `crm:<org_id>:<lead_id>:cancel:<external_ref>`.
  - Новая запись при переносе: `crm:<org_id>:<lead_id>:rebook:<old_external_ref>:<doctor_id>:<date>:<time>` (гарантированно отличается от ключа отмены и исходной записи).
  - Комментарий при записи всегда дополняется маркерами `Запись через CRM` и `Booked via TopMDHealth`.
- **Обработка ошибок и запрет ретраев:**
  - HTTP `200` + `ok: false` → `ErrBookingRejected` (бизнес-отказ «время заняли», в CRM → `409 Conflict`).
  - HTTP `400` → `ErrValidation` (в CRM → `400 Bad Request`).
  - HTTP `503` с признаком `warming` → `ErrWarming` (в CRM → `503 Service Unavailable`, `warming: true`).
  - Таймаут или обрыв соединения на `POST /api/site/book` → `ErrBookTimeoutUncertain` (в CRM → `504 Gateway Timeout`, `retry_allowed: false`); **автоматический ретрай строго запрещён**, так как запрос мог уже дойти до 1С. Редиректы на `HTTPClient` отключены (`http.ErrUseLastResponse`).

### 3.2. Омниканал (`omnichannel_topmd`)
- **Адаптер:** `OmnichannelClient` (`backend/internal/adapters/omnichannel/`).
- **Каналы:** WhatsApp (`wa`), Instagram (`ig`), голос (`voice`).
- **Режимы (`CRM_SOURCE`):**
  - `fixtures` (`NewFixturesClient`) — потокобезопасная in-memory эмуляция `PauseBot`, `ResumeBot` и `SendMessage` без внешних сетевых вызовов (`external_message_id`: `omni-fix-<N>`).
  - `http` (`NewHTTPClient`) — реальные HTTP-вызовы к `OMNICHANNEL_URL` с заголовками `X-Api-Key` (из `OMNICHANNEL_API_KEY`, никогда не логируется) и `X-Organization-Id`, редиректы отключены. Если `OMNICHANNEL_URL` не задан, используется `UnconfiguredClient` (`501 integration_not_configured`).
- **Исходящие HTTP-контракты `CRM → omnichannel_topmd`:**
  - `POST /api/bot/pause` (`PauseBot`): `{"organization_id", "channel", "external_chat_id", "operator_id", "operator_name", "reason"}` → `{"ok": true, "external_chat_id", "bot_paused": true, "paused_at"}`.
  - `POST /api/bot/resume` (`ResumeBot`): `{"organization_id", "channel", "external_chat_id", "operator_id", "operator_name", "reason"}` → `{"ok": true, "external_chat_id", "bot_paused": false, "resumed_at"}`.
  - `POST /api/messages/send` (`SendMessage`): `{"organization_id", "channel", "external_chat_id", "text", "operator_id", "operator_name"}` → `{"ok": true, "external_message_id", "external_chat_id", "sent_at"}`.
- **Маппинг ошибок:** `400` → `400 validation_error`, `401/403` → `502 omnichannel_unauthorized`, `5xx`/сеть → `503 omnichannel_unavailable` (`retry_allowed: true`), не настроено → `501 integration_not_configured`.

### 3.3. Телефония (`Binotel` / `HubTalk`)
- Канал: голос (`voice`).
- Контракты заполняются при реализации адаптера.

---

## 4. Входящие вебхуки и Realtime SSE

- **Авторизация вебхуков:** обязательный заголовок `X-Webhook-Secret`, сравнивается в constant-time с `WEBHOOK_SECRET`. При пустом `WEBHOOK_SECRET` в продакшене (`CRM_SOURCE != fixtures`) эндпоинты fail-closed (`503 Service Unavailable`).
- **Идемпотентность (Valkey):** `SET webhook:<source>:<event_id> 1 NX EX 300`. Повторный `event_id` в течение 300 секунд возвращает `200 OK` с `{"status": "duplicate", "duplicate_event": true}` без создания дублей.
- **Склейка обращений:** повторное обращение того же контакта в рамках 1 часа в ту же организацию склеивается в активную заявку (`new`/`work`/`cb`) с записью в `lead_events`.
- **Ночное правило:** если `is_night = true` или время события выходит за пределы `organizations.settings.working_hours` (в часовом поясе `organizations.settings.timezone`, по умолчанию `Asia/Almaty`), заявка получает `lead_type = "Ночной перезвон"`, диалог — `state = "night_callback"`, и автоматически создаётся задача `scope = "clinic"` с `due_at = 08:00` следующего утра (для ночных звонков до 08:00 — на 08:00 того же утра).

| Источник | Путь | Проверка подписи | Статус |
| :--- | :--- | :--- | :--- |
| `omnichannel_topmd` | `POST /api/webhooks/omnichannel` | `X-Webhook-Secret` | implemented (CRM-7) |
| `HubTalk` | `POST /api/webhooks/voice` | `X-Webhook-Secret` | implemented (CRM-7) |
| `Binotel` | `POST /api/webhooks/binotel` | `X-Webhook-Secret` | implemented (CRM-7) |
| Демо-симулятор (`CRM_SOURCE=fixtures`) | `POST /api/dev/simulate-webhook` | только `CRM_SOURCE=fixtures` (`404` в `http`) | implemented (CRM-7) |
| Realtime SSE | `GET /api/events/stream` | Session cookie / Bearer JWT + RBAC | implemented (CRM-7) |

### 4.1. `POST /api/webhooks/omnichannel` (`omnichannel_topmd`)

- Request JSON:
  ```json
  {
    "event_id": "omni-20261206-001",
    "organization_id": "rakhat",
    "channel": "wa",
    "external_chat_id": "wa-77015550134",
    "display_name": "Динара Сагынтаева",
    "phone": "+77015550134",
    "ig_username": null,
    "language": "ru",
    "last_filial": "Жетысу",
    "sender_type": "patient",
    "message": "Здравствуйте! Можно записаться на УЗИ завтра?",
    "state": "need_operator",
    "escalate": true,
    "need": "УЗИ щитовидной железы",
    "ai_summary": "Пациент просит живого оператора для подбора слота.",
    "amount_kzt": 14500,
    "is_night": false,
    "occurred_at": "2026-12-06T09:15:00+05:00"
  }
  ```
  (`channel`: `wa` | `ig`; `sender_type`: `patient` | `bot` | `operator`; `state`: `bot` | `need_operator` | `night_callback` | `closed_by_bot` | `closed`, опционально).
- Response `200 OK`:
  ```json
  {
    "status": "processed",
    "event_id": "omni-20261206-001",
    "source": "omnichannel",
    "duplicate_event": false,
    "lead_deduplicated": false,
    "is_night": false,
    "lead": { "...": "LeadDetailDTO" },
    "dialog": {
      "id": "...",
      "organization_id": "rakhat",
      "contact_id": "...",
      "lead_id": "...",
      "channel": "wa",
      "external_chat_id": "wa-77015550134",
      "state": "need_operator",
      "last_message": "Здравствуйте! Можно записаться на УЗИ завтра?",
      "last_message_at": "2026-12-06T04:15:00Z"
    },
    "message": {
      "id": "...",
      "dialog_id": "...",
      "sender_type": "patient",
      "body": "Здравствуйте! Можно записаться на УЗИ завтра?",
      "created_at": "2026-12-06T04:15:00Z"
    },
    "night_task": null
  }
  ```

### 4.2. `POST /api/webhooks/voice` (`HubTalk`)

- Request JSON:
  ```json
  {
    "event_id": "hubtalk-20261206-001",
    "organization_id": "rakhat",
    "call_id": "ht-call-9041",
    "display_name": "Марат Жумабеков",
    "phone": "+77075551122",
    "language": "ru",
    "last_filial": "Тлендиева",
    "transcript": "Пациент: Здравствуйте, хочу к терапевту утром...",
    "ai_summary": "Ночной звонок: просит перезвонить утром для записи к терапевту.",
    "need": "Приём терапевта утром",
    "duration_sec": 84,
    "amount_kzt": 15000,
    "is_night": true,
    "escalate": false,
    "occurred_at": "2026-12-05T22:40:00+05:00"
  }
  ```
- Response `200 OK`: структура `WebhookResult` (`source: "voice"`, `lead` с `lead_type: "Ночной перезвон"`, `dialog` с `state: "night_callback"`, `message` с транскриптом, `night_task` с `scope: "clinic"` и `due_at` на `08:00` по `Asia/Almaty`).

### 4.3. `POST /api/webhooks/binotel` (`Binotel`)

- Request JSON (требуется `lead_id`, `lead_code` или `phone` в рамках `organization_id`):
  ```json
  {
    "event_id": "binotel-20261206-001",
    "organization_id": "rakhat",
    "call_id": "bn-out-7712",
    "lead_code": "L-1041",
    "phone": "+77015550134",
    "operator_name": "Оператор 1 (Айгерим)",
    "operator_ext": "101",
    "disposition": "ANSWERED",
    "duration_sec": 68,
    "note": "Подтвердили утренний слот",
    "occurred_at": "2026-12-06T08:15:00+05:00"
  }
  ```
- Поведение: ищет заявку строго по `organization_id`, обновляет `leads.updated_at`, добавляет в `lead_events` запись `kind = "Сверка с Binotel"` и публикует SSE `lead.updated`.
- Response `200 OK`: `WebhookResult` (`source: "binotel"`, `lead` с обновлённым `timeline`).

### 4.4. `POST /api/dev/simulate-webhook` (`CRM_SOURCE=fixtures`)

- Доступен только при `CRM_SOURCE=fixtures`; в режиме `http` возвращает `404 Not Found`.
- Request JSON (все поля опциональны; по умолчанию генерируется входящий WhatsApp для `rakhat`):
  ```json
  {
    "kind": "omnichannel",
    "organization_id": "rakhat",
    "channel": "wa",
    "display_name": "Динара Сагынтаева",
    "phone": "+77015559901",
    "message": "Здравствуйте! Запишите на приём к кардиологу",
    "need": "Консультация кардиолога",
    "amount_kzt": 14500,
    "escalate": true,
    "is_night": false
  }
  ```
  Поддерживаются `kind`: `"omnichannel"` (`wa`/`ig`), `"voice"` (`HubTalk`), `"binotel"` (по `lead_code`/`lead_id`/`phone`).

### 4.5. Realtime SSE (`GET /api/events/stream`)

- **Транспорт:** `text/event-stream; charset=utf-8`, `Cache-Control: no-cache, no-transform`, `X-Accel-Buffering: no`, keepalive-комментарии `: keepalive` каждые 25 сек.
- **Изоляция:** Valkey Pub/Sub канал `org:<organization_id>:events`.
  - Для `clinic_operator` / `clinic_admin` `organization_id` берётся **строго из JWT (`r.Context()`)**, query-параметр `?organization_id=` игнорируется.
  - Для `topmd_support` допускается `?organization_id=<org>` только при `organizations.settings.support_access = true` (иначе `403`); применяется **строгий fail-closed PII Masking** (`pii_masked: true`): маскируются `contact_name`, `contact_phone`, `contact_ig`, `external_chat_id` (`<channel>:••••`), редактируются ФИО/телефоны/`@ig`/email внутри `need`, `lead_type` и `body`; неизвестные или невалидные типы событий отбрасываются и никогда не уходят в поток. На UI для `topmd_support` рутинные клиентские уведомления (новые заявки, сообщения и переводы на оператора) отключены в колокольчике и toast — отображаются только системные ошибки (например, деградация зависимостей `/healthz`), при этом открытые экраны продолжают обновляться по SSE.
  - Для `topmd_team` возвращается `403 Forbidden`.
- **Служебный кадр подключения:**
  ```text
  event: connected
  data: {"organization_id":"rakhat","channel":"org:rakhat:events"}
  ```
- **Доменные события (`id`, `event`, `data`):**
  - `lead.created` — создана новая заявка (`LeadRealtimePayload`: `lead_id`, `code`, `channel`, `lead_type`, `status`, `need`, `amount_kzt`, `assignee_label`, `contact_name`, `contact_phone`, `contact_ig`, `pii_masked`).
  - `lead.updated` — заявка обновлена (смена этапа, склейка повтора, 1С-запись, сверка Binotel).
  - `dialog.message` — новое сообщение в диалоге (`DialogMessageRealtimePayload`: `dialog_id`, `lead_id`, `lead_code`, `channel`, `external_chat_id`, `state`, `message_id`, `sender_type`, `body`, `contact_name`, `pii_masked`).
  - `dialog.state_changed` — смена статуса диалога (`DialogStateRealtimePayload`: `dialog_id`, `lead_id`, `lead_code`, `channel`, `external_chat_id`, `previous_state`, `state`, `contact_name`, `pii_masked`).
- **Обёртка `data`:**
  ```json
  {
    "id": "evt-1796499077377-a1b2c3d4",
    "type": "lead.created",
    "organization_id": "rakhat",
    "occurred_at": "2026-12-06T04:15:00Z",
    "payload": {
      "lead_id": "00000000-0000-4000-8000-000000000499",
      "code": "L-1042",
      "channel": "wa",
      "lead_type": "Перевод на оператора",
      "status": "new",
      "need": "УЗИ щитовидной железы",
      "amount_kzt": 14500,
      "assignee_label": "Бот",
      "contact_name": "Динара Сагынтаева",
      "contact_phone": "+77015550134"
    }
  }
  ```
