'use client'

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import {
  AlertCircle, CheckCheck, ChevronLeft, ChevronRight, ExternalLink, Hand, Inbox, Loader2,
  MessageSquare, MessageSquareOff, Play, RefreshCw, ShieldAlert, UserRoundCheck,
} from 'lucide-react'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { button, primary, secondary } from './studio'
import { useBotPanelRequest } from './BotAIConnectionRequest'

interface InboxProps { botId: string; onCountChange?: (n: number) => void }
interface Review {
  id: string
  contact_id: string
  chat_id: string
  contact_name: string
  reason: string
  updated_at: string
  can_resume: boolean
}
interface ReviewPage { success: boolean; reviews: Review[]; has_more: boolean; total: number }

const pageSize = 50
const timestamp = new Intl.DateTimeFormat('es-PE', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
const reasons = new Map([
  ['human', { label: 'Atención manual', icon: UserRoundCheck, color: 'bg-slate-100 text-slate-700' }],
  ['handoff', { label: 'Solicita un asesor', icon: Hand, color: 'bg-amber-50 text-amber-900' }],
  ['review', { label: 'Revisar conversación', icon: ShieldAlert, color: 'bg-rose-50 text-rose-800' }],
  ['delivery', { label: 'Verificar envío', icon: AlertCircle, color: 'bg-amber-50 text-amber-900' }],
  ['provider', { label: 'Revisar conexión de IA', icon: AlertCircle, color: 'bg-amber-50 text-amber-900' }],
  ['registration', { label: 'Revisar inscripción', icon: AlertCircle, color: 'bg-amber-50 text-amber-900' }],
  ['opt_out', { label: 'No contactar', icon: MessageSquareOff, color: 'bg-rose-50 text-rose-800' }],
])
const spin = <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden />

function validPage(page: ReviewPage | undefined): page is ReviewPage {
  return !!page?.success && Number.isSafeInteger(page.total) && page.total >= 0 && typeof page.has_more === 'boolean' &&
    Array.isArray(page.reviews) && page.reviews.length <= pageSize && page.reviews.length <= page.total &&
    page.reviews.every(row => row?.id && row.chat_id && row.contact_id && typeof row.contact_name === 'string' &&
      typeof row.reason === 'string' && typeof row.can_resume === 'boolean' && Number.isFinite(Date.parse(row.updated_at)))
}

export function BotAIInbox(props: InboxProps) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope) || scope === 'server') return null
  if (!props.botId) return <p className="text-sm text-slate-600">Guarda el bot para consultar sus chats en pausa.</p>
  return <InboxPanel {...props} key={scope + ':' + props.botId} scope={scope} />
}

function InboxPanel({ botId, onCountChange, scope }: InboxProps & { scope: string }) {
  const path = '/api/bots/ai/' + encodeURIComponent(botId) + '/reviews'
  const { request, busy } = useBotPanelRequest(scope)
  const [page, setPage] = useState<ReviewPage>()
  const [offset, setOffset] = useState(0)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [confirm, setConfirm] = useState<Review>()
  const count = useRef(onCountChange)
  count.current = onCountChange

  const load = useCallback(async (start: number, background = false) => {
    let requested = start
    const fetchPage = () => request<ReviewPage>(background ? 'poll' : 'load', path + '?offset=' + requested, { background })
    let result = await fetchPage()
    // A concurrent resume may have removed the final item of a later page.
    if (requested > 0 && result?.success && validPage(result.data) && !result.data.reviews.length) {
      requested = Math.max(0, Math.floor((result.data.total - 1) / pageSize) * pageSize)
      result = await fetchPage()
    }
    if (!result) return
    if (!result.success || !validPage(result.data) || (!result.data.reviews.length && result.data.total)) {
      if (result.status === 403 || result.status === 404) {
        setPage(undefined)
        count.current?.(0)
      }
      setError(result.status === 403 ? 'Necesitas acceso a Bots, Chats y Eventos para revisar las conversaciones.' :
        result.status === 404 ? 'El bot ya no está disponible.' : 'No se pudo actualizar la lista de chats.')
      return
    }
    setOffset(requested)
    setPage(result.data)
    setError('')
    count.current?.(result.data.total)
  }, [path, request])

  useEffect(() => { void load(0) }, [load])
  useEffect(() => {
    if (confirm || !page) return
    const refresh = () => { if (!document.hidden) void load(offset, true) }
    const timer = window.setInterval(refresh, 30_000)
    window.addEventListener('focus', refresh)
    return () => {
      window.clearInterval(timer)
      window.removeEventListener('focus', refresh)
    }
  }, [load, confirm, offset, page])

  const resume = async () => {
    if (!confirm?.can_resume || busy) return
    const result = await request<{ success: boolean }>('resume', path + '/' + encodeURIComponent(confirm.id) + '/resume', {
      method: 'POST', body: { updated_at: confirm.updated_at },
    })
    if (!result) return
    setConfirm(undefined)
    if (!result.success || !result.data?.success) {
      setNotice('')
      setError(result.status === 409
        ? 'La conversación cambió o el contacto tiene mensajes bloqueados. Actualiza y revisa el chat antes de reanudar.'
        : 'No se pudo confirmar la reanudación. Actualiza la lista antes de intentarlo de nuevo.')
      return
    }
    if (page) {
      const total = Math.max(0, page.total - 1)
      setPage({ ...page, total, reviews: page.reviews.filter(row => row.id !== confirm.id) })
      count.current?.(total)
    }
    setNotice('Pausa retirada. El bot podrá responder cuando llegue un mensaje nuevo y esté activo.')
    await load(offset)
  }

  return (
    <section aria-label="Chats en pausa" className="min-w-0 space-y-4 text-sm text-slate-700">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="inline-flex items-center gap-2 text-base font-semibold text-slate-900">
          <Inbox className="h-5 w-5 text-emerald-700" aria-hidden /> Chats en pausa
          {page && <span className="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium tabular-nums">{page.total}</span>}
        </h2>
        {!error && <button type="button" className={button + ' text-slate-600 hover:bg-slate-50'} disabled={!!busy} onClick={() => void load(offset)}>
          {busy === 'load' ? spin : <RefreshCw className="h-4 w-4" aria-hidden />} Actualizar
        </button>}
      </div>
      {notice && <p role="status" className="rounded-xl bg-emerald-50 p-3 text-emerald-800">{notice}</p>}
      {error && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl bg-rose-50 p-3" role="alert">
          <span className="min-w-0 flex-[1_1_180px] text-rose-800">{error}</span>
          <button type="button" className={secondary} disabled={!!busy} onClick={() => void load(offset)}>
            {busy && spin} Reintentar
          </button>
        </div>
      )}
      {!page && !error && <p role="status" className="inline-flex items-center gap-2 text-slate-600">{spin} Consultando chats…</p>}
      {page?.total === 0 && !error && (
        <div className="flex flex-col items-center gap-2 py-8 text-center">
          <span className="rounded-2xl bg-emerald-50 p-3 text-emerald-700"><CheckCheck className="h-6 w-6" aria-hidden /></span>
          <p className="font-semibold text-slate-900">Todo al día</p>
          <p className="max-w-xs leading-relaxed text-slate-600">Cuando alguien pida hablar con una persona o necesites intervenir, verás el chat aquí.</p>
        </div>
      )}
      {page && page.total > 0 && <>
        <p className="text-slate-600">El bot no responde ni hace seguimientos en estos chats. Abre la conversación antes de devolverle la atención.</p>
        <ul className="divide-y divide-slate-100 border-y border-slate-200">
          {page.reviews.map(row => {
            const reason = reasons.get(row.can_resume ? row.reason : 'opt_out') ?? { label: 'Requiere atención', icon: MessageSquare, color: 'bg-slate-100 text-slate-700' }
            const Icon = reason.icon
            const name = row.contact_name.trim() || 'Contacto sin nombre'
            return (
              <li key={row.id} className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
                <div className="min-w-0 flex-[1_1_215px] space-y-1.5">
                  <p className="font-semibold text-slate-900 [overflow-wrap:anywhere]">{name}</p>
                  <div className="flex flex-wrap items-center gap-2">
                    <span className={'inline-flex items-center gap-1.5 rounded-lg px-2 py-1 text-xs font-medium ' + reason.color}>
                      <Icon className="h-3.5 w-3.5 shrink-0" aria-hidden />{reason.label}
                    </span>
                    <time dateTime={row.updated_at} className="text-xs text-slate-600">{timestamp.format(new Date(row.updated_at))}</time>
                  </div>
                </div>
                <div className="flex max-w-full flex-wrap items-center gap-1.5">
                  <a href={'/dashboard/chats?open=' + encodeURIComponent(row.chat_id)} target="_blank" rel="noopener noreferrer"
                    aria-label={'Abrir chat de ' + name + ' en otra pestaña'} className={secondary}>
                    Abrir chat <ExternalLink className="h-3.5 w-3.5" aria-hidden />
                  </a>
                  {row.can_resume && (
                    <button type="button" className={button + ' text-emerald-800 hover:bg-emerald-50'}
                      disabled={!!busy || !!error} aria-label={'Reanudar bot para ' + name}
                      onClick={() => { setNotice(''); setConfirm(row) }}>
                      <Play className="h-3.5 w-3.5" aria-hidden /> Reanudar
                    </button>
                  )}
                </div>
              </li>
            )
          })}
        </ul>
        {(offset > 0 || page.has_more) && (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs tabular-nums text-slate-600">{offset + 1}–{offset + page.reviews.length} de {page.total}</span>
            <div className="flex flex-wrap gap-2">
              <button type="button" className={secondary} disabled={!!busy || !offset} onClick={() => void load(offset - pageSize)}>
                <ChevronLeft className="h-4 w-4" aria-hidden /> Anterior
              </button>
              <button type="button" className={secondary} disabled={!!busy || !page.has_more} onClick={() => void load(offset + pageSize)}>
                Siguiente <ChevronRight className="h-4 w-4" aria-hidden />
              </button>
            </div>
          </div>
        )}
      </>}
      {confirm && (
        <EditorConfirmDialog title="¿Devolver el chat al bot?" onCancel={() => { if (!busy) setConfirm(undefined) }}
          actions={<>
            <button type="button" className={secondary} disabled={!!busy} onClick={() => setConfirm(undefined)}>Cancelar</button>
            <button type="button" className={primary} disabled={!!busy} onClick={() => void resume()}>
              {busy && spin} Reanudar bot
            </button>
          </>}>
          <p className="[overflow-wrap:anywhere]">Si el bot está activo, podrá responder al próximo mensaje de <strong>{confirm.contact_name || 'este contacto'}</strong>. Al reanudar, no se envía ningún mensaje.</p>
        </EditorConfirmDialog>
      )}
    </section>
  )
}

export default BotAIInbox
