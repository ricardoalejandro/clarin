-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Existing connections get an empty allowlist. Old codes and sessions have
-- no consent. Their WhatsApp permissions and stored OAuth scopes do not change.
ALTER TABLE mcp_clients
    ADD COLUMN contact_tools text[] NOT NULL DEFAULT '{}'::text[],
    ADD COLUMN contact_revision bigint NOT NULL DEFAULT 1,
    ADD CONSTRAINT mcp_client_contact_policy CHECK (
        contact_revision > 0 AND cardinality(contact_tools) <= 12
        AND array_position(contact_tools,NULL) IS NULL
        AND contact_tools <@ ARRAY['search_contacts','get_contact','lookup_contacts',
            'create_contact','update_contact','list_contact_tags','create_contact_tag',
            'set_contact_tags','list_contact_observations','add_contact_observation',
            'get_contact_google_sync','sync_contact_google']::text[]
    );
ALTER TABLE mcp_oauth_codes ADD COLUMN contact_revision bigint;
ALTER TABLE mcp_sessions ADD COLUMN contact_revision bigint;

-- A disable/enable cycle must never reactivate a session, even across a
-- rollback to an earlier worker which knows only the messaging profile.
-- +goose StatementBegin
CREATE FUNCTION mcp_track_contact_policy() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.contact_tools IS DISTINCT FROM OLD.contact_tools
       OR NEW.account_id IS DISTINCT FROM OLD.account_id
       OR (cardinality(OLD.contact_tools)>0 AND
           (NEW.send_only IS DISTINCT FROM OLD.send_only OR NEW.events_enabled IS DISTINCT FROM OLD.events_enabled)) THEN
        NEW.contact_revision := OLD.contact_revision + 1;
    ELSE
        NEW.contact_revision := OLD.contact_revision;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER mcp_contact_policy_revision BEFORE UPDATE OF contact_tools,contact_revision,account_id,send_only,events_enabled
    ON mcp_clients FOR EACH ROW EXECUTE FUNCTION mcp_track_contact_policy();
