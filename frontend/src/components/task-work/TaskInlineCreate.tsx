'use client'

import { useContext, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { Check, Expand, Loader2, Plus, X } from 'lucide-react'
import { apiPost } from '@/lib/api'
import type { Task, TaskFolder, TaskList, TaskPriority, TaskWorkflowStatus } from '@/types/task'
import OperationalDatePicker from '../operational-date/OperationalDatePicker'
import { useOperationalDateFields } from '../operational-date/useOperationalDateFields'
import { taskDueDateOnlyValue } from './TaskDateRangePicker'
import type { TaskAccountUser } from './TaskEditorModal'
import TaskParticipantGrantConfirmDialog from './TaskParticipantGrantConfirmDialog'
import { TaskPriorityPicker } from './TaskPropertyPicker'
import { TaskSelectPicker } from './TaskSelectPicker'
import TaskUserCombobox from './TaskUserCombobox'
import { markTaskCreateUncertain, retainTaskCreateOperation } from './taskCreateOperation'
import { createTaskInlineDrafts, TaskInlineDraftContext, type QuickTaskDraft } from './taskInlineDrafts'
import type { TaskHierarchyCounts } from './taskHierarchyCounts'
import { preferredStatusForCategory } from './taskStatusTransition'

export interface TaskInlineDraft {
  title: string
  listId: string
  statusId: string
  ownerId: string
  dueDate: string
  priority: TaskPriority
  startAt?: string
  dueAt?: string
  isAllDay?: boolean
}

/** A column can represent one status or a category across multiple workflows. */
export function resolvedCreateStatus(column: TaskWorkflowStatus | undefined, list: TaskList | undefined, allStatuses: TaskWorkflowStatus[]) {
  if (!list?.workflow_id) return undefined
  const statuses = allStatuses.filter(item => item.workflow_id === list.workflow_id)
  if (!column) return statuses.find(item => item.is_default) || preferredStatusForCategory(statuses, 'not_started') || undefined
  if (column.id.startsWith('category:')) return preferredStatusForCategory(statuses, column.category) || undefined
  return statuses.find(item => item.id === column.id)
}

interface Props {
  status?: TaskWorkflowStatus
  allStatuses: TaskWorkflowStatus[]
  lists: TaskList[]
  folders?: TaskFolder[]
  defaultListId?: string
  users: TaskAccountUser[]
  currentUserId: string
  onCreated: (task: Task, operationId: string, hierarchyCounts?: TaskHierarchyCounts) => void
  onOperation: (operationId: string, active: boolean) => void
  onMore: (statusId?: string, draft?: TaskInlineDraft) => void
}

export default function TaskInlineCreate(props: Props) {
  const workspace = useContext(TaskInlineDraftContext)
  const [local] = useState(createTaskInlineDrafts)
  const scope = workspace?.scope ?? [props.lists[0]?.account_id, props.currentUserId, props.defaultListId].join(':')
  const draftKey = scope + (props.status ? ':board:' + props.status.id : ':list')
  return <Composer key={draftKey} {...props} drafts={workspace?.drafts ?? local} draftKey={draftKey} />
}

function Composer({
  status, allStatuses, lists: scopedLists, folders, defaultListId, users, currentUserId,
  onCreated, onOperation, onMore, drafts, draftKey,
}: Props & {
  drafts: ReturnType<typeof createTaskInlineDrafts>
  draftKey: string
}) {
  const lists = useMemo(() => scopedLists.filter(item => item.permissions?.can_edit === true), [scopedLists])
  const [grantPrompt, setGrantPrompt] = useState<string[]>([])
  const triggerRef = useRef<HTMLButtonElement>(null)
  const composerRef = useRef<HTMLDivElement>(null)
  const focusOnOpen = useRef(false)
  const stored = useSyncExternalStore(drafts.subscribe, () => drafts.read(draftKey), () => undefined)
  const current: QuickTaskDraft = stored ?? {
    open: false, title: '', ownerId: currentUserId || users[0]?.id || '',
    listId: lists.find(item => item.id === defaultListId)?.id || (lists.length === 1 ? lists[0].id : ''),
    dueDate: '', priority: 'medium', saving: false, error: '', operation: null,
  }
  const update = (patch: Partial<QuickTaskDraft>) => {
    drafts.write(draftKey, { ...(drafts.read(draftKey) ?? current), ...patch })
  }
  const { open, title, listId, ownerId, dueDate, priority, saving, error, operation } = current
  const creationUncertain = Boolean(operation?.uncertain)
  const list = lists.find(item => item.id === listId)
  const targetStatus = resolvedCreateStatus(status, list, allStatuses)
  const showList = lists.length > 1 || !list
  const dateFields = useOperationalDateFields()
  useEffect(() => {
    if (open && focusOnOpen.current) composerRef.current?.scrollIntoView?.({ block: 'nearest' })
    focusOnOpen.current = false
  }, [open])
  const listOptions = useMemo(() => {
    if (!open || !showList) return []
    const names = new Map(folders?.map(folder => [folder.id, folder.name]))
    return lists.map(item => ({
      value: item.id,
      label: item.name,
      description: item.folder_id ? names.get(item.folder_id) : undefined,
      leading: <span className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: item.color }} />,
    }))
  }, [folders, lists, open, showList])

  useEffect(() => {
    if (stored && !stored.ownerId && (currentUserId || users[0]?.id)) {
      drafts.write(draftKey, { ...stored, ownerId: currentUserId || users[0].id })
    }
  }, [currentUserId, draftKey, drafts, stored, users])

  const draft = (): TaskInlineDraft => {
    const latestDate = dateFields.value('due', dueDate)
    const dueAt = taskDueDateOnlyValue(latestDate)
    return {
      title: title.trim(), listId: list?.id || '', statusId: targetStatus?.id || '', ownerId, dueDate: latestDate, priority,
      dueAt, isAllDay: Boolean(dueAt),
    }
  }

  const close = (restoreFocus = true) => {
    const latest = drafts.read(draftKey)
    if (latest?.saving) return
    setGrantPrompt([])
    drafts.write(draftKey, latest?.operation?.uncertain ? { ...latest, open: false } : null)
    if (restoreFocus) requestAnimationFrame(() => triggerRef.current?.focus({ preventScroll: true }))
    dateFields.reset()
  }
  const create = async (confirmGrants = false) => {
    // A completed draft may already be cleared while its input still receives Enter.
    if (!stored?.open || stored.saving || drafts.read(draftKey) !== stored) return
    if (!title.trim() || !ownerId || !list || !targetStatus || (!confirmGrants && grantPrompt.length)) return
    if (!dateFields.validate()) return
    const latestDate = dateFields.value('due', dueDate)
    const dueAt = taskDueDateOnlyValue(latestDate)
    const submission = retainTaskCreateOperation(operation, {
      title: title.trim(),
      description: '',
      type: 'reminder',
      priority,
      assigned_to: ownerId,
      list_id: list.id,
      status_id: targetStatus.id,
      start_at: '',
      due_at: dueAt ? new Date(dueAt).toISOString() : '',
      is_all_day: Boolean(dueAt),
      recurrence_rule: '',
      reminder_minutes: 0,
      placement: 'top',
    })
    const operationId = submission.operationID
    update({ saving: true, error: '', operation: submission, dueDate: latestDate })
    onOperation(operationId, true)
    const result = await apiPost<{ task: Task; operation_id?: string; hierarchy_counts?: TaskHierarchyCounts; code?: string; affected_user_ids?: string[] }>('/api/tasks', {
      ...submission.payload,
      operation_id: operationId,
      confirm_grants: confirmGrants,
    }).catch(() => ({ success: false, status: 0, data: undefined, error: '' }))
    if (drafts.read(draftKey)?.operation !== submission) {
      onOperation(operationId, false)
      return
    }
    if (!result.success || !result.data?.task) {
      if (result.status === 409 && result.data?.code === 'access_change_confirmation_required' && result.data.affected_user_ids?.length) {
        update({ saving: false, error: composerRef.current ? '' : 'Vuelve a intentar la creación para revisar el acceso de los participantes.' })
        setGrantPrompt(result.data.affected_user_ids)
      } else if (!result.status || result.status >= 500 || result.status === 408) {
        update({ saving: false, operation: markTaskCreateUncertain(submission),
          error: 'No recibimos confirmación. Reintenta para recuperar la misma tarea sin duplicarla.' })
      } else update({ saving: false, operation: result.data?.code === 'operation_payload_conflict' ? submission : null,
        error: result.error || 'No se pudo crear la tarea' })
      onOperation(operationId, false)
      return
    }
    const restoreFocus = composerRef.current && (composerRef.current.contains(document.activeElement) || document.activeElement === document.body)
    onCreated(result.data.task, result.data.operation_id || operationId, result.data.hierarchy_counts)
    drafts.write(draftKey, null)
    onOperation(operationId, false)
    if (composerRef.current) {
      dateFields.reset()
      if (restoreFocus) requestAnimationFrame(() => triggerRef.current?.focus({ preventScroll: true }))
    }
  }

  if (!lists.length) return null
  if (!open) return <button ref={triggerRef} type="button" aria-label="Agregar tarea" onClick={() => { focusOnOpen.current = true; update({ open: true }) }} className="flex min-h-11 w-full items-center gap-2 rounded-xl px-3 text-sm font-medium text-slate-500 outline-none transition hover:bg-white hover:text-emerald-700 focus-visible:ring-2 focus-visible:ring-emerald-400">
    <Plus className="h-4 w-4" />Agregar tarea
    {creationUncertain && <span className="ml-auto text-xs font-medium text-amber-700">Confirmación pendiente</span>}
  </button>

  const locked = saving || creationUncertain
  return <div ref={composerRef} data-task-inline-create className="[container-type:inline-size] rounded-xl border border-emerald-300 bg-white p-3 shadow-md shadow-emerald-950/5 ring-2 ring-emerald-50" onKeyDown={event => {
    if (event.nativeEvent.isComposing || event.defaultPrevented || grantPrompt.length) return
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); close() }
  }}>
    <div className="flex items-center gap-2">
      <input autoFocus={focusOnOpen.current} disabled={locked} value={title} onChange={event => update({ title: event.target.value })} onKeyDown={event => {
        if (event.nativeEvent.isComposing || event.key !== 'Enter' || event.shiftKey) return
        event.preventDefault()
        event.stopPropagation()
        void create()
      }} aria-label="Nombre de la tarea" placeholder="Nombre de la tarea…" className="min-h-10 min-w-0 flex-1 rounded-lg bg-transparent px-1 text-base font-semibold text-slate-800 outline-none placeholder:text-slate-400 focus:bg-slate-50" />
      <button type="button" disabled={saving} onClick={() => close()} className="flex h-10 w-10 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-400 [@media(pointer:coarse)]:h-11 [@media(pointer:coarse)]:w-11" aria-label="Cancelar"><X className="h-4 w-4" /></button>
    </div>
    <div className={`mt-2 grid grid-cols-1 items-center gap-2 ${showList ? '[@container(min-width:348px)]:grid-cols-2 [@container(min-width:700px)]:grid-cols-4' : '[@container(min-width:514px)]:grid-cols-3'}`}>
      {showList && <TaskSelectPicker searchable disabled={locked} value={list?.id || ''} options={listOptions} onChange={listId => update({ listId })} label="Lista de la tarea" placeholder="Selecciona una lista" className="!py-1 !text-xs" />}
      <TaskUserCombobox compact disabled={locked} users={users} value={ownerId} onChange={ownerId => update({ ownerId })} />
      <TaskPriorityPicker compact disabled={locked} value={priority} onChange={priority => update({ priority })} />
      <OperationalDatePicker mode="date" disabled={locked} label="Fecha de entrega" value={dueDate} onDraftStateChange={dateFields.track('due')} onChange={dueDate => update({ dueDate })} />
    </div>
    {!list && <p className="mt-2 text-xs font-medium text-amber-700">Elige dónde guardar la tarea.</p>}
    {list && !targetStatus && <p className="mt-2 text-xs font-medium text-amber-700">La lista no tiene un estado equivalente.</p>}
    {error && <p role="alert" className="mt-2 text-xs font-medium text-rose-700">{error}</p>}
    <div className="mt-2 flex flex-wrap items-center justify-between gap-1.5">
      <button type="button" aria-label="Abrir formulario completo" title="Abrir formulario completo" disabled={locked} onClick={() => {
        if (!dateFields.validate()) return
        const snapshot = draft()
        close(false)
        onMore(targetStatus?.id, snapshot)
      }} className="flex min-h-10 items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-slate-600 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:opacity-50 [@media(pointer:coarse)]:min-h-11"><Expand className="h-3.5 w-3.5" />Detalles</button>
      <button type="button" aria-label={creationUncertain ? 'Reintentar creación' : 'Crear'} disabled={!title.trim() || !ownerId || !list || !targetStatus || saving || !dateFields.valid} onClick={() => void create()} className="ml-auto inline-flex min-h-10 items-center gap-1.5 rounded-lg bg-emerald-600 px-3 text-xs font-semibold text-white hover:bg-emerald-700 focus-visible:ring-2 focus-visible:ring-emerald-400 disabled:cursor-not-allowed disabled:opacity-50 [@media(pointer:coarse)]:min-h-11">
        {saving ? <Loader2 className="h-4 w-4 animate-spin" /> : <Check className="h-4 w-4" />}{creationUncertain ? 'Reintentar creación' : 'Crear'}
        {!creationUncertain && <kbd aria-hidden="true" className="rounded border border-white/25 px-1 text-[10px] [@media(pointer:coarse)]:hidden">↵</kbd>}
      </button>
    </div>
    <TaskParticipantGrantConfirmDialog open={grantPrompt.length > 0} affectedUserIDs={grantPrompt} users={users} busy={saving} onClose={() => setGrantPrompt([])} onConfirm={() => { setGrantPrompt([]); void create(true) }} />
  </div>
}
