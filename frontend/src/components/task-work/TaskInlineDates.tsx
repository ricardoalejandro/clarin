'use client'

import { useId, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { Loader2 } from 'lucide-react'
import type { Task } from '@/types/task'
import { operationalDateLocalValue, operationalDateValue } from '../operational-date/operationalDate'
import { useOperationalDateFields } from '../operational-date/useOperationalDateFields'
import TaskDateRangePicker, { taskDateRangeIsValid } from './TaskDateRangePicker'
import TaskDueIndicator, { taskDuePresentation } from './TaskDueIndicator'
import { TASK_OVERLAY_LAYERS } from './taskOverlayLayers'
import { useTaskPickerPosition } from './useTaskPickerPosition'

export type SaveTaskDates = (task: Task, dates: { start_at: string; due_at: string; is_all_day: boolean }) => Promise<Task | undefined>

function localTime(value?: string) {
  return value ? operationalDateLocalValue(operationalDateValue(value, 'datetime'), 'datetime') : ''
}

// The operational field commits its own draft on blur. Only Apply persists it.
function DatePanel({ task, anchor, onClose, onSave }: {
  task: Task
  anchor: RefObject<HTMLButtonElement | null>
  onClose: () => void
  onSave: SaveTaskDates
}) {
  const [initial] = useState(() => ({
    start: localTime(task.start_at),
    end: localTime(task.due_at),
    allDay: task.start_at || task.due_at ? Boolean(task.is_all_day) : true,
    originalStart: task.start_at,
    originalEnd: task.due_at,
    originalMode: task.is_all_day,
  }))
  const [allDay, setAllDay] = useState(initial.allDay)
  const [saving, setSaving] = useState(false)
  const [failure, setFailure] = useState(false)
  const pending = useRef(false)
  const panel = useRef<HTMLDivElement>(null)
  const fields = useOperationalDateFields()
  const position = useTaskPickerPosition(true, anchor, 344, 376)
  const changedElsewhere = task.start_at !== initial.originalStart || task.due_at !== initial.originalEnd || task.is_all_day !== initial.originalMode

  useLayoutEffect(() => {
    panel.current?.focus({ preventScroll: true })
  }, [])

  const save = async () => {
    if (changedElsewhere || pending.current || !fields.validate()) return
    const start = fields.value('start', initial.start)
    const end = fields.value('end', initial.end)
    if (!taskDateRangeIsValid(start, end, allDay)) return
    const preserveMode = initial.allDay === allDay
    const dates = {
      start_at: start ? preserveMode && start === initial.start && initial.originalStart ? initial.originalStart : new Date(start).toISOString() : '',
      due_at: end ? preserveMode && end === initial.end && initial.originalEnd ? initial.originalEnd : new Date(end).toISOString() : '',
      is_all_day: Boolean(start || end) && allDay,
    }
    if (dates.start_at === (task.start_at || '') && dates.due_at === (task.due_at || '') && dates.is_all_day === Boolean(task.is_all_day)) {
      onClose()
      return
    }
    pending.current = true
    setSaving(true)
    setFailure(false)
    try {
      const result = await onSave(task, dates)
      if (result) onClose()
      else setFailure(true)
    } catch {
      setFailure(true)
    } finally {
      pending.current = false
      setSaving(false)
    }
  }

  return createPortal(<>
    <div role="presentation" className="fixed inset-0" style={{ zIndex: TASK_OVERLAY_LAYERS.dialog - 1 }} onPointerDown={() => { if (!pending.current) onClose() }} />
    <div role="dialog" aria-modal="true" aria-label={`Fechas de ${task.title}`} data-task-inline-dates ref={panel} tabIndex={-1} style={{ ...position, zIndex: TASK_OVERLAY_LAYERS.dialog }}
      className="fixed overflow-y-auto overscroll-contain rounded-2xl border border-slate-200 bg-white p-3 shadow-2xl shadow-slate-900/15 outline-none"
      onKeyDown={event => {
        if (event.defaultPrevented || event.nativeEvent.isComposing || !event.currentTarget.contains(event.target as Node)) return
        if (event.key === 'Escape') {
          event.preventDefault()
          event.stopPropagation()
          if (!pending.current) onClose()
        }
        if (event.key !== 'Tab') return
        const focusable = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('button:enabled,input:enabled,[tabindex="0"]'))
        const first = focusable[0], last = focusable.at(-1)
        if (event.shiftKey && (event.target === first || event.target === event.currentTarget)) { event.preventDefault(); last?.focus() }
        else if (!event.shiftKey && event.target === last) { event.preventDefault(); first?.focus() }
      }}>
      <h3 className="mb-2 text-sm font-bold text-slate-800">{initial.start ? 'Fechas' : 'Fecha de entrega'}</h3>
      <TaskDateRangePicker compact label="Fecha de entrega" startValue={initial.start} endValue={initial.end} allDay={initial.allDay} disabled={saving || changedElsewhere}
        onStartDraftStateChange={fields.track('start')} onEndDraftStateChange={fields.track('end')} onAllDayDraftChange={setAllDay} onApply={() => {}} />
      {(failure || changedElsewhere) && <p role="alert" className="mt-2 text-xs text-rose-700">{changedElsewhere ? 'Las fechas cambiaron. Cierra el panel y ábrelo de nuevo para revisarlas.' : 'No se guardaron las fechas. Revisa los datos y reintenta.'}</p>}
      <div className="mt-2 flex items-center justify-end gap-2 border-t border-slate-100 pt-2">
        <button type="button" disabled={saving} onClick={onClose} className="min-h-11 rounded-xl px-3 text-xs font-semibold text-slate-600 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-400">Cancelar</button>
        <button type="button" disabled={saving || !fields.valid || changedElsewhere} onClick={() => void save()} className="inline-flex min-h-11 items-center gap-2 rounded-xl bg-emerald-700 px-3 text-xs font-semibold text-white hover:bg-emerald-800 focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:opacity-50">
          {saving && <Loader2 className="h-4 w-4 animate-spin" />}Aplicar
        </button>
      </div>
    </div>
  </>, document.body)
}

export default function TaskInlineDates({ task, compact, onSave }: { task: Task; compact: boolean; onSave: SaveTaskDates }) {
  const presentation = taskDuePresentation(task)
  const descriptionId = useId()
  const anchor = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const close = () => {
    setOpen(false)
    requestAnimationFrame(() => anchor.current?.focus({ preventScroll: true }))
  }
  return <div className="min-w-0" onClick={event => event.stopPropagation()} onPointerDown={event => event.stopPropagation()}>
    <button type="button" ref={anchor} aria-haspopup="dialog" aria-expanded={open} aria-label={`Fechas de ${task.title}, ${presentation.label}`} aria-describedby={descriptionId} onClick={() => setOpen(true)} className="flex min-h-9 w-full items-center rounded-lg outline-none hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:opacity-60 [@media(pointer:coarse)]:min-h-11">
      <TaskDueIndicator presentation={presentation} compact={compact} descriptionId={descriptionId} />
    </button>
    {open && <DatePanel task={task} anchor={anchor} onClose={close} onSave={onSave} />}
  </div>
}
