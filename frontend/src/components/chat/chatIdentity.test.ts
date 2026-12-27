import { describe, expect, it } from 'vitest'
import { formatPhone, getChatDisplayName, getReplyAuthor, isPendingChatIdentity, reconcileChatIdentity } from '@/utils/chat'
import type { Chat } from '@/types/chat'

const chat = (id: string, jid: string, overrides: Partial<Chat> = {}): Chat => ({
  id,
  jid,
  name: '',
  last_message: '',
  last_message_at: '2026-08-15T15:00:00Z',
  unread_count: 0,
  ...overrides,
})

describe('reply preview author', () => {
  it('prefers a manual name in private chats and preserves ordinary sender fallbacks', () => {
    const direct = chat('direct', '123@s.whatsapp.net', { contact_custom_name: ' Ana CRM ', name: 'Perfil' })
    const message = { is_from_me: false, from_name: 'Ana WhatsApp' }
    expect(getReplyAuthor(direct, message)).toBe('Ana CRM')
    expect(getReplyAuthor({ ...direct, contact_custom_name: '' }, message)).toBe('Ana WhatsApp')
    expect(getReplyAuthor({ ...direct, contact_custom_name: '' }, { is_from_me: false })).toBe('Perfil')
    expect(getReplyAuthor(direct, { ...message, is_from_me: true })).toBe('ti')
    expect(getReplyAuthor({ ...direct, jid: '123@g.us' }, message)).toBe('Ana WhatsApp')
  })

  it('does not attribute flagged messages to the customer or operator', () => {
    const direct = chat('direct', '123@s.whatsapp.net', { contact_custom_name: 'Ana CRM' })
    const message = { from_name: 'Perfil', is_from_me: false, sender: { origin: 'history', whatsapp_author: 'unverified' as const } }
    expect(getReplyAuthor(direct, message)).toBe('Autor sin confirmar')
    expect(getReplyAuthor(direct, { ...message, is_from_me: true, sender: { origin: 'whatsapp_external', whatsapp_author: 'agent' } })).toBe('Agente de WhatsApp')
    expect(getReplyAuthor({ ...direct, jid: '123@g.us' }, message)).toBe('Perfil')
  })
})

describe('pending WhatsApp chat identity', () => {
  it('keeps an unrelated identity event out of a filtered device inbox', () => {
    const selected = [chat('selected', 'a@lid', { device_id: 'a' })]
    const event = { source_chat_id: 'before', canonical_chat: chat('after', 'b@lid', { device_id: 'b' }) }
    expect(reconcileChatIdentity(selected, event)).toBe(selected)
  })
  it('never renders LID digits as a phone or fallback name', () => {
    const pending = chat('lid-chat', '65657383165996@lid', { identity_pending: true })
    expect(isPendingChatIdentity(pending)).toBe(true)
    expect(formatPhone(pending.jid, '65657383165996')).toBe('')
    expect(getChatDisplayName(pending)).toBe('Contacto de WhatsApp')
  })

  it('keeps a useful push name while the phone identity is pending', () => {
    const pending = chat('lid-chat', '65657383165996@lid', { name: 'Torres', identity_pending: true })
    expect(getChatDisplayName(pending)).toBe('Torres')
  })

  it('atomically replaces the source row with the canonical chat snapshot', () => {
    const source = chat('lid-chat', '65657383165996@lid', { identity_pending: true, unread_count: 3 })
    const other = chat('other', '51999999999@s.whatsapp.net', { last_message_at: '2026-08-15T14:00:00Z' })
    const canonical = chat('phone-chat', '51904806007@s.whatsapp.net', {
      name: 'MARTIN TORRES',
      last_message_at: '2026-08-15T16:00:00Z',
      unread_count: 3,
      identity_pending: false,
    })
    const reconciled = reconcileChatIdentity([source, other], {
      source_chat_id: source.id,
      canonical_chat: canonical,
    })
    expect(reconciled.map(item => item.id)).toEqual(['phone-chat', 'other'])
    expect(reconciled[0]).toBe(canonical)
  })
})
