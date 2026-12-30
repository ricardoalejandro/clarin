-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Media is account-owned inventory even after a user loses membership.
-- Only their authenticated, active membership can read or publish a file.
-- The external id must never be a generic media_assets identifier.
CREATE TABLE meta_studio_assets (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    user_id uuid NOT NULL,
    membership_id uuid REFERENCES user_accounts(id) ON DELETE SET NULL,
    media_asset_id uuid NOT NULL,
    filename text NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 150),
    extension text NOT NULL CHECK (extension IN ('.jpg','.png','.mp4','.mov')),
    digest bytea NOT NULL CHECK (octet_length(digest)=32),
    etag text NOT NULL DEFAULT '',
    thumbnail bytea CHECK (thumbnail IS NULL OR octet_length(thumbnail) BETWEEN 30 AND 25000),
    status text NOT NULL DEFAULT 'uploading',
    created_at timestamptz NOT NULL DEFAULT now(),
    cleanup_after timestamptz DEFAULT now()+interval '1 hour',
    UNIQUE (account_id,media_asset_id),
    FOREIGN KEY (account_id,media_asset_id) REFERENCES media_assets(account_id,id),
    CONSTRAINT meta_asset_identity CHECK (id<>media_asset_id),
    CONSTRAINT meta_asset_lifecycle CHECK (
        (status='ready' AND cleanup_after IS NULL AND char_length(etag) BETWEEN 1 AND 200)
        OR (status IN ('uploading','deleting') AND cleanup_after IS NOT NULL AND etag='')
    )
);
CREATE INDEX meta_asset_library ON meta_studio_assets(account_id,user_id,created_at DESC,id DESC) WHERE status='ready';
CREATE INDEX meta_asset_owner ON meta_studio_assets(account_id,user_id,id);
CREATE INDEX meta_asset_member ON meta_studio_assets(membership_id) WHERE membership_id IS NOT NULL;
CREATE INDEX meta_asset_cleanup ON meta_studio_assets(cleanup_after,id) WHERE cleanup_after IS NOT NULL;
-- Integrate with the same incremental, tenant-scoped private inventory as work attachments.
CREATE TRIGGER clarin_storage_inventory_change
AFTER INSERT OR UPDATE OR DELETE ON meta_studio_assets FOR EACH ROW
EXECUTE FUNCTION clarin_storage_inventory_source_change('direct','media_asset_id','account_id,media_asset_id,status');
