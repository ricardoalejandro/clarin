import type { Message } from '@/types/chat'
import { hasSameMessageIdentity, orderChatMessages } from './messageState'

export const SEARCH_PAGE_SIZE = 20
const MAX_SEARCH_WINDOW = 120

export type ConversationSearchPage = {
  offset: number
  total: number
  messages: Message[]
  historyOffset: number
}

// Keep only the nearest pages for the current query. Search order is newest
// first, whereas context windows and the visible conversation are chronological.
export function rememberSearchPage(pages: ConversationSearchPage[], page: ConversationSearchPage) {
  return [page, ...pages.filter(p => p.offset !== page.offset && p.total === page.total)
    .sort((a, b) => Math.abs(a.offset - page.offset) - Math.abs(b.offset - page.offset))
    .slice(0, 2)]
}

export function mergeSearchWindow(previous: Message[] | null, incoming: Message[], target: Message): Message[] {
  if (!previous?.length) return incoming
  const ids = new Set(incoming.map(row => row.id))
  const providerIds = new Set(incoming.map(row => row.message_id).filter(Boolean))
  const remaining = previous.filter(row => !ids.has(row.id) && !providerIds.has(row.message_id))
  // Never splice unrelated portions of history into a seemingly continuous chat.
  if (remaining.length === previous.length) return incoming
  const merged = orderChatMessages([...remaining, ...incoming])
  if (merged.length <= MAX_SEARCH_WINDOW) return merged
  const index = merged.findIndex(row => hasSameMessageIdentity(row, target))
  const start = Math.max(0, Math.min(index - MAX_SEARCH_WINDOW / 2, merged.length - MAX_SEARCH_WINDOW))
  return merged.slice(start, start + MAX_SEARCH_WINDOW)
}
