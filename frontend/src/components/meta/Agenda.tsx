'use client'

import { useEffect, useMemo, useState } from 'react'
import { CalendarDays, ChevronLeft, ChevronRight, Plus } from 'lucide-react'
import { api } from '@/lib/api'
import { InlineError, Spinner, iconButton, subtle } from './Controls'
import { localDate, scheduleDelay, type OpList, type Operation, type Owner } from './model'
import { studioQuiet, studioPrimary } from './StudioDialog'
import { studioHeaders, type Studio } from './useStudio'

function dayAt(start: number, offset = 0) {
  const date = new Date(start)
  date.setDate(date.getDate() + offset)
  date.setHours(0, 0, 0, 0)
  return date
}
const shortDay = (date: Date) => date.toLocaleDateString('es-PE', { weekday: 'short' }).replace('.', '')
const longDay = (date: Date) => date.toLocaleDateString('es-PE', { weekday: 'long', month: 'long', day: 'numeric' })
const dateStamp = (op: Operation) => Date.parse(op.scheduled_at || '')
const clock = (date: Date) => date.toLocaleTimeString('es-PE', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' })
const inside = (item: Operation, start: number, end: number) =>
  item.state === 'scheduled' && dateStamp(item) >= start && dateStamp(item) < end

export function Agenda({ owner: { user, account }, operations, refresh, open, create, busy, checkAccess }: {
  checkAccess: Studio['checkAccess']
  owner: Owner; operations: Operation[]; refresh: number; open: (op: Operation) => void; create?: (date: string) => void; busy: boolean
}) {
  const [start, setStart] = useState(() => dayAt(Date.now()).getTime())
  const [day, setDay] = useState<number>()
  const [page, setPage] = useState<OpList>()
  const [position, setCursor] = useState<{ op?: Operation; refresh: number }>()
  const cursor = position?.refresh === refresh ? position.op : undefined
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const end = dayAt(start, 7).getTime()
  const days = Array.from({ length: 7 }, (_, i) => dayAt(start, i))
  const isToday = dayAt(Date.now()).getTime()
  const [retry, setRetry] = useState(0)
  const move = (stamp: number) => {
    setDay(undefined)
    setStart(stamp)
    setPage(undefined)
    setCursor(undefined)
    setRetry(r => r + 1)
  }
  useEffect(() => {
    const ctl = new AbortController()
    const params = new URLSearchParams({ from: new Date(start).toISOString(), until: new Date(end).toISOString() })
    if (cursor?.scheduled_at) { params.set('after',cursor.scheduled_at); params.set('id',cursor.id) }
    setLoading(true)
    setError('')
    void api<OpList>('/api/meta/agenda?' + params, { signal: ctl.signal, cache: 'no-store', headers: studioHeaders({ account, user }) })
      .then(result => {
        if (ctl.signal.aborted || !checkAccess(result)) return
        const value = result.data
        if (!result.success || !Array.isArray(value?.operations)) throw new Error('No se pudo actualizar la agenda.')
        setPage(old => ({ has_more: value.has_more, operations: cursor ? [...(old?.operations || []), ...value.operations] : value.operations }))
      })
      .catch(() => { if (!ctl.signal.aborted) setError('No se pudo actualizar la agenda. Inténtalo de nuevo.') })
      .finally(() => { if (!ctl.signal.aborted) setLoading(false) })
    return () => ctl.abort()
  }, [user, account, start, end, cursor, retry, refresh, checkAccess])
  // The first render reuses the local activity snapshot. After a fresh read,
  // ignore cancelled/stale rows even if an older page is still in flight.
  const rows = useMemo(() => {
    const map = new Map((page?.operations || operations).map(item => [item.id,item]))
    for (const item of operations) {
      const saved = map.get(item.id)
      if (saved && saved.revision < item.revision) map.set(item.id,item)
    }
    return [...map.values()].filter(op => inside(op,start,end)).sort((a,b) => dateStamp(a) - dateStamp(b))
  }, [page,operations,start,end])
  const expected = rows.length ? dateStamp(rows[0]) : 0
  useEffect(() => {
    if (!expected) return
    const id = window.setTimeout(() => { setCursor(undefined); setRetry(r => r + 1) }, scheduleDelay(expected, 5000))
    return () => window.clearTimeout(id)
  }, [expected, retry])
  const display = days.map(date => ({
    date, entries: rows.filter(op => inside(op, date.getTime(), dayAt(date.getTime(), 1).getTime())),
  }))
  const chosen = day == null ? display : display.slice(day,day+1)
  const newSchedule = () => {
    const selected = dayAt(start, day ?? 0)
    selected.setHours(10)
    if (selected.getTime() < Date.now()+60000) selected.setTime(Date.now() + 3600000)
    create?.(localDate(selected))
  }
  return <div className="space-y-4 px-3 py-4 sm:px-5">
    <div className="flex flex-wrap items-center gap-1">
      <h3 className="mr-auto flex items-center gap-2 text-sm font-semibold text-slate-800"><CalendarDays size={17} className="text-emerald-700" />
        {new Intl.DateTimeFormat('es-PE',{ day:'numeric', month:'short', year:'numeric' }).formatRange(days[0],days[6])}
      </h3>
      <button type="button" className={studioQuiet} onClick={() => move(isToday)}>Hoy</button>
      <button type="button" className={iconButton} aria-label="Semana anterior" disabled={start<=isToday} onClick={() => move(Math.max(isToday,dayAt(start,-7).getTime()))}><ChevronLeft size={17}/></button>
      <button type="button" className={iconButton} aria-label="Semana siguiente" disabled={start>isToday+365*86400000} onClick={() => move(end)}><ChevronRight size={17}/></button>
    </div>
    <div className="grid grid-cols-7 gap-0.5 sm:gap-2">{display.map(({ date, entries }, i) => {
      const selected = i === day
      const today = date.getTime() === isToday
      return <button key={date.getTime()} type="button" aria-pressed={selected}
        aria-description={longDay(date) + ', ' + (entries.length === 1 ? '1 publicación programada' : entries.length + ' publicaciones programadas')}
        onClick={() => setDay(selected ? undefined : i)}
        className={'flex min-h-20 min-w-0 flex-col items-center justify-center gap-1 rounded-xl py-2 transition-colors motion-reduce:transition-none ' +
          (selected ? 'bg-emerald-700 text-white' : today ? 'bg-emerald-50 text-emerald-900' : 'text-slate-600 hover:bg-slate-100')}>
        <span className="text-[11px] capitalize sm:text-xs">{shortDay(date)}</span>
        <span className="text-base font-semibold tabular-nums sm:text-lg">{date.getDate()}</span>
        <span aria-hidden className="flex h-2 items-center gap-0.5">{entries.slice(0,3).map(item =>
          <span className={'size-1.5 rounded-full ' + (selected ? 'bg-white' : 'bg-emerald-600')} key={item.id}/>)}</span>
      </button>
    })}</div>
    <div className="flex flex-wrap items-center gap-2">
      <span className={subtle + ' mr-auto inline-flex items-center gap-2'}>{loading && <Spinner />}Hora local · {Intl.DateTimeFormat().resolvedOptions().timeZone}</span>
      {day != null && <button type="button" className={studioQuiet} onClick={() => setDay(undefined)}>Ver semana</button>}
      {create && <button type="button" className={studioPrimary} onClick={newSchedule}><Plus size={16} />Preparar publicación</button>}
    </div>
    <InlineError message={error} />
    {!loading && !error && !page?.has_more && chosen.every(item => !item.entries.length) && <p className="rounded-xl bg-slate-50 px-4 py-6 text-center text-sm text-slate-500">
      {day == null ? 'Esta semana no tienes publicaciones programadas.' : 'No hay publicaciones para el día elegido.'}
    </p>}
    {chosen.map(({ date, entries }) => entries.length > 0 && <div key={date.getTime()}>
      <h4 className="border-b border-slate-100 py-2 text-[13px] font-semibold first-letter:uppercase">{longDay(date)}</h4>
      {entries.map(op => <button type="button" disabled={busy} key={op.id} onClick={() => open(op)}
        className="flex w-full items-center gap-3 rounded-xl py-3 pr-2 text-left hover:bg-slate-50">
        <time dateTime={op.scheduled_at} className="rounded-lg bg-emerald-50 px-2.5 py-2 text-[13px] font-semibold tabular-nums text-emerald-800">{clock(new Date(dateStamp(op)))}</time>
        <span className="min-w-0 flex-1 truncate text-sm">{op.title}</span><ChevronRight className="text-slate-500" size={16}/>
      </button>)}
    </div>)}
    {!loading && (error || page?.has_more) && <button type="button" className={studioQuiet}
      onClick={() => error ? setRetry(r => r+1) : setCursor({ op: page?.operations.at(-1), refresh })}>{error ? 'Reintentar' : 'Ver más de esta semana'}</button>}
  </div>
}
