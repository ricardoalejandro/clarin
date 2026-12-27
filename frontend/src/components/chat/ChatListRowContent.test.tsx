import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { Chat } from '@/types/chat'
import ChatListRowContent from './ChatListRowContent'

const chat: Chat = {
  id: 'id', name: 'Adriana', jid: '987000001@s.whatsapp.net', device_id: 'd', device_name: 'Ventas',
  unread_count: 3, last_message: 'Hola', last_message_at: '2026-11-01T12:00:00Z', whatsapp_username: 'adriana_demo',
}

afterEach(cleanup)
describe('conversation identity and attention', () => {
  it('keeps the two-line summary and exposes a line only when required', () => {
    const { rerender } = render(<ChatListRowContent chat={chat} showLine={false}/>)
    expect(screen.getByText('Adriana')).toBeVisible()
    expect(screen.getByText('Hola')).toBeVisible()
    expect(screen.getByText('3')).toBeVisible()
    expect(screen.queryByText('Ventas')).toBeNull()
    expect(screen.queryByText('@adriana_demo')).toBeNull()
    expect(screen.queryByText('+987000001')).toBeNull()
    rerender(<ChatListRowContent chat={chat} showLine ambiguous />)
    expect(screen.getByText('Ventas')).toBeVisible()
    expect(screen.getByText('@adriana_demo')).toBeVisible()
  })
  it('shows matching identifiers while retaining the preview', () => {
    const { container, rerender } = render(<ChatListRowContent chat={chat} query="@adriana_demo" />)
    expect(container).toHaveTextContent('@adriana_demo')
    rerender(<ChatListRowContent chat={chat} query="987 000" />)
    expect(container).toHaveTextContent('+987000001')
    expect(screen.getByText('Hola')).toBeVisible()
  })
  it('recovers from broken photos and uses the new image when the URL changes', () => {
    const contact = { ...chat, name: 'Adriana Suárez', contact_avatar_url: '/photo-1' }
    const { container, rerender } = render(<ChatListRowContent chat={contact} />)
    fireEvent.error(container.querySelector('img')!)
    expect(screen.getByText('AS')).toBeVisible()
    rerender(<ChatListRowContent chat={{ ...contact, contact_avatar_url: '/photo-2' }} />)
    expect(container.querySelector('img')).toHaveAttribute('src', '/photo-2')
    expect(screen.queryByText('AS')).toBeNull()
  })
  it('never displays a LID as an identifier and keeps warnings even on a scoped line', () => {
    const privateChat = { ...chat, name: '', jid: '12345@lid', contact_phone: '12345', lead_is_blocked: true }
    const { container, rerender } = render(<ChatListRowContent chat={privateChat} showLine={false} ambiguous />)
    expect(screen.getByText('@adriana_demo')).toBeVisible()
    expect(screen.getByText('Bloqueado')).toBeVisible()
    expect(container).not.toHaveTextContent('12345')
    rerender(<ChatListRowContent chat={{ ...privateChat, whatsapp_username: '' }} query="12345" />)
    expect(screen.getByText('Identidad pendiente')).toBeVisible()
    expect(container).not.toHaveTextContent('12345')
  })
})
