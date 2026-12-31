import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { BotConversations } from './BotConversations'
import type { Publication } from './botStudio'
import { conversationTime, validConversationPage, type ConversationPage } from './agentConversations'

const api = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api }))

const live: Publication = {
  id: 'live',
  device_id: 'qr',
  name: 'Lima',
  phone: '51900000001',
  ready: true,
  provider: 'whatsapp_web',
  revision: 1,
  active: true,
  audience: 'all',
  pilot_phones: [],
  daily_limit: 50,
  activated_at: '2026-12-29T19:20:00Z',
}
const props = {
  account: 'a',
  user: 'u',
  bot: 'b',
  live,
  onClose: vi.fn(),
  onAccessFailure: vi.fn(() => false),
}
const ana = { id: 'ana', name: 'Ana', phone: '51900000002', version: 'c'.repeat(64), state: 'automatic' }
const jose = { ...ana, id: 'jose', name: 'José', phone: '51900000003' }
const server = '2026-12-30T20:35:00Z'
const page = (conversations: object[] = [ana], extras: object = {}) => ({
  success: true,
  data: { account_id: 'a', publication_id: 'live', server_time: server, conversations, ...extras },
})
const body = (i: number) => JSON.parse(api.mock.calls[i][1].body)
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const input = (value: string) =>
  fireEvent.change(screen.getByLabelText('Buscar por nombre o teléfono'), { target: { value } })
async function tick(ms = 0) {
  await act(() => vi.advanceTimersByTimeAsync(ms))
}

beforeEach(() => {
  api.mockReset()
  vi.useFakeTimers()
  vi.setSystemTime(Date.parse('2025-11-08T00:00:00Z'))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.clearAllMocks()
})

it('busca después de 500 ms, descarta respuestas tardías y no conserva la lista al cambiar de cuenta', async () => {
  const stale = Promise.withResolvers<ReturnType<typeof page>>()
  api
    .mockResolvedValueOnce(page())
    .mockReturnValueOnce(stale.promise)
    .mockResolvedValueOnce(page([jose]))
    .mockResolvedValueOnce(page())
    .mockResolvedValueOnce(page([jose]))
  const view = render(<BotConversations {...props} />)
  await tick()
  expect(screen.getByRole('link').getAttribute('href')).toBe('/dashboard/chats?open=ana')
  expect(api.mock.calls[0]).toEqual([
    '/api/ai-bots/b/conversations',
    expect.objectContaining({
      method: 'POST',
      verifyAccess: true,
      cache: 'no-store',
      headers: { 'X-Requested-With': 'Clarin-Bots-a-u' },
    }),
  ])
  input('Ana')
  await tick(499)
  expect(api).toHaveBeenCalledTimes(1)
  await tick(1)
  expect(body(1)).toEqual({ search: 'Ana', filter: '', publication_id: live.id })
  input('  Jo')
  input('  José  ')
  expect(api.mock.calls[1][1].signal.aborted).toBe(true)
  await tick(500)
  expect(body(2).search).toBe('José')
  expect(screen.getByText('José')).toBeTruthy()
  await act(async () => stale.resolve(page()))
  expect(screen.queryByText('Ana')).toBeNull()
  click('Limpiar búsqueda')
  await tick()
  expect(body(3).search).toBe('')
  expect(screen.getByText('Ana')).toBeTruthy()
  view.rerender(<BotConversations {...props} account="different" />)
  expect(screen.queryByText('Ana')).toBeNull()
  await tick()
  expect(screen.queryByText('José')).toBeNull()
  expect(screen.getByRole('alert')).toBeTruthy()
})

it('pagina sin redondear las marcas del servidor, reinicia al filtrar y bloquea excepciones y protecciones', async () => {
  const next_cursor = { id: 'ana', last_at: '2026-12-30T13:21:17.665432Z' }
  api
    .mockResolvedValueOnce(page([ana], { next_cursor }))
    .mockResolvedValueOnce(page([jose]))
    .mockResolvedValueOnce(page([ana], { next_cursor }))
    .mockResolvedValueOnce(page([{ ...ana, state: 'excluded' }]))
    .mockResolvedValueOnce(page([{ ...jose, state: 'protected', handoff_reason: 'opt_out' }]))
  render(<BotConversations {...props} />)
  await tick()
  click('Página siguiente')
  await tick()
  expect(body(1).cursor).toEqual(next_cursor)
  expect(screen.getByText('José')).toBeTruthy()
  click('Página anterior')
  await tick()
  expect(body(2).cursor).toBeUndefined()
  click('Excluidas')
  await tick()
  expect(body(3)).toEqual({ search: '', filter: 'excluded', publication_id: live.id })
  expect(screen.getByText('Ver excepción')).toBeTruthy()
  expect(screen.queryByText('Reanudar')).toBeNull()
  click('Revisión')
  await tick()
  expect(body(4).filter).toBe('review')
  expect(screen.getByText('El cliente pidió la baja')).toBeTruthy()
  expect(screen.queryByText('Reanudar')).toBeNull()
  expect(screen.queryByText('Tomar control')).toBeNull()
})

it('espera confirmación, prolonga sin reenviar y retira una versión obsoleta ante un conflicto', async () => {
  const item = {
    ...ana,
    state: 'handoff',
    handoff_reason: 'accepted',
    handoff_status: 'notified',
    pause_until: '2026-12-31T12:00:05Z',
  }
  const write = Promise.withResolvers<object>()
  api
    .mockResolvedValueOnce(page([item]))
    .mockReturnValueOnce(write.promise)
    .mockResolvedValueOnce(page([ana]))
  render(<BotConversations {...props} />)
  await tick()
  expect(screen.getByText('Hasta mañana, 07:00')).toBeTruthy()
  click('Opciones de Ana')
  click('Mantener pausa')
  fireEvent.keyDown(document, { key: 'Escape' })
  expect(api).toHaveBeenCalledTimes(1)
  click('Mantener pausa')
  const button = screen.getByRole('button', { name: 'Mantener pausa' })
  fireEvent.click(button)
  fireEvent.click(button)
  expect(api).toHaveBeenCalledTimes(2)
  expect(api.mock.calls[1][0]).toBe('/api/ai-bots/b/conversations/ana')
  expect(body(1)).toEqual({
    action: 'takeover',
    version: item.version,
    confirmed: true,
    publication_id: live.id,
  })
  await act(async () => write.resolve({ success: false, status: 409 }))
  expect(screen.getByRole('alert').textContent).toContain('cambió')
  expect(screen.queryByText('Reanudar')).toBeNull()
  click('Actualizar lista')
  await tick()
  expect(screen.getByText('Tomar control')).toBeTruthy()
  expect(api).toHaveBeenCalledTimes(3)
})

it('usa el reloj del servidor incluso tras cerrar la confirmación y no sondea indefinidamente', async () => {
  const row = { ...ana, state: 'human', pause_until: '2026-12-30T20:35:03Z' }
  api.mockResolvedValueOnce(page([row])).mockResolvedValueOnce(page([ana]))
  render(<BotConversations {...props} />)
  await tick()
  expect(screen.getByText('Hasta hoy, 15:35')).toBeTruthy()
  click('Reanudar')
  await tick(5000)
  expect(api).toHaveBeenCalledTimes(1)
  click('Cancelar')
  await tick(601)
  expect(screen.getByText('Tomar control')).toBeTruthy()
  await tick(900000)
  expect(api).toHaveBeenCalledTimes(2)
})

it('descarta estados y fechas inválidos antes de habilitar acciones y fecha según Lima', () => {
  expect(
    validConversationPage(page([{ ...ana, state: 'unknown' }]).data as ConversationPage, 'a', live.id)
  ).toBe(false)
  expect(
    validConversationPage(page([{ ...ana, changed_at: 'invalid' }]).data as ConversationPage, 'a', live.id)
  ).toBe(false)
  expect(conversationTime('2026-12-30T04:59:00Z', Date.parse(server))).toBe('ayer, 23:59')
})

it('limita el seguimiento al turno en curso, sin sondeo en espera', async () => {
  api.mockResolvedValue(page([{ ...ana, processing: true }]))
  render(<BotConversations {...props} />)
  await tick()
  expect(screen.getByText('Preparando una respuesta')).toBeTruthy()
  await tick(2499)
  expect(api).toHaveBeenCalledTimes(1)
  await tick(1)
  await tick(7500)
  await tick(15000)
  await tick(900000)
  expect(api).toHaveBeenCalledTimes(4)
  expect(api.mock.calls.every(([path]) => path === '/api/ai-bots/b/conversations')).toBe(true)
})

it('retira los datos anteriores en cuanto se interrumpe el acceso', async () => {
  const denied = { success: false, status: 403 }
  api.mockResolvedValueOnce(page()).mockResolvedValueOnce(denied)
  render(<BotConversations {...props} />)
  await tick()
  expect(screen.getByText('Ana')).toBeTruthy()
  props.onAccessFailure.mockReturnValueOnce(true)
  click('Actualizar lista')
  await tick()
  expect(props.onAccessFailure).toHaveBeenLastCalledWith(denied, { action: 'conversations' })
  expect(screen.queryByText('Ana')).toBeNull()
  expect(screen.queryByText('Tomar control')).toBeNull()
})

it('maximiza sin perder la consulta y pide consentimiento para iniciar una secuencia', async () => {
  const follow = {
    id: 'follow1',
    version: 'stamp1',
    status: 'waiting',
    title: 'Taller abierto',
    reason: 'permission',
    due_at: null,
    expires_at: '2027-01-02T17:00:00Z',
    attempts: 0,
    timeline: [{ event: 'permission', at: server }],
  }
  api.mockResolvedValue(page([{ ...ana, follows: [follow] }]))
  render(<BotConversations {...props} />)
  await tick()
  input('Ana')
  await tick(500)
  click('Maximizar conversaciones')
  expect(screen.getByLabelText('Buscar por nombre o teléfono')).toHaveProperty('value', 'Ana')
  click('Restaurar tamaño')
  fireEvent.change(screen.getByLabelText('Filtrar por seguimiento'), { target: { value: 'interested' } })
  await tick()
  expect(body(2).filter).toBe('interested')
  fireEvent.click(screen.getByRole('button', { name: /Taller abierto/ }))
  click('Confirmar autorización')
  expect(api).toHaveBeenCalledTimes(3)
  click('Confirmar permiso')
  await tick()
  expect(api.mock.calls[3][0]).toBe('/api/ai-bots/b/followup')
  expect(body(3)).toEqual({
    id: 'follow1',
    action: 'authorize',
    chat_id: 'ana',
    publication_id: 'live',
    version: 'stamp1',
    confirmed: true,
  })
})

it('cambia a sugerencia desde las opciones de la conversación', async () => {
  api.mockResolvedValueOnce(page()).mockResolvedValue(page([{ ...ana, suggestions: true }]))
  render(<BotConversations {...props} />)
  await tick()
  click('Opciones de Ana')
  fireEvent.click(screen.getAllByRole('button', { name: 'Sugerencia' }).at(-1)!)
  click('Usar sugerencias')
  await tick()
  expect(body(1).action).toBe('suggest')
  expect(screen.getByText(/El equipo revisa cada respuesta/)).toBeTruthy()
})
