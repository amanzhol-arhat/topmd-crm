# TopMD CRM — API & Integration Contracts

> Живой документ. Любой тикет, добавляющий или меняющий HTTP-роуты, события или вебхуки, обязан обновить соответствующий раздел (см. `AGENTS.md`).

## 1. Общие правила API

- **Базовый префикс:** `/api`
- **Формат:** JSON (`Content-Type: application/json`)
- **Аутентификация и контекст:** `orgID`, `userID`, `role` извлекаются на сервере из auth middleware (`r.Context()`). Поле `organization_id` из тела запроса клиента игнорируется.
- **Роли (RBAC):**
  - `clinic_operator` / `clinic_admin` — доступ только к своей `organization_id` и `tasks.scope = 'clinic'`.
  - `topmd_team` — проекты внедрения и `tasks.scope = 'internal'`.
  - `topmd_support` — просмотр карточек клиник с маскированием телефонов (`+7 ••• ••• 0134`), раскрытие через аудит.
- **Режим источников (`CRM_SOURCE`):**
  - `fixtures` — in-memory демо-данные (`rakhat`, `ndda`) без сетевых вызовов.
  - `http` — реальные внешние адаптеры.

---

## 2. HTTP-эндпоинты CRM

> Раздел заполняется по мере реализации тикетов.

| Метод | Путь | Роли | Описание | Статус |
| :--- | :--- | :--- | :--- | :--- |
| `GET` | `/healthz` | public | Liveness/Readiness проверка коннекта к PostgreSQL (`sqlc HealthPing`) и Valkey (`Ping`); `200 OK` или `503 Service Unavailable` | implemented (CRM-1) |
| `GET` | `/api/health` | public | Алиас `/healthz` под префиксом `/api` | implemented (CRM-1) |
| `POST` | `/api/contacts/:id/reveal` | `topmd_support` | Раскрытие маскированного телефона с записью в `audit_logs` | planned |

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
