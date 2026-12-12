import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import BotUsage, { usageThreshold } from './BotUsage'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/lib/api', () => ({ api: request }))

const bot = {
  bot_id: 'mybot', name: 'Recepción', monthly_token_limit: 50000, used_tokens: 48000, used_input_tokens: 35000,
  used_output_tokens: 12000, estimated_usd: 0.0332, unconfirmed_tokens: 1000,
}
const account = {
  account_id: 'account', can_manage: true, configured: true, enabled: true, encryption_ready: true, model: 'gpt-4.1-mini',
  revision: 6, used_tokens: 80000, used_input_tokens: 65000, used_output_tokens: 14000, unconfirmed_tokens: 1000,
  estimated_usd: 0.0484, monthly_token_limit: 100000, monthly_bot_token_limit: 65000, daily_contact_token_limit: 30000,
  input_usd_per_million: 0.4, output_usd_per_million: 1.6, contacts_at_daily_limit: 2, contacts_near_daily_limit: 4,
  usage_by_bot: [bot],
}
const provider = (patch: Partial<typeof account> = {}) => ({
  success: true, status: 200, data: { success: true, provider: { ...account, ...patch } },
})
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const change = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } })
const sent = (n = 1) => JSON.parse(request.mock.calls[n][1].body)

beforeEach(() => {
  request.mockReset()
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
})
afterEach(cleanup)

it('calculates thresholds from actual usage before rounding and respects overrides', async () => {
  expect([49999, 50000, 79999, 80000, 94999, 95000, 99999, 100000, 120000]
    .map(tokens => usageThreshold(tokens, 100000))).toEqual([0, 50, 50, 80, 80, 95, 95, 100, 100])
  request.mockResolvedValueOnce(provider())
  render(<BotUsage botId="mybot" />)
  await screen.findByText('Se usó al menos el 80 % del límite.')
  expect(screen.getByText(/Se usó al menos el 95 %/)).toBeVisible()
  expect(screen.getByRole('progressbar', { name: 'Consumo de Recepción' })).toHaveAttribute('aria-valuemax', '50000')
  expect(screen.getByText(/4 entre el 80 % y el límite · 2/)).toBeVisible()
  expect(screen.getByText('USD 0.0484')).toBeVisible()
  expect(screen.getAllByText(/Pendientes de confirmar/)).toHaveLength(2)
})

it('validates and updates monthly and daily limits without resubmitting secrets, model or enablement', async () => {
  const onChange = vi.fn()
  const limits = { monthly_token_limit: 200000, monthly_bot_token_limit: 90000, daily_contact_token_limit: 40000 }
  request.mockResolvedValueOnce(provider()).mockResolvedValueOnce(provider({ ...limits, revision: 7 }))
  render(<BotUsage onChange={onChange} />)
  await screen.findByText('Editar límites')
  click('Editar límites')
  change('Tokens al día por contacto', '9999')
  expect(screen.getByRole('button', { name: 'Guardar límites' })).toBeDisabled()
  change('Tokens al día por contacto', '40000')
  change('Tokens al mes para toda la cuenta', '80000')
  expect(screen.getByRole('alert')).toHaveTextContent('dejarán de responder')
  change('Tokens al mes para toda la cuenta', '200000')
  change('Tokens al mes por bot sin límite personalizado', '90000')
  click('Guardar límites')
  await screen.findByText('Límites actualizados.')
  expect(request.mock.calls[1][0]).toBe('/api/bots/ai-provider')
  expect(request.mock.calls[1][1].method).toBe('PUT')
  expect(sent()).toEqual({ ...limits, account_id: 'account', revision: 6 })
  expect(onChange).toHaveBeenCalledOnce()
})

it('restores the default with a zero override and sends only this bot on subsequent updates', async () => {
  request.mockResolvedValueOnce(provider()).mockResolvedValueOnce(provider({
    revision: 7, usage_by_bot: [{ ...bot, monthly_token_limit: 0 }],
  })).mockResolvedValueOnce(provider({ revision: 8, usage_by_bot: [{ ...bot, monthly_token_limit: 55000 }] }))
  render(<BotUsage botId="mybot" />)
  await screen.findByText('Límite personalizado')
  click('Ajustar límite de Recepción')
  fireEvent.click(screen.getByLabelText(/Usar el límite predeterminado/))
  click('Guardar límites')
  await screen.findByText('Límite predeterminado')
  expect(sent()).toEqual({ account_id: 'account', revision: 6, bot_limits: { mybot: 0 } })
  expect(screen.getByRole('progressbar', { name: 'Consumo de Recepción' })).toHaveAttribute('aria-valuemax', '65000')
  click('Ajustar límite de Recepción')
  fireEvent.click(screen.getByLabelText(/Usar el límite predeterminado/))
  change('Tokens al mes', '55000')
  click('Guardar límites')
  await screen.findByText('Límite personalizado')
  expect(sent(2)).toEqual({ account_id: 'account', revision: 7, bot_limits: { mybot: 55000 } })
})

it('supports custom prices, comma decimals and zero, then reloads on stale revisions', async () => {
  request.mockResolvedValueOnce(provider()).mockResolvedValueOnce({ status: 409, success: false }).mockResolvedValueOnce(provider({ can_manage: false }))
  render(<BotUsage botId="mybot" />)
  await screen.findByText('Editar tarifas')
  click('Editar tarifas')
  change('Entrada (USD)', '1,2345678')
  expect(screen.getByRole('button', { name: 'Guardar tarifas' })).toBeDisabled()
  change('Entrada (USD)', '1,234567')
  change('Salida (USD)', '0')
  click('Guardar tarifas')
  await screen.findByText(/Los datos cambiaron/)
  expect(sent()).toEqual({ account_id: 'account', revision: 6, input_usd_per_million: 1.234567, output_usd_per_million: 0 })
  click('Recargar consumo')
  await screen.findByText(/Solo un administrador/)
  expect(screen.queryByRole('button', { name: /Editar|Ajustar/ })).not.toBeInTheDocument()
})

it('rejects a response for another account instead of showing it as saved', async () => {
  const onChange = vi.fn()
  request.mockResolvedValueOnce(provider()).mockResolvedValueOnce(provider({ account_id: 'other', model: 'another model' }))
  render(<BotUsage onChange={onChange} />)
  await screen.findByText('Editar tarifas')
  click('Editar tarifas')
  change('Salida (USD)', '3.01')
  click('Guardar tarifas')
  await screen.findByText(/Los datos cambiaron/)
  expect(screen.queryByText(/another model/)).not.toBeInTheDocument()
  expect(onChange).not.toHaveBeenCalled()
})

it('surfaces alerts even if the bot list is collapsed', async () => {
  request.mockResolvedValueOnce(provider())
  render(<BotUsage />)
  const alert = await screen.findByText('1 alerta')
  expect(alert.closest('details')?.open).toBe(false)
  fireEvent.click(alert)
  expect(alert.closest('details')?.open).toBe(true)
  expect(screen.getByText('Recepción')).toBeVisible()
})
