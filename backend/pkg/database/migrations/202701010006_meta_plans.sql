-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Private editorial organization only. A plan does not own an operation's
-- lifecycle, approval, result or budget. Existing operations stay ungrouped.
CREATE TABLE meta_studio_plans (
    account_id uuid NOT NULL,
    user_id uuid NOT NULL,
    id uuid NOT NULL,
    brief bytea NOT NULL,
    revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (account_id,user_id,id),
    FOREIGN KEY (user_id,account_id) REFERENCES user_accounts(user_id,account_id) ON DELETE CASCADE
);
CREATE INDEX meta_studio_plan_list ON meta_studio_plans(account_id,user_id,created_at DESC,id DESC);

ALTER TABLE meta_studio_operations ADD COLUMN plan_id uuid;
ALTER TABLE meta_studio_operations ADD CONSTRAINT meta_studio_operation_plan
    FOREIGN KEY (account_id,user_id,plan_id) REFERENCES meta_studio_plans(account_id,user_id,id) ON DELETE NO ACTION;
CREATE INDEX meta_studio_plan_items ON meta_studio_operations(account_id,user_id,plan_id,updated_at DESC,id DESC)
    WHERE plan_id IS NOT NULL;
