import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chat, Device } from '@/types/chat'
import { getAuthScope } from '@/lib/authScope'
import { ChatInboxSession } from './chatInboxSession'
import { contactStatusTargets, groupStatuses, liveStatus, statusColors, statusRing, type ContactStatus } from './contactStatuses'
import { useContactStatuses } from './useContactStatuses'
import ChatListRowContent from './ChatListRowContent'
import ContactStatusViewer from './ContactStatusViewer'

const socket = vi.hoisted(() => ({ emit: (_: unknown) => {}, reconnect: () => {}, disconnect: () => {} }))
vi.mock('@/lib/api', () => ({
  getOnlineSessionTiming: () => null,
  subscribeWebSocket: (emit: typeof socket.emit, reconnect: () => void, disconnect: () => void) => {
    Object.assign(socket, { emit, reconnect, disconnect })
    return () => {}
  },
}))

const owner = { id: 'me', account_id: 'tenant', sessionScope: 'session', scope: getAuthScope() }
const contact: Chat = {
  id: 'chat', name: 'Iris', jid: '110@s.whatsapp.net', device_id: 'line', account_id: owner.account_id,
  unread_count: 0, last_message: 'Prueba', last_message_at: new Date().toISOString(),
}
const device = {
  id: 'line', provider: 'whatsapp_web', status: 'connected', receive_messages: true,
  runtime_capabilities: { can_view_contact_statuses: true },
} as Device
const now = Date.now()
const base: ContactStatus = {
  id: 'first', chat_id: 'chat', device_id: 'line', kind: 'text', viewed: false,
  posted_at: new Date(now - 5000).toISOString(), expires_at: new Date(now + 80000).toISOString(),
}
const second = { ...base, id: 'second', posted_at: new Date(now - 2000).toISOString() }
const response = (props: object) => Response.json({ success: true, ...props })
const onChat = vi.fn()
const getStatusButton = () => screen.findByRole('button', { name: /Ver estados de/ })

function List({ chat = contact, lines = [device], rows = [chat], last = 5 }: { chat?: Chat; lines?: Device[]; rows?: Chat[]; last?: number }) {
  const statuses = useContactStatuses(rows, lines, 0, last)
  return <>
    <div onClick={onChat}>
      <ChatListRowContent chat={chat} statuses={statuses.get(chat.id)} onOpenStatuses={statuses.open} />
    </div>
    {statuses.failed && <button onClick={statuses.retry}>Actualizar</button>}
    {statuses.viewer && <ContactStatusViewer {...statuses.viewer} />}
  </>
}
const view = (props = {}) => <ChatInboxSession.Provider value={owner}><List {...props} /></ChatInboxSession.Provider>
const viewed = () => response({ viewed: true })

beforeEach(() => {
  onChat.mockClear()
  vi.spyOn(window.history, 'back').mockImplementation(() => {})
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('Contact status projection', () => {
  it('sends an explicit private reply to the pinned author and never includes status contents', async () => {
    const item = { ...base, viewed: true }
    const line = { ...device, runtime_capabilities: { ...device.runtime_capabilities!, can_reply_contact_status: true } }
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (url.includes('/reply?')) {
        const request = JSON.parse(String(init.body))
        return response({ operation_id: request.client_operation_id, message: {
          id: 'row', message_id: 'provider', chat_id: 'chat', device_id: 'line', account_id: 'tenant',
          is_from_me: true, status: 'sent', body: request.body,
        } })
      }
      return url.includes('/first?') ? response({ status: { ...item, text: 'Privado' } }) : response({ statuses: [item, second] })
    })
    vi.stubGlobal('fetch', fetch)
    render(view({ chat: { ...contact, binding_revision: 8 }, lines: [line] }))
    fireEvent.click(await getStatusButton())
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'ArrowLeft' })
    const input = await screen.findByRole('textbox', { name: 'Responder en privado' })
    fireEvent.focus(input)
    expect(screen.getByRole('button', { name: 'Reanudar estado' })).toBeVisible()
    fireEvent.change(input, { target: { value: 'Hola' } })
    fireEvent.keyDown(input, { key: 'ArrowRight' })
    expect(input).toHaveValue('Hola')
    fireEvent.click(screen.getByRole('button', { name: 'Emojis de respuesta' }))
    fireEvent.click(screen.getByRole('button', { name: 'Insertar 👏' }))
    expect(input).toHaveValue('Hola👏')
    const replies = () => fetch.mock.calls.filter(([url]) => url.includes('/reply?'))
    expect(replies()).toHaveLength(0)
    const button = screen.getByRole('button', { name: 'Enviar respuesta privada' })
    fireEvent.click(button)
    fireEvent.click(button)
    expect(await screen.findByText('Respuesta privada enviada')).toBeVisible()
    expect(input).toHaveValue('')
    expect(replies()).toHaveLength(1)
    const [url, init] = replies()[0]
    expect(url).toBe('/api/whatsapp/contact-statuses/first/reply?device_id=line&chat_id=chat')
    expect(new Headers(init.headers).get('X-Chat-Binding-Revision')).toBe('8')
    expect(new Headers(init.headers).get('X-Chat-Session-Scope')).toBe('session')
    expect(JSON.parse(String(init.body))).toEqual({
      chat_id: 'chat', device_id: 'line', to: contact.jid, body: 'Hola👏', client_operation_id: expect.any(String),
    })
  })

  it('checks an uncertain reply without resending and clears it on a line change', async () => {
    const item = { ...base, viewed: true }
    const line = { ...device, runtime_capabilities: { ...device.runtime_capabilities!, can_reply_contact_status: true } }
    const fetch = vi.fn(async (url: string) => {
      if (url.includes('/reply?')) return Response.json({ code: 'send_outcome_pending' }, { status: 409 })
      if (url.includes('/operations/')) return response({ operation_id: url.split('/').pop(), state: 'uncertain' })
      return url.includes('/first?') ? response({ status: { ...item, text: 'Historia' } }) : response({ statuses: [item] })
    })
    vi.stubGlobal('fetch', fetch)
    const page = render(view({ lines: [line] }))
    fireEvent.click(await getStatusButton())
    const input = await screen.findByRole('textbox')
    fireEvent.change(input, { target: { value: 'Hola' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar respuesta privada' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Comprobar envío' }))
    await waitFor(() => expect(fetch.mock.calls.filter(([url]) => url.includes('/operations/'))).toHaveLength(2))
    expect(fetch.mock.calls.filter(([url]) => url.includes('/reply?'))).toHaveLength(1)
    expect(input).toHaveAttribute('readonly')
    page.rerender(view({ lines: [line], chat: { ...contact, binding_revision: 2 } }))
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('requires an active, receiving WhatsApp Web line and an unambiguous private chat', () => {
    expect(contactStatusTargets(owner, [device], [contact]).size).toBe(1)
    expect(contactStatusTargets(null, [device], [contact]).size).toBe(0)
    expect(contactStatusTargets({ ...owner, sessionScope: '' }, [device], [contact]).size).toBe(0)
    for (const invalid of [{ provider: 'whatsapp_cloud_api' as const }, { receive_messages: false }, { status: 'disconnected' }, { runtime_capabilities: undefined }, { account_id: 'foreign' }]) {
      expect(contactStatusTargets(owner, [{ ...device, ...invalid }], [contact]).size).toBe(0)
    }
    for (const invalid of [{ kind: 'group' as const }, { jid: '333@g.us' }, { binding_state: 'pending' as const }, { binding_state: 'conflict' as const }, { device_id: 'other' }, { account_id: 'foreign' }]) {
      expect(contactStatusTargets(owner, [device], [{ ...contact, ...invalid }]).size).toBe(0)
    }
  })

  it('only accepts matching, unique, unexpired entries in posting order and paints one segment per entry', () => {
    const feed = groupStatuses([second, base, base, { ...base, id: '3', chat_id: 'chat2' }, { ...base, id: '4', device_id: 'line2' },
      { ...base, id: '5', expires_at: new Date(now).toISOString() }, Object.assign({ ...base, id: '6' }, { account_id: 'other' })], owner, 'line', ['chat'], now)
    expect(feed.get('chat')).toEqual([base, second])
    expect(feed.size).toEqual(1)
    expect(liveStatus({ ...base, posted_at: new Date(now - 86_400_001).toISOString() }, now)).toBe(false)
    const gradient = String(statusRing([{ ...base, viewed: true }, second]).background)
    expect(gradient).toContain('#94a3b8 0deg')
    expect(gradient).toContain('#059669 180deg')
    expect(String(statusRing([base]).background)).toContain('360deg')
  })

  it('requests only projected summaries, batches by window and ignores unrelated socket events and row changes', async () => {
    const rows = Array.from({ length: 150 }, (_, i) => ({ ...contact, id: 'c' + i }))
    const fetch = vi.fn(async (_url: string) => response({ statuses: [] }))
    vi.stubGlobal('fetch', fetch)
    const page = render(view({ rows }))
    await waitFor(() => expect(fetch).toHaveBeenCalledOnce())
    expect(new URL(fetch.mock.calls[0][0], 'http://test').searchParams.get('chat_ids')?.split(',')).toHaveLength(32)
    page.rerender(view({ rows: rows.map(row => ({ ...row, last_message: 'Nuevo mensaje' })) }))
    await act(async () => {
      socket.emit({ event: 'contact_status_changed', data: { device_id: 'other' } })
      socket.emit({ event: 'contact_status_changed', account_id: 'other', data: { device_id: 'line' } })
      socket.emit({ event: 'new_message', data: { device_id: 'line' } })
      socket.emit({ event: 'contact_status_changed', data: { device_id: 'line' } })
      socket.emit({ event: 'contact_status_changed', data: { device_id: 'line' } })
    })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
    act(() => { socket.disconnect(); socket.reconnect() })
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3))
  })

  it('lets normal row clicks open chat, starts on the first unread status and only confirms a visible slide', async () => {
    const fetch = vi.fn(async (url: string, options: RequestInit) => {
      if (options.method === 'POST') return viewed()
      if (url.includes('/second?')) return response({ status: { ...second, text: 'Dos' } })
      if (url.includes('/first?')) return response({ status: { ...base, viewed: true, text: 'Uno' } })
      return response({ statuses: [{ ...base, viewed: true }, second] })
    })
    vi.stubGlobal('fetch', fetch)
    render(view({ chat: { ...contact, unread_count: 7 } }))
    const avatar = await getStatusButton()
    expect(avatar).toHaveAccessibleName(/1 sin ver de 2/)
    expect(avatar.parentElement).not.toContainElement(screen.getByText('7'))
    fireEvent.click(screen.getByRole('heading'))
    expect(onChat).toHaveBeenCalledOnce()
    expect(fetch).toHaveBeenCalledOnce()
    avatar.focus()
    fireEvent.click(avatar)
    expect(await screen.findByText('Dos')).toBeVisible()
    expect(onChat).toHaveBeenCalledOnce()
    await waitFor(() => expect(avatar).toHaveAccessibleName(/0 sin ver de 2/))
    const [url, options] = fetch.mock.calls.find(([, init]) => init.method === 'POST')!
    expect(url).toBe('/api/whatsapp/contact-statuses/second/view?device_id=line&chat_id=chat')
    for (const [key, value] of [['Account-ID', owner.account_id], ['User-ID', owner.id], ['Session-Scope', owner.sessionScope]]) {
      expect(new Headers(options.headers).get('X-Chat-' + key)).toEqual(value)
    }
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'ArrowLeft' })
    expect(await screen.findByText('Uno')).toBeVisible()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(avatar).toHaveFocus()
    expect(fetch.mock.calls.filter(([, init]) => init.method === 'POST')).toHaveLength(1)
  })

  it('cancels a late detail and removes the viewer immediately after device reassignment', async () => {
    let finish!: (response: Response) => void
    const fetch = vi.fn((url: string, _init: RequestInit) => url.includes('/first?') ? new Promise<Response>(resolve => { finish = resolve }) : Promise.resolve(response({ statuses: [base] })))
    vi.stubGlobal('fetch', fetch)
    const page = render(view())
    fireEvent.click(await getStatusButton())
    expect(screen.getByRole('dialog')).toBeVisible()
    page.rerender(view({ chat: { ...contact, device_id: 'another-line' } }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(fetch.mock.calls[1][1].signal?.aborted).toBe(true)
    await act(async () => finish(response({ status: { ...base, text: 'Fuera de ámbito' } })))
    expect(screen.queryByText('Fuera de ámbito')).toBeNull()
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('does not confirm an image until decoded, releases its URL and allows retry after a receipt failure', async () => {
    const picture = { ...base, kind: 'image' }
    let receipts = 0
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (init.method === 'POST') return ++receipts === 1 ? new Response(null, { status: 503 }) : viewed()
      if (url.includes('/media?')) return new Response('bytes', { headers: { 'Content-Type': 'image/png' } })
      return url.includes('/first?') ? response({ status: picture }) : response({ statuses: [picture] })
    })
    const revoke = vi.fn()
    vi.stubGlobal('fetch', fetch)
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:one', revokeObjectURL: revoke }))
    render(view())
    const avatar = await getStatusButton()
    fireEvent.click(avatar)
    const image = await screen.findByRole('img')
    expect(receipts).toEqual(0)
    fireEvent.load(image)
    fireEvent.click(await screen.findByText('Reintentar'))
    await waitFor(() => expect(avatar).toHaveAccessibleName(/0 sin ver de 1/))
    expect(receipts).toBe(2)
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar estados' }))
    expect(revoke).toHaveBeenCalledWith('blob:one')
  })

  it('rejects foreign content even if its status id matches and permits retrying the index', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(new Response(null, { status: 500 }))
      .mockResolvedValueOnce(response({ statuses: [base] }))
      .mockResolvedValueOnce(response({ status: { ...base, chat_id: 'other', text: 'No mostrar' } }))
    vi.stubGlobal('fetch', fetch)
    render(view())
    fireEvent.click(await screen.findByText('Actualizar'))
    fireEvent.click(await getStatusButton())
    expect(await screen.findByRole('alert')).toHaveTextContent('no está disponible')
    expect(screen.queryByText('No mostrar')).toBeNull()
    expect(fetch).toHaveBeenCalledTimes(3)
  })
  it('keeps a legible foreground even on bright status colors', () => {
    expect(statusColors('#ffeedd').color).toBe('#000000')
    expect(statusColors('#112233').color).toBe('#ffffff')
    expect(statusColors('url(other)')).toEqual(statusColors())
  })

  it('reconciles revocation on the affected line without reloading a second line or the chats', async () => {
    const fetch = vi.fn(async (url: string): Promise<Response> => {
      if (url.includes('/first?')) return response({ status: { ...base, viewed: true, text: 'Actual' } })
      return response({ statuses: fetch.mock.calls.length <= 2 && url.includes('device_id=line&') ? [base] : [] })
    })
    vi.stubGlobal('fetch', fetch)
    render(view({ rows: [contact, { ...contact, id: 'other', device_id: 'line2' }], lines: [device, { ...device, id: 'line2' }] }))
    fireEvent.click(await getStatusButton())
    expect(await screen.findByText('Actual')).toBeVisible()
    act(() => socket.emit({ event: 'contact_status_changed', data: { device_id: device.id } }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(fetch.mock.calls.filter(([path]) => path.includes('device_id=line2&'))).toHaveLength(1)
    expect(fetch).toHaveBeenCalledTimes(4)
    expect(screen.queryByRole('button', { name: /Ver estados de/ })).toBeNull()
  })

  it('removes an expired status at the deadline even without socket updates', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(now)
    const item = { ...base, expires_at: new Date(now + 1000).toISOString() }
    vi.stubGlobal('fetch', async () => response({ statuses: [item] }))
    await act(async () => { render(view()) })
    expect(screen.getByRole('button', { name: /Ver estados de/ })).toBeVisible()
    await act(async () => { vi.advanceTimersByTime(1000) })
    expect(screen.queryByRole('button', { name: /Ver estados de/ })).toBeNull()
  })

  it('does not confirm a hidden or immediately skipped slide', async () => {
    vi.useFakeTimers()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (init.method === 'POST') return viewed()
      if (url.includes('/first?')) return response({ status: { ...base, text: 'Uno' } })
      if (url.includes('/second?')) return response({ status: { ...second, text: 'Dos' } })
      return response({ statuses: [base, second] })
    })
    vi.stubGlobal('fetch', fetch)
    await act(async () => { render(view()) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /Ver estados de/ })) })
    await act(async () => { vi.advanceTimersByTime(3000) })
    expect(fetch.mock.calls.some(([, init]) => init.method === 'POST')).toBe(false)
    hidden.mockReturnValue(false)
    await act(async () => { document.dispatchEvent(new Event('visibilitychange')) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Estado siguiente' })) })
    await act(async () => { vi.advanceTimersByTime(300) })
    const marks = fetch.mock.calls.filter(([, init]) => init.method === 'POST')
    expect(marks).toHaveLength(1)
    expect(marks[0][0]).toContain('/second/view?')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: ' ' })
    await act(async () => { vi.advanceTimersByTime(30000) })
    expect(screen.getByText('Dos')).toBeVisible()
  })

  it.each(['video', 'audio'])('only marks %s after playback and releases the player on close', async kind => {
    const play = vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue()
    const pause = vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
    const item = { ...base, kind }
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (init.method === 'POST') return viewed()
      if (url.includes('/media?')) return new Response('bytes', { headers: { 'Content-Type': kind === 'video' ? 'video/mp4' : 'audio/ogg' } })
      return url.includes('/first?') ? response({ status: item }) : response({ statuses: [item] })
    })
    vi.stubGlobal('fetch', fetch)
    const revoke = vi.fn()
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: () => 'blob:stream', revokeObjectURL: revoke }))
    render(view())
    const avatar = await getStatusButton()
    fireEvent.click(avatar)
    const sound = await screen.findByRole('button', { name: kind === 'video' ? 'Activar sonido' : 'Silenciar' })
    if (kind === 'audio') {
      expect(play).not.toHaveBeenCalled()
      fireEvent.click(screen.getByRole('button', { name: 'Reproducir estado' }))
    }
    // The sound button renders before the media element's playback effect.
    await waitFor(() => expect(play).toHaveBeenCalledOnce())
    expect(fetch.mock.calls.some(([, init]) => init.method === 'POST')).toBe(false)
    fireEvent.click(sound)
    const player = document.querySelector('video, audio')!
    fireEvent.playing(player)
    await waitFor(() => expect(avatar).toHaveAccessibleName(/0 sin ver de 1/))
    fireEvent.ended(player)
    expect(pause).toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(revoke).toHaveBeenCalledWith('blob:stream')
  })

  it('bounds URL sizes and never includes content while rendering a tall chat list', async () => {
    const rows = Array.from({ length: 66 }, () => ({ ...contact, id: crypto.randomUUID() }))
    const fetch = vi.fn(async (_url: string, _init: RequestInit) => response({ statuses: [] }))
    vi.stubGlobal('fetch', fetch)
    render(view({ rows, last: 65 }))
    await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3))
    const sent = fetch.mock.calls.flatMap(([path, init]) => {
      expect(path.length).toBeLessThan(1500)
      expect(init.cache).toBe('no-store')
      expect(new Headers(init.headers).get('X-Chat-Session-Scope')).toBe(owner.sessionScope)
      return new URL(path, 'http://test').searchParams.get('chat_ids')!.split(',')
    })
    expect(sent.sort()).toEqual(rows.map(row => row.id).sort())
  })

  it('pauses and defers the read when the window loses focus during presentation', async () => {
    vi.useFakeTimers()
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (init.method === 'POST') return viewed()
      if (url.includes('/first?')) return response({ status: { ...base, text: 'Prueba' } })
      return response({ statuses: [base] })
    })
    vi.stubGlobal('fetch', fetch)
    await act(async () => { render(view()) })
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /Ver estados de/ })) })
    fireEvent.blur(window)
    await act(async () => { vi.advanceTimersByTime(15_000) })
    expect(screen.getByRole('dialog')).toBeVisible()
    expect(fetch.mock.calls.some(([, init]) => init.method === 'POST')).toBe(false)
    fireEvent.focus(window)
    await act(async () => { vi.advanceTimersByTime(300) })
    expect(fetch.mock.calls.filter(([, init]) => init.method === 'POST')).toHaveLength(1)
  })

  it('rejects an unsafe media payload before creating a local URL or acknowledging it', async () => {
    const item = { ...base, kind: 'image' }
    const fetch = vi.fn(async (url: string, init: RequestInit) => {
      if (url.includes('/media?')) return new Response('<svg/>', { headers: { 'Content-Type': 'image/svg+xml' } })
      return url.includes('/first?') ? response({ status: item }) : response({ statuses: [item] })
    })
    vi.stubGlobal('fetch', fetch)
    const create = vi.fn()
    vi.stubGlobal('URL', Object.assign(class extends URL {}, { createObjectURL: create }))
    render(view())
    fireEvent.click(await getStatusButton())
    expect(await screen.findByRole('alert')).toHaveTextContent(/no pudo cargarse/)
    expect(create).not.toHaveBeenCalled()
    expect(fetch.mock.calls.some(([, init]) => init.method === 'POST')).toBe(false)
  })
})
