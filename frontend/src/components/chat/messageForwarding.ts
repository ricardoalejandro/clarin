import { subscribeAuthScope } from '@/lib/authScope'
import type { Chat, Message, MessageForwarding, MessageSharingLimits } from '@/types/chat'
import { continuityChatIds } from './chatContinuity'
import { groupWriteRestriction, isGroupChat } from '@/utils/chatGroups'

const rank = { unknown: 0, not_forwarded: 1, forwarded: 2, frequently_forwarded: 3 }
export function normalizeForwarding(value: unknown): MessageForwarding {
  if (!value || typeof value !== 'object') return { state: 'unknown', score: null }
  const raw = value as Partial<MessageForwarding>
  if (!raw.state || !Object.hasOwn(rank, raw.state)) return { state: 'unknown', score: null }
  const score = typeof raw.score === 'number' && Number.isInteger(raw.score) && raw.score >= 0 && raw.score <= 4294967295 ? raw.score : null
  if (raw.state === 'unknown') return { state: 'unknown', score: null }
  if (score !== null && score >= 5) return { state: 'frequently_forwarded', score }
  if (raw.state === 'not_forwarded') return score === 0 ? { state: raw.state, score } : { state: 'unknown', score: null }
  return { state: raw.state, score }
}

export type ForwardMode = 'copy' | 'native'
export type ForwardContentVariant = 'original' | 'audio_document'

export function normalizeSharingLimits(value: unknown): MessageSharingLimits | undefined {
  if (value === undefined || value === null) return undefined
  const raw = value && typeof value === 'object' ? value as Partial<MessageSharingLimits> : {}
  return { max_chats: raw.max_chats === 5 ? 5 : 1, max_groups: raw.max_groups === 5 ? 5 : 1 }
}

function mergeSharingLimits(before?: MessageSharingLimits, next?: MessageSharingLimits): MessageSharingLimits | undefined {
  if (!before && !next) return undefined
  return { max_chats: Math.min(before?.max_chats ?? 5, next?.max_chats ?? 5) as 1 | 5, max_groups: Math.min(before?.max_groups ?? 5, next?.max_groups ?? 5) as 1 | 5 }
}

/** A partial/older snapshot cannot erase established forwarding provenance. */
export function mergeMessageForwarding(current: Pick<Message, 'forwarding' | 'audio_ptt' | 'sharing_limits'>, incoming: Pick<Message, 'forwarding' | 'audio_ptt' | 'sharing_limits'>): Pick<Message, 'forwarding' | 'audio_ptt' | 'sharing_limits'> {
  const before = normalizeForwarding(current.forwarding)
  const next = normalizeForwarding(incoming.forwarding)
  let forwarding: MessageForwarding
  if (rank[before.state] > rank[next.state]) forwarding = before
  else if (rank[next.state] > rank[before.state]) forwarding = next
  else {
    const scores = [before.score, next.score].filter((score): score is number => score !== null)
    forwarding = normalizeForwarding({ state: next.state, score: scores.length ? Math.max(...scores) : null })
  }
  return { forwarding, audio_ptt: typeof incoming.audio_ptt === 'boolean' ? incoming.audio_ptt : current.audio_ptt, sharing_limits: mergeSharingLimits(normalizeSharingLimits(current.sharing_limits), normalizeSharingLimits(incoming.sharing_limits)) }
}

export function forwardingLabel(value?: MessageForwarding): string | null {
  const state = normalizeForwarding(value).state
  return state === 'frequently_forwarded' ? 'Reenviado muchas veces' : state === 'forwarded' ? 'Reenviado' : null
}

export function forwardSourceIssue(message: Message, deviceId?: string, mode: ForwardMode = 'native', variant: ForwardContentVariant = 'original', sourceChat?: Chat | null): string | null {
  if (message.is_revoked) return 'Este mensaje fue eliminado y no se puede reenviar.'
  if (message.is_view_once) return 'Los mensajes de visualización única no se pueden reenviar.'
  if ((message.id || '').startsWith('optimistic-') || ['sending', 'failed'].includes(message.status)) return 'Solo puedes reenviar mensajes confirmados.'
  if (sourceChat?.account_id && message.account_id && sourceChat.account_id !== message.account_id) return 'El mensaje pertenece a otra cuenta.'
  const verifiedHistory = sourceChat && isGroupChat(sourceChat) && sourceChat.binding_state === 'verified_continuity' && sourceChat.canonical_chat_id === sourceChat.id && sourceChat.device_id === deviceId && Boolean(message.chat_id && continuityChatIds(sourceChat).has(message.chat_id))
  const privateCopy = mode === 'copy' && sourceChat && !isGroupChat(sourceChat) && message.chat_id === sourceChat.id && sourceChat.device_id === deviceId
  if (deviceId && message.device_id !== deviceId && !verifiedHistory && !privateCopy) return 'El mensaje pertenece a otro dispositivo de WhatsApp.'
  const forwarding = normalizeForwarding(message.forwarding)
  if (mode === 'native' && forwarding.state === 'unknown') return 'No conocemos si este mensaje fue reenviado. No se puede reenviar con fidelidad.'
  if (mode === 'native' && forwarding.score === null) return 'No conocemos el contador de reenvíos de este mensaje.'
  const type = message.message_type || 'text'
  if (variant === 'audio_document' && (mode !== 'copy' || type !== 'audio')) return 'Esta conversión solo está disponible para enviar una copia de un audio como archivo adjunto.'
  if (type === 'text') return message.body?.trim() ? null : 'El texto de este mensaje no está disponible.'
  if (!['image', 'video', 'gif', 'audio', 'document', 'sticker'].includes(type)) return 'Este tipo de mensaje todavía no admite reenvío.'
  if (!message.media_url || message.media_deleted || message.media_recoverable || message.media_unavailable_reason) return 'El archivo no está disponible para reenviarlo.'
  if (type === 'audio' && typeof message.audio_ptt !== 'boolean' && variant !== 'audio_document') return mode === 'copy' ? 'No conocemos si este audio es una nota de voz. Elige enviarlo como archivo adjunto.' : 'No conocemos si este audio es una nota de voz.'
  if (type === 'audio' && variant !== 'audio_document' && message.body?.trim()) return 'El audio no admite texto adjunto. Elige enviarlo como archivo adjunto para conservar ese texto.'
  return null
}

/** Menu availability: audio conversion is a possibility, never an implicit selection. */
export function forwardActionIssue(message: Message, deviceId?: string, sourceChat?: Chat | null): string | null {
  return forwardSourceIssue(message, deviceId, 'copy', message.message_type === 'audio' ? 'audio_document' : 'original', sourceChat)
}

export function forwardLimits(message: Message) {
  const value = normalizeForwarding(message.forwarding)
  const inherited = normalizeSharingLimits(message.sharing_limits)
  return { maxChats: Math.min(value.state === 'frequently_forwarded' ? 1 : 5, inherited?.max_chats ?? 5), maxGroups: Math.min(value.state === 'forwarded' || value.state === 'frequently_forwarded' ? 1 : 5, inherited?.max_groups ?? 5) }
}

/** A status has a broader audience than an individual chat. Only offer the
 * editor for a confirmed original on this line, without inherited limits. */
export function canShareToStatus(message: Message, deviceId: string, sourceChat?: Chat | null): boolean {
  if (!deviceId || message.device_id !== deviceId || !message.id || message.send_phase) return false
  if (sourceChat && (sourceChat.device_id !== deviceId || sourceChat.id !== message.chat_id || sourceChat.binding_state === 'conflict' || sourceChat.binding_state === 'pending')) return false
  if (!['text', 'image', 'video'].includes(message.message_type || 'text')) return false
  const limits = forwardLimits(message)
  return limits.maxChats === 5 && limits.maxGroups === 5 && normalizeForwarding(message.forwarding).state === 'not_forwarded'
    && !forwardSourceIssue(message, deviceId, 'native', 'original', sourceChat)
}

export function forwardDestinationIssue(chat: Chat, selected: Chat[], message: Message, deviceId: string): string | null {
  if (chat.device_id !== deviceId) return 'Pertenece a otro dispositivo de WhatsApp.'
  if (chat.account_id && message.account_id && chat.account_id !== message.account_id) return 'Este chat pertenece a otra cuenta.'
  if (chat.binding_state === 'conflict' || chat.binding_state === 'pending') return 'La línea de este chat está pendiente de verificación.'
  const restriction = groupWriteRestriction(chat)
  if (restriction) return restriction
  if (chat.lead_is_blocked) return 'Este contacto está marcado como No contactar.'
  if (selected.some(row => row.id === chat.id)) return null
  const limits = forwardLimits(message)
  if (selected.length >= limits.maxChats) return limits.maxChats === 1 ? 'Este mensaje solo se puede reenviar a un chat por vez.' : 'Selecciona hasta cinco chats por reenvío.'
  if (isGroupChat(chat) && selected.filter(isGroupChat).length >= limits.maxGroups) return 'Este mensaje solo se puede reenviar a un grupo por vez.'
  return null
}

/** These codes are returned before an operation is recorded or any destination is sent. */
export const forwardValidationCodes = new Set(['forward_retry_unavailable', 'audio_caption_unsupported', 'share_mode_invalid', 'share_variant_invalid', 'forward_capability_unverified', 'forward_invalid_request', 'forward_destination_limit', 'forward_duplicate_destination', 'forward_device_unavailable', 'forward_device_not_found', 'forward_source_not_found', 'forward_source_unavailable', 'forward_provider_unsupported', 'forwarding_source_unknown', 'forwarding_score_unknown', 'forward_media_unavailable', 'forward_media_too_large', 'forward_audio_kind_unknown', 'forward_type_unsupported', 'forward_destination_unavailable', 'forward_content_unavailable', 'forward_destination_not_found', 'forward_destination_invalid', 'forward_group_unavailable', 'do_not_contact', 'forward_frequent_limit', 'forward_group_limit', 'forward_source_changed'])

export interface ForwardBatchRequest {
  mode?: ForwardMode
  content_variant?: ForwardContentVariant
  source_chat_id: string
  source_message_id: string
  device_id: string
  destination_chat_ids: string[]
  client_operation_id: string
  retry_of?: string
}
export interface ForwardDestinationResult {
  chat_id: string
  destination_name?: string
  state: 'pending' | 'sending' | 'sent' | 'failed' | 'uncertain'
  code?: string
  error?: string
  can_retry?: boolean
  message?: Message
}
export interface ForwardBatchReceipt {
  mode?: ForwardMode
  content_variant?: ForwardContentVariant
  sharing_limits?: MessageSharingLimits | null
  operation_id: string
  complete: boolean
  results: ForwardDestinationResult[]
  forwarding?: MessageForwarding
}
export interface StoredForwardBatch {
  binding_revision?: number
  request: ForwardBatchRequest
  receipt?: ForwardBatchReceipt
  labels?: Record<string, string>
  needsRefresh?: boolean
  hadReceipt?: boolean
}
export const forwardingSessionKey = (scope: string, chatId: string, messageId: string, deviceId: string) => `clarin:forward:${scope}:${deviceId}:${chatId}:${messageId}`

export function parseForwardReceipt(data: unknown, request: ForwardBatchRequest): ForwardBatchReceipt {
  const raw = data as Partial<ForwardBatchReceipt> & { success?: unknown }
  if (raw?.success !== true || raw.operation_id !== request.client_operation_id || !Array.isArray(raw.results) || raw.results.length !== request.destination_chat_ids.length) throw new Error('No pudimos comprobar el resultado del reenvío.')
  const mode = raw.mode === undefined ? 'native' : raw.mode
  const variant = raw.content_variant === undefined ? 'original' : raw.content_variant
  if ((mode !== 'native' && mode !== 'copy') || (variant !== 'original' && variant !== 'audio_document') || mode !== (request.mode ?? 'native') || variant !== (request.content_variant ?? 'original')) throw new Error('El resultado no coincide con el modo de envío confirmado.')
  if (raw.sharing_limits !== undefined && raw.sharing_limits !== null && (![1, 5].includes(raw.sharing_limits.max_chats) || ![1, 5].includes(raw.sharing_limits.max_groups))) throw new Error('Los límites del resultado no son válidos.')
  const ids = new Set<string>()
  const states = new Set(['pending', 'sending', 'sent', 'failed', 'uncertain'])
  for (const result of raw.results) {
    if (!result || !request.destination_chat_ids.includes(result.chat_id) || ids.has(result.chat_id) || !states.has(result.state) || (result.can_retry !== undefined && typeof result.can_retry !== 'boolean') || (result.destination_name !== undefined && typeof result.destination_name !== 'string')) throw new Error('El resultado del reenvío no coincide con los chats seleccionados.')
    ids.add(result.chat_id)
  }
  return { operation_id: raw.operation_id, mode, content_variant: variant, sharing_limits: raw.sharing_limits, complete: raw.complete === true, results: raw.results, forwarding: raw.forwarding }
}

const pendingForwardBatches = new Map<string, StoredForwardBatch>()
if (typeof window !== 'undefined') subscribeAuthScope(() => pendingForwardBatches.clear())
export function rememberForwardBatch(key: string, batch: StoredForwardBatch | null) {
  // Names never enter browser storage. Keep only a small set of receipts
  // in this auth scope and recover durable labels from the scoped endpoint.
  pendingForwardBatches.delete(key)
  const clean = batch && {
    request: batch.request,
    labels: batch.labels,
    binding_revision: batch.binding_revision,
    receipt: batch.receipt && { ...batch.receipt, results: batch.receipt.results.map(({ message: _message, ...result }) => result) },
  }
  if (clean) {
    if (pendingForwardBatches.size >= 50) pendingForwardBatches.delete(pendingForwardBatches.keys().next().value!)
    pendingForwardBatches.set(key, clean)
  }
  try {
    if (clean) sessionStorage.setItem(key, JSON.stringify({ request: clean.request, binding_revision: clean.binding_revision, hadReceipt: Boolean(clean.receipt) }))
    else sessionStorage.removeItem(key)
  } catch { /* Keep the same operation across modal sessions even when browser storage is blocked. */ }
}
export function restoreForwardBatch(key: string): StoredForwardBatch | null {
  if (pendingForwardBatches.has(key)) return pendingForwardBatches.get(key)!
  try {
    const raw = JSON.parse(sessionStorage.getItem(key) || 'null') as StoredForwardBatch | null
    if (!raw || !raw.request || !Array.isArray(raw.request.destination_chat_ids) || typeof raw.request.client_operation_id !== 'string' || raw.request.destination_chat_ids.length < 1 || raw.request.destination_chat_ids.length > 5) return null
    if (raw.request.retry_of !== undefined && (typeof raw.request.retry_of !== 'string' || !raw.request.retry_of || raw.request.retry_of === raw.request.client_operation_id)) return null
    if (raw.binding_revision !== undefined && (!Number.isSafeInteger(raw.binding_revision) || raw.binding_revision <= 0)) return null
    if (raw.request.mode !== undefined && raw.request.mode !== 'native' && raw.request.mode !== 'copy') return null
    if (raw.request.content_variant !== undefined && raw.request.content_variant !== 'original' && raw.request.content_variant !== 'audio_document') return null
    const ids = raw.request.destination_chat_ids
    if (ids.some(id => typeof id !== 'string' || !id) || new Set(ids).size !== ids.length) return null
    // A cold restore must never treat data from sessionStorage as delivery
    // evidence or as permission to send. This also handles older receipts.
    return { request: raw.request, binding_revision: raw.binding_revision, needsRefresh: true, hadReceipt: Boolean(raw.hadReceipt || raw.receipt) }
  } catch { return null }
}
