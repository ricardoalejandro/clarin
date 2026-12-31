'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  AlertCircle,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Loader2,
  MessagesSquare,
  Maximize2,
  Minimize2,
  CalendarClock,
  RefreshCw,
  Search,
  X,
} from 'lucide-react'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import { api } from '@/lib/api'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { AgentExclusions } from '@/components/bots/AgentExclusions'
import { ChatMemory } from './AgentMemory'
import { input, quiet, secondary } from './BotFields'
import { botOptions } from './useBotWorkspace'
import { providerName, type Publication } from './botStudio'
import {
  attentionFilters,
  followFilters,
  deadline,
  validConversationPage,
  type AccessFailure,
  type AttentionFilter,
  type Conversation,
  type ConversationPage,
  type Cursor,
} from './agentConversations'
import { ConversationRow, ConfirmAttention, type Operation } from './ConversationRow'

type Props = {
  account: string
  user: string
  bot: string
  live: Publication
  onClose: () => void
  onAccessFailure: AccessFailure
}
type Query = { search: string; filter: AttentionFilter; pages: Cursor[] }
const firstPage: Query = { search: '', filter: '', pages: [] }
const pendingDelays = [2500, 7500, 15000]

export function BotConversations(props: Props) {
  return (
    <ConversationSession key={[props.account, props.user, props.bot, props.live.id].join(':')} {...props} />
  )
}

function ConversationSession({ account, user, bot, live, onClose, onAccessFailure }: Props) {
  const [query, setQuery] = useState(firstPage)
  const [page, setPage] = useState<ConversationPage & { received: number; attempt: number }>()
  const [maximized, setMaximized] = useState(false)
  const [memory, setMemory] = useState<Conversation>()
  const [lockedMemory, setLockedMemory] = useState(false)
  const [exception, setException] = useState<Conversation>()
  const [selected, setSelected] = useState<Operation>()
  const [details, setDetails] = useState('')
  const [busy, setBusy] = useState<'read' | 'write' | undefined>('read')
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const dialog = useRef<HTMLDivElement>(null)
  const memoryBack = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const task = useRef<AbortController | null>(null)
  const timer = useRef<number | undefined>(undefined)
  const restore = useRef<HTMLElement | null>(null)
  const callbacks = useRef(onAccessFailure)
  callbacks.current = onAccessFailure

  const cancelRead = useCallback(() => {
    window.clearTimeout(timer.current)
    task.current?.abort()
    task.current = null
  }, [])
  const request = useCallback(
    async (next: Query, operation?: Operation, attempt = 0) => {
      cancelRead()
      const controller = new AbortController()
      task.current = controller
      const { signal } = controller
      const timeout = window.setTimeout(() => controller.abort(), 12000)
      const endpoint = '/api/ai-bots/' + bot + '/conversations'
      const post = (path: string, body: object) =>
        api<ConversationPage>(path === '/followup' ? '/api/ai-bots/' + bot + path : endpoint + path, {
          method: 'POST',
          signal,
          ...botOptions(account, user),
          body: JSON.stringify({ publication_id: live.id, ...body }),
        })
      setBusy(operation ? 'write' : 'read')
      setError('')
      setNotice('')
      const ignore = (response: Parameters<AccessFailure>[0]) => {
        if (task.current !== controller || signal.aborted) return true
        if (!callbacks.current(response, { action: 'conversations' })) return false
        setPage(undefined)
        return true
      }
      let changed = false
      try {
        if (operation) {
          const { row, action } = operation
          const result =
            'follow' in operation
              ? await post('/followup', {
                  id: operation.follow.id,
                  version: operation.follow.version,
                  chat_id: row.id,
                  action,
                  at: operation.at,
                  confirmed: true,
                })
              : await post('/' + row.id, { version: row.version, action, confirmed: true })
          if (ignore(result)) return
          if (
            !result.success ||
            result.data?.account_id !== account ||
            result.data?.publication_id !== live.id
          ) {
            setError(
              result.status === 409
                ? 'La conversación cambió. Actualiza la lista antes de continuar.'
                : 'No se pudo confirmar el cambio. Actualiza la lista para comprobarlo.'
            )
            return
          }
          changed = true
        }
        const result = await post('', {
          search: next.search.trim(),
          filter: next.filter,
          cursor: next.pages.at(-1),
        })
        if (ignore(result)) return
        if (!result.success || !validConversationPage(result.data, account, live.id)) {
          setError('No se pudo verificar la atención de esta línea. Actualiza la lista.')
          return
        }
        setPage({ ...result.data, received: Date.now(), attempt })
        if (operation) {
          const latest = result.data.conversations.find((row) => row.id === operation.row.id)
          const taking = operation.action === 'takeover'
          if ('follow' in operation) setNotice('Seguimiento actualizado.')
          else if (operation.action === 'suggest')
            setNotice('Sugerencias activas para los próximos mensajes.')
          else if (latest && latest.state !== (taking ? 'paused' : 'automatic')) {
            setNotice('Estado actualizado. Esta conversación volvió a cambiar.')
          } else {
            setNotice(
              taking
                ? 'El equipo tiene el control de este chat.'
                : 'El agente podrá atender el próximo mensaje.'
            )
          }
        }
      } catch {
        if (task.current === controller) setError('No se pudo confirmar el estado. Actualiza la lista.')
      } finally {
        window.clearTimeout(timeout)
        if (task.current === controller) {
          if (signal.aborted)
            setError('La consulta tardó demasiado. Actualiza la lista para comprobar el estado.')
          if (operation) {
            if (changed) setDetails('')
            setSelected(undefined)
          }
          task.current = null
          setBusy(undefined)
        }
      }
    },
    [account, bot, user, live.id, cancelRead]
  )

  useEffect(() => {
    void request(firstPage)
    return cancelRead
  }, [request, cancelRead])

  const blocked = !!busy || !!error
  const writing = busy === 'write'
  const subview = !!(selected || memory || exception)
  const now = Date.now() + (page?.server_time ? Date.parse(page.server_time) - page.received : 0)
  useEffect(() => {
    if (!notice) return
    const id = window.setTimeout(() => setNotice(''), 4000)
    return () => window.clearTimeout(id)
  }, [notice])
  useEffect(() => {
    if (blocked || subview || !page) return
    // Expiry needs one refresh. An actual in-flight message may also
    // finish without adding a new outgoing message, e.g. a failed notice.
    // Follow only those turns, for at most three reads across the page.
    const base = page.server_time ? Date.parse(page.server_time) : page.received
    const end = Math.min(
      ...page.conversations.map((row) => Date.parse(deadline(row) || '')).filter((t) => t > base)
    )
    const follow = page.conversations.some((row) => row.processing) ? pendingDelays[page.attempt] : undefined
    const due = Math.min(end - base + 600, follow ?? Infinity)
    if (!Number.isFinite(due)) return
    const refresh = () => {
      if (document.visibilityState === 'hidden') {
        document.addEventListener('visibilitychange', refresh, { once: true })
        return
      }
      if (!task.current) void request(query, undefined, page.attempt + 1)
    }
    const id = window.setTimeout(
      refresh,
      Math.min(2147483647, Math.max(0, due - (Date.now() - page.received)))
    )
    return () => {
      window.clearTimeout(id)
      document.removeEventListener('visibilitychange', refresh)
    }
  }, [query, page, request, subview, blocked])

  function navigate(next: Query, typing = false) {
    if (writing) return
    cancelRead()
    setQuery(next)
    setBusy('read')
    setNotice('')
    setError('')
    setDetails('')
    if (list.current) list.current.scrollTop = 0
    if (typing) timer.current = window.setTimeout(() => void request(next), SEARCH_DEBOUNCE_MS)
    else void request(next)
  }
  function close() {
    if (writing || lockedMemory) return
    if (selected) setSelected(undefined)
    else if (memory) memoryBack.current?.click()
    else onClose()
  }
  useAccessibleDialog(!exception, dialog, close)
  useEffect(() => {
    if (subview || !restore.current) return
    const node = restore.current
    restore.current = null
    if (node.isConnected && !node.hasAttribute('disabled')) node.focus({ preventScroll: true })
    else search.current?.focus({ preventScroll: true })
  }, [subview])

  if (exception)
    return (
      <AgentExclusions
        account={account}
        user={user}
        bot={bot}
        phone={exception.phone}
        name={live.name}
        onClose={() => {
          setException(undefined)
          void request(query)
        }}
        onAccessFailure={onAccessFailure}
      />
    )
  if (typeof document === 'undefined') return null

  const rows = page?.conversations || []
  const back = query.pages.length > 0
  const next = page?.next_cursor
  return createPortal(
    <div
      className="app-viewport fixed inset-0 flex items-stretch justify-center bg-slate-950/50 backdrop-blur-[2px] sm:items-center sm:p-4"
      style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }}
      onMouseDown={(event) => {
        if (event.target === event.currentTarget) close()
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="Conversaciones"
        aria-busy={writing || undefined}
        tabIndex={-1}
        ref={dialog}
        className={
          'flex max-h-full w-full flex-col overflow-hidden bg-white text-sm text-slate-700 shadow-2xl outline-none sm:rounded-3xl ' +
          (selected
            ? 'sm:max-w-[478px]'
            : memory
              ? 'sm:max-w-[620px]'
              : maximized
                ? 'h-full sm:max-w-full'
                : 'sm:max-w-[896px]')
        }
      >
        <header className="flex shrink-0 items-center gap-3 border-b border-slate-100 px-4 py-3 sm:px-6 sm:py-4">
          <span className="grid h-11 w-11 shrink-0 place-items-center rounded-2xl bg-emerald-50 text-emerald-700">
            <MessagesSquare size={21} />
          </span>
          <div className="min-w-0 flex-1">
            <h2 className="text-lg font-semibold leading-6 tracking-tight text-slate-900 sm:text-xl">
              Conversaciones
            </h2>
            <p className="mt-0.5 flex items-center gap-1 text-[13px] text-slate-600" title={live.name}>
              <span className="truncate">{live.name}</span>
              <span className="shrink-0 tabular-nums">· +{live.phone}</span>
            </p>
          </div>
          {!selected && !memory && (
            <span className="hidden text-xs text-slate-500 sm:block">
              {providerName(live.provider)} · {live.audience === 'pilot' ? 'Solo pruebas' : 'Chats privados'}
            </span>
          )}
          {!selected && !memory && (
            <button
              type="button"
              className={quiet + ' !px-2'}
              aria-pressed={maximized}
              aria-label={maximized ? 'Restaurar tamaño' : 'Maximizar conversaciones'}
              onClick={() => setMaximized(!maximized)}
            >
              {maximized ? <Minimize2 size={17} /> : <Maximize2 size={17} />}
            </button>
          )}
          <button
            type="button"
            className={quiet + ' !px-2'}
            aria-label={
              selected ? 'Cerrar confirmación' : memory ? 'Cerrar memoria' : 'Cerrar conversaciones'
            }
            disabled={writing || lockedMemory}
            onClick={close}
          >
            <X size={19} />
          </button>
        </header>
        {memory && (
          <div className="min-h-0 overflow-y-auto overscroll-contain">
            <ChatMemory
              key={memory.id}
              account={account}
              user={user}
              bot={bot}
              publication={live.id}
              chat={memory.id}
              name={memory.name || (memory.phone ? '+' + memory.phone : 'Chat sin número visible')}
              backRef={memoryBack}
              onLock={setLockedMemory}
              back={() => {
                setMemory(undefined)
                void request(query)
              }}
              onFailure={(response) => onAccessFailure(response, { action: 'conversations' })}
            />
          </div>
        )}
        {selected && (
          <ConfirmAttention
            operation={selected}
            live={live}
            now={now}
            busy={writing}
            cancel={() => setSelected(undefined)}
            submit={(operation) => {
              if (!task.current) void request(query, operation)
            }}
          />
        )}
        <div hidden={subview} className={subview ? 'hidden' : 'flex min-h-0 flex-1 flex-col'}>
          <div className="shrink-0 space-y-2 border-b border-slate-100 px-3 pt-3 sm:px-6 sm:pt-4">
            <div className="flex gap-2">
              <div className="relative min-w-0 flex-1">
                <Search size={17} className="pointer-events-none absolute left-3.5 top-3.5 text-slate-500" />
                <input
                  ref={search}
                  value={query.search}
                  maxLength={100}
                  autoComplete="off"
                  disabled={writing}
                  className={input + ' min-h-11 !bg-slate-50 !pl-10 !pr-11'}
                  placeholder="Nombre o teléfono"
                  aria-label="Buscar por nombre o teléfono"
                  onChange={(event) => navigate({ ...query, search: event.target.value, pages: [] }, true)}
                />
                {query.search && (
                  <button
                    type="button"
                    aria-label="Limpiar búsqueda"
                    className={quiet + ' absolute inset-y-0 right-0 !px-2'}
                    onClick={() => {
                      navigate({ ...query, search: '', pages: [] })
                      search.current?.focus()
                    }}
                  >
                    <X size={15} />
                  </button>
                )}
              </div>
              <label
                className={
                  'relative flex min-h-11 shrink-0 cursor-pointer items-center focus-within:ring-2 focus-within:ring-emerald-600 gap-1.5 rounded-xl border px-3 ' +
                  (followFilters.some(([key]) => key === query.filter)
                    ? 'border-emerald-300 bg-emerald-50 text-emerald-800'
                    : 'border-slate-200 text-slate-700')
                }
              >
                <CalendarClock size={17} />
                <span className="hidden text-[13px] font-medium sm:inline">
                  {followFilters.find(([key]) => key === query.filter)?.[1] || 'Seguimiento'}
                </span>
                <select
                  aria-label="Filtrar por seguimiento"
                  disabled={writing}
                  value={followFilters.some(([key]) => key === query.filter) ? query.filter : ''}
                  onChange={(e) =>
                    navigate({ ...query, filter: e.target.value as AttentionFilter, pages: [] })
                  }
                  className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
                >
                  <option value="">Todas las conversaciones</option>
                  {followFilters.map(([key, label]) => (
                    <option key={key} value={key}>
                      {label}
                    </option>
                  ))}
                </select>
              </label>
              <button
                type="button"
                className={secondary + ' !px-2'}
                aria-label="Actualizar lista"
                title="Actualizar lista"
                disabled={!!busy}
                onClick={() => void request(query)}
              >
                <RefreshCw className={busy === 'read' ? 'motion-safe:animate-spin' : ''} size={16} />
              </button>
            </div>
            <div className="flex items-center justify-between gap-2">
              <div className="flex min-w-0 overflow-x-auto" role="group" aria-label="Filtrar conversaciones">
                {attentionFilters.map(([key, value]) => (
                  <button
                    type="button"
                    key={key}
                    aria-pressed={query.filter === key}
                    className={
                      'min-h-11 shrink-0 border-b-2 px-2 text-xs font-medium focus-visible:outline-emerald-700 sm:px-4 sm:text-[13px] ' +
                      (query.filter === key
                        ? 'border-emerald-600 text-emerald-800'
                        : 'border-transparent text-slate-600 hover:text-slate-950')
                    }
                    onClick={() => {
                      if (query.filter !== key) navigate({ ...query, filter: key, pages: [] })
                    }}
                  >
                    {value}
                  </button>
                ))}
              </div>
              <span className="hidden shrink-0 text-xs text-slate-500 sm:inline">Hora de Lima</span>
              {followFilters.some(([key]) => key === query.filter) && (
                <button
                  type="button"
                  className="shrink-0 text-xs font-medium text-emerald-700 sm:hidden"
                  onClick={() => navigate({ ...query, filter: '', pages: [] })}
                >
                  {followFilters.find(([key]) => key === query.filter)?.[1]} ×
                </button>
              )}
            </div>
          </div>
          {notice && (
            <p
              role="status"
              className="flex shrink-0 items-center gap-2 bg-emerald-50 px-4 py-2 text-[13px] text-emerald-800 sm:px-6"
            >
              <CheckCircle2 size={16} />
              {notice}
            </p>
          )}
          <div
            className={
              'min-h-0 flex-1 overflow-y-auto overscroll-contain ' +
              (maximized ? '' : 'sm:max-h-[min(58dvh,516px)]')
            }
            ref={list}
            aria-busy={!!busy}
          >
            {error ? (
              <div
                role="alert"
                className="flex flex-wrap items-center justify-center gap-2 p-6 text-sm text-amber-900"
              >
                <AlertCircle size={16} />
                {error}
                <button type="button" className={secondary} onClick={() => void request(query)}>
                  Actualizar
                </button>
              </div>
            ) : !rows.length ? (
              <div className="flex min-h-40 flex-col items-center justify-center gap-2 px-4 py-5 text-center">
                {busy ? (
                  <p role="status" className="flex items-center gap-2 text-slate-600">
                    <Loader2 className="motion-safe:animate-spin" size={18} />
                    Consultando conversaciones…
                  </p>
                ) : (
                  <>
                    <MessagesSquare size={24} className="text-slate-400" />
                    <h3 className="font-semibold text-slate-900">
                      {query.search || query.filter || back
                        ? 'No hay coincidencias'
                        : 'Aún no hay conversaciones'}
                    </h3>
                    <p className="max-w-sm text-[13px] text-slate-600">
                      {query.search
                        ? 'Prueba con parte del nombre o del número.'
                        : query.filter || back
                          ? 'Elige otro filtro o vuelve a la primera página.'
                          : 'Aquí verás los chats privados incluidos en la publicación activa.'}
                    </p>
                    {(query.search || query.filter || back) && (
                      <button type="button" onClick={() => navigate(firstPage)} className={quiet}>
                        Ver todas
                      </button>
                    )}
                  </>
                )}
              </div>
            ) : (
              <ul inert={!!busy} className="divide-y divide-slate-100" aria-label="Atención por conversación">
                {rows.map((row) => (
                  <ConversationRow
                    key={row.id}
                    row={row}
                    live={live}
                    now={now}
                    blocked={blocked}
                    expanded={row.id === details}
                    onExpand={() => setDetails(row.id === details ? '' : row.id)}
                    onMemory={(source) => {
                      restore.current = source
                      setMemory(row)
                    }}
                    onException={() => setException(row)}
                    onFollow={(follow, action, source) => {
                      restore.current = source
                      setSelected({ row, follow, action })
                    }}
                    onOperation={(action, source) => {
                      restore.current = source
                      setSelected({ row, action })
                    }}
                  />
                ))}
              </ul>
            )}
          </div>
          {(back || next) && !error && (
            <footer className="flex shrink-0 items-center gap-2 border-t border-slate-100 px-3 py-1.5 sm:px-6">
              <span className="mr-auto text-xs text-slate-600">Página {query.pages.length + 1}</span>
              <button
                type="button"
                aria-label="Página anterior"
                disabled={!back || !!busy}
                className={quiet}
                onClick={() => navigate({ ...query, pages: query.pages.slice(0, -1) })}
              >
                <ChevronLeft size={16} />
                Anterior
              </button>
              <button
                type="button"
                aria-label="Página siguiente"
                disabled={!next || !!busy}
                className={quiet}
                onClick={() => {
                  if (next) navigate({ ...query, pages: [...query.pages, next] })
                }}
              >
                Siguiente
                <ChevronRight size={16} />
              </button>
            </footer>
          )}
        </div>
      </div>
    </div>,
    document.body
  )
}
