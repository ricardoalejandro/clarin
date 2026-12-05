-- Called in a repeatable-read, read-only transaction. No addresses, message
-- contents, provider IDs, application account IDs or key material leave SQL.
SET LOCAL TIME ZONE 'UTC';
SELECT json_build_array('cut_campaign',encode(sha256(convert_to(id::text,'UTF8')),'hex'),
                        status,sent_count,extract(epoch FROM scheduled_at)::bigint)
FROM public.campaigns;
SELECT json_build_array('cut_recipient',encode(sha256(convert_to(id::text,'UTF8')),'hex'),
    encode(sha256(convert_to(campaign_id::text,'UTF8')),'hex'),
    encode(sha256(convert_to(jsonb_build_array(campaign_id,coalesce(nullif(jid,''),contact_id::text,id::text))::text,'UTF8')),'hex'),
    status,(extract(epoch FROM sent_at)*1000000)::bigint)
FROM public.campaign_recipients;
-- Canonical outbound rows grouped by the provider identity used by this device.
-- Known companion/identity aliases can legitimately represent the same message.
WITH outbound AS (
    SELECT m.account_id,m.device_id,m.message_id FROM public.messages m
    WHERE m.is_from_me AND nullif(m.message_id,'') IS NOT NULL AND NOT EXISTS(
        SELECT FROM public.whatsapp_message_aliases a
        WHERE a.account_id=m.account_id AND a.alias_message_id=m.id)
), groups AS (
    SELECT account_id,device_id,message_id,count(*) AS n FROM outbound GROUP BY 1,2,3
)
SELECT json_build_array('cut_outbound_duplicates',
    encode(sha256(convert_to(jsonb_build_array(account_id,device_id,message_id)::text,'UTF8')),'hex'),n)
FROM groups WHERE n>1;
SELECT json_build_array('cut_outbound_count',count(*)) FROM public.messages WHERE is_from_me;
SELECT json_build_array('cut_webhook_duplicates',
    encode(sha256(convert_to(event_id,'UTF8')),'hex'),count(*))
FROM public.whatsapp_webhook_events GROUP BY event_id HAVING count(*)>1;
