import type { TaskGroupBy } from '@/types/task'

export type TaskWorkspaceChromeDensity = 'narrow' | 'compact' | 'comfortable'

export const TASK_GROUP_LABELS: Record<TaskGroupBy, string> = {
  none: 'Sin agrupación',
  status: 'Estado',
  list: 'Lista',
  assignee: 'Responsable',
  priority: 'Prioridad',
  type: 'Tipo',
  due: 'Fecha de vencimiento',
}

export function taskWorkspaceChromeDensity(width: number): TaskWorkspaceChromeDensity {
  if (width > 0 && width < 760) return 'narrow'
  if (width > 0 && width < 1100) return 'compact'
  return 'comfortable'
}

export function taskGroupingTriggerText(groupBy: TaskGroupBy, density: TaskWorkspaceChromeDensity) {
  if (density === 'narrow') return ''
  const label = TASK_GROUP_LABELS[groupBy]
  return density === 'comfortable' ? `Agrupar: ${label}` : label
}

export function showIndependentListsHeading(rootListCount: number, phase: 'idle' | 'loading' | 'ready' | 'error', structuralDragActive: boolean) {
  return rootListCount > 0 || phase === 'loading' || phase === 'error' || structuralDragActive
}

// The inspector is in-flow. Its own docking threshold uses the whole workspace,
// while the toolbar must follow the smaller area that is actually left over.
export function taskToolbarLayout(width: number, filtersOnly = false) {
  return {
    stacked: width < (filtersOnly ? 375 : 650),
    compactTools: width < 900,
    searchLabel: width >= 700,
    searchOverTitle: width < 560,
    compactCreate: width < 460,
  }
}

export function taskWorkspaceShortcut(event: KeyboardEvent) {
  if (event.defaultPrevented || event.isComposing || event.repeat || event.ctrlKey || event.metaKey || event.altKey) return
  if (event.target instanceof Element && event.target.closest('input,textarea,select,[contenteditable]:not([contenteditable="false"]),[role="textbox"],[role="dialog"],[role="listbox"],[role="menu"],[data-task-detail-window]')) return
  if (event.key === '/') return 'search'
  if (event.key.toLowerCase() === 'n' && !event.shiftKey) return 'create'
}
