import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import BotAIConnection, { type BotAIProviderStatus } from './BotAIConnection'
import BotAIInbox from './BotAIInbox'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: request }))

const base: BotAIProviderStatus = {
  account_id: 'test-account', configured: false, enabled: false, model: 'gpt-4.1-mini',
  can_manage: true, monthly_token_limit: 100000, used_tokens: 0, revision: 0,
  credential_error: false, encryption_ready: true,
}
const active = { ...base, configured: true, enabled: true, revision: 1 }
const success = (data: object) => ({ success: true, status: 200, data: { success: true, ...data } })
const provider = (patch: Partial<BotAIProviderStatus>) => success({ provider: { ...base, ...patch } })
const testValue = 'sk-' + 'x'.repeat(18)
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const change = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })

beforeEach(() => {
  request.mockReset()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(() => { cleanup(); vi.useRealTimers() })

it('tests without saving, validates input and commits only a verified scoped connection', async () => {
  const changed = vi.fn()
  request.mockResolvedValueOnce(provider({})).mockResolvedValueOnce(success({ valid: true })).mockResolvedValueOnce(provider(active))
  render(<BotAIConnection onChange={changed} />)
  const key = await screen.findByLabelText('Clave de API de OpenAI')
  expect(key).toHaveAttribute('type', 'password')
  change('Clave de API de OpenAI', 'incompleta')
  expect(screen.getByRole('button', { name: 'Probar conexión' })).toBeDisabled()
  change('Clave de API de OpenAI', ' ' + testValue + ' ')
  change('Límite mensual de tokens', '12')
  expect(screen.getByRole('button', { name: 'Verificar y conectar' })).toBeDisabled()
  click('Probar conexión')
  await screen.findByText(/confirmó el acceso/)
  expect(changed).not.toHaveBeenCalled()
  expect(request.mock.calls[1][0]).toBe('/api/bots/ai-provider/test')
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({ account_id: base.account_id, api_key: testValue, model: base.model, revision: 0 })
  change('Límite mensual de tokens', '100000')
  click('Verificar y conectar')
  await screen.findByText('Conectada')
  expect(changed).toHaveBeenCalledOnce()
  expect(screen.queryByDisplayValue(testValue)).not.toBeInTheDocument()
  expect(JSON.parse(request.mock.calls[2][1].body)).toEqual({
    account_id: base.account_id, api_key: testValue, model: base.model, enabled: true, revision: 0, monthly_token_limit: 100000,
  })
  expect(JSON.stringify(localStorage)).not.toContain(testValue)
})

it('discards stale secrets on account changes and never displays raw provider failures', async () => {
  request.mockResolvedValueOnce(provider({})).mockResolvedValueOnce({
    success: false, status: 422, data: { code: 'invalid_credential' }, error: testValue,
  }).mockResolvedValueOnce(provider({ can_manage: false, account_id: 'another' }))
  render(<BotAIConnection />)
  await screen.findByLabelText('Clave de API de OpenAI')
  change('Clave de API de OpenAI', testValue)
  click('Probar conexión')
  expect(await screen.findByRole('alert')).not.toHaveTextContent(testValue)
  act(() => { beginAuthIdentityChange() })
  expect(document.querySelector('input')).toBeNull()
  act(() => { completeAuthIdentityChange() })
  await screen.findByText(/Solo un administrador/)
  expect(document.querySelector('input')).toBeNull()
  expect(screen.queryByRole('button', { name: 'Verificar y conectar' })).toBeNull()
})

it('avoids silently overwriting another administrator and asks before removing a key', async () => {
  request.mockResolvedValueOnce(provider(active)).mockResolvedValueOnce({ success: false, status: 409 })
    .mockResolvedValueOnce(provider({ ...active, revision: 2, enabled: false })).mockResolvedValueOnce(provider({ revision: 3 }))
  render(<BotAIConnection />)
  await screen.findByText('Conectada')
  click('Editar conexión')
  change('Modelo', 'gpt-4.1')
  click('Guardar cambios')
  await screen.findByText(/cambió en otra sesión/)
  expect(JSON.parse(request.mock.calls[1][1].body)).not.toHaveProperty('api_key')
  expect(screen.getByRole('button', { name: 'Guardar cambios' })).toBeDisabled()
  click('Recargar')
  await screen.findByText('Desactivada')
  click('Eliminar clave')
  click('Cancelar')
  expect(request).toHaveBeenCalledTimes(3)
  click('Eliminar clave')
  click('Eliminar de Clarín')
  await screen.findByText('Sin conectar')
  expect(JSON.parse(request.mock.calls[3][1].body)).toEqual({ account_id: base.account_id, enabled: false, revision: 2, remove_key: true })
})

it('withholds credential fields when server encryption is unavailable', async () => {
  request.mockResolvedValueOnce(provider({ encryption_ready: false }))
  render(<BotAIConnection />)
  await screen.findByText('Cifrado pendiente')
  expect(document.querySelector('input')).toBeNull()
})

const row = { id: 'paused-one', chat_id: 'chat-1', contact_id: 'contact-1', contact_name: 'Prueba', reason: 'review', can_resume: true, updated_at: '2026-11-21T12:00:10Z' }
const blocked = { ...row, id: 'paused-two', chat_id: 'chat-2', contact_name: 'Bloqueado', reason: 'opt_out', can_resume: false }
const reviews = (...items: typeof row[]) => success({ total: items.length, has_more: false, reviews: items })
it('opens the scoped chat, never unblocks a suppression and resumes a reviewed conversation with its version', async () => {
  const count = vi.fn()
  request.mockResolvedValueOnce(reviews(row, blocked)).mockResolvedValueOnce(success({})).mockResolvedValueOnce(reviews(blocked))
  render(<BotAIInbox botId="one" onCountChange={count} />)
  expect(await screen.findByRole('link', { name: /chat de Prueba/ })).toHaveAttribute('href', '/dashboard/chats?open=chat-1')
  expect(screen.queryByRole('button', { name: /para Bloqueado/ })).toBeNull()
  expect(count).toHaveBeenLastCalledWith(2)
  click('Reanudar bot para Prueba')
  click('Cancelar')
  expect(request).toHaveBeenCalledOnce()
  click('Reanudar bot para Prueba')
  fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Reanudar bot' }))
  await screen.findByText(/Pausa retirada/)
  expect(request.mock.calls[1][0]).toBe('/api/bots/ai/one/reviews/paused-one/resume')
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({ updated_at: row.updated_at })
  expect(screen.queryByText(row.contact_name)).toBeNull()
  expect(count).toHaveBeenLastCalledWith(1)
})

it('rejects late reads across bot switches and refuses resume after a conflict until refreshed', async () => {
  let finish!: (response: unknown) => void
  request.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    .mockResolvedValueOnce(reviews(row)).mockResolvedValueOnce({ success: false, status: 409 }).mockResolvedValueOnce(reviews())
  const view = render(<BotAIInbox botId="one" />)
  view.rerender(<BotAIInbox botId="two" />)
  await screen.findByText('Prueba')
  await act(async () => { finish(reviews(blocked)) })
  expect(screen.queryByText(blocked.contact_name)).toBeNull()
  expect(request.mock.calls[0][1].signal.aborted).toBe(true)
  click('Reanudar bot para Prueba')
  click('Reanudar bot')
  await screen.findByText(/La conversación cambió/)
  expect(screen.getByRole('button', { name: 'Reanudar bot para Prueba' })).toBeDisabled()
  click('Reintentar')
  await screen.findByText('Todo al día')
})

it('warns that pausing affects every bot, keeps the key and requires separate activation after reconnecting', async () => {
  request.mockResolvedValueOnce(provider(active))
    .mockResolvedValueOnce(provider({ ...active, enabled: false, revision: 2 }))
    .mockResolvedValueOnce(provider({ ...active, revision: 3 }))
  render(<BotAIConnection />)
  await screen.findByText('Conectada')
  click('Desactivar')
  expect(screen.getByRole('dialog')).toHaveTextContent('Se cancelarán los seguimientos y confirmaciones pendientes')
  click('Desactivar conexión')
  await screen.findByText('Desactivada')
  expect(JSON.parse(request.mock.calls[1][1].body)).toEqual({ account_id: active.account_id, enabled: false, revision: 1 })
  click('Reactivar')
  click('Verificar y reactivar')
  await screen.findByText(/Activa cada bot/)
  expect(JSON.parse(request.mock.calls[2][1].body)).toEqual({ account_id: active.account_id, enabled: true, revision: 2 })
})

it('falls back to a valid page when the last paused conversation has been resumed elsewhere', async () => {
  const firstPage = Array.from({ length: 50 }, (_, i) => ({ ...row, id: 'review-' + i, contact_name: 'Caso ' + i }))
  request.mockResolvedValueOnce(success({ total: 51, has_more: true, reviews: firstPage }))
    .mockResolvedValueOnce(success({ total: 50, has_more: false, reviews: [] }))
    .mockResolvedValueOnce(reviews(...firstPage))
  render(<BotAIInbox botId="a" />)
  await screen.findByText('Caso 0')
  click('Siguiente')
  await waitFor(() => expect(request).toHaveBeenCalledTimes(3))
  expect(request.mock.calls.map(([url]) => url)).toEqual([
    '/api/bots/ai/a/reviews?offset=0', '/api/bots/ai/a/reviews?offset=50', '/api/bots/ai/a/reviews?offset=0',
  ])
  expect(screen.getByText('Caso 49')).toBeInTheDocument()
  expect(screen.queryByText('Todo al día')).toBeNull()
})
