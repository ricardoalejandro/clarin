import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { WhatsAppUsernameSearch } from './WhatsAppUsernameSearch'
import { matchLoadedChats } from './useChatListSearch'
import type { Chat } from '@/types/chat'

const line = { id: 'a', status: 'connected', name: 'Pruebas', runtime_capabilities: {can_start_chat: true, can_check_whatsapp: true} }
const request = vi.fn()
const onOpen = vi.fn()
const lookup = (query: string) => <WhatsAppUsernameSearch query={query} devices={[line]} onOpen={onOpen} />
const tick = (ms: number) => act(async () => { await vi.advanceTimersByTimeAsync(ms) })
const ok = (data: object) => Response.json({ success: true, ...data })

describe('independent WhatsApp username search', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.stubGlobal('fetch', request) })
  afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.resetAllMocks(); vi.useRealTimers() })
  it('never sends names, messages, email addresses, numbers or incomplete usernames to WhatsApp', async () => {
    const view = render(lookup('Clara'))
    for (const term of ['Contacto', '987654321', 'hola amigos', 'alguien@correo.com', '@', '@xy', '@solo..puntos', '@111111']) {
      view.rerender(lookup(term))
      await tick(600)
    }
    expect(request).not.toHaveBeenCalled()
    const rows = [{ id: 'contact', jid: '125555111@lid', name: 'Taller', whatsapp_username: 'Nombre.123' } as Chat, { id: 'chat', jid: '125555112@lid', name: 'Nombre 123' } as Chat]
    expect(matchLoadedChats(rows,'@Nombre.123')).toHaveLength(2)
    expect(matchLoadedChats(rows,'Nombre.123')).toEqual([rows[1]])
  })
  it('debounces and cancels stale lookups, and requires an explicit click to open', async () => {
    request.mockImplementationOnce(() => new Promise(() => {})).mockResolvedValueOnce(ok({ proof: 'ok', expires: 100 }))
      .mockResolvedValueOnce(ok({ chat_id: 'new-chat' }))
    const view = render(lookup('@usuario_1'))
    await tick(499)
    expect(request).not.toHaveBeenCalled()
    await tick(1)
    const oldSignal = request.mock.calls[0][1].signal
    view.rerender(lookup('@usuario_12'))
    expect(oldSignal.aborted).toBe(true)
    await tick(500)
    expect(request).toHaveBeenCalledTimes(2)
    expect(onOpen).not.toHaveBeenCalled()
    await act(async () => { fireEvent.click(screen.getByRole('button', {name: /Abrir chat/})) })
    expect(request.mock.calls[2][0]).toBe('/api/chats/username/open')
    expect(JSON.parse(request.mock.calls[2][1].body)).toEqual({ username: '@usuario_12', device_id: 'a', proof: 'ok', expires: 100 })
    expect(onOpen).toHaveBeenCalledWith('new-chat', 'a')
  })
  it('only queries an explicitly chosen Web line, never Cloud or disconnected devices', async () => {
    request.mockResolvedValueOnce(Response.json({code: 'username_key', error: 'Clave requerida'}, {status:422}))
    render(<WhatsAppUsernameSearch query="@usuario" devices={[line, {...line,id:'b',name:'Segunda'}, {...line,id:'c',provider:'whatsapp_cloud_api'}, {...line,id:'d',status:'disconnected'}]} onOpen={onOpen} />)
    await tick(700)
    expect(request).not.toHaveBeenCalled()
    expect(screen.getAllByRole('button')).toHaveLength(2)
    fireEvent.click(screen.getByRole('button',{name:'Segunda'}))
    await tick(500)
    expect(JSON.parse(request.mock.calls[0][1].body).device_id).toBe('b')
    expect(screen.getByLabelText('Clave de contacto').getAttribute('type')).toBe('password')
  })
  it('uses the transient key only on the selected line and requires explicit confirmation', async () => {
    request.mockResolvedValueOnce(Response.json({code: 'username_key', error: 'Es posible que necesites una clave.'}, {status:422}))
      .mockResolvedValueOnce(ok({ proof: 'proof', expires: 120 }))
      .mockResolvedValueOnce(ok({ chat_id: 'chat' }))
    render(<WhatsAppUsernameSearch query="@usuario" devices={[line]} contactId="contact" onOpen={onOpen} />)
    await tick(0)
    const field = screen.getByLabelText('Clave de contacto')
    fireEvent.change(field, { target: { value: '123' } })
    fireEvent.click(screen.getByRole('button', { name: 'Validar' }))
    expect(screen.getByText(/Revisa el formato/)).toBeVisible()
    expect(request).toHaveBeenCalledOnce()
    fireEvent.change(field, { target: { value: 'pru123' } })
    await act(async () => { fireEvent.keyDown(field, { key: 'Enter' }) })
    expect(request).toHaveBeenCalledTimes(2)
    expect(onOpen).not.toHaveBeenCalled()
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: /Vincular y abrir/ })) })
    expect(onOpen).toHaveBeenCalledWith('chat', 'a')
    for (const [url, init] of request.mock.calls.slice(1)) {
      expect(url).not.toContain('PRU123')
      expect(JSON.parse(init.body)).toMatchObject({ username: '@usuario', contact_id: 'contact', device_id: 'a', key: 'PRU123' })
    }
    expect(field).toHaveValue('')
    expect(JSON.stringify(localStorage)).not.toContain('PRU123')
  })

  it('clears a key and pending request when the selected line changes', async () => {
    request.mockResolvedValueOnce(Response.json({code: 'username_key', error: 'Clave'}, {status:422}))
      .mockImplementationOnce(() => new Promise(() => {}))
      .mockResolvedValueOnce(ok({proof: 'other', expires: 100}))
    render(<WhatsAppUsernameSearch query="@usuario" devices={[line, {...line,id:'b',name:'Otra'}]} contactId="contact" onOpen={onOpen} />)
    fireEvent.click(screen.getByRole('button', {name: line.name}))
    await tick(0)
    fireEvent.change(screen.getByLabelText('Clave de contacto'), {target: {value: '0137'}})
    fireEvent.click(screen.getByRole('button', {name: 'Validar'}))
    fireEvent.click(screen.getByRole('button', {name: 'Otra'}))
    await tick(0)
    expect(request.mock.calls[1][1].signal.aborted).toBe(true)
    expect(JSON.parse(request.mock.calls[2][1].body)).not.toHaveProperty('key')
    expect(screen.queryByLabelText('Clave de contacto')).toBeNull()
  })
})
