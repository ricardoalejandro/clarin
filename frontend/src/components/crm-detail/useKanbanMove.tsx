'use client'

import { useCallback, useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { createPortal } from 'react-dom'
import { ArrowRightLeft, Check, Loader2, MoveRight, X } from 'lucide-react'
import { api } from '@/lib/api'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-window/OperationalOverlayContext'
import { fallbackOperationalOperationId } from '@/components/drag-interaction/operationalDragStack'
import { CRM_PIPELINE_UNASSIGNED_STAGE_ID } from './crmPipelineDrag'
import { kanbanScope, requiresStageReview, stageID, toggleKanbanSelection, type KanbanBatch, type KanbanColumn, type KanbanDestination, type KanbanScope } from './kanbanSelection'

type Options = {
  eventId?: string
  query: string
  ready: boolean
  enabled: boolean
  columns: KanbanColumn[]
  destinations: KanbanDestination[]
  selected: Set<string>
  setSelected: Dispatch<SetStateAction<Set<string>>>
  setSelectionMode: Dispatch<SetStateAction<boolean>>
  optimistic: (ids: string[], target: KanbanDestination) => () => void
  refresh: () => Promise<unknown>
}

type Result = {
  count: number; matched: number; reopened: number; stage_name: string; stage_type: string
  stage_id: string | null; review?: string
}
type Draft = { batch: KanbanBatch; operationId: string; target?: KanbanDestination }
const buttonClass = 'inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-xl border border-slate-200 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50'
const primary = buttonClass + ' !border-emerald-600 !bg-emerald-600 !text-white hover:!bg-emerald-700'

export function MoveColumnButton({ name, onMove }: { name: string; onMove: () => void }) {
  return <button type="button" aria-label={`Mover todos de ${name}`} title="Mover toda la columna con los filtros actuales" onClick={onMove}
    className="-my-1 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-lg text-slate-600 hover:bg-white/80 focus-visible:ring-2 focus-visible:ring-emerald-500 max-sm:-my-3 max-sm:h-11 max-sm:w-11">
    <ArrowRightLeft className="h-4 w-4" />
  </button>
}

export function useKanbanMove({ query, eventId, ready, enabled, columns, destinations, selected, setSelected, setSelectionMode, optimistic, refresh }: Options) {
  const [draft, setDraft] = useState<Draft | null>(null)
  const [review, setReview] = useState<Result | null>(null)
  const [reason, setReason] = useState('')
  const [search, setSearch] = useState('')
  const [settledSearch, setSettledSearch] = useDebouncedValue('')
  const [busy, setBusy] = useState(false)
  const [reviewing, setReviewing] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [retry, setRetry] = useState(0)
  const anchor = useRef<string | undefined>(undefined)
  const saving = useRef(false)
  const dialog = useRef<HTMLDivElement>(null)
  const scopeKey = JSON.stringify([eventId || '', query, enabled])
  const latest = useRef({ scopeKey, refresh })
  latest.current = { scopeKey, refresh }
  const endpoint = eventId ? `/api/events/${eventId}/participants/bulk-stage` : '/api/leads/batch/stage'
  const unit = eventId ? 'participantes' : 'oportunidades'
  const targets = [...destinations, { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, name: 'Sin etapa', color: '#64748b', stage_type: 'active' }]
  const clearSelection = useCallback(() => {
    anchor.current = undefined
    setSelected(new Set())
    setSelectionMode(false)
  }, [setSelected, setSelectionMode])

  useEffect(() => {
    setDraft(null)
    setError('')
    setNotice('')
    anchor.current = undefined
    latest.current.scopeKey = scopeKey
  }, [scopeKey])
  useEffect(() => () => { latest.current.scopeKey = '' }, [])
  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 4000)
    return () => window.clearTimeout(timer)
  }, [notice])
  useEffect(() => { if (!selected.size) anchor.current = undefined }, [selected])

  const toggle = (id: string, shift = false) => {
    if (saving.current || !ready) return
    const order = columns.flatMap(column => column.cards.map(card => card.id))
    const previous = anchor.current
    if (!shift || !previous) anchor.current = id
    setSelectionMode(true)
    setSelected(current => toggleKanbanSelection(current, id, order, previous, shift))
  }
  const close = () => {
    if (saving.current) return
    setDraft(null)
    setError('')
  }
  useAccessibleDialog(Boolean(draft), dialog, close)

  const send = async (current: Draft, target: KanbanDestination, prepared?: Result) => {
    if (saving.current || !enabled || !ready || latest.current.scopeKey !== scopeKey) return
    saving.current = true
    setBusy(true)
    setError('')
    const payload = {
      ...current.batch.body, stage_id: stageID(target.id), operation_id: current.operationId,
      ...(prepared ? { review: prepared.review, close_reason: reason.trim() } : {}),
    }
    // A direct drag has an exact set in memory. For an entire filtered
    // column, only the server knows which unloaded rows match the query.
    const rollback = !prepared ? optimistic(current.batch.cards.map(card => card.id), target) : undefined
    try {
      const response = await api<{ success: boolean; result: Result }>(`${endpoint}?board=1&${query}`, {
        method: 'PATCH', body: JSON.stringify(payload),
      })
      if (latest.current.scopeKey !== scopeKey) {
        if (response.success && latest.current.scopeKey) void latest.current.refresh()
        return
      }
      if (!response.success || !response.data?.success || !response.data.result) {
        rollback?.()
        setError(response.error || 'No se pudo confirmar el movimiento. Revisa el tablero antes de reintentar.')
        if (!response.status || response.status >= 500 || response.status === 409) {
          setReview(null)
          await latest.current.refresh()
        }
        return
      }
      const result = response.data.result
      setDraft(null)
      clearSelection()
      setNotice(`${result.count === 1 ? '1 tarjeta movida' : result.count + ' tarjetas movidas'} a ${result.stage_name}.`)
      await latest.current.refresh()
    } finally {
      saving.current = false
      setBusy(false)
    }
  }

  const begin = (scope: KanbanScope, columnId?: string, dragTo?: string, operationId?: string) => {
    if (!enabled || !ready || saving.current) return
    const batch = kanbanScope(scope, columns, selected, columnId)
    if (!batch) { setError('Revisa las tarjetas visibles antes de moverlas.'); return }
    const target = targets.find(option => option.id === dragTo)
    const current = { batch, operationId: operationId || crypto.randomUUID?.() || fallbackOperationalOperationId(), target }
    if (target && batch.cards.every(card => (card.stage_id ?? null) === stageID(target.id))) return
    if (target && !requiresStageReview(batch, target, !eventId)) { void send(current, target); return }
    setError('')
    setSearch('')
    setSettledSearch('')
    setReason('')
    setReview(null)
    setDraft(current)
  }

  useEffect(() => {
    if (!draft?.target || !enabled || !ready) return
    const abort = new AbortController()
    setReviewing(true)
    setReview(null)
    setError('')
    const payload = { ...draft.batch.body, stage_id: stageID(draft.target.id), operation_id: draft.operationId }
    void api<{ success: boolean; result: Result }>(`${endpoint}/preview?board=1&${query}`, {
      method: 'POST', signal: abort.signal, body: JSON.stringify(payload),
    }).then(response => {
      if (abort.signal.aborted) return
      setReviewing(false)
      const result = response.data?.result
      if (!response.success || !response.data?.success || !result?.review || result.stage_id !== payload.stage_id || !Number.isInteger(result.count)) {
        setError(response.error || 'No pudimos verificar el conjunto de tarjetas.')
        return
      }
      setReview(result)
    })
    return () => abort.abort()
  }, [draft, enabled, ready, query, endpoint, retry])

  const visibleTargets = targets.filter(target =>
    (draft?.batch.body.scope !== 'column' || draft.batch.body.columns?.[0] !== stageID(target.id)) &&
    target.name.toLocaleLowerCase().includes(settledSearch.trim().toLocaleLowerCase()))
  const disabled = busy || !ready || !enabled
  const total = columns.reduce((sum, column) => sum + column.total, 0)
  const controls = <>
    <button type="button" className={primary} disabled={disabled || !selected.size} onClick={() => begin('selection')}><MoveRight className="h-4 w-4" />Mover selección</button>
    <button type="button" className={buttonClass} disabled={disabled || !total} onClick={() => begin('filtered')}>Mover todos ({total})</button>
  </>
  const surface = <>
    {!draft && (error || notice || busy) && <div className={`flex shrink-0 items-center justify-between gap-3 px-4 py-2 text-sm ${error ? 'bg-rose-50 text-rose-800' : 'bg-emerald-50 text-emerald-800'}`}>
      <span aria-live="polite">{error || (busy ? 'Moviendo las tarjetas…' : notice)}</span>
      {!busy && <button type="button" aria-label="Cerrar aviso" onClick={() => { setError(''); setNotice('') }}><X className="h-4 w-4" /></button>}
    </div>}
    {draft && createPortal(<div data-operational-confirmation className="fixed inset-0 flex items-center justify-center bg-slate-950/45 p-3 backdrop-blur-sm"
      style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.confirmation }} onMouseDown={e => { if (e.target === e.currentTarget) close() }}>
      <div ref={dialog} role="dialog" aria-modal="true" aria-labelledby="crm-move-title" tabIndex={-1} className="flex max-h-[92dvh] w-full max-w-md flex-col rounded-3xl bg-white shadow-2xl">
        <header className="flex shrink-0 items-center justify-between gap-3 border-b border-slate-100 px-5 py-3">
          <h2 id="crm-move-title" className="font-semibold text-slate-900">Mover {unit}</h2>
          <button type="button" onClick={close} disabled={busy} aria-label="Cerrar" className="inline-flex h-11 w-11 items-center justify-center rounded-xl hover:bg-slate-100"><X className="h-5 w-5" /></button>
        </header>
        <div className="min-h-0 space-y-3 overflow-y-auto px-5 py-4 text-sm text-slate-700">
          <p className="break-words font-medium">{draft.batch.title} · {review?.matched ?? draft.batch.total}</p>
          {draft.batch.body.scope !== 'selection' && <p className="text-xs leading-5 text-slate-600">Se aplican los filtros actuales e incluimos las tarjetas de todas las páginas.</p>}
          {draft.target ? <>
            {reviewing && <p aria-live="polite">Comprobando el total…</p>}
            {review && <div className="space-y-2" aria-live="polite">
              <p className="break-words rounded-xl bg-emerald-50 px-3 py-3 font-semibold text-emerald-900">{review.count ? `Mover ${review.count} a «${review.stage_name}»` : 'Todas las tarjetas ya están en el destino o dejaron de coincidir.'}</p>
              {review.matched > review.count && <p>{review.matched - review.count} ya en destino. Se conservarán sin cambios.</p>}
              {review.reopened > 0 && <p className="text-amber-800">Se reabrirán {review.reopened} oportunidades. Se quitarán la fecha y el motivo de cierre.</p>}
              {review.stage_type === 'won' && <p>Las oportunidades se cerrarán como ganadas.</p>}
              {review.stage_type === 'lost' && <label className="block font-medium">Motivo de pérdida para todas las oportunidades
                <textarea value={reason} disabled={busy} onChange={event => setReason(event.target.value)} required className="mt-2 block min-h-20 w-full rounded-xl border border-slate-200 p-3" />
              </label>}
            </div>}
            {error && <div role="alert" className="text-rose-700">{error} <button type="button" disabled={disabled} onClick={() => setRetry(value => value + 1)} className="font-semibold underline">Volver a comprobar</button></div>}
          </> : <>
            <p className="font-semibold">Etapa de destino</p>
            {targets.length > 8 && <input type="search" value={search} placeholder="Buscar etapa" aria-label="Buscar etapa" onChange={event => { setSearch(event.target.value); if (!event.target.value) setSettledSearch('') }} className="min-h-11 w-full rounded-xl border border-slate-200 px-3" />}
            {search !== settledSearch && <p aria-live="polite">Buscando…</p>}
            {visibleTargets.length === 0 && <p>No hay otras etapas disponibles.</p>}
            <div className="space-y-1">{visibleTargets.map(target => <button type="button" key={target.id} className="flex min-h-11 w-full items-center gap-2 rounded-xl px-3 py-2 text-left hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-500"
              onClick={() => { setReview(null); setDraft({ ...draft, target }) }}>
              <span className="h-3 w-3 shrink-0 rounded-full" style={{ background: target.color }} /><span className="min-w-0 break-words">{target.name}</span>
              {target.stage_type === 'won' && <span className="ml-auto text-xs text-emerald-700">Ganada</span>}
              {target.stage_type === 'lost' && <span className="ml-auto text-xs text-rose-700">Perdida</span>}
            </button>)}</div>
          </>}
        </div>
        <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-slate-100 px-5 py-3">
          <button type="button" disabled={busy} className={buttonClass} onClick={() => {
            if (!draft.target) { close(); return }
            setDraft({ ...draft, target: undefined }); setReview(null); setError(''); setReason('')
          }}>{draft.target ? 'Volver' : 'Cancelar'}</button>
          {draft.target && <button type="button" className={primary} disabled={disabled || !review?.count || reviewing || (review.stage_type === 'lost' && !reason.trim())} onClick={() => {
            if (draft.target && review) void send(draft, draft.target, review)
          }}>{busy ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}Confirmar movimiento</button>}
        </footer>
      </div>
    </div>, document.body)}
  </>
  return { controls, surface, toggle, busy, moveColumn: (id: string) => begin('column', id), drag: (target: string, operationId?: string) => begin('selection', undefined, target, operationId) }
}
