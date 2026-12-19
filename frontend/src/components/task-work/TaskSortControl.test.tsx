import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import TaskSortControl from './TaskSortControl'
import { MANUAL_SORT } from './taskSorting'

afterEach(cleanup)

it('applies one explicit criterion and restores focus to the toolbar', () => {
  const onChange = vi.fn()
  const { rerender } = render(<TaskSortControl value={MANUAL_SORT} compact={false} onChange={onChange} />)
  const trigger = screen.getByRole('button', { name: /Ordenar tareas/ })
  fireEvent.click(trigger)
  const menu = screen.getByRole('menu', { name: 'Ordenar tareas' })
  expect(menu).toHaveAttribute('id', trigger.getAttribute('aria-controls'))
  fireEvent.click(screen.getByRole('menuitem', { name: 'Urgente primero' }))
  expect(onChange).toHaveBeenCalledExactlyOnceWith({ sort_by: 'priority', sort_direction: 'desc' })
  expect(trigger).toHaveFocus()
  expect(menu).not.toBeInTheDocument()
  rerender(<TaskSortControl value={onChange.mock.calls[0][0]} compact onChange={onChange} />)
  expect(trigger).toHaveAccessibleName(/Ordenar por prioridad · Urgente primero/)
  fireEvent.click(trigger)
  expect(screen.getByRole('menuitem', { current: true })).toHaveTextContent('Urgente primero')
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(trigger).toHaveFocus()
  expect(onChange).toHaveBeenCalledTimes(1)
})
