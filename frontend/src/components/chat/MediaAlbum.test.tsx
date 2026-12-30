import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { createRef } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Message } from '@/types/chat'
import { ConversationWindow } from './ConversationWindow'
import { representsMessage, restoreConversationAnchor } from './chatExperience'
import { albumMember, albumSwipe, conversationRows } from './mediaAlbums'
import MessageBubble from './MessageBubble'
import { useChatMedia } from './useChatMedia'

vi.mock('./useChatMedia', () => ({ useChatMedia: vi.fn((url: string, _variant: string, enabled = true) => ({ src: enabled ? url : undefined })) }))

const photo = (index: number, props: Partial<Message> = {}): Message => ({
  id: 'row-' + index, message_id: 'wa-' + index, from_jid: 'author', account_id: 'account',
  device_id: 'line', chat_id: 'chat', is_from_me: false, is_read: false, status: 'received',
  timestamp: new Date(Date.UTC(2026, 3, 2, 12, 0, index)).toISOString(),
  message_type: 'image', media_url: '/api/media/file/synthetic/' + index, ...props,
})
const photos = (size: number) => Array.from({length: size}, (_, i) => photo(i))
const reply = vi.fn()
const forward = vi.fn()
const viewport = createRef<HTMLDivElement>()
function history(rows: Message[], target?: string, loadEarlier?: () => void, active = true) {
  return <div ref={viewport}>
    <ConversationWindow rows={rows} ref={null} viewport={viewport} anchor={{ current: null }} target={target} loadEarlier={loadEarlier} active={active}>
      {(message, _index, album) => <div key={message.id} data-chat-message-id={message.id} data-chat-album-ids={album?.ids}>
        {album?.grid}
        {(!album || album.detail) && <MessageBubble message={message} onReply={reply} onForward={forward} />}
      </div>}
    </ConversationWindow>
  </div>
}

beforeEach(() => {
  vi.spyOn(window.history, 'back').mockImplementation(() => {})
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false })))
})
afterEach(() => { cleanup(); vi.restoreAllMocks(); vi.clearAllMocks(); vi.unstubAllGlobals() })

describe('media album boundaries', () => {
  it.each<Partial<Message>>([
    { account_id: 'foreign' }, { device_id: 'other' }, { chat_id: 'other' }, { from_jid: 'other' }, { from_jid: '' },
    { is_from_me: true }, { sender: { user_id: 'other', origin: 'manual' } }, { quoted_message_id: 'wa' },
    { album_id: 'wa:A' }, { media_url: '' }, { media_url: 'blob:private' }, { media_url: 'https://outside/file' },
    { message_type: 'text' }, { message_type: 'video' }, { is_revoked: true }, { is_view_once: true }, { media_deleted: true },
    { status: 'failed' }, { send_phase: 'uncertain' }, { timestamp: 'bad' }, { id: 'optimistic-local' },
  ])('keeps a conflicting or independent message separate %o', patch => {
    expect(conversationRows([photo(1), photo(2, patch), photo(3)])).toHaveLength(3)
  })

  it('preserves day, time and sender boundaries in historical photos', () => {
    expect(conversationRows([photo(0), photo(1, { body: 'New post' }), photo(2)]).map(row => row.index)).toEqual([0, 1])
    expect(conversationRows([photo(0), photo(15), photo(31)])).toHaveLength(2)
    expect(conversationRows([photo(1, { timestamp: '2026-11-01T23:59:58' }), photo(2, { timestamp: '2026-11-02T00:00:02' })])).toHaveLength(2)
    expect(conversationRows([photo(0), photo(2), photo(1)])).toHaveLength(2)
    expect(conversationRows(photos(122))).toHaveLength(2)
    expect(conversationRows([photo(1), photo(2, { message_type: 'text' }), photo(3)])).toHaveLength(3)
    const sent = (id: string) => photo(1, { is_from_me: true, sender: { user_id: id, origin: 'manual' } })
    expect(conversationRows([sent('a'), sent('b')])).toHaveLength(2)
  })

  it('retains provider positions, mixed galleries and captions without modifying chronology', () => {
    const first = photo(0, { album_id: 'wa:1', album_index: 1, body: 'caption A' })
    const second = photo(50, { album_id: 'wa:1', album_index: 0, message_type: 'video', body: 'caption B' })
    const rows = [first, second, photo(51, { album_id: 'wa:2' }), photo(52)]
    const result = conversationRows(rows)
    expect(result.map(row => row.index)).toEqual([0, 2, 3])
    expect(result[0].items).toEqual([second, first])
    expect(albumMember(result[0], second.message_id)).toBe(second)
    expect(rows[0]).toBe(first)
    expect(conversationRows([first, { ...second, album_index: 1 }])[0].items?.[0]).toBe(first)
    expect(conversationRows([first, { ...second, album_index: undefined }])[0].items?.[0]).toBe(first)
  })

  it('keeps vertical pans and slight gestures from switching items', () => {
    expect(albumSwipe(-80, 20)).toBe(1)
    expect(albumSwipe(70, -5)).toBe(-1)
    expect(albumSwipe(10, 5)).toBe(0)
    expect(albumSwipe(80, 100)).toBe(0)
  })
})

describe('album history and viewer', () => {
  it.each([false, true])('keeps a contiguous virtual window on the original message during prepend (merges into album: %s)', merge => {
    const rows = Array.from({ length: 200 }, (_, index) => photo(index,
      merge && (index === 49 || index === 50) ? {} : { message_type: 'text', media_url: undefined }))
    const anchor: { current: { id: string } | null } = { current: null }
    const commits: (string | undefined)[] = []
    const chatWindow = (start: number) => <div ref={viewport}>
      <ConversationWindow rows={rows.slice(start)} ref={null} viewport={viewport} anchor={anchor}
        onVirtualLayout={() => {
          const row = viewport.current?.querySelector<HTMLElement>('[data-chat-message-id="row-50"],[data-chat-album-ids~="row-50"]')
          commits.push(row?.dataset.chatMessageId)
          // ChatPanel consumes this ref during the first layout of the new page.
          anchor.current = null
        }}>
        {(message, _index, album) => <div key={message.id} data-chat-message-id={message.id} data-chat-album-ids={album?.ids} />}
      </ConversationWindow>
    </div>
    vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockImplementation(function (this: HTMLElement) {
      return this === viewport.current ? 540 : 46
    })
    const view = render(chatWindow(100))
    view.rerender(chatWindow(50))
    expect(viewport.current!.querySelector('[data-chat-message-id="row-50"]')).not.toBeNull()
    viewport.current!.scrollTop = 24
    fireEvent.scroll(viewport.current!)
    commits.length = 0
    anchor.current = { id: 'row-50' }
    view.rerender(chatWindow(0))
    expect(commits.length).toBeGreaterThan(0)
    expect(new Set(commits)).toEqual(new Set([merge ? 'row-49' : 'row-50']))
    const indexes = Array.from(viewport.current!.querySelectorAll<HTMLElement>('[data-index]'), node => Number(node.dataset.index))
    expect(indexes.length).toBeLessThan(60)
    expect(indexes).toEqual(indexes.map((_, i) => indexes[0] + i))
    // After restoration a real scroll must take ownership of the window.
    const before = commits.length
    viewport.current!.scrollTop = 6500
    fireEvent.scroll(viewport.current!)
    expect(commits.length).toBeGreaterThan(before)
    expect(commits.at(-1)).toBeUndefined()
  })

  it('renders four tiles for 58 photos, preloads only two neighbors and downloads the selected message', () => {
    const rows = photos(58)
    const { container } = render(history(rows))
    expect(container.querySelectorAll('img')).toHaveLength(4)
    expect(screen.getByText('+55')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /Ver 55 archivos/ }))
    const viewer = within(screen.getByRole('dialog'))
    expect(viewer.getByText('4 de 58')).toBeVisible()
    const previous = viewer.getByRole('button', { name: 'Anterior' })
    const next = viewer.getByRole('button', { name: 'Siguiente' })
    expect(previous).toHaveAttribute('aria-keyshortcuts', 'ArrowLeft')
    expect(next).toHaveAttribute('aria-keyshortcuts', 'ArrowRight')
    expect(previous).toHaveTextContent('Anterior (←)')
    expect(next).toHaveTextContent('Siguiente (→)')
    for (const control of [previous, next, viewer.getByRole('button', { name: 'Ver mensaje' })]) {
      const wheel = new WheelEvent('wheel', { bubbles: true, cancelable: true, ctrlKey: true, deltaY: -100 })
      fireEvent(control, wheel)
      expect(wheel.defaultPrevented).toBe(true)
    }
    expect(Number(viewer.getByTestId('image-viewer-surface').dataset.imageScale)).toBeCloseTo(Math.exp(.6))
    const full = vi.mocked(useChatMedia).mock.calls.filter(call => call[1] === 'full' && call[2]).map(call => call[3])
    expect(new Set(full)).toEqual(new Set(['row-2', 'row-3', 'row-4']))
    fireEvent.keyDown(window, { key: 'ArrowRight' })
    expect(viewer.getByRole('img')).toHaveAttribute('src', rows[4].media_url)
    expect(viewer.getByTestId('image-viewer-scale')).toHaveTextContent('100%')
    fireEvent.keyDown(window, { key: 'ArrowLeft' })
    expect(viewer.getByRole('img')).toHaveAttribute('src', rows[3].media_url)
    fireEvent.keyDown(window, { key: 'End' })
    expect(viewer.getByRole('button', { name: 'Siguiente' })).toBeDisabled()
    fireEvent.load(viewer.getByRole('img'))
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    fireEvent.click(viewer.getByRole('button', { name: 'Descargar imagen' }))
    expect(click.mock.instances[0]).toHaveAttribute('href', rows[57].media_url)
    fireEvent.keyDown(window, { key: 'Home' })
    expect(viewer.getByRole('button', { name: 'Anterior' })).toBeDisabled()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('preserves a selected message through pagination, read markers and anchor restoration', () => {
    const rows = photos(58)
    const load = vi.fn()
    const view = render(history(rows.slice(8), '', load))
    expect(load).toHaveBeenCalledOnce()
    fireEvent.click(screen.getByRole('button', { name: 'Abrir foto 2 de 50' }))
    view.rerender(history(rows, '', load))
    expect(screen.getByText('10 de 58')).toBeVisible()
    expect(load).toHaveBeenCalledOnce()
    const card = view.container.querySelector<HTMLElement>('[data-chat-message-id]')!
    expect(representsMessage(card, 'row-57')).toBe(true)
    expect(representsMessage(card, 'row-58')).toBe(false)
    vi.spyOn(card, 'getBoundingClientRect').mockReturnValue({ top: 64 } as DOMRect)
    restoreConversationAnchor(viewport.current, { chatId: 'chat', id: 'row-8', offset: 8, scrollTop: 0 }, 'chat')
    expect(viewport.current!.scrollTop).toBe(56)
    view.rerender(history(rows.map(item => item.id === 'row-9' ? { ...item, is_revoked: true } : item)))
    expect(screen.queryByRole('dialog')).toBeNull()
    view.rerender(history(rows))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('reveals the exact hidden message for search, quotes, replies and forwarding', () => {
    const rows = photos(7)
    const view = render(history(rows, 'wa-6'))
    expect(view.container.querySelector('[data-chat-media] img')).toHaveAttribute('src', rows[6].media_url)
    view.rerender(history(rows))
    expect(view.container.querySelector('[data-chat-media]')).toBeNull()
    fireEvent.click(screen.getByText('+4'))
    fireEvent.click(screen.getByRole('button', { name: 'Siguiente' }))
    fireEvent.click(screen.getByRole('button', { name: 'Ver mensaje' }))
    fireEvent.click(screen.getByRole('button', { name: 'Más acciones del mensaje' }))
    fireEvent.click(screen.getByText('Responder'))
    expect(reply).toHaveBeenCalledWith(rows[4])
    fireEvent.click(screen.getByRole('button', { name: 'Más acciones del mensaje' }))
    fireEvent.click(screen.getByText('Reenviar'))
    expect(forward).toHaveBeenCalledWith(rows[4])
    fireEvent.click(screen.getByText('Ocultar mensaje'))
    expect(view.container.querySelector('[data-chat-media]')).toBeNull()
  })

  it('opens the selected file even if a different search hit is in the same album', () => {
    const rows = photos(7)
    const view = render(history(rows, 'wa-6'))
    fireEvent.click(screen.getByText('+4'))
    fireEvent.click(screen.getByRole('button', { name: 'Ver mensaje' }))
    expect(view.container.querySelector('[data-chat-media] img')).toHaveAttribute('src', rows[3].media_url)
    view.rerender(history(rows, 'wa-1'))
    expect(view.container.querySelector('[data-chat-media] img')).toHaveAttribute('src', rows[1].media_url)
  })

  it('never treats an optimistic photo awaiting compression as a missing group attachment', () => {
    const preparing = photo(1, { album_id: 'local:a', album_index: 1, is_from_me: true, id: 'optimistic-2', status: 'sending', media_url: undefined })
    const view = render(<MessageBubble message={preparing} isGroup />)
    expect(screen.getByText('Preparando foto 2…')).toBeVisible()
    expect(view.container.querySelector('img')).toBeNull()
    expect(useChatMedia).not.toHaveBeenCalled()
    view.rerender(<MessageBubble message={{ ...preparing, status: 'failed' }} isGroup onRetry={vi.fn()} />)
    expect(screen.queryByText(/Preparando/)).toBeNull()
    expect(screen.getByRole('button', { name: /Reintentar/ })).toBeEnabled()
  })

  it('plays videos only in the opened gallery and clears the session when inactive', () => {
    const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
    const release = vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
    const rows = [photo(0, { album_id: 'wa:g' }), photo(1, { message_type: 'video', album_id: 'wa:g', body: 'Capítulo dos' })]
    const view = render(history(rows))
    expect(view.container.querySelector('video[controls]')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Abrir video 2 de 2' }))
    const video = screen.getByLabelText('Video del álbum')
    expect(video).toHaveAttribute('controls')
    fireEvent.loadedMetadata(video)
    expect(screen.getByRole('button', { name: 'Descargar video' })).toBeEnabled()
    fireEvent.keyDown(video, { key: 'ArrowLeft' })
    expect(screen.getByLabelText('Video del álbum')).toBeVisible()
    view.rerender(history(rows, '', undefined, false))
    expect(pause).toHaveBeenCalledOnce()
    expect(release).toHaveBeenCalledOnce()
    expect(video).not.toHaveAttribute('src')
    expect(screen.queryByRole('dialog')).toBeNull()
    view.rerender(history(rows))
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
