import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chat, Device, Message } from '@/types/chat'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { mergeSearchWindow, rememberSearchPage, type ConversationSearchPage } from './conversationSearch'
import ChatPanel from './ChatPanel'
import ShareStatusDialog from './ShareStatusDialog'

vi.mock('@/lib/api', () => ({ subscribeWebSocket: () => () => {}, getOnlineSessionTiming: () => null }))
vi.mock('./MessageBubble', () => ({ default: ({ message }: { message: Message }) => <span>{message.body}</span> }))
vi.mock('./ContactPanel', () => ({ default: () => null }))
vi.mock('./ForwardMessageModal', () => ({ default: () => null }))
vi.mock('./MessageInfoDialog', () => ({ default: () => null }))
vi.mock('./QuickReplyPicker', () => ({ default: () => null }))
vi.mock('./ChatDocumentViewer', () => ({ default: () => null }))
vi.mock('../ContactSelector', () => ({ default: () => null }))

const chat: Chat = { id: 'chat-search', jid: 'test@s.whatsapp.net', name: 'QA', device_id: 'device', unread_count: 0, last_message: '', last_message_at: '' }
const device: Device = {
  id: 'device', name: 'Canal QA', status: 'connected', provider: 'whatsapp_web',
  runtime_capabilities: { can_start_chat: true, can_check_whatsapp: true, can_send_sticker: true, can_send_animated_sticker: false, can_send_reaction: false, can_publish_status: false, can_sync_own_status: false },
}
const message = (n: number): Message => ({
  id: 'row-' + n, chat_id: chat.id, device_id: device.id, message_id: 'wa-' + n, body: 'Texto ' + n,
  from_jid: chat.jid, from_name: 'QA', message_type: 'text', is_from_me: false,
  is_read: true, status: 'received', timestamp: new Date(1700000000000 + n * 1000).toISOString(),
})
const rows = (first: number, count: number) => Array.from({ length: count }, (_, i) => message(first + i))
const response = (data: object) => Response.json({ success: true, ...data })
const advance = (time: number) => act(async () => { await vi.advanceTimersByTimeAsync(time) })
const button = (name: string) => screen.getByRole('button', { name })

async function mount(search: (url: URL, init?: RequestInit) => Response | Promise<Response>, stickers = true) {
  const current = { ...device, runtime_capabilities: { ...device.runtime_capabilities!, can_send_sticker: stickers } }
  const requests: string[] = []
  const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input)
    if (path === '/api/me') return response({ user: { id: 'agent', account_id: 'account' } })
    if (path === '/api/chats/' + chat.id) return response({ chat, device: current })
    if (path.includes('/messages/search?') || path.includes('/context?')) {
      requests.push(path)
      return search(new URL(path, 'http://localhost'), init)
    }
    if (path.includes('/messages?')) return response({ messages: [message(300)] })
    return response({ stickers: [], quick_replies: [] })
  })
  vi.stubGlobal('fetch', fetcher)
  render(<ChatPanel chatId={chat.id} initialChat={chat} deviceId={current.id} device={current} />)
  await screen.findByText('Texto 300')
  return requests
}

function openSearch() {
  fireEvent.click(button('Buscar en la conversación'))
  vi.useFakeTimers()
  const input = screen.getByRole('searchbox', { name: 'Texto a buscar' })
  return { input, type: (value: string) => fireEvent.change(input, { target: { value } }) }
}

beforeEach(() => {
  completeAuthIdentityChange()
  localStorage.setItem('token', 'test-token')
})
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

describe('conversation search', () => {
  it('leaves the draft, message list and search query intact when dismissing the status editor', async () => {
    await mount(() => response({}))
    const editor = screen.getByRole('textbox')
    editor.innerText = 'Borrador'
    fireEvent.input(editor)
    const { input, type } = openSearch()
    type('Texto')
    const onClose = vi.fn()
    const actor = { scope: getAuthScope(), sessionScope: 'session', accountId: 'account', userId: 'agent' }
    const view = render(<ShareStatusDialog draft={{ actor, message: message(300), revision: 0, phone: '' }}
      chat={chat} device={device} onClose={onClose} request={vi.fn()} />)
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledOnce()
    view.unmount()
    expect(input).toHaveValue('Texto')
    expect(input).toBeVisible()
    expect(editor).toHaveTextContent('Borrador')
    expect(screen.getByText('Texto 300')).toBeVisible()
  })

  it.each(['search', 'desktop emoji', 'mobile emoji'])('reserves Escape for reaction details above %s', async surface => {
    if (surface === 'mobile emoji') {
      vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 375, 600))
    }
    await mount(() => response({}))
    if (surface === 'search') fireEvent.click(button('Buscar en la conversación'))
    else fireEvent.click(await screen.findByRole('button', { name: surface === 'mobile emoji' ? 'Abrir selector de emojis' : 'Abrir selector de emojis y stickers' }))
    const underlying = surface === 'search' ? screen.getByRole('searchbox') : screen.getByRole('tab', { name: 'Emojis' })
    const dialog = document.createElement('dialog')
    dialog.dataset.chatOverlay = 'message-reactions'
    dialog.open = true
    document.body.append(dialog)
    try {
      // Do not cancel the native dialog's Escape handling in a capture listener.
      expect(fireEvent.keyDown(dialog, { key: 'Escape' })).toBe(true)
      expect(underlying).toBeVisible()
    } finally {
      dialog.remove()
    }
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(underlying).not.toBeInTheDocument()
  })

  it('opens the canonical search target without reading newer arrivals, even while fetching the context', async () => {
    let resolve!: (reply: Response) => void
    const reads: string[] = []
    const hit = { chat_id: chat.id, id: 'retired', query: 'Texto' }
    const fetcher = vi.fn(async (input: RequestInfo | URL) => {
      const path = String(input)
      if (path.endsWith('/read') || path.includes('mark-read')) reads.push(path)
      if (path === '/api/me') return response({ user: { id: 'agent', account_id: 'account' } })
      if (path === '/api/chats/' + chat.id) return response({ chat, device })
      if (path.includes('/retired/context?')) return new Promise<Response>(finish => { resolve = finish })
      if (path.includes('/messages?')) return response({ messages: [{ ...message(300), is_read: false }] })
      return response({ stickers: [], quick_replies: [] })
    })
    vi.stubGlobal('fetch', fetcher)
    render(<ChatPanel chatId={chat.id} initialChat={{ ...chat, unread_count: 1 }} messageTarget={hit} device={device} deviceId={device.id} />)
    await screen.findByText('Texto 300')
    expect(reads).toEqual([])
    await act(async () => resolve(response({ target: message(9), messages: rows(8, 3) })))
    expect(await screen.findByText('Texto 9')).toBeVisible()
    expect(screen.getByText('Mensaje encontrado')).toBeVisible()
    expect(reads).toEqual([])
  })

  it('waits 500 ms and reuses a page and overlapping windows without replacing recent history', async () => {
    const requests = await mount(url => {
      if (url.pathname.includes('/context')) return response({ messages: url.pathname.includes('/row-13/') ? rows(12, 3) : rows(10, 3) })
      return response({ messages: [message(13), message(12), message(11)], total: 3, history_offset: -1 })
    })
    const { type, input } = openSearch()
    type('Te')
    await advance(300)
    type('Texto')
    await advance(499)
    expect(requests).toEqual([])
    await advance(1)
    expect(requests).toHaveLength(2)
    expect(requests[0]).toContain('limit=20')
    expect(screen.getByText('1 de 3')).toBeVisible()
    fireEvent.click(button('Resultado anterior'))
    await advance(1)
    expect(screen.getByText('2 de 3')).toBeVisible()
    expect(requests).toHaveLength(2)
    fireEvent.keyDown(input, { key: 'Enter' })
    await advance(1)
    expect(requests).toHaveLength(3)
    expect(screen.getByText('3 de 3')).toBeVisible()
    expect(screen.getAllByText('Texto 12')).toHaveLength(1)
    fireEvent.keyDown(input, { key: 'ArrowUp' })
    await advance(1)
    expect(requests).toHaveLength(3)
    expect(screen.getByText('2 de 3')).toBeVisible()
    fireEvent.click(button('Salir e ir al final'))
    await advance(32)
    expect(screen.queryByRole('searchbox')).toBeNull()
    expect(screen.getByText('Texto 300')).toBeVisible()
    expect(screen.queryByText('Texto 12')).toBeNull()
  })

  it('restores the conversation for zero matches, errors and clear, and allows retry', async () => {
    let attempts = 0
    await mount(url => {
      if (url.pathname.includes('/context')) return response({ messages: [message(3)] })
      if (url.searchParams.get('q') === 'nada') return response({ messages: [], total: 0 })
      if (url.searchParams.get('q') === 'falla' && !attempts++) return Response.json({ success: false }, { status: 500 })
      return response({ messages: [message(3)], total: 1, history_offset: -1 })
    })
    const { type } = openSearch()
    type('Texto')
    await advance(500)
    expect(screen.getByText('Texto 3')).toBeVisible()
    type('nada')
    await advance(500)
    expect(screen.getByText('Sin resultados')).toBeVisible()
    expect(screen.getByText('Texto 300')).toBeVisible()
    type('Texto')
    await advance(500)
    type('falla')
    await advance(500)
    expect(screen.getByText('Texto 300')).toBeVisible()
    fireEvent.click(button('Reintentar'))
    await advance(1)
    expect(screen.getByText('Texto 3')).toBeVisible()
    type('')
    expect(screen.getByText('Texto 300')).toBeVisible()
  })

  it('restores the bottom against the committed transcript when the last query has no matches', async () => {
    await mount(url => {
      if (url.pathname.includes('/context')) return response({ messages: [message(3)] })
      if (url.searchParams.get('q') === 'nada') return response({ messages: [], total: 0 })
      return response({ messages: [message(3)], total: 1, history_offset: -1 })
    })
    const viewport = document.querySelector<HTMLElement>('[data-chat-messages-viewport]')!
    Object.defineProperties(viewport, {
      clientHeight: { get: () => document.querySelector('[role=search]') ? 547 : 600 },
      scrollHeight: { value: 1200 },
    })
    viewport.scrollTop = 600
    vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const y = this.hasAttribute('data-chat-message-id') ? 600 - viewport.scrollTop : 0
      return { top: y, bottom: y + 80 } as DOMRect
    })
    const { type } = openSearch()
    type('Texto')
    await advance(550)
    expect(screen.getByText('Texto 3')).toBeVisible()
    viewport.scrollTop = 0
    type('nada')
    await advance(500)
    expect(screen.getByText('Texto 300')).toBeVisible()
    expect(viewport.scrollTop).toBe(653)
  })

  it('requests the next batch only at the page boundary and keeps reverse navigation local', async () => {
    const requests = await mount(url => {
      if (url.pathname.includes('/context')) return response({ messages: rows(10, 21) })
      const offset = Number(url.searchParams.get('offset'))
      return response({ messages: rows(10, 21).reverse().slice(offset, offset + 20), total: 21 })
    })
    const { type, input } = openSearch()
    type('Texto')
    await advance(500)
    for (let i = 1; i < 20; i++) {
      fireEvent.keyDown(input, { key: 'ArrowDown' })
      await advance(1)
    }
    expect(screen.getByText('20 de 21')).toBeVisible()
    expect(requests).toHaveLength(2)
    fireEvent.keyDown(input, { key: 'Enter' })
    await advance(1)
    expect(requests[2]).toContain('offset=20')
    expect(screen.getByText('21 de 21')).toBeVisible()
    fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })
    await advance(1)
    expect(screen.getByText('20 de 21')).toBeVisible()
    expect(requests).toHaveLength(3)
  })

  it('discards late contexts even if transport ignores cancellation', async () => {
    let resolve!: (res: Response) => void
    let signal: AbortSignal | null | undefined
    await mount((url, init) => {
      if (url.pathname.includes('/context')) {
        signal = init?.signal
        return new Promise(done => { resolve = done })
      }
      return response({ messages: [message(1)], total: 1, history_offset: -1 })
    })
    const { type } = openSearch()
    type('Texto')
    await advance(500)
    type('')
    expect(signal?.aborted).toBe(true)
    await act(async () => { resolve(response({ messages: [message(1)] })) })
    expect(screen.queryByText('Texto 1')).toBeNull()
    expect(screen.getByText('Texto 300')).toBeVisible()
  })

  it('bounds page retention and never joins disconnected context windows', () => {
    let pages: ConversationSearchPage[] = []
    for (const offset of [0, 20, 40, 60]) pages = rememberSearchPage(pages, { offset, total: 70, messages: [message(offset)], historyOffset: -1 })
    expect(pages.map(p => p.offset)).toEqual([60, 40, 20])
    expect(mergeSearchWindow(rows(1, 40), rows(90, 60), message(94))).toEqual(rows(90, 60))
    const merged = mergeSearchWindow(rows(1, 110), rows(80, 60), message(125))
    expect(merged).toHaveLength(120)
    expect(merged.some(item => item.id === 'row-125')).toBe(true)
  })
})

describe('desktop composer accessory', () => {
  it.each([true, false])('shares one selector with device sticker capability %s', async allowed => {
    await mount(() => response({}), allowed)
    fireEvent.click(button('Buscar en la conversación'))
    fireEvent.click(button('Abrir selector de emojis y stickers'))
    expect(screen.getByRole('tab', { name: 'Emojis' })).toHaveFocus()
    expect(screen.getByRole('tab', { name: 'Emojis' })).toHaveAttribute('aria-selected', 'true')
    const stickers = screen.getByRole('tab', { name: 'Stickers' })
    if (allowed) {
      fireEvent.keyDown(screen.getByRole('tab', { name: 'Emojis' }), { key: 'ArrowRight' })
      expect(stickers).toHaveAttribute('aria-selected', 'true')
      expect(screen.getByRole('region', { name: 'Selector de stickers' })).toBeVisible()
    } else expect(stickers).toBeDisabled()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog', { name: 'Selector de emojis y stickers' })).toBeNull()
    expect(screen.getByRole('searchbox', { name: 'Texto a buscar' })).toBeVisible()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('searchbox')).toBeNull()
  })
})
