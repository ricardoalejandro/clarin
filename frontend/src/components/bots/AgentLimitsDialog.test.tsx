import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AgentLimitsDialog } from './AgentLimitsDialog'
import { blankProfile, type Assistant, type Snapshot } from './botStudio'

afterEach(cleanup)
const limits = { revision: 7, account_daily: 1000, private_daily: 1000, account_minute: 20, private_minute: 5, chat_ten_minutes: 8 }
const bot: Assistant = {
  id: 'luna', revision: 5, tested: true, profile: { ...blankProfile, name: 'Luna' },
  publication: { id: 'publicada', revision: 3, active: false, audience: 'all', daily_limit: 50, pilot_phones: [],
    activated_at: '', device_id: 'qr', name: 'Línea', phone: '51900000001', provider: 'whatsapp_web', ready: true },
  usage: { requests: 4, sent: 3, handoffs: 1, incidents: 0, last_state: 'sent', last_at: null },
}
const snapshot: Snapshot = {
  account_id: 'a', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, limits, max_bots: 20, trial_limit: 1000,
  state: { key_revision: 1, configured: true, requests: 8, trials: 4, lines: [], bots: [bot] },
}
const props = () => ({
  snapshot, limits, bot, agentLimit: '50', busy: false, stale: false, suspended: false, error: '',
  onClose: vi.fn(), onSave: vi.fn(), onPending: vi.fn(), onReload: vi.fn(async () => snapshot),
})
const button = (name: string | RegExp) => screen.getByRole('button', { name })
const field = (name: string) => screen.getByRole('spinbutton', { name })
const fill = (name: string, value: string) => fireEvent.change(field(name), { target: { value } })

describe('Límites de consultas', () => {
  it('permite subir cuenta y agente juntos sin reactivar ni publicar el borrador', () => {
    const view = props()
    render(<AgentLimitsDialog {...view} agentLimit="5000" />)
    expect(screen.getByText(/Seguirá en pausa/)).toBeInTheDocument()
    expect(field('Agente por día')).toHaveValue(5000)
    expect(button('Guardar límites')).toBeDisabled()
    fireEvent.click(button(/Igualar al agente/))
    expect(field('Cuenta por día')).toHaveValue(5000)
    expect(field('Privadas por día')).toHaveValue(1000)
    fireEvent.click(button('Guardar límites'))
    expect(view.onSave).toHaveBeenCalledWith({ ...limits, confirmed: true, account_daily: 5000,
      agent: { bot_id: 'luna', publication_id: 'publicada', previous_daily_limit: 50, daily_limit: 5000 } })
  })
  it('avisa de otros agentes y conserva el consumo del día cuando se reduce el total', () => {
    const view = props()
    render(<AgentLimitsDialog {...view} bot={undefined} />)
    expect(screen.queryByRole('spinbutton', { name: 'Agente por día' })).toBeNull()
    fill('Cuenta por día', '8')
    expect(screen.getByText(/Otro agente tiene/)).toBeInTheDocument()
    expect(screen.getByText(/agotó el cupo de hoy para toda la cuenta/)).toBeInTheDocument()
    expect(button('Guardar límites')).toBeDisabled()
    fill('Privadas por día', '7')
    fireEvent.click(button('Guardar límites'))
    expect(view.onSave).toHaveBeenCalledWith({ ...limits, confirmed: true, account_daily: 8, private_daily: 7 })
  })
  it('no escribe al descartar ni oculta una frecuencia inválida', () => {
    const view = props()
    render(<AgentLimitsDialog {...view} />)
    expect(button('Guardar límites')).toBeDisabled()
    fireEvent.click(button('Frecuencia de consultas'))
    fill('Privadas por minuto', '21')
    expect(field('Privadas por minuto')).toHaveAttribute('aria-invalid', 'true')
    fireEvent.click(button('Frecuencia de consultas'))
    expect(screen.getByRole('alert')).toHaveTextContent('Revisa la frecuencia')
    expect(button('Guardar límites')).toBeDisabled()
    fireEvent.keyDown(document, { key: 'Escape' })
    fireEvent.click(button('Seguir editando'))
    fireEvent.click(button('Frecuencia de consultas'))
    expect(field('Privadas por minuto')).toHaveValue(21)
    fill('Cuenta por minuto', '21')
    expect(button('Guardar límites')).toBeEnabled()
    fireEvent.click(button('Cancelar'))
    fireEvent.click(button('Descartar cambios'))
    expect(view.onClose).toHaveBeenCalledOnce()
    expect(view.onSave).not.toHaveBeenCalled()
  })
})
