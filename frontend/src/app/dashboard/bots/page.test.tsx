import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { base, newBot, type BotConfig, type StudioData } from '@/components/bots/studio'
import BotsPage from './page'

const { request } = vi.hoisted(() => ({ request: vi.fn() }))
vi.mock('@/lib/api', () => ({ apiGet: request, api: request, apiPost: request, apiPut: request }))
vi.mock('@/components/responsive/useContainerWidth', () => ({ useContainerWidth: () => ({ width: 1280, ref: null }) }))

let data: StudioData
let bot: BotConfig
const ok = (data: object) => ({ success: true, status: 200, data: { success: true, ...data } })
const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const writes = () => request.mock.calls.filter(([,opts]) => opts?.body)
beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () { this.open = true }
  HTMLDialogElement.prototype.close = function () { this.open = false }
  bot = { ...newBot('account'), id: 'saved', updated_at: 'one', device_id: 'a', device_ids: ['a'] }
  data = {
    account_id: 'account', bots: [bot],
    lines: ['a','b','c'].map((id, i) => ({ id, name: 'Línea ' + id, provider: 'whatsapp_web', ready: true, phone: '', bot_id: ['saved','','different'][i] })),
  }
  request.mockReset().mockImplementation(async (url, opts) => {
    const payload = opts?.body && JSON.parse(opts.body)
    if (url === base + '-provider') return ok({ provider: {
      account_id: data.account_id, configured: true, enabled: true, can_manage: true,
      encryption_ready: true, credential_error: false, model: 'gpt-4.1-mini', monthly_token_limit: 10000, used_tokens: 500, revision: 1,
    } })
    if (url.includes('/reviews?')) return ok({ reviews: [], has_more: false, total: 0 })
    if (url.includes('/events?')) return ok({ events: [
      { id: 'internal', name: 'Reunión interna', enabled: false, status: 'active' },
      { id: 'public', name: 'Fotografía', enabled: true, status: 'active', registration_open: true },
    ] })
    if (url.endsWith('/simulate')) return ok({ action: 'ignore', reply: '', detail: 'Sin respuesta automática.' })
    if (payload) return ok({ bot: { ...bot, ...payload, updated_at: 'two' } })
    return ok(data)
  })
})
afterEach(cleanup)
it('saves a draft with exclusive Web lines and requires a separate confirmation for activation', async () => {
  render(<BotsPage />)
  await screen.findByRole('button', { name: 'Activar bot' })
  click('Elegir líneas de WhatsApp Web')
  expect(screen.getByRole('checkbox', { name: /Línea c/ })).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox', { name: /Línea b/ }))
  click('Guardar cambios')
  await screen.findByText('Cambios guardados')
  expect(JSON.parse(writes()[0][1].body)).toMatchObject({ enabled: false, device_ids: ['a','b'] })
  click('Activar bot')
  const dialog = screen.getByRole('dialog')
  expect(dialog).toHaveTextContent('Línea a, Línea b')
  expect(writes()).toHaveLength(1)
  fireEvent.click(within(dialog).getByRole('button', { name: 'Activar bot' }))
  await screen.findByRole('button', { name: 'Pausar bot' })
  expect(writes()[1][0]).toBe(base + '/saved/state')
  expect(JSON.parse(writes()[1][1].body)).toEqual({ updated_at: 'two', enabled: true })
})
it('keeps private events unavailable and separates offering from registration', async () => {
  render(<BotsPage />)
  await screen.findByText('Nombre del bot')
  click('Eventos')
  expect(await screen.findByRole('button', { name: 'Vincular Reunión interna' })).toBeDisabled()
  click('Vincular Fotografía')
  const box = screen.getByLabelText('También inscribir con confirmación')
  expect(box).not.toBeChecked()
  fireEvent.click(box)
  click('Guardar cambios')
  await screen.findByText('Cambios guardados')
  expect(JSON.parse(writes()[0][1].body).events).toEqual([{ event_id: 'public', can_register: true }])
})
it('tests out-of-scope topics without a state change or WhatsApp delivery', async () => {
  render(<BotsPage />)
  const input = await screen.findByLabelText('Mensaje de prueba')
  fireEvent.change(input, { target: { value: '¿Cómo está el tiempo?' } })
  click('Enviar al simulador')
  await screen.findByText('Sin respuesta automática.')
  expect(writes().map(([u]) => u)).toEqual([base + '/saved/simulate'])
})
it('duplicates knowledge and personality but leaves live channels, reminders and activation behind', async () => {
  bot.enabled = true
  bot.knowledge_ids = ['article']
  bot.followup_minutes = 240
  render(<BotsPage />)
  await screen.findByRole('button', { name: 'Duplicar bot' })
  click('Duplicar bot')
  expect(screen.getByLabelText('Nombre del bot')).toHaveValue('Atención de eventos · Copia')
  click('Guardar bot')
  await waitFor(() => expect(writes()).toHaveLength(1))
  expect(JSON.parse(writes()[0][1].body)).toMatchObject({ device_ids: [], knowledge_ids: ['article'], followup_minutes: 0, enabled: false })
})
