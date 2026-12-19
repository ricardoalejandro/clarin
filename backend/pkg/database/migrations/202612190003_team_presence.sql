-- +goose Up
SET LOCAL lock_timeout = '5s';

-- One record per visible member and Lima calendar day. Merge minute masks
-- across sessions so reconnects, duplicated samples and multiple tabs are safe.
CREATE TABLE team_presence_days (
    account_id uuid NOT NULL,
    day date NOT NULL,
    user_id uuid NOT NULL,
    connected bit(1440) NOT NULL,
    active bit(1440) NOT NULL,
    last_activity_at timestamptz NOT NULL,
    PRIMARY KEY (account_id, day, user_id),
    FOREIGN KEY (user_id, account_id) REFERENCES user_accounts(user_id, account_id) ON DELETE CASCADE,
    CHECK ((connected & active) = active)
);
