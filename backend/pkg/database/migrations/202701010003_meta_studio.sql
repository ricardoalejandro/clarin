-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Outbound Meta authorization is deliberately independent from inbound
-- Clarín MCP grants. Removing membership also removes holders' credentials.
CREATE TABLE meta_studio_logins (
  id uuid PRIMARY KEY,
  user_id uuid NOT NULL,
  account_id uuid NOT NULL,
  provider text NOT NULL CHECK (provider IN ('ads','social')),
  session_hash text NOT NULL,
  nonce_hash text NOT NULL UNIQUE,
  sealed_login bytea NOT NULL,
  sealed_code bytea,
  expires_at timestamptz NOT NULL DEFAULT now()+interval '10 minutes',
  FOREIGN KEY (user_id,account_id) REFERENCES user_accounts(user_id,account_id) ON DELETE CASCADE,
  UNIQUE (account_id,user_id,provider,session_hash)
);
CREATE INDEX meta_studio_login_expiry ON meta_studio_logins(expires_at);

CREATE TABLE meta_studio_connections (
  user_id uuid NOT NULL,
  account_id uuid NOT NULL,
  provider text NOT NULL CHECK (provider IN ('ads','social')),
  generation uuid NOT NULL,
  connection_type text NOT NULL CHECK(connection_type IN ('oauth','token')),
  secret bytea NOT NULL,
  catalog bytea NOT NULL,
  can_write boolean NOT NULL DEFAULT false,
  expires_at timestamptz,
  connected_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (account_id,user_id,provider),
  FOREIGN KEY (user_id,account_id) REFERENCES user_accounts(user_id,account_id) ON DELETE CASCADE
);

CREATE TABLE meta_studio_operations (
  id uuid PRIMARY KEY,
  user_id uuid NOT NULL,
  account_id uuid NOT NULL,
  provider text NOT NULL CHECK (provider IN ('ads','social')),
  action text NOT NULL,
  mode text NOT NULL CHECK(mode IN ('create','change','audience','delete','spend','publish')),
  title bytea NOT NULL,
  revision bigint NOT NULL DEFAULT 1 CHECK (revision>0),
  state text NOT NULL DEFAULT 'draft' CHECK (state IN
    ('draft','review','queued','scheduled','running','waiting','completed','failed','unknown','cancelled')),
  generation uuid,
  review_session text,
  review_until timestamptz,
  content bytea NOT NULL,
  progress bytea,
  awaiting_confirmation boolean NOT NULL DEFAULT false CHECK (NOT awaiting_confirmation OR state IN ('waiting','running')),
  result bytea,
  feedback text NOT NULL DEFAULT '',
  scheduled_at timestamptz,
  approved_at timestamptz,
  due_at timestamptz,
  lease uuid,
  steps int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (user_id,account_id) REFERENCES user_accounts(user_id,account_id) ON DELETE CASCADE,
  CHECK (state<>'review' OR (generation IS NOT NULL AND review_session IS NOT NULL AND review_until IS NOT NULL)),
  CHECK (state NOT IN ('queued','scheduled','running','waiting','completed','unknown') OR (approved_at IS NOT NULL AND generation IS NOT NULL)),
  CHECK ((state='running')=(lease IS NOT NULL)),
  CHECK (state NOT IN ('scheduled','queued','waiting') OR due_at IS NOT NULL)
);
CREATE INDEX meta_studio_agenda ON meta_studio_operations(account_id,user_id,scheduled_at,id) WHERE state='scheduled';
CREATE INDEX meta_studio_owner ON meta_studio_operations(account_id,user_id,updated_at DESC,id DESC);
CREATE INDEX meta_studio_queue ON meta_studio_operations(due_at,id)
  WHERE state IN ('queued','scheduled','waiting');
CREATE INDEX meta_studio_inflight ON meta_studio_operations(updated_at)
  WHERE state='running';
