import type { Chat, Message } from '@/types/chat'

export const cloudPageSize = 80

/** The server limits each page to 200. On reconnect or import also refresh the
 * history in view, stopping at its oldest row. Bound retries if that row
 * disappeared altogether or the phone imported a large new batch. */
export async function reloadCloudHistory(previous: Message[] | undefined,
  fetchPage: (limit: number, offset: number) => Promise<Message[] | undefined>,
  reason: 'reconnect' | 'import' = 'reconnect') {
  const oldest = previous?.[0]?.id
  const size = previous?.length || 0
  const messages: Message[] = []
  let more = false
  let boundary: string | undefined
  do {
    const limit = oldest ? Math.min(200, Math.max(cloudPageSize, size + 1 - messages.length)) : cloudPageSize
    const page = await fetchPage(limit, messages.length)
    if (!page) return
    const anchor = oldest ? page.findIndex(row => row.id === oldest) : -1
    // Each page is chronological. A batch may contain hundreds of older
    // messages. Keep those behind "Ver mensajes anteriores" instead of
    // loading a little more of the entire archive on every socket event.
    const trim = reason === 'import' && size >= cloudPageSize && anchor > 0
    messages.push(...(trim ? page.slice(anchor) : page))
    more = trim || page.length === limit
    boundary = reason === 'import' && oldest && more && anchor < 0 ? page[0]?.id : undefined
    if (!oldest || anchor >= 0) break
  } while (more && messages.length < size + 200)
  return { messages, more, boundary }
}

// A very large import can push the old reading position past the refresh
// limit. Skip only contiguous rows from the newest page when paging again.
export function olderCloudOffset(messages: Message[], boundary?: string) {
  if (!boundary) return messages.length
  const index = messages.findIndex(row => row.id === boundary)
  return index < 0 ? 0 : messages.length - index
}

export type CloudDetail = {
  success?: boolean
  chat?: Chat & { cloud_address_retired_at?: string; customer_service_window_expires_at?: string }
  device?: { id?: string; account_id?: string; provider?: string }
}

/** The conversation endpoint may resolve an old alias. A direct link cannot
 * silently switch the selected profile or the line used to send a reply. */
export function directCloudChat(data: CloudDetail | undefined, account: string, id: string, line?: string) {
  const chat = data?.chat
  const device = data?.device
  if (data?.success !== true || !chat || !device || chat.id !== id || chat.account_id !== account ||
      !chat.device_id || !chat.jid || chat.canonical_chat_id || (line && chat.device_id !== line) ||
      device.account_id !== account || device.id !== chat.device_id || device.provider !== 'whatsapp_cloud_api') return
  return chat
}

type CloudMutation = {
  chat_id: string
  device_id: string
  account_id: string
  message_id: string
  is_from_me: boolean
  cloud_mutation_at: string
  new_body?: string
}

export function cloudCorrection(event: string, payload: unknown, account: string): CloudMutation | undefined {
  if (event !== 'message_edited' && event !== 'message_revoked') return
  const data = payload as Partial<CloudMutation> & { provider?: string } | undefined
  if (data?.provider !== 'whatsapp_cloud_api' || data.account_id !== account ||
      !data.device_id || !data.chat_id || !data.message_id || typeof data.is_from_me !== 'boolean' ||
      !data.cloud_mutation_at || !Number.isFinite(Date.parse(data.cloud_mutation_at)) ||
      (event === 'message_edited' && typeof data.new_body !== 'string')) return
  return {
    account_id: account, device_id: data.device_id, chat_id: data.chat_id, message_id: data.message_id,
    cloud_mutation_at: data.cloud_mutation_at, is_from_me: data.is_from_me,
    new_body: event === 'message_edited' ? data.new_body : undefined,
  }
}

function mutationTime(message: Message) {
  return Date.parse(message.cloud_mutation_at || '') || 0
}

/** Apply a committed event to any loaded page, including saved reading
 * positions. Revocations are final, even if an older response arrives later. */
export function correctCloudTimeline(messages: Message[], change: CloudMutation) {
  const revoke = change.new_body === undefined
  const at = Date.parse(change.cloud_mutation_at)
  let changed = false
  const next = messages.map(item => {
    if (item.chat_id !== change.chat_id || item.device_id !== change.device_id ||
        item.account_id !== change.account_id || item.is_revoked) return item
    if (item.quoted_message_id === change.message_id && revoke) {
      changed = true
      return { ...item, quoted_body: undefined }
    }
    if (item.message_id !== change.message_id || item.is_from_me !== change.is_from_me ||
        at < mutationTime(item) || (!revoke && at === mutationTime(item))) return item
    changed = true
    return {
      ...item, cloud_mutation_at: change.cloud_mutation_at, body: change.new_body,
      is_edited: !revoke, is_revoked: revoke, link_preview: null,
      ...(revoke ? { media_url: undefined, media_filename: undefined, reactions: [], quoted_body: undefined } : {}),
    }
  })
  return changed ? next : messages
}

/** A request may have read yesterday's version before its correction was
 * committed. Retain only events for requests which are still in flight. */
export class CloudPageCorrections {
  private readonly pending = new Map<AbortSignal, CloudMutation[]>()

  begin(signal: AbortSignal) { this.pending.set(signal, []) }

  record(change: CloudMutation) {
    for (const queue of this.pending.values()) queue.push(change)
  }

  finish(signal: AbortSignal, messages: Message[]) {
    const queue = this.pending.get(signal) || []
    this.pending.delete(signal)
    return queue.reduce(correctCloudTimeline, messages)
  }
}

/** Preserve older loaded pages when a delivery or a second import refreshes the tail. */
export function mergeCloudTimeline(current: Message[], incoming: Message[], chat: string, older = false, reloaded?: Message[]) {
  const byID = new Map<string, Message>()
  if (reloaded?.length) {
    // Drop stale rows without losing messages that arrived during the read.
    const missing = new Set(reloaded.map(row => row.id))
    for (const row of incoming) missing.delete(row.id)
    current = current.filter(row => !missing.has(row.id))
  }
  for (const batch of older ? [incoming, current] : [current, incoming]) {
    for (const item of batch) {
      if (item.chat_id !== chat || !item.message_id) continue
      const existing = byID.get(item.message_id)
      if (existing?.is_revoked || (existing && !item.is_revoked &&
          ((existing.is_edited && !item.is_edited) || mutationTime(existing) > mutationTime(item)))) continue
      byID.set(item.message_id, item)
    }
  }
  return [...byID.values()].sort((a, b) => Date.parse(a.timestamp) - Date.parse(b.timestamp) || a.id.localeCompare(b.id))
}
