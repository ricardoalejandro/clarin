'use client'

import { useContext, useEffect, useRef, useState } from 'react'
import { CheckCircle2, Clock3, Headphones, Loader2, Play, RefreshCw, ShieldCheck } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { attentionLabels, canResumeConversation, conversationTime } from '@/components/bots/agentConversations'
import { botOptions } from '@/components/bots/useBotWorkspace'
import { api } from '@/lib/api'
import type { Chat, Message } from '@/types/chat'
import { ChatInboxSession } from './chatInboxSession'
import { sendActorIsCurrent, type ChatSendActor } from './useChatSendActor'

type Conversation = {
  id: string; bot_id: string; publication_id: string; agent_name: string; phone: string; version: string
  state: keyof typeof attentionLabels; pause_until?: string
  handoff_reason?: string; handoff_status?: string; confirmation_expires_at?: string; processing?: boolean
}
type Data = { account_id: string; publication_id?: string; conversation?: Conversation | null }
type Props = { actor: ChatSendActor; chat: Chat; last?: Message }
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i
const action = 'inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 rounded-xl px-3 text-[13px] font-medium focus-visible:outline-2 focus-visible:outline-emerald-700 disabled:opacity-50'
const followUp = [2200, 3200, 5000, 10000, 16000, 12000]

function reason(row: Conversation) {
  if (row.state === 'excluded') return 'Número excluido de la atención automática'
  if (row.state === 'human') return 'Intervención del equipo'
  if (row.state === 'paused') return 'Pausa manual del agente'
  if (row.state === 'pending') return 'Envío en revisión'
  if (row.state === 'protected') return row.handoff_reason === 'opt_out' ? 'El cliente pidió no recibir mensajes' : 'Envío sin confirmar. Revisa WhatsApp.'
  if (row.state === 'automatic') {
    if (row.handoff_status === 'confirming') return 'Esperando confirmación para pasar al equipo'
    if (row.handoff_status === 'failed') return 'No se pudo enviar la solicitud de confirmación'
    return ''
  }
  if (row.handoff_reason === 'loop') return 'El agente detectó respuestas repetidas'
  if (row.handoff_reason === 'policy') return 'Derivación por las reglas del agente'
  if (row.handoff_reason === 'unsafe') return 'Derivación por seguridad'
  if (row.handoff_reason === 'requested' || row.handoff_reason === 'accepted') return 'El cliente pidió hablar con una persona'
  return 'Conversación derivada al equipo'
}

// A chat can stay mounted under another panel. Only the active panel with
// confirmed account membership may request the state of its own line.
export function AgentChatNotice({ actor, chat, last }: Props) {
  const owner = useContext(ChatInboxSession)
  if (!owner?.canManageAIAgents || owner.id !== actor.userId || owner.account_id !== actor.accountId ||
    owner.scope !== actor.scope || !sendActorIsCurrent(actor) || (chat.account_id && chat.account_id !== actor.accountId) ||
    !uuid.test(chat.id) || !chat.device_id || chat.kind === 'group' || chat.is_archived || chat.lead_is_blocked ||
    chat.binding_state === 'conflict' || !/^[1-9]\d{6,14}@s\.whatsapp\.net$/.test(chat.jid)) return null
  const turn = last && !last.send_phase && (!last.chat_id || last.chat_id === chat.id) ? last.id : chat.last_message_at
  return <Notice key={[actor.scope, actor.sessionScope, actor.accountId, actor.userId, chat.device_id, chat.id, chat.binding_revision, chat.jid].join(':')}
    owner={actor} id={chat.id} jid={chat.jid} turn={turn} />
}

function Notice({ owner, id, jid, turn }: { owner: ChatSendActor; id: string; jid: string; turn: string }) {
  // The key covers every identity field. Keep the initial actor stable while
  // the composer updates so typing never triggers a request or loses a dialog.
  const [actor] = useState(owner)
  const [row, setRow] = useState<Conversation>()
  const [confirm, setConfirm] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState(false)
  const write = useRef<AbortController | null>(null)
  const cancelButton = useRef<HTMLButtonElement>(null)
  const inspected = useRef(false)
  const { accountId, userId } = actor

  useEffect(() => () => { write.current?.abort(); write.current = null }, [])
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
    if (confirm || busy || error) return
    const controller = new AbortController()
    const current = () => !controller.signal.aborted && sendActorIsCurrent(actor)
    let timer: number
    let step = 0
    let waitedForSend = false
    let waitedForConfirmation = false
    let waitedForPause = false
    const unavailable = () => {
      if (inspected.current) setError('No se pudo verificar el estado del agente.')
      setRow(undefined)
    }
    const read = async () => {
      if (!current()) return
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
          setRow(undefined)
          inspected.current = false
          return
        }
        const next = response.data?.conversation
        if (!response.success || response.data?.account_id !== accountId || next === undefined ||
          (next !== null && (next.id !== id || next.phone + '@s.whatsapp.net' !== jid ||
          !uuid.test(next.bot_id) || !uuid.test(next.publication_id) || typeof next.agent_name !== 'string' ||
          !/^[0-9a-f]{64}$/.test(next.version) || !Object.hasOwn(attentionLabels, next.state)))) {
          unavailable()
          return
        }
        inspected.current = !!next
        setRow(next ?? undefined)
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
    timer = window.setTimeout(read, 300)
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [accountId, actor, busy, confirm, error, id, jid, turn, userId])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(false), 2800)
    return () => window.clearTimeout(timer)
  }, [notice])

  const canResume = row && canResumeConversation(row.state)
  async function resume() {
    if (!confirm || !row || !canResume || write.current || !sendActorIsCurrent(actor)) return
    const target = row
    const task = new AbortController()
    write.current = task
    setBusy(true)
    const timer = window.setTimeout(() => task.abort(), 12000)
    const uncertain = 'No se pudo confirmar la reanudación. Comprueba el estado.'
    try {
      const result = await api<Data>('/api/ai-bots/' + target.bot_id + '/conversations/' + id, {
        ...botOptions(accountId, userId), signal: task.signal, method: 'POST',
        body: JSON.stringify({ publication_id: target.publication_id, version: target.version, action: 'resume', confirmed: true }),
      })
      if (write.current !== task || !sendActorIsCurrent(actor)) return
      if (task.signal.aborted || !result.success || result.data?.account_id !== accountId || result.data?.publication_id !== target.publication_id) {
        setError(result.status === 409 ? 'La conversación cambió. Revisa su estado.' : uncertain)
        return
      }
      setNotice(true)
    } catch {
      if (write.current === task) setError(uncertain)
    } finally {
      window.clearTimeout(timer)
      if (write.current === task) {
        write.current = null
        setConfirm(false)
        setBusy(false)
        setRow(undefined)
      }
    }
  }

  const detail = row && reason(row)
  if (!detail && !error && !notice) return null
  const transferred = row?.state === 'handoff'
  const Icon = error ? RefreshCw : !detail ? CheckCircle2 : row?.state === 'protected' || row?.state === 'excluded' ? ShieldCheck : row?.state === 'pending' ? Clock3 : Headphones
  const until = row?.pause_until && Number.isFinite(Date.parse(row.pause_until)) ? conversationTime(row.pause_until, Date.now()) : ''
  const label = transferred || row?.state === 'human' ? 'Equipo · ' + (until ? 'Hasta ' + until : '24 h') : row?.agent_name || 'Agente'
  return <>
    <div className={'flex min-w-0 shrink-0 items-center gap-1.5 border-b px-2 text-xs leading-4 sm:gap-2 sm:px-3 ' +
      (error || transferred || row?.state === 'protected' || row?.handoff_status === 'failed' ? 'border-amber-100 bg-amber-50 text-amber-950' :
        !detail ? 'border-emerald-100 bg-emerald-50 text-emerald-900' : 'border-slate-200 bg-slate-50 text-slate-700')}>
      <Icon size={16} className="shrink-0" aria-hidden />
      <div className="min-w-0 flex-1 py-1.5" role={error ? 'alert' : 'status'}>
        {error || (detail ? <>
          <p className={transferred || row?.state === 'human' ? 'font-semibold' : 'truncate font-semibold'}>{label}{transferred && (row?.handoff_status === 'notified' ? ' · Aviso enviado' : row?.handoff_status === 'failed' ? ' · Falló el aviso' : ' · Sin aviso')}</p>
          <p>{detail}</p>
        </> : 'Agente reanudado para los próximos mensajes.')}
      </div>
      {error ? <button type="button" className={action + ' hover:bg-amber-100'} onClick={() => setError('')}>Actualizar</button> :
        canResume && <button type="button" className={action + ' text-emerald-800 hover:bg-emerald-100'} onClick={() => setConfirm(true)}>
          <Play size={14} aria-hidden />Reanudar
        </button>}
    </div>
    {confirm && row && <AdminFormDialog open size="password" title="¿Reanudar el agente?" icon={Play} initialFocusRef={cancelButton}
      description={<span className="[overflow-wrap:anywhere]">{row.agent_name || 'Agente de WhatsApp'}</span>} busy={busy} onClose={() => setConfirm(false)}
      footer={<>
        <button ref={cancelButton} type="button" disabled={busy} className={action + ' text-slate-700 hover:bg-slate-100'} onClick={() => setConfirm(false)}>Cancelar</button>
        <button type="button" disabled={busy} className={action + ' bg-emerald-700 text-white hover:bg-emerald-800'} onClick={() => void resume()}>
          {busy && <Loader2 size={15} className="motion-safe:animate-spin" aria-hidden />}{busy ? 'Reanudando…' : 'Reanudar agente'}
        </button>
      </>}>
      <p data-operational-confirmation className="text-sm leading-6 text-slate-700">El agente podrá responder por WhatsApp a los próximos mensajes de <strong>+{row.phone}</strong> en este chat. Los mensajes anteriores no se reenviarán.</p>
    </AdminFormDialog>}
  </>
}
