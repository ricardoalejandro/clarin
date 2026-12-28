'use client'

import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { AlertTriangle, ArrowLeft, CheckCircle2, Loader2, Merge, RefreshCw } from 'lucide-react'
import OperationalWindowShell from '@/components/operational-window/OperationalWindowShell'
import { useClarinRuntime } from '@/components/offline-v5/ClarinRuntimeProvider'
import { api, subscribeWebSocket } from '@/lib/api'
import { getAuthScope, subscribeAuthScope } from '@/lib/authScope'
import { confirmation, contactName, initialDraft, invalidatesPreview, missingChoice, readPreview, reviewTarget, type Preview, type ReviewContact, type ReviewDraft, type ReviewTarget, type Suggestion } from './contactReview'
import { useReviewCount } from './ReviewCount'
import ReviewQueue, { type ReviewLocation } from './ReviewQueue'
import ReviewComparison from './ReviewComparison'
import ReviewInspector from './ReviewInspector'
import { ContactLink, reviewMembers, type Inspect, type Member } from './ReviewActions'

type Props = {
  storageScope: string
  manualIds?: Set<string>
  onRemove: (id: string) => void
  onClose: () => void
  onMerged: () => void
}
type Receipt = { contact: ReviewContact; replayed: boolean }
type Plan = { target: ReviewTarget; preview: Preview; draft: ReviewDraft }
const primary = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white transition hover:bg-emerald-800 disabled:cursor-not-allowed disabled:bg-slate-200 disabled:text-slate-500'
const secondary = 'inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl px-2 text-sm font-medium text-slate-600 transition hover:bg-slate-100 disabled:opacity-50'

export default function ContactReviewWindow(props: Props) {
  const [scope] = useState(getAuthScope)
  const [invalidated, invalidate] = useState(false)
  useEffect(() => subscribeAuthScope(() => {
    if (scope !== getAuthScope()) {
      invalidate(true)
      props.onClose()
    }
  }), [scope, props.onClose])
  return invalidated ? null : <ActiveReviewWindow {...props} />
}

const expired = 'La revisión venció. Actualiza la comparación antes de confirmar.'

function ActiveReviewWindow({ storageScope, manualIds, onRemove, onClose, onMerged }: Props) {
  const { refresh } = useReviewCount()
  const { requireOnline, isOffline } = useClarinRuntime()
  const [location, navigate] = useState<ReviewLocation>({ view: 'pending', offset: 0 })
  const [source, setSource] = useState<Suggestion>()
  const [order, setOrder] = useState(() => reviewMembers([...(manualIds ?? [])]))
  const [inspection, setInspection] = useState<{ current: Member; members: Member[] }>()
  const trigger = useRef<HTMLButtonElement | null>(null)
  const review = useRef<HTMLDivElement>(null)
  const inspect: Inspect = (current, members, button) => {
    trigger.current = button
    setInspection({ current, members })
  }
  useLayoutEffect(() => {
    if (!inspection && trigger.current) {
      const fallback = !trigger.current.isConnected || trigger.current.matches(':disabled')
      const action = fallback ? review.current?.querySelector<HTMLElement>('button:not(:disabled)') : trigger.current
      action?.focus({ preventScroll: true })
      trigger.current = null
    }
  }, [inspection])
  const [target, setTarget] = useState(() => manualIds ? reviewTarget([...manualIds]) : null)
  const [plan, setPlan] = useState<Plan>()
  const [loading, setLoading] = useState(Boolean(target))
  const [busy, setBusy] = useState(false)
  const [changed, setChanged] = useState(false)
  const [error, setError] = useState('')
  const [stale, setStale] = useState('')
  const [uncertain, setUncertain] = useState(false)
  const [receipt, setReceipt] = useState<Receipt>()
  const write = useRef<AbortController | null>(null)
  const read = useRef<AbortController | null>(null)
  const content = useRef<HTMLDivElement>(null)
  const active = plan?.target === target ? plan : undefined
  const expires = Date.parse(active?.preview.expires_at ?? '')
  const split = target?.kind === 'chats'
  const title = receipt ? 'Revisión completada' : !target ? 'Revisión de contactos' : split ? 'Agrupar historiales' : 'Unificar contactos'
  const guard = () => !busy && ((!changed && !uncertain) || window.confirm(uncertain
    ? 'Aún no se confirmó el resultado. Si sales, consulta el historial antes de repetir la operación. ¿Salir de la revisión?'
    : 'Se descartarán los cambios en los datos, las etiquetas y las elecciones de Google y eventos de esta propuesta. ¿Continuar?'))
  const go = (next: ReviewTarget | null, group?: Suggestion) => {
    read.current?.abort()
    setPlan(undefined)
    setLoading(Boolean(next))
    setChanged(false)
    setError('')
    setStale('')
    setUncertain(false)
    setTarget(next)
    setSource(group)
    setReceipt(undefined)
  }
  const back = () => {
    if (!guard()) return
    if (manualIds) onClose()
    else go(null)
  }

  useEffect(() => () => { write.current?.abort(); write.current = null }, [])
  useEffect(() => {
    if (!target || receipt) return
    const controller = new AbortController()
    read.current = controller
    const scope = getAuthScope()
    const timeout = window.setTimeout(() => {
      controller.abort()
      setLoading(false)
      setError('La consulta tardó demasiado. Vuelve a intentarlo.')
    }, 30_000)
    const unsubscribe = subscribeWebSocket(msg => {
      if (scope !== getAuthScope() || write.current || !invalidatesPreview(msg, target)) return
      clearTimeout(timeout)
      controller.abort()
      setLoading(false)
      setStale('Cambió la información de origen. Revisa de nuevo antes de confirmar.')
    })
    void api<{ preview: Preview }>('/api/contacts/merge/preview', {
      method: 'POST', body: JSON.stringify(target), signal: controller.signal, cache: 'no-store',
    }).then(result => {
      clearTimeout(timeout)
      if (controller.signal.aborted || scope !== getAuthScope()) return
      setLoading(false)
      const preview = result.success && readPreview(target, result.data?.preview)
      if (!preview) {
        setError(result.error || 'La comparación está incompleta. Vuelve a intentarlo.')
        return
      }
      setPlan({ target, preview, draft: initialDraft(preview) })
    })
    return () => {
      controller.abort()
      clearTimeout(timeout)
      unsubscribe()
    }
  }, [target, receipt])

  useEffect(() => {
    if (content.current) content.current.scrollTop = 0
  }, [target, receipt])

  useEffect(() => {
    if (!Number.isFinite(expires) || receipt || stale || uncertain || busy) return
    const check = () => { if (Date.now() >= expires && !write.current) setStale(expired) }
    const timeout = window.setTimeout(check, Math.max(0, expires - Date.now()))
    window.addEventListener('focus', check)
    return () => { clearTimeout(timeout); window.removeEventListener('focus', check) }
  }, [expires, receipt, stale, uncertain, busy])

  // A lost response can follow a committed write. Freeze the reviewed payload
  // and retry the same server token until its receipt or rejection is known.
  async function save() {
    if (write.current || !active || !target || (!uncertain && stale) || !requireOnline('Confirmar revisión')) return
    if (!uncertain && Date.now() >= expires) { setStale(expired); return }
    const payload = confirmation(target, active.preview, active.draft)
    if (!payload) return
    const controller = new AbortController()
    const scope = getAuthScope()
    write.current = controller
    setBusy(true)
    setError('')
    const timeout = window.setTimeout(() => controller.abort(), 45_000)
    const result = await api<Receipt>('/api/contacts/merge', {
      method: 'POST', body: JSON.stringify(payload), signal: controller.signal, cache: 'no-store',
    })
    clearTimeout(timeout)
    if (write.current !== controller || scope !== getAuthScope()) return
    write.current = null
    setBusy(false)
    if (result.success && result.data?.contact?.id === target.keep_id) {
      setReceipt(result.data)
      setChanged(false)
      setUncertain(false)
      onMerged()
      refresh()
    } else if (!result.status || result.status >= 500 || result.success) {
      setUncertain(true)
      setError('No se pudo comprobar el resultado. Reintenta con la misma revisión para recuperar la confirmación sin duplicar la operación.')
    } else {
      setUncertain(false)
      setStale(result.error || 'La revisión ya no está disponible. Actualiza los datos antes de continuar.')
    }
  }

  let body: ReactNode
  if (receipt) {
    body = <div role="status" className="m-auto max-w-lg overflow-y-auto px-6 py-8 text-center [overflow-wrap:anywhere]">
      <CheckCircle2 className="mx-auto h-10 w-10 text-emerald-600" />
      <h3 className="mt-4 text-lg font-bold text-slate-900">{split ? 'Historiales agrupados' : 'Contactos unificados'}</h3>
      <p className="mt-2 text-sm text-slate-700">{contactName(receipt.contact)} · {split ? 'Se mantuvo una sola ficha.' : active?.preview.contacts.length + ' fichas en una'}</p>
      {receipt.replayed && <p className="mt-1 text-xs text-slate-600">La operación ya estaba guardada.</p>}
      <ContactLink id={receipt.contact.id} result />
      <div className="mt-6 flex flex-wrap justify-center gap-2">{!manualIds && <button className={secondary} onClick={back}>Volver a revisiones</button>}<button className={primary} onClick={onClose}>Finalizar</button></div>
    </div>
  } else if (!target) {
    body = <ReviewQueue key={location.view + location.offset} location={location} navigate={navigate} busy={busy} onBusy={setBusy}
      open={(next, group, members) => { setOrder(members); go(next, group) }} inspect={inspect} />
  } else {
    const blocked = !!active?.preview.conflict
    const incomplete = active && !split && !blocked ? missingChoice(active.preview, active.draft) : ''
    const retry = !loading && (!active || (!!stale && !uncertain) || blocked)
    const failure = uncertain ? error : stale || error
    const selected = new Set([target.keep_id, ...target.merge_ids])
    const members = order.filter(member => selected.has(member.id))
    body = <>
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-1 border-b border-slate-100 px-3 text-xs text-slate-600 sm:px-5">
        <button type="button" disabled={busy} className={secondary} onClick={back}><ArrowLeft className="h-4 w-4" />{manualIds ? 'Volver a la selección' : 'Revisar después'}</button>
        <span className="font-medium">{split ? 'Solo historiales' : (target.merge_ids.length + 1) + ' fichas seleccionadas'}</span>
      </div>
      <div ref={content} className="min-h-0 flex-1 overflow-y-auto bg-slate-50/75 p-3 sm:p-5">
        {loading && <p role="status" className="flex items-center justify-center gap-2 py-12 text-sm text-slate-600"><Loader2 className="h-4 w-4 motion-safe:animate-spin" />Preparando la comparación…</p>}
        {active && <fieldset disabled={busy || uncertain || !!stale} className="min-w-0">
          <ReviewComparison preview={active.preview} draft={active.draft} split={split} reason={source?.reason}
            inspect={inspect} members={members}
            change={draft => { setPlan({ ...active, draft }); setChanged(true) }}
            keep={id => { if (guard()) go(reviewTarget([target.keep_id, ...target.merge_ids], target.kind, id), source) }}
            remove={id => {
              if (!guard()) return
              if (manualIds) onRemove(id)
              go(reviewTarget([target.keep_id, ...target.merge_ids].filter(member => member !== id)), source)
            }} />
        </fieldset>}
      </div>
      <div className="shrink-0 space-y-2 border-t border-slate-200 bg-white px-3 py-3 pb-[max(.75rem,env(safe-area-inset-bottom))] sm:px-5">
        {failure && <p role="alert" className="flex gap-2 text-sm text-rose-800"><AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />{failure}</p>}
        <div className="flex flex-wrap items-center justify-end gap-2">
          {active && !failure && <div className="mr-auto min-w-0 flex-1 basis-48 text-xs leading-5 text-slate-600">
            {isOffline ? 'Sin conexión. Vuelve a conectarte para verificar la revisión.' : incomplete ? <span className="font-semibold text-amber-800">{incomplete}</span> : blocked ? 'Resuelve el conflicto antes de continuar.' : split ? 'Se agruparán los historiales verificados. La ficha no cambiará.' : 'Se conservará una ficha y cada oportunidad seguirá siendo independiente. Esta acción es irreversible.'}
          </div>}
          {!loading && <button type="button" disabled={busy} className={secondary} onClick={() => { if (guard()) onClose() }}>Cancelar</button>}
          {retry ? <button type="button" className={primary} onClick={() => guard() && go({ ...target }, source)}><RefreshCw className="h-4 w-4" />{active ? 'Actualizar revisión' : 'Reintentar'}</button> :
            <button type="button" disabled={!active || busy || !!incomplete || isOffline} onClick={save} className={primary}>
              {busy && <Loader2 className="h-4 w-4 motion-safe:animate-spin" />}{busy ? 'Confirmando…' : uncertain ? 'Reintentar confirmación' : split ? 'Confirmar agrupación' : 'Confirmar unificación'}
            </button>}
        </div>
      </div>
    </>
  }

  return <OperationalWindowShell open storageKey="clarin:contacts-review" storageScope={storageScope}
    dataAttribute="contact-review" title={inspection ? 'Detalle de contacto' : title} eyebrow="Contactos" icon={Merge} defaultWidth={920} defaultHeight={790}
    minWidth={410} minHeight={500} dockedWidth={535} busy={busy} onRequestClose={() => {
      if (inspection) setInspection(undefined)
      else if (guard()) onClose()
    }}
    contentClassName="relative flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
    {/* Keep the scroll container and controls mounted at their original size while consulting a source. */}
    <div ref={review} className={'absolute inset-0 flex flex-col' + (inspection ? ' invisible' : '')}
      inert={!!inspection || undefined} aria-hidden={!!inspection || undefined}>{body}</div>
    {inspection && <ReviewInspector {...inspection} comparing={!!target} stale={stale}
      links={active?.preview.chats_visible && !active.preview.conflict ? active.preview.identity_evidence : undefined}
      select={current => setInspection({ ...inspection, current })} close={() => setInspection(undefined)} />}
  </OperationalWindowShell>
}
