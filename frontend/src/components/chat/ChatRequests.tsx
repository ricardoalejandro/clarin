'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import Link from 'next/link'
import {
  AlertCircle, ArrowUpRight, Check, CheckCheck, ChevronDown, ClipboardCheck, ClipboardList,
  Clock3, Inbox, Info, Loader2, MessageCircle, RefreshCw, SlidersHorizontal, X,
} from 'lucide-react'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import { useChatRequestChoices, useChatRequestPage, type ChatRequest, type RequestChoice, type RequestWorkspace } from './useChatRequests'
import styles from './ChatRequests.module.css'
import { hasReservation, ReservationStatus } from './ReservationStatus'

type Data = ReturnType<typeof useChatRequestPage>
type WorkspaceProps = { workspace: RequestWorkspace }
type Visit = (row: ChatRequest, signal: AbortSignal) => Promise<boolean>

const kinds = { registration: 'Inscripción', change: 'Cambio', cancellation: 'Cancelación' }
const notices = {
  none: 'Sin aviso registrado', sending: 'Enviando', sent: 'Enviado', delivered: 'Entregado',
  read: 'Leído', failed: 'No se pudo enviar', uncertain: 'Envío sin confirmar',
}
const states = { pending: 'Por revisar', reviewed: 'Revisada', draft: 'Faltan datos' }
const timeline = new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'short' })
const dates = new Intl.DateTimeFormat('es-PE', { weekday: 'short', day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' })
const day = (row: ChatRequest) => {
  if (row.participation_dates?.length) return row.participation_dates.filter(d => Number.isFinite(Date.parse(d))).map(d => dates.format(new Date(d))).join(' · ')
  const date = row.fields.participation_date
  if (!date || !Number.isFinite(Date.parse(date))) return ''
  return dates.format(new Date(date))
}
const person = (row: ChatRequest) => row.fields.full_name || (row.role === 'primary' ? 'Titular' : 'Acompañante')
const role = (row: ChatRequest) => row.role === 'primary' ? 'Titular' : 'Acompañante'
const activity = (row: ChatRequest) => row.activity_name || 'Solicitud general'
const quantity = (n: number, singular: string, plural: string) => n + ' ' + (n === 1 ? singular : plural)
const total = (n: number) => quantity(n, 'solicitud', 'solicitudes')

export function RequestBadge({ count }: { count?: number }) {
  if (!count) return null
  return <span title={total(count) + ' por revisar'} className={styles.badge}>
    <ClipboardList aria-hidden size={13} strokeWidth={2.2} />
    <span aria-hidden>{count > 99 ? '99+' : count}<span className={styles.unit}> {count === 1 ? 'solicitud' : 'solicitudes'}</span></span>
    <span className="sr-only">{total(count)} por revisar</span>
  </span>
}

export function RequestFilter({ workspace, selected, disabled, onClick }: WorkspaceProps & {
  selected: boolean; disabled?: boolean; onClick: () => void
}) {
  if (!workspace.actor) return null
  const n = disabled ? 0 : workspace.markers.chats
  const label = n ? 'Solicitudes · ' + quantity(n, 'chat', 'chats') + ' por revisar' : 'Solicitudes'
  return <button type="button" aria-label={label} title={label} aria-pressed={selected} disabled={disabled} data-request-filter onClick={onClick}>
    <ClipboardList aria-hidden size={16} />
    <span>Solicitudes</span>
    {n > 0 && <strong aria-hidden>{n > 99 ? '99+' : n}</strong>}
  </button>
}

export function RequestButton({ workspace, chat }: WorkspaceProps & { chat?: { id: string; name: string } }) {
  if (!workspace.actor) return null
  const label = chat ? 'Solicitudes de este chat' : 'Bandeja de solicitudes'
  const n = chat ? workspace.markers.counts[chat.id] : workspace.markers.people
  const title = workspace.summaryFailed ? label + ' · Actualizar solicitudes' : n ? label + ' · ' + n + ' por revisar' : label
  return <button type="button" aria-label={label} title={title} aria-haspopup="dialog"
    onClick={() => chat ? workspace.openChat(chat.id, chat.name) : workspace.open()}
    className="relative grid size-11 shrink-0 place-items-center rounded-full hover:bg-black/5 focus-visible:outline-2 focus-visible:outline-emerald-700">
    <ClipboardList aria-hidden size={20} strokeWidth={1.85} className={n ? 'text-violet-700' : undefined} />
    {workspace.summaryFailed ? <AlertCircle aria-label="No se pudo actualizar el indicador" className="absolute right-1 top-1 size-3.5 bg-white text-amber-700" />
      : !!n && <span aria-hidden className="absolute right-2 top-2 size-2 rounded-full bg-violet-600 ring-2 ring-white" />}
  </button>
}

function Status({ row }: { row: ChatRequest }) {
  const Icon = row.state === 'reviewed' ? Check : row.state === 'pending' ? Clock3 : Info
  return <span data-state={row.state} className={styles.state}><Icon aria-hidden size={13} />{states[row.state]}</span>
}

function RequestFields({ row, id }: { row: ChatRequest; id: string }) {
  const fields = [
    ['Nombre completo', row.fields.full_name], ['Correo', row.fields.email], ['Participación', day(row)],
    ['Contacto por este WhatsApp', row.channel_consent === undefined ? '' : row.channel_consent ? 'Autorizado para esta solicitud' : 'No autorizado'],
    ['Edad', row.fields.age], ['Celular', row.fields.mobile], ['Ciudad', row.fields.city],
    ['Servicio', row.fields.service], ['Cantidad', row.fields.quantity], [(row.participation_dates?.length ?? 0) > 1 ? 'Fechas elegidas' : 'Sesión', row.session_label],
    ['Agente', row.agent_name], ['Aviso de recepción', notices[row.notice]],
    ['Recordatorio', hasReservation(row) && row.manual_reminder
      ? 'A cargo del equipo. Comprueba la autorización de contacto antes de enviarlo.' : ''],
  ]
  return <div id={id} className={styles.more}>
    <dl>
      {fields.map(([key, value]) => value && <div key={key}>
        <dt>{key}</dt><dd dir="auto" data-alert={key === 'Aviso de recepción' && (row.notice === 'uncertain' || row.notice === 'failed') || undefined}>{value}</dd>
      </div>)}
    </dl>
    {row.reviewed_at && <p className="mt-2 flex items-center gap-1.5 text-xs leading-5 text-emerald-800">
      <CheckCheck aria-hidden size={15} className="shrink-0" />
      <span>Revisada{row.reviewer && <> por <bdi>{row.reviewer}</bdi></>} · <time dateTime={row.reviewed_at}>{timeline.format(new Date(row.reviewed_at))}</time></span>
    </p>}
  </div>
}

function ReviewButton({ data, row }: { data: Data; row: ChatRequest }) {
  if (row.state !== 'pending') return null
  const busy = data.busy.has(row.id)
  return <button type="button" className={styles.review} disabled={busy} aria-busy={busy}
    aria-label={'Marcar revisada la solicitud de ' + person(row)} onClick={event => {
      // When the reviewed row disappears, keep keyboard focus inside the
      // workspace, on a read-only action rather than the next review.
      const button = event.currentTarget
      if (event.detail === 0 || document.activeElement === button) {
        const item = button.closest('li')
        const sibling = item?.hasAttribute('data-inline') ? item : item?.nextElementSibling || item?.previousElementSibling
        const anchor = sibling?.querySelector<HTMLButtonElement>('[data-request-details]')
          || button.closest('[data-chat-requests]')?.querySelector<HTMLButtonElement>('[data-request-close]')
        anchor?.focus({ preventScroll: true })
      }
      void data.review(row)
    }}>
    {busy ? <Loader2 aria-hidden size={15} className="animate-spin" /> : <Check aria-hidden size={15} />}
    {busy ? 'Guardando…' : 'Marcar revisada'}
  </button>
}

function Participant({ data, row, openChat }: {
  data: Data; row: ChatRequest; openChat?: React.ReactNode
}) {
  const id = useId()
  const [expanded, setExpanded] = useState(false)
  const session = row.session_label || day(row)
  return <li className={styles.participant} data-inline={!openChat || undefined} data-expanded={expanded || undefined}>
    <div className={styles.row}>
      <div className={styles.identity}>
        <strong title={person(row)} dir="auto">{person(row)}</strong>
        <span>{role(row)}{(row.kind !== 'registration' || openChat) && <span data-kind={row.kind}> · {kinds[row.kind]}</span>}</span>
      </div>
      {openChat && <div className={styles.activity}>
        <span title={activity(row)} dir="auto">{activity(row)}</span>
        {session && <span title={session} dir="auto">{session}</span>}
      </div>}
      {openChat}
      <Status row={row} />
      <div className={styles.actions}>
        <button type="button" data-request-details aria-expanded={expanded} aria-controls={expanded ? id : undefined} onClick={() => setExpanded(value => !value)}
          aria-label={(expanded ? 'Ocultar datos de ' : 'Ver datos de ') + person(row)} className={styles.dataButton}>
          {expanded ? 'Ocultar' : 'Ver datos'} <ChevronDown aria-hidden size={14} />
        </button>
        <ReviewButton row={row} data={data} />
      </div>
    </div>
    <ReservationStatus row={row} />
    {!expanded && (row.notice === 'failed' || row.notice === 'uncertain') &&
      <p className="mb-3 flex items-center gap-1.5 text-xs text-amber-800">
        <AlertCircle aria-hidden size={14} className="shrink-0" />
        {row.notice === 'failed' ? 'No se pudo enviar el aviso de recepción.' : 'Aviso de recepción sin confirmar.'}
      </p>}
    {expanded && <RequestFields id={id} row={row} />}
  </li>
}

function Feedback({ data }: { data: Data }) {
  return <>
    {data.loading && !data.page && <div role="status" className="flex items-center justify-center gap-2 py-6 text-sm text-slate-600">
      <Loader2 aria-hidden className="size-4 animate-spin" /> Cargando solicitudes…
    </div>}
    {(data.error || data.failedReview) && <div role="alert" className="flex flex-wrap items-center gap-2 rounded-xl bg-amber-50 px-3 py-1 text-xs leading-5 text-amber-900">
      <AlertCircle aria-hidden className="size-4 shrink-0" />
      <span className="min-w-[100px] flex-1">{data.error || data.failedReview}</span>
      {data.error && <button type="button" onClick={data.retry} className="min-h-11 font-semibold">Reintentar</button>}
    </div>}
    <p role="status" className="sr-only">{data.feedback}</p>
  </>
}

function LoadMore({ data }: { data: Data }) {
  if (!data.page?.next || data.error) return null
  return <button type="button" onClick={data.more} disabled={data.loadingMore || data.loading}
    className="mx-auto flex min-h-11 items-center justify-center gap-1.5 rounded-xl px-3 text-[13px] font-semibold text-emerald-800 hover:bg-emerald-50">
    {data.loadingMore ? <Loader2 aria-hidden className="size-4 animate-spin" /> : <ChevronDown aria-hidden size={15} />} Ver más solicitudes
  </button>
}

function ChatParticipants({ workspace, chatID }: WorkspaceProps & { chatID: string }) {
  const data = useChatRequestPage(workspace, encodeURIComponent(chatID) + '/requests?limit=12')
  const groups = new Map<string, ChatRequest[]>()
  for (const row of data.page?.rows || []) {
    const label = JSON.stringify([row.group_id, row.activity_name, row.fields.participation_date, row.session_label])
    const group = groups.get(label)
    if (!group) groups.set(label, [row])
    else if (row.role === 'primary') group.unshift(row)
    else group.push(row)
  }
  const n = data.page?.pending ?? workspace.markers.counts[chatID]
  return <section aria-label="Solicitudes del chat" className={styles.requests} data-side>
    <div className="flex min-h-11 flex-wrap items-center justify-between gap-x-2">
      <h4 className="inline-flex min-w-0 items-center gap-1.5 text-sm font-semibold text-slate-900">
        <ClipboardList aria-hidden size={16} className="text-violet-700" />Solicitudes
        {!!n && <span className="text-xs font-medium text-violet-800">· {n} por revisar</span>}
      </h4>
      <button className="inline-flex min-h-11 items-center gap-1 rounded-lg text-[13px] font-medium text-emerald-800 hover:underline"
        type="button" onClick={workspace.open} aria-haspopup="dialog">Abrir bandeja <ArrowUpRight aria-hidden size={14} /></button>
    </div>
    <Feedback data={data} />
    {data.page?.total === 0 && <p className="pb-3 text-xs text-slate-500">Sin solicitudes en este chat.</p>}
    {Array.from(groups, ([key, rows]) => <section key={key} className={styles.group}>
      <h5 dir="auto">{activity(rows[0])}</h5>
      {(day(rows[0]) || rows[0].session_label) && <p>{rows[0].session_label || day(rows[0])}</p>}
      <ul>{rows.map(row => <Participant key={row.id} data={data} row={row} />)}</ul>
    </section>)}
    <LoadMore data={data} />
  </section>
}

export function ChatRequestsSection({ workspace, chatID }: WorkspaceProps & { chatID: string }) {
  return workspace.actor ? <ChatParticipants key={chatID} workspace={workspace} chatID={chatID} /> : null
}

const emptyFilters = { activity: '', date: '', device_id: '', bot_id: '', kind: '' }
type Filters = typeof emptyFilters
const views = [['pending', 'Por revisar'], ['reviewed', 'Revisadas'], ['all', 'Todas']] as const
type View = typeof views[number][0]

function FiltersForm({ workspace, current, onApply, onCancel }: WorkspaceProps & {
  current: Filters; onApply: (filters: Filters) => void; onCancel: () => void
}) {
  const { choices, loading, error, retry } = useChatRequestChoices(workspace)
  const [draft, setDraft] = useState(current)
  const date = useOperationalDateFields()
  const select = (key: keyof Filters, name: string, type?: RequestChoice['kind']) => {
    const options = type ? choices.filter(item => item.kind === type) : Object.entries(kinds).map(([value, label]) => ({ value, label }))
    return <label>{name}
      <select disabled={!!type && loading} value={draft[key]} onChange={event => setDraft({ ...draft, [key]: event.target.value })}>
        <option value="">{key === 'bot_id' || key === 'kind' ? 'Todos' : 'Todas'}</option>
        {draft[key] && !options.some(item => item.value === draft[key]) && <option value={draft[key]}>Selección anterior</option>}
        {options.map(item => <option key={item.value} value={item.value}>{item.label}</option>)}
      </select>
    </label>
  }
  return <form aria-label="Filtros de solicitudes" className={styles.filters} onSubmit={event => {
    event.preventDefault()
    if (date.validate()) onApply({ ...draft, date: date.value('day', draft.date) })
  }}>
    {error && <p role="alert" className="col-span-full text-xs text-amber-900">{error}
      <button className="ml-2 min-h-11 font-semibold" type="button" onClick={retry}>Reintentar</button>
    </p>}
    {select('activity', 'Actividad', 'activity')}
    <div><span>Fecha de participación</span>
      <OperationalDatePicker mode="date" compact value={draft.date} onChange={value => setDraft({ ...draft, date: value })}
        label="Fecha de participación" placeholder="Cualquier día" onDraftStateChange={date.track('day')} />
    </div>
    {select('device_id', 'Línea', 'device')}
    {select('bot_id', 'Agente', 'agent')}
    {select('kind', 'Tipo de solicitud')}
    <div className="col-span-full flex flex-wrap items-center justify-end gap-2">
      <button type="button" className="mr-auto px-1 text-slate-700 hover:underline" onClick={() => { date.reset(); setDraft(emptyFilters) }}>Limpiar</button>
      <button type="button" className="rounded-xl px-3 text-slate-700 hover:bg-slate-100" onClick={onCancel}>Cancelar</button>
      <button type="submit" className="rounded-xl bg-emerald-700 px-4 text-white hover:bg-emerald-800">Aplicar</button>
    </div>
  </form>
}

function VisitChat({ workspace, row, visit, busy }: WorkspaceProps & {
  row: ChatRequest; visit: () => void; busy: boolean
}) {
  const title = 'Abrir chat de ' + row.chat_name + ' · ' + row.device_name
  const contents = <>
    <span className="flex min-w-0 items-center gap-1"><MessageCircle aria-hidden size={14} className="shrink-0" />
      <span dir="auto" className="truncate">{row.chat_name}</span>
      {busy ? <Loader2 aria-hidden className="size-3 shrink-0 animate-spin" /> : <ArrowUpRight aria-hidden size={13} className="shrink-0" />}
    </span>
    <span dir="auto" className="truncate">{row.device_name}{row.provider === 'whatsapp_cloud_api' && ' · API'}</span>
  </>
  if (row.provider !== workspace.provider) {
    const base = row.provider === 'whatsapp_cloud_api' ? '/dashboard/chat-api' : '/dashboard/chats'
    const params = new URLSearchParams({ open: row.chat_id, device: row.device_id })
    return <Link href={base + '?' + params} prefetch={false} className={styles.link} title={title} aria-label={title}>{contents}</Link>
  }
  return <button type="button" title={title} aria-label={title} className={styles.link} onClick={visit} disabled={busy}>{contents}</button>
}

function InboxRows({ workspace, visit, filterButton }: WorkspaceProps & {
  visit: Visit; filterButton: React.RefObject<HTMLButtonElement | null>
}) {
  const [view, setView] = useState<View>('pending')
  const [current, setCurrent] = useState<Filters>(emptyFilters)
  const [filtering, setFiltering] = useState(false)
  const [opening, setOpening] = useState('')
  const [alert, setAlert] = useState('')
  const navigate = useRef<AbortController | null>(null)
  const viewport = useRef<HTMLDivElement>(null)
  const filters = Object.entries(current).filter(([, value]) => value)
  const path = 'requests?' + new URLSearchParams([['state', view], ['limit', '40'], ...filters])
  const data = useChatRequestPage(workspace, path)
  const page = data.page
  const filter = (visible: boolean) => {
    setFiltering(visible)
    if (viewport.current) viewport.current.scrollTop = 0
    if (!visible) filterButton.current?.focus({ preventScroll: true })
  }
  useEffect(() => {
    setAlert('')
    setOpening('')
    if (viewport.current) viewport.current.scrollTop = 0
    return () => navigate.current?.abort()
  }, [path])
  const open = async (row: ChatRequest) => {
    navigate.current?.abort()
    const controller = new AbortController()
    navigate.current = controller
    setOpening(row.id)
    setAlert('')
    const ok = await visit(row, controller.signal).catch(() => false)
    if (controller.signal.aborted) return
    if (ok) workspace.close()
    else {
      setOpening('')
      setAlert('No pudimos abrir esta conversación. Comprueba la cuenta y la línea.')
    }
  }
  return <>
    <div className={styles.tools}>
      <div className={styles.views} role="group" aria-label="Estado de las solicitudes">
        {views.map(([key, label]) => <button key={key} type="button" aria-pressed={key === view}
          onClick={() => setView(key)}>{label}</button>)}
      </div>
      <button type="button" className={styles.filterButton} ref={filterButton} aria-label="Filtros de solicitudes"
        aria-expanded={filtering} onClick={() => filter(!filtering)}>
        <SlidersHorizontal aria-hidden size={16} /><span>Filtros</span>
        {!!filters.length && <strong>{filters.length}</strong>}
      </button>
    </div>
    <div className={styles.viewport} ref={viewport} aria-busy={data.loading}>
      {filtering && <FiltersForm workspace={workspace} current={current} onCancel={() => filter(false)}
        onApply={next => { setCurrent(next); filter(false) }} />}
      <div className={styles.metrics}>
        <p aria-live="polite">{page && <>
          <strong>{quantity(page.total, 'persona', 'personas')}</strong>
          {' · '}{quantity(page.chats, 'conversación', 'conversaciones')}
        </>}</p>
        {!!filters.length && <button type="button" onClick={() => { setCurrent(emptyFilters); filter(false) }}>Quitar filtros</button>}
      </div>
      {alert && <p role="alert" className="mb-2 rounded-xl bg-amber-50 p-3 text-sm text-amber-900">{alert}</p>}
      <Feedback data={data} />
      {page && page.total > 0 && <>
        <div className={styles.columns} aria-hidden>
          <span>Participante</span><span>Actividad</span><span>Conversación</span><span>Estado</span><span>Revisión</span>
        </div>
        <ul aria-label="Solicitudes por participante">
          {page.rows.map(row => <Participant key={row.id} row={row} data={data}
            openChat={<VisitChat row={row} workspace={workspace} busy={opening === row.id} visit={() => void open(row)} />} />)}
        </ul>
        <LoadMore data={data} />
      </>}
      {page?.total === 0 && <div className={styles.empty}>
        <span>{view === 'pending' && !filters.length ? <ClipboardCheck aria-hidden /> : <Inbox aria-hidden />}</span>
        <h3>{filters.length ? 'Sin coincidencias' : view === 'pending' ? 'Todo revisado' : view === 'reviewed' ? 'Aún no has revisado solicitudes' : 'Todavía no hay solicitudes'}</h3>
        <p>{filters.length ? 'Cambia la actividad, la fecha o los demás filtros para ampliar la búsqueda.'
          : view === 'reviewed' ? 'Las solicitudes que revise tu equipo aparecerán aquí.'
          : 'Cuando un agente reciba los datos de una persona, aquí aparecerá su solicitud.'}</p>
      </div>}
    </div>
  </>
}

export function ChatRequestsDialog({ workspace, visit }: WorkspaceProps & { visit: Visit }) {
  const ref = useRef<HTMLDivElement>(null)
  const close = useRef<HTMLButtonElement>(null)
  const title = useId()
  const show = !!workspace.actor && !!workspace.target
  const target = workspace.target
  const filterButton = useRef<HTMLButtonElement>(null)
  const escape = () => {
    if (filterButton.current?.getAttribute('aria-expanded') === 'true') filterButton.current.click()
    else workspace.close()
  }
  useAccessibleDialog(show, ref, escape, close)
  if (!show || !target) return null
  return createPortal(<div className={styles.scrim} style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }}
    onClick={event => { if (event.target === event.currentTarget) workspace.close() }}>
    <div ref={ref} className={styles.requests + " clarin-messaging"} role="dialog" aria-modal="true" aria-labelledby={title} data-chat-requests
      data-conversation={target !== 'inbox' || undefined} tabIndex={-1}
      onKeyDown={event => {
        if (event.key !== 'Escape' || event.defaultPrevented || event.nativeEvent.isComposing) return
        event.stopPropagation()
        event.preventDefault()
        escape()
      }}>
      <header className={styles.header}>
        <span className={styles.symbol}><ClipboardList aria-hidden size={21} /></span>
        <div className="min-w-0 flex-1">
          <h2 id={title} className="text-lg font-semibold tracking-tight text-slate-950">{target === 'inbox' ? 'Bandeja de solicitudes' : 'Solicitudes del chat'}</h2>
          <p className="truncate text-[13px] text-slate-600">{target === 'inbox' ? 'Todas las líneas de WhatsApp' : target.name}</p>
        </div>
        <button type="button" aria-label="Actualizar solicitudes" title="Actualizar" onClick={workspace.refresh}><RefreshCw aria-hidden size={17} /></button>
        <button type="button" ref={close} data-request-close aria-label="Cerrar solicitudes" onClick={workspace.close}><X aria-hidden size={20} /></button>
      </header>
      {target === 'inbox' ? <InboxRows workspace={workspace} visit={visit} filterButton={filterButton} />
        : <div className={styles.viewport}><ChatRequestsSection workspace={workspace} chatID={target.id} /></div>}
      <footer className={styles.footer}><Info aria-hidden size={15} className="shrink-0" />
        La revisión es interna. No cambia las reservas ni envía mensajes.
      </footer>
    </div>
  </div>, document.body)
}
