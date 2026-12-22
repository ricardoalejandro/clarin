-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Provision the policy in the account transaction, including signups handled
-- by the previous server during a rolling release.
-- +goose StatementBegin
CREATE FUNCTION init_event_membership_policy() RETURNS trigger
LANGUAGE plpgsql SET search_path FROM CURRENT AS $$
BEGIN
    INSERT INTO event_membership_policy_state (account_id, enabled_at)
    VALUES (NEW.id, NOW())
    ON CONFLICT (account_id) DO NOTHING;
    RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER init_event_membership_policy
    AFTER INSERT ON accounts
    FOR EACH ROW EXECUTE FUNCTION init_event_membership_policy();

ALTER TABLE event_membership_policy_state ALTER COLUMN mode SET DEFAULT 'strict';

-- Only fill gaps. Existing audit-only policies must be reviewed per account
-- before enabling automatic enrollment or deactivation.
INSERT INTO event_membership_policy_state (account_id, enabled_at)
SELECT id, NOW() FROM accounts
ON CONFLICT (account_id) DO NOTHING;
