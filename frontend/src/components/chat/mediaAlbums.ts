import type { Message } from '@/types/chat'
import { canonicalChatMediaUrl } from '@/utils/chatMediaUrl'

const PHOTO_GAP_MS = 15_000
const PHOTO_RUN_MS = 120_000

export type AlbumRow = {
  /** Index of the first message in the original ungrouped history. */
  index: number
  first: Message
  items?: Message[]
}

export function isAlbumMedia(message: Message) {
  if (message.message_type !== 'image' && !(message.album_id && message.message_type === 'video')) return false
  return Boolean(
    message.id && !message.id.startsWith('optimistic-') && message.chat_id &&
    (message.from_jid || (message.is_from_me && message.sender?.user_id)) &&
    !message.send_phase && !['sending', 'pending', 'failed', 'uncertain'].includes(message.status) &&
    !message.is_revoked && !message.media_deleted && !message.is_view_once && !message.media_unavailable_reason &&
    !message.quoted_message_id && !message.quoted_body && !message.mentions?.length &&
    canonicalChatMediaUrl(message.media_url).startsWith('/api/media/'),
  )
}

function joins(first: Message, previous: Message, next: Message, isGroup: boolean) {
  if (first.account_id !== next.account_id || first.chat_id !== next.chat_id || first.device_id !== next.device_id ||
    first.is_from_me !== next.is_from_me || first.from_jid !== next.from_jid ||
    first.sender?.user_id !== next.sender?.user_id || first.sender?.origin !== next.sender?.origin ||
    (!isGroup && first.sender?.whatsapp_author !== next.sender?.whatsapp_author) ||
    first.forwarding?.state !== next.forwarding?.state || first.album_id !== next.album_id) return false

  const start = new Date(first.timestamp)
  const end = new Date(next.timestamp)
  const gap = end.getTime() - Date.parse(previous.timestamp)
  if (!Number.isFinite(gap) || gap < 0 || start.toDateString() !== end.toDateString()) return false
  // Without association metadata, group only a short uninterrupted burst
  // of still photos. A pair of ordinary captioned posts stays independent.
  return Boolean(first.album_id) || (!next.body?.trim() && gap <= PHOTO_GAP_MS && end.getTime() - start.getTime() <= PHOTO_RUN_MS)
}

// Never mutate, replace, or count a group as one persisted message. The
// chronological source still owns pagination, read boundaries and search.
export function conversationRows(messages: Message[], isGroup = false): AlbumRow[] {
  const rows: AlbumRow[] = []
  for (let index = 0; index < messages.length;) {
    const first = messages[index]
    const row: AlbumRow = { first, index }
    rows.push(row)
    index++
    if (!isAlbumMedia(first)) continue
    while (index < messages.length && isAlbumMedia(messages[index]) && joins(first, messages[index - 1], messages[index], isGroup)) {
      row.items ??= [first]
      row.items.push(messages[index++])
    }
    // WhatsApp may timestamp every element to the same second. Only a
    // complete, unambiguous set of positions overrides display order.
    if (row.items && first.album_id && row.items.every(item => Number.isInteger(item.album_index) && item.album_index! >= 0)
      && new Set(row.items.map(item => item.album_index)).size === row.items.length) {
      row.items.sort((a, b) => a.album_index! - b.album_index!)
    }
  }
  return rows
}

export function albumMember(row: AlbumRow, reference: string | undefined) {
  if (!reference) return
  if (reference === row.first.id || reference === row.first.message_id) return row.first
  return row.items?.find(item => reference === item.id || reference === item.message_id)
}

export function albumSwipe(dx: number, dy: number) {
  return Math.abs(dx) >= 50 && Math.abs(dx) > Math.abs(dy) * 1.6 ? (dx < 0 ? 1 : -1) : 0
}
