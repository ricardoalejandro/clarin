import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ChatRequestsDialog, ChatRequestsSection, RequestBadge, RequestButton, RequestFilter } from './ChatRequests'
import { useChatRequests, type ChatRequest } from './useChatRequests'

const mock = vi.hoisted(() => ({
  send: vi.fn(),
  socket: null as null | ((event: unknown) => void),
  connect: null as null | (() => void),
  disconnect: null as null | (() => void),
  current: true,
}))
vi.mock('@/lib/api', () => ({
  api: mock.send,
  subscribeWebSocket: (event: typeof mock.socket, connect: typeof mock.connect, disconnect: typeof mock.disconnect) => {
    mock.socket = event
    mock.connect = connect
    mock.disconnect = disconnect
    return () => { mock.socket = null }
  },
}))
vi.mock('./useChatSendActor', () => ({ sendActorIsCurrent: () => mock.current }))
vi.mock('next/link', () => ({ default: ({ href, children }: { href: string; children: React.ReactNode }) => <a href={href}>{children}</a> }))

const actor = { accountId: 'alpha', userId: 'user', sessionScope: 'same-browser', scope: 'tab' }
const owner = {
  id: 'owner', chat_id: 'chat', chat_name: 'Contacto de prueba', device_id: 'line', device_name: 'Principal',
  bot_id: 'bot', agent_name: 'Atención QA', provider: 'whatsapp_web', group_id: 'group',
  activity_name: 'Actividad de prueba', session_label: 'Turno mañana', state: 'pending', role: 'primary',
  fields: { full_name: 'Elena Prado', email: 'example@example.invalid', participation_date: '2031-01-18', city: 'Iquitos', quantity: '1' },
  revision: 2, kind: 'registration', updated_at: '2030-10-01T00:00:00Z', notice: 'delivered',
} satisfies ChatRequest
const guest = { ...owner, id: 'guest', role: 'companion', fields: { ...owner.fields, full_name: 'Lucas Prado' } } satisfies ChatRequest

let rows: ChatRequest[] = []
const attempts: object[] = []
const visit = vi.fn(async (_row: ChatRequest, _signal: AbortSignal) => true)
const refresh = vi.fn()

function Workspace({ identity = actor }: { identity?: typeof actor | null }) {
  const [filter, setFilter] = useState(false)
  const state = useChatRequests(identity, 'whatsapp_web', ['line'], ['chat'], refresh)
  return <>
    <RequestButton workspace={state} />
    <RequestBadge count={state.markers.counts.chat} />
    <RequestFilter workspace={state} selected={filter} onClick={() => setFilter(!filter)} />
    <ChatRequestsSection workspace={state} chatID="chat" />
    <ChatRequestsDialog workspace={state} visit={visit} />
  </>
}

const response = (data: unknown) => ({ success: true, status: 200, data: { account_id: actor.accountId, user_id: actor.userId, success: true, data } })
const read = async (path: string, init: RequestInit) => {
  const url = new URL(path, 'http://fixture.invalid')
  const pending = rows.filter(row => row.state === 'pending').length
  if (url.pathname.endsWith('/filters')) return response([{ kind: 'device', value: 'line', label: 'Principal' }])
  if (url.pathname.endsWith('/summary')) {
    return response({ people: pending, chats: pending ? 1 : 0, counts: pending ? { chat: pending } : {} })
  }
  if (init.method === 'POST') {
    attempts.push(JSON.parse(String(init.body)))
    const target = rows.find(row => path.endsWith('/' + row.id + '/review'))!
    target.revision++
    target.state = 'reviewed'
    target.reviewed_at = '2031-01-10T12:30:00Z'
    target.reviewer = 'Equipo QA'
    return response({ row: { ...target }, pending: pending - 1, replayed: false })
  }
  const state = url.searchParams.get('state')
  const result = rows.filter(row => !state || state === 'all' && row.state !== 'draft' || row.state === state)
  return response({ rows: structuredClone(result), total: result.length, pending, chats: result.length ? 1 : 0 })
}
const invalidate = (account = 'alpha') => mock.socket?.({ event: 'chat_requests_changed', data: { account_id: account } })
const inbox = () => screen.getByRole('dialog', { name: 'Bandeja de solicitudes' })
const panel = () => screen.getByRole('region', { name: 'Solicitudes del chat' })
const openInbox = () => fireEvent.click(screen.getByRole('button', { name: 'Bandeja de solicitudes' }))

describe('chat requests', () => {
  beforeEach(() => {
    mock.current = true
    mock.send.mockReset().mockImplementation(read)
    rows = structuredClone([owner, guest])
    attempts.length = 0
    visit.mockClear()
    refresh.mockClear()
  })
  afterEach(() => { cleanup(); vi.restoreAllMocks() })

  it('conserva la confirmación al revisar y distingue el recordatorio de un aviso fallido', async () => {
    rows = [{ ...owner, reserved: true, manual_reminder: true, notice: 'failed' },
      { ...guest, reserved: true, manual_reminder: true, kind: 'cancellation' }]
    render(<Workspace />)
    const view = within(panel())
    expect(await view.findByText('Reserva confirmada')).toBeVisible()
    expect(view.getByText('Recordatorio manual')).toBeVisible()
    expect(view.getByText(/No se pudo enviar el aviso/)).toBeVisible()
    fireEvent.click(view.getByRole('button', { name: 'Ver datos de Elena Prado' }))
    expect(view.getByText(/A cargo del equipo/)).toBeVisible()
    fireEvent.click(view.getByRole('button', { name: 'Marcar revisada la solicitud de Elena Prado' }))
    expect(await view.findByText('Revisada')).toBeVisible()
    expect(view.getByText('Reserva confirmada')).toBeVisible()
    expect(attempts).toHaveLength(1)
  })

  it.each([true, false])('keeps the dates and WhatsApp decision together for one participant (%s)', async (allowed) => {
    rows = [{ ...owner, participation_dates: ['2031-01-18', '2031-01-22'], channel_consent: allowed,
      session_label: 'Sábado 18 de enero · 17:00 / Miércoles 22 de enero · 18:30' }]
    render(<Workspace />)
    const details = await within(panel()).findByRole('button', { name: 'Ver datos de Elena Prado' })
    fireEvent.click(details)
    expect(panel()).toHaveTextContent('Fechas elegidas')
    expect(panel()).toHaveTextContent(rows[0].session_label!)
    expect(panel()).toHaveTextContent(allowed ? 'Autorizado para esta solicitud' : 'No autorizado')
    expect(panel()).not.toHaveTextContent('Celular')
    expect(attempts).toHaveLength(0)
  })

  it('counts chats separately from participants and handles both review entry points without side effects', async () => {
    render(<Workspace />)
    await screen.findByTitle('2 solicitudes por revisar')
    const filter = screen.getByRole('button', { name: /Solicitudes · 1 chat por revisar/ })
    fireEvent.click(filter)
    expect(filter).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByText(owner.fields.email)).toBeNull()
    expect(within(panel()).getByText('Actividad de prueba')).toBeVisible()
    openInbox()
    await within(inbox()).findByText('2 personas')
    expect(inbox()).toHaveTextContent('1 conversación')
    fireEvent.click(within(inbox()).getByRole('button', { name: 'Ver datos de Elena Prado' }))
    expect(within(inbox()).getByText(owner.fields.email)).toBeVisible()
    expect(inbox()).toHaveTextContent('Entregado')
    expect(inbox()).not.toHaveTextContent('Celular')
    expect(attempts).toHaveLength(0)
    fireEvent.click(within(inbox()).getByRole('button', { name: /Marcar revisada.*Elena/ }))
    await within(panel()).findByText('Revisada')
    await screen.findByTitle('1 solicitud por revisar')
    await within(inbox()).findByText('1 persona')
    expect(within(inbox()).queryByText('Elena Prado')).toBeNull()
    fireEvent.keyDown(within(inbox()).getByRole('button', { name: 'Cerrar solicitudes' }), { key: 'Escape' })
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.click(within(panel()).getByRole('button', { name: 'Ver datos de Elena Prado' }))
    expect(within(panel()).getByText('Equipo QA')).toBeVisible()
    fireEvent.click(within(panel()).getByRole('button', { name: /Marcar revisada.*Lucas/ }))
    await waitFor(() => expect(within(panel()).getAllByText('Revisada')).toHaveLength(2))
    expect(screen.queryByTitle('1 solicitud por revisar')).toBeNull()
    expect(attempts).toEqual([1, 2].map(() => ({ expected_revision: 2, operation_id: expect.any(String) })))
    expect(visit).not.toHaveBeenCalled()
    for (const [url, init] of mock.send.mock.calls) {
      expect(url).toMatch(/^\/api\/chats\/(chat\/)?requests/)
      expect(init.cache).toBe('no-store')
      expect(init.headers['X-Chat-Account-ID']).toBe('alpha')
      expect(init.headers['X-Chat-Session-Scope']).toBe('same-browser')
    }
  })

  it('keeps incomplete participants private to their chat and reconciles duplicate or missed notifications', async () => {
    rows[1].state = 'draft'
    render(<Workspace />)
    await screen.findByTitle('1 solicitud por revisar')
    expect(within(panel()).getByText('Faltan datos')).toBeVisible()
    fireEvent.click(within(panel()).getByRole('button', { name: 'Abrir bandeja' }))
    await within(inbox()).findByText('1 persona')
    expect(within(inbox()).queryByText('Lucas Prado')).toBeNull()
    act(() => { invalidate('foreign'); invalidate('foreign') })
    expect(refresh).not.toHaveBeenCalled()
    rows[1].state = 'pending'
    act(() => { invalidate(); invalidate() })
    await screen.findByTitle('2 solicitudes por revisar')
    expect(refresh).toHaveBeenCalledTimes(1)
    rows[0].state = 'reviewed'
    act(() => { mock.disconnect?.(); mock.connect?.() })
    await screen.findByTitle('1 solicitud por revisar')
    expect(within(inbox()).getByText('Lucas Prado')).toBeVisible()
    expect(attempts).toHaveLength(0)
  })

  it('reloads a corrected revision on conflict and refuses cross-account payloads', async () => {
    render(<Workspace />)
    await screen.findByTitle('2 solicitudes por revisar')
    const target = within(panel()).getByRole('button', { name: /Marcar revisada.*Elena/ })
    mock.send.mockImplementationOnce(async () => {
      rows[0].revision++
      rows[0].kind = 'change'
      return { success: false, status: 409 }
    })
    fireEvent.click(target)
    await within(panel()).findByText(/La solicitud cambió/)
    await within(panel()).findByText(/Cambio/)
    expect(attempts).toHaveLength(0)
    mock.send.mockImplementation(async () => ({ success: true, data: { account_id: 'other', user_id: 'user', success: true, data: { rows } } }))
    act(() => invalidate())
    await within(panel()).findByText(/Cambió la sesión/)
    expect(within(panel()).queryByText('Elena Prado')).toBeNull()
    // The badge uses its own scheduled summary request, independent of the panel.
    await waitFor(() => expect(screen.queryByTitle('2 solicitudes por revisar')).toBeNull())
  })

  it('reuses an uncertain operation and prevents simultaneous double submission', async () => {
    render(<Workspace />)
    await screen.findByTitle('2 solicitudes por revisar')
    const action = within(panel()).getByRole('button', { name: /Marcar revisada.*Elena/ })
    let finish: (result: unknown) => void = () => {}
    mock.send.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    fireEvent.click(action)
    fireEvent.click(action)
    expect(action).toBeDisabled()
    act(() => finish({ success: false, status: 503 }))
    await within(panel()).findByText(/No pudimos actualizar/)
    fireEvent.click(action)
    await within(panel()).findByText('Revisada')
    const writes = mock.send.mock.calls.filter(([, init]) => init.method === 'POST')
    expect(writes).toHaveLength(2)
    expect(writes[1][1].body).toBe(writes[0][1].body)
  })

  it('applies filter sets explicitly and routes conversation links to their own line', async () => {
    rows[1].provider = 'whatsapp_cloud_api'
    rows[1].chat_id = 'cloud'
    render(<Workspace />)
    openInbox()
    await within(inbox()).findByText('2 personas')
    fireEvent.click(within(inbox()).getByRole('button', { name: 'Filtros de solicitudes' }))
    fireEvent.change(within(inbox()).getByRole('combobox', { name: 'Tipo de solicitud' }), { target: { value: 'registration' } })
    expect(mock.send.mock.calls.some(([url]) => url.includes('kind='))).toBe(false)
    fireEvent.click(within(inbox()).getByRole('button', { name: 'Aplicar' }))
    await waitFor(() => expect(mock.send.mock.calls.some(([url]) => url.includes('kind=registration'))).toBe(true))
    expect(await within(inbox()).findByRole('link')).toHaveAttribute('href', '/dashboard/chat-api?open=cloud&device=line')
    fireEvent.click(within(inbox()).getByRole('button', { name: /Abrir chat de/ }))
    await waitFor(() => expect(visit).toHaveBeenCalledTimes(1))
    expect(visit.mock.calls[0]?.[0]).toMatchObject({ chat_id: 'chat', device_id: 'line' })
    expect(attempts).toHaveLength(0)
  })

  it('clears participant fields and closes the inbox immediately on a session change', async () => {
    const view = render(<Workspace />)
    await screen.findByTitle('2 solicitudes por revisar')
    openInbox()
    fireEvent.click(await within(inbox()).findByRole('button', { name: 'Ver datos de Elena Prado' }))
    expect(screen.getByText('example@example.invalid')).toBeVisible()
    view.rerender(<Workspace identity={{ ...actor, accountId: 'beta', sessionScope: 'another-session' }} />)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.queryByText('Elena Prado')).toBeNull()
    expect(screen.queryByText('example@example.invalid')).toBeNull()
    expect(screen.queryByTitle('2 solicitudes por revisar')).toBeNull()
    await within(panel()).findByText(/Cambió la sesión/)
    expect(attempts).toHaveLength(0)
  })

  it('rechecks an already loaded cursor page and only loads choices on request', async () => {
    rows[1].notice = 'uncertain'
    mock.send.mockImplementation((path: string, init: RequestInit) => {
      const url = new URL(path, 'http://fixture.invalid')
      if (url.pathname !== '/api/chats/requests') return read(path, init)
      const after = url.searchParams.has('cursor')
      return response({ rows: structuredClone([rows[after ? 1 : 0]]), total: 2, pending: 2, chats: 1,
        next: after ? undefined : 'boundary|owner' })
    })
    render(<Workspace />)
    openInbox()
    fireEvent.click(await within(inbox()).findByRole('button', { name: 'Ver más solicitudes' }))
    await within(inbox()).findByText('Lucas Prado')
    expect(within(inbox()).getByText('Aviso de recepción sin confirmar.')).toBeVisible()
    rows[1].notice = 'failed'
    rows[1].fields.full_name = 'Lucas actualizado'
    act(() => invalidate())
    await within(inbox()).findByText('Lucas actualizado')
    expect(within(inbox()).getByText('No se pudo enviar el aviso de recepción.')).toBeVisible()
    expect(within(inbox()).getAllByRole('listitem')).toHaveLength(2)
    expect(mock.send.mock.calls.some(([url]) => url.includes('requests/filters'))).toBe(false)
    fireEvent.click(within(inbox()).getByRole('button', { name: 'Filtros de solicitudes' }))
    await within(inbox()).findByRole('option', { name: 'Principal' })
    expect(mock.send.mock.calls.filter(([url]) => url.includes('requests/filters'))).toHaveLength(1)
    expect(attempts).toHaveLength(0)
  })
})
