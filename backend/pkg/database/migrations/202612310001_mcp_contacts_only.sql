-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The profile is chosen at creation. Old clients, including those already
-- using the optional Contact tools, keep their exact messaging permissions.
ALTER TABLE mcp_clients
    ADD COLUMN contacts_only boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT mcp_contacts_only_profile CHECK (NOT contacts_only OR (
        account_id IS NOT NULL AND NOT send_only AND NOT allow_write
        AND sender_device_id IS NULL AND sender_owner_id IS NULL AND sender_epoch_id IS NULL AND sender_phone IS NULL
        AND read_device_id IS NULL AND read_owner_id IS NULL AND read_epoch_id IS NULL AND read_phone IS NULL
        AND NOT events_enabled AND NOT events_group_mentions AND NOT events_replies_only
        AND cardinality(events_authorized_phones)=0
        AND NOT notice_proactive AND NOT notice_delegated AND NOT notice_team
        AND file_download_mode='restricted' AND file_origins IS NULL
    ));

-- Run after mcp_contact_policy_revision and mcp_events_configuration. A Dot
-- grant cannot follow a replacement line or a new recipient, even when the
-- previous settings are restored later. Compare the stored source columns,
-- since generated columns are not available to BEFORE triggers.
-- +goose StatementBegin
CREATE FUNCTION mcp_protect_contact_profile() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.contacts_only IS DISTINCT FROM NEW.contacts_only
       OR (OLD.contacts_only AND OLD.account_id IS DISTINCT FROM NEW.account_id) THEN
        RAISE EXCEPTION 'MCP contact profile is immutable' USING ERRCODE='23514';
    END IF;
    IF OLD.events_enabled AND cardinality(OLD.contact_tools)>0 AND
       (NEW.events_revision, NEW.events_authorized_phone, NEW.events_phone_list,
        NEW.events_group_mentions, NEW.events_replies_only,
        NEW.sender_device_id, NEW.sender_epoch_id, NEW.sender_owner_id, NEW.sender_phone,
        NEW.notice_proactive, NEW.notice_delegated, NEW.notice_team)
       IS DISTINCT FROM
       (OLD.events_revision, OLD.events_authorized_phone, OLD.events_phone_list,
        OLD.events_group_mentions, OLD.events_replies_only,
        OLD.sender_device_id, OLD.sender_epoch_id, OLD.sender_owner_id, OLD.sender_phone,
        OLD.notice_proactive, OLD.notice_delegated, OLD.notice_team) THEN
        NEW.contact_revision := OLD.contact_revision + 1;
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_protect_contact_profile BEFORE UPDATE ON mcp_clients
    FOR EACH ROW WHEN (OLD.contacts_only OR NEW.contacts_only OR
                       (OLD.events_enabled AND cardinality(OLD.contact_tools)>0))
    EXECUTE FUNCTION mcp_protect_contact_profile();

-- This guard is independent of the send-only trigger that older workers
-- recreate at startup. No old worker can mint a chat grant for this profile.
-- +goose StatementBegin
CREATE FUNCTION mcp_enforce_contacts_only_scope() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    isolated boolean;
    revision bigint;
    has_tools boolean;
BEGIN
    SELECT contacts_only, contact_revision, cardinality(contact_tools)>0
      INTO STRICT isolated, revision, has_tools
      FROM mcp_clients WHERE id=NEW.client_id FOR SHARE;
    IF isolated THEN
        IF NEW.scope IS DISTINCT FROM 'mcp:contacts'
           OR NEW.contact_revision IS DISTINCT FROM revision OR NOT has_tools THEN
            RAISE EXCEPTION 'Expected consent for the current contact profile' USING ERRCODE='23514';
        END IF;
    ELSIF NEW.scope ~ '(^|[[:space:]])mcp:contacts($|[[:space:]])' THEN
        -- Messaging grants keep their original scope. Optional Contact
        -- consent is represented separately by contact_revision.
        RAISE EXCEPTION 'Unexpected contacts-only scope' USING ERRCODE='23514';
    END IF;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER mcp_contacts_only_code BEFORE INSERT OR UPDATE OF scope,client_id,contact_revision
    ON mcp_oauth_codes FOR EACH ROW EXECUTE FUNCTION mcp_enforce_contacts_only_scope();
CREATE TRIGGER mcp_contacts_only_session BEFORE INSERT OR UPDATE OF scope,client_id,contact_revision
    ON mcp_sessions FOR EACH ROW EXECUTE FUNCTION mcp_enforce_contacts_only_scope();
