'use client'

import { useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Minus, X } from 'lucide-react'
import { useOperationalOverlayPortal, useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import type { Message, Reaction } from '@/types/chat'
import { dedupeReactions, getReactionActorKey, reactionsForMessage } from '@/utils/chatReactions'
import styles from './MessageBubble.module.css'

type Props = { message: Message; contactName?: string; album?: Message[] }
type ReactionRow = Reaction & { mediaLabel?: string }

function visibleReactions(message: Message) {
  if (!message.reactions?.length) return []
  return dedupeReactions(reactionsForMessage(message)).filter(reaction => reaction.emoji?.trim())
}

function authorLabel(reaction: Reaction, { message, contactName }: Props) {
  // WhatsApp identifies the shared line, not the individual Clarín operator.
  if (reaction.is_from_me) return 'Esta línea'
  const jid = reaction.sender_jid || ''
  const isMessageAuthor = !message.is_from_me && jid && jid === message.from_jid
  const names = [contactName, reaction.sender_name, isMessageAuthor ? message.from_name : undefined]
  for (const value of names) {
    const name = value?.trim()
    if (!name || /@(lid|hosted|s\.whatsapp\.net|g\.us|c\.us)\b/i.test(name) || /^\+?[\d\s*()-]+$/.test(name)) continue
    if (name !== 'Contacto de WhatsApp' && name !== 'Participante de WhatsApp') return name
  }
  const phone = /^(\d{7,15})(?::\d+)?@s\.whatsapp\.net$/.exec(jid)
  return phone ? '+' + phone[1] : 'Participante de WhatsApp'
}

// No send callback belongs to the summary or the participants dialog.
export default function MessageReactions(props: Props) {
  const { message, album } = props
  // A person may have reacted to several items in the same album.
  const reactions = album
    ? album.flatMap((item, index) => visibleReactions(item).map(reaction => ({
        ...reaction, mediaLabel: `${item.message_type === 'video' ? 'Video' : 'Foto'} ${index + 1}`,
      })))
    : visibleReactions(message)
  const counts = new Map<string, number>()
  for (const { emoji } of reactions) counts.set(emoji, (counts.get(emoji) || 0) + 1)
  const own = reactions.find(reaction => reaction.is_from_me)?.emoji
  const [trigger, setTrigger] = useState<HTMLButtonElement | null>(null)
  if (!reactions.length) return null
  const summaries: [string, number][] = album
    ? [[Array.from(counts.keys()).slice(0, 2).join(''), reactions.length]]
    : Array.from(counts)

  return (
    <div data-chat-reactions data-whatsapp-ignore="true" className={`flex flex-wrap gap-1 ${album ? '' : 'mt-1'} ${message.is_from_me ? 'justify-end' : 'justify-start'}`}
      onContextMenu={event => event.stopPropagation()} onPointerDown={event => event.stopPropagation()}>
      {summaries.map(([emoji, count]) => (
        <button
          key={album ? 'album' : emoji}
          type="button"
          onClick={event => { event.stopPropagation(); setTrigger(event.currentTarget) }}
          aria-haspopup="dialog"
          aria-label={`Ver quién reaccionó ${album ? 'al álbum' : 'con ' + emoji}, ${count} ${count === 1 ? 'reacción' : 'reacciones'}`}
          title="Ver quién reaccionó"
          className={`${styles.reactionSummary} inline-flex items-center justify-center gap-1 rounded-full border px-1.5 text-xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-600 ${(album ? own : own === emoji)
            ? 'border-emerald-300 bg-emerald-50 hover:bg-emerald-100'
            : 'border-slate-200 bg-slate-50 hover:bg-slate-100'}`}
        >
          <span aria-hidden className="text-base leading-none">{emoji}</span>
          {count > 1 && <span className="text-slate-700">{count}</span>}
        </button>
      ))}
      {trigger && <ReactionDialog {...props} reactions={reactions} counts={counts} trigger={trigger} onClose={() => setTrigger(null)} />}
    </div>
  )
}

function ReactionDialog({ reactions, counts, trigger, onClose, ...props }: Props & {
  reactions: ReactionRow[]
  counts: Map<string, number>
  trigger: HTMLButtonElement
  onClose: () => void
}) {
  const titleId = useId()
  const portal = useOperationalOverlayPortal()
  useOperationalOverlayRegistration(true, `message-reactions:${props.message.id}`)
  const dialogRef = useRef<HTMLDialogElement>(null)
  const [filter, setFilter] = useState('')
  const activeFilter = counts.size > 1 && counts.has(filter) ? filter : ''
  const filters: [string, number][] = [['', reactions.length], ...counts]
  const visible = activeFilter ? reactions.filter(reaction => reaction.emoji === activeFilter) : reactions

  useLayoutEffect(() => {
    const dialog = dialogRef.current!
    dialog.showModal()
    return () => {
      dialog.close()
      if (trigger.isConnected) trigger.focus({ preventScroll: true })
    }
  }, [trigger])

  return createPortal(
    <dialog
      ref={dialogRef}
      data-chat-overlay="message-reactions"
      aria-labelledby={titleId}
      aria-modal="true"
      onCancel={onClose}
      onKeyDown={event => event.stopPropagation()}
      onMouseDown={event => { if (event.detail > 1) event.preventDefault() }}
      onClick={event => {
        event.stopPropagation()
        if (event.target === event.currentTarget && event.detail < 2) onClose()
      }}
      className="pointer-events-auto mx-auto mb-0 mt-auto w-full max-w-md bg-transparent p-0 backdrop:bg-slate-950/45 sm:my-auto"
    >
      <div className="flex max-h-[min(78dvh,32rem)] flex-col overflow-hidden rounded-t-3xl bg-white pb-[env(safe-area-inset-bottom)] sm:rounded-2xl">
        <div className="flex shrink-0 items-center gap-2 py-1.5 pl-5 pr-2">
          <h2 className="flex-1 text-base font-semibold text-slate-900" id={titleId}>Reacciones</h2>
          <span className="text-sm tabular-nums text-slate-500">{reactions.length}</span>
          <button type="button" onClick={onClose} aria-label="Cerrar reacciones" className="flex h-11 w-11 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600">
            <X className="h-5 w-5" aria-hidden />
          </button>
        </div>
        {counts.size > 1 && (
          <div role="group" aria-label="Filtrar reacciones" className="flex shrink-0 gap-1 overflow-x-auto px-3">
            {filters.map(([emoji, count]) => (
              <button
                key={emoji}
                type="button"
                aria-pressed={activeFilter === emoji}
                onClick={() => setFilter(emoji)}
                className="inline-flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 border-transparent px-3 text-sm font-medium text-slate-600 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-600 aria-pressed:border-emerald-600 aria-pressed:text-emerald-800"
              >
                {emoji ? <span className="text-lg">{emoji}</span> : 'Todas'} {count}
              </button>
            ))}
          </div>
        )}
        <ul key={activeFilter} tabIndex={0} aria-label="Quiénes reaccionaron" className="min-h-0 divide-y divide-slate-100 overflow-y-auto overscroll-contain border-t border-slate-100 px-5 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-600">
          {visible.map(reaction => (
            <li key={reaction.target_message_id + ':' + getReactionActorKey(reaction)} className="flex min-h-14 items-center gap-3 py-2.5">
              <div className="min-w-0 flex-1 break-words text-sm font-medium text-slate-800">
                <bdi>{authorLabel(reaction, props)}</bdi>
                {reaction.mediaLabel && <p className="text-xs text-slate-500">{reaction.mediaLabel}</p>}
              </div>
              <span className="shrink-0 text-xl">{reaction.emoji}</span>
            </li>
          ))}
        </ul>
      </div>
    </dialog>,
    portal || document.body,
  )
}

const QUICK_EMOJIS = ['👍', '❤️', '😂', '😮', '😢', '🙏']

export function QuickReactionButtons({ message, onChoose, mobile = false, disabledReason }: {
  message: Message
  onChoose: (emoji: string) => void
  mobile?: boolean
  disabledReason?: string
}) {
  const own = visibleReactions(message).find(reaction => reaction.is_from_me)?.emoji
  const custom = own && !QUICK_EMOJIS.includes(own) ? own : undefined
  const choices = custom ? [...QUICK_EMOJIS, custom] : QUICK_EMOJIS
  return choices.map(emoji => {
    const remove = emoji === own
    const extraRow = mobile && emoji === custom
    const label = remove ? `Quitar reacción ${emoji}` : `Reaccionar con ${emoji}`
    return (
      <button
        key={emoji}
        type="button"
        onClick={() => onChoose(emoji)}
        disabled={Boolean(disabledReason)}
        title={disabledReason || label}
        aria-label={disabledReason ? `No se puede reaccionar con ${emoji}: ${disabledReason}` : label}
        className={`relative shrink-0 items-center justify-center hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:cursor-not-allowed disabled:opacity-35 ${mobile ? 'flex h-11 rounded-xl' : styles.reactionOption + ' rounded-full'} ${extraRow ? 'col-span-full gap-2 text-sm font-medium text-emerald-800' : ''} ${remove ? 'bg-emerald-50 ring-1 ring-inset ring-emerald-600' : ''}`}
      >
        {extraRow && 'Quitar reacción'}
        <span aria-hidden className="text-2xl leading-none">{emoji}</span>
        {remove && !extraRow && <Minus aria-hidden className="absolute right-0 top-0 h-3.5 w-3.5 rounded-full bg-emerald-700 text-white" />}
      </button>
    )
  })
}
