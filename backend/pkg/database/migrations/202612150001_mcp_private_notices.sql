-- +goose Up
SET LOCAL lock_timeout = '5s';

-- A connection may receive events without granting any outbound notices.
ALTER TABLE mcp_clients
    ADD COLUMN notice_proactive boolean NOT NULL DEFAULT false,
    ADD COLUMN notice_delegated boolean NOT NULL DEFAULT false,
    ADD COLUMN notice_team boolean NOT NULL DEFAULT false,
    ADD COLUMN notice_revision bigint NOT NULL DEFAULT 1,
    ADD COLUMN notice_members_revision bigint NOT NULL DEFAULT 1,
    ADD UNIQUE (account_id,id),
    DROP CONSTRAINT mcp_event_phones_check;
ALTER TABLE mcp_clients ADD CONSTRAINT mcp_event_phones_check CHECK (
    mcp_event_phones_valid(events_authorized_phones)
    AND events_authorized_phone=COALESCE(events_authorized_phones[1],'')
    AND (events_phone_list IS NOT NULL)=(events_group_mentions OR cardinality(events_authorized_phones)>1)
    AND events_replies_only=(events_enabled AND (events_phone_list IS NOT NULL OR notice_proactive OR notice_delegated OR notice_team))
    AND (NOT events_enabled OR (
        sender_phone IS NOT NULL AND cardinality(events_authorized_phones)>0
        AND sender_phone<>ALL(events_authorized_phones)
        AND (NOT events_replies_only OR send_only)
    ))
);
-- +goose StatementBegin
CREATE FUNCTION mcp_track_notice_permissions() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF (NEW.notice_proactive,NEW.notice_delegated,NEW.notice_team,NEW.sender_device_id,
        NEW.sender_epoch_id,NEW.sender_owner_id,NEW.sender_phone,NEW.status)
       IS DISTINCT FROM
       (OLD.notice_proactive,OLD.notice_delegated,OLD.notice_team,OLD.sender_device_id,
        OLD.sender_epoch_id,OLD.sender_owner_id,OLD.sender_phone,OLD.status) THEN
        NEW.notice_revision := OLD.notice_revision + 1;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_notice_revision BEFORE UPDATE ON mcp_clients
    FOR EACH ROW EXECUTE FUNCTION mcp_track_notice_permissions();

ALTER TABLE mcp_oauth_codes ADD COLUMN notice_revision bigint;
CREATE TABLE mcp_notice_grants (
    account_id uuid NOT NULL, client_id uuid NOT NULL, user_id uuid NOT NULL,
    session_id uuid NOT NULL REFERENCES mcp_sessions(id) ON DELETE CASCADE,
    notice_revision bigint NOT NULL,
    PRIMARY KEY(account_id,client_id,session_id),
    FOREIGN KEY(account_id,client_id) REFERENCES mcp_clients(account_id,id) ON DELETE CASCADE
);
CREATE TABLE mcp_notice_members (
    account_id uuid NOT NULL, client_id uuid NOT NULL, id uuid NOT NULL DEFAULT gen_random_uuid(),
    phone text NOT NULL CHECK(phone ~ '^\+[1-9][0-9]{6,14}$'), name text NOT NULL CHECK(btrim(name)<>''),
    consented_at timestamptz, consented_by uuid, consent_purposes text[] NOT NULL DEFAULT '{}',
    CHECK(consent_purposes <@ ARRAY['proactive','delegated','team']::text[]
      AND (cardinality(consent_purposes)=0 OR (consented_at IS NOT NULL AND consented_by IS NOT NULL))),
    PRIMARY KEY(account_id,client_id,id), UNIQUE(account_id,client_id,phone),
    FOREIGN KEY(account_id,client_id) REFERENCES mcp_clients(account_id,id) ON DELETE CASCADE
);

-- A one-use authorization, never a scheduler. Only an explicit MCP call sends.
-- Member references intentionally survive removal, but can no longer authorize.
CREATE TABLE mcp_notices (
    account_id uuid NOT NULL, client_id uuid NOT NULL, id uuid NOT NULL DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL, notice_revision bigint NOT NULL, request_key uuid NOT NULL,
    request_hash bytea NOT NULL, code text NOT NULL DEFAULT upper(left(gen_random_uuid()::text,8)),
    purpose text NOT NULL CHECK(purpose IN ('work_suggestion','test','reminder','team_notice')),
    requester_id uuid, requester_name text NOT NULL, team boolean NOT NULL,
    body text NOT NULL CHECK(char_length(body) BETWEEN 1 AND 3000),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(), send_at timestamptz NOT NULL,
    request_message uuid, confirmed_at timestamptz, confirmation_message uuid,
    cancelled_at timestamptz, cancelled_by uuid,
    CHECK ((requester_id IS NULL)=(purpose IN ('work_suggestion','test'))),
    CHECK ((requester_id IS NULL)=(request_message IS NULL)),
    CHECK (NOT team OR requester_id IS NOT NULL),
    CHECK (requester_id IS NULL OR confirmed_at IS NULL OR confirmation_message IS NOT NULL),
    PRIMARY KEY(account_id,client_id,id), UNIQUE(account_id,client_id,code),
    UNIQUE(account_id,client_id,request_key), UNIQUE(account_id,client_id,confirmation_message),
    FOREIGN KEY(account_id,client_id) REFERENCES mcp_clients(account_id,id) ON DELETE CASCADE
);
CREATE INDEX mcp_notices_pending ON mcp_notices(account_id,client_id,send_at) WHERE cancelled_at IS NULL;
CREATE TABLE mcp_notice_recipients (
    account_id uuid NOT NULL, client_id uuid NOT NULL, notice_id uuid NOT NULL,
    recipient_id uuid NOT NULL, name text NOT NULL,
    send_key uuid NOT NULL DEFAULT gen_random_uuid(), failure text CHECK(failure IN ('failed','blocked','rate_limited')),
    PRIMARY KEY(account_id,client_id,notice_id,recipient_id),
    FOREIGN KEY(account_id,client_id,notice_id) REFERENCES mcp_notices(account_id,client_id,id) ON DELETE CASCADE
);
ALTER TABLE mcp_direct_sends ADD COLUMN notice_id uuid, ADD COLUMN notice_recipient_id uuid,
    ADD CHECK ((notice_id IS NULL)=(notice_recipient_id IS NULL) AND (notice_id IS NULL OR event_reply_id IS NULL));
CREATE UNIQUE INDEX mcp_notice_single_send ON mcp_direct_sends(account_id,client_id,notice_id,notice_recipient_id)
    WHERE notice_id IS NOT NULL;

-- Leave the original guard intact on all non-notice sends, including older clients.
DROP TRIGGER mcp_require_event_reply ON mcp_direct_sends;
CREATE TRIGGER mcp_require_event_reply BEFORE INSERT ON mcp_direct_sends
    FOR EACH ROW WHEN (NEW.notice_id IS NULL) EXECUTE FUNCTION mcp_require_event_reply();

-- +goose StatementBegin
CREATE FUNCTION mcp_require_notice() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM mcp_notices n
        JOIN mcp_notice_recipients r ON r.account_id=n.account_id AND r.client_id=n.client_id AND r.notice_id=n.id
        JOIN mcp_notice_members m ON m.account_id=n.account_id AND m.client_id=n.client_id AND m.id=r.recipient_id
        JOIN mcp_clients c ON c.account_id=n.account_id AND c.id=n.client_id AND c.notice_revision=n.notice_revision
        JOIN mcp_notice_grants a ON a.account_id=c.account_id AND a.client_id=c.id AND a.notice_revision=c.notice_revision
        JOIN mcp_active_event_grants g ON g.account_id=c.account_id AND g.client_id=c.id AND g.session_id=a.session_id
        JOIN chats ch ON ch.account_id=c.account_id AND ch.id=NEW.chat_id AND ch.device_id=g.device_id
        WHERE n.account_id=NEW.account_id AND n.client_id=NEW.client_id AND n.id=NEW.notice_id
          AND n.user_id=NEW.user_id AND a.user_id=NEW.user_id AND g.user_id=NEW.user_id AND a.session_id=NEW.session_id
          AND c.events_replies_only AND c.send_only AND g.device_id=NEW.device_id AND g.epoch_id=NEW.sender_epoch_id
          AND ch.jid ~ '@(s[.]whatsapp[.]net|lid)$' AND m.phone=ANY(c.events_authorized_phones)
          AND (CASE WHEN n.team THEN 'team' WHEN n.requester_id IS NULL THEN 'proactive' ELSE 'delegated' END)=ANY(m.consent_purposes)
          AND NEW.recipient_hash=sha256(convert_to(m.phone,'UTF8'))
          AND r.recipient_id=NEW.notice_recipient_id AND r.send_key=NEW.idempotency_key
          AND n.confirmed_at IS NOT NULL AND n.cancelled_at IS NULL AND n.send_at<=clock_timestamp()
          AND CASE WHEN n.team THEN c.notice_team WHEN n.requester_id IS NULL THEN c.notice_proactive ELSE c.notice_delegated END
          AND (n.requester_id IS NULL OR EXISTS(SELECT FROM mcp_notice_members src WHERE src.account_id=c.account_id
            AND src.client_id=c.id AND src.id=n.requester_id AND src.phone=ANY(c.events_authorized_phones)))
        FOR SHARE OF n,c,m
    ) THEN RAISE EXCEPTION 'MCP notice denied' USING ERRCODE='23514'; END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_require_notice BEFORE INSERT ON mcp_direct_sends
    FOR EACH ROW WHEN (NEW.notice_id IS NOT NULL) EXECUTE FUNCTION mcp_require_notice();
