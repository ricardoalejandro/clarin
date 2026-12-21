-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The old column remains authoritative for disabled or shorter policies.
-- At its seven-day ceiling, absent overrides use the new 30-day default.
-- A previous backend continues to enforce at most seven days on new logins.
CREATE TABLE account_trusted_session_policies (
    account_id uuid PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    extended_idle_minutes integer NOT NULL DEFAULT 43200
        CONSTRAINT trusted_session_extension_range CHECK (extended_idle_minutes BETWEEN 10080 AND 43200)
);

-- Preserve only explicit choices, including a recorded return to seven days.
-- Editing the shared timeout alone is not a trusted-policy override.
INSERT INTO account_trusted_session_policies (account_id, extended_idle_minutes)
SELECT a.id, 10080
FROM accounts a
WHERE a.trusted_session_idle_timeout_minutes < 10080
   OR EXISTS (
       SELECT 1 FROM security_events e
       WHERE e.account_id = a.id AND e.type = 'account_session_policy_changed'
         AND e.metadata->>'trusted_idle_timeout_minutes' = '10080'
         AND e.metadata->>'previous_trusted_idle_timeout_minutes' <> '10080'
   );
