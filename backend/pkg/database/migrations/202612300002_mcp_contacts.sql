-- +goose Up
SET LOCAL lock_timeout = '5s';

-- References belong to an account and an external namespace, not to a
-- particular connection. A grant can rotate without reimporting its data.
CREATE TABLE contact_external_refs (
 account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 contact_id uuid NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
 source text NOT NULL CHECK (length(source) BETWEEN 1 AND 64),
 external_id text NOT NULL CHECK (length(external_id) BETWEEN 1 AND 200),
 source_version text NOT NULL DEFAULT '' CHECK (length(source_version)<=200),
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(account_id,source,external_id)
);
CREATE INDEX contact_external_owner ON contact_external_refs(account_id,contact_id);
ALTER TABLE interactions
 ADD COLUMN external_source text,
 ADD COLUMN external_id text,
 ADD COLUMN external_timestamp timestamptz,
 ADD COLUMN external_author text;
CREATE UNIQUE INDEX interaction_external_item ON interactions(account_id,external_source,external_id)
 WHERE external_id IS NOT NULL;

-- Store short receipts, never a copy of the contact or observation data.
CREATE TABLE mcp_contact_operations (
 account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 user_id uuid NOT NULL,
 client_id uuid NOT NULL,
 tool text NOT NULL,
 key_hash text NOT NULL,
 request_hash text NOT NULL,
 result jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(account_id,user_id,client_id,tool,key_hash)
);
CREATE INDEX mcp_contact_google_active ON mcp_contact_operations(account_id,(result->>'contact_id'))
 WHERE tool='sync_contact_google' AND result->>'status' IN ('processing','uncertain');
