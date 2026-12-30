import { cleanup, render, screen } from '@testing-library/react'
import colors from 'tailwindcss/colors'
import { afterEach, describe, expect, it } from 'vitest'
import type { TaskPriority, TaskWorkflowStatus } from '@/types/task'
import { TaskPriorityIndicator, TaskStatusIndicator } from './TaskSemanticIndicators'

afterEach(cleanup)

function luminance(element: HTMLElement, utility: 'text' | 'bg') {
  const palette: Record<string, Record<string, string>> = { slate: colors.slate, blue: colors.blue, orange: colors.orange, red: colors.red }
  const token = Array.from(element.classList).find(name => new RegExp(`^${utility}-[a-z]+-\\d+$`).test(name))
  const [, color, shade] = (token || '').split('-')
  const hex = palette[color]?.[shade]
  if (!hex) throw new Error(`Missing priority color for ${token}`)
  const [r, g, b] = [1, 3, 5].map(offset => {
    const c = parseInt(hex.slice(offset, offset + 2), 16) / 255
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
  })
  return r * 0.2126 + g * 0.7152 + b * 0.0722
}

describe('Task semantic indicators', () => {
  it('keeps every small priority label at WCAG AA contrast on its tinted background', () => {
    const priorities: TaskPriority[] = ['low', 'medium', 'high', 'urgent']
    render(<>{priorities.map(priority => <TaskPriorityIndicator key={priority} priority={priority} />)}</>)
    for (const badge of screen.getAllByRole('img', { name: /^Prioridad:/ })) {
      const ratio = (luminance(badge, 'bg') + 0.05) / (luminance(badge, 'text') + 0.05)
      expect(ratio, badge.textContent || '').toBeGreaterThanOrEqual(4.5)
    }
  })

  it('renders all four priorities with flag, text, and an accessible semantic name', () => {
    const priorities: TaskPriority[] = ['low', 'medium', 'high', 'urgent']
    render(<>{priorities.map(priority => <TaskPriorityIndicator key={priority} priority={priority} />)}</>)

    expect(screen.getByLabelText('Prioridad: Baja')).toHaveTextContent('Baja')
    expect(screen.getByLabelText('Prioridad: Media')).toHaveTextContent('Media')
    expect(screen.getByLabelText('Prioridad: Alta')).toHaveTextContent('Alta')
    expect(screen.getByLabelText('Prioridad: Urgente')).toHaveTextContent('Urgente')
    expect(document.querySelectorAll('[data-task-priority] svg')).toHaveLength(4)
  })

  it('keeps compact indicators named without confusing status with identity color', () => {
    const status = {
      id: 'status-urgent-review',
      name: 'En revisión',
      color: '#7C3AED',
    } as TaskWorkflowStatus
    render(<><TaskPriorityIndicator priority="urgent" compact /><TaskStatusIndicator status={status} compact /></>)

    expect(screen.getByLabelText('Prioridad: Urgente')).toHaveAttribute('data-task-priority', 'urgent')
    expect(screen.getByLabelText('Estado: En revisión')).toHaveAttribute('data-task-status', status.id)
    expect(screen.getByLabelText('Estado: En revisión').querySelector('svg')).toHaveStyle({ color: status.color })
  })

  it('provides an explicit fallback for tasks without canonical status detail', () => {
    render(<TaskStatusIndicator />)
    expect(screen.getByLabelText('Estado: Sin estado')).toHaveAttribute('data-task-status', 'none')
  })
})
