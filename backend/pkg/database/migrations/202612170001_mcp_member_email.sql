-- +goose Up
SET LOCAL lock_timeout = '5s';

-- A profile belongs to the authorized number in this connection only.
ALTER TABLE mcp_notice_members ADD COLUMN email text;

-- Existing codes, refresh tokens and subscriptions retain their original
-- disclosure. Only a new authorization may share member profiles
-- and allow private self-reminders with delegated notices.
ALTER TABLE mcp_event_code_grants
    ADD COLUMN include_member_services boolean NOT NULL DEFAULT false;
ALTER TABLE mcp_event_session_grants
    ADD COLUMN include_member_services boolean NOT NULL DEFAULT false;
