import { useCallback, useSyncExternalStore } from 'react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import type { Chat } from '@/types/chat'

type Mode = 'recording' | 'composing'
type Entry = {
  device: string
  writers: Map<string,{ mode: Mode; timer: ReturnType<typeof setTimeout> }>
  observers: Set<() => void>
  mode?: Mode
}
const observed = new Map<string,Entry>()
const key = (scope:string, account:string, device:string, jid:string) => JSON.stringify([scope,account,device,jid])
function update(entry:Entry) {
  const next = [...entry.writers.values()].at(-1)?.mode
  if (next === entry.mode) return
  entry.mode = next
  entry.observers.forEach(notify => notify())
}
function remove(entry: Entry, writer?: string) {
  for (const [id, value] of entry.writers) {
    if (writer && id !== writer) continue
    clearTimeout(value.timer)
    entry.writers.delete(id)
  }
  update(entry)
}
export function clearTyping(device?:string) {
  observed.forEach(entry => { if (!device || device === entry.device) remove(entry) })
}

// Only mounted rows and the open conversation observe their own key. Typing
// never changes ordering, unread badges or persisted activity.
export function useChatTyping(chat?: Chat | null) {
  const id = chat?.account_id && chat.device_id && chat.jid
    ? key(getAuthScope(),chat.account_id,chat.device_id,chat.jid) : ''
  const subscribe = useCallback((notify:()=>void) => {
    if (!id) return () => {}
    const entry: Entry = observed.get(id) ?? { device:chat!.device_id!, writers:new Map(), observers:new Set() }
    observed.set(id,entry)
    entry.observers.add(notify)
    return () => {
      entry.observers.delete(notify)
      if (!entry.observers.size) {
        remove(entry)
        observed.delete(id)
      }
    }
  },[id,chat?.device_id])
  return useSyncExternalStore(subscribe, () => observed.get(id)?.mode, () => undefined)
}

type EventData = {
  jid?:string; chat_jid?:string; sender?:string; account_id?:string; device_id?:string; media?:string
  composing?:boolean; status?:string; is_from_me?:boolean
  message?: { device_id?:string; from_jid?:string; is_from_me?:boolean; account_id?:string }
}
const received = new WeakSet<object>()
export function updateTyping(scope:string, account:string | null | undefined, event:string | undefined, data:unknown) {
  if (!account || !data || typeof data !== 'object' || received.has(data) || getAuthScope() !== scope || isAuthIdentityChanging(scope)) return
  const p = data as EventData
  if ((p.account_id && p.account_id !== account) || (p.message?.account_id && p.message.account_id !== account)) return
  const device = p.device_id || p.message?.device_id
  if (!device || (p.message?.device_id && p.message.device_id !== device)) return
  if (event === 'device_deletion' || (event === 'device_status' && p.status && p.status !== 'connected')) return clearTyping(device)
  if (event !== 'typing' && event !== 'new_message') return
  const jid = event === 'typing' ? p.jid : p.chat_jid
  if (!jid || p.is_from_me || p.message?.is_from_me) return
  const entry = observed.get(key(scope,account,device,jid))
  if (!entry) return
  received.add(data)
  const writer = jid.endsWith('@g.us') ? p.sender || p.message?.from_jid : jid
  if (!writer || typeof writer !== 'string') return
  if (event === 'new_message' || p.composing === false) return remove(entry,writer)
  if (p.composing !== true || p.account_id !== account) return
  const prev = entry.writers.get(writer)
  if (prev) clearTimeout(prev.timer)
  entry.writers.delete(writer)
  if (entry.writers.size >= 32) remove(entry,entry.writers.keys().next().value)
  entry.writers.set(writer, { mode:p.media === 'audio' ? 'recording' : 'composing', timer:setTimeout(() => remove(entry,writer),12000) })
  update(entry)
}
