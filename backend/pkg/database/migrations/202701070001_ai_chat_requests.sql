-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Existing live agents retain their exact audience. Only a new, explicitly
-- confirmed QR publication can reply in a verified numberless conversation.
ALTER TABLE ai_bot_publications ADD COLUMN allow_private_ids boolean NOT NULL DEFAULT false;

-- Unlike ai_bot_runs this marker is never reaped while the source exists.
-- It does not change delivery, search, or the team's copy of the chat.
ALTER TABLE messages ADD COLUMN ai_exclude_recall boolean NOT NULL DEFAULT false;

-- Immutable scope = verified publication owner, agent, provider, line, current
-- binding and private recipient. Never use a supplied mobile or email as a key.
-- Keep human work after an agent is unpublished or its run queue is reaped.
CREATE TABLE ai_chat_requests (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    scope_id bytea NOT NULL CHECK (octet_length(scope_id)=32),
    bot_id uuid NOT NULL,
    publication_id uuid NOT NULL,
    device_id uuid NOT NULL,
    chat_id uuid NOT NULL,
    contact_id uuid NOT NULL,
    binding_revision bigint NOT NULL,
    group_id uuid NOT NULL,
    activity_key text NOT NULL CHECK (length(activity_key) BETWEEN 1 AND 200),
    activity_name text NOT NULL DEFAULT '',
    session_id text NOT NULL DEFAULT '',
    session_label text NOT NULL DEFAULT '',
    role text NOT NULL CHECK (role IN ('primary','companion')),
    fields jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(fields)='object' AND
        fields - ARRAY['full_name','email','participation_date','age','mobile','city','service','quantity']::text[] = '{}'::jsonb),
    offered text[] NOT NULL DEFAULT '{}',
    declined text[] NOT NULL DEFAULT '{}',
    sources jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(sources)='object'),
    policy_key text NOT NULL DEFAULT '',
    state text NOT NULL DEFAULT 'draft' CHECK (state IN ('draft','pending','reviewed')),
    kind text NOT NULL DEFAULT 'registration' CHECK (kind IN ('registration','change','cancellation')),
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz,
    reviewed_at timestamptz,
    reviewed_by uuid,
    notice_run_id uuid,
    notice_state text NOT NULL DEFAULT 'none' CHECK (notice_state IN ('none','sending','sent','failed','uncertain')),
    notice_outgoing_id uuid,
    PRIMARY KEY (account_id,id),
    UNIQUE (account_id,scope_id,id),
    FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,contact_id) REFERENCES contacts(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,device_id) REFERENCES devices(account_id,id) ON DELETE CASCADE,
    CHECK ((reviewed_at IS NULL)=(reviewed_by IS NULL)),
    CHECK (state<>'reviewed' OR reviewed_at IS NOT NULL)
);
CREATE UNIQUE INDEX ai_chat_requests_primary ON ai_chat_requests(account_id,scope_id,group_id) WHERE role='primary';
CREATE INDEX ai_chat_requests_pending ON ai_chat_requests(account_id,chat_id,updated_at DESC) WHERE state='pending';
CREATE INDEX ai_chat_requests_queue ON ai_chat_requests(account_id,state,updated_at DESC,id DESC);
CREATE INDEX ai_chat_requests_context ON ai_chat_requests(account_id,scope_id,updated_at DESC);
CREATE INDEX ai_chat_requests_expiry ON ai_chat_requests(expires_at) WHERE state='draft';
CREATE INDEX ai_chat_requests_notices ON ai_chat_requests(account_id,notice_run_id) WHERE notice_run_id IS NOT NULL;
CREATE INDEX ai_chat_requests_contacts ON ai_chat_requests(account_id,contact_id);
CREATE INDEX ai_chat_requests_devices ON ai_chat_requests(account_id,device_id);

-- Receipt of a source fragment survives ai_bot_runs. No transcript, phone,
-- address or other field values are duplicated in the receipt.
CREATE TABLE ai_chat_request_effects (
    account_id uuid NOT NULL,
    scope_id bytea NOT NULL,
    incoming_id uuid NOT NULL,
    request_id uuid NOT NULL,
    slot smallint NOT NULL CHECK (slot >= 0),
    resulting_revision bigint NOT NULL CHECK (resulting_revision>0),
    PRIMARY KEY (account_id,scope_id,incoming_id,slot),
    FOREIGN KEY (account_id,scope_id,request_id) REFERENCES ai_chat_requests(account_id,scope_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_chat_request_effects_person ON ai_chat_request_effects(account_id,request_id);

CREATE TABLE ai_chat_request_reviews (
    account_id uuid NOT NULL,
    request_id uuid NOT NULL,
    operation_id uuid NOT NULL,
    reviewed_by uuid NOT NULL,
    reviewed_at timestamptz NOT NULL DEFAULT now(),
    resulting_revision bigint NOT NULL CHECK (resulting_revision>0),
    resulting_pending_count integer NOT NULL DEFAULT 0 CHECK (resulting_pending_count>=0),
    PRIMARY KEY (account_id,operation_id),
    FOREIGN KEY (account_id,request_id) REFERENCES ai_chat_requests(account_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_chat_request_reviews_person ON ai_chat_request_reviews(account_id,request_id);

-- Operational boundaries do not expire with short-lived preference memory.
-- There is no shadow transcript. A question is usable only with its sent,
-- still-visible outgoing message, same publication and unbroken turn.
CREATE TABLE ai_agent_context (
    account_id uuid NOT NULL,
    bot_id uuid NOT NULL,
    chat_id uuid NOT NULL,
    scope_id bytea NOT NULL CHECK (octet_length(scope_id)=32),
    cleared_at timestamptz,
    introduced_at timestamptz,
    run_id uuid,
    question text NOT NULL DEFAULT '',
    question_at timestamptz,
    outgoing_id uuid,
    publication_id uuid,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
    PRIMARY KEY (account_id,scope_id),
    FOREIGN KEY (account_id,bot_id) REFERENCES ai_bots(account_id,id) ON DELETE CASCADE,
    FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_agent_context_by_chat ON ai_agent_context(account_id,chat_id);
CREATE INDEX ai_agent_context_by_bot ON ai_agent_context(account_id,bot_id);
CREATE INDEX ai_agent_context_by_run ON ai_agent_context(account_id,run_id) WHERE run_id IS NOT NULL;

-- Affirmative handoffs outlive both the worker queue and the 24h manual
-- takeover. Only an authorized resume may release a held conversation.
CREATE TABLE ai_agent_handoffs (
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    peer_digest bytea NOT NULL CHECK (octet_length(peer_digest)=32),
    chat_id uuid NOT NULL,
    started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    run_id uuid NOT NULL,
    notice text NOT NULL DEFAULT 'uncertain' CHECK (notice IN ('uncertain','failed','notified')),
    outgoing_id uuid,
    PRIMARY KEY(account_id,peer_digest),
    FOREIGN KEY (account_id,chat_id) REFERENCES chats(account_id,id) ON DELETE CASCADE
);
CREATE INDEX ai_agent_handoffs_by_chat ON ai_agent_handoffs(account_id,chat_id);
CREATE INDEX ai_agent_handoffs_by_run ON ai_agent_handoffs(account_id,run_id);

-- Changing the verified conversation owner invalidates historical projections,
-- even if the same contact is later reattached. Existing messages are untouched.
ALTER TABLE chats ADD COLUMN ai_recall_after timestamptz;
-- +goose StatementBegin
CREATE FUNCTION clarin_reset_chat_recall_scope() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.ai_recall_after := clock_timestamp();
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER clarin_reset_chat_recall_scope BEFORE UPDATE OF device_id,channel_key,jid,contact_id,binding_revision,canonical_chat_id
ON chats FOR EACH ROW WHEN (
     OLD.device_id IS DISTINCT FROM NEW.device_id OR OLD.channel_key IS DISTINCT FROM NEW.channel_key
  OR OLD.jid IS DISTINCT FROM NEW.jid OR OLD.contact_id IS DISTINCT FROM NEW.contact_id
  OR OLD.binding_revision IS DISTINCT FROM NEW.binding_revision OR OLD.canonical_chat_id IS DISTINCT FROM NEW.canonical_chat_id)
EXECUTE FUNCTION clarin_reset_chat_recall_scope();
