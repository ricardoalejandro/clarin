import { afterEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from './authScope'
import { setSharedWebSocketOfflineSuppressed, subscribeWebSocket } from './api'
class FakeSocket {
  static OPEN = 1
  static CONNECTING = 0
  static sockets: FakeSocket[] = []
  readyState = FakeSocket.OPEN
  onopen: (() => void) | null = null
  onmessage: ((event: { data: string }) => void) | null = null
  onclose: ((event: CloseEvent) => void) | null = null
  onerror: (() => void) | null = null
  send = vi.fn()
  close = vi.fn(() => { this.readyState = 3 })
  constructor(_url: string) { FakeSocket.sockets.push(this) }
}
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals(); FakeSocket.sockets = []; localStorage.removeItem('token') })
describe('shared websocket identity leases', () => {
  it('consumes a pending reconnect when the network returns, once across all subscribers', () => {
    vi.useFakeTimers()
    vi.stubGlobal('WebSocket', FakeSocket)
    localStorage.setItem('token', 'cookie-session')
    completeAuthIdentityChange()
    const closeA = subscribeWebSocket(vi.fn()), closeB = subscribeWebSocket(vi.fn())
    try {
      const resume = () => {
        window.dispatchEvent(new Event('online'))
        document.dispatchEvent(new Event('visibilitychange'))
      }
      resume()
      expect(FakeSocket.sockets).toHaveLength(1)
      FakeSocket.sockets[0].onclose?.({ code: 1006 } as CloseEvent)
      resume()
      expect(FakeSocket.sockets).toHaveLength(2)
      FakeSocket.sockets[1].onclose?.({ code: 1006 } as CloseEvent)
      vi.advanceTimersByTime(1000)
      expect(FakeSocket.sockets).toHaveLength(2)
      vi.advanceTimersByTime(1000)
      expect(FakeSocket.sockets).toHaveLength(3)
      FakeSocket.sockets[2].onclose?.({ code: 1006 } as CloseEvent)
      setSharedWebSocketOfflineSuppressed(true)
      resume()
      vi.advanceTimersByTime(30_000)
      expect(FakeSocket.sockets).toHaveLength(3)
    } finally {
      closeA()
      closeB()
      setSharedWebSocketOfflineSuppressed(false)
    }
    window.dispatchEvent(new Event('online'))
    expect(FakeSocket.sockets).toHaveLength(3)
  })
  it('reopens after a cookie identity change and rejects late events from the previous actor', () => {
    vi.stubGlobal('WebSocket', FakeSocket)
    localStorage.setItem('token', 'cookie-session'); completeAuthIdentityChange()
    const listener = vi.fn(), unsubscribe = subscribeWebSocket(listener)
    const oldSocket = FakeSocket.sockets[0]
    oldSocket.onmessage?.({ data: JSON.stringify({ event: 'chat_pin_updated', data: { chat_id: 'same-chat', pin_version: 2 } }) })
    expect(listener).toHaveBeenCalledTimes(1)
    beginAuthIdentityChange()
    expect(oldSocket.close).toHaveBeenCalledOnce(); expect(FakeSocket.sockets).toHaveLength(1)
    oldSocket.onmessage?.({ data: JSON.stringify({ event: 'chat_pin_updated', data: { chat_id: 'same-chat', pin_version: 3 } }) })
    expect(listener).toHaveBeenCalledTimes(1)
    completeAuthIdentityChange()
    expect(FakeSocket.sockets).toHaveLength(2)
    const nextSocket = FakeSocket.sockets[1]
    oldSocket.onclose?.({ code: 1000 } as CloseEvent)
    oldSocket.onmessage?.({ data: JSON.stringify({ event: 'chat_pin_updated', data: { pin_version: 4 } }) })
    nextSocket.onmessage?.({ data: JSON.stringify({ event: 'chat_pin_updated', data: { pin_version: 1 } }) })
    expect(listener).toHaveBeenCalledTimes(2)
    expect(listener).toHaveBeenLastCalledWith({ event: 'chat_pin_updated', data: { pin_version: 1 } })
    unsubscribe(); expect(nextSocket.close).toHaveBeenCalledOnce()
  })
})
