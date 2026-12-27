import { memo, useState } from 'react'
import { ChevronUp, ImageOff, Images, Play } from 'lucide-react'
import type { Message } from '@/types/chat'
import { canonicalChatMediaUrl } from '@/utils/chatMediaUrl'
import { forwardingLabel } from './messageForwarding'
import { useChatMedia } from './useChatMedia'
import { useMediaActivation } from './ChatMessageMedia'
import MessageReactions from './MessageReactions'
import { GroupAuthor, GroupSenderGutter, PrivateWhatsAppAuthor } from './ChatSender'
import styles from './MessageBubble.module.css'

type AlbumProps = {
  items: Message[]
  isGroup?: boolean
  continued?: boolean
  author?: string
  focused?: Message
  onOpen: (id: string) => void
  onCollapse?: () => void
}

function Tile({ item, index, count, focused, active, onOpen }: {
  item: Message
  index: number
  count: number
  focused: boolean
  active: boolean
  onOpen: (id: string) => void
}) {
  const video = item.message_type === 'video'
  const overflow = index === 3 && count > 4
  const { src, issue } = useChatMedia(canonicalChatMediaUrl(item.media_url), video ? 'video' : 'thumb', active, item.id, item.media_size, item.message_id)
  const [failed, setFailed] = useState(false)
  return (
    <button type="button" onClick={() => onOpen(item.id)}
      aria-label={overflow ? `Ver ${count - 3} archivos más, desde el 4 de ${count}` : `Abrir ${video ? 'video' : 'foto'} ${index + 1} de ${count}`}
      className={`relative flex min-h-0 min-w-0 items-center justify-center overflow-hidden bg-slate-200 focus-visible:z-10 focus-visible:outline focus-visible:-outline-offset-4 focus-visible:outline-emerald-500 ${count === 3 && index === 0 ? 'row-span-2' : ''}`}>
      {failed || issue ? <ImageOff className="h-6 w-6 text-slate-500" aria-hidden /> : active && src && (
        video ? <><video className="absolute inset-0 h-full w-full object-cover" src={src} muted playsInline preload="metadata" onError={() => setFailed(true)} aria-hidden /><Play className="relative h-9 w-9 rounded-full bg-black/60 p-2 text-white" aria-hidden /></>
          : <img src={src} alt="" className="absolute inset-0 h-full w-full object-cover" decoding="async" loading="lazy" onError={() => setFailed(true)} />
      )}
      {overflow && <span className="absolute inset-0 flex items-center justify-center bg-black/55 text-3xl font-medium text-white" aria-hidden>+{count - 3}</span>}
      {focused && <span className="pointer-events-none absolute inset-0 ring-4 ring-inset ring-amber-400" />}
    </button>
  )
}

export const MediaAlbum = memo(function MediaAlbum({ items, author, isGroup, continued, focused, onOpen, onCollapse }: AlbumProps) {
  const [containerRef, active] = useMediaActivation(false, false)
  const first = items[0]
  const label = items.some(item => item.message_type === 'video') ? 'archivos' : 'fotos'
  const forwarded = forwardingLabel(first.forwarding)
  const hasReactions = items.some(item => item.reactions?.length)
  const caption = items.find(item => item.body?.trim())?.body
  const last = items[items.length - 1]
  return (
    <div className={`${styles.messageContainer} ${first.is_from_me ? 'justify-end' : 'justify-start'}`} data-chat-direction={first.is_from_me ? 'out' : 'in'} data-sender-gutter={isGroup && !first.is_from_me || undefined}>
      {isGroup && !first.is_from_me && <GroupSenderGutter message={first} continued={continued} />}
      <div ref={containerRef} role="group" aria-label={`Álbum de ${items.length} ${label}`}
        data-tail={!continued || undefined}
        className={`${styles.messageWrapper} ${styles.bubble} ${styles.visual} w-[330px]`}>
        {!isGroup && <PrivateWhatsAppAuthor message={first} className="px-2 pb-1" />}
        {isGroup && !first.is_from_me && !continued && <GroupAuthor message={first} className="px-2 pb-1" />}
        {forwarded && <p className="px-2 pb-1 text-xs italic text-slate-600">{forwarded}</p>}
        <div className={`grid grid-cols-2 gap-0.5 overflow-hidden rounded-lg ${items.length === 2 ? 'aspect-[2/1]' : 'aspect-square grid-rows-2'}`}>
          {items.slice(0, 4).map((item, index) => <Tile key={item.id + item.media_url} item={item} index={index} count={items.length} focused={focused?.id === item.id} active={active} onOpen={onOpen} />)}
        </div>
        {caption && !focused && <p className="line-clamp-2 whitespace-pre-wrap break-words px-2 pt-1 text-sm text-slate-900">{caption}</p>}
        <div className="flex flex-wrap items-center justify-between gap-1 text-xs">
          <button type="button" onClick={() => onOpen(focused?.id ?? first.id)} className="inline-flex min-h-11 items-center gap-1.5 rounded-lg px-2 font-medium text-emerald-800 hover:bg-emerald-100 focus-visible:ring-2 focus-visible:ring-emerald-600">
            <Images className="h-4 w-4" aria-hidden />{items.length} {label}
          </button>
          {hasReactions && (
            <MessageReactions
              key={[first.account_id, first.chat_id, first.device_id, first.id].join(':')}
              message={first}
              album={items}
              contactName={author}
            />
          )}
          <time className={`${styles.stamp} pr-1`} dateTime={last.timestamp}>{new Date(last.timestamp).toLocaleTimeString('es', { hour: '2-digit', minute: '2-digit' })}</time>
        </div>
        {onCollapse && <button type="button" onClick={onCollapse} className="inline-flex min-h-11 items-center gap-1 rounded-lg px-2 text-xs font-medium text-emerald-800 hover:bg-emerald-100"><ChevronUp className="h-4 w-4" aria-hidden />Ocultar mensaje</button>}
      </div>
    </div>
  )
})
