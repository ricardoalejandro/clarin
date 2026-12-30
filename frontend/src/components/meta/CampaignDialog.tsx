'use client'

import { useMemo, useState } from 'react'
import { Check, FileText, FolderPlus, Search, X } from 'lucide-react'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { field, InlineError, NetworkIcon, Spinner, subtle } from './Controls'
import { dateLabel, statusLabels, type Operation, type Owner } from './model'
import {
  maxSelection, planOptions, planRequest, withSelection, type Campaign, type PlanAction, type SelectedItem,
} from './campaigns'
import { StudioDialog, studioField, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { useCampaignPage } from './useCampaignPage'
import { messageFor, type Studio } from './useStudio'

export type PlanDialogState =
  | { action: 'create'; plan?: undefined }
  | { action: 'add' | 'edit' | 'delete'; plan: Campaign }
  | { action: 'remove'; plan: Campaign; row: Operation }
const titles: Record<PlanAction, string> = {
  create: 'Nueva campaña en Clarín', edit: 'Editar campaña en Clarín', add: 'Añadir actividad',
  remove: 'Quitar de la campaña', delete: 'Eliminar campaña vacía',
}
const labels = { create: 'Crear campaña', edit: 'Guardar', add: 'Añadir', remove: 'Quitar', delete: 'Eliminar' }

function ChooseActivity({ owner, studio, selected, change }: {
  owner: Owner; studio: Studio; selected: SelectedItem[]; change: (items: SelectedItem[]) => void
}) {
  const { data, loading, error, retry, more, hasMore } = useCampaignPage(owner, studio.checkAccess, '/operations')
  const [search, setSearch] = useState('')
  const [term, setTerm] = useDebouncedValue(search)
  const items = useMemo(() => planOptions(data?.operations, term), [data, term])
  const ids = new Set(selected.map(s => s.id))
  return <div className="min-w-0 space-y-2.5">
    <div className="flex flex-wrap items-center justify-between gap-1">
      <h3 className={field}>Actividad sin campaña</h3>
      <span aria-live="polite" className={subtle}>{selected.length} de {maxSelection} seleccionadas</span>
    </div>
    <label className="relative block">
      <Search size={16} className="absolute left-3 top-3.5 text-slate-400" aria-hidden />
      <input type="search" aria-label="Filtrar actividad por título" placeholder="Filtrar por título" autoComplete="off"
        className={studioField + ' pl-9'} value={search} onChange={e => {
          setSearch(e.target.value)
          if (!e.target.value) setTerm('')
        }} />
    </label>
    {selected.length > 0 && <div className="flex max-h-24 flex-wrap gap-1 overflow-auto">
      {selected.map(row => <button key={row.id} type="button" onClick={() => change(selected.filter(i => i.id !== row.id))}
        className="inline-flex min-h-9 max-w-full items-center gap-1.5 rounded-lg bg-emerald-50 px-2 text-xs text-emerald-900 hover:bg-emerald-100"
        aria-label={'Retirar de la selección ' + row.title}>
        <span className="max-w-40 truncate">{row.title}</span><X size={14} aria-hidden />
      </button>)}
    </div>}
    <div aria-busy={search !== term || loading} className="max-h-72 divide-y divide-slate-100 overflow-auto rounded-xl border border-slate-200">
      {items.map(row => <label key={row.id} className="flex min-h-16 cursor-pointer items-center gap-3 px-3 py-2 hover:bg-slate-50 has-checked:bg-emerald-50/60">
        <input type="checkbox" checked={ids.has(row.id)} aria-label={row.title} className="size-4 shrink-0 accent-emerald-700"
          disabled={selected.length >= maxSelection && !ids.has(row.id)} onChange={() => change(withSelection(selected, row))} />
        <span className="hidden shrink-0 sm:inline-flex">{row.provider === 'ads' ? <NetworkIcon platform="ads" /> : <FileText size={18} className="mx-2 text-slate-500" aria-hidden />}</span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm text-slate-900" title={row.title}>{row.title}</span>
          <span className="block text-xs leading-5 text-slate-500">{row.provider === 'social' ? 'Publicación' : 'Publicidad'} · {statusLabels[row.state]} · {dateLabel(row.updated_at)}</span>
        </span>
      </label>)}
      {!loading && !error && !items.length && <p className={subtle + ' p-4'}>{term || hasMore ? 'No hay coincidencias entre las filas cargadas.' :
        'Guarda un borrador en Publicaciones o Publicidad para poder añadirlo. Cada elemento pertenece a una sola campaña.'}</p>}
      {(loading || hasMore || error) && <div className="flex flex-wrap items-center justify-center gap-2 p-2">
        <InlineError message={error} />
        {loading ? <span role="status" className={subtle + ' flex min-h-11 items-center gap-2'}><Spinner />Buscando actividad</span> :
          <button type="button" className={studioQuiet} onClick={error ? retry : more}>{error ? 'Reintentar' : 'Cargar actividad anterior'}</button>}
      </div>}
    </div>
  </div>
}

export function CampaignDialog({ state, studio, owner, close, saved }: {
  state: PlanDialogState; studio: Studio; owner: Owner; close: () => void; saved: (id: string) => void
}) {
  const { plan, action } = state
  const [id] = useState(() => plan?.id ?? crypto.randomUUID())
  const [name, setName] = useState(plan?.name ?? '')
  const [goal, setGoal] = useState(plan?.goal ?? '')
  const [error, setError] = useState('')
  const [items, setItems] = useState<SelectedItem[]>(() => state.action === 'remove' ? [state.row] : [])
  const choose = action === 'create' || action === 'add'
  const describe = action === 'create' || action === 'edit'
  const busy = studio.busy.has('plan-write')
  const disabled = busy || (describe && !name.trim()) || (choose && !items.length)
  const submit = async () => {
    if (disabled) return
    setError('')
    try {
      const response = await studio.request<{ id: string }>('plan-write', '/plans', planRequest(action, id, plan, items, name, goal))
      if (response.id !== id) throw new Error('Actualiza la actividad para comprobar si se guardó la campaña.')
      saved(action === 'delete' ? '' : id)
    } catch (e) { setError(messageFor(e)) }
  }
  return <StudioDialog title={titles[action]} caption={plan?.name} wide={choose} busy={busy} onClose={close} footer={<>
    <button type="button" className={studioSecondary} disabled={busy} onClick={close}>Cancelar</button>
    <button type="button" className={studioPrimary + (action === 'delete' ? ' !bg-rose-700' : '')} disabled={disabled} onClick={() => void submit()}>
      {busy ? <Spinner /> : action === 'create' ? <FolderPlus size={16} aria-hidden /> : <Check size={16} aria-hidden />}
      {labels[action]}{action === 'add' && items.length > 0 ? ' (' + items.length + ')' : ''}
    </button>
  </>}>
    <fieldset disabled={busy} className="min-w-0 space-y-4">
      {describe && <div className={'grid min-w-0 gap-3 ' + (choose ? 'sm:grid-cols-2' : '')}>
        <label className={field}>Nombre de la campaña<input className={studioField + ' mt-1.5'} value={name} maxLength={120}
          autoComplete="off" placeholder="Ej. Taller de verano" onChange={e => setName(e.target.value)} /></label>
        <label className={field}>Objetivo <span className="font-normal text-slate-500">(opcional)</span>
          <input className={studioField + ' mt-1.5'} value={goal} maxLength={120} autoComplete="off" placeholder="Ej. Conseguir 50 inscripciones"
            onChange={e => setGoal(e.target.value)} /></label>
      </div>}
      {choose && <ChooseActivity studio={studio} owner={owner} selected={items} change={setItems} />}
      {state.action === 'remove' && <p className="leading-6 [overflow-wrap:anywhere]">«{state.row.title}» seguirá en Actividad y conservará su estado y su programación.</p>}
      {state.action === 'delete' && <p className="leading-6">Se eliminarán el nombre y el objetivo de esta campaña vacía en Clarín.</p>}
      <p className={subtle}>Solo organiza tu actividad en esta cuenta. No publica, modifica anuncios ni activa gastos en Meta.</p>
      <InlineError message={error} />
    </fieldset>
  </StudioDialog>
}
