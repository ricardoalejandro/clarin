import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DesignChat } from './DesignChat'
import { blankProfile, type Profile, type Snapshot } from './botStudio'
import type { Result } from './useBotWorkspace'

afterEach(cleanup)

const snapshot: Snapshot = {
  account_id: 'account', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 50,
  state: { key_revision: 1, configured: true, requests: 0, trials: 0, lines: [], bots: [] },
}
const question = 'Ayúdame con un bot'
const proposed = { ...blankProfile, name: 'Leo', knowledge: 'Abierto de 9 a 16 h' }
const response = (profile: Profile) => ({ result: { proposal: { profile, message: '¿Quieres ajustar algo?' } } })

function setup(profile = blankProfile, account = snapshot) {
  const onAsk = vi.fn<() => Promise<Result>>()
  const onPending = vi.fn()
  const onApply = vi.fn()
  const onKey = vi.fn()
  const ui = (current: Profile) => <DesignChat profile={current} snapshot={account} visible busy={false} sending={false}
    stale={false} onAsk={onAsk} onPending={onPending} onKey={onKey} onApply={onApply} />
  const view = render(ui(profile))
  const input = screen.getByLabelText('Instrucciones para configurar el asistente')
  const submit = screen.getByLabelText('Enviar instrucciones a OpenAI')
  fireEvent.change(input, { target: { value: question } })
  return { input, submit, onApply, onAsk, onPending, onKey, update: (newProfile: Profile) => view.rerender(ui(newProfile)) }
}

describe('Asistente de configuración', () => {
  it('permite empezar sin nombre, revisar, aplicar y deshacer sin publicar', async () => {
    const { input, onApply, onAsk, onPending, update } = setup()
    onAsk.mockResolvedValueOnce(response(proposed))
    fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })
    expect(onAsk).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter' })
    const apply = await screen.findByText('Aplicar al borrador')
    expect(onAsk).toHaveBeenCalledWith(blankProfile, question, [])
    expect(onPending).toHaveBeenLastCalledWith(true)
    expect(onApply).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('Revisar 2 cambios'))
    expect(screen.getByText(proposed.knowledge)).toBeVisible()
    fireEvent.click(apply)
    expect(onApply).toHaveBeenCalledWith(proposed)
    update(proposed)
    expect(onPending).toHaveBeenLastCalledWith(false)
    fireEvent.click(screen.getByText('Deshacer'))
    expect(onApply).toHaveBeenLastCalledWith(blankProfile)
    expect(screen.queryByText('Aplicar al borrador')).toBeNull()
  })
  it('acepta una pregunta aclaratoria sin modificar el borrador', async () => {
    const { submit, onApply, onAsk } = setup()
    onAsk.mockResolvedValueOnce(response(blankProfile))
    fireEvent.click(submit)
    expect(await screen.findByText('¿Quieres ajustar algo?')).toBeVisible()
    expect(screen.queryByText('Aplicar al borrador')).toBeNull()
    expect(onApply).not.toHaveBeenCalled()
  })
  it.each([{ model: 'gpt-6.2-sol' }, { name: '' }, { knowledge: '' }, { device: 'qr' }, { tone: 'unavailable' }])(
    'rechaza cambios de modelo, borrados y campos no admitidos (%o)', async patch => {
      const { input, submit, onApply, onAsk } = setup(proposed)
      onAsk.mockResolvedValueOnce(response({ ...proposed, ...patch } as Profile))
      fireEvent.click(submit)
      expect(await screen.findByRole('alert')).toBeVisible()
      expect(input).toHaveValue(question)
      expect(screen.queryByText('Aplicar al borrador')).toBeNull()
      expect(onApply).not.toHaveBeenCalled()
    })
  it('sin clave conserva lo escrito y ofrece conectar la cuenta', () => {
    const { input, submit, onAsk, onKey } = setup(blankProfile, { ...snapshot, state: { ...snapshot.state, configured: false } })
    expect(submit).toBeDisabled()
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(onAsk).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('Conectar'))
    expect(onKey).toHaveBeenCalledOnce()
    expect(input).toHaveValue(question)
  })
  it('aplica el cupo de pruebas privadas también al configurador', () => {
    const { submit, onAsk } = setup(blankProfile, { ...snapshot, state: { ...snapshot.state, trials: 50 } })
    fireEvent.click(submit)
    expect(onAsk).not.toHaveBeenCalled()
    expect(screen.getByText(/Se agotó el cupo/)).toBeVisible()
  })
})
