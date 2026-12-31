package database

const eventSessionsCheck = `
SELECT count(*)=2 AND EXISTS (
 SELECT FROM pg_attribute WHERE attrelid='ai_chat_requests'::regclass AND attname='channel_consent'
  AND NOT attisdropped AND atttypid='boolean'::regtype AND NOT attnotnull AND NOT atthasdef
) FROM (VALUES
  ('events'::regclass, 'session_dates', 'events_session_dates_bound', 8),
  ('ai_chat_requests'::regclass, 'extra_dates', 'ai_chat_requests_extra_dates_bound', 7)
) AS cfg(rel,col,rule,cap)
JOIN pg_attribute a ON a.attrelid=cfg.rel AND a.attname=cfg.col AND NOT a.attisdropped
JOIN pg_constraint c ON c.conrelid=cfg.rel AND c.conname=cfg.rule AND c.contype='c' AND c.convalidated
WHERE a.atttypid='jsonb'::regtype AND NOT a.attnotnull AND NOT a.atthasdef
  AND regexp_replace(pg_get_expr(c.conbin,c.conrelid),'[ ()]','','g') =
    format('jsonb_typeof%s=''array''::textANDjsonb_array_length%s>=1ANDjsonb_array_length%s<=%s',cfg.col,cfg.col,cfg.col,cfg.cap)`
