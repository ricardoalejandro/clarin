'use client'

import { useContext, useEffect, useRef, useState, useSyncExternalStore, type RefObject } from 'react'
import { apiBlob } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { ChatInboxSession, ChatMediaActive } from './chatInboxSession'
import { readChatMedia } from './chatMediaQueue'

export type PhotoScope = { accountId: string; chatId: string; deviceId: string } & (
  | { kind: 'group'; revision: string; jid?: string }
  | { kind: 'line'; revision: number }
)
type Listener = (src?: string) => void
type Entry = {
  key: string
  auth: string
  path: string
  controller: AbortController
  listeners: Set<Listener>
  timer?: ReturnType<typeof setTimeout>
  expires?: number
  src?: string
  bytes: number
}

const photos = new Map<string, Entry>()
const waiting = new Set<Entry>()
let running = 0
let bytes = 0
let identity = ''
let installed = false

function releaseURL(entry: Entry) {
  if (!entry.src) return
  URL.revokeObjectURL(entry.src)
  bytes -= entry.bytes
  entry.src = undefined
  entry.bytes = 0
}

function discard(entry: Entry) {
  if (photos.get(entry.key) !== entry) return
  photos.delete(entry.key)
  waiting.delete(entry)
  clearTimeout(entry.timer)
  entry.controller.abort()
  releaseURL(entry)
}

function clearPhotos() {
  photos.forEach(discard)
  identity = ''
}

function trim() {
  for (const entry of photos.values()) {
    if (photos.size <= 64 && bytes <= 4 * 1024 * 1024) break
    if (!entry.listeners.size) discard(entry)
  }
}

function current(entry: Entry) {
  return entry.listeners.size > 0 && !document.hidden && !entry.controller.signal.aborted && getAuthScope() === entry.auth
}

// Keep at most two low-priority reads inside the tab's existing media budget.
// Background avatars must not renew a session, count as activity or retry.
async function load(entry: Entry) {
  try {
    const result = await readChatMedia(entry.controller.signal, () => 'prefetch', signal => {
      if (!current(entry)) throw new DOMException('Cancelled', 'AbortError')
      return apiBlob(entry.path, { signal, authMode: 'passive' })
    })
    if (!current(entry)) return
    const blob = result.blob
    if (result.success && blob && blob.size > 0 && blob.size <= 512 * 1024 && /^image\/(jpeg|png|webp)$/i.test(blob.type)) {
      const src = URL.createObjectURL(blob)
      entry.src = src
      entry.bytes = blob.size
      bytes += blob.size
      entry.listeners.forEach(show => show(src))
    } else if (result.status !== 403 && result.status !== 404) return

    // A private or absent photo stays on the fallback for a minute. Expiration
    // is not a polling loop: a new visible consumer initiates the next read.
    const ttl = entry.src ? 300_000 : 60_000
    entry.expires = Date.now() + ttl
    entry.timer = setTimeout(() => { if (!entry.listeners.size) discard(entry) }, ttl)
    trim()
  } catch { /* A failed optional photo never blocks the message or player. */ }
  finally {
    if (!entry.expires) discard(entry)
    running--
    drain()
  }
}

function drain() {
  for (const entry of waiting) {
    if (running >= 2) break
    waiting.delete(entry)
    if (!current(entry)) { discard(entry); continue }
    running++
    void load(entry)
  }
}

function acquire(key: string, auth: string, path: string, show: Listener) {
  const existing = photos.get(key)
  const entry: Entry = existing ?? { key, auth, path, controller: new AbortController(), listeners: new Set(), bytes: 0 }
  if (!existing || (entry.expires && entry.expires <= Date.now())) {
    clearTimeout(entry.timer)
    entry.expires = undefined
    releaseURL(entry)
    entry.listeners.forEach(listener => listener())
    // Do not start provider work for participants just crossing the viewport.
    entry.timer = setTimeout(() => { waiting.add(entry); drain() }, 120)
  }
  photos.delete(key)
  photos.set(key, entry)
  entry.listeners.add(show)
  if (entry.src) show(entry.src)
  return () => {
    entry.listeners.delete(show)
    if (!entry.listeners.size && (!entry.expires || entry.expires <= Date.now())) discard(entry)
    trim()
  }
}

const watchers = new Map<Element, (visible: boolean) => void>()
let observer: IntersectionObserver | undefined
function updateVisibility() {
  observer?.disconnect()
  for (const [node, notify] of watchers) {
    if (document.hidden) notify(false)
    else observer?.observe(node)
  }
}
function observe(node: Element, notify: (visible: boolean) => void) {
  if (typeof IntersectionObserver === 'undefined') return
  if (!observer) {
    observer = new IntersectionObserver(changes => {
      for (const change of changes) watchers.get(change.target)?.(!document.hidden && change.isIntersecting)
    })
    document.addEventListener('visibilitychange', updateVisibility)
  }
  watchers.set(node, notify)
  if (!document.hidden) observer.observe(node)
  return () => {
    watchers.delete(node)
    observer?.unobserve(node)
    if (!watchers.size) {
      document.removeEventListener('visibilitychange', updateVisibility)
      observer?.disconnect()
      observer = undefined
    }
  }
}

function photoPath(scope: PhotoScope) {
  const chat = `/api/chats/${encodeURIComponent(scope.chatId)}`
  const device = encodeURIComponent(scope.deviceId)
  if (scope.kind === 'line') {
    // The signed-in server resolves the line. Never send a recipient JID.
    return Number.isSafeInteger(scope.revision) && scope.revision >= 0
      ? `${chat}/line-avatar?device_id=${device}&binding_revision=${scope.revision}` : ''
  }
  const match = scope.jid?.match(/^([1-9]\d{0,19})(?::\d{1,5})?@(lid|s\.whatsapp\.net)$/)
  if (!match) return ''
  const sender = encodeURIComponent(match[1] + '@' + match[2])
  return `${chat}/group/participants/${sender}/avatar?preview=true&device_id=${device}`
}

export function useSenderPhoto(scope: PhotoScope | null): { ref: RefObject<HTMLSpanElement | null>; src?: string } {
  const ref = useRef<HTMLSpanElement>(null)
  const owner = useContext(ChatInboxSession)
  const active = useContext(ChatMediaActive)
  const auth = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => '')
  const [photo, setPhoto] = useState<{ key: string; src: string }>()
  const actor = owner?.id && auth && !isAuthIdentityChanging(auth) && (!owner.scope || owner.scope === auth)
    ? JSON.stringify([auth, owner.account_id, owner.id, owner.sessionScope]) : ''
  const valid = actor && scope && scope.accountId && scope.chatId && scope.deviceId && owner?.account_id === scope.accountId
    && /^[a-zA-Z0-9_-]+$/.test(scope.chatId) && /^[a-zA-Z0-9_-]+$/.test(scope.deviceId)
  const path = scope && valid && active ? photoPath(scope) : ''
  const key = path && scope ? JSON.stringify([actor, path, scope.revision]) : ''

  useEffect(() => {
    const node = ref.current
    if (identity && identity !== actor) clearPhotos()
    if (!node || !key || auth !== getAuthScope()) return
    if (!installed) {
      installed = true
      subscribeAuthScope(clearPhotos)
    }
    identity = actor
    let release: (() => void) | undefined
    const stop = observe(node, intersecting => {
      if (intersecting) {
        release ??= acquire(key, auth, path, src => setPhoto(src ? { key, src } : undefined))
      } else if (release) {
        release()
        release = undefined
        setPhoto(undefined)
      }
    })
    return () => { stop?.(); release?.() }
  }, [actor, auth, key, path])

  return { ref, src: key && photo?.key === key && photos.get(key)?.src === photo.src ? photo.src : undefined }
}
