import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import type { Message } from '@/types/chat'
import { ChatSendQueue, type ManualSend, type SendTarget } from './chatSendQueue'

const session = vi.hoisted(() => ({ account_id: 'account', scope: 'session' }))
vi.mock('@/lib/api', () => ({ getOnlineSessionTiming: () => ({ session }) }))

function target(overrides: Partial<SendTarget> = {}): SendTarget {
  return { scope: getAuthScope(), accountId: 'account', userId: 'user', sessionScope: 'session',
    chatId: 'chat', deviceId: 'device', jid: 'destination', revision: 7, phone: '1234', senderSession: 1, ...overrides }
}

function item(operationId: string, to = target()): ManualSend {
  return {
    target: to, operationId, tempId: 'optimistic-' + operationId, type: 'text',
    body: JSON.stringify({ chat_id: to.chatId, device_id: to.deviceId, to: to.jid, body: 'Igual', client_operation_id: operationId }),
  }
}

function message(id: string, to = target()): Message {
  return { id, account_id: to.accountId, chat_id: to.chatId, device_id: to.deviceId, message_id: 'wa-' + id,
    message_type: 'text', status: 'sent', body: 'Igual', is_from_me: true, is_read: false, timestamp: '2026-01-01T00:00:00Z' }
}

function response(body: object, status = 200) { return new Response(JSON.stringify(body), { status }) }
const success = (id: string, to?: SendTarget) => response({ success: true, message: message(id, to) })

function setup() {
  const changed = vi.fn()
  const queue = new ChatSendQueue(changed)
  const requests: Array<{ url: string; init: RequestInit; resolve: (response: Response) => void }> = []
  vi.stubGlobal('fetch', (url: string, init: RequestInit) => new Promise<Response>(resolve => requests.push({ url, init, resolve })))
  return { queue, requests, changed }
}

describe('manual chat send queue', () => {
  beforeEach(() => { session.scope = 'session'; completeAuthIdentityChange() })
  afterEach(() => { vi.unstubAllGlobals(); completeAuthIdentityChange() })

  it('rejects the whole batch on mixed targets, duplicate operations, duplicate rows or insufficient capacity', () => {
    const { queue, requests } = setup()
    expect(queue.enqueueBatch([item('a'), item('b', target({ chatId: 'other' }))])).toBe(false)
    expect(queue.enqueueBatch([item('a'), item('a')])).toBe(false)
    expect(queue.enqueueBatch([item('a'), { ...item('b'), tempId: 'optimistic-a' }])).toBe(false)
    expect(queue.pending).toBe(false)
    expect(requests).toHaveLength(0)
    expect(queue.enqueueBatch(Array.from({ length: 91 }, (_, i) => item(String(i))))).toBe(true)
    expect(queue.enqueueBatch(Array.from({ length: 10 }, (_, i) => item('photo-' + i)))).toBe(false)
    expect(queue.canEnqueue(target(), 9)).toBe(true)
    expect(requests).toHaveLength(1)
    queue.cancel(() => true, true)
  })

  it.each(['ack-first', 'echo-first'])('matches identical messages only by authenticated operation and both canonical IDs (%s)', async order => {
    const { queue, requests, changed } = setup()
    const first = queue.enqueue(item('a'))
    const second = queue.enqueue(item('b'))
    expect(requests).toHaveLength(1)
    expect(changed).toHaveBeenLastCalledWith(expect.objectContaining({ operationId: 'b' }), 'queued')
    const headers = new Headers(requests[0].init.headers)
    expect(headers.get('X-Chat-Binding-Revision')).toBe('7')
    expect(headers.get('X-Chat-ID')).toBe('chat')
    expect(headers.get('X-Chat-Account-ID')).toBe('account')
    expect(headers.get('X-Chat-User-ID')).toBe('user')
    expect(headers.get('X-Chat-Session-Scope')).toBe('session')
    const ack = { account_id: 'account', user_id: 'user', chat_id: 'chat', device_id: 'device', operation_id: 'a', id: 'one', message_id: 'wa-one' }
    queue.receipt('chat', 'device', ['wa-one'], 'read', '2026-01-01T00:00:02Z')
    queue.receipt('chat', 'device', ['wa-one'], 'delivered', '2026-01-01T00:00:01Z')
    queue.echo(message('other-tab'))
    queue.acknowledge({ ...ack, user_id: 'other' })
    queue.acknowledge({ ...ack, account_id: 'other' })
    queue.acknowledge({ ...ack, device_id: 'other' })
    queue.acknowledge({ ...ack, operation_id: 'b' })
    if (order === 'echo-first') queue.echo(message('one'))
    else queue.acknowledge(ack)
    expect(requests).toHaveLength(1)
    if (order === 'echo-first') queue.acknowledge(ack)
    else queue.echo(message('one'))
    expect(await first).toBe(true)
    expect(requests).toHaveLength(2)
    expect(changed).toHaveBeenCalledWith(expect.objectContaining({ operationId: 'a' }), 'confirmed',
      expect.objectContaining({ id: 'one', status: 'read', delivered_at: '2026-01-01T00:00:01Z' }))
    requests[0].resolve(response({}, 502))
    queue.acknowledge(ack)
    queue.echo(message('one'))
    requests[1].resolve(success('two'))
    expect(await second).toBe(true)
    expect(queue.pending).toBe(false)
    expect(requests).toHaveLength(2)
    expect(changed.mock.calls.filter(([, state]) => state === 'confirmed')).toHaveLength(2)
  })

  it('stops on ambiguity and checks via GET only, even when retry is requested twice', async () => {
    const { queue, requests } = setup()
    const first = queue.enqueue(item('a'))
    const next = queue.enqueue(item('b'))
    requests[0].resolve(response({}, 502))
    await vi.waitFor(() => expect(requests).toHaveLength(2))
    expect(requests[1].url).toBe('/api/messages/operations/a')
    expect(requests[1].init.body).toBeUndefined()
    requests[1].resolve(response({ success: true, operation_id: 'a', state: 'uncertain' }))
    expect(await first).toBe(false)
    expect(queue.pending).toBe(true)
    const result = queue.retry(target(), 'optimistic-a')
    expect(queue.retry(target(), 'optimistic-a')).toBeUndefined()
    expect(requests[2].url).toBe('/api/messages/operations/a')
    requests[2].resolve(response({ success: true, state: 'sent', operation_id: 'a', message: message('one') }))
    expect(await result).toBe(true)
    expect(JSON.parse(String(requests[3].init.body)).client_operation_id).toBe('b')
    requests[3].resolve(success('two'))
    expect(await next).toBe(true)
    expect(requests.filter(r => r.init.method === 'POST')).toHaveLength(2)
  })

  it.each(['ai_bot_sending', 'ai_bot_reservation_unavailable'])('keeps a blocked operator draft for a deliberate retry (%s)', async (code) => {
    const { queue, requests, changed } = setup()
    const first = queue.enqueue(item('held'))
    const detail = 'Revisa la conversación antes de enviar otro mensaje.'
    requests[0].resolve(response({ success: false, code, error: detail }, 409))
    expect(await first).toBe(false)
    expect(queue.pending).toBe(true)
    expect(changed).toHaveBeenCalledWith(expect.objectContaining({ operationId: 'held' }), 'failed', undefined, detail)
    queue.recheck()
    expect(requests).toHaveLength(1)
    const retry = queue.retry(target(), 'optimistic-held')
    expect(requests[1].init.method).toBe('POST')
    expect(requests[1].init.body).toBe(requests[0].init.body)
    requests[1].resolve(success('only'))
    expect(await retry).toBe(true)
    expect(queue.pending).toBe(false)
  })

  it('permits independent chats while retaining the first recipient, rejects foreign retries and advances after explicit discard', async () => {
    const { queue, requests } = setup()
    const first = queue.enqueue(item('a'))
    const next = queue.enqueue(item('b'))
    const other = target({ chatId: 'other', jid: 'other-jid', deviceId: 'other-device' })
    const parallel = queue.enqueue(item('c', other))
    expect(requests).toHaveLength(2)
    requests[1].resolve(success('three', other))
    expect(await parallel).toBe(true)
    requests[0].resolve(response({ error: 'bloqueado' }, 403))
    expect(await first).toBe(false)
    for (const different of [{ accountId: 'foreign' }, { userId: 'other' }, { sessionScope: 'new' }, { phone: 'new' }, { jid: 'other' }, { deviceId: 'other' }, { revision: 8 }, { senderSession: 2 }]) {
      expect(queue.retry(target(different), 'optimistic-a')).toBeUndefined()
      queue.discard(target(different), 'optimistic-a')
      expect(await queue.enqueue(item('rejected', target(different)))).toBe(false)
    }
    expect(requests).toHaveLength(2)
    queue.discard(target(), 'optimistic-a')
    expect(JSON.parse(String(requests[2].init.body))).toMatchObject({ chat_id: 'chat', device_id: 'device', to: 'destination', client_operation_id: 'b' })
    requests[2].resolve(success('two'))
    expect(await next).toBe(true)
  })

  it.each(['scope', 'session', 'line'])('refuses to post after a %s change during media preparation', async change => {
    const { queue, requests } = setup()
    let release!: (body: string) => void
    const send = item('upload')
    const first = queue.enqueue({ ...send, body: undefined, type: 'image', prepare: () => new Promise(resolve => { release = resolve }) })
    const second = queue.enqueue(item('text'))
    if (change === 'scope') beginAuthIdentityChange()
    if (change === 'session') session.scope = 'replacement'
    if (change === 'line') queue.cancel(t => t.deviceId === 'device')
    release(send.body!)
    await Promise.resolve()
    expect(requests).toHaveLength(0)
    queue.cancel(() => true, true)
    expect(await first).toBe(false)
    expect(await second).toBe(false)
    expect(queue.pending).toBe(false)
  })

  it('rejects a mismatched canonical HTTP response and a wrong operation lookup', async () => {
    const { queue, requests, changed } = setup()
    const send = queue.enqueue(item('a'))
    requests[0].resolve(success('one', target({ accountId: 'foreign' })))
    await vi.waitFor(() => expect(requests).toHaveLength(2))
    requests[1].resolve(response({ success: true, operation_id: 'other', state: 'sent', message: message('one') }))
    expect(await send).toBe(false)
    expect(changed).toHaveBeenLastCalledWith(expect.anything(), 'uncertain', undefined, expect.any(String))
    queue.cancel(() => true)
  })
})
