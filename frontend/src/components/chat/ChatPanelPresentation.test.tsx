import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeAuthIdentityChange } from '@/lib/authScope'
import type { Chat } from '@/types/chat'
import WhatsAppTextInput from '../WhatsAppTextInput'
import ChatPanel, { chatDayLabel } from './ChatPanel'

vi.mock('@/lib/api', () => ({ subscribeWebSocket: () => () => {}, getOnlineSessionTiming: () => null }))
vi.mock('./MessageBubble', () => ({ default: ({ message }: { message: { body: string } }) => <p>{message.body}</p> }))

const chat: Chat = {
  id: 'room', device_id: 'line', account_id: 'account', name: 'Taller', whatsapp_username: 'taller',
  jid: 'demo@lid', last_message: '', last_message_at: '', unread_count: 0,
}
const response = (body: object) => new Response(JSON.stringify({ success: true, ...body }))
const editor = () => screen.findByRole('textbox', { name: 'Escribe un mensaje…' })
const quickReply = () => screen.getByRole('button', { name: 'Respuestas rápidas' })

function setup(catalogue?: Promise<Response>) {
  const requests = vi.fn(async (url: string) => {
    if (url === '/api/me') return response({ user: { account_id: 'account', id: 'actor' } })
    if (url === '/api/chats/room') return response({
      chat, device: { id: 'line', name: 'Línea', status: 'connected', provider: 'whatsapp_web' },
    })
    if (url.startsWith('/api/quick-replies?')) return catalogue ?? response({ quick_replies: [] })
    if (url.startsWith('/api/chats/room/messages')) {
      const date = new Date(2026, 0, 10, 12)
      return response({ messages: [0, 20, 180].map((seconds, index) => ({
        id: 'm' + index, chat_id: chat.id, message_id: 'source' + index, account_id: chat.account_id,
        body: 'Texto ' + index, message_type: 'text', is_from_me: false, from_jid: chat.jid,
        timestamp: new Date(date.getTime() + seconds * 1000).toISOString(),
      })) })
    }
    return response({ stickers: [] })
  })
  vi.stubGlobal('fetch', requests)
  return requests
}

describe('ChatPanel presentation', () => {
  beforeEach(() => {
    completeAuthIdentityChange()
    localStorage.setItem('token', 'test')
  })
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    localStorage.clear()
    completeAuthIdentityChange()
  })

  it('uses local calendar days, even when the week crosses New Year', () => {
    const today = new Date(2026, 0, 2, 0, 1)
    expect(chatDayLabel(today, today)).toBe('Hoy')
    expect(chatDayLabel(new Date(2026, 0, 1, 23, 59), today)).toBe('Ayer')
    expect(chatDayLabel(new Date(2025, 11, 31), today)).toBe('Miércoles')
    expect(chatDayLabel(new Date(2025, 11, 26), today)).toBe('26/12/2025')
  })

  it('uses the panel width, keeping one editable draft through compact and desktop layouts', async () => {
    setup()
    let width = 800
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(() => new DOMRect(0, 0, width, 640))
    const { container } = render(<ChatPanel chatId={chat.id} initialChat={chat} />)
    const input = await editor()
    const viewport = container.querySelector('[data-chat-messages-viewport]')
    const composer = container.querySelector('[data-chat-composer]')
    await waitFor(() => expect(viewport).toHaveAttribute('data-width', 'wide'))
    expect(composer).toHaveAttribute('data-chat-composer', 'desktop')
    expect(input).toHaveClass('text-[15px]', 'leading-[22px]')
    expect(container.querySelector('[data-chat-header]')).toHaveTextContent('@taller')
    await screen.findByText('Texto 2')
    expect(container.querySelectorAll('[data-chat-day]')).toHaveLength(1)
    expect(container.querySelector('[data-chat-message-id="m1"]')).toHaveClass('mt-0.5')
    expect(container.querySelector('[data-chat-message-id="m2"]')).toHaveClass('mt-3')
    expect(quickReply()).toBeVisible()
    width = 420
    fireEvent.resize(window)
    await waitFor(() => expect(composer).toHaveAttribute('data-chat-composer', 'compact'))
    expect(input).toHaveClass('text-base')
    expect(screen.getByRole('button', { name: 'Tomar una foto' })).toBeVisible()
    fireEvent.paste(input, { clipboardData: { getData: () => 'Borrador' } })
    expect(screen.queryByRole('button', { name: 'Tomar una foto' })).toBeNull()
    width = 320
    fireEvent.resize(window)
    await waitFor(() => expect(viewport).toHaveAttribute('data-width', 'narrow'))
    const attach = screen.getByRole('button', { name: 'Adjuntar archivo' })
    fireEvent.click(attach)
    const menu = screen.getByRole('menu', { name: 'Opciones de adjuntos' })
    expect(within(menu).getByRole('menuitem', { name: 'Tomar una foto' })).toBeVisible()
    fireEvent.keyDown(menu, { key: 'Escape' })
    expect(attach).toHaveFocus()
    width = 900
    fireEvent.resize(window)
    await waitFor(() => expect(composer).toHaveAttribute('data-chat-composer', 'desktop'))
    expect(await editor()).toBe(input)
    expect(input).toHaveTextContent('Borrador')
  })

  it('opens a still-loading catalogue without discarding the draft or sending anything', async () => {
    vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
    let complete!: (response: Response) => void
    const requests = setup(new Promise(resolve => { complete = resolve }))
    render(<ChatPanel chatId={chat.id} initialChat={chat} />)
    const input = await editor()
    fireEvent.paste(input, { clipboardData: { getData: () => 'Mi texto' } })
    fireEvent.click(quickReply())
    expect(await screen.findByRole('dialog', { name: 'Respuestas rápidas' })).toBeVisible()
    expect(quickReply()).toHaveAttribute('aria-expanded', 'true')
    complete(response({ quick_replies: [{ id: 'reply', shortcut: 'hola', title: 'Bienvenida', body: 'Buenos días' }] }))
    await screen.findByRole('option', { name: /Bienvenida/ })
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(input).toHaveTextContent('Mi texto')
    await waitFor(() => expect(input).toHaveFocus())
    fireEvent.click(quickReply())
    fireEvent.click(await screen.findByRole('option', { name: /Bienvenida/ }))
    expect(screen.getByRole('region', { name: 'Mensaje 1' })).toHaveTextContent('Mi texto')
    expect(screen.getByRole('region', { name: 'Mensaje 2' })).toHaveTextContent('Buenos días')
    expect(screen.getByRole('button', { name: 'Enviar respuesta rápida preparada' })).toBeEnabled()
    expect(requests.mock.calls.filter(([url]) => url.startsWith('/api/quick-replies?'))).toHaveLength(1)
    expect(requests.mock.calls.some(([url]) => url.includes('/messages/send'))).toBe(false)
  })

  it('keeps the original editor style outside the floating composer', () => {
    render(<WhatsAppTextInput value="" placeholder="Pie de foto" onChange={vi.fn()} singleLine />)
    expect(screen.getByRole('textbox')).toHaveClass('border', 'text-sm', 'min-h-[42px]')
  })
})
