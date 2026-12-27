import type { CSSProperties } from 'react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import type { Chat, Device } from '@/types/chat'
import { isGroupChat } from '@/utils/chatGroups'
import { matchesInboxAccount } from './chatInboxSession'

export interface ContactStatus {
  id: string
  chat_id: string
  device_id: string
  kind: 'text' | 'image' | 'video' | 'audio'
  posted_at: string
  expires_at: string
  viewed: boolean
}

export interface StatusContent extends ContactStatus {
  text?: string
  background_color?: string
}

export interface StatusOwner {
  id: string
  account_id: string
  scope?: string
  sessionScope?: string
}

export function statusRing(items: ContactStatus[]): CSSProperties {
  const angle = 360 / items.length
  const gap = items.length === 1 ? 0 : Math.min(7, angle * 0.2)
  const parts = items.map(({ viewed }, i) => {
    const start = angle * i
    return `${viewed ? '#94a3b8' : '#059669'} ${start}deg ${start + angle - gap}deg,transparent ${start + angle - gap}deg ${start + angle}deg`
  })
  const mask = 'radial-gradient(closest-side, transparent calc(100% - 3px), black calc(100% - 2px))'
  return { background: `conic-gradient(${parts.join(',')})`, maskImage: mask, WebkitMaskImage: mask }
}

// Never resolve a status by display name or phone on the client. The backend
// matches canonical identities, bound to the active WhatsApp Web session.
export function contactStatusTargets(owner: StatusOwner | null, devices: Device[], chats: Chat[]) {
  const targets = new Map<string, { device: string; binding: string }>()
  if (!owner?.account_id || !owner.id || !owner.sessionScope || !owner.scope) return targets
  const lines = new Map(devices.filter(d => matchesInboxAccount(owner.account_id, d)
    && !d.deletion && d.provider !== 'whatsapp_cloud_api' && d.status === 'connected'
    && d.receive_messages !== false && d.runtime_capabilities?.can_view_contact_statuses === true).map(d => [d.id, d]))
  for (const chat of chats) {
    if (!chat.device_id || !lines.has(chat.device_id) || isGroupChat(chat) || !matchesInboxAccount(owner.account_id, chat)
      || chat.binding_state === 'pending' || chat.binding_state === 'conflict') continue
    targets.set(chat.id, {
      device: chat.device_id,
      binding: JSON.stringify([owner.account_id, owner.id, owner.scope, owner.sessionScope, chat.device_id, lines.get(chat.device_id)?.phone, chat.jid, chat.binding_revision]),
    })
  }
  return targets
}

export function liveStatus(status: ContactStatus, now: number) {
  const posted = Date.parse(status.posted_at)
  const expires = Date.parse(status.expires_at)
  return typeof status.id === 'string' && !!status.id && typeof status.viewed === 'boolean'
    && ['text', 'image', 'audio', 'video'].includes(status.kind)
    && posted < expires && expires > now && posted + 86_400_000 > now
}

export function groupStatuses(items: ContactStatus[], owner: StatusOwner, deviceId: string, chatIds: string[], now: number) {
  const groups = new Map<string, ContactStatus[]>()
  const allowed = new Set(chatIds)
  const seen = new Set<string>()
  for (const status of items) {
    if (!status || status.device_id !== deviceId || !matchesInboxAccount(owner.account_id, status) || !allowed.has(status.chat_id)
      || !liveStatus(status, now) || seen.has(status.id)) continue
    seen.add(status.id)
    const group = groups.get(status.chat_id) || []
    group.push(status)
    groups.set(status.chat_id, group)
  }
  for (const group of groups.values()) group.sort((a, b) => Date.parse(a.posted_at) - Date.parse(b.posted_at))
  return groups
}

export function statusPath(item: Pick<ContactStatus, 'id' | 'device_id' | 'chat_id'>, action: '' | '/view' | '/media' | '/reply' = '') {
  const query = new URLSearchParams({ device_id: item.device_id, chat_id: item.chat_id })
  return `/${encodeURIComponent(item.id)}${action}?${query}`
}

export async function statusRequest(owner: StatusOwner, path: string, signal: AbortSignal, method = 'GET') {
  if (signal.aborted || !owner.sessionScope || owner.scope !== getAuthScope() || isAuthIdentityChanging()) throw Error('session')
  const headers = new Headers({
    'X-Chat-Account-ID': owner.account_id,
    'X-Chat-User-ID': owner.id,
    'X-Chat-Session-Scope': owner.sessionScope,
  })
  const token = localStorage.getItem('token')
  if (token) headers.set('Authorization', 'Bearer ' + token)
  const response = await fetch('/api/whatsapp/contact-statuses' + path, { method, credentials: 'include', headers, signal, cache: 'no-store' })
  if (!response.ok || signal.aborted || getAuthScope() !== owner.scope) throw Error('status unavailable')
  return response
}

// The sender can choose any background. Use the more legible of black and
// white for their text, including very bright or very dark status colors.
export function statusColors(raw?: string) {
  const backgroundColor = raw && /^#[0-9a-f]{6}$/i.test(raw) ? raw : '#065f46'
  const [r, g, b] = [1, 3, 5].map(i => {
    const v = parseInt(backgroundColor.slice(i, i + 2), 16) / 255
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  })
  const luminance = 0.2126 * r + 0.7152 * g + 0.0722 * b
  return { backgroundColor, color: luminance > 0.179 ? '#000000' : '#ffffff' }
}
