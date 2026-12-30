'use client'

import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import dynamic from 'next/dynamic'
import {
  ArchiveRestore, CalendarDays, Check, ChevronDown, ChevronLeft, ChevronRight,
  Clock3, FolderOpen, ListTodo, Menu,
  Loader2, PanelLeftClose, PanelLeftOpen, PenTool, Plus, RotateCcw, Search, Settings2, ShieldCheck, Sparkles, Star, Trash2, X,
} from 'lucide-react'
import { apiDelete, apiGet, apiPost, apiPut, subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import {
  TASK_PRIORITY_CONFIG, Task, TaskEnvironment, TaskFilters, TaskFolder, TaskGanttData, TaskGroupBy, TaskGroupDirection, TaskList, TaskSavedView, TaskSort,
  TaskLocationView, TaskLocationViewVisibilityMode, TaskLocationViewVisibilityPolicy, TaskTrashContainer, TaskTrashPolicy, TaskViewMode, TaskWorkflow, TaskWorkflowStatus, TaskWorkSummary,
	WorkEvent, WorkEventOccurrence,
} from '@/types/task'
import TaskBoard from './TaskBoard'
import TaskInlineCreate, { type TaskInlineDraft } from './TaskInlineCreate'
import { createTaskInlineDrafts, TaskInlineDraftContext } from './taskInlineDrafts'
import TaskDetailDrawer, { type TaskDetailDrawerHandle } from './TaskDetailDrawer'
import TaskEditorModal, { TaskAccountUser, type TaskEditorModalHandle } from './TaskEditorModal'
import { taskDueDateOnlyValue } from './TaskDateRangePicker'
import TaskFilterToolbar, { EMPTY_TASK_FILTERS, TaskFilterChips, normalizeTaskFilters, taskFilterCount } from './TaskFilters'
import TaskGanttView from './TaskGanttView'
import TaskListView from './TaskListView'
import TaskSortControl from './TaskSortControl'
import { appendTaskSort, MANUAL_SORT, normalizeTaskSort, readTaskSort, sortedTasks, taskSortKey } from './taskSorting'
import TaskCalendarView from './TaskCalendarView'
import {
  calendarOpenContextKey, calendarOpenRequestForContext, consumeCalendarOpenRequest,
  createCalendarOpenRequest, type CalendarOpenRequest,
} from './calendarOpenRequest'
import TaskSummaryView from './TaskSummaryView'
import TaskHierarchyTree from './TaskHierarchyTree'
import TaskStructureModal, { type TaskStructureModalHandle } from './TaskStructureModal'
import TaskEnvironmentSwitcher from './TaskEnvironmentSwitcher'
import TaskEnvironmentWindow, { type TaskEnvironmentWindowHandle } from './TaskEnvironmentWindow'
import TaskSharedHub from './TaskSharedHub'
import { TaskMyWorkNavButton, TaskMyWorkView } from './TaskMyWork'
import TaskViewCustomization from './TaskViewCustomization'
import { TaskWorkspaceManagementActions, TaskWorkspaceScopeSwitch } from './TaskWorkspaceNavigationActions'
import TaskDestructiveConfirmDialog from './TaskDestructiveConfirmDialog'
import TaskContainerRemovalDialog from './TaskContainerRemovalDialog'
import { taskRemovalInvalidatesMountedScope, taskRemovalRefreshResult } from './taskContainerRemoval'
import { TaskContainerIcon } from './TaskContainerAppearance'
import { TaskStatusPicker } from './TaskPropertyPicker'
import {
  hasActiveTaskQuery,
  reconcileCanonicalTaskBatch,
  taskBelongsToWorkspaceScope,
  taskMatchesWorkspaceFilters,
  taskWorkspaceStructureLifecycle,
  upsertCanonicalTask,
} from './taskWorkspaceState'
import type { TaskExternalDropTarget } from './taskDropTargets'
import { taskListDensity } from './taskListDensity'
import { taskAccordionVisualState } from './taskInteractionVisuals'
import { taskLocationLabel } from './taskBreadcrumbVisibility'
import { mergeTaskPage, normalizeTaskPageResponse, resolveTaskPageItem, taskPageParams, taskPageQueryKey, type TaskPageResponse } from './taskPagination'
import { collectTaskStructuralSnapshot, mergeTaskStructuralSnapshot } from './taskStructuralRefresh'
import {
  folderChildrenShouldLoad, mergeFolderListPage, mergeFolderPage, mergeRootListPage,
  removeTaskContainerFromActiveHierarchy, taskContainerLifecycleMutationFromEvent,
  taskContainerListIDs, taskScopeAffectedByContainerRemoval,
  type TaskContainerLifecycleMutation, type TaskFolderChildrenState, type TaskHierarchyLoadPhase,
} from './taskHierarchyLazy'
import { shouldPreserveConcurrentTask, taskMatchesClosedVisibility, taskQueryFiltersForLifecycle } from './taskClosedVisibility'
import {
  applyCanonicalHierarchyCounts, hierarchyCountSnapshotCursor,
  reduceHierarchyForTaskMutation, shouldApplyHierarchyCountSnapshot,
  shouldIgnoreTaskOperationEcho, shouldReloadHierarchyForMinimalTaskEvent, taskHierarchyCountMutationDecision, type TaskHierarchyCountOperationState, type TaskHierarchyCounts,
  type TaskHierarchyCountSnapshotCursor, type TaskHierarchyState,
} from './taskHierarchyCounts'
import { canEditTask } from './taskPermissionActions'
import {
  mergeTaskEnvironmentIndex, taskEnvironmentCanRemove, taskEnvironmentInventoryChanged, taskEnvironmentStructureEvent,
  preferredTaskEnvironmentNeedsFetch,
  selectActiveTaskEnvironment,
  taskEnvironmentPreferenceKey,
} from './taskEnvironmentIndex'
import { mergeCreatedTaskHierarchy, type TaskHierarchyCreateMutation } from './taskHierarchyCreate'
import { taskToolbarLayout, taskWorkspaceShortcut } from './taskWorkspaceChrome'
import WorkspaceActionsMenu from '../operational-overlay/WorkspaceActionsMenu'
import { resolveTaskIdentityColor } from './taskIdentityColor'
import { taskContainerCanManageStructure } from './taskContainerCapabilities'
import {
  readTaskSubtaskDisplayMode,
  taskSubtaskDisplayStorageKey,
  type TaskSubtaskDisplayMode,
} from './taskListSubtasks'
import {
  beginTaskVisualMutation,
  extendTaskVisualMutation,
  projectTaskVisualUpdates,
  reconcileTaskVisualMutation,
  rollbackTaskVisualMutation,
  type TaskVisualMutationLedger,
  type TaskVisualUpdate,
} from './taskVisualProjection'
import {
  contextualTaskMutationFailure,
  enqueueTaskScopedWrite,
  type TaskMutationFailure,
  type TaskScopedWriteQueues,
} from './taskVisualWriteQueue'
import { reconcileTaskMediaCounts } from './taskMediaRealtime'
import { reconcileTaskDescriptionRealtime } from './taskDescriptionRealtime'
import TaskLocationViewBar from './TaskLocationViewBar'
import type { WhiteboardLeaveGuard } from '@/components/whiteboards/WhiteboardEditor'
import {
  createTaskLocationView,
  collectTaskLocationViews,
  duplicateTaskLocationView,
  loadTaskLocationView,
  renameTaskLocationView,
  trashTaskLocationView,
} from '@/lib/taskLocationViewsApi'
import {
  normalizeTaskBuiltinView,
  taskContainerPurgeDescription,
  taskContainerWhiteboardCount,
  taskLocationViewCopyName,
  taskLocationViewError,
	taskLocationViewMutationContextKey,
	taskLocationViewMutationResponseIsCurrent,
	taskLocationViewRequiresProtectedRemount,
	taskLocationViewSelectionError,
	taskPurgedWhiteboardCount,
} from '@/lib/taskLocationViews'
import { appendTaskFilters, loadTaskSummary } from './taskQuery'
import { collectTaskWindow } from './taskPageWindow'
import { TaskAccessReconciliation } from './taskAccessReconciliation'
import { useClarinRuntime } from '@/components/offline-v5/ClarinRuntimeProvider'

const WorkWhiteboardEditor = dynamic(() => import('@/components/whiteboards/WhiteboardEditor'), {
  ssr: false,
  loading: () => <div className="flex h-full min-h-[420px] items-center justify-center bg-slate-50 text-sm font-bold text-slate-500"><Loader2 className="mr-2 h-5 w-5 animate-spin text-emerald-600" />Abriendo pizarra…</div>,
})

type Scope = { type: 'all' } | { type: 'environment'; id: string } | { type: 'shared' } | { type: 'folder'; id: string } | { type: 'list'; id: string } | { type: 'archive' } | { type: 'trash' }
type CalendarMode = 'month' | 'week' | 'day'
type TaskVisualWriteIntent = { operationId: string; update: TaskVisualUpdate }

const dateShort = new Intl.DateTimeFormat('es', { day: 'numeric', month: 'short' })
const dateLong = new Intl.DateTimeFormat('es', { weekday: 'short', day: 'numeric', month: 'short' })

function taskIsOverdue(task: Task) {
  return Boolean(task.due_at && new Date(task.due_at) < new Date() && !['done', 'cancelled'].includes(task.status_detail?.category || 'not_started'))
}

function taskStatus(task: Task): TaskWorkflowStatus | undefined {
  return task.status_detail
}

export function scopeQuery(scope: Scope, activeEnvironmentId = '') {
  const params = new URLSearchParams()
  if (scope.type === 'folder') params.set('folder_id', scope.id)
  if (scope.type === 'list') params.set('list_id', scope.id)
  if (scope.type === 'environment') params.set('environment_id', scope.id)
  if (scope.type === 'all' && activeEnvironmentId) params.set('environment_id', activeEnvironmentId)
  if (scope.type === 'shared') {
    params.set('shared_with_me', 'true')
    if (activeEnvironmentId) params.set('environment_id', activeEnvironmentId)
  }
  if (scope.type === 'trash') {
    params.set('deleted', 'true')
    params.set('include_subtasks', 'true')
  }
	if (scope.type === 'archive') {
		params.set('lifecycle', 'archive')
		params.set('include_closed', 'true')
		if (activeEnvironmentId) params.set('environment_id', activeEnvironmentId)
	}
  return params
}

export function overdueAttentionQuery(currentUserId: string) {
  const params = new URLSearchParams()
  params.set('assigned_to', currentUserId)
  params.set('due', 'overdue')
  params.set('include_closed', 'false')
  params.set('include_subtasks', 'false')
  return params
}

function TaskCard({ task, compact = false, onOpen, onStar }: { task: Task; compact?: boolean; onOpen: () => void; onStar?: () => void }) {
  const overdue = taskIsOverdue(task)
  return <article onClick={onOpen} className={`group cursor-pointer rounded-xl border bg-white transition hover:-translate-y-0.5 hover:border-emerald-200 hover:shadow-md ${compact ? 'p-3' : 'p-3.5'} ${overdue ? 'border-rose-200' : 'border-slate-200'}`}>
		<div className="flex items-start gap-2"><span className="mt-1 h-2.5 w-2.5 shrink-0 rounded-full" style={{ backgroundColor: task.resolved_color || resolveTaskIdentityColor(task.color).color }} /><h4 className={`min-w-0 flex-1 text-sm font-semibold leading-5 ${task.status_detail?.category === 'done' ? 'text-slate-400 line-through' : 'text-slate-800'}`}>{task.title}</h4>{onStar && <button onClick={event => { event.stopPropagation(); onStar() }} className={`rounded p-1 ${task.starred ? 'text-amber-400' : 'text-slate-300 opacity-0 group-hover:opacity-100'}`}><Star className={`h-3.5 w-3.5 ${task.starred ? 'fill-current' : ''}`} /></button>}</div>
    {!compact && task.description && <p className="mt-2 line-clamp-2 text-xs leading-5 text-slate-400">{task.description}</p>}
    <div className="mt-3 flex flex-wrap items-center gap-2 text-[10px]"><span className={`rounded-md px-1.5 py-1 font-semibold ${TASK_PRIORITY_CONFIG[task.priority].bg} ${TASK_PRIORITY_CONFIG[task.priority].color}`}>{TASK_PRIORITY_CONFIG[task.priority].label}</span>{task.due_at && <span className={`flex items-center gap-1 font-medium ${overdue ? 'text-rose-600' : 'text-slate-400'}`}><CalendarDays className="h-3 w-3" />{dateShort.format(new Date(task.due_at))}</span>}{Boolean(task.subtask_count) && <span className="text-slate-400">✓ {task.subtask_done}/{task.subtask_count}</span>}<span className="ml-auto flex h-6 min-w-6 items-center justify-center rounded-full bg-slate-100 px-1.5 font-bold text-slate-500" title={task.assigned_to_name}>{(task.assigned_to_name || '?').slice(0, 2).toUpperCase()}</span></div>
    {!compact && Boolean(task.progress) && <div className="mt-2 h-1 overflow-hidden rounded-full bg-slate-100"><div className="h-full bg-emerald-500" style={{ width: `${task.progress}%` }} /></div>}
  </article>
}

function ListView({ tasks, statuses, allStatuses, onOpen, onStatus, onStar }: { tasks: Task[]; statuses: TaskWorkflowStatus[]; allStatuses: TaskWorkflowStatus[]; onOpen: (task: Task) => void; onStatus: (task: Task, statusId: string) => void; onStar: (task: Task) => void }) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({})
  const containerRef = useRef<HTMLDivElement>(null)
  const [containerWidth, setContainerWidth] = useState(0)
  useEffect(() => {
    const container = containerRef.current
    if (!container) return
    const observer = new ResizeObserver(entries => setContainerWidth(Math.round(entries[0]?.contentRect.width || 0)))
    observer.observe(container)
    return () => observer.disconnect()
  }, [])
  const density = taskListDensity(containerWidth)
  if (!tasks.length) return <EmptyState />
  const sections = statuses.map(status => ({ status, tasks: tasks.filter(task => task.status_id === status.id) })).filter(section => section.tasks.length)
  const orphaned = tasks.filter(task => !statuses.some(status => status.id === task.status_id))
  if (orphaned.length) sections.push({ status: { id: 'other', name: 'Otros', color: '#94a3b8', category: 'not_started', sort_order: 999 } as TaskWorkflowStatus, tasks: orphaned })
  return <div ref={containerRef} data-task-list-density={density} className="space-y-3 pb-8">{sections.map(section => { const isCollapsed = Boolean(collapsed[section.status.id]); const accordion = taskAccordionVisualState(isCollapsed); const regionId = `task-list-status-${section.status.id}`; return <section key={section.status.id} className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
    <button aria-expanded={!isCollapsed} aria-controls={regionId} onClick={() => setCollapsed(current => ({ ...current, [section.status.id]: !current[section.status.id] }))} className="flex w-full items-center gap-2 border-b border-slate-100 px-4 py-3 text-left"><ChevronDown className={`h-4 w-4 text-slate-400 transition-transform duration-200 motion-reduce:transition-none ${accordion.chevronClass}`} /><i className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: section.status.color }} /><span className="text-xs font-bold uppercase tracking-wider text-slate-600">{section.status.name}</span><span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-semibold text-slate-400">{section.tasks.length}</span></button>
    <div ref={node => { if (node) node.inert = isCollapsed }} id={regionId} role="region" aria-label={`Tareas en ${section.status.name}`} aria-hidden={accordion.ariaHidden} className={`grid overflow-hidden transition-[grid-template-rows,opacity] duration-200 ease-out motion-reduce:transition-none ${accordion.contentClass}`}><div className="min-h-0 overflow-hidden"><div className="divide-y divide-slate-100">{section.tasks.map(task => { const allowed = allStatuses.filter(status => status.workflow_id === task.status_detail?.workflow_id).sort((left, right) => left.sort_order - right.sort_order); return <div key={task.id} onClick={() => onOpen(task)} className={`group grid cursor-pointer items-center gap-3 px-4 py-3 hover:bg-slate-50 ${density === 'comfortable' ? 'grid-cols-[minmax(260px,1fr)_minmax(200px,220px)_minmax(150px,180px)_100px_40px]' : density === 'compact' ? 'grid-cols-[minmax(220px,1fr)_minmax(176px,190px)_minmax(120px,150px)_90px_36px]' : 'grid-cols-1'}`}>
      <div className="flex min-w-0 items-center gap-3"><button onClick={event => { event.stopPropagation(); const next = allowed.find(status => status.category === (task.status_detail?.category === 'done' ? 'not_started' : 'done')); if (next) onStatus(task, next.id) }} className={`flex h-5 w-5 shrink-0 items-center justify-center rounded-full border ${task.status_detail?.category === 'done' ? 'border-emerald-500 bg-emerald-500 text-white' : 'border-slate-300 bg-white'}`}>{task.status_detail?.category === 'done' && <Check className="h-3 w-3" />}</button><div className="min-w-0"><p className={`truncate text-sm font-medium ${task.status_detail?.category === 'done' ? 'text-slate-400 line-through' : 'text-slate-700'}`}>{task.title}</p><p className="mt-0.5 truncate text-[10px] text-slate-400">{taskLocationLabel(task)}{task.subtask_count ? ` · ${task.subtask_done}/${task.subtask_count} subtareas` : ''}{density === 'stacked' ? ` · ${task.assigned_to_name || 'Sin responsable'} · ${task.due_at ? dateShort.format(new Date(task.due_at)) : 'Sin fecha'}` : ''}</p></div></div>
      <div onClick={event => event.stopPropagation()}><TaskStatusPicker value={task.status_id || ''} statuses={allowed} compact={density === 'compact'} onChange={statusID => onStatus(task, statusID)} /></div>
      <div className={`items-center gap-2 ${density === 'stacked' ? 'hidden' : 'flex'}`}><span className="flex h-6 w-6 items-center justify-center rounded-full bg-slate-100 text-[9px] font-bold text-slate-500">{(task.assigned_to_name || '?').slice(0,2).toUpperCase()}</span><span className="truncate text-xs text-slate-500">{task.assigned_to_name || 'Sin nombre'}</span></div>
      <span className={`${density === 'stacked' ? 'hidden' : 'block'} text-xs ${taskIsOverdue(task) ? 'font-semibold text-rose-600' : 'text-slate-400'}`}>{task.due_at ? dateShort.format(new Date(task.due_at)) : 'Sin fecha'}</span>
      <button onClick={event => { event.stopPropagation(); onStar(task) }} className={`${density === 'stacked' ? 'hidden' : 'block'} rounded-lg p-2 ${task.starred ? 'text-amber-400' : 'text-slate-300 opacity-0 group-hover:opacity-100'}`}><Star className={`h-4 w-4 ${task.starred ? 'fill-current' : ''}`} /></button>
    </div> })}</div></div></div>
  </section> })}</div>
}

function CalendarView({ tasks, onOpen }: { tasks: Task[]; onOpen: (task: Task) => void }) {
  const [mode, setMode] = useState<CalendarMode>('month')
  const [cursor, setCursor] = useState(new Date())
  const dayTasks = (day: Date) => tasks.filter(task => task.due_at && new Date(task.due_at).toDateString() === day.toDateString())
  const move = (direction: number) => setCursor(value => { const next = new Date(value); if (mode === 'month') next.setMonth(next.getMonth() + direction); else if (mode === 'week') next.setDate(next.getDate() + direction * 7); else next.setDate(next.getDate() + direction); return next })
  const first = new Date(cursor.getFullYear(), cursor.getMonth(), 1)
  const gridStart = new Date(first); gridStart.setDate(1 - ((first.getDay() + 6) % 7))
  const monthDays = Array.from({ length: 42 }, (_, index) => { const date = new Date(gridStart); date.setDate(gridStart.getDate() + index); return date })
  const weekStart = new Date(cursor); weekStart.setDate(cursor.getDate() - ((cursor.getDay() + 6) % 7)); weekStart.setHours(0,0,0,0)
  const weekDays = Array.from({ length: 7 }, (_, index) => { const date = new Date(weekStart); date.setDate(weekStart.getDate() + index); return date })
  return <div className="flex h-full min-h-0 flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
    <header className="flex flex-wrap items-center gap-2 border-b border-slate-200 px-4 py-3"><button onClick={() => move(-1)} className="rounded-lg p-2 text-slate-500 hover:bg-slate-100"><ChevronLeft className="h-4 w-4" /></button><button onClick={() => setCursor(new Date())} className="rounded-lg border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-600">Hoy</button><button onClick={() => move(1)} className="rounded-lg p-2 text-slate-500 hover:bg-slate-100"><ChevronRight className="h-4 w-4" /></button><h3 className="ml-1 text-sm font-bold capitalize text-slate-800">{cursor.toLocaleDateString('es', mode === 'month' ? { month: 'long', year: 'numeric' } : { day: 'numeric', month: 'long', year: 'numeric' })}</h3><div className="ml-auto flex rounded-lg bg-slate-100 p-1">{(['month','week','day'] as CalendarMode[]).map(item => <button key={item} onClick={() => setMode(item)} className={`rounded-md px-2.5 py-1.5 text-[11px] font-semibold ${mode === item ? 'bg-white text-slate-700 shadow-sm' : 'text-slate-400'}`}>{item === 'month' ? 'Mes' : item === 'week' ? 'Semana' : 'Día'}</button>)}</div></header>
    <div className="min-h-0 flex-1 overflow-auto">
      {mode === 'month' && <div className="grid min-h-full grid-cols-7 grid-rows-[32px_repeat(6,minmax(100px,1fr))]">{['Lun','Mar','Mié','Jue','Vie','Sáb','Dom'].map(day => <div key={day} className="flex items-center justify-center border-b border-r border-slate-100 text-[10px] font-bold uppercase text-slate-400">{day}</div>)}{monthDays.map(day => { const items = dayTasks(day); const activeMonth = day.getMonth() === cursor.getMonth(); const today = day.toDateString() === new Date().toDateString(); return <div key={day.toISOString()} className={`min-h-[100px] border-b border-r border-slate-100 p-1.5 ${activeMonth ? 'bg-white' : 'bg-slate-50/70'}`}><div className={`mb-1 flex h-6 w-6 items-center justify-center rounded-full text-[10px] font-semibold ${today ? 'bg-emerald-600 text-white' : activeMonth ? 'text-slate-600' : 'text-slate-300'}`}>{day.getDate()}</div><div className="space-y-1">{items.slice(0,3).map(task => <button key={task.id} onClick={() => onOpen(task)} className="block w-full truncate rounded px-1.5 py-1 text-left text-[10px] font-medium text-white" style={{ backgroundColor: task.status_detail?.color || '#64748b' }}>{task.title}</button>)}{items.length > 3 && <span className="px-1 text-[9px] font-semibold text-slate-400">+{items.length - 3} más</span>}</div></div> })}</div>}
      {mode === 'week' && <div className="grid min-h-full grid-cols-7">{weekDays.map(day => <div key={day.toISOString()} className="border-r border-slate-100"><div className="sticky top-0 border-b border-slate-100 bg-white p-3 text-center"><p className="text-[10px] font-bold uppercase text-slate-400">{day.toLocaleDateString('es',{weekday:'short'})}</p><p className="mt-1 text-lg font-bold text-slate-700">{day.getDate()}</p></div><div className="space-y-2 p-2">{dayTasks(day).map(task => <TaskCard key={task.id} task={task} compact onOpen={() => onOpen(task)} />)}</div></div>)}</div>}
      {mode === 'day' && <div className="mx-auto max-w-3xl p-4"><h3 className="mb-4 text-sm font-bold capitalize text-slate-700">{dateLong.format(cursor)}</h3><div className="space-y-2">{dayTasks(cursor).sort((a,b) => new Date(a.due_at!).getTime()-new Date(b.due_at!).getTime()).map(task => <div key={task.id} className="grid grid-cols-[64px_1fr] items-start gap-3"><span className="pt-3 text-xs font-semibold text-slate-400">{new Date(task.due_at!).toLocaleTimeString('es',{hour:'2-digit',minute:'2-digit'})}</span><TaskCard task={task} onOpen={() => onOpen(task)} /></div>)}{!dayTasks(cursor).length && <div className="rounded-2xl border border-dashed border-slate-300 py-16 text-center text-sm text-slate-400">No hay tareas programadas.</div>}</div></div>}
    </div>
  </div>
}

function EmptyState() {
  return <div className="flex h-full min-h-[300px] flex-col items-center justify-center bg-white p-6 text-center"><div className="rounded-2xl bg-emerald-50 p-4"><Sparkles className="h-7 w-7 text-emerald-600" /></div><h3 className="mt-4 text-base font-bold text-slate-800">Todo listo para empezar</h3><p className="mt-1 max-w-xs text-sm leading-6 text-slate-400">Crea la primera tarea o cambia los filtros para ver el trabajo existente.</p></div>
}

function TaskPageProgress({ loaded, total, hasMore, loadingMore, error, onLoadMore }: { loaded: number; total: number; hasMore: boolean; loadingMore: boolean; error: string; onLoadMore: () => void }) {
  if (!hasMore && !error && loaded >= total) return null
  return <footer data-task-page-progress className="flex min-h-12 shrink-0 flex-wrap items-center justify-center gap-2 border-t border-slate-200 bg-white/95 px-3 py-2 text-[11px] text-slate-500 backdrop-blur">
    <span aria-live="polite">Mostrando <strong className="text-slate-700">{loaded}</strong> de <strong className="text-slate-700">{total}</strong> tareas autorizadas.</span>
    {error && <span role="alert" className="text-rose-600">{error}</span>}
    {(hasMore || error) && <button type="button" disabled={loadingMore || !hasMore} onClick={onLoadMore} className="inline-flex min-h-8 items-center gap-1.5 rounded-lg border border-emerald-200 bg-emerald-50 px-3 font-bold text-emerald-700 transition hover:bg-emerald-100 disabled:cursor-wait disabled:opacity-60">{loadingMore && <Loader2 className="h-3.5 w-3.5 animate-spin" />}{error ? 'Reintentar' : loadingMore ? 'Cargando…' : 'Cargar más'}</button>}
  </footer>
}

function TaskOverdueInbox({ tasks, environments, onOpen, onExit }: { tasks: Task[]; environments: TaskEnvironment[]; onOpen: (task: Task) => void; onExit: () => void }) {
  const groups = Array.from(tasks.reduce((result, task) => {
    const environmentID = task.environment_id || 'unknown'
    const current = result.get(environmentID) || []
    current.push(task)
    result.set(environmentID, current)
    return result
  }, new Map<string, Task[]>()), ([environmentID, rows]) => ({
    environmentID,
    name: environments.find(environment => environment.id === environmentID)?.name || rows[0]?.environment_name || 'Entorno autorizado',
    tasks: rows,
  })).sort((left, right) => left.name.localeCompare(right.name, 'es'))

  return <div data-task-overdue-inbox className="mx-auto w-full max-w-5xl space-y-4 pb-8">
    <div className="flex flex-wrap items-start justify-between gap-3 rounded-2xl border border-rose-200 bg-rose-50 px-4 py-4"><div><p className="text-sm font-black text-rose-900">Tareas que requieren atención</p><p className="mt-1 text-xs leading-5 text-rose-700">Incluye únicamente tareas raíz vencidas, asignadas a ti y visibles en tus Entornos accesibles.</p></div><button type="button" onClick={onExit} className="min-h-10 rounded-xl border border-rose-200 bg-white px-3 text-xs font-bold text-rose-700 hover:bg-rose-100">Volver al Entorno activo</button></div>
    {groups.map(group => <section key={group.environmentID} className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm"><header className="flex items-center justify-between border-b border-slate-200 bg-slate-50/80 px-4 py-3"><div className="min-w-0"><p className="truncate text-sm font-black text-slate-800">{group.name}</p><p className="text-[10px] font-semibold text-slate-400">{group.tasks.length} {group.tasks.length === 1 ? 'tarea vencida' : 'tareas vencidas'}</p></div><span className="flex h-8 min-w-8 items-center justify-center rounded-full bg-rose-100 px-2 text-xs font-black text-rose-700">{group.tasks.length}</span></header><div className="divide-y divide-slate-100">{group.tasks.map(task => <button key={task.id} type="button" onClick={() => onOpen(task)} className="flex w-full items-start gap-3 px-4 py-3.5 text-left transition hover:bg-rose-50/40 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-emerald-400"><span className="mt-1.5 h-2.5 w-2.5 shrink-0 rounded-full" style={{ backgroundColor: task.resolved_color || resolveTaskIdentityColor(task.color).color }} /><span className="min-w-0 flex-1"><span className="block truncate text-sm font-bold text-slate-800">{task.title}</span><span className="mt-1 block truncate text-[11px] text-slate-500">{task.breadcrumbs_visible === false ? 'Compartida contigo' : [task.folder_name, task.list_name].filter(Boolean).join(' / ') || 'Bandeja general'} · {task.assigned_to_name || 'Asignada a ti'}</span></span><span className="shrink-0 rounded-lg bg-rose-100 px-2 py-1 text-[10px] font-black text-rose-700">{task.due_at ? dateShort.format(new Date(task.due_at)) : 'Vencida'}</span></button>)}</div></section>)}
    {!groups.length && <div className="rounded-2xl border border-dashed border-emerald-300 bg-white px-6 py-16 text-center"><Check className="mx-auto h-8 w-8 text-emerald-500" /><p className="mt-3 text-sm font-black text-slate-700">No tienes tareas vencidas visibles</p><p className="mt-1 text-xs text-slate-400">El contador y esta bandeja ya están reconciliados.</p></div>}
  </div>
}

type TrashTarget = { kind: 'task' | 'event' | 'environment' | 'list' | 'folder'; id: string; name: string; version?: number; whiteboardCount?: number }

type ArchiveTarget = { kind: 'environment' | 'list' | 'folder'; id: string; name: string; version?: number }

function ArchivedLocationViews({ scopeType, scopeID, count, onOpen, onError }: {
	scopeType: 'folder' | 'list'
	scopeID: string
	count: number
	onOpen: (view: TaskLocationView) => void
	onError: (message: string) => void
}) {
	const [expanded, setExpanded] = useState(false)
	const [loading, setLoading] = useState(false)
	const [loaded, setLoaded] = useState(false)
	const [views, setViews] = useState<TaskLocationView[]>([])
	const requestGeneration = useRef(0)

	const toggle = async () => {
		const nextExpanded = !expanded
		setExpanded(nextExpanded)
		if (!nextExpanded || loaded || count === 0 || loading) return
		const generation = ++requestGeneration.current
		setLoading(true)
		const result = await collectTaskLocationViews({ scopeType, scopeID, lifecycle: 'archive' })
		if (generation !== requestGeneration.current) return
		if (!result.success || !result.data) {
			onError(result.error || 'No se pudieron cargar las pizarras históricas.')
			setLoading(false)
			return
		}
		if (!result.data.feature_enabled) {
			setViews([])
			setLoaded(true)
			setLoading(false)
			return
		}
		setViews(result.data.location_views)
		setLoaded(true)
		setLoading(false)
	}

	useEffect(() => () => { requestGeneration.current += 1 }, [])

	return <div className="basis-full pl-[52px] sm:basis-auto sm:pl-0">
		<button type="button" aria-expanded={expanded} disabled={count === 0} onClick={() => void toggle()} className="inline-flex min-h-9 items-center gap-1.5 rounded-xl border border-violet-100 bg-violet-50 px-2.5 text-[11px] font-bold text-violet-700 hover:border-violet-200 hover:bg-violet-100 disabled:cursor-default disabled:opacity-55">
			{loading ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <PenTool className="h-3.5 w-3.5" />}Pizarras ({count})<ChevronDown className={`h-3.5 w-3.5 transition-transform motion-reduce:transition-none ${expanded ? 'rotate-180' : ''}`} />
		</button>
		{expanded && count > 0 && <div className="mt-2 min-w-[240px] overflow-hidden rounded-xl border border-violet-100 bg-white shadow-lg">
			{views.map(view => <button key={view.id} type="button" onClick={() => onOpen(view)} className="flex min-h-11 w-full items-center gap-2 border-b border-slate-100 px-3 text-left text-xs font-semibold text-slate-700 last:border-b-0 hover:bg-violet-50 focus:outline-none focus:ring-2 focus:ring-inset focus:ring-violet-400"><PenTool className="h-3.5 w-3.5 shrink-0 text-violet-500" /><span className="min-w-0 flex-1 truncate">{view.resource.whiteboard.name}</span><span className="rounded-md bg-amber-50 px-1.5 py-0.5 text-[9px] font-black uppercase text-amber-700">Solo lectura</span></button>)}
			{loaded && !views.length && <p className="px-3 py-3 text-xs text-slate-400">Ya no hay pizarras visibles en esta ubicación.</p>}
		</div>}
	</div>
}

function ArchiveView({ environment, folders, rootLists, tasks, onOpenTask, onOpenLocationView, onChanged, onEnvironmentChanged, onEnvironmentRemoved, onError }: {
	environment?: TaskEnvironment
	folders: TaskFolder[]
	rootLists: TaskList[]
	tasks: Task[]
	onOpenTask: (id: string) => void
	onOpenLocationView: (view: TaskLocationView) => void
	onChanged: () => Promise<boolean | void>
	onEnvironmentChanged: (environment: TaskEnvironment) => void
  onEnvironmentRemoved: (environmentID: string) => Promise<void>
	onError: (message: string) => void
}) {
	const [pending, setPending] = useState('')
	const [trashTarget, setTrashTarget] = useState<ArchiveTarget | null>(null)
	const [trashError, setTrashError] = useState('')
	const lists = [...rootLists, ...folders.flatMap(folder => folder.lists)]
	const historicalFolders = folders.filter(folder => Boolean(folder.archived_at) || Boolean(environment?.archived_at))
	const historicalLists = lists.filter(list => Boolean(list.archived_at) || Boolean(environment?.archived_at))
	const restore = async (target: ArchiveTarget) => {
		if (pending) return
		const key = `restore-${target.kind}:${target.id}`
		setPending(key)
		const endpoint = target.kind === 'environment'
			? `/api/tasks/environments/${target.id}/unarchive`
			: `/api/tasks/${target.kind === 'folder' ? 'folders' : 'lists'}/${target.id}/unarchive`
		const payload = target.kind === 'environment'
			? { version: target.version, operation_id: crypto.randomUUID() }
			: { operation_id: crypto.randomUUID() }
		const result = await apiPost<{ environment?: TaskEnvironment }>(endpoint, payload)
		if (!result.success) onError(result.error || 'No se pudo restaurar el elemento histórico.')
		else {
			if (result.data?.environment) onEnvironmentChanged(result.data.environment)
			await onChanged()
		}
		setPending('')
	}
	const row = (item: TaskFolder | TaskList, kind: 'folder' | 'list') => {
		const archivedOwn = Boolean(item.archived_at)
		const canTrash = taskContainerCanManageStructure(item) && !('is_default' in item && item.is_default)
		return <div key={`${kind}:${item.id}`} className="flex flex-wrap items-center gap-3 px-4 py-3.5 sm:px-5"><span className="flex h-10 w-10 items-center justify-center rounded-xl" style={{ color: item.color, backgroundColor: `${item.color}18` }}><TaskContainerIcon value={kind === 'folder' ? 'folder' : item.icon} className="h-4 w-4" /></span><div className="min-w-[180px] flex-1"><p className="truncate text-sm font-semibold text-slate-700">{item.name}</p><p className="mt-0.5 text-[10px] text-slate-400">{kind === 'folder' ? `${(item as TaskFolder).lists.length} listas` : 'Lista'} · {item.completed_task_count || 0} completadas · {item.cancelled_task_count || 0} canceladas</p></div><ArchivedLocationViews scopeType={kind} scopeID={item.id} count={taskContainerWhiteboardCount(item.whiteboard_count)} onOpen={onOpenLocationView} onError={onError} />{archivedOwn && <button disabled={Boolean(pending) || Boolean(environment?.archived_at)} title={environment?.archived_at ? 'Restaura primero el Entorno' : 'Restaurar'} onClick={() => void restore({ kind, id: item.id, name: item.name })} className="flex items-center gap-1.5 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs font-bold text-emerald-700 disabled:cursor-not-allowed disabled:opacity-40"><RotateCcw className="h-3.5 w-3.5" />Restaurar</button>}<button disabled={Boolean(pending) || !canTrash} title={canTrash ? 'Eliminar estructura y elegir qué hacer con su contenido' : 'Necesitas Administrar este elemento'} onClick={() => { setTrashError(''); setTrashTarget({ kind, id: item.id, name: item.name }) }} className="rounded-xl px-3 py-2 text-xs font-bold text-rose-600 hover:bg-rose-50 disabled:cursor-not-allowed disabled:opacity-35">Eliminar…</button></div>
	}
	return <div className="space-y-3">
		<section className="rounded-2xl border border-amber-200 bg-amber-50/70 p-4 shadow-sm"><div className="flex flex-wrap items-start gap-3"><ArchiveRestore className="mt-0.5 h-5 w-5 shrink-0 text-amber-700" /><div className="min-w-[220px] flex-1"><h3 className="text-sm font-black text-amber-950">Histórico · solo lectura</h3><p className="mt-1 text-xs leading-5 text-amber-800">Las tareas cerradas, comentarios, actividad y adjuntos se conservan. Crear, editar, arrastrar o comentar está deshabilitado.</p></div>{environment?.archived_at && <button disabled={Boolean(pending)} onClick={() => void restore({ kind: 'environment', id: environment.id, name: environment.name, version: environment.version })} className="flex items-center gap-1.5 rounded-xl bg-emerald-600 px-3 py-2 text-xs font-black text-white disabled:opacity-40"><RotateCcw className="h-3.5 w-3.5" />Restaurar Entorno</button>}{environment?.archived_at && <button disabled={Boolean(pending) || !taskEnvironmentCanRemove(environment)} title="Consultar contenido y eliminar el Entorno" onClick={() => { setTrashError(''); setTrashTarget({ kind: 'environment', id: environment.id, name: environment.name, version: environment.version }) }} className="rounded-xl px-3 py-2 text-xs font-black text-rose-700 hover:bg-rose-100 disabled:opacity-35">Eliminar…</button>}</div></section>
		<section className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm"><header className="border-b border-slate-100 px-4 py-3"><h3 className="text-sm font-black text-slate-900">Estructura histórica</h3><p className="mt-1 text-xs text-slate-400">{historicalFolders.length} carpetas · {historicalLists.length} listas</p></header><div className="divide-y divide-slate-100">{historicalFolders.map(folder => row(folder, 'folder'))}{historicalLists.map(list => row(list, 'list'))}{!historicalFolders.length && !historicalLists.length && <p className="px-4 py-10 text-center text-sm text-slate-400">No hay carpetas ni listas archivadas en este Entorno.</p>}</div></section>
		<section className="overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm"><header className="border-b border-slate-100 px-4 py-3"><h3 className="text-sm font-black text-slate-900">Tareas conservadas</h3><p className="mt-1 text-xs text-slate-400">Solo completadas o canceladas · {tasks.length} visibles</p></header><div className="divide-y divide-slate-100">{tasks.map(task => <button key={task.id} type="button" onClick={() => onOpenTask(task.id)} className="flex w-full items-center gap-3 px-4 py-3 text-left hover:bg-slate-50"><i className="h-2.5 w-2.5 rounded-full" style={{ backgroundColor: task.resolved_color || resolveTaskIdentityColor(task.color).color }} /><span className="min-w-0 flex-1"><span className="block truncate text-sm font-semibold text-slate-700">{task.title}</span><span className="mt-0.5 block truncate text-[10px] text-slate-400">{taskLocationLabel(task)} · {task.status_detail?.name || task.status}</span></span><ChevronRight className="h-4 w-4 text-slate-300" /></button>)}{!tasks.length && <p className="px-4 py-10 text-center text-sm text-slate-400">No hay tareas históricas visibles.</p>}</div></section>
    {trashTarget && <TaskContainerRemovalDialog key={`${trashTarget.kind}:${trashTarget.id}`} type={trashTarget.kind} item={{ id: trashTarget.id, name: trashTarget.name, environment_id: environment?.id }} onClose={() => setTrashTarget(null)} onSaved={async () => { if (trashTarget.kind === 'environment') { await onEnvironmentRemoved(trashTarget.id); return }; if (await onChanged() === false) throw new Error('La eliminación se guardó, pero no se pudo actualizar el Archivo.') }} />}
	</div>
}

function TrashView({ tasks, environmentId, onChanged, onError, onNotice }: { tasks: Task[]; environmentId: string; onChanged: () => Promise<void>; onError: (message: string) => void; onNotice: (message: string) => void }) {
  const [tab, setTab] = useState<'tasks' | 'events' | 'containers'>('tasks')
  const [policy, setPolicy] = useState<TaskTrashPolicy>({ retention_days: 30, can_manage: false })
  const [containers, setContainers] = useState<TaskTrashContainer[]>([])
	const [events, setEvents] = useState<WorkEvent[]>([])
  const [loadingMeta, setLoadingMeta] = useState(true)
  const [pending, setPending] = useState('')
  const [purgeTarget, setPurgeTarget] = useState<TrashTarget | null>(null)
  const [purgeError, setPurgeError] = useState('')
  const [customDays, setCustomDays] = useState('30')

  const loadMeta = useCallback(async () => {
    setLoadingMeta(true)
		const [policyResult, containerResult, environmentResult, eventResult] = await Promise.all([
      apiGet<TaskTrashPolicy>('/api/tasks/trash-policy'),
      apiGet<{ containers: TaskTrashContainer[] }>(`/api/tasks/trash/containers?environment_id=${encodeURIComponent(environmentId)}`),
			apiGet<{ environments: TaskTrashContainer[] }>('/api/tasks/trash/environments'),
			apiGet<{ events: WorkEvent[] }>(`/api/tasks/events/trash?environment_id=${encodeURIComponent(environmentId)}`),
    ])
    if (policyResult.success && policyResult.data) {
      setPolicy(policyResult.data)
      if (policyResult.data.retention_days !== null) setCustomDays(String(policyResult.data.retention_days))
    } else onError(policyResult.error || 'No se pudo cargar la política de Papelera.')
		if (containerResult.success && environmentResult.success) setContainers([...(environmentResult.data?.environments || []), ...(containerResult.data?.containers || [])])
    else onError(containerResult.error || 'No se pudieron cargar las listas y carpetas archivadas.')
		if (eventResult.success) setEvents(eventResult.data?.events || [])
		else onError(eventResult.error || 'No se pudieron cargar los eventos en Papelera.')
    setLoadingMeta(false)
  }, [environmentId, onError])
  useEffect(() => { void loadMeta() }, [loadMeta])
  useEffect(() => subscribeWebSocket(raw => {
    const message = raw as { event?: string; data?: { action?: string } }
		if (['work_event_update', 'work_event_invitation'].includes(message.event || '')) { void loadMeta(); return }
		if (message.event !== 'task_update') return
		if (['trash_policy_updated', 'environment_trashed', 'environment_restored', 'environment_purged', 'container_removed', 'container_restored', 'folder_trashed', 'folder_restored', 'folder_purged', 'list_trashed', 'list_restored', 'list_purged', 'deleted', 'restored', 'task_purged'].includes(message.data?.action || '')) void loadMeta()
  }), [loadMeta])

  const nextForTask = (task: Task) => {
    if (!task.deleted_at || policy.retention_days === null) return null
    return new Date(new Date(task.deleted_at).getTime() + policy.retention_days * 86_400_000)
  }
  const taskCanPurge = (task: Task) => {
    const next = nextForTask(task)
    return Boolean(next && next.getTime() <= Date.now())
  }
  const timing = (next?: Date | string | null) => {
    if (policy.retention_days === null) return 'Conservación permanente'
    if (!next) return `Retención de ${policy.retention_days} días`
    const date = typeof next === 'string' ? new Date(next) : next
    const remaining = Math.ceil((date.getTime() - Date.now()) / 86_400_000)
    return remaining <= 0 ? 'Elegible para eliminación permanente' : `${remaining} día${remaining === 1 ? '' : 's'} restante${remaining === 1 ? '' : 's'}`
  }
  const restoreTask = async (task: Task) => {
    const key = `restore-task:${task.id}`; if (pending) return; setPending(key)
    const result = await apiPost(`/api/tasks/${task.id}/restore`, { operation_id: crypto.randomUUID() })
    if (result.success) await Promise.all([onChanged(), loadMeta()]); else onError(result.error || 'No se pudo restaurar la tarea.')
    setPending('')
  }
  const restoreContainer = async (item: TaskTrashContainer) => {
    const key = `restore-${item.type}:${item.id}`; if (pending) return; setPending(key)
		const endpoint = item.type === 'environment' ? `/api/tasks/environments/${item.id}/trash/restore` : `/api/tasks/${item.type === 'folder' ? 'folders' : 'lists'}/${item.id}/restore`
		const result = await apiPost(endpoint, { version: item.version, restore_contents: item.type !== 'environment', operation_id: crypto.randomUUID() })
		if (result.success) await Promise.all([onChanged(), loadMeta()]); else onError(result.error || `No se pudo restaurar ${item.type === 'environment' ? 'el Entorno' : item.type === 'folder' ? 'la carpeta' : 'la lista'}.`)
    setPending('')
  }
	const restoreEvent = async (event: WorkEvent) => {
		const key = `restore-event:${event.id}`; if (pending) return; setPending(key)
		const result = await apiPost(`/api/tasks/events/${event.id}/restore`, { version: event.version, operation_id: crypto.randomUUID() })
		if (result.success) await Promise.all([onChanged(), loadMeta()]); else onError(result.error || 'No se pudo restaurar el evento.')
		setPending('')
	}
  const savePolicy = async (value: number | null) => {
    if (!policy.can_manage || pending || (value !== null && (value < 7 || value > 365))) return
    setPending('policy')
    const result = await apiPut<TaskTrashPolicy>('/api/tasks/trash-policy', { retention_days: value })
    if (result.success && result.data) { setPolicy(result.data); if (value !== null) setCustomDays(String(value)); await loadMeta() }
    else onError(result.error || 'No se pudo actualizar la retención.')
    setPending('')
  }
  const purge = async () => {
    if (!purgeTarget || pending) return
    const key = `purge-${purgeTarget.kind}:${purgeTarget.id}`; setPending(key); setPurgeError('')
		const endpoint = purgeTarget.kind === 'task' ? `/api/tasks/${purgeTarget.id}/purge` : purgeTarget.kind === 'event' ? `/api/tasks/events/${purgeTarget.id}/purge` : purgeTarget.kind === 'environment' ? `/api/tasks/environments/${purgeTarget.id}/purge` : `/api/tasks/${purgeTarget.kind === 'folder' ? 'folders' : 'lists'}/${purgeTarget.id}/purge`
		const result = await apiDelete<{ purged?: { tasks?: number; lists?: number; folders?: number; environments?: number; whiteboards?: number }; whiteboards?: number }>(endpoint, purgeTarget.kind === 'event' ? { exact_title: purgeTarget.name, version: purgeTarget.version || events.find(event => event.id === purgeTarget.id)?.version, operation_id: crypto.randomUUID() } : { confirmation_name: purgeTarget.name, operation_id: crypto.randomUUID() })
    if (result.success) {
			const purgedWhiteboards = taskPurgedWhiteboardCount(result.data)
			setPurgeTarget(null)
			if (purgedWhiteboards > 0) onNotice(`Eliminación completada: también se eliminaron ${purgedWhiteboards} pizarra${purgedWhiteboards === 1 ? '' : 's'} contextual${purgedWhiteboards === 1 ? '' : 'es'} de forma segura.`)
			await Promise.all([onChanged(), loadMeta()])
		}
    else setPurgeError(result.error || 'No se pudo eliminar permanentemente. Reintenta.')
    setPending('')
  }

  return <div className="min-h-full overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
    <div className="border-b border-slate-100 px-4 py-4 sm:px-5"><div className="flex flex-wrap items-start justify-between gap-3"><div><h3 className="text-sm font-black text-slate-900">Papelera de Clarin Work</h3><p className="mt-1 max-w-2xl text-xs leading-5 text-slate-500">Solo una acción explícita de “Mover a Papelera” inicia la retención. Las tareas completadas permanecen en sus listas sin plazo de eliminación.</p></div><div className="flex items-center gap-2 rounded-xl bg-emerald-50 px-3 py-2 text-[11px] font-bold text-emerald-700"><ShieldCheck className="h-4 w-4" />{policy.retention_days === null ? 'Nunca eliminar' : `${policy.retention_days} días de retención`}</div></div>
      {policy.can_manage && <div className="mt-4 flex flex-wrap items-center gap-2 rounded-2xl border border-slate-100 bg-slate-50 p-2.5"><span className="mr-1 text-[10px] font-black uppercase tracking-[.12em] text-slate-400">Política de la cuenta</span>{[7, 30, 90, 180, 365].map(value => <button key={value} disabled={pending === 'policy'} onClick={() => void savePolicy(value)} className={`rounded-xl px-3 py-2 text-xs font-bold transition ${policy.retention_days === value ? 'bg-slate-900 text-white shadow-sm' : 'bg-white text-slate-500 hover:text-slate-800'}`}>{value} días</button>)}<button disabled={pending === 'policy'} onClick={() => void savePolicy(null)} className={`rounded-xl px-3 py-2 text-xs font-bold transition ${policy.retention_days === null ? 'bg-slate-900 text-white shadow-sm' : 'bg-white text-slate-500 hover:text-slate-800'}`}>Nunca</button><div className="ml-auto flex items-center gap-1.5"><input aria-label="Días de retención personalizados" type="number" min={7} max={365} value={customDays} onChange={event => setCustomDays(event.target.value)} className="h-9 w-20 rounded-xl border border-slate-200 bg-white px-2 text-center text-xs font-bold text-slate-700 outline-none focus:border-emerald-400" /><button disabled={pending === 'policy' || Number(customDays) < 7 || Number(customDays) > 365} onClick={() => void savePolicy(Number(customDays))} className="h-9 rounded-xl border border-slate-200 bg-white px-3 text-xs font-bold text-slate-600 hover:border-emerald-200 hover:text-emerald-700 disabled:opacity-30">Aplicar</button></div></div>}
    </div>
		<div className="flex overflow-x-auto border-b border-slate-100 bg-slate-50/60 px-4 pt-2 sm:px-5"><button onClick={() => setTab('tasks')} className={`flex items-center gap-2 border-b-2 px-3 py-2.5 text-xs font-bold ${tab === 'tasks' ? 'border-emerald-500 text-emerald-700' : 'border-transparent text-slate-400'}`}><ListTodo className="h-4 w-4" />Tareas <span className="rounded-full bg-white px-2 py-0.5 text-[10px] text-slate-500">{tasks.length}</span></button><button onClick={() => setTab('events')} className={`flex items-center gap-2 border-b-2 px-3 py-2.5 text-xs font-bold ${tab === 'events' ? 'border-emerald-500 text-emerald-700' : 'border-transparent text-slate-400'}`}><CalendarDays className="h-4 w-4" />Eventos <span className="rounded-full bg-white px-2 py-0.5 text-[10px] text-slate-500">{events.length}</span></button><button onClick={() => setTab('containers')} className={`flex items-center gap-2 border-b-2 px-3 py-2.5 text-xs font-bold ${tab === 'containers' ? 'border-emerald-500 text-emerald-700' : 'border-transparent text-slate-400'}`}><FolderOpen className="h-4 w-4" />Estructuras <span className="rounded-full bg-white px-2 py-0.5 text-[10px] text-slate-500">{containers.length}</span></button></div>
		{tab === 'tasks' ? <div className="divide-y divide-slate-100">{tasks.map(task => { const next = nextForTask(task); const canPurge = taskCanPurge(task); return <div key={task.id} className={`flex flex-wrap items-center gap-3 px-4 py-3.5 sm:px-5 ${task.parent_task_id ? 'pl-8 sm:pl-10' : ''}`}><div className="rounded-xl bg-slate-100 p-2"><Trash2 className="h-4 w-4 text-slate-400" /></div><div className="min-w-[180px] flex-1"><p className="truncate text-sm font-semibold text-slate-700">{task.title}</p><p className="mt-0.5 text-[10px] text-slate-400">{task.parent_task_id ? 'Subtarea' : task.list_name || 'Bandeja general'} · movida {task.deleted_at ? dateShort.format(new Date(task.deleted_at)) : ''}</p></div><div className={`flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[10px] font-bold ${canPurge ? 'bg-amber-50 text-amber-700' : 'bg-slate-50 text-slate-500'}`}><Clock3 className="h-3.5 w-3.5" />{timing(next)}</div><button disabled={Boolean(pending)} onClick={() => void restoreTask(task)} className="flex items-center gap-1.5 rounded-xl border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-600 hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-700 disabled:opacity-40"><RotateCcw className="h-3.5 w-3.5" /> Restaurar</button>{policy.can_manage && canPurge && <button disabled={Boolean(pending)} onClick={() => { setPurgeError(''); setPurgeTarget({ kind: 'task', id: task.id, name: task.title }) }} className="rounded-xl px-3 py-2 text-xs font-bold text-rose-600 hover:bg-rose-50 disabled:opacity-40">Eliminar permanentemente</button>}</div>})}{!tasks.length && <div className="py-16 text-center"><ArchiveRestore className="mx-auto h-8 w-8 text-slate-300" /><p className="mt-3 text-sm font-semibold text-slate-500">No hay tareas en Papelera.</p></div>}</div> : tab === 'events' ? <div className="divide-y divide-slate-100">{events.map(event => { const next = event.deleted_at && policy.retention_days !== null ? new Date(new Date(event.deleted_at).getTime() + policy.retention_days * 86_400_000) : null; const canPurge = Boolean(next && next.getTime() <= Date.now()); return <div key={event.id} className="flex flex-wrap items-center gap-3 px-4 py-3.5 sm:px-5"><div className="rounded-xl p-2" style={{ color: event.resolved_color, backgroundColor: `${event.resolved_color}18` }}><CalendarDays className="h-4 w-4" /></div><div className="min-w-[180px] flex-1"><p className="truncate text-sm font-semibold text-slate-700">{event.title}</p><p className="mt-0.5 text-[10px] text-slate-400">Evento · {event.list_visible ? event.list_name : 'Invitación compartida'} · movido {event.deleted_at ? dateShort.format(new Date(event.deleted_at)) : ''}</p></div><div className={`flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[10px] font-bold ${canPurge ? 'bg-amber-50 text-amber-700' : 'bg-slate-50 text-slate-500'}`}><Clock3 className="h-3.5 w-3.5" />{timing(next)}</div><button disabled={Boolean(pending) || !event.capabilities.can_restore} onClick={() => void restoreEvent(event)} className="flex items-center gap-1.5 rounded-xl border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-600 hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-700 disabled:opacity-40"><RotateCcw className="h-3.5 w-3.5" /> Restaurar</button>{policy.can_manage && canPurge && <button disabled={Boolean(pending)} onClick={() => { setPurgeError(''); setPurgeTarget({ kind: 'event', id: event.id, name: event.title }) }} className="rounded-xl px-3 py-2 text-xs font-bold text-rose-600 hover:bg-rose-50 disabled:opacity-40">Eliminar permanentemente</button>}</div>})}{!events.length && <div className="py-16 text-center"><CalendarDays className="mx-auto h-8 w-8 text-slate-300" /><p className="mt-3 text-sm font-semibold text-slate-500">No hay eventos en Papelera.</p></div>}</div> : <div className="divide-y divide-slate-100">{containers.map(item => <div key={`${item.type}:${item.id}`} className="flex flex-wrap items-center gap-3 px-4 py-3.5 sm:px-5"><div className="flex h-10 w-10 items-center justify-center rounded-xl" style={{ color: item.color, backgroundColor: `${item.color}18` }}><TaskContainerIcon value={item.icon} className="h-4 w-4" /></div><div className="min-w-[180px] flex-1"><p className="truncate text-sm font-semibold text-slate-700">{item.name}</p><p className="mt-0.5 text-[10px] text-slate-400">{item.type === 'environment' ? `Entorno · ${item.list_count} lista${item.list_count === 1 ? '' : 's'}` : item.type === 'folder' ? `Carpeta · ${item.list_count} lista${item.list_count === 1 ? '' : 's'}` : `Lista${item.original_folder_name ? ` · ${item.original_folder_name}` : ' · nivel principal'}`} · {item.task_count} tarea{item.task_count === 1 ? '' : 's'} · {item.whiteboard_count || 0} pizarra{item.whiteboard_count === 1 ? '' : 's'}{item.archived_at ? ' · vuelve al Archivo al restaurar' : ''}</p></div><div className={`flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[10px] font-bold ${item.can_purge ? 'bg-amber-50 text-amber-700' : 'bg-slate-50 text-slate-500'}`}><Clock3 className="h-3.5 w-3.5" />{timing(item.next_eligible_at)}</div><button disabled={Boolean(pending) || item.restore_blocked} title={item.restore_blocked ? 'Restaura primero la carpeta original' : 'Restaurar'} onClick={() => void restoreContainer(item)} className="flex items-center gap-1.5 rounded-xl border border-slate-200 px-3 py-2 text-xs font-semibold text-slate-600 hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-700 disabled:cursor-not-allowed disabled:opacity-35"><RotateCcw className="h-3.5 w-3.5" /> Restaurar</button>{policy.can_manage && item.can_purge && <button disabled={Boolean(pending)} onClick={() => { setPurgeError(''); setPurgeTarget({ kind: item.type, id: item.id, name: item.name, whiteboardCount: item.whiteboard_count || 0 }) }} className="rounded-xl px-3 py-2 text-xs font-bold text-rose-600 hover:bg-rose-50 disabled:opacity-40">Eliminar permanentemente</button>}</div>)}{!containers.length && !loadingMeta && <div className="py-16 text-center"><FolderOpen className="mx-auto h-8 w-8 text-slate-300" /><p className="mt-3 text-sm font-semibold text-slate-500">No hay Entornos, listas ni carpetas en Papelera.</p></div>}</div>}
		<TaskDestructiveConfirmDialog open={Boolean(purgeTarget)} permanent title={`Eliminar ${purgeTarget?.kind === 'environment' ? 'Entorno' : purgeTarget?.kind === 'folder' ? 'carpeta' : purgeTarget?.kind === 'list' ? 'lista' : purgeTarget?.kind === 'event' ? 'evento' : 'tarea'} permanentemente`} description={taskContainerPurgeDescription(purgeTarget?.whiteboardCount)} actionLabel="Eliminar permanentemente" confirmationName={purgeTarget?.name} busy={pending.startsWith('purge-')} error={purgeError} onClose={() => { if (!pending.startsWith('purge-')) { setPurgeTarget(null); setPurgeError('') } }} onConfirm={() => void purge()} />
  </div>
}

export default function TaskWorkspace() {
  const { isOffline, requireOnline } = useClarinRuntime()
  const [attentionOverdue, setAttentionOverdue] = useState(() => typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('attention') === 'overdue')
  const [myWorkActive, setMyWorkActive] = useState(() => typeof window !== 'undefined' && new URLSearchParams(window.location.search).get('attention') === 'my-work')
  const [pendingAttentionTaskId, setPendingAttentionTaskId] = useState<string | null>(null)
  const [environments, setEnvironments] = useState<TaskEnvironment[]>([])
  const [activeEnvironmentId, setActiveEnvironmentId] = useState('')
  const [canCreateEnvironment, setCanCreateEnvironment] = useState(false)
  const [environmentIndexReady, setEnvironmentIndexReady] = useState(false)
  const initialTaskLinkHandled = useRef(false)
  const [folders, setFolders] = useState<TaskFolder[]>([])
  const [rootLists, setRootLists] = useState<TaskList[]>([])
  const [hierarchyPhase, setHierarchyPhase] = useState<TaskHierarchyLoadPhase>('idle')
  const [hierarchyError, setHierarchyError] = useState('')
  const [folderNextCursor, setFolderNextCursor] = useState<string | null>(null)
  const [rootListNextCursor, setRootListNextCursor] = useState<string | null>(null)
  const [hierarchyMoreLoading, setHierarchyMoreLoading] = useState({ folders: false, lists: false })
  const [folderChildrenState, setFolderChildrenState] = useState<Record<string, TaskFolderChildrenState>>({})
  const [workflows, setWorkflows] = useState<TaskWorkflow[]>([])
  const [users, setUsers] = useState<TaskAccountUser[]>([])
  const [currentUserId, setCurrentUserId] = useState('')
  const [currentAccountId, setCurrentAccountId] = useState('')
  const [tasks, setTasks] = useState<Task[]>([])
  const [summary, setSummary] = useState<TaskWorkSummary | null>(null)
  const summaryQueryRef = useRef('')
  const [taskTotal, setTaskTotal] = useState(0)
  const [taskNextCursor, setTaskNextCursor] = useState<string | null>(null)
  const [taskLoadingMore, setTaskLoadingMore] = useState(false)
  const [taskLoadMoreError, setTaskLoadMoreError] = useState('')
  const [gantt, setGantt] = useState<TaskGanttData>({ tasks: [], dependencies: [], critical_task_ids: [], slack_minutes: {}, unscheduled_count: 0 })
  const [scope, setScope] = useState<Scope>({ type: 'all' })
  const activeScopeRef = useRef(scope)
  activeScopeRef.current = scope
  const [sharedScopeLabel, setSharedScopeLabel] = useState('')
  const [sharedHubRevision, setSharedHubRevision] = useState(0)
  const [view, setView] = useState<TaskViewMode>(() => typeof window === 'undefined' ? 'list' : normalizeTaskBuiltinView(localStorage.getItem('tasks:view')))
  const [locationViews, setLocationViews] = useState<TaskLocationView[]>([])
  const [activeLocationView, setActiveLocationView] = useState<TaskLocationView | null>(null)
  const [locationViewsFeatureEnabled, setLocationViewsFeatureEnabled] = useState(false)
  const [locationViewsLoading, setLocationViewsLoading] = useState(false)
  const [locationViewSecurityBlock, setLocationViewSecurityBlock] = useState<string | null>(null)
  const [search, setSearch] = useState('')
  const [searchOpen, setSearchOpen] = useState(false)
  const [workspaceWidth, setWorkspaceWidth] = useState(0)
  const [mainWidth, setMainWidth] = useState(0)
  const mainRef = useRef<HTMLElement>(null)
  const searchTrigger = useRef<HTMLButtonElement>(null)
  const createMenuTrigger = useRef<HTMLButtonElement>(null)
  const [taskNavigationWidth, setTaskNavigationWidth] = useState(0)
  const [debouncedSearch, setDebouncedSearch] = useDebouncedValue(search.trim())
  const [filters, setFilters] = useState<TaskFilters>(EMPTY_TASK_FILTERS)
  const [collapsedStatusIds, setCollapsedStatusIds] = useState<string[]>([])
  const [groupBy, setGroupBy] = useState<TaskGroupBy>(() => typeof window === 'undefined' ? 'status' : (localStorage.getItem('tasks:list-group-by') as TaskGroupBy) || 'status')
  const [groupDirection, setGroupDirection] = useState<TaskGroupDirection>(() => typeof window === 'undefined' ? 'asc' : (localStorage.getItem('tasks:list-group-direction') as TaskGroupDirection) || 'asc')
  const [collapsedGroupKeys, setCollapsedGroupKeys] = useState<string[]>(() => {
    if (typeof window === 'undefined') return []
    try { return JSON.parse(localStorage.getItem('tasks:list-collapsed-groups') || '[]') as string[] } catch { return [] }
  })
  const [subtaskDisplayMode, setSubtaskDisplayMode] = useState<TaskSubtaskDisplayMode>('collapsed')
  const [subtaskRealtimeEvent, setSubtaskRealtimeEvent] = useState<{ task: Task; action: string; operationID?: string } | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [taskMutationFailures, setTaskMutationFailures] = useState<Record<string, TaskMutationFailure>>({})
  const [latestTaskMutationFailureId, setLatestTaskMutationFailureId] = useState('')
  const [notice, setNotice] = useState('')
  const [recentlyCreatedTaskId, setRecentlyCreatedTaskId] = useState('')
  const [sidebarOpen, setSidebarOpen] = useState(false)
  const [sidebarCollapsed, setSidebarCollapsed] = useState(false)
  const [taskDragActiveState, setTaskDragActiveState] = useState(false)
  const [taskDropTarget, setTaskDropTarget] = useState<TaskExternalDropTarget | null>(null)
  const boardSidebarWasCollapsedRef = useRef(false)
  const [navOverflow, setNavOverflow] = useState({ top: false, bottom: false })
  const [editorOpen, setEditorOpen] = useState(false)
  const [calendarOpenRequest, setCalendarOpenRequest] = useState<CalendarOpenRequest | null>(null)
  const [createMenuOpen, setCreateMenuOpen] = useState(false)
  const [editingTask, setEditingTask] = useState<Task | null>(null)
  const [subtaskParent, setSubtaskParent] = useState<Task | null>(null)
  const [createStatusId, setCreateStatusId] = useState('')
  const [createDraft, setCreateDraft] = useState<TaskInlineDraft | null>(null)
  const [subtaskDraftResetToken, setSubtaskDraftResetToken] = useState(0)
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null)
  const [taskProjection, setTaskProjection] = useState<Task | null>(null)
  const [structureOpen, setStructureOpen] = useState(false)
  const [environmentWindowOpen, setEnvironmentWindowOpen] = useState(false)
  const [environmentWindowTarget, setEnvironmentWindowTarget] = useState<TaskEnvironment | null>(null)
  const [environmentRemovalTarget, setEnvironmentRemovalTarget] = useState<TaskEnvironment | null>(null)
  const environmentWindowTargetRef = useRef(environmentWindowTarget)
  environmentWindowTargetRef.current = environmentWindowTarget
  const activeEnvironmentIDRef = useRef(activeEnvironmentId)
  activeEnvironmentIDRef.current = activeEnvironmentId
  const removedEnvironmentIDs = useRef(new Set<string>())
  const environmentIndexRequest = useRef({ generation: 0, controller: null as AbortController | null })
  const environmentInventoryTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const refreshEnvironmentIndexRef = useRef<() => Promise<boolean | undefined>>(async () => undefined)
  const scheduleEnvironmentInventory = useCallback(() => {
    if (environmentInventoryTimer.current) clearTimeout(environmentInventoryTimer.current)
    environmentInventoryTimer.current = setTimeout(() => { environmentInventoryTimer.current = null; void refreshEnvironmentIndexRef.current() }, 120)
  }, [])
  const [structureReady, setStructureReady] = useState(false)
  const refreshTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const structureSequence = useRef(0)
  const loadSequence = useRef(0)
  const taskLoadAbortRef = useRef<AbortController | null>(null)
  const taskMoreAbortRef = useRef<AbortController | null>(null)
  const structureAbortRef = useRef<AbortController | null>(null)
  const hierarchyPageAbortRef = useRef(new Map<string, AbortController>())
  const locationViewAbortRef = useRef<AbortController | null>(null)
  const locationViewGenerationRef = useRef(0)
  const locationViewMutationGenerationRef = useRef(0)
  const locationViewRouteAbortRef = useRef<AbortController | null>(null)
  const locationViewRouteGenerationRef = useRef(0)
  const environmentsRef = useRef<TaskEnvironment[]>(environments)
  environmentsRef.current = environments
	const locationViewsRef = useRef<TaskLocationView[]>(locationViews)
	locationViewsRef.current = locationViews
  const whiteboardLeaveGuardRef = useRef<WhiteboardLeaveGuard | null>(null)
  const activeLocationViewRef = useRef<TaskLocationView | null>(null)
  const folderChildrenLoadingRef = useRef(new Set<string>())
  const activeTaskQueryKeyRef = useRef('')
  const taskNextCursorRef = useRef<string | null>(null)
  const creationHighlightTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const loadedOnce = useRef(false)
  const defaultViewLoadHandled = useRef(false)
  const tasksRef = useRef<Task[]>([])
  const taskStructuralRevision = useRef(0)
  const taskStructuralAppliedRevision = useRef(0)
  const taskStructuralLoadedDepth = useRef(0)
  const markTaskStructuralRefresh = useCallback(() => {
    taskStructuralRevision.current += 1
    taskStructuralLoadedDepth.current = Math.max(taskStructuralLoadedDepth.current, tasksRef.current.length)
  }, [])
  const taskVersions = useRef(new Map<string, number>())
  const taskTombstones = useRef(new Map<string, number>())
  const authoritativeTaskAbsences = useRef(new Map<string, number>())
  const taskAccessRef = useRef(new TaskAccessReconciliation())
  const pendingOperations = useRef(new Set<string>())
  const visualMutationLedgerRef = useRef<TaskVisualMutationLedger>({})
  const taskVisualWriteQueuesRef = useRef<TaskScopedWriteQueues>(new Map())
  const taskVisualWriteIntentsRef = useRef(new Map<string, TaskVisualWriteIntent[]>())
  const taskWriteSnapshotsRef = useRef(new Map<string, Task>())
  const pendingOperationTimers = useRef(new Map<string, ReturnType<typeof setTimeout>>())
  const boardDragActive = useRef(false)
  const queuedRealtimeRefresh = useRef(false)
  const queuedStructureRefresh = useRef(false)
  const queuedHierarchyRefresh = useRef(false)
  const reconciliationTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const workspaceRef = useRef<HTMLDivElement>(null)
  const taskNavigationPanelRef = useRef<HTMLElement>(null)
  const taskEditorRef = useRef<TaskEditorModalHandle>(null)
  const taskDetailRef = useRef<TaskDetailDrawerHandle>(null)
  const taskStructureRef = useRef<TaskStructureModalHandle>(null)
  const taskEnvironmentRef = useRef<TaskEnvironmentWindowHandle>(null)
  const editorOpenRef = useRef(editorOpen)
  editorOpenRef.current = editorOpen
  const selectedTaskIdRef = useRef(selectedTaskId)
  selectedTaskIdRef.current = selectedTaskId
  const structureOpenRef = useRef(structureOpen)
  structureOpenRef.current = structureOpen
  const environmentWindowOpenRef = useRef(environmentWindowOpen)
  environmentWindowOpenRef.current = environmentWindowOpen
  const taskDetailTriggerRef = useRef<HTMLElement | null>(null)
  const searchInputRef = useRef<HTMLInputElement>(null)
  const navRef = useRef<HTMLElement>(null)
  const hierarchyRef = useRef<TaskHierarchyState>({ folders: [], rootLists: [] })
  const containerScopeFallbacks = useRef(new Set<string>())
  const hierarchyCountCursor = useRef<TaskHierarchyCountSnapshotCursor>({})
  const hierarchyCountOperations = useRef(new Map<string, TaskHierarchyCountOperationState>())
  const attentionOpenTaskRef = useRef<Task | null>(null)
  const requestTaskDetail = useCallback((taskID: string, trigger?: HTMLElement | null) => {
    if (!taskID) return
    const activeElement = typeof document !== 'undefined' && document.activeElement instanceof HTMLElement ? document.activeElement : null
    taskDetailTriggerRef.current = trigger || activeElement
    setSelectedTaskId(taskID)
  }, [])

  const seedTaskWriteSnapshot = useCallback((task: Task) => {
    if (!taskAccessRef.current.canAccept(task)) return
    const current = taskWriteSnapshotsRef.current.get(task.id)
    if (!current || Number(task.version || 0) > Number(current.version || 0)) {
      taskWriteSnapshotsRef.current.set(task.id, task)
    }
  }, [])

  const clearTaskMutationFailure = useCallback((taskID: string) => {
    setTaskMutationFailures(current => {
      if (!(taskID in current)) return current
      const next = { ...current }
      delete next[taskID]
      return next
    })
    setLatestTaskMutationFailureId(current => current === taskID ? '' : current)
  }, [])

  const reportTaskMutationFailure = useCallback((task: Pick<Task, 'id' | 'title'>, message: string) => {
    const failure = { taskId: task.id, taskTitle: task.title, message }
    setTaskMutationFailures(current => ({ ...current, [task.id]: failure }))
    setLatestTaskMutationFailureId(task.id)
  }, [])

  const lists = useMemo(() => [...rootLists, ...folders.flatMap(folder => folder.lists)], [rootLists, folders])
  const activeEnvironment = environments.find(environment => environment.id === activeEnvironmentId)
	const historicalReadOnly = scope.type === 'archive'
  const structureLifecycle = taskWorkspaceStructureLifecycle(scope)
  const canManageActiveEnvironment = taskContainerCanManageStructure(activeEnvironment) && !activeEnvironment?.archived_at
  const canManageActiveEnvironmentOnline = canManageActiveEnvironment && !isOffline
  const storageScope = `${currentAccountId || 'account'}:${currentUserId || 'user'}`
  const [sortPreferences, setSortPreferences] = useState<Record<string, TaskSort>>({})
  const sortScope = `${storageScope}:${activeEnvironmentId}`
  const sortKey = taskSortKey(sortScope, view)
  const sortableView = (view === 'list' || view === 'board') && !attentionOverdue && !myWorkActive && !['trash', 'archive', 'shared'].includes(scope.type)
  const sort = useMemo(() => sortableView ? sortPreferences[sortKey] || readTaskSort(sortKey) : MANUAL_SORT, [sortKey, sortPreferences, sortableView])
  const listRows = useMemo(() => view === 'list' ? sortedTasks(tasks, sort) : tasks, [sort, tasks, view])
  const rememberSort = (key: string, next: TaskSort) => {
    setSortPreferences(current => ({ ...current, [key]: next }))
    try { localStorage.setItem(key, JSON.stringify(next)) } catch { /* Keep the selection in memory. */ }
  }
  const calendarOpenRequestContextKey = calendarOpenContextKey({ accountID: currentAccountId, userID: currentUserId, environmentID: activeEnvironmentId, scope })
  const activeCalendarOpenRequest = calendarOpenRequestForContext(calendarOpenRequest, calendarOpenRequestContextKey)
  const handleCalendarOpenRequestConsumed = useCallback((requestID: string) => {
    setCalendarOpenRequest(current => consumeCalendarOpenRequest(current, requestID))
  }, [])
  useEffect(() => {
    setCalendarOpenRequest(current => calendarOpenRequestForContext(current, calendarOpenRequestContextKey))
  }, [calendarOpenRequestContextKey])
  const taskListSubtaskScope = `${storageScope}:${activeEnvironmentId || 'environment'}:${scope.type}:${'id' in scope ? scope.id : 'root'}`
  const draftAuthScope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const inlineDrafts = useMemo(createTaskInlineDrafts, [storageScope, draftAuthScope])
  const inlineScope = useMemo(() => ({
    scope: draftAuthScope + ':' + taskListSubtaskScope, drafts: inlineDrafts,
  }), [draftAuthScope, inlineDrafts, taskListSubtaskScope])
  const activeList = scope.type === 'list' ? lists.find(list => list.id === scope.id) : undefined
  const activeFolder = scope.type === 'folder' ? folders.find(folder => folder.id === scope.id) : activeList?.folder_id ? folders.find(folder => folder.id === activeList.folder_id) : undefined
	const globalAttention = attentionOverdue || myWorkActive
	const scopeName = myWorkActive ? 'Mi trabajo' : attentionOverdue ? 'Mis tareas vencidas' : scope.type === 'all' || scope.type === 'environment' ? `Todo en ${activeEnvironment?.name || 'el Entorno'}` : scope.type === 'shared' ? 'Compartidas conmigo' : scope.type === 'folder' ? activeFolder?.name || activeLocationView?.scope.scope_name || sharedScopeLabel || 'Carpeta compartida' : scope.type === 'list' ? activeList?.name || activeLocationView?.scope.scope_name || sharedScopeLabel || 'Lista compartida' : scope.type === 'archive' ? 'Archivo histórico' : 'Papelera'
	const activeLocationScope = useMemo(() => scope.type === 'folder' || scope.type === 'list' ? { type: scope.type, id: scope.id } as const : null, [scope])
	const activeLocationContainer = scope.type === 'list' ? activeList : scope.type === 'folder' ? activeFolder : undefined
	const parentLocationAccessRevision = Number(activeLocationContainer?.access_revision || 0)
	const canManageLocationViewAccess = !isOffline && Boolean(activeLocationContainer?.can_manage_access
		|| activeLocationContainer?.capabilities?.can_manage_access
		|| activeLocationContainer?.permissions?.can_manage_access)
	const locationViewMutationContextRef = useRef('')
	locationViewMutationContextRef.current = taskLocationViewMutationContextKey(activeEnvironmentId, activeLocationScope)
	const canCreateLocationView = !isOffline && Boolean(locationViewsFeatureEnabled
		&& activeLocationScope
		&& taskContainerCanManageStructure(scope.type === 'list' ? activeList : scope.type === 'folder' ? activeFolder : null))
	const invalidateLocationViewMutations = useCallback(() => {
		locationViewMutationGenerationRef.current += 1
	}, [])
	const captureLocationViewMutation = useCallback(() => ({
		contextKey: locationViewMutationContextRef.current,
		generation: locationViewMutationGenerationRef.current,
	}), [])
	const locationViewMutationIsCurrent = useCallback((started: { contextKey: string; generation: number }) => (
		taskLocationViewMutationResponseIsCurrent(started, {
			contextKey: locationViewMutationContextRef.current,
			generation: locationViewMutationGenerationRef.current,
		})
	), [])
	const prepareTaskSurfacesForLocationView = useCallback(async () => {
		if (editorOpenRef.current) {
			const closed = await taskEditorRef.current?.requestClose()
			if (closed === false) return false
		}
		if (selectedTaskIdRef.current) {
			const closed = await taskDetailRef.current?.requestClose()
			if (closed === false) return false
		}
		if (structureOpenRef.current) {
			const closed = await taskStructureRef.current?.requestClose()
			if (closed === false) return false
		}
		if (environmentWindowOpenRef.current) {
			const closed = await taskEnvironmentRef.current?.requestClose()
			if (closed === false) return false
		}
		setSelectedTaskId(null)
		setEditorOpen(false)
		setEditingTask(null)
		setSubtaskParent(null)
		setCreateMenuOpen(false)
		setStructureOpen(false)
		setEnvironmentWindowOpen(false)
		return true
	}, [])

  const acceptCanonicalTask = useCallback((incoming: Task, action = 'updated') => {
    if (!taskAccessRef.current.canAccept(incoming)) return false
    const incomingVersion = incoming.version || 0
    const knownVersion = taskVersions.current.get(incoming.id) || 0
    const deletedVersion = taskTombstones.current.get(incoming.id)
    if (action === 'restored') {
      if (incomingVersion < Math.max(knownVersion, deletedVersion || 0)) return false
      taskTombstones.current.delete(incoming.id)
    } else if (deletedVersion !== undefined) return false
    if (incomingVersion < knownVersion) return false
    taskVersions.current.set(incoming.id, Math.max(knownVersion, incomingVersion))
    taskWriteSnapshotsRef.current.set(incoming.id, incoming)
    return true
  }, [])

  const reconcileCanonicalTasks = useCallback((incoming: Task[], action = 'updated', order?: { list_id?: string; task_ids?: string[] }, operationID?: string) => {
    const reconciled: Task[] = []
    for (const canonical of incoming) {
      if (!taskAccessRef.current.canAccept(canonical)) continue
      const current = tasksRef.current.find(task => task.id === canonical.id) || canonical
      const result = reconcileTaskVisualMutation(visualMutationLedgerRef.current, current, canonical, operationID)
      visualMutationLedgerRef.current = result.ledger
      if (!result.accepted && visualMutationLedgerRef.current[canonical.id]) continue
      reconciled.push(result.task)
    }
    const accepted = reconciled.filter(task => acceptCanonicalTask(task, action))
    if (!accepted.length) return []
    const beforeByID = new Map(tasksRef.current.map(task => [task.id, task]))
    if (accepted.some(task => taskEnvironmentInventoryChanged(beforeByID.get(task.id), task))) scheduleEnvironmentInventory()
    let departed = 0
    for (const task of accepted) {
      const wasVisible = beforeByID.has(task.id)
      const remainsVisible = taskBelongsToWorkspaceScope(task, scope, activeEnvironmentId, folders, wasVisible)
        && taskMatchesWorkspaceFilters(task, filters, view, debouncedSearch)
      if (remainsVisible) authoritativeTaskAbsences.current.delete(task.id)
      else {
        authoritativeTaskAbsences.current.set(task.id, task.version || 0)
        if (wasVisible) departed += 1
      }
    }
    setTasks(current => {
      let next = reconcileCanonicalTaskBatch(current, accepted, {
        scope,
        activeEnvironmentID: activeEnvironmentId,
        folders,
        filters,
        view,
        search: debouncedSearch,
      })
      const canonicalIDs = order?.task_ids || []
      if (canonicalIDs.length) {
        const positions = new Map(canonicalIDs.map((id, index) => [id, (index + 1) * 1024]))
        next = next.map(task => task.list_id === order?.list_id && positions.has(task.id)
          ? { ...task, sort_order: positions.get(task.id)! }
          : task)
      }
      return next
    })
    setGantt(current => ({
      ...current,
      tasks: current.tasks.map(task => {
        const canonical = accepted.find(candidate => candidate.id === task.id)
        return canonical && Number(canonical.version || 0) >= Number(task.version || 0) ? canonical : task
      }),
    }))
    setTaskProjection(accepted[accepted.length - 1] || null)
    if (departed) setTaskTotal(current => Math.max(0, current - departed))
    return accepted
  }, [acceptCanonicalTask, activeEnvironmentId, debouncedSearch, filters, folders, scope, scheduleEnvironmentInventory, view])

  const reconcileCanonicalTask = useCallback((incoming: Task, action = 'updated', operationID?: string) => (
    reconcileCanonicalTasks([incoming], action, undefined, operationID).length > 0
  ), [reconcileCanonicalTasks])

  const markTaskDeleted = useCallback((taskID: string, version?: number) => {
    const knownVersion = taskVersions.current.get(taskID) || 0
    const deletedVersion = version || knownVersion
    if (deletedVersion < knownVersion) return false
    taskVersions.current.set(taskID, Math.max(knownVersion, deletedVersion))
    taskTombstones.current.set(taskID, Math.max(taskTombstones.current.get(taskID) || 0, deletedVersion))
    return true
  }, [])

  const commitHierarchy = useCallback((next: TaskHierarchyState) => {
    hierarchyRef.current = next
    setFolders(next.folders)
    setRootLists(next.rootLists)
  }, [])

	const prepareLocationViewChange = useCallback(async () => {
		const guard = whiteboardLeaveGuardRef.current
		if (!guard) return true
		try {
			return await guard()
		} catch {
			setError('No pudimos comprobar que la pizarra quedó guardada. Conservamos el lienzo abierto para evitar perder cambios.')
			return false
		}
	}, [])

	const prepareForcedLocationViewChange = useCallback(async () => {
		const guard = whiteboardLeaveGuardRef.current
		if (!guard) return true
		try {
			return await guard({ forced: true })
		} catch {
			return false
		}
	}, [])

  const applyActiveContainerRemoval = useCallback(async (mutation: TaskContainerLifecycleMutation) => {
    if (mutation.type === 'environment') return false
    let previousHierarchy = hierarchyRef.current
    let nextHierarchy = removeTaskContainerFromActiveHierarchy(previousHierarchy, mutation)
    const mutationKey = `${mutation.type}:${mutation.id}`
    if (nextHierarchy === previousHierarchy) return containerScopeFallbacks.current.has(mutationKey)
		let openLocationView = activeLocationViewRef.current
		let removedListIDs = taskContainerListIDs(previousHierarchy, mutation)
		let openLocationAffected = Boolean(openLocationView && (
			(openLocationView.scope.scope_type === mutation.type && openLocationView.scope.scope_id === mutation.id)
			|| (openLocationView.scope.scope_type === 'list' && removedListIDs.has(openLocationView.scope.scope_id))
		))
		if (openLocationAffected) setLocationViewSecurityBlock(mutation.action === 'archived' ? 'Protegiendo la pizarra antes de abrirla como histórico…' : 'La ubicación dejó de estar activa. Protegiendo el contenido…')
		const locationWritesConfirmed = !openLocationAffected || await prepareForcedLocationViewChange()
		previousHierarchy = hierarchyRef.current
		nextHierarchy = removeTaskContainerFromActiveHierarchy(previousHierarchy, mutation)
		if (nextHierarchy === previousHierarchy) {
			setLocationViewSecurityBlock(null)
			return containerScopeFallbacks.current.has(mutationKey)
		}
		const selectedScopeRemoved = taskScopeAffectedByContainerRemoval(scope, previousHierarchy, mutation)
		removedListIDs = taskContainerListIDs(previousHierarchy, mutation)
		openLocationView = activeLocationViewRef.current
		openLocationAffected = Boolean(openLocationView && (
			(openLocationView.scope.scope_type === mutation.type && openLocationView.scope.scope_id === mutation.id)
			|| (openLocationView.scope.scope_type === 'list' && removedListIDs.has(openLocationView.scope.scope_id))
		))

    structureAbortRef.current?.abort()
    hierarchyPageAbortRef.current.forEach(controller => controller.abort())
    hierarchyPageAbortRef.current.clear()
    folderChildrenLoadingRef.current.clear()
    structureSequence.current += 1
    taskLoadAbortRef.current?.abort()
    taskMoreAbortRef.current?.abort()
    loadSequence.current += 1
    setTaskLoadingMore(false)
    setTaskLoadMoreError('')
    commitHierarchy(nextHierarchy)

    if (mutation.type === 'folder') {
      setFolderChildrenState(current => {
        if (!(mutation.id in current)) return current
        const next = { ...current }
        delete next[mutation.id]
        return next
      })
    }

    const visibleRemovedTasks = tasksRef.current.filter(task => removedListIDs.has(task.list_id || ''))
    if (visibleRemovedTasks.length) {
      const removedTaskIDs = new Set(visibleRemovedTasks.map(task => task.id))
      tasksRef.current = tasksRef.current.filter(task => !removedTaskIDs.has(task.id))
      setTasks(current => current.filter(task => !removedTaskIDs.has(task.id)))
      setTaskTotal(current => Math.max(0, current - visibleRemovedTasks.length))
      if (selectedTaskId && removedTaskIDs.has(selectedTaskId)) setSelectedTaskId(null)
      if ((editingTask?.list_id && removedListIDs.has(editingTask.list_id)) || (subtaskParent?.list_id && removedListIDs.has(subtaskParent.list_id))) {
        setEditorOpen(false)
        setEditingTask(null)
        setSubtaskParent(null)
      }
    }

    if (selectedScopeRemoved) {
      containerScopeFallbacks.current.add(mutationKey)
      tasksRef.current = []
      setTasks([])
      setTaskTotal(0)
      taskNextCursorRef.current = null
      setTaskNextCursor(null)
      setTaskLoadMoreError('')
      setSelectedTaskId(null)
      setEditorOpen(false)
      setEditingTask(null)
      setSubtaskParent(null)
      setCreateDraft(null)
      setCreateStatusId('')
			if (openLocationAffected && mutation.action === 'archived' && openLocationView) {
				const historicalView: TaskLocationView = {
					...openLocationView,
					lifecycle: 'location_archived',
					access_revision: openLocationView.access_revision + 1,
					capabilities: { can_view: true, can_comment: false, can_edit: false, can_manage: false, can_manage_access: false },
				}
				whiteboardLeaveGuardRef.current = null
				setActiveLocationView(historicalView)
				setLocationViews(current => current.map(item => item.id === historicalView.id ? historicalView : item))
				setScope({ type: 'archive' })
				if (!locationWritesConfirmed) setError('La ubicación pasó a Archivo y protegimos el lienzo en solo lectura. No fue posible confirmar algunos cambios locales antes del cambio; el historial conserva todo lo que el servidor sí alcanzó a confirmar.')
			} else {
				if (openLocationAffected) {
					whiteboardLeaveGuardRef.current = null
					setActiveLocationView(null)
					if (typeof window !== 'undefined') {
						const url = new URL(window.location.href)
						url.searchParams.delete('work_view')
						window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
					}
					setError(locationWritesConfirmed
						? 'La ubicación de esta pizarra pasó a Papelera. Los cambios confirmados permanecen conservados; restaura la ubicación para volver a abrirla.'
						: 'La ubicación de esta pizarra pasó a Papelera y ocultamos el lienzo inmediatamente. No fue posible confirmar algunos cambios locales; el historial conserva todo lo que el servidor sí alcanzó a confirmar.')
				}
				setScope(activeEnvironmentId ? { type: 'environment', id: activeEnvironmentId } : { type: 'all' })
				setSharedScopeLabel('')
			}
    }
		if (openLocationAffected) setLocationViewSecurityBlock(null)

    setNotice(`La ${mutation.type === 'folder' ? 'carpeta' : 'lista'} pasó a ${mutation.action === 'archived' ? 'Archivo histórico' : 'Papelera'} y dejó el trabajo activo.`)
    return selectedScopeRemoved
  }, [activeEnvironmentId, commitHierarchy, editingTask?.list_id, prepareForcedLocationViewChange, scope, selectedTaskId, subtaskParent?.list_id])

  const rememberHierarchyCountOperation = useCallback((operationID: string | undefined, state: TaskHierarchyCountOperationState) => {
    if (!operationID) return
    hierarchyCountOperations.current.set(operationID, state)
    if (hierarchyCountOperations.current.size > 512) {
      const oldest = hierarchyCountOperations.current.keys().next().value
      if (oldest) hierarchyCountOperations.current.delete(oldest)
    }
  }, [])

  const applyHierarchySnapshot = useCallback((snapshot?: TaskHierarchyCounts | null, operationID?: string) => {
    const previous = operationID ? hierarchyCountOperations.current.get(operationID) : undefined
    if (!snapshot) return previous === 'canonical'
    if (shouldApplyHierarchyCountSnapshot(hierarchyCountCursor.current, snapshot)) {
      commitHierarchy(applyCanonicalHierarchyCounts(hierarchyRef.current, snapshot))
      hierarchyCountCursor.current = hierarchyCountSnapshotCursor(hierarchyCountCursor.current, snapshot)
    }
    rememberHierarchyCountOperation(operationID, 'canonical')
    return true
  }, [commitHierarchy, rememberHierarchyCountOperation])

  const reconcileTaskHierarchyMutation = useCallback((before?: Task | null, after?: Task | null, snapshot?: TaskHierarchyCounts | null, operationID?: string) => {
    if (taskEnvironmentInventoryChanged(before, after)) scheduleEnvironmentInventory()
    if (snapshot || (operationID && hierarchyCountOperations.current.get(operationID) === 'canonical')) {
      if (applyHierarchySnapshot(snapshot, operationID)) return
    }
    const previous = operationID ? hierarchyCountOperations.current.get(operationID) : undefined
    if (taskHierarchyCountMutationDecision(previous, false) !== 'apply-optimistic') return
    commitHierarchy(reduceHierarchyForTaskMutation(hierarchyRef.current, before, after))
    rememberHierarchyCountOperation(operationID, 'optimistic')
  }, [applyHierarchySnapshot, commitHierarchy, rememberHierarchyCountOperation, scheduleEnvironmentInventory])

  const applyTaskHierarchyMutation = useCallback((before?: Task | null, after?: Task | null) => {
    reconcileTaskHierarchyMutation(before, after)
  }, [reconcileTaskHierarchyMutation])

  const loadEnvironmentIndex = useCallback(async (): Promise<boolean | undefined> => {
    environmentIndexRequest.current.controller?.abort()
    const controller = new AbortController()
    const generation = ++environmentIndexRequest.current.generation
    environmentIndexRequest.current.controller = controller
    const authScope = getAuthScope()
    const current = () => !controller.signal.aborted && generation === environmentIndexRequest.current.generation && getAuthScope() === authScope && !isAuthIdentityChanging()
    const [environmentRes, userRes, meRes] = await Promise.all([
      apiGet<{ environments: TaskEnvironment[]; next_cursor?: string; can_create?: boolean }>('/api/tasks/environments?limit=50', { signal: controller.signal }),
      apiGet<{ users: TaskAccountUser[] }>('/api/account/users', { signal: controller.signal }),
      apiGet<{ user: { id: string; account_id: string } }>('/api/me', { signal: controller.signal }),
    ])
    if (!current()) return
    if (userRes.success) setUsers(userRes.data?.users || [])
    const userID = meRes.data?.user?.id || ''
    const accountID = meRes.data?.user?.account_id || ''
    if (meRes.success) { setCurrentUserId(userID); setCurrentAccountId(accountID) }
    if (!environmentRes.success) {
      setError(environmentRes.error || 'No se pudieron cargar los Entornos de trabajo.')
      setEnvironmentIndexReady(true)
      return false
    }
    const canonicalPage = environmentRes.data?.environments || []
    // A fresh post-mutation read can also prove an authorized restore; stale reads are rejected above.
    for (const item of canonicalPage) if (!item.deleted_at && item.lifecycle !== 'trash') removedEnvironmentIDs.current.delete(item.id)
    let available = canonicalPage.filter(item => !item.deleted_at && item.lifecycle !== 'trash' && !removedEnvironmentIDs.current.has(item.id))
    const preferenceKey = taskEnvironmentPreferenceKey(accountID, userID)
    const requestedEnvironmentID = typeof window === 'undefined' ? '' : new URLSearchParams(window.location.search).get('environment') || ''
    const preferredID = activeEnvironmentIDRef.current || requestedEnvironmentID || (typeof window === 'undefined' ? '' : localStorage.getItem(preferenceKey) || '')
    const windowTargetID = environmentWindowTargetRef.current?.id
    const ids = new Set([preferredID, ...(windowTargetID ? [windowTargetID] : [])].filter(id => id && !removedEnvironmentIDs.current.has(id)))
    let targetUnavailable = false
    for (const id of ids) {
      if (!preferredTaskEnvironmentNeedsFetch(available, id)) continue
      const result = await apiGet<{ environment: TaskEnvironment }>(`/api/tasks/environments/${encodeURIComponent(id)}?lifecycle=archive`, { signal: controller.signal })
      if (!current()) return
      if (result.success && result.data?.environment && !result.data.environment.deleted_at) available = mergeTaskEnvironmentIndex(available, [result.data.environment])
      else if (result.status === 404) { if (windowTargetID === id) targetUnavailable = true }
      else if (!result.success) { setError(result.error || 'No se pudo actualizar la información del Entorno.'); return false }
    }
    if (!current()) return
    setEnvironments(available)
    setCanCreateEnvironment(Boolean(environmentRes.data?.can_create))
    const windowTarget = environmentWindowTargetRef.current
    if (windowTarget) {
      const canonical = available.find(item => item.id === windowTarget.id)
      if (canonical) setEnvironmentWindowTarget(canonical)
      else if (targetUnavailable || removedEnvironmentIDs.current.has(windowTarget.id)) { setEnvironmentWindowOpen(false); setEnvironmentWindowTarget(null) }
    }
    const selected = selectActiveTaskEnvironment(available, removedEnvironmentIDs.current.has(preferredID) ? '' : preferredID)
    if (selected) {
      if (typeof window !== 'undefined') localStorage.setItem(preferenceKey, selected.id)
    } else if (typeof window !== 'undefined') localStorage.removeItem(preferenceKey)
    if (activeEnvironmentIDRef.current !== (selected?.id || '')) {
      taskLoadAbortRef.current?.abort(); taskMoreAbortRef.current?.abort(); loadSequence.current += 1
      structureAbortRef.current?.abort(); structureSequence.current += 1
      tasksRef.current = []; setTasks([]); setTaskTotal(0); setTaskNextCursor(null)
      setGantt(current => ({ ...current, tasks: [] })); commitHierarchy({ folders: [], rootLists: [] }); setWorkflows([]); setStructureReady(false)
      setSelectedTaskId(null); setEditorOpen(false); setEditingTask(null); setSubtaskParent(null); setStructureOpen(false)
      setScope(selected ? { type: 'environment', id: selected.id } : { type: 'all' })
    } else setScope(previous => previous.type === 'all' && selected ? { type: 'environment', id: selected.id } : previous)
    activeEnvironmentIDRef.current = selected?.id || ''
    setActiveEnvironmentId(selected?.id || '')
    setEnvironmentIndexReady(true)
    return true
  }, [commitHierarchy])
  refreshEnvironmentIndexRef.current = loadEnvironmentIndex

	const updateWorkViewRoute = useCallback((viewID: string | null, replace = false) => {
		if (typeof window === 'undefined') return
		locationViewRouteAbortRef.current?.abort()
		locationViewRouteAbortRef.current = null
		locationViewRouteGenerationRef.current += 1
		const url = new URL(window.location.href)
		// Leaving a built-in view still invalidates pending loads, but doesn't
		// create another browser history entry for the very same task list.
		if (!viewID && !url.searchParams.has('work_view')) return
		if (viewID) {
			url.searchParams.set('work_view', viewID)
			url.searchParams.delete('task')
			url.searchParams.delete('attention')
		} else {
			url.searchParams.delete('work_view')
		}
		const next = `${url.pathname}${url.search}${url.hash}`
		if (url.href === window.location.href) return
		// Next treats a copy of history.state as its own navigation and skips
		// updating the router. A pending task close could then erase work_view.
		if (replace) window.history.replaceState({}, '', next)
		else window.history.pushState({}, '', next)
	}, [])

	const clearLocationViewRouteForWorkNavigation = useCallback(() => {
		invalidateLocationViewMutations()
		if (typeof window === 'undefined') return
		const routeID = new URLSearchParams(window.location.search).get('work_view')?.trim()
		if (routeID) {
			updateWorkViewRoute(null)
			return
		}
		locationViewRouteAbortRef.current?.abort()
		locationViewRouteAbortRef.current = null
		locationViewRouteGenerationRef.current += 1
	}, [invalidateLocationViewMutations, updateWorkViewRoute])

	const closeLocationViewAfterEditorExit = useCallback(() => {
		invalidateLocationViewMutations()
		whiteboardLeaveGuardRef.current = null
		setActiveLocationView(null)
		updateWorkViewRoute(null)
	}, [invalidateLocationViewMutations, updateWorkViewRoute])

	const forceCloseLocationView = useCallback(async (message: string) => {
		if (!activeLocationViewRef.current) return true
		invalidateLocationViewMutations()
		setLocationViewSecurityBlock('Tu acceso cambió. Protegiendo el contenido mientras confirmamos el último guardado…')
		const writesConfirmed = await prepareForcedLocationViewChange()
		whiteboardLeaveGuardRef.current = null
		setActiveLocationView(null)
		setLocationViews([])
		setLocationViewSecurityBlock(null)
		updateWorkViewRoute(null, true)
		setError(writesConfirmed ? message : `${message} Ocultamos el contenido inmediatamente. No fue posible confirmar algunos cambios locales; el historial conserva todo lo que el servidor sí alcanzó a confirmar.`)
		return writesConfirmed
	}, [invalidateLocationViewMutations, prepareForcedLocationViewChange, updateWorkViewRoute])

	const selectBuiltinView = useCallback(async (next: TaskViewMode) => {
		if (activeLocationView && !await prepareLocationViewChange()) return
		setCalendarOpenRequest(null)
		invalidateLocationViewMutations()
		whiteboardLeaveGuardRef.current = null
		setActiveLocationView(null)
		setView(next)
		updateWorkViewRoute(null)
	}, [activeLocationView, invalidateLocationViewMutations, prepareLocationViewChange, updateWorkViewRoute])

	const selectLocationView = useCallback(async (next: TaskLocationView) => {
		if (activeLocationView?.id === next.id) return
		const mutation = captureLocationViewMutation()
		if (activeLocationView && !await prepareLocationViewChange()) return
		if (!await prepareTaskSurfacesForLocationView()) return
		const mutationIsCurrent = locationViewMutationIsCurrent(mutation)
		const canonical = locationViewsRef.current.find(item => item.id === next.id)
		const selectionError = taskLocationViewSelectionError(next, canonical, mutationIsCurrent)
		if (!mutationIsCurrent) return
		if (selectionError || !canonical) {
			if (selectionError) setError(selectionError)
			return
		}
		invalidateLocationViewMutations()
		setActiveLocationView(canonical)
		updateWorkViewRoute(canonical.id)
	}, [activeLocationView, captureLocationViewMutation, invalidateLocationViewMutations, locationViewMutationIsCurrent, prepareLocationViewChange, prepareTaskSurfacesForLocationView, updateWorkViewRoute])

	const loadLocationViews = useCallback(async () => {
		if (!activeLocationScope) {
			locationViewAbortRef.current?.abort()
			locationViewGenerationRef.current += 1
			setLocationViews([])
			setLocationViewsFeatureEnabled(false)
			setLocationViewsLoading(false)
			return
		}
		locationViewAbortRef.current?.abort()
		const controller = new AbortController()
		locationViewAbortRef.current = controller
		const generation = ++locationViewGenerationRef.current
		setLocationViewsLoading(true)
		const response = await collectTaskLocationViews({ scopeType: activeLocationScope.type, scopeID: activeLocationScope.id, signal: controller.signal })
		if (controller.signal.aborted || generation !== locationViewGenerationRef.current) return
		setLocationViewsLoading(false)
		if (!response.success || !response.data) {
			if (response.error !== 'Solicitud cancelada') {
				setLocationViewsFeatureEnabled(false)
				const current = activeLocationViewRef.current
				const activeInFailedScope = Boolean(current
					&& current.scope.scope_type === activeLocationScope.type
					&& current.scope.scope_id === activeLocationScope.id)
				if (activeInFailedScope) {
					await forceCloseLocationView(response.status === 403 || response.status === 404
						? 'Ya no tienes acceso a la ubicación de esta pizarra.'
						: 'No pudimos revalidar de forma segura la ubicación de esta pizarra.')
				} else if (response.status !== 403 && response.status !== 404) {
					setError(taskLocationViewError(response.status, response.error))
				}
			}
			return
		}
		const incoming = response.data.location_views || []
		setLocationViews(incoming)
		setLocationViewsFeatureEnabled(Boolean(response.data.feature_enabled))
		const current = activeLocationViewRef.current
		if (current && current.scope.scope_type === activeLocationScope.type && current.scope.scope_id === activeLocationScope.id) {
			const canonical = incoming.find(item => item.id === current.id) || null
			if (canonical) {
				const requiresRemount = taskLocationViewRequiresProtectedRemount(current, canonical)
				if (requiresRemount) setLocationViewSecurityBlock('Los permisos cambiaron. Protegiendo el contenido mientras revalidamos el editor…')
				const writesConfirmed = !requiresRemount || await prepareForcedLocationViewChange()
				if (controller.signal.aborted || generation !== locationViewGenerationRef.current) {
					setLocationViewSecurityBlock(null)
					return
				}
				if (requiresRemount) whiteboardLeaveGuardRef.current = null
				setActiveLocationView(canonical)
				if (requiresRemount) setLocationViewSecurityBlock(null)
				if (!writesConfirmed) setError('Los permisos o el ciclo de vida de la pizarra cambiaron y protegimos el contenido inmediatamente. No fue posible confirmar algunos cambios locales antes de actualizar el editor.')
			} else {
				setLocationViewSecurityBlock('La pizarra dejó de estar disponible. Protegiendo el contenido…')
				const writesConfirmed = await prepareForcedLocationViewChange()
				if (controller.signal.aborted || generation !== locationViewGenerationRef.current) {
					setLocationViewSecurityBlock(null)
					return
				}
				whiteboardLeaveGuardRef.current = null
				setActiveLocationView(null)
				setLocationViewSecurityBlock(null)
				updateWorkViewRoute(null, true)
				setError(writesConfirmed
					? 'La pizarra dejó de estar disponible en esta ubicación.'
					: 'La pizarra dejó de estar disponible y ocultamos el lienzo inmediatamente. No fue posible confirmar algunos cambios locales antes de cerrar el contenido protegido.')
			}
		}
		}, [activeLocationScope, forceCloseLocationView, prepareForcedLocationViewChange, updateWorkViewRoute])

	const revalidateLocationViewAccess = useCallback(async () => {
		if (activeLocationScope) {
			await loadLocationViews()
			return
		}
		const current = activeLocationViewRef.current
		if (!current) {
			setLocationViews([])
			setLocationViewsFeatureEnabled(false)
			return
		}
		locationViewAbortRef.current?.abort()
		const controller = new AbortController()
		locationViewAbortRef.current = controller
		const generation = ++locationViewGenerationRef.current
		const response = await loadTaskLocationView(current.id, controller.signal)
		if (controller.signal.aborted || generation !== locationViewGenerationRef.current) return
		if (!response.success || !response.data?.location_view || response.data.feature_enabled === false) {
			setLocationViews([])
			setLocationViewsFeatureEnabled(false)
			await forceCloseLocationView(response.status === 503
				? 'Las vistas de Pizarra de Work están temporalmente desactivadas.'
				: 'Ya no fue posible revalidar el acceso a esta pizarra de Work.')
			return
		}
		const canonical = response.data.location_view
		const requiresRemount = taskLocationViewRequiresProtectedRemount(current, canonical)
		if (requiresRemount) setLocationViewSecurityBlock('Los permisos cambiaron. Protegiendo el contenido mientras revalidamos el editor…')
		const writesConfirmed = !requiresRemount || await prepareForcedLocationViewChange()
		if (controller.signal.aborted || generation !== locationViewGenerationRef.current) {
			setLocationViewSecurityBlock(null)
			return
		}
		if (requiresRemount) whiteboardLeaveGuardRef.current = null
		setLocationViews([canonical])
		setLocationViewsFeatureEnabled(true)
		setActiveLocationView(canonical)
		setLocationViewSecurityBlock(null)
		if (!writesConfirmed) setError('Los permisos cambiaron y protegimos el contenido. Algunos cambios locales no alcanzaron a confirmarse antes de actualizar el editor.')
	}, [activeLocationScope, forceCloseLocationView, loadLocationViews, prepareForcedLocationViewChange])

	const activateLoadedLocationView = useCallback(async (linked: TaskLocationView, signal?: AbortSignal, requestIsCurrent?: () => boolean) => {
		if (linked.lifecycle === 'trash') {
			setError('Esta pizarra está en Papelera. Restáurala desde Pizarras antes de abrir su ubicación en Work.')
			return false
		}
		const historical = linked.lifecycle === 'location_archived'
		let environment = environmentsRef.current.find(item => item.id === linked.environment_id)
		if (!environment) {
			const suffix = historical ? '?lifecycle=archive' : ''
			const response = await apiGet<{ environment: TaskEnvironment }>(`/api/tasks/environments/${encodeURIComponent(linked.environment_id)}${suffix}`, { signal })
			if (signal?.aborted) return false
			if (!response.success || !response.data?.environment) {
				setError(response.error || 'El Entorno de esta pizarra ya no está disponible.')
				return false
			}
			environment = response.data.environment
			setEnvironments(current => mergeTaskEnvironmentIndex(current, [environment!]))
		}
		if (!await prepareTaskSurfacesForLocationView()) return false
		if (signal?.aborted || (requestIsCurrent && !requestIsCurrent())) return false
		const revalidated = await loadTaskLocationView(linked.id, signal)
		if (signal?.aborted || (requestIsCurrent && !requestIsCurrent())) return false
		if (!revalidated.success || !revalidated.data?.location_view || revalidated.data.feature_enabled === false) {
			setError(taskLocationViewError(revalidated.status, revalidated.error || 'La pizarra dejó de estar disponible mientras protegíamos tu borrador.'))
			return false
		}
		const canonical = revalidated.data.location_view
		if (!canonical.capabilities.can_view || canonical.lifecycle === 'trash') return false
		invalidateLocationViewMutations()
		setActiveEnvironmentId(canonical.environment_id)
		setSharedScopeLabel(canonical.scope.scope_name)
		setScope(canonical.lifecycle === 'location_archived' ? { type: 'archive' } : { type: canonical.scope.scope_type, id: canonical.scope.scope_id })
		setLocationViewsFeatureEnabled(true)
		setLocationViews(current => [...current.filter(item => item.id !== canonical.id), canonical])
		setActiveLocationView(canonical)
		return true
	}, [invalidateLocationViewMutations, prepareTaskSurfacesForLocationView])

	const activateLocationViewFromCurrentRoute = useCallback(async () => {
		if (typeof window === 'undefined') return
		const requestedID = new URLSearchParams(window.location.search).get('work_view')?.trim() || null
		locationViewRouteAbortRef.current?.abort()
		const controller = new AbortController()
		locationViewRouteAbortRef.current = controller
		const generation = ++locationViewRouteGenerationRef.current
		const requestIsCurrent = () => {
			if (controller.signal.aborted || generation !== locationViewRouteGenerationRef.current) return false
			const routeID = new URLSearchParams(window.location.search).get('work_view')?.trim() || null
			return routeID === requestedID
		}

		const current = activeLocationViewRef.current
		if (requestedID === (current?.id || null)) return
		if (current && !await prepareLocationViewChange()) {
			if (requestIsCurrent()) updateWorkViewRoute(current.id, true)
			return
		}
		if (!requestIsCurrent()) return
		whiteboardLeaveGuardRef.current = null
		if (!requestedID) {
			setActiveLocationView(null)
			return
		}

		const response = await loadTaskLocationView(requestedID, controller.signal)
		if (!requestIsCurrent()) return
		if (!response.success || !response.data?.location_view || response.data.feature_enabled === false) {
			setActiveLocationView(null)
			setError(taskLocationViewError(response.status, response.error || 'La pizarra enlazada ya no está disponible.'))
			updateWorkViewRoute(null, true)
			return
		}
		const activated = await activateLoadedLocationView(response.data.location_view, controller.signal, requestIsCurrent)
		if (!requestIsCurrent()) return
		if (!activated) updateWorkViewRoute(null, true)
	}, [activateLoadedLocationView, prepareLocationViewChange, updateWorkViewRoute])

	const createLocationView = useCallback(async (
		name: string,
		operationID: string,
		visibilityMode: TaskLocationViewVisibilityMode,
		visibleUserIDs: string[],
		expectedParentAccessRevision: number,
	) => {
		if (!activeLocationScope || !canCreateLocationView) return 'No tienes permiso para añadir una vista en esta ubicación.'
		if (visibilityMode === 'restricted' && (!canManageLocationViewAccess || expectedParentAccessRevision < 1)) {
			return 'Necesitas gobernar el acceso de esta ubicación para crear una pizarra restringida.'
		}
		const mutation = captureLocationViewMutation()
		if (activeLocationViewRef.current && !await prepareLocationViewChange()) {
			return 'Conservamos la pizarra abierta porque todavía hay cambios sin confirmar.'
		}
		if (!await prepareTaskSurfacesForLocationView()) {
			return 'Conservamos el borrador de la tarea. Descártalo o guárdalo antes de abrir la pizarra.'
		}
		if (!locationViewMutationIsCurrent(mutation)) return 'La ubicación cambió mientras protegíamos el borrador. No creamos ninguna pizarra.'
		const response = await createTaskLocationView({
			scopeType: activeLocationScope.type,
			scopeID: activeLocationScope.id,
			name,
			visibilityMode,
			visibleUserIDs,
			expectedParentAccessRevision,
			operationID,
		})
		if (!locationViewMutationIsCurrent(mutation)) return null
		if (!response.success || !response.data?.location_view) {
			if (response.status === 503) setLocationViewsFeatureEnabled(false)
			return taskLocationViewError(response.status, response.error)
		}
		const created = response.data.location_view
		setLocationViews(current => [...current.filter(item => item.id !== created.id), created])
		setActiveLocationView(created)
		updateWorkViewRoute(created.id)
		return null
	}, [activeLocationScope, canCreateLocationView, canManageLocationViewAccess, captureLocationViewMutation, locationViewMutationIsCurrent, prepareLocationViewChange, prepareTaskSurfacesForLocationView, updateWorkViewRoute])

	const prepareLocationViewAccessChange = useCallback(async () => {
		if (!await prepareLocationViewChange()) {
			return 'Conservamos la privacidad anterior porque la pizarra todavía tiene cambios sin confirmar.'
		}
		return null
	}, [prepareLocationViewChange])

	const reconcileLocationViewAccess = useCallback((viewID: string, policy: TaskLocationViewVisibilityPolicy) => {
		const applyPolicy = (item: TaskLocationView): TaskLocationView => item.id === viewID ? {
			...item,
			visibility_mode: policy.visibility_mode,
			access_revision: policy.access_revision,
			capabilities: {
				can_view: policy.effective_access.can_view,
				can_comment: policy.effective_access.can_comment,
				can_edit: policy.effective_access.can_edit,
				can_manage: policy.effective_access.can_delete,
				can_manage_access: policy.effective_access.can_manage_access,
			},
		} : item
		setLocationViews(current => current.map(applyPolicy))
		setActiveLocationView(current => current ? applyPolicy(current) : current)
	}, [])

	const renameLocationView = useCallback(async (target: TaskLocationView, name: string, operationID: string) => {
		const mutation = captureLocationViewMutation()
		const requestTarget = locationViewsRef.current.find(item => item.id === target.id) || target
		const response = await renameTaskLocationView(requestTarget, name, operationID)
		if (!locationViewMutationIsCurrent(mutation)) return null
		if (response.status === 409) {
			await loadLocationViews()
			return 'La vista cambió en otra sesión. Actualizamos su versión; revisa el estado y vuelve a intentarlo.'
		}
		if (!response.success || !response.data?.location_view) return taskLocationViewError(response.status, response.error)
		const canonical = response.data.location_view
		setLocationViews(current => current.map(item => item.id === canonical.id ? canonical : item))
		setActiveLocationView(current => current?.id === canonical.id ? canonical : current)
		return null
	}, [captureLocationViewMutation, loadLocationViews, locationViewMutationIsCurrent])

	const duplicateLocationView = useCallback(async (target: TaskLocationView, operationID: string) => {
		const mutation = captureLocationViewMutation()
		if (activeLocationViewRef.current?.id === target.id && !await prepareLocationViewChange()) {
			return 'Conservamos la pizarra abierta porque todavía hay cambios sin confirmar.'
		}
		if (!locationViewMutationIsCurrent(mutation)) return null
		const requestTarget = locationViewsRef.current.find(item => item.id === target.id) || target
		if (!requestTarget.capabilities.can_manage || requestTarget.access_revision !== target.access_revision) return null
		const response = await duplicateTaskLocationView(requestTarget, taskLocationViewCopyName(target.resource.whiteboard.name), operationID)
		if (!locationViewMutationIsCurrent(mutation)) return null
		if (response.status === 409) {
			await loadLocationViews()
			return 'La vista cambió en otra sesión. Actualizamos su versión; vuelve a intentar la duplicación.'
		}
		if (!response.success || !response.data?.location_view) return taskLocationViewError(response.status, response.error)
		const duplicate = response.data.location_view
		setLocationViews(current => [...current.filter(item => item.id !== duplicate.id), duplicate])
		setActiveLocationView(duplicate)
		updateWorkViewRoute(duplicate.id)
		return null
	}, [captureLocationViewMutation, loadLocationViews, locationViewMutationIsCurrent, prepareLocationViewChange, updateWorkViewRoute])

	const trashLocationView = useCallback(async (target: TaskLocationView, operationID: string) => {
		const mutation = captureLocationViewMutation()
		if (activeLocationViewRef.current?.id === target.id && !await prepareLocationViewChange()) {
			return 'Conservamos la pizarra abierta porque todavía hay cambios sin confirmar.'
		}
		if (!locationViewMutationIsCurrent(mutation)) return null
		const requestTarget = locationViewsRef.current.find(item => item.id === target.id) || target
		if (!requestTarget.capabilities.can_manage || requestTarget.access_revision !== target.access_revision) return null
		const response = await trashTaskLocationView(requestTarget, operationID)
		if (!locationViewMutationIsCurrent(mutation)) return null
		if (response.status === 409) {
			await loadLocationViews()
			return 'La vista cambió en otra sesión. Actualizamos su versión; vuelve a intentar moverla a Papelera.'
		}
		if (!response.success) return taskLocationViewError(response.status, response.error)
		setLocationViews(current => current.filter(item => item.id !== target.id))
		if (activeLocationViewRef.current?.id === target.id) {
			whiteboardLeaveGuardRef.current = null
			setActiveLocationView(null)
			updateWorkViewRoute(null)
		}
		return null
	}, [captureLocationViewMutation, loadLocationViews, locationViewMutationIsCurrent, prepareLocationViewChange, updateWorkViewRoute])

  const hierarchyPageURL = useCallback((kind: 'folders' | 'lists', cursor?: string | null, folderID?: string) => {
    const params = new URLSearchParams({ limit: '50' })
    if (cursor) params.set('cursor', cursor)
    if (folderID) params.set('folder_id', folderID)
    return `/api/tasks/environments/${encodeURIComponent(activeEnvironmentId)}/${kind}?${params}`
  }, [activeEnvironmentId])

  const loadHierarchy = useCallback(async () => {
    if (!activeEnvironmentId) return false
		if (structureLifecycle === 'archive') {
			const result = await apiGet<{ folders: TaskFolder[]; root_lists: TaskList[] }>(`/api/tasks/environments/${encodeURIComponent(activeEnvironmentId)}/hierarchy?lifecycle=archive`)
			if (!result.success) {
				setHierarchyError(result.error || 'No se pudo actualizar el Archivo histórico.')
				return false
			}
			commitHierarchy({ folders: result.data?.folders || [], rootLists: result.data?.root_lists || [] })
			setFolderNextCursor(null)
			setRootListNextCursor(null)
			setHierarchyError('')
			return true
		}
    const sequence = structureSequence.current
    const controller = new AbortController()
    hierarchyPageAbortRef.current.get('refresh')?.abort()
    hierarchyPageAbortRef.current.set('refresh', controller)
    const [folderRes, rootRes] = await Promise.all([
      apiGet<{ folders: TaskFolder[]; next_cursor?: string | null }>(hierarchyPageURL('folders'), { signal: controller.signal }),
      apiGet<{ lists: TaskList[]; next_cursor?: string | null }>(hierarchyPageURL('lists'), { signal: controller.signal }),
    ])
    hierarchyPageAbortRef.current.delete('refresh')
    if (sequence !== structureSequence.current || controller.signal.aborted) return false
    if (!folderRes.success || !rootRes.success) {
      setHierarchyError(folderRes.error || rootRes.error || 'No se pudo actualizar la jerarquía del Entorno.')
      return false
    }
    const next = {
      folders: mergeFolderPage(hierarchyRef.current.folders, folderRes.data?.folders || [], false),
      rootLists: mergeRootListPage(hierarchyRef.current.rootLists, rootRes.data?.lists || [], false),
    }
    commitHierarchy(next)
    setHierarchyError('')
    return true
	}, [activeEnvironmentId, commitHierarchy, hierarchyPageURL, structureLifecycle])

  const loadStructure = useCallback(async (silent = false) => {
    if (!activeEnvironmentId) return false
    structureAbortRef.current?.abort()
    hierarchyPageAbortRef.current.forEach(controller => controller.abort())
    hierarchyPageAbortRef.current.clear()
    folderChildrenLoadingRef.current.clear()
    const controller = new AbortController()
    structureAbortRef.current = controller
    const sequence = ++structureSequence.current
    if (!silent) setHierarchyPhase('loading')
    setHierarchyError('')
		if (structureLifecycle === 'archive') {
			const result = await apiGet<{ folders: TaskFolder[]; root_lists: TaskList[] }>(`/api/tasks/environments/${encodeURIComponent(activeEnvironmentId)}/hierarchy?lifecycle=archive`, { signal: controller.signal })
			if (sequence !== structureSequence.current || controller.signal.aborted) return
			if (!result.success) {
				setHierarchyPhase('error')
				setHierarchyError(result.error || 'No se pudo cargar el Archivo histórico.')
			} else {
				commitHierarchy({ folders: result.data?.folders || [], rootLists: result.data?.root_lists || [] })
				setFolderNextCursor(null)
				setRootListNextCursor(null)
				setFolderChildrenState({})
				setWorkflows([])
				setHierarchyPhase('ready')
			}
			setStructureReady(true)
			return result.success
		}
    const [folderRes, rootRes, workflowRes] = await Promise.all([
      apiGet<{ folders: TaskFolder[]; next_cursor?: string | null }>(hierarchyPageURL('folders'), { signal: controller.signal }),
      apiGet<{ lists: TaskList[]; next_cursor?: string | null }>(hierarchyPageURL('lists'), { signal: controller.signal }),
      apiGet<{ workflows: TaskWorkflow[] }>(`/api/tasks/workflows?environment_id=${encodeURIComponent(activeEnvironmentId)}`, { signal: controller.signal }),
    ])
    if (sequence !== structureSequence.current || controller.signal.aborted) return
    if (!folderRes.success || !rootRes.success) {
      setHierarchyPhase('error')
      setHierarchyError(folderRes.error || rootRes.error || 'No se pudo cargar la jerarquía del Entorno.')
    } else {
      commitHierarchy({
        folders: mergeFolderPage(hierarchyRef.current.folders, folderRes.data?.folders || [], true),
        rootLists: mergeRootListPage([], rootRes.data?.lists || [], true),
      })
      setFolderNextCursor(folderRes.data?.next_cursor || null)
      setRootListNextCursor(rootRes.data?.next_cursor || null)
      setFolderChildrenState({})
      setHierarchyPhase('ready')
    }
    if (workflowRes.success) setWorkflows(workflowRes.data?.workflows || [])
    else if (!controller.signal.aborted) setError(workflowRes.error || 'No se pudieron cargar los flujos del Entorno.')
    setStructureReady(true)
    return folderRes.success && rootRes.success && workflowRes.success
	}, [activeEnvironmentId, commitHierarchy, hierarchyPageURL, structureLifecycle])

  const loadMoreHierarchyRoot = useCallback(async (kind: 'folders' | 'lists') => {
    const cursor = kind === 'folders' ? folderNextCursor : rootListNextCursor
    if (!activeEnvironmentId || !cursor || hierarchyMoreLoading[kind]) return
    const key = `more:${kind}`
    const controller = new AbortController()
    hierarchyPageAbortRef.current.get(key)?.abort()
    hierarchyPageAbortRef.current.set(key, controller)
    const sequence = structureSequence.current
    setHierarchyError('')
    setHierarchyMoreLoading(state => ({ ...state, [kind]: true }))
    const result = kind === 'folders'
      ? await apiGet<{ folders: TaskFolder[]; next_cursor?: string | null }>(hierarchyPageURL('folders', cursor), { signal: controller.signal })
      : await apiGet<{ lists: TaskList[]; next_cursor?: string | null }>(hierarchyPageURL('lists', cursor), { signal: controller.signal })
    hierarchyPageAbortRef.current.delete(key)
    if (sequence !== structureSequence.current || controller.signal.aborted) return
    setHierarchyMoreLoading(state => ({ ...state, [kind]: false }))
    if (!result.success) {
      setHierarchyError(result.error || `No se pudieron cargar más ${kind === 'folders' ? 'carpetas' : 'listas'}.`)
      return
    }
    if (kind === 'folders') {
      const data = result.data as { folders?: TaskFolder[]; next_cursor?: string | null }
      commitHierarchy({ ...hierarchyRef.current, folders: mergeFolderPage(hierarchyRef.current.folders, data.folders || [], false) })
      setFolderNextCursor(data.next_cursor || null)
    } else {
      const data = result.data as { lists?: TaskList[]; next_cursor?: string | null }
      commitHierarchy({ ...hierarchyRef.current, rootLists: mergeRootListPage(hierarchyRef.current.rootLists, data.lists || [], false) })
      setRootListNextCursor(data.next_cursor || null)
    }
  }, [activeEnvironmentId, commitHierarchy, folderNextCursor, hierarchyMoreLoading, hierarchyPageURL, rootListNextCursor])

  const loadFolderChildren = useCallback(async (folderID: string, more = false, retry = false) => {
    const current = folderChildrenState[folderID]
    if (!more && (folderChildrenLoadingRef.current.has(folderID) || (!retry && current?.phase === 'error') || !folderChildrenShouldLoad(current))) return
    const cursor = more ? current?.nextCursor : null
    if (more && !cursor) return
    folderChildrenLoadingRef.current.add(folderID)
    setFolderChildrenState(state => ({ ...state, [folderID]: { ...state[folderID], phase: 'loading', nextCursor: state[folderID]?.nextCursor || null, error: undefined } }))
    const key = `folder:${folderID}`
    const controller = new AbortController()
    hierarchyPageAbortRef.current.get(key)?.abort()
    hierarchyPageAbortRef.current.set(key, controller)
    const sequence = structureSequence.current
    const result = await apiGet<{ lists: TaskList[]; next_cursor?: string | null }>(hierarchyPageURL('lists', cursor, folderID), { signal: controller.signal })
    hierarchyPageAbortRef.current.delete(key)
    folderChildrenLoadingRef.current.delete(folderID)
    if (sequence !== structureSequence.current || controller.signal.aborted) return
    if (!result.success) {
      setFolderChildrenState(state => ({ ...state, [folderID]: { phase: 'error', nextCursor: cursor || null, error: result.error || 'No se pudieron cargar las listas de esta carpeta.' } }))
      return
    }
    commitHierarchy({ ...hierarchyRef.current, folders: mergeFolderListPage(hierarchyRef.current.folders, folderID, result.data?.lists || [], !more) })
    setFolderChildrenState(state => ({ ...state, [folderID]: { phase: 'ready', nextCursor: result.data?.next_cursor || null } }))
  }, [commitHierarchy, folderChildrenState, hierarchyPageURL])

  const invalidateMissingTaskScope = useCallback(async (status: number | undefined, requestedScope: Scope) => {
    if (!taskRemovalInvalidatesMountedScope('container_removed', status, activeScopeRef.current, requestedScope)) return false
    taskLoadAbortRef.current?.abort()
    taskMoreAbortRef.current?.abort()
    loadSequence.current += 1
    tasksRef.current = []
    setTasks([])
    setTaskTotal(0)
    taskNextCursorRef.current = null
    setTaskNextCursor(null)
    setTaskLoadingMore(false)
    setTaskLoadMoreError('')
    setSelectedTaskId(null)
    setEditorOpen(false)
    setEditingTask(null)
    setSubtaskParent(null)
    if (activeLocationViewRef.current) await forceCloseLocationView('Esta ubicación dejó de estar disponible. Conservamos todos los cambios que el servidor confirmó.')
    if (!taskRemovalInvalidatesMountedScope('container_removed', status, activeScopeRef.current, requestedScope)) return true
    setScope({ type: 'environment', id: activeEnvironmentId })
    setSharedScopeLabel('')
    setNotice('La ubicación dejó de estar disponible. Volvimos al Entorno y actualizamos el contenido visible.')
    return true
  }, [activeEnvironmentId, forceCloseLocationView])

  const loadTasks = useCallback(async (showLoader = false, revalidateStructure = false): Promise<boolean | undefined> => {
    if (!environmentIndexReady) return
    if (revalidateStructure) markTaskStructuralRefresh()
    const structuralRevision = taskStructuralRevision.current
    const structuralRefresh = structuralRevision > taskStructuralAppliedRevision.current
    const structuralLoadedDepth = Math.max(tasksRef.current.length, taskStructuralLoadedDepth.current)
    taskLoadAbortRef.current?.abort()
    taskMoreAbortRef.current?.abort()
    setTaskLoadingMore(false)
    const controller = new AbortController()
    taskLoadAbortRef.current = controller
    const sequence = ++loadSequence.current
    const versionsAtRequestStart = new Map(taskVersions.current)
    const accessReadEpoch = taskAccessRef.current.epoch
    const authoritativeMissingIDs = new Set(authoritativeTaskAbsences.current.keys())
    if (showLoader && !loadedOnce.current) setLoading(true)
    if (myWorkActive) {
      loadedOnce.current = true
      setLoading(false)
      return true
    }
    if (attentionOverdue && !currentUserId) return
    const params = attentionOverdue ? overdueAttentionQuery(currentUserId) : scopeQuery(scope, activeEnvironmentId)
    if (!attentionOverdue && debouncedSearch) params.set('search', debouncedSearch)
    const queryFilters = attentionOverdue
      ? { ...EMPTY_TASK_FILTERS, due: 'overdue' as const }
      : taskQueryFiltersForLifecycle(filters, view, scope.type === 'archive' || scope.type === 'trash' ? scope.type : 'active')
    if (!attentionOverdue) appendTaskFilters(params, queryFilters)
    appendTaskSort(params, sort)
    const queryKey = taskPageQueryKey(params)
    if (!attentionOverdue && !['trash', 'archive', 'shared'].includes(scope.type) && (view === 'calendar' || view === 'summary')) {
      let summarySucceeded = true
      if (view === 'summary') {
        if (summaryQueryRef.current !== queryKey) setSummary(null)
        summaryQueryRef.current = queryKey
        const result = await loadTaskSummary(params, controller.signal)
        if (sequence !== loadSequence.current || controller.signal.aborted) return
        summarySucceeded = Boolean(result.success && result.data)
        if (result.success && result.data) setSummary(result.data)
        else setError(result.error || 'No se pudo cargar el resumen')
      }
      loadedOnce.current = true
      setLoading(false)
      return summarySucceeded
    }
    const sameQuery = activeTaskQueryKeyRef.current === queryKey
    if (!sameQuery) {
      setTaskLoadingMore(false)
      setTaskLoadMoreError('')
    }
    const ganttParams = scopeQuery(scope, activeEnvironmentId)
    if (debouncedSearch) ganttParams.set('search', debouncedSearch)
    appendTaskFilters(ganttParams, queryFilters)
    const queryActive = attentionOverdue || hasActiveTaskQuery(debouncedSearch, taskFilterCount(filters))
    let taskRes: { success: boolean; data?: TaskPageResponse; error?: string; status?: number }
    let taskPageStatus: number | undefined
    const readTaskPage = async (cursor?: string) => {
      const result = await apiGet<TaskPageResponse>(`/api/tasks?${taskPageParams(params, cursor)}`, { signal: controller.signal })
      taskPageStatus = result.status
      if (sequence !== loadSequence.current || controller.signal.aborted) throw new DOMException('Aborted', 'AbortError')
      if (!result.success || !result.data) throw new Error(result.error || 'No se pudieron cargar las tareas')
      return normalizeTaskPageResponse(result.data)
    }
    try {
      const data = structuralRefresh
        ? await readTaskPage()
        : await collectTaskWindow(readTaskPage, sameQuery ? tasksRef.current.length : 0)
      taskRes = { success: true, data }
    } catch (cause) {
      taskRes = { success: false, error: cause instanceof Error ? cause.message : 'No se pudieron cargar las tareas', status: taskPageStatus }
    }
    if (sequence !== loadSequence.current || controller.signal.aborted) return
    if (structuralRefresh && taskRes.success) {
      try {
        const snapshot = await collectTaskStructuralSnapshot(taskRes.data || { tasks: [], total: 0 }, sameQuery ? structuralLoadedDepth : 0, async cursor => {
          const page = await apiGet<TaskPageResponse>(`/api/tasks?${taskPageParams(params, cursor)}`, { signal: controller.signal })
          if (!page.success || !page.data) throw new Error(page.error || 'No se pudieron revalidar todas las páginas de tareas.')
          return normalizeTaskPageResponse(page.data)
        }, () => sequence === loadSequence.current && !controller.signal.aborted)
        if (!snapshot) return
        taskRes = { ...taskRes, data: snapshot }
      } catch (failure) {
        if (sequence !== loadSequence.current || controller.signal.aborted) return
        setError(failure instanceof Error ? failure.message : 'No se pudieron revalidar todas las páginas de tareas.')
        setLoading(false)
        return false
      }
    }
    if (sequence !== loadSequence.current || controller.signal.aborted) return
    if (structuralRefresh && !taskRes.success && await invalidateMissingTaskScope(taskRes.status, scope)) return
    if (taskRes.success) {
      const visibleInCurrentStructure = (task: Task) => (scope.type === 'folder' && task.folder_id
        ? task.folder_id === scope.id && !task.deleted_at && !task.parent_task_id
        : taskBelongsToWorkspaceScope(task, scope, activeEnvironmentId, hierarchyRef.current.folders, tasksRef.current.some(current => current.id === task.id)))
        && taskMatchesWorkspaceFilters(task, queryFilters, view, debouncedSearch)
      const loadedTasks = (taskRes.data?.tasks || []).flatMap(canonical => {
        if (!taskAccessRef.current.confirmRead(canonical, accessReadEpoch)) return []
        const current = tasksRef.current.find(task => task.id === canonical.id) || canonical
        const result = reconcileTaskVisualMutation(visualMutationLedgerRef.current, current, canonical)
        visualMutationLedgerRef.current = result.ledger
        const next = result.task
        const visible = structuralRefresh ? visibleInCurrentStructure(next)
          : taskBelongsToWorkspaceScope(next, scope, activeEnvironmentId, folders, tasksRef.current.some(task => task.id === next.id))
            && taskMatchesWorkspaceFilters(next, queryFilters, view, debouncedSearch)
        return visible ? [next] : []
      })
      setTasks(current => {
        const currentByID = new Map(current.map(task => [task.id, task]))
        const reconciled = loadedTasks.flatMap(task => {
          const incomingVersion = task.version || 0
          const knownVersion = taskVersions.current.get(task.id) || 0
          const deletedVersion = taskTombstones.current.get(task.id)
          const resolution = resolveTaskPageItem(incomingVersion, knownVersion, scope.type === 'trash' ? undefined : deletedVersion, currentByID.has(task.id))
          if (resolution === 'preserve-current') {
            const newer = currentByID.get(task.id)
            return newer && (newer.version || 0) >= knownVersion && (!structuralRefresh || visibleInCurrentStructure(newer)) ? [newer] : []
          }
          if (resolution === 'reject') return []
          taskVersions.current.set(task.id, Math.max(knownVersion, incomingVersion))
          if (scope.type !== 'trash') taskTombstones.current.delete(task.id)
          return [task]
        })
        const merged = structuralRefresh
          ? mergeTaskStructuralSnapshot(current, reconciled, versionsAtRequestStart, task => taskAccessRef.current.canAccept(task) && !taskTombstones.current.has(task.id) && visibleInCurrentStructure(task), authoritativeMissingIDs)
          : mergeTaskPage(current, reconciled, sameQuery ? 'refresh' : 'replace', authoritativeMissingIDs, { complete: true })
        if (!structuralRefresh) {
          const loadedIDs = new Set(loadedTasks.map(task => task.id))
          for (const task of current) {
            if (!loadedIDs.has(task.id) && shouldPreserveConcurrentTask(
              task,
              versionsAtRequestStart.get(task.id) || 0,
              queryActive,
              taskTombstones.current.get(task.id) !== undefined,
              queryFilters,
              view,
              taskMatchesWorkspaceFilters(task, queryFilters, view, debouncedSearch),
            ) && taskBelongsToWorkspaceScope(task, scope, activeEnvironmentId, folders, true) && taskMatchesWorkspaceFilters(task, queryFilters, view, debouncedSearch)) merged.push(task)
          }
        }
        return Array.from(new Map(merged.map(task => [task.id, task])).values())
      })
      activeTaskQueryKeyRef.current = queryKey
      if (!Object.keys(visualMutationLedgerRef.current).length) setTaskTotal(taskRes.data?.total || 0)
      const loadedIDs = new Set(loadedTasks.map(task => task.id))
      Array.from(authoritativeMissingIDs).forEach(taskID => authoritativeTaskAbsences.current.delete(taskID))
      const nextCursor = taskRes.data?.next_cursor || null
      taskNextCursorRef.current = nextCursor
      setTaskNextCursor(nextCursor)
    }
    else if (!controller.signal.aborted) setError(taskRes.error || 'No se pudieron cargar las tareas')
    let refreshSucceeded = taskRes.success
    if (!attentionOverdue && view === 'gantt') {
      const ganttRes = await apiGet<TaskGanttData>(`/api/tasks/gantt?${ganttParams}`, { signal: controller.signal })
      if (sequence !== loadSequence.current || controller.signal.aborted) return
      refreshSucceeded = refreshSucceeded && Boolean(ganttRes.success && ganttRes.data)
      if (ganttRes.success && ganttRes.data) setGantt({
        tasks: (ganttRes.data.tasks || []).filter(canonical => taskAccessRef.current.confirmRead(canonical, accessReadEpoch)).map(canonical => {
          const current = tasksRef.current.find(task => task.id === canonical.id) || canonical
          const result = reconcileTaskVisualMutation(visualMutationLedgerRef.current, current, canonical)
          visualMutationLedgerRef.current = result.ledger
          return result.task
        }),
        dependencies: ganttRes.data.dependencies || [],
        critical_task_ids: ganttRes.data.critical_task_ids || [],
        slack_minutes: ganttRes.data.slack_minutes || {},
        unscheduled_count: ganttRes.data.unscheduled_count || 0,
      })
      else if (!ganttRes.success && !controller.signal.aborted) setError(ganttRes.error || 'No se pudo cargar el diagrama Gantt')
    }
    if (refreshSucceeded && structuralRefresh && taskStructuralRevision.current === structuralRevision) {
      taskStructuralAppliedRevision.current = structuralRevision
      taskStructuralLoadedDepth.current = 0
    }
    loadedOnce.current = true
    setLoading(false)
    return refreshSucceeded
  }, [activeEnvironmentId, attentionOverdue, currentUserId, environmentIndexReady, invalidateMissingTaskScope, markTaskStructuralRefresh, myWorkActive, scope, debouncedSearch, filters, sort, view])

  const applyEnvironmentRemoval = useCallback(async (environmentID: string) => {
    removedEnvironmentIDs.current.add(environmentID)
    environmentIndexRequest.current.controller?.abort()
    environmentIndexRequest.current.generation += 1
    setEnvironments(current => current.filter(item => item.id !== environmentID))
    if (environmentWindowTargetRef.current?.id === environmentID) { setEnvironmentWindowOpen(false); setEnvironmentWindowTarget(null) }
    if (activeEnvironmentIDRef.current === environmentID) {
      if (activeLocationViewRef.current) await forceCloseLocationView('El Entorno pasó a Papelera. La pizarra y su contenido se conservan.')
      taskLoadAbortRef.current?.abort(); taskMoreAbortRef.current?.abort(); loadSequence.current += 1
      structureAbortRef.current?.abort(); structureSequence.current += 1
      hierarchyPageAbortRef.current.forEach(controller => controller.abort()); hierarchyPageAbortRef.current.clear()
      tasksRef.current = []; setTasks([]); setTaskTotal(0); setTaskNextCursor(null)
      setGantt(current => ({ ...current, tasks: [] })); setSummary(null)
      commitHierarchy({ folders: [], rootLists: [] }); setFolderChildrenState({}); setWorkflows([]); setStructureReady(false); setLocationViews([])
      setSelectedTaskId(null); setEditorOpen(false); setEditingTask(null); setSubtaskParent(null); setStructureOpen(false)
      activeEnvironmentIDRef.current = ''; setActiveEnvironmentId(''); setScope({ type: 'all' }); setSharedScopeLabel('')
      if (typeof window !== 'undefined') {
        localStorage.removeItem(taskEnvironmentPreferenceKey(currentAccountId, currentUserId))
        const url = new URL(window.location.href)
        url.searchParams.delete('environment'); url.searchParams.delete('task'); url.searchParams.delete('work_view')
        window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
      }
    }
    const refreshed = await loadEnvironmentIndex()
    if (refreshed === false) throw new Error('La eliminación se guardó, pero no se pudo actualizar el índice de Entornos.')
  }, [commitHierarchy, currentAccountId, currentUserId, forceCloseLocationView, loadEnvironmentIndex])

  const handleHierarchyChanged = useCallback(async (mutation?: TaskContainerLifecycleMutation) => {
    if (mutation?.type === 'environment') { await applyEnvironmentRemoval(mutation.id); return }
    await loadEnvironmentIndex()
    if (!mutation) {
      await loadStructure()
      await loadTasks(false)
      return
    }
    markTaskStructuralRefresh()
    const selectedScopeRemoved = await applyActiveContainerRemoval(mutation)
    applyHierarchySnapshot(mutation.hierarchyCounts, mutation.operationID)
    const refreshed = await loadStructure(true)
    if (refreshed === false) throw new Error('El cambio se guardó, pero no se pudo actualizar la jerarquía.')
    if (refreshed === undefined) return
    if (!selectedScopeRemoved && await loadTasks(false) === false) throw new Error('El cambio se guardó, pero no se pudieron actualizar las tareas.')
  }, [applyActiveContainerRemoval, applyEnvironmentRemoval, applyHierarchySnapshot, loadEnvironmentIndex, loadStructure, loadTasks, markTaskStructuralRefresh])

  const loadMoreTasks = useCallback(async () => {
    const cursor = taskNextCursorRef.current
    if (!cursor || taskLoadingMore) return
    const params = attentionOverdue ? overdueAttentionQuery(currentUserId) : scopeQuery(scope, activeEnvironmentId)
    if (!attentionOverdue && debouncedSearch) params.set('search', debouncedSearch)
    if (!attentionOverdue) appendTaskFilters(params, taskQueryFiltersForLifecycle(filters, view, scope.type === 'archive' || scope.type === 'trash' ? scope.type : 'active'))
    appendTaskSort(params, sort)
    const queryKey = taskPageQueryKey(params)
    if (queryKey !== activeTaskQueryKeyRef.current) return
    taskMoreAbortRef.current?.abort()
    const controller = new AbortController()
    taskMoreAbortRef.current = controller
    const sequence = loadSequence.current
    const accessReadEpoch = taskAccessRef.current.epoch
    setTaskLoadingMore(true)
    setTaskLoadMoreError('')
    const result = await apiGet<TaskPageResponse>(`/api/tasks?${taskPageParams(params, cursor)}`, { signal: controller.signal })
    if (sequence !== loadSequence.current || controller.signal.aborted || queryKey !== activeTaskQueryKeyRef.current) return
    if (result.status === 409 && sort.sort_by === 'title') {
      setTaskLoadingMore(false)
      if (await loadTasks(false)) setNotice('La lista cambió. Actualizamos las tareas para que puedas continuar.')
      return
    }
    if (!result.success) {
      setTaskLoadMoreError(result.error || 'No se pudo cargar la siguiente página de tareas.')
      setTaskLoadingMore(false)
      return
    }
    let page: TaskPageResponse
    try {
      page = normalizeTaskPageResponse(result.data)
    } catch (cause) {
      setTaskLoadMoreError(cause instanceof Error ? cause.message : 'No se pudo cargar la siguiente página de tareas.')
      setTaskLoadingMore(false)
      return
    }
    const currentIDs = new Set(tasksRef.current.map(task => task.id))
    const incoming = page.tasks.filter(task => {
      if (!taskAccessRef.current.confirmRead(task, accessReadEpoch)) return false
      const knownVersion = taskVersions.current.get(task.id) || 0
      const deletedVersion = taskTombstones.current.get(task.id)
      const resolution = resolveTaskPageItem(task.version || 0, knownVersion, scope.type === 'trash' ? undefined : deletedVersion, currentIDs.has(task.id))
      // The current item is already retained by append; only canonical rows
      // need to enter the merge.
      if (resolution !== 'accept') return false
      taskVersions.current.set(task.id, Math.max(knownVersion, task.version || 0))
      return true
    })
    setTasks(current => mergeTaskPage(current, incoming, 'append'))
    if (!Object.keys(visualMutationLedgerRef.current).length) setTaskTotal(page.total)
    const nextCursor = page.next_cursor || null
    taskNextCursorRef.current = nextCursor
    setTaskNextCursor(nextCursor)
    setTaskLoadingMore(false)
  }, [activeEnvironmentId, attentionOverdue, currentUserId, debouncedSearch, filters, loadTasks, scope, sort, taskLoadingMore, view])

  // An operation can finish after its originating list has unmounted. Apply
  // queued reads to the current query, never the callback's captured one.
  const currentLoaders = useRef({ loadStructure, loadHierarchy, loadTasks })
  currentLoaders.current = { loadStructure, loadHierarchy, loadTasks }
  const workspaceMounted = useRef(true)
  useEffect(() => {
    workspaceMounted.current = true
    return () => { workspaceMounted.current = false }
  }, [])
  const reconcileQueuedRealtime = useCallback(() => {
    if (!workspaceMounted.current) return
    if (reconciliationTimer.current) clearTimeout(reconciliationTimer.current)
    reconciliationTimer.current = setTimeout(() => {
      reconciliationTimer.current = null
      if (boardDragActive.current || pendingOperations.current.size > 0 || !queuedRealtimeRefresh.current) return
      const refreshStructure = queuedStructureRefresh.current
      const refreshHierarchy = queuedHierarchyRefresh.current
      queuedRealtimeRefresh.current = false
      queuedStructureRefresh.current = false
      queuedHierarchyRefresh.current = false
      const { loadStructure, loadHierarchy, loadTasks } = currentLoaders.current
      if (refreshStructure) void loadStructure(taskStructuralRevision.current > taskStructuralAppliedRevision.current)
      else if (refreshHierarchy) void loadHierarchy()
      void loadTasks(false)
    }, 0)
  }, [])

  const handleBoardOperation = useCallback((operationId: string, active: boolean) => {
    const existingTimer = pendingOperationTimers.current.get(operationId)
    if (existingTimer) clearTimeout(existingTimer)
    if (active) {
      pendingOperations.current.add(operationId)
      const timeout = setTimeout(() => {
        pendingOperationTimers.current.delete(operationId)
        pendingOperations.current.delete(operationId)
        reconcileQueuedRealtime()
      }, 15_000)
      pendingOperationTimers.current.set(operationId, timeout)
      return
    }
    pendingOperationTimers.current.delete(operationId)
    pendingOperations.current.delete(operationId)
    reconcileQueuedRealtime()
  }, [reconcileQueuedRealtime])

  const handleBoardDragState = useCallback((active: boolean) => {
    boardDragActive.current = active
    setTaskDragActiveState(active)
    if (active) {
      boardSidebarWasCollapsedRef.current = sidebarCollapsed
      if (sidebarCollapsed) setSidebarCollapsed(false)
      return
    }
    setTaskDropTarget(null)
    if (boardSidebarWasCollapsedRef.current) setSidebarCollapsed(true)
    boardSidebarWasCollapsedRef.current = false
    reconcileQueuedRealtime()
  }, [reconcileQueuedRealtime, sidebarCollapsed])

  const creationTarget = { inlineScope, scope, folders, view, search, filters, globalAttention, activeLocationView, reconcileCanonicalTask }
  const currentCreationTarget = useRef(creationTarget)
  currentCreationTarget.current = creationTarget
  const revealCreatedTask = useCallback((saved: Task, operationID?: string, hierarchyCounts?: TaskHierarchyCounts) => {
    const active = currentCreationTarget.current
    if (!workspaceMounted.current || inlineScope.drafts !== active.inlineScope.drafts ||
        getAuthScope() !== draftAuthScope || isAuthIdentityChanging() ||
        (currentAccountId && saved.account_id !== currentAccountId)) return
    if (activeEnvironmentIDRef.current !== activeEnvironmentId ||
        (saved.environment_id && saved.environment_id !== activeEnvironmentId)) {
      scheduleEnvironmentInventory()
      return
    }
    if (!acceptCanonicalTask(saved, 'created')) return
    reconcileTaskHierarchyMutation(null, saved, hierarchyCounts, operationID)
    const hasCanonicalCounts = Boolean(hierarchyCounts) || Boolean(operationID && hierarchyCountOperations.current.get(operationID) === 'canonical')
    if (!hasCanonicalCounts) void currentLoaders.current.loadHierarchy()
    if (active.globalAttention || active.activeLocationView || active.scope.type === 'archive' ||
        !taskBelongsToWorkspaceScope(saved, active.scope, activeEnvironmentId, active.folders)) return
    // Only the initiating view may clear a query and focus its new row. In
    // another matching view, reconcile normally and let any pending GET finish.
    if (active.inlineScope !== inlineScope || active.view !== view || active.search !== search || active.filters !== filters) {
      active.reconcileCanonicalTask(saved, 'created', operationID)
      return
    }
    const clearedQuery = hasActiveTaskQuery(search, taskFilterCount(filters)) && !taskMatchesWorkspaceFilters(saved, filters, view, search)
    if (refreshTimer.current) {
      clearTimeout(refreshTimer.current)
      refreshTimer.current = null
    }
    taskLoadAbortRef.current?.abort()
    if (clearedQuery) {
      setSearch('')
      setDebouncedSearch('')
      setFilters(EMPTY_TASK_FILTERS)
    }
    setTasks(current => upsertCanonicalTask(current, saved))
    setRecentlyCreatedTaskId(saved.id)
    setNotice(clearedQuery ? 'Limpiamos la búsqueda y los filtros para mostrar la tarea creada.' : 'Tarea creada y lista para trabajar.')
    if (creationHighlightTimer.current) clearTimeout(creationHighlightTimer.current)
    creationHighlightTimer.current = setTimeout(() => {
      setRecentlyCreatedTaskId('')
      setNotice('')
    }, 4200)
  }, [acceptCanonicalTask, activeEnvironmentId, currentAccountId, draftAuthScope, filters, inlineScope, reconcileTaskHierarchyMutation, scheduleEnvironmentInventory, search, view])

  useEffect(() => { void loadEnvironmentIndex() }, [loadEnvironmentIndex])
	useEffect(() => { void loadLocationViews() }, [loadLocationViews])
	useEffect(() => {
		if (!environmentIndexReady) return
		void activateLocationViewFromCurrentRoute()
	}, [activateLocationViewFromCurrentRoute, environmentIndexReady])
	useEffect(() => {
		if (typeof window === 'undefined') return
		const onPopState = () => {
			void activateLocationViewFromCurrentRoute()
		}
		window.addEventListener('popstate', onPopState)
		return () => window.removeEventListener('popstate', onPopState)
	}, [activateLocationViewFromCurrentRoute])
  useEffect(() => {
    if (!environmentIndexReady || !activeEnvironmentId) return
    setStructureReady(false)
    containerScopeFallbacks.current.clear()
    commitHierarchy({ folders: [], rootLists: [] })
    setHierarchyPhase('idle')
    setHierarchyError('')
    setFolderNextCursor(null)
    setRootListNextCursor(null)
    setHierarchyMoreLoading({ folders: false, lists: false })
    setFolderChildrenState({})
    setWorkflows([])
    void loadStructure()
  }, [activeEnvironmentId, commitHierarchy, environmentIndexReady, loadStructure])
  useEffect(() => {
    if (!structureReady) return
    const locationScopeStillAuthoritative = Boolean(activeLocationView
			&& activeLocationView.scope.scope_type === scope.type
			&& activeLocationView.scope.scope_id === ('id' in scope ? scope.id : ''))
    if (!locationScopeStillAuthoritative && ((scope.type === 'folder' && !folders.some(folder => folder.id === scope.id))
      || (scope.type === 'list' && !lists.some(list => list.id === scope.id)))) {
      setScope(activeEnvironmentId ? { type: 'environment', id: activeEnvironmentId } : { type: 'all' })
    }
  }, [activeEnvironmentId, activeLocationView, scope, lists, folders, structureReady])
  useEffect(() => { void loadTasks(!loadedOnce.current) }, [loadTasks])
  useEffect(() => {
    tasksRef.current = tasks
    for (const task of tasks) taskVersions.current.set(task.id, Math.max(taskVersions.current.get(task.id) || 0, task.version || 0))
  }, [tasks])
	useEffect(() => { activeLocationViewRef.current = activeLocationView }, [activeLocationView])
  useEffect(() => () => {
    taskLoadAbortRef.current?.abort()
    taskMoreAbortRef.current?.abort()
    structureAbortRef.current?.abort()
    hierarchyPageAbortRef.current.forEach(controller => controller.abort())
    hierarchyPageAbortRef.current.clear()
		locationViewAbortRef.current?.abort()
		locationViewRouteAbortRef.current?.abort()
		locationViewRouteGenerationRef.current += 1
    if (reconciliationTimer.current) clearTimeout(reconciliationTimer.current)
    if (refreshTimer.current) clearTimeout(refreshTimer.current)
    if (creationHighlightTimer.current) clearTimeout(creationHighlightTimer.current)
    if (environmentInventoryTimer.current) clearTimeout(environmentInventoryTimer.current)
    environmentIndexRequest.current.controller?.abort()
    pendingOperationTimers.current.forEach(timer => clearTimeout(timer))
    pendingOperationTimers.current.clear()
  }, [])
  useEffect(() => {
    const nav = navRef.current
    if (!nav) return
    const update = () => setNavOverflow({ top: nav.scrollTop > 2, bottom: nav.scrollTop + nav.clientHeight < nav.scrollHeight - 2 })
    update()
    nav.addEventListener('scroll', update, { passive: true })
    const observer = new ResizeObserver(update)
    observer.observe(nav)
    const mutation = new MutationObserver(update)
    mutation.observe(nav, { childList: true, subtree: true })
    return () => { nav.removeEventListener('scroll', update); observer.disconnect(); mutation.disconnect() }
  }, [sidebarCollapsed, folders, rootLists])
  useEffect(() => { localStorage.setItem('tasks:view', view) }, [view])
  useEffect(() => {
    setSubtaskDisplayMode(readTaskSubtaskDisplayMode(taskListSubtaskScope))
  }, [taskListSubtaskScope])
  useEffect(() => {
    const element = workspaceRef.current
    if (!element) return
    const navigation = taskNavigationPanelRef.current
    const main = mainRef.current
    const measure = () => {
      if (main) setMainWidth(Math.floor(main.getBoundingClientRect().width))
      setWorkspaceWidth(Math.round(element.getBoundingClientRect().width || 0))
      if (!navigation) {
        setTaskNavigationWidth(0)
        return
      }
      const position = window.getComputedStyle(navigation).position
      setTaskNavigationWidth(position === 'absolute' || position === 'fixed' ? 0 : Math.round(navigation.getBoundingClientRect().width || 0))
    }
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    if (navigation) observer.observe(navigation)
    if (main) observer.observe(main)
    measure()
    return () => observer.disconnect()
  }, [sidebarCollapsed])
  useEffect(() => {
    // The initial environment selection clears the previous detail just like
    // a real environment switch. Consume a task link only after that reset,
    // and never replay it on a later navigation or inventory refresh.
    if (!environmentIndexReady || initialTaskLinkHandled.current) return
    initialTaskLinkHandled.current = true
    const route = new URLSearchParams(window.location.search)
    const taskFromURL = route.get('task')
    if (!taskFromURL || route.get('work_view') || selectedTaskIdRef.current) return
    const attention = route.get('attention')
    if (attention === 'my-work' || !activeEnvironment || !currentUserId || !currentAccountId ||
        activeEnvironment.account_id !== currentAccountId ||
        !(activeEnvironment.capabilities ?? activeEnvironment.permissions)?.can_view) return
    const requestedEnvironment = route.get('environment')
    if (requestedEnvironment && requestedEnvironment !== activeEnvironment.id) return
    if (attention === 'overdue') setPendingAttentionTaskId(taskFromURL)
    else setSelectedTaskId(taskFromURL)
  }, [activeEnvironment, currentAccountId, currentUserId, environmentIndexReady])
	useEffect(() => subscribeWebSocket(async raw => {
    const message = raw as { event?: string; data?: { action?: string; environment_id?: string; origin?: string; attachment_scope?: string; task?: Task; task_id?: string; list_id?: string; folder_id?: string; target_type?: 'task' | 'list' | 'folder' | 'environment'; target_id?: string; description?: string; updated_at?: string; version?: number; operation_id?: string; structure_changed?: boolean; hierarchy_counts?: TaskHierarchyCounts; order?: { list_id?: string; task_ids?: string[] } } }
    if (message.event !== 'task_update' && message.event !== 'task_overdue') return
    const payload = message.data || {}
    const action = payload.action || ''
    if ((action === 'container_removed' || action === 'container_restored') && payload.environment_id !== activeEnvironmentId) return
    if (action === 'container_removed' || action === 'container_restored') markTaskStructuralRefresh()
		if (action === 'whiteboard_hub_changed') {
			void revalidateLocationViewAccess()
			return
		}
		if (action === 'whiteboard_work_hub_revoked') {
			invalidateLocationViewMutations()
			setLocationViews([])
			setLocationViewsFeatureEnabled(false)
			void (async () => {
				if (activeLocationViewRef.current) {
					await forceCloseLocationView('Tu acceso a las pizarras de Work cambió. Cerramos el lienzo hasta confirmar nuevamente tus permisos.')
				}
				await revalidateLocationViewAccess()
			})()
			return
		}
    if (action === 'access_revoked' && payload.target_id) {
      const targetType = payload.target_type
      if (targetType === 'task' || targetType === 'list' || targetType === 'folder' || targetType === 'environment') {
        taskAccessRef.current.revoke(targetType, payload.target_id, [...taskWriteSnapshotsRef.current.values(), ...tasksRef.current])
        const retainedLedger = { ...visualMutationLedgerRef.current }
        for (const [id, task] of taskWriteSnapshotsRef.current) {
          if (!taskAccessRef.current.canAccept(task)) {
            taskWriteSnapshotsRef.current.delete(id)
            taskVisualWriteIntentsRef.current.delete(id)
            delete retainedLedger[id]
          }
        }
        visualMutationLedgerRef.current = retainedLedger
      }
      // Invalidate immediately, before any awaited close or delayed refresh.
      taskLoadAbortRef.current?.abort()
      taskMoreAbortRef.current?.abort()
      loadSequence.current += 1
      setTaskLoadingMore(false)
      setSummary(null)
      if (payload.target_type === 'task') {
        authoritativeTaskAbsences.current.set(payload.target_id, taskVersions.current.get(payload.target_id) || 0)
        tasksRef.current = tasksRef.current.filter(task => task.id !== payload.target_id)
        setTasks(tasksRef.current)
        setGantt(current => ({ ...current, tasks: current.tasks.filter(task => task.id !== payload.target_id) }))
      } else {
        // A minimal revocation cannot safely describe every hidden descendant.
        tasksRef.current = []
        setTasks([])
        setGantt(current => ({ ...current, tasks: [] }))
      }
		const openLocation = activeLocationViewRef.current
		const revokedOpenLocation = Boolean(openLocation && (
			(payload.target_type === 'environment' && openLocation.environment_id === payload.target_id)
			|| (payload.target_type === openLocation.scope.scope_type && openLocation.scope.scope_id === payload.target_id)
		))
		if (revokedOpenLocation) {
			await forceCloseLocationView('Tu acceso a la ubicación de esta pizarra cambió. La pizarra ya no puede continuar abierta con los permisos anteriores.')
		}
      setSharedHubRevision(current => current + 1)
      if (payload.target_type === 'task') {
        setTasks(current => current.filter(task => task.id !== payload.target_id))
        if (selectedTaskId === payload.target_id) setSelectedTaskId(null)
        if (editingTask?.id === payload.target_id || subtaskParent?.id === payload.target_id) {
          setEditorOpen(false)
          setEditingTask(null)
          setSubtaskParent(null)
        }
        setNotice('Tu acceso a una tarea cambió. Cerramos sus superficies y actualizamos el trabajo visible.')
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => { void loadTasks(false); void loadHierarchy() }, 120)
      } else if (payload.target_type === 'environment') {
        setEnvironments(current => current.filter(environment => environment.id !== payload.target_id))
        setSelectedTaskId(null)
        setEditorOpen(false)
        setEditingTask(null)
        setSubtaskParent(null)
        setStructureOpen(false)
        setEnvironmentWindowOpen(false)
        if (activeEnvironmentId === payload.target_id) {
          setActiveEnvironmentId('')
          setScope({ type: 'all' })
          commitHierarchy({ folders: [], rootLists: [] })
          if (typeof window !== 'undefined') localStorage.removeItem(taskEnvironmentPreferenceKey(currentAccountId, currentUserId))
          void loadEnvironmentIndex()
        } else {
          void loadTasks(false)
        }
        setNotice('Tu acceso a un Entorno cambió. La jerarquía protegida dejó de mostrarse.')
      } else {
        if ((scope.type === 'folder' && payload.target_type === 'folder' && scope.id === payload.target_id)
          || (scope.type === 'list' && payload.target_type === 'list' && scope.id === payload.target_id)) {
          setScope({ type: 'all' })
          setSharedScopeLabel('')
        }
        setSelectedTaskId(null)
        setNotice('Tu acceso a una parte del Entorno cambió. Actualizamos la jerarquía visible.')
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => { void loadStructure(); void loadTasks(false) }, 120)
      }
      if (typeof window !== 'undefined') {
        const url = new URL(window.location.href)
        if (url.searchParams.has('task')) {
          url.searchParams.delete('task')
          window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
        }
      }
      return
    }
    if (action === 'environment_trashed' || action === 'environment_removed' || (action === 'container_removed' && payload.target_type === 'environment')) {
      const id = payload.environment_id || payload.target_id
      if (id) await applyEnvironmentRemoval(id)
      return
    }
		if (action === 'access_changed') {
			setSharedHubRevision(current => current + 1)
			if (refreshTimer.current) clearTimeout(refreshTimer.current)
			refreshTimer.current = setTimeout(() => {
				void loadTasks(false)
				if (payload.target_type === 'task') return
				void loadStructure()
				void loadLocationViews()
				if (payload.target_type === 'environment') void loadEnvironmentIndex()
			}, 120)
			return
		}
		if (myWorkActive) return
		if (attentionOverdue) {
			if (refreshTimer.current) clearTimeout(refreshTimer.current)
			refreshTimer.current = setTimeout(() => void loadTasks(false), 120)
			return
		}
    if (taskEnvironmentStructureEvent(action) || (payload.task && taskEnvironmentInventoryChanged(tasksRef.current.find(task => task.id === payload.task?.id), payload.task)) || action === 'deleted' || action === 'restored' || action === 'bulk_moved') scheduleEnvironmentInventory()
		const structureActions = new Set(['environment_archived', 'environment_unarchived', 'environment_trashed', 'environment_restored', 'environment_purged', 'folder_created', 'folder_updated', 'folder_archived', 'folder_unarchived', 'container_removed', 'container_restored', 'folder_trashed', 'folder_restored', 'folder_purged', 'list_created', 'list_updated', 'list_archived', 'list_unarchived', 'list_trashed', 'list_deleted', 'list_restored', 'list_purged', 'workflow_created', 'workflow_updated', 'status_created', 'status_updated', 'status_deleted'])
    const lifecycleMutation = structureLifecycle === 'active' ? taskContainerLifecycleMutationFromEvent(action, payload) : null
    const lifecycleScopeChanged = lifecycleMutation ? await applyActiveContainerRemoval(lifecycleMutation) : false
    const operationKnownBeforeSnapshot = Boolean(payload.operation_id && hierarchyCountOperations.current.has(payload.operation_id))
    const countsApplied = applyHierarchySnapshot(payload.hierarchy_counts, payload.operation_id)
    const reloadHierarchyForMinimalEvent = shouldReloadHierarchyForMinimalTaskEvent(payload)
    if (shouldIgnoreTaskOperationEcho(
      payload.operation_id,
      Boolean(payload.operation_id && pendingOperations.current.has(payload.operation_id)),
      operationKnownBeforeSnapshot,
      action,
    )) return
    if (boardDragActive.current || pendingOperations.current.size > 0) {
      queuedRealtimeRefresh.current = true
      if (structureActions.has(action) || action === 'restored' || payload.structure_changed) queuedStructureRefresh.current = true
      else if (reloadHierarchyForMinimalEvent) queuedHierarchyRefresh.current = true
      return
    }
    if (structureActions.has(action)) {
      if (refreshTimer.current) clearTimeout(refreshTimer.current)
      refreshTimer.current = setTimeout(() => {
        if (action === 'container_removed' || action === 'container_restored') {
          void (async () => {
            const scopeAtStart = activeScopeRef.current
            await loadStructure(true)
            if (scopeAtStart.type === 'list' || scopeAtStart.type === 'folder') {
              const resource = scopeAtStart.type === 'folder' ? 'folders' : 'lists'
              // Missing from a paginated first page is not proof of removal.
              // A 403 here means visible without access governance; only 404 invalidates the scope.
              const access = await apiGet(`/api/tasks/${resource}/${encodeURIComponent(scopeAtStart.id)}/access`)
              if (await invalidateMissingTaskScope(access.status, scopeAtStart)) return
            }
            await revalidateLocationViewAccess()
            await loadTasks(false)
          })()
          return
        }
        if (lifecycleMutation) {
          void loadHierarchy()
          if (!lifecycleScopeChanged) void loadTasks(false)
          return
        }
        void loadStructure()
        void loadTasks(false)
      }, 180)
      return
    }
    if (action === 'deleted' && payload.task_id) {
      if (payload.task?.parent_task_id) {
        setSubtaskRealtimeEvent({ task: payload.task, action, operationID: payload.operation_id })
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 120)
        return
      }
      const deletedVersion = payload.task?.version || payload.version
      if (!markTaskDeleted(payload.task_id, deletedVersion)) return
      const deletedTask = tasksRef.current.find(task => task.id === payload.task_id)
      setTasks(current => current.filter(task => task.id !== payload.task_id))
      if (!countsApplied) {
        applyTaskHierarchyMutation(deletedTask, null)
        void loadHierarchy()
      }
      if (view === 'gantt' || scope.type === 'trash') {
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 120)
      }
      return
    }
    if (action === 'description_updated' && payload.task_id) {
      if (hasActiveTaskQuery(search, taskFilterCount(filters))) {
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 180)
        return
      }
      setTasks(current => reconcileTaskDescriptionRealtime(current, payload).tasks)
      return
    }
    if (payload.task) {
      if (payload.task.parent_task_id) {
        setSubtaskRealtimeEvent({ task: payload.task, action, operationID: payload.operation_id })
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 120)
        return
      }
      const incoming = payload.task
      if (hasActiveTaskQuery(search, taskFilterCount(filters))) {
        reconcileCanonicalTasks([incoming], action, payload.order, payload.operation_id)
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 180)
        if (!countsApplied && (action === 'created' || action === 'restored' || payload.structure_changed)) void loadHierarchy()
        return
      }
      const previous = tasksRef.current.find(task => task.id === incoming.id)
      if (!reconcileCanonicalTasks([incoming], action, payload.order, payload.operation_id).length) return
      if (!countsApplied && (action === 'created' || action === 'restored' || payload.structure_changed || (previous && previous.list_id !== incoming.list_id) || (previous && previous.status_id !== incoming.status_id))) {
        applyTaskHierarchyMutation(previous, incoming)
        void loadHierarchy()
      }
      if (view === 'gantt' || view === 'summary' || debouncedSearch || taskFilterCount(filters)) {
        if (refreshTimer.current) clearTimeout(refreshTimer.current)
        refreshTimer.current = setTimeout(() => void loadTasks(false), 180)
      }
      return
    }
    if (payload.task_id && ['comment_created', 'comment_deleted', 'attachment_added', 'attachment_deleted'].includes(action)) {
      setTasks(current => current.map(task => reconcileTaskMediaCounts(task, payload)))
      if (refreshTimer.current) clearTimeout(refreshTimer.current)
      refreshTimer.current = setTimeout(() => void loadTasks(false), 180)
      return
    }
    if (refreshTimer.current) clearTimeout(refreshTimer.current)
    refreshTimer.current = setTimeout(() => {
      void loadTasks(false)
      if (reloadHierarchyForMinimalEvent) void loadHierarchy()
    }, 180)
	  }, () => {
			void revalidateLocationViewAccess()
		}, () => {
			invalidateLocationViewMutations()
			setLocationViews([])
			setLocationViewsFeatureEnabled(false)
			if (activeLocationViewRef.current) {
				void forceCloseLocationView('Se interrumpió la revalidación en tiempo real. Cerramos la pizarra de Work hasta recuperar una conexión autorizada.')
			}
		}), [activeEnvironmentId, applyActiveContainerRemoval, applyEnvironmentRemoval, applyHierarchySnapshot, applyTaskHierarchyMutation, attentionOverdue, commitHierarchy, currentAccountId, currentUserId, debouncedSearch, editingTask?.id, filters, forceCloseLocationView, invalidateLocationViewMutations, invalidateMissingTaskScope, loadEnvironmentIndex, loadHierarchy, loadLocationViews, loadTasks, loadStructure, markTaskDeleted, markTaskStructuralRefresh, myWorkActive, reconcileCanonicalTasks, revalidateLocationViewAccess, scope, scheduleEnvironmentInventory, search, selectedTaskId, structureLifecycle, subtaskParent?.id, view])


  const defaultWorkflow = workflows.find(item => item.is_default) || workflows[0]
  const scopedLists = useMemo(() => scope.type === 'list'
    ? (activeList ? [activeList] : [])
    : scope.type === 'folder'
      ? (activeFolder?.lists || [])
      : ['all', 'environment', 'shared'].includes(scope.type) ? lists : [], [activeFolder, activeList, lists, scope.type])
  const inlineLists = useMemo(() => scopedLists.map(list =>
    list.workflow_id || !defaultWorkflow ? list : { ...list, workflow_id: defaultWorkflow.id }
  ), [defaultWorkflow, scopedLists])
  const scopedWorkflowIds = useMemo(() => Array.from(new Set(inlineLists
    .map(list => list.workflow_id)
    .filter((id): id is string => Boolean(id)))), [inlineLists])
  const scopeWorkflow = workflows.find(item => item.id === (scopedWorkflowIds[0] || activeFolder?.workflow_id)) || defaultWorkflow
  const statuses = useMemo(() => {
    const source = [...(scopeWorkflow?.statuses || [])]
    for (const task of tasks) if (task.status_detail && !source.some(status => status.id === task.status_detail!.id)) source.push(task.status_detail)
    return source.sort((a,b) => a.sort_order-b.sort_order)
  }, [scopeWorkflow, tasks])
  const boardStatuses = useMemo(() => {
    if (scopedWorkflowIds.length <= 1) return statuses
    const labels = { not_started: ['Por hacer', '#64748b'], active: ['En curso', '#3b82f6'], done: ['Completadas', '#10b981'], cancelled: ['Canceladas', '#ef4444'] } as const
    return (Object.keys(labels) as Array<keyof typeof labels>).map((category, index) => ({ id: `category:${category}`, workflow_id: '', account_id: '', name: labels[category][0], color: labels[category][1], category, sort_order: index, is_default: false, created_at: '', updated_at: '' }))
  }, [scopedWorkflowIds, statuses])
  const allStatuses = useMemo(() => Array.from(new Map([...workflows.flatMap(workflow => workflow.statuses || []), ...statuses].map(status => [status.id, status])).values()), [statuses, workflows])
  const boardDefaultListId = activeList?.id || activeFolder?.lists[0]?.id || lists.find(list => list.is_default)?.id || lists[0]?.id
  const editorLists = editingTask || subtaskParent ? lists : scopedLists
  const projectTaskLocally = useCallback((projected: Task) => {
    if (!taskAccessRef.current.canAccept(projected)) return
    const current = tasksRef.current
    const wasVisible = current.some(task => task.id === projected.id)
    const remainsVisible = taskBelongsToWorkspaceScope(projected, scope, activeEnvironmentId, folders, wasVisible)
      && taskMatchesWorkspaceFilters(projected, filters, view, debouncedSearch)
    const next = remainsVisible
      ? wasVisible
        ? current.map(task => task.id === projected.id ? projected : task)
        : [...current, projected]
      : current.filter(task => task.id !== projected.id)
    tasksRef.current = next
    setTasks(next)
    setGantt(currentGantt => ({
      ...currentGantt,
      tasks: currentGantt.tasks.map(task => task.id === projected.id ? projected : task),
    }))
    setTaskProjection(projected)
    if (wasVisible !== remainsVisible) setTaskTotal(total => Math.max(0, total + (remainsVisible ? 1 : -1)))
    if (wasVisible && !remainsVisible && selectedTaskId === projected.id) {
      setNotice('La tarea sigue abierta en el inspector, pero dejó de pertenecer a la vista o filtro actual.')
    }
  }, [activeEnvironmentId, debouncedSearch, filters, folders, scope, selectedTaskId, view])

  // Keep the original write and its version, but project each result and
  // rollback against the list and filters being displayed when it settles.
  const quickEditTarget = useRef({ projectTaskLocally, reconcileCanonicalTask })
  quickEditTarget.current = { projectTaskLocally, reconcileCanonicalTask }
  useEffect(() => () => {
    visualMutationLedgerRef.current = {}
    taskVisualWriteQueuesRef.current.clear()
    taskVisualWriteIntentsRef.current.clear()
    taskWriteSnapshotsRef.current.clear()
  }, [draftAuthScope])

  const updateTask = (task: Task, body: Record<string, unknown>): Promise<Task | undefined> => {
    const canContinueWrite = () => workspaceMounted.current && getAuthScope() === draftAuthScope &&
      !isAuthIdentityChanging(draftAuthScope) && taskAccessRef.current.canAccept(task)
    if (!canContinueWrite()) return Promise.resolve(undefined)
    if (!canEditTask(task)) {
      reportTaskMutationFailure(task, 'No tienes permiso para modificar esta tarea.')
      return Promise.resolve(undefined)
    }
    const operationID = crypto.randomUUID()
    const visualUpdate: TaskVisualUpdate = {}
    if (typeof body.status_id === 'string') visualUpdate.status_id = body.status_id
    if (typeof body.priority === 'string' && body.priority in TASK_PRIORITY_CONFIG) visualUpdate.priority = body.priority as Task['priority']
    const hasVisualUpdate = Boolean(visualUpdate.status_id || visualUpdate.priority)
    seedTaskWriteSnapshot(task)

    if (hasVisualUpdate) {
      const intents = taskVisualWriteIntentsRef.current.get(task.id) || []
      taskVisualWriteIntentsRef.current.set(task.id, [...intents, { operationId: operationID, update: visualUpdate }])
      if (taskVisualWriteQueuesRef.current.has(task.id)) {
        const staged = extendTaskVisualMutation(visualMutationLedgerRef.current, task.id, [visualUpdate], allStatuses)
        if (staged) {
          visualMutationLedgerRef.current = staged.ledger
          quickEditTarget.current.projectTaskLocally(staged.task)
        }
      }
    }

    return enqueueTaskScopedWrite(taskVisualWriteQueuesRef.current, task.id, async () => {
      if (!canContinueWrite()) return undefined
      clearTaskMutationFailure(task.id)
      const visibleTask = tasksRef.current.find(item => item.id === task.id)
      const rememberedTask = taskWriteSnapshotsRef.current.get(task.id)
      let baseTask = rememberedTask || visibleTask || task
      for (const candidate of [visibleTask, task]) {
        if (candidate && Number(candidate.version || 0) > Number(baseTask.version || 0)) baseTask = candidate
      }

      // Applying a range submits both endpoints, even when only one changed.
      // A previous write may have refreshed the schedule after Apply was
      // queued. Never attach its newer version to the earlier date values.
      if (('start_at' in body || 'due_at' in body || 'is_all_day' in body) &&
          (baseTask.start_at !== task.start_at || baseTask.due_at !== task.due_at || baseTask.is_all_day !== task.is_all_day)) {
        reportTaskMutationFailure(task, 'Las fechas cambiaron en otra sesión. Revisa el nuevo horario antes de guardar.')
        return undefined
      }

      if (hasVisualUpdate) {
        const started = beginTaskVisualMutation(visualMutationLedgerRef.current, baseTask, visualUpdate, allStatuses, operationID)
        visualMutationLedgerRef.current = started.ledger
        const futureUpdates = (taskVisualWriteIntentsRef.current.get(task.id) || [])
          .filter(intent => intent.operationId !== operationID)
          .map(intent => intent.update)
        const extended = extendTaskVisualMutation(started.ledger, task.id, futureUpdates, allStatuses)
        if (extended) {
          visualMutationLedgerRef.current = extended.ledger
          quickEditTarget.current.projectTaskLocally(extended.task)
        } else quickEditTarget.current.projectTaskLocally(started.task)
      }

      handleBoardOperation(operationID, true)
      try {
        const result = await apiPut<{ task: Task; operation_id?: string; hierarchy_counts?: TaskHierarchyCounts }>(`/api/tasks/${task.id}`, { ...body, version: baseTask.version, operation_id: operationID })
        if (!canContinueWrite()) return undefined
        if (result.success && result.data?.task) {
          const canonical = result.data.task
          if (!taskAccessRef.current.canAccept(canonical)) return undefined
          const canonicalOperationID = result.data.operation_id || operationID
          taskWriteSnapshotsRef.current.set(task.id, canonical)
          clearTaskMutationFailure(task.id)
          if (quickEditTarget.current.reconcileCanonicalTask(canonical, 'updated', canonicalOperationID)) {
            reconcileTaskHierarchyMutation(baseTask, canonical, result.data.hierarchy_counts, canonicalOperationID)
            const remainingUpdates = (taskVisualWriteIntentsRef.current.get(task.id) || [])
              .filter(intent => intent.operationId !== operationID)
              .map(intent => intent.update)
            return projectTaskVisualUpdates(canonical, remainingUpdates, allStatuses)
          }
          return tasksRef.current.find(item => item.id === task.id) || taskWriteSnapshotsRef.current.get(task.id)
        }

        if (hasVisualUpdate) {
          const current = tasksRef.current.find(item => item.id === task.id)
            || visualMutationLedgerRef.current[task.id]?.optimistic
            || taskWriteSnapshotsRef.current.get(task.id)
            || baseTask
          const rollback = rollbackTaskVisualMutation(visualMutationLedgerRef.current, current, task.id, operationID)
          visualMutationLedgerRef.current = rollback.ledger
          if (rollback.rolledBack) quickEditTarget.current.projectTaskLocally(rollback.task)
        }

        if (result.status === 409) {
          const conflictMessage = 'La tarea cambió en otra sesión. Actualizamos su versión para que puedas intentarlo nuevamente.'
          reportTaskMutationFailure(task, conflictMessage)
          const accessReadEpoch = taskAccessRef.current.epoch
          const refreshed = await apiGet<{ task: Task }>(`/api/tasks/${task.id}`)
          if (!canContinueWrite() || accessReadEpoch !== taskAccessRef.current.epoch) return undefined
          if (refreshed.success && refreshed.data?.task && taskAccessRef.current.confirmRead(refreshed.data.task, accessReadEpoch)) {
            taskWriteSnapshotsRef.current.set(task.id, refreshed.data.task)
            quickEditTarget.current.reconcileCanonicalTask(refreshed.data.task, 'updated')
          } else {
            reportTaskMutationFailure(task, `${conflictMessage} ${refreshed.error || 'No pudimos recuperar la versión canónica.'}`)
          }
        } else reportTaskMutationFailure(task, result.error || 'No se pudo actualizar la tarea')
        return undefined
      } catch {
        if (!canContinueWrite()) return undefined
        if (hasVisualUpdate) {
          const current = tasksRef.current.find(item => item.id === task.id)
            || visualMutationLedgerRef.current[task.id]?.optimistic
            || taskWriteSnapshotsRef.current.get(task.id)
            || baseTask
          const rollback = rollbackTaskVisualMutation(visualMutationLedgerRef.current, current, task.id, operationID)
          visualMutationLedgerRef.current = rollback.ledger
          if (rollback.rolledBack) quickEditTarget.current.projectTaskLocally(rollback.task)
        }
        reportTaskMutationFailure(task, 'No se pudo actualizar la tarea. Revisa tu conexión e inténtalo nuevamente.')
        return undefined
      } finally {
        handleBoardOperation(operationID, false)
        if (hasVisualUpdate) {
          const remaining = (taskVisualWriteIntentsRef.current.get(task.id) || []).filter(intent => intent.operationId !== operationID)
          if (remaining.length) taskVisualWriteIntentsRef.current.set(task.id, remaining)
          else taskVisualWriteIntentsRef.current.delete(task.id)
        }
      }
    })
  }
  const moveGantt = async (task: Task, startAt: Date, dueAt: Date, rescheduleDependencies: boolean) => {
    if (!canEditTask(task)) {
      setError('No tienes permiso para reprogramar esta tarea.')
      return
    }
    const result = await apiPost<{ tasks: Task[]; operation_id: string }>('/api/tasks/gantt/reschedule', { task_id: task.id, version: task.version || 1, start_at: startAt.toISOString(), due_at: dueAt.toISOString(), reschedule_dependencies: rescheduleDependencies, operation_id: crypto.randomUUID() })
    if (!result.success || !result.data?.tasks) {
      setError(result.status === 409 ? 'El cronograma cambió en otra sesión. Restauramos las fechas actuales.' : result.error || 'No se pudo reprogramar la tarea.')
      await loadTasks(false)
      return
    }
    reconcileCanonicalTasks(result.data.tasks, 'gantt_rescheduled')
    await loadTasks(false)
  }
  const toggleStar = async (task: Task) => {
    if (!canEditTask(task)) {
      setError('No tienes permiso para modificar esta tarea.')
      return
    }
    const result = await apiPost<{ starred: boolean; task: Task }>(`/api/tasks/${task.id}/star`, {})
    if (result.success) {
      if (result.data?.task) reconcileCanonicalTask(result.data.task, 'starred')
      else setTasks(current => current.map(item => item.id === task.id ? { ...item, starred: result.data?.starred } : item))
      return
    }
    setError(result.error || 'No se pudo actualizar la tarea favorita. Inténtalo de nuevo.')
  }
	const clearAttentionRoute = useCallback((clearTask = true) => {
		if (typeof window === 'undefined') return
		const url = new URL(window.location.href)
		url.searchParams.delete('attention')
		if (clearTask) url.searchParams.delete('task')
		window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
	}, [])
	const exitAttention = useCallback(() => {
		setAttentionOverdue(false)
		setPendingAttentionTaskId(null)
		setSelectedTaskId(null)
		clearAttentionRoute()
	}, [clearAttentionRoute])
	const exitMyWork = useCallback(() => {
		setMyWorkActive(false)
		setSelectedTaskId(null)
		clearAttentionRoute()
	}, [clearAttentionRoute])
	const enterMyWork = useCallback(() => {
		void (async () => {
			const currentLocationView = activeLocationViewRef.current
			if (currentLocationView && !await prepareLocationViewChange()) return
			if (currentLocationView) {
				whiteboardLeaveGuardRef.current = null
				setActiveLocationView(null)
			}
			clearLocationViewRouteForWorkNavigation()
			setAttentionOverdue(false)
			setPendingAttentionTaskId(null)
			setMyWorkActive(true)
			setSelectedTaskId(null)
			setSidebarOpen(false)
			setLoading(false)
			if (typeof window !== 'undefined') {
				const url = new URL(window.location.href)
				url.searchParams.set('attention', 'my-work')
				url.searchParams.delete('task')
				window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
			}
		})()
	}, [clearLocationViewRouteForWorkNavigation, prepareLocationViewChange])
	const selectScope = (next: Scope, sharedLabel = '') => {
		void (async () => {
			const currentLocationView = activeLocationViewRef.current
			if (currentLocationView && !await prepareLocationViewChange()) return
			if (currentLocationView) {
				whiteboardLeaveGuardRef.current = null
				setActiveLocationView(null)
			}
			clearLocationViewRouteForWorkNavigation()
			if (attentionOverdue) exitAttention()
			if (myWorkActive) exitMyWork()
			setSharedScopeLabel(sharedLabel)
			setScope(next)
			setSidebarOpen(false)
			if (next.type === 'archive' || next.type === 'trash') {
				setEditorOpen(false)
				setEditingTask(null)
				setSubtaskParent(null)
				setStructureOpen(false)
			}
		})()
		}
  const selectEnvironment = (environment: TaskEnvironment) => {
		void (async () => {
			const currentLocationView = activeLocationViewRef.current
			if (currentLocationView && !await prepareLocationViewChange()) return
			if (currentLocationView) {
				whiteboardLeaveGuardRef.current = null
				setActiveLocationView(null)
			}
			clearLocationViewRouteForWorkNavigation()
			if (attentionOverdue) exitAttention()
			if (myWorkActive) exitMyWork()
			setEnvironments(current => mergeTaskEnvironmentIndex(current, [environment]))
			environmentIndexRequest.current.controller?.abort()
      environmentIndexRequest.current.generation += 1
      activeEnvironmentIDRef.current = environment.id
      setActiveEnvironmentId(environment.id)
			setSharedScopeLabel('')
			setScope(environment.archived_at ? { type: 'archive' } : { type: 'environment', id: environment.id })
			setSelectedTaskId(null)
			setSidebarOpen(false)
			if (typeof window !== 'undefined') {
				localStorage.setItem(`clarin:tasks:${storageScope}:active-environment:v1`, environment.id)
				const url = new URL(window.location.href)
				if (url.searchParams.has('task') || url.searchParams.has('environment')) {
					url.searchParams.delete('task')
					if (url.searchParams.has('environment')) url.searchParams.set('environment', environment.id)
					if (url.href !== window.location.href) window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
				}
			}
		})()
  }
	const openAttentionTask = useCallback(async (task: Task, attention: 'overdue' | 'my-work' = 'overdue') => {
		if (!task.environment_id) {
			setError('La tarea ya no tiene un Entorno accesible.')
			setTasks(current => current.filter(item => item.id !== task.id))
			return
		}
		let environment = environments.find(item => item.id === task.environment_id)
		if (!environment) {
			const result = await apiGet<{ environment: TaskEnvironment }>(`/api/tasks/environments/${encodeURIComponent(task.environment_id)}`)
			if (!result.success || !result.data?.environment) {
				setTasks(current => current.filter(item => item.id !== task.id))
				setTaskTotal(current => Math.max(0, current - 1))
				setNotice('Tu acceso a esta tarea cambió y la retiramos de la bandeja.')
				setPendingAttentionTaskId(null)
				return
			}
			environment = result.data.environment
			setEnvironments(current => mergeTaskEnvironmentIndex(current, [environment!]))
		}
		attentionOpenTaskRef.current = task
		setActiveEnvironmentId(environment.id)
		setScope({ type: 'environment', id: environment.id })
		if (typeof window !== 'undefined') {
			localStorage.setItem(taskEnvironmentPreferenceKey(currentAccountId, currentUserId), environment.id)
			const url = new URL(window.location.href)
			if (url.searchParams.has('environment')) url.searchParams.set('environment', environment.id)
			url.searchParams.set('attention', attention)
			url.searchParams.set('task', task.id)
			window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`)
		}
		if (activeEnvironmentId === environment.id) {
			attentionOpenTaskRef.current = null
			setPendingAttentionTaskId(null)
			requestTaskDetail(task.id)
		}
	}, [activeEnvironmentId, currentAccountId, currentUserId, environments, requestTaskDetail])
	useEffect(() => {
		const pending = attentionOpenTaskRef.current
		if (!pending || pending.environment_id !== activeEnvironmentId) return
		attentionOpenTaskRef.current = null
		setPendingAttentionTaskId(null)
		requestTaskDetail(pending.id)
	}, [activeEnvironmentId, requestTaskDetail])
	useEffect(() => {
		if (!attentionOverdue || !pendingAttentionTaskId) return
		const task = tasks.find(item => item.id === pendingAttentionTaskId)
		if (task) void openAttentionTask(task)
		else if (!loading && taskNextCursor && !taskLoadingMore) void loadMoreTasks()
		else if (!loading && taskTotal >= 0 && !taskNextCursor) {
			setPendingAttentionTaskId(null)
			setNotice('La tarea vencida ya no está disponible o dejó de cumplir el filtro.')
		}
	}, [attentionOverdue, loadMoreTasks, loading, openAttentionTask, pendingAttentionTaskId, taskLoadingMore, taskNextCursor, taskTotal, tasks])
	const leaveLocationViewForWorkAction = useCallback(async () => {
		const currentLocationView = activeLocationViewRef.current
		if (currentLocationView && !await prepareLocationViewChange()) return false
		if (currentLocationView) {
			whiteboardLeaveGuardRef.current = null
			setActiveLocationView(null)
		}
		clearLocationViewRouteForWorkNavigation()
		return true
	}, [clearLocationViewRouteForWorkNavigation, prepareLocationViewChange])
	const openEnvironmentCreate = () => {
		if (!requireOnline('Crear un Entorno')) return
		void (async () => {
			if (!await leaveLocationViewForWorkAction()) return
			setEnvironmentWindowTarget(null)
			setEnvironmentWindowOpen(true)
		})()
	}
	const openEnvironmentConfigure = (environment: TaskEnvironment) => {
		if (!requireOnline('Administrar el Entorno')) return
		void (async () => {
			if (!taskContainerCanManageStructure(environment)) {
				setError('Necesitas Administrar para configurar este Entorno.')
				return
			}
			if (!await leaveLocationViewForWorkAction()) return
			environmentWindowTargetRef.current = environment
			setEnvironmentWindowTarget(environment)
			setEnvironmentWindowOpen(true)
      scheduleEnvironmentInventory()
		})()
	}
	const openStructureConfiguration = () => {
		if (!requireOnline('Administrar listas, carpetas y flujos')) return
		void (async () => {
			if (!await leaveLocationViewForWorkAction()) return
			setStructureOpen(true)
		})()
	}
  const openEnvironmentRemoval = (environment: TaskEnvironment) => {
    if (!requireOnline('Eliminar el Entorno') || !taskEnvironmentCanRemove(environment)) return
    void (async () => {
      if (!await leaveLocationViewForWorkAction()) return
      setEnvironmentRemovalTarget(environment)
    })()
  }
  const reconcileEnvironment = (environment: TaskEnvironment) => {
    scheduleEnvironmentInventory()
		if (environment.deleted_at) {
			setEnvironments(current => current.filter(item => item.id !== environment.id))
			if (activeEnvironmentId === environment.id) {
				const fallback = environments.find(item => item.id !== environment.id && !item.archived_at && !item.deleted_at && item.is_default)
					|| environments.find(item => item.id !== environment.id && !item.archived_at && !item.deleted_at)
				if (fallback) selectEnvironment(fallback)
				else { setActiveEnvironmentId(''); setScope({ type: 'all' }) }
			}
			return
		}
    setEnvironments(current => {
      const next = current.some(item => item.id === environment.id)
        ? current.map(item => item.id === environment.id ? environment : item)
        : [...current, environment]
      return next.sort((left, right) => left.sort_order - right.sort_order || left.name.localeCompare(right.name, 'es'))
    })
    setEnvironmentWindowTarget(environment)
		if (!environment.archived_at) {
      if (!environmentWindowTarget) selectEnvironment(environment)
			else if (activeEnvironmentId === environment.id && scope.type === 'archive') setScope({ type: 'environment', id: environment.id })
      return
    }
    if (activeEnvironmentId === environment.id) {
			setScope({ type: 'archive' })
    }
  }
  const openCreate = (statusId?: string, draft?: TaskInlineDraft) => {
		if (scope.type === 'trash') {
      setError('Sal de la papelera para crear una tarea.')
      return
    }
		if (scope.type === 'archive') {
			setError('El Archivo histórico es solo lectura. Restaura el elemento antes de crear tareas.')
			return
		}
    if (!activeEnvironmentId || activeEnvironment?.permissions?.can_edit !== true) {
      setError('No tienes permiso para crear tareas en el Entorno activo.')
      return
    }
    setSubtaskParent(null)
    setEditingTask(null)
    setCreateStatusId(statusId || draft?.statusId || '')
    setCreateDraft(draft || null)
    setEditorOpen(true)
  }
  const openEventCreate = () => {
    if (!requireOnline('Crear un evento')) return
    setCreateMenuOpen(false)
    if (view !== 'calendar') setView('calendar')
    setCalendarOpenRequest(createCalendarOpenRequest(calendarOpenRequestContextKey, { kind: 'create' }))
  }
  const openSharedEvent = (occurrence: WorkEventOccurrence) => {
    const destinationScope: Scope = { type: 'environment', id: activeEnvironmentId }
    const contextKey = calendarOpenContextKey({ accountID: currentAccountId, userID: currentUserId, environmentID: activeEnvironmentId, scope: destinationScope })
    setCalendarOpenRequest(createCalendarOpenRequest(contextKey, { kind: 'focus', occurrence }))
    setScope(destinationScope)
    setView('calendar')
  }
  const closeTaskDetail = () => {
    setSelectedTaskId(null)
    const url = new URL(window.location.href)
    if (url.searchParams.has('task')) { url.searchParams.delete('task'); window.history.replaceState({}, '', `${url.pathname}${url.search}${url.hash}`) }
    const trigger = taskDetailTriggerRef.current
    taskDetailTriggerRef.current = null
    window.requestAnimationFrame(() => { if (trigger?.isConnected) trigger.focus({ preventScroll: true }) })
  }
  const applySavedView = (saved: TaskSavedView) => {
    if (saved.scope_type === 'environment' && (!saved.scope_id || !environments.some(environment => environment.id === saved.scope_id && !environment.archived_at))) {
      setError('El Entorno de esta vista ya no está disponible. La vista actual no cambió.')
      return
    }
    if (saved.scope_type === 'folder' && (!saved.scope_id || !folders.some(folder => folder.id === saved.scope_id))) {
      setError('La carpeta de esta vista ya no está disponible. La vista actual no cambió.')
      return
    }
    if (saved.scope_type === 'list' && (!saved.scope_id || !lists.some(list => list.id === saved.scope_id))) {
      setError('La lista de esta vista ya no está disponible. La vista actual no cambió.')
      return
    }
    setCalendarOpenRequest(null)
    setFilters(normalizeTaskFilters(saved.filters))
    if (saved.view_mode === 'list' || saved.view_mode === 'board') {
      const environment = saved.scope_type === 'environment' ? saved.scope_id : activeEnvironmentId
      rememberSort(taskSortKey(`${storageScope}:${environment}`, saved.view_mode), normalizeTaskSort(saved.filters))
    }
    setView(saved.view_mode)
    setCollapsedStatusIds(saved.collapsed_status_ids || [])
    const savedGroupBy = saved.group_by || 'status'
    const savedGroupDirection = saved.group_direction || 'asc'
    const savedCollapsedGroups = saved.collapsed_group_keys || saved.collapsed_status_ids || []
    setGroupBy(savedGroupBy)
    setGroupDirection(savedGroupDirection)
    setCollapsedGroupKeys(savedCollapsedGroups)
    localStorage.setItem('tasks:list-group-by', savedGroupBy)
    localStorage.setItem('tasks:list-group-direction', savedGroupDirection)
    localStorage.setItem('tasks:list-collapsed-groups', JSON.stringify(savedCollapsedGroups))
    if (saved.scope_type === 'all') setScope(activeEnvironmentId ? { type: 'environment', id: activeEnvironmentId } : { type: 'all' })
    else if (saved.scope_type === 'environment' && saved.scope_id) {
      const environment = environments.find(item => item.id === saved.scope_id)
      if (environment) selectEnvironment(environment)
    } else if (saved.scope_id) setScope({ type: saved.scope_type, id: saved.scope_id })
  }

  const updateListGrouping = (nextGroup: TaskGroupBy, nextDirection: TaskGroupDirection, nextCollapsed: string[]) => {
    setGroupBy(nextGroup)
    setGroupDirection(nextDirection)
    setCollapsedGroupKeys(nextCollapsed)
    localStorage.setItem('tasks:list-group-by', nextGroup)
    localStorage.setItem('tasks:list-group-direction', nextDirection)
    localStorage.setItem('tasks:list-collapsed-groups', JSON.stringify(nextCollapsed))
  }

	const immersiveView = !globalAttention && (Boolean(activeLocationView) || (scope.type !== 'trash' && scope.type !== 'archive' && ['board', 'calendar', 'gantt'].includes(view)))
  const summaryActive = !globalAttention && !activeLocationView && !['trash', 'archive', 'shared'].includes(scope.type) && view === 'summary'
  const searchPending = search.trim() !== debouncedSearch
  const availableTaskWorkspaceWidth = Math.max(0, workspaceWidth - taskNavigationWidth)
  const toolbarWidth = mainWidth || availableTaskWorkspaceWidth
  const visibleTotal = taskNextCursor ? Math.max(taskTotal, tasks.length) : tasks.length
  const { stacked, compactTools, searchLabel, searchOverTitle, compactCreate } = taskToolbarLayout(toolbarWidth, !sortableView && !activeLocationScope)
  const hasSearch = !globalAttention && !activeLocationView && scope.type !== 'shared'
  const canShowCreate = !globalAttention && !activeLocationView && scope.type !== 'trash' && !historicalReadOnly
  const createDisabled = !activeEnvironmentId || activeEnvironment?.permissions?.can_edit !== true || editorOpen
  const createLabel = view === 'calendar' ? 'Nuevo evento' : 'Nueva tarea'
  const focusSearch = useCallback(() => {
    setSearchOpen(true)
    requestAnimationFrame(() => searchInputRef.current?.focus())
  }, [])
  const closeSearch = () => {
    setSearchOpen(false)
    requestAnimationFrame(() => searchTrigger.current?.focus({ preventScroll: true }))
  }

  useEffect(() => {
    const listener = (event: KeyboardEvent) => {
      const action = taskWorkspaceShortcut(event)
      if (!action || taskDragActiveState || document.querySelector('[role="alertdialog"], [role="dialog"], [role="menu"], [role="listbox"]')) return
      if (action === 'search' && hasSearch) {
        event.preventDefault()
        focusSearch()
      } else if (action === 'create' && canShowCreate && !createDisabled) {
        event.preventDefault()
        setSubtaskParent(null)
        setEditingTask(null)
        setCreateStatusId('')
        setCreateDraft(null)
        setEditorOpen(true)
      }
    }
    window.addEventListener('keydown', listener)
    return () => window.removeEventListener('keydown', listener)
  }, [canShowCreate, createDisabled, focusSearch, hasSearch, taskDragActiveState])
  const taskMutationFailure = contextualTaskMutationFailure(taskMutationFailures, selectedTaskId, latestTaskMutationFailureId)
  const setVisibleBoardTasks = useCallback((action: Task[] | ((current: Task[]) => Task[])) => {
    setTasks(current => {
      const next = typeof action === 'function' ? action(current) : action
      return next.filter(task => taskAccessRef.current.canAccept(task) && taskMatchesClosedVisibility(task, filters, view))
    })
  }, [filters, view])

  const handleDetailChanged = useCallback((changed?: Task, operationID?: string, hierarchyCounts?: TaskHierarchyCounts) => {
    if (!changed) {
      void loadTasks(false)
      return
    }
    const previous = tasksRef.current.find(item => item.id === changed.id)
    const activeVisual = visualMutationLedgerRef.current[changed.id]
    const sameVersion = Number(previous?.version || 0) === Number(changed.version || 0)
    const visualFieldsChanged = Boolean(previous && (previous.priority !== changed.priority || previous.status_id !== changed.status_id))
    if (operationID && previous && sameVersion && (visualFieldsChanged || activeVisual?.operationId === operationID)) {
      if (activeVisual?.operationId === operationID) {
        const isRollback = changed.priority === activeVisual.before.priority && changed.status_id === activeVisual.before.status_id
        if (isRollback) {
          const rollback = rollbackTaskVisualMutation(visualMutationLedgerRef.current, previous, changed.id, operationID)
          visualMutationLedgerRef.current = rollback.ledger
          if (rollback.rolledBack) projectTaskLocally(rollback.task)
        } else projectTaskLocally(changed)
      } else {
        const visualUpdate: TaskVisualUpdate = {}
        if (previous.priority !== changed.priority) visualUpdate.priority = changed.priority
        if (previous.status_id !== changed.status_id && changed.status_id) visualUpdate.status_id = changed.status_id
        const optimistic = beginTaskVisualMutation(visualMutationLedgerRef.current, previous, visualUpdate, allStatuses, operationID)
        visualMutationLedgerRef.current = optimistic.ledger
        projectTaskLocally(optimistic.task)
      }
      return
    }
    if (reconcileCanonicalTask(changed, 'updated', operationID)) {
      reconcileTaskHierarchyMutation(previous, changed, hierarchyCounts, operationID)
      const hasCanonicalCounts = Boolean(hierarchyCounts) || Boolean(operationID && hierarchyCountOperations.current.get(operationID) === 'canonical')
      if (!hasCanonicalCounts && (previous?.list_id !== changed.list_id || previous?.status_id !== changed.status_id || previous?.parent_task_id !== changed.parent_task_id)) void loadHierarchy()
    }
    void loadTasks(false)
  }, [allStatuses, loadHierarchy, loadTasks, projectTaskLocally, reconcileCanonicalTask, reconcileTaskHierarchyMutation])

  return <div ref={workspaceRef} data-task-workspace-width={workspaceWidth} className="relative flex h-full min-h-0 w-full overflow-hidden bg-slate-50">
    {sidebarOpen && <button aria-label="Cerrar navegación" onClick={() => setSidebarOpen(false)} className="fixed inset-0 z-40 bg-slate-950/30 lg:hidden" />}
    <aside ref={taskNavigationPanelRef} className={`absolute inset-y-0 left-0 z-50 flex shrink-0 flex-col border-r border-slate-200 bg-white transition-all lg:relative lg:z-10 ${sidebarOpen ? 'translate-x-0' : '-translate-x-full lg:translate-x-0'} ${sidebarCollapsed ? 'w-16' : 'w-[248px]'}`}>
		<div className="flex h-14 shrink-0 items-center gap-2 border-b border-slate-100 px-2.5">
        {!sidebarCollapsed && <>
          <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-emerald-50 text-emerald-700"><ListTodo className="h-4 w-4" /></span>
          <p className="min-w-0 flex-1 truncate text-sm font-bold text-slate-900">Clarin Work</p>
        </>}
        <button onClick={() => setSidebarCollapsed(value => !value)} className="hidden h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 lg:flex" aria-label={sidebarCollapsed ? 'Expandir navegación de Clarin Work' : 'Contraer navegación de Clarin Work'}>{sidebarCollapsed ? <PanelLeftOpen className="h-4 w-4" /> : <PanelLeftClose className="h-4 w-4" />}</button>
        <button onClick={() => setSidebarOpen(false)} aria-label="Cerrar navegación de Clarin Work" className="ml-auto flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 lg:hidden"><X className="h-4 w-4" /></button>
      </div>
      <div className="relative min-h-0 flex-1"><nav ref={navRef} data-task-navigation-scroll className="task-navigation-scroll h-full overflow-y-auto px-2 py-2">
				<TaskMyWorkNavButton active={myWorkActive} collapsed={sidebarCollapsed} onSelect={enterMyWork} />
	        <div className="mb-2 px-1"><TaskEnvironmentSwitcher active={activeEnvironment} environments={environments} collapsed={sidebarCollapsed} canCreate={canCreateEnvironment && !activeLocationView && !isOffline} onSelect={selectEnvironment} onCreate={openEnvironmentCreate} onConfigure={openEnvironmentConfigure} onRemove={openEnvironmentRemoval} /></div>
        <TaskWorkspaceScopeSwitch collapsed={sidebarCollapsed} environmentName={activeEnvironment?.name || 'este Entorno'} scopeType={myWorkActive ? 'personal' : scope.type} onAll={() => activeEnvironmentId && selectScope({ type: 'environment', id: activeEnvironmentId })} onShared={() => selectScope({ type: 'shared' })} />
			{scope.type !== 'archive' && <TaskHierarchyTree folders={folders} rootLists={rootLists} scope={scope} collapsed={sidebarCollapsed} users={users} taskDragActive={taskDragActiveState} taskDropTarget={taskDropTarget} hierarchyPhase={hierarchyPhase} hierarchyError={hierarchyError} hasMoreFolders={Boolean(folderNextCursor)} hasMoreRootLists={Boolean(rootListNextCursor)} loadingMoreFolders={hierarchyMoreLoading.folders} loadingMoreRootLists={hierarchyMoreLoading.lists} folderChildrenState={folderChildrenState} onRetryHierarchy={() => void loadStructure()} onLoadMoreFolders={() => void loadMoreHierarchyRoot('folders')} onLoadMoreRootLists={() => void loadMoreHierarchyRoot('lists')} onExpandFolder={folderID => void loadFolderChildren(folderID)} onRetryFolderLists={folderID => void loadFolderChildren(folderID, false, true)} onLoadMoreFolderLists={folderID => void loadFolderChildren(folderID, true)} onOpenStructure={openStructureConfiguration} onSelect={selectScope} onChanged={handleHierarchyChanged} onError={setError} onOperation={handleBoardOperation} />}
      </nav>{navOverflow.top && <div className="pointer-events-none absolute inset-x-0 top-0 h-5 bg-gradient-to-b from-white to-transparent" />}{navOverflow.bottom && <div className="pointer-events-none absolute inset-x-0 bottom-0 h-5 bg-gradient-to-t from-white to-transparent" />}</div>
				<div className="border-t border-slate-100 p-2"><TaskWorkspaceManagementActions collapsed={sidebarCollapsed} canManage={canManageActiveEnvironmentOnline && !activeLocationView} archiveSelected={scope.type === 'archive'} trashSelected={scope.type === 'trash'} onArchive={() => selectScope({ type: 'archive' })} onTrash={() => selectScope({ type: 'trash' })} /></div>
    </aside>

    <TaskInlineDraftContext.Provider value={inlineScope}>
    <main ref={mainRef} className="flex min-h-0 min-w-0 flex-1 flex-col">
      <header data-task-workspace-header className="shrink-0 border-b border-slate-200 bg-white">
						<div className="relative flex h-14 items-center gap-2 px-2 sm:px-4">
          <button inert={searchOverTitle && searchOpen} onClick={() => setSidebarOpen(true)} aria-label="Abrir navegación de Clarin Work" className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 lg:hidden"><Menu className="h-5 w-5" /></button>
          <div className="min-w-0 flex-1">
            <div className="flex min-w-0 items-center gap-1 text-[11px] leading-4 text-slate-500">
              {globalAttention ? 'Bandeja global' : <>
                {activeEnvironment && <span className="truncate">{activeEnvironment.name}</span>}
                {activeFolder && scope.type === 'list' && <><ChevronRight className="h-3 w-3 shrink-0" /><span className="truncate">{activeFolder.name}</span></>}
              </>}
            </div>
            <h1 title={scopeName} className="truncate text-base font-bold leading-5 text-slate-900 sm:text-lg">
              {compactCreate && (scope.type === 'all' || scope.type === 'environment') && !globalAttention ? <><span aria-hidden="true">Todo</span><span className="sr-only">{scopeName}</span></> : scopeName}
            </h1>
          </div>

          {hasSearch && <div onBlur={event => {
            if (searchOverTitle && !event.currentTarget.contains(event.relatedTarget as Node | null)) setSearchOpen(false)
          }} className={`flex h-11 items-center overflow-hidden rounded-xl border transition-colors motion-reduce:transition-none ${searchOpen ? `${searchOverTitle ? 'absolute inset-x-2 z-10' : 'w-64'} border-emerald-400 bg-white ring-2 ring-emerald-100` : `shrink-0 ${search ? 'border-emerald-200 bg-emerald-50 text-emerald-800' : 'border-transparent bg-slate-50 text-slate-500 hover:bg-slate-100'}`}`}>
            <button type="button" ref={searchTrigger} aria-label="Buscar tareas" aria-controls="task-search" aria-expanded={searchOpen} aria-keyshortcuts="/" title="Buscar tareas (/)" onClick={focusSearch} className="flex h-11 min-w-11 shrink-0 items-center justify-center gap-2 rounded-xl px-3 outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500">
              {searchPending ? <Loader2 data-task-search-pending className="h-4 w-4 animate-spin" aria-label="Esperando para buscar" /> : <Search className="h-4 w-4" />}
              {!searchOpen && searchLabel && <><span className="max-w-36 truncate text-xs font-medium">{search || 'Buscar tareas'}</span>{!search && <kbd className="ml-4 rounded border border-slate-200 bg-white px-1.5 text-[11px]">/</kbd>}</>}
            </button>
            <input ref={searchInputRef} id="task-search" type="text" aria-label="Buscar tareas" value={search} hidden={!searchOpen} onChange={event => {
              setSearch(event.target.value)
              if (!event.target.value) setDebouncedSearch('')
            }} onKeyDown={event => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); closeSearch() } }} placeholder="Buscar tareas…" className="h-full min-w-0 flex-1 bg-transparent text-sm text-slate-700 outline-none placeholder:text-slate-400" />
            {(search || searchOpen) && <button type="button" aria-label={search ? 'Limpiar búsqueda' : 'Cerrar búsqueda'} onClick={() => { if (search) { taskLoadAbortRef.current?.abort(); setSearch(''); setDebouncedSearch('') }; closeSearch() }} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl hover:bg-slate-100"><X className="h-4 w-4" /></button>}
          </div>}

          {canShowCreate && <div inert={searchOverTitle && searchOpen} className="flex h-11 shrink-0 rounded-xl bg-emerald-700 text-white shadow-sm">
            <button type="button" aria-label={createLabel} title={view === 'calendar' ? createLabel : 'Nueva tarea (N)'} aria-keyshortcuts={view === 'calendar' ? undefined : 'n'} disabled={createDisabled} onClick={() => view === 'calendar' ? openEventCreate() : openCreate()} className="flex min-w-11 items-center justify-center gap-1.5 rounded-l-xl px-3 text-sm font-semibold transition hover:bg-emerald-800 focus:outline-none focus:ring-2 focus:ring-emerald-300 disabled:cursor-not-allowed disabled:opacity-50">
              <Plus className="h-4 w-4" />{!compactCreate && <span>{createLabel}</span>}
            </button>
            <button ref={createMenuTrigger} type="button" disabled={createDisabled} aria-label="Más opciones de creación" aria-haspopup="menu" aria-controls={createMenuOpen ? 'task-create-menu' : undefined} aria-expanded={createMenuOpen} onClick={() => setCreateMenuOpen(value => !value)} className="flex w-11 items-center justify-center rounded-r-xl border-l border-white/25 hover:bg-emerald-800 disabled:opacity-50"><ChevronDown className="h-4 w-4" /></button>
            {createMenuOpen && <WorkspaceActionsMenu anchor={createMenuTrigger.current} id="task-create-menu" label="Opciones de creación" onClose={() => setCreateMenuOpen(false)}>
              <button type="button" role="menuitem" disabled={createDisabled} onClick={() => { setCreateMenuOpen(false); createMenuTrigger.current?.focus(); if (view === 'calendar') openCreate(); else openEventCreate() }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500">
                {view === 'calendar' ? <ListTodo className="h-4 w-4 text-emerald-600" /> : <CalendarDays className="h-4 w-4 text-emerald-600" />}{view === 'calendar' ? 'Nueva tarea' : 'Nuevo evento'}
              </button>
            </WorkspaceActionsMenu>}
          </div>}
        </div>
        {!globalAttention && scope.type !== 'shared' && <div className={`flex min-w-0 items-center gap-1.5 px-2 pb-2 sm:px-4 ${stacked ? 'flex-wrap' : ''}`}>
						{scope.type !== 'trash' && !historicalReadOnly && <div className={stacked ? 'min-w-0 basis-full' : 'min-w-0 flex-1'}><TaskLocationViewBar builtinView={view} activeLocationView={activeLocationView} locationViews={locationViews} availableWidth={toolbarWidth} locationLabel={scopeName} locationContextKey={locationViewMutationContextRef.current} scopeType={activeLocationScope?.type || 'list'} scopeID={activeLocationScope?.id || ''} parentAccessRevision={parentLocationAccessRevision} featureEnabled={locationViewsFeatureEnabled && Boolean(activeLocationScope)} canCreate={canCreateLocationView} canManageAccess={canManageLocationViewAccess} loading={locationViewsLoading} onSelectBuiltin={next => { void selectBuiltinView(next) }} onSelectLocation={next => { void selectLocationView(next) }} onCreate={createLocationView} onRename={renameLocationView} onDuplicate={duplicateLocationView} onTrash={trashLocationView} onPrepareAccessChange={prepareLocationViewAccessChange} onAccessChanged={reconcileLocationViewAccess} /></div>}
          {!activeLocationView && scope.type !== 'trash' && !historicalReadOnly && <div className={`flex shrink-0 items-center gap-1.5 ${stacked ? 'w-full justify-end' : ''}`}>
            {stacked && (view === 'list' || view === 'board') && !loading && <span className="mr-auto truncate pl-1 text-xs font-medium text-slate-500">{visibleTotal} {visibleTotal === 1 ? 'tarea' : 'tareas'}</span>}
            {structureReady && <TaskFilterToolbar filters={filters} statuses={allStatuses} users={users} scope={scope.type === 'all' ? { type: 'environment', id: activeEnvironmentId } : { type: scope.type, id: scope.id }} view={view} collapsedStatusIds={collapsedStatusIds} groupBy={groupBy} groupDirection={groupDirection} collapsedGroupKeys={collapsedGroupKeys} storageScope={storageScope} onChange={setFilters} onApplyView={applySavedView} applyDefaultOnLoad={!defaultViewLoadHandled.current} onDefaultLoadHandled={() => { defaultViewLoadHandled.current = true }} onError={setError} showChips={false} compact={compactTools} sort={sort} betweenControls={<>
                {sortableView && <TaskSortControl value={sort} compact={compactTools} onChange={next => rememberSort(sortKey, next)} />}
                {view === 'list' && <TaskViewCustomization groupBy={groupBy} direction={groupDirection} collapsedGroupKeys={collapsedGroupKeys} subtaskMode={subtaskDisplayMode} storageScope={storageScope} compact={compactTools} onGrouping={updateListGrouping} onSubtasks={mode => { setSubtaskDisplayMode(mode); localStorage.setItem(taskSubtaskDisplayStorageKey(taskListSubtaskScope), mode) }} />}
              </>} />}
          </div>}
        </div>}
					{!globalAttention && !activeLocationView && scope.type !== 'trash' && scope.type !== 'shared' && !historicalReadOnly && <TaskFilterChips filters={filters} statuses={allStatuses} users={users} onChange={setFilters} />}
      </header>

      <div data-task-workspace-canvas role={summaryActive ? 'region' : undefined} aria-label={summaryActive ? 'Resumen de tareas' : undefined}
        tabIndex={summaryActive ? 0 : undefined} className={`relative min-h-0 flex-1 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-600 ${immersiveView ? 'overflow-hidden p-0' : 'overflow-auto p-2 sm:p-3'}`}>
					{!activeLocationView && historicalReadOnly && <div role="status" className="m-2 mb-3 flex items-start gap-3 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-amber-900"><ArchiveRestore className="mt-0.5 h-4 w-4 shrink-0" /><span><strong className="block text-sm">Histórico · solo lectura</strong><span className="mt-0.5 block text-xs text-amber-800">Puedes consultar tareas cerradas, comentarios, actividad y adjuntos. Restaura el elemento para volver a modificarlo.</span></span></div>}
        {!activeLocationView && notice && <div role="status" className="m-2 mb-3 flex items-center justify-between rounded-xl border border-emerald-100 bg-emerald-50 px-4 py-3 text-sm font-medium text-emerald-700"><span>{notice}</span><button aria-label="Cerrar aviso" onClick={() => setNotice('')}><X className="h-4 w-4" /></button></div>}
        {!activeLocationView && taskMutationFailure && <div role="alert" className="m-2 mb-3 flex items-center justify-between gap-3 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm font-medium text-rose-700"><span className="min-w-0"><strong className="block truncate text-rose-800">{taskMutationFailure.taskTitle}</strong><span className="block">{taskMutationFailure.message}</span></span><button type="button" aria-label={`Cerrar error de ${taskMutationFailure.taskTitle}`} onClick={() => clearTaskMutationFailure(taskMutationFailure.taskId)} className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg hover:bg-rose-100"><X className="h-4 w-4" /></button></div>}
        {!activeLocationView && error && <div role="alert" className="m-2 mb-3 flex items-center justify-between rounded-xl bg-rose-50 px-4 py-3 text-sm font-medium text-rose-700"><span>{error}</span><button aria-label="Cerrar error" onClick={() => setError('')}><X className="h-4 w-4" /></button></div>}
		{loading && !activeLocationView && !myWorkActive ? <div className="space-y-3">{Array.from({length:5}).map((_,index) => <div key={index} className="h-16 animate-pulse rounded-2xl bg-slate-200/60" />)}</div> : <div className={activeLocationView ? 'absolute inset-0 min-h-0' : immersiveView ? 'h-full min-h-0' : 'min-h-full'}>
							{activeLocationView && <WorkWhiteboardEditor key={`${activeLocationView.id}:${activeLocationView.lifecycle}:${activeLocationView.access_revision}`} boardID={activeLocationView.resource.whiteboard.id} canonicalName={activeLocationView.resource.whiteboard.name} hostContext="work" returnHref="/dashboard/tasks" returnLabel="Volver a las tareas" onExit={closeLocationViewAfterEditorExit} onLeaveGuardReady={guard => { whiteboardLeaveGuardRef.current = guard }} />}
							<div className={activeLocationView ? 'hidden' : 'contents'}>
							{myWorkActive && <TaskMyWorkView onOpen={(task, trigger) => { void openAttentionTask(task, 'my-work'); if (trigger) taskDetailTriggerRef.current = trigger }} onExit={exitMyWork} />}
							{attentionOverdue && <TaskOverdueInbox tasks={tasks} environments={environments} onOpen={task => { void openAttentionTask(task) }} onExit={exitAttention} />}
          {!globalAttention && scope.type === 'trash' && <TrashView tasks={tasks} environmentId={activeEnvironmentId} onChanged={async () => { await Promise.all([loadTasks(false, true), loadHierarchy()]) }} onError={setError} onNotice={setNotice} />}
						{!globalAttention && scope.type === 'archive' && <ArchiveView environment={activeEnvironment} folders={folders} rootLists={rootLists} tasks={tasks} onOpenTask={taskID => requestTaskDetail(taskID)} onOpenLocationView={locationView => { void (async () => { if (!await prepareTaskSurfacesForLocationView()) return; setActiveLocationView(locationView); updateWorkViewRoute(locationView.id) })() }} onChanged={async () => { const [structureRefreshed, tasksRefreshed] = await Promise.all([loadStructure(true), loadTasks(false, true), loadEnvironmentIndex()]); return taskRemovalRefreshResult(structureRefreshed, tasksRefreshed) }} onEnvironmentChanged={reconcileEnvironment} onEnvironmentRemoved={applyEnvironmentRemoval} onError={setError} />}
						{!globalAttention && scope.type === 'shared' && <TaskSharedHub environmentId={activeEnvironmentId} refreshToken={sharedHubRevision} onOpenFolder={(id, name) => selectScope({ type: 'folder', id }, name)} onOpenList={(id, name) => selectScope({ type: 'list', id }, name)} onOpenTask={taskID => requestTaskDetail(taskID)} onOpenEvent={openSharedEvent} />}
						{!globalAttention && scope.type !== 'trash' && scope.type !== 'archive' && scope.type !== 'shared' && view === 'list' && <TaskListView
              recentlyCreatedTaskId={recentlyCreatedTaskId}
              inlineCreate={canShowCreate && !createDisabled && <TaskInlineCreate
                key={taskListSubtaskScope}
                folders={folders}
                lists={inlineLists}
                allStatuses={allStatuses}
                defaultListId={activeList?.id}
                users={users}
                currentUserId={currentUserId}
                onOperation={handleBoardOperation}
                onCreated={revealCreatedTask}
                onMore={openCreate}
              />}
              onClearQuery={hasActiveTaskQuery(search, taskFilterCount(filters)) ? () => { setSearch(''); setDebouncedSearch(''); setFilters(EMPTY_TASK_FILTERS) } : undefined}
              onDates={updateTask}
              onPriority={(task, priority) => void updateTask(task, { priority })}
              tasks={listRows} sortBy={sort.sort_by}
              statuses={allStatuses}
              lists={lists} folders={folders} users={users}
              groupBy={groupBy} groupDirection={groupDirection}
              collapsedGroupKeys={collapsedGroupKeys}
              scopeType={scope.type}
              subtaskDisplayMode={subtaskDisplayMode}
              subtaskScope={taskListSubtaskScope}
              subtaskRealtimeEvent={subtaskRealtimeEvent}
              activeTaskId={selectedTaskId || undefined}
              onGroupingChange={updateListGrouping}
              onOpen={(task, trigger) => requestTaskDetail(task.id, trigger)}
              onStatus={(task,statusId) => void updateTask(task,{status_id:statusId})}
              onStar={task => void toggleStar(task)}
              onAddSubtask={task => { if (!canEditTask(task) || task.parent_task_id) return; setSubtaskParent(task); setEditingTask(null); setCreateStatusId(''); setCreateDraft(null); setEditorOpen(true) }}
              onRenameTask={async (task, title) => { const saved = await updateTask(task, { title }); if (!saved) throw new Error('No se pudo cambiar el nombre. Conservamos tu texto para reintentar.') }}
              onCanonicalTasks={reconcileCanonicalTasks}
              onHierarchyCounts={applyHierarchySnapshot}
              onOperation={handleBoardOperation}
              onDragStateChange={handleBoardDragState}
              onExternalDropTargetChange={setTaskDropTarget}
              onRefresh={async () => { await Promise.all([loadTasks(false), loadHierarchy()]) }}
              onError={setError}
            />}
						{!globalAttention && scope.type !== 'trash' && scope.type !== 'archive' && scope.type !== 'shared' && view === 'board' && <TaskBoard tasks={tasks} sort={sort} statuses={boardStatuses} allStatuses={allStatuses} lists={inlineLists} allLists={lists} folders={folders} users={users} currentUserId={currentUserId} defaultListId={boardDefaultListId} showListName={scope.type !== 'list'} collapsedStatusIds={collapsedStatusIds} activeTaskId={selectedTaskId || undefined} onCollapsedStatusIdsChange={setCollapsedStatusIds} onTasksChange={setVisibleBoardTasks} onCanonicalTask={reconcileCanonicalTask} onCanonicalTasks={reconcileCanonicalTasks} onHierarchyCounts={applyHierarchySnapshot} onOperation={handleBoardOperation} onTaskCreated={revealCreatedTask} recentlyCreatedTaskId={recentlyCreatedTaskId} onDragStateChange={handleBoardDragState} onExternalDropTargetChange={setTaskDropTarget} onOpen={(task, trigger) => requestTaskDetail(task.id, trigger)} onEdit={task => { if (!canEditTask(task)) return; setSubtaskParent(null); setEditingTask(task); setEditorOpen(true) }} onCreateSubtask={task => { if (!canEditTask(task)) return; setSubtaskParent(task); setEditingTask(null); setCreateStatusId(''); setCreateDraft(null); setEditorOpen(true) }} onCreateFull={openCreate} onConfigureStatuses={openStructureConfiguration} onStar={toggleStar} onQuickUpdate={updateTask} onRefresh={async () => { await Promise.all([loadTasks(false), loadHierarchy()]) }} onError={setError} canCreate={canShowCreate && !createDisabled} canManageStructure={canManageActiveEnvironmentOnline} />}
						{!globalAttention && scope.type !== 'trash' && scope.type !== 'archive' && scope.type !== 'shared' && view === 'calendar' && <TaskCalendarView search={debouncedSearch} filters={filters} lists={editorLists} folders={folders} statuses={allStatuses} users={users} currentUserID={currentUserId} environmentID={activeEnvironmentId} scopeFolderID={scope.type === 'folder' ? scope.id : undefined} scopeListID={scope.type === 'list' ? scope.id : undefined} storageScope={storageScope} openRequest={activeCalendarOpenRequest} openRequestContextKey={calendarOpenRequestContextKey} onOpenRequestConsumed={handleCalendarOpenRequestConsumed} activeTaskId={selectedTaskId || undefined} taskProjection={taskProjection} onOpenTaskDetail={(task, trigger) => requestTaskDetail(task.id, trigger)} onEditTask={task => { if (!canEditTask(task)) return; setSubtaskParent(null); setCreateDraft(null); setEditingTask(task); setEditorOpen(true) }} onCreated={revealCreatedTask} onOperation={handleBoardOperation} onMore={openCreate} canCreate={Boolean(activeEnvironmentId && activeEnvironment?.permissions?.can_edit === true)} />}
						{!globalAttention && scope.type !== 'trash' && scope.type !== 'archive' && scope.type !== 'shared' && view === 'gantt' && <TaskGanttView data={gantt} activeTaskId={selectedTaskId || undefined} taskProjection={taskProjection} onOpen={(task, trigger) => requestTaskDetail(task.id, trigger)} onMove={moveGantt} />}
							{!globalAttention && scope.type !== 'trash' && scope.type !== 'archive' && scope.type !== 'shared' && view === 'summary' && <TaskSummaryView summary={summary} />}
							</div>
							{activeLocationView && locationViewSecurityBlock && <div data-task-location-view-security-block className="absolute inset-0 z-[90] flex items-center justify-center bg-slate-950 p-5 text-white" role="alert" aria-live="assertive"><div className="flex max-w-md items-center gap-3 rounded-2xl border border-white/20 bg-slate-900 px-5 py-4 text-sm font-bold shadow-2xl"><Loader2 className="h-5 w-5 shrink-0 animate-spin text-emerald-400" /><span>{locationViewSecurityBlock}</span></div></div>}
        </div>}
      </div>
      {!globalAttention && !activeLocationView && !loading && scope.type !== 'shared' && !['gantt', 'calendar', 'summary'].includes(view) && <TaskPageProgress loaded={tasks.length} total={taskTotal} hasMore={Boolean(taskNextCursor)} loadingMore={taskLoadingMore} error={taskLoadMoreError} onLoadMore={() => void loadMoreTasks()} />}
    </main>
    </TaskInlineDraftContext.Provider>

    {environmentRemovalTarget && <TaskContainerRemovalDialog key={`environment:${environmentRemovalTarget.id}`} type="environment" item={{ id: environmentRemovalTarget.id, name: environmentRemovalTarget.name }} onClose={() => setEnvironmentRemovalTarget(null)} onSaved={async mutation => applyEnvironmentRemoval(mutation.id)} onOperation={handleBoardOperation} />}
    <TaskEditorModal ref={taskEditorRef} open={editorOpen} environmentId={activeEnvironmentId} task={editingTask?.id ? editingTask : null} parentTaskId={subtaskParent?.id} parentTaskTitle={subtaskParent?.title} defaultListId={subtaskParent?.list_id || createDraft?.listId || activeList?.id || activeFolder?.lists[0]?.id || (!activeFolder ? lists.find(list => list.is_default)?.id || lists[0]?.id : undefined)} defaultFolderId={!editingTask && !subtaskParent && scope.type === 'folder' ? activeFolder?.id : undefined} defaultStatusId={createStatusId} defaultOwnerId={subtaskParent?.assigned_to || createDraft?.ownerId || currentUserId} defaultTitle={createDraft?.title} defaultPriority={createDraft?.priority} defaultStartAt={createDraft?.startAt} defaultAllDay={createDraft?.isAllDay ?? Boolean(createDraft?.dueDate)} defaultDueAt={createDraft?.dueAt || (createDraft?.dueDate ? taskDueDateOnlyValue(createDraft.dueDate) : undefined)} initialDraftDirty={Boolean(createDraft)} lists={editorLists} folders={folders} workflows={workflows} users={users} storageScope={storageScope} onOperation={handleBoardOperation} onClose={() => { setEditorOpen(false); setEditingTask(null); setSubtaskParent(null); setCreateStatusId(''); setCreateDraft(null) }} onSaved={(saved, operationID, hierarchyCounts) => {
      if (saved.parent_task_id) {
        reconcileTaskHierarchyMutation(null, saved, hierarchyCounts, operationID)
        if (subtaskParent) {
          setSubtaskDraftResetToken(value => value + 1)
          requestTaskDetail(subtaskParent.id)
        }
        void loadTasks(false)
        return
      }
      if (!editingTask) {
        revealCreatedTask(saved, operationID, hierarchyCounts)
        return
      }
      if (!reconcileCanonicalTask(saved, 'updated')) return
      reconcileTaskHierarchyMutation(editingTask, saved, hierarchyCounts, operationID)
      const hasCanonicalCounts = Boolean(hierarchyCounts) || Boolean(operationID && hierarchyCountOperations.current.get(operationID) === 'canonical')
      if (!hasCanonicalCounts && (editingTask.list_id !== saved.list_id || editingTask.status_id !== saved.status_id || editingTask.parent_task_id !== saved.parent_task_id)) void loadHierarchy()
      void loadTasks(false)
    }} />
    <TaskDetailDrawer ref={taskDetailRef} taskId={selectedTaskId} availableWorkspaceWidth={availableTaskWorkspaceWidth} inFlowDocked historicalReadOnly={historicalReadOnly} allTasks={tasks} users={users} lists={lists} folders={folders} workflows={workflows} subtaskDraftResetToken={subtaskDraftResetToken} storageScope={storageScope} onClose={closeTaskDetail} onEdit={task => { if (!canEditTask(task)) return; setSubtaskParent(null); setCreateDraft(null); setEditingTask(task); setEditorOpen(true) }} onOpenTask={taskID => requestTaskDetail(taskID)} onCreateSubtask={(task, draft) => { if (!canEditTask(task)) return; setSubtaskParent(task); setEditingTask(null); setCreateStatusId(draft?.statusId || ''); setCreateDraft(draft ? { title: draft.title, listId: task.list_id || '', statusId: draft.statusId, ownerId: draft.assignedTo, dueDate: '', priority: draft.priority, startAt: draft.startAt, dueAt: draft.dueAt, isAllDay: draft.isAllDay } : null); setEditorOpen(true) }} onChanged={handleDetailChanged} onDeleted={(id, version, operationID, hierarchyCounts) => { const accepted = markTaskDeleted(id, version); if (accepted) { const previous = tasksRef.current.find(item => item.id === id); setTasks(current => current.filter(item => item.id !== id)); reconcileTaskHierarchyMutation(previous, null, hierarchyCounts, operationID); const hasCanonicalCounts = Boolean(hierarchyCounts) || Boolean(operationID && hierarchyCountOperations.current.get(operationID) === 'canonical'); if (!hasCanonicalCounts) void loadHierarchy() }; return accepted }} />
	    <TaskStructureModal ref={taskStructureRef} open={structureOpen} environmentId={activeEnvironmentId} folders={folders} lists={lists} workflows={workflows} users={users} storageScope={storageScope} onClose={() => setStructureOpen(false)} onCreated={(mutation: TaskHierarchyCreateMutation) => commitHierarchy(mergeCreatedTaskHierarchy(hierarchyRef.current, mutation))} onChanged={handleHierarchyChanged} onOperation={handleBoardOperation} />
	    <TaskEnvironmentWindow ref={taskEnvironmentRef} open={environmentWindowOpen} environment={environmentWindowTarget} users={users} folders={folders} lists={lists} workflows={workflows} storageScope={storageScope} onClose={() => setEnvironmentWindowOpen(false)} onSaved={reconcileEnvironment} onRemove={openEnvironmentRemoval} onOpenStructure={() => { setEnvironmentWindowOpen(false); openStructureConfiguration() }} />
  </div>
}
