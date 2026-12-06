-- +goose Up
-- CRM-17: история изменений карточки пациента (исправление имени, телефона, Instagram, языка, филиала).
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

-- Карточка пациента: все диалоги контакта.
CREATE INDEX idx_dialogs_contact ON dialogs (organization_id, contact_id, last_message_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_dialogs_contact;
DROP TABLE IF EXISTS contact_events;
