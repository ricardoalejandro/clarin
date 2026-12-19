import { useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { chatReadError } from './chatReadError'

type Target = { chatId: string; deviceId: string; accountId?: string }
type ByPhone = { phone: string; contactId: string | null }
type Notice = { kind: 'error' | 'info'; message: string }
type HistoryEvent = {
  request_id?: string; chat_id?: string; device_id?: string; account_id?: string
  messages_saved?: number; quotes_hydrated?: number; messages_repaired?: number
  error?: string; finished?: boolean; timeout_seconds?: number
}

export function historyChanged(data: HistoryEvent, chatId: string, deviceId?: string, accountId?: string) {
  return data.chat_id === chatId && (!data.device_id || !deviceId || data.device_id === deviceId) &&
    (!data.account_id || !accountId || data.account_id === accountId) &&
    Boolean(data.messages_saved || data.quotes_hydrated || data.messages_repaired)
}

function progressNotice(data: HistoryEvent): Notice {
  const saved = data.messages_saved || 0
  const updated = (data.quotes_hydrated || 0) + (data.messages_repaired || 0)
  const result = saved > 0
    ? saved === 1 ? 'Se recuperó 1 mensaje anterior.' : `Se recuperaron ${saved} mensajes anteriores.`
    : updated > 0 ? 'Se actualizó el contenido del historial.' : ''
  if (data.error) return { kind: 'error', message: [result, data.error].filter(Boolean).join(' ') }
  if (!data.finished) return { kind: 'info', message: [result, 'WhatsApp sigue buscando mensajes anteriores…'].filter(Boolean).join(' ') }
  return { kind: 'info', message: result || 'WhatsApp no devolvió mensajes anteriores nuevos.' }
}

async function findExistingChat(source: ByPhone, init: RequestInit): Promise<Target> {
  const phone = source.phone.replace(/\D/g, '')
  if (!phone) throw new Error('El contacto no tiene un número de WhatsApp válido.')
  const res = await fetch(`/api/chats/find-by-phone/${encodeURIComponent(phone)}`, init)
  const data = await res.json().catch(() => null)
  if (!res.ok || !data?.success) throw new Error(chatReadError(null, 'No se pudo comprobar la conversación.', res.status))
  const chat = data.chat
  if (!chat?.id || !chat.device_id || (source.contactId && source.contactId !== chat.contact_id)) {
    throw new Error('No se encontró una única conversación de WhatsApp Web para este contacto. Elige la conversación desde Chats.')
  }
  return { chatId: chat.id, deviceId: chat.device_id, accountId: chat.account_id }
}

// A request owns its subscription and deadlines, even when switching A → B → A.
// Other operators' events may refresh the transcript, never this request's notice.
export function useHistoryRecovery(resource: string) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const active = useRef<AbortController | null>(null)
  const [syncingHistory, setBusy] = useState(false)
  const [historySyncFeedback, setFeedback] = useState<Notice | null>(null)
  useLayoutEffect(() => {
    setFeedback(null)
    setBusy(false)
    return () => {
      active.current?.abort()
      active.current = null
    }
  }, [resource, scope])

  const recoverHistory = async (source: Target | ByPhone, request = fetch) => {
    if (active.current || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return
    const controller = new AbortController()
    active.current = controller
    const current = () => active.current === controller && !controller.signal.aborted && getAuthScope() === scope
    let timer: number
    let unsubscribe: (() => void) | undefined
    controller.signal.addEventListener('abort', () => { window.clearTimeout(timer); unsubscribe?.() }, { once: true })
    const finish = (notice: Notice) => {
      if (!current()) return
      setFeedback(notice)
      setBusy(false)
      active.current = null
      controller.abort()
    }
    const armDeadline = (milliseconds: number) => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => finish({ kind: 'error', message: 'No se pudo confirmar la recuperación. Comprueba el historial y la conexión del teléfono antes de reintentar.' }), milliseconds)
    }
    setBusy(true)
    setFeedback({ kind: 'info', message: 'Solicitando a WhatsApp los mensajes anteriores…' })
    armDeadline(45_000)
    try {
      const headers = { Authorization: `Bearer ${localStorage.getItem('token')}` }
      const { chatId, deviceId, accountId } = 'chatId' in source ? source : await findExistingChat(source, { headers, signal: controller.signal })
      if (!current()) return
      let requestId: string | undefined
      // The WebSocket can finish a short or empty page before the POST returns.
      const early = new Map<string, HistoryEvent>()
      const wait = (seconds = 180) => armDeadline((seconds + 15) * 1000)
      const receive = (data: HistoryEvent) => {
        if (!current() || data.chat_id !== chatId || data.device_id !== deviceId || !data.request_id ||
          (accountId && data.account_id && data.account_id !== accountId)) return
        if (!requestId) {
          early.set(data.request_id, data)
          return
        }
        if (requestId !== data.request_id) return
        if (data.finished || data.error) return finish(progressNotice(data))
        setFeedback(progressNotice(data))
        wait(data.timeout_seconds)
      }
      unsubscribe = subscribeWebSocket(event => {
        const msg = event as { event?: string; type?: string; data?: HistoryEvent }
        if ((msg.event || msg.type) === 'history_sync_complete' && msg.data) receive(msg.data)
      })
      const res = await request(`/api/chats/${chatId}/sync-history`, {
        method: 'POST', signal: controller.signal, headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify({ device_id: deviceId }),
      })
      const data = await res.json().catch(() => null)
      if (!current()) return
      if (!res.ok || !data?.success || !data.request_id || data.chat_id !== chatId || data.device_id !== deviceId) {
        return finish({ kind: 'error', message: chatReadError(data?.error, 'No se pudo confirmar la solicitud de historial.', res.status) })
      }
      requestId = data.request_id
      const received = early.get(data.request_id)
      early.clear()
      if (received) return receive(received)
      setFeedback({ kind: 'info', message: 'Solicitud enviada. Esperando la respuesta de WhatsApp…' })
      wait(data.timeout_seconds)
    } catch (error) {
      finish({ kind: 'error', message: chatReadError(error, 'No se pudo confirmar la solicitud. Comprueba tu conexión.') })
    }
  }

  return { syncingHistory, historySyncFeedback, recoverHistory, dismissHistory: () => setFeedback(null) }
}
