'use client'

import { useEffect, useState } from 'react'
import { CalendarDays, Check, ChevronLeft, ChevronRight, ExternalLink, Loader2, LockKeyhole, RefreshCw, Search, X } from 'lucide-react'
import { apiGet } from '@/lib/api'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { type EventChoice, type EventGrant, base, button, canOffer, eventWhen, field, ghost, grantChange, stageOptions, subtitle } from './studio'

type Result = { events: EventChoice[]; more: boolean }

export function BotEvents({ grants, change }: { grants: EventGrant[]; change: (next: EventGrant[]) => void }) {
  const [text, setText] = useState('')
  const [query, setQuery] = useDebouncedValue(text)
  const [offset, setOffset] = useState(0)
  const [selectedOnly, setSelectedOnly] = useState(false)
  const [result, setResult] = useState<Result>()
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const [loading, setLoading] = useState(false)
  const ids = selectedOnly ? grants.map(g => g.event_id).join(',') : ''
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    const refresh = () => setRevision(n => n + 1)
    window.addEventListener('focus', refresh)
    return () => window.removeEventListener('focus', refresh)
  }, [])
  useEffect(() => {
    if (query !== text) return
    if (selectedOnly && !ids) { setResult({ events: [], more: false }); setError(''); setLoading(false); return }
    const abort = new AbortController()
    let expired = false
    setLoading(true)
    setError('')
    const timer = window.setTimeout(() => { expired = true; abort.abort(); setLoading(false); setError('No se pudo actualizar la lista a tiempo.') }, 15000)
    const params = selectedOnly ? new URLSearchParams({ ids }) : new URLSearchParams({ q: query, offset: String(offset) })
    void apiGet<Result>(base + '/events?' + params, { signal: abort.signal }).then(response => {
      window.clearTimeout(timer)
      if (abort.signal.aborted || expired) return
      setLoading(false)
      if (!response.success || !Array.isArray(response.data?.events)) {
        setError(response.error || 'No se pudieron cargar los eventos.')
        return
      }
      setResult(response.data)
    })
    return () => { window.clearTimeout(timer); abort.abort() }
  }, [query, text, selectedOnly, ids, offset, retry, revision])

  const search = (v: string) => { setText(v); setOffset(0); if (!v) setQuery('') }
  const pending = query !== text || loading
  return <div className="space-y-4">
    <div>
      <h3 className="text-base font-semibold text-slate-900">¿Qué eventos puede atender?</h3>
      <p className={subtitle + ' mt-1'}>Solo verá los eventos vinculados que estén activos y tengan habilitada su ficha para bots.</p>
    </div>
    <div className="flex flex-wrap items-center gap-2">
      {!selectedOnly && <div className="relative min-w-0 flex-[1_1_165px]">
        <Search size={16} className="pointer-events-none absolute left-3 top-3.5 text-slate-400" />
        <input aria-label="Buscar eventos" maxLength={120} className={field + ' pl-9 pr-11'} placeholder="Buscar eventos" value={text} onChange={e => search(e.target.value)} />
        {text && <button type="button" className={ghost + ' absolute right-0 top-0'} aria-label="Limpiar búsqueda" onClick={() => search('')}><X size={16} /></button>}
      </div>}
      <button type="button" className={button + (selectedOnly ? ' bg-emerald-50 text-emerald-800' : ' bg-slate-100 text-slate-700 hover:bg-slate-200')} aria-pressed={selectedOnly} onClick={() => { setSelectedOnly(!selectedOnly); search('') }}>
        {selectedOnly && <ChevronLeft size={16} />}{selectedOnly ? 'Ver todos' : 'Vinculados (' + grants.length + ')'}
      </button>
      <button type="button" className={ghost} aria-label="Actualizar eventos" disabled={pending} onClick={() => setRetry(n => n + 1)}>{pending ? <Loader2 className="motion-safe:animate-spin" size={16} /> : <RefreshCw size={16} />}</button>
    </div>
    {error ? <p className="text-sm text-rose-700" role="alert">{error} <button className={ghost} onClick={() => setRetry(n => n + 1)}>Reintentar</button></p> :
      <div className="divide-y divide-slate-100" aria-busy={pending}>
        {!result?.events.length && <p role="status" className="py-5 text-center text-sm text-slate-500">{pending ? 'Buscando eventos…' : selectedOnly ? 'Todavía no has vinculado eventos.' : text ? 'Ningún evento coincide con la búsqueda.' : 'No hay eventos activos ni borradores.'}</p>}
        {result?.events.map(e => {
          const grant = grants.find(g => g.event_id === e.id)
          const publicNow = canOffer(e)
          const disabled = pending || (!grant && (grants.length >= 50 || !publicNow))
          return <div className="py-3" key={e.id}>
            <div className="flex flex-wrap items-center gap-x-2">
              <button type="button" aria-pressed={!!grant} aria-label={(grant ? 'Desvincular ' : 'Vincular ') + e.name} disabled={disabled}
                className="flex min-h-11 min-w-0 flex-[1_1_205px] items-center gap-3 rounded-xl text-left disabled:cursor-default"
                onClick={() => change(grantChange(grants, e.id, grant ? null : false))}>
                <span className={'grid h-5 w-5 shrink-0 place-items-center rounded-md border ' + (grant ? 'border-emerald-700 bg-emerald-700 text-white' : disabled ? 'border-slate-100 bg-slate-100 text-slate-500' : 'border-slate-300')}>
                  {grant ? <Check size={15} /> : !publicNow ? <LockKeyhole size={13} /> : null}
                </span>
                <span className="min-w-0 space-y-1">
                  <span className="block break-words text-sm font-semibold text-slate-800">{e.name}</span>
                  <span className="block text-xs leading-5 text-slate-500">{eventWhen(e)} · <span className={publicNow ? 'text-emerald-700' : 'text-slate-500'}>{stageOptions(e)}</span></span>
                </span>
              </button>
              <a target="_blank" rel="noopener noreferrer" className={ghost + ' text-xs'} aria-label={'Abrir ficha de ' + e.name + ' en otra pestaña'} href={'/dashboard/events/' + e.id + '?section=bot'}>{publicNow ? 'Ver ficha' : 'Abrir ficha'} <ExternalLink size={13} /></a>
            </div>
            {grant && <label className="ml-8 mt-1 flex min-h-11 cursor-pointer items-center gap-2 text-[13px] text-slate-700">
              <input type="checkbox" disabled={pending || (!grant.can_register && (!publicNow || !e.registration_open))} checked={grant.can_register} className="h-4 w-4 shrink-0 accent-emerald-700"
                onChange={ev => change(grantChange(grants, e.id, ev.target.checked))} />
              {!publicNow || !e.registration_open ? grant.can_register ? 'Permitir la inscripción cuando se vuelva a abrir' : 'Inscripción no disponible' : 'También inscribir con confirmación'}
            </label>}
          </div>
        })}
        {!selectedOnly && (offset > 0 || result?.more) && <div className="flex justify-between gap-2 py-2">
          <button className={ghost} onClick={() => setOffset(offset - 20)} disabled={!offset || pending}><ChevronLeft size={15} />Anterior</button>
          <button className={ghost} onClick={() => setOffset(offset + 20)} disabled={!result?.more || pending}>Siguiente<ChevronRight size={15} /></button>
        </div>}
      </div>}
    <p className={subtitle}>Al vincular un evento, el bot podrá informar y registrar interés. {grants.length >= 50 ? 'Alcanzaste el límite de 50 eventos.' : 'La inscripción se habilita por separado.'}</p>
    <a href="/dashboard/events" target="_blank" rel="noopener noreferrer" className={ghost + ' text-emerald-700'}><CalendarDays size={16} />Abrir Eventos<ExternalLink size={14} /></a>
  </div>
}
