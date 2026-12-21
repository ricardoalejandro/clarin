import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import TeamPresence, { TeamPresenceProvider } from './TeamPresence'

const channel = vi.hoisted(() => ({
  api: vi.fn(),
  timing: vi.fn(),
  stop: vi.fn(),
  send: (_message: unknown) => {},
  reconnect: () => {},
  disconnect: () => {},
}))
vi.mock('@/lib/api', () => ({
  api: channel.api,
  getOnlineSessionTiming: channel.timing,
  subscribeWebSocket: (receive: typeof channel.send, open: () => void, closed: () => void) => {
    channel.send = receive
    channel.reconnect = open
    channel.disconnect = closed
    open()
    return channel.stop
  },
}))

const user = { id: 'viewer', account_id: 'team', is_super_admin: false }
const viewer = { viewer_id: user.id, account_id: user.account_id }
const now = '2026-12-19T22:30:00Z'
const member = { user_id: 'ana', name: 'Ana', connected_at: '2026-12-19T22:00:00Z', last_activity_at: '2026-12-19T22:19:00Z' }
const snapshot = { ...viewer, members: [member], revision: 1, server_now: now, can_report: false, away_minutes: 10 }
function change(action: string, revision: number, person = member, account_id = 'team') {
  return { event: 'team_presence', account_id, data: { action, revision, member: person } }
}

function view(enabled = true, current = user) {
  return <TeamPresenceProvider user={current} enabled={enabled}><TeamPresence /></TeamPresenceProvider>
}

beforeEach(() => {
  channel.api.mockResolvedValue({ success: true, data: snapshot })
  channel.timing.mockReturnValue(null)
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.resetAllMocks()
})

describe('TeamPresence', () => {
  it('reports real interaction, handles return from away and suppresses notices for own or other accounts', async () => {
    const page = render(view())
    const trigger = await screen.findByRole('button', { name: 'Equipo · 1 conectado' })
    trigger.focus()
    fireEvent.click(trigger)
    expect(await screen.findByText('Ausente')).toBeInTheDocument()
    expect(screen.getByText('Última interacción hace 11 min')).toBeInTheDocument()
    expect(screen.queryByText('Hoy')).not.toBeInTheDocument()
    act(() => {
      channel.send(change('enter', 2, { ...member, name: 'Ajena' }, 'foreign'))
      channel.send(change('update', 3, { ...member, last_activity_at: now }))
      channel.send(change('leave', 4, { ...member, user_id: 'viewer', name: 'Yo' }))
    })
    expect(screen.queryByText('Ajena')).not.toBeInTheDocument()
    expect(screen.getByText('En línea')).toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    act(() => channel.send(change('leave', 5)))
    expect(screen.getByText('Ana').closest('li')).toHaveTextContent('Sin conexión')
    expect(screen.getByRole('button', { name: 'Equipo · 0 conectados' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Ana se desconectó')
    act(() => channel.send(change('enter', 6)))
    act(() => channel.send(change('leave', 5)))
    expect(screen.getByRole('status')).toHaveTextContent('Ana se conectó')
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
    page.rerender(view(false))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(channel.stop).toHaveBeenCalled()
  })

  it('reconciles an event received before the snapshot and drops stale data on disconnect', async () => {
    let complete!: (response: unknown) => void
    channel.api.mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    render(view())
    act(() => channel.send(change('leave', 2)))
    await act(async () => complete({ success: true, data: snapshot }))
    expect(screen.getByRole('button', { name: 'Equipo · 0 conectados' })).toBeInTheDocument()
    act(() => channel.disconnect())
    expect(screen.queryByText('Ana se desconectó')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Equipo' })).toBeInTheDocument()
    act(() => channel.reconnect())
    expect(await screen.findByRole('button', { name: 'Equipo · 1 conectado' })).toBeInTheDocument()
  })

  it('loads admin totals only on demand and never marks activity on background requests', async () => {
    channel.timing.mockReturnValue({ session: { incognito: true, account_id: user.account_id } })
    channel.api.mockImplementation(async (path: string) => {
      if (path.includes('/report')) {
        const days = path.endsWith('7') ? 7 : 1
        return { success: true, data: { ...viewer, days, server_now: now,
          report: [{ ...member, active_minutes: 20 * days, connected_minutes: 60 * days }] } }
      }
      return { success: true, data: { ...snapshot, can_report: true } }
    })
    render(view(true, { ...user, is_super_admin: true }))
    fireEvent.click(await screen.findByRole('button', { name: /1 conectado · Modo incógnito/ }))
    expect(screen.getByText(/Tu presencia está oculta/)).toBeInTheDocument()
    expect(channel.api.mock.calls.every(([path]) => !path.includes('/report'))).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Hoy' }))
    expect(await screen.findByText('20 min')).toBeInTheDocument()
    expect(screen.getByText('1 h')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Últimos 7 días' }))
    expect(await screen.findByText('2 h 20 min')).toBeInTheDocument()
    expect(screen.getByText('7 h')).toBeInTheDocument()
    for (const [path, options] of channel.api.mock.calls) {
      expect(path).toMatch(/^\/api\/team-presence/)
      expect(options.authMode).toBe('passive')
      expect(options.method).toBeUndefined()
    }
  })

  it('loads offline last interaction on open without counting it or fetching reports', async () => {
    channel.api.mockImplementation(async (path: string) => ({
      success: true,
      data: { ...snapshot, members: path.includes('include_offline') ? [member, {
        user_id: 'former', name: 'Sol', offline: true, last_activity_at: '2026-12-19T20:30:00Z',
      }] : [member] },
    }))
    render(view())
    const trigger = await screen.findByRole('button', { name: 'Equipo · 1 conectado' })
    expect(channel.api.mock.calls.map(([url]) => url)).toEqual(['/api/team-presence'])
    fireEvent.click(trigger)
    expect(await screen.findByText('Sol')).toBeInTheDocument()
    expect(screen.getByText('Sin conexión')).toBeInTheDocument()
    expect(screen.getByText('Última interacción hace 2 h')).toBeInTheDocument()
    expect(trigger).toHaveAccessibleName('Equipo · 1 conectado')
    expect(channel.api.mock.calls.map(([url]) => url)).toEqual(['/api/team-presence', '/api/team-presence?include_offline=1'])
    expect(screen.queryByText('Hoy')).not.toBeInTheDocument()
  })

  it('rejects mismatched viewer data and stays inactive offline', async () => {
    channel.api.mockResolvedValue({ success: true, data: { ...snapshot, viewer_id: 'old-user', can_report: true } })
    const page = render(view(false))
    expect(channel.api).not.toHaveBeenCalled()
    page.rerender(view())
    await waitFor(() => expect(channel.api).toHaveBeenCalledOnce())
    fireEvent.click(screen.getByRole('button', { name: 'Equipo' }))
    expect(await screen.findByText(/No se pudo cargar/)).toBeInTheDocument()
    expect(screen.queryByText('Ana')).not.toBeInTheDocument()
    expect(screen.queryByText('Hoy')).not.toBeInTheDocument()
  })

  it('separates this incognito viewer from their visible history and another current browser', async () => {
    const own = { ...member, user_id: user.id, name: 'Sol', last_activity_at: now }
    channel.timing.mockReturnValue({ session: { incognito: true, account_id: user.account_id } })
    channel.api.mockResolvedValue({ success: true, data: { ...snapshot, members: [{ ...own, offline: true }] } })
    render(view(true, { ...user, is_super_admin: true }))
    fireEvent.click(await screen.findByRole('button', { name: /0 conectados · Modo incógnito/ }))
    expect(screen.getByText('Esta sesión · Incógnito')).toBeVisible()
    expect(screen.queryByText('Sin conexión')).not.toBeInTheDocument()
    expect(screen.queryByText(/Sol/)).not.toBeInTheDocument()
    act(() => channel.send(change('enter', 2, own)))
    expect(screen.getByText('Sol (otra sesión visible)').closest('li')).toHaveTextContent('En línea')
    expect(screen.getByRole('button', { name: /1 conectado · Modo incógnito/ })).toBeVisible()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    act(() => channel.send(change('leave', 3, own)))
    expect(screen.queryByText('Sin conexión')).not.toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('sorts live, away and offline users, then searches names locally after 500ms with immediate clear', async () => {
    const members = [member,
      { ...member, offline: true, user_id: 'offline', name: 'Aarón' },
      { ...member, user_id: 'live', name: 'Nélida Gómez', last_activity_at: now },
      ...Array.from({ length: 47 }, (_, i) => ({ ...member, user_id: 'away' + i, name: 'Sol ' + i })),
    ]
    channel.api.mockResolvedValue({ success: true, data: { ...snapshot, members } })
    render(view())
    fireEvent.click(await screen.findByRole('button', { name: 'Equipo · 49 conectados' }))
    const input = await screen.findByRole('textbox', { name: 'Buscar en el equipo' })
    vi.useFakeTimers()
    const rows = () => screen.getAllByRole('listitem')
    expect(rows()[0]).toHaveTextContent('Nélida Gómez')
    expect(rows()[1]).toHaveTextContent('Ausente')
    expect(rows().at(-1)).toHaveTextContent('Aarón')
    fireEvent.change(input, { target: { value: 'sol' } })
    act(() => vi.advanceTimersByTime(300))
    fireEvent.change(input, { target: { value: 'NELIDA gomez' } })
    expect(input).toHaveAttribute('aria-busy', 'true')
    act(() => vi.advanceTimersByTime(499))
    expect(rows()).toHaveLength(50)
    act(() => vi.advanceTimersByTime(1))
    expect(input).toHaveAttribute('aria-busy', 'false')
    expect(rows()).toHaveLength(1)
    expect(rows()[0]).toHaveTextContent('Nélida Gómez')
    expect(rows()[0].querySelector('mark')).toHaveTextContent('Nélida')
    fireEvent.change(input, { target: { value: 'zzzz' } })
    act(() => vi.advanceTimersByTime(500))
    expect(screen.getByText('No hay personas que coincidan.')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Limpiar búsqueda del equipo' }))
    expect(input).toHaveFocus()
    expect(rows()).toHaveLength(50)
    expect(channel.api).toHaveBeenCalledTimes(2)
  })

  it('announces a first entry immediately, groups a burst and reconciles once on returning to a stale tab', async () => {
    vi.useFakeTimers()
    await act(async () => { render(view()) })
    act(() => channel.send(change('enter', 2, { ...member, user_id: 'sol', name: 'Sol' })))
    expect(screen.getByRole('status')).toHaveTextContent('Sol se conectó')
    act(() => {
      channel.send(change('leave', 3))
      channel.send(change('leave', 3))
      channel.send(change('enter', 4, { ...member, user_id: 'eva', name: 'Eva' }))
      channel.send(change('leave', 5, { ...member, user_id: 'x', name: 'Otra' }, 'foreign'))
    })
    expect(screen.getByRole('status')).toHaveTextContent('2 se conectaron · 1 se desconectó')
    act(() => vi.advanceTimersByTime(3200))
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
    window.dispatchEvent(new Event('focus'))
    expect(channel.api).toHaveBeenCalledOnce()
    act(() => vi.advanceTimersByTime(60_000))
    expect(channel.api).toHaveBeenCalledOnce()
    await act(async () => {
      window.dispatchEvent(new Event('focus'))
      document.dispatchEvent(new Event('visibilitychange'))
    })
    expect(channel.api).toHaveBeenCalledTimes(2)
    expect(channel.api.mock.lastCall?.[1]).toMatchObject({ authMode: 'passive' })
    expect(screen.getByRole('button', { name: 'Equipo · 2 conectados' })).toBeVisible()
  })
})
