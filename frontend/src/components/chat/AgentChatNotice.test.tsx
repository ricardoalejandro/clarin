import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { ChatInboxSession } from './chatInboxSession'
import { AgentChatNotice } from './AgentChatNotice'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api: request, getOnlineSessionTiming: () => null }))

const id = '00000000-1111-2222-3333-444444444444'
const other = '00000000-1111-2222-3333-555555555555'
const row = {
  id, bot_id: '00000000-1111-2222-3333-666666666666', publication_id: '00000000-1111-2222-3333-777777777777',
  phone: '51900000001', name: 'Cliente', version: 'a'.repeat(64), agent_name: 'Clara', state: 'handoff',
  handoff_reason: 'requested', handoff_status: 'notified',
}
const reply = (fields: object = {}) => ({ success: true, data: { account_id: 'act', conversation: { ...row, ...fields } } })
const ui = (properties: object = {}, allowed = true) => {
  const actor = { scope: getAuthScope(), userId: 'user', accountId: 'act' }
  const chat = { id, device_id: 'dev', jid: row.phone + '@s.whatsapp.net', name: 'Cliente', last_message: '', last_message_at: '1', unread_count: 0, ...properties }
  return <ChatInboxSession.Provider value={{ id: actor.userId, account_id: actor.accountId, scope: actor.scope, canManageAIAgents: allowed }}>
    <AgentChatNotice actor={actor} chat={chat} />
  </ChatInboxSession.Provider>
}
async function tick(ms = 300) { await act(() => vi.advanceTimersByTimeAsync(ms)) }
beforeEach(() => { vi.useFakeTimers(); completeAuthIdentityChange(); request.mockReset() })
afterEach(() => { cleanup(); vi.useRealTimers() })

it('skips unauthorized, foreign, group and rapid switches, and drops an aborted completion', async () => {
  const initial = Promise.withResolvers<ReturnType<typeof reply>>()
  request.mockReturnValueOnce(initial.promise).mockResolvedValueOnce(reply({ id: other, state: 'automatic' }))
  const view = render(ui({}, false))
  await tick()
  view.rerender(ui({ account_id: 'foreign' }))
  await tick()
  view.rerender(ui({ kind: 'group' }))
  await tick()
  view.rerender(ui())
  await tick(200)
  view.rerender(ui({ id: other }))
  await tick(200)
  expect(request).not.toHaveBeenCalled()
  view.rerender(ui())
  await tick()
  const signal = request.mock.calls[0][1].signal
  view.rerender(ui({ id: other }))
  expect(signal.aborted).toBe(true)
  await tick()
  await act(async () => initial.resolve(reply()))
  expect(request).toHaveBeenCalledTimes(2)
  expect(screen.queryByRole('button')).toBeNull()
})

it('shows a silent handoff without polling an idle agent, refuses resume for a protected chat', async () => {
  request.mockResolvedValueOnce(reply({ state: 'automatic', processing: true }))
    .mockResolvedValueOnce(reply({ handoff_status: 'silent', handoff_reason: 'policy' }))
    .mockResolvedValueOnce(reply({ state: 'protected', handoff_reason: 'opt_out' }))
  const view = render(ui())
  await tick()
  expect(screen.queryByRole('status')).toBeNull()
  await tick(2200)
  expect(screen.getByText(/Sin aviso/)).toBeTruthy()
  expect(screen.getByText(/reglas del agente/)).toBeTruthy()
  expect(screen.getByRole('button', { name: 'Reanudar' })).toBeTruthy()
  view.rerender(ui({ last_message_at: '2' }))
  await tick()
  expect(screen.getByText(/no recibir mensajes/)).toBeTruthy()
  expect(screen.queryByRole('button')).toBeNull()
  await tick(90000)
  expect(request).toHaveBeenCalledTimes(3)
})

it('confirms only this conversation and publication once and rechecks without sending a new message', async () => {
  const write = Promise.withResolvers<object>()
  request.mockResolvedValueOnce(reply()).mockReturnValueOnce(write.promise).mockResolvedValueOnce(reply({ state: 'automatic' }))
  render(ui())
  await tick()
  expect(request).toHaveBeenCalledWith('/api/ai-bots/conversation?chat_id=' + id, expect.objectContaining({
    authMode: 'background', cache: 'no-store', verifyAccess: true, headers: { 'X-Requested-With': 'Clarin-Bots-act-user' },
  }))
  expect(screen.getByText(/Aviso enviado/)).toBeTruthy()
  fireEvent.click(screen.getByText('Reanudar'))
  expect(screen.getByRole('dialog')).toBeTruthy()
  fireEvent.click(screen.getByText('Cancelar'))
  expect(request).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByText('Reanudar'))
  expect(screen.getByText('+' + row.phone)).toBeTruthy()
  const confirm = screen.getByText('Reanudar agente')
  fireEvent.click(confirm)
  fireEvent.click(confirm)
  expect(request).toHaveBeenCalledTimes(2)
  const [url, opts] = request.mock.calls[1]
  expect(url).toBe('/api/ai-bots/' + row.bot_id + '/conversations/' + id)
  expect(opts).toMatchObject({ verifyAccess: true, method: 'POST', headers: { 'X-Requested-With': 'Clarin-Bots-act-user' } })
  expect(JSON.parse(opts.body)).toEqual({ publication_id: row.publication_id, action: 'resume', version: row.version, confirmed: true })
  await act(async () => write.resolve({ success: true, data: { account_id: 'act', publication_id: row.publication_id } }))
  expect(screen.getByText(/Agente reanudado/)).toBeTruthy()
  await tick(8000)
  expect(screen.queryByRole('status')).toBeNull()
  expect(request).toHaveBeenCalledTimes(3)
})

it.each([409, 503])('never replays a failed or uncertain write (%s)', async status => {
  request.mockResolvedValueOnce(reply({ state: 'human' })).mockResolvedValueOnce({ success: false, status })
    .mockResolvedValueOnce(reply({ state: 'paused' }))
  render(ui())
  await tick()
  fireEvent.click(screen.getByText('Reanudar'))
  fireEvent.click(screen.getByText('Reanudar agente'))
  await tick(10000)
  expect(screen.getByRole('alert')).toBeTruthy()
  expect(request).toHaveBeenCalledTimes(2)
  fireEvent.click(screen.getByText('Actualizar'))
  await tick()
  expect(screen.getByText('Pausa manual del agente')).toBeTruthy()
  expect(request.mock.calls.filter(([, options]) => options.method === 'POST')).toHaveLength(1)
})

it('does not surface data for a different chat or account', async () => {
  request.mockResolvedValueOnce(reply({ id: other })).mockResolvedValueOnce({ ...reply(), data: { ...reply().data, account_id: 'other' } })
  const view = render(ui())
  await tick()
  view.rerender(ui({ last_message_at: '2' }))
  await tick()
  expect(request).toHaveBeenCalledTimes(2)
  expect(screen.queryByRole('button')).toBeNull()
  expect(screen.queryByRole('status')).toBeNull()
})

it('refreshes a time-limited offer once on expiry without an idle poll', async () => {
  request.mockResolvedValueOnce(reply({ state: 'automatic', handoff_status: 'confirming', confirmation_expires_at: new Date(Date.now() + 6000).toISOString() }))
    .mockResolvedValueOnce(reply({ state: 'automatic', handoff_status: 'expired' }))
  render(ui())
  await tick()
  expect(screen.getByText(/Esperando confirmación/)).toBeTruthy()
  await tick(5600)
  expect(request).toHaveBeenCalledTimes(1)
  await tick(1200)
  expect(screen.queryByRole('status')).toBeNull()
  await tick(1200000)
  expect(request).toHaveBeenCalledTimes(2)
})

it('shows excluded numbers and failed confirmation requests without the resume control', async () => {
  request.mockResolvedValueOnce(reply({ state: 'excluded' }))
    .mockResolvedValueOnce(reply({ state: 'automatic', handoff_status: 'failed' }))
  const view = render(ui())
  await tick()
  expect(screen.getByText(/Número excluido/)).toBeTruthy()
  expect(screen.queryByRole('button')).toBeNull()
  view.rerender(ui({ last_message_at: '3' }))
  await tick()
  expect(screen.getByText(/No se pudo enviar la solicitud/)).toBeTruthy()
  expect(screen.queryByRole('button')).toBeNull()
})

it('shows the local time of a temporary pause and refreshes once at its end', async () => {
  vi.setSystemTime(new Date('2026-12-30T19:23:00Z'))
  request.mockResolvedValueOnce(reply({ state: 'human', pause_until: '2026-12-30T19:23:10Z' }))
    .mockResolvedValueOnce(reply({ state: 'automatic' }))
  render(ui())
  await tick()
  expect(screen.getByText(/Hasta hoy, 14:23/)).toBeTruthy()
  expect(screen.getByRole('button', { name: 'Reanudar' })).toBeTruthy()
  await tick(12000)
  expect(screen.queryByRole('status')).toBeNull()
  await tick(90000)
  expect(request).toHaveBeenCalledTimes(2)
})
