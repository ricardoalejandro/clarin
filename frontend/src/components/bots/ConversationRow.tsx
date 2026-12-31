'use client'
import { useEffect, useRef, useState } from 'react'
import {
  ArrowUpRight,
  Bot,
  Brain,
  CheckCircle2,
  ChevronDown,
  Clock3,
  Hand,
  Headphones,
  Loader2,
  MessageSquareOff,
  Lightbulb,
  Play,
  ShieldCheck,
  UserRoundMinus,
} from 'lucide-react'
import { FollowTimeline, limaInput, type FollowOperation, type FollowAction } from './FollowTimeline'
import type { Follow } from './followUp'
import { Avatar, input, primary, quiet, secondary } from './BotFields'
import { botConversationLink, type Publication } from './botStudio'
import {
  attentionLabels,
  canResumeConversation,
  conversationReason,
  conversationTime,
  deadline,
  noticeText,
  type Conversation,
} from './agentConversations'

type ModeAction = 'takeover' | 'resume' | 'suggest'
export type Operation = { row: Conversation; action: ModeAction } | FollowOperation

const states = {
  automatic: { icon: Bot, style: 'bg-emerald-50 text-emerald-800' },
  paused: { icon: Hand, style: 'bg-sky-50 text-sky-800' },
  human: { icon: Headphones, style: 'bg-sky-50 text-sky-800' },
  handoff: { icon: Headphones, style: 'bg-amber-50 text-amber-900' },
  pending: { icon: Clock3, style: 'bg-amber-50 text-amber-900' },
  protected: { icon: ShieldCheck, style: 'bg-orange-50 text-orange-900' },
  excluded: { icon: UserRoundMinus, style: 'bg-slate-100 text-slate-700' },
}

function Status({ row, now }: { row: Conversation; now: number }) {
  const state = states[row.state]
  const until = deadline(row)
  const message = noticeText(row)
  return (
    <div className="min-w-0 space-y-1">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span
          className={
            'inline-flex items-center gap-1 rounded-lg px-2 py-1 text-xs font-semibold ' + state.style
          }
        >
          <state.icon size={14} aria-hidden />
          {row.state === 'automatic' && row.suggestions ? 'Sugerencia' : attentionLabels[row.state]}
        </span>
        {until && (
          <time dateTime={until} className="text-xs font-medium tabular-nums text-slate-600">
            {row.state === 'pending' || row.state === 'protected' ? 'Revisar' : 'Hasta'}{' '}
            {conversationTime(until, now)}
          </time>
        )}
      </div>
      <p className="text-[13px] leading-[18px] text-slate-700">{conversationReason(row)}</p>
      {row.reply_fallback && (
        <p className="text-xs leading-4 text-amber-800">
          {row.reply_fallback === 'model'
            ? row.handoff_status
              ? 'OpenAI no pudo responder. Se usó la pregunta de atención humana.'
              : 'No se pudo interpretar la respuesta. El chat sigue con el agente.'
            : row.reply_fallback === 'limit'
              ? 'El agente alcanzó su límite de consultas. Puedes atender el chat aquí.'
              : 'La imagen no estaba disponible. Se preparó una respuesta de texto.'}
        </p>
      )}
      {message && (
        <p
          className={
            'flex items-center gap-1 text-xs ' +
            (row.handoff_status === 'notified' ? 'text-emerald-800' : 'text-amber-800')
          }
        >
          {row.handoff_status === 'notified' ? <CheckCircle2 size={13} /> : <MessageSquareOff size={13} />}
          {message}
        </p>
      )}
    </div>
  )
}

function Person({ row, live, now }: { row: Conversation; live: Publication; now: number }) {
  const phone = row.phone ? '+' + row.phone : 'Sin número visible'
  return (
    <a
      className="group flex min-h-11 min-w-0 items-center gap-2.5 rounded-xl focus-visible:outline-emerald-700"
      href={botConversationLink(live, row.id)}
      target="_blank"
      rel="noopener noreferrer"
      aria-label={'Abrir chat de ' + (row.name || phone) + ' en otra pestaña'}
      title={'Abrir chat · ' + (row.name || phone)}
    >
      <span className="shrink-0">
        <Avatar name={row.name || ''} small />
      </span>
      <div className="min-w-0">
        <div className="flex items-center gap-1">
          <span className="truncate text-sm font-semibold text-slate-900 group-hover:text-emerald-800 group-hover:underline">
            {row.name || phone}
          </span>
          <ArrowUpRight size={15} className="shrink-0 text-emerald-700" />
        </div>
        {row.name && <p className="text-[13px] leading-5 tabular-nums text-slate-600">{phone}</p>}
        {row.last_at && (
          <time className="block text-xs leading-5 tabular-nums text-slate-500" dateTime={row.last_at}>
            Último mensaje {conversationTime(row.last_at, now)}
          </time>
        )}
      </div>
    </a>
  )
}

export function ConfirmAttention({
  operation,
  live,
  busy,
  cancel,
  submit,
  now,
}: {
  operation: Operation
  live: Publication
  busy: boolean
  cancel: () => void
  submit: (op: Operation) => void
  now: number
}) {
  const { row, action } = operation
  const resume = action === 'resume'
  const follow = 'follow' in operation ? operation.follow : undefined
  const [at, setAt] = useState(() => limaInput(follow?.due_at ? Date.parse(follow.due_at) : now + 3600000))
  const chosen = Date.parse(at + ':00-05:00')
  const invalid =
    !!follow &&
    action === 'reschedule' &&
    (!Number.isFinite(chosen) || chosen < now + 60000 || chosen >= Date.parse(follow.expires_at))
  const followActions = {
    authorize: [
      '¿Autorizar esta secuencia?',
      'Confirma que el cliente aceptó recibir seguimientos por WhatsApp sobre esta consulta. El agente revisará el chat en los horarios publicados y podrá escribir incluso en Sugerencia.',
      'Confirmar permiso',
    ],
    reschedule: [
      '¿Cuándo debe revisarlo el agente?',
      'Elige un momento dentro del horario de envío. La IA comprobará si todavía procede escribir.',
      'Reprogramar',
    ],
    cancel: [
      '¿Cerrar seguimiento?',
      'Se cancelarán los próximos mensajes de este seguimiento. Podrás seguir atendiendo el chat.',
      'Cerrar seguimiento',
    ],
    suggest: [
      '¿Revisar antes de enviar?',
      'Tú decides si envías cada respuesta nueva. Los seguimientos autorizados siguen a cargo del agente.',
      'Usar sugerencias',
    ],
  }
  const copy = action !== 'resume' && action !== 'takeover' ? followActions[action] : null
  const extend = !resume && row.state !== 'automatic'
  const cancelRef = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    cancelRef.current?.focus({ preventScroll: true })
  }, [])
  return (
    <>
      <div className="min-h-0 overflow-y-auto overscroll-contain p-4 sm:p-6">
        <h3 className="text-lg font-semibold text-slate-900">
          {copy
            ? copy[0]
            : resume
              ? '¿Reanudar al agente?'
              : extend
                ? '¿Mantener la pausa hasta reanudar?'
                : '¿Tomar el control del chat?'}
        </h3>
        <div className="my-4 space-y-3 rounded-2xl border border-slate-200 bg-slate-50 p-4">
          <Person row={row} now={now} live={live} />
          <Status row={row} now={now} />
        </div>
        <p className="text-sm leading-6 text-slate-700">
          {copy
            ? copy[1]
            : resume
              ? 'El agente solo responderá a mensajes nuevos. Los mensajes anteriores no se reenviarán. Podrá consultar los acuerdos de este chat para dar continuidad a la conversación.'
              : 'El agente quedará en pausa en este chat hasta que un administrador lo reanude. Los mensajes que WhatsApp ya esté enviando podrían llegar.'}
        </p>
        {follow && <p className="mt-2 text-sm font-medium text-slate-900">{follow.title}</p>}
        {action === 'reschedule' && follow && (
          <label className="mt-4 block text-sm">
            Fecha y hora de Lima
            <input
              type="datetime-local"
              className={input + ' mt-1 min-h-11'}
              min={limaInput(now + 120000)}
              max={limaInput(Date.parse(follow.expires_at) - 60000)}
              value={at}
              onChange={(e) => setAt(e.target.value)}
            />
            {invalid && (
              <span role="alert" className="mt-1 text-xs text-amber-800">
                Elige una hora futura antes de que venza el seguimiento.
              </span>
            )}
          </label>
        )}
      </div>
      <footer className="flex shrink-0 flex-wrap justify-end gap-2 border-t border-slate-100 bg-slate-50 p-4">
        <button type="button" ref={cancelRef} className={quiet} disabled={busy} onClick={cancel}>
          Cancelar
        </button>
        <button
          type="button"
          className={primary}
          disabled={busy || invalid}
          onClick={() =>
            submit(
              operation.action === 'reschedule'
                ? { ...operation, at: new Date(chosen).toISOString() }
                : operation
            )
          }
        >
          {busy ? (
            <Loader2 size={15} className="motion-safe:animate-spin" />
          ) : copy ? (
            <CheckCircle2 size={15} />
          ) : resume ? (
            <Play size={15} />
          ) : (
            <Hand size={15} />
          )}
          {busy
            ? 'Guardando…'
            : copy
              ? copy[2]
              : resume
                ? 'Reanudar agente'
                : extend
                  ? 'Mantener pausa'
                  : 'Tomar control'}
        </button>
      </footer>
    </>
  )
}

type RowProps = {
  row: Conversation
  live: Publication
  now: number
  blocked: boolean
  expanded: boolean
  onExpand: () => void
  onMemory: (source: HTMLElement) => void
  onException: () => void
  onFollow: (follow: Follow, action: FollowAction, source: HTMLElement) => void
  onOperation: (action: ModeAction, source: HTMLElement) => void
}

export function ConversationRow({
  row,
  live,
  now,
  blocked,
  expanded,
  onExpand,
  onMemory,
  onException,
  onOperation,
  onFollow,
}: RowProps) {
  const resume = canResumeConversation(row.state)
  const timed = row.state === 'human' || row.state === 'handoff'

  return (
    <li className={'px-4 py-4 sm:px-6 ' + (expanded ? 'bg-slate-50' : 'hover:bg-slate-50/60')}>
      <div className="grid min-w-0 items-center gap-3 md:grid-cols-[minmax(0,1fr)_minmax(0,1.22fr)_234px]">
        <Person row={row} now={now} live={live} />
        <Status row={row} now={now} />
        <div className="flex items-center justify-end gap-1 md:justify-start">
          <button
            type="button"
            aria-label="Memoria"
            title="Memoria del agente"
            disabled={blocked}
            className={quiet + ' mr-auto !px-2 md:mr-0'}
            onClick={(event) => {
              onMemory(event.currentTarget)
            }}
          >
            <Brain size={17} aria-hidden />
            <span className="md:hidden">Memoria</span>
          </button>
          <button
            type="button"
            title="Más opciones"
            aria-label={'Opciones de ' + (row.name || row.phone || 'chat privado')}
            aria-expanded={expanded}
            disabled={blocked}
            onClick={() => onExpand()}
            className={quiet + ' !px-2'}
          >
            <ChevronDown size={17} className={expanded ? 'rotate-180' : ''} />
          </button>
          {(resume || row.state === 'automatic') && (
            <button
              type="button"
              disabled={blocked}
              className={(resume ? primary : secondary) + ' !gap-1.5 !px-2.5 md:w-[138px]'}
              onClick={(event) => {
                onOperation(resume ? 'resume' : 'takeover', event.currentTarget)
              }}
            >
              {resume ? <Play size={15} /> : <Hand size={15} />}
              {resume ? 'Reanudar' : 'Tomar control'}
            </button>
          )}
          {row.state === 'excluded' && (
            <button
              type="button"
              disabled={blocked}
              className={secondary + ' md:w-[138px]'}
              onClick={() => onException()}
            >
              Ver excepción
            </button>
          )}
        </div>
      </div>
      <FollowTimeline
        row={row}
        blocked={blocked}
        expanded={expanded}
        now={now}
        onExpand={onExpand}
        onFollow={onFollow}
      />
      {expanded && (
        <div className="mt-3 flex flex-wrap items-center gap-1 border-t border-slate-200 pt-2">
          {row.changed_at && (
            <p className="mr-auto text-xs text-slate-600">
              Desde {conversationTime(row.changed_at, now)} · Lima
            </p>
          )}
          {(row.state === 'automatic' || resume) && (
            <button
              type="button"
              disabled={blocked}
              className={secondary}
              onClick={(e) =>
                onOperation(
                  row.suggestions && row.state === 'automatic' ? 'resume' : 'suggest',
                  e.currentTarget
                )
              }
            >
              <Lightbulb size={15} />
              {row.suggestions && row.state === 'automatic' ? 'Agente IA' : 'Sugerencia'}
            </button>
          )}
          {timed && (
            <button
              type="button"
              className={secondary}
              disabled={blocked}
              onClick={(event) => {
                onOperation('takeover', event.currentTarget)
              }}
            >
              <Hand size={15} />
              Mantener pausa
            </button>
          )}
          {row.phone && row.state !== 'excluded' && (
            <button type="button" disabled={blocked} className={quiet} onClick={() => onException()}>
              <UserRoundMinus size={15} />
              Excluir número
            </button>
          )}
          <a
            className={quiet}
            href={botConversationLink(live, row.id)}
            target="_blank"
            rel="noopener noreferrer"
          >
            Abrir chat
            <ArrowUpRight size={14} />
          </a>
        </div>
      )}
    </li>
  )
}
