import { whatsappUsername } from '@/lib/whatsappUsername'
import ChatAvatar from './ChatAvatar'
import { RequestBadge } from './ChatRequests'
import { useChatTyping } from './chatTyping'
import { chatSearchKey, chatSearchTerms, SearchHighlight } from './chatSearchText'
import { memo } from 'react'
import { statusRing, type ContactStatus } from './contactStatuses'
import { AlertTriangle, Pin, ShieldBan } from 'lucide-react'
import type { Chat } from '@/types/chat'
import { formatPhone, getChatDisplayName, isPendingChatIdentity } from '@/utils/chat'
import { chatPreview, isGroupChat } from '@/utils/chatGroups'
import { formatTime } from '@/utils/format'

// Selection, focus and menus belong to the row. Keep unchanged names, images
// and previews mounted while typing, navigating or reconciling another chat.
interface RowProps {
  chat: Chat
  query?: string
  statuses?: ContactStatus[]
  onOpenStatuses?: (chat: Chat) => void
  ambiguous?: boolean
  showLine?: boolean
  requestCount?: number
}

export default memo(function ChatListRowContent({ chat, query, statuses, onOpenStatuses, ambiguous, showLine = true, requestCount }: RowProps) {
  const writing = useChatTyping(chat)
  const name = getChatDisplayName(chat)
  const group = isGroupChat(chat)
  const username = group ? '' : whatsappUsername(chat)
  const phone = group ? '' : formatPhone(chat.jid, chat.contact_phone)
  const unread = chat.unread_count > 0
  const showStatuses = !!statuses?.length && !!onOpenStatuses
  const unseen = statuses?.filter(item => !item.viewed).length || 0
  const pending = !username && isPendingChatIdentity(chat)
  // Extra identity is useful for homonyms and when it explains a search hit.
  // Keep the preview mounted and never treat a provider LID as a phone.
  const terms = query ? chatSearchTerms(query) : []
  const secondary = [username, phone].find(value => value && value !== name && terms.some(term => chatSearchKey(value).includes(term)))
    || (ambiguous && [username, phone].find(value => value && value !== name))
  const line = showLine && chat.device_name
  return <>
    <div className="relative shrink-0">
      <ChatAvatar chat={chat} name={name} />
      {showStatuses && (
        <button
          type="button"
          aria-haspopup="dialog"
          aria-label={`Ver estados de ${name}, ${unseen} sin ver de ${statuses.length}`}
          title={unseen ? `${unseen} de ${statuses.length} sin ver` : 'Ver estados de nuevo'}
          onClick={event => { event.stopPropagation(); onOpenStatuses(chat) }}
          className="absolute -inset-1 size-14 rounded-full focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-800"
        >
          <span aria-hidden className="pointer-events-none absolute inset-0 rounded-full" style={statusRing(statuses)} />
        </button>
      )}
    </div>
    <div className="min-w-0 flex-1">
      <div className="flex items-baseline gap-2">
        <h3 dir="auto" title={name} className={`min-w-0 truncate text-base leading-6 text-neutral-950 ${unread ? 'font-semibold' : 'font-normal'}`}>
          <SearchHighlight text={name} query={query} />
        </h3>
        {line && <span title={line} className="max-w-[32%] shrink-0 truncate rounded-md bg-black/[0.045] px-1.5 text-[11px] leading-4 text-neutral-600">{line}</span>}
        <span className={`ml-auto shrink-0 whitespace-nowrap text-xs tabular-nums ${unread ? 'font-semibold text-emerald-700' : 'text-[#666563]'}`}>
          {formatTime(chat.last_message_at)}
        </span>
      </div>
      {(secondary || chat.lead_is_blocked || pending) && (
        <div className="flex min-w-0 items-center gap-1.5 text-xs leading-4">
          {chat.lead_is_blocked && <span className="inline-flex shrink-0 items-center gap-1 font-medium text-red-700">
            <ShieldBan className="size-3" aria-hidden />Bloqueado
          </span>}
          {pending && <span title="WhatsApp aún no informó el número de este contacto. La conversación sigue disponible." className="inline-flex min-w-0 items-center gap-1 font-medium text-amber-800">
            <AlertTriangle className="size-3 shrink-0" aria-hidden /><span className="truncate">Identidad pendiente</span>
          </span>}
          {secondary && <span className="truncate text-emerald-800" title={secondary}><SearchHighlight text={secondary} query={query} /></span>}
        </div>
      )}
      <div data-chat-preview className="flex items-center gap-1.5">
        <p dir="auto" className={`min-w-0 flex-1 truncate text-left text-sm leading-5 ${unread ? 'font-medium text-neutral-800' : 'text-[#636260]'}`}>
          {writing ? <span className="font-medium text-emerald-700">{writing === 'recording' ? 'Grabando audio…' : 'Escribiendo…'}</span> : chatPreview(chat)}
        </p>
        {!group && <RequestBadge count={requestCount} />}
        {chat.is_pinned && <Pin aria-label="Chat fijado para ti" className="size-4 shrink-0 text-neutral-500" />}
        {unread && <span className="flex h-5 min-w-5 shrink-0 items-center justify-center rounded-full bg-emerald-700 px-1.5 text-xs font-semibold tabular-nums text-white">
          {chat.unread_count}
        </span>}
      </div>
    </div>
  </>
})
