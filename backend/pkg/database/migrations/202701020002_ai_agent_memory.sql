-- +goose Up
SET LOCAL lock_timeout = '5s';

-- A change to the currently publishable material invalidates previous turns.
-- An existing agent without scheduled knowledge keeps its short history.
ALTER TABLE ai_bot_runs ADD COLUMN knowledge_version text NOT NULL DEFAULT ''
    CHECK (knowledge_version = '' OR knowledge_version ~ '^[0-9a-f]{64}$');

-- Only allowlisted preferences, never a second transcript or free-form notes.
-- The digest identifies the verified peer, channel, session, chat and contact.
-- A context cutoff is independent of a human pause and does not resume a chat.
CREATE TABLE ai_agent_memory (
    account_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    scope_digest bytea NOT NULL CHECK (octet_length(scope_digest)=32),
    version uuid NOT NULL DEFAULT gen_random_uuid(),
    language text NOT NULL DEFAULT '' CHECK (language IN ('','es','en','pt','fr')),
    tone text NOT NULL DEFAULT '' CHECK (tone IN ('','formal','informal')),
    detail text NOT NULL DEFAULT '' CHECK (detail IN ('','brief','detailed')),
    preferred_day text NOT NULL DEFAULT '' CHECK (preferred_day IN ('','monday','tuesday','wednesday','thursday','friday','saturday','sunday')),
    event_id uuid,
    source text NOT NULL DEFAULT '' CHECK (source IN ('','customer','team')),
    updated_at timestamptz,
    expires_at timestamptz NOT NULL,
    context_after timestamptz,
    PRIMARY KEY (account_id,bot_id,scope_digest),
    FOREIGN KEY (account_id,bot_id) REFERENCES ai_bots(account_id,id) ON DELETE CASCADE,
    CONSTRAINT ai_agent_memory_retention CHECK (
        (source='' AND updated_at IS NULL AND language='' AND tone='' AND detail='' AND preferred_day=''
            AND event_id IS NULL AND context_after IS NOT NULL AND expires_at<=context_after+interval '1 hour')
        OR (source<>'' AND updated_at IS NOT NULL AND expires_at>updated_at
            AND expires_at<=updated_at+interval '720 hours'
            AND (language<>'' OR tone<>'' OR detail<>'' OR preferred_day<>'' OR event_id IS NOT NULL))
    )
);
CREATE INDEX ai_agent_memory_expiry ON ai_agent_memory(expires_at);
