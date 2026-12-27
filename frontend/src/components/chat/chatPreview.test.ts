import { describe, expect, it } from 'vitest'
import type { Chat } from '@/types/chat'
import { chatPreview, chatPreviewFromMessage } from '@/utils/chatGroups'

const chat: Chat = {
  id: 'chat', jid: '7101@lid', name: 'Prueba', last_message: '',
  last_message_at: '2026-12-27T09:00:00Z', unread_count: 0,
}

describe('inbox previews', () => {
  it.each([
    ['image', '📷 Imagen'], ['sticker', 'Sticker'], ['video', '🎥 Video'], ['gif', 'GIF'],
    ['audio', '🎵 Audio'], ['document', '📄 Documento'], ['file', '📄 Documento'],
    ['contact', '👤 Contacto'], ['location', '📍 Ubicación'], ['poll', '📊 Encuesta'],
    ['reaction', 'Reacción'], ['unknown', 'Nuevo mensaje'],
  ])('uses the same %s label before and after a reload', (type, expected) => {
    expect(chatPreviewFromMessage({ message_type: type, body: '  ' })).toBe(expected)
    expect(chatPreview({ ...chat, last_message_type: type })).toBe(expected)
  })

  it('only says Sin mensajes when no content or activity exists', () => {
    expect(chatPreview({ ...chat, last_message_at: '' })).toBe('Sin mensajes')
    expect(chatPreview(chat)).toBe('Nuevo mensaje')
    expect(chatPreview({ ...chat, last_message_at: '', last_message_type: 'image' })).toBe('📷 Imagen')
    expect(chatPreview({ ...chat, last_message: '[image]', last_message_type: 'text' })).toBe('[image]')
    expect(chatPreviewFromMessage({ media_type: 'sticker' })).toBe('Sticker')
    expect(chatPreviewFromMessage({ media_mimetype: 'image/jpeg' })).toBe('📷 Imagen')
    expect(chatPreviewFromMessage({ message_type: 'unknown', media_mimetype: 'application/pdf' })).toBe('📄 Documento')
    expect(chatPreviewFromMessage({ message_type: 'text', media_mimetype: 'image/gif' })).toBe('GIF')
  })

  it('preserves captions and attributes only group previews', () => {
    const group = { ...chat, jid: '1234@g.us', last_message_from_name: 'María', last_message_type: 'image' }
    expect(chatPreview(group)).toBe('María: 📷 Imagen')
    expect(chatPreview({ ...group, last_message_from_me: true })).toBe('Tú: 📷 Imagen')
    expect(chatPreview({ ...group, last_message: 'Mi foto' })).toBe('María: Mi foto')
    expect(chatPreview({ ...group, jid: chat.jid })).toBe('📷 Imagen')
    expect(chatPreviewFromMessage({ message_type: 'image', body: 'Mi foto' })).toBe('Mi foto')
  })

  it('keeps sensitive content out of copy and distinguishes voice notes from ordinary audio', () => {
    const media = { body: 'Privado', media_filename: 'privado.pdf', media_url: 'private' }
    expect(chatPreviewFromMessage({ ...media, is_revoked: true })).toBe('Mensaje eliminado')
    expect(chatPreviewFromMessage({ ...media, is_view_once: true, message_type: 'image' })).toBe('📷 Imagen')
    expect(chatPreviewFromMessage({ ...media, is_view_once: true, message_type: 'audio', audio_ptt: true })).toBe('🎙️ Nota de voz')
    expect(chatPreview({ ...chat, last_message_type: 'voice' })).toBe('🎙️ Nota de voz')
    expect(chatPreview({ ...chat, last_message_type: 'revoked' })).toBe('Mensaje eliminado')
  })
})
