import { describe, expect, it } from 'vitest'
import { taskDuePresentation } from './TaskDueIndicator'
import type { Task } from '@/types/task'

describe('task due labels', () => {
  const now = new Date(2026, 11, 31, 18)
  const due = new Date(2026, 11, 31, 15).toISOString()
  const tomorrow = new Date(2027, 0, 1, 1).toISOString()

  it('uses local days across the new year and distinguishes all-day from timed work', () => {
    expect(taskDuePresentation({ due_at: due }, now)).toMatchObject({ label: 'Hoy', overdue: true })
    expect(taskDuePresentation({ due_at: due, is_all_day: true }, now)).toMatchObject({ label: 'Hoy', overdue: false })
    expect(taskDuePresentation({ due_at: tomorrow }, now)).toMatchObject({ label: 'Mañana', overdue: false })
  })

  it('does not flag a terminal task or display an invalid date', () => {
    for (const category of ['done', 'cancelled']) {
      expect(taskDuePresentation({ due_at: due, status_detail: { category } as Task['status_detail'] }, now).overdue).toBe(false)
    }
    expect(taskDuePresentation({ due_at: due, status: 'completed' }, now).overdue).toBe(false)
    expect(taskDuePresentation({ due_at: due, status: 'cancelled' }, now).overdue).toBe(false)
    expect(taskDuePresentation({ due_at: 'invalid' }, now).label).toBe('Sin fecha')
  })
})
