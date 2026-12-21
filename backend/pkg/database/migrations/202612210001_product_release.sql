-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The product release belongs to the login across devices and accounts.
-- It contains only the public release ordinal, never any tenant information.
ALTER TABLE users ADD COLUMN seen_product_release bigint NOT NULL DEFAULT 0;
