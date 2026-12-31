'use client'

import { useContext, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { useOperationalOverlayPortal } from '@/components/operational-window/OperationalOverlayContext'
import { CalendarClock, CheckCircle2, Clock3, Headphones, Loader2, Play, RefreshCw, ShieldCheck } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { attentionLabels, canResumeConversation, conversationTime } from '@/components/bots/agentConversations'
import { botOptions } from '@/components/bots/useBotWorkspace'
import { api } from '@/lib/api'
import type { Chat, Message } from '@/types/chat'
import { ChatInboxSession } from './chatInboxSession'
import { ChatAgentMode, type ChatAgentAction } from './ChatAgentMode'
import { AgentSuggestion, type Suggestion, type SuggestionAction } from './AgentSuggestion'
import { sendActorIsCurrent, type ChatSendActor } from './useChatSendActor'

type Conversation = {
  id: string; bot_id: string; publication_id: string; agent_name: string; phone: string; private_jid?: string; version: string
  follows?: { due_at?: string | null; status: string; title: string; expires_at: string }[]
  state: keyof typeof attentionLabels; pause_until?: string; suggestions?: boolean; suggestion?: Suggestion
  handoff_reason?: string; handoff_status?: string; confirmation_expires_at?: string; processing?: boolean
}
type Data = { success?: boolean; chat_id?: string; id?: string; account_id: string; publication_id?: string; conversation?: Conversation | null }
type ModeProps = { suggestionTarget?: HTMLElement | null; modeTarget?: HTMLElement | null; compact?: boolean; onOpenMode?: () => void }
type Props = ModeProps & { actor: ChatSendActor; chat: Chat; last?: Message }
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i
const action = 'inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 rounded-xl px-3 text-[13px] font-medium focus-visible:outline-2 focus-visible:outline-emerald-700 disabled:opacity-50'
const followUp = [2200, 3200, 5000, 10000, 16000, 12000]

function nextFollow(row: Conversation) {
  const next = row.follows?.find(item => item.due_at && Number.isFinite(Date.parse(item.due_at)) &&
    Date.parse(item.expires_at) > Date.now() && ['waiting', 'incomplete'].includes(item.status))
  if (!next?.due_at) return ''
  return 'Seguimiento automático · ' + conversationTime(next.due_at, Date.now()) + (next.title ? ' · ' + next.title : '')
}

function reason(row: Conversation) {
  if (row.state === 'excluded') return 'Número excluido de la atención automática'
  if (row.state === 'human') return 'Intervención del equipo'
  if (row.state === 'paused') return 'Pausa manual del agente'
  if (row.state === 'pending') return 'Envío en revisión'
  if (row.state === 'protected') return row.handoff_reason === 'opt_out' ? 'El cliente pidió no recibir mensajes' : 'Envío sin confirmar. Revisa WhatsApp.'
  if (row.state === 'automatic') {
    if (row.handoff_status === 'confirming') return 'Esperando confirmación para pasar al equipo'
    if (row.handoff_status === 'failed') return 'No se pudo enviar la solicitud de confirmación'
    return nextFollow(row)
  }
  if (row.handoff_reason === 'loop') return 'El agente detectó respuestas repetidas'
  if (row.handoff_reason === 'policy') return 'Derivación por las reglas del agente'
  if (row.handoff_reason === 'unsafe') return 'Derivación por seguridad'
  if (row.handoff_reason === 'requested' || row.handoff_reason === 'accepted') return 'El cliente pidió hablar con una persona'
  return 'Conversación derivada al equipo'
}

// A chat can stay mounted under another panel. Only the active panel with
// confirmed account membership may request the state of its own line.
export function AgentChatNotice({ actor, chat, last, ...mode }: Props) {
  const owner = useContext(ChatInboxSession)
  if (!owner?.canManageAIAgents || owner.id !== actor.userId || owner.account_id !== actor.accountId ||
    owner.scope !== actor.scope || !sendActorIsCurrent(actor) || (chat.account_id && chat.account_id !== actor.accountId) ||
    !uuid.test(chat.id) || !chat.device_id || chat.kind === 'group' || chat.is_archived || chat.lead_is_blocked ||
    chat.binding_state === 'conflict' || !/^(?:[1-9]\d{6,14}@s\.whatsapp\.net|[1-9]\d{0,31}@lid)$/.test(chat.jid)) return null
  const turn = last && !last.send_phase && (!last.chat_id || last.chat_id === chat.id) ? last.id : chat.last_message_at
  return <Notice key={[actor.scope, actor.sessionScope, actor.accountId, actor.userId, chat.device_id, chat.id, chat.binding_revision, chat.jid].join(':')}
    owner={actor} id={chat.id} jid={chat.jid} turn={turn} {...mode} />
}

function Notice({ owner, id, jid, turn, modeTarget, suggestionTarget, compact, onOpenMode }: ModeProps & { owner: ChatSendActor; id: string; jid: string; turn: string }) {
  // The key covers every identity field. Keep the initial actor stable while
  // the composer updates so typing never triggers a request or loses a dialog.
  const [actor] = useState(owner)
  const [row, setRow] = useState<Conversation>()
  const [reviewedTurn, setReviewedTurn] = useState<string>()
  const [review, setReview] = useState<SuggestionAction>()
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState(false)
  const [feedback, setFeedback] = useState<{ text: string; warning?: boolean }>()
  const [offline, setOffline] = useState(() => typeof navigator !== 'undefined' && navigator.onLine === false)
  const [revision, setRevision] = useState(0)
  const [verifying, setVerifying] = useState(false)
  const expected = useRef<ChatAgentAction | null>(null)
  const portal = useOperationalOverlayPortal()
  const lastRead = useRef(0)
  const write = useRef<AbortController | null>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const inspected = useRef(false)
  const { accountId, userId } = actor

  useEffect(() => () => { write.current?.abort(); write.current = null }, [])
  useEffect(() => {
    const refresh = () => {
      if (!navigator.onLine || document.hidden || write.current || Date.now() - lastRead.current < 1500) return
      lastRead.current = Date.now()
      setError('')
      setRevision(value => value + 1)
    }
    const disconnect = () => {
      write.current?.abort()
      setOffline(true)
      setConfirm(false)
    }
    const reconnect = () => {
      setOffline(false)
      setError('')
      setRevision(value => value + 1)
    }
    window.addEventListener('focus', refresh)
    document.addEventListener('visibilitychange', refresh)
    window.addEventListener('offline', disconnect)
    window.addEventListener('online', reconnect)
    return () => {
      window.removeEventListener('focus', refresh)
      document.removeEventListener('visibilitychange', refresh)
      window.removeEventListener('offline', disconnect)
      window.removeEventListener('online', reconnect)
    }
  }, [])
  useEffect(() => {
    if (!feedback) return
    const timer = window.setTimeout(() => setFeedback(undefined), feedback.warning ? 5000 : 2800)
    return () => window.clearTimeout(timer)
  }, [feedback])
  useEffect(() => {
    if (!confirm) return
    // The inbox also listens to Escape at the document level. Consume
    // this key before it can close the underlying conversation.
    const close = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.isComposing) return
      event.preventDefault()
      event.stopImmediatePropagation()
      if (!write.current) setConfirm(false)
    }
    document.addEventListener('keydown', close, true)
    return () => document.removeEventListener('keydown', close, true)
  }, [confirm])
  useEffect(() => {
    if (confirm || busy || error || offline) return
    const controller = new AbortController()
    const current = () => !controller.signal.aborted && sendActorIsCurrent(actor)
    let timer: number
    let step = 0
    let waitedForSend = false
    let waitedForConfirmation = false
    let waitedForPause = false
    const unavailable = () => {
      expected.current = null
      setVerifying(false)
      if (inspected.current) setError('No se pudo verificar el estado del agente.')
      setRow(undefined)
    }
    const read = async () => {
      if (!current()) return
      lastRead.current = Date.now()
      const limit = window.setTimeout(() => {
        if (current()) unavailable()
        controller.abort()
      }, 10000)
      try {
        const response = await api<Data>('/api/ai-bots/conversation?chat_id=' + id, {
          ...botOptions(accountId, userId), signal: controller.signal, authMode: 'background',
        })
        if (!current()) return
        if (response.status === 401 || response.status === 403) {
          expected.current = null
          setVerifying(false)
          setRow(undefined)
          inspected.current = false
          return
        }
        const next = response.data?.conversation
        if (!response.success || response.data?.success === false || response.data?.account_id !== accountId || next === undefined ||
          (next !== null && (next.id !== id || (next.phone ? next.phone + '@s.whatsapp.net' : next.private_jid) !== jid ||
          !uuid.test(next.bot_id) || !uuid.test(next.publication_id) || typeof next.agent_name !== 'string' ||
          !/^[0-9a-f]{64}$/.test(next.version) || !Object.hasOwn(attentionLabels, next.state)))) {
          unavailable()
          return
        }
        setReviewedTurn(turn)
        inspected.current = !!next
        setRow(next ?? undefined)
        setVerifying(false)
        if (expected.current) {
          const automatic = expected.current !== 'takeover'
          const suggestions = expected.current === 'suggest'
          const matches = next?.state === (automatic ? 'automatic' : 'paused') && (!automatic || !!next.suggestions === suggestions)
          setFeedback(matches ? { text: suggestions ? 'Revisa las sugerencias antes de enviarlas.' : automatic ? 'Agente IA activo para los próximos mensajes.' : 'El agente está en pausa en este chat.' }
            : { text: 'La conversación cambió. Revisa su estado.', warning: true })
          expected.current = null
        }
        // No interval. Follow only the short-lived job which could become
        // a silent handoff, or the temporary reservation of a manual send.
        if (next?.processing && step < followUp.length) timer = window.setTimeout(read, followUp[step++])
        else if (next?.state === 'pending' && !waitedForSend) {
          waitedForSend = true
          timer = window.setTimeout(read, 31000)
        } else if (next?.state === 'automatic' && next.handoff_status === 'confirming' && !waitedForConfirmation) {
          waitedForConfirmation = true
          const left = Date.parse(next.confirmation_expires_at || '') - Date.now()
          timer = window.setTimeout(read, (left > 0 ? Math.min(left, 600000) : 600000) + 1000)
        } else if (next?.pause_until && !waitedForPause) {
          waitedForPause = true
          const left = Date.parse(next.pause_until) - Date.now()
          if (left > 0 && left <= 86400000) timer = window.setTimeout(read, left + 1000)
        }
      } catch {
        if (current()) unavailable()
      } finally {
        window.clearTimeout(limit)
      }
    }
    timer = window.setTimeout(read, expected.current ? 0 : 300)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [accountId, actor, busy, confirm, error, id, jid, turn, userId, offline, revision])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(false), 2800)
    return () => window.clearTimeout(timer)
  }, [notice])

  const canResume = row && canResumeConversation(row.state)
  async function changeMode(action: ChatAgentAction) {
    const inline = !!modeTarget
    if (!row || (!inline && (!confirm || action !== 'resume')) || write.current || verifying || error ||
        (inline && !modeTarget.isConnected) || offline || !navigator.onLine || !sendActorIsCurrent(actor)) return
    if (action === 'takeover' ? !['automatic', 'human', 'handoff'].includes(row.state) :
      !canResume && !(row.state === 'automatic' && (action === 'suggest') !== !!row.suggestions)) return
    const target = row
    const task = new AbortController()
    write.current = task
    setFeedback(undefined)
    setBusy(true)
    const timer = window.setTimeout(() => task.abort(), 12000)
    const uncertain = 'No se pudo confirmar el cambio. Comprueba el estado.'
    const warn = (text: string) => inline ? setFeedback({ text, warning: true }) : setError(text)
    try {
      const result = await api<Data>('/api/ai-bots/' + target.bot_id + '/conversations/' + id, {
        ...botOptions(accountId, userId), signal: task.signal, method: 'POST',
        body: JSON.stringify({ publication_id: target.publication_id, version: target.version, action, confirmed: true }),
      })
      if (write.current !== task || !sendActorIsCurrent(actor)) return
      if (task.signal.aborted || !result.success || result.data?.success === false || result.data?.account_id !== accountId || result.data?.publication_id !== target.publication_id) {
        warn(result.status === 409 ? 'La conversación cambió. Revisa su estado.' :
          result.status === 403 ? 'Ya no tienes permiso para cambiar el modo.' : uncertain)
        return
      }
      if (inline) expected.current = action
      else setNotice(true)
    } catch {
      if (write.current === task && sendActorIsCurrent(actor)) warn(uncertain)
    } finally {
      window.clearTimeout(timer)
      if (write.current === task) {
        write.current = null
        setConfirm(false)
        setBusy(false)
        if (inline) {
          setVerifying(true)
          setRevision(value => value + 1)
        } else setRow(undefined)
      }
    }
  }

  async function reviewDraft(action: SuggestionAction, text?: string) {
    const draft = row?.suggestion
    if (!draft || !row?.suggestions || row.state !== 'automatic' || !suggestionTarget?.isConnected ||
        turn !== reviewedTurn || write.current || verifying || error || !navigator.onLine || !sendActorIsCurrent(actor)) return
    const task = new AbortController()
    const target = row
    const uncertain = action === 'approve' ? 'No se confirmó el envío. Comprueba el chat antes de volver a escribir.' : 'Actualiza para comprobar el resultado.'
    write.current = task
    setBusy(true)
    setReview(action)
    setFeedback(undefined)
    const timer = window.setTimeout(() => task.abort(), 40000)
    try {
      const result = await api<Data>('/api/ai-bots/' + target.bot_id + '/conversations/' + id + '/suggestion', {
        ...botOptions(accountId, userId), signal: task.signal, method: 'POST',
        body: JSON.stringify({ action, confirmed: true, id: draft.id, publication_id: target.publication_id, version: target.version, text }),
      })
      if (write.current !== task || !sendActorIsCurrent(actor)) return
      if (task.signal.aborted || !result.success || result.data?.success !== true || result.data?.account_id !== accountId ||
          result.data?.chat_id !== id || result.data?.id !== draft.id || result.data?.publication_id !== target.publication_id) {
        setFeedback({ warning: true, text: result.status === 409 ? 'La conversación cambió. Revisa la última respuesta.' :
          result.status === 429 ? 'Se alcanzó el límite de consultas. Conservamos la sugerencia.' :
          result.status === 403 ? 'Ya no tienes permiso para esta conversación.' : uncertain })
      } else {
        setRow({ ...target, suggestion: undefined, processing: action === 'regenerate' })
        setFeedback({ text: action === 'approve' ? 'Respuesta enviada por WhatsApp.' : action === 'regenerate' ? 'Preparando otra sugerencia…' : 'Sugerencia descartada.' })
      }
    } catch {
      if (write.current === task && sendActorIsCurrent(actor)) setFeedback({ text: uncertain, warning: true })
    } finally {
      window.clearTimeout(timer)
      if (write.current === task) {
        write.current = null
        setBusy(false)
        setReview(undefined)
        setVerifying(true)
        setRevision(value => value + 1)
      }
    }
  }

  const detail = row && reason(row)
  const mode = modeTarget && row && !error && !offline && createPortal(
    <ChatAgentMode key={[row.bot_id, row.publication_id].join(':')} version={row.version} state={row.state} suggestions={row.suggestions}
      name={row.agent_name} detail={detail || ''} compact={compact} busy={busy || verifying}
      onOpen={onOpenMode} onChange={changeMode} />, modeTarget,
  )
  const draft = row?.suggestion
  const suggestion = row?.state === 'automatic' && row.suggestions && turn === reviewedTurn && suggestionTarget && !error && createPortal(
    draft && uuid.test(draft.id) && (!draft.image_id || uuid.test(draft.image_id)) && typeof draft.text === 'string'
      ? <AgentSuggestion key={draft.id} draft={draft} compact={compact} busy={busy || verifying} account={accountId} user={userId}
        onRefresh={() => { setRow(undefined); setRevision(value => value + 1) }} onAction={reviewDraft} />
      : (row.processing || review === 'regenerate') && <div role="status" className="mx-auto mb-1 flex w-fit items-center gap-2 rounded-full bg-white px-3 py-1.5 text-xs font-medium text-violet-800 shadow-sm">
        <Loader2 size={14} className="motion-safe:animate-spin" />Preparando sugerencia…
      </div>, suggestionTarget,
  )
  const toast = feedback && createPortal(
    <div className={`pointer-events-none fixed inset-x-3 z-[100] flex justify-center ${row?.suggestions ? 'top-28' : 'bottom-28'}`}>
      <span role={feedback.warning ? 'alert' : 'status'} className="max-w-sm rounded-xl bg-slate-900 px-4 py-2 text-center text-sm text-white shadow-lg">
        {feedback.text}
      </span>
    </div>, portal || document.body,
  )
  if (offline) return null
  if (!detail && !error && !notice) return <>{mode}{suggestion}{toast}</>
  const transferred = row?.state === 'handoff'
  const following = row?.state === 'automatic' && detail && detail === nextFollow(row)
  const Icon = error ? RefreshCw : !detail ? CheckCircle2 : following ? CalendarClock : row?.state === 'protected' || row?.state === 'excluded' ? ShieldCheck : row?.state === 'pending' ? Clock3 : Headphones
  const until = row?.pause_until && Number.isFinite(Date.parse(row.pause_until)) ? conversationTime(row.pause_until, Date.now()) : ''
  const label = transferred || row?.state === 'human' ? 'Equipo · ' + (until ? 'Hasta ' + until : transferred ? 'Hasta reanudar' : '24 h') : row?.agent_name || 'Agente'
  return <>
    {mode}
    {suggestion}
    {toast}
    <div className={'flex min-w-0 shrink-0 items-center gap-1.5 border-b px-2 text-xs leading-4 sm:gap-2 sm:px-3 ' +
      (error || transferred || row?.state === 'protected' || row?.handoff_status === 'failed' ? 'border-amber-100 bg-amber-50 text-amber-950' :
        !detail ? 'border-emerald-100 bg-emerald-50 text-emerald-900' : 'border-slate-200 bg-slate-50 text-slate-700')}>
      <Icon size={16} className="shrink-0" aria-hidden />
      <div className="min-w-0 flex-1 py-1.5" role={error ? 'alert' : 'status'}>
        {error || (detail ? <>
          {!following && <p className={transferred || row?.state === 'human' ? 'font-semibold' : 'truncate font-semibold'}>{label}{transferred && (row?.handoff_status === 'notified' ? ' · Aviso enviado' : row?.handoff_status === 'failed' ? ' · Falló el aviso' : ' · Sin aviso')}</p>}
          <p className={following ? 'truncate font-medium text-emerald-800' : undefined} title={following ? detail : undefined}>{detail}</p>
        </> : 'Agente reanudado para los próximos mensajes.')}
      </div>
      {error ? <button type="button" className={action + ' hover:bg-amber-100'} onClick={() => setError('')}>Actualizar</button> :
        !modeTarget && canResume && <button type="button" className={action + ' text-emerald-800 hover:bg-emerald-100'} onClick={() => setConfirm(true)}>
          <Play size={14} aria-hidden />Reanudar
        </button>}
    </div>
    {confirm && row && <AdminFormDialog open size="password" title="¿Reanudar el agente?" icon={Play} initialFocusRef={cancelButton}
      description={<span className="[overflow-wrap:anywhere]">{row.agent_name || 'Agente de WhatsApp'}</span>} busy={busy} onClose={() => setConfirm(false)}
      footer={<>
        <button ref={cancelButton} type="button" disabled={busy} className={action + ' text-slate-700 hover:bg-slate-100'} onClick={() => setConfirm(false)}>Cancelar</button>
        <button type="button" disabled={busy} className={action + ' bg-emerald-700 text-white hover:bg-emerald-800'} onClick={() => void changeMode('resume')}>
          {busy && <Loader2 size={15} className="motion-safe:animate-spin" aria-hidden />}{busy ? 'Reanudando…' : 'Reanudar agente'}
        </button>
      </>}>
      <p data-operational-confirmation className="text-sm leading-6 text-slate-700">El agente podrá responder por WhatsApp a los próximos mensajes de <strong>{row.phone ? '+' + row.phone : 'este contacto sin número visible'}</strong> en este chat. Los mensajes anteriores no se reenviarán.</p>
    </AdminFormDialog>}
  </>
}
