import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import type { Chat, Device, Message } from '@/types/chat'
import ForwardMessageModal from './ForwardMessageModal'
import ShareStatusDialog from './ShareStatusDialog'
import ContactStatusViewer from './ContactStatusViewer'
import { chatViewerOwnsEscape } from './chatExperience'

const chat = { id: 'source', account_id: 'tenant', device_id: 'line', jid: '100@s.whatsapp.net', name: 'Ana', binding_revision: 4 } as Chat
const device = { id: 'line', status: 'connected', phone: '123', runtime_capabilities: { can_publish_status: true } } as Device
const message = { id: 'msg', device_id: 'line', account_id: 'tenant', chat_id: 'source', message_type: 'text', status: 'sent', body: 'Mensaje', forwarding: { state: 'not_forwarded', score: 0 } } as Message
const close = vi.fn()
const closeConversation = vi.fn()
const closeSearch = vi.fn()
const onSearchKey = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && !chatViewerOwnsEscape()) closeSearch()
}

function dialog(name: string, request: typeof fetch = vi.fn()) {
  const owner = { scope: getAuthScope(), account_id: 'tenant', id: 'actor', sessionScope: 'session' }
  if (name === 'forward') {
    return <ForwardMessageModal message={message} deviceId={device.id} chatId={chat.id} onClose={close} onSuccess={vi.fn()} nativeForwardEnabled />
  }
  if (name === 'viewer') {
    const item = { id: 'one', device_id: 'line', chat_id: 'source', kind: 'text' as const, viewed: true, posted_at: new Date().toISOString(), expires_at: new Date(Date.now() + 60_000).toISOString() }
    return <ContactStatusViewer chat={chat} owner={owner} items={[item]} onViewed={vi.fn()} onClose={close} />
  }
  const actor = { scope: owner.scope, accountId: owner.account_id, userId: owner.id, sessionScope: owner.sessionScope }
  return <ShareStatusDialog draft={{ actor, message, revision: 4, phone: '123' }} chat={chat} device={device} request={request} onClose={close} />
}

beforeEach(() => {
  completeAuthIdentityChange()
  sessionStorage.clear()
  vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>(() => {})))
  // Both listeners are already mounted before a portaled dialog appears.
  window.addEventListener('keydown', onSearchKey, true)
  document.addEventListener('keydown', closeConversation)
})
afterEach(() => {
  window.removeEventListener('keydown', onSearchKey, true)
  document.removeEventListener('keydown', closeConversation)
  cleanup()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe('Escape above an open conversation', () => {
  it.each(['forward', 'share', 'viewer'])('closes only %s and restores normal keyboard navigation afterwards', name => {
    const view = render(dialog(name))
    expect(fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })).toBe(false)
    expect(close).toHaveBeenCalledOnce()
    expect(closeConversation).not.toHaveBeenCalled()
    expect(closeSearch).not.toHaveBeenCalled()
    view.unmount()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(closeConversation).toHaveBeenCalledOnce()
    expect(closeSearch).toHaveBeenCalledOnce()
  })

  it.each(['share', 'forward'])('consumes Escape during a pending %s even after the focused button becomes disabled', async name => {
    const request = vi.fn(() => new Promise<Response>(() => {}))
    vi.stubGlobal('fetch', vi.fn((url: string) => url.startsWith('/api/chats?')
      ? Promise.resolve(Response.json({ success: true, chats: [{ ...chat, id: 'target', name: 'Destino' }], total: 1 }))
      : request()))
    render(dialog(name, request))
    if (name === 'forward') {
      fireEvent.click(await screen.findByRole('button', { name: /Destino/ }))
      fireEvent.click(screen.getByRole('button', { name: 'Reenviar a 1 chat' }))
    } else {
      fireEvent.click(screen.getByText('Publicar'))
    }
    expect(request).toHaveBeenCalledOnce()
    expect(fireEvent.keyDown(document.body, { key: 'Escape' })).toBe(false)
    expect(close).not.toHaveBeenCalled()
    expect(closeConversation).not.toHaveBeenCalled()
    expect(closeSearch).not.toHaveBeenCalled()
  })
})
