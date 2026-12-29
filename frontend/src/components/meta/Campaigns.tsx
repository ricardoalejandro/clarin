'use client'

import { useEffect, useState, type ReactNode } from 'react'
import { ArrowLeft, CalendarDays, ChevronRight, FolderOpen, FolderPlus, MinusCircle, Pencil, Plus, Trash2 } from 'lucide-react'
import { CampaignDialog, type PlanDialogState } from './CampaignDialog'
import { planSummary, type Campaign } from './campaigns'
import { iconButton, InlineError, Spinner, subtle } from './Controls'
import { dateLabel, processing, scheduleDelay, type Operation, type Owner } from './model'
import { studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { useCampaignPage } from './useCampaignPage'
import type { Studio } from './useStudio'

function StatusSummary({ plan }: { plan: Campaign }) {
  const totals = [
    { label: 'Completadas', count: plan.completed, color: 'bg-emerald-600' },
    { label: 'Programadas', count: plan.scheduled, color: 'bg-blue-500' },
    { label: 'Por revisar', count: plan.attention, color: 'bg-amber-500' },
    { label: 'En curso', count: plan.pending, color: 'bg-cyan-600' },
    { label: 'Borradores', count: plan.drafts, color: 'bg-slate-400' },
    { label: 'Canceladas', count: plan.cancelled, color: 'bg-slate-300' },
  ].filter(entry => entry.count > 0)
  if (!plan.total) return null
  return <span className="flex w-full min-w-0 flex-col gap-2 sm:max-w-sm">
    <span aria-hidden className="flex h-1.5 w-full gap-0.5 overflow-hidden rounded-full">
      {totals.map(item => <span key={item.label} className={item.color} style={{ flex: item.count }} />)}
    </span>
    <span className="flex flex-wrap gap-x-3 gap-y-1 text-xs font-normal text-slate-600">
      {totals.map(item => <span key={item.label} className="inline-flex items-center gap-1.5">
        <span aria-hidden className={'size-1.5 rounded-full ' + item.color} />
        {item.label} <strong className="font-medium tabular-nums text-slate-900">{item.count}</strong>
      </span>)}
    </span>
  </span>
}

function Intro({ plan }: { plan: Campaign }) {
  return <span className="min-w-0 flex-1">
    <span className="block truncate text-[15px] font-semibold text-slate-900" title={plan.name}>{plan.name}</span>
    <span className={subtle + ' mt-0.5 block'}>{planSummary(plan)}</span>
    {plan.next && <span className="mt-1 flex items-center gap-1.5 text-xs font-medium text-blue-700" title={dateLabel(plan.next, true)}>
      <CalendarDays size={14} className="shrink-0" aria-hidden />
      <span className="sm:hidden">Próxima · {new Date(plan.next).toLocaleString('es-PE', { day: 'numeric', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })}</span>
      <span className="hidden sm:inline">Próxima · {dateLabel(plan.next, true)}</span>
    </span>}
  </span>
}

export function Campaigns({ owner, studio, refresh, item }: {
  owner: Owner; studio: Studio; refresh: number; item: (op: Operation) => ReactNode
}) {
  const [planID, setPlan] = useState('')
  const [modal, setModal] = useState<PlanDialogState>()
  const [revision, setRevision] = useState(0)
  const { data, loading, hasMore, more, reset, error } = useCampaignPage(owner, studio.checkAccess,
    planID ? '/plans/' + planID : '/plans', refresh + revision)
  const plan = data?.plan
  const summaries = plan ? [plan] : data?.plans ?? []
  const active = summaries.some(row => row.pending) || data?.operations?.some(processing)
  const due = Math.min(...summaries.map(row => row.next ? Date.parse(row.next) : Infinity))
  const paged = (data?.operations?.length ?? data?.plans?.length ?? 0) > 30
  useEffect(() => {
    if (modal || loading || paged || error || (!active && !Number.isFinite(due))) return
    const sync = () => {
      if (document.visibilityState === 'visible') setRevision(n => n + 1)
    }
    const timer = window.setTimeout(sync, active ? 5000 : scheduleDelay(due, 5000))
    document.addEventListener('visibilitychange', sync)
    return () => { window.clearTimeout(timer); document.removeEventListener('visibilitychange', sync) }
  }, [active, due, paged, modal, loading, error, revision])
  const switchPlan = (id: string) => { reset(); setPlan(id) }
  const saved = (id: string) => {
    setModal(undefined)
    switchPlan(id)
    void studio.activity().catch(() => studio.setNotice({ type: 'error', text: 'Se guardó el cambio. Actualiza la actividad para ver todos los datos.' }))
  }
  return <>
    <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2.5 sm:gap-3 sm:px-5 sm:pb-4 sm:pt-5">
      {!planID ? <>
        <div className="min-w-0 flex-1 basis-64">
          <h3 className="text-[15px] font-semibold text-slate-900">Campañas en Clarín</h3>
          <p className={subtle + ' mt-1'}>Reúne publicaciones y anuncios por objetivo en tu espacio privado.</p>
        </div>
        <button className={studioPrimary} type="button" onClick={() => setModal({ action: 'create' })}>
          <FolderPlus size={17} aria-hidden />Nueva campaña</button>
      </> : <>
        <button className={studioQuiet + ' -ml-2 size-11 !px-0 sm:size-auto sm:!px-3.5'} type="button" aria-label="Mis campañas" title="Mis campañas" onClick={() => switchPlan('')}>
          <ArrowLeft size={17} aria-hidden /><span className="hidden sm:inline">Mis campañas</span></button>
        {plan && <div className="flex flex-wrap items-center gap-1">
          <button type="button" className={iconButton} aria-label="Editar campaña en Clarín" title="Editar campaña en Clarín"
            onClick={() => setModal({ action: 'edit', plan })}><Pencil size={16} aria-hidden /></button>
          {!plan.total && <button type="button" className={iconButton + ' text-rose-700'} aria-label="Eliminar campaña vacía"
            title="Eliminar campaña vacía" onClick={() => setModal({ action: 'delete', plan })}><Trash2 size={16} aria-hidden /></button>}
          <button type="button" className={studioSecondary} aria-label="Añadir actividad" onClick={() => setModal({ action: 'add', plan })}>
            <Plus size={16} aria-hidden /><span>Añadir<span className="hidden sm:inline"> actividad</span></span></button>
        </div>}
      </>}
    </div>
    {error && <div className="flex flex-wrap items-center gap-2 px-4 pb-4 sm:px-5"><InlineError message={error} />
      <button type="button" className={studioSecondary} onClick={reset}>Actualizar campaña</button></div>}
    {loading && !data && <p role="status" className={subtle + ' flex min-h-28 items-center justify-center gap-2'}><Spinner />Consultando campañas</p>}
    {!planID && data?.plans && (data.plans.length > 0 ? <div className="divide-y divide-slate-100 border-t border-slate-100">
      {data.plans.map(record => <button type="button" key={record.id} onClick={() => switchPlan(record.id)}
        className="flex w-full min-w-0 items-center gap-3 p-4 text-left transition-colors duration-150 hover:bg-slate-50 motion-reduce:transition-none sm:px-5">
        <span className="hidden size-11 shrink-0 items-center justify-center rounded-xl bg-emerald-50 text-emerald-700 sm:flex"><FolderOpen size={20} aria-hidden /></span>
        <span className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-3">
          <span className="min-w-0 flex-1 basis-48"><Intro plan={record} /></span>
          <StatusSummary plan={record} />
        </span>
        <ChevronRight size={17} className="shrink-0 text-slate-400" aria-hidden />
      </button>)}
    </div> : <div className="flex flex-col items-center rounded-b-2xl border-t border-slate-100 bg-slate-50/60 px-5 py-14 text-center">
      <span className="mb-3 flex size-12 items-center justify-center rounded-2xl border border-slate-100 bg-white text-emerald-700"><FolderOpen size={23} aria-hidden /></span>
      <p className="text-sm font-medium text-slate-900">Tu primera campaña</p>
      <p className={subtle + ' mt-1 max-w-xs'}>Elige actividad ya guardada. Puedes incluir borradores, contenido programado y resultados sin cambiar lo que se envía a Meta.</p>
    </div>)}
    {plan && <>
      <div className="mx-3 mb-3 flex flex-wrap items-center gap-3 rounded-xl border border-slate-100 bg-slate-50/75 p-3 sm:mx-5 sm:mb-4 sm:gap-5 sm:p-4">
        <div className="min-w-0 flex-1 basis-48">
          <Intro plan={plan} />
          {plan.goal && <p className="mt-2 text-[13px] leading-5 text-slate-700 [overflow-wrap:anywhere]">{plan.goal}</p>}
        </div>
        <StatusSummary plan={plan} />
      </div>
      <div className="divide-y divide-slate-100 border-t border-slate-100">
        {data?.operations?.map(op => <div key={op.id} className="flex items-center pr-2">
          <div className="min-w-0 flex-1">{item(op)}</div>
          <button type="button" className={iconButton} title="Quitar de la campaña" aria-label={'Quitar de la campaña ' + op.title}
            onClick={() => setModal({ action: 'remove', row: op, plan })}><MinusCircle size={17} aria-hidden /></button>
        </div>)}
        {!plan.total && <p className={subtle + ' px-5 py-10 text-center'}>Puedes volver a añadir actividad cuando quieras.</p>}
      </div>
    </>}
    {hasMore && <div className="border-t border-slate-100 py-1 text-center"><button type="button" className={studioQuiet} onClick={more} disabled={loading}>
      {loading && <Spinner />}{planID ? 'Cargar actividad anterior' : 'Mostrar más campañas'}</button></div>}
    {modal && <CampaignDialog state={modal} studio={studio} owner={owner} close={() => setModal(undefined)} saved={saved} />}
  </>
}
