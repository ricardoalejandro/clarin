import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ChatAPIPage from '@/app/dashboard/chat-api/page'
import { getAuthScope } from '@/lib/authScope'
import { ChatInboxSession } from './chatInboxSession'

const cloud = vi.hoisted(() => ({
  get: vi.fn(), put: vi.fn(), event: (_event: unknown) => {},
}))
vi.mock('@/lib/api', () => ({
  apiGet: cloud.get,
  api: (path: string, options: RequestInit) => options.method === 'GET' ? cloud.get(path, options) : cloud.put(path, options),
  getOnlineSessionTiming: () => ({ session: { account_id: 'account', scope: 'session' } }),
  subscribeWebSocket: (listener: (event: unknown) => void) => {
    cloud.event = listener
    return () => {}
  },
}))
vi.mock('./EmojiPicker', () => ({ default: () => null }))

afterEach(() => {
  cleanup()
  window.history.replaceState(null, '', '/')
  cloud.get.mockReset()
  cloud.put.mockReset()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it.each(['open', 'switch', 'actor'])('ties direct links and read receipts to the selected chat and session (%s)', async action => {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(1220)
  // jsdom has no layout and starts without window focus. Exercise the
  // visible last-row boundary, including a message arriving behind a tab.
  const focus = vi.spyOn(document, 'hasFocus').mockReturnValue(false)
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(440)
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockReturnValue(440)
  vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    return this.getAttribute('data-chat-message-id') === 'row' ?
      new DOMRect(40, 370, 180, 45) : new DOMRect(0, 0, 1220, 440)
  })
  if (!globalThis.CSS?.escape) vi.stubGlobal('CSS', { ...globalThis.CSS, escape: (s: string) => s })
  window.history.replaceState(null, '', '/dashboard/chat-api?open=B&device=line&other=kept')
  const chat = {
    id: 'B', account_id: 'account', device_id: 'line', jid: 'peer@s.whatsapp.net', name: 'Destino', unread_count: 1,
    last_message_at: new Date().toISOString(), customer_service_window_expires_at: new Date(Date.now() + 60000).toISOString(),
  }
  const device = { id: 'line', account_id: 'account', provider: 'whatsapp_cloud_api', status: 'connected', api_sending_enabled: true }
  let finish!: () => void
  const held = new Promise<void>(resolve => { finish = resolve })
  let pending: AbortSignal | undefined
  cloud.get.mockImplementation(async (path: string, options: RequestInit) => {
    if (path.includes('/chats/B')) {
      const headers = options.headers as Headers
      expect(headers.get('X-Chat-User-ID')).toBe('owner')
      expect(headers.get('X-Chat-Session-Scope')).toBe('session')
      if (path.endsWith('/chats/B')) return { success: true, data: { success: true, chat, device } }
      pending = options.signal || undefined
      await held
      return { success: true, data: { messages: [{
        id: 'row', message_id: 'id', account_id: 'account', chat_id: 'B', device_id: 'line', body: 'Mensaje del destino',
        timestamp: new Date().toISOString(), is_from_me: false, is_read: false, message_type: 'text', status: 'received',
      }] } }
    }
    return { success: true, data: { channels: [device], chats: [{ ...chat, id: 'A', name: 'Alternativa', unread_count: 0 }], messages: [] } }
  })
  cloud.put.mockResolvedValue({ success: true, data: { unread_count: 0 } })
  const page = (id: string) => <ChatInboxSession.Provider value={{ id, account_id: 'account', scope: getAuthScope(), sessionScope: 'session' }}>
    <ChatAPIPage />
  </ChatInboxSession.Provider>
  const view = render(page('owner'))
  await waitFor(() => expect(pending).toBeDefined())
  expect(window.location.search).toBe('?other=kept')
  expect(cloud.put).not.toHaveBeenCalled()
  if (action === 'switch') fireEvent.click(screen.getByText('Alternativa'))
  if (action === 'actor') view.rerender(page('other-operator'))
  await act(async () => finish())
  if (action === 'open') {
    expect(await screen.findByText('Mensaje del destino')).toBeInTheDocument()
    await act(async () => new Promise<void>(done => requestAnimationFrame(() => done())))
    expect(cloud.put).not.toHaveBeenCalled()
    focus.mockReturnValue(true)
    fireEvent.focus(window)
    await waitFor(() => expect(cloud.put).toHaveBeenCalledExactlyOnceWith('/api/chat-api/chats/B/read', expect.objectContaining({
      method: 'POST', body: JSON.stringify({ through_message_id: 'row' }),
    })))
    fireEvent.focus(window)
    await act(async () => new Promise<void>(done => requestAnimationFrame(() => done())))
    expect(cloud.put).toHaveBeenCalledOnce()
  } else {
    expect(pending?.aborted).toBe(true)
    expect(screen.queryByText('Mensaje del destino')).toBeNull()
    expect(cloud.put).not.toHaveBeenCalled()
  }
})

it('keeps a late Cloud reaction failure and foreign echoes out of another chat with the same WhatsApp message ID', async () => {
  vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} }))
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  vi.spyOn(Element.prototype, 'clientWidth', 'get').mockReturnValue(1220)
  const chats = ['A', 'B'].map(id => ({
    id, name: 'Contacto ' + id, account_id: 'account', device_id: 'line-' + id, jid: 'peer@s.whatsapp.net',
    customer_service_window_expires_at: new Date(Date.now() + 60000).toISOString(),
    last_message_at: new Date().toISOString(), last_message: 'Texto ' + id, unread_count: 0,
  }))
  cloud.get.mockImplementation(async (path: string) => {
    const chat = path.includes('/chats/A/') ? chats[0] : chats[1]
    const msg = {
      id: 'row-' + chat.id, chat_id: chat.id, account_id: chat.account_id, device_id: chat.device_id,
      message_id: 'shared', message_type: 'text', body: 'Texto ' + chat.id, status: 'read', is_from_me: false,
      timestamp: new Date().toISOString(),
      reactions: [{
        id: 'own', target_message_id: 'shared', sender_jid: 'line-B', is_from_me: true,
        device_id: 'line-B', emoji: chat.id === 'A' ? '👍' : '❤️',
      }],
    }
    return { success: true, data: {
      channels: chats.map(item => ({ id: item.device_id, status: 'connected', api_sending_enabled: true })),
      chats, total: chats.length, messages: [msg],
    } }
  })
  let reject!: () => void
  cloud.put.mockImplementation(() => new Promise(resolve => {
    reject = () => resolve({ success: false, status: 422, data: { code: 'meta_send_rejected' } })
  }))
  const owner = { id: 'operator', account_id: 'account', scope: getAuthScope(), sessionScope: 'session' }
  render(<ChatInboxSession.Provider value={owner}><ChatAPIPage /></ChatInboxSession.Provider>)
  fireEvent.click(await screen.findByText('Contacto A'))
  fireEvent.click(await screen.findByRole('button', { name: 'Reaccionar al mensaje' }))
  fireEvent.click(screen.getByRole('button', { name: 'Reaccionar con 👍' }))
  expect(cloud.put).toHaveBeenCalledExactlyOnceWith('/api/chat-api/chats/A/messages/shared/reaction', expect.objectContaining({ method: 'PUT' }))
  const { body, headers } = cloud.put.mock.calls[0][1] as { body: string; headers: Headers }
  expect(JSON.parse(body)).toEqual({ device_id: 'line-A', emoji: '👍', operation_id: expect.stringMatching(/^[a-f0-9-]{36}$/i) })
  expect(headers.get('X-Chat-Account-ID')).toBe('account')
  expect(headers.get('X-Chat-User-ID')).toBe('operator')
  expect(headers.get('X-Chat-Session-Scope')).toBe('session')
  fireEvent.click(screen.getByText('Contacto B'))
  const heart = await screen.findByRole('button', { name: /Ver quién reaccionó con ❤️/ })
  for (const scope of [{ device_id: 'line-A' }, { account_id: 'other' }]) {
    act(() => cloud.event({ event: 'message_reaction', data: { ...scope, chat_id: 'B', target_message_id: 'shared', is_from_me: true, emoji: '😮' } }))
    expect(heart).toHaveAccessibleName(/Ver quién reaccionó con ❤️/)
    expect(screen.queryByRole('button', { name: /Ver quién reaccionó con 😮/ })).toBeNull()
  }
  await act(async () => reject())
  expect(heart).toHaveAccessibleName(/Ver quién reaccionó con ❤️/)
  expect(screen.queryByRole('alert')).toBeNull()
  act(() => cloud.event({ event: 'message_reaction', data: {
    account_id: 'account', device_id: 'line-B', chat_id: 'B', target_message_id: 'shared', is_from_me: true, emoji: '😮',
  } }))
  expect(screen.getByRole('button', { name: /Ver quién reaccionó con 😮/ })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /Ver quién reaccionó con ❤️/ })).toBeNull()
  fireEvent.click(screen.getByText('Contacto A'))
  expect(await screen.findByRole('alert')).toHaveTextContent('Meta rechazó la reacción.')
  expect(cloud.put).toHaveBeenCalledOnce()
})
