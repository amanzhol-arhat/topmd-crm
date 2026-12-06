# TopMD CRM — Progress Log

> После завершения каждого тикета дописывайте короткую запись сверху: дата, тикет, что сделано и какие файлы затронуты (см. `AGENTS.md`).

## 2026-12-06 — CRM-23 (TOP-27): Поиск в разделе, серверная пагинация, русские тексты ошибок и полировка
- **Backend — серверная пагинация, сортировка и список клиник (`backend/internal/db/queries/{leads,dialogs,tasks}.sql` → `sqlc/`, `backend/internal/service/{pagination,leads,dialogs,tasks,auth}.go`, `backend/internal/http/{pagination,leads,dialogs,tasks,leads}.go`):**
  - Единый контракт пагинации `?limit=50&offset=0` (`1..200`, некорректные параметры → `400`) и метаданные `page: {limit, offset, total, has_more}` в `GET /api/leads`, `GET /api/dialogs` и `GET /api/tasks`.
  - Сводные счётчики (`AggregateLeadsFiltered`, `AggregateDialogsFiltered`, `SummarizeTasksByOrgAndScopes`, `CountTasksFiltered`) считаются в SQL по всей отфильтрованной выборке (строго с фильтром по `organization_id`) без выгрузки тысяч строк в память; для `GET /api/leads` добавлена серверная сортировка `?sort=new|old|updated|amount|callback`, а для `GET /api/tasks` — серверные фильтры `?status=open|done|all&assignee=me|none|<uuid>&q=`.
  - В `UserProfile` (`/api/auth/login`, `/api/auth/me`) добавлен массив `accessible_organizations` (для `topmd_support` — все клиники с `support_access = true`, включая «Рахат» и NDDA).
  - Повторное открытие закрытого диалога (`POST /api/dialogs/{id}/takeover` из `closed`) пишет в `lead_events` корректную формулировку «открыл закрытый диалог заново».
- **Frontend — поиск в разделе, «Показать ещё», перевод ошибок и полировка (`frontend/src/lib/{api,piiRevealCache}.ts`, `AppShell.tsx`, `App.tsx`, `LeadsPage.tsx`, `LeadDrawer.tsx`, `DialogsPage.tsx`, `TasksPage.tsx`, `ContactsPage.tsx`, `ContactCard.tsx`, `StaffPage.tsx`, `PlaceholderSection.tsx`):**
  - **Поиск в текущем разделе:** ввод текста в шапке больше не перебрасывает принудительно в «Заявки» (и не уводит `topmd_team` на экран «недоступно для роли»); каждый раздел фильтруется на месте со своей подсказкой, а под строкой поиска доступен выпадающий переход в другие доступные роли разделы.
  - **Русские тексты ошибок (`localizeApiErrorMessage` в `lib/api.ts`):** сырые английские ответы сервера (`forbidden`, `not found`, `bad request`, `unauthorized`, сетевые сбои и коды ошибок) переводятся на понятный русский язык, а исходный английский текст остаётся только в `ApiError.rawDetail`; русские доменные сообщения сохраняются как есть.
  - **Пагинация в UI:** списки «Заявок», «Диалогов» и «Задач» подгружаются порциями с кнопкой «Показать ещё» и счётчиком «Показано X из Y».
  - **Полировка аудита:** для закрытых диалогов кнопка и подсказка заменены на «Открыть снова» (вместо «Взять диалог у бота»); в композер диалогов добавлены шаблоны быстрых ответов для операторов; фильтр клиник поддержки строится из `accessible_organizations` (`rakhat` + `ndda`); раскрытый поддержкой номер удерживается в памяти 15 минут с живым таймером обратного отсчёта (`Скроется через MM:SS`) без повторного запроса причины и лишних записей в `audit_logs` (очищается при выходе/401); с заглушек `PlaceholderSection` убран технический жаргон (`CRM-8`, названия таблиц БД, `scope = ...`).
- **Тесты и документация:**
  - Новые тесты: `backend/internal/http/crm23_pagination_test.go`, `frontend/src/crm23.test.tsx`; обновлены моки сторов и `docs/CONTRACTS.md`, `docs/PROGRESS.md`.
  - Схема БД не менялась (миграция не требуется). `make check` и `npm run build` — `0` ошибок, `0` вбитых hex-цветов.

## 2026-12-06 — CRM-19 (TOP-23): Работа оператора с заявками — ответственный, перезвон, комментарии, фильтры
- **Схема БД (`backend/migrations/20261206170000_lead_callback_refusal.sql`, `docs/DB_SCHEMA.sql`):** в `leads` добавлены `callback_at TIMESTAMPTZ` и `refusal_reason` (`CHECK spam|duplicate|changed_mind|other`), индекс `idx_leads_org_assignee`.
- **SQL / sqlc (`backend/internal/db/queries/{leads,users,dialogs,tasks}.sql`):**
  - Все выборки `leads` отдают новые поля; `ListLeadsWithContactFiltered` получил фильтр `assignee_filter` (`''` / `none` / UUID).
  - `UpdateLead` и `UpdateLeadStatus` обнуляют `callback_at` вне этапа `cb` и `refusal_reason` вне `ref` — правило действует для всех путей смены этапа (PATCH, быстрые действия, 1С, вебхуки).
  - `ListLeadEventsByLead` отдаёт `actor_name` (`LEFT JOIN users` в той же организации).
  - Новые запросы: `UpdateLeadCallbackAt`, `UpdateLeadRefusalReason`, `RescheduleOpenLeadTask`, `ListUserNamesByOrg`, `LinkDialogLead`. Все фильтруются по `organization_id`.
- **API (`backend/internal/service/{lead_operator,leads,dialogs}.go`, `backend/internal/http/{leads,router}.go`):**
  - `POST /api/leads/{id}/callback`: этап «Перезвонить», время и авто-задача ответственному. Повтор переносит задачу, дубль не создаётся; в заголовке задачи нет ПДн.
  - `POST /api/leads/{id}/comments`: комментарий с автором и временем.
  - `POST /api/dialogs/{id}/lead`: «Создать заявку» из диалога, привязка `dialogs.lead_id`, `409` при гонке.
  - `GET /api/leads?assignee=me|none|<id>`.
  - `PATCH /api/leads/{id}` принимает `refusal_reason`. Ответственным может быть только активный сотрудник клиники. История назначения показывает имена «было → стало».
  - Имя оператора отдаётся в `LeadEventDTO.actor_name` и `DialogMessageDTO.sender_name`.
- **Frontend:**
  - `components/leads/{LeadFiltersBar,LeadOperatorPanel,useStaffOptions}.tsx|ts` (новые), `LeadsPage.tsx`, `LeadDrawer.tsx`, `dialogs/DialogsPage.tsx`, `lib/api.ts`, `types/crm.ts`.
  - Фильтры «Мои», этап, ответственный, сортировка и «Сбросить фильтры»; состояние хранится в URL (`stage`, `assignee`, `sort`).
  - В карточке заявки: выбор ответственного, «Перезвонить в…» (время по Алматы), причина отказа, комментарии.
  - Имена авторов в истории и переписке. Кнопка «Создать заявку» в диалоге без заявки.
  - `topmd_support` остаётся только в режиме чтения.
- **Тесты:**
  - Новые: `backend/internal/http/lead_operator_test.go`, `frontend/src/components/leads/LeadOperator.test.tsx`.
  - Обновлены: `DialogsPage.test.tsx`, `http/dialogs_test.go` и фейки сторов.
  - Покрыто: перезвон на 15:00 → задача → фильтр «Мои → Перезвон»; переназначение админом с именами в истории; изоляция клиник, RBAC и валидация.
- **После мержа:** выполнить `make migrate` на рабочей базе (новые колонки `leads`).

## 2026-12-06 — CRM-20 (TOP-24): Задачи — карточка и редактирование, исполнитель из сотрудников, удаление своей задачи оператором и связь с заявкой
- **Backend (`backend/internal/service/tasks.go`, `backend/internal/http/router.go`, `backend/internal/http/modules_test.go`):**
  - Разрешено удаление **своей** задачи (`assignee_id = currentUser`) для роли `clinic_operator` в `DELETE /api/tasks/{id}` (`204 No Content`); попытка удалить задачу коллеги или неназначенную задачу → `403 Forbidden`, чужую клинику или `scope = 'internal'` → `404 Not Found`. Схема БД не менялась.
- **Frontend — задачи и карточка редактирования (`frontend/src/components/tasks/{TasksPage,CreateTaskModal,TaskDetailModal,taskUtils}.tsx`, `frontend/src/lib/api.ts`):**
  - Добавлена карточка задачи `TaskDetailModal` (открывается кликом по задаче или по прямому URL `/tasks/:id`, подтягивает актуальные данные через `GET /api/tasks/{id}`): редактирование текста, срока в `Asia/Almaty` (включая «Снять срок»), исполнителя из списка сотрудников, проекта и статуса (`PATCH /api/tasks/{id}`), удаление своей задачи и переход в связанную заявку.
  - В `CreateTaskModal` и `TaskDetailModal` свободный ввод исполнителя заменён на выпадающий список активных сотрудников своей организации (`GET /api/users` из CRM-18); в `CreateTaskModal` добавлена привязка к заявке (`lead_id`).
  - В `TasksPage` добавлен фильтр **«Мои»** (`onlyMine` с счётчиком), кнопка удаления показывается оператору только для своих задач (`canUserDeleteTask`), а бейдж кода заявки (`L-1041`) стал кликабельной ссылкой на `/leads/L-1041`.
- **Frontend — создание задачи из карточки заявки (`frontend/src/components/leads/LeadDrawer.tsx`):**
  - В блок быстрых действий `LeadDrawer` добавлена кнопка **«Задача»**, открывающая `CreateTaskModal` с предпривязанной заявкой (`defaultLead`) и ленивой подгрузкой сотрудников/проектов.
- **Тесты и документация:**
  - `backend/internal/http/modules_test.go` — добавлены позитивный и негативные тесты удаления своей/чужой/иностранной/внутренней задачи оператором.
  - `frontend/src/components/tasks/TasksPage.test.tsx`, `frontend/src/components/leads/LeadsPage.test.tsx` — тесты карточки редактирования, фильтра «Мои», удаления своей задачи оператором, перехода по коду заявки `/leads/L-1041` и создания задачи из `LeadDrawer`.
  - Обновлены `docs/CONTRACTS.md` (разделы 2 и 2.6) и `docs/PROGRESS.md`.
  - `make check` + `cd frontend && npm run build` — `0` ошибок, `0` вбитых hex-цветов.

## 2026-12-06 — CRM-17 (TOP-21): Раздел «Контакты» и исправление данных пациента
- **Схема БД (`backend/migrations/20261206150000_contact_events.sql`, `docs/DB_SCHEMA.sql`):**
  - Новая таблица `contact_events` (история исправлений: `kind = 'contact.update'`, `changes` = `[{field, from, to}]`) и индексы `idx_contact_events_contact`, `idx_dialogs_contact`. `contact_events` добавлена в список доменных таблиц сенсора `scripts/check-tenancy.sh`.
- **SQL / sqlc (`backend/internal/db/queries/contacts.sql`):** `GetContactByIDForUpdate`, `ListContactsWithStatsFiltered` (поиск по имени, телефону по цифрам, Instagram, филиалу + счётчик заявок), `ListLeadsByContact`, `ListDialogsByContact`, `ListLeadEventsByContactAndActions` (записи/отмены/переносы 1С), `CreateContactEvent`, `ListContactEventsByContact`, `ListContactPreviousNamesByOrg`. Все запросы фильтруются по `organization_id`.
- **Backend API (`backend/internal/service/contacts.go`, `contact_card.go`, `backend/internal/http/contacts.go`, `router.go`, `cmd/server/main.go`):**
  - `GET /api/contacts?q=` — список со счётчиком заявок и поиском; для `topmd_support` поиск по ПДн отключён (только филиал), данные маскированы.
  - `GET /api/contacts/{id}` — карточка: контакт + заявки, диалоги (без `external_chat_id`), записи в 1С и история исправлений; чужая клиника → `404`.
  - `PATCH /api/contacts/{id}` (`clinic_operator`, `clinic_admin`) — исправление имени, телефона, Instagram, языка, филиала с валидацией (`400` + `field`), `409 contact_conflict` при дубле телефона/Instagram; в одной транзакции `FOR UPDATE` → `UpdateContact` → `contact_events` → `audit_logs` (`contact.update`); без фактических изменений ничего не пишется; в логи — только id и названия полей.
  - **PII Masking после переименования:** прежние имена из `contact_events` маскируются для `topmd_support` так же, как текущее, в `GET /api/leads`, `GET /api/leads/{id}` (таймлайн и metadata), `GET /api/dialogs`, `GET /api/dialogs/{id}/messages` и карточке пациента (без этого старые тексты выдавали прежнее имя).
- **Frontend (`frontend/src/components/contacts/{ContactsPage,ContactCard,contactUtils}.tsx`, `App.tsx`, `AppShell.tsx`, `LeadDrawer.tsx`, `lib/api.ts`, `types/crm.ts`, `PlaceholderSection.tsx`):**
  - Экран «Контакты» вместо заглушки: таблица пациентов (телефон / Instagram, филиал, число заявок, последнее обращение), поиск строкой в шапке прямо в разделе, карточка по адресу `/contacts/:id` с заявками (переход в `/leads/:code`), записями в 1С, диалогами, историей изменений и формой «Исправить данные» (ошибки API подсвечивают поле).
  - Для `topmd_support` — только чтение, маскированные данные и раскрытие PII с причиной (как в заявках); для `topmd_team` раздел недоступен.
  - В карточке заявки — кнопка «Карточка пациента».
- **Тесты:** `backend/internal/http/contacts_test.go` (поиск, изоляция `rakhat`/`ndda` по списку и прямой ссылке, RBAC, маскирование, история, аудит, валидация, конфликт, отсутствие утечки прежнего имени), `backend/internal/service/contact_card_test.go`, `frontend/src/components/contacts/ContactsPage.test.tsx`, тест ссылки в `LeadsPage.test.tsx`.
- **Проверка:** живое QA на отдельной базе `topmd_crm_crm17` (миграция up/down/up, сидер, curl под всеми ролями, запись в 1С через fixtures, проверка `audit_logs`/`contact_events` через `psql`, отсутствие ПДн в логах сервера; база удалена после проверки). `make check` + `cd frontend && npm run build` — `0` ошибок.
- **После мержа:** выполнить `make migrate` на рабочей базе (новая таблица `contact_events`).

## 2026-12-06 — CRM-18 (TOP-22): Администрирование клиники — сотрудники, пароли (A+B) и мгновенная инвалидация сессий
- **БД и `sqlc` (`backend/migrations/20261206120000_user_management_and_tokens.sql`, `backend/internal/db/queries/users.sql` → `sqlc/`, `docs/DB_SCHEMA.sql`):**
  - В таблицу `users` добавлены колонки `token_version` (`DEFAULT 1`), `must_change_password` (`DEFAULT false`), `password_updated_at`.
  - Добавлена таблица `user_action_tokens` с `organization_id` и уникальным `token_hash` (SHA-256) для одноразовых ссылок приглашения и сброса пароля (`purpose IN ('invite', 'reset_password')`).
  - Добавлены sqlc-запросы `ListActiveUsersByOrg`, `CountActiveAdminsByOrg`, `UpdateUserByAdmin`, `UpdateUserPassword`, `CreateUserActionToken`, `InvalidateUserActionTokens`, `GetUserActionTokenByHash`, `ConsumeUserActionToken` (`make sqlc && make sensors` — 0 ошибок).
- **Мгновенная инвалидация JWT и API сотрудников/паролей (`backend/internal/service/{auth,users}.go`, `backend/internal/http/{middleware,auth,users,router}.go`, `backend/cmd/server/main.go`):**
  - `AuthMiddleware` переведён на `AuthService.AuthenticateToken` (fail-closed): на каждом запросе (включая SSE `/api/events/stream`) сверяет с БД `is_active`, совпадение `role` и `token_version` (`tv` в JWT). Отключение уволенного сотрудника, смена роли или смена/сброс пароля мгновенно завершают все старые сессии (`401`).
  - Реализованы эндпоинты: `GET/POST /api/users`, `PATCH /api/users/{id}`, `POST /api/users/{id}/reset-password`, `POST /api/auth/password`, публичные `GET /api/auth/action-token` и `POST /api/auth/setup-password`.
  - Поддержаны оба режима выдачи/сброса доступа (**Вариант A** — временный пароль с `must_change_password = true` и **Вариант B** — одноразовая ссылка `/set-password?token=...` на 24 ч, готовая к будущему SMTP/OTP), строгая изоляция клиник (`404` для чужих), защиты `cannot_deactivate_self`/`cannot_demote_self`/`last_active_admin`, запись всех действий в `audit_logs` в `pgx.Tx` и отсутствие утечек паролей/хешей/токенов в ответах и логах.
- **Frontend UI (`frontend/src/components/staff/{StaffPage,StaffFormModal,ResetPasswordModal}.tsx`, `frontend/src/components/auth/{ChangePasswordModal,SetPasswordPage,LoginPage}.tsx`, `AppShell.tsx`, `App.tsx`, `lib/{api,router}.ts`, `types/crm.ts`):**
  - Добавлен раздел **«Сотрудники»** (`/staff`, виден в сайдбаре только `clinic_admin`): список сотрудников клиники, фильтры/поиск, добавление и сброс пароля в режимах «Временный пароль» и «Одноразовая ссылка» с копированием, смена роли и отключение с подтверждением.
  - В шапке добавлено выпадающее меню профиля с кнопкой **«Сменить пароль»** для всех ролей, баннер напоминания при входе по временному паролю, публичный экран `/set-password?token=...` и автоматический редирект на `/login` при `401` (отзыве сессии). Все компоненты используют только семантические дизайн-токены (`0` вбитых hex-цветов).
- **Тесты и документация:**
  - `backend/internal/http/users_test.go` (новый), `backend/internal/service/auth_test.go`, `backend/internal/http/webhooks_test.go` — тесты мгновенной инвалидации JWT при отключении/смене/сбросе пароля, Варианта A и Варианта B, RBAC/изоляции клиник, защит от самоблокировки и отсутствия секретов в логах.
  - `frontend/src/components/staff/StaffPage.test.tsx` (новый) — Vitest-тесты RBAC, создания (A+B), сброса, отключения, смены своего пароля и активации по ссылке.
  - Обновлены `docs/DB_SCHEMA.sql`, `docs/CONTRACTS.md`, `docs/PROGRESS.md`.
  - `make check` + `cd frontend && npm run build` — `0` ошибок.

## 2026-12-06 — CRM-25 (TOP-29): Ссылки на заявки и состояние экрана в адресе страницы
- **Frontend роутер (`frontend/src/lib/router.ts`):** общий стор адреса на `useSyncExternalStore` + `history.pushState` (без новых библиотек); `parseRoute` возвращает вложенные `params` (`/leads/L-1041` → `["L-1041"]`) для будущих `/contacts/:id`, `/tasks/:id`; `buildPath`, `isSafeInternalPath`; «назад»/«вперёд» через `popstate`.
- **Заявки (`LeadsPage.tsx`, `LeadDrawer.tsx`):** `/leads/:code` открывает карточку, закрытие возвращает на `/leads` с сохранением query; вид (`view=list`), канал (`channel=wa`) и клиника поддержки (`org=`) хранятся в адресе и переживают перезагрузку. Для чужой/несуществующей заявки карточка показывает «Заявка не найдена» с кнопкой «К списку заявок».
- **Вход (`App.tsx`):** неавторизованный пользователь по ссылке попадает на `/login?next=…` и после входа возвращается на исходную ссылку (внешние `next` игнорируются).
- **Backend (`backend/internal/service/leads.go`, `backend/internal/http/leads.go`):** `GET /api/leads/{id}` принимает UUID или код заявки (`GetLeadByRef`, существующий sqlc-запрос `GetLeadByCode` с фильтром по `organization_id`); чужая клиника → `404`. Схема БД не менялась.
- **Тесты:** `backend/internal/http/leads_test.go` (код своей/чужой клиники, поддержка с маскированием PII, `support_access=false`, `topmd_team` → `403`); `frontend/src/lib/router.test.ts`, `LeadsPage.test.tsx` (ссылка, назад/вперёд, query, «не найдено»), `App.test.tsx` (ссылка через вход, защита от внешнего `next`).
- **Документация:** `docs/CONTRACTS.md` — §2 таблица, §2.3 `GET /api/leads/{id}`, новый §2.7 «Адреса страниц фронтенда».

## 2026-12-06 — CRM-24 (TOP-28): Редизайн под лендинг topmdhealth.com — семантические дизайн-токены и новая палитра
- **Токенизация (`frontend/src/index.css`, `frontend/src/types/crm.ts`, все 20 компонентов в `frontend/src/`):**
  - Все вбитые hex-цвета (`576+` вхождений в `.tsx` и константы в `types/crm.ts`) вынесены в единый блок Tailwind v4 `@theme` в `frontend/src/index.css` (`primary`, `sidebar`, `page`, `surface`, `surface-subtle`, `default`, `divider`, `ink`, `body`, `muted`, `success`/`warning`/`danger`, этапы канбана `stage-*`, каналы `ch-*`, статусы проектов `proj-*` и диалогов `dlg-*`). В `.tsx`/`.ts` осталось `0` вбитых hex-цветов; перекраска всей CRM теперь делается правкой одного файла `frontend/src/index.css`.
- **Палитра, шрифты и стиль лендинга `topmdhealth.com` (`frontend/src/index.css`, `frontend/src/main.tsx`, `frontend/package.json`):**
  - Применена медицинская тёмно-зелёная палитра: основной `#2d5740`, тёмный акцент и сайдбар `#1f3e34`, фон страницы `#f6f8f7`, светлые секции `#eaf1ed`, тёплые границы `#d8d2c4`, акценты `#4eb878` / `#7ec8a0` / `#d9a441`, кирпичный `#8f3b2e` для ошибок и просрочки; цвета этапов канбана и каналов приглушены под зелёную гамму с контрастом не ниже WCAG AA (`>= 4.95:1`).
  - Подключены локальные шрифты `@fontsource/roboto` (текст, веса 400/500/600/700) и `@fontsource/geist-mono` (суммы, коды заявок `L-1041`, счётчики и таймеры с `tabular-nums`) без внешних CDN.
  - Обновлена пластика UI-компонентов (`ui/{button,card,dialog,input}.tsx`, `AppShell.tsx`, `LoginPage.tsx`, `Leads*`, `DialogsPage.tsx`, `Tasks*`, `Projects*`, `AnalyticsPage.tsx`, `PlaceholderSection.tsx`): карточки `rounded-2xl`/`rounded-xl` с `border-primary/20` и `shadow-sm`, кнопки/бейджи/переключатели/фильтры `rounded-full`, мелкие подписи капсом `uppercase tracking-widest`.
  - Из официального логотипа `topmdhealth.com` извлечена и векторизована эмблема (`frontend/src/components/ui/TopmdLogo.tsx` на `currentColor`, `frontend/public/favicon.svg`, `frontend/index.html`) и подключена в сайдбар (`AppShell.tsx`) и на экран входа (`LoginPage.tsx`).
- **Скиллы, тесты и проверка:**
  - Обновлены `.agents/skills/ui-topmd-screen/SKILL.md` и `.agents/skills/ui-topmd-screen/references/design-tokens.md`.
  - Обновлён тест `frontend/src/components/tasks/TasksPage.test.tsx` (проверка токена `text-danger-strong`) и комментарий в `frontend/src/App.test.tsx`. Схема БД и API-контракты не менялись.
  - `make check` + `cd frontend && npm run build` — `0` ошибок.

## 2026-12-06 — CRM-16 (TOP-20): Отмена и перенос записи в 1С, защита от повторной записи
- **Сброс бейджей сайдбара и колокольчика при просмотре доски (`frontend/src/lib/notificationReadState.ts`, `App.tsx`, `AppShell.tsx`, `LeadsPage.tsx`, `LeadsKanban.tsx`, `LeadsTable.tsx`, `DialogsPage.tsx`, `TasksPage.tsx`, `backend/internal/http/router.go`):**
  - Состояние прочитанных уведомлений вынесено в хук `useNotificationReadState` с отложенной фиксацией (`pendingAckRef`) на случай клика до завершения загрузки счётчиков (`badgesLoaded`).
  - Бейдж «Заявки» (а также «Диалоги» и «Задачи») теперь сбрасывается не только по клику в сайдбаре/колокольчике, но и при прокрутке доски/списка, открытии карточки/диалога/задачи, переходе через поиск и «Назад к заявкам».
  - В `spaFileServer` добавлен `Cache-Control: no-cache` для `index.html`, чтобы браузер не отдавал устаревший бандл после пересборки `frontend/dist`.
- **Адаптер `topmd-middlelayer` (`backend/internal/adapters/middlelayer/`):**
  - `client.go` — добавлены детерминированные генераторы `BuildCancelIdempotencyKey` (`crm:<org>:<lead>:cancel:<ref>`) и `BuildRescheduleBookIdempotencyKey` (`crm:<org>:<lead>:rebook:<oldRef>:<doctor>:<date>:<time>`).
  - `fixtures.go` — предзаполнена демо-запись для сидированной заявки `L-1031` (`1c-rakhat-20261205-1031`), а при `Cancel` очищаются записи `byIdempotency` отменённого приёма, чтобы освободившийся слот можно было забронировать заново.
- **Backend API (`backend/internal/service/booking.go`, `backend/internal/http/booking.go`, `backend/internal/http/router.go`):**
  - Защита от повторной записи в `BookLead`: при наличии активного `external_ref` возвращается `409 Conflict` (`code: "already_booked"`) до обращения к `topmd-middlelayer` (и повторно проверяется в `pgx.Tx`).
  - Реализованы `BookingService.CancelBooking` (`POST /api/leads/{id}/booking/cancel`) и `BookingService.RescheduleBooking` (`POST /api/leads/{id}/booking/reschedule`, отмена + новая запись с отдельными `idempotencyKey` и без авторетрая `Book`): очистка/обновление `external_ref`, события `"Отмена записи в 1С"` / `"Перенос записи в 1С"` в `lead_events`, аудит `lead.cancel_1c` / `lead.reschedule_1c` в `audit_logs`, SSE `lead.updated`.
  - Обработан частичный сбой переноса (старая запись отменена, новая не создана): отмена честно фиксируется в БД (`external_ref = NULL`, `done → work`, событие + аудит `lead.cancel_1c`), клиенту возвращается `previous_cancelled: true`.
- **Frontend UI (`frontend/src/types/crm.ts`, `frontend/src/lib/api.ts`, `frontend/src/components/leads/`):**
  - `ConfirmLeaveDoneDialog.tsx` (новый) — модалка подтверждения возврата заявки из этапа «Записан» с предложением отменить запись в 1С (подключена и в `LeadDrawer`, и при drag-and-drop в `LeadsPage`).
  - `LeadDrawer.tsx` — для заявок с активной записью в 1С вместо «Записать в 1С» показываются блок активной записи и кнопки **«Перенести»** и **«Отменить запись»**; кнопка «Записан» переименована в **«Записан вне 1С»** с подтверждением (и скрыта для уже записанных заявок).
- **Тесты и документация:**
  - `backend/internal/adapters/middlelayer/client_test.go`, `backend/internal/service/booking_test.go`, `backend/internal/http/booking_test.go` — тесты защиты от дублей (`409`), отмены, переноса, частичного сбоя, уникальных `Idempotency-Key`, RBAC (`403`) и изоляции клиник (`404`/`501`).
  - `frontend/src/components/leads/LeadsPage.test.tsx` — тесты отмены, переноса, подтверждения ухода из «Записан» (в Drawer и на Канбане) и «Записан вне 1С».
  - Обновлён `docs/CONTRACTS.md` (разделы 2, 2.4 и 3.1). Схема БД не менялась.
  - `make check` + `cd frontend && npm run build` — `0` ошибок.

## 2026-12-06 — Пометка уведомлений как прочитанных в колокольчике и сайдбаре (`AppShell`)
- **Frontend (`frontend/src/components/layout/AppShell.tsx`, `frontend/src/App.tsx`):**
  - Добавлено единое состояние прочитанных уведомлений с сохранением в `localStorage` по `user.id` для колокольчика и красных бейджей сайдбара («Заявки», «Диалоги», «Задачи»): клик по пункту в сайдбаре, клик по уведомлению в колокольчике или кнопка **«Прочитать все»** синхронно сбрасывают непрочитанный счётчик и скрывают бейджи.
  - Реализован флаг `badgesLoaded`, чтобы перезагрузка страницы (`F5`) не сбрасывала прочитанное состояние до загрузки счётчиков, а при появлении новых заявок/диалогов/задач бейджи в сайдбаре и колокольчике снова загорались на величину прироста.
- **Тесты и проверка (`frontend/src/App.test.tsx`):**
  - Добавлены тесты на синхронный сброс бейджей сайдбара и колокольчика по клику, «Прочитать все», сохранение после перезагрузки, повторное срабатывание при появлении новых событий и закрытие системного алерта для `topmd_support`.
  - `make check` + `cd frontend && npm run build` — `0` ошибок.

## 2026-12-06 — Удаление задач (`DELETE /api/tasks/{id}`) для `clinic_admin` и `topmd_team`
- **SQL / sqlc (`backend/internal/db/queries/tasks.sql` → `backend/internal/db/sqlc/`):**
  - Добавлен запрос `DeleteTaskInScopes` (`:execrows`) со строгой фильтрацией по `organization_id` и `scope = ANY(...)`.
- **Backend (`backend/internal/service/tasks.go`, `backend/internal/http/tasks.go`, `backend/internal/http/router.go`):**
  - Реализован `DELETE /api/tasks/{id}` (`204 No Content`): доступен строго ролям `clinic_admin` (`scope = 'clinic'` своей клиники) и `topmd_team` (`scope = 'internal'`); `clinic_operator` и `topmd_support` получают `403 Forbidden`, чужая клиника / чужой `scope` — `404 Not Found`.
- **Frontend (`frontend/src/lib/api.ts`, `frontend/src/components/tasks/TasksPage.tsx`):**
  - Добавлен клиентский метод `deleteTask` и кнопка удаления с модалкой подтверждения на экране «Задачи» (только для `clinic_admin` и `topmd_team`; у `clinic_operator` скрыта) с пересчётом счётчика просрочки и бейджа сайдбара.
- **Тесты и документация:**
  - `backend/internal/http/modules_test.go` — добавлена RBAC/изоляционная матрица и позитивные тесты удаления (`clinic_admin`, `topmd_team`, `403` для `clinic_operator`/`topmd_support`, `404` для чужой клиники и чужого `scope`).
  - `frontend/src/components/tasks/TasksPage.test.tsx` — тесты на скрытие кнопки у `clinic_operator`, удаление с подтверждением у `clinic_admin` и `topmd_team`.
  - Обновлён `docs/CONTRACTS.md` (раздел 2 и 2.6).
  - `make check` + `cd frontend && npm run build` — `0` ошибок.

## 2026-12-06 — CRM-13 (TOP-17): Свободный ввод тегов (Tag Input) в модалке создания/редактирования проекта
- **Типы и API-клиент (`frontend/src/types/crm.ts`, `frontend/src/lib/api.ts`):**
  - Добавлены типы `CreateProjectPayload`, `UpdateProjectPayload`, списки каналов `PROJECT_CHANNELS` и порядок статусов `PROJECT_STATE_ORDER`.
  - Подключены клиентские методы `createProject` (`POST /api/projects`) и `updateProject` (`PATCH /api/projects/{id}`).
- **Tag Input и модалка проекта (`frontend/src/components/projects/`):**
  - `TagInput.tsx` (новый) — компонент свободного ввода тегов: добавление любого тега по `Enter` (без отправки формы) или запятой (`,`, включая вставку списка через запятую), удаление выбранных тегов кнопкой `×` и `Backspace`, быстрые чипсы-подсказки из существующих тегов ниже поля ввода (добавляются по клику), `trim`, защита от пустых строк и дублей (без учёта регистра), ограничения `12` тегов / `40` символов.
  - `ProjectModal.tsx` (новый) — модалка создания и редактирования проекта внедрения для `topmd_team` с использованием `TagInput` и синхронизацией существующих тегов из списка проектов.
  - `ProjectsPage.tsx` — добавлена кнопка `+ Проект` и кнопки редактирования карточек (только для `topmd_team`; для клиник скрыты), сбор уникальных существующих тегов для подсказок и обновление списка с сохранением сортировки по статусам.
- **Тесты и проверка:**
  - `frontend/src/components/projects/TagInput.test.tsx` (новый) — Vitest-тесты на добавление по `Enter`/запятой (включая вставку), выбор из чипсов-подсказок, удаление `×`, защиту от дублей/пустых строк (`trim`) и лимиты.
  - `frontend/src/components/projects/ProjectsPage.test.tsx` — добавлены тесты на RBAC-видимость кнопок управления, создание (`POST /api/projects`) и редактирование (`PATCH /api/projects/{id}`) проекта с тегами.
  - Схема БД и API-контракты не менялись (`POST`/`PATCH /api/projects` уже реализованы в CRM-9).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run` — 7 файлов, 32 теста) + `cd frontend && npm run build`.

## 2026-12-06 — CRM-12 (TOP-16): Строгий PII Masking в SSE и фильтрация уведомлений для `topmd_support`
- **Backend (SSE и PII Masking, без изменений схемы БД):**
  - `backend/internal/service/contacts.go` — вынесен общий хелпер `MaskExternalChatID(channel)` (`<channel>:••••`).
  - `backend/internal/service/realtime.go` — усилен `maskRealtimeEventPII` для `topmd_support`: добавлено обязательное маскирование `external_chat_id` в `dialog.message` и `dialog.state_changed`, редактирование упоминаний `external_chat_id` в `body` и `lead_type`, а также **fail-closed** отбрасывание неизвестных типов событий и невалидных JSON-payload (никогда не пробрасываются сырые данные).
  - `backend/internal/service/leads.go`, `backend/internal/service/dialogs.go` — усилена функция `redactContactPIIFromText` (форматированные и произвольные телефоны РК/международные, `@handle`, email, регистронезависимые ФИО и части имени) и добавлено маскирование `lead_events.metadata` (`external_chat_id`, `need` и др.) при `masked = true`; `dialogs.go` переведён на `MaskExternalChatID` с редактированием `external_chat_id` в текстах сообщений.
- **Frontend (уведомления и toast для `topmd_support`):**
  - `frontend/src/types/crm.ts` — добавлен тип `SystemNotification` (только системные события без PII).
  - `frontend/src/App.tsx` — отключены рутинные клиентские toast-уведомления (`lead.created`, `dialog.message`, `dialog.state_changed`) для `topmd_support` при сохранении живого обновления списков/экранов по SSE; добавлено формирование системных алертов из `/healthz` при деградации зависимостей.
  - `frontend/src/components/layout/AppShell.tsx` — в колокольчике для `topmd_support` скрыты рутинные клиентские счётчики (`Новые заявки`, `Диалоги: нужен оператор`, `Просроченные задачи`), выводятся только системные ошибки либо пустое состояние «Системных уведомлений нет».
- **Тесты и документация:**
  - `backend/internal/service/realtime_test.go` (новый) — табличные тесты строгого PII Masking для `lead.created`, `dialog.message`, `dialog.state_changed`, fail-closed на битом/неизвестном событии и маскирования `lead_events.metadata`.
  - `backend/internal/http/webhooks_test.go` — расширен `TestSSE_TenantIsolationAndSupportPIIMasking` проверкой всех 3 типов SSE-событий (`lead.created`, `dialog.message`, `dialog.state_changed`) на отсутствие утечек ФИО/телефонов/`@ig`/`external_chat_id`.
  - `frontend/src/App.test.tsx` — добавлены тесты на отсутствие рутинных клиентских уведомлений/toast и PII для `topmd_support`, а также отображение системных ошибок в колокольчике.
  - Обновлён `docs/CONTRACTS.md` (раздел `4.5. Realtime SSE`).
- **Проверка:** `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`) + `cd frontend && npm run build`.
- **Живое QA** (`topmd-crm-postgres` + `topmd-crm-valkey` + Go-сервер `CRM_SOURCE=fixtures` + `frontend/dist` + headless Chrome CDP, 7/7 проверок, `0` console/page errors, `0` утечек PII в SSE/DOM/логах): вход под `support@topmd.kz` (плашка `PII Masking`, колокольчик без счётчика и без клиентских пунктов), реальные Valkey SSE-кадры (`lead.created`, `dialog.message`, `dialog.state_changed`) со строгим маскированием и `external_chat_id: "wa:••••"`, живое обновление Канбана без F5 при `0` toast и `0` счётчике колокольчика, регрессия `operator@rakhat.kz` (колокольчик и live-toast работают штатно). БД и Valkey возвращены в чистый demo-seed.

## 2026-12-06 — CRM-9 (TOP-13): API и UI разделов «Задачи», «Проекты» и «Аналитика»
- **SQL / sqlc (без миграций, схема БД не менялась):**
  - `backend/internal/db/queries/tasks.sql` — `ListTasksWithRefsByOrgAndScopes`, `GetTaskWithRefsByIDAndScopes` (LEFT JOIN `projects`/`leads` в той же `organization_id`), `UpdateTaskInScopes`, `ToggleTaskDoneInScopes` (фильтр `organization_id` + `scope = ANY(...)`).
  - `backend/internal/db/queries/projects.sql` — `ListProjectsWithCountsByOrg`, `GetProjectWithCountsByID` (счётчики заявок, активных заявок и открытых задач по разрешённым `scope`).
  - `backend/internal/db/queries/analytics.sql` (новый) — `AnalyticsLeadsByStatus`, `AnalyticsLeadsByChannel`, `AnalyticsLeadsByType`.
- **Backend:**
  - `internal/service/tasks.go` — CRUD + `toggle`; клиники строго `scope = 'clinic'` своей организации, `topmd_team` — только `scope = 'internal'` всех организаций (сохранено правило CRM-3; нагрузку клиник команда видит только счётчиками в «Проектах» и «Аналитике»), `topmd_support` — `403`. Проверка `project_id` / `lead_id` / `assignee_id` в организации задачи; `scope`, `organization_id`, `lead_id` неизменяемы.
  - `internal/service/projects.go` (новый) — карточки со счётчиками (`open_tasks_count`: клиники — только `clinic`, `topmd_team` — `clinic` + `internal`); клиники читают только свою организацию, создание/правка — только `topmd_team`.
  - `internal/service/analytics.go` (новый) — KPI по формулам прототипа (`Заявок всего`, `Записаны %`, `Ночные перезвоны` + ждут звонка, `В работе на сумму`) и гистограммы по этапам/каналам; `topmd_support` — только `support_access = true`.
  - `internal/http/{tasks,projects,analytics}.go`, `internal/http/router.go`, `cmd/server/main.go` — роуты `POST/PATCH /api/tasks`, `POST /api/tasks/{id}/toggle`, `GET/POST/PATCH /api/projects`, `GET /api/analytics/summary`.
- **Frontend:**
  - `src/components/tasks/` — `TasksPage` (чек-лист, оптимистичный `toggle` с откатом, фильтры «Открытые/Все/Выполненные», для `topmd_team` — бейдж организации, просрочка `#B42323`, синхронизация бейджа «Задачи»), `CreateTaskModal` (`+ Задача`, срок по Алматы `+05:00`), `taskUtils`.
  - `src/components/projects/ProjectsPage.tsx` — сетка карточек с бейджами `Прод/Тест/Пилот/Разработка`, тегами, «Сейчас» / «Следующий шаг», счётчиками.
  - `src/components/analytics/AnalyticsPage.tsx` — 4 KPI-карточки + 2 горизонтальные гистограммы с подсказками; пересчёт по SSE `realtimeTick`.
  - `src/App.tsx`, `src/lib/api.ts`, `src/types/crm.ts` — подключение разделов, API-клиент и типы.
- **Тесты:** `internal/http/modules_test.go` (матрица RBAC/изоляции задач, CRUD, счётчики проектов, KPI и пересчёт после перевода заявки в «Записан», изоляция аналитики), `internal/service/analytics_test.go`, проверки CRM-3 в `security_test.go` (`topmd_team` видит только `internal`) не менялись; фронтенд — `TasksPage.test.tsx`, `ProjectsPage.test.tsx`, `AnalyticsPage.test.tsx`.
- **Документация:** `docs/CONTRACTS.md` — матрица ролей, таблица эндпоинтов и раздел 2.6.
- **Проверка:** `make check` — `0` ошибок.

## 2026-12-06 — CRM-8 (TOP-12): API и UI раздела «Диалоги (Открытые линии)» + перехват диалога у AI-бота
- **Адаптер `OmnichannelClient` (`backend/internal/adapters/omnichannel/`):**
  - Интерфейс `OmnichannelClient` (`PauseBot`, `ResumeBot`, `SendMessage`), типизированные ошибки (`ErrValidation`, `ErrNotConfigured`, `ErrUnauthorizedUpstream`, `ErrUpstreamUnavailable`) и фабрика `NewFromEnv` (`client.go`).
  - Реализация `FixturesClient` (`fixtures.go`, активна при `CRM_SOURCE=fixtures`) для потокобезопасной эмуляции паузы/возобновления бота и отправки сообщений в памяти.
  - Боевая реализация `HTTPClient` (`http.go`) к `OMNICHANNEL_URL` (`/api/bot/pause`, `/api/bot/resume`, `/api/messages/send`) с заголовками `X-Api-Key` (без логирования секрета и текста сообщений) и `X-Organization-Id`; `UnconfiguredClient` (`501 integration_not_configured`) при пустой конфигурации.
  - Табличные тесты в `client_test.go` (жизненный цикл `fixtures`, HTTP-заголовки/ошибки, отсутствие утечек секретов и PII в логах).
- **SQL-запросы и `sqlc` (`backend/internal/db/queries/dialogs.sql` → `backend/internal/db/sqlc/`):**
  - Добавлены `GetDialogWithContactByID` и `ListDialogsWithContactFiltered` (`JOIN contacts`, `LEFT JOIN leads`, флаг `search_pii`) со строгой фильтрацией по `organization_id` (`check-tenancy.sh` — 0 ошибок).
- **Бизнес-логика и HTTP-слой (`backend/internal/service/dialogs.go`, `backend/internal/http/dialogs.go`, `router.go`, `cmd/server/main.go`):**
  - Реализованы `GET /api/dialogs`, `GET /api/dialogs/{id}/messages`, `POST /api/dialogs/{id}/takeover`, `POST /api/dialogs/{id}/messages`, `POST /api/dialogs/{id}/release`.
  - `takeover` вызывает `OmnichannelClient.PauseBot` до транзакции, затем в `pgx.Tx` переводит диалог в `need_operator`, пишет событие `Перехват диалога у бота` в `lead_events` и публикует SSE `dialog.state_changed` + `lead.updated`.
  - `messages` отклоняет закрытые диалоги (`409 dialog_closed`), отправляет ответ через `OmnichannelClient.SendMessage`, сохраняет в `messages` (`sender_type = 'operator'`), обновляет `last_message`/`last_message_at` и шлёт SSE `dialog.message`.
  - `release` поддерживает `action = "bot"` (`ResumeBot` → `bot`) и `action = "close"` (`closed`) с записью в `lead_events` и SSE.
  - Строгий RBAC и PII: `clinic_operator`/`clinic_admin` строго в своём `organization_id` (чужая клиника → `404`), `topmd_support` — read-only по клиникам с `support_access = true` со строгим PII Masking (включая `external_chat_id` и текст сообщений, `403` на мутации), `topmd_team` → `403`.
- **Frontend UI («Диалоги — открытые линии», `frontend/src/components/dialogs/DialogsPage.tsx`, `types/crm.ts`, `lib/api.ts`, `lib/format.ts`, `App.tsx`, `PlaceholderSection.tsx`):**
  - Двухколоночный экран: лента диалогов с фильтрами по каналам и статусам, бейджами каналов (`Голос`/`WhatsApp`/`Instagram`), красной подсветкой горячих статусов (`Нужен оператор`, `Ночной перезвон`) и временем последнего сообщения (`Asia/Almaty`).
  - Окно чата с лентой `patient` / `bot` / `operator`, кнопками «Взять диалог у бота» / «Вернуть боту» / «Закрыть диалог», полем отправки ответа, открытием связанной заявки в `LeadDrawer` и живым обновлением через SSE (`dialog.message`, `dialog.state_changed`) + точным пересчётом бейджа в сайдбаре (включая уменьшение до `0`).
- **Документация, тесты и проверка:**
  - Обновлены `docs/CONTRACTS.md` (эндпоинты `/api/dialogs/*` и раздел `3.2. Омниканал (omnichannel_topmd)`) и `.env.example` (`OMNICHANNEL_URL`, `OMNICHANNEL_API_KEY`). Схема БД не менялась.
  - Добавлены тесты: `backend/internal/adapters/omnichannel/client_test.go`, `backend/internal/service/dialogs_test.go`, `backend/internal/http/dialogs_test.go`, `frontend/src/components/dialogs/DialogsPage.test.tsx`.
  - `cd frontend && npm run build` — собрано (`dist/`).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-06 — CRM-11 (TOP-15): Маршрутизация адаптера `topmd-middlelayer` по `organization_id`
- **Реестр клиентов 1С (`backend/internal/adapters/middlelayer/registry.go`):**
  - Интерфейс `ClientRegistry.ClientForOrg(orgID)` и неизменяемый `StaticRegistry`. Общего клиента «по умолчанию» нет: клиника без интеграции получает `ErrIntegrationNotConfigured` (fail-closed).
  - `NewHTTPRegistryFromEnv`: отдельный `HTTPClient` на клинику из `MIDDLEWARE_URL_<ORG>` + `SITE_API_KEY_<ORG>`. Старая пара `MIDDLEWARE_URL`/`SITE_API_KEY` работает только с `MIDDLEWARE_DEFAULT_ORG`. Ошибки конфигурации (нет ключа, неверный URL, `MIDDLEWARE_URL` без `MIDDLEWARE_DEFAULT_ORG`, дубль клиники, неверный суффикс) останавливают запуск. Значения секретов в ошибки и логи не попадают.
  - `NewFixturesRegistry` / `NewRegistryFromEnv(source, ...)`: выбор режима по `CRM_SOURCE`.
- **Режим `fixtures` (`fixtures.go`):** демо-каталоги разделены по клиникам: `rakhat` (3 филиала, 6 врачей `doc-*`) и `ndda` (2 филиала, 3 врача `ndda-doc-*`). У каждой клиники свой экземпляр `FixturesClient` со своими слотами, `idempotencyKey` и записями. `external_ref` = `1c-<org>-...`. `Book` с чужим `organizationId` отклоняется (`organization_mismatch`).
- **Сервис и HTTP:** `BookingService` принимает `ClientRegistry` и выбирает клиент по `principal.OrganizationID`: сначала RBAC (`403`), затем интеграция. В `writeBookingError` добавлен ответ `501 integration_not_configured` (`retry_allowed: false`). `cmd/server/main.go` собирает реестр и пишет в лог список подключённых клиник.
- **Документация:** `docs/CONTRACTS.md` (разд. 2, 2.4, 3.1), `.env.example`. Схема БД не менялась.
- **Тесты:**
  - `registry_test.go`: реестр, разбор env (11 случаев, включая отсутствие секретов в ошибках), изоляция fixtures (каталоги, слоты, `idempotencyKey`, `GetAppointments`, `Cancel`, `organization_mismatch`).
  - `service/booking_test.go`: маршрутизация `rakhat`/`ndda` в свой клиент и `501` без единого вызова наружу.
  - `http/booking_test.go`: изоляция fixtures через API; два `httptest.Server`: свой `X-Site-Key`, свой `organizationId`, 0 запросов в чужую прослойку.
- **Живое QA** (отдельная БД `topmd_crm_crm11`, порт `8081`, после проверки удалена):
  - `fixtures`: разные каталоги, врач чужой клиники → `400`, один и тот же слот в обеих клиниках → `200`/`200` (`1c-rakhat-…`, `1c-ndda-…`), конфликт внутри NDDA → `409`, чужая заявка → `404`, `topmd_team` → `403`.
  - `http` с одной парой `RAKHAT` и тестовой прослойкой: «Рахат» → `200` (ровно 1 запрос, верный ключ), NDDA → `501` на catalog/slots/book (0 запросов). `MIDDLEWARE_URL` без `MIDDLEWARE_DEFAULT_ORG` → сервер не стартует (`exit 1`). Секрет в логах — 0 вхождений.
- `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-06 — CRM-7 (TOP-11): Вебхуки (`omnichannel_topmd`, `HubTalk`, `Binotel`), Valkey-дедупликация и Realtime SSE
- **Адаптеры Valkey и реалтайм-интерфейсы (`backend/internal/adapters/realtime.go`, `backend/internal/adapters/valkey.go`):**
  - Добавлены интерфейсы `EventDedupStore` (`AcquireEvent` → `SET <key> 1 NX EX 300`) и `RealtimeBroker` (`Publish`/`Subscribe` по каналам `org:<organization_id>:events`) с боевой реализацией на `valkey-go` (`DedicatedClient` + `SetPubSubHooks`) и потокобезопасными in-memory реализациями для `fixtures`/тестов (`realtime_test.go`).
- **SQL-запросы и `sqlc` (`dialogs.sql`, `leads.sql`, `tasks.sql` → `backend/internal/db/sqlc/`):**
  - Добавлены `UpsertDialogByExternalChat`, `FindLatestLeadByContact` и `ListTasksByLead` со строгой фильтрацией по `organization_id` (`check-tenancy.sh` — 0 ошибок).
- **Бизнес-логика вебхуков и SSE (`backend/internal/service/webhooks.go`, `backend/internal/service/realtime.go`):**
  - `WebhookService`: транзакционная (`pgx.Tx`) обработка `HandleOmnichannel` (WhatsApp/Instagram, эскалация `state = 'need_operator'`), `HandleVoice` (`HubTalk`: транскрипт, ИИ-сводка, длительность, ночное правило → `lead_type = 'Ночной перезвон'`), `HandleBinotel` (запись `Сверка с Binotel` в `lead_events`) и `SimulateWebhook` (`CRM_SOURCE=fixtures`).
  - Дедупликация `event_id` через Valkey (`SET NX EX 300`), автосклейка повторов за 1 час в активную заявку и базовое ночное правило (вне `organizations.settings.working_hours` в `Asia/Almaty` → автосоздание задачи `scope = 'clinic'` на `08:00` следующего утра).
  - `RealtimeService`: публикация и подписка на `org:<organization_id>:events` (`lead.created`, `lead.updated`, `dialog.message`, `dialog.state_changed`), строгая изоляция клиник, `403` для `topmd_team` и обязательный PII Masking для `topmd_support` (только `support_access = true`).
  - В `LeadService` и `BookingService` добавлена публикация `lead.created`/`lead.updated` после коммита.
- **HTTP-слой и конфигурация (`backend/internal/http/webhooks.go`, `realtime.go`, `router.go`, `backend/cmd/server/main.go`, `.env.example`):**
  - Подключены `POST /api/webhooks/{omnichannel,voice,binotel}` с constant-time проверкой `X-Webhook-Secret` (`WEBHOOK_SECRET`, fail-closed при отсутствии в `http`-режиме), `POST /api/dev/simulate-webhook` (только `CRM_SOURCE=fixtures`) и `GET /api/events/stream` (SSE с keepalive, вынесенный из-под 30s timeout).
- **Фронтенд SSE без перезагрузки (`frontend/src/lib/realtime.ts`, `types/crm.ts`, `App.tsx`, `LeadsPage.tsx`, `LeadDrawer.tsx`):**
  - Подключена подписка `EventSource` к `/api/events/stream`: мгновенное обновление Канбана/Списка, открытого Drawer, красных бейджей сайдбара и live-уведомлений (toast) при `lead.created`, `lead.updated`, `dialog.message`, `dialog.state_changed`.
- **Документация, тесты и проверка:**
  - Обновлён `docs/CONTRACTS.md` (JSON-схемы `omnichannel_topmd`, `HubTalk`, `Binotel`, `/api/dev/simulate-webhook` и SSE `/api/events/stream`).
  - Добавлены табличные unit- и HTTP-тесты: `backend/internal/adapters/realtime_test.go`, `backend/internal/service/webhooks_test.go`, `backend/internal/http/webhooks_test.go` (секрет, идемпотентность `event_id`, ночная задача 08:00, сверка Binotel, изоляция SSE `rakhat` vs `ndda`, PII Masking для `topmd_support`), плюс Vitest-тест SSE-обновления UI в `frontend/src/App.test.tsx`.
  - Живое API + Valkey + SSE QA против `topmd-crm-postgres` + `topmd-crm-valkey` (22/22 проверок): `/healthz` (`postgres: ok`, `valkey: ok`), проверка `X-Webhook-Secret` (`401`), реальные ключи `webhook:*` в Valkey с `TTL ~300s` (`duplicate_event: true`), 1-часовая склейка с эскалацией `need_operator`, ночной звонок `HubTalk` (`22:40 Asia/Almaty` → `Ночной перезвон`, задача `scope = 'clinic'` на `08:00 Asia/Almaty`), `Binotel` (`Сверка с Binotel` + кросс-тенантный отказ `404`), живая изоляция Valkey Pub/Sub → SSE (`rakhat` с подменённым `?organization_id=ndda` не получил события `ndda`; `topmd_support` получил PII-маскированный поток; `topmd_team` → `403`).
  - Живое браузерное QA (headless Chrome CDP против Go-сервера `CRM_SOURCE=fixtures` + `frontend/dist`, 11/11 проверок, `0` console/page errors, `0` утечек PII/секретов в логах сервера): вход под `operator@rakhat.kz`, мгновенное появление карточек `WhatsApp` (`escalate: true`) и ночного звонка `HubTalk` (`is_night: true`) в Канбане **без F5**, live-уведомления (toast), живой пересчёт красных бейджей сайдбара (`Заявки`, `Диалоги`), обновление таймлайна открытого Drawer `L-1041` при `Binotel` без F5. База и Valkey после QA возвращены в чистый demo-seed.
  - `cd frontend && npm run build` — собрано (`dist/`, 102.27 kB gzip).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

## 2026-12-05 — CRM-6 (TOP-10): Фронтенд Shell, навигация с бейджами, Канбан/Список и правый Drawer заявки
- **Типы, API-клиент, роутинг и форматирование (`frontend/src/types/crm.ts`, `frontend/src/lib/`):**
  - `types/crm.ts`: TypeScript-контракты под `docs/CONTRACTS.md` (Auth, Leads, LeadDetail, Contacts/Reveal, Tasks, 1C Catalog/Slots/Book, Health), константы этапов `STAGES` (`#2F80ED`, `#C98A00`, `#8E5BD9`, `#23955B`, `#6B7884`, `#C9483B`) и каналов `CHANNELS` (`voice`, `wa`, `ig`) по `.agents/skills/ui-topmd-screen/references/design-tokens.md`.
  - `lib/api.ts`: типизированный `fetch`-клиент (`credentials: "include"`) ко всем эндпоинтам `/healthz`, `/api/auth/*`, `/api/leads/*`, `/api/1c/*`, `/api/contacts/{id}/reveal`, `/api/tasks` и graceful-проверке диалогов `/api/dialogs?status=need_operator`.
  - `lib/format.ts`: форматирование сумм в тенге (`84 500 ₸`), пустых значений (`—`), дат/времени в `Asia/Almaty` и ролей пользователей.
  - `lib/router.ts`: лёгкий SPA-роутер на History API с маршрутами `/login`, `/leads`, `/dialogs`, `/contacts`, `/projects`, `/tasks`, `/analytics`, `/automation`, `/documents`, `/kb`.
- **App Shell, авторизация и заглушки разделов:**
  - `components/auth/LoginPage.tsx`: экран `/login` с авторизацией через `POST /api/auth/login` и быстрым заполнением демо-аккаунтов в режиме `CRM_SOURCE=fixtures`.
  - `components/layout/AppShell.tsx`: левый сайдбар `#0E2A3E` (9 пунктов: 6 разделов v1 + 3 раздела v2), живые красные бейджи (`#D93636`) для новых заявок, просроченных задач и диалогов «Нужен оператор»; хедер с глобальным поиском (`пациент, телефон, врач, заявка`), плашкой `Демо-данные` (`health.source === 'fixtures'`), колокольчиком уведомлений, профилем/ролью пользователя и выходом.
  - `components/sections/PlaceholderSection.tsx`: экраны «Следующий этап» для разделов v2 (`Автоматизация`, `Документы`, `База знаний`) со списками функций прототипа `112.html`, а также аккуратные заглушки для разделов v1 из следующих тикетов (`CRM-7`/`CRM-8`).
  - Обновлены `App.tsx`, `index.css` и UI-примитивы `components/ui/{button,badge,input,dialog}.tsx`.
- **Экран «Заявки» и правый Drawer (`frontend/src/components/leads/`):**
  - `LeadsPage.tsx`: переключатель `Канбан` / `Список`, чипсы фильтра по каналам (`Все`, `Голос`, `WhatsApp`, `Instagram`), живой счётчик заявок и сумма «в работе» в тенге, кнопка `+ Заявка`, read-only режим `PII Masking` для `topmd_support` и RBAC-уведомление для `topmd_team`.
  - `LeadsKanban.tsx`: 6 колонок канбана с цветными верхними полосками, счётчиками, суммами по этапам и HTML5 drag-and-drop сменой этапа (`PATCH /api/leads/{id}`).
  - `LeadsTable.tsx`: табличный вид `Список` с открытием карточки по клику.
  - `CreateLeadModal.tsx`: модалка создания новой заявки (`POST /api/leads`) с обработкой автосклейки повторов за 1 час (`deduplicated: true`).
  - `LeadDrawer.tsx`: правый Drawer шириной `600px` с кнопками переключения 6 этапов, редактируемыми полями карточки, блоком `Итог разговора (ИИ-сводка)`, быстрыми действиями (`Взять в работу`, `Записан`, `Не дозвонились`), встроенной панелью записи в 1С (врач/дата/слоты из `CRM-5` с обработкой `409`/`503`/`504`), раскрытием PII с обязательной причиной (`POST /api/contacts/{id}/reveal`) для `topmd_support` и лентой `История` (`timeline`).
- **Тесты и проверка (`App.test.tsx`, `components/leads/LeadsPage.test.tsx`):**
  - Добавлены 5 комплексных Vitest + Testing Library тестов: редирект на `/login`, вход/выход, 9 пунктов навигации и живые красные бейджи, заглушки v2, переключение `Канбан`/`Список`, фильтр `WhatsApp`, открытие `L-1041` и «Взять в работу» с пересчётом сумм и таймлайна, drag-and-drop между колонками, запись в 1С, раскрытие PII для `topmd_support` и склейка дублей при создании заявки.
  - Живое браузерное QA (headless Chrome CDP против Go-сервера `CRM_SOURCE=fixtures` + `frontend/dist` + `topmd-crm-postgres` + `topmd-crm-valkey`, 29/29 проверок, `0` console/page errors): редирект на `/login`, ошибка при неверном пароле, вход `operator@rakhat.kz`, сайдбар `#0E2A3E` с 9 пунктами и красными бейджами (`Заявки: 3`, `Задачи: 2`, `#D93636`), заглушка v2 (`Автоматизация`), `Канбан`/`Список`, фильтр `WhatsApp`, глобальный поиск `L-1041`, правый Drawer `600px`, `L-1041` → «Взять в работу» (переезд в `В работе`, пересчёт сумм `37 500 ₸ → 22 500 ₸` и `32 000 ₸ → 47 000 ₸`, рост `timeline` `2 → 3`), создание `L-1042` + запись в 1С, склейка дубля за 1 час (`L-1043`), drag-and-drop с сохранением после `F5`, изоляция `operator@ndda.kz`, PII Masking + раскрытие с причиной у `support@topmd.kz` (`pii.reveal_phone`), RBAC у `team@topmd.kz`.
  - `cd frontend && npm run build` — собрано (`dist/`, 101.17 kB gzip).
  - `make check` — `0` ошибок (`sqlc generate && sqlc diff`, `check-tenancy.sh`, `check-no-raw-sql.sh`, `go test -race ./...`, `tsc --noEmit`, `vitest run`).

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
