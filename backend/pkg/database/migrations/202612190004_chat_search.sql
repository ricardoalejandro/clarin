-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- Keep the source text unchanged for display. Search keys omit punctuation
-- and spacing, fold Spanish accents and compare composed Unicode consistently.
-- +goose StatementBegin
CREATE FUNCTION clarin_chat_key(value text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
  SELECT regexp_replace(lower(translate(normalize(coalesce(value,''), NFC),
    'ÁÉÍÓÚÜÑáéíóúüñ','aeiouunaeiouun')), '[^[:alnum:]]+', '', 'g')
$$;
-- +goose StatementEnd

-- Spaces between independent keys prevent matches straddling two fields.
CREATE INDEX idx_chat_search_messages ON messages USING gin
    ((clarin_chat_key(body) || ' ' || clarin_chat_key(media_filename)) gin_trgm_ops)
    WHERE NOT coalesce(is_revoked,false) AND NOT coalesce(is_view_once,false);
CREATE INDEX idx_chat_search_account_time ON messages(account_id,timestamp DESC,id DESC)
    WHERE NOT coalesce(is_revoked,false) AND NOT coalesce(is_view_once,false);
CREATE INDEX idx_chat_search_contacts ON contacts USING gin
    ((clarin_chat_key(custom_name) || ' ' || clarin_chat_key(name) || ' ' ||
      clarin_chat_key(last_name) || ' ' || clarin_chat_key(short_name) || ' ' ||
      clarin_chat_key(push_name) || ' ' || clarin_chat_key(company)) gin_trgm_ops);
CREATE INDEX idx_chat_search_name ON chats USING gin (clarin_chat_key(name) gin_trgm_ops)
    WHERE canonical_chat_id IS NULL;
