import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import NewChatModal from './NewChatModal'

const devices = ['a', 'b'].map(id => ({ id, name: id, status: 'connected', runtime_capabilities: { can_start_chat: true, can_check_whatsapp: true } }))
const response = (data: unknown, status = 200) => new Response(JSON.stringify(data), { status })

beforeEach(() => vi.stubGlobal('matchMedia', () => ({ matches: false, addEventListener() {}, removeEventListener() {} })))
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

describe('new chat sender', () => {
  it('never drops an explicitly selected LID contact when opening by username', async () => {
    const created = vi.fn()
    const fetcher = vi.fn()
      .mockResolvedValueOnce(response({ success: true, proof: 'proof', expires: 42 }))
      .mockResolvedValueOnce(response({ success: true, chat_id: 'linked' }))
    vi.stubGlobal('fetch', fetcher)
    render(<NewChatModal isOpen devices={devices} preferredDeviceId="b" onClose={vi.fn()} onChatCreated={created}
      initialContact={{ id: 'contact', jid: '123456789@lid', whatsapp_username: 'test.account', name: 'Name', custom_name: null, push_name: null, avatar_url: null, phone: null }} />)
    fireEvent.click(await screen.findByRole('button', { name: /Vincular y abrir/ }))
    await waitFor(() => expect(created).toHaveBeenCalledWith('linked', 'b'))
    for (const [, init] of fetcher.mock.calls) {
      expect(JSON.parse(init.body)).toMatchObject({ device_id: 'b', contact_id: 'contact', username: '@test.account' })
    }
  })
  it('does not silently replace an unavailable selection with the first connected device', () => {
    render(<NewChatModal isOpen devices={devices} preferredDeviceId="offline" onClose={vi.fn()} onChatCreated={vi.fn()} />)
    expect(screen.getByLabelText('Dispositivo de WhatsApp')).toHaveValue('')
  })
  it('uses the selected line for validation, creation, and every check of the initial text', async () => {
    const bodies: string[] = []
    const created = vi.fn()
    const closed = vi.fn()
    const fetcher = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), 'http://test.invalid')
      if (url.pathname === '/api/contacts/check-whatsapp') {
        expect(JSON.parse(String(init?.body)).device_id).toBe('b')
        return response({ success: true, results: [{ is_on_whatsapp: true, phone: '51000000000', jid: 'peer@test' }] })
      }
      if (url.pathname.includes('/resolve-whatsapp/')) {
        expect(url.searchParams.get('device_id')).toBe('b')
        return response({ success: true, devices })
      }
      if (url.pathname === '/api/chats/new') {
        expect(JSON.parse(String(init?.body))).toEqual({ phone: '51000000000', device_id: 'b' })
        return response({ success: true, chat: { id: 'chat-b', jid: 'peer@test', device_id: 'b' } })
      }
      if (url.pathname === '/api/messages/send') {
        bodies.push(String(init?.body))
        if (bodies.length === 1) return response({ success: false, code: 'send_outcome_pending' }, 409)
        return response({ success: true, message: { id: 'stored', message_id: 'wa', is_from_me: true, status: 'sent', chat_id: 'chat-b', device_id: 'b' } })
      }
      return response({ success: true, contacts: [] })
    })
    vi.stubGlobal('fetch', fetcher)
    render(<NewChatModal isOpen devices={devices} preferredDeviceId="b" onClose={closed} onChatCreated={created} />)
    expect(screen.getByLabelText('Dispositivo de WhatsApp')).toHaveValue('b')
    fireEvent.click(screen.getByRole('tab', { name: 'Número' }))
    fireEvent.change(screen.getByPlaceholderText('999 888 777'), { target: { value: '000000000' } })
    fireEvent.click(screen.getByRole('button', { name: 'Validar número' }))
    await waitFor(() => expect(fetcher.mock.calls.some(([url]) => String(url).includes('/resolve-whatsapp/'))).toBe(true))
    fireEvent.change(screen.getByPlaceholderText('Escribe un mensaje de bienvenida…'), { target: { value: 'Prueba' } })
    fireEvent.submit(screen.getByPlaceholderText('Escribe un mensaje de bienvenida…').closest('form')!)
    fireEvent.click(await screen.findByRole('button', { name: 'Comprobar envío' }))
    await waitFor(() => expect(closed).toHaveBeenCalledOnce())
    expect(created).toHaveBeenCalledWith('chat-b', 'b')
    expect(bodies).toHaveLength(2)
    expect(bodies[0]).toBe(bodies[1])
    expect(JSON.parse(bodies[0])).toMatchObject({ chat_id: 'chat-b', device_id: 'b', client_operation_id: expect.any(String), body: 'Prueba' })
  })
})
