import { compareChatPins, applyChatPin, pinSnapshot } from './chatPins'
import type { Chat, ChatState, Message } from '@/types/chat'

// Request membership comes from the authorized server query. Message and
// unread events alone can neither add nor remove a chat from this view.
export type InboxView = 'all' | 'unread' | 'pending' | 'requests'
export function mergeMessageSender(incoming: Message['sender'], existing: Message['sender']) {
  if (incoming?.user_id || existing?.user_id) return incoming?.user_id ? incoming : existing
  return existing?.origin === 'ai_bot' && incoming?.origin !== 'ai_bot' ? existing : incoming || existing
}
export function matchesInbox(chat: Chat, view: InboxView) {
  return view === 'pending' ? Boolean(chat.needs_reply) : view === 'unread' ? chat.unread_count > 0 : true
}
export function applyChatState(chat: Chat, state?: ChatState): Chat {
  if (!state || state.chat_id !== chat.id || state.state_version < (chat.state_version || 0)) return chat
  return { ...chat, ...(state.last_incoming_message_id !== undefined ? { last_incoming_message_id: state.last_incoming_message_id, last_incoming_at: state.last_incoming_at } : {}), unread_count: state.unread_count, waiting_since: state.waiting_since, needs_reply: state.needs_reply, state_version: state.state_version }
}
export function orderInbox(chats: Chat[], view: InboxView): Chat[] {
  const activity = (value?: string) => {
    const timestamp = Date.parse(value || '')
    return Number.isFinite(timestamp) ? timestamp : Number.NEGATIVE_INFINITY
  }
  return [...chats].sort((a, b) => view === 'pending'
    ? Date.parse(a.waiting_since || '') - Date.parse(b.waiting_since || '') || a.id.localeCompare(b.id)
    : compareChatPins(a, b) || activity(b.last_message_at) - activity(a.last_message_at) || a.id.localeCompare(b.id))
}
export function reconcileInboxPage(current: Chat[], page: Chat[], states: Map<string, ChatState>, view: InboxView, retainTail: boolean) {
  const previous = new Map(current.map(chat => [chat.id, chat]))
  const rows = page.map(chat => {
    const existing = previous.get(chat.id)
    const canonical = applyChatState(existing && (existing.pin_version || 0) > (chat.pin_version || 0) ? applyChatPin(chat, pinSnapshot(existing)) : chat, states.get(chat.id))
    if (existing && (existing.state_version || 0) > (canonical.state_version || 0)) return applyChatState(canonical, { ...existing, chat_id: existing.id, state_version: existing.state_version!, needs_reply: Boolean(existing.needs_reply), waiting_since: existing.waiting_since || null })
    return canonical
  })
  const ids = new Set(rows.map(chat => chat.id))
  if (retainTail) rows.push(...current.filter(chat => !ids.has(chat.id)).map(chat => applyChatState(chat, states.get(chat.id))))
  return orderInbox(rows.filter(chat => matchesInbox(chat, view)), view)
}
export function nextPendingChat(chats: Chat[], currentId: string | null, anchor?: { id: string; waiting_since: string }) {
  const queue = orderInbox(chats.filter(chat => chat.needs_reply && chat.id !== currentId), 'pending')
  return queue.find(chat => anchor && (Date.parse(chat.waiting_since || '') > Date.parse(anchor.waiting_since) || Date.parse(chat.waiting_since || '') === Date.parse(anchor.waiting_since) && chat.id > anchor.id)) || queue[0] || null
}
export function messageAuthor(message: Message): { name: string; origin: string } {
  const sender = message.sender
  if (sender?.origin === 'ai_bot') return { name: sender.name || 'Asistente', origin: 'Respuesta automática con IA' }
  const origins: Record<string, string> = { mcp: 'Integración MCP', manual: 'Enviado desde Clarin', quick_reply: 'Respuesta rápida', automation: 'Envío automático o integración', campaign: 'Campaña', whatsapp_external: 'Enviado desde WhatsApp', history: 'Historial importado' }
  return { name: sender?.name || (sender?.origin === 'mcp' ? 'Asistente' : sender?.origin === 'whatsapp_external' ? 'Usuario de WhatsApp no identificado' : sender?.origin === 'automation' ? 'Sistema' : sender?.origin === 'campaign' ? 'Campaña' : 'Autor no registrado'), origin: sender ? origins[sender.origin] || 'Origen no registrado' : 'Este mensaje no conserva información del usuario que lo envió.' }
}
