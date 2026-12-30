package database

const aiAgentReplyFallbackMigrationCheck = `SELECT EXISTS(
 SELECT FROM pg_attribute a JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
 WHERE a.attrelid=to_regclass('ai_bot_runs') AND a.attname='reply_fallback'
   AND NOT a.attisdropped AND a.attnotnull AND format_type(a.atttypid,a.atttypmod)='text'
   AND pg_get_expr(d.adbin,d.adrelid)='''''::text')
 AND EXISTS(SELECT FROM pg_constraint WHERE conrelid=to_regclass('ai_bot_runs') AND convalidated
    AND conname='ai_run_reply_fallback' AND pg_get_constraintdef(oid) LIKE '%reply_fallback%model%image%limit%')`
