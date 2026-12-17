-- +goose Up
SET LOCAL lock_timeout = '5s';

-- A code issued before this release never approves a permission upgrade.
-- The digest pins the verified destination without storing a second callback or key.
ALTER TABLE mcp_event_code_grants ADD COLUMN reconnect_binding bytea;
