-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Keep the original recipient identity in the shared quota/idempotency ledger.
-- Removing or re-enrolling a number must never remove or retarget a reservation.
ALTER TABLE mcp_direct_sends
    ADD COLUMN owner_recipient_id uuid,
    ADD CONSTRAINT mcp_owner_delivery_exclusive CHECK (
        owner_recipient_id IS NULL OR
        (event_reply_id IS NULL AND notice_id IS NULL AND notice_recipient_id IS NULL)
    );

-- A task belongs to one connection. Reauthorizing it with another administrator
-- must not allow a second delivery under the same key or expose the prior receipt.
CREATE UNIQUE INDEX mcp_owner_delivery_key ON mcp_direct_sends(account_id,client_id,idempotency_key)
    WHERE owner_recipient_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION mcp_require_owner_delivery() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NOT EXISTS (
        SELECT FROM mcp_clients c
        JOIN mcp_notice_members m ON m.account_id=c.account_id AND m.client_id=c.id
        JOIN mcp_notice_grants a ON a.account_id=c.account_id AND a.client_id=c.id
            AND a.notice_revision=c.notice_revision
        JOIN mcp_active_event_grants g ON g.account_id=a.account_id AND g.client_id=a.client_id
            AND g.session_id=a.session_id AND g.user_id=a.user_id
        JOIN mcp_sessions s ON s.id=g.session_id AND s.expires_at>clock_timestamp()
        JOIN chats ch ON ch.account_id=c.account_id AND ch.id=NEW.chat_id AND ch.device_id=g.device_id
            AND ch.whatsapp_owner_id=g.owner_id AND ch.canonical_chat_id IS NULL
            AND ch.channel_key='whatsapp_web_owner:'||g.owner_id::text
        JOIN contacts ct ON ct.account_id=ch.account_id AND ct.id=ch.contact_id
        WHERE c.account_id=NEW.account_id AND c.id=NEW.client_id AND c.sender_revision=NEW.sender_revision
            AND g.device_id=NEW.device_id AND g.epoch_id=NEW.sender_epoch_id
            AND a.user_id=NEW.user_id AND a.session_id=NEW.session_id
            AND c.events_replies_only AND c.send_only AND c.notice_proactive
            AND m.id=NEW.owner_recipient_id AND c.events_authorized_phones=ARRAY[m.phone]
            AND 'proactive'=ANY(m.consent_purposes) AND m.consented_at IS NOT NULL AND m.consented_by IS NOT NULL
            AND NEW.recipient_hash=sha256(convert_to(m.phone,'UTF8'))
            AND NOT ct.is_group AND NOT ct.do_not_contact
            AND NOT EXISTS (SELECT FROM contact_suppressions blocked
                WHERE blocked.account_id=c.account_id AND blocked.active
                    AND blocked.normalized_value IN (ch.jid,substr(m.phone,2),substr(m.phone,2)||'@s.whatsapp.net'))
            AND (ch.jid=substr(m.phone,2)||'@s.whatsapp.net' OR (ch.jid LIKE '%@lid' AND EXISTS (
                SELECT FROM whatsapp_identity_scopes scope
                JOIN whatsapp_peer_identity_aliases pair ON pair.account_id=scope.account_id
                    AND pair.device_id=scope.device_id AND pair.session_generation=scope.session_generation
                WHERE scope.account_id=c.account_id AND scope.device_id=g.device_id
                    AND scope.session_generation>0 AND scope.session_fingerprint=g.session_fingerprint
                    AND pair.lid_jid=ch.jid AND pair.pn_jid=substr(m.phone,2)||'@s.whatsapp.net'
                FOR SHARE OF scope,pair NOWAIT
            )))
        FOR SHARE OF c,m,a,g,ch,ct NOWAIT
    ) THEN
        RAISE EXCEPTION 'MCP owner delivery denied' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_require_owner_delivery BEFORE INSERT ON mcp_direct_sends
    FOR EACH ROW WHEN (NEW.owner_recipient_id IS NOT NULL) EXECUTE FUNCTION mcp_require_owner_delivery();

-- Older workers omit owner_recipient_id and keep both existing admission paths.
CREATE OR REPLACE TRIGGER mcp_require_event_reply BEFORE INSERT ON mcp_direct_sends
    FOR EACH ROW WHEN (NEW.notice_id IS NULL AND NEW.owner_recipient_id IS NULL)
    EXECUTE FUNCTION mcp_require_event_reply();
