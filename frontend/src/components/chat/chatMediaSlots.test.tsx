import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { Message } from '@/types/chat'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import MessageBubble from './MessageBubble'
import { clearChatMedia } from './useChatMedia'
import { ChatInboxSession, ChatMediaActive } from './chatInboxSession'

const api = vi.hoisted(() => ({ tryRefreshTokenOutcome: vi.fn(), getTrustedSessionScope: vi.fn() }))
vi.mock('@/lib/api', () => api)
const previews = vi.hoisted(() => ({
  imageHash: vi.fn(), lookupPreview: vi.fn(), openPreview: vi.fn(), savePreview: vi.fn(),
}))
vi.mock('./privateChatThumbnails', () => previews)
const account = '10000000-0000-4000-8000-000000000001'
const id = '10000000-0000-4000-8000-000000000002'
const path = '/api/chats/media/' + id + '?slot='
const media = '/api/media/file/' + account + '/'
const message: Message = {
  id, account_id: account, message_id: 'fixture', is_from_me: false, is_read: true, status: 'delivered',
  timestamp: '2026-08-13T10:00:00Z', message_type: 'sticker', media_url: media + 'fixture.webp',
}
const link: Message = {
  ...message, message_type: 'text', media_url: undefined, body: 'Ver https://example.org',
  link_preview: { url: 'https://example.org', title: 'Ejemplo', description: 'Vista previa', thumbnail_url: media + 'link-previews/' + 'a'.repeat(64) + '.jpg' },
  link_preview_version: 1,
}
const get = vi.fn()
const makeURL = vi.fn()
const revoke = vi.fn()
const response = (status = 200, type = 'image/webp') => ({
  status, ok: status === 200, headers: new Headers({ 'X-Chat-Cache': 'session' }),
  blob: async () => new Blob(['qa'], { type }),
})
beforeEach(() => {
  vi.stubGlobal('fetch', get.mockReset())
  vi.spyOn(URL, 'createObjectURL').mockImplementation(makeURL.mockReset().mockReturnValue('blob:qa'))
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(revoke.mockReset())
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
  api.tryRefreshTokenOutcome.mockReset().mockResolvedValue('expired')
  api.getTrustedSessionScope.mockReset().mockReturnValue(null)
})
afterEach(() => {
  cleanup()
  clearChatMedia()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  completeAuthIdentityChange()
})

it('streams audio and downloads documents only on demand, including PDF preview', () => {
  const open = vi.fn()
  const { container, rerender } = render(<MessageBubble message={{ ...message, message_type: 'audio', audio_ptt: true }} />)
  expect(container.querySelector('audio')).toHaveAttribute('src', path + 'audio')
  expect(container.querySelector('audio')).toHaveAttribute('preload', 'none')
  rerender(<MessageBubble message={{ ...message, message_type: 'document', media_filename: 'informe.txt' }} />)
  expect(screen.getByRole('link')).toHaveAttribute('href', path + 'document')
  rerender(<MessageBubble message={{ ...message, message_type: 'document', media_filename: 'informe.pdf' }} onDocumentClick={open} />)
  fireEvent.click(screen.getByRole('button', { name: /Abrir vista previa/ }))
  expect(open).toHaveBeenCalledWith(expect.objectContaining({ src: path + 'document', messageId: id }))
  expect(get).not.toHaveBeenCalled()
})

it('shares sticker bytes and keeps favorites on their original backend identity', async () => {
  get.mockResolvedValue(response())
  const star = vi.fn()
  const a = render(<MessageBubble message={message} onToggleStickerFavorite={star} />)
  render(<MessageBubble message={message} />)
  await waitFor(() => expect(screen.getAllByAltText('Sticker')).toHaveLength(2))
  expect(get).toHaveBeenCalledOnce()
  expect(get.mock.calls[0][0]).toBe(path + 'sticker')
  fireEvent.click(screen.getByRole('button', { name: /Guardar sticker/ }))
  expect(star).toHaveBeenCalledWith(message.media_url)
  a.unmount()
  expect(revoke).not.toHaveBeenCalled()
  act(() => clearChatMedia('fixture'))
  expect(revoke).toHaveBeenCalledWith('blob:qa')
  expect(screen.queryByAltText('Sticker')).not.toBeInTheDocument()
  expect(get).toHaveBeenCalledOnce()
})

it('keys previews by the effective edit, preserving the safe link and never painting the previous bytes', async () => {
  makeURL.mockReturnValueOnce('blob:old').mockReturnValueOnce('blob:new')
  get.mockResolvedValue(response(200, 'image/jpeg'))
  const view = render(<MessageBubble message={link} />)
  const thumb = () => view.container.querySelector('[data-link-preview] img')
  await waitFor(() => expect(thumb()).toHaveAttribute('src', 'blob:old'))
  view.rerender(<MessageBubble message={{ ...link, is_edited: true, link_preview_version: 2 }} />)
  expect(thumb()).toBeNull()
  await waitFor(() => expect(thumb()).toHaveAttribute('src', 'blob:new'))
  expect(get.mock.calls.map(([url]) => url)).toEqual([path + 'link_preview', path + 'link_preview'])
  view.rerender(<MessageBubble message={{ ...link, link_preview: null, link_preview_version: 3 }} />)
  expect(thumb()).toBeNull()
  expect(screen.getByText('https://example.org')).toBeInTheDocument()
})

it.each([403,404,410])('does not retry HTTP %d or load the raw URL, and keeps the text and link usable', async status => {
  get.mockResolvedValue(response(status))
  const view = render(<MessageBubble message={link} />)
  expect(await screen.findByText('Miniatura no disponible')).toBeInTheDocument()
  expect(view.container.querySelector('img')).toBeNull()
  expect(screen.getByText('Ejemplo')).toBeInTheDocument()
  expect(screen.getByText('https://example.org')).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /Reintentar/ })).not.toBeInTheDocument()
  expect(get.mock.calls.map(([url]) => url)).toEqual([path + 'link_preview'])
})

it('uses the central refresh only after 401 and resends the same authorized GET only', async () => {
  api.tryRefreshTokenOutcome.mockResolvedValue('refreshed')
  get.mockResolvedValueOnce(response(401)).mockResolvedValueOnce(response())
  render(<MessageBubble message={message} />)
  await screen.findByAltText('Sticker')
  expect(api.tryRefreshTokenOutcome).toHaveBeenCalledOnce()
  expect(get.mock.calls.map(([url]) => url)).toEqual([path + 'sticker', path + 'sticker'])
})

it('offers one manual action after two failed transient retries without repeating a send or refresh', async () => {
  vi.useFakeTimers()
  get.mockResolvedValue(response(503))
  render(<MessageBubble message={message} />)
  await act(() => vi.advanceTimersByTimeAsync(5100))
  expect(get).toHaveBeenCalledTimes(3)
  expect(api.tryRefreshTokenOutcome).not.toHaveBeenCalled()
  get.mockResolvedValue(response())
  await act(async () => fireEvent.click(screen.getByRole('button', { name: 'Reintentar cargar sticker' })))
  expect(screen.getByAltText('Sticker')).toHaveAttribute('src', 'blob:qa')
  expect(get).toHaveBeenCalledTimes(4)
  expect(get.mock.calls.every(([url, opts]) => url === path + 'sticker' && !opts.method)).toBe(true)
})

it('cancels the final subscriber on suspension and rejects a late response after account change', async () => {
  const requests: ((value: unknown) => void)[] = []
  get.mockImplementation(() => new Promise(resolve => requests.push(resolve)))
  const renderChat = (active: boolean) => <ChatMediaActive.Provider value={active}><MessageBubble message={message} /></ChatMediaActive.Provider>
  const view = render(renderChat(true))
  const other = render(renderChat(true))
  expect(get).toHaveBeenCalledOnce()
  view.unmount()
  await Promise.resolve()
  expect(get.mock.calls[0][1].signal.aborted).toBe(false)
  other.rerender(renderChat(false))
  await Promise.resolve()
  expect(get.mock.calls[0][1].signal.aborted).toBe(true)
  other.rerender(renderChat(true))
  expect(get).toHaveBeenCalledTimes(2)
  act(() => { beginAuthIdentityChange() })
  expect(get.mock.calls[1][1].signal.aborted).toBe(true)
  await act(async () => requests.forEach(resolve => resolve(response())))
  expect(makeURL).not.toHaveBeenCalled()
  expect(screen.queryByAltText('Sticker')).not.toBeInTheDocument()
})

it('never shares a cached resource between operators or a different account', async () => {
  get.mockResolvedValue(response())
  const bubble = (actor: string, tenant: string) => <ChatInboxSession.Provider value={{ id: actor, account_id: tenant }}><MessageBubble message={message} /></ChatInboxSession.Provider>
  const view = render(bubble('operator-a', account))
  await screen.findByAltText('Sticker')
  view.rerender(bubble('operator-b', account))
  expect(screen.queryByAltText('Sticker')).not.toBeInTheDocument()
  await screen.findByAltText('Sticker')
  view.rerender(bubble('operator-b', 'foreign'))
  expect(screen.queryByAltText('Sticker')).not.toBeInTheDocument()
  expect(get).toHaveBeenCalledTimes(2)
})

it('does not turn an invalid image response into a direct browser load of the protected path', async () => {
  get.mockResolvedValue(response(200, 'text/html'))
  const { container } = render(<MessageBubble message={{ ...message, message_type: 'image' }} />)
  expect(await screen.findByText('Archivo no disponible.')).toBeInTheDocument()
  expect(container.querySelector('img')).toBeNull()
  expect(get.mock.calls.map(([url]) => url)).toEqual(['/api/chats/media/' + id + '?view=thumb'])
})

it('does not replay a corrupted object URL after a decoder failure and explicit retry', async () => {
  makeURL.mockReturnValueOnce('blob:bad').mockReturnValueOnce('blob:ok')
  get.mockResolvedValue(response())
  render(<MessageBubble message={message} />)
  fireEvent.error(await screen.findByAltText('Sticker'))
  fireEvent.click(screen.getByRole('button', { name: 'Reintentar cargar sticker' }))
  expect(await screen.findByAltText('Sticker')).toHaveAttribute('src', 'blob:ok')
  expect(revoke).toHaveBeenCalledWith('blob:bad')
  expect(get.mock.calls.map(([url]) => url)).toEqual([path + 'sticker', path + 'sticker'])
})

it('revalidates private thumbnails and recovers a damaged encrypted copy only through the authorized thumbnail route', async () => {
  vi.stubGlobal('indexedDB', {})
  vi.stubGlobal('crypto', { subtle: {} })
  api.getTrustedSessionScope.mockReturnValue('verified')
  previews.imageHash.mockResolvedValue('test')
  previews.lookupPreview.mockResolvedValue({ revision: 'etag' })
  previews.openPreview.mockRejectedValue(new Error('Damaged'))
  get.mockResolvedValueOnce(response(204)).mockResolvedValueOnce(response(200, 'image/jpeg'))
  render(<ChatInboxSession.Provider value={{ id: 'owner', account_id: account }}>
    <MessageBubble message={{ ...message, message_type: 'image' }} />
  </ChatInboxSession.Provider>)
  expect(await screen.findByAltText('Imagen')).toHaveAttribute('src', 'blob:qa')
  expect(previews.openPreview).toHaveBeenCalledOnce()
  expect(get.mock.calls[0][1].headers).toEqual({ 'X-Chat-Revision': 'etag' })
  expect(get.mock.calls[1][1].headers).toEqual({})
  expect(get.mock.calls.every(([url]) => url === '/api/chats/media/' + id + '?view=thumb')).toBe(true)
})

it('leaves optimistic blobs local without a protected fetch or a generic request', () => {
  render(<MessageBubble message={{ ...message, id: 'optimistic-1', media_url: 'blob:draft' }} />)
  expect(screen.getByAltText('Sticker')).toHaveAttribute('src', 'blob:draft')
  expect(get).not.toHaveBeenCalled()
})
