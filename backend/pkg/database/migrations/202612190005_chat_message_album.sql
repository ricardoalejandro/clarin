-- +goose Up
SET LOCAL lock_timeout = '5s';
-- Preserve provider linkage only. There is no reliable backfill for old rows.
ALTER TABLE messages
    ADD COLUMN album_id varchar(160),
    ADD COLUMN album_index integer;
