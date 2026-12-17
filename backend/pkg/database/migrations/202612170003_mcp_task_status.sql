-- +goose Up
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';

-- Delivery is one HTTP attempt. A task can continue after its acknowledgement.
-- Existing events must never be replayed or marked read during an upgrade.
ALTER TABLE mcp_event_outbox
    ADD COLUMN task_status text,
    ADD COLUMN task_updated_at timestamptz,
    ADD COLUMN task_read_at timestamptz,
    ADD CONSTRAINT mcp_task_status_valid CHECK (
        task_status IN ('processing','progress','waiting_user','completed','failed','cancelled')
    );
CREATE INDEX mcp_dot_activity ON mcp_event_outbox(task_updated_at)
    WHERE task_updated_at IS NOT NULL;
