-- +goose Up
-- +goose StatementBegin
ALTER TABLE users
    ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN must_change_password BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN password_updated_at TIMESTAMPTZ;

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
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS user_action_tokens;

ALTER TABLE users
    DROP COLUMN IF EXISTS password_updated_at,
    DROP COLUMN IF EXISTS must_change_password,
    DROP COLUMN IF EXISTS token_version;
-- +goose StatementEnd
