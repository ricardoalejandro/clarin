'use client'

import { useState, useEffect, useRef, useCallback, useMemo, useSyncExternalStore, useContext } from 'react'
import { createPortal } from 'react-dom'
import { X, Search, Send, User, Users, Check, RefreshCw, Forward, AlertCircle, ChevronRight, CircleDashed, Copy, Loader2 } from 'lucide-react'
import type { Chat, Message } from '@/types/chat'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { SearchRequestLifecycle, type SearchRequestLease } from '@/lib/searchRequestLifecycle'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { OPERATIONAL_OVERLAY_LAYERS, useOperationalOverlayPortal, useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import { restoreDialogFocus, useDialogTabTrap } from '@/components/programs/useDialogTabTrap'
import { useChatDialogEscape } from './useChatDialogEscape'
import { bindingRevision } from './chatContinuity'
import { ChatInboxSession, matchesInboxAccount } from './chatInboxSession'
import { sendActorIsCurrent } from './useChatSendActor'
import { chatAvatar, isGroupChat } from '@/utils/chatGroups'
import { formatPhone, getChatDisplayName, isPendingChatIdentity } from '@/utils/chat'
import { matchLoadedChats } from './useChatListSearch'
import { SearchHighlight } from './chatSearchText'
import { canShareToStatus, forwardValidationCodes, forwardDestinationIssue, forwardingLabel, forwardingSessionKey, forwardLimits, forwardSourceIssue, forwardActionIssue, parseForwardReceipt, rememberForwardBatch, restoreForwardBatch, type ForwardBatchRequest, type ForwardDestinationResult, type StoredForwardBatch, type ForwardMode, type ForwardContentVariant } from './messageForwarding'

interface Props {
  message: Message
  sourceChat?: Chat | null
  deviceId: string
  deviceName?: string
  chatId: string
  onClose: () => void
  onSuccess: () => void
  onShareStatus?: () => void
  suspended?: boolean
  nativeForwardEnabled?: boolean
  copyEnabled?: boolean
}
const PAGE_SIZE = 50
const resultLabel: Record<ForwardDestinationResult['state'], string> = { pending: 'Pendiente', sending: 'Enviando', sent: 'Enviado', failed: 'No enviado', uncertain: 'Resultado por comprobar' }

export default function ForwardMessageModal(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const owner = useContext(ChatInboxSession)
  if (isAuthIdentityChanging(scope) || (owner && ((owner.scope && owner.scope !== scope) || !matchesInboxAccount(owner.account_id, props.message, props.sourceChat)))) return null
  return <ForwardMessageSession key={`${scope}:${owner?.id}:${owner?.account_id}:${owner?.sessionScope}:${props.deviceId}:${props.chatId}:${props.message.id}`} {...props} scope={scope} />
}

function ForwardMessageSession({ message, sourceChat, deviceName, deviceId, chatId, onClose, onSuccess, onShareStatus, suspended = false, nativeForwardEnabled = false, copyEnabled = true, scope }: Props & { scope: string }) {
  const owner = useContext(ChatInboxSession)
  const key = forwardingSessionKey(owner ? `${scope}:${owner.account_id}:${owner.id}:${owner.sessionScope || ''}` : scope, chatId, message.id, deviceId)
  const actorHeaders = (): Record<string, string> => owner ? {
    'X-Chat-Account-ID': owner.account_id, 'X-Chat-User-ID': owner.id,
    ...(owner.sessionScope ? { 'X-Chat-Session-Scope': owner.sessionScope } : {}),
  } : {}
  const suspendedRef = useRef(suspended); suspendedRef.current = suspended
  const mounted = useRef(true)
  const inFlight = useRef(false)
  const writeLease = useRef<AbortController | null>(null)
  const searchLifecycle = useRef(new SearchRequestLifecycle())
  const searchEdited = useRef(false)
  const current = useCallback(() => mounted.current && getAuthScope() === scope && !isAuthIdentityChanging(scope)
    && (!owner || sendActorIsCurrent({ scope, accountId: owner.account_id, userId: owner.id, sessionScope: owner.sessionScope })), [scope, owner])
  const nativeCapabilityIssue = 'El reenvío nativo aún no está verificado para este dispositivo.'
  const [capabilityRejected, setCapabilityRejected] = useState(false)
  const initial = useRef<StoredForwardBatch | null | undefined>(undefined)
  if (initial.current === undefined) {
    const restored = restoreForwardBatch(key)
    initial.current = restored?.request.source_chat_id === chatId && restored.request.source_message_id === message.id && restored.request.device_id === deviceId ? restored : null
  }
  const [batch, setBatch] = useState<StoredForwardBatch | null>(initial.current)
  const batchRef = useRef(batch); batchRef.current = batch
  const nativeIssue = forwardSourceIssue(message, deviceId, 'native', 'original', sourceChat) || (!nativeForwardEnabled || capabilityRejected ? nativeCapabilityIssue : null)
  const copyIssue = forwardActionIssue(message, deviceId, sourceChat) || (!copyEnabled ? 'El dispositivo no está disponible para enviar una copia.' : null)
  const [chosenMode, setChosenMode] = useState<ForwardMode>(() => initial.current?.request.mode ?? (initial.current ? 'native' : nativeIssue ? 'copy' : 'native'))
  const [chosenVariant, setChosenVariant] = useState<ForwardContentVariant>(() => initial.current?.request.content_variant ?? 'original')
  const mode = batch ? batch.request.mode ?? 'native' : chosenMode
  const variant = batch ? batch.request.content_variant ?? 'original' : chosenVariant
  const sourceIssue = mode === 'native' ? nativeIssue : copyIssue || forwardSourceIssue(message, deviceId, mode, variant, sourceChat)
  const sourceIssueRef = useRef(sourceIssue); sourceIssueRef.current = sourceIssue
  const optionsRef = useRef({ mode, variant }); optionsRef.current = { mode, variant }
  const needsAudioDocument = message.message_type === 'audio'
  const limits = forwardLimits(message)

  const [chats, setChats] = useState<Chat[]>([])
  const [selected, setSelected] = useState<Chat[]>([])
  const [search, setSearch] = useState('')
  const [settledSearch, setSettledSearch] = useState('')
  const [loadedQuery, setLoadedQuery] = useState('')
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [loadError, setLoadError] = useState('')
  const [nextOffset, setNextOffset] = useState<number | null>(null)
  const [recent, setRecent] = useState<Chat[]>([])
  const list = useRef<HTMLDivElement>(null)
  const [sending, setSending] = useState(false)
  const [sendError, setSendError] = useState('')
  const [missingReceipt, setMissingReceipt] = useState(false)
  const searchInput = useRef<HTMLInputElement>(null)
  const dialog = useRef<HTMLDivElement>(null)
  const portal = useOperationalOverlayPortal()
  useOperationalOverlayRegistration(!suspended, `forward-message:${message.id}`)
  useDialogTabTrap(!suspended, dialog)
  useChatDialogEscape(dialog, () => { if (!inFlight.current) onClose() })
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false; searchLifecycle.current.invalidate(); writeLease.current?.abort() }
  }, [])
  useEffect(() => {
    if (suspended) { searchLifecycle.current.invalidate(); return }
    const invoker = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const timer = window.setTimeout(() => (batchRef.current ? dialog.current : searchInput.current)?.focus({ preventScroll: true }), 0)
    return () => { window.clearTimeout(timer); if (getAuthScope() === scope) restoreDialogFocus([invoker]) }
  }, [suspended, scope])

  const accountId = sourceChat?.account_id || message.account_id
  const fetchChats = useCallback(async (offset: number, append: boolean, query: string, lease: SearchRequestLease) => {
    if (!current() || suspendedRef.current) return
    if (append) setLoadingMore(true); else setLoading(true)
    setLoadError('')
    const params = new URLSearchParams({ limit: String(PAGE_SIZE), offset: String(offset), device_ids: deviceId, kind: 'all' })
    if (query) params.set('search', query)
    const controller = new AbortController()
    const abort = () => controller.abort()
    lease.signal.addEventListener('abort', abort, { once: true })
    const timeout = window.setTimeout(abort, 20000)
    try {
      const response = await fetch(`/api/chats?${params}`, { credentials: 'include', cache: 'no-store', signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success || !Array.isArray(data.chats)) throw new Error(data.error || 'No se pudieron cargar los chats.')
      if (!current() || !searchLifecycle.current.isCurrent(lease)) return
      const rows: Chat[] = data.chats
      if (rows.some(row => !row?.id || typeof row.jid !== 'string' || (row.account_id && accountId && row.account_id !== accountId))) throw new Error('No pudimos confirmar los destinos de esta cuenta.')
      setLoadedQuery(query)
      setChats(currentRows => {
        const next = new Map((append ? currentRows : []).map(row => [row.id, row]))
        for (const row of rows) next.set(row.id, row)
        return Array.from(next.values())
      })
      if (!query && !append) setRecent(rows.slice(0, PAGE_SIZE))
      const next = offset + rows.length
      setNextOffset(rows.length && next < data.total ? next : null)
    } catch (cause) {
      if (!current() || !searchLifecycle.current.isCurrent(lease)) return
      setLoadError(cause instanceof Error && cause.name !== 'AbortError' ? cause.message : 'La consulta tardó demasiado. Puedes reintentar.')
    } finally {
      window.clearTimeout(timeout); lease.signal.removeEventListener('abort', abort)
      if (current() && searchLifecycle.current.finish(lease)) { setLoading(false); setLoadingMore(false) }
    }
  }, [deviceId, current, accountId])
  const runSearch = useCallback((offset = 0, append = false, query = settledSearch) => {
    if (!current() || suspendedRef.current) return
    void fetchChats(offset, append, query, searchLifecycle.current.begin())
  }, [current, fetchChats, settledSearch])
  useEffect(() => {
    if (suspended || batch || sourceIssue) return
    const timer = window.setTimeout(() => {
      if (list.current) list.current.scrollTop = 0
      setNextOffset(null)
      setSettledSearch(search.trim())
      void fetchChats(0, false, search.trim(), searchLifecycle.current.begin())
    }, searchEdited.current ? SEARCH_DEBOUNCE_MS : 0)
    return () => { window.clearTimeout(timer); searchLifecycle.current.invalidate() }
  }, [suspended, batch, sourceIssue, search, fetchChats])
  const updateSearch = (value: string) => {
    searchEdited.current = true
    searchLifecycle.current.invalidate(); setLoading(false); setLoadingMore(false); setLoadError(''); setSearch(value)
  }
  const persist = (next: StoredForwardBatch | null) => { batchRef.current = next; setBatch(next); rememberForwardBatch(key, next) }
  const reconcileResult = (data: unknown, operation: StoredForwardBatch) => {
    const receipt = parseForwardReceipt(data, operation.request)
    persist({ ...operation, needsRefresh: false, receipt }); setMissingReceipt(false)
    if (receipt.results.every(result => result.state === 'sent') && !suspendedRef.current) {
      rememberForwardBatch(key, null); onSuccess(); onClose()
    }
  }
  const postOperation = async (operation: StoredForwardBatch) => {
    if (inFlight.current || suspendedRef.current || !current()) return
    if ((operation.request.mode ?? 'native') !== optionsRef.current.mode || (operation.request.content_variant ?? 'original') !== optionsRef.current.variant) return
    if (sourceIssueRef.current) { setSendError(sourceIssueRef.current); return }
    inFlight.current = true; setSending(true); setSendError(''); setMissingReceipt(false)
    const previous = batchRef.current
    persist(operation)
    const controller = new AbortController(); writeLease.current = controller
    const timeout = window.setTimeout(() => controller.abort(), 45000)
    try {
      const response = await fetch('/api/messages/forward/batch', { method: 'POST', credentials: 'include', cache: 'no-store', signal: controller.signal, headers: { 'Content-Type': 'application/json', ...actorHeaders(), ...(operation.binding_revision ? { 'X-Chat-ID': operation.request.source_chat_id, 'X-Chat-Binding-Revision': String(operation.binding_revision) } : {}) }, body: JSON.stringify(operation.request) })
      const data = await response.json().catch(() => ({}))
      if (!current()) return
      if (!response.ok || data.success !== true) {
        // The canonical endpoint rejects validation before creating/sending an operation.
        if (([400, 403, 404, 409, 422].includes(response.status) || data.code === 'forward_capability_unverified' || data.code === 'forward_destination_unavailable') && forwardValidationCodes.has(data.code)) {
          // A retry rejected before dispatch must retain the earlier receipt.
          if (data.code === 'forward_retry_unavailable' && previous?.receipt) {
            const results = previous.receipt.results.map(result => ({ ...result, can_retry: false }))
            persist({ ...previous, receipt: { ...previous.receipt, results } })
          } else persist(previous?.receipt ? previous : null)
        }
        if (data.code === 'forward_capability_unverified') setCapabilityRejected(true)
        throw new Error(data.error || 'No pudimos confirmar el reenvío. Comprueba su estado antes de volver a enviar.')
      }
      reconcileResult(data, operation)
    } catch (cause) {
      if (current()) setSendError(cause instanceof Error && cause.name !== 'AbortError' ? cause.message : 'El resultado está pendiente. Comprueba el estado; no enviaremos otra copia automáticamente.')
    } finally {
      window.clearTimeout(timeout)
      inFlight.current = false
      if (current()) setSending(false)
    }
  }
  const beginForward = async (retry = false) => {
    if (!current() || suspendedRef.current || inFlight.current || sourceIssueRef.current || mode !== optionsRef.current.mode || variant !== optionsRef.current.variant) return
    if (retry) {
      if (!batch?.receipt || batchRef.current !== batch || unfinished || !batch.receipt.complete) return
    } else if (batchRef.current || selected.some(chat => forwardDestinationIssue(chat, selected.filter(row => row.id !== chat.id), message, deviceId))) return
    const ids = retry ? safeRetry.map(result => result.chat_id) : selected.map(chat => chat.id)
    if (!ids.length || ids.length > limits.maxChats) return
    const labels = Object.fromEntries(ids.map(id => [id, nameFor(id)]))
    const request: ForwardBatchRequest = { mode, content_variant: variant, source_chat_id: chatId, source_message_id: message.id, device_id: deviceId, destination_chat_ids: ids, client_operation_id: crypto.randomUUID() }
    if (retry && batch) request.retry_of = batch.request.client_operation_id
    await postOperation({ request, labels, binding_revision: retry ? batch?.binding_revision : sourceChat?.binding_state === 'verified_continuity' ? bindingRevision(sourceChat) || undefined : undefined })
  }
  const checkStatus = async () => {
    const operation = batchRef.current
    if (!operation || inFlight.current || suspendedRef.current || !current()) return
    inFlight.current = true; setSending(true); setSendError('')
    const controller = new AbortController(); writeLease.current = controller
    const timeout = window.setTimeout(() => controller.abort(), 20000)
    try {
      const response = await fetch(`/api/messages/forward/batch/${encodeURIComponent(operation.request.client_operation_id)}`, { credentials: 'include', cache: 'no-store', headers: actorHeaders(), signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return
      if (!response.ok || data.success !== true) {
        if (response.status === 404 && (operation.receipt || operation.hadReceipt)) {
          throw new Error('No pudimos recuperar el resultado anterior. Comprueba el estado más tarde para evitar duplicados.')
        }
        if (response.status === 404) setMissingReceipt(true)
        throw new Error(response.status === 404 ? 'La operación todavía no está registrada. Puedes confirmar de nuevo la misma operación sin cambiar sus destinos.' : data.error || 'No pudimos comprobar el estado. Puedes volver a consultarlo.')
      }
      reconcileResult(data, operation)
    } catch (cause) { if (current()) setSendError(cause instanceof Error && cause.name !== 'AbortError' ? cause.message : 'La consulta tardó demasiado. Puedes volver a comprobar el estado.') }
    finally { window.clearTimeout(timeout); inFlight.current = false; if (current()) setSending(false) }
  }
  useEffect(() => {
    if (list.current && (batch || sendError)) list.current.scrollTop = 0
  }, [batch, sendError])
  const chooseMode = (next: ForwardMode) => {
    if (!current() || suspendedRef.current || batchRef.current || inFlight.current || (next === 'native' ? nativeIssue : copyIssue)) return
    setChosenMode(next)
    if (next === 'native') setChosenVariant('original')
    setSendError('')
  }
  const toggle = (chat: Chat) => {
    if (batchRef.current || suspendedRef.current || !current()) return
    setSelected(rows => rows.some(row => row.id === chat.id) ? rows.filter(row => row.id !== chat.id) : forwardDestinationIssue(chat, rows, message, deviceId) ? rows : [...rows, chat])
  }
  const results: ForwardDestinationResult[] = batch?.receipt?.results || batch?.request.destination_chat_ids.map(chat_id => ({ chat_id, state: 'uncertain' as const })) || []
  const unfinished = results.some(result => ['pending', 'sending', 'uncertain'].includes(result.state))
  const safeRetry = results.filter(result => result.state === 'failed' && result.can_retry)
  const checkRef = useRef(checkStatus); checkRef.current = checkStatus
  useEffect(() => {
    if (!batch?.needsRefresh || suspended) return
    const timer = window.setTimeout(() => void checkRef.current(), 0)
    return () => window.clearTimeout(timer)
  }, [batch?.needsRefresh, suspended])
  const closeAndRefresh = () => {
    if (!current() || suspendedRef.current || inFlight.current || !batchRef.current?.receipt || !results.some(result => result.state === 'failed') || unfinished) return
    rememberForwardBatch(key, null); onSuccess(); onClose()
  }
  const nameFor = (id: string) => {
    const row = selected.find(chat => chat.id === id) || chats.find(chat => chat.id === id)
    return results.find(result => result.chat_id === id)?.destination_name?.trim() || batch?.labels?.[id] || (row && getChatDisplayName(row)) || 'Destino no disponible'
  }
  const preview = useMemo(() => {
    // Search the bounded in-memory snapshot while the server resolves the
    // settled query. The server replaces it, including a canonical empty page.
    if (!loading && loadedQuery === settledSearch) return chats
    if (!settledSearch) return recent
    const candidates = new Map([...recent, ...chats.slice(0, PAGE_SIZE)].map(row => [row.id, row]))
    return matchLoadedChats(Array.from(candidates.values()), settledSearch)
  }, [chats, recent, loading, loadedQuery, settledSearch])
  const pending = search.trim() !== settledSearch
  const canRetry = batch?.receipt?.complete && !unfinished && safeRetry.length > 0
  const shareStatus = !batch && !selected.length && !search.trim() && !sourceIssue && onShareStatus && canShareToStatus(message, deviceId, sourceChat)
  const shareRef = useRef(shareStatus); shareRef.current = shareStatus
  const rule = limits.maxChats === 1 ? 'Solo un chat' : limits.maxGroups === 1 ? 'Hasta 5 chats, incluido 1 grupo' : 'Hasta 5 chats'
  const summary = message.message_type === 'document' ? message.media_filename || 'Documento' : message.body || ({ image: 'Imagen', video: 'Video', gif: 'GIF', audio: message.audio_ptt ? 'Nota de voz' : 'Audio', sticker: 'Sticker' }[message.message_type || ''] || 'Mensaje')
  const showPicker = !batch && !sourceIssue
  const statusLabel = mode === 'copy' ? 'Enviar copia' : 'Reenviar'
  if (suspended) return null
  return createPortal(
    <div data-chat-overlay="forward-message" className="app-viewport pointer-events-auto fixed inset-0 flex items-end justify-center bg-slate-950/45 sm:items-center sm:p-4"
      style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }} onMouseDown={event => { if (event.target === event.currentTarget && !sending) onClose() }}>
      <div ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby="forward-message-title" aria-describedby="forward-message-rule"
        className={`flex h-full max-h-full w-full flex-col overflow-hidden bg-white shadow-2xl outline-none sm:max-h-[min(680px,90dvh)] sm:max-w-[480px] sm:rounded-3xl ${showPicker ? '' : 'sm:h-auto'}`}>
        <header className="flex shrink-0 items-center gap-3 border-b border-slate-100 px-4 py-2">
          <div className="min-w-0 flex-1">
            <h3 id="forward-message-title" className="text-base font-semibold text-slate-900">Reenviar mensaje</h3>
            <div className="flex min-w-0 items-center gap-1 text-xs text-slate-500">
              {forwardingLabel(message.forwarding) && <span className="shrink-0 italic">{forwardingLabel(message.forwarding)} ·</span>}
              <p className="truncate" title={summary}>{summary}</p>
            </div>
          </div>
          <button type="button" onClick={onClose} disabled={sending} aria-label="Cerrar reenvío"
            className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full text-slate-500 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-40"><X className="h-5 w-5" /></button>
        </header>

        <div ref={list} className="min-h-0 flex-auto overflow-y-auto overscroll-contain pb-2">
          <div role="group" aria-label="Modo de envío" className="mx-3 mt-2 grid grid-cols-2 gap-1 rounded-2xl bg-slate-100 p-1">
            {(['native', 'copy'] as const).map(value => {
              const native = value === 'native'
              const issue = native ? nativeIssue : copyIssue
              return <button key={value} type="button" aria-label={native ? 'Reenvío de WhatsApp' : 'Enviar una copia'}
                aria-pressed={mode === value} disabled={Boolean(batch) || sending || Boolean(issue)} title={issue || undefined}
                onClick={() => chooseMode(value)}
                className={`flex min-h-11 items-center justify-center gap-2 rounded-xl px-1 text-sm font-medium focus-visible:ring-2 focus-visible:ring-emerald-500 ${mode === value ? 'bg-white text-emerald-800 shadow-sm' : 'text-slate-600 disabled:opacity-60 hover:enabled:bg-slate-200'}`}>
                {native ? <Forward className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
                {native ? 'Reenviar' : 'Enviar copia'}
              </button>
            })}
          </div>
          {mode === 'copy' && <p className="px-4 pt-2 text-xs leading-4 text-slate-600">Se enviará sin la etiqueta de reenvío de WhatsApp.</p>}
          {needsAudioDocument && mode === 'copy' && !copyIssue &&
            <label className="mx-4 mt-1 flex min-h-11 cursor-pointer items-center gap-3 text-sm text-slate-700">
              <input type="checkbox" checked={variant === 'audio_document'} disabled={Boolean(batch) || sending}
                onChange={event => { if (!batchRef.current && !inFlight.current && current() && !suspendedRef.current) { setChosenVariant(event.target.checked ? 'audio_document' : 'original'); setSendError('') } }}
                className="h-5 w-5 shrink-0 accent-emerald-600" />
              Enviar como archivo adjunto
            </label>}
          <div id="forward-message-rule" className="flex items-center justify-between gap-2 px-4 pt-2 text-xs text-slate-500">
            <span className="min-w-0 truncate font-medium" title={deviceName || sourceChat?.device_name}>{deviceName || sourceChat?.device_name || 'Línea del chat'}</span>
            <span className="shrink-0">{rule}</span>
          </div>
          {sourceIssue && <p role="alert" className="mx-4 my-3 rounded-xl bg-amber-50 p-3 text-xs leading-5 text-amber-800">{sourceIssue}</p>}

          {sendError && <p role="alert" className="mx-3 mt-2 rounded-xl bg-rose-50 p-3 text-xs leading-5 text-rose-700"><AlertCircle className="mr-1 inline h-4 w-4" />{sendError}</p>}
          {showPicker && <>
            <div className="sticky top-0 z-10 bg-white px-3 py-2">
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-3.5 h-4 w-4 text-slate-500" />
                <input ref={searchInput} value={search} onChange={event => updateSearch(event.target.value)}
                  autoComplete="off" placeholder="Nombre o teléfono" aria-label="Buscar destino de reenvío" aria-busy={loading || pending}
                  className="min-h-11 w-full rounded-full border border-transparent bg-slate-100 pl-10 pr-20 text-base text-slate-800 outline-none placeholder:text-slate-500 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />
                {(loading || pending) && <Loader2 aria-label="Buscando chats" className="absolute right-12 top-3.5 h-4 w-4 animate-spin text-emerald-600 motion-reduce:animate-none" />}
                {search && <button type="button" onClick={() => { updateSearch(''); searchInput.current?.focus() }}
                  aria-label="Limpiar búsqueda de chats" className="absolute right-0 top-0 flex h-11 w-11 items-center justify-center rounded-full text-slate-500 hover:bg-slate-200"><X className="h-4 w-4" /></button>}
              </div>
            </div>
            {shareStatus && <button type="button" onClick={() => {
              if (current() && shareRef.current && !suspendedRef.current && !batchRef.current && !inFlight.current) onShareStatus?.()
            }} className="flex min-h-14 w-full items-center gap-3 border-b border-slate-100 px-4 py-2 text-left hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500">
              <span className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-emerald-50 text-emerald-700"><CircleDashed className="h-6 w-6" /></span>
              <span className="flex-1"><span className="block text-sm font-medium text-slate-900">Mi estado</span><span className="block text-xs text-slate-500">Revisar antes de publicar</span></span>
              <ChevronRight className="h-4 w-4 text-slate-400" />
            </button>}
            {loadError && <div role="alert" className="mx-4 my-2 rounded-xl bg-rose-50 p-3 text-xs text-rose-700">
              <p>{loadError}</p><button type="button" onClick={() => runSearch()} className="min-h-11 font-semibold">Reintentar chats</button>
            </div>}
            {(loading || pending) && !preview.length && <p role="status" className="px-4 py-8 text-center text-sm text-slate-500">Buscando chats…</p>}
            {!pending && !loading && !loadError && !preview.length && <p role="status" className="px-4 py-8 text-center text-sm text-slate-500">No se encontraron chats</p>}
            <ul className="px-2" aria-label="Destinos">
              {preview.map(chat => {
                const checked = selected.some(row => row.id === chat.id)
                const reason = forwardDestinationIssue(chat, selected, message, deviceId)
                const avatar = chatAvatar(chat)
                const name = getChatDisplayName(chat)
                const phone = formatPhone(chat.jid, chat.contact_phone)
                const detail = reason || (isGroupChat(chat) ? 'Grupo de WhatsApp' : phone || (isPendingChatIdentity(chat) ? 'Identidad pendiente' : 'Sin teléfono'))
                return <li key={chat.id}>
                  <button type="button" aria-pressed={checked} disabled={Boolean(reason)} title={reason || name} onClick={() => toggle(chat)}
                    className={`flex min-h-14 w-full items-center gap-3 rounded-xl px-2 py-2 text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-60 ${checked ? 'bg-emerald-50' : 'hover:bg-slate-50'}`}>
                    {avatar ? <img src={avatar} alt="" loading="lazy" className="h-10 w-10 shrink-0 rounded-full object-cover" /> :
                      <span className="grid h-10 w-10 shrink-0 place-items-center rounded-full bg-slate-100 text-slate-500">{isGroupChat(chat) ? <Users className="h-5 w-5" /> : <User className="h-5 w-5" />}</span>}
                    <span className="min-w-0 flex-1">
                      <span className="block truncate text-sm font-medium text-slate-900"><SearchHighlight text={name} query={settledSearch} /></span>
                      {detail !== name && <span className="block break-words text-xs leading-4 text-slate-500"><SearchHighlight text={detail} query={reason ? undefined : settledSearch} /></span>}
                    </span>
                    <span className={`grid h-5 w-5 shrink-0 place-items-center rounded-full border ${checked ? 'border-emerald-600 bg-emerald-600 text-white' : 'border-slate-300'}`}>{checked && <Check className="h-3.5 w-3.5" />}</span>
                  </button>
                </li>
              })}
            </ul>
            {nextOffset !== null && <button type="button" onClick={() => runSearch(nextOffset, true)} disabled={loadingMore || loading || pending}
              className="mx-auto flex min-h-11 items-center gap-2 rounded-xl px-4 text-sm font-semibold text-emerald-700 disabled:opacity-50">{loadingMore ? 'Cargando…' : 'Cargar más'}</button>}
          </>}

          {batch && <section className="px-4 pt-3" aria-label="Resultado del reenvío">
            <p role="status" className="mb-2 text-xs leading-5 text-slate-600">
              {sending ? 'Esperando confirmación…' : unfinished ? 'Todavía no sabemos si llegó a todos. Comprueba el estado antes de volver a enviar.' : 'Estos son los resultados de tu envío.'}
            </p>
            <ul className="divide-y divide-slate-100">{results.map(result => <li key={result.chat_id} className="py-3">
              <p className="break-words text-sm font-semibold text-slate-800">{nameFor(result.chat_id)}</p>
              <p className={`mt-1 text-xs ${result.state === 'sent' ? 'text-emerald-700' : result.state === 'failed' ? 'text-rose-700' : 'text-amber-800'}`}>{resultLabel[result.state]}</p>
              {result.error && <p className="mt-1 break-words text-xs leading-5 text-slate-500">{result.error}</p>}
            </li>)}</ul>
            {!sending && results.some(result => result.state === 'uncertain') && <p className="mt-2 text-xs leading-5 text-slate-500">Puedes cerrar esta ventana. No enviaremos otra copia a los destinos pendientes de confirmación.</p>}
          </section>}
        </div>
        <footer className="shrink-0 border-t border-slate-100 px-3 pb-[calc(0.5rem+env(safe-area-inset-bottom))] pt-2 sm:pb-3">
          {batch ? <>
            {canRetry && <button type="button" onClick={() => void beginForward(true)} disabled={sending || Boolean(sourceIssue)}
              className="mb-1 min-h-11 w-full rounded-full bg-emerald-700 px-3 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-50">Reintentar solo los destinos no enviados</button>}
            <div className="flex items-center gap-1">
              <button type="button" onClick={() => void (missingReceipt ? postOperation(batch) : checkStatus())}
                disabled={sending || (missingReceipt && Boolean(sourceIssue))}
                className={`flex min-h-11 flex-1 items-center justify-center gap-2 rounded-full px-2 text-sm font-semibold disabled:opacity-50 ${unfinished ? 'bg-emerald-700 text-white hover:bg-emerald-800' : 'text-emerald-700 hover:bg-emerald-50'}`}>
                <RefreshCw className={`h-4 w-4 shrink-0 ${sending ? 'animate-spin motion-reduce:animate-none' : ''}`} />
                {sending ? 'Comprobando…' : missingReceipt ? 'Confirmar la misma operación' : 'Comprobar estado'}
              </button>
              {!unfinished && results.some(result => result.state === 'failed') && <button type="button" onClick={closeAndRefresh} disabled={sending}
                className="min-h-11 flex-1 rounded-full px-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50">Cerrar y actualizar</button>}
            </div>
          </> : <div className="flex items-center gap-2">
            {selected.length > 0 && <div className="flex min-w-0 flex-1 gap-1.5 overflow-x-auto">
              {selected.map(chat => <span key={chat.id} className="inline-flex max-w-full shrink-0 items-center rounded-full bg-emerald-50 pl-3 text-xs font-semibold text-emerald-800">
                <span className="truncate">{getChatDisplayName(chat)}</span>
                <button type="button" onClick={() => toggle(chat)} aria-label={`Quitar ${getChatDisplayName(chat)}`}
                  className="grid h-11 w-11 shrink-0 place-items-center rounded-full hover:bg-emerald-100"><X className="h-3.5 w-3.5" /></button>
              </span>)}
            </div>}
            <button type="button" onClick={() => void beginForward()} disabled={sending || Boolean(sourceIssue) || !selected.length}
              aria-label={`${statusLabel} a ${selected.length} ${selected.length === 1 ? 'chat' : 'chats'}`}
              className={`flex min-h-11 shrink-0 items-center justify-center gap-2 rounded-full bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800 disabled:bg-slate-100 disabled:text-slate-500 ${selected.length ? '' : 'w-full'}`}>
              <Send className="h-4 w-4" />{statusLabel}{selected.length > 0 && <span aria-live="polite">{selected.length}</span>}
            </button>
          </div>}
        </footer>
      </div>
    </div>, portal || document.body,
  )
}
