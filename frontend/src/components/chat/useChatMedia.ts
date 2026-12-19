'use client'

import { useContext, useEffect, useState, useSyncExternalStore } from 'react'
import { getTrustedSessionScope, tryRefreshTokenOutcome } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { ChatInboxSession } from './chatInboxSession'
import { imageHash, lookupPreview, openPreview, savePreview } from './privateChatThumbnails'

type Variant = 'thumb' | 'full' | 'video'
type Entry = {
  id: string; providerId?: string; controller: AbortController; consumers: number; src?: string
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
    if (!e.consumers && (!e.src || entries.size > 90 || total > 48 * MiB || e.expires <= Date.now())) release(k,e)
  }
}

export function mediaRequest(url: string, variant: Variant, id?: string, size?: number | null) {
  const match = /^\/api\/media\/file\/([a-f\d-]{36})\//i.exec(url)
  if (!match || !id || !/^[a-f\d-]{36}$/i.test(id)) return null
  const path = '/api/chats/media/' + id + '?view=' + variant
  // Preserve range streaming for long clips. Never download them just for a poster.
  return { account: match[1], path, stream: variant === 'video' && !(size && size > 0 && size <= 4 * MiB) }
}

async function fetchMedia(path: string, account: string, scope: string, thumb: boolean, entry: Entry, operator?: string) {
  const signal = entry.controller.signal
  const current = () => !signal.aborted && scope === getAuthScope() && !isAuthIdentityChanging(scope)
  const trusted = thumb && operator && getTrustedSessionScope(account)
  const allowed = () => current() && !!trusted && trusted === getTrustedSessionScope(account)
  let hash = ''
  let cached
  if (trusted && typeof indexedDB !== 'undefined' && globalThis.crypto?.subtle) {
    try {
      hash = await imageHash([account,operator,path].join('|'))
      cached = await Promise.race([lookupPreview(hash), new Promise<undefined>(resolve => setTimeout(resolve, 35))])
    } catch { /* Private browsing or unavailable IndexedDB. */ }
  }
  const request = (revision?: string) => fetch(path, {
    credentials: 'same-origin', cache: 'no-store', signal,
    headers: revision ? { 'X-Chat-Revision': revision } : {},
  })
  if (!current()) throw new DOMException('Session changed', 'AbortError')
  let response = await request(cached?.revision)
  if (response.status === 401 && current() && await tryRefreshTokenOutcome() === 'refreshed' && current()) response = await request()
  let blob: Blob | undefined
  if (response.status === 204 && cached && allowed()) {
    try { blob = await openPreview(cached,response.headers.get('X-Chat-Preview-Key') || '') } catch { /* New key or damaged copy. */ }
    if (!allowed()) blob = undefined
    if (!blob && current()) response = await request()
  }
  if (!blob) {
    if (!response.ok || response.status === 204 || !current()) throw new Error('Unavailable')
    if (Number(response.headers.get('content-length')) > (thumb ? 12 : 16) * MiB) return path
    blob = await response.blob()
    if (!/^image\/(?:jpeg|png|gif|webp)$|^video\/(?:mp4|webm|quicktime)$/i.test(blob.type)) return path
    const key = response.headers.get('X-Chat-Preview-Key')
    const revision = response.headers.get('X-Chat-Revision')
    if (hash && key && revision && allowed()) void savePreview(hash,revision,key,blob,allowed).catch(() => {})
  }
  if (!current()) throw new DOMException('Session changed','AbortError')
  if (response.headers.get('X-Chat-Cache') === 'session') entry.expires = Date.now() + 5 * 60000
  entry.src = URL.createObjectURL(blob)
  entry.bytes = blob.size
  total += blob.size
  prune()
  return entry.src
}

export function useChatMedia(url: string | null | undefined, variant: Variant, enabled = true, messageId?: string, size?: number | null, providerId?: string) {
  const scope = useSyncExternalStore(subscribeAuthScope,getAuthScope,() => '')
  const info = enabled && url ? mediaRequest(url,variant,messageId,size) : null
  const path = info?.path
  const account = info?.account
  const stream = info?.stream
  const owner = useContext(ChatInboxSession)
  const operator = owner && owner.account_id === account && (!owner.scope || owner.scope === scope) ? owner.id : undefined
  const generation = useSyncExternalStore(subscribeMedia, () => version, () => 0)
  const k = [scope,operator,generation,path,url].join('|')
  const [loaded,setLoaded] = useState<{key:string;src:string}>()
  useEffect(() => {
    if (!path || !account || !messageId || !scope || stream || isAuthIdentityChanging(scope)) return
    if (!installed) {
      installed = true
      subscribeAuthScope(() => clearChatMedia())
    }
    prune()
    let entry = entries.get(k)
    if (entry) {
      entry.providerId ||= providerId
      entries.delete(k)
      entries.set(k,entry)
      entry.consumers++
    } else {
      entry = {id:messageId,providerId,controller:new AbortController(),consumers:1,bytes:0,expires:0,pending:Promise.resolve('')}
      entries.set(k,entry)
      entry.pending = fetchMedia(path,account,scope,variant === 'thumb',entry,operator)
    }
    let active = true
    const show = (src:string) => {
      if (active && scope === getAuthScope() && !entry.controller.signal.aborted) setLoaded({key:k,src})
    }
    void entry.pending.then(show,() => show(path))
    return () => {
      active = false
      entry.consumers--
      queueMicrotask(prune)
    }
  },[k,scope,account,path,messageId,variant,stream,operator,providerId])
  if (!enabled || !url) return undefined
  if (!info) return url
  if (!scope || isAuthIdentityChanging(scope)) return undefined
  if (stream) return path
  if (loaded?.key === k && entries.has(k)) return loaded.src
  const warm = entries.get(k)
  return warm && warm.expires > Date.now() ? warm.src : undefined
}
