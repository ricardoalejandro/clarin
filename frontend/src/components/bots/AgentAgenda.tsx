'use client'

import { useEffect, useRef, useState } from 'react'
import { CalendarDays, Check, ChevronDown, Plus, Search, X } from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { api } from '@/lib/api'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { botOptions } from './useBotWorkspace'
import { RowActions, type ProfilePanel } from './AgentTraining'
import { input, Note, secondary, TextField } from './BotFields'
import type { AgentArticle } from './botStudio'
import { newInstructionId } from './instructions'

export type ListedEvent = { id: string; name: string; event_date: string; location?: string }
const localZone = 'America/Lima'
const eventDate = new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'short', timeZone: localZone })
function EventLabel({ event }: { event: ListedEvent }) {
  return (
    <span className="min-w-0 flex-1 text-left [overflow-wrap:anywhere]">
      <span className="block font-medium text-slate-900">{event.name}</span>
      <span className="text-xs text-slate-600">
        {eventDate.format(new Date(event.event_date))}
        {event.location && ' · ' + event.location}
      </span>
    </span>
  )
}

function useEvents(account: string, user: string, ids: string, query: string, enabled: boolean) {
  const [rows, setRows] = useState<ListedEvent[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  const serial = useRef(0)
  useEffect(() => {
    const current = ++serial.current
    setRows([])
    setError('')
    setBusy(enabled)
    if (!enabled) return
    const task = new AbortController()
    const timer = window.setTimeout(
      async () => {
        const timeout = window.setTimeout(() => task.abort(), 12000)
        try {
          const result = await api<{ account_id: string; events: ListedEvent[] }>('/api/ai-bots/events', {
            method: 'POST',
            ...botOptions(account, user),
            signal: task.signal,
            body: JSON.stringify(ids ? { ids: ids.split(',') } : { search: query.trim() }),
          })
          if (current !== serial.current) return
          const data = result.data
          if (
            !result.success ||
            data?.account_id !== account ||
            !Array.isArray(data.events) ||
            !data.events.every(
              (e) => typeof e.name === 'string' && typeof e.id === 'string' && Number.isFinite(Date.parse(e.event_date))
            )
          ) {
            setError(result.status === 403 ? 'Necesitas acceso a Eventos.' : 'No se pudo consultar la agenda.')
            return
          }
          setRows(data.events)
        } catch {
          if (current === serial.current) setError('No se pudo consultar la agenda.')
        } finally {
          window.clearTimeout(timeout)
          if (current === serial.current) setBusy(false)
        }
      },
      query ? SEARCH_DEBOUNCE_MS : 0
    )
    return () => {
      serial.current++
      task.abort()
      window.clearTimeout(timer)
    }
  }, [account, user, query, ids, enabled, retry])
  return { rows, busy, error, retry: () => setRetry((v) => v + 1) }
}

function Feedback({ state }: { state: ReturnType<typeof useEvents> }) {
  return state.busy ? (
    <p role="status" className="py-2 text-xs text-slate-500">
      Consultando eventos…
    </p>
  ) : state.error ? (
    <p role="alert" className="py-2 text-xs text-rose-800">
      {state.error}{' '}
      <button type="button" className="font-semibold underline" onClick={state.retry}>
        Reintentar
      </button>
    </p>
  ) : null
}

export function articleStatus(article: AgentArticle, today: string) {
  if (article.disabled) return 'En pausa'
  if (article.until && article.until < today) return 'Vencida'
  if (article.from && article.from > today) return 'Programada'
  return 'Vigente'
}

export function AgentAgenda({ account, user, profile, onChange }: ProfilePanel & { account: string; user: string }) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const ids = profile.event_ids || []
  const linked = useEvents(account, user, ids.join(','), '', ids.length > 0)
  const available = useEvents(account, user, '', query, open)
  const articles = profile.articles || []
  const today = new Intl.DateTimeFormat('sv-SE', { timeZone: localZone }).format(new Date())
  const patch = (id: string, fields: Partial<AgentArticle>) =>
    onChange({ articles: articles.map((a) => (a.id === id ? { ...a, ...fields } : a)) })
  function add() {
    const id = newInstructionId()
    onChange({ articles: [...articles, { id, title: '', text: '' }] })
    requestAnimationFrame(() => document.getElementById('article-' + id)?.focus())
  }
  return (
    <>
      <Note icon={CalendarDays}>
        Solo se comparten el nombre, la fecha y el lugar de los eventos que elijas. Los eventos cancelados, completados
        o vencidos dejan de ofrecerse. Hora de Lima.
      </Note>
      <div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="font-semibold text-slate-900">
            Eventos vinculados <span className="ml-1 text-xs font-normal text-slate-500">{ids.length}/12</span>
          </h3>
          <button type="button" aria-expanded={open} className={secondary} onClick={() => setOpen(!open)}>
            Elegir eventos
            <ChevronDown size={14} className={open ? 'rotate-180' : ''} />
          </button>
        </div>
        {open && (
          <div className="mt-2 rounded-2xl bg-slate-50 p-3">
            <label className="relative block">
              <Search size={15} className="absolute left-3 top-3.5 text-slate-500" />
              <input
                className={input + ' !pl-9'}
                autoComplete="off"
                maxLength={120}
                aria-label="Buscar eventos"
                placeholder="Buscar eventos activos"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            <Feedback state={available} />
            {!available.busy && !available.error && !available.rows.length && (
              <p className="py-3 text-xs text-slate-500">No hay eventos activos con fecha disponible.</p>
            )}
            <div className="mt-1 max-h-64 overflow-y-auto">
              {available.rows.map((event) => {
                const selected = ids.includes(event.id)
                return (
                  <button
                    type="button"
                    key={event.id}
                    aria-pressed={selected}
                    disabled={ids.length >= 12 && !selected}
                    className="flex min-h-11 w-full items-center gap-3 rounded-lg p-2 hover:bg-white disabled:opacity-50"
                    onClick={() =>
                      onChange({ event_ids: selected ? ids.filter((id) => id !== event.id) : [...ids, event.id] })
                    }
                  >
                    <EventLabel event={event} />
                    <span
                      className={
                        'grid h-5 w-5 shrink-0 place-items-center rounded-md border ' +
                        (selected ? 'border-emerald-700 bg-emerald-700 text-white' : 'border-slate-300 bg-white')
                      }
                    >
                      {selected && <Check size={14} />}
                    </span>
                  </button>
                )
              })}
            </div>
            {available.rows.length === 25 && (
              <p className="text-xs text-slate-500">Se muestran 25 resultados. Escribe para acotar.</p>
            )}
          </div>
        )}
        <Feedback state={linked} />
        {!linked.busy &&
          !linked.error &&
          ids.map((id, i) => {
            const event = linked.rows.find((e) => e.id === id)
            return (
              <div className="flex items-center gap-2 border-b border-slate-100 py-1" key={id}>
                {event ? (
                  <EventLabel event={event} />
                ) : (
                  <span className="flex-1 text-xs text-amber-800">Evento {i + 1} fuera de vigencia o sin acceso</span>
                )}
                <button
                  type="button"
                  aria-label={'Desvincular ' + (event?.name || 'evento ' + (i + 1))}
                  className="grid h-11 w-11 shrink-0 place-items-center rounded-xl text-slate-500 hover:bg-slate-100"
                  onClick={() => onChange({ event_ids: ids.filter((v) => v !== id) })}
                >
                  <X size={15} />
                </button>
              </div>
            )
          })}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 pt-4">
        <div>
          <h3 className="font-semibold text-slate-900">Fichas de conocimiento</h3>
          <p className="mt-1 text-xs text-slate-500">Con o sin fecha de vigencia</p>
        </div>
        <button type="button" className={secondary} onClick={add} disabled={articles.length >= 12}>
          <Plus size={16} />
          Añadir ficha
        </button>
      </div>
      {articles.map((a, i) => (
        <div key={a.id} className="space-y-3 rounded-2xl border border-slate-200 p-3">
          <div className="flex flex-wrap items-center justify-between gap-x-2">
            <span className="text-xs font-medium text-slate-600">{articleStatus(a, today)}</span>
            <RowActions
              label={'ficha ' + (i + 1)}
              disabled={a.disabled}
              toggle={() => patch(a.id, { disabled: !a.disabled })}
              remove={() => onChange({ articles: articles.filter((v) => v.id !== a.id) })}
            />
          </div>
          <input
            id={'article-' + a.id}
            value={a.title}
            onChange={(e) => patch(a.id, { title: e.target.value })}
            className={input}
            maxLength={100}
            aria-label="Título de la ficha"
            placeholder="Título de la ficha"
          />
          <TextField
            label="Contenido"
            hint="Información que el agente puede compartir"
            rows={3}
            max={3000}
            value={a.text}
            onChange={(text) => patch(a.id, { text })}
          />
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,165px),1fr))] gap-2">
            <OperationalDatePicker
              compact
              mode="date"
              label="Desde"
              value={a.from || ''}
              showQuickValues={false}
              onChange={(from) => patch(a.id, { from })}
            />
            <OperationalDatePicker
              compact
              mode="date"
              label="Hasta inclusive"
              value={a.until || ''}
              showQuickValues={false}
              onChange={(until) => patch(a.id, { until })}
            />
          </div>
          {a.from && a.until && a.from > a.until && (
            <p className="text-xs text-rose-700" role="alert">
              El fin debe ser igual o posterior al inicio.
            </p>
          )}
        </div>
      ))}
      {articles.length > 0 && (
        <p className="text-right text-xs text-slate-500">
          {articles.reduce((n, a) => n + Array.from(a.title + a.text).length, 0)}/6000 caracteres
        </p>
      )}
    </>
  )
}
