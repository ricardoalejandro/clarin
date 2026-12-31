'use client'

import { CalendarClock, ChevronRight, Clock3 } from 'lucide-react'
import { conversationTime, type Conversation } from './agentConversations'
import { quiet, secondary } from './BotFields'
import { followLabels, followReason, type Follow } from './followUp'

export type FollowAction = 'reschedule' | 'cancel' | 'authorize'
export type FollowOperation = { row: Conversation; follow: Follow; action: FollowAction; at?: string }

export function FollowTimeline({
  row,
  expanded,
  blocked,
  now,
  onExpand,
  onFollow,
}: {
  row: Conversation
  expanded: boolean
  blocked: boolean
  now: number
  onExpand: () => void
  onFollow: (follow: Follow, action: FollowAction, source: HTMLElement) => void
}) {
  const first = row.follows?.[0]
  if (!first) return null
  const active = row.state === 'automatic'
  return (
    <div className="mt-2 min-w-0">
      <button
        type="button"
        className="flex min-h-10 w-full items-center gap-2 rounded-xl border border-slate-100 bg-slate-50 px-3 text-left text-xs hover:border-slate-200 hover:bg-slate-100"
        aria-expanded={expanded}
        disabled={blocked}
        onClick={onExpand}
      >
        <CalendarClock
          className={active && first.due_at ? 'shrink-0 text-emerald-700' : 'shrink-0 text-slate-500'}
          size={16}
        />
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 py-2">
          <strong className="max-w-full truncate text-slate-800">{first.title}</strong>
          <span>
            {followLabels[first.status]}
            {row.follows!.length > 1 && ' · +' + (row.follows!.length - 1)}
          </span>
          {first.due_at && (
            <span className="font-medium text-emerald-800 sm:ml-auto">
              {active ? 'Próxima revisión · ' + conversationTime(first.due_at, now) : 'En pausa'}
            </span>
          )}
          {!first.due_at && first.reason !== 'resolved' && (
            <span className="text-slate-600 sm:ml-auto">{followReason[first.reason]}</span>
          )}
        </span>
        <ChevronRight
          size={15}
          className={'shrink-0 motion-safe:transition-transform ' + (expanded ? 'rotate-90' : '')}
        />
      </button>
      {expanded &&
        row.follows?.map((f) => (
          <article key={f.id} className="mt-2 rounded-xl border border-slate-200 bg-white p-3 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <strong className="break-words text-slate-900">{f.title}</strong>
              <span className="rounded-full bg-slate-100 px-2 py-1">{followLabels[f.status]}</span>
              <span className="ml-auto">
                {f.attempts} {f.attempts === 1 ? 'envío' : 'envíos'}
              </span>
            </div>
            <ol className="my-2 space-y-1.5">
              {f.timeline.map((t, i) => (
                <li key={i} className="flex flex-wrap items-center gap-x-2">
                  <Clock3 size={12} className="text-slate-400" />
                  {followReason[t.event] || 'Estado actualizado'}
                  <time className="text-slate-500" dateTime={t.at}>
                    {conversationTime(t.at, now)}
                  </time>
                </li>
              ))}
            </ol>
            {f.due_at && (
              <p className="text-emerald-800">
                {active
                  ? 'El agente revisará el chat el ' + conversationTime(f.due_at, now) + ' · Lima'
                  : 'Seguimiento en pausa'}
              </p>
            )}
            {!f.due_at && f.timeline.at(-1)?.event !== f.reason && <p>{followReason[f.reason]}</p>}
            {['waiting', 'incomplete'].includes(f.status) && (
              <div className="mt-1 flex flex-wrap items-center gap-2">
                {active && (f.reason === 'permission' || f.due_at) && (
                  <button
                    className={secondary}
                    type="button"
                    disabled={blocked || row.processing}
                    onClick={(e) => onFollow(f, f.due_at ? 'reschedule' : 'authorize', e.currentTarget)}
                  >
                    {f.due_at ? 'Reprogramar' : 'Confirmar autorización'}
                  </button>
                )}
                <button
                  type="button"
                  className={quiet + ' text-rose-700'}
                  disabled={blocked || row.processing}
                  onClick={(e) => onFollow(f, 'cancel', e.currentTarget)}
                >
                  Cerrar seguimiento
                </button>
              </div>
            )}
          </article>
        ))}
    </div>
  )
}

export function limaInput(epoch: number) {
  return new Date(epoch - 5 * 3600_000).toISOString().slice(0, 16)
}
