import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { groupSessions, MCPSessions } from './MCPSessions'
import AccountMCPPanel from './AccountMCPPanel'
import type { Session } from './accountMCP'

vi.mock('@/lib/authScope', () => ({
  getAuthScope: () => 'test-account',
  isAuthIdentityChanging: () => false,
  subscribeAuthScope: () => () => {},
}))

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

const clients = [{ id: 'a', name: 'Consultas' }, { id: 'b', name: 'Asistente' }]
const initial: Session = {
  id: 'first', client_id: 'a', client_name: 'Nombre anterior', status: 'active',
  first_seen_at: '2026-02-01T10:00:00Z', last_seen_at: '2026-02-02T14:03:24Z',
}
const dot: Session = { ...initial, id: 'dot-session', client_id: 'b', dot_subscription: true }
const closed: Session = {
  ...initial, id: 'past', client_id: 'previous', client_name: 'Conexión retirada', status: 'closed',
  disconnected_at: '2026-02-03T18:00:00Z', expires_at: '2026-02-20T09:00:00Z',
}
function expand(label: string) {
  const summary = screen.getByText(label, { selector: 'summary, summary > span' }).closest('summary')!
  fireEvent.click(summary)
  return within(summary.parentElement!)
}

describe('ChatGPT session groups', () => {
  it('counts active sessions and unique connections separately from another client in history', () => {
    const sessions = [
      { ...initial, contact_tools: ['search_contacts', 'sync_contact_google'] }, dot, closed,
      ...Array.from({ length: 4 }, (_, i) => ({ ...initial, id: 'row-' + i, contact_tools: [] })),
    ]
    render(<MCPSessions clients={clients} sessions={sessions} locked={false} onClose={vi.fn()} />)
    expect(screen.getByText('6 activas en 2 conexiones')).toBeVisible()
    expand('Sesiones de ChatGPT')
    expect(screen.getByText(/varias sesiones/)).toBeVisible()
    expect(screen.getByText('5 activas')).toBeVisible()
    expect(screen.getByText('1 activa')).toBeVisible()
    expect(screen.queryByText('Nombre anterior')).toBeNull()
    const current = expand('Consultas')
    expect(current.getAllByRole('button', { name: 'Cerrar sesión' })).toHaveLength(5)
    expect(current.getByText('Contactos · 1 consulta · 1 permiso de cambio')).toBeVisible()
    expect(current.getAllByText('Contactos · Sin acceso')).toHaveLength(4)
    const history = expand('Historial (1)')
    expect(history.getByText('Conexión retirada')).toBeVisible()
    expect(history.queryByRole('button')).toBeNull()
    expect(history.getByText('Cerrada')).toBeVisible()
    expect(history.getByText('Cierre').querySelector('time')).toHaveAttribute('dateTime', closed.disconnected_at)
    expect(history.queryByText('Caducó el')).toBeNull()
  })

  it('keeps homonymous, retired and unidentified connections separate without mutating server order', () => {
    const sessions = [initial, dot, { ...initial, id: 'x', client_id: undefined }, { ...initial, id: 'y', client_id: undefined }, closed]
    const result = groupSessions(clients.map(c => ({ ...c, name: 'Mismo nombre' })), sessions)
    expect(result.current.map(group => group.rows.map(row => row.id))).toEqual([['first'], ['dot-session'], ['x'], ['y']])
    expect(result.history.map(group => group.key)).toEqual(['previous'])
    expect(sessions.map(row => row.id)).toEqual(['first', 'dot-session', 'x', 'y', 'past'])
  })

  it('marks only the subscribed session of the affected connection and clears the warning after recovery', () => {
    const props = {
      clients, locked: false, onClose: vi.fn(),
      sessions: [{...initial, dot_subscription:true}, dot, {...dot, id:'new', dot_subscription:false}],
    }
    const view = render(<MCPSessions {...props} clients={[clients[0], {...clients[1],
      events_check:{state:'session_mismatch',checked_at:'2026-12-17T18:00:00Z'}}]} />)
    expand('Sesiones de ChatGPT')
    const group = expand('Asistente')
    expect(group.getByText('Usada por Dot · Sesión anterior')).toBeVisible()
    expect(expand('Consultas').getByText('Usada por Dot')).toBeVisible()
    view.rerender(<MCPSessions {...props} />)
    expect(group.getByText('Usada por Dot')).toBeVisible()
    expect(group.queryByText(/Sesión anterior/)).toBeNull()
    expect(props.onClose).not.toHaveBeenCalled()
  })

  it('distinguishes true expiration, revocation and temporary permission loss without inferring dates', () => {
    const sessions = [
      { ...initial, status: 'inactive' },
      { ...initial, id: 'expired', status: 'expired', expires_at: '2026-03-08T20:00:00Z' },
      { ...initial, id: 'revoked', status: 'revoked', last_seen_at: 'not-a-date' },
    ]
    const close = vi.fn()
    render(<MCPSessions clients={clients} sessions={sessions} locked={false} onClose={close} />)
    expect(screen.getByText('Sin sesiones activas')).toBeVisible()
    expand('Sesiones de ChatGPT')
    const group = expand('Consultas')
    expect(group.getByText('Sin permiso de acceso')).toBeVisible()
    fireEvent.click(group.getByRole('button', { name: 'Cerrar sesión' }))
    fireEvent.click(group.getByRole('button', { name: 'Confirmar cierre' }))
    expect(close).toHaveBeenCalledWith(initial.id)
    const history = expand('Historial (2)')
    expect(history.getByText('Caducada')).toBeVisible()
    expect(history.getByText('Caducó el').querySelector('time')).toHaveAttribute('dateTime', sessions[1].expires_at)
    expect(history.getByText('Revocada')).toBeVisible()
    expect(history.queryByText('Cierre')).toBeNull()
    expect(history.queryByText(/Invalid Date|not-a-date/)).toBeNull()
    expect(history.queryByRole('button')).toBeNull()
  })

  it('warns before stopping Dot and forgets confirmation on cancellation, lock or refresh', () => {
    const onClose = vi.fn()
    const props = { clients, sessions: [dot], onClose }
    const view = render(<MCPSessions {...props} locked={false} />)
    expand('Sesiones de ChatGPT')
    const group = expand('Asistente')
    expect(group.getByText('Usada por Dot')).toBeVisible()
    expect(group.getByText('Inicio').querySelector('time')).toHaveAttribute('dateTime', dot.first_seen_at)
    expect(group.getByText('Última actividad').querySelector('time')).toHaveAttribute('dateTime', dot.last_seen_at)
    fireEvent.click(group.getByRole('button', { name: 'Cerrar sesión' }))
    expect(group.getByText(/Dot dejará de recibir mensajes/)).toBeVisible()
    fireEvent.keyDown(group.getByRole('button', { name: 'Confirmar cierre' }), { key: 'Escape' })
    expect(group.getByRole('button', { name: 'Cerrar sesión' })).toHaveFocus()
    fireEvent.click(group.getByRole('button', { name: 'Cerrar sesión' }))
    fireEvent.click(group.getByRole('button', { name: 'Cancelar' }))
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.click(group.getByRole('button', { name: 'Cerrar sesión' }))
    view.rerender(<MCPSessions {...props} locked />)
    expect(group.getByRole('button', { name: 'Cerrar sesión' })).toBeDisabled()
    expect(group.queryByRole('button', { name: 'Confirmar cierre' })).toBeNull()
    view.rerender(<MCPSessions {...props} locked={false} />)
    fireEvent.click(group.getByRole('button', { name: 'Cerrar sesión' }))
    view.rerender(<MCPSessions {...props} sessions={[]} locked={false} />)
    expect(screen.queryByRole('button', { name: 'Confirmar cierre' })).toBeNull()
    expect(screen.getByText('Sin sesiones activas')).toBeVisible()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('retains the session if the account no longer authorizes closure', async () => {
    vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
      if (init.method === 'PATCH') return { ok: false, status: 403, json: async () => ({ error: 'Internal detail' }) }
      const data = path.endsWith('/sessions') ? { sessions: [initial] }
        : path.endsWith('/clients') ? { clients: [{ ...clients[0], status: 'active', allow_send: false, oauth_redirect_uri: '' }] }
        : path.endsWith('/senders') ? { senders: [] } : { events: [] }
      return { ok: true, status: 200, json: async () => ({ success: true, ...data }) }
    }))
    render(<AccountMCPPanel accountId="test-account" accountName="Cuenta de prueba" />)
    await screen.findByText('1 activa en 1 conexión')
    expand('Sesiones de ChatGPT')
    fireEvent.click(screen.getByText('1 activa'))
    const close = screen.getByRole('button', { name: 'Cerrar sesión' })
    await waitFor(() => expect(close).toBeEnabled())
    fireEvent.click(close)
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar cierre' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Este recurso no está disponible para tu sesión y cuenta.')
    expect(screen.getByText('1 activa en 1 conexión')).toBeVisible()
    expect(screen.queryByText('Sesión cerrada.')).toBeNull()
    expect(screen.queryByText('Internal detail')).toBeNull()
  })

  it('closes exactly the chosen session through the account API and reconciles from the next snapshot', async () => {
    const other = { ...dot, id: 'second', dot_subscription: false }
    let sessions = [dot, other]
    const writes: { path: string; method: string; payload: unknown }[] = []
    vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
      let data: object
      if (init.method === 'PATCH') {
        writes.push({ path, method: init.method, payload: JSON.parse(String(init.body)) })
        expect(init.headers).toMatchObject({ 'X-Requested-With': 'Clarin-MCP' })
        sessions = [{ ...dot, status: 'closed', dot_subscription: false }, other]
        data = {}
      } else if (path.endsWith('/sessions')) data = { sessions }
      else if (path.endsWith('/clients')) data = { clients: [{ ...clients[1], status: 'active', allow_send: false, oauth_redirect_uri: '' }] }
      else if (path.endsWith('/senders')) data = { senders: [] }
      else data = { events: [] }
      return { ok: true, status: 200, json: async () => ({ success: true, ...data }) }
    }))
    render(<AccountMCPPanel accountId="test-account" accountName="Cuenta de prueba" />)
    await screen.findByText('2 activas en 1 conexión')
    expand('Sesiones de ChatGPT')
    fireEvent.click(screen.getByText('2 activas'))
    const selected = within(screen.getByText('Usada por Dot').closest('li')!)
    const close = selected.getByRole('button', { name: 'Cerrar sesión' })
    await waitFor(() => expect(close).toBeEnabled())
    fireEvent.click(close)
    expect(writes).toHaveLength(0)
    fireEvent.click(selected.getByRole('button', { name: 'Confirmar cierre' }))
    await waitFor(() => expect(screen.getByText('1 activa en 1 conexión')).toBeVisible())
    expect(screen.getByText('Historial (1)')).toBeVisible()
    expect(screen.getAllByRole('button', { name: 'Cerrar sesión' })).toHaveLength(1)
    expect(writes).toEqual([{ path: '/api/settings/mcp/sessions/dot-session', method: 'PATCH', payload: { status: 'closed' } }])
  })
})
