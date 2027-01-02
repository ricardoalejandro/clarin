'use client'

import { useEffect, useRef, useState } from 'react'
import {
  CalendarDays,
  Check,
  ChevronDown,
  Plus,
  Search,
  X,
  ImagePlus,
  Image as Picture,
  Sparkles,
  RefreshCw,
} from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { api } from '@/lib/api'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { botOptions } from './useBotWorkspace'
import { RowActions, type ProfilePanel } from './AgentTraining'
import { input, Note, quiet, secondary, TextField } from './BotFields'
import { defaultBotModel, type AgentArticle } from './botStudio'
import { AgentImagePicker, ImageThumb, ReadAgentImage } from './AgentImageLibrary'
import { useAgentImages, maxImages, imageTitle, type ImageScope, type AgentImage } from './agentImages'
import { SessionAgenda, type ConfigureClosing } from './SessionAgenda'
import { newInstructionId } from './instructions'

export type ListedEvent = { id: string; name: string; event_date: string; location?: string; session_dates?: { starts_at: string }[] }
const localZone = 'America/Lima'
const eventDate = new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'short', timeZone: localZone })
function EventLabel({ event }: { event: ListedEvent }) {
  return (
    <span className="min-w-0 flex-1 text-left [overflow-wrap:anywhere]">
      <span className="block font-medium text-slate-900">{event.name}</span>
      <span className="text-xs text-slate-600">
        {event.session_dates?.length
          ? event.session_dates.map(d => eventDate.format(new Date(d.starts_at))).join(' · ')
          : eventDate.format(new Date(event.event_date))}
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
              (e) => typeof e.name === 'string' && typeof e.id === 'string' && Number.isFinite(Date.parse(e.event_date)) &&
                (e.session_dates === undefined || (Array.isArray(e.session_dates) && e.session_dates.every(d => d && Number.isFinite(Date.parse(d.starts_at)))))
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

type ArticleProps = ProfilePanel & ImageScope & { keyRevision?: number; imagesOnly?: boolean }

export function AgentAgenda({ account, user, profile, onChange, keyRevision, onConfigure }: ArticleProps & { onConfigure?: ConfigureClosing }) {
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const ids = profile.event_ids || []
  const linked = useEvents(account, user, ids.join(','), '', ids.length > 0)
  const available = useEvents(account, user, '', query, open)
  return (
    <>
      <Note icon={CalendarDays}>
        El agente usa el nombre, las fechas vigentes y el lugar de los eventos vinculados. Al editar las fechas en Eventos, la agenda se actualiza. Los eventos cancelados, completados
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
      <SessionAgenda profile={profile} onChange={onChange} onConfigure={onConfigure} />
      <AgentArticles account={account} user={user} keyRevision={keyRevision} profile={profile} onChange={onChange} />
    </>
  )
}

export function AgentArticles({ account, user, keyRevision, profile, onChange, imagesOnly = false }: ArticleProps) {
  const articles = profile.articles || []
  const today = new Intl.DateTimeFormat('sv-SE', { timeZone: localZone }).format(new Date())
  const patch = (id: string, fields: Partial<AgentArticle>) =>
    onChange({ articles: articles.map((a) => (a.id === id ? { ...a, ...fields } : a)) })
  function add() {
    const id = newInstructionId()
    onChange({ articles: [...articles, { id, title: '', text: '' }] })
    requestAnimationFrame(() => document.getElementById('article-' + id)?.focus())
  }

  const [picker, setPicker] = useState<string>()
  const [reading, setReading] = useState<string>()
  const linked = articles.filter((a) => a.image_id)
  // Keep the card editable after removing its last image. A draft still
  // needs its title and contents, even when accessed through Conocimiento.
  const [detached, setDetached] = useState<string[]>([])
  const visible = imagesOnly ? articles.filter((a) => a.image_id || detached.includes(a.id)) : articles
  const scope = { account, user }
  const library = useAgentImages(scope, !!picker || linked.length > 0)
  const chosen = articles.find((a) => a.id === picker)
  const readingArticle = articles.find((a) => a.id === reading)
  const readingImage = library.images.find((image) => image.id === readingArticle?.image_id)
  const used = linked.flatMap((a) => (a.id === picker ? [] : [a.image_id!]))
  const available = linked.length < maxImages
  const total = articles.reduce((n, a) => n + Array.from(a.title + a.text).length, 0)
  const openPicker = (id: string) => {
    library.clearError()
    setPicker(id)
  }
  function chooseImage(image: AgentImage) {
    const title = imageTitle(image.name)
    if (chosen) {
      patch(chosen.id, { image_id: image.id, title: chosen.title || title })
    } else if (picker === 'create' && articles.length < 12 && available) {
      const id = newInstructionId()
      onChange({ articles: [...articles, { id, title, text: '', image_id: image.id }] })
      requestAnimationFrame(() => document.getElementById('article-' + id)?.focus())
    }
    setPicker(undefined)
  }
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 pt-4">
        <div className="min-w-0 flex-1 basis-40">
          <h3 className="text-[13px] font-semibold text-slate-900">
            {imagesOnly ? 'Imágenes para respuestas' : 'Fichas de conocimiento'}{' '}
            <span className="ml-1 text-xs font-normal text-slate-500">
              {imagesOnly ? linked.length : articles.length}/{imagesOnly ? maxImages : 12}
            </span>
          </h3>
          <p className="mt-1 text-xs leading-5 text-slate-600">
            {imagesOnly
              ? 'El agente puede enviar un afiche, horario o foto junto con su respuesta.'
              : 'Puedes añadir una imagen y fechas de vigencia a cada ficha.'}
          </p>
        </div>
        {imagesOnly ? (
          <button
            type="button"
            className={secondary}
            onClick={() => openPicker('create')}
            disabled={articles.length >= 12 || !available}
          >
            <ImagePlus size={16} />
            Añadir imagen
          </button>
        ) : (
          <button type="button" className={secondary} onClick={add} disabled={articles.length >= 12}>
            <Plus size={16} />
            Añadir ficha
          </button>
        )}
      </div>
      {imagesOnly && articles.length >= 12 && (
        <p className="text-xs text-amber-800">
          Ya tienes 12 fichas. En Agenda puedes añadir una imagen a una ficha existente.
        </p>
      )}
      {imagesOnly && !visible.length && articles.length < 12 && (
        <button
          type="button"
          onClick={() => openPicker('create')}
          className="flex w-full items-center gap-3 rounded-xl border border-dashed border-slate-300 bg-slate-50/60 p-3 text-left transition-colors hover:border-emerald-500 hover:bg-emerald-50"
        >
          <span
            aria-hidden
            className="grid h-12 w-12 shrink-0 -rotate-6 place-items-center rounded-xl border border-emerald-100 bg-white text-emerald-700 shadow-sm"
          >
            <Picture size={23} />
          </span>
          <span className="text-xs leading-5 text-slate-600">
            <strong className="block font-semibold text-slate-800">Abrir biblioteca</strong>Elige una imagen y explica
            cuándo debe enviarla. También puedes indicar hasta qué día es válida.
          </span>
        </button>
      )}
      {!picker && !reading && library.error && (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-xs text-rose-700">
          {library.error}
          <button type="button" className={quiet} onClick={() => void library.refresh()}>
            <RefreshCw size={14} />
            Reintentar
          </button>
        </div>
      )}
      {picker && (
        <AgentImagePicker
          {...scope}
          library={library}
          used={used}
          initial={chosen?.image_id}
          onClose={() => {
            setPicker(undefined)
            library.clearError()
          }}
          onChoose={chooseImage}
        />
      )}
      {readingArticle && readingImage && keyRevision && (
        <ReadAgentImage
          {...scope}
          image={readingImage}
          keyRevision={keyRevision}
          model={profile.model || defaultBotModel}
          library={library}
          text={readingArticle.text}
          remaining={Math.max(0, Math.min(3000, 6000 - total + Array.from(readingArticle.text).length))}
          onClose={() => {
            setReading(undefined)
            library.clearError()
          }}
          onApply={(text) => {
            patch(readingArticle.id, { text })
            setReading(undefined)
          }}
        />
      )}
      {visible.map((a, i) => {
        const image = library.images.find((item) => item.id === a.image_id)
        return (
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
            {a.image_id ? (
              <div className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-100 bg-slate-50 p-2.5">
                {image ? (
                  <ImageThumb {...scope} image={image} />
                ) : (
                  <div className="grid h-16 w-16 place-items-center rounded-xl bg-slate-100 text-slate-500">
                    <Picture size={22} />
                  </div>
                )}
                <div className="min-w-0 flex-1 basis-32">
                  <div className="truncate text-xs font-semibold text-slate-800">
                    {image?.name || (library.action ? 'Cargando imagen…' : 'Imagen no disponible')}
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-x-3 text-xs">
                    <button
                      type="button"
                      className="min-h-10 font-medium text-emerald-700 hover:underline"
                      onClick={() => openPicker(a.id)}
                    >
                      Cambiar
                    </button>
                    <button
                      type="button"
                      className="min-h-10 text-slate-600 hover:underline"
                      onClick={() => {
                        if (imagesOnly) setDetached((current) => current.includes(a.id) ? current : [...current, a.id])
                        patch(a.id, { image_id: undefined, send_when: undefined })
                      }}
                    >
                      Desvincular
                    </button>
                  </div>
                </div>
                {image && !!keyRevision && (
                  <button
                    type="button"
                    className={secondary + ' !px-3 text-xs'}
                    onClick={() => {
                      library.clearError()
                      setReading(a.id)
                    }}
                  >
                    <Sparkles size={14} />
                    Leer con IA
                  </button>
                )}
              </div>
            ) : (
              <div className="flex flex-wrap items-center gap-3">
                <button type="button" className={secondary} disabled={!available} onClick={() => openPicker(a.id)}>
                  <ImagePlus size={15} />
                  Adjuntar imagen
                </button>
                {imagesOnly && (
                  <p role="status" className="min-w-0 flex-1 basis-48 text-xs leading-5 text-slate-600">
                    Imagen desvinculada. Podrás seguir editando la ficha en Agenda.
                  </p>
                )}
              </div>
            )}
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
              hint={
                a.image_id
                  ? 'Describe la imagen e incluye solo los datos verificados que puede compartir.'
                  : 'Información que el agente puede compartir'
              }
              rows={3}
              max={3000}
              value={a.text}
              onChange={(text) => patch(a.id, { text })}
            />
            {a.image_id && (
              <div className="space-y-1.5">
                <TextField
                  label="Cuándo enviar la imagen"
                  optional
                  max={300}
                  rows={2}
                  value={a.send_when || ''}
                  hint="Ej. Cuando pregunten por el horario del taller de enero."
                  onChange={(send_when) => patch(a.id, { send_when })}
                />
                <p className="text-xs leading-5 text-slate-600">
                  {a.send_when?.trim()
                    ? 'Se enviará si el cliente la pide o su consulta coincide con esta indicación.'
                    : 'Si lo dejas vacío, solo se enviará cuando el cliente la pida.'}{' '}
                  Horario de Lima.
                </p>
              </div>
            )}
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
        )
      })}
      {visible.length > 0 && (
        <p className="text-right text-xs text-slate-500">{total}/6000 caracteres en todas las fichas</p>
      )}
    </>
  )
}
