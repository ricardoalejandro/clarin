-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The previous backend and its schema verifier require the original column,
-- its 7-day maximum and its default. Keep that column authoritative for zero
-- and shorter policies. Only its upper bound can opt into a longer period.
ALTER TABLE accounts
    ADD COLUMN trusted_session_extended_idle_minutes integer NOT NULL DEFAULT 43200
    CONSTRAINT accounts_trusted_session_extended_idle_check
    CHECK (trusted_session_extended_idle_minutes BETWEEN 10080 AND 43200);

-- Keep explicit choices (including a recorded change back to seven days).
-- A change to the shared timeout alone is not a trusted-policy override.
UPDATE accounts AS a
SET trusted_session_extended_idle_minutes = 10080
WHERE a.trusted_session_idle_timeout_minutes < 10080
   OR EXISTS (
       SELECT 1 FROM security_events e
       WHERE e.account_id = a.id AND e.type = 'account_session_policy_changed'
         AND e.metadata->>'trusted_idle_timeout_minutes' = '10080'
         AND e.metadata->>'previous_trusted_idle_timeout_minutes' <> '10080'
   );
