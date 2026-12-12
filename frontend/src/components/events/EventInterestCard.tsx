'use client'

import { Bot, CalendarClock, ChevronRight, GripVertical, MessageCircle, ShieldAlert, UserRoundCheck } from 'lucide-react'
import useCrmPipelineCardDrag from '@/components/crm-detail/useCrmPipelineCardDrag'
import { CRM_PIPELINE_UNASSIGNED_STAGE_ID } from '@/components/crm-detail/crmPipelineDrag'
import { eventBotStates, type EventBotInterest, type EventBotState } from './eventBotProfile'
import { interestCardId, interestLaneId, type EventInterestBoard } from './useEventInterestBoard'

const tones = {
  interested: 'bg-sky-50 text-sky-800',
  evaluating: 'bg-amber-50 text-amber-800',
  registering: 'bg-violet-50 text-violet-800',
  confirmed: 'bg-emerald-50 text-emerald-800',
  declined: 'bg-slate-100 text-slate-700',
}

const time = new Intl.DateTimeFormat('es-PE', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
export const interestTime = (value: string) => Number.isFinite(Date.parse(value)) ? time.format(new Date(value)) : ''

export function InterestStatus({ row }: { row: EventBotInterest }) {
  return <span className="flex flex-wrap items-center gap-1 text-[11px] font-semibold">
    <span className={'inline-flex items-center gap-1 rounded-full px-2 py-1 ' + (tones[row.status] || tones.interested)}>
      <MessageCircle className="h-3 w-3" />{eventBotStates[row.status] || 'Consulta'}
    </span>
    {row.needs_review ? <span className="inline-flex items-center gap-1 rounded-full bg-rose-50 px-2 py-1 text-rose-700"><ShieldAlert className="h-3 w-3" />Revisión</span>
      : row.paused && <span className="inline-flex items-center gap-1 rounded-full bg-slate-100 px-2 py-1 text-slate-700"><UserRoundCheck className="h-3 w-3" />IA en pausa</span>}
  </span>
}

export function InterestSnapshot({ row }: { row: EventBotInterest }) {
  return <span className="mt-2 block space-y-2 border-t border-slate-100 pt-2 text-xs text-slate-600">
    <InterestStatus row={row} />
    {row.summary && <span className="line-clamp-2 break-words leading-5">{row.summary}</span>}
    {row.next_action && <span className="flex items-start gap-1.5 font-medium text-slate-800"><ChevronRight className="mt-0.5 h-3 w-3 shrink-0 text-emerald-600" /><span className="line-clamp-2 break-words">{row.next_action}</span></span>}
    {row.followup_at && !row.paused && <span className="flex items-center gap-1.5 text-[11px] font-medium text-emerald-800"><CalendarClock className="h-3.5 w-3.5" />Seguimiento · {interestTime(row.followup_at)}</span>}
  </span>
}

export function InterestLink({ row, open }: { row: EventBotInterest; open: (row: EventBotInterest) => void }) {
  return <button type="button" data-no-crm-drag aria-label={'Ver atención de ' + row.name} className="block min-h-11 w-full text-left hover:text-emerald-700" onClick={e => { e.stopPropagation(); open(row) }}>
    <InterestSnapshot row={row} />
    <span className="mt-2 inline-flex items-center gap-1 text-xs font-semibold text-emerald-700">Ver atención<ChevronRight className="h-3.5 w-3.5" /></span>
  </button>
}

type Props = {
  row: EventBotInterest
  selected: boolean
  open: (row: EventBotInterest) => void
  canDrag: boolean
  stages: { id: string; name: string }[]
  change: EventInterestBoard['change']
}

export default function EventInterestCard({ row, selected, open, canDrag, stages, change }: Props) {
  const drag = useCrmPipelineCardDrag({
    entityId: interestCardId(row),
    label: row.name || 'Consulta',
    currentStageId: interestLaneId(row),
    stages, disabled: !canDrag, singular: 'consulta', plural: 'consultas',
    onCommit: id => {
      if (id.startsWith('interest:')) {
        const status = id.slice('interest:'.length)
        if (status === 'review') {
          if (row.can_manage) void change(row, { action: 'review' })
        } else if (['interested', 'evaluating', 'registering', 'declined'].includes(status)) {
          void change(row, { action: 'status', status: status as Exclude<EventBotState, 'confirmed'> })
        }
      } else void change(row, { action: 'stage', stage_id: id === CRM_PIPELINE_UNASSIGNED_STAGE_ID ? null : id })
    },
  })
  return (
    <div ref={drag.setNodeRef} data-crm-pipeline-card={interestCardId(row)} data-crm-pipeline-label={row.name}
      className={'relative rounded-xl border bg-white p-3 shadow-sm transition-shadow hover:shadow-md motion-reduce:transition-none ' +
        (selected ? 'border-emerald-500 ring-2 ring-emerald-100' : row.needs_review ? 'border-rose-200' : 'border-slate-200') +
        (drag.isDragging ? ' opacity-[0.22]' : '')}>
      {canDrag && <button ref={drag.setActivatorNodeRef} {...drag.listeners} {...drag.attributes} type="button" data-no-crm-drag
        aria-label={'Mover consulta de ' + row.name} className="absolute left-1 top-2 z-10 inline-flex h-10 w-8 touch-none items-center justify-center rounded-lg text-slate-400 hover:bg-emerald-50 hover:text-emerald-700 active:cursor-grabbing">
        <GripVertical className="h-4 w-4" />
      </button>}
      <button type="button" onClick={() => open(row)} aria-label={'Abrir consulta de ' + row.name} className="block w-full rounded-lg text-left focus-visible:outline-emerald-600">
        <span className={'flex items-center gap-2 ' + (canDrag ? 'pl-6' : '')}>
          <span className="grid h-8 w-8 shrink-0 place-items-center rounded-full bg-emerald-50 text-xs font-bold text-emerald-800">{row.name?.[0]?.toUpperCase() || '?'}</span>
          <span className="min-w-0 flex-1">
            <span className="line-clamp-2 break-words text-[13px] font-semibold text-slate-900">{row.name || 'Sin nombre'}</span>
            {row.phone && row.name !== row.phone && <span className="block truncate text-xs tabular-nums text-slate-500">{row.phone}</span>}
          </span>
          <ChevronRight className="h-4 w-4 shrink-0 text-slate-400" />
        </span>
        <InterestSnapshot row={row} />
        <span className="mt-3 flex flex-wrap items-center justify-between gap-1 text-[11px] font-medium text-slate-500">
          <span className="inline-flex items-center gap-1"><Bot className="h-3.5 w-3.5" />Sin reserva</span>
          <time dateTime={row.updated_at}>{interestTime(row.updated_at)}</time>
        </span>
      </button>
    </div>
  )
}
