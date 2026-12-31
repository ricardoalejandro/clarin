-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Opt-in grants access to the catalog, never ownership of a shared draft.
ALTER TABLE accounts ADD COLUMN ai_nueva_acropolis_enabled boolean NOT NULL DEFAULT false;

-- Keep only replay metadata, never the file, customer data, or the agent's
-- text. Source keys refer to the initial catalog rows for future comparisons.
CREATE TABLE ai_agent_imports (
    account_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    user_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    revision bigint NOT NULL CHECK (revision > 0),
    fingerprint text NOT NULL CHECK (length(fingerprint) = 64),
    template text NOT NULL DEFAULT '',
    source_rows jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(source_rows) = 'object'),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id, operation_id),
    FOREIGN KEY (account_id, bot_id) REFERENCES ai_bots(account_id, id) ON DELETE CASCADE
);
CREATE INDEX ai_agent_imports_bot_idx ON ai_agent_imports(account_id, bot_id);
