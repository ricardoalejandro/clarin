import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ChatAPIPage from '@/app/dashboard/chat-api/page'

const cloud = vi.hoisted(() => ({
  get: vi.fn(), put: vi.fn(), event: (_event: unknown) => {},
}))
vi.mock('@/lib/api', () => ({
  apiGet: cloud.get,
  apiPut: cloud.put,
  apiPost: vi.fn(),
  subscribeWebSocket: (listener: (event: unknown) => void) => {
    cloud.event = listener
    return () => {}
  },
}))
vi.mock('./EmojiPicker', () => ({ default: () => null }))

afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('keeps a late Cloud reaction failure and foreign echoes out of another chat with the same WhatsApp message ID', async () => {
  Object.assign(HTMLElement.prototype, { scrollIntoView: vi.fn() })
  const chats = ['A', 'B'].map(id => ({
    id, name: 'Contacto ' + id, account_id: 'account', device_id: 'line-' + id, jid: 'peer@s.whatsapp.net',
    customer_service_window_expires_at: new Date(Date.now() + 60000).toISOString(),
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
    return { success: true, data: { channels: chats.map(item => ({ id: item.device_id })), chats, messages: [msg] } }
  })
  let reject!: () => void
  cloud.put.mockImplementation(() => new Promise(resolve => {
    reject = () => resolve({ success: false, error: 'Fallo de la otra conversación' })
  }))
  render(<ChatAPIPage />)
  fireEvent.click(await screen.findByText('Contacto A'))
  fireEvent.click(await screen.findByRole('button', { name: 'Reaccionar al mensaje' }))
  fireEvent.click(screen.getByRole('button', { name: 'Reaccionar con 👍' }))
  expect(cloud.put).toHaveBeenCalledExactlyOnceWith('/api/chat-api/chats/A/messages/shared/reaction', expect.objectContaining({ emoji: '👍' }))
  fireEvent.click(screen.getByText('Contacto B'))
  const heart = await screen.findByRole('button', { name: /Ver quién reaccionó con ❤️/ })
  for (const scope of [{ device_id: 'line-A' }, { account_id: 'other' }]) {
    act(() => cloud.event({ event: 'message_reaction', data: { ...scope, chat_id: 'B', target_message_id: 'shared', is_from_me: true, emoji: '😮' } }))
    expect(heart).toBeInTheDocument()
  }
  await act(async () => reject())
  expect(heart).toBeInTheDocument()
  expect(screen.queryByText('Fallo de la otra conversación')).toBeNull()
})
