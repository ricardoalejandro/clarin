import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ChatInboxSession } from './chatInboxSession'
import { AudioSender, ChatSenders, GroupAuthor } from './ChatSender'
import { MediaAlbum } from './MediaAlbum'
import { conversationRows } from './mediaAlbums'
import MessageBubble from './MessageBubble'
import type { Chat, Message } from '@/types/chat'

vi.mock('./useChatMedia', () => ({ useChatMedia: () => ({ src: '/fixture' }) }))

afterEach(cleanup)
const group: Chat = {
  id: 'chat', account_id: 'a', device_id: 'device', name: 'Equipo', kind: 'group', jid: '1@g.us',
  last_message: '', last_message_at: '', unread_count: 0, is_archived: false, is_pinned: false,
  group: { subject: 'Equipo', membership_status: 'member', can_send: true, announce: false, participant_count: 50, avatar_url: '/group.jpg' },
}
function incoming(n: number): Message {
  return {
    id: 'm' + n, message_id: 'w' + n, chat_id: 'chat', device_id: 'device', account_id: 'a', message_type: 'text',
    from_name: 'Ana', from_jid: (n + 100) + '@lid', is_from_me: false, is_read: true, status: 'delivered', timestamp: '2026-10-11T15:00:00Z', body: 'Hola',
  }
}

const owner = { id: 'operator', account_id: 'a' }
function authors(rows: Message[]) {
  return <ChatSenders chat={group} rows={rows}>
    {rows.map(row => <GroupAuthor key={row.id} message={row} />)}
  </ChatSenders>
}

function contrastWithWhite(color: string) {
  const [r, g, b] = color.match(/\d+/g)!.map(Number).map(c => c / 255)
    .map(c => c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)
  return 1.05 / (0.2126 * r + 0.7152 * g + 0.0722 * b + 0.05)
}

describe('Sender identity on the chat canvas', () => {
  it('labels only explicit private WhatsApp authors without changing the message side', () => {
    const sender = { origin: 'whatsapp_external', name: 'Agente de WhatsApp' }
    const row = { ...incoming(1), sender }
    const { container, rerender } = render(<MessageBubble message={row} />)
    expect(screen.queryByText('Agente de WhatsApp')).toBeNull()
    rerender(<MessageBubble message={{ ...row, is_from_me: true, sender: { ...sender, whatsapp_author: 'agent' } }} />)
    expect(screen.getByText('Agente de WhatsApp')).toHaveAttribute('data-whatsapp-ignore', 'true')
    expect(container.firstElementChild).toHaveClass('justify-end')
    const uncertain: Message = { ...row, sender: { ...sender, whatsapp_author: 'unverified' } }
    rerender(<MessageBubble message={uncertain} groupedWithPrevious contactName="Ana CRM" />)
    expect(screen.getByText('Autor sin confirmar')).toBeInTheDocument()
    expect(screen.queryByText(/Ana/)).toBeNull()
    expect(container.firstElementChild).toHaveClass('justify-start')
    rerender(<MessageBubble message={uncertain} isGroup />)
    expect(screen.getByText('Ana')).toBeInTheDocument()
    expect(screen.queryByText('Autor sin confirmar')).toBeNull()
  })

  it('keeps private album labels scoped to photos with the same authorship', () => {
    const photo: Message = { ...incoming(1), body: '', message_type: 'image', media_url: '/api/media/file/synthetic/1', sender: { origin: 'history' } }
    const uncertain: Message = { ...photo, id: 'm2', message_id: 'w2', sender: { origin: 'history', whatsapp_author: 'unverified' } }
    const rows = [photo, uncertain, { ...uncertain, id: 'm3', message_id: 'w3' }]
    expect(conversationRows(rows).map(row => row.index)).toEqual([0, 1])
    expect(conversationRows(rows, true)).toHaveLength(1)
    const { rerender } = render(<MediaAlbum items={rows.slice(1)} onOpen={vi.fn()} />)
    expect(screen.getByText('Autor sin confirmar')).toBeInTheDocument()
    rerender(<MediaAlbum items={rows} isGroup onOpen={vi.fn()} />)
    expect(screen.queryByText('Autor sin confirmar')).toBeNull()
  })

  it('opens the same authorized profile from the sender name and both avatars, without opening the message', () => {
    const open = vi.fn()
    const select = vi.fn()
    const row = { ...incoming(1), from_jid: '101:2@lid' }
    const view = (message: Message, chat: Chat = group) => <ChatInboxSession.Provider value={owner}>
      <ChatSenders chat={chat} rows={[message]} onOpenSender={open}>
        <div onClick={select}><MessageBubble message={message} isGroup /><AudioSender message={message} /></div>
      </ChatSenders>
    </ChatInboxSession.Provider>
    const { rerender } = render(view(row))
    const buttons = () => screen.queryAllByRole('button', { name: 'Ver perfil de Ana' })
    expect(buttons()).toHaveLength(3)
    for (const button of buttons()) {
      fireEvent.click(button)
      expect(open).toHaveBeenLastCalledWith(expect.objectContaining({
        button, chatId: group.id, accountId: group.account_id, deviceId: group.device_id, jid: '101@lid',
      }))
    }
    expect(open).toHaveBeenCalledTimes(3)
    expect(select).not.toHaveBeenCalled()
    for (const change of [{ is_from_me: true }, { is_revoked: true }, { account_id: 'another' },
      { chat_id: 'another' }, { device_id: 'another' }, { from_jid: '123@g.us' }, { from_jid: '0@lid' }]) {
      rerender(view({ ...row, ...change }))
      expect(buttons()).toHaveLength(0)
    }
    rerender(view(row, { ...group, binding_state: 'conflict' }))
    expect(buttons()).toHaveLength(0)
    rerender(view(row, { ...group, account_id: 'another' }))
    expect(buttons()).toHaveLength(0)
  })

  it('distinguishes ten participants with the same display name, preserving contrast and colors during pagination and search', () => {
    const rows = Array.from({ length: 10 }, (_, i) => incoming(i * 11))
    const { container, rerender } = render(authors(rows))
    const colors = () => Array.from(container.querySelectorAll<HTMLElement>('[data-chat-author]'), node => node.style.color)
    const before = colors()
    expect(new Set(before).size).toBe(10)
    for (const tone of before) expect(contrastWithWhite(tone)).toBeGreaterThanOrEqual(4.5)
    rerender(authors([incoming(145), ...rows]))
    expect(colors().slice(1)).toEqual(before)
    rerender(authors([{ ...rows[7], from_name: 'Otro nombre' }]))
    expect(colors()).toEqual([before[7]])
  })

  it('reserves the same gutter without repeating the author for consecutive messages or photo albums', () => {
    const first = incoming(1)
    const photo = { ...incoming(1), message_type: 'image', media_url: '/media' }
    const gallery = (continued: boolean) => <ChatSenders chat={group} rows={[first, photo]}>
      <MessageBubble message={first} isGroup />
      <MessageBubble message={first} isGroup groupedWithPrevious />
      <MediaAlbum items={[photo, { ...photo, id: 'm2' }]} isGroup continued={continued} onOpen={vi.fn()} />
    </ChatSenders>
    const { container, rerender } = render(gallery(true))
    expect(screen.getAllByText('Ana')).toHaveLength(1)
    expect(container.querySelectorAll('[data-sender-avatar="row"]')).toHaveLength(1)
    rerender(gallery(false))
    expect(container.querySelectorAll('[data-sender-avatar="row"]')).toHaveLength(2)
    const names = screen.getAllByText('Ana')
    expect(names[0].style.color).toBe(names[1].style.color)
  })

  it('omits sender labels and gutters on individual images and albums while keeping their captions', () => {
    const photo = { ...incoming(1), message_type: 'image', media_url: '/photo', body: 'Foto de hoy' }
    const items = [photo, { ...photo, id: 'next' }]
    const { container } = render(<>
      <MessageBubble message={photo} contactName="Ana CRM" />
      <MediaAlbum items={items} author="Ana CRM" onOpen={vi.fn()} />
      <MediaAlbum items={items} onOpen={vi.fn()} />
    </>)
    expect(screen.queryByText(/Ana/)).toBeNull()
    expect(container.querySelector('[data-sender-avatar]')).toBeNull()
    expect(screen.getAllByText('Foto de hoy')).toHaveLength(3)
  })

  it('never substitutes a group photo, another line, or the recipient for a voice note sender', () => {
    const voice = { ...incoming(1), message_type: 'audio', media_url: '/voice', audio_ptt: true }
    const show = (chat: Chat, row: Message) => <ChatInboxSession.Provider value={owner}>
      <ChatSenders chat={chat} rows={[row]}><AudioSender message={row} /></ChatSenders>
    </ChatInboxSession.Provider>
    const dm: Chat = { ...group, kind: 'direct', jid: '100@s.whatsapp.net', group: null, contact_avatar_url: '/ana.jpg', name: 'Ana' }
    const { container, rerender } = render(show(group, voice))
    const img = () => container.querySelector('img')
    expect(img()).toBeNull()
    rerender(show(dm, { ...voice, account_id: 'another' }))
    expect(img()).toBeNull()
    rerender(show(dm, { ...voice, device_id: 'another' }))
    expect(img()).toBeNull()
    rerender(show(dm, { ...voice, is_from_me: true }))
    expect(img()).toBeNull()
    expect(container).not.toHaveTextContent('A')
    rerender(show(dm, { ...voice, sender: { origin: 'history', whatsapp_author: 'unverified' } }))
    expect(img()).toBeNull()
    expect(container).not.toHaveTextContent('A')
    rerender(show(dm, voice))
    expect(img()).toHaveAttribute('src', '/ana.jpg')
    fireEvent.error(img()!)
    expect(img()).toBeNull()
    expect(container).toHaveTextContent('A')
  })
})
