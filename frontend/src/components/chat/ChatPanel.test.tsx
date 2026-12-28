import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chat, Device } from '@/types/chat'

const websocket = vi.hoisted(() => ({ listeners: new Set<(data: unknown) => void>() }))

vi.mock('./useChatSendActor', async () => {
  const { getAuthScope } = await import('@/lib/authScope')
  return {
    useChatSendActor: () => ({ actor: { scope: getAuthScope(), userId: 'user', accountId: 'account' }, revalidate: vi.fn() }),
    sendActorIsCurrent: (actor: { scope: string }) => actor.scope === getAuthScope(),
  }
})
vi.mock('@/lib/api', () => ({
  subscribeWebSocket: vi.fn((listener: (data: unknown) => void) => {
    websocket.listeners.add(listener)
    return () => { websocket.listeners.delete(listener) }
  }),
}))

vi.mock('../WhatsAppTextInput', async () => {
  const { forwardRef, useEffect, useImperativeHandle, useRef } = await import('react')
  return {
    default: forwardRef<unknown, { placeholder?: string; value?: string; onChange?: (value: string) => void }>(function MockWhatsAppTextInput({ placeholder, value = '', onChange }, ref) {
      const input = useRef<HTMLTextAreaElement>(null)
      useImperativeHandle(ref, () => ({ focus: () => input.current?.focus(), clear: () => { if (input.current) input.current.value = '' } }), [])
      useEffect(() => { if (input.current) input.current.value = value }, [value])
      return <div data-testid="chat-composer">{placeholder}<textarea ref={input} aria-label="Draft test editor" onChange={event => onChange?.(event.target.value)} /></div>
    }),
  }
})
vi.mock('./MessageBubble', () => ({
  default: ({ message, onDocumentClick, onReact, onSelect }: { message: { reactions?: Array<{ emoji: string; is_from_me: boolean }> }; onDocumentClick?: (document: { sessionId: string; src: string; filename: string; mimeType: string; size: number }) => void; onReact?: (message: unknown, emoji: string) => void; onSelect?: (message: unknown) => void }) => (
    <div data-testid="message-bubble">
      <span data-testid="own-reaction">{message.reactions?.find(reaction => reaction.is_from_me)?.emoji || ''}</span>
      <span data-testid="contact-reaction">{message.reactions?.find(reaction => !reaction.is_from_me)?.emoji || ''}</span>
      <button type="button" onClick={() => onReact?.(message, '👍')} disabled={!onReact}>Reaccionar con 👍</button>
      {onDocumentClick && <button type="button" onClick={() => onDocumentClick({ sessionId: 'document-session-1', src: '/api/media/document.pdf', filename: 'Documento QA.pdf', mimeType: 'application/pdf', size: 2048 })}>Abrir documento simulado</button>}
      {onSelect && <button type="button" onClick={() => onSelect(message)}>Seleccionar mensaje</button>}
    </div>
  ),
}))
vi.mock('./EmojiPicker', () => ({ default: () => null }))
vi.mock('./StickerPicker', () => ({ default: () => null }))
vi.mock('./MobileComposerAccessory', () => ({ default: () => null }))
vi.mock('./ContactPanel', () => ({ default: () => null }))
vi.mock('./ForwardMessageModal', () => ({ default: () => null }))
vi.mock('./MessageInfoDialog', () => ({ default: () => null }))
vi.mock('./QuickReplyPicker', () => ({ default: () => null }))
vi.mock('./ImageViewer', () => ({ default: () => null }))
vi.mock('./ChatDocumentViewer', () => ({
  default: ({ document, onClose }: { document: { filename: string }; onClose: () => void }) => (
    <div role="dialog" aria-label={`Vista previa de ${document.filename}`}>
      <button type="button" onClick={onClose}>Cerrar documento simulado</button>
    </div>
  ),
}))
vi.mock('../ContactSelector', () => ({ default: () => null }))

import ChatPanel from './ChatPanel'
import CrmDetailWorkspace from '@/components/crm-detail/CrmDetailWorkspace'

const chat: Chat = {
  id: 'chat-1',
  jid: '51999999999@s.whatsapp.net',
  name: 'Contacto QA',
  device_id: 'device-1',
  last_message: 'Hola',
  last_message_at: '2026-08-13T10:00:00Z',
  unread_count: 0,
}

function device(status: string): Device {
  const connected = status === 'connected'
  return {
    id: 'device-1',
    name: 'WhatsApp principal',
    status,
    provider: 'whatsapp_web',
    runtime_capabilities: {
      can_start_chat: connected,
      can_check_whatsapp: connected,
      can_send_reaction: connected,
      can_send_sticker: connected,
      can_send_animated_sticker: false,
      can_publish_status: false,
      can_sync_own_status: false,
    },
  }
}

function jsonResponse(body: unknown, ok = true, status = ok ? 200 : 400): Response {
  return { ok, status, json: vi.fn().mockResolvedValue(body) } as unknown as Response
}

describe('ChatPanel canonical device truth', () => {
  it('immediately invalidates an active verified channel when its canonical binding becomes conflicting', async () => {
    const initial = { ...chat, account_id: 'account', canonical_chat_id: chat.id, binding_revision: 2, binding_state: 'verified_continuity' as const }
    let conflicted = false
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1' ? { success: true, chat: conflicted ? { ...initial, device_id: undefined, binding_state: 'conflict', binding_revision: 3 } : initial, device: conflicted ? null : device('connected') } : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={initial} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador retenido' } })
    conflicted = true
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_continuity_reconciled', data: { canonical_chat_id: 'chat-1', alias_chat_ids: [], device_id: null, binding_revision: 3 } })))
    expect(await screen.findByText(/No se pudo confirmar que este historial pertenezca/)).toBeVisible()
    expect(screen.queryByRole('textbox', { name: 'Draft test editor' })).not.toBeInTheDocument()
  })

  it.each(['pending', 'conflict'] as const)('clears the verified continuity notice when the canonical snapshot becomes %s', async state => {
    const initial: Chat = { ...chat, account_id: 'account', canonical_chat_id: chat.id, binding_revision: 1, binding_state: 'verified_continuity' }
    let currentChat: Chat = initial
    let currentDevice: Device | null = device('connected')
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat: currentChat, device: currentDevice }
      : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    render(<ChatPanel chatId={chat.id} initialChat={initial} />)
    await screen.findByRole('textbox', { name: 'Draft test editor' })
    currentChat = { ...initial, device_id: 'device-2', binding_revision: 2 }
    currentDevice = { ...device('connected'), id: 'device-2' }
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_continuity_reconciled', data: { canonical_chat_id: chat.id, alias_chat_ids: [], device_id: 'device-2', binding_revision: 2 } })))
    await screen.findByText(/El historial continúa con el mismo número verificado/)
    currentChat = { ...currentChat, device_id: undefined, binding_state: state, binding_revision: 3 }
    currentDevice = null
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_continuity_reconciled', data: { canonical_chat_id: chat.id, alias_chat_ids: [], device_id: null, binding_revision: 3 } })))
    await screen.findByText(state === 'pending' ? /Comprobando la identidad propia/ : /No se pudo confirmar que este historial pertenezca/)
    expect(screen.queryByText(/El historial continúa con el mismo número verificado/)).not.toBeInTheDocument()
  })

  it('freezes binding headers and aborts an in-flight send without sending again through the replacement', async () => {
    const canonical = { ...chat, account_id: 'account', canonical_chat_id: chat.id, binding_revision: 2, binding_state: 'verified_continuity' as const }
    let currentChat = canonical
    let currentDevice = { ...device('connected'), phone: '51900000001' }
    let finishSend!: (response: Response) => void
    let prepared: RequestInit | undefined
    const fetcher = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (String(input) === '/api/messages/send') { prepared = init; return new Promise<Response>(resolve => { finishSend = resolve }) }
      return Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1' ? { success: true, chat: currentChat, device: currentDevice } : { success: true, messages: [], stickers: [], quick_replies: [] }))
    })
    vi.stubGlobal('fetch', fetcher)
    vi.spyOn(console, 'error').mockImplementation(() => {})
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={currentDevice} initialChat={canonical} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Operación original' } })
    fireEvent.click(screen.getByRole('button', { name: 'Enviar mensaje' }))
    await waitFor(() => expect(prepared).toBeDefined())
    expect(new Headers(prepared!.headers).get('X-Chat-ID')).toBe('chat-1')
    expect(new Headers(prepared!.headers).get('X-Chat-Binding-Revision')).toBe('2')
    currentChat = { ...canonical, binding_revision: 3, device_id: 'device-2' }
    currentDevice = { ...currentDevice, id: 'device-2' }
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_continuity_reconciled', data: { canonical_chat_id: 'chat-1', alias_chat_ids: [], device_id: 'device-2', binding_revision: 3 } })))
    expect(prepared!.signal?.aborted).toBe(true)
    await act(async () => finishSend(jsonResponse({ success: true })))
    await screen.findByRole('textbox', { name: 'Draft test editor' })
    expect(fetcher.mock.calls.filter(([input]) => String(input) === '/api/messages/send')).toHaveLength(1)
    expect(new Headers(prepared!.headers).get('X-Chat-Binding-Revision')).toBe('2')
  })

  it('automatically adopts only server-verified continuity and preserves the active draft without sending', async () => {
    const oldChat = { ...chat, account_id: 'account', canonical_chat_id: chat.id, binding_revision: 1, binding_state: 'verified_continuity' as const }
    let currentChat = oldChat
    let currentDevice = { ...device('connected'), phone: '51900000001' }
    const fetcher = vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat: currentChat, device: currentDevice }
      : { success: true, messages: [], stickers: [], quick_replies: [] })))
    vi.stubGlobal('fetch', fetcher)
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={currentDevice} initialChat={oldChat} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Seguir con el mismo número' } })
    currentChat = { ...oldChat, device_id: 'device-2', binding_revision: 2 }
    currentDevice = { ...currentDevice, id: 'device-2' }
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_continuity_reconciled', data: { canonical_chat_id: 'chat-1', alias_chat_ids: [], device_id: 'device-2', binding_revision: 2 } })))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Seguir con el mismo número'))
    expect(screen.queryByText(/El canal de esta conversación cambió/)).not.toBeInTheDocument()
    expect(fetcher.mock.calls.some(([input]) => String(input) === '/api/messages/send')).toBe(false)
  })

  it('retains both drafts when a duplicate chat is canonically redirected', async () => {
    const canonicalChat = { ...chat, account_id: 'account', canonical_chat_id: chat.id, alias_chat_ids: ['duplicate'], binding_revision: 2, binding_state: 'verified_continuity' as const }
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input).match(/^\/api\/chats\/(chat-1|duplicate)$/)
      ? { success: true, chat: String(input).endsWith('duplicate') ? { ...chat, id: 'duplicate', account_id: 'account' } : canonicalChat, device: device('connected') }
      : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    const view = render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador histórico' } })
    view.rerender(<ChatPanel chatId="duplicate" deviceId="device-1" device={device('connected')} initialChat={{ ...chat, id: 'duplicate', account_id: 'account' }} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue(''))
    fireEvent.change(screen.getByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador activo' } })
    view.rerender(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={canonicalChat} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador activo'))
    fireEvent.click(screen.getByRole('button', { name: 'Cambiar de borrador' }))
    expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador histórico')
    fireEvent.click(screen.getByRole('button', { name: 'Cambiar de borrador' }))
    expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador activo')
  })

  it('preserves an inactive duplicate draft after an explicit review leaves the active root in place', async () => {
    const root = { ...chat, contact_id: 'original', account_id: 'account' }
    const duplicate = { ...root, id: 'duplicate', contact_id: 'other' }
    let snapshot: Chat = root
    const fetcher = vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input).match(/^\/api\/chats\/(chat-1|duplicate)$/)
      ? { success: true, chat: String(input).endsWith('duplicate') ? duplicate : snapshot, device: device('connected') }
      : { success: true, messages: [], stickers: [], quick_replies: [] })))
    vi.stubGlobal('fetch', fetcher)
    const view = render(<ChatPanel chatId="duplicate" deviceId="device-1" device={device('connected')} initialChat={duplicate} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Otro borrador' } })
    view.rerender(<ChatPanel chatId={root.id} deviceId="device-1" device={device('connected')} initialChat={root} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue(''))
    fireEvent.change(screen.getByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador principal' } })
    snapshot = { ...root, canonical_chat_id: root.id, alias_chat_ids: [duplicate.id], binding_revision: 2, binding_state: 'verified_continuity' }
    act(() => websocket.listeners.forEach(listener => listener({ event: 'contact_update', data: { action: 'merged', contact_id: 'original', merge_ids: ['other'] } })))
    const swap = await screen.findByRole('button', { name: 'Cambiar de borrador' })
    expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador principal')
    fireEvent.click(swap)
    expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Otro borrador')
    expect(fetcher.mock.calls.filter(([url]) => String(url).includes('/chat-1/messages?'))).toHaveLength(2)
  })

  it('accepts a deliberately confirmed sender in the same chat only with a new explicit session and preserves its draft', async () => {
    let serverDevice = device('connected')
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat: { ...chat, device_id: serverDevice.id }, device: serverDevice }
      : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    const { rerender } = render(<ChatPanel chatId="chat-1" deviceId="device-1" device={serverDevice} initialChat={chat} explicitSenderSession={0} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador antes de confirmar' } })
    serverDevice = { ...device('connected'), id: 'device-2' }
    rerender(<ChatPanel chatId="chat-1" deviceId="device-2" device={serverDevice} initialChat={{ ...chat, device_id: 'device-2' }} explicitSenderSession={0} />)
    act(() => websocket.listeners.forEach(listener => listener({ event: 'chat_sender_changed', data: { chat_id: 'chat-1' } })))
    expect(await screen.findByText(/El canal de esta conversación cambió/)).toBeVisible()
    rerender(<ChatPanel chatId="chat-1" deviceId="device-2" device={serverDevice} initialChat={{ ...chat, device_id: 'device-2' }} explicitSenderSession={1} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador antes de confirmar'))
  })

  it('blocks a different sender returned after another session changed the chat', async () => {
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat: { ...chat, device_id: 'device-2' }, device: { ...device('connected'), id: 'device-2' } }
      : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    expect(await screen.findByText(/El canal de esta conversación cambió/)).toBeVisible()
    expect(screen.queryByRole('textbox', { name: 'Draft test editor' })).toBeNull()
  })

  it.each(['device_status', 'chat_sender_changed'])('preserves a draft when %s detects a sender change and restores it only for the same sender', async (eventType) => {
    let serverDevice = device('connected')
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => Promise.resolve(jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat, device: serverDevice }
      : { success: true, messages: [], stickers: [], quick_replies: [] }))))
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'No perder este borrador' } })
    serverDevice = { ...device('connected'), id: 'device-2' }
    act(() => websocket.listeners.forEach(listener => listener({ event: eventType, data: { chat_id: 'chat-1', device_id: 'device-1', status: 'connected' } })))
    expect(await screen.findByText(/El canal de esta conversación cambió/)).toBeVisible()
    serverDevice = device('connected')
    act(() => websocket.listeners.forEach(listener => listener({ event: 'device_status', data: { device_id: 'device-1', status: 'connected' } })))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('No perder este borrador'))
  })

  beforeEach(() => {
    localStorage.setItem('token', 'test-token')
    websocket.listeners.clear()
  })

  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('restores drafts across rapid chat switches, including identical values', async () => {
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      const match = url.match(/^\/api\/chats\/(chat-\d)$/)
      if (match) return Promise.resolve(jsonResponse({ success: true, chat: { ...chat, id: match[1] }, device: device('connected') }))
      if (url.includes('/messages')) return Promise.resolve(jsonResponse({ success: true, messages: [] }))
      return Promise.resolve(jsonResponse({ success: true, stickers: [], quick_replies: [] }))
    }))
    const panel = (id: string) => <ChatPanel chatId={id} deviceId="device-1" device={device('connected')} initialChat={{ ...chat, id }} />
    const view = render(panel('chat-1'))
    fireEvent.change(await screen.findByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador conservado' } })
    view.rerender(panel('chat-2'))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue(''))
    fireEvent.change(screen.getByRole('textbox', { name: 'Draft test editor' }), { target: { value: 'Borrador conservado' } })
    view.rerender(panel('chat-1'))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador conservado'))
    // Read-count reconciliation must preserve the mounted editor and its focus.
    const editorBeforeReconciliation = screen.getByRole('textbox', { name: 'Draft test editor' })
    view.rerender(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={{ ...chat, unread_count: 0, state_version: 2 }} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador conservado'))
    expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toBe(editorBeforeReconciliation)
    view.rerender(panel('chat-3'))
    view.rerender(panel('chat-2'))
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Draft test editor' })).toHaveValue('Borrador conservado'))
  })

  it.each(['connected','disconnected'])('keeps the latest %s event when the original request finishes last', async status => {
    let finish!: (response: Response) => void
    let details = 0
    const old = new Promise<Response>(resolve => { finish = resolve })
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      if (String(input) === '/api/chats/chat-1') {
        if (!details++) return old
        return Promise.resolve(jsonResponse({success:true,chat,device:device(status)}))
      }
      return Promise.resolve(jsonResponse({success:true,messages:[],stickers:[],quick_replies:[]}))
    }))
    const opposite = status === 'connected' ? 'disconnected' : 'connected'
    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device(opposite)} initialChat={chat} />)
    await waitFor(() => expect(details).toBe(1))
    act(() => websocket.listeners.forEach(listener => listener({event:'device_status',data:{device_id:'device-1',status}})))
    if (status === 'connected') await screen.findByTestId('chat-composer')
    else await screen.findByText(/no está conectado/)
    await act(async () => finish(jsonResponse({success:true,chat,device:device(opposite)})))
    if (status === 'connected') expect(screen.getByTestId('chat-composer')).toBeVisible()
    else expect(screen.queryByTestId('chat-composer')).toBeNull()
    expect(details).toBe(status === 'connected' ? 2 : 1)
  })

  it('fails closed while validating, then trusts GET details and reconciles device_status', async () => {
    let resolveDetails!: (response: Response) => void
    const details = new Promise<Response>(resolve => { resolveDetails = resolve })
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return details
      if (url.startsWith('/api/chats/chat-1/messages')) return Promise.resolve(jsonResponse({ success: true, messages: [] }))
      if (url === '/api/stickers/saved') return Promise.resolve(jsonResponse({ success: true, stickers: [] }))
      if (url === '/api/quick-replies') return Promise.resolve(jsonResponse({ success: true, quick_replies: [] }))
      return Promise.resolve(jsonResponse({ success: true }))
    }))

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('disconnected')} initialChat={chat} />)

    expect(screen.getByRole('status')).toHaveTextContent('Validando canal de WhatsApp')
    expect(screen.queryByTestId('chat-composer')).not.toBeInTheDocument()

    resolveDetails(jsonResponse({ success: true, chat, device: device('connected') }))
    await waitFor(() => expect(screen.getByTestId('chat-composer')).toHaveTextContent('Escribe un mensaje'))
	await waitFor(() => expect(websocket.listeners.size).toBeGreaterThan(0))

    act(() => {
      websocket.listeners.forEach(listener => listener({
        event: 'device_status',
        data: { device_id: 'device-1', status: 'disconnected' },
      }))
    })
    await waitFor(() => expect(screen.getByRole('status')).toHaveTextContent('El dispositivo de WhatsApp no está conectado'))
    expect(screen.queryByTestId('chat-composer')).not.toBeInTheDocument()
  })

  it('owns the PDF viewer session and closes it when the chat becomes inactive', async () => {
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return Promise.resolve(jsonResponse({ success: true, chat, device: device('connected') }))
      if (url.startsWith('/api/chats/chat-1/messages')) return Promise.resolve(jsonResponse({ success: true, messages: [{
        id: 'row-document-1',
        message_id: 'provider-document-1',
        device_id: 'device-1',
        body: '',
        message_type: 'document',
        media_url: '/api/media/document.pdf',
        media_mimetype: 'application/pdf',
        media_filename: 'Documento QA.pdf',
        is_from_me: false,
        is_read: true,
        status: 'read',
        timestamp: '2026-08-13T10:00:00Z',
      }] }))
      if (url === '/api/stickers/saved') return Promise.resolve(jsonResponse({ success: true, stickers: [] }))
      if (url === '/api/quick-replies') return Promise.resolve(jsonResponse({ success: true, quick_replies: [] }))
      return Promise.resolve(jsonResponse({ success: true }))
    }))

    const view = render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Abrir documento simulado' }))
    expect(screen.getByRole('dialog', { name: 'Vista previa de Documento QA.pdf' })).toBeInTheDocument()

    view.rerender(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} isActive={false} />)
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Vista previa de Documento QA.pdf' })).not.toBeInTheDocument())
  })

  it('marks only the displayed incoming watermark as locally read and reconciles its canonical count', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(600)
    vi.spyOn(HTMLElement.prototype, 'scrollHeight', 'get').mockReturnValue(1200)
    const onRead = vi.fn()
    const incoming = {
      id: 'row-incoming-1',
      message_id: 'provider-incoming-1',
      device_id: 'device-1',
      body: 'Mensaje visible',
      message_type: 'text',
      is_from_me: false,
      is_read: false,
      status: 'delivered',
      timestamp: '2026-08-13T10:00:00Z',
    }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return jsonResponse({ success: true, chat: { ...chat, unread_count: 1 }, device: device('connected') })
      if (url.startsWith('/api/chats/chat-1/messages')) return jsonResponse({ success: true, messages: [incoming] })
      if (url === '/api/chats/chat-1/read') return jsonResponse({ success: true, chat_id: 'chat-1', unread_count: 0, chat_state: { chat_id: 'chat-1', unread_count: 0, needs_reply: true, waiting_since: incoming.timestamp, state_version: 2 }, read_through: incoming.message_id })
      if (url === '/api/stickers/saved') return jsonResponse({ success: true, stickers: [] })
      if (url === '/api/quick-replies') return jsonResponse({ success: true, quick_replies: [] })
      return jsonResponse({ success: true })
    })
    vi.stubGlobal('fetch', fetchMock)

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={{ ...chat, unread_count: 1 }} onRead={onRead} />)

    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith('/api/chats/chat-1/read', expect.objectContaining({
      method: 'POST',
      body: JSON.stringify({ through_message_id: 'row-incoming-1' }),
    })))
    await waitFor(() => expect(onRead).toHaveBeenCalledWith('chat-1', 0, expect.objectContaining({ state_version: 2, needs_reply: true })))
  })

  it('lets the conversation header menu own Escape inside a CRM workspace', async () => {
    const onBackToDetail = vi.fn()
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return Promise.resolve(jsonResponse({ success: true, chat, device: device('connected') }))
      if (url.startsWith('/api/chats/chat-1/messages')) return Promise.resolve(jsonResponse({ success: true, messages: [] }))
      if (url === '/api/stickers/saved') return Promise.resolve(jsonResponse({ success: true, stickers: [] }))
      if (url === '/api/quick-replies') return Promise.resolve(jsonResponse({ success: true, quick_replies: [] }))
      return Promise.resolve(jsonResponse({ success: true }))
    }))

    render(
      <CrmDetailWorkspace
        chatOpen
        onBackToDetail={onBackToDetail}
        detail={<div>Detalle</div>}
        chat={<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />}
      />,
    )
    await screen.findByTestId('chat-composer')
    const trigger = screen.getByRole('button', { name: 'Acciones de la conversación' })
    fireEvent.click(trigger)
    expect(screen.getByRole('menu')).toBeInTheDocument()

    fireEvent.keyDown(document, { key: 'Escape' })

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    await waitFor(() => expect(trigger).toHaveFocus())
    expect(onBackToDetail).not.toHaveBeenCalled()
    expect(screen.getByTestId('chat-composer')).toBeInTheDocument()
  })

  it.each([false, true])('sends an operation_id and reconciles the canonical reaction response (foreign line present: %s)', async foreign => {
    const message = {
      id: 'row-1',
      message_id: 'message-1',
      device_id: 'device-1',
      body: 'Hola',
      message_type: 'text',
      is_from_me: false,
      is_read: true,
      status: 'delivered',
      timestamp: '2026-08-13T10:00:00Z',
      reactions: foreign ? [{
        id: 'foreign', target_message_id: 'message-1', device_id: 'other-line', sender_jid: 'other-line', emoji: '👍', is_from_me: true,
      }] : [],
    }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return jsonResponse({ success: true, chat, device: device('connected') })
      if (url.startsWith('/api/chats/chat-1/messages')) return jsonResponse({ success: true, messages: [message] })
      if (url === '/api/stickers/saved') return jsonResponse({ success: true, stickers: [] })
      if (url === '/api/quick-replies') return jsonResponse({ success: true, quick_replies: [] })
      if (url === '/api/messages/react') {
        const request = JSON.parse(String(init?.body || '{}')) as { operation_id: string }
        return jsonResponse({
          success: true,
          state: 'applied',
          removed: false,
          reaction: { id: 'reaction-1', sender_jid: 'device-1', sender_name: 'Tú', emoji: '👍', is_from_me: true },
          timestamp: '2026-08-13T10:00:02Z',
          provider: 'whatsapp_web',
          operation_id: request.operation_id,
        })
      }
      return jsonResponse({ success: true })
    })
    vi.stubGlobal('fetch', fetchMock)

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    const reactionButton = await screen.findByRole('button', { name: 'Reaccionar con 👍' })
    await waitFor(() => expect(reactionButton).toBeEnabled())
    fireEvent.click(reactionButton)

    await waitFor(() => expect(screen.getByTestId('own-reaction')).toHaveTextContent('👍'))
    const reactionCall = fetchMock.mock.calls.find(([input]) => String(input) === '/api/messages/react')
    expect(reactionCall).toBeDefined()
    const request = JSON.parse(String(reactionCall?.[1]?.body || '{}')) as Record<string, unknown>
    expect(request).toMatchObject({ chat_id: 'chat-1', target_message_id: 'message-1', emoji: '👍' })
    expect(request.operation_id).toEqual(expect.any(String))
    expect(String(request.operation_id)).not.toHaveLength(0)
  })

  it('ignores reaction events for another account, line or chat even with the same target message ID', async () => {
    const message = {
      id: 'row', message_id: 'shared-id', device_id: 'device-1', chat_id: chat.id,
      body: 'Hola', message_type: 'text', is_from_me: false, is_read: true,
      status: 'delivered', timestamp: '2026-08-13T10:00:00Z', reactions: [],
    }
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => jsonResponse(String(input) === '/api/chats/chat-1'
      ? { success: true, chat, device: device('connected') }
      : { success: true, messages: [message], stickers: [], quick_replies: [] })))
    render(<ChatPanel chatId={chat.id} initialChat={chat} deviceId={chat.device_id} device={device('connected')} />)
    const contact = await screen.findByTestId('contact-reaction')
    const data = { account_id: 'account', device_id: 'device-1', chat_id: chat.id, target_message_id: 'shared-id', sender_jid: 'participant', emoji: '❤️' }
    for (const field of ['account_id', 'device_id', 'chat_id']) {
      act(() => websocket.listeners.forEach(listener => listener({ event: 'message_reaction', data: { ...data, [field]: 'other' } })))
      expect(contact).toBeEmptyDOMElement()
    }
    act(() => websocket.listeners.forEach(listener => listener({ event: 'message_reaction', data })))
    expect(contact).toHaveTextContent('❤️')
  })

  it('keeps provider-applied state and explains a 202 local reconciliation delay', async () => {
    const message = {
      id: 'row-pending-1',
      message_id: 'message-pending-1',
      device_id: 'device-1',
      body: 'Hola pendiente',
      message_type: 'text',
      is_from_me: false,
      is_read: true,
      status: 'delivered',
      timestamp: '2026-08-13T10:00:00Z',
      reactions: [],
    }
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return jsonResponse({ success: true, chat, device: device('connected') })
      if (url.startsWith('/api/chats/chat-1/messages')) return jsonResponse({ success: true, messages: [message] })
      if (url === '/api/stickers/saved') return jsonResponse({ success: true, stickers: [] })
      if (url === '/api/quick-replies') return jsonResponse({ success: true, quick_replies: [] })
      if (url === '/api/messages/react') {
        const request = JSON.parse(String(init?.body || '{}')) as { operation_id: string }
        return jsonResponse({
          success: true,
          state: 'provider_applied_local_pending',
          removed: false,
          reaction: { id: '', sender_jid: 'device-1', sender_name: 'Tú', emoji: '👍', is_from_me: true },
          timestamp: '2026-08-13T10:00:02Z',
          provider: 'whatsapp_web',
          operation_id: request.operation_id,
        }, true, 202)
      }
      return jsonResponse({ success: true })
    }))

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    const reactionButton = await screen.findByRole('button', { name: 'Reaccionar con 👍' })
    fireEvent.click(reactionButton)

    await waitFor(() => expect(screen.getByTestId('own-reaction')).toHaveTextContent('👍'))
    expect(await screen.findByText('WhatsApp aplicó la reacción; Clarin aún está conciliando el historial.')).toBeInTheDocument()
  })

  it('keeps reactions synchronized in a search/context projection outside the loaded history', async () => {
    const searchMessage = {
      id: 'search-row-1',
      message_id: 'search-message-1',
      device_id: 'device-1',
      body: 'Mensaje fuera de la página actual',
      message_type: 'text',
      is_from_me: false,
      is_read: true,
      status: 'delivered',
      timestamp: '2026-08-12T10:00:00Z',
      reactions: [],
    }
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return jsonResponse({ success: true, chat, device: device('connected') })
      if (url.includes('/messages/search?')) {
        return jsonResponse({ success: true, messages: [searchMessage], total: 1, history_offset: 100 })
      }
      if (url === '/api/chats/chat-1/messages?limit=50&offset=75') {
        return jsonResponse({ success: true, messages: [searchMessage] })
      }
      if (url === '/api/chats/chat-1/messages?limit=50') return jsonResponse({ success: true, messages: [] })
      if (url === '/api/stickers/saved') return jsonResponse({ success: true, stickers: [] })
      if (url === '/api/quick-replies') return jsonResponse({ success: true, quick_replies: [] })
      if (url === '/api/messages/react') {
        const request = JSON.parse(String(init?.body || '{}')) as { operation_id: string }
        return jsonResponse({
          success: true,
          removed: false,
          reaction: { id: 'search-reaction-1', sender_jid: 'device-1', sender_name: 'Tú', emoji: '👍', is_from_me: true },
          timestamp: '2026-08-13T10:00:02Z',
          provider: 'whatsapp_web',
          operation_id: request.operation_id,
        })
      }
      return jsonResponse({ success: true })
    })
    vi.stubGlobal('fetch', fetchMock)

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    await screen.findByTestId('chat-composer')
    fireEvent.click(screen.getByRole('button', { name: 'Buscar en la conversación' }))
    fireEvent.change(screen.getByRole('searchbox', { name: 'Texto a buscar' }), { target: { value: 'fuera' } })

    const reactionButton = await screen.findByRole('button', { name: 'Reaccionar con 👍' }, { timeout: 2500 })
    fireEvent.click(reactionButton)

    await waitFor(() => expect(screen.getByTestId('own-reaction')).toHaveTextContent('👍'))
    expect(fetchMock.mock.calls.some(([input]) => String(input) === '/api/messages/react')).toBe(true)
  })

  it('keeps a newer canonical contact reaction when a pending historical reaction rolls back', async () => {
    const historicalMessage = {
      id: 'search-row-race', message_id: 'search-message-race', device_id: 'device-1',
      body: 'Mensaje histórico concurrente', message_type: 'text', is_from_me: false,
      is_read: true, status: 'delivered', timestamp: '2026-08-12T10:00:00Z',
      reactions: [{ id: 'contact-old', target_message_id: 'search-message-race', sender_jid: 'contact', emoji: '❤️', is_from_me: false }],
    }
    const newerHistoricalMessage = {
      ...historicalMessage,
      reactions: [{ id: 'contact-new', target_message_id: 'search-message-race', sender_jid: 'contact', emoji: '🙏', is_from_me: false }],
    }
    let rejectReaction!: () => void
    const pendingReaction = new Promise<Response>(resolve => {
      rejectReaction = () => resolve(jsonResponse({ success: false, error: 'Fallo de reacción simulado' }, false, 500))
    })
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return jsonResponse({ success: true, chat, device: device('connected') })
      if (url.includes('/messages/search?')) {
        return jsonResponse({ success: true, messages: [newerHistoricalMessage], total: 1, history_offset: 0 })
      }
      if (url === '/api/chats/chat-1/messages?limit=50') return jsonResponse({ success: true, messages: [historicalMessage] })
      if (url === '/api/messages/react') return pendingReaction
      if (url === '/api/stickers/saved') return jsonResponse({ success: true, stickers: [] })
      if (url === '/api/quick-replies') return jsonResponse({ success: true, quick_replies: [] })
      return jsonResponse({ success: true })
    }))

    render(<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />)
    await screen.findByTestId('chat-composer')
    expect(await screen.findByTestId('contact-reaction')).toHaveTextContent('❤️')
    fireEvent.click(screen.getByRole('button', { name: 'Reaccionar con 👍' }))
    await waitFor(() => expect(screen.getByTestId('own-reaction')).toHaveTextContent('👍'))

    fireEvent.click(screen.getByRole('button', { name: 'Buscar en la conversación' }))
    const searchbox = screen.getByRole('searchbox', { name: 'Texto a buscar' })
    fireEvent.change(searchbox, { target: { value: 'histórico nuevo' } })
    await waitFor(() => expect(screen.getByTestId('contact-reaction')).toHaveTextContent('🙏'), { timeout: 2500 })
    rejectReaction()

    await waitFor(() => expect(screen.getByTestId('own-reaction')).toHaveTextContent(''))
    expect(screen.getByTestId('contact-reaction')).toHaveTextContent('🙏')
    expect(await screen.findByText('Fallo de reacción simulado')).toBeInTheDocument()
  })

  it('disables and explains reactions in the touch selection sheet for another-device history', async () => {
    vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
    const historicalMessage = {
      id: 'historical-row-1',
      message_id: 'historical-message-1',
      device_id: 'device-previous',
      body: 'Historial de otro dispositivo',
      message_type: 'text',
      is_from_me: false,
      is_read: true,
      status: 'delivered',
      timestamp: '2026-08-12T10:00:00Z',
      reactions: [],
    }
    const rectSpy = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockReturnValue({
      width: 375, height: 700, top: 0, left: 0, right: 375, bottom: 700, x: 0, y: 0, toJSON: () => ({}),
    })
    vi.stubGlobal('fetch', vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      if (url === '/api/chats/chat-1') return Promise.resolve(jsonResponse({ success: true, chat, device: device('connected') }))
      if (url.startsWith('/api/chats/chat-1/messages')) return Promise.resolve(jsonResponse({ success: true, messages: [historicalMessage] }))
      if (url === '/api/stickers/saved') return Promise.resolve(jsonResponse({ success: true, stickers: [] }))
      if (url === '/api/quick-replies') return Promise.resolve(jsonResponse({ success: true, quick_replies: [] }))
      return Promise.resolve(jsonResponse({ success: true }))
    }))

    const onBackToDetail = vi.fn()
    render(
      <CrmDetailWorkspace
        chatOpen
        onBackToDetail={onBackToDetail}
        detail={<div>Detalle</div>}
        chat={<ChatPanel chatId="chat-1" deviceId="device-1" device={device('connected')} initialChat={chat} />}
      />,
    )
    const selectButton = await screen.findByRole('button', { name: 'Seleccionar mensaje' })
    await waitFor(() => expect(screen.getByTestId('chat-composer')).toBeInTheDocument())
    fireEvent.click(selectButton)
    await screen.findByRole('menu', { name: 'Acciones del mensaje seleccionado' })
    expect(screen.queryByTestId('message-selection-header')).toBeNull()

    const unavailableReaction = await screen.findByRole('button', { name: /No se puede reaccionar con 👍/ })
    expect(unavailableReaction).toBeDisabled()
    expect(screen.getByText(/otro dispositivo de WhatsApp/)).toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('menu', { name: 'Acciones del mensaje seleccionado' })).not.toBeInTheDocument()
    expect(onBackToDetail).not.toHaveBeenCalled()
    expect(screen.queryByTestId('message-selection-header')).toBeNull()
    rectSpy.mockRestore()
  })
})
