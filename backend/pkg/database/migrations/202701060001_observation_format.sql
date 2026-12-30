-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Formatting is opt-in. Preserve literal text in historical notes and in
-- inserts from clients which do not specify a format.
ALTER TABLE interactions ADD COLUMN formatted BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE program_session_observations ADD COLUMN formatted BOOLEAN NOT NULL DEFAULT FALSE;
