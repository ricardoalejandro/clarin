package database

// The companion's authenticated owner identifies a private WhatsApp Web line.
// Device-only channels keep unpaired companions distinct until the first pairing.
const PrivateChatChannelFunctionSQL = `CREATE OR REPLACE FUNCTION clarin_device_chat_channel(ac uuid,dev uuid) RETURNS text
LANGUAGE SQL STABLE AS $$
 SELECT CASE WHEN d.provider='whatsapp_cloud_api' THEN 'whatsapp_cloud_api:'||d.id::text
             WHEN e.owner_id IS NOT NULL THEN 'whatsapp_web_owner:'||e.owner_id::text
             ELSE 'whatsapp_web_device:'||d.id::text END
 FROM devices d LEFT JOIN whatsapp_device_owner_epochs e ON e.account_id=d.account_id AND e.device_id=d.id AND e.ended_at IS NULL
 WHERE d.account_id=ac AND d.id=dev AND d.delete_operation_id IS NULL
 AND COALESCE(NULLIF(d.provider,''),'whatsapp_web') IN ('whatsapp_web','whatsapp_cloud_api') $$`

const PrivateChatBindingTriggerSQL = `CREATE OR REPLACE FUNCTION clarin_private_chat_binding() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
 IF NEW.jid NOT LIKE '%@s.whatsapp.net' AND NEW.jid NOT LIKE '%@lid' THEN RETURN NEW; END IF;
 IF starts_with(NEW.channel_key,'whatsapp_web_owner:') THEN
   NEW.whatsapp_owner_id := split_part(NEW.channel_key,':',2)::uuid;
   IF NEW.device_id IS NOT NULL AND NEW.channel_key IS DISTINCT FROM clarin_device_chat_channel(NEW.account_id,NEW.device_id) THEN
     RAISE EXCEPTION 'private chat owner changed' USING ERRCODE='40001';
   END IF;
   NEW.binding_state := CASE WHEN NEW.device_id IS NULL THEN 'pending' ELSE 'verified_continuity' END;
 ELSIF starts_with(NEW.channel_key,'whatsapp_web_device:') THEN
   NEW.whatsapp_owner_id := NULL;
   IF NEW.device_id IS NOT NULL AND NEW.channel_key IS DISTINCT FROM clarin_device_chat_channel(NEW.account_id,NEW.device_id) THEN
     RAISE EXCEPTION 'private chat device changed' USING ERRCODE='40001';
   END IF;
 ELSE RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (OLD.device_id IS DISTINCT FROM NEW.device_id OR OLD.channel_key IS DISTINCT FROM NEW.channel_key) THEN
   NEW.binding_revision := GREATEST(NEW.binding_revision,OLD.binding_revision+1);
 END IF;
 RETURN NEW;
 END $$;
 DROP TRIGGER IF EXISTS clarin_private_chat_binding ON chats;
 CREATE TRIGGER clarin_private_chat_binding BEFORE INSERT OR UPDATE OF channel_key,device_id ON chats FOR EACH ROW EXECUTE FUNCTION clarin_private_chat_binding()`
