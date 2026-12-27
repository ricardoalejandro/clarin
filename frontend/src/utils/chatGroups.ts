import type { Chat, ChatMention, Message } from '@/types/chat'

export function isGroupChat(chat?: Pick<Chat, 'jid' | 'kind'> | null): boolean { return chat?.kind === 'group' || Boolean(chat?.jid.endsWith('@g.us')) }
export function participantName(jid?: string, name?: string): string {
  if (name?.trim()) return name.trim()
  if (jid?.endsWith('@s.whatsapp.net')) return `+${jid.split('@')[0]}`
  return 'Participante de WhatsApp'
}
export function groupMessageAuthor(message: Message): string { return message.is_from_me ? 'Tú' : participantName(message.from_jid, message.from_name) }
export function chatAvatar(chat: Chat): string | undefined { return isGroupChat(chat) ? chat.group?.avatar_url : chat.contact_avatar_url }
export function groupWriteRestriction(chat?: Chat | null): string | null {
  if (!isGroupChat(chat)) return null
  if (!chat?.group) return 'Actualizando los permisos del grupo…'
  if (chat.group.can_send) return null
  return chat.group.send_disabled_reason || (chat.group.membership_status === 'left' ? 'Este número ya no pertenece al grupo.' : chat.group.announce ? 'Solo los administradores pueden enviar mensajes a este grupo.' : 'No se pudo confirmar el permiso para enviar mensajes a este grupo.')
}
export function displayMentionText(body: string, mentions?: ChatMention[]): string {
  const byUser = new Map((mentions || []).map(mention => [mention.jid.split('@')[0], mention.name]))
  return body.replace(/@([0-9]+)(?![0-9])/g, (token, user: string) => byUser.get(user) ? '@' + byUser.get(user) : token)
}
function previewLabel(kind?: string): string {
  switch (kind) {
    case 'image': return '📷 Imagen'
    case 'video': return '🎥 Video'
    case 'gif': return 'GIF'
    case 'voice': return '🎙️ Nota de voz'
    case 'audio': return '🎵 Audio'
    case 'file':
    case 'document': return '📄 Documento'
    case 'sticker': return 'Sticker'
    case 'location': return '📍 Ubicación'
    case 'contact': return '👤 Contacto'
    case 'poll': return '📊 Encuesta'
    case 'reaction': return 'Reacción'
    case 'revoked': return 'Mensaje eliminado'
    default: return 'Nuevo mensaje'
  }
}

export function chatPreviewFromMessage(message: Partial<Message>): string {
  if (message.is_revoked) return previewLabel('revoked')
  const type = message.message_type
  const mime = message.media_mimetype
  const fallback = mime === 'image/gif' ? 'gif' : mime?.startsWith('application/') ? 'document' : mime?.split('/')[0]
  const kind = type && type !== 'text' && type !== 'unknown' ? type : message.media_type || fallback
  if (kind === 'audio' && message.audio_ptt) return previewLabel('voice')
  if (message.is_view_once) return previewLabel(kind)
  return message.body?.trim() || previewLabel(kind)
}

export function chatPreview(chat: Chat): string {
  const text = chat.last_message?.trim()
  if (!text && !chat.last_message_type && !chat.last_message_at) return 'Sin mensajes'
  const body = text || previewLabel(chat.last_message_type)
  if (!isGroupChat(chat)) return body
  const author = chat.last_message_from_me ? 'Tú' : chat.last_message_from_name?.trim()
  return author ? `${author}: ${body}` : body
}

export function groupReactionsUnavailable(chat?: Chat | null): boolean {
  return isGroupChat(chat) && (!chat?.group || chat.group.membership_status !== 'member' || chat.group.kind === 'community')
}
