-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Immutable, account-scoped material explicitly approved for customers.
-- The agent-facing id never identifies the underlying storage object.
CREATE TABLE ai_agent_images (
    id uuid PRIMARY KEY,
    account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    user_id uuid NOT NULL,
    media_asset_id uuid NOT NULL,
    filename text NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 150),
    extension text NOT NULL CHECK (extension IN ('.jpg','.png')),
    digest bytea NOT NULL CHECK (octet_length(digest)=32),
    thumbnail bytea NOT NULL CHECK (octet_length(thumbnail) BETWEEN 30 AND 25000),
    status text NOT NULL DEFAULT 'uploading',
    created_at timestamptz NOT NULL DEFAULT now(),
    cleanup_after timestamptz DEFAULT now()+interval '1 hour',
    UNIQUE (account_id,media_asset_id),
    UNIQUE (account_id,digest),
    FOREIGN KEY (account_id,media_asset_id) REFERENCES media_assets(account_id,id),
    CONSTRAINT ai_image_identity CHECK (id<>media_asset_id),
    CONSTRAINT ai_image_lifecycle CHECK (
        (status='ready' AND cleanup_after IS NULL)
        OR (status='uploading' AND cleanup_after IS NOT NULL)
    )
);
CREATE INDEX ai_image_cleanup ON ai_agent_images(cleanup_after,id) WHERE cleanup_after IS NOT NULL;
CREATE TRIGGER clarin_storage_inventory_change
AFTER INSERT OR UPDATE OR DELETE ON ai_agent_images FOR EACH ROW
EXECUTE FUNCTION clarin_storage_inventory_source_change('direct','media_asset_id','account_id,media_asset_id,status');
