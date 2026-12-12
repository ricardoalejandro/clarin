import { act, cleanup, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import EventInterestDetail from './EventInterestDetail'
import EventInterestCard from './EventInterestCard'
import { buildColumns, useEventInterestBoard, type EventInterestBoard } from './useEventInterestBoard'
import type { EventBotInterest } from './eventBotProfile'

const { mockApi, listeners } = vi.hoisted(() => ({ mockApi: vi.fn(), listeners: new Set<(message: unknown) => void>() }))
vi.mock('@/lib/api', () => ({ api: mockApi, subscribeWebSocket: (handler: (message: unknown) => void) => { listeners.add(handler); return () => listeners.delete(handler) } }))
vi.mock('@/components/task-work/TaskSelectPicker', () => ({
  TaskSelectPicker: ({ options, label, onChange, value }: { value: string; label: string; options: { value: string; label: string }[]; onChange: (value: string) => void }) =>
    <select aria-label={label} value={value} onChange={e => onChange(e.currentTarget.value)}><option disabled value="">Elige</option>{options.map(item => <option key={item.value} value={item.value}>{item.label}</option>)}</select>,
}))

const event = { id: 'e1', name: 'Taller', status: 'active', color: '#aabbcc' }
const row: EventBotInterest = {
  name: 'Ana', contact_id: 'c1', status: 'registering', session_ids: [], chat_id: 'chat1', updated_at: '2027-05-05T10:00:00Z',
  summary: 'Quiere asistir por la mañana.', next_action: 'Confirmar turno', can_manage: true, can_confirm: true,
}
const profile = { revision: 4, schedule_mode: 'choice', timezone: 'America/Lima', sessions: [
  { id: 't1', starts_at: '2027-05-10T15:00:00Z', label: 'Mañana' },
  { id: 't2', starts_at: '2027-05-10T19:00:00Z', label: 'Tarde' },
] }
const props = { eventId: event.id, enabled: true, search: '', participants: [], onParticipationChange: vi.fn() }
const response = (data: object) => ({ success: true, data: { success: true, ...data } })
const defaultPage = { interests: [row], total: 1, counts: { registering: 1 } }
const stages = [{ id: 's1', name: 'En espera', color: '#aabbcc' }]
const detail = (values: Partial<EventBotInterest>, readOnly = false) => {
  const change = vi.fn()
  const board = { revision: 0, change } as unknown as EventInterestBoard
  render(<EventInterestDetail event={event} stages={stages} row={{ ...row, ...values }} board={board} readOnly={readOnly} onParticipant={vi.fn()} />)
  return change
}
beforeEach(() => {
  vi.clearAllMocks()
  mockApi.mockImplementation(async (url: string) => response(url.endsWith('bot-profile') ? { profile } : defaultPage))
})
afterEach(cleanup)

describe('event attention cards', () => {
  it('uses exclusive status lanes, stage overrides and deduplicates pagination and late enrollments', () => {
    const columns = buildColumns({
      key: 'e1', totals: { 'interest:registering': 2, 'interest:review': 1, s1: 1 },
      rows: [row, row, { ...row, contact_id: 'c2', needs_review: true }, { ...row, contact_id: 'c3', stage_id: 's1', needs_review: true }, { ...row, contact_id: 'c4' }],
    }, [{ id: 'p4', contact_id: 'c4' }])
    expect(columns.get('interest:registering')).toEqual({ total: 1, rows: [row] })
    expect(columns.get('interest:review')?.rows.map(r => r.contact_id)).toEqual(['c2'])
    expect(columns.get('s1')?.rows.map(r => r.contact_id)).toEqual(['c3'])
  })

  it('loads the next batch from only its lane and invalidates on an event-scoped socket message', async () => {
    mockApi.mockResolvedValueOnce(response({ ...defaultPage, counts: { registering: 2 }, total: 2 }))
    mockApi.mockResolvedValueOnce(response({ interests: [{ ...row, contact_id: 'c2' }], total: 2 }))
    const { result } = renderHook(() => useEventInterestBoard({ ...props, search: 'Ana' }))
    await waitFor(() => expect(result.current.columns.get('interest:registering')?.total).toBe(2))
    await act(() => result.current.loadMore('interest:registering'))
    expect(mockApi.mock.calls[1][0]).toContain('offset=1&search=Ana&stage_id=none&status=registering')
    expect(result.current.columns.get('interest:registering')?.rows).toHaveLength(2)
    act(() => listeners.forEach(cb => cb({ event: 'event_update', data: { event_id: 'other', action: 'bot_interest' } })))
    expect(mockApi).toHaveBeenCalledTimes(2)
    act(() => listeners.forEach(cb => cb({ event: 'event_update', data: { event_id: 'e1', action: 'bot_interest' } })))
    await waitFor(() => expect(result.current.columns.get('interest:registering')?.total).toBe(1))
  })

  it('enhances only the real participation and sends exactly one conflict-checked PATCH', async () => {
    const enrolled = { id: 'p1', contact_id: 'c1' }
    mockApi.mockImplementation(async (url: string, options?: RequestInit) => options?.method === 'PATCH' ? { success: false, status: 409 }
      : response(url.includes('contact_ids=') ? { interests: [{ ...row, participant_id: 'p1' }] } : defaultPage))
    const { result } = renderHook(() => useEventInterestBoard({ ...props, participants: [enrolled] }))
    await waitFor(() => expect(result.current.forParticipant(enrolled)?.name).toBe('Ana'))
    expect(result.current.forParticipant({ ...enrolled, id: 'unrelated' })).toBeUndefined()
    expect(result.current.columns.get('interest:registering')?.rows).toEqual([])
    await act(async () => { await Promise.all([result.current.change(row, { action: 'review' }), result.current.change(row, { action: 'review' })]) })
    const writes = mockApi.mock.calls.filter(([,options]) => options?.method === 'PATCH')
    expect(writes).toHaveLength(1)
    expect(writes[0][0]).toBe('/api/events/e1/bot-interests/c1')
    expect(JSON.parse(writes[0][1].body)).toEqual({ action: 'review', expected_updated_at: row.updated_at })
    expect(result.current.actionError).toMatch(/cambió/)
    expect(props.onParticipationChange).not.toHaveBeenCalled()
  })

  it('opens the card with no selection, attendance or campaign action', () => {
    const open = vi.fn(), change = vi.fn()
    render(<EventInterestCard selected={false} canDrag={false} stages={stages} row={row} open={open} change={change} />)
    expect(screen.getByText('Sin reserva')).toBeVisible()
    expect(screen.getByText('Inscripción en curso')).toBeVisible()
    expect(screen.getByText('Confirmar turno')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Abrir consulta de Ana' }))
    expect(open).toHaveBeenCalledWith(row)
    expect(change).not.toHaveBeenCalled()
  })

  it('reserves only after choosing the exact session and confirming explicitly', async () => {
    const change = detail({})
    fireEvent.click(await screen.findByText('Inscribir con su autorización'))
    expect(screen.getByText('Revisar inscripción')).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Turno confirmado'), { target: { value: 't2' } })
    fireEvent.click(screen.getByText('Revisar inscripción'))
    const modal = screen.getByRole('alertdialog')
    expect(within(modal).getByText(/Tarde/)).toHaveTextContent('14:00')
    expect(change).not.toHaveBeenCalled()
    fireEvent.click(within(modal).getByRole('button', { name: 'Confirmar inscripción' }))
    expect(change).toHaveBeenCalledWith(row, { action: 'confirm', session_id: 't2', expected_revision: 4, explicit_confirmation: true })
  })

  it('links the actual chat and verifies control before pausing the AI', async () => {
    const change = detail({})
    await screen.findByText('Inscribir con su autorización')
    expect(screen.getByRole('link', { name: 'Abrir chat' })).toHaveAttribute('href', '/dashboard/chats?open=chat1')
    fireEvent.click(screen.getByRole('button', { name: 'Tomar control' }))
    expect(change).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Tomar control' }))
    expect(change).toHaveBeenCalledWith(row, { action: 'takeover' })
  })

  it('keeps participation and manual stage changes distinct from confirmation', async () => {
    const change = detail({ can_manage: false, chat_id: undefined })
    await screen.findByText('Inscribir con su autorización')
    expect(screen.queryByText('Tomar control')).toBeNull()
    expect(screen.queryByText('Abrir chat')).toBeNull()
    fireEvent.change(screen.getByLabelText('Estado de la consulta'), { target: { value: 'declined' } })
    fireEvent.change(screen.getByLabelText('Columna del tablero'), { target: { value: 's1' } })
    expect(change.mock.calls.map(([, value]) => value)).toEqual([{ action: 'status', status: 'declined' }, { action: 'stage', stage_id: 's1' }])
    expect(screen.queryByText('Confirmado')).toBeNull()
  })

  it('cannot change an archived event', async () => {
    detail({ participant_id: 'p1', status: 'confirmed', paused: true, can_resume: true }, true)
    await act(async () => {})
    expect(screen.getByText('Ver participación')).toBeVisible()
    expect(screen.queryByText('Reanudar IA')).toBeNull()
    expect(screen.queryByText('Marcar para revisión')).toBeNull()
    expect(screen.queryByText('Estado de la consulta')).toBeNull()
  })
})
