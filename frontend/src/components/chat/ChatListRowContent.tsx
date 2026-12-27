import { whatsappUsername } from '@/lib/whatsappUsername'
import { useChatTyping } from './chatTyping'
import { SearchHighlight } from './chatSearchText'
import { memo } from 'react'
import { statusRing, type ContactStatus } from './contactStatuses'
import { AlertTriangle, Pin, ShieldBan, Users } from 'lucide-react'
import type { Chat } from '@/types/chat'
import { formatPhone, getChatDisplayName, isPendingChatIdentity } from '@/utils/chat'
import { chatAvatar, chatPreview, isGroupChat } from '@/utils/chatGroups'
import { formatTime } from '@/utils/format'

// Selection, focus and menus belong to the row. Keep unchanged names, images
// and previews mounted while typing, navigating or reconciling another chat.
interface RowProps {
  chat: Chat
  query?: string
  statuses?: ContactStatus[]
  onOpenStatuses?: (chat: Chat) => void
}

export default memo(function ChatListRowContent({ chat, query, statuses, onOpenStatuses }: RowProps) {
  const writing = useChatTyping(chat)
  const name = getChatDisplayName(chat)
  const username = whatsappUsername(chat)
  const avatar = chatAvatar(chat)
  const phone = formatPhone(chat.jid, chat.contact_phone)
  const unread = chat.unread_count > 0
  const showStatuses = !!statuses?.length && !!onOpenStatuses
  const unseen = statuses?.filter(item => !item.viewed).length || 0
  const unreadBadge = unread && (
    <span className={`${showStatuses ? 'shrink-0' : 'absolute -right-1 -top-1'} flex h-5 min-w-5 items-center justify-center rounded-full bg-emerald-600 px-1 text-[11px] font-bold tabular-nums text-white ring-2 ring-white`}>
      {chat.unread_count}
    </span>
  )
  return <>
    <div className="relative shrink-0" key={avatar}>
      {avatar && <img src={avatar} alt="" className="h-10 w-10 rounded-full object-cover ring-1 ring-slate-200" onError={event => {
        event.currentTarget.hidden = true
        event.currentTarget.nextElementSibling?.classList.remove('hidden')
      }} />}
      <div className={`flex h-10 w-10 items-center justify-center rounded-full bg-emerald-50 font-bold text-emerald-700 ring-1 ring-emerald-100 ${avatar ? 'hidden' : ''}`}>
        {isGroupChat(chat) ? <Users className="h-5 w-5" /> : name.charAt(0).toUpperCase()}
      </div>
      {showStatuses && (
        <button
          type="button"
          aria-haspopup="dialog"
          aria-label={`Ver estados de ${name}, ${unseen} sin ver de ${statuses.length}`}
          title={unseen ? `${unseen} de ${statuses.length} sin ver` : 'Ver estados de nuevo'}
          onClick={event => { event.stopPropagation(); onOpenStatuses(chat) }}
          className="absolute -left-1 -top-1 size-12 rounded-full focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-800"
        >
          <span aria-hidden className="pointer-events-none absolute inset-0 rounded-full" style={statusRing(statuses)} />
        </button>
      )}
      {!showStatuses && unreadBadge}
    </div>
    <div className="min-w-0 flex-1">
      <div className="flex items-center justify-between gap-1">
        <h3 className={`truncate text-sm leading-5 ${unread ? 'font-bold text-slate-950' : 'font-semibold text-slate-800'}`}><SearchHighlight text={name} query={query} /></h3>
        <div className="flex shrink-0 items-center gap-1">
          {showStatuses && unreadBadge}
          {chat.is_pinned && <Pin aria-label="Chat fijado para ti" className="h-3 w-3 text-slate-500" />}
          <span className={`whitespace-nowrap text-[11px] tabular-nums ${unread ? 'font-semibold text-emerald-700' : 'text-slate-500'}`}>
            {formatTime(chat.last_message_at)}
          </span>
        </div>
      </div>
      <p className="truncate text-xs leading-4 text-slate-600">{writing ? <span className="font-medium text-emerald-700">{writing === 'recording' ? 'Grabando audio…' : 'Escribiendo…'}</span> : chatPreview(chat)}</p>
      <div className="mt-0.5 flex min-w-0 items-center gap-1.5 text-[11px] leading-4 text-slate-500">
        {chat.device_name && <span title={chat.device_name} className="max-w-[45%] truncate rounded bg-slate-100 px-1 font-medium text-slate-600">{chat.device_name}</span>}
        {username && username !== name && <span className="truncate text-emerald-700" title={username}><SearchHighlight text={username} query={query} /></span>}
        {phone && phone !== name && <span className="truncate" title={phone}><SearchHighlight text={phone} query={query} /></span>}
        {chat.lead_is_blocked && <span className="inline-flex shrink-0 items-center gap-0.5 rounded bg-red-50 px-1 font-medium text-red-700">
          <ShieldBan className="h-3 w-3" />Bloqueado
        </span>}
        {!username && isPendingChatIdentity(chat) && <span title="WhatsApp aún no informó el número de este contacto. La conversación sigue disponible." className="inline-flex min-w-0 items-center gap-0.5 rounded bg-amber-50 px-1 font-medium text-amber-800">
          <AlertTriangle className="h-3 w-3 shrink-0" aria-hidden /><span className="truncate">Identidad pendiente</span>
        </span>}
      </div>
    </div>
  </>
})
