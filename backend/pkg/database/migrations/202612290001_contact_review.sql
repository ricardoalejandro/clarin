-- +goose Up
SET LOCAL lock_timeout = '5s';
-- A review is scoped to a single actor and account. Only completed operations
-- have a recovery snapshot. It is never part of the public history response.
CREATE TABLE contact_review_operations (
 account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 id uuid NOT NULL DEFAULT gen_random_uuid(),
 actor_id uuid NOT NULL,
 kind text NOT NULL CHECK (kind IN ('contacts','chats')),
 keep_id uuid NOT NULL,
 members uuid[] NOT NULL,
 version text NOT NULL,
 issued_at timestamptz NOT NULL DEFAULT now(),
 applied_at timestamptz,
 intent text,
 recovery jsonb,
 PRIMARY KEY(account_id,id),
 CHECK((applied_at IS NULL) = (intent IS NULL))
);
CREATE INDEX contact_review_history ON contact_review_operations(account_id,applied_at DESC,id) WHERE applied_at IS NOT NULL;
CREATE INDEX contact_review_expiry ON contact_review_operations(account_id,issued_at) WHERE applied_at IS NULL;
CREATE TABLE contact_review_decisions (
 account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 first_id uuid NOT NULL, second_id uuid NOT NULL,
 evidence text NOT NULL,
 decision text NOT NULL CHECK (decision IN ('dismiss','conflict')),
 actor_id uuid NOT NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(account_id,first_id,second_id),
 CHECK (first_id<=second_id)
);
-- This is a search projection only. Names never acquire routing authority.
CREATE TABLE contact_review_names (
 account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
 contact_id uuid NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
 label text NOT NULL,
 PRIMARY KEY(account_id,contact_id,label)
);
