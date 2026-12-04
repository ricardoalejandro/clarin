DO $private_lines$
BEGIN
    PERFORM pg_advisory_xact_lock(hashtext('private_line_history_v1'));
    IF EXISTS (SELECT 1 FROM migration_flags WHERE key='private_line_history_v1') THEN RETURN; END IF;
    -- One consistent view of the last legacy write, including late receipts.
    LOCK TABLE chats, messages, message_reactions IN SHARE ROW EXCLUSIVE MODE;
    CREATE TEMP TABLE line_sources ON COMMIT DROP AS
      SELECT id,account_id,jid,device_id,contact_id,attention_through_id
      FROM chats WHERE channel_key='whatsapp_web' AND canonical_chat_id IS NULL
        AND (jid LIKE '%@s.whatsapp.net' OR jid LIKE '%@lid');
    CREATE UNIQUE INDEX ON line_sources(id);
    INSERT INTO contacts(account_id,jid,name,is_group)
      SELECT DISTINCT ON (s.account_id,s.jid) s.account_id,s.jid,c.name,false
      FROM line_sources s JOIN chats c ON c.id=s.id
      WHERE NOT EXISTS(SELECT FROM contacts ct WHERE ct.account_id=s.account_id AND ct.id=c.contact_id)
      ON CONFLICT(account_id,jid) DO NOTHING;
    UPDATE chats c SET contact_id=ct.id FROM line_sources s JOIN contacts ct ON ct.account_id=s.account_id AND ct.jid=s.jid
      WHERE c.id=s.id AND NOT EXISTS(SELECT FROM contacts parent WHERE parent.account_id=c.account_id AND parent.id=c.contact_id);
    CREATE TEMP TABLE line_devices ON COMMIT DROP AS
      SELECT d.account_id,d.id,clarin_device_chat_channel(d.account_id,d.id) AS current_channel,
             CASE WHEN count(DISTINCT e.owner_id)=1 THEN 'whatsapp_web_owner:'||min(e.owner_id::text)
                  WHEN count(e.owner_id)=0 THEN 'whatsapp_web_device:'||d.id::text END AS historical_channel
      FROM devices d LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id
      WHERE coalesce(nullif(d.provider,''),'whatsapp_web')='whatsapp_web'
      GROUP BY d.account_id,d.id;
    CREATE UNIQUE INDEX ON line_devices(account_id,id);
    CREATE TEMP TABLE line_authors ON COMMIT DROP AS
      SELECT o.account_id,a.jid,'whatsapp_web_owner:'||min(o.id::text) AS channel
      FROM whatsapp_conversation_owners o CROSS JOIN LATERAL (VALUES(o.own_pn),(o.own_lid)) a(jid)
      WHERE a.jid IS NOT NULL GROUP BY o.account_id,a.jid HAVING count(DISTINCT o.id)=1;
    CREATE UNIQUE INDEX ON line_authors(account_id,jid);
    CREATE TEMP TABLE line_receipts ON COMMIT DROP AS
      SELECT r.account_id,r.message_id,'whatsapp_web_owner:'||min(e.owner_id::text) AS channel
      FROM (SELECT account_id,message_id,sender_epoch_id FROM mcp_direct_sends
            UNION ALL SELECT account_id,message_id,sender_epoch_id FROM mcp_chat_approvals) r
      JOIN whatsapp_device_owner_epochs e ON e.account_id=r.account_id AND e.id=r.sender_epoch_id
      WHERE r.message_id IS NOT NULL GROUP BY r.account_id,r.message_id HAVING count(DISTINCT e.owner_id)=1;
    CREATE UNIQUE INDEX ON line_receipts(account_id,message_id);

    -- A missing physical device stays missing. A verified author can identify the line.
    -- Old history imports could translate LIDs with a shared map; require independent
    -- evidence for those imports and for rows whose producer is unknown.
    CREATE TEMP TABLE line_messages ON COMMIT DROP AS
      SELECT s.id AS source_id,m.id,m.message_id,m.account_id,
             CASE WHEN m.provider='whatsapp_web' THEN
               CASE WHEN d.historical_channel LIKE 'whatsapp_web_owner:%' AND a.channel IS NOT NULL AND d.historical_channel<>a.channel THEN NULL
                    WHEN r.channel IS NOT NULL AND ((a.channel IS NOT NULL AND a.channel<>r.channel)
                         OR (d.historical_channel LIKE 'whatsapp_web_owner:%' AND d.historical_channel<>r.channel)) THEN NULL
                    ELSE coalesce(r.channel,d.historical_channel,
                        CASE WHEN m.is_from_me AND (m.sender->>'origin' IN ('manual','quick_reply','mcp','whatsapp_external')
                             OR (m.sender->>'origin'='history' AND m.from_jid LIKE '%@lid'))
                             THEN a.channel END) END
             END AS channel
      FROM line_sources s JOIN messages m ON m.account_id=s.account_id AND m.chat_id=s.id
      LEFT JOIN line_devices d ON d.account_id=s.account_id AND d.id=m.device_id
      LEFT JOIN line_authors a ON m.is_from_me AND a.account_id=m.account_id
        AND a.jid=regexp_replace(lower(trim(m.from_jid)),':[0-9]+@','@')
      LEFT JOIN line_receipts r ON r.account_id=m.account_id AND r.message_id=m.id;
    CREATE UNIQUE INDEX ON line_messages(id);
    CREATE INDEX ON line_messages(source_id,channel);
    CREATE INDEX ON line_messages(account_id,message_id) WHERE channel IS NOT NULL;
    ANALYZE line_messages;
    -- Corroborate older outgoing rows with the independently received copy. Require
    -- both reversed endpoints and the same provider stanza inside this account.
    UPDATE line_messages original SET channel=proved.channel
    FROM (
      SELECT outgoing.id,min(author.channel) AS channel
      FROM line_messages outgoing JOIN messages sent ON sent.id=outgoing.id
      JOIN line_sources dest ON dest.id=outgoing.source_id
      JOIN line_authors author ON author.account_id=sent.account_id
         AND author.jid=regexp_replace(lower(trim(sent.from_jid)),':[0-9]+@','@')
      JOIN line_authors recipient ON recipient.account_id=sent.account_id AND recipient.jid=dest.jid
      JOIN line_messages received ON received.account_id=outgoing.account_id AND received.message_id=outgoing.message_id
         AND received.id<>outgoing.id AND received.channel=recipient.channel
      JOIN messages inbound ON inbound.id=received.id AND NOT inbound.is_from_me
      JOIN line_sources reverse ON reverse.id=received.source_id AND reverse.jid=author.jid
      WHERE outgoing.channel IS NULL AND sent.device_id IS NULL AND sent.is_from_me
        AND sent.provider='whatsapp_web' AND NOT EXISTS (SELECT FROM line_receipts r WHERE r.account_id=sent.account_id AND r.message_id=sent.id)
      GROUP BY outgoing.id HAVING count(DISTINCT author.channel)=1
    ) proved WHERE original.id=proved.id;
    CREATE TEMP TABLE line_routes ON COMMIT DROP AS
      WITH channels AS (
        SELECT DISTINCT s.id AS source_id,s.account_id,
          coalesce(m.channel,CASE WHEN m.id IS NULL THEN d.current_channel END,'whatsapp_web') AS channel,
          d.current_channel AS previous_channel
        FROM line_sources s LEFT JOIN line_messages m ON m.source_id=s.id
        LEFT JOIN line_devices d ON d.account_id=s.account_id AND d.id=s.device_id
      ), ranked AS (
        SELECT *,row_number() OVER (PARTITION BY source_id ORDER BY (channel='whatsapp_web') DESC,
              (channel IS NOT DISTINCT FROM previous_channel) DESC,channel) AS priority FROM channels
      ) SELECT r.source_id,r.account_id,r.channel,
          CASE WHEN priority=1 THEN source_id ELSE gen_random_uuid() END AS target_id,
          (SELECT d.id FROM line_devices d WHERE d.account_id=r.account_id AND d.current_channel=r.channel
           ORDER BY (d.id=s.device_id) DESC NULLS LAST,d.id LIMIT 1) AS device_id
        FROM ranked r JOIN line_sources s ON s.id=r.source_id;
    CREATE UNIQUE INDEX ON line_routes(source_id,channel);
    ANALYZE line_routes;
    UPDATE chats c SET channel_key=r.channel,device_id=r.device_id
      FROM line_routes r WHERE c.id=r.target_id AND c.account_id=r.account_id
      AND (c.channel_key,c.device_id) IS DISTINCT FROM (r.channel,r.device_id);
    INSERT INTO chats(id,account_id,device_id,contact_id,jid,name,channel_key,is_archived,is_pinned,created_at)
      SELECT r.target_id,c.account_id,r.device_id,c.contact_id,c.jid,c.name,r.channel,c.is_archived,c.is_pinned,c.created_at
      FROM line_routes r JOIN chats c ON c.id=r.source_id AND c.account_id=r.account_id WHERE r.target_id<>c.id;
    INSERT INTO chat_tags(chat_id,tag_id)
      SELECT r.target_id,t.tag_id FROM line_routes r JOIN chat_tags t ON t.chat_id=r.source_id WHERE r.target_id<>r.source_id;
    INSERT INTO chat_user_preferences(account_id,user_id,chat_id,is_pinned,pinned_at,version)
      SELECT r.account_id,p.user_id,r.target_id,p.is_pinned,p.pinned_at,p.version FROM line_routes r
      JOIN chat_user_preferences p ON p.account_id=r.account_id AND p.chat_id=r.source_id WHERE r.target_id<>r.source_id;
    CREATE TEMP TABLE line_moves ON COMMIT DROP AS
      SELECT m.id,m.message_id,m.account_id,m.source_id,r.target_id FROM line_messages m JOIN line_routes r
        ON r.source_id=m.source_id AND r.channel=coalesce(m.channel,'whatsapp_web') WHERE r.target_id<>m.source_id;
    CREATE INDEX ON line_moves(account_id,source_id,message_id);
    UPDATE message_reactions r SET chat_id=x.target_id FROM line_moves x
      WHERE r.account_id=x.account_id AND r.chat_id=x.source_id AND r.target_message_id=x.message_id;
    UPDATE mcp_direct_sends op SET chat_id=x.target_id FROM line_moves x
      WHERE op.account_id=x.account_id AND op.chat_id=x.source_id AND op.message_id=x.id;
    UPDATE mcp_chat_approvals op SET chat_id=x.target_id FROM line_moves x
      WHERE op.account_id=x.account_id AND op.chat_id=x.source_id AND op.message_id=x.id;
    -- A frozen MCP page must never silently cross line boundaries after the split.
    DELETE FROM mcp_time_queries q WHERE EXISTS(
      SELECT FROM mcp_time_query_items item JOIN line_moves x ON x.account_id=item.account_id AND x.id=item.message_id
      WHERE item.account_id=q.account_id AND item.query_id=q.id);
    UPDATE messages m SET chat_id=x.target_id FROM line_moves x WHERE m.id=x.id AND m.account_id=x.account_id;
    -- Message/attachment IDs, poll votes, and provider stanzas remain intact.
    -- Recompute derived state only where a history was actually split.
    CREATE TEMP TABLE line_split ON COMMIT DROP AS SELECT r.* FROM line_routes r
      WHERE EXISTS(SELECT FROM line_routes other WHERE other.source_id=r.source_id AND other.target_id<>r.target_id);
    CREATE INDEX ON line_split(target_id);
    UPDATE chats c SET attention_through_at=b.timestamp,attention_through_id=b.id
      FROM line_split r JOIN line_sources s ON s.id=r.source_id
      LEFT JOIN messages b ON b.account_id=s.account_id AND b.id=s.attention_through_id AND b.chat_id=r.target_id
      WHERE c.id=r.target_id;
    UPDATE chats c SET last_message=latest.body,last_message_at=latest.timestamp,
           last_inbound_at=summary.in_at,last_outbound_at=summary.out_at,unread_count=summary.unread,
           waiting_since=summary.waiting_since,state_version=c.state_version+1,updated_at=now()
      FROM line_split r JOIN chats dest ON dest.id=r.target_id
      LEFT JOIN LATERAL (SELECT coalesce(m.body,'') AS body,m.timestamp FROM messages m WHERE m.account_id=r.account_id
        AND m.chat_id=r.target_id ORDER BY m.timestamp DESC,m.id DESC LIMIT 1) latest ON TRUE
      CROSS JOIN LATERAL (SELECT max(m.timestamp) FILTER (WHERE NOT m.is_from_me) AS in_at,
        max(m.timestamp) FILTER (WHERE m.is_from_me) AS out_at,
        count(*) FILTER (WHERE NOT m.is_from_me AND NOT m.is_read AND NOT coalesce(m.is_revoked,false)) AS unread,
        min(m.timestamp) FILTER (WHERE NOT m.is_from_me AND NOT coalesce(m.is_revoked,false) AND coalesce(m.sender->>'origin','')<>'history'
          AND (dest.attention_through_at IS NULL OR (m.timestamp,m.id)>(dest.attention_through_at,dest.attention_through_id))) AS waiting_since
        FROM messages m WHERE m.account_id=r.account_id AND m.chat_id=r.target_id) summary
      WHERE c.id=r.target_id;
    INSERT INTO migration_flags(key) VALUES ('private_line_history_v1');
END
$private_lines$;
