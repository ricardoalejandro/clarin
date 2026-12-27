'use client'

import { createContext, useContext, useLayoutEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { Mic, UserRound } from 'lucide-react'
import type { Chat, Message } from '@/types/chat'
import { privateWhatsAppAuthorLabel } from '@/utils/chat'
import { groupMessageAuthor, isGroupChat } from '@/utils/chatGroups'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { ChatInboxSession, ChatMediaActive } from './chatInboxSession'
import { useSenderPhoto, type PhotoScope } from './useSenderPhoto'

// Light member-label content and outline pairs. Keep contrasting hues adjacent.
// github.com/Gokerwow/wrap-it-app/blob/19594b0/extension/tokens.json#L948-L1057
// github.com/auanasgheps/whatsapp-backup-tools/blob/f783a36/wab_viewer/chat_viewer/css/00_tokens_and_resets.css#L116-L125
const tones = [
  ['#BC285D', '#FFEBF1'], ['#0372A4', '#DEF3FC'], ['#855D29', '#FFF7E5'],
  ['#533FC7', '#EFEBFF'], ['#03776D', '#DFF6F5'], ['#AF4C2B', '#FFEBE6'],
  ['#025AB7', '#E1F0FF'], ['#704931', '#FCEDE3'], ['#B80531', '#FDE8EB'],
  ['#18744A', '#E7FCE3'],
] as const
const neutral = ['#6A6C6C', '#F4F4F4'] as const
const empty = new Map<string, number>()
type Assignments = ReadonlyMap<string, number>
const SenderColors = createContext<Assignments>(empty)
const SenderChat = createContext<Chat | undefined>(undefined)

// A shortcut points to the sender within this particular group. The authorized
// participant endpoint supplies all profile details, aliases and CRM permissions.
export type SenderShortcut = {
  scope: string
  accountId: string
  chatId: string
  deviceId: string
  jid: string
  name: string
  button: HTMLButtonElement
}
export type OpenSender = (shortcut: SenderShortcut) => void
const SenderAction = createContext<OpenSender | undefined>(undefined)

function useSenderAction(message: Message) {
  const chat = useContext(SenderChat)
  const owner = useContext(ChatInboxSession)
  const open = useContext(SenderAction)
  const active = useContext(ChatMediaActive)
  const match = message.from_jid?.trim().match(/^([1-9]\d{0,19})(?::\d{1,5})?@(lid|s\.whatsapp\.net)$/)
  if (!open || !owner?.id || !chat?.account_id || !chat.device_id || owner?.account_id !== chat.account_id ||
    !isGroupChat(chat) || chat.group?.membership_status !== 'member' || chat.binding_state === 'conflict' || chat.binding_state === 'pending' ||
    message.is_from_me || message.is_revoked || !match ||
    (message.account_id && message.account_id !== chat.account_id) || (message.chat_id && message.chat_id !== chat.id) ||
    (message.device_id && message.device_id !== chat.device_id)) return
  const { account_id: accountId, id: chatId, device_id: deviceId } = chat
  const name = groupMessageAuthor(message)
  const jid = match[1] + '@' + match[2]
  return {
    disabled: !active,
    'aria-label': 'Ver perfil de ' + name,
    onClick(event: MouseEvent<HTMLButtonElement>) {
      event.stopPropagation()
      const scope = getAuthScope()
      if (active && (!owner.scope || owner.scope === scope) && !isAuthIdentityChanging(scope)) open({ scope, accountId, chatId, deviceId, jid, name, button: event.currentTarget })
    },
  }
}

function preferredTone(jid: string) {
  let hash = 0
  for (let i = 0; i < jid.length; i++) hash = (Math.imul(hash, 31) + jid.charCodeAt(i)) >>> 0
  return hash % tones.length
}

// Resolve collisions for the first ten participants. Beyond that the fallback
// depends only on the author, never on row position or an editable name.
function assignTones(rows: Message[], previous: Assignments) {
  if (previous.size === tones.length) return previous
  const used = new Set(previous.values())
  let next: Map<string, number> | undefined
  for (const row of rows) {
    const author = row.from_jid?.trim()
    if (!author || row.is_from_me || row.is_revoked || (next ?? previous).has(author)) continue
    let choice = preferredTone(author)
    while (used.has(choice)) choice = (choice + 1) % tones.length
    next ??= new Map(previous)
    next.set(author, choice)
    used.add(choice)
    if (used.size === tones.length) break
  }
  return next ?? previous
}

export function ChatSenders({ chat, rows, onOpenSender, children }: { chat?: Chat; onOpenSender?: OpenSender; rows: Message[]; children: ReactNode }) {
  const groupKey = isGroupChat(chat) ? JSON.stringify([chat?.account_id, chat?.id, chat?.device_id]) : null
  const last = useRef<{ key: string | null; colors: Assignments } | null>(null)
  const colors = useMemo(() => {
    if (!groupKey) return empty
    return assignTones(rows, last.current?.key === groupKey ? last.current.colors : empty)
  }, [groupKey, rows])
  useLayoutEffect(() => { last.current = { key: groupKey, colors } }, [groupKey, colors])
  return <SenderChat.Provider value={chat}><SenderColors.Provider value={colors}><SenderAction.Provider value={onOpenSender}>{children}</SenderAction.Provider></SenderColors.Provider></SenderChat.Provider>
}

function useTone(message: Message) {
  const colors = useContext(SenderColors)
  const author = message.from_jid?.trim()
  return author ? tones[colors.get(author) ?? preferredTone(author)] : neutral
}

export function PrivateWhatsAppAuthor({ message, className = '' }: { message: Message; className?: string }) {
  const label = privateWhatsAppAuthorLabel(message.sender)
  if (!label) return null
  const color = message.sender?.whatsapp_author === 'unverified' ? 'text-amber-800' : 'text-emerald-800'
  return <p data-whatsapp-ignore="true" className={`break-words text-xs font-semibold leading-4 ${color} ${className}`}>{label}</p>
}

export function GroupAuthor({ message, className = '' }: { message: Message; className?: string }) {
  const [color] = useTone(message)
  const action = useSenderAction(message)
  const props = { 'data-chat-author': '', dir: 'auto', className: `max-w-full text-[13px] font-bold leading-[18px] [overflow-wrap:anywhere] ${className}`, style: { color } }
  return action
    ? <button type="button" {...props} {...action} className={`${props.className} block rounded text-start underline-offset-2 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-600`}>{groupMessageAuthor(message)}</button>
    : <p {...props}>{groupMessageAuthor(message)}</p>
}

type AvatarProps = { message: Message; placement: 'row' | 'audio' }

function SenderAvatar({ message, placement }: AvatarProps) {
  const chat = useContext(SenderChat)
  const owner = useContext(ChatInboxSession)
  const active = useContext(ChatMediaActive)
  const group = isGroupChat(chat)
  const tone = useTone(message)
  const [color, backgroundColor] = group ? tone : neutral
  const eligible = active && chat && owner?.account_id && owner.account_id === chat.account_id &&
    !message.is_revoked && (!message.account_id || message.account_id === chat.account_id) &&
    (!message.chat_id || message.chat_id === chat.id) && (!message.device_id || message.device_id === chat.device_id) &&
    chat.binding_state !== 'conflict' && chat.binding_state !== 'pending'
  const audio = placement === 'audio'
  let scope: PhotoScope | null = null
  if (eligible && chat.device_id && chat.account_id) {
    const target = { accountId: chat.account_id, chatId: chat.id, deviceId: chat.device_id }
    if (group && !message.is_from_me && chat.group?.membership_status === 'member') {
      scope = { ...target, kind: 'group', revision: [chat.binding_revision, chat.group.synced_at].join(':'), jid: message.from_jid }
    } else if (!group && audio && message.is_from_me && chat.binding_state === 'verified_continuity' && !chat.identity_pending) {
      scope = { ...target, kind: 'line', revision: chat.binding_revision ?? 0 }
    }
  }
  const action = useSenderAction(message)
  const photo = useSenderPhoto(scope)
  const contact = !group && !message.is_from_me && eligible && !privateWhatsAppAuthorLabel(message.sender) ? chat : undefined
  const src = contact?.contact_avatar_url || photo.src
  const [failed, setFailed] = useState('')
  const label = group ? message.from_name : contact?.contact_custom_name || contact?.contact_name || contact?.name
  const first = label?.trim().match(/^\p{L}/u)?.[0]?.toLocaleUpperCase('es')
  const avatar = <span ref={photo.ref} data-sender-avatar={placement} aria-hidden="true" data-whatsapp-ignore="true"
    className={`relative inline-flex shrink-0 select-none items-center justify-center rounded-full font-semibold ring-1 ring-black/5 ${audio ? 'h-10 w-10 text-base sm:h-12 sm:w-12' : 'h-7 w-7 text-xs sm:h-8 sm:w-8 sm:text-sm'}`}
    style={{ color, backgroundColor }}>
    {src && src !== failed
      ? <img key={src} src={src} alt="" decoding="async" draggable={false} className="h-full w-full rounded-full object-cover" onError={() => setFailed(src)} />
      : first ? <span>{first}</span> : <UserRound className="h-1/2 w-1/2" />}
    {audio && message.audio_ptt !== false && <span className={`absolute -bottom-0.5 ${message.is_from_me ? '-right-1 text-emerald-700' : '-left-1 text-sky-600'} rounded-full bg-white p-0.5`}><Mic className="h-3 w-3 sm:h-3.5 sm:w-3.5" strokeWidth={2.5} /></span>}
  </span>
  if (!action) return avatar
  return <button type="button" {...action}
    className="relative flex shrink-0 rounded-full transition-shadow hover:ring-2 hover:ring-emerald-300 focus-visible:outline focus-visible:outline-2 focus-visible:outline-emerald-600 motion-reduce:transition-none after:absolute after:left-1/2 after:top-1/2 after:h-11 after:w-11 after:-translate-x-1/2 after:-translate-y-1/2">{avatar}</button>
}

// A continuation lines up with the preceding bubble without fetching another photo.
export function GroupSenderGutter({ message, continued }: { message: Message; continued?: boolean }) {
  return <div className="flex w-[34px] shrink-0 items-start sm:w-10">
    {!continued && !message.is_revoked && <SenderAvatar placement="row" message={message} />}
  </div>
}

export function AudioSender({ message }: { message: Message }) {
  return <SenderAvatar placement="audio" message={message} />
}
