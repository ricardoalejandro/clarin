import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useKanbanMove } from './useKanbanMove'
import { useKanbanCardSelection } from './useKanbanCardSelection'

const { api, rollback, refresh, open } = vi.hoisted(() => ({
  api: vi.fn(), rollback: vi.fn(), refresh: vi.fn(async () => {}), open: vi.fn(),
}))
vi.mock('@/lib/api', () => ({ api }))

const columns = [
  { id: 'a', name: 'Grupo A', total: 64, cards: [{ id: 'one', status: 'open', stage_id: 'a' }, { id: 'two', status: 'open', stage_id: 'a' }] },
  { id: 'b', name: 'Grupo B', total: 5, cards: [] },
]
const targets = [
  { id: 'a', name: 'Grupo A', color: '#123456' },
  { id: 'b', name: 'Grupo B', color: '#654321' },
  { id: 'c', name: 'Archivo', color: '#654321', stage_type: 'lost' },
]
function Harness({ eventId, enabled = true }: { eventId?: string; enabled?: boolean }) {
  const [selected, setSelected] = useState(new Set(['one', 'two']))
  const [mode, setMode] = useState(false)
  const move = useKanbanMove({
    eventId, query: 'search=test&tag_names=A', ready: true, enabled, columns, destinations: targets, selected,
    setSelected, setSelectionMode: setMode, optimistic: () => rollback, refresh,
  })
  const card = useKanbanCardSelection(enabled, mode, shift => move.toggle('one', shift), open)
  return <>
    <button onClick={() => move.moveColumn('a')}>Columna</button>
    <button onClick={() => move.drag('b', 'operation')}>Arrastrar</button>
    <div {...card}>Tarjeta</div>
    <span data-testid="selected">{selected.size}</span>
    {move.controls}{move.surface}
  </>
}
afterEach(() => { cleanup(); vi.clearAllMocks() })

const preview = { success: true, data: { success: true, result: { count: 64, matched: 64, stage_id: 'c', stage_type: 'lost', stage_name: 'Archivo', review: 'snapshot' } } }
const click = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))

describe('Kanban movements', () => {
  it('keeps card opening separate from modifier selection and sends no mutation while staging', async () => {
    render(<Harness />)
    fireEvent.click(screen.getByText('Tarjeta'))
    fireEvent.click(screen.getByText('Tarjeta'), { ctrlKey: true })
    expect(open).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('selected')).toHaveTextContent('1')
    click('Mover selección')
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(api).not.toHaveBeenCalled()
  })

  it('previews a filtered column on the server and requires a loss reason before confirming exactly once', async () => {
    api.mockResolvedValueOnce(preview).mockResolvedValueOnce(preview)
    render(<Harness />)
    click('Columna')
    expect(screen.queryByRole('button', { name: 'Grupo A' })).toBeNull()
    click(/Archivo/)
    const reason = await screen.findByRole('textbox')
    const confirm = screen.getByRole('button', { name: 'Confirmar movimiento' })
    expect(confirm).toBeDisabled()
    expect(api.mock.calls[0][0]).toBe('/api/leads/batch/stage/preview?board=1&search=test&tag_names=A')
    const body = JSON.parse(api.mock.calls[0][1].body)
    expect(body).toMatchObject({ scope: 'column', columns: ['a'], stage_id: 'c' })
    expect(body.items).toBeUndefined()
    fireEvent.change(reason, { target: { value: ' Fin ' } })
    fireEvent.click(confirm)
    fireEvent.click(confirm)
    await waitFor(() => expect(refresh).toHaveBeenCalledTimes(1))
    expect(api).toHaveBeenCalledTimes(2)
    expect(api.mock.calls[1][1].method).toBe('PATCH')
    expect(JSON.parse(api.mock.calls[1][1].body)).toEqual({ ...body, review: 'snapshot', close_reason: 'Fin' })
    expect(screen.getByTestId('selected')).toHaveTextContent('0')
  })

  it('uses one atomic PATCH on a multi-drag and keeps selection on conflict', async () => {
    api.mockResolvedValueOnce({ success: false, error: 'El tablero cambió', status: 409 })
    render(<Harness eventId="ev" />)
    click('Arrastrar')
    await screen.findByText('El tablero cambió')
    expect(api).toHaveBeenCalledTimes(1)
    const [url, { method, body }] = api.mock.calls[0]
    expect(url).toBe('/api/events/ev/participants/bulk-stage?board=1&search=test&tag_names=A')
    expect(method).toBe('PATCH')
    expect(JSON.parse(body)).toEqual({ operation_id: 'operation', stage_id: 'b', scope: 'selection', items: [
      { id: 'one', stage_id: 'a' }, { id: 'two', stage_id: 'a' },
    ] })
    expect(rollback).toHaveBeenCalledTimes(1)
    expect(refresh).toHaveBeenCalledTimes(1)
    expect(screen.getByTestId('selected')).toHaveTextContent('2')
  })

  it('removes pending confirmation when the event becomes read-only', async () => {
    api.mockResolvedValueOnce(preview)
    const view = render(<Harness eventId="ev" />)
    click('Mover todos (69)')
    click(/Archivo/)
    await screen.findByRole('textbox')
    view.rerender(<Harness eventId="ev" enabled={false} />)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(api).toHaveBeenCalledTimes(1)
  })
})
