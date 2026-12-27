import { Users, UserRound } from 'lucide-react'
import { useState } from 'react'
import type { Chat } from '@/types/chat'
import { chatAvatar, isGroupChat } from '@/utils/chatGroups'
import { preferredTone, tones } from './chatAvatarTones'

// Keep the same visual identity in the list and the conversation, even when
// the photo is unavailable. Avoid initials for numbers and opaque identifiers.
export default function ChatAvatar({ chat, name, compact }: { chat: Chat; name: string; compact?: boolean }) {
  const src = chatAvatar(chat)
  const [failed, setFailed] = useState('')
  const size = compact ? 'size-10 text-base' : 'size-12 text-lg'
  if (src && src !== failed) {
    return <img key={src} src={src} alt="" onError={() => setFailed(src)} className={`shrink-0 rounded-full object-cover ${size}`} />
  }
  const [color, backgroundColor] = tones[preferredTone(chat.jid || chat.id)]
  const parts = name.trim().replace(/^@/, '').split(/\s+/)
  const first = parts[0].match(/^\p{L}/u)?.[0]
  const last = parts.length > 1 ? parts.at(-1)?.match(/^\p{L}/u)?.[0] : ''
  const initials = first && (first + (last || '')).toLocaleUpperCase('es')
  return <span aria-hidden="true" style={{ color, backgroundColor }}
    className={`flex shrink-0 select-none items-center justify-center rounded-full font-medium ring-1 ring-inset ring-black/5 ${size}`}>
    {isGroupChat(chat) ? <Users className="size-5" /> : initials || <UserRound className="size-5" />}
  </span>
}
