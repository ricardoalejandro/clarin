package database

// Latest run reads use ai_bot_conversation(account_id, chat_id, created_at).
const aiHandoffMigrationCheck = `SELECT
    (SELECT count(*)=2 FROM pg_attribute a
       JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum
       WHERE a.attrelid='ai_bot_runs'::regclass AND a.attname IN ('handoff_reason','handoff_action')
       AND a.attnotnull AND NOT a.attisdropped AND a.atttypid='text'::regtype
       AND pg_get_expr(d.adbin,d.adrelid)='''''::text')
    AND EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid='ai_bot_runs'::regclass
       AND a.attname='confirmation_expires_at' AND a.atttypid='timestamptz'::regtype
       AND NOT a.attnotnull AND NOT a.atthasdef AND NOT a.attisdropped)
    AND EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid='ai_bot_runs'::regclass
       AND a.attname='burst_inputs' AND a.atttypid='uuid[]'::regtype
       AND NOT a.attnotnull AND NOT a.atthasdef AND NOT a.attisdropped)
    AND (SELECT count(*)=4 FROM pg_constraint WHERE conrelid='ai_bot_runs'::regclass AND convalidated AND contype='c'
       AND ((conname='ai_handoff_reason' AND pg_get_constraintdef(oid) LIKE '%handoff_reason%requested%accepted%declined%policy%opt_out%unsafe%loop%')
        OR (conname='ai_handoff_action' AND pg_get_constraintdef(oid) LIKE '%handoff_action%prompt%offer%notice%decline%')
        OR (conname='ai_burst_inputs' AND pg_get_constraintdef(oid) LIKE '%burst_inputs%incoming_id%cardinality(burst_inputs)%6%array_position%incoming_id%')
        OR (conname='ai_handoff_expiry' AND pg_get_constraintdef(oid) LIKE '%confirmation_expires_at IS NULL%state%sent%handoff_action%offer%prompt%outgoing_id IS NOT NULL%')))`
