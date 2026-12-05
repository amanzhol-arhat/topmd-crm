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

| Роль | Контур (`organization_id`) | Контакты / PII | `POST /api/contacts/:id/reveal` | Задачи (`tasks.scope`) | `GET /api/audit-logs` |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `clinic_operator` | Строго свой (`r.Context()`) | Своя клиника, без маскирования | `403 Forbidden` | Только `scope = 'clinic'` своей клиники | `403 Forbidden` |
| `clinic_admin` | Строго свой (`r.Context()`) | Своя клиника, без маскирования | `403 Forbidden` | Только `scope = 'clinic'` своей клиники | Своя клиника (`200 OK`) |
| `topmd_team` | Внутренний (`topmd_internal` + проекты внедрения) | `403 Forbidden` (нет доступа к PII пациентов) | `403 Forbidden` | Только `scope = 'internal'` | `403 Forbidden` |
| `topmd_support` | Клиники с `organizations.settings.support_access = true` | **Строго PII Masking** (`Пациент …0134`, `+7 ••• ••• 0134`, `@••••`) | `200 OK` при валидном `reason` + синхронная запись в `audit_logs` (`403` при `support_access = false`) | `403 Forbidden` | `403 Forbidden` |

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

---

## 3. Внешние интеграции (исходящие)

### 3.1. 1С через `topmd-middlelayer`
- **Базовый путь:** `/api/site/*`
- **Заголовки:** `X-Site-Key` (секрет, не логируется)
- **Идемпотентность:** обязательный `idempotencyKey` на мутациях (`book`).
- **Ретраи:** при сбое `book`, если запрос мог дойти до 1С, автоматический ретрай **запрещён**.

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
