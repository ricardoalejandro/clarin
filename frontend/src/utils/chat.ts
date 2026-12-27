import { whatsappUsername } from '@/lib/whatsappUsername'
import type { Chat, Message } from '@/types/chat'
import { isGroupChat } from './chatGroups'
import { orderInbox } from './chatInbox'

// Clean synced names that start with dots/punctuation
export const cleanName = (name?: string | null) => name?.replace(/^[\s.\u00b7\u2022\-]+/, '').trim() || ''

export const isPendingChatIdentity = (chat: Pick<Chat, 'jid' | 'identity_pending'>): boolean => (
  chat.identity_pending === true || chat.jid.toLowerCase().endsWith('@lid')
)

// Format JID or contact phone for human-readable display
export const formatPhone = (jid: string, contactPhone?: string): string => {
  if (jid.endsWith('@g.us')) return ''
  if (jid.endsWith('@g.us')) return ''
  // For @lid JIDs, check if contactPhone is the real resolved phone or the meaningless lid number
  if (jid.endsWith('@lid')) {
    const lidUser = jid.replace('@lid', '')
    // If contact phone is same as lid user, it's meaningless
    if (!contactPhone || contactPhone === lidUser) {
      return ''
    }
    // Contact has a real resolved phone, show it
    return contactPhone.startsWith('+') ? contactPhone : '+' + contactPhone
  }

  // For standard JIDs, use the user part (phone number)
  const userParam = jid.split('@')[0]

  // If we have a contact phone and it's different/better, use it
  if (contactPhone && contactPhone !== userParam) {
    return contactPhone.startsWith('+') ? contactPhone : '+' + contactPhone
  }

  return '+' + userParam
}

// Get the best display name for a chat
// Priority: custom_name (CRM) → contact_name (WhatsApp address book) → chat.name (push_name) → phone
export const getChatDisplayName = (chat: Chat): string => {
  if (isGroupChat(chat)) return cleanName(chat.group?.subject) || cleanName(chat.name) || 'Grupo de WhatsApp'
  if (isGroupChat(chat)) return cleanName(chat.group?.subject) || cleanName(chat.name) || 'Grupo de WhatsApp'
  const cn = cleanName(chat.contact_custom_name)
  if (cn) return cn
  const nm = cleanName(chat.contact_name)
  if (nm) return nm
  const pn = cleanName(chat.name)
  if (pn) return pn
  return whatsappUsername(chat) || formatPhone(chat.jid, chat.contact_phone) || (isPendingChatIdentity(chat) ? 'Contacto de WhatsApp' : chat.jid)
}

export function privateWhatsAppAuthorLabel(sender: Message['sender']) {
  if (sender?.whatsapp_author === 'agent') return 'Agente de WhatsApp'
  if (sender?.whatsapp_author === 'unverified') return 'Autor sin confirmar'
}

export function getReplyAuthor(chat: Chat, message: Pick<Message, 'is_from_me' | 'from_name' | 'sender'>): string {
  if (!isGroupChat(chat)) {
    const label = privateWhatsAppAuthorLabel(message.sender)
    if (label) return label
    if (!message.is_from_me && cleanName(chat.contact_custom_name)) return getChatDisplayName(chat)
  }
  return message.is_from_me ? 'ti' : message.from_name || getChatDisplayName(chat)
}

export type ChatIdentityReconciliation = {
  source_chat_id: string
  canonical_chat: Chat
}

export const mergeReconciledChatIdentity = (current: Chat[], reconciliation: ChatIdentityReconciliation): Chat => {
  const local = current.filter(chat => chat.id === reconciliation.source_chat_id || chat.id === reconciliation.canonical_chat.id)
  const pinned = local.filter(chat => chat.is_pinned)
  const pinnedAt = pinned.map(chat => chat.pinned_at).filter((value): value is string => Boolean(value))
    .sort((a, b) => Date.parse(b) - Date.parse(a))[0] || null
  const isPinned = pinned.length > 0, pinVersion = Math.max(0, ...local.map(chat => chat.pin_version || 0))
  const canonical = reconciliation.canonical_chat
  if (Boolean(canonical.is_pinned) === isPinned && (canonical.pinned_at || null) === pinnedAt && (canonical.pin_version || 0) === pinVersion) return canonical
  // Identity broadcasts contain account-level identity, never the current actor's pin projection.
  return { ...canonical, is_pinned: isPinned, pinned_at: pinnedAt, pin_version: pinVersion }
}

export const reconcileChatIdentity = (current: Chat[], reconciliation: ChatIdentityReconciliation): Chat[] => {
  const { source_chat_id: sourceChatId, canonical_chat: canonicalChat } = reconciliation
  if (!sourceChatId || !canonicalChat?.id) return current
  const next = current.filter(chat => chat.id !== sourceChatId && chat.id !== canonicalChat.id)
  if (next.length === current.length) return current
  next.push(mergeReconciledChatIdentity(current, reconciliation))
  return orderInbox(next, 'all')
}

// WhatsApp-style date label for message separators
export const getDateLabel = (timestamp: string): string => {
  const d = new Date(timestamp)
  const now = new Date()
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const msgDay = new Date(d.getFullYear(), d.getMonth(), d.getDate())

  const diff = (today.getTime() - msgDay.getTime()) / (1000 * 60 * 60 * 24)

  if (diff < 1) return 'HOY'
  if (diff < 2) return 'AYER'
  if (diff < 7) return d.toLocaleDateString('es', { weekday: 'long' }).toUpperCase()
  return d.toLocaleDateString('es', { day: 'numeric', month: 'numeric', year: 'numeric' })
}
