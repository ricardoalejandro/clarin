import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import useWhatsAppChatLauncher, {
  whatsappLauncherCrmPhase,
  whatsappLauncherIsPending,
} from '@/hooks/useWhatsAppChatLauncher'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
const ws = vi.hoisted(() => ({ listeners: new Set<(event: unknown) => void>() }))
vi.mock('@/lib/api', () => ({ subscribeWebSocket: (listener: (event: unknown) => void) => { ws.listeners.add(listener); return () => ws.listeners.delete(listener) } }))

function response(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  }))
}

function deferredResponse() {
  let resolve!: (value: Response) => void
  const promise = new Promise<Response>(next => { resolve = next })
  return { promise, resolve }
}

const connectedDevice = {
  id: 'device-1',
  name: 'Canal principal',
  phone: '51999999999',
  status: 'connected',
  provider: 'whatsapp_web' as const,
  runtime_capabilities: {
    can_start_chat: true,
    can_check_whatsapp: true,
    can_send_sticker: true,
    can_send_animated_sticker: false,
    can_send_reaction: true,
    can_publish_status: false,
    can_sync_own_status: false,
  },
}

describe('useWhatsAppChatLauncher', () => {
  const linked = {
    ...connectedDevice,
    runtime_capabilities: { ...connectedDevice.runtime_capabilities, can_start_chat: false, can_check_whatsapp: false },
    existing_chat: { id: 'existing', device_id: connectedDevice.id, contact_id: 'contact-1', kind: 'direct', jid: '81512001@lid', binding_state: 'verified_continuity' },
  }

  it.each(['', '51911111111'])('opens the verified private conversation without a new-chat write, phone %s', async phone => {
    const fetcher = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => response({ success: true, devices: [linked], mode: 'open_direct' }))
    vi.stubGlobal('fetch', fetcher)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'lead', contactId: 'contact-1' }))
    await act(async () => { await result.current.prepare(phone) })
    expect(result.current.availability).toBe('available')
    await act(async () => { await result.current.open(phone) })
    expect(result.current.chat?.id).toBe('existing')
    expect(result.current.readOnly).toBe(false)
    expect(fetcher.mock.calls).toHaveLength(2)
    for (const [url, options] of fetcher.mock.calls) {
      expect(url).toBe(`/api/chats/resolve-whatsapp${phone ? '/' + phone : ''}?contact_id=contact-1`)
      expect(options?.method).not.toBe('POST')
    }
  })

  it('distinguishes conversations on one line and never opens another contact', async () => {
    const second = { ...linked, existing_chat: { ...linked.existing_chat, id: 'second' } }
    const foreign = { ...linked, existing_chat: { ...linked.existing_chat, contact_id: 'foreign' } }
    const fetcher = vi.fn(() => response({ success: true, devices: [foreign, linked, second], mode: 'choose_device' }))
    vi.stubGlobal('fetch', fetcher)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'participant', contactId: 'contact-1' }))
    await act(async () => { await result.current.open('') })
    expect(result.current.devices).toHaveLength(2)
    act(() => result.current.selectDevice(result.current.devices[1]))
    expect(result.current.chat?.id).toBe('second')
    expect(fetcher).toHaveBeenCalledOnce()
  })

  it('resolves a linked username by exact contact, chat and line, never by phone', async () => {
    const other = { ...linked, existing_chat: { ...linked.existing_chat, id: 'other' } }
    const fetcher = vi.fn()
      .mockImplementationOnce(() => response({ success: true, devices: [], mode: 'no_device' }))
      .mockImplementationOnce(() => response({ success: true, devices: [other, linked], mode: 'choose_device' }))
    vi.stubGlobal('fetch', fetcher)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'lead', contactId: 'contact-1' }))
    expect(result.current.canStartUsername).toBe(false)
    await act(async () => { await result.current.prepare('') })
    expect(result.current.canStartUsername).toBe(true)
    await act(async () => { await result.current.openLinkedUsername('existing', linked.id, 'contact-1') })
    expect(result.current.chat?.id).toBe('existing')
    expect(result.current.device?.id).toBe(linked.id)
    expect(result.current.canStartUsername).toBe(false)
    expect(fetcher).toHaveBeenCalledTimes(2)
    for (const [url] of fetcher.mock.calls) expect(url).toBe('/api/chats/resolve-whatsapp?contact_id=contact-1')
  })

  it('never switches the confirmed chat after a stale lookup or a sender change', async () => {
    const fetcher = vi.fn(() => response({ success: true, devices: [linked], mode: 'open_direct' }))
    vi.stubGlobal('fetch', fetcher)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'participant', contactId: 'contact-1' }))
    await act(async () => { await result.current.openLinkedUsername('existing', linked.id, 'another') })
    expect(fetcher).not.toHaveBeenCalled()
    for (const [chatId, device] of [['existing', 'other-line'], ['other-chat', linked.id]]) {
      await act(async () => { await result.current.openLinkedUsername(chatId, device, 'contact-1') })
      expect(result.current.chatOpen).toBe(false)
      expect(result.current.canStartUsername).toBe(false)
      expect(result.current.error).toMatch(/cambió la línea/)
    }
  })

  it('keeps unavailable linked histories read only and never invents a phone', async () => {
    const archived = { ...linked, status: 'disconnected', history_only: true }
    const fetcher = vi.fn(() => response({ success: true, devices: [archived, linked], mode: 'choose_device' }))
    vi.stubGlobal('fetch', fetcher)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'participant', contactId: 'contact-1' }))
    await act(async () => { await result.current.open('') })
    act(() => result.current.selectDevice(result.current.devices[0]))
    expect(result.current.readOnly).toBe(true)
    expect(result.current.phone).toBe('')
    expect(fetcher).toHaveBeenCalledOnce()
  })

  it('pauses a late direct resolution and creates only after a resumed explicit channel choice', async () => {
    const resolution = deferredResponse()
    const fetchMock = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => response({ success: true, chat: { id: 'chat-paused', device_id: connectedDevice.id, jid: '51911111111@s.whatsapp.net' } }))
      .mockImplementationOnce(() => resolution.promise)
    vi.stubGlobal('fetch', fetchMock)
    const { result, rerender } = renderHook(
      ({ suspended }) => useWhatsAppChatLauncher({ sessionKey: 'participant-1', contactId: 'contact-1', suspended }),
      { initialProps: { suspended: false } },
    )
    const desktopOpen = result.current.open
    const desktopSelect = result.current.selectDevice
    let opening!: Promise<void>
    act(() => { opening = desktopOpen('51911111111') })
    rerender({ suspended: true })
    await act(async () => {
      resolution.resolve(new Response(JSON.stringify({ success: true, phone: '51911111111', devices: [connectedDevice], mode: 'open_direct' })))
      await opening
    })
    expect(result.current.phase).toBe('choosing_device')
    expect(result.current.devices.map(device => device.id)).toEqual([connectedDevice.id])
    expect(result.current.chatOpen).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await act(async () => { await desktopOpen('51922222222'); desktopSelect(result.current.devices[0]) })
    expect(result.current.phone).toBe('51911111111')
    expect(fetchMock).toHaveBeenCalledTimes(1)
    rerender({ suspended: false })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    act(() => result.current.selectDevice(result.current.devices[0]))
    await waitFor(() => expect(result.current.chat?.id).toBe('chat-paused'))
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1)
  })

  it('blocks current and saved launch callbacks while already suspended without clearing a channel choice', async () => {
    const fetchMock = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => response({ success: true, phone: '51911111111', devices: [connectedDevice], mode: 'choose_device' }))
    vi.stubGlobal('fetch', fetchMock)
    const { result, rerender } = renderHook(
      ({ suspended }) => useWhatsAppChatLauncher({ sessionKey: 'participant-1', contactId: 'contact-1', suspended }),
      { initialProps: { suspended: true } },
    )
    await act(async () => { await result.current.open('51911111111') })
    expect(fetchMock).not.toHaveBeenCalled()
    rerender({ suspended: false })
    await act(async () => { await result.current.open('51911111111') })
    const select = result.current.selectDevice
    const open = result.current.open
    rerender({ suspended: true })
    await act(async () => { select(result.current.devices[0]); await open('sin teléfono') })
    expect(result.current.phase).toBe('choosing_device')
    expect(result.current.devices).toHaveLength(1)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('reconciles a chat creation already sent before suspension without aborting or repeating it', async () => {
    const creation = deferredResponse()
    const fetchMock = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => creation.promise)
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [connectedDevice], mode: 'open_direct' }))
    vi.stubGlobal('fetch', fetchMock)
    const { result, rerender } = renderHook(
      ({ suspended }) => useWhatsAppChatLauncher({ sessionKey: 'participant-1', contactId: 'contact-1', suspended }),
      { initialProps: { suspended: false } },
    )
    let opening!: Promise<void>
    act(() => { opening = result.current.open('51911111111') })
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    const signal = fetchMock.mock.calls[1][1]?.signal as AbortSignal
    rerender({ suspended: true })
    expect(signal.aborted).toBe(false)
    await act(async () => {
      creation.resolve(new Response(JSON.stringify({ success: true, chat: { id: 'chat-in-flight', device_id: connectedDevice.id, jid: '51911111111@s.whatsapp.net' } })))
      await opening
    })
    expect(result.current.chat?.id).toBe('chat-in-flight')
    rerender({ suspended: false })
    expect(result.current.chatOpen).toBe(true)
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1)
  })

  it('preflights availability without opening, writing or reporting missing devices as an error', async () => {
    const onError = vi.fn()
    const fetchMock = vi.fn((_input: RequestInfo | URL, _init?: RequestInit) => response({ success: true, phone: '51911111111', devices: [], mode: 'no_device' }))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1', onError }))
    await act(async () => { await result.current.prepare('51911111111') })
    expect(result.current.availability).toBe('unavailable')
    expect(result.current.messageDisabled).toBe(true)
    expect(result.current.notice).toContain('conecta un dispositivo')
    expect(result.current.error).toBe('')
    expect(result.current.crmPhase).toBe('idle')
    expect(result.current.chatOpen).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0][0]).toContain('/resolve-whatsapp/')
    expect(onError).not.toHaveBeenCalled()
    await act(async () => { await result.current.open('51911111111') })
    expect(result.current.phase).toBe('no_device')
    expect(onError).not.toHaveBeenCalled()
  })

  it('keeps existing history accessible without a connected channel', async () => {
    vi.stubGlobal('fetch', vi.fn(() => response({ success: true, phone: '51911111111', devices: [], mode: 'read_only', chat: { id: 'history', jid: '51911111111@s.whatsapp.net' } })))
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    await act(async () => { await result.current.prepare('51911111111') })
    expect(result.current.messageDisabled).toBe(false)
    expect(result.current.messageLabel).toBe('Ver conversación')
    expect(result.current.chatOpen).toBe(false)
    await act(async () => { await result.current.open('51911111111') })
    expect(result.current.readOnly).toBe(true)
    expect(result.current.chat?.id).toBe('history')
  })

  it('requires an explicit choice for two connected channels and binds confirmation to that choice', async () => {
    const other = { ...connectedDevice, id: 'device-2', phone: '51988888888', normalized_phone: '51988888888', historical_relation: 'different_number', requires_confirmation: true, history_revision: 'history-v1' }
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [connectedDevice, other], mode: 'choose_device', historical_phone: connectedDevice.phone }))
      .mockImplementationOnce(() => response({ success: true, chat: { id: 'chat-1', device_id: other.id, jid: '51911111111@s.whatsapp.net' } }))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    await act(async () => { await result.current.open('51911111111') })
    expect(result.current.showDeviceSelector).toBe(true)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    act(() => result.current.selectDevice(result.current.devices[1]))
    await waitFor(() => expect(result.current.phase).toBe('chat'))
    const body = JSON.parse(String(fetchMock.mock.calls[1][1].body))
    expect(body.device_id).toBe('device-2')
    expect(body.sender_confirmation).toEqual({ device_id: 'device-2', device_phone: '51988888888', history_revision: 'history-v1' })
  })

  it('renews a stale confirmation without retrying a write or choosing another channel', async () => {
    const choice = { ...connectedDevice, requires_confirmation: true, history_revision: 'old', normalized_phone: connectedDevice.phone }
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [choice], mode: 'choose_device' }))
      .mockImplementationOnce(() => response({ success: false, code: 'sender_confirmation_required' }, 409))
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [{ ...choice, history_revision: 'new' }], mode: 'choose_device' }))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    await act(async () => { await result.current.open('51911111111') })
    act(() => result.current.selectDevice(result.current.devices[0]))
    await waitFor(() => expect(result.current.devices[0]?.history_revision).toBe('new'))
    expect(result.current.phase).toBe('choosing_device')
    expect(result.current.device).toBeNull()
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })

  it('refreshes missing availability after reconnection without opening a chat', async () => {
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [], mode: 'no_device' }))
      .mockImplementationOnce(() => response({ success: true, phone: '51911111111', devices: [connectedDevice], mode: 'open_direct' }))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    await act(async () => { await result.current.prepare('51911111111') })
    act(() => { ws.listeners.forEach(listener => listener({ event: 'device_status', data: { device_id: connectedDevice.id, status: 'connected' } })) })
    await waitFor(() => expect(result.current.availability).toBe('available'))
    expect(result.current.chatOpen).toBe(false)
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  beforeEach(() => {
    localStorage.setItem('token', 'test-token')
  })

  afterEach(() => {
    cleanup()
    ws.listeners.clear()
    vi.unstubAllGlobals()
    localStorage.clear()
  })

  it('removes a pending channel from selection and preserves an open chat as read-only', async () => {
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => String(input).startsWith('/api/chats/resolve-whatsapp') ? response({ success: true, phone: '51911111111', jid: '51911111111@s.whatsapp.net', devices: [connectedDevice], mode: 'open_direct' }) : response({ success: true, chat: { id: 'chat-1', jid: '51911111111@s.whatsapp.net', name: 'Synthetic Contact', device_id: connectedDevice.id } })))
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    await act(async () => { await result.current.open('51911111111') })
    expect(result.current.phase).toBe('chat')
    act(() => { ws.listeners.forEach(listener => listener({ event: 'device_deletion', data: { device_id: connectedDevice.id, operation_id: 'deletion-1', deletion_status: 'pending' } })) })
    expect(result.current.phase).toBe('read_only')
    expect(result.current.chat?.id).toBe('chat-1')
    expect(result.current.device).toBeNull()
  })

  it('rejects a resolver completion from the previous account', async () => {
    const stale = deferredResponse()
    vi.stubGlobal('fetch', vi.fn(() => stale.promise))
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))
    let request!: Promise<void>
    act(() => { request = result.current.open('51911111111') })
    act(() => { beginAuthIdentityChange() })
    expect(result.current.phase).toBe('idle')
    await act(async () => { stale.resolve(new Response(JSON.stringify({ success: true, phone: '51911111111', jid: '51911111111@s.whatsapp.net', devices: [connectedDevice], mode: 'choose_device' }))); await request })
    expect(result.current.devices).toEqual([])
    act(() => { completeAuthIdentityChange() })
    expect(result.current.phase).toBe('idle')
  })

  it('maps its detailed phases to the operational CRM contract', () => {
    expect(whatsappLauncherCrmPhase('idle')).toBe('idle')
    expect(whatsappLauncherCrmPhase('resolving')).toBe('resolving')
    expect(whatsappLauncherCrmPhase('choosing_device')).toBe('choosing_device')
    expect(whatsappLauncherCrmPhase('opening_chat')).toBe('opening_chat')
    expect(whatsappLauncherCrmPhase('read_only')).toBe('chat')
    expect(whatsappLauncherIsPending('resolving')).toBe(true)
    expect(whatsappLauncherIsPending('opening_chat')).toBe(true)
    expect(whatsappLauncherIsPending('choosing_device')).toBe(false)
  })

  it('resolves, selects a canonical device and creates a Contact-scoped chat', async () => {
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => response({
        success: true,
        phone: '51911111111',
        jid: '51911111111@s.whatsapp.net',
        chat: null,
        devices: [connectedDevice],
        mode: 'choose_device',
      }))
      .mockImplementationOnce(() => response({
        success: true,
        chat: { id: 'chat-1', jid: '51911111111@s.whatsapp.net', name: 'Contacto', device_id: 'device-1' },
      }, 201))
    vi.stubGlobal('fetch', fetchMock)

    const { result } = renderHook(() => useWhatsAppChatLauncher({
      sessionKey: 'lead-1',
      contactId: 'contact-1',
    }))

    await act(async () => { await result.current.open('+51 911 111 111') })
    expect(result.current.phase).toBe('choosing_device')
    expect(result.current.devices).toHaveLength(1)

    act(() => result.current.selectDevice(result.current.devices[0]))
    await waitFor(() => expect(result.current.phase).toBe('chat'))
    expect(result.current.device).toMatchObject({ id: 'device-1', provider: 'whatsapp_web' })
    expect(result.current.chat?.id).toBe('chat-1')

    expect(fetchMock.mock.calls[0][0]).toBe('/api/chats/resolve-whatsapp/51911111111?contact_id=contact-1')
    const createRequest = fetchMock.mock.calls[1][1] as RequestInit
    expect(JSON.parse(String(createRequest.body))).toEqual({
      device_id: 'device-1',
      phone: '51911111111',
      contact_id: 'contact-1',
    })
  })

  it('opens historical chats read-only and explains the capability boundary', async () => {
    vi.stubGlobal('fetch', vi.fn(() => response({
      success: true,
      phone: '51922222222',
      jid: '51922222222@s.whatsapp.net',
      chat: { id: 'chat-old', jid: '51922222222@s.whatsapp.net', name: 'Historial', device_id: 'old-device' },
      devices: [],
      mode: 'read_only',
    })))
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'participant-1', contactId: 'contact-1' }))

    await act(async () => { await result.current.open('51922222222') })

    expect(result.current.phase).toBe('read_only')
    expect(result.current.chatOpen).toBe(true)
    expect(result.current.readOnly).toBe(true)
    expect(result.current.readOnlyReason).toContain('solo lectura')
  })

  it('discards a late resolver response after switching participants', async () => {
    const first = deferredResponse()
    const second = deferredResponse()
    const fetchMock = vi.fn()
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise)
    vi.stubGlobal('fetch', fetchMock)

    const { result, rerender } = renderHook(
      ({ sessionKey, contactId }) => useWhatsAppChatLauncher({ sessionKey, contactId }),
      { initialProps: { sessionKey: 'participant-1', contactId: 'contact-1' } },
    )

    act(() => { void result.current.open('51911111111') })
    rerender({ sessionKey: 'participant-2', contactId: 'contact-2' })
    act(() => { void result.current.open('51922222222') })

    second.resolve(new Response(JSON.stringify({
      success: true,
      phone: '51922222222',
      jid: '51922222222@s.whatsapp.net',
      chat: { id: 'chat-2', jid: '51922222222@s.whatsapp.net', name: 'Segundo', device_id: 'old-device' },
      devices: [],
      mode: 'read_only',
    }), { status: 200 }))
    await waitFor(() => expect(result.current.chat?.id).toBe('chat-2'))

    first.resolve(new Response(JSON.stringify({
      success: true,
      phone: '51911111111',
      jid: '51911111111@s.whatsapp.net',
      chat: { id: 'chat-1', jid: '51911111111@s.whatsapp.net', name: 'Anterior', device_id: 'old-device' },
      devices: [],
      mode: 'read_only',
    }), { status: 200 }))

    await act(async () => { await Promise.resolve() })
    expect(result.current.chat?.id).toBe('chat-2')
    expect(fetchMock.mock.calls[1][0]).toBe('/api/chats/resolve-whatsapp/51922222222?contact_id=contact-2')
  })

  it('invalidates an in-flight resolver when a later launch has no valid phone', async () => {
    const first = deferredResponse()
    vi.stubGlobal('fetch', vi.fn(() => first.promise))
    const { result } = renderHook(() => useWhatsAppChatLauncher({ sessionKey: 'contact-1', contactId: 'contact-1' }))

    act(() => { void result.current.open('51911111111') })
    await act(async () => { await result.current.open('sin teléfono') })
    expect(result.current.phase).toBe('error')

    first.resolve(new Response(JSON.stringify({
      success: true,
      phone: '51911111111',
      jid: '51911111111@s.whatsapp.net',
      chat: { id: 'chat-stale', jid: '51911111111@s.whatsapp.net', name: 'Anterior', device_id: 'old-device' },
      devices: [],
      mode: 'read_only',
    }), { status: 200 }))
    await act(async () => { await Promise.resolve() })

    expect(result.current.phase).toBe('error')
    expect(result.current.chat).toBeNull()
  })
})
