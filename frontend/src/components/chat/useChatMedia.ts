'use client'

import { useContext, useEffect, useState, useSyncExternalStore } from 'react'
import { getTrustedSessionScope, tryRefreshTokenOutcome } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { ChatInboxSession, ChatMediaActive } from './chatInboxSession'
import { imageHash, lookupPreview, openPreview, savePreview } from './privateChatThumbnails'
import { mediaRequest, type MediaVariant } from './chatMediaPath'
import { MediaFailure, readChatMedia, type MediaPriority } from './chatMediaQueue'

export { mediaRequest }
type Entry = {
  id: string; providerId?: string; controller: AbortController; consumers: Set<{ priority: MediaPriority }>; src?: string
  expires: number; bytes: number; pending: Promise<string>
}
const entries = new Map<string, Entry>()
const MiB = 1024 * 1024
let total = 0
function release(key: string, entry: Entry) {
  if (entries.get(key) !== entry) return
  entries.delete(key)
  total -= entry.bytes
  entry.controller.abort()
  if (entry.src) URL.revokeObjectURL(entry.src)
}
let version = 0
const listeners = new Set<() => void>()
function subscribeMedia(fn: () => void) {
  listeners.add(fn)
  return () => { listeners.delete(fn) }
}

export function clearChatMedia(revoked?: string) {
  if (revoked) {
    for (const [k,e] of entries) if (e.providerId === revoked || e.id === revoked) release(k,e)
    // A mounted consumer must drop the revoked URL too, without requesting
    // the same message again or invalidating every other open resource.
    listeners.forEach(fn => fn())
    return
  }
  if (!entries.size) return
  entries.forEach((entry,key) => release(key,entry))
  version++
  listeners.forEach(fn => fn())
}
let installed = false
function prune() {
  for (const [k,e] of entries) {
    if (!e.consumers.size && (!e.src || entries.size > 90 || total > 48 * MiB || e.expires <= Date.now())) release(k,e)
  }
}

function priority(entry: Entry): MediaPriority {
  let result: MediaPriority = 'prefetch'
  for (const consumer of entry.consumers) {
    if (consumer.priority === 'viewer') return 'viewer'
    if (consumer.priority === 'visible') result = 'visible'
  }
  return result
}

async function fetchMedia(path: string, account: string, scope: string, variant: MediaVariant, entry: Entry, operator?: string) {
  const current = () => entry.consumers.size > 0 && !entry.controller.signal.aborted && scope === getAuthScope() && !isAuthIdentityChanging(scope)
  const trusted = variant === 'thumb' && operator && getTrustedSessionScope(account)
  const allowed = () => current() && !!trusted && trusted === getTrustedSessionScope(account)
  let hash = ''
  let cached: Awaited<ReturnType<typeof lookupPreview>>
  if (trusted && typeof indexedDB !== 'undefined' && globalThis.crypto?.subtle) {
    try {
      hash = await imageHash([account,operator,path].join('|'))
      cached = await Promise.race([lookupPreview(hash), new Promise<undefined>(resolve => setTimeout(resolve, 35))])
    } catch { /* Private browsing or unavailable IndexedDB. */ }
  }
  const { blob, headers } = await readChatMedia(entry.controller.signal, () => priority(entry), async signal => {
    const request = (revision?: string) => {
      if (!current() || signal.aborted) throw new DOMException('Session changed', 'AbortError')
      return fetch(path, {
        credentials: 'same-origin', cache: 'no-store', redirect: 'error', signal,
        headers: revision ? { 'X-Chat-Revision': revision } : {},
      })
    }
    let response = await request(cached?.revision)
    if (response.status === 401 && current() && !signal.aborted && await tryRefreshTokenOutcome() === 'refreshed') response = await request()
    if (response.status === 204 && cached && allowed()) {
      try {
        const blob = await openPreview(cached,response.headers.get('X-Chat-Preview-Key') || '')
        if (allowed()) return { blob, headers: response.headers }
      } catch { /* New key or damaged copy: re-read from this same slot. */ }
      cached = undefined
      response = await request()
    }
    if (!response.ok || response.status === 204) {
      void response.body?.cancel().catch(() => {})
      throw new MediaFailure(response.status, response.headers.get('Retry-After'))
    }
    const limit = (variant === 'thumb' ? 12 : 16) * MiB
    if (Number(response.headers.get('content-length')) > limit) {
      void response.body?.cancel().catch(() => {})
      throw new MediaFailure(413)
    }
    const blob = await response.blob()
    const validType = variant === 'video' ? /^video\/(?:mp4|webm|quicktime)$/i : /^image\/(?:jpeg|png|gif|webp)$/i
    if (!blob.size || blob.size > limit || !validType.test(blob.type)) throw new MediaFailure(415)
    const key = response.headers.get('X-Chat-Preview-Key')
    const revision = response.headers.get('X-Chat-Revision')
    if (hash && key && revision && allowed() && !signal.aborted) void savePreview(hash,revision,key,blob,allowed).catch(() => {})
    return { blob, headers: response.headers }
  })
  if (!current()) throw new DOMException('Session changed','AbortError')
  if (headers.get('X-Chat-Cache') === 'session') entry.expires = Date.now() + 5 * 60000
  entry.src = URL.createObjectURL(blob)
  entry.bytes = blob.size
  total += blob.size
  prune()
  return entry.src
}

function subscribeVisibility(listener: () => void) {
  document.addEventListener('visibilitychange', listener)
  return () => document.removeEventListener('visibilitychange', listener)
}

type Options = { revision?: number; priority?: MediaPriority }
type Result = { key: string; src?: string; issue?: 'unavailable' | 'temporary' }
const failed = (error: unknown): Result['issue'] =>
  error instanceof MediaFailure && !error.transient ? 'unavailable' : 'temporary'

export function useChatMedia(url: string | null | undefined, variant: MediaVariant, enabled = true, messageId?: string, size?: number | null, providerId?: string, options?: Options) {
  const scope = useSyncExternalStore(subscribeAuthScope,getAuthScope,() => '')
  const owner = useContext(ChatInboxSession)
  const active = useContext(ChatMediaActive)
  const visible = useSyncExternalStore(subscribeVisibility, () => !document.hidden, () => true)
  const info = url ? mediaRequest(url, variant, messageId, size) : null
  const path = info?.path
  const account = info?.account ?? owner?.account_id ?? ''
  const operator = owner?.id
  const stream = info?.stream
  const valid = !!scope && !isAuthIdentityChanging(scope) && (!owner || (owner.account_id === account && (!owner.scope || owner.scope === scope)))
  const generation = useSyncExternalStore(subscribeMedia, () => version, () => 0)
  const k = JSON.stringify([scope, owner?.sessionScope, account, operator, generation, path, url, options?.revision])
  const [loaded,setLoaded] = useState<Result>()
  const result = loaded?.key === k ? loaded : undefined
  const existing = useSyncExternalStore(subscribeMedia, () => entries.get(k), () => undefined)
  const requestPriority = options?.priority ?? 'visible'
  const run = valid && active && enabled && (visible || !!result?.src) && !result?.issue

  useEffect(() => {
    if (!run || !path || !messageId || stream || scope !== getAuthScope()) return
    if (!installed) {
      installed = true
      subscribeAuthScope(() => clearChatMedia())
    }
    prune()
    const consumer = { priority: requestPriority }
    let entry = entries.get(k)
    if (entry) {
      entry.providerId ||= providerId
      entries.delete(k)
      entries.set(k,entry)
      entry.consumers.add(consumer)
    } else {
      entry = {id:messageId,providerId,controller:new AbortController(),consumers:new Set([consumer]),bytes:0,expires:0,pending:Promise.resolve('')}
      entries.set(k,entry)
      entry.pending = fetchMedia(path,account,scope,variant,entry,operator)
    }
    const show = (result: Result) => {
      if (entry.consumers.has(consumer) && scope === getAuthScope() && !entry.controller.signal.aborted) setLoaded(result)
    }
    void entry.pending.then(src => show({key:k,src}), error => show({key:k,issue:failed(error)}))
    return () => {
      entry.consumers.delete(consumer)
      queueMicrotask(prune)
    }
  },[run,k,scope,account,path,messageId,variant,stream,operator,providerId,requestPriority])

  const retry = () => {
    // A browser decoder may reject a successful HTTP response. Don't replay
    // that same broken blob when the user explicitly asks for a new copy.
    if (existing?.src && !existing.consumers.size) release(k, existing)
    setLoaded(undefined)
  }
  const src = !valid || !active || !enabled || !url ? undefined
    : !info ? url // Local drafts and historical resources without a message UUID.
    : stream ? path
    : existing && ((existing.consumers.size > 0 && existing.src === result?.src) || existing.expires > Date.now()) ? existing.src : undefined
  return { src, issue: valid ? result?.issue : 'unavailable' as const, retry }
}
