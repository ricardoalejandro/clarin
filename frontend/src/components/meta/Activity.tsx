'use client'

import { useEffect, useMemo, useState } from 'react'
import {
  AlertTriangle, ArrowRight, CalendarClock, Check, ChevronRight, ClipboardList, CopyPlus, FileText, Info, PencilLine, RefreshCw, ShieldAlert,
} from 'lucide-react'
import { creationNotice, fieldTitle, pausedCreation, thresholdTitle, translatedValue, toolTitle } from './ads'
import type { AdStep } from './adSteps'
import { Campaigns } from './Campaigns'
import { Agenda } from './Agenda'
import { focusOverflow } from './focusOverflow'
import { AdResultView } from './AdResultView'
import { InlineError, NetworkIcon, Spinner, field, iconButton, panel, subtle } from './Controls'
import {
  canEdit, canCancel, confirmationPhrase, dateLabel, modeLabels, platformLabels, processing, providerLabels, statusLabels,
  type AdResult, type Fields, type Operation, type OperationData, type Owner, type Platform,
} from './model'
import { copyGeneration } from './postAdaptation'
import { PostPreview } from './PostPreview'
import { StudioDialog, studioField, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { messageFor, type Studio } from './useStudio'

export function Badge({ op }: { op: Operation }) {
  const color = op.state === 'completed' ? 'bg-emerald-50 text-emerald-800' :
    op.state === 'unknown' || op.state === 'review' ? 'bg-amber-50 text-amber-800' :
      op.state === 'failed' ? 'bg-rose-50 text-rose-800' : processing(op) || op.state === 'scheduled' ?
        'bg-blue-50 text-blue-800' : 'bg-slate-100 text-slate-600'
  return <span className={'inline-flex shrink-0 items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium ' + color}>
    {processing(op) && <Spinner />}{statusLabels[op.state]}</span>
}

type Filter = 'all' | 'draft' | 'calendar' | 'problems' | 'plans'
const filters: { id: Filter; label: string; filter: (op: Operation) => boolean }[] = [
  { id: 'all', label: 'Todo', filter: () => true },
  { id: 'draft', label: 'Borradores', filter: canEdit },
  { id: 'calendar', label: 'Programadas', filter: op => op.state === 'scheduled' },
  { id: 'plans', label: 'Campañas', filter: () => false },
  { id: 'problems', label: 'Revisar', filter: op => op.state === 'failed' || op.state === 'unknown' },
]

export function Activity({ studio, open, owner, create, active, decisions }: {
  studio: Studio; owner: Owner; open: (op: Operation) => void; create: (time: string) => void; active: boolean; decisions: number
}) {
  const [refresh, setRefresh] = useState(0)
  const [mode, setMode] = useState<Filter>('all')
  const [error, setError] = useState('')
  const ops = studio.overview!.operations
  const filtered = useMemo(() => {
    const rows = ops.filter(filters.find(f => f.id === mode)!.filter)
    return rows
  }, [mode, ops])
  const read = async (older?: Operation) => {
    setError('')
    if (mode === 'plans') { setRefresh(n => n + 1); return }
    if (mode === 'calendar') setRefresh(current => current + 1)
    try { await studio.activity(older) } catch (e) { setError(messageFor(e)) }
  }
  const busy = studio.busy.has('activity') || studio.busy.has('older')
  const item = (op: Operation) => (
    <button type="button" disabled={studio.busy.has('detail')} onClick={() => open(op)} className="flex min-h-20 w-full items-center gap-3 px-4 py-3 text-left hover:bg-slate-50 sm:px-5">
      <span className="hidden size-10 shrink-0 items-center justify-center rounded-xl bg-slate-50 text-slate-600 sm:flex">
        {op.provider === 'ads' ? <NetworkIcon platform="ads" /> : op.state === 'scheduled' ? <CalendarClock size={18} /> : <FileText size={18} />}</span>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
          <div className="min-w-0 grow basis-52">
            <p className="truncate text-sm font-medium text-slate-900">{op.title}</p>
            {op.awaiting_confirmation && <p className="text-xs text-amber-800">Enviada a Meta. Esperando confirmación.</p>}
            <p className="mt-0.5 truncate text-xs text-slate-500">{op.provider === 'ads' ? toolTitle(op.action) : 'Publicación'} · {dateLabel(op.state === 'scheduled' ? op.scheduled_at : op.updated_at)}</p>
          </div>
          <Badge op={op} />
        </div>
        {op.feedback && <p className="mt-1.5 line-clamp-2 text-xs text-slate-600">{op.feedback}</p>}
      </div>
      <ChevronRight size={16} className="shrink-0 text-slate-400" aria-hidden />
    </button>
  )
  return <section className={panel + ' mx-auto max-w-5xl'}>
    <div className="grid grid-cols-3 items-center gap-0.5 border-b border-slate-100 p-2 sm:flex sm:flex-wrap sm:justify-between sm:gap-x-3 sm:gap-y-1 sm:px-5 sm:py-3">
      <h2 className="sr-only mr-auto font-semibold text-slate-900 sm:not-sr-only sm:mr-auto">Mi actividad</h2>
      <div className="contents sm:flex sm:flex-wrap sm:items-center sm:gap-0.5">
        {filters.map(filter => <button type="button" key={filter.id} aria-pressed={mode === filter.id} onClick={() => setMode(filter.id)}
          className={'min-h-11 min-w-0 rounded-xl px-1 text-[13px] font-medium sm:min-h-10 sm:px-2.5 ' + (mode === filter.id ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50')}>{filter.label}</button>)}
      </div>
      <button type="button" className={iconButton + ' justify-self-center'} aria-label="Actualizar actividad" title="Actualizar actividad" disabled={busy} onClick={() => void read()}>{busy ? <Spinner /> : <RefreshCw size={16} />}</button>
    </div>
    <InlineError message={error} />
    {mode === 'plans' ? active && <Campaigns studio={studio} owner={owner} refresh={refresh + decisions} item={item} /> :
    mode === 'calendar' ? (active && <Agenda checkAccess={studio.checkAccess} owner={owner} operations={ops} open={open} busy={studio.busy.has('detail')}
      create={studio.overview?.can_publish ? create : undefined} refresh={refresh} />) : filtered.length ? <div className="divide-y divide-slate-100">
      {filtered.map(op => <div key={op.id}>{item(op)}</div>)}
    </div> : <div className="flex flex-col items-center px-6 py-16 text-center">
      <span className="mb-3 flex size-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-500"><ClipboardList size={23} /></span>
      <h3 className="text-sm font-semibold">{mode === 'all' ? 'Todavía no hay actividad' : 'Sin resultados en esta vista'}</h3>
      <p className={subtle + ' mt-1 max-w-sm'}>{mode === 'all' ? 'Aquí podrás retomar borradores y consultar lo que se envió a Meta.' :
        studio.more ? 'Carga más actividad para consultar registros anteriores.' : 'Revisa las demás pestañas para ver otras operaciones.'}</p>
    </div>}
    {mode !== 'plans' && mode !== 'calendar' && studio.more && <div className="flex justify-center border-t border-slate-100 px-4 py-2">
      <button type="button" className={studioQuiet} disabled={busy} onClick={() => void read(ops.at(-1))}>Cargar actividad anterior</button></div>}
  </section>
}

const reviewMessage = (op: Operation) => {
  if (op.mode === 'publish') return op.scheduled_at ? 'Al confirmar, Clarín intentará publicar a la hora indicada. Puedes cancelar antes de que se inicie el envío.' : 'Al confirmar, Clarín enviará este contenido a Meta para publicarlo ahora.'
  if (op.mode === 'delete') return 'Esta acción eliminará datos en Meta y puede ser irreversible. Comprueba el identificador del activo.'
  if (op.mode === 'spend') return op.action === 'clarin_change_ads_rule' ? 'Esta regla modifica las restricciones del negocio. Pausarla puede permitir nuevos gastos. En un catálogo se retirará la regla.' :
    'Este cambio puede activar la entrega o afectar tu gasto. Verifica el presupuesto, la moneda de la cuenta, las fechas y los identificadores.'
  if (op.mode === 'audience') return 'Confirma que tienes autorización para procesar los datos de este público y compartirlos con Meta.'
  return 'Al confirmar, Clarín solicitará este cambio en Meta con tu autorización.'
}

function ReviewedArguments({ args }: { args: Fields }) {
  const entries = Object.entries(args)
  if (!entries.length) return <p className={subtle}>Esta solicitud no tiene parámetros.</p>
  return <div className="space-y-2">
    <dl className="divide-y divide-slate-100 overflow-hidden rounded-xl border border-slate-200 text-[13px]">
      {entries.map(([key, value]) => {
        const budgetRule = key === 'threshold' && args.action === 'edit_budget'
        const financial = budgetRule || /budget|bid_amount|spend_cap/.test(key)
        const raw = typeof value === 'string' ? value : JSON.stringify(value, null, 2)
        const label = typeof value === 'boolean' ? value ? 'Sí' : 'No' : typeof value === 'string' && /^[A-Z_0-9]+$/.test(value) ? translatedValue(value) : undefined
        return <div className={'grid grid-cols-1 gap-1 px-3 py-2.5 sm:grid-cols-[minmax(0,1fr)_minmax(0,2fr)] sm:gap-3 ' + (financial ? 'bg-amber-50' : '')} key={key}>
          <dt className="font-medium text-slate-600 [overflow-wrap:anywhere]">{budgetRule ? thresholdTitle(args.trigger_type) : fieldTitle(key)}</dt>
          <dd ref={focusOverflow} className="max-h-48 overflow-auto focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 whitespace-pre-wrap tabular-nums text-slate-900 [overflow-wrap:anywhere]">
            {label && <span className="mr-1.5 font-medium">{label}</span>}
            <span className={label ? 'text-xs text-slate-600' : financial ? 'font-semibold' : ''}>{raw}</span>
            {financial && <span className="mt-1 block text-xs text-amber-900">Valor en la unidad solicitada por Meta</span>}
          </dd>
        </div>
      })}
    </dl>
    <details className="text-xs text-slate-600">
      <summary className="cursor-pointer py-2">Ver parámetros exactos</summary>
      <pre ref={focusOverflow} className="max-h-72 overflow-auto focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 whitespace-pre-wrap rounded-xl bg-slate-50 p-3 font-mono leading-5 [overflow-wrap:anywhere]">{JSON.stringify(args, null, 2)}</pre>
    </details>
  </div>
}

export function OperationDialog({ data, owner, studio, close, edit, success, allowConfirm, opener, step, prepareNext, copy, preserveChanges }: {
  step?: AdStep; prepareNext: () => void
  opener: Element | null
  data: OperationData; owner: Owner; studio: Studio; close: () => void; edit: () => void; allowConfirm: boolean
  success: (op: Operation | undefined, cancelled: boolean) => void; copy: (target: Platform) => void; preserveChanges: boolean
}) {
  const [phrase, setPhrase] = useState('')
  const [cancel, setCancel] = useState(false)
  const [error, setError] = useState('')
  const [stale, setStale] = useState(false)
  const [now, setNow] = useState(Date.now)
  const { operation: op, result, content } = data
  const { post } = content
  const confirm = allowConfirm && op.state === 'review'
  const busy = studio.busy.has('decision')
  const timedOut = !op.review_until || Date.parse(op.review_until) <= now || (op.scheduled_at && Date.parse(op.scheduled_at) <= now)
  const changed = studio.overview!.operations.some(row => row.id === op.id && row.revision !== op.revision)
  const needed = confirmationPhrase[op.mode]
  const social = op.provider === 'social'
  const pause = !social && pausedCreation(op.action) ? creationNotice(content.arguments || {}) : undefined
  const phraseOK = (!needed || needed === phrase) && !pause?.problem
  const actionLabel = social ? op.scheduled_at ? 'Programar' : 'Publicar ahora' : 'Confirmar cambio'
  const catalog = studio.catalogs.social
  const page = !data.generation || data.generation === catalog?.connection.generation ?
    catalog?.catalog.pages?.find(row => row.id === post?.page_id) : undefined
  const other = post?.platform === 'instagram' ? 'facebook' : 'instagram'
  const canCopy = (target: Platform) => !confirm && !stale && !changed && !!copyGeneration(data, target, studio.overview, catalog)
  const adapt = post && canCopy(other)
  const reuse = post && canCopy(post.platform)
  useEffect(() => {
    if (!confirm) return
    const id = window.setInterval(() => setNow(Date.now()), 5000)
    return () => window.clearInterval(id)
  }, [confirm])

  const decide = async () => {
    if (busy || changed || stale || (!cancel && (!confirm || timedOut || !phraseOK))) return
    setError('')
    try {
      const response = await studio.request<{ operation?: Operation }>('decision', '/operations/' + op.id + (cancel ? '/cancel' : '/confirm'),
        { revision: op.revision, ...(cancel ? {} : { confirm: true, phrase }) })
      if (!cancel && !response.operation) throw new Error('Comprueba la actividad para ver el estado de la operación.')
      success(response.operation, cancel)
    } catch (e) { setError(messageFor(e)); setStale(true) }
  }

  const title = cancel ? 'Cancelar operación' : confirm ? social ? 'Revisar publicación' : 'Revisar cambio' : 'Detalle de la operación'
  return <StudioDialog returnFocus={opener} title={title} caption={op.title} onClose={close} busy={busy} wide={!cancel} footer={
    cancel ? <>
      <button type="button" className={studioQuiet} onClick={() => setCancel(false)} disabled={busy}>Volver</button>
      <button type="button" onClick={decide} className={studioPrimary + ' !bg-rose-700'} disabled={busy || changed || stale}>{busy && <Spinner />}Cancelar operación</button>
    </> : <>
      {!confirm && canCancel(op) && !changed && <button type="button" className={studioQuiet + ' mr-auto !text-rose-700'} disabled={busy || stale} onClick={() => setCancel(true)}>Cancelar operación</button>}
      {canEdit(op) && !changed && <button type="button" className={studioSecondary} disabled={busy || stale} onClick={edit}><PencilLine size={15} />{confirm ? 'Editar' : 'Retomar'}</button>}
      {confirm && !changed && <button type="button" className={studioPrimary} disabled={busy || !phraseOK || !!timedOut || stale} onClick={decide}>{busy ? <Spinner /> : <Check size={16} />}{actionLabel}</button>}
      {step && !changed && !stale && <button type="button" className={studioPrimary} disabled={busy} onClick={prepareNext}>{step.title}<ArrowRight size={15} aria-hidden /></button>}
      {(!canEdit(op) || changed || stale) && <button type="button" className={studioSecondary} onClick={close} disabled={busy}>Cerrar</button>}
    </>}>
    <div className="space-y-4">
      {cancel ? <>
        <p>Se conservará el historial y se detendrán los pasos pendientes. Esta acción no deshace los cambios que Meta ya haya recibido.</p>
        {preserveChanges && <p className="rounded-xl bg-emerald-50 p-3 text-[13px] leading-5 text-emerald-900">
          Tus cambios sin guardar se conservarán en {social ? 'Publicaciones' : 'Publicidad'} como un borrador local nuevo.
        </p>}
      </> :
        <>
          <div className="flex flex-wrap items-center gap-2">
            <Badge op={op} /><span className="text-xs text-slate-500">{social && post ? platformLabels[post.platform] : providerLabels[op.provider]} · {modeLabels[op.mode]}</span>
          </div>
          {op.feedback && <p className="rounded-xl bg-amber-50 p-3 text-sm leading-5 text-amber-900">{op.feedback}</p>}
          {post ? <div className="grid min-w-0 gap-4 sm:grid-cols-2">
            <div className="space-y-3">
              <dl className="space-y-2.5 text-[13px] leading-5 [overflow-wrap:anywhere]">
                <div><dt className="text-slate-500">Destino</dt><dd className="font-medium">{content.destination || page?.name || 'Por elegir'}</dd><dd>{post.instagram_id || post.page_id}</dd></div>
                <div><dt className="text-slate-500">{op.scheduled_at ? 'Fecha programada' : 'Envío'}</dt><dd>{op.scheduled_at ? dateLabel(op.scheduled_at, true) : op.approved_at ? dateLabel(op.approved_at, true) : 'Al confirmar'}</dd></div>
                {post.platform === 'facebook' && post.format === 'reel' && <div><dt className="text-slate-500">Audiencia</dt>
                  <dd className="font-medium">Público · Cualquiera podrá ver este reel.</dd></div>}
                {post.link && <div><dt className="text-slate-500">Enlace</dt><dd>{post.link}</dd></div>}
                {!!post.media?.length && <div><dt className="text-slate-500">Archivos · {post.media.length}</dt>
                  {post.media.map((ref, i) => <dd key={i}>{ref.startsWith('asset:') ? 'Archivo privado ' + (i+1) + ' · ' + ref.slice(6,14) : ref}</dd>)}
                  {confirm && post.media.some(ref => ref.startsWith('asset:')) && <dd className="mt-2 text-xs text-slate-500">Al publicar, Meta recibirá acceso temporal a los archivos seleccionados.</dd>}</div>}
                {post.alt_text && <div><dt className="text-slate-500">Texto alternativo</dt><dd>{post.alt_text}</dd></div>}
                {result && 'id' in result && <div><dt className="text-slate-500">ID en Meta</dt><dd>{result.id}</dd></div>}
              </dl>
              {(adapt || reuse) && <div className="space-y-1 border-t border-slate-100 pt-3">
                {adapt && <button type="button" className={studioSecondary + ' w-full !justify-start !px-3 !text-[13px]'} disabled={busy} onClick={() => copy(other)}>
                  <NetworkIcon small platform={other} />Adaptar a {platformLabels[other]}<ArrowRight className="ml-auto" size={15} aria-hidden />
                </button>}
                {reuse && <button type="button" className={studioQuiet + ' w-full !justify-start !px-3 !text-[13px]'} disabled={busy} onClick={() => copy(post.platform)}>
                  <CopyPlus size={16} className="mx-0.5" aria-hidden />Usar como base
                </button>}
                <p className="text-xs leading-5 text-slate-500">Se abrirá una copia local sin destino ni horario. El original se conserva.</p>
              </div>}
            </div>
            <div className="min-w-0"><PostPreview post={post} owner={owner} page={page} review /></div>
          </div> : <>
            <div className="text-sm"><p className="font-semibold">{toolTitle(op.action)}</p><p className="text-xs text-slate-500">{op.action}</p></div>
            <ReviewedArguments args={content.arguments || {}} />
            {step && <p className="rounded-xl bg-emerald-50 p-3 text-[13px] leading-5 text-emerald-900">Puedes continuar en la misma cuenta desde el resultado {step.id}. El siguiente paso se abrirá como borrador.</p>}
            {result && <AdResultView key={op.id} action={op.action} output={result as AdResult} />}
          </>}
          {confirm && <>
            <div className="flex items-start gap-2.5 rounded-xl bg-amber-50 p-3 text-[13px] leading-5 text-amber-900">
              {needed ? <ShieldAlert size={18} className="shrink-0" /> : <Info size={18} className="shrink-0" />}{pause?.text || reviewMessage(op)}
            </div>
            {needed && <label className={field}>Escribe <strong>{needed}</strong> para confirmar
              <input type="text" autoComplete="off" className={studioField + ' mt-1.5'} value={phrase} onChange={e => setPhrase(e.target.value)} disabled={busy} />
            </label>}
            {timedOut && <p className="flex gap-2 text-sm text-amber-800"><AlertTriangle size={17}/>Venció la revisión. Edita el borrador y vuelve a revisarlo.</p>}
          </>}
          {op.awaiting_confirmation && <p className={subtle}>Meta recibió la publicación. Espera su confirmación antes de volver a enviarla.</p>}
          {!confirm && op.state === 'review' && <p className={subtle + ' flex gap-2'}><ArrowRight size={17} />Retoma el borrador y revisa sus datos antes de confirmar.</p>}
        </>}
      <InlineError message={error || (changed ? 'El estado cambió. Abre la operación de nuevo desde Actividad.' : '')} />
    </div>
  </StudioDialog>
}
