-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Only explicitly opted-in logins use this policy. Zero prohibits trusted logins.
ALTER TABLE accounts
    ADD COLUMN trusted_session_idle_timeout_minutes integer NOT NULL DEFAULT 10080
    CONSTRAINT accounts_trusted_session_idle_timeout_check
    CHECK (trusted_session_idle_timeout_minutes = 0 OR trusted_session_idle_timeout_minutes BETWEEN 5 AND 10080);
