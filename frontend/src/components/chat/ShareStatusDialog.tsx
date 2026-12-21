'use client'

import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, CircleDashed, Loader2, Send, X } from 'lucide-react'
import { useOperationalOverlayPortal, useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import { useChatDialogEscape } from './useChatDialogEscape'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import type { Chat, Device, Message } from '@/types/chat'
import { canonicalChatMediaUrl } from '@/utils/chatMediaUrl'
import { type ChatSendActor, sendActorIsCurrent } from './useChatSendActor'
import { bindingRevision } from './chatContinuity'
import { canShareToStatus } from './messageForwarding'

export interface StatusDraft {
  message: Message
  actor: ChatSendActor
  revision: number
  phone: string
}

type Props = {
  draft: StatusDraft
  device: Device
  chat: Chat
  request: typeof fetch
  onClose: () => void
}

export function statusDraftCurrent(draft: StatusDraft, device: Device, chat: Chat, message: Message) {
  const source = draft.message
  return !!draft.actor.sessionScope && device.status === 'connected' && !device.deletion && (!device.provider || device.provider === 'whatsapp_web')
    && device.runtime_capabilities?.can_publish_status === true && draft.phone === (device.phone || '')
    && bindingRevision(chat) === draft.revision && chat.account_id === draft.actor.accountId
    && message.id === source.id && source.device_id === device.id && source.chat_id === chat.id
    && message.message_type === source.message_type && message.body === source.body && message.media_url === source.media_url
    && canShareToStatus(message, device.id, chat) && canShareToStatus(source, device.id, chat)
}

const colors = [
  ['Verde', '#047857'], ['Azul', '#1d4ed8'], ['Violeta', '#7c3aed'], ['Coral', '#be123c'], ['Noche', '#0f172a'],
]

// Only send references to the authenticated server. It resolves the source
// again and stores the publication separately from the original attachment.
export function statusShareForm(draft: StatusDraft, operation: string, text: string, color: string) {
  const { message } = draft
  const kind = message.message_type || 'text'
  const form = new FormData()
  form.set('operation_id', operation)
  form.set('source_message_id', message.id)
  form.set('source_chat_id', message.chat_id || '')
  form.set('source_revision', String(draft.revision))
  form.set('source_body', message.body || '')
  form.set('device_id', message.device_id || '')
  form.set('kind', kind)
  if (kind !== 'text') form.set('source_media', canonicalChatMediaUrl(message.media_url))
  form.set(kind === 'text' ? 'text' : 'caption', text.trim())
  form.set('background_argb', String(parseInt('ff' + color.slice(1), 16)))
  return form
}

export default function ShareStatusDialog({ draft, device, chat, request, onClose }: Props) {
  const ref = useRef<HTMLDivElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const lease = useRef<AbortController | null>(null)
  const { message, actor } = draft
  const kind = message.message_type || 'text'
  const src = canonicalChatMediaUrl(message.media_url)
  const [text, setText] = useState(message.body || '')
  const [color, setColor] = useState(colors[0][1])
  const [ready, setReady] = useState(kind === 'text')
  const [phase, setPhase] = useState<'preview' | 'sending' | 'sent' | 'uncertain'>('preview')
  const [error, setError] = useState('')
  const [warning, setWarning] = useState('')
  const [operation] = useState(() => crypto.randomUUID())
  const length = Array.from(text).length
  const pending = phase === 'sending'
  const editable = phase === 'preview'
  const valid = ready && editable && length <= 700 && (kind !== 'text' || !!text.trim())
  const close = () => { if (!lease.current) onClose() }
  const portal = useOperationalOverlayPortal()
  useOperationalOverlayRegistration(true, 'share-status')
  useChatDialogEscape(ref, close)
  useAccessibleDialog(true, ref, close, cancel)
  useEffect(() => () => lease.current?.abort(), [])

  const publish = async () => {
    if (!valid || lease.current || !sendActorIsCurrent(actor) || !statusDraftCurrent(draft, device, chat, message)) return
    const active = new AbortController()
    lease.current = active
    setPhase('sending')
    setError('')
    const timer = window.setTimeout(() => active.abort(), 140_000)
    try {
      const response = await request('/api/whatsapp/statuses', {
        method: 'POST', credentials: 'include', signal: active.signal,
        headers: { 'X-Chat-Account-ID': actor.accountId, 'X-Chat-User-ID': actor.userId, 'X-Chat-Session-Scope': actor.sessionScope! },
        body: statusShareForm(draft, operation, text, color),
      })
      const result = await response.json()
      if (!sendActorIsCurrent(actor)) return
      if (!response.ok || result?.success !== true || result?.status?.device_id !== device.id || result?.status?.status !== 'sent') {
        if (response.status >= 400 && response.status < 500 && typeof result?.error === 'string') {
          setError(result.error)
          setPhase('preview')
          return
        }
        throw new Error()
      }
      setWarning(result.warning || '')
      setPhase('sent')
    } catch {
      if (sendActorIsCurrent(actor)) {
        setError('No se pudo confirmar la publicación. Revisa Mis estados antes de volver a compartir.')
        setPhase('uncertain')
      }
    } finally {
      window.clearTimeout(timer)
      lease.current = null
    }
  }
  const failed = () => { setReady(false); setError('No se pudo abrir el archivo. Vuelve al chat e inténtalo de nuevo.') }

  return createPortal(
    <div data-chat-overlay="share-status" className="pointer-events-auto fixed inset-0 z-[125] flex items-end justify-center bg-slate-950/50 sm:items-center sm:p-4" onMouseDown={e => { if (e.target === e.currentTarget) close() }}>
      <div role="dialog" aria-modal="true" aria-labelledby="share-status-heading" ref={ref} className="flex max-h-[96dvh] w-full max-w-md flex-col overflow-hidden rounded-t-3xl bg-white text-slate-900 shadow-2xl sm:rounded-3xl">
        <header className="flex items-center gap-3 border-b border-slate-100 px-4 py-3">
          <CircleDashed className="h-6 w-6 text-emerald-700" />
          <div className="min-w-0 flex-1">
            <h2 id="share-status-heading" className="font-semibold">Mi estado</h2>
            <p className="truncate text-xs text-slate-600">{device.name}{device.phone ? ' · ' + device.phone : ''}</p>
          </div>
          <button ref={cancel} type="button" aria-label="Cerrar estado" disabled={pending} onClick={close} className="grid h-11 w-11 place-items-center rounded-full text-slate-600 hover:bg-slate-100"><X className="h-5 w-5" /></button>
        </header>
        {phase === 'sent' ? <div className="space-y-3 p-6 text-center" role="status">
          <Check className="mx-auto h-10 w-10 rounded-full bg-emerald-100 p-2 text-emerald-800" />
          <p className="font-semibold">Estado publicado</p>
          <p className="text-sm text-slate-600">{warning || 'Puedes verlo en Mis estados durante 24 horas.'}</p>
          <button type="button" autoFocus onClick={close} className="min-h-11 rounded-full bg-emerald-700 px-6 font-semibold text-white">Listo</button>
        </div> : <>
          <div className="min-h-0 overflow-y-auto p-4">
            {kind === 'text' ? <>
              <textarea aria-label="Texto de mi estado" value={text} onChange={e => setText(e.target.value)} readOnly={!editable} style={{ backgroundColor: color }} className="dark-input block h-[clamp(140px,34dvh,320px)] w-full resize-none rounded-2xl p-5 text-center text-xl font-semibold text-white focus-visible:ring-2 focus-visible:ring-slate-800" />
              <div className="flex items-center justify-center gap-1 pt-2">{colors.map(([name, value]) => <button key={name} type="button" disabled={!editable} className="grid h-11 w-11 place-items-center rounded-full" aria-pressed={color === value} aria-label={'Fondo ' + name} onClick={() => setColor(value)}>
                <span className="grid h-8 w-8 place-items-center rounded-full" style={{ backgroundColor: value }}>{color === value && <Check className="h-5 w-5 text-white" />}</span>
              </button>)}</div>
            </> : <>
              <div className="grid h-[clamp(120px,37dvh,380px)] place-items-center overflow-hidden rounded-2xl bg-slate-950">
                {src && kind === 'image' && <img alt="Imagen de mi estado" src={src} onLoad={() => setReady(true)} onError={failed} className="h-full min-h-0 w-full object-contain" />}
                {src && kind === 'video' && <video aria-label="Video de mi estado" controls playsInline preload="metadata" src={src} onLoadedMetadata={event => {
                  const duration = event.currentTarget.duration
                  if (Number.isFinite(duration) && duration > 0 && duration <= 60.001) setReady(true)
                  else {
                    setReady(false)
                    setError('El video debe durar hasta 60 segundos. Puedes recortarlo en Mis estados.')
                  }
                }} onError={failed} className="h-full min-h-0 w-full object-contain" />}
              </div>
              <textarea aria-label="Texto de mi estado" placeholder="Añade un comentario" rows={2} readOnly={!editable} value={text} onChange={e => setText(e.target.value)} className="mt-3 w-full resize-none rounded-xl border border-slate-200 px-3 py-2 text-base" />
            </>}
            {length > 600 && <p className={'text-right text-xs ' + (length > 700 ? 'text-rose-700' : 'text-slate-500')}>{length} / 700</p>}
            <p className="mt-2 text-sm text-slate-600">Visible durante 24 horas para la audiencia que elegiste en WhatsApp.</p>
            {(error || (kind !== 'text' && !src)) && <p role="alert" className="mt-2 text-sm text-rose-700">{error || 'Este archivo no está disponible.'}</p>}
          </div>
          <footer className="flex items-center justify-end gap-2 border-t border-slate-100 px-4 py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
            <button type="button" disabled={pending} className="min-h-11 rounded-full px-4 font-medium text-slate-700 hover:bg-slate-100" onClick={close}>{editable ? 'Cancelar' : 'Cerrar'}</button>
            {phase !== 'uncertain' && <button type="button" disabled={!valid} onClick={publish} className="inline-flex min-h-11 items-center gap-2 rounded-full bg-emerald-700 px-5 text-sm font-semibold text-white disabled:opacity-50">
              {pending ? <Loader2 className="h-4 w-4 animate-spin" /> : <Send className="h-4 w-4" />}{pending ? 'Publicando…' : 'Publicar'}
            </button>}
          </footer>
        </>}
      </div>
    </div>, portal || document.body)
}
