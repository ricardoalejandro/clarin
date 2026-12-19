'use client'

import { useCallback, useEffect, useMemo, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { createPortal } from 'react-dom'
import {
  DndContext,
  DragOverlay,
  KeyboardSensor,
  MeasuringStrategy,
  MouseSensor,
  TouchSensor,
  closestCenter,
  getFirstCollision,
  pointerWithin,
  rectIntersection,
  useDroppable,
  useSensor,
  useSensors,
  type CollisionDetection,
  type DragCancelEvent,
  type DragEndEvent,
  type DragMoveEvent,
  type DragOverEvent,
  type DragStartEvent,
} from '@dnd-kit/core'
import {
  SortableContext,
  defaultAnimateLayoutChanges,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
  type AnimateLayoutChanges,
} from '@dnd-kit/sortable'
import { CSS } from '@dnd-kit/utilities'
import {
  CalendarDays,
  Check,
  ChevronLeft,
  GripVertical,
  ListChecks,
  Loader2,
  MessageCircle,
  MoreHorizontal,
  Paperclip,
  Pencil,
  Plus,
  RotateCcw,
  Star,
  Trash2,
  X,
} from 'lucide-react'
import { apiPost } from '@/lib/api'
import { markTaskCreateUncertain, retainTaskCreateOperation, type TaskCreateOperation } from './taskCreateOperation'
import { useKanbanPan } from '@/lib/useKanbanPan'
import {
  TASK_PRIORITY_CONFIG,
  Task,
  TaskFolder,
  TaskList,
  TaskMoveResponse,
  TaskPriority,
  TaskSort,
  TaskWorkflowStatus,
} from '@/types/task'
import TaskUserCombobox from './TaskUserCombobox'
import type { TaskAccountUser } from './TaskEditorModal'
import { TaskListPicker } from './TaskSelectPicker'
import { cardClickSelectsTask, selectionAfterToggle, selectionForDrag, touchHoldSelectsTask, uniqueBulkItems } from './taskBoardSelection'
import OperationalDragOverlay from '@/components/drag-interaction/OperationalDragOverlay'
import {
  measureTaskNavigationTargets,
  pointerFromTaskDragActivator,
  resolveTaskDropTarget,
  sameTaskDropTarget,
  taskDropAutoScrollDelta,
  type TaskDropPoint,
  type TaskExternalDropTarget,
} from './taskDropTargets'
import { TASK_OVERLAY_LAYERS } from './taskOverlayLayers'
import { taskLocationLabel } from './taskBreadcrumbVisibility'
import { taskWorkspaceMenuPosition } from './taskInteractionVisuals'
import OperationalDatePicker from '../operational-date/OperationalDatePicker'
import { useOperationalDateFields } from '../operational-date/useOperationalDateFields'
import { taskDueDateOnlyValue } from './TaskDateRangePicker'
import type { TaskHierarchyCounts } from './taskHierarchyCounts'
import { allTasksCanBeAdministered, canAdministerTask, canEditTask } from './taskPermissionActions'
import { resolveTaskIdentityColor, taskIdentityTint } from './taskIdentityColor'
import { MANUAL_SORT, sortedTasks } from './taskSorting'
import { TaskPriorityIndicator } from './TaskSemanticIndicators'
import TaskCompletionButton from './TaskCompletionButton'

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

interface Props {
  sort?: TaskSort
  tasks: Task[]
  statuses: TaskWorkflowStatus[]
  allStatuses: TaskWorkflowStatus[]
  lists: TaskList[]
  allLists?: TaskList[]
  folders?: TaskFolder[]
  users: TaskAccountUser[]
  currentUserId: string
  defaultListId?: string
  showListName?: boolean
  collapsedStatusIds: string[]
  onCollapsedStatusIdsChange: (ids: string[]) => void
  onTasksChange: Dispatch<SetStateAction<Task[]>>
  onCanonicalTask: (task: Task, action?: string) => boolean
  onCanonicalTasks: (tasks: Task[], action?: string) => Task[]
  onHierarchyCounts?: (counts?: TaskHierarchyCounts | null, operationID?: string) => boolean | void
  onOperation: (operationId: string, active: boolean) => void
  onTaskCreated: (task: Task, operationId: string, hierarchyCounts?: TaskHierarchyCounts) => void
  recentlyCreatedTaskId?: string
  activeTaskId?: string
  onDragStateChange: (active: boolean) => void
  onExternalDropTargetChange?: (target: TaskExternalDropTarget | null) => void
  onOpen: (task: Task, trigger?: HTMLElement | null) => void
  onEdit: (task: Task) => void
  onCreateSubtask: (task: Task) => void
  onCreateFull: (statusId?: string, draft?: TaskInlineDraft) => void
  onConfigureStatuses: () => void
  onStar: (task: Task) => void | Promise<void>
  onQuickUpdate: (task: Task, body: Record<string, unknown>) => Promise<Task | undefined>
  onRefresh: () => void | Promise<void>
  onError: (message: string) => void
  canCreate?: boolean
  canManageStructure?: boolean
}

type ColumnOrders = Record<string, string[]>

const dueFormatter = new Intl.DateTimeFormat('es', { day: 'numeric', month: 'short' })
const animateTaskLayoutChanges: AnimateLayoutChanges = args => args.previousItems !== args.items
  ? false
  : defaultAnimateLayoutChanges(args)

function isSyntheticStatus(status: TaskWorkflowStatus) {
  return status.id.startsWith('category:')
}

function taskBelongsToColumn(task: Task, status: TaskWorkflowStatus) {
  return isSyntheticStatus(status)
    ? task.status_detail?.category === status.category
    : task.status_id === status.id
}

function resolvedStatus(task: Task, boardStatus: TaskWorkflowStatus, allStatuses: TaskWorkflowStatus[]) {
  if (!isSyntheticStatus(boardStatus)) return allStatuses.find(status => status.id === boardStatus.id) || boardStatus
  if (task.status_detail?.category === boardStatus.category) {
    return allStatuses.find(status => status.id === task.status_id) || task.status_detail
  }
  return allStatuses.find(status => status.workflow_id === task.status_detail?.workflow_id && status.category === boardStatus.category)
}

function resolvedCreateStatus(boardStatus: TaskWorkflowStatus, list: TaskList | undefined, allStatuses: TaskWorkflowStatus[]) {
  if (!isSyntheticStatus(boardStatus)) return allStatuses.find(status => status.id === boardStatus.id) || boardStatus
  if (!list?.workflow_id) return undefined
  return allStatuses.find(status => status.workflow_id === list.workflow_id && status.category === boardStatus.category)
}

function initialOrders(tasks: Task[], statuses: TaskWorkflowStatus[], lists: TaskList[], groupByList: boolean, sort: TaskSort): ColumnOrders {
  const listRanks = new Map(lists.map((list, index) => [list.id, index]))
  const sorted = sort.sort_by !== 'manual' ? sortedTasks(tasks, sort) : [...tasks].sort((a, b) => {
    if (groupByList) {
      const rankDelta = (listRanks.get(a.list_id || '') ?? Number.MAX_SAFE_INTEGER) - (listRanks.get(b.list_id || '') ?? Number.MAX_SAFE_INTEGER)
      if (rankDelta) return rankDelta
      const listDelta = (a.list_id || '').localeCompare(b.list_id || '')
      if (listDelta) return listDelta
    }
    return (a.sort_order || 0) - (b.sort_order || 0) || a.created_at.localeCompare(b.created_at) || a.id.localeCompare(b.id)
  })
  return Object.fromEntries(statuses.map(status => [status.id, sorted.filter(task => taskBelongsToColumn(task, status)).map(task => task.id)]))
}

function findColumn(orders: ColumnOrders, taskId: string) {
  return Object.keys(orders).find(columnId => orders[columnId]?.includes(taskId))
}

function sameOrder(left: string[] | undefined, right: string[] | undefined) {
  if (left === right) return true
  if (!left || !right || left.length !== right.length) return false
  return left.every((id, index) => id === right[index])
}

function isBelowTarget(event: DragOverEvent | DragEndEvent) {
  // The sortable keyboard coordinate getter already advances `over` to the
  // intended insertion anchor. Treating a positive keyboard delta as "below"
  // applies that movement a second time and skips one card per key press.
  if (event.activatorEvent.type === 'keydown') return false
  return Boolean(event.active.rect.current.translated && event.active.rect.current.translated.top > event.over!.rect.top + event.over!.rect.height / 2)
}

function insertTaskInColumn({
  orders,
  activeId,
  destination,
  overId,
  below,
  groupByList,
  tasksById,
  lists,
}: {
  orders: ColumnOrders
  activeId: string
  destination: string
  overId?: string
  below: boolean
  groupByList: boolean
  tasksById: Map<string, Task>
  lists: TaskList[]
}) {
  const source = findColumn(orders, activeId)
  const task = tasksById.get(activeId)
  if (!source || !task || !orders[destination]) return orders

  const sourceItems = orders[source].filter(id => id !== activeId)
  const destinationItems = (source === destination ? sourceItems : orders[destination]).filter(id => id !== activeId)
  const overIndex = overId && overId !== activeId ? destinationItems.indexOf(overId) : -1
  let destinationIndex = destinationItems.length

  if (groupByList) {
    const overTask = overId ? tasksById.get(overId) : undefined
    if (overIndex >= 0 && overTask?.list_id === task.list_id) {
      destinationIndex = overIndex + (below ? 1 : 0)
    } else {
      const sameListIndexes = destinationItems.flatMap((id, index) => tasksById.get(id)?.list_id === task.list_id ? [index] : [])
      if (sameListIndexes.length) {
        destinationIndex = sameListIndexes[sameListIndexes.length - 1] + 1
      } else {
        const taskListRank = lists.findIndex(list => list.id === task.list_id)
        const nextListIndex = destinationItems.findIndex(id => {
          const candidateListRank = lists.findIndex(list => list.id === tasksById.get(id)?.list_id)
          return candidateListRank >= 0 && (taskListRank < 0 || candidateListRank > taskListRank)
        })
        if (nextListIndex >= 0) destinationIndex = nextListIndex
      }
    }
  } else if (overIndex >= 0) {
    destinationIndex = overIndex + (below ? 1 : 0)
  }

  const nextDestination = [...destinationItems]
  nextDestination.splice(destinationIndex, 0, activeId)
  if (source === destination && sameOrder(orders[source], nextDestination)) return orders

  return {
    ...orders,
    [source]: sourceItems,
    [destination]: nextDestination,
  }
}

function updateTaskStatus(task: Task, status: TaskWorkflowStatus): Task {
  return {
    ...task,
    status_id: status.id,
    status_detail: status,
    status: status.category === 'done' ? 'completed' : status.category === 'cancelled' ? 'cancelled' : 'pending',
    progress: status.category === 'done' ? 100 : task.status_detail?.category === 'done' && task.progress === 100 ? 0 : task.progress,
  }
}

function materializeMove(tasks: Task[], activeTaskId: string, activeStatus: TaskWorkflowStatus, beforeTaskId: string | null) {
  const active = tasks.find(task => task.id === activeTaskId)
  if (!active) return tasks
  const canonical = tasks
    .filter(task => task.id !== activeTaskId && task.list_id === active.list_id && task.parent_task_id === active.parent_task_id)
    .sort((a, b) => (a.sort_order || 0) - (b.sort_order || 0) || a.id.localeCompare(b.id))
  let insertAt = canonical.length
  if (beforeTaskId) {
    const index = canonical.findIndex(task => task.id === beforeTaskId)
    if (index >= 0) insertAt = index
  } else {
    const lastTarget = canonical.reduce((last, task, index) => task.status_detail?.workflow_id === activeStatus.workflow_id && task.status_detail?.category === activeStatus.category ? index : last, -1)
    if (lastTarget >= 0) insertAt = lastTarget + 1
  }
  const previous = insertAt > 0 ? canonical[insertAt - 1]?.sort_order : undefined
  const following = insertAt < canonical.length ? canonical[insertAt]?.sort_order : undefined
  const sortOrder = previous === undefined && following === undefined ? 1024
    : previous === undefined ? (following || 1024) / 2
      : following === undefined ? previous + 1024
        : previous + (following - previous) / 2
  return tasks.map(task => task.id === activeTaskId ? { ...updateTaskStatus(task, activeStatus), sort_order: sortOrder } : task)
}

function applyCanonicalOrder(tasks: Task[], response: TaskMoveResponse) {
  const canonicalTask = response.task
  const positions = new Map((response.order?.task_ids || []).map((id, index) => [id, (index + 1) * 1024]))
  return tasks.map(task => {
    const next = task.id === canonicalTask.id ? canonicalTask : task
    const sortOrder = positions.get(task.id)
    return sortOrder === undefined ? next : { ...next, sort_order: sortOrder }
  })
}

function stopControlStart(event: React.SyntheticEvent) {
  event.stopPropagation()
}

function TaskBoardCard({
  task,
  columnId,
  showListName,
  suppressOpen,
  onOpen,
  onEdit,
  onCreateSubtask,
  onStar,
  onComplete,
  statuses,
  highlighted,
  active,
  selected,
  selectionMode,
  onSelect,
}: {
  task: Task
  columnId: string
  showListName?: boolean
  suppressOpen: () => boolean
  onOpen: (trigger?: HTMLElement | null) => void
  onEdit: () => void
  onCreateSubtask: () => void
  onStar: () => void
  onComplete?: (status: TaskWorkflowStatus) => void
  statuses: TaskWorkflowStatus[]
  highlighted?: boolean
  active?: boolean
  selected?: boolean
  selectionMode: boolean
  onSelect: (shift: boolean) => void
}) {
  const editable = canEditTask(task)
  const touchHoldTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const touchOriginRef = useRef<TaskDropPoint | null>(null)
  const touchSelectedRef = useRef(false)
  const sortableData = useMemo(() => ({ type: 'task', columnId, listId: task.list_id }), [columnId, task.list_id])
  const { attributes, listeners, setNodeRef, setActivatorNodeRef, transform, transition, isDragging } = useSortable({
    id: task.id,
    data: sortableData,
    animateLayoutChanges: animateTaskLayoutChanges,
    disabled: !editable,
  })
  const overdue = Boolean(task.due_at && new Date(task.due_at) < new Date() && !['done', 'cancelled'].includes(task.status_detail?.category || ''))
  const done = task.status_detail?.category === 'done'
	const identityColor = task.resolved_color || resolveTaskIdentityColor(task.color).color
  const cancelTouchHold = () => {
    if (touchHoldTimerRef.current) clearTimeout(touchHoldTimerRef.current)
    touchHoldTimerRef.current = null
    touchOriginRef.current = null
  }
  useEffect(() => cancelTouchHold, [])

  return <article
    ref={setNodeRef}
    data-task-id={task.id}
    data-task-board-card={task.id}
    data-task-column-id={columnId}
    data-task-active={active || undefined}
    aria-current={active ? 'true' : undefined}
    onTouchStartCapture={event => {
      const touch = event.touches[0]
      if (!editable || !touch || selected) return
      touchOriginRef.current = { x: touch.clientX, y: touch.clientY }
      touchHoldTimerRef.current = setTimeout(() => {
        if (!touchHoldSelectsTask(Boolean(selected), 0)) return
        touchSelectedRef.current = true
        onSelect(false)
        touchHoldTimerRef.current = null
      }, 320)
    }}
    onTouchMoveCapture={event => {
      const touch = event.touches[0]
      const origin = touchOriginRef.current
      if (touch && origin && Math.hypot(touch.clientX - origin.x, touch.clientY - origin.y) > 8) cancelTouchHold()
    }}
    onTouchEndCapture={cancelTouchHold}
    onTouchCancelCapture={cancelTouchHold}
    onClick={event => {
      if (touchSelectedRef.current) {
        touchSelectedRef.current = false
        event.preventDefault()
        return
      }
      if (editable && cardClickSelectsTask(event)) {
        event.preventDefault()
        onSelect(event.shiftKey)
        return
      }
      if (!suppressOpen()) onOpen(event.currentTarget.querySelector<HTMLElement>('[data-task-board-title]'))
    }}
		className={`group relative cursor-pointer touch-manipulation select-none overflow-hidden rounded-xl border p-3 text-left shadow-sm outline-none transition focus-visible:ring-2 focus-visible:ring-emerald-500 ${isDragging ? 'opacity-20' : 'hover:-translate-y-0.5 hover:border-slate-300 hover:shadow-md'} ${selected ? 'border-emerald-400 ring-2 ring-emerald-100' : highlighted ? 'animate-[task-created-pulse_1.6s_ease-out] border-emerald-400 ring-4 ring-emerald-100' : overdue ? 'border-rose-200' : 'border-slate-200'}`}
		style={{ transform: CSS.Transform.toString(transform), transition, backgroundColor: selected ? taskIdentityTint(identityColor, .12) : taskIdentityTint(identityColor, .045) }}
  >
		<span className="absolute inset-y-0 left-0 w-1" style={{ backgroundColor: identityColor }} aria-hidden />
    {active && <span data-task-active-indicator aria-hidden="true" className="absolute inset-y-3 right-0 w-1 rounded-l-full bg-slate-500" />}
    <div className="flex items-start gap-2">
      <TaskCompletionButton
        compact
        task={task}
        statuses={statuses}
        disabled={!editable || !onComplete}
        onChange={statusID => {
          const target = statuses.find(item => item.id === statusID)
          if (target) onComplete?.(target)
        }}
        className="mt-0.5"
      />
      <h4 className={`min-w-0 flex-1 text-sm font-semibold leading-5 ${done ? 'text-slate-400 line-through' : 'text-slate-800'}`}><button type="button" data-task-board-title onPointerDown={stopControlStart} onMouseDown={stopControlStart} onTouchStart={stopControlStart} onClick={event => { event.stopPropagation(); if (!suppressOpen()) onOpen(event.currentTarget) }} aria-label={`Abrir tarea ${task.title}`} className="w-full rounded-sm text-left outline-none focus-visible:ring-2 focus-visible:ring-emerald-500">{task.title}</button></h4>
      <button ref={setActivatorNodeRef} type="button" {...attributes} {...listeners} disabled={!editable} onClick={event => event.stopPropagation()} aria-label={editable ? `Arrastrar ${task.title}` : `${task.title}: solo lectura`} title={editable ? 'Arrastrar tarea' : 'No tienes permiso para mover esta tarea'} className="mt-[-3px] flex h-7 w-6 shrink-0 cursor-grab items-center justify-center rounded-lg text-slate-300 outline-none transition hover:bg-slate-100 hover:text-slate-600 focus:ring-2 focus:ring-emerald-400 active:cursor-grabbing disabled:cursor-default disabled:opacity-25"><GripVertical className="h-4 w-4" /></button>
    </div>

    {showListName && <p className="ml-7 mt-1 truncate text-[10px] font-medium text-slate-400">{taskLocationLabel(task)}</p>}

    <div className="ml-7 mt-2.5 flex min-w-0 flex-wrap items-center gap-1.5 text-[10px]">
      <TaskPriorityIndicator priority={task.priority} />
      {task.due_at && <span className={`inline-flex items-center gap-1 rounded-md bg-slate-50 px-1.5 py-1 font-medium ${overdue ? 'bg-rose-50 text-rose-600' : 'text-slate-500'}`}><CalendarDays className="h-3 w-3" />{dueFormatter.format(new Date(task.due_at))}</span>}
      {Boolean(task.subtask_count) && <span className={`inline-flex items-center gap-1 rounded-md bg-slate-50 px-1.5 py-1 ${task.subtask_done === task.subtask_count ? 'text-emerald-600' : 'text-slate-400'}`}><ListChecks className="h-3 w-3" />{task.subtask_done}/{task.subtask_count}</span>}
      {Boolean(task.comment_count) && <span className="inline-flex items-center gap-1 text-slate-400"><MessageCircle className="h-3 w-3" />{task.comment_count}</span>}
      {Boolean(task.attachment_count) && <span className="inline-flex items-center gap-1 text-slate-400"><Paperclip className="h-3 w-3" />{task.attachment_count}</span>}
      <span className="ml-auto flex h-6 min-w-6 items-center justify-center rounded-full bg-slate-100 px-1.5 font-bold text-slate-500" title={task.assigned_to_name || 'Sin responsable'}>{(task.assigned_to_name || '?').slice(0, 2).toUpperCase()}</span>
    </div>

    {editable && <div className={`absolute right-9 top-2 flex items-center gap-0.5 rounded-lg border border-slate-200 bg-white p-0.5 shadow-lg transition ${selectionMode ? 'pointer-events-auto translate-y-0 opacity-100' : 'pointer-events-none -translate-y-1 opacity-0 group-hover:pointer-events-auto group-hover:translate-y-0 group-hover:opacity-100 group-focus-within:pointer-events-auto group-focus-within:translate-y-0 group-focus-within:opacity-100 [@media(pointer:coarse)]:pointer-events-auto [@media(pointer:coarse)]:translate-y-0 [@media(pointer:coarse)]:opacity-100'}`}>
      <button type="button" role="checkbox" aria-checked={selected} aria-label={`${selected ? 'Quitar' : 'Seleccionar'} ${task.title}`} onPointerDown={stopControlStart} onMouseDown={stopControlStart} onTouchStart={stopControlStart} onClick={event => { event.stopPropagation(); onSelect(event.shiftKey) }} title={selected ? 'Quitar de la selección' : 'Seleccionar tarea'} className={`rounded-md p-1.5 transition ${selected ? 'bg-emerald-600 text-white' : 'text-slate-400 hover:bg-emerald-50 hover:text-emerald-700'}`}><Check className="h-3.5 w-3.5" /></button>
      {!selectionMode && <>
      <button type="button" onPointerDown={stopControlStart} onMouseDown={stopControlStart} onTouchStart={stopControlStart} onClick={event => { event.stopPropagation(); onCreateSubtask() }} title="Crear subtarea" className="rounded-md p-1.5 text-slate-400 hover:bg-emerald-50 hover:text-emerald-700"><Plus className="h-3.5 w-3.5" /></button>
      <button type="button" onPointerDown={stopControlStart} onMouseDown={stopControlStart} onTouchStart={stopControlStart} onClick={event => { event.stopPropagation(); onEdit() }} title="Editar tarea" className="rounded-md p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700"><Pencil className="h-3.5 w-3.5" /></button>
      <button type="button" onPointerDown={stopControlStart} onMouseDown={stopControlStart} onTouchStart={stopControlStart} onClick={event => { event.stopPropagation(); onStar() }} title={task.starred ? 'Quitar de favoritas' : 'Añadir a favoritas'} className={`rounded-md p-1.5 hover:bg-amber-50 ${task.starred ? 'text-amber-500' : 'text-slate-400 hover:text-amber-500'}`}><Star className={`h-3.5 w-3.5 ${task.starred ? 'fill-current' : ''}`} /></button>
      </>}
    </div>}
  </article>
}

function InlineCreate({
  status,
  allStatuses,
  lists,
  defaultListId,
  users,
  currentUserId,
  onCreated,
  onOperation,
  onMore,
}: {
  status: TaskWorkflowStatus
  allStatuses: TaskWorkflowStatus[]
  lists: TaskList[]
  defaultListId?: string
  users: TaskAccountUser[]
  currentUserId: string
  onCreated: (task: Task, operationId: string, hierarchyCounts?: TaskHierarchyCounts) => void
  onOperation: (operationId: string, active: boolean) => void
  onMore: (statusId?: string, draft?: TaskInlineDraft) => void
}) {
  const [open, setOpen] = useState(false)
  const dateFields = useOperationalDateFields()
  const [listId, setListId] = useState(defaultListId || (lists.length === 1 ? lists[0].id : ''))
  const [title, setTitle] = useState('')
  const [ownerId, setOwnerId] = useState(currentUserId || users[0]?.id || '')
  const [dueDate, setDueDate] = useState('')
  const [priority, setPriority] = useState<TaskPriority>('medium')
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [creationUncertain, setCreationUncertain] = useState(false)
  const createOperationRef = useRef<TaskCreateOperation | null>(null)
  const savingRef = useRef(false)
  const list = lists.find(item => item.id === listId)
  const targetStatus = resolvedCreateStatus(status, list, allStatuses)

  useEffect(() => {
    if (!ownerId && (currentUserId || users[0]?.id)) setOwnerId(currentUserId || users[0].id)
  }, [currentUserId, ownerId, users])
  useEffect(() => {
    if (lists.some(item => item.id === listId)) return
    setListId(lists.find(item => item.id === defaultListId)?.id || (lists.length === 1 ? lists[0].id : ''))
  }, [defaultListId, listId, lists])

  const draft = (): TaskInlineDraft | undefined => {
    if (!list || !targetStatus) return undefined
    const latestDate = dateFields.value('due', dueDate)
    const dueAt = taskDueDateOnlyValue(latestDate)
    return {
      title: title.trim(), listId: list.id, statusId: targetStatus.id, ownerId, dueDate: latestDate, priority,
      dueAt, isAllDay: Boolean(dueAt),
    }
  }

  const close = () => {
    if (savingRef.current) return
    setOpen(false)
    if (createOperationRef.current?.uncertain) return
    createOperationRef.current = null
    dateFields.reset()
    setTitle(''); setDueDate(''); setPriority('medium'); setError('')
  }
  const create = async () => {
    if (!title.trim() || !ownerId || !list || !targetStatus || savingRef.current) return
    if (!dateFields.validate()) return
    savingRef.current = true
    setSaving(true)
    setError('')
    const dueAt = taskDueDateOnlyValue(dateFields.value('due', dueDate))
    createOperationRef.current = retainTaskCreateOperation(createOperationRef.current, {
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
    const operationId = createOperationRef.current.operationID
    onOperation(operationId, true)
    const result = await apiPost<{ task: Task; operation_id?: string; hierarchy_counts?: TaskHierarchyCounts }>('/api/tasks', {
      ...createOperationRef.current.payload,
      operation_id: operationId,
    })
    if (!result.success || !result.data?.task) {
      if (!result.status || result.status >= 500 || result.status === 408) {
        createOperationRef.current = markTaskCreateUncertain(createOperationRef.current)
        setCreationUncertain(true)
        setError('No recibimos confirmación. Reintenta para recuperar la misma tarea sin duplicarla.')
      } else setError(result.error || 'No se pudo crear la tarea')
      savingRef.current = false
      setSaving(false)
      onOperation(operationId, false)
      return
    }
    onCreated(result.data.task, result.data.operation_id || operationId, result.data.hierarchy_counts)
    createOperationRef.current = null
    setCreationUncertain(false)
    savingRef.current = false
    setSaving(false)
    onOperation(operationId, false)
    close()
  }

  if (!open) return <button type="button" onClick={() => setOpen(true)} className="flex w-full items-center gap-2 rounded-xl px-2.5 py-2 text-xs font-semibold text-slate-500 transition hover:bg-white hover:text-emerald-700"><Plus className="h-3.5 w-3.5" />Agregar tarea</button>

  return <div className="rounded-xl border border-emerald-300 bg-white p-2.5 shadow-lg shadow-emerald-950/5">
    <input autoFocus disabled={saving || creationUncertain} value={title} onChange={event => setTitle(event.target.value)} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); void create() } if (event.key === 'Escape') { event.preventDefault(); close() } }} placeholder="Nombre de la tarea…" className="w-full bg-transparent text-sm font-semibold text-slate-800 outline-none placeholder:text-slate-300" />
    {lists.length > 1 && <select disabled={saving || creationUncertain} value={listId} onChange={event => setListId(event.target.value)} aria-label="Lista de la tarea" className="mt-2 w-full rounded-lg border border-slate-200 bg-white px-2 py-2 text-[11px] font-semibold text-slate-600 outline-none focus:border-emerald-400"><option value="">Selecciona una lista…</option>{lists.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}</select>}
    {!list && <p className="mt-2 rounded-lg bg-amber-50 px-2 py-1.5 text-[10px] font-medium text-amber-700">Selecciona una lista para crear desde el tablero.</p>}
    {list && !targetStatus && <p className="mt-2 rounded-lg bg-amber-50 px-2 py-1.5 text-[10px] font-medium text-amber-700">La lista no tiene un estado equivalente.</p>}
    <div className="mt-2 grid grid-cols-2 gap-1.5">
      <TaskUserCombobox disabled={saving || creationUncertain} users={users} value={ownerId} onChange={setOwnerId} className="min-h-9 !rounded-lg !px-2 !py-1 text-xs" />
      <OperationalDatePicker mode="date" compact disabled={saving || creationUncertain} label="Fecha de entrega" value={dueDate} onDraftStateChange={dateFields.track('due')} onChange={setDueDate} />
      <select disabled={saving || creationUncertain} value={priority} onChange={event => setPriority(event.target.value as TaskPriority)} aria-label="Prioridad" className="rounded-lg border border-slate-200 px-2 py-2 text-[11px] font-medium text-slate-600 outline-none focus:border-emerald-400">{(Object.keys(TASK_PRIORITY_CONFIG) as TaskPriority[]).map(value => <option key={value} value={value}>{TASK_PRIORITY_CONFIG[value].label}</option>)}</select>
      <button type="button" disabled={saving || creationUncertain} onClick={() => { if (!dateFields.validate()) return; const snapshot = draft(); const selectedStatusId = targetStatus?.id; close(); onMore(selectedStatusId, snapshot) }} className="rounded-lg border border-slate-200 px-2 py-2 text-[11px] font-semibold text-slate-500 hover:bg-slate-50">Abrir formulario completo</button>
    </div>
    {error && <p className="mt-2 text-[10px] font-medium text-rose-600">{error}</p>}
    <div className="mt-2 flex items-center justify-between"><span className="text-[9px] text-slate-400">Enter para guardar · Esc para cancelar</span><div className="flex gap-1"><button type="button" disabled={saving} onClick={close} className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100" aria-label="Cancelar"><X className="h-3.5 w-3.5" /></button><button type="button" disabled={!title.trim() || !ownerId || !list || !targetStatus || saving} onClick={() => void create()} className="inline-flex items-center gap-1 rounded-lg bg-emerald-600 px-2.5 py-1.5 text-[11px] font-bold text-white disabled:cursor-not-allowed disabled:opacity-40">{saving ? <Loader2 className="h-3 w-3 animate-spin" /> : <Check className="h-3 w-3" />}{creationUncertain ? 'Reintentar creación' : 'Crear'}</button></div></div>
  </div>
}

function BoardColumn({
  status,
  taskIds,
  tasksById,
  allStatuses,
  users,
  currentUserId,
  lists,
  defaultListId,
  collapsed,
  temporarilyExpanded,
  activeTask,
  showListName,
  suppressOpen,
  onCollapse,
  onConfigureStatuses,
  onTaskCreated,
  onCreateFull,
  onOpen,
  onEdit,
  onCreateSubtask,
  onStar,
  onComplete,
  onOperation,
  recentlyCreatedTaskId,
  activeTaskId,
  selectedTaskIds,
  onSelectTask,
  allowReorder,
  canCreate,
  canManageStructure,
}: {
  status: TaskWorkflowStatus
  taskIds: string[]
  tasksById: Map<string, Task>
  allStatuses: TaskWorkflowStatus[]
  users: TaskAccountUser[]
  currentUserId: string
  lists: TaskList[]
  defaultListId?: string
  collapsed: boolean
  temporarilyExpanded: boolean
  activeTask?: Task
  showListName?: boolean
  suppressOpen: () => boolean
  onCollapse: () => void
  onConfigureStatuses: () => void
  onTaskCreated: (task: Task, operationId: string, hierarchyCounts?: TaskHierarchyCounts) => void
  onCreateFull: (statusId?: string, draft?: TaskInlineDraft) => void
  onOpen: (task: Task, trigger?: HTMLElement | null) => void
  onEdit: (task: Task) => void
  onCreateSubtask: (task: Task) => void
  onStar: (task: Task) => void
  onComplete: (task: Task, status: TaskWorkflowStatus) => void
  onOperation: (operationId: string, active: boolean) => void
  recentlyCreatedTaskId?: string
  activeTaskId?: string
  selectedTaskIds: Set<string>
  allowReorder: boolean
  onSelectTask: (taskID: string, shift: boolean, orderedIDs: string[]) => void
  canCreate: boolean
  canManageStructure: boolean
}) {
  const expanded = !collapsed || temporarilyExpanded
  const defaultList = lists.find(item => item.id === defaultListId)
  const canReceive = !activeTask || (canEditTask(activeTask) && Boolean(resolvedStatus(activeTask, status, allStatuses)))
  const droppableData = useMemo(() => ({ type: 'column', columnId: status.id }), [status.id])
  const { setNodeRef, isOver } = useDroppable({ id: `column:${status.id}`, data: droppableData, disabled: !canReceive })
  const [menuOpen, setMenuOpen] = useState(false)
  const [menuPosition, setMenuPosition] = useState({ left: 0, top: 0 })
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const statusColor = status.color || '#64748b'

  const closeMenu = useCallback((restoreFocus = true) => {
    setMenuOpen(false)
    if (restoreFocus) window.requestAnimationFrame(() => menuButtonRef.current?.focus({ preventScroll: true }))
  }, [])
  const positionMenu = useCallback(() => {
    const anchor = menuButtonRef.current?.getBoundingClientRect()
    if (!anchor) return
    const menu = menuRef.current?.getBoundingClientRect()
    setMenuPosition(taskWorkspaceMenuPosition(
      { left: anchor.left, top: anchor.top, width: anchor.width, height: anchor.height },
      { width: menu?.width || 192, height: menu?.height || 96 },
      { width: window.innerWidth, height: window.innerHeight },
    ))
  }, [])
  useEffect(() => {
    if (!menuOpen) return
    const frame = window.requestAnimationFrame(() => {
      positionMenu()
      menuRef.current?.querySelector<HTMLElement>('[role="menuitem"]')?.focus({ preventScroll: true })
    })
    const outside = (event: PointerEvent) => {
      const target = event.target as Node
      if (menuRef.current?.contains(target) || menuButtonRef.current?.contains(target)) return
      closeMenu(false)
    }
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      closeMenu()
    }
    window.addEventListener('resize', positionMenu, { passive: true })
    window.addEventListener('scroll', positionMenu, true)
    document.addEventListener('pointerdown', outside)
    document.addEventListener('keydown', escape)
    return () => {
      window.cancelAnimationFrame(frame)
      window.removeEventListener('resize', positionMenu)
      window.removeEventListener('scroll', positionMenu, true)
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('keydown', escape)
    }
  }, [closeMenu, menuOpen, positionMenu])

  if (!expanded) return <section ref={setNodeRef} data-task-column-id={status.id} data-task-column-collapsed="true" className={`flex h-full w-12 shrink-0 flex-col items-center overflow-hidden rounded-2xl border bg-white shadow-sm transition ${isOver && canReceive ? 'border-emerald-400 ring-2 ring-emerald-200' : 'border-slate-200'}`}>
    <button type="button" onClick={onCollapse} className="flex h-full w-full flex-col items-center gap-3 py-3 text-slate-500 hover:bg-slate-50" title={`Expandir ${status.name}`}>
      <ChevronLeft className="h-4 w-4 rotate-180" />
      <span className="flex h-6 min-w-6 items-center justify-center rounded-full bg-slate-100 px-1 text-[10px] font-bold">{taskIds.length}</span>
      <span className="[writing-mode:vertical-rl] text-[10px] font-bold uppercase tracking-[.14em]">{status.name}</span>
    </button>
  </section>

  return <section ref={setNodeRef} data-task-column-id={status.id} data-task-column-collapsed="false" className={`flex h-full min-h-[360px] w-[300px] shrink-0 items-start rounded-2xl transition ${isOver && canReceive ? 'bg-emerald-50/50 ring-2 ring-inset ring-emerald-300' : ''}`}>
    <div data-task-column-surface className={`flex max-h-full w-full flex-col overflow-hidden rounded-2xl border shadow-sm transition ${isOver && canReceive ? 'border-emerald-400 shadow-emerald-100' : 'border-slate-200'}`} style={{ background: `color-mix(in srgb, ${statusColor} 6%, #f8fafc)` }}>
    <header className="relative flex shrink-0 items-center gap-2 border-b border-white/80 bg-white/85 px-3 py-2.5 backdrop-blur">
      <span className="h-2.5 w-2.5 shrink-0 rounded-full ring-4 ring-slate-100" style={{ backgroundColor: statusColor }} />
      <h3 className="min-w-0 truncate text-xs font-black uppercase tracking-[.08em] text-slate-700">{status.name}</h3>
      <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-bold tabular-nums text-slate-500">{taskIds.length}</span>
      <div className="ml-auto flex items-center gap-0.5">
        {canCreate && <button type="button" onClick={() => onCreateFull(resolvedCreateStatus(status, defaultList, allStatuses)?.id)} title="Crear tarea con todos los campos" className="rounded-lg p-1.5 text-slate-400 hover:bg-emerald-50 hover:text-emerald-700"><Plus className="h-3.5 w-3.5" /></button>}
        <button ref={menuButtonRef} type="button" onClick={() => setMenuOpen(value => !value)} aria-expanded={menuOpen} aria-haspopup="menu" aria-controls={`task-column-menu-${status.id}`} title="Opciones de columna" className="rounded-lg p-1.5 text-slate-400 hover:bg-slate-100 hover:text-slate-700"><MoreHorizontal className="h-4 w-4" /></button>
      </div>
    </header>

    {menuOpen && typeof document !== 'undefined' && createPortal(<div ref={menuRef} id={`task-column-menu-${status.id}`} data-task-column-menu role="menu" aria-label={`Opciones de ${status.name}`} style={{ position: 'fixed', left: menuPosition.left, top: menuPosition.top, zIndex: TASK_OVERLAY_LAYERS.workspacePopover }} onKeyDown={event => { const items = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('[role="menuitem"]')); const current = items.indexOf(document.activeElement as HTMLElement); if (event.key === 'ArrowDown') { event.preventDefault(); items[(current + 1 + items.length) % items.length]?.focus() } else if (event.key === 'ArrowUp') { event.preventDefault(); items[(current - 1 + items.length) % items.length]?.focus() } else if (event.key === 'Home') { event.preventDefault(); items[0]?.focus() } else if (event.key === 'End') { event.preventDefault(); items.at(-1)?.focus() } }} className="w-48 rounded-xl border border-slate-200 bg-white p-1.5 shadow-2xl shadow-slate-900/15 outline-none">
      <button type="button" role="menuitem" onClick={() => { closeMenu(false); onCollapse() }} className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-slate-600 outline-none hover:bg-slate-50 focus:bg-emerald-50 focus:text-emerald-800"><ChevronLeft className="h-3.5 w-3.5" />Contraer columna</button>
      {!isSyntheticStatus(status) && canManageStructure && <button type="button" role="menuitem" onClick={() => { closeMenu(false); onConfigureStatuses() }} className="flex w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left text-xs font-medium text-slate-600 outline-none hover:bg-slate-50 focus:bg-emerald-50 focus:text-emerald-800"><Pencil className="h-3.5 w-3.5" />Modificar estados</button>}
    </div>, document.body)}

    <div className="kanban-col-scroll min-h-0 overflow-y-auto overscroll-contain p-2">
      <SortableContext items={taskIds} strategy={allowReorder ? verticalListSortingStrategy : () => null} id={`sortable:${status.id}`}>
        <div className="space-y-2">
          {taskIds.map(taskId => {
            const task = tasksById.get(taskId)
            if (!task) return null
            const workflowStatuses = allStatuses.filter(item => item.workflow_id === task.status_detail?.workflow_id)
            return <TaskBoardCard key={task.id} task={task} statuses={workflowStatuses} columnId={status.id} showListName={showListName} suppressOpen={suppressOpen} onOpen={trigger => onOpen(task, trigger)} onEdit={() => onEdit(task)} onCreateSubtask={() => onCreateSubtask(task)} onStar={() => onStar(task)} onComplete={canEditTask(task) ? nextStatus => onComplete(task, nextStatus) : undefined} highlighted={recentlyCreatedTaskId === task.id} active={activeTaskId === task.id} selected={selectedTaskIds.has(task.id)} selectionMode={selectedTaskIds.size > 0} onSelect={shift => onSelectTask(task.id, shift, taskIds)} />
          })}
          {!taskIds.length && isOver && <div className="flex h-12 items-center justify-center rounded-xl border border-dashed border-emerald-400 bg-white text-xs font-semibold text-emerald-700">Suelta aquí</div>}
        </div>
      </SortableContext>
      {canCreate && <div className={taskIds.length ? 'mt-2' : ''}><InlineCreate status={status} allStatuses={allStatuses} lists={lists} defaultListId={defaultListId} users={users} currentUserId={currentUserId} onCreated={onTaskCreated} onOperation={onOperation} onMore={onCreateFull} /></div>}
      {!taskIds.length && !isOver && <p className="px-2 pb-1 text-[10px] font-medium text-slate-400">Sin tareas en este estado</p>}
    </div>
    </div>
  </section>
}

function OverlayCard({ task, count, destination, destinationColor }: { task: Task; count: number; destination?: string; destinationColor?: string }) {
  return <OperationalDragOverlay label={task.title} count={count} singular="tarea" plural="tareas" destination={destination || task.assigned_to_name || undefined} destinationColor={destinationColor} />
}

export default function TaskBoard({
  sort = MANUAL_SORT,
  tasks,
  statuses,
  allStatuses,
  lists,
  allLists = lists,
  folders = [],
  users,
  currentUserId,
  defaultListId,
  showListName,
  collapsedStatusIds,
  onCollapsedStatusIdsChange,
  onTasksChange,
  onCanonicalTask,
  onCanonicalTasks,
  onHierarchyCounts,
  onOperation,
  onTaskCreated,
  recentlyCreatedTaskId,
  activeTaskId,
  onDragStateChange,
  onExternalDropTargetChange,
  onOpen,
  onEdit,
  onCreateSubtask,
  onCreateFull,
  onConfigureStatuses,
  onStar,
  onQuickUpdate,
  onRefresh,
  onError,
  canCreate = true,
  canManageStructure = true,
}: Props) {
  const [localTasks, setLocalTasks] = useState(tasks)
  const groupByList = Boolean(showListName)
  const [orders, setOrders] = useState<ColumnOrders>(() => initialOrders(tasks, statuses, lists, groupByList, sort))
  const ordersRef = useRef<ColumnOrders>(orders)
  const [activeId, setActiveId] = useState<string | null>(null)
  const [selectedTaskIds, setSelectedTaskIds] = useState<string[]>([])
  const [bulkMoveDialogOpen, setBulkMoveDialogOpen] = useState(false)
  const [pendingBulkListID, setPendingBulkListID] = useState('')
  const [bulkTrashDialogOpen, setBulkTrashDialogOpen] = useState(false)
  const [bulkTrashPhrase, setBulkTrashPhrase] = useState('')
  const [bulkActionBusy, setBulkActionBusy] = useState(false)
  const [selectionAnchorID, setSelectionAnchorID] = useState('')
  const [dragTaskIds, setDragTaskIds] = useState<string[]>([])
  const [overColumnId, setOverColumnId] = useState<string | null>(null)
  const [moveError, setMoveError] = useState<{ message: string; retry: () => void } | null>(null)
  const [announcement, setAnnouncement] = useState('')
  const [externalDropTarget, setExternalDropTarget] = useState<TaskExternalDropTarget | null>(null)
  const [pendingFolderDrop, setPendingFolderDrop] = useState<{ folder: TaskFolder; taskIDs: string[] } | null>(null)
  const [gatherGhosts, setGatherGhosts] = useState<Array<{ id: string; title: string; left: number; top: number; width: number; height: number; dx: number; dy: number }>>([])
  const snapshotRef = useRef<{ tasks: Task[]; orders: ColumnOrders } | null>(null)
  const boardViewportRef = useRef<HTMLDivElement | null>(null)
  const lastOverIdRef = useRef<string | null>(null)
  const validDestinationColumnIdsRef = useRef<Set<string>>(new Set(statuses.map(status => status.id)))
  const recentlyMovedToNewColumnRef = useRef(false)
  const recentlyMovedFrameRef = useRef<number | null>(null)
  const gatherTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  const dragPointerOriginRef = useRef<TaskDropPoint | null>(null)
  const lastDragEndRef = useRef(0)
  const tasksById = useMemo(() => new Map(localTasks.map(task => [task.id, task])), [localTasks])
  const activeTask = activeId ? tasksById.get(activeId) : undefined
  const selectedTaskIDSet = useMemo(() => new Set(selectedTaskIds), [selectedTaskIds])
  useKanbanPan(boardViewportRef)

  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 520, tolerance: 8 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  )

  useEffect(() => {
    if (activeId) return
    const nextOrders = initialOrders(tasks, statuses, lists, groupByList, sort)
    setLocalTasks(tasks)
    setOrders(nextOrders)
    ordersRef.current = nextOrders
  }, [activeId, groupByList, lists, sort, statuses, tasks])

  useEffect(() => {
    setSelectedTaskIds(current => current.filter(id => {
      const item = tasks.find(task => task.id === id)
      return Boolean(item && canEditTask(item))
    }))
  }, [tasks])

  useEffect(() => {
    if (!recentlyCreatedTaskId) return
    requestAnimationFrame(() => boardViewportRef.current?.querySelector<HTMLElement>(`[data-task-id="${recentlyCreatedTaskId}"]`)?.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'nearest' }))
  }, [recentlyCreatedTaskId])

  useEffect(() => () => {
    if (recentlyMovedFrameRef.current !== null) cancelAnimationFrame(recentlyMovedFrameRef.current)
    if (gatherTimerRef.current) clearTimeout(gatherTimerRef.current)
  }, [])

  useEffect(() => { onExternalDropTargetChange?.(externalDropTarget) }, [externalDropTarget, onExternalDropTargetChange])

  useEffect(() => {
    if (!selectedTaskIds.length || activeId) return
    const clearSelection = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      setSelectedTaskIds([])
      setSelectionAnchorID('')
      setAnnouncement('Selección cancelada')
    }
    window.addEventListener('keydown', clearSelection)
    return () => window.removeEventListener('keydown', clearSelection)
  }, [activeId, selectedTaskIds.length])

  const markRecentlyMovedToNewColumn = useCallback(() => {
    recentlyMovedToNewColumnRef.current = true
    if (recentlyMovedFrameRef.current !== null) cancelAnimationFrame(recentlyMovedFrameRef.current)
    recentlyMovedFrameRef.current = requestAnimationFrame(() => {
      recentlyMovedToNewColumnRef.current = false
      recentlyMovedFrameRef.current = null
    })
  }, [])

  const collisionDetectionStrategy = useCallback<CollisionDetection>(args => {
    const activeIdentifier = String(args.active.id)
    const boardRect = boardViewportRef.current?.getBoundingClientRect()
    if (args.pointerCoordinates && boardRect) {
      const { x, y } = args.pointerCoordinates
      if (x < boardRect.left || x > boardRect.right || y < boardRect.top || y > boardRect.bottom) {
        lastOverIdRef.current = null
        return []
      }
    }

    const allowedContainers = args.droppableContainers.filter(container => {
      if (String(container.id) === activeIdentifier) return false
      const columnId = container.data.current?.columnId as string | undefined
      return !columnId || validDestinationColumnIdsRef.current.has(columnId)
    })
    const taskContainers = allowedContainers.filter(container => container.data.current?.type === 'task')
    const columnContainers = allowedContainers.filter(container => container.data.current?.type === 'column')

    let overId: string | null = null
    if (args.pointerCoordinates) {
      const taskCollisions = pointerWithin({ ...args, droppableContainers: taskContainers })
      overId = getFirstCollision(taskCollisions, 'id')?.toString() || null
      if (!overId) {
        const columnCollisions = pointerWithin({ ...args, droppableContainers: columnContainers })
        overId = getFirstCollision(columnCollisions, 'id')?.toString() || null
      }
    } else {
      const intersections = rectIntersection({ ...args, droppableContainers: allowedContainers })
      overId = getFirstCollision(intersections, 'id')?.toString() || null
      if (!overId) {
        const closest = closestCenter({ ...args, droppableContainers: allowedContainers })
        overId = getFirstCollision(closest, 'id')?.toString() || null
      }
    }

    if (overId?.startsWith('column:')) {
      const columnId = overId.slice(7)
      const itemIds = new Set((ordersRef.current[columnId] || []).filter(id => id !== activeIdentifier))
      const itemContainers = taskContainers.filter(container => itemIds.has(String(container.id)))
      if (itemContainers.length) {
        const closestItem = closestCenter({ ...args, droppableContainers: itemContainers })
        overId = getFirstCollision(closestItem, 'id')?.toString() || overId
      }
    }

    if (overId) {
      lastOverIdRef.current = overId
      return [{ id: overId }]
    }
    if (recentlyMovedToNewColumnRef.current && lastOverIdRef.current) {
      const lastOverStillExists = allowedContainers.some(container => String(container.id) === lastOverIdRef.current)
      if (lastOverStillExists) return [{ id: lastOverIdRef.current }]
    }
    lastOverIdRef.current = null
    return []
  }, [])

  const suppressOpen = useCallback(() => Date.now() - lastDragEndRef.current < 160, [])
  const toggleCollapsed = (statusId: string) => onCollapsedStatusIdsChange(collapsedStatusIds.includes(statusId) ? collapsedStatusIds.filter(id => id !== statusId) : [...collapsedStatusIds, statusId])
  const selectTask = useCallback((taskID: string, shift: boolean, orderedIDs: string[]) => {
    if (!canEditTask(tasksById.get(taskID))) return
    setSelectedTaskIds(current => selectionAfterToggle(current, taskID, orderedIDs, shift, selectionAnchorID))
    setSelectionAnchorID(taskID)
  }, [selectionAnchorID, tasksById])

  const resetDrag = () => {
    if (recentlyMovedFrameRef.current !== null) {
      cancelAnimationFrame(recentlyMovedFrameRef.current)
      recentlyMovedFrameRef.current = null
    }
    recentlyMovedToNewColumnRef.current = false
    lastOverIdRef.current = null
    validDestinationColumnIdsRef.current = new Set(statuses.map(status => status.id))
    setActiveId(null)
    setDragTaskIds([])
    setOverColumnId(null)
    setExternalDropTarget(null)
    dragPointerOriginRef.current = null
    snapshotRef.current = null
    lastDragEndRef.current = Date.now()
    onDragStateChange(false)
  }

  const rollback = (snapshot: { tasks: Task[]; orders: ColumnOrders }) => {
    setLocalTasks(snapshot.tasks)
    setOrders(snapshot.orders)
    ordersRef.current = snapshot.orders
    onTasksChange(snapshot.tasks)
  }

  const bulkMove = useCallback(async (taskIDs: string[], destinationListID?: string, destinationCategory?: string) => {
    const movingTasks = taskIDs.map(id => tasksById.get(id)).filter((task): task is Task => Boolean(task && !task.parent_task_id && canEditTask(task)))
    const items = uniqueBulkItems(movingTasks.map(task => ({ id: task.id, version: task.version || 1 })))
    if (!items.length) return
    const operationID = crypto.randomUUID()
    onOperation(operationID, true)
    setAnnouncement(`Moviendo ${items.length} ${items.length === 1 ? 'tarea' : 'tareas'}`)
    try {
      const result = await apiPost<{ tasks: Task[]; operation_id: string; hierarchy_counts?: TaskHierarchyCounts }>(`/api/tasks/bulk-move`, {
        items,
        destination_list_id: destinationListID,
        destination_status_category: destinationCategory,
        operation_id: operationID,
      })
      if (!result.success || !result.data?.tasks) {
        const message = result.status === 409 ? 'Una tarea cambió en otra sesión. No se movió ninguna tarea.' : result.error || 'No se pudo mover la selección.'
        setMoveError({ message, retry: () => { setMoveError(null); void bulkMove(taskIDs, destinationListID, destinationCategory) } })
        onError(message)
        setAnnouncement(`Movimiento cancelado. ${message}`)
        await onRefresh()
        return
      }
      onHierarchyCounts?.(result.data.hierarchy_counts, result.data.operation_id || operationID)
      onCanonicalTasks(result.data.tasks, 'bulk_moved')
      setSelectedTaskIds([])
      setSelectionAnchorID('')
      setMoveError(null)
      setAnnouncement(`${items.length} ${items.length === 1 ? 'tarea movida' : 'tareas movidas'} correctamente`)
      await onRefresh()
    } finally {
      onOperation(operationID, false)
    }
  }, [onCanonicalTasks, onError, onHierarchyCounts, onOperation, onRefresh, tasksById])

  const bulkTrash = useCallback(async () => {
    const selectedTasks = selectedTaskIds.map(id => tasksById.get(id)).filter((task): task is Task => Boolean(task && !task.parent_task_id))
    const affected = selectedTasks.filter(canAdministerTask)
    if (!affected.length || affected.length !== selectedTasks.length) {
      onError('Necesitas Administrar en todas las tareas seleccionadas para enviarlas a Papelera.')
      return
    }
    setBulkActionBusy(true)
    const operationID = crypto.randomUUID()
    onOperation(operationID, true)
    const result = await apiPost<{ task_ids: string[]; operation_id?: string; hierarchy_counts?: TaskHierarchyCounts }>('/api/tasks/bulk-trash', {
      items: affected.map(task => ({ id: task.id, version: task.version || 1 })),
      confirmation: bulkTrashPhrase,
      operation_id: operationID,
    })
    onOperation(operationID, false)
    setBulkActionBusy(false)
    if (!result.success) {
      onError(result.error || 'No se pudo mover la selección a Papelera. No se modificó ninguna tarea.')
      return
    }
    onHierarchyCounts?.(result.data?.hierarchy_counts, result.data?.operation_id || operationID)
    setBulkTrashDialogOpen(false)
    setBulkTrashPhrase('')
    setSelectedTaskIds([])
    setSelectionAnchorID('')
    setAnnouncement(`${affected.length} tareas movidas a Papelera`)
    await onRefresh()
  }, [bulkTrashPhrase, onError, onHierarchyCounts, onOperation, onRefresh, selectedTaskIds, tasksById])

  const move = useCallback(async (taskId: string, destinationColumnId: string, nextOrders: ColumnOrders, snapshot: { tasks: Task[]; orders: ColumnOrders }) => {
    const task = snapshot.tasks.find(item => item.id === taskId) || localTasks.find(item => item.id === taskId)
    const boardStatus = statuses.find(status => status.id === destinationColumnId)
    if (!task || !boardStatus || !canEditTask(task)) return
    const targetStatus = resolvedStatus(task, boardStatus, allStatuses)
    if (!targetStatus) {
      rollback(snapshot)
      const message = `El flujo de “${task.title}” no tiene un estado equivalente a ${boardStatus.name}.`
      setMoveError({ message, retry: () => undefined })
      onError(message)
      return
    }

    const destinationIds = nextOrders[destinationColumnId] || []
    const activeIndex = destinationIds.indexOf(taskId)
    const beforeTaskId = destinationIds.slice(activeIndex + 1).find(id => {
      const candidate = localTasks.find(item => item.id === id)
      return candidate?.list_id === task.list_id
        && (sort.sort_by !== 'priority' || candidate?.priority === task.priority)
        && candidate?.status_detail?.workflow_id === targetStatus.workflow_id
        && candidate?.status_detail?.category === targetStatus.category
    }) || null
    const operationId = typeof crypto !== 'undefined' && crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${task.id}`
    const optimistic = materializeMove(localTasks, taskId, targetStatus, beforeTaskId)
    setLocalTasks(optimistic)
    setOrders(nextOrders)
    ordersRef.current = nextOrders
    onTasksChange(optimistic)
    onOperation(operationId, true)

    const execute = async () => {
      const result = await apiPost<TaskMoveResponse & { operation_id?: string; hierarchy_counts?: TaskHierarchyCounts }>(`/api/tasks/${task.id}/move`, {
        status_id: targetStatus.id,
        before_task_id: beforeTaskId,
        version: task.version,
        operation_id: operationId,
      })
      if (!result.success || !result.data?.task) {
        rollback(snapshot)
        const message = result.status === 409 ? 'La tarea cambió en otra sesión. Actualizamos el tablero para evitar sobrescribirla.' : result.error || 'No se pudo mover la tarea.'
        setMoveError({ message, retry: () => { setMoveError(null); if (result.status === 409) void onRefresh(); else void move(taskId, destinationColumnId, nextOrders, snapshot) } })
        if (result.status === 409) void onRefresh()
        onError(message)
        return
      }
      onHierarchyCounts?.(result.data.hierarchy_counts, result.data.operation_id || operationId)
      if (!onCanonicalTask(result.data.task, 'moved')) {
        await onRefresh()
        return
      }
      const committed = applyCanonicalOrder(optimistic, result.data)
      const committedOrders = initialOrders(committed, statuses, lists, groupByList, sort)
      setLocalTasks(committed)
      setOrders(committedOrders)
      ordersRef.current = committedOrders
      onTasksChange(committed)
      setMoveError(null)
    }
    try {
      await execute()
    } finally {
      onOperation(operationId, false)
    }
  }, [allStatuses, groupByList, lists, localTasks, onCanonicalTask, onError, onHierarchyCounts, onOperation, onRefresh, onTasksChange, sort, statuses])

  const handleDragStart = (event: DragStartEvent) => {
    const id = String(event.active.id)
    const task = tasksById.get(id)
    if (!task || !canEditTask(task)) return
    const group = selectionForDrag(selectedTaskIds, id).filter(taskID => canEditTask(tasksById.get(taskID)))
    dragPointerOriginRef.current = pointerFromTaskDragActivator(event.activatorEvent)
    if (!selectedTaskIds.includes(id)) setSelectedTaskIds([])
    setSelectionAnchorID(id)
    setDragTaskIds(group)
    const activeRect = document.querySelector<HTMLElement>(`[data-task-id="${id}"]`)?.getBoundingClientRect()
    if (activeRect && group.length > 1) {
      const ghosts = group.filter(taskID => taskID !== id).slice(0, 8).flatMap(taskID => {
        const rect = document.querySelector<HTMLElement>(`[data-task-id="${taskID}"]`)?.getBoundingClientRect()
        const selectedTask = tasksById.get(taskID)
        return rect && selectedTask ? [{ id: taskID, title: selectedTask.title, left: rect.left, top: rect.top, width: rect.width, height: Math.min(rect.height, 88), dx: activeRect.left - rect.left, dy: activeRect.top - rect.top }] : []
      })
      setGatherGhosts(ghosts)
      if (gatherTimerRef.current) clearTimeout(gatherTimerRef.current)
      gatherTimerRef.current = setTimeout(() => { setGatherGhosts([]); gatherTimerRef.current = null }, 180)
    }
    setAnnouncement(`${group.length} ${group.length === 1 ? 'tarea seleccionada' : 'tareas seleccionadas'}. Elige un destino.`)
    validDestinationColumnIdsRef.current = new Set(statuses.filter(status => !task || Boolean(resolvedStatus(task, status, allStatuses))).map(status => status.id))
    lastOverIdRef.current = null
    recentlyMovedToNewColumnRef.current = false
    snapshotRef.current = { tasks: localTasks, orders: Object.fromEntries(Object.entries(ordersRef.current).map(([key, ids]) => [key, [...ids]])) }
    setActiveId(id)
    setMoveError(null)
    onDragStateChange(true)
  }

  const handleDragMove = (event: DragMoveEvent) => {
    const origin = dragPointerOriginRef.current
    if (!origin) return
    const point = { x: origin.x + event.delta.x, y: origin.y + event.delta.y }
    const targets = measureTaskNavigationTargets()
    const next = resolveTaskDropTarget(point, targets, externalDropTarget)
    setExternalDropTarget(current => sameTaskDropTarget(current, next) ? current : next)
    const navigation = document.querySelector<HTMLElement>('[data-task-navigation-scroll]')
    if (navigation) {
      const rect = navigation.getBoundingClientRect()
      if (point.x >= rect.left && point.x <= rect.right) {
        const delta = taskDropAutoScrollDelta(point.y, rect)
        if (delta) navigation.scrollBy({ top: delta, behavior: 'auto' })
      }
    }
  }

  const destinationFromEvent = (event: DragOverEvent | DragEndEvent) => {
    if (!event.over) return undefined
    return event.over.data.current?.columnId as string | undefined || (String(event.over.id).startsWith('column:') ? String(event.over.id).slice(7) : findColumn(ordersRef.current, String(event.over.id)))
  }

  const handleDragOver = (event: DragOverEvent) => {
    if (!event.over) return
    const taskId = String(event.active.id)
    const overId = String(event.over.id)
    if (overId === taskId) return
    const destination = destinationFromEvent(event)
    if (!destination || !ordersRef.current[destination]) return
    const task = tasksById.get(taskId)
    const boardStatus = statuses.find(status => status.id === destination)
    if (!task || !boardStatus || !resolvedStatus(task, boardStatus, allStatuses)) return
    setOverColumnId(current => current === destination ? current : destination)
    // A sorted column controls placement. Highlight it without suggesting an arbitrary insertion index.
    if (sort.sort_by !== 'manual') return

    const current = ordersRef.current
    const source = findColumn(current, taskId)
    if (!source || source === destination) return
    const below = isBelowTarget(event)
    const next = insertTaskInColumn({ orders: current, activeId: taskId, destination, overId, below, groupByList, tasksById, lists })
    if (next === current) return
    ordersRef.current = next
    setOrders(next)
    markRecentlyMovedToNewColumn()
  }

  const handleDragEnd = (event: DragEndEvent) => {
    const taskId = String(event.active.id)
    const destination = destinationFromEvent(event)
    const snapshot = snapshotRef.current
    if (externalDropTarget && snapshot) {
      const movingIDs = dragTaskIds.length ? [...dragTaskIds] : [taskId]
      rollback(snapshot)
      const target = externalDropTarget
      resetDrag()
      if (target.type === 'list') {
        void bulkMove(movingIDs, target.id)
      } else {
        const folder = folders.find(item => item.id === target.id)
        if (folder) setPendingFolderDrop({ folder, taskIDs: movingIDs })
      }
      return
    }
    if (!event.over || !destination || !snapshot) {
      if (snapshot) rollback(snapshot)
      resetDrag()
      return
    }
    const source = findColumn(snapshot.orders, taskId)
    if (sort.sort_by !== 'manual' && source === destination) {
      const task = tasksById.get(taskId)
      const target = tasksById.get(String(event.over.id))
      if (sort.sort_by !== 'priority' || dragTaskIds.length > 1 || !target || task?.list_id !== target.list_id || task?.priority !== target.priority) {
        resetDrag()
        const hint = sort.sort_by === 'priority'
          ? 'Arrastra una tarea sobre otra de la misma lista y prioridad, o elige Orden manual.'
          : 'Cambia a orden manual para reordenar las tareas.'
        setAnnouncement(hint)
        onError(hint)
        return
      }
    }
    if (dragTaskIds.length > 1) {
      const boardStatus = statuses.find(status => status.id === destination)
      rollback(snapshot)
      resetDrag()
      if (boardStatus && dragTaskIds.some(id => tasksById.get(id)?.status_detail?.category !== boardStatus.category)) void bulkMove(dragTaskIds, undefined, boardStatus.category)
      return
    }
    if (sort.sort_by !== 'manual' && source !== destination) {
      const task = tasksById.get(taskId)
      const column = statuses.find(status => status.id === destination)
      const status = task && column && resolvedStatus(task, column, allStatuses)
      resetDrag()
      if (task && status) void quickComplete(task, status)
      else onError('El flujo de la tarea no tiene un estado equivalente en esa columna.')
      return
    }
    const overId = String(event.over.id)
    if (overId === taskId) {
      rollback(snapshot)
      resetDrag()
      return
    }
    const below = isBelowTarget(event)
    const current = ordersRef.current
    const nextOrders = insertTaskInColumn({ orders: current, activeId: taskId, destination, overId, below, groupByList, tasksById, lists })
    if (nextOrders !== current) {
      ordersRef.current = nextOrders
      setOrders(nextOrders)
    }
    const sourceIndex = source ? snapshot.orders[source]?.indexOf(taskId) : -1
    const targetIndex = nextOrders[destination]?.indexOf(taskId)
    resetDrag()
    if (source === destination && sourceIndex === targetIndex) return
    void move(taskId, destination, nextOrders, snapshot)
  }

  const handleDragCancel = (_event: DragCancelEvent) => {
    if (snapshotRef.current) rollback(snapshotRef.current)
    resetDrag()
    setAnnouncement('Movimiento cancelado. La selección volvió a su posición original.')
  }

  const quickComplete = async (task: Task, status: TaskWorkflowStatus) => {
    if (!canEditTask(task)) return
    const operationId = typeof crypto !== 'undefined' && crypto.randomUUID ? crypto.randomUUID() : `${Date.now()}-${task.id}-complete`
    onOperation(operationId, true)
    const optimisticPatch = (items: Task[]) => items.map(item => item.id === task.id ? updateTaskStatus(item, status) : item)
    setLocalTasks(optimisticPatch)
    onTasksChange(optimisticPatch)
    try {
      const saved = await onQuickUpdate(task, { status_id: status.id })
      if (saved) {
        const canonicalPatch = (items: Task[]) => items.map(item => item.id === saved.id ? saved : item)
        setLocalTasks(canonicalPatch)
        onTasksChange(canonicalPatch)
      } else await onRefresh()
    } finally {
      onOperation(operationId, false)
    }
  }

  const selectedTasks = selectedTaskIds.map(id => tasksById.get(id)).filter((task): task is Task => Boolean(task))
  const selectedCanTrash = allTasksCanBeAdministered(selectedTasks)
  const editableDestinationLists = allLists.filter(list => list.permissions?.can_edit === true)

  return <div className="relative flex h-full min-h-[430px] flex-col">
    <div className="sr-only" aria-live="polite">{announcement}</div>
    {moveError && <div className="mb-2 flex shrink-0 items-center gap-3 rounded-xl border border-rose-200 bg-rose-50 px-3 py-2 text-xs font-medium text-rose-700"><span className="min-w-0 flex-1">{moveError.message}</span><button type="button" onClick={moveError.retry} className="inline-flex shrink-0 items-center gap-1 rounded-lg bg-white px-2.5 py-1.5 font-bold shadow-sm"><RotateCcw className="h-3 w-3" />Reintentar</button><button type="button" onClick={() => setMoveError(null)} aria-label="Cerrar" className="rounded p-1 hover:bg-white"><X className="h-3.5 w-3.5" /></button></div>}
    {selectedTaskIds.length > 0 && !activeId && <div data-task-bulk-actions className="mx-3 mb-2 flex shrink-0 flex-wrap items-center gap-2 rounded-2xl border border-emerald-200 bg-white px-3 py-2 shadow-lg shadow-emerald-950/5 sm:mx-4"><span className="rounded-full bg-emerald-600 px-2.5 py-1 text-[11px] font-black text-white">{selectedTaskIds.length}</span><span className="text-xs font-semibold text-slate-700">{selectedTaskIds.length === 1 ? 'tarea seleccionada' : 'tareas seleccionadas'}</span><div className="ml-auto flex items-center gap-2"><button type="button" onClick={() => setBulkMoveDialogOpen(true)} className="min-h-9 rounded-xl border border-slate-200 px-3 text-xs font-bold text-slate-600 hover:border-emerald-300 hover:bg-emerald-50">Mover a lista…</button>{selectedCanTrash && <button type="button" onClick={() => setBulkTrashDialogOpen(true)} className="inline-flex min-h-9 items-center gap-1.5 rounded-xl border border-rose-200 px-3 text-xs font-bold text-rose-600 hover:bg-rose-50"><Trash2 className="h-3.5 w-3.5" />Papelera</button>}<button type="button" onClick={() => { setSelectedTaskIds([]); setSelectionAnchorID('') }} className="flex h-9 w-9 items-center justify-center rounded-xl text-slate-400 hover:bg-slate-100" aria-label="Limpiar selección"><X className="h-4 w-4" /></button></div></div>}
    <DndContext
      sensors={sensors}
      collisionDetection={collisionDetectionStrategy}
      measuring={{ droppable: { strategy: MeasuringStrategy.Always } }}
      autoScroll
      onDragStart={handleDragStart}
      onDragMove={handleDragMove}
      onDragOver={handleDragOver}
      onDragEnd={handleDragEnd}
      onDragCancel={handleDragCancel}
      accessibility={{ screenReaderInstructions: { draggable: 'Presiona espacio para tomar una tarea, usa las flechas para moverla, espacio para soltarla o Escape para cancelar.' } }}
    >
      <div ref={boardViewportRef} data-testid="task-board-viewport" className="kanban-scroll flex min-h-0 flex-1 items-stretch gap-3 overflow-x-auto overscroll-x-contain px-3 pb-2 sm:px-4">
        {statuses.map(status => <BoardColumn
          key={status.id}
          status={status}
          taskIds={orders[status.id] || []}
          tasksById={tasksById}
          allStatuses={allStatuses}
          users={users}
          currentUserId={currentUserId}
          lists={lists}
          defaultListId={defaultListId}
          collapsed={collapsedStatusIds.includes(status.id)}
          temporarilyExpanded={Boolean(activeId && overColumnId === status.id)}
          activeTask={activeTask}
          showListName={showListName}
          suppressOpen={suppressOpen}
          onCollapse={() => toggleCollapsed(status.id)}
          onConfigureStatuses={onConfigureStatuses}
          onTaskCreated={onTaskCreated}
          onOperation={onOperation}
          recentlyCreatedTaskId={recentlyCreatedTaskId}
          activeTaskId={activeTaskId}
          selectedTaskIds={selectedTaskIDSet}
          allowReorder={sort.sort_by === 'manual'}
          onSelectTask={selectTask}
          canCreate={canCreate}
          canManageStructure={canManageStructure}
          onCreateFull={onCreateFull}
          onOpen={onOpen}
          onEdit={onEdit}
          onCreateSubtask={onCreateSubtask}
          onStar={task => void onStar(task)}
          onComplete={(task, doneStatus) => void quickComplete(task, doneStatus)}
        />)}
      </div>
      <DragOverlay dropAnimation={{ duration: 180, easing: 'ease-out' }} style={{ zIndex: TASK_OVERLAY_LAYERS.dragOverlay }}>{activeTask ? <OverlayCard task={activeTask} count={Math.max(1, dragTaskIds.length)} destination={externalDropTarget?.label || statuses.find(status => status.id === overColumnId)?.name} destinationColor={externalDropTarget?.color} /> : null}</DragOverlay>
    </DndContext>
    {gatherGhosts.length > 0 && typeof document !== 'undefined' && createPortal(<div className="pointer-events-none fixed inset-0 z-[160] motion-reduce:hidden" aria-hidden="true">{gatherGhosts.map(ghost => <div key={ghost.id} data-task-gather-ghost className="fixed overflow-hidden rounded-xl border border-emerald-300 bg-white px-3 py-2 shadow-xl" style={{ left: ghost.left, top: ghost.top, width: ghost.width, height: ghost.height, '--task-gather-x': `${ghost.dx}px`, '--task-gather-y': `${ghost.dy}px` } as React.CSSProperties}><span className="line-clamp-2 text-sm font-semibold text-slate-700">{ghost.title}</span></div>)}</div>, document.body)}
    {bulkMoveDialogOpen && typeof document !== 'undefined' && createPortal(<div className="fixed inset-0 flex items-center justify-center bg-slate-950/45 p-4 backdrop-blur-sm" style={{ zIndex: TASK_OVERLAY_LAYERS.confirmation }}><div role="dialog" aria-modal="true" className="w-full max-w-lg rounded-3xl bg-white p-6 shadow-2xl"><p className="text-[10px] font-black uppercase tracking-[.16em] text-emerald-600">Acción preparada</p><h2 className="mt-1 text-xl font-black text-slate-900">Mover {selectedTaskIds.length} tareas</h2><p className="mt-2 text-sm leading-6 text-slate-500">Seleccionar una lista solo prepara el destino. Las subtareas acompañarán a sus tareas principales y los estados se remapearán por categoría cuando confirmes.</p><label className="mt-4 block text-xs font-bold text-slate-600">Lista destino<span className="mt-2 block"><TaskListPicker value={pendingBulkListID} lists={editableDestinationLists} folders={folders} onChange={setPendingBulkListID} /></span></label>{pendingBulkListID && <p className="mt-3 rounded-xl bg-emerald-50 px-3 py-2 text-xs font-bold text-emerald-700">Destino: {allLists.find(list => list.id === pendingBulkListID)?.name}</p>}<div className="mt-6 flex justify-end gap-2"><button type="button" onClick={() => { setBulkMoveDialogOpen(false); setPendingBulkListID('') }} className="rounded-xl px-4 py-2.5 text-sm font-bold text-slate-600">Cancelar</button><button type="button" disabled={!pendingBulkListID || bulkActionBusy} onClick={() => { const ids = [...selectedTaskIds]; const destination = pendingBulkListID; setBulkActionBusy(true); void bulkMove(ids, destination).finally(() => { setBulkActionBusy(false); setBulkMoveDialogOpen(false); setPendingBulkListID('') }) }} className="rounded-xl bg-emerald-600 px-4 py-2.5 text-sm font-black text-white disabled:opacity-40">{bulkActionBusy ? 'Moviendo…' : 'Confirmar movimiento'}</button></div></div></div>, document.body)}
    {bulkTrashDialogOpen && typeof document !== 'undefined' && createPortal(<div className="fixed inset-0 flex items-center justify-center bg-slate-950/55 p-4 backdrop-blur-sm" style={{ zIndex: TASK_OVERLAY_LAYERS.confirmation }}><div role="alertdialog" aria-modal="true" className="w-full max-w-lg rounded-3xl bg-white p-6 shadow-2xl"><p className="text-[10px] font-black uppercase tracking-[.16em] text-rose-600">Acción masiva protegida</p><h2 className="mt-1 text-xl font-black text-slate-900">Mover a Papelera</h2><p className="mt-2 text-sm leading-6 text-slate-500">Se moverán {selectedTaskIds.length} tareas principales y sus subtareas. Podrás restaurarlas dentro de la retención configurada; esto no es borrado permanente.</p><label className="mt-4 block text-xs font-bold text-slate-600">Escribe exactamente <strong>MOVER {selectedTaskIds.length} TAREAS</strong><input value={bulkTrashPhrase} onChange={event => setBulkTrashPhrase(event.target.value)} className="mt-2 min-h-11 w-full rounded-xl border border-slate-200 px-3 outline-none focus:border-rose-400 focus:ring-4 focus:ring-rose-100" /></label><div className="mt-6 flex justify-end gap-2"><button type="button" onClick={() => { setBulkTrashDialogOpen(false); setBulkTrashPhrase('') }} className="rounded-xl px-4 py-2.5 text-sm font-bold text-slate-600">Cancelar</button><button type="button" disabled={bulkTrashPhrase !== `MOVER ${selectedTaskIds.length} TAREAS` || bulkActionBusy} onClick={() => void bulkTrash()} className="rounded-xl bg-rose-600 px-4 py-2.5 text-sm font-black text-white disabled:opacity-40">{bulkActionBusy ? 'Moviendo…' : 'Mover a Papelera'}</button></div></div></div>, document.body)}
    {pendingFolderDrop && <div className="fixed inset-0 z-[150] flex items-center justify-center bg-slate-950/35 p-4 backdrop-blur-sm" role="presentation" onMouseDown={event => { if (event.target === event.currentTarget) setPendingFolderDrop(null) }}><div role="dialog" aria-modal="true" aria-labelledby="task-folder-drop-title" className="w-full max-w-md rounded-3xl bg-white p-5 shadow-2xl"><div className="flex items-start justify-between gap-3"><div><p className="text-[10px] font-black uppercase tracking-[.16em] text-emerald-600">Elegir destino</p><h2 id="task-folder-drop-title" className="mt-1 text-lg font-black text-slate-900">{pendingFolderDrop.folder.name}</h2><p className="mt-1 text-sm text-slate-500">Las tareas siempre pertenecen a una lista. Selecciona la lista concreta dentro de esta carpeta.</p></div><button type="button" onClick={() => setPendingFolderDrop(null)} className="rounded-xl p-2 text-slate-400 hover:bg-slate-100"><X className="h-4 w-4" /></button></div><div className="mt-4 space-y-2">{pendingFolderDrop.folder.lists.filter(list => list.permissions?.can_edit === true).map(list => <button key={list.id} type="button" onClick={() => { const ids = pendingFolderDrop.taskIDs; setPendingFolderDrop(null); void bulkMove(ids, list.id) }} className="flex w-full items-center gap-3 rounded-2xl border border-slate-200 px-4 py-3 text-left transition hover:border-emerald-300 hover:bg-emerald-50"><span className="h-3 w-3 rounded-full" style={{ backgroundColor: list.color }} /><span className="min-w-0 flex-1"><span className="block truncate text-sm font-bold text-slate-700">{list.name}</span><span className="text-[10px] text-slate-400">{pendingFolderDrop.folder.name} / {list.name}</span></span></button>)}{!pendingFolderDrop.folder.lists.some(list => list.permissions?.can_edit === true) && <div className="rounded-2xl border border-dashed border-slate-300 p-6 text-center text-sm text-slate-400">No hay listas editables en esta carpeta.</div>}</div></div></div>}
  </div>
}
