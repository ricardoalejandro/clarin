package database

const aiAgentLimitsMigrationCheck = `WITH required(col,kind,initial) AS (VALUES
 ('limits_revision','bigint','0'),
 ('account_daily_limit','integer','1000'),
 ('private_daily_limit','integer','1000'),
 ('account_minute_limit','integer','20'),
 ('private_minute_limit','integer','5'),
 ('chat_ten_minutes_limit','integer','8')
), guards(rel,guard,definition) AS (VALUES
 ('ai_bot_credentials','ai_limits_revision','CHECK ((limits_revision >= 0))'),
 ('ai_bot_credentials','ai_limits_account_daily','CHECK (((account_daily_limit >= 1) AND (account_daily_limit <= 100000)))'),
 ('ai_bot_credentials','ai_limits_private_daily','CHECK (((private_daily_limit >= 1) AND (private_daily_limit <= 100000)))'),
 ('ai_bot_credentials','ai_limits_account_minute','CHECK (((account_minute_limit >= 1) AND (account_minute_limit <= 1000)))'),
 ('ai_bot_credentials','ai_limits_private_minute','CHECK (((private_minute_limit >= 1) AND (private_minute_limit <= 1000)))'),
 ('ai_bot_credentials','ai_limits_chat_ten_minutes','CHECK (((chat_ten_minutes_limit >= 1) AND (chat_ten_minutes_limit <= 1000)))'),
 ('ai_bot_credentials','ai_limits_shared_daily','CHECK ((private_daily_limit <= account_daily_limit))'),
 ('ai_bot_credentials','ai_limits_shared_minute','CHECK ((private_minute_limit <= account_minute_limit))'),
 ('ai_bot_publications','ai_limits_publication_daily','CHECK (((daily_limit >= 1) AND (daily_limit <= 100000)))')
)
SELECT NOT EXISTS (
 SELECT FROM required r WHERE NOT EXISTS (
  SELECT FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
  WHERE a.attrelid=to_regclass('ai_bot_credentials') AND a.attname=r.col
    AND NOT a.attisdropped AND a.attnotnull AND format_type(a.atttypid,a.atttypmod)=r.kind
    AND pg_get_expr(d.adbin,d.adrelid)=r.initial))
 AND NOT EXISTS (
  SELECT FROM guards g WHERE NOT EXISTS (
   SELECT FROM pg_constraint c WHERE c.conrelid=to_regclass(g.rel) AND c.conname=g.guard
    AND c.contype='c' AND c.convalidated AND pg_get_constraintdef(c.oid)=g.definition))
 AND NOT EXISTS (
  SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_bot_publications')
   AND conname='ai_bot_publications_daily_limit_check')`
