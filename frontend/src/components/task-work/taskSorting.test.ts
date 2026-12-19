import { afterEach, describe, expect, it } from 'vitest'
import type { Task, TaskWorkflowStatus } from '@/types/task'
import { buildTaskListGroups } from './taskListGrouping'
import { taskPageParams, taskPageQueryKey } from './taskPagination'
import { appendTaskSort, MANUAL_SORT, normalizeTaskSort, readTaskSort, sortedTasks, taskSortKey } from './taskSorting'

const rows = [
  { id: 'b', title: 'Árbol', priority: 'low', status_id: 'todo', sort_order: 1 },
  { id: 'c', title: 'Ñandú', priority: 'urgent', status_id: 'doing', sort_order: 3, due_at: '2026-01-01T00:00:00Z' },
  { id: 'a', title: 'Niño', priority: 'urgent', status_id: 'todo', sort_order: 2, due_at: '2026-02-01T00:00:00Z' },
  { id: 'd', title: 'Oso', priority: 'medium', status_id: 'todo', sort_order: 2 },
] as Task[]
const ids = (tasks: Task[]) => tasks.map(task => task.id).join('')

describe('task view sorting', () => {
  afterEach(() => localStorage.clear())

  it('keeps manual positions intact and never reverses ties', () => {
    expect(ids(sortedTasks(rows, { sort_by: 'priority', sort_direction: 'desc' }))).toBe('acdb')
    expect(ids(sortedTasks(rows, { sort_by: 'priority', sort_direction: 'asc' }))).toBe('bdac')
    expect(sortedTasks(rows, MANUAL_SORT)).toBe(rows)
    expect(ids(rows)).toBe('bcad')
  })

  it('puts unscheduled tasks last in both directions', () => {
    expect(ids(sortedTasks(rows, { sort_by: 'due_at', sort_direction: 'asc' }))).toBe('cabd')
    expect(ids(sortedTasks(rows, { sort_by: 'due_at', sort_direction: 'desc' }))).toBe('acbd')
  })

  it('folds accents but distinguishes ñ in Spanish titles', () => {
    expect(ids(sortedTasks(rows, { sort_by: 'title', sort_direction: 'asc' }))).toBe('bacd')
    expect(ids(sortedTasks(rows, { sort_by: 'title', sort_direction: 'desc' }))).toBe('dcab')
  })

  it('preserves the workflow groups when the top priority task changes', () => {
    const statuses = [{ id: 'todo', sort_order: 0 }, { id: 'doing', sort_order: 1 }] as TaskWorkflowStatus[]
    const changed = rows.map(task => task.id === 'a' ? { ...task, priority: 'high' as const } : task)
    const sorted = sortedTasks(changed, { sort_by: 'priority', sort_direction: 'desc' })
    const groups = buildTaskListGroups(sorted, 'status', 'asc', statuses, [], undefined, true)
    expect(groups.map(group => group.key)).toEqual(['todo', 'doing'])
    expect(groups.map(group => ids(group.tasks))).toEqual(['adb', 'c'])
  })

  it('scopes sort preferences by user, environment and view and supports legacy saved views', () => {
    const key = taskSortKey('account:actor:env', 'board')
    localStorage.setItem(key, JSON.stringify({ sort_by: 'priority' }))
    expect(readTaskSort(key)).toEqual({ sort_by: 'priority', sort_direction: 'desc' })
    expect(readTaskSort(taskSortKey('account:actor:env', 'list'))).toEqual(MANUAL_SORT)
    expect(readTaskSort(taskSortKey('account:other:env', 'board'))).toEqual(MANUAL_SORT)
    expect(readTaskSort(taskSortKey('account:actor:other', 'board'))).toEqual(MANUAL_SORT)
    localStorage.setItem(key, '{')
    expect(readTaskSort(key)).toEqual(MANUAL_SORT)
    expect(normalizeTaskSort({})).toEqual(MANUAL_SORT)
  })

  it('sends sort fields through pagination and invalidates cursors on direction changes', () => {
    const params = new URLSearchParams('search=test')
    appendTaskSort(params, MANUAL_SORT)
    expect(params.toString()).toBe('search=test')
    appendTaskSort(params, { sort_by: 'priority', sort_direction: 'desc' })
    const page = taskPageParams(params, 'cursor')
    expect(page.get('sort_by')).toBe('priority')
    expect(page.get('sort_direction')).toBe('desc')
    expect(taskPageQueryKey(page)).toBe(taskPageQueryKey(params))
    appendTaskSort(params, { sort_by: 'priority', sort_direction: 'asc' })
    expect(taskPageQueryKey(page)).not.toBe(taskPageQueryKey(params))
  })
})
