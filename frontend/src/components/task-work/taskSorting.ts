import type { Task, TaskPriority, TaskSort, TaskViewMode } from '@/types/task'

export const MANUAL_SORT: TaskSort = { sort_by: 'manual', sort_direction: 'asc' }

export function normalizeTaskSort(value?: Partial<TaskSort> | null): TaskSort {
  const key = value?.sort_by
  if (key !== 'priority' && key !== 'due_at' && key !== 'title') return MANUAL_SORT
  const direction = value?.sort_direction
  return { sort_by: key, sort_direction: direction === 'asc' || direction === 'desc' ? direction : key === 'priority' ? 'desc' : 'asc' }
}

export function taskSortKey(scope: string, view: TaskViewMode) {
  return `clarin:tasks:${scope}:sort:${view}:v1`
}

export function readTaskSort(key: string) {
  try {
    return normalizeTaskSort(JSON.parse(localStorage.getItem(key) || 'null'))
  } catch {
    return MANUAL_SORT
  }
}

export function appendTaskSort(params: URLSearchParams, sort: TaskSort) {
  if (sort.sort_by === 'manual') return
  params.set('sort_by', sort.sort_by)
  params.set('sort_direction', sort.sort_direction)
}

const priority: Record<TaskPriority, number> = { low: 1, medium: 2, high: 3, urgent: 4 }
const folded: Record<string, string> = { á: 'a', é: 'e', í: 'i', ó: 'o', ú: 'u', ü: 'u', ñ: 'n~' }

// Mirror the API's normalized code-point order, including non-BMP titles.
function titleKey(title: string) {
  return title.normalize('NFC').toLowerCase().replace(/[áéíóúüñ]/g, letter => folded[letter])
}

function compareTitle(a: string, b: string) {
  for (let i = 0; i < a.length && i < b.length; i++) {
    const delta = a.codePointAt(i)! - b.codePointAt(i)!
    if (delta) return delta
  }
  return a.length - b.length
}

export function sortedTasks(tasks: Task[], sort: TaskSort) {
  if (sort.sort_by === 'manual') return tasks
  const direction = sort.sort_direction === 'asc' ? 1 : -1
  const titles = sort.sort_by === 'title' ? new Map(tasks.map(task => [task.id, titleKey(task.title)])) : null
  return [...tasks].sort((a, b) => {
    let difference = 0
    if (sort.sort_by === 'priority') difference = priority[a.priority] - priority[b.priority]
    if (titles) difference = compareTitle(titles.get(a.id)!, titles.get(b.id)!)
    if (sort.sort_by === 'due_at') {
      if (Boolean(a.due_at) !== Boolean(b.due_at)) return a.due_at ? -1 : 1
      if (a.due_at && b.due_at) difference = Date.parse(a.due_at) - Date.parse(b.due_at)
    }
    return direction * difference || (a.sort_order || 0) - (b.sort_order || 0) || a.id.localeCompare(b.id)
  })
}
