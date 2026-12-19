import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { historyChanged, useHistoryRecovery } from './useHistoryRecovery'

const events = vi.hoisted(() => new Set<(event: unknown) => void>())
vi.mock('@/lib/api', () => ({
  subscribeWebSocket(listener: (event: unknown) => void) {
    events.add(listener)
    return () => events.delete(listener)
  },
}))

const target = { chatId: 'chat-a', accountId: 'account', deviceId: 'phone' }
const accepted = { success: true, chat_id: 'chat-a', device_id: 'phone', request_id: 'request-1', timeout_seconds: 180 }
const reply = (body: unknown, status = 202) => new Response(JSON.stringify(body), { status })
function progress(changes: Record<string, unknown> = {}) {
  events.forEach(notify => notify({ event: 'history_sync_complete', data: { ...accepted, account_id: 'account', finished: true, ...changes } }))
}

describe('manual history recovery', () => {
  afterEach(() => {
    cleanup()
    events.clear()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('accepts the matching socket result before HTTP confirmation and rejects duplicate clicks', async () => {
    const request = vi.fn(async () => {
      progress({ messages_saved: 1 })
      return reply(accepted)
    })
    const { result } = renderHook(() => useHistoryRecovery('chat-a'))
    await act(async () => { await Promise.all([result.current.recoverHistory(target, request), result.current.recoverHistory(target, request)]) })
    expect(request).toHaveBeenCalledTimes(1)
    expect(result.current.syncingHistory).toBe(false)
    expect(result.current.historySyncFeedback?.message).toMatch(/1 mensaje anterior/)
    expect(events.size).toBe(0)
  })

  it('isolates device, chat, account and request, reporting partial commits with errors', async () => {
    const { result } = renderHook(() => useHistoryRecovery('chat-a'))
    await act(async () => { await result.current.recoverHistory(target, async () => reply(accepted)) })
    act(() => {
      progress({ request_id: 'other' })
      progress({ account_id: 'other' })
      progress({ device_id: 'other' })
      progress({ chat_id: 'other' })
      progress({ finished: false, messages_saved: 2 })
    })
    expect(result.current.syncingHistory).toBe(true)
    expect(result.current.historySyncFeedback?.message).toMatch(/2 mensajes/)
    act(() => progress({ messages_saved: 3, error: 'Se interrumpió la recuperación.' }))
    expect(result.current.historySyncFeedback?.kind).toBe('error')
    expect(result.current.historySyncFeedback?.message).toMatch(/3 mensajes.*interrumpió/)
    expect(result.current.syncingHistory).toBe(false)
  })

  it('abandons an old POST and its event subscription on A → B → A', async () => {
    const { result, rerender } = renderHook(key => useHistoryRecovery(key), { initialProps: 'a' })
    let done!: (res: Response) => void
    const pending = new Promise<Response>(resolve => { done = resolve })
    let sending!: Promise<void>
    act(() => { sending = result.current.recoverHistory(target, () => pending) })
    rerender('b')
    rerender('a')
    expect(events.size).toBe(0)
    await act(async () => { done(reply(accepted)); await sending })
    expect(result.current.syncingHistory).toBe(false)
    expect(result.current.historySyncFeedback).toBeNull()
  })

  it('keeps a quiet request active after 30s and handles missing terminal feedback', async () => {
    vi.useFakeTimers()
    const { result } = renderHook(() => useHistoryRecovery('chat-a'))
    await act(async () => { await result.current.recoverHistory(target, async () => reply(accepted)) })
    act(() => { vi.advanceTimersByTime(30_000) })
    expect(result.current.syncingHistory).toBe(true)
    act(() => { vi.advanceTimersByTime(165_000) })
    expect(result.current.historySyncFeedback?.kind).toBe('error')
    expect(result.current.syncingHistory).toBe(false)
    expect(events.size).toBe(0)
  })

  it.each([null, { id: 'chat-a', device_id: 'phone', contact_id: 'other' }])('never creates or syncs a missing or unrelated chat', async chat => {
    const request = vi.fn(async () => reply({ success: true, chat }, 200))
    vi.stubGlobal('fetch', request)
    const { result } = renderHook(() => useHistoryRecovery('lead'))
    await act(async () => { await result.current.recoverHistory({ phone: '155500001', contactId: 'contact-a' }) })
    expect(request).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledWith('/api/chats/find-by-phone/155500001', expect.anything())
    expect(result.current.historySyncFeedback?.kind).toBe('error')
  })

  it('refreshes repaired messages and ignores a device-only or foreign event', () => {
    expect(historyChanged({ chat_id: 'chat-a', messages_repaired: 1 }, 'chat-a')).toBe(true)
    expect(historyChanged({ messages_saved: 1, device_id: 'phone' }, 'chat-a', 'phone')).toBe(false)
    expect(historyChanged({ chat_id: 'chat-a', messages_saved: 1, device_id: 'other' }, 'chat-a', 'phone')).toBe(false)
  })
})
