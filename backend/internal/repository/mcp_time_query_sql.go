package repository

// Device IDs can be reused after a new pairing, and direct chats can contain
// rows from several devices. An owner-stamped group, or a device with a proven
// owner at persistence time, supplies provenance. The provider's timestamp can
// predate pairing when WhatsApp imports history, so it cannot prove ownership.
const mcpTimeScopeSQL = `WITH owner_devices AS MATERIALIZED (
	SELECT device_id,
		range_agg(tstzrange(started_at,ended_at,'[)')) FILTER (WHERE owner_id=$3) AS owner_periods,
		range_agg(tstzrange(started_at,ended_at,'[)')) FILTER (WHERE owner_id<>$3) AS other_periods
	FROM whatsapp_device_owner_epochs
	WHERE account_id=$1 GROUP BY device_id
), owner_identity AS (
	SELECT own_pn,own_lid FROM whatsapp_conversation_owners WHERE account_id=$1 AND id=$3
), visible_chats AS (
	SELECT c.id,c.whatsapp_owner_id FROM chats c
	WHERE c.account_id=$1 AND ` + mcpAllowedWeb + `
	AND ($4::boolean OR c.jid NOT LIKE '%@g.us')
	AND (c.jid NOT LIKE '%@g.us' OR NOT EXISTS(SELECT FROM chat_group_hidden h
	  WHERE h.account_id=c.account_id AND h.jid=c.jid AND
	   (h.channel_key=c.channel_key OR h.channel_key=('whatsapp_web_owner:'||$3::uuid::text)
	    OR EXISTS(SELECT FROM chats alias WHERE alias.account_id=c.account_id AND alias.jid=c.jid
	      AND alias.whatsapp_owner_id=$3 AND alias.channel_key=h.channel_key))))
	AND (c.whatsapp_owner_id=$3 OR (c.whatsapp_owner_id IS NULL AND
	  (c.device_id=$2 OR EXISTS(SELECT FROM whatsapp_device_owner_epochs e WHERE
	    e.account_id=c.account_id AND e.device_id=c.device_id AND e.owner_id=$3 AND e.ended_at IS NULL)
	   OR (c.jid NOT LIKE '%@g.us' AND EXISTS(SELECT FROM messages proof
	     LEFT JOIN owner_devices od ON od.device_id=proof.device_id
	     WHERE proof.account_id=c.account_id AND proof.chat_id=c.id AND proof.provider='whatsapp_web'
	     AND NOT COALESCE(od.other_periods @> proof.created_at,false)
	     AND (od.owner_periods @> proof.created_at OR (proof.is_from_me AND EXISTS(SELECT FROM owner_identity o
	       WHERE proof.from_jid IN (o.own_pn,o.own_lid)))))))))
)`

const mcpTimeMessageOrigin = `(
	NOT COALESCE(d.other_periods @> m.created_at,false) AND (
	  d.owner_periods @> m.created_at
	  OR (src.whatsapp_owner_id=$3 AND c.whatsapp_owner_id=$3 AND src.jid LIKE '%@g.us')
	  OR (m.is_from_me AND EXISTS(SELECT FROM owner_identity o WHERE m.from_jid IN (o.own_pn,o.own_lid))))
)`

const mcpTimeUserMessage = `m.provider='whatsapp_web'
	AND COALESCE(m.message_type,'text') IN ('text','image','video','gif','audio','document','sticker','location','contact','poll')
	AND (COALESCE(m.message_type,'text')<>'text' OR NULLIF(m.body,'') IS NOT NULL)
	AND COALESCE(m.status,'sent') IN ('received','sent','delivered','read','played')
	AND NOT EXISTS (SELECT FROM whatsapp_message_aliases a WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)`

// Arguments are account, selected device, owner, groups, optional chat IDs,
// kind, inclusive lower timestamp, exclusive upper timestamp. This same
// SELECT is explainable on its own and materializes no body or media metadata.
const mcpTimeSelectionSQL = mcpTimeScopeSQL + `
	SELECT m.id,c.id AS chat_id,m.timestamp
	FROM messages m
	JOIN chats src ON src.account_id=m.account_id AND src.id=m.chat_id
	JOIN visible_chats c ON c.id=COALESCE(src.canonical_chat_id,src.id)
	LEFT JOIN owner_devices d ON d.device_id=m.device_id
	WHERE m.account_id=$1 AND m.timestamp >= $7 AND m.timestamp < $8
	AND ($5::uuid[] IS NULL OR c.id=ANY($5))
	AND ($6='all' OR ($6='group')=(src.jid LIKE '%@g.us'))
	AND (src.whatsapp_owner_id IS NULL OR src.whatsapp_owner_id=$3)
	AND ` + mcpTimeMessageOrigin + ` AND ` + mcpTimeUserMessage + `
	AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)`

// Recheck every included chat, even for a request for an unrelated page. A
// missing chat, revoked group capability or reassigned line cancels the query.
const mcpTimeAllChatsVisible = `
	SELECT NOT EXISTS(SELECT FROM requested
		WHERE NOT EXISTS(SELECT FROM visible_chats c WHERE c.id=requested.id))`

const mcpTimeChatsVisibleSQL = mcpTimeScopeSQL + `, requested AS (
	SELECT unnest($5::uuid[]) AS id
)` + mcpTimeAllChatsVisible

const mcpTimeSnapshotVisibleSQL = mcpTimeScopeSQL + `, requested AS (
	SELECT unnest(included_chat_ids) AS id FROM mcp_time_queries WHERE account_id=$1 AND id=$5
)` + mcpTimeAllChatsVisible

// Look up only the requested ordinals. Fetch content from the live, approved
// message row to honor deletes, edits, aliases, and disappearing messages.
const mcpTimePageSQL = mcpTimeScopeSQL + `, page AS MATERIALIZED (
	SELECT i.*,c.whatsapp_owner_id,c.jid LIKE '%@g.us' AS is_group,
		ARRAY[g.subject,ct.custom_name,ct.name,c.name,ct.push_name]::text[] AS chat_names
	FROM mcp_time_query_items i
	JOIN visible_chats v ON v.id=i.chat_id
	JOIN chats c ON c.account_id=i.account_id AND c.id=i.chat_id
	LEFT JOIN contacts ct ON ct.account_id=c.account_id AND ct.id=c.contact_id
	LEFT JOIN chat_groups g ON g.account_id=c.account_id AND g.chat_id=c.id
	WHERE i.account_id=$1 AND i.query_id=$5 AND i.ordinal BETWEEN $6 AND $7
)
SELECT c.message_id,c.chat_id,c.chat_names,c.is_group,c.message_time,p.id IS NULL,
	CASE WHEN p.id IS NOT NULL THEN CASE WHEN p.is_from_me THEN 'outgoing' ELSE 'incoming' END END,
	CASE WHEN p.id IS NOT NULL THEN CASE WHEN p.is_from_me THEN ARRAY[p.outbound_name,
	  CASE WHEN lower(trim(p.from_name)) NOT IN ('me','yo') THEN p.from_name END]::text[] ELSE ARRAY[p.from_name,
	 (SELECT NULLIF(member->>'name','') FROM chat_groups g CROSS JOIN LATERAL jsonb_array_elements(g.participants) member
	  WHERE c.is_group AND g.account_id=$1 AND g.chat_id=c.chat_id AND p.from_jid IN (member->>'jid',member->>'lid') LIMIT 1)]::text[] END END,
	p.body,p.attachment_type
FROM page c LEFT JOIN LATERAL (
	SELECT m.id,m.is_from_me,m.from_name,m.from_jid,m.sender->>'name' AS outbound_name,
		CASE WHEN COALESCE(m.message_type,'text') IN ('text','image','video','gif','poll','audio','sticker')
		  OR (m.message_type='document' AND m.body IS DISTINCT FROM m.media_filename) THEN NULLIF(m.body,'') END AS body,
		NULLIF(m.message_type,'text') AS attachment_type
	FROM messages m JOIN chats src ON src.account_id=m.account_id AND src.id=m.chat_id
	LEFT JOIN owner_devices d ON d.device_id=m.device_id
	WHERE m.account_id=c.account_id AND m.id=c.message_id AND COALESCE(src.canonical_chat_id,src.id)=c.chat_id
	AND (src.whatsapp_owner_id IS NULL OR src.whatsapp_owner_id=$3)
	AND ` + mcpTimeMessageOrigin + ` AND ` + mcpTimeUserMessage + `
	AND NOT mcp_chat_message_hidden(m.account_id,m.id,m.is_revoked,m.is_view_once,m.mcp_hide_after)
	LIMIT 1
) p ON true ORDER BY c.ordinal`
