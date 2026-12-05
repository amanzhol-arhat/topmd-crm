# TopMD CRM — API & Integration Contracts

> Живой документ. Любой тикет, добавляющий или меняющий HTTP-роуты, события или вебхуки, обязан обновить соответствующий раздел (см. `AGENTS.md`).

## 1. Общие правила API

- **Базовый префикс:** `/api`
- **Формат:** JSON (`Content-Type: application/json`)
- **Аутентификация и контекст:**
  - Сессия передаётся через HttpOnly cookie `topmd_session` (`SameSite=Lax`, `Path=/`, `Secure` в HTTPS / при `COOKIE_SECURE=true`) с fallback на заголовок `Authorization: Bearer <jwt>`.
  - Подпись токена: JWT `HS256` (`sub`, `org_id`, `role`, `iat`, `exp`, TTL 24h), секрет `JWT_SECRET`.
  - Auth middleware кладёт `Principal` (`UserID`, `OrganizationID`, `Role`) в `r.Context()`. Для ролей клиник поле/параметр `organization_id` от клиента полностью игнорируется.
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
| `GET` | `/api/auth/me` | any authenticated | Текущий профиль пользователя и организации из БД (`is_active` проверяется повторно) | implemented (CRM-3) |
| `GET` | `/api/contacts` | `clinic_operator`, `clinic_admin`, `topmd_support` | Список контактов: для клиник — строго своя `organization_id`; для `topmd_support` — только клиники с `support_access = true` (опц. `?organization_id=rakhat`) в режиме PII Masking | implemented (CRM-3) |
| `GET` | `/api/contacts/{id}` | `clinic_operator`, `clinic_admin`, `topmd_support` | Карточка контакта (`404` при запросе чужой клиники; PII Masking для `topmd_support`) | implemented (CRM-3) |
| `POST` | `/api/contacts/{id}/reveal` | `topmd_support` | Раскрытие полного ФИО/телефона с обязательным `reason` и синхронной записью в `audit_logs` (`action = 'pii.reveal_phone'`) | implemented (CRM-3) |
| `GET` | `/api/tasks` | `clinic_operator`, `clinic_admin`, `topmd_team` | Список задач: клиники видят строго `scope = 'clinic'` своей `organization_id`; `topmd_team` — только `scope = 'internal'` | implemented (CRM-3) |
| `GET` | `/api/tasks/{id}` | `clinic_operator`, `clinic_admin`, `topmd_team` | Задача по ID с проверкой `organization_id` и `scope` (`404` при попытке клиники прочитать `internal` или чужую клинику) | implemented (CRM-3) |
| `GET` | `/api/audit-logs` | `clinic_admin` | Просмотр последних записей `audit_logs` строго по своей `organization_id` (опц. `?limit=50`, макс. `200`) | implemented (CRM-3) |
| `GET` | `/api/leads` | `clinic_operator`, `clinic_admin`, `topmd_support` | Список заявок с фильтрами `?channel=all\|voice\|wa\|ig&status=&q=` и агрегатами (`total_count`, `in_work_count`, `in_work_amount_kzt`, `by_status`); для `topmd_support` — PII Masking и только клиники с `support_access = true` | implemented (CRM-4) |
| `GET` | `/api/leads/{id}` | `clinic_operator`, `clinic_admin`, `topmd_support` | Детальная карточка заявки с `contact`, `ai_summary` и отсортированным массивом `timeline` (`lead_events`) | implemented (CRM-4) |
| `POST` | `/api/leads` | `clinic_operator`, `clinic_admin` | Создание ручной заявки (`lead_type = 'Вручную'`, автокод `L-XXXX`, upsert контакта) с автосклейкой повторов того же контакта за 1 час в активную заявку (`new`/`work`/`cb`) внутри `pgx.Tx` | implemented (CRM-4) |
| `PATCH` | `/api/leads/{id}` | `clinic_operator`, `clinic_admin` | Частичное обновление этапа (`new\|work\|cb\|done\|nocall\|ref`), суммы `amount_kzt`, ответственного (строго из той же `organization_id`), запроса `need`, `ai_summary`, `external_ref` + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/take` | `clinic_operator`, `clinic_admin` | Быстрое действие «Взять в работу»: `status = 'work'`, `assignee_id = currentUser`, `assignee_label = full_name` + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/done` | `clinic_operator`, `clinic_admin` | Быстрое действие «Записан»: `status = 'done'` (опц. `{note, external_ref, amount_kzt}`) + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `POST` | `/api/leads/{id}/nocall` | `clinic_operator`, `clinic_admin` | Быстрое действие «Не дозвонились»: `status = 'nocall'` (опц. `{note}`) + запись в `lead_events` в `pgx.Tx` | implemented (CRM-4) |
| `GET` | `/api/1c/catalog` | `clinic_operator`, `clinic_admin` | Каталог филиалов и врачей 1С через `topmd-middlelayer` (опц. `?branch_id=&filial=&specialty=&q=`), таймзона `Asia/Almaty` | implemented (CRM-5) |
| `GET` | `/api/1c/slots` | `clinic_operator`, `clinic_admin` | Свободные слоты врача через `topmd-middlelayer` (`?doctor=<id>&date=YYYY-MM-DD`, таймзона `Asia/Almaty`) | implemented (CRM-5) |
| `POST` | `/api/leads/{id}/book` | `clinic_operator`, `clinic_admin` | Запись пациента в 1С через `topmd-middlelayer` с `idempotencyKey` и без авторетрая; в `pgx.Tx` сохраняет `external_ref`, ставит `status = 'done'`, пишет `lead_events` (`Запись в 1С`) и `audit_logs` (`lead.book_1c`) | implemented (CRM-5) |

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
        "pii_masked": false
      }
    }
    ```
  - Errors: `400 Bad Request` (битый JSON), `401 Unauthorized` (неверный логин/пароль или `is_active = false`).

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

### 2.3. Контракт Leads API (`/api/leads/*`)

- **`GET /api/leads?channel=all|voice|wa|ig&status=&q=`**
  - Для `clinic_operator` / `clinic_admin` параметр `organization_id` игнорируется, поиск `q` идёт по `code`, `need`, `ai_summary`, `contact.display_name`, `contact.phone`, `contact.ig_username`.
  - Для `topmd_support` допускается `?organization_id=<org>` (только с `support_access = true`, иначе `403`), контакты возвращаются в режиме PII Masking (`pii_masked: true`), а поиск `q` ограничен не-PII полями (`code`, `need`, `ai_summary`).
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
      }
    }
    ```
  - Errors: `400 Bad Request` (невалидный `channel`/`status`), `401 Unauthorized`, `403 Forbidden`.

- **`GET /api/leads/{id}`**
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
  - Валидирует, что `assignee_id` принадлежит той же `organization_id`, обновляет заявку и пишет событие в `lead_events` в одной `pgx.Tx`.
  - Response `200 OK`: `LeadDetailDTO` с обновлённым `timeline`.
  - Errors: `400 Bad Request`, `403 Forbidden`, `404 Not Found`.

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
    - Генерирует детерминированный `idempotencyKey` (`crm:<org_id>:<lead_id>:<doctor_id>:<date>:<time>`) и гарантирует маркеры комментария `Запись через CRM` и `Booked via TopMDHealth`.
    - Выполняет **ровно один** вызов `MiddlelayerClient.Book` (автоматический ретрай при таймауте/обрыве запрещён).
    - При успехе в одной `pgx.Tx` обновляет заявку (`status = 'done'`, `external_ref = appointmentId`), добавляет событие `"Запись в 1С"` в `lead_events` и пишет `action = 'lead.book_1c'` в `audit_logs`.
  - Response `200 OK`: `{"lead": LeadDetailDTO, "booking": BookResponse, "audit_log": AuditLogDTO}`.
  - Маппинг ошибок:
    - `400 Bad Request` — ошибка валидации CRM или `topmd-middlelayer` (`code: "validation_error" | "doctor_not_found" | ...`).
    - `403 Forbidden` — роль не `clinic_operator`/`clinic_admin`.
    - `404 Not Found` — заявка не найдена или принадлежит чужой клинике.
    - `409 Conflict` — бизнес-отказ 1С (HTTP `200` + `ok: false`, например `"время заняли"`, `retry_allowed: false`).
    - `503 Service Unavailable` — 1С недоступна или прогрев кэша (`warming: true`, `code: "warming"`, `retry_allowed: true`).
    - `504 Gateway Timeout` — таймаут/обрыв при `Book`, исход неопределён (`code: "book_timeout_uncertain"`, `retry_allowed: false`).

---

## 3. Внешние интеграции (исходящие)

### 3.1. 1С через `topmd-middlelayer`
- **Прямые вызовы 1С запрещены:** вся работа с 1С идёт строго через `MiddlelayerClient` (`backend/internal/adapters/middlelayer/`).
- **Режимы (`CRM_SOURCE`):**
  - `fixtures` (`FixturesClient`) — in-memory демо-данные врачей и филиалов клиники «Рахат» («Жетысу», «Тлендиева», «Абая — Манаса») с поддержкой идемпотентности `idempotencyKey`, резервации/освобождения слотов и отмены.
  - `http` (`HTTPClient`) — боевой клиент к `MIDDLEWARE_URL`.
- **Базовый путь:** `/api/site/*`
  - `GET /api/site/catalog` (`GetCatalog`)
  - `GET /api/site/availability` (`GetAvailability`)
  - `GET /api/site/slots?doctorId=&date=` (`GetSlots`)
  - `POST /api/site/book` (`Book`)
  - `POST /api/site/cancel` (`Cancel`)
  - `GET /api/site/appointments?phone=` (`GetAppointments`)
- **Заголовки и безопасность:**
  - `X-Site-Key` из env `SITE_API_KEY` (секрет никогда не логируется; старый утёкший `AGENT_FUNCTION_SECRET` не используется).
  - `X-Timezone: Asia/Almaty` (все даты и слоты обрабатываются в `Asia/Almaty`, `+05:00`).
  - `Idempotency-Key` дублирует поле `idempotencyKey` из JSON-тела на `POST /api/site/book`.
- **Идемпотентность и маркеры комментария (`Book`):**
  - Обязательный `idempotencyKey` привязан к `lead_id` + слоту: `crm:<org_id>:<lead_id>:<doctor_id>:<date>:<time>`.
  - Комментарий всегда дополняется маркерами `Запись через CRM` и `Booked via TopMDHealth`.
- **Обработка ошибок и запрет ретраев:**
  - HTTP `200` + `ok: false` → `ErrBookingRejected` (бизнес-отказ «время заняли», в CRM → `409 Conflict`).
  - HTTP `400` → `ErrValidation` (в CRM → `400 Bad Request`).
  - HTTP `503` с признаком `warming` → `ErrWarming` (в CRM → `503 Service Unavailable`, `warming: true`).
  - Таймаут или обрыв соединения на `POST /api/site/book` → `ErrBookTimeoutUncertain` (в CRM → `504 Gateway Timeout`, `retry_allowed: false`); **автоматический ретрай строго запрещён**, так как запрос мог уже дойти до 1С. Редиректы на `HTTPClient` отключены (`http.ErrUseLastResponse`).

### 3.2. Омниканал (`omnichannel_topmd`)
- Каналы: WhatsApp (`wa`), Instagram (`ig`).
- Контракты заполняются при реализации адаптера.

### 3.3. Телефония (`Binotel` / `HubTalk`)
- Канал: голос (`voice`).
- Контракты заполняются при реализации адаптера.

---

## 4. Входящие вебхуки

- Обязательная проверка подписи/секрета входящего запроса.
- Дедупликация через Valkey: `SET <webhook_key> 1 NX EX 300`.
- Дедупликация обращений: повторное обращение с того же номера в рамках 1 часа склеивается в активную заявку.

| Источник | Путь | Проверка подписи | Статус |
| :--- | :--- | :--- | :--- |
| `omnichannel_topmd` | `POST /api/webhooks/omnichannel` | TBD | planned |
| `Binotel` / `HubTalk` | `POST /api/webhooks/telephony` | TBD | planned |
