-- 1. Организации (клиники + внутренний контур TopMD)
CREATE TABLE organizations (
    id          TEXT PRIMARY KEY, -- 'rakhat', 'ndda', 'topmd_internal'
    name        TEXT NOT NULL,
    settings    JSONB NOT NULL DEFAULT '{}', -- рабочие часы, филиалы, включён ли support-доступ
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 2. Пользователи и роли
CREATE TABLE users (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id      TEXT NOT NULL REFERENCES organizations(id),
    email                TEXT NOT NULL UNIQUE,
    password_hash        TEXT NOT NULL,
    full_name            TEXT NOT NULL,
    role                 TEXT NOT NULL CHECK (role IN ('clinic_operator', 'clinic_admin', 'topmd_team', 'topmd_support')),
    is_active            BOOLEAN NOT NULL DEFAULT true,
    token_version        INTEGER NOT NULL DEFAULT 1,
    must_change_password BOOLEAN NOT NULL DEFAULT false,
    password_updated_at  TIMESTAMPTZ,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_users_org ON users (organization_id);

-- 2.1. Одноразовые токены приглашения и сброса пароля (CRM-18)
CREATE TABLE user_action_tokens (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    user_id         UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose         TEXT NOT NULL CHECK (purpose IN ('invite', 'reset_password')),
    token_hash      TEXT NOT NULL UNIQUE,
    expires_at      TIMESTAMPTZ NOT NULL,
    used_at         TIMESTAMPTZ,
    created_by      UUID REFERENCES users(id),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_user_action_tokens_org_user ON user_action_tokens (organization_id, user_id, created_at DESC);

-- 3. Проекты внедрения (вкладка «Проекты»)
CREATE TABLE projects (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    name            TEXT NOT NULL, -- 'Голосовой агент (входящие)', 'WhatsApp-бот'
    channel         TEXT NOT NULL CHECK (channel IN ('voice', 'wa', 'ig', 'analytics', 'internal')),
    state           TEXT NOT NULL CHECK (state IN ('prod', 'test', 'pilot', 'dev')),
    tags            TEXT[] NOT NULL DEFAULT '{}',
    current_status  TEXT NOT NULL DEFAULT '',
    next_step       TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_projects_org ON projects (organization_id, created_at DESC);

-- 4. Единая база контактов (задел под v2 + склейка дублей)
CREATE TABLE contacts (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    display_name    TEXT NOT NULL,
    phone           TEXT,
    ig_username     TEXT,
    language        TEXT NOT NULL DEFAULT 'ru',
    last_filial     TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, phone),
    UNIQUE (organization_id, ig_username)
);

-- 4.1. История исправлений карточки пациента (CRM-17, миграция 20261206150000_contact_events.sql)
CREATE TABLE contact_events (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    contact_id      UUID NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    actor_id        UUID REFERENCES users(id),
    kind            TEXT NOT NULL, -- 'contact.update'
    changes         JSONB NOT NULL DEFAULT '[]', -- [{"field": "display_name", "from": "...", "to": "..."}]
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_contact_events_contact ON contact_events (organization_id, contact_id, created_at DESC);

-- 5. Заявки (Канбан + Список)
CREATE TABLE leads (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code            TEXT NOT NULL, -- 'L-1041'
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    project_id      UUID REFERENCES projects(id),
    contact_id      UUID NOT NULL REFERENCES contacts(id),
    channel         TEXT NOT NULL CHECK (channel IN ('voice', 'wa', 'ig')),
    lead_type       TEXT NOT NULL, -- 'Ночной перезвон', 'Запись', 'Отдел продаж', 'Перевод на оператора', 'Вручную'
    status          TEXT NOT NULL CHECK (status IN ('new', 'work', 'cb', 'done', 'nocall', 'ref')),
    need            TEXT NOT NULL DEFAULT '',
    ai_summary      TEXT NOT NULL DEFAULT '',
    amount_kzt      INTEGER NOT NULL DEFAULT 0,
    assignee_id     UUID REFERENCES users(id),
    assignee_label  TEXT NOT NULL DEFAULT '', -- 'Бот', 'Оператор 1'
    external_ref    TEXT, -- ID записи в 1С / idempotencyKey
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- CRM-19 (миграция 20261206170000_lead_callback_refusal.sql):
    callback_at     TIMESTAMPTZ, -- «Перезвонить в…»; хранится только в этапе 'cb', при выходе из него обнуляется
    refusal_reason  TEXT CHECK (refusal_reason IN ('spam', 'duplicate', 'changed_mind', 'other')), -- только в этапе 'ref'
    UNIQUE (organization_id, code)
);
CREATE INDEX idx_leads_org_status ON leads (organization_id, status, created_at DESC);
CREATE INDEX idx_leads_dedup ON leads (organization_id, contact_id, created_at DESC);
CREATE INDEX idx_leads_org_assignee ON leads (organization_id, assignee_id, status); -- CRM-19: фильтры «Мои» / «Ответственный»

-- 6. Таймлайн событий заявки
CREATE TABLE lead_events (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    lead_id     UUID NOT NULL REFERENCES leads(id) ON DELETE CASCADE,
    actor_type  TEXT NOT NULL CHECK (actor_type IN ('bot', 'operator', 'system')),
    actor_id    UUID REFERENCES users(id),
    kind        TEXT NOT NULL, -- 'Звонок голосового агента', 'Сверка с Binotel', 'Смена этапа'
    body        TEXT NOT NULL,
    metadata    JSONB NOT NULL DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_lead_events_lead ON lead_events (lead_id, created_at ASC);

-- 7. Диалоги (Открытые линии) и сообщения
CREATE TABLE dialogs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id  TEXT NOT NULL REFERENCES organizations(id),
    contact_id       UUID NOT NULL REFERENCES contacts(id),
    lead_id          UUID REFERENCES leads(id),
    channel          TEXT NOT NULL CHECK (channel IN ('voice', 'wa', 'ig')),
    external_chat_id TEXT NOT NULL,
    state            TEXT NOT NULL CHECK (state IN ('bot', 'need_operator', 'night_callback', 'closed_by_bot', 'closed')),
    last_message     TEXT NOT NULL DEFAULT '',
    last_message_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (organization_id, channel, external_chat_id)
);
CREATE INDEX idx_dialogs_org_last_msg ON dialogs (organization_id, last_message_at DESC);
CREATE INDEX idx_dialogs_contact ON dialogs (organization_id, contact_id, last_message_at DESC); -- CRM-17: диалоги в карточке пациента

CREATE TABLE messages (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    dialog_id   UUID NOT NULL REFERENCES dialogs(id) ON DELETE CASCADE,
    sender_type TEXT NOT NULL CHECK (sender_type IN ('patient', 'bot', 'operator')),
    sender_id   UUID REFERENCES users(id),
    body        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_messages_dialog ON messages (dialog_id, created_at ASC);

-- 8. Задачи (с разделением видимости clinic / internal)
CREATE TABLE tasks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    project_id      UUID REFERENCES projects(id),
    lead_id         UUID REFERENCES leads(id),
    scope           TEXT NOT NULL CHECK (scope IN ('clinic', 'internal')),
    title           TEXT NOT NULL,
    assignee_id     UUID REFERENCES users(id),
    assignee_label  TEXT NOT NULL DEFAULT '',
    due_at          TIMESTAMPTZ,
    is_done         BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_tasks_org_scope ON tasks (organization_id, scope, is_done, due_at ASC);

-- 9. Аудит-лог доступа к персональным данным (PII)
CREATE TABLE audit_logs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    user_id         UUID NOT NULL REFERENCES users(id),
    action          TEXT NOT NULL, -- 'pii.reveal_phone', 'pii.listen_audio', 'lead.book_1c', 'contact.update'
    entity_type     TEXT NOT NULL,
    entity_id       TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_audit_logs_org ON audit_logs (organization_id, created_at DESC);

-- 10. Задел под v2: База знаний, Документы, Правила автоматизации
CREATE TABLE kb_items (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    category        TEXT NOT NULL CHECK (category IN ('doctor', 'filial', 'price', 'rule')),
    title           TEXT NOT NULL,
    content         JSONB NOT NULL DEFAULT '{}',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_kb_items_org_cat ON kb_items (organization_id, category);

CREATE TABLE documents (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    project_id      UUID REFERENCES projects(id),
    title           TEXT NOT NULL,
    storage_url     TEXT NOT NULL,
    allowed_roles   TEXT[] NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_documents_org ON documents (organization_id, created_at DESC);

CREATE TABLE automation_rules (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id TEXT NOT NULL REFERENCES organizations(id),
    name            TEXT NOT NULL,
    trigger_type    TEXT NOT NULL, -- 'night_lead', 'before_callback_binotel', 'duplicate_1h'
    config          JSONB NOT NULL DEFAULT '{}',
    is_active       BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_automation_rules_org ON automation_rules (organization_id, is_active);
