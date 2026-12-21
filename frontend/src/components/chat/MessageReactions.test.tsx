import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import type { Message, Reaction } from '@/types/chat'
import { MediaAlbum } from './MediaAlbum'
import MessageBubble from './MessageBubble'
import { QuickReactionButtons } from './MessageReactions'

vi.mock('./useChatMedia', () => ({ useChatMedia: () => ({}) }))

beforeAll(() => {
  // jsdom doesn't implement browser modal focus, backdrop or Escape handling.
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) { this.open = true },
    close(this: HTMLDialogElement) { this.open = false },
  })
})
afterEach(cleanup)

const heart: Reaction = {
  id: 'r1', target_message_id: 'm', sender_jid: 'actor-1@lid', sender_name: 'Ana',
  emoji: '❤️', is_from_me: false, timestamp: '2026-01-01T10:00:00Z',
}
const own: Reaction = { ...heart, id: 'r2', sender_jid: 'line@lid', sender_name: 'Me', is_from_me: true }
const other: Reaction = { ...heart, id: 'r3', sender_jid: 'actor-2@lid', sender_name: 'Cris', emoji: '👍' }
const message: Message = {
  id: 'row', message_id: 'm', device_id: 'line', account_id: 'account', chat_id: 'chat',
  message_type: 'text', body: 'Hola', is_from_me: true, is_read: true,
  timestamp: '2026-01-01T09:00:00Z', status: 'sent', reactions: [heart, own, other],
}
const details = () => screen.getByRole('dialog', { name: 'Reacciones' })
const summary = () => screen.getByRole('button', { name: /Ver quién reaccionó con ❤️/ })

describe('Inspecting reactions is read only', () => {
  it('never emits a reaction from a summary, a double click, a filter or a participant', () => {
    const send = vi.fn()
    render(<MessageBubble message={message} isGroup contactName="Nombre del grupo" onReact={send} />)
    const trigger = summary()
    expect(trigger).toHaveAccessibleName('Ver quién reaccionó con ❤️, 2 reacciones')
    fireEvent.click(trigger)
    fireEvent.doubleClick(trigger)
    const dialog = within(details())
    expect(dialog.getAllByRole('listitem')).toHaveLength(3)
    expect(dialog.getByText('Ana')).toBeInTheDocument()
    expect(dialog.getByText('Cris')).toBeInTheDocument()
    fireEvent.click(dialog.getByText('Esta línea'))
    fireEvent.click(dialog.getByRole('button', { name: /❤️ 2/ }))
    expect(dialog.getAllByRole('listitem')).toHaveLength(2)
    expect(dialog.queryByText('Cris')).toBeNull()
    fireEvent.click(dialog.getByRole('button', { name: /Todas/ }))
    expect(dialog.getAllByRole('listitem')).toHaveLength(3)
    fireEvent.click(dialog.getByRole('button', { name: 'Cerrar reacciones' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(trigger).toHaveFocus()
    expect(send).not.toHaveBeenCalled()
  })

  it('uses the private contact even in read-only mode and never selects the message on touch', () => {
    const select = vi.fn()
    render(<MessageBubble message={{ ...message, reactions: [heart] }} contactName="Ana R." compactSelection onSelect={select} reactionUnavailableReason="Sin conexión" />)
    fireEvent.pointerDown(summary(), { pointerType: 'touch' })
    fireEvent.contextMenu(summary())
    fireEvent.click(summary())
    expect(within(details()).getByText('Ana R.')).toBeInTheDocument()
    fireEvent.pointerDown(within(details()).getByText('Ana R.'), { pointerType: 'touch' })
    fireEvent.contextMenu(within(details()).getByText('Ana R.'))
    expect(select).not.toHaveBeenCalled()
    expect(screen.queryByRole('toolbar')).toBeNull()
  })

  it('does not swallow the next reaction tap if a long press did not synthesize a click', () => {
    vi.useFakeTimers()
    try {
      const select = vi.fn()
      const send = vi.fn()
      render(<MessageBubble message={message} compactSelection onSelect={select} onReact={send} />)
      const surface = screen.getByRole('group', { name: /Mantén presionado/ })
      fireEvent.pointerDown(surface, { pointerType: 'touch' })
      act(() => vi.advanceTimersByTime(550))
      fireEvent.pointerUp(surface, { pointerType: 'touch' })
      expect(select).toHaveBeenCalledOnce()
      fireEvent.click(summary())
      expect(details()).toBeVisible()
      expect(send).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })

  it('updates an open list from canonical reactions, deduplicates actors and closes on final removal', () => {
    const { rerender } = render(<MessageBubble message={message} isGroup />)
    fireEvent.click(summary())
    fireEvent.click(within(details()).getByRole('button', { name: /👍 1/ }))
    const changed = { ...other, emoji: '❤️', timestamp: '2026-01-01T11:00:00Z' }
    rerender(<MessageBubble message={{ ...message, reactions: [changed, heart, other, heart] }} isGroup />)
    expect(within(details()).getAllByRole('listitem')).toHaveLength(2)
    expect(details()).not.toHaveTextContent('👍')
    expect(summary()).toHaveAccessibleName('Ver quién reaccionó con ❤️, 2 reacciones')
    rerender(<MessageBubble message={{ ...message, reactions: [] }} isGroup />)
    expect(screen.queryByRole('dialog')).toBeNull()
    rerender(<MessageBubble message={message} isGroup />)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('shows which photo or video received each reaction without opening the gallery', () => {
    const album = [
      { ...message, message_type: 'image', reactions: [heart, heart] },
      { ...message, id: 'row2', message_id: 'm2', message_type: 'video', reactions: [{ ...heart, id: 'r4', target_message_id: 'm2' }] },
    ]
    const open = vi.fn()
    render(<MediaAlbum items={album} author="Ana" onOpen={open} />)
    fireEvent.click(screen.getByRole('button', { name: 'Ver quién reaccionó al álbum, 2 reacciones' }))
    const rows = within(details()).getAllByRole('listitem')
    expect(rows).toHaveLength(2)
    expect(rows[0]).toHaveTextContent(/Ana.*Foto 1/)
    expect(rows[1]).toHaveTextContent(/Ana.*Video 2/)
    expect(open).not.toHaveBeenCalled()
  })

  it('never exposes raw LIDs, group names or redacted phone aliases as participants', () => {
    const reactions = [
      { ...heart, sender_jid: '12345678@lid', sender_name: '12345678@lid' },
      { ...heart, sender_jid: '23456789@lid', sender_name: '+23456789' },
      { ...heart, sender_jid: '34567890@lid', sender_name: '+51 *** 990' },
      { ...heart, sender_jid: '51999999999:4@s.whatsapp.net', sender_name: '' },
    ]
    render(<MessageBubble message={{ ...message, reactions }} isGroup contactName="Grupo" />)
    fireEvent.click(summary())
    expect(within(details()).getAllByText('Participante de WhatsApp')).toHaveLength(3)
    expect(details()).toHaveTextContent('+51999999999')
    expect(details()).not.toHaveTextContent(/@|12345678|23456789|990|Grupo/)
  })

  it('discards cross-scope rows and does not transfer the dialog between accounts, lines, chats or messages', () => {
    const valid = { ...heart, account_id: 'account', chat_id: 'chat', device_id: 'line' }
    const reactions = [valid, ...['account_id', 'chat_id', 'device_id', 'target_message_id'].map(field => ({ ...other, [field]: 'another' }))]
    const { rerender } = render(<MessageBubble message={{ ...message, reactions }} isGroup />)
    fireEvent.click(summary())
    expect(within(details()).getAllByRole('listitem')).toHaveLength(1)
    expect(details()).not.toHaveTextContent('Cris')
    for (const field of ['account_id', 'device_id', 'chat_id', 'id']) {
      rerender(<MessageBubble message={{ ...message, [field]: 'another' }} isGroup />)
      expect(screen.queryByRole('dialog')).toBeNull()
      fireEvent.click(summary())
    }
    rerender(<MessageBubble message={{ ...message, is_revoked: true }} isGroup />)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it.each(['❤️', '👏🏽'])('only the explicit reaction picker can remove %s or change it', emoji => {
    const send = vi.fn()
    const target = { ...message, reactions: [{ ...own, emoji }] }
    render(<MessageBubble message={target} onReact={send} />)
    fireEvent.click(screen.getByRole('button', { name: /Ver quién reaccionó/ }))
    fireEvent.click(within(details()).getByRole('button', { name: 'Cerrar reacciones' }))
    expect(send).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Reaccionar al mensaje' }))
    fireEvent.click(screen.getByRole('button', { name: 'Quitar reacción ' + emoji }))
    expect(send).toHaveBeenCalledExactlyOnceWith(target, emoji)
    fireEvent.click(screen.getByRole('button', { name: 'Más acciones del mensaje' }))
    fireEvent.click(screen.getByRole('menuitem', { name: 'Reaccionar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Reaccionar con 👍' }))
    expect(send).toHaveBeenLastCalledWith(target, '👍')
    expect(send).toHaveBeenCalledTimes(2)
  })

  it('preserves mobile custom emoji removal and honors unavailable capabilities', () => {
    const send = vi.fn()
    const target = { ...message, reactions: [{ ...own, emoji: '👏🏽' }] }
    const { rerender } = render(<QuickReactionButtons mobile message={target} onChoose={send} disabledReason="Sin conexión" />)
    for (const button of screen.getAllByRole('button')) {
      expect(button).toBeDisabled()
      fireEvent.click(button)
    }
    expect(send).not.toHaveBeenCalled()
    rerender(<QuickReactionButtons mobile message={target} onChoose={send} />)
    fireEvent.click(screen.getByRole('button', { name: 'Quitar reacción 👏🏽' }))
    expect(send).toHaveBeenCalledExactlyOnceWith('👏🏽')
  })
})
