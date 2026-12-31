package database

// This fixture only uses columns in the deployed 1.0.82 schema. Keep a local
// customization, a different frozen profile and a paused private chat, with
// the administrator's membership and contact linked through the same line.
const previousAgentData = `
INSERT INTO user_accounts(user_id,account_id,role)
SELECT id,'00000000-0000-4000-8000-000000000068','admin' FROM users WHERE is_admin;
INSERT INTO devices(account_id,id) SELECT account_id,gen_random_uuid() FROM user_accounts WHERE role='admin';
INSERT INTO chats(id,account_id,device_id,contact_id,binding_revision,jid)
SELECT gen_random_uuid(),c.account_id,d.id,c.id,7,'51888000001@s.whatsapp.net'
FROM contacts c JOIN devices d USING(account_id) WHERE c.name='A' LIMIT 1;
INSERT INTO ai_bots(account_id,profile,revision,tested_revision,tested_key_revision,tested_model,updated_by)
SELECT account_id,'{"name":"Borrador de prueba","knowledge":"Texto local anterior"}',4,3,1,'gpt-6-luna',user_id
FROM user_accounts WHERE role='admin';
INSERT INTO ai_bot_publications(account_id,bot_id,profile,revision,key_revision,model,device_id,provider,
    line_phone,line_binding,line_generation,pilot_phones,daily_limit,activated_by,activated_membership,active)
SELECT b.account_id,b.id,'{"name":"Versión publicada de prueba"}',3,1,'gpt-6-luna',c.device_id,'whatsapp_web',
    '51888000002','fixture','epoch-1',ARRAY['51888000001'],321,b.updated_by,u.id,true
FROM ai_bots b JOIN user_accounts u ON u.account_id=b.account_id AND u.user_id=b.updated_by
JOIN chats c ON c.account_id=b.account_id AND c.jid='51888000001@s.whatsapp.net';
INSERT INTO ai_bot_chat_controls(account_id,peer_digest,paused,publication_id,chat_id,contact_id,binding_revision,updated_by)
SELECT p.account_id,decode(repeat('ab',32),'hex'),true,p.id,c.id,c.contact_id,c.binding_revision,p.activated_by
FROM ai_bot_publications p JOIN chats c USING(account_id,device_id) WHERE c.jid='51888000001@s.whatsapp.net';
`

const preservedAgentData = `SELECT count(*)=1 AND
 bool_and(b.profile='{"name":"Borrador de prueba","knowledge":"Texto local anterior"}'::jsonb
    AND b.revision=4 AND b.tested_revision=3 AND b.tested_key_revision=1
    AND b.updated_by=u.user_id AND u.role='admin'
    AND p.profile='{"name":"Versión publicada de prueba"}'::jsonb
    AND p.active AND NOT p.allow_private_ids AND p.revision=3 AND p.key_revision=1
    AND p.daily_limit=321 AND p.audience='pilot' AND p.pilot_phones=ARRAY['51888000001']
    AND h.paused AND h.resumed_at IS NULL AND h.binding_revision=c.binding_revision
    AND c.ai_recall_after IS NULL AND c.binding_revision=7 AND c.contact_id=h.contact_id)
 AND NOT EXISTS(SELECT FROM ai_chat_requests)
 AND NOT EXISTS(SELECT FROM ai_bot_runs)
FROM ai_bots b JOIN ai_bot_publications p ON (p.account_id,p.bot_id)=(b.account_id,b.id)
JOIN ai_bot_chat_controls h ON (h.account_id,h.publication_id)=(p.account_id,p.id)
JOIN user_accounts u ON (u.account_id,u.id)=(p.account_id,p.activated_membership)
JOIN chats c ON (c.account_id,c.device_id,c.id)=(p.account_id,p.device_id,h.chat_id)
WHERE c.jid='51888000001@s.whatsapp.net'`
