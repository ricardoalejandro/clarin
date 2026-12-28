'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { AlertCircle, CheckCheck, ChevronLeft, ChevronRight, History, Loader2, MessageSquare, RefreshCw, RotateCcw, UserRound, Users } from 'lucide-react'
import { api, subscribeWebSocket } from '@/lib/api'
import { useClarinRuntime } from '@/components/offline-v5/ClarinRuntimeProvider'
import { contactHint, contactName, reviewChanged, reviewTarget, type ReviewPage, type ReviewTarget, type ReviewView, type Suggestion } from './contactReview'
import { useReviewCount } from './ReviewCount'
import ReviewActions, { referenceLabel, reviewMembers, type Inspect, type Member } from './ReviewActions'
import { contactPrefixLengths } from './ContactReference'

const views: Array<[ReviewView, string]> = [['pending', 'Pendientes'], ['conflict', 'Conflictos'], ['low', 'Baja confianza'], ['dismissed', 'Descartadas'], ['all', 'Todas'], ['history', 'Historial']]
const levels = {
  high: ['Alta', 'bg-emerald-50 text-emerald-800'],
  medium: ['Media', 'bg-sky-50 text-sky-800'],
  low: ['Baja', 'bg-slate-100 text-slate-700'],
  conflict: ['Conflicto', 'bg-rose-50 text-rose-800'],
}
const PAGE_SIZE = 25
export type ReviewLocation = { view: ReviewView; offset: number }
type QueueProps = {
  location: ReviewLocation
  navigate: (location: ReviewLocation) => void
  open: (target: ReviewTarget, group: Suggestion, members: Member[]) => void
  inspect: Inspect
  busy: boolean
  onBusy: (busy: boolean) => void
}

export default function ReviewQueue({ location, navigate, open, inspect, busy, onBusy }: QueueProps) {
  const { view, offset } = location
  const { requireOnline } = useClarinRuntime()
  const { refresh } = useReviewCount()
  const [retry, setRetry] = useState(0)
  const [page, setPage] = useState<ReviewPage>()
  const lengths = useMemo(() => contactPrefixLengths(page?.groups.flatMap(group => group.contacts.map(c => c.contact.id)) ?? []), [page])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [decision, setDecision] = useState<Suggestion>()
  const [decisionError, setDecisionError] = useState('')
  const write = useRef<AbortController | null>(null)
  useEffect(() => {
    const unsubscribe = subscribeWebSocket(msg => { if (reviewChanged(msg)) setRetry(n => n + 1) })
    return () => { unsubscribe(); write.current?.abort(); write.current = null }
  }, [])
  useEffect(() => {
    const controller = new AbortController()
    const timeout = window.setTimeout(() => {
      controller.abort()
      setLoading(false)
      setError('La consulta tardó demasiado.')
    }, 30_000)
    setError('')
    setLoading(true)
    const query = new URLSearchParams({ view, offset: String(offset), limit: String(PAGE_SIZE) })
    void api<ReviewPage>('/api/contacts/duplicates?' + query, { signal: controller.signal, cache: 'no-store' }).then(result => {
      clearTimeout(timeout)
      if (controller.signal.aborted) return
      const data = result.data
      setLoading(false)
      if (!result.success || !data || !Number.isSafeInteger(data.total) || (data.total > offset && (view === 'history'
        ? !Array.isArray(data.history)
        : !Array.isArray(data.groups) || data.groups.some(g => !g?.contacts?.length || g.contacts.some(c => !c?.contact?.id))))) {
        setError(result.error || 'No se pudo cargar esta página. Vuelve a intentarlo.')
        return
      }
      if (offset && offset >= data.total) {
        navigate({ view, offset: Math.max(0, Math.ceil(data.total / PAGE_SIZE) - 1) * PAGE_SIZE })
        return
      }
      setPage({ ...data, groups: data.groups ?? [], history: data.history ?? [] })
    })
    return () => { controller.abort(); clearTimeout(timeout) }
  }, [offset, retry, view, navigate])

  const decide = async (group: Suggestion) => {
    if (write.current || !requireOnline('Guardar revisión')) return
    const controller = new AbortController()
    write.current = controller
    onBusy(true)
    setDecisionError('')
    const timeout = window.setTimeout(() => controller.abort(), 30_000)
    const response = await api<{ success: boolean }>('/api/contacts/duplicates/decision', {
      method: 'POST', body: JSON.stringify({ group_key: group.group_key, action: group.dismissed ? 'restore' : 'dismiss' }),
      signal: controller.signal,
    })
    clearTimeout(timeout)
    if (write.current !== controller) return
    write.current = null
    onBusy(false)
    if (!response.success || !response.data?.success) {
      setDecisionError(controller.signal.aborted ? 'La operación tardó demasiado. Actualiza para comprobar el resultado.' : response.error || 'No se pudo confirmar la decisión. Actualiza para comprobar el resultado.')
      return
    }
    setDecision(undefined)
    setNotice(group.dismissed ? 'Se restauró la sugerencia.' : 'Sugerencia descartada. Puedes restaurarla desde Descartadas.')
    setPage(prev => prev && ({ ...prev, groups: prev.groups.filter(g => g.group_key !== group.group_key) }))
    refresh()
    setRetry(n => n + 1)
  }

  return <>
    <div className="shrink-0 border-b border-slate-100 bg-white px-3 py-2 sm:px-5">
      <div className="flex flex-wrap items-center gap-1" role="group" aria-label="Mostrar revisiones">
        {views.map(([value, label]) => <button key={value} type="button" disabled={busy} aria-pressed={view === value} onClick={() => navigate({ view: value, offset: 0 })}
          className={`inline-flex min-h-10 items-center gap-1.5 rounded-xl px-2.5 text-xs font-semibold transition-colors [@media(pointer:coarse)]:min-h-11 ${view === value ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-100'}`}>
          {value === 'history' && <History className="h-3.5 w-3.5" />}{label}
        </button>)}
      </div>
    </div>
    <div className="min-h-0 flex-1 overflow-y-auto bg-slate-50/60 px-3 py-3 sm:px-5">
      <div className="mx-auto max-w-5xl space-y-3">
        <div className="flex items-center justify-between gap-2 text-xs text-slate-600">
          <p>{view === 'pending' ? 'Alta y media confianza. Marca las fichas que quieras comparar.' : view === 'history' ? 'Unificaciones realizadas en esta cuenta.' : view === 'conflict' ? 'Aclara las diferencias en los datos de origen antes de continuar.' : view === 'dismissed' ? 'Restaura una sugerencia para volver a revisarla.' : 'Revisa cada coincidencia antes de unificar.'}</p>
          <button type="button" disabled={busy || loading} className="grid h-10 w-10 shrink-0 place-items-center rounded-xl hover:bg-slate-100" aria-label="Actualizar revisiones" onClick={() => setRetry(n => n + 1)}><RefreshCw className={`h-4 w-4 ${loading ? 'motion-safe:animate-spin' : ''}`} /></button>
        </div>
        {notice && <p role="status" className="rounded-xl bg-emerald-50 p-3 text-sm text-emerald-800">{notice}</p>}
        {error && <div role="alert" className="rounded-xl bg-rose-50 p-3 text-sm text-rose-800">{error} <button type="button" className="font-semibold underline" onClick={() => setRetry(n => n + 1)}>Reintentar</button></div>}
        {!page && loading && <p role="status" className="flex items-center justify-center gap-2 py-12 text-sm text-slate-600"><Loader2 className="h-4 w-4 motion-safe:animate-spin" />Cargando revisiones…</p>}
        {page?.total === 0 && !loading && !error && <div className="py-12 text-center text-sm text-slate-600"><CheckCheck className="mx-auto mb-2 h-7 w-7 text-emerald-600" /><p className="font-semibold text-slate-800">{view === 'history' ? 'Aún no hay unificaciones' : 'No hay casos en esta sección'}</p>{view === 'pending' && <p className="mt-1">También puedes marcar contactos desde el directorio.</p>}</div>}
        {view === 'history' ? page?.history.map(entry => <article key={entry.id} className="flex flex-wrap items-center justify-between gap-2 rounded-2xl border border-slate-200 bg-white px-4 py-3 text-sm [overflow-wrap:anywhere]">
          <div><h3 className="font-semibold text-slate-800">{entry.name}</h3><p className="text-xs text-slate-600">{entry.kind === 'chats' ? 'Historiales agrupados' : entry.sources + ' contactos unificados'} · {entry.actor}</p></div>
          <time dateTime={entry.created_at} className="text-xs text-slate-500">{new Date(entry.created_at).toLocaleString('es', { dateStyle: 'medium', timeStyle: 'short' })}</time>
        </article>) : page?.groups.map(group => <SuggestionRow key={group.group_key} group={group} open={open} inspect={inspect} lengths={lengths} disabled={busy || loading || !!error}
          deciding={decision?.group_key === group.group_key} decisionError={decisionError} onDecide={() => { setDecisionError(''); setDecision(group) }}
          cancel={() => setDecision(undefined)} save={() => void decide(group)} />)}
      </div>
    </div>
    {!!page?.total && <div className="flex shrink-0 items-center gap-1 border-t border-slate-200 bg-white px-4 py-1 text-xs text-slate-600">
      <span className="mr-auto tabular-nums">{offset + 1}–{Math.min(offset + PAGE_SIZE, page.total)} de {page.total}</span>
      <button type="button" aria-label="Página anterior" disabled={busy || offset === 0} onClick={() => navigate({ view, offset: offset - PAGE_SIZE })} className="grid h-11 w-11 place-items-center rounded-lg hover:bg-slate-50 disabled:opacity-30"><ChevronLeft className="h-4 w-4" /></button>
      <button type="button" aria-label="Página siguiente" disabled={busy || offset + PAGE_SIZE >= page.total} onClick={() => navigate({ view, offset: offset + PAGE_SIZE })} className="grid h-11 w-11 place-items-center rounded-lg hover:bg-slate-50 disabled:opacity-30"><ChevronRight className="h-4 w-4" /></button>
    </div>}
  </>
}

function SuggestionRow({ group, open, inspect, lengths, disabled, deciding, decisionError, onDecide, cancel, save }: {
  group: Suggestion; open: QueueProps['open']; disabled: boolean; deciding: boolean; decisionError: string
  inspect: Inspect
  lengths: Map<string, number>
  onDecide: () => void; cancel: () => void; save: () => void
}) {
  const [checked, setChecked] = useState<string[]>([])
  const members = reviewMembers(group.contacts.map(c => c.contact.id), lengths)
  const split = group.kind === 'chats'
  const conflict = group.confidence === 'conflict'
  const target = reviewTarget(group.contacts.map(c => c.contact.id).filter(id => split || checked.includes(id)), group.kind, group.recommended_keep_id)
  const [label, color] = levels[group.confidence] || levels.low
  const Icon = split ? MessageSquare : Users
  return <article className="space-y-3 rounded-2xl border border-slate-200 bg-white p-3 shadow-sm [overflow-wrap:anywhere] sm:p-4">
    <div className="flex flex-wrap items-center gap-2">
      <Icon className="h-4 w-4 text-slate-500" /><h3 className="text-sm font-semibold text-slate-900">{split ? 'Historial dividido' : 'Posibles duplicados'}</h3>
      <span className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${color}`}>{conflict ? label : 'Confianza ' + label.toLowerCase()}</span>
      {group.dismissed && <span className="text-xs font-medium text-slate-500">Descartada</span>}
    </div>
    <p className="text-sm text-slate-600">{group.reason}</p>
    <div className="grid gap-2 [grid-template-columns:repeat(auto-fit,minmax(min(100%,15rem),1fr))]">
      {group.contacts.map(({ contact, counts }, index) => {
        const selected = checked.includes(contact.id)
        const selectable = !split && !group.dismissed
        return <div key={contact.id} className={`flex min-w-0 flex-col rounded-xl border ${selected ? 'border-emerald-500 bg-emerald-50/60' : 'border-slate-200 bg-slate-50/50'}`}>
          <label className={`flex flex-1 items-center gap-3 rounded-t-xl p-3 ${selectable ? 'cursor-pointer hover:bg-emerald-50/60' : ''}`}>
            {selectable ? <input type="checkbox" aria-label={'Comparar ' + contactName(contact)} aria-description={referenceLabel(members[index])} checked={selected} disabled={disabled || deciding} className="h-4 w-4 shrink-0 accent-emerald-600" onChange={() => setChecked(prev => selected ? prev.filter(id => id !== contact.id) : [...prev, contact.id])} /> : <UserRound className="h-4 w-4 shrink-0 text-slate-400" />}
            <span className="min-w-0">
              <span className="block text-xs font-medium text-slate-600">Ficha {members[index].number}</span>
              <span className="block text-sm font-semibold text-slate-900">{contactName(contact)}</span>
              <span className="block text-xs leading-5 text-slate-600">{contactHint(contact)}{counts?.chats > 0 && ' · ' + counts.chats + (counts.chats === 1 ? ' chat' : ' chats')}{counts?.leads > 0 && ' · ' + counts.leads + (counts.leads === 1 ? ' oportunidad' : ' oportunidades')}</span>
            </span>
          </label>
          <ReviewActions member={members[index]} members={members} inspect={inspect} disabled={disabled} />
        </div>
      })}
    </div>
    {deciding ? <div className="space-y-2 rounded-xl bg-slate-50 p-3 text-sm text-slate-700">
      <p>{group.dismissed ? '¿Volver a mostrar este caso en las sugerencias de la cuenta?' : 'Este caso dejará de aparecer en la cuenta hasta que haya nueva evidencia o lo restaures. Las fichas quedarán intactas.'}</p>
      {decisionError && <p role="alert" className="text-rose-700">{decisionError}</p>}
      <div className="flex flex-wrap items-center justify-end gap-2">
        <button type="button" disabled={disabled} className="min-h-11 px-3 font-medium" onClick={cancel}>Cancelar</button>
        <button type="button" disabled={disabled} className="min-h-11 rounded-xl bg-slate-800 px-3 font-semibold text-white disabled:opacity-50" onClick={save}>{group.dismissed ? 'Restaurar sugerencia' : 'Descartar sugerencia'}</button>
      </div>
    </div> : <div className="flex flex-wrap items-center justify-end gap-2">
      {!conflict && (split || group.contacts.length === 2) && <button type="button" disabled={disabled} className="mr-auto inline-flex min-h-11 items-center gap-1.5 rounded-xl px-1 text-xs font-semibold text-slate-600 hover:text-slate-900 disabled:opacity-50" onClick={onDecide}>
        {group.dismissed ? <><RotateCcw className="h-4 w-4" />Restaurar</> : split ? 'Descartar sugerencia' : 'Son personas distintas'}
      </button>}
      {conflict && <span className="mr-auto inline-flex items-center gap-1.5 text-xs font-semibold text-rose-700"><AlertCircle className="h-4 w-4" />Unificación bloqueada</span>}
      {!group.dismissed && <button type="button" disabled={!target || disabled} className="inline-flex min-h-11 items-center gap-1 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800 disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-500" onClick={() => target && open(target, group, members)}>
        {split ? 'Revisar historiales' : 'Revisar'}<ChevronRight className="h-4 w-4" />
      </button>}
    </div>}
  </article>
}
