-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Absence means disabled. Retain only the revision after removing a key so
-- another administrator cannot accidentally restore it with a stale form.
CREATE TABLE ai_bot_credentials (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    ciphertext bytea CHECK (octet_length(ciphertext) BETWEEN 45 AND 1024),
    revision bigint NOT NULL DEFAULT 0 CHECK (revision >= 0),
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE ai_bots (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    profile jsonb NOT NULL CHECK (jsonb_typeof(profile)='object'),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    tested_revision bigint,
    tested_key_revision bigint,
    tested_model text,
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,id),
    CHECK ((tested_revision IS NULL) = (tested_key_revision IS NULL)
        AND (tested_revision IS NULL) = (tested_model IS NULL))
);

-- A publication is a frozen copy of a tested draft. Pausing is reversible,
-- disconnecting/deleting a line never transfers its authorization.
CREATE TABLE ai_bot_publications (
    account_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    profile jsonb NOT NULL CHECK (jsonb_typeof(profile)='object'),
    revision bigint NOT NULL,
    key_revision bigint NOT NULL,
    model text NOT NULL CHECK (model<>''),
    device_id uuid NOT NULL,
    provider text NOT NULL CHECK (provider IN ('whatsapp_web','whatsapp_cloud_api')),
    line_phone text NOT NULL CHECK (line_phone ~ '^[1-9][0-9]{6,14}$'),
    line_binding text NOT NULL CHECK (line_binding <> ''),
    line_generation text NOT NULL CHECK (line_generation <> ''),
    audience text NOT NULL DEFAULT 'pilot',
    pilot_phones text[] NOT NULL DEFAULT '{}',
    daily_limit integer NOT NULL CHECK (daily_limit BETWEEN 1 AND 500),
    active boolean NOT NULL DEFAULT false,
    activated_by uuid NOT NULL,
    activated_membership uuid REFERENCES user_accounts(id) ON DELETE SET NULL,
    activated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,bot_id),
    UNIQUE (account_id,id),
    FOREIGN KEY (account_id,bot_id) REFERENCES ai_bots(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
    CONSTRAINT ai_bot_audience CHECK (
      (audience='pilot' AND cardinality(pilot_phones) BETWEEN 1 AND 10
       AND array_position(pilot_phones,NULL) IS NULL
       AND array_to_string(pilot_phones,',') ~ '^[1-9][0-9]{6,14}(,[1-9][0-9]{6,14}){0,9}$'
       AND NOT line_phone=ANY(pilot_phones))
      OR (audience='all' AND cardinality(pilot_phones)=0)
    )
);
CREATE UNIQUE INDEX ai_bot_active_line ON ai_bot_publications(account_id,line_phone) WHERE active;
CREATE UNIQUE INDEX ai_bot_active_device ON ai_bot_publications(account_id,device_id) WHERE active;
CREATE INDEX ai_bot_membership ON ai_bot_publications(activated_membership) WHERE activated_membership IS NOT NULL;

-- Revoking the publishing role is durable. Restoring it or re-adding the
-- user must not silently authorize a previously approved publication.
-- +goose StatementBegin
CREATE FUNCTION clarin_ai_revoke_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP='DELETE' OR NEW.role IS NULL OR NEW.role NOT IN ('admin','super_admin')
       OR OLD.user_id IS DISTINCT FROM NEW.user_id OR OLD.account_id IS DISTINCT FROM NEW.account_id THEN
        UPDATE ai_bot_publications SET active=false,id=gen_random_uuid()
           WHERE activated_membership=OLD.id AND active;
    END IF;
    IF TG_OP='DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER ai_bot_revoke_membership BEFORE DELETE OR UPDATE OF role,user_id,account_id ON user_accounts
    FOR EACH ROW EXECUTE FUNCTION clarin_ai_revoke_publication();

-- Deactivating an operator need not remove any of their memberships.
-- Reinstating that person must not resume spending on old approvals.
-- +goose StatementBegin
CREATE FUNCTION clarin_ai_disable_operator() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    UPDATE ai_bot_publications p SET active=false,id=gen_random_uuid()
      FROM user_accounts ua
      WHERE ua.user_id=OLD.id AND p.activated_membership=ua.id
        AND p.activated_by=OLD.id AND p.account_id=ua.account_id AND p.active;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER ai_bot_disable_operator AFTER UPDATE OF is_active ON users
    FOR EACH ROW WHEN (OLD.is_active IS TRUE AND NEW.is_active IS NOT TRUE)
    EXECUTE FUNCTION clarin_ai_disable_operator();

-- Also the cost ledger. Runs survive draft and line deletion for seven days
-- so neither replay nor deletion can reset a budget. No bodies, credentials,
-- remote errors, customer names or phone numbers are stored here.
CREATE TABLE ai_bot_runs (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    bot_id uuid NOT NULL,
    publication_id uuid,
    chat_id uuid,
    contact_id uuid,
    binding_revision bigint,
    incoming_id uuid,
    incoming_digest bytea,
    outgoing_id uuid,
    actor_id uuid,
    hard_stop boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    requested_at timestamptz,
    state text NOT NULL DEFAULT 'queued',
    PRIMARY KEY (account_id,id),
    UNIQUE (account_id,incoming_id),
    UNIQUE (account_id,incoming_digest),
    CONSTRAINT ai_bot_run_scope CHECK (
        (publication_id IS NULL AND actor_id IS NOT NULL AND incoming_id IS NULL AND incoming_digest IS NULL
          AND chat_id IS NULL AND contact_id IS NULL AND binding_revision IS NULL AND requested_at IS NOT NULL)
        OR (publication_id IS NOT NULL AND actor_id IS NULL AND incoming_id IS NOT NULL AND incoming_digest IS NOT NULL
          AND octet_length(incoming_digest)=32 AND chat_id IS NOT NULL AND contact_id IS NOT NULL AND binding_revision IS NOT NULL)
    ),
    CONSTRAINT ai_bot_run_state CHECK (state IN (
      'queued','processing','generating','sending','sent','tested','handoff','skipped','limit','provider_error','uncertain'
    ))
);
CREATE INDEX ai_bot_pending ON ai_bot_runs(created_at,id) WHERE state='queued';
CREATE UNIQUE INDEX ai_bot_busy_chat ON ai_bot_runs(account_id,chat_id)
    WHERE state IN ('processing','generating','sending');
CREATE INDEX ai_bot_conversation ON ai_bot_runs(account_id,chat_id,created_at DESC);
CREATE INDEX ai_bot_activity ON ai_bot_runs(account_id,bot_id,created_at DESC);
CREATE INDEX ai_bot_budget ON ai_bot_runs(account_id,requested_at DESC) WHERE requested_at IS NOT NULL;
CREATE INDEX ai_bot_retention ON ai_bot_runs(created_at);

-- Shared by verified QR/Cloud views of the same line and customer. A human
-- pause survives channel changes. Resume exceptions are strictly narrower.
CREATE TABLE ai_bot_chat_controls (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    peer_digest bytea NOT NULL CHECK (octet_length(peer_digest)=32),
    paused boolean NOT NULL DEFAULT false,
    publication_id uuid,
    chat_id uuid,
    contact_id uuid,
    binding_revision bigint,
    manual_at timestamptz,
    resumed_at timestamptz,
    updated_at timestamptz NOT NULL DEFAULT now(),
    updated_by uuid,
    revision bigint NOT NULL DEFAULT 1,
    PRIMARY KEY(account_id,peer_digest),
    CONSTRAINT ai_bot_resume_scope CHECK (
        (resumed_at IS NULL AND NOT paused AND manual_at IS NOT NULL)
        OR (publication_id IS NOT NULL AND chat_id IS NOT NULL AND contact_id IS NOT NULL
            AND binding_revision IS NOT NULL AND updated_by IS NOT NULL
            AND (paused = (resumed_at IS NULL))))
);
CREATE INDEX ai_bot_control_cleanup ON ai_bot_chat_controls(updated_at) WHERE NOT paused;
CREATE INDEX ai_bot_pending_human ON chat_send_operations(account_id,provider_chat_id,updated_at DESC)
    WHERE provider_chat_id IS NOT NULL AND state IN ('sending','uncertain');
