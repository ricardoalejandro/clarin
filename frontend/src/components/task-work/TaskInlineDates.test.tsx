import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Task } from '@/types/task'
import TaskInlineDates from './TaskInlineDates'

const task = {
  id: 'task-dates',
  title: 'Revisar materiales',
  start_at: new Date(2026, 7, 20, 10, 0, 32).toISOString(),
  due_at: new Date(2026, 7, 22, 15, 30).toISOString(),
  is_all_day: false,
  version: 5,
} as Task

describe('inline dates in a task row', () => {
  afterEach(cleanup)

  it('names the date action with the visible date and describes the full deadline', () => {
    const date = new Date(2020, 7, 22, 15, 30)
    render(<TaskInlineDates task={{ ...task, due_at: date.toISOString() }} compact onSave={vi.fn()} />)
    const trigger = screen.getByRole('button', { name: /Fechas de Revisar materiales/ })
    const label = new Intl.DateTimeFormat('es-PE', { day: 'numeric', month: 'short' }).format(date)
    expect(trigger).toHaveAccessibleName(`Fechas de Revisar materiales, ${label}`)
    expect(trigger).toHaveAccessibleDescription(/Vencida · 22 de agosto de 2020/)
  })

  function setup() {
    const save = vi.fn(async () => task as Task | undefined)
    const view = render(<TaskInlineDates task={task} compact onSave={save} />)
    fireEvent.click(screen.getByRole('button', { name: /Fechas de Revisar materiales/ }))
    const end = screen.getByRole('textbox', { name: 'Fecha de entrega' })
    const apply = screen.getByRole('button', { name: 'Aplicar' })
    return { view, save, end, apply }
  }

  it('preserves seconds on an untouched start and writes the live due value only on Apply', async () => {
    const { save, end, apply } = setup()
    fireEvent.change(end, { target: { value: '24/08/2026' } })
    fireEvent.blur(end)
    expect(save).not.toHaveBeenCalled()
    fireEvent.click(apply)
    expect(save).toHaveBeenCalledWith(task, { start_at: task.start_at, due_at: new Date(2026, 7, 24, 15, 30).toISOString(), is_all_day: false })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('removes the start only on Apply and preserves the exact due time', async () => {
    const { save, apply } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Quitar inicio' }))
    expect(screen.queryByRole('textbox', { name: 'Inicio opcional' })).not.toBeInTheDocument()
    expect(save).not.toHaveBeenCalled()
    fireEvent.click(apply)
    expect(save).toHaveBeenCalledExactlyOnceWith(task, { start_at: '', due_at: task.due_at, is_all_day: false })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('allows an earlier due date after removing the start that blocked it', async () => {
    const { save, end, apply } = setup()
    fireEvent.change(end, { target: { value: '19/08/2026' } })
    fireEvent.blur(end)
    expect(apply).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Quitar inicio' }))
    expect(apply).toBeEnabled()
    fireEvent.click(apply)
    expect(save).toHaveBeenCalledExactlyOnceWith(task, { start_at: '', due_at: new Date(2026, 7, 19, 15, 30).toISOString(), is_all_day: false })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })

  it('does not save reversed intervals, cancelled edits or unchanged times', () => {
    const { save, end, apply } = setup()
    fireEvent.change(end, { target: { value: '19/08/2026' } })
    expect(apply).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByRole('button', { name: /Fechas de Revisar materiales/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    expect(save).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('does not overwrite a newer schedule received during editing', () => {
    const { view, save, end, apply } = setup()
    fireEvent.change(end, { target: { value: '24/08/2026' } })
    view.rerender(<TaskInlineDates task={{ ...task, due_at: new Date(2026, 8, 1).toISOString(), version: 6 }} compact onSave={save} />)
    expect(apply).toBeDisabled()
    expect(screen.getByRole('alert')).toHaveTextContent('Las fechas cambiaron')
    expect(save).not.toHaveBeenCalled()
  })

  it('keeps the proposed date available when the write fails', async () => {
    const { save, end, apply } = setup()
    save.mockResolvedValueOnce(undefined)
    fireEvent.change(end, { target: { value: '24/08/2026' } })
    fireEvent.click(apply)
    await screen.findByRole('alert')
    expect(end).toHaveValue('24/08/2026')
    expect(apply).toBeEnabled()
    fireEvent.click(apply)
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(save).toHaveBeenCalledTimes(2)
  })
})
