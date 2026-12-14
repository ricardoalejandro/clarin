-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The scalar remains the source of truth for ordinary, personal connections.
-- Read it as a one-element list, including during a rolling upgrade. Only the
-- new client can write an expanded policy. The checked mode prevents a legacy
-- writer from implicitly promoting an event-only session to unrestricted send.
ALTER TABLE mcp_clients
    ADD COLUMN events_phone_list text[],
    ADD COLUMN events_group_mentions boolean NOT NULL DEFAULT false,
    ADD COLUMN events_replies_only boolean NOT NULL DEFAULT false,
    ADD COLUMN events_authorized_phones text[] GENERATED ALWAYS AS (
        COALESCE(events_phone_list, CASE WHEN events_authorized_phone=''
            THEN '{}'::text[] ELSE ARRAY[events_authorized_phone] END)
    ) STORED NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION mcp_event_phones_valid(phones text[]) RETURNS boolean
LANGUAGE sql IMMUTABLE STRICT AS $$
    SELECT cardinality(phones) <= 20 AND phones = ARRAY(
        SELECT DISTINCT phone COLLATE "C" FROM unnest(phones) AS phone
        WHERE phone ~ '^\+[1-9][0-9]{6,14}$' ORDER BY 1
    )
$$;
-- +goose StatementEnd

ALTER TABLE mcp_clients ADD CONSTRAINT mcp_event_phones_check CHECK (
    mcp_event_phones_valid(events_authorized_phones)
    AND events_authorized_phone=COALESCE(events_authorized_phones[1],'')
    AND (events_phone_list IS NOT NULL)=(events_group_mentions OR cardinality(events_authorized_phones)>1)
    AND events_replies_only=(events_enabled AND events_phone_list IS NOT NULL)
    AND (NOT events_enabled OR (
        sender_phone IS NOT NULL AND cardinality(events_authorized_phones)>0
        AND sender_phone<>ALL(events_authorized_phones)
        AND ((cardinality(events_authorized_phones)=1 AND NOT events_group_mentions) OR send_only)
    ))
);

-- Legacy OAuth screens only disclose one direct sender. A code issued by a
-- worker that cannot describe a shared profile must never grant those events.
-- Existing approvals and approvals created by older binaries must not start
-- exposing a sender's identity. Only fresh consent opts into this disclosure.
ALTER TABLE mcp_event_code_grants
    ADD COLUMN event_replies_only boolean NOT NULL DEFAULT false,
    ADD COLUMN include_sender_identity boolean NOT NULL DEFAULT false;
ALTER TABLE mcp_event_session_grants
    ADD COLUMN include_sender_identity boolean NOT NULL DEFAULT false;
-- +goose StatementBegin
CREATE FUNCTION mcp_require_event_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (SELECT FROM mcp_clients c WHERE c.id=NEW.client_id AND c.account_id=NEW.account_id
        AND c.events_enabled AND c.events_revision=NEW.events_revision
        AND c.events_replies_only=NEW.event_replies_only
        FOR SHARE) THEN
        RAISE EXCEPTION 'MCP event consent profile mismatch' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_require_event_profile BEFORE INSERT ON mcp_event_code_grants
    FOR EACH ROW EXECUTE FUNCTION mcp_require_event_profile();

-- Previous binaries reserve sends without an event. Fail closed for shared Dot
-- connections even during a rolling update or a rollback.
ALTER TABLE mcp_direct_sends ADD COLUMN event_reply_id text;
-- +goose StatementBegin
CREATE FUNCTION mcp_require_event_reply() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE replies_only boolean;
BEGIN
    SELECT events_replies_only INTO replies_only
      FROM mcp_clients WHERE account_id=NEW.account_id AND id=NEW.client_id FOR SHARE;
    IF replies_only IS DISTINCT FROM (NEW.event_reply_id IS NOT NULL) THEN
        RAISE EXCEPTION 'MCP reply mode mismatch' USING ERRCODE='23514';
    END IF;
    IF replies_only AND NOT EXISTS (
        SELECT FROM mcp_event_outbox o
        JOIN mcp_event_subscriptions s ON s.account_id=o.account_id AND s.id=o.subscription_id
        JOIN mcp_active_event_grants g ON g.account_id=s.account_id AND g.client_id=s.client_id
            AND g.session_id=s.session_id AND g.user_id=s.user_id AND g.events_revision=s.events_revision
        JOIN messages m ON m.account_id=o.account_id AND m.id=o.message_id
        JOIN chats ch ON ch.account_id=o.account_id AND ch.id=m.chat_id AND ch.device_id=g.device_id AND ch.whatsapp_owner_id=g.owner_id
        JOIN mcp_clients c ON c.id=g.client_id AND c.account_id=g.account_id
        JOIN whatsapp_conversation_owners owner ON owner.id=g.owner_id AND owner.account_id=g.account_id
        WHERE o.event_id=NEW.event_reply_id AND o.account_id=NEW.account_id
          AND o.status IN ('sending','delivered') AND s.status='active' AND s.expires_at>NOW()
          AND o.events_revision=g.events_revision AND o.grant_session_id=g.session_id
          AND o.source_fingerprint=g.session_fingerprint AND g.client_id=NEW.client_id
          AND g.user_id=NEW.user_id AND g.session_id=NEW.session_id
          AND g.device_id=NEW.device_id AND g.epoch_id=NEW.sender_epoch_id
          AND m.chat_id=NEW.chat_id AND m.device_id=NEW.device_id
          AND (ch.jid ~ '@(s[.]whatsapp[.]net|lid)$' OR (
              c.events_group_mentions AND ch.jid LIKE '%@g.us' AND ch.binding_state='verified_continuity'
              AND ((NULLIF(owner.own_pn,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',owner.own_pn)))
                OR (NULLIF(owner.own_lid,'') IS NOT NULL AND m.group_mentions @> jsonb_build_array(jsonb_build_object('jid',owner.own_lid))))
          ))
    ) THEN
        RAISE EXCEPTION 'Invalid MCP event reply' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_require_event_reply BEFORE INSERT ON mcp_direct_sends
    FOR EACH ROW EXECUTE FUNCTION mcp_require_event_reply();
