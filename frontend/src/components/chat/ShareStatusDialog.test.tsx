import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import type { Chat, Device, Message } from '@/types/chat'
import ShareStatusDialog, { statusDraftCurrent, statusShareForm } from './ShareStatusDialog'

const chat = { id: 'source', jid: '111@s.whatsapp.net', device_id: 'device', account_id: 'account', binding_revision: 4, binding_state: 'verified_continuity', canonical_chat_id: 'source' } as Chat
const device: Device = { id: 'device', status: 'connected', name: 'Línea principal', phone: '000001', runtime_capabilities: { can_publish_status: true, can_start_chat: true, can_check_whatsapp: true, can_send_sticker: true, can_send_animated_sticker: true, can_send_reaction: true, can_sync_own_status: true } }
const source = { id: 'id', account_id: 'account', chat_id: 'source', device_id: 'device', body: 'Mensaje original', message_type: 'text', status: 'sent', forwarding: { state: 'not_forwarded', score: 0 } } as Message
const draft = () => ({ message: source, actor: { scope: getAuthScope(), sessionScope: 'session', accountId: 'account', userId: 'user' }, revision: 4, phone: '000001' })
afterEach(() => { cleanup(); completeAuthIdentityChange() })

describe('compartir en mi estado', () => {
  it('exige la misma línea, el remitente vigente y el original sin restricciones', () => {
    const data = draft()
    expect(statusDraftCurrent(data, device, chat, source)).toBe(true)
    for (const changed of [{ account_id: 'other' }, { device_id: 'other' }, { binding_revision: 5 }]) {
      expect(statusDraftCurrent(data, device, { ...chat, ...changed }, source)).toBe(false)
    }
    for (const changed of [{ is_revoked: true }, { body: 'Otro' }, { is_view_once: true }, { forwarding: undefined }, { device_id: undefined }]) {
      expect(statusDraftCurrent(data, device, chat, { ...source, ...changed })).toBe(false)
    }
    expect(statusDraftCurrent(data, { ...device, phone: '000002' }, chat, source)).toBe(false)
    expect(statusDraftCurrent(data, { ...device, runtime_capabilities: undefined }, chat, source)).toBe(false)
  })
  it('envía referencias, sin subir otra copia del archivo', () => {
    const data = { ...draft(), message: { ...source, message_type: 'video', media_url: '/api/media/file/account/qa.mp4' } }
    const form = statusShareForm(data, 'one', 'Comentario', '#047857')
    expect(form.get('source_media')).toBe(data.message.media_url)
    expect(form.get('caption')).toBe('Comentario')
    expect(form.has('media')).toBe(false)
    expect(form.get('source_body')).toBe(source.body)
    expect(form.get('operation_id')).toBe('one')
  })
  it('solo publica al confirmar, una vez y con el texto revisado', async () => {
    const request = vi.fn().mockResolvedValue(new Response(JSON.stringify({ success: true, status: { status: 'sent', device_id: device.id } })))
    render(<ShareStatusDialog draft={draft()} {...{ device, chat, request }} onClose={vi.fn()} />)
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Revisado' } })
    expect(request).not.toHaveBeenCalled()
    const button = screen.getByText('Publicar')
    fireEvent.click(button)
    fireEvent.click(button)
    await screen.findByText('Estado publicado')
    expect(request).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[0][1].headers['X-Chat-Session-Scope']).toBe('session')
    expect(request.mock.calls[0][1].body.get('text')).toBe('Revisado')
  })
  it('cancelar y cambiar de sesión no publican', () => {
    const onClose = vi.fn(), request = vi.fn()
    render(<ShareStatusDialog draft={draft()} {...{ device, chat, request, onClose }} />)
    beginAuthIdentityChange()
    fireEvent.click(screen.getByText('Publicar'))
    fireEvent.click(screen.getByText('Cancelar'))
    expect(onClose).toHaveBeenCalledOnce()
    expect(request).not.toHaveBeenCalled()
  })
  it('no ofrece reenviar tras un resultado incierto', async () => {
    const request = vi.fn().mockRejectedValue(new Error('offline'))
    render(<ShareStatusDialog draft={draft()} {...{ device, chat, request }} onClose={vi.fn()} />)
    fireEvent.click(screen.getByText('Publicar'))
    await screen.findByText(/Comprueba|Revisa Mis estados/)
    expect(screen.queryByText('Publicar')).toBeNull()
    expect(request).toHaveBeenCalledOnce()
  })
  it('no corta sin aviso un video que supera el minuto', () => {
    const data = { ...draft(), message: { ...source, message_type: 'video', media_url: '/api/media/file/account/qa.mp4' } }
    const request = vi.fn()
    render(<ShareStatusDialog draft={data} {...{ device, chat, request }} onClose={vi.fn()} />)
    const video = screen.getByLabelText('Video de mi estado')
    Object.defineProperty(video, 'duration', { value: 61 })
    fireEvent.loadedMetadata(video)
    expect(screen.getByText(/60 segundos/)).toBeTruthy()
    fireEvent.click(screen.getByText('Publicar'))
    expect(request).not.toHaveBeenCalled()
  })
})
