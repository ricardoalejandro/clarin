import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TrialChat } from './TrialChat'
import { blankProfile, starterProfiles, type Assistant, type Snapshot } from './botStudio'
import type { Result } from './useBotWorkspace'

afterEach(cleanup)

function trial(local: boolean, tested = false) {
  const bot: Assistant = {
    id: 'bot', revision: 2, tested, publication: null,
    profile: { ...blankProfile, ...starterProfiles[0].profile, name: 'Luna', knowledge: '9 a 18' },
    usage: { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null },
  }
  const snapshot: Snapshot = {
    account_id: 'account', model: 'gpt-4.1-mini', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 50,
    state: { key_revision: 1, configured: true, requests: 0, trials: 0, lines: [], bots: [bot] },
  }
  const ask = vi.fn<() => Promise<Result>>()
    .mockResolvedValueOnce({ result: { local, reply: { handoff: true, text: '' } } })
    .mockResolvedValueOnce({ result: { local: false, reply: { handoff: false, text: 'De 9 a 18.' } } })
  render(<TrialChat bot={bot} profile={bot.profile} snapshot={snapshot} dirty={false} busy={false}
    sending={false} visible stale={false} onKey={vi.fn()} onAsk={ask} onChannel={vi.fn()} />)
  fireEvent.click(screen.getByRole('button', { name: 'Quiero hablar con un asesor' }))
  const submit = screen.getByRole('button', { name: 'Enviar prueba a OpenAI' })
  fireEvent.click(submit)
  return { ask, submit }
}

describe('Derivación en la prueba privada', () => {
  it('explica el resultado local y deja que el usuario confirme la primera consulta a OpenAI', async () => {
    const { ask, submit } = trial(true)
    expect(await screen.findByText(/sin consultar a OpenAI ni consumir saldo/)).toBeInTheDocument()
    expect(screen.getByText(/Para activar esta versión/)).toBeInTheDocument()
    expect(screen.queryByText(/Versión probada/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Usar ejemplo de horarios' }))
    expect(screen.getByRole('textbox', { name: 'Pregunta de prueba' })).toHaveValue('¿En qué horario atienden?')
    expect(ask).toHaveBeenCalledTimes(1)
    fireEvent.click(submit)
    expect(await screen.findByText('De 9 a 18.')).toBeInTheDocument()
    expect(ask).toHaveBeenLastCalledWith('¿En qué horario atienden?', [])
    expect(screen.queryByText(/Para activar esta versión/)).not.toBeInTheDocument()
  })

  it('no describe una derivación del modelo como gratuita', async () => {
    trial(false)
    expect(await screen.findByText(/quedaría pendiente/)).toBeInTheDocument()
    expect(screen.queryByText(/sin consultar a OpenAI/)).not.toBeInTheDocument()
    expect(screen.queryByText(/Usar ejemplo de horarios/)).not.toBeInTheDocument()
  })

  it('conserva el acceso al canal si la versión ya estaba probada', async () => {
    trial(true, true)
    expect(await screen.findByText(/sin consultar a OpenAI/)).toBeInTheDocument()
    expect(screen.queryByText(/Para activar esta versión/)).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Versión probada/ })).toBeEnabled()
  })
})
