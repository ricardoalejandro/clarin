'use client'

import { CalendarClock } from 'lucide-react'
import type { Task } from '@/types/task'

const shortDate = new Intl.DateTimeFormat('es-PE', { day: 'numeric', month: 'short' })
const fullDate = new Intl.DateTimeFormat('es-PE', { dateStyle: 'long' })
const fullDateTime = new Intl.DateTimeFormat('es-PE', { dateStyle: 'long', timeStyle: 'short' })

export function taskDuePresentation(task: Partial<Pick<Task, 'due_at' | 'is_all_day' | 'status_detail' | 'status'>>, now = new Date()) {
  const due = task.due_at ? new Date(task.due_at) : null
  if (!due || !Number.isFinite(due.getTime())) return { label: 'Sin fecha', title: 'Sin fecha de entrega', overdue: false, today: false }
  const tomorrow = new Date(now)
  tomorrow.setDate(now.getDate() + 1)
  const today = due.toDateString() === now.toDateString()
  const open = task.status_detail
    ? !['done', 'cancelled'].includes(task.status_detail.category)
    : task.status !== 'completed' && task.status !== 'cancelled'
  const overdue = open && due < now && !(task.is_all_day && today)
  return {
    label: today ? 'Hoy' : due.toDateString() === tomorrow.toDateString() ? 'Mañana' : shortDate.format(due),
    title: `${overdue ? 'Vencida' : 'Entrega'} · ${(task.is_all_day ? fullDate : fullDateTime).format(due)}`,
    overdue, today: today && open,
  }
}

export default function TaskDueIndicator({ presentation, compact = false, descriptionId }: {
  presentation: ReturnType<typeof taskDuePresentation>
  compact?: boolean
  descriptionId?: string
}) {
  const { title, label, overdue, today } = presentation
  return <span data-task-due={overdue ? 'overdue' : today ? 'today' : undefined} title={title} className={`inline-flex min-w-0 items-center gap-1 whitespace-nowrap rounded-md py-1 text-xs ${overdue ? 'font-semibold text-rose-700' : today ? 'font-semibold text-emerald-700' : 'font-medium text-slate-600'}`}>
    {!compact && <CalendarClock aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />}
    <span aria-hidden="true">{label}</span>
    <span id={descriptionId} hidden={Boolean(descriptionId)} className="sr-only">{title}</span>
  </span>
}
