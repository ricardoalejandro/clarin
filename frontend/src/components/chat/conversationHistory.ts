import type { Message } from '@/types/chat'
import { mergeFetchedMessages } from './messageState'

export type CachedChatMessages = { messages: Message[]; hasMore: boolean }
export const HISTORY_PAGE_SIZE = 50
const RECENT_CHATS = 16
const INACTIVE_ROWS = 2 * HISTORY_PAGE_SIZE

/** An inactive conversation is a tail, never two disjoint pages. Pending rows
 * have their own lifetime and must remain available for acknowledgement/retry. */
export function cacheConversation(cache: Map<string, CachedChatMessages>, id: string, page: CachedChatMessages) {
  cache.delete(id)
  cache.set(id, page)
  if (cache.size <= RECENT_CHATS) return
  for (const [key, value] of cache) {
    if (cache.size <= RECENT_CHATS || key === id) break
    if (!value.messages.some(isLocal)) cache.delete(key)
  }
}

const isLocal = (m: Message) => m.id.startsWith('optimistic-')

export function compactHistory(cache: Map<string, CachedChatMessages>, id: string) {
  const page = cache.get(id)
  if (!page || page.messages.length <= INACTIVE_ROWS) return
  const start = page.messages.length - INACTIVE_ROWS
  const messages = page.messages.filter((row, index) => index >= start || isLocal(row))
  cache.set(id, { messages, hasMore: true })
}

/** A complete newer page without overlap means that offset=current.length
 * would skip unseen messages. Keep in-flight rows and count only the new tail.
 * Changes received after the fetch began must survive an older HTTP snapshot. */
export function mergeRecentHistory(current: Message[], page: Message[], baseline: Message[], pending: (id: string) => boolean) {
  const first = page[0]
  const full = page.length >= HISTORY_PAGE_SIZE
  const overlaps = first && baseline.some(row => row.id === first.id || (row.message_id && row.message_id === first.message_id))
  if (!baseline.length || (full && overlaps)) return mergeFetchedMessages(current, page, pending)
  const old = new Set(baseline.map(row => row.id))
  const live = current.filter(row => isLocal(row) || !old.has(row.id))
  // Retain richer delivery/read/quote data for rows that are still present.
  const ids = new Set(page.map(row => row.id))
  const keep = current.filter(row => old.has(row.id) && !isLocal(row) && ids.has(row.id))
  return mergeFetchedMessages([...keep, ...live], page, pending)
}

export function canLoadHistoryPage(count: number, fetching: boolean, hasMore: boolean, inContext: boolean) {
  return count > 0 && !fetching && hasMore && !inContext
}

export function estimateHistoryRow(row: Message) {
  return row.media_url ? 225 : row.quoted_message_id ? 110 : 68
}

// The first virtual render replaces the short, fully mounted history.
// Start near the previous top row, before measuring its actual position.
export function initialHistoryOffset(rows: Message[], anchor: string | undefined, fallback: number) {
  if (!anchor) return fallback
  let offset = 0
  for (const row of rows) {
    if (row.id === anchor) return offset
    offset += estimateHistoryRow(row)
  }
  return fallback
}
