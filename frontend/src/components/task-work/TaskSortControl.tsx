'use client'

import { useId, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, ArrowUpDown, CalendarDays, CaseSensitive, Check, Flag, GripVertical } from 'lucide-react'
import type { TaskSort } from '@/types/task'
import WorkspaceActionsMenu from '../operational-overlay/WorkspaceActionsMenu'

const choices = [
  { key: 'manual', label: 'Manual', icon: GripVertical, options: [['asc', 'Orden manual']] },
  { key: 'priority', label: 'Prioridad', icon: Flag, options: [['desc', 'Urgente primero'], ['asc', 'Baja primero']] },
  { key: 'due_at', label: 'Vencimiento', icon: CalendarDays, options: [['asc', 'Más próximo primero'], ['desc', 'Más lejano primero']] },
  { key: 'title', label: 'Nombre', icon: CaseSensitive, options: [['asc', 'De A a Z'], ['desc', 'De Z a A']] },
] as const

export default function TaskSortControl({ value, compact, onChange }: {
  value: TaskSort
  compact: boolean
  onChange: (sort: TaskSort) => void
}) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const id = useId()
  const active = value.sort_by !== 'manual'
  const current = choices.find(choice => choice.key === value.sort_by) || choices[0]
  const selected = current.options.find(([direction]) => direction === value.sort_direction)
  const title = active ? `Ordenar por ${current.label.toLowerCase()} · ${selected?.[1]}` : 'Ordenar tareas · Orden manual'
  const Icon = !active ? ArrowUpDown : value.sort_direction === 'desc' ? ArrowDown : ArrowUp

  return <>
    <button type="button" ref={trigger} title={title} aria-label={title} aria-haspopup="menu"
      aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(previous => !previous)}
      className={`inline-flex h-11 shrink-0 items-center justify-center gap-1.5 rounded-xl border text-xs font-semibold transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 ${compact ? 'w-11' : 'px-3'} ${active ? 'border-emerald-200 bg-emerald-50 text-emerald-700 hover:bg-emerald-100' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50'}`}>
      <Icon aria-hidden className="h-3.5 w-3.5" />
      {compact ? active && <current.icon aria-hidden className="h-3.5 w-3.5" /> : active ? current.label : 'Ordenar'}
    </button>
    {open && <WorkspaceActionsMenu anchor={trigger.current} id={id} label="Ordenar tareas" onClose={() => setOpen(false)}>
      {choices.map(({ key, label, icon: Symbol, options }) =>
        <div key={key} role="group" aria-label={label} className="border-t border-slate-100 first:border-0">
          {key !== 'manual' && <div aria-hidden className="flex items-center gap-2 px-2.5 pt-2.5 text-[11px] font-semibold text-slate-500">
            <Symbol className="h-3.5 w-3.5" />{label}
          </div>}
          {options.map(([direction, text]) => {
            const checked = key === value.sort_by && direction === value.sort_direction
            return <button key={direction} role="menuitem" type="button" aria-current={checked || undefined}
              onClick={() => {
                if (!checked) onChange({ sort_by: key, sort_direction: direction })
                setOpen(false)
                trigger.current?.focus({ preventScroll: true })
              }}
              className={`flex min-h-11 w-full items-center gap-2 rounded-lg px-2.5 text-left text-xs font-semibold outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500 ${checked ? 'bg-emerald-50 text-emerald-800' : 'text-slate-700 hover:bg-slate-50'}`}>
              {key === 'manual' ? <Symbol aria-hidden className="h-3.5 w-3.5" /> : <span className="w-3.5" />}
              {text}
              {checked && <Check aria-hidden className="ml-auto h-4 w-4 text-emerald-600" />}
            </button>
          })}
        </div>)}
      <p className="border-t border-slate-100 px-2.5 py-2 text-[11px] leading-4 text-slate-500">{value.sort_by === 'priority' ? 'Puedes arrastrar entre tareas de la misma lista y prioridad.' : 'Para reordenar al arrastrar, elige Orden manual.'}</p>
    </WorkspaceActionsMenu>}
  </>
}
