-- +goose Up
-- CRM-19: время перезвона и причина отказа по заявке.
ALTER TABLE leads ADD COLUMN callback_at TIMESTAMPTZ;
ALTER TABLE leads ADD COLUMN refusal_reason TEXT
    CHECK (refusal_reason IN ('spam', 'duplicate', 'changed_mind', 'other'));

-- Фильтры «Мои» / «Ответственный» в списке заявок.
CREATE INDEX idx_leads_org_assignee ON leads (organization_id, assignee_id, status);

-- +goose Down
DROP INDEX IF EXISTS idx_leads_org_assignee;
ALTER TABLE leads DROP COLUMN IF EXISTS refusal_reason;
ALTER TABLE leads DROP COLUMN IF EXISTS callback_at;
