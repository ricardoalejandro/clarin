'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Loader2, MessageCircle, RefreshCw, X } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import {
  OPERATIONAL_OVERLAY_LAYERS,
  useOperationalOverlayRegistration,
  useOperationalOverlayTarget,
} from '@/components/operational-window/OperationalOverlayContext'
import { WhatsAppUsernameSearch, type UsernameLine } from './WhatsAppUsernameSearch'

interface Props {
  name: string
  username: string
  contactId: string
  onOpen: (chatId: string, deviceId: string) => void
}

/** A saved handle is an invitation to verify, never an address to send to. */
export default function ContactUsernameMessage({ contactId, name, username, onOpen }: Props) {
  const [open, setOpen] = useState(false)
  const [linking, setLinking] = useState(false)
  const [lines, setLines] = useState<UsernameLine[] | null>(null)
  const [error, setError] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const dialog = useRef<HTMLDivElement>(null)
  const closeButton = useRef<HTMLButtonElement>(null)
  const title = useId()
  const portal = useOperationalOverlayTarget()
  const close = () => { if (!linking) setOpen(false) }
  useOperationalOverlayRegistration(open, title)
  useAccessibleDialog(open, dialog, close, closeButton)

  useEffect(() => {
    if (!open) return
    const scope = getAuthScope()
    if (isAuthIdentityChanging(scope)) return
    const controller = new AbortController()
    const current = () => !controller.signal.aborted && getAuthScope() === scope
    const timeout = window.setTimeout(() => {
      if (current()) setError(true)
      controller.abort()
    }, 12000)
    void fetch('/api/devices', {
      headers: { Authorization: 'Bearer ' + localStorage.getItem('token') },
      cache: 'no-store', signal: controller.signal,
    }).then(async response => {
      const data = await response.json()
      if (!response.ok || !data.success || !Array.isArray(data.devices)) throw new Error()
      if (current()) setLines(data.devices)
    }).catch(() => { if (current()) setError(true) })
      .finally(() => window.clearTimeout(timeout))
    return () => { window.clearTimeout(timeout); controller.abort() }
  }, [open, attempt])

  const reload = () => {
    setLines(null)
    setError(false)
    setAttempt(previous => previous + 1)
  }
  return <>
    <button data-crm-message-action type="button" aria-haspopup="dialog" aria-expanded={open}
      aria-label={`Enviar mensaje a ${name}`} onClick={() => { reload(); setOpen(true) }}
      className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl bg-emerald-600 px-2 text-xs font-bold text-white shadow-sm transition hover:bg-emerald-700 focus-visible:ring-2 focus-visible:ring-emerald-600">
      <MessageCircle className="h-4 w-4" />Mensaje
    </button>
    {open && createPortal(
      <div data-operational-picker-backdrop className="app-viewport pointer-events-auto fixed inset-0 flex items-end justify-center bg-slate-950/45 sm:items-center sm:p-4"
        style={{ zIndex: portal ? OPERATIONAL_OVERLAY_LAYERS.dialog : 180 }}
        onMouseDown={event => { if (event.target === event.currentTarget) close() }}>
        <div ref={dialog} role="dialog" tabIndex={-1} aria-modal="true" aria-labelledby={title} aria-busy={linking}
          className="max-h-[min(86dvh,var(--app-height,100dvh))] w-full max-w-md overflow-y-auto overscroll-contain rounded-t-3xl bg-white p-4 pb-[calc(1rem+env(safe-area-inset-bottom))] shadow-2xl sm:rounded-3xl sm:p-5">
          <div className="flex items-start gap-2">
            <div className="min-w-0 flex-1">
              <h2 id={title} className="break-words text-base font-bold text-slate-900">Mensaje por WhatsApp</h2>
              <p className="mt-1 break-words text-sm text-slate-600">Comprueba que @{username} corresponde a {name} antes de vincular la conversación. Abrirla no envía ningún mensaje.</p>
            </div>
            <button ref={closeButton} type="button" disabled={linking} onClick={close} aria-label="Cancelar verificación"
              className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-50"><X className="h-5 w-5" /></button>
          </div>
          {lines ? <WhatsAppUsernameSearch devices={lines} contactId={contactId} query={'@' + username}
            onOpeningChange={setLinking} onOpen={(chat, line) => { setOpen(false); onOpen(chat, line) }} />
            : error ? <p role="alert" className="mt-3 text-sm text-rose-700">No se pudieron consultar las líneas de WhatsApp.</p>
            : <p role="status" className="mt-3 flex items-center gap-2 text-sm text-slate-600"><Loader2 className="h-4 w-4 animate-spin" />Consultando líneas…</p>}
          {(error || lines) && <button type="button" onClick={reload} disabled={linking}
            className="mt-2 inline-flex min-h-11 items-center gap-2 rounded-lg px-2 text-xs font-semibold text-emerald-800 hover:bg-emerald-50 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-50">
            <RefreshCw className="h-4 w-4" />Actualizar líneas
          </button>}
        </div>
      </div>, portal || document.body)}
  </>
}
