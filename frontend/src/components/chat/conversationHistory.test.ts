import { describe, expect, it } from 'vitest'
import type { Message } from '@/types/chat'
import { cacheConversation, canLoadHistoryPage, compactHistory, initialHistoryOffset, mergeRecentHistory, type CachedChatMessages } from './conversationHistory'

function row(n: number): Message {
  return {
    id: 'row-' + n, message_id: 'wa-' + n, timestamp: new Date(n * 1000).toISOString(),
    is_from_me: true, is_read: false, status: 'sent', body: String(n),
  }
}

const batch = (start: number, size = 50) => Array.from({ length: size }, (_, i) => row(start + i))
const optimistic = { ...row(42), id: 'optimistic-7', message_id: 'optimistic-7', status: 'sending' }
const pending = () => false

describe('continuous recent history', () => {
  it('drops a stale prefix after 100 new messages while another chat was open', () => {
    const old = batch(1)
    const page = batch(101)
    const merged = mergeRecentHistory([...old, row(151), optimistic], page, old, pending)
    expect(merged.map(m => m.id)).toEqual([...page, row(151), optimistic].map(m => m.id))
    expect(merged.filter(m => !m.id.startsWith('optimistic-'))).toHaveLength(51)
  })

  it('keeps the older prefix if the windows overlap, without regressing receipts', () => {
    const old = batch(1, 100)
    old[99].status = 'read'
    const merged = mergeRecentHistory(old, batch(86), old, pending)
    expect(merged.map(m => m.id)).toEqual(batch(1, 135).map(m => m.id))
    expect(merged[99].status).toBe('read')
  })

  it('drops removed history after an empty snapshot but keeps live and pending rows', () => {
    const old = batch(1)
    expect(mergeRecentHistory([...old, row(51), optimistic], [], old, pending)).toEqual([row(51), optimistic])
  })

  it('does not issue a duplicate page on a scroll while changing conversation', () => {
    expect(canLoadHistoryPage(0, false, true, false)).toBe(false)
    expect(canLoadHistoryPage(50, true, true, false)).toBe(false)
    expect(canLoadHistoryPage(50, false, true, true)).toBe(false)
    expect(canLoadHistoryPage(50, false, false, false)).toBe(false)
    expect(canLoadHistoryPage(50, false, true, false)).toBe(true)
  })

  it('opens the virtual window around the original top message after prepending page three', () => {
    const rows = batch(1, 150)
    rows[0].media_url = '/image'
    rows[1].quoted_message_id = 'wa-1'
    expect(initialHistoryOffset(rows, 'row-51', 22)).toBe(225 + 110 + 48 * 68)
    expect(initialHistoryOffset(rows, 'deleted', 22)).toBe(22)
    expect(initialHistoryOffset(rows, undefined, 810)).toBe(810)
  })

  it('bounds inactive history without evicting a pending message', () => {
    const cache = new Map<string, CachedChatMessages>()
    cacheConversation(cache, 'pending', { messages: [optimistic, ...batch(1, 1000)], hasMore: false })
    compactHistory(cache, 'pending')
    for (let i = 0; i < 100; i++) cacheConversation(cache, String(i), { messages: [row(i)], hasMore: false })
    expect(cache.size).toBe(16)
    expect(cache.get('pending')).toEqual({ messages: [optimistic, ...batch(901, 100)], hasMore: true })
    expect(cache.has('0')).toBe(false)
    expect(cache.has('99')).toBe(true)
  })
})
