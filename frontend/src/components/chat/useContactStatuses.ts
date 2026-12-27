import { useCallback, useContext, useEffect, useMemo, useState } from 'react'
import type { Chat, Device } from '@/types/chat'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope } from '@/lib/authScope'
import { ChatInboxSession, matchesInboxAccount, matchesInboxEvent } from './chatInboxSession'
import { contactStatusTargets, groupStatuses, liveStatus, statusRequest, type ContactStatus } from './contactStatuses'

// Keep query strings small enough for session headers and cookies as well.
const BATCH_SIZE = 32

interface RowStatuses {
  binding: string
  items: ContactStatus[]
}

export function useContactStatuses(chats: Chat[], devices: Device[], first: number, last: number) {
  const owner = useContext(ChatInboxSession)
  const [selected, select] = useState<{ id: string; binding: string } | null>(null)
  const [rows, setRows] = useState(new Map<string, RowStatuses>())
  const [failed, setFailed] = useState(false)
  const [revision, reload] = useState(0)
  const retry = useCallback(() => reload(n => n + 1), [])
  const close = useCallback(() => select(null), [])
  const current = selected && chats.find(chat => chat.id === selected.id)

  // Snap to whole pages so a wheel movement or a reordering inside the page
  // doesn't create another request. Keep the open contact if its row moved.
  const start = Math.floor(first / BATCH_SIZE) * BATCH_SIZE
  const end = Math.ceil((last + 1) / BATCH_SIZE) * BATCH_SIZE
  const targets = useMemo(() => {
    const window = chats.slice(start, end)
    if (current && !window.includes(current)) window.push(current)
    return contactStatusTargets(owner, devices, window)
  }, [chats, current, devices, end, owner, start])
  const signature = useMemo(() => JSON.stringify([...targets].sort(([a], [b]) => a.localeCompare(b))), [targets])
  const batches = useMemo(() => {
    const bindings = new Map<string, string>()
    const lines = new Map<string, string[]>()
    for (const [id, { device, binding }] of JSON.parse(signature)) {
      bindings.set(id, binding)
      const ids = lines.get(device) || []
      ids.push(id)
      lines.set(device, ids)
    }
    return { bindings, lines }
  }, [signature])

  useEffect(() => {
    setFailed(false)
    setRows(prev => {
      const remaining = [...prev].filter(([id, row]) => row.binding === batches.bindings.get(id))
      return remaining.length === prev.size ? prev : new Map(remaining)
    })
    if (!owner || !batches.lines.size) return

    // Only revalidate the receiving line. A busy line can't cancel, delay or
    // clear the rings on a second one. Socket bursts collapse into one refresh.
    const pending = new Map<string, () => void>()
    const failures = new Set<string>()
    const dirty = new Set<string>()
    let timer = 0
    let disconnected = false
    let disposed = false
    const refresh = async (device: string) => {
      if (pending.has(device)) { dirty.add(device); return }
      const controller = new AbortController()
      const timeout = window.setTimeout(() => controller.abort(), 15_000)
      pending.set(device, () => { window.clearTimeout(timeout); controller.abort() })
      const ids = batches.lines.get(device)!
      const updates = new Map<string, ContactStatus[]>()
      try {
        for (let offset = 0; offset < ids.length; offset += BATCH_SIZE) {
          const chunk = ids.slice(offset, offset + BATCH_SIZE)
          const query = new URLSearchParams({ device_id: device, chat_ids: chunk.join(',') })
          const response = await statusRequest(owner, '?' + query, controller.signal)
          const result = await response.json()
          if (!result?.success || !matchesInboxAccount(owner.account_id, result) || !Array.isArray(result.statuses)) throw Error('statuses')
          for (const [id, items] of groupStatuses(result.statuses, owner, device, chunk, Date.now())) updates.set(id, items)
        }
        failures.delete(device)
      } catch {
        failures.add(device)
        updates.clear()
      } finally {
        window.clearTimeout(timeout)
        pending.delete(device)
      }
      if (disposed || owner.scope !== getAuthScope()) return
      setFailed(failures.size > 0)
      setRows(previous => {
        const next = new Map(previous)
        for (const id of ids) {
          const items = updates.get(id)
          if (!items) { next.delete(id); continue }
          const binding = batches.bindings.get(id)!
          const old = previous.get(id)
          // A list request started before our receipt may arrive after it.
          const seen = new Set(old?.binding === binding ? old.items.filter(s => s.viewed).map(s => s.id) : [])
          next.set(id, { binding, items: items.map(s => seen.has(s.id) && !s.viewed ? { ...s, viewed: true } : s) })
        }
        return next
      })
      if (dirty.delete(device)) void refresh(device)
    }
    const schedule = (device: string) => {
      if (document.hidden || !batches.lines.has(device)) return
      dirty.add(device)
      if (!timer) timer = window.setTimeout(() => {
        timer = 0
        const refreshes = [...dirty]
        dirty.clear()
        for (const line of refreshes) void refresh(line)
      }, 180)
    }
    const reconcile = () => { for (const device of batches.lines.keys()) schedule(device) }
    for (const device of batches.lines.keys()) void refresh(device)
    const unsubscribe = subscribeWebSocket(raw => {
      if (!matchesInboxEvent(owner.account_id, raw)) return
      const msg = raw as { event?: string; data?: { device_id?: string } }
      if (msg?.event === 'contact_status_changed') schedule(msg.data?.device_id || '')
    }, () => {
      if (disconnected) reconcile()
      disconnected = false
    }, () => { disconnected = true })
    document.addEventListener('visibilitychange', reconcile)
    return () => {
      disposed = true
      window.clearTimeout(timer)
      unsubscribe()
      for (const cancel of pending.values()) cancel()
      document.removeEventListener('visibilitychange', reconcile)
    }
  }, [batches, owner, revision])

  useEffect(() => {
    let expires = Infinity
    for (const { items } of rows.values()) {
      for (const item of items) expires = Math.min(expires, Date.parse(item.expires_at), Date.parse(item.posted_at) + 86_400_000)
    }
    if (!Number.isFinite(expires)) return
    const timer = window.setTimeout(() => {
      setRows(previous => {
        const next = new Map<string, RowStatuses>()
        const now = Date.now()
        for (const [id, row] of previous) {
          const items = row.items.filter(s => liveStatus(s, now))
          if (items.length) next.set(id, { ...row, items })
        }
        return next
      })
    }, Math.max(0, expires - Date.now()))
    return () => window.clearTimeout(timer)
  }, [rows])

  const open = useCallback((chat: Chat) => {
    const binding = batches.bindings.get(chat.id)
    if (binding) select({ id: chat.id, binding })
  }, [batches])
  const get = (id: string) => {
    const row = rows.get(id)
    return row && row.binding === batches.bindings.get(id) ? row.items : undefined
  }
  const viewed = useCallback((status: ContactStatus) => {
    setRows(prev => {
      const row = prev.get(status.chat_id)
      if (!row || row.binding !== selected?.binding) return prev
      const items = row.items.map(s => s.id === status.id && status.device_id === s.device_id ? { ...s, viewed: true } : s)
      return new Map(prev).set(status.chat_id, { ...row, items })
    })
  }, [selected])
  const active = selected && selected.binding === batches.bindings.get(selected.id) && get(selected.id)
  useEffect(() => { if (selected && !active) close() }, [active, selected, close])
  return {
    get, open, failed, retry,
    viewer: owner && current && active ? {
      owner, chat: current, items: active, onViewed: viewed, onClose: close,
      canReply: devices.some(device => device.id === current.device_id && matchesInboxAccount(owner.account_id, device)
        && device.provider !== 'whatsapp_cloud_api' && device.runtime_capabilities?.can_reply_contact_status === true),
    } : null,
  }
}
