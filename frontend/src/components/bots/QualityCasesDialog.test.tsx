import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { QualityCasesDialog } from './QualityCasesDialog'
import { TrialChat } from './TrialChat'
import { blankProfile, starterProfiles, type Assistant, type Snapshot } from './botStudio'
import { caseListValid, compareCase, expectations, invalidCase, isOutcome, type QualityCase } from './trialQuality'
import type { Result } from './useBotWorkspace'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
const request = vi.mocked(api)
const saved: QualityCase = { id: 'q1', question: '¿Necesito un asesor para inscribirme?', expected: 'answer' }
const props = {
  account: 'a', user: 'u', bot: 'luna', agentName: 'Luna', runBlocked: '',
  onAccessFailure: vi.fn(() => false), onClose: vi.fn(), onRun: vi.fn<() => Promise<Result | undefined>>(),
}
const response = (cases: QualityCase[] = [], bot = 'luna') => ({
  success: true, status: 200,
  data: { success: true, account_id: 'a', bot_id: bot, cases, limit: 30 },
})
const btn = (name: string) => screen.getByRole('button', { name })
const click = (name: string) => fireEvent.click(btn(name))
const field = () => screen.getByRole('textbox', { name: 'Pregunta del cliente' })
const message = (text = 'Atendemos en la planta baja.'): Result => ({
  result: { outcome: 'answer', reply: { text, handoff: false } },
})

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.clearAllMocks()
  request.mockReset()
  props.onRun.mockReset()
  props.onAccessFailure.mockReset()
})

describe('Interpretación en la prueba privada', () => {
  it('solo reconoce tipos conocidos y una respuesta coherente', () => {
    for (const value of [...expectations, 'opt_out', 'accepted', 'declined']) expect(isOutcome(value)).toBe(true)
    for (const value of [false, undefined, {}, 'constructor', 'toString', 'unknown']) expect(isOutcome(value)).toBe(false)
    expect(compareCase('answer', message().result)?.matches).toBe(true)
    expect(compareCase('offer', message().result)?.matches).toBe(false)
    expect(compareCase('answer', { reply: message().result.reply })).toBeUndefined()
    expect(compareCase('image', { ...message().result, outcome: 'image' })).toBeUndefined()
    expect(compareCase('image', { outcome: 'image', reply: { text: 'Horario', image_id: 'img', handoff: false } })?.matches).toBe(true)
    expect(compareCase('answer', message('').result)).toBeUndefined()
  })

  it('comprueba propietario, capacidad y contenido antes de aceptar la lista', () => {
    const valid = response([saved]).data
    expect(caseListValid(valid, 'a', 'luna')).toBe(true)
    expect(caseListValid(valid, 'b', 'luna')).toBe(false)
    expect(caseListValid(valid, 'a', 'sol')).toBe(false)
    for (const patch of [
      { cases: [saved, saved] }, { cases: [{ ...saved, id: '../other' }] }, { limit: 31 },
      { success: false }, { cases: [{ ...saved, question: ' ' }] },
    ]) expect(caseListValid({ ...valid, ...patch }, 'a', 'luna')).toBe(false)
    expect(invalidCase('¿NECESITO  un Asesor\npara inscribirme?', valid)).toMatch(/Ya guardaste/)
    expect(invalidCase('😀'.repeat(600), valid)).toBe('')
    expect(invalidCase('😀'.repeat(601), valid)).toMatch(/600/)
    expect(invalidCase('Otra', { ...valid, limit: 1 })).toMatch(/límite/)
  })

  it('guarda solo una pregunta editable y compara por separado, sin tocar el borrador ni la confirmación pendiente', async () => {
    const bot: Assistant = {
      id: 'luna', revision: 2, tested: false, publication: null,
      profile: { ...blankProfile, ...starterProfiles[0].profile, name: 'Luna', knowledge: 'Atendemos por aquí.' },
      usage: { requests: 0, sent: 0, handoffs: 0, incidents: 0, last_state: '', last_at: null },
    }
    const snapshot: Snapshot = {
      account_id: 'a', model: 'gpt-6-luna', encryption_ready: true, account_limit: 1000, max_bots: 20, trial_limit: 50,
      state: { configured: true, key_revision: 1, requests: 0, trials: 0, lines: [], bots: [bot] },
    }
    const ask = vi.fn<() => Promise<Result>>()
      .mockResolvedValueOnce({ result: {
        outcome: 'offer', reply: { text: '¿Quieres hablar con el equipo?', handoff: false, awaiting_confirmation: true },
        knowledge_version: 'agenda', confirmation_token: 'synthetic',
      } })
      .mockResolvedValueOnce(message('Puedes inscribirte por aquí.'))
      .mockResolvedValueOnce({ result: { outcome: 'accepted', reply: { handoff: true, text: 'Te responderán aquí.' } } })
    request.mockResolvedValueOnce(response()).mockResolvedValueOnce(response([saved]))
    render(<TrialChat bot={bot} account="a" user="u" profile={bot.profile} snapshot={snapshot} dirty={false}
      busy={false} sending={false} visible stale={false} onKey={vi.fn()} onAsk={ask} onAccessFailure={props.onAccessFailure} />)
    const chat = screen.getByRole('textbox', { name: 'Pregunta de prueba' })
    fireEvent.change(chat, { target: { value: '¿Hace falta un asesor?' } })
    click('Enviar prueba a OpenAI')
    await screen.findByText('Ofrece atención humana')
    expect(request).not.toHaveBeenCalled()
    fireEvent.change(chat, { target: { value: 'Sí, por favor' } })
    const opener = btn('Guardar caso')
    opener.focus()
    click('Guardar caso')
    const form = await screen.findByRole('dialog', { name: 'Nuevo caso' })
    expect(field()).toHaveValue('¿Hace falta un asesor?')
    const save = within(form).getByRole('button', { name: 'Guardar caso' })
    expect(save).toBeDisabled()
    fireEvent.change(field(), { target: { value: ' ' + saved.question + '  ' } })
    fireEvent.click(screen.getByRole('radio', { name: 'Responde la consulta' }))
    await waitFor(() => expect(save).toBeEnabled())
    fireEvent.click(save)
    await screen.findByText('Caso guardado.')
    expect(ask).toHaveBeenCalledTimes(1)
    expect(request.mock.calls[1][0]).toBe('/api/ai-bots/luna/quality-cases')
    expect(request.mock.calls[1][1]).toMatchObject({
      method: 'POST', cache: 'no-store', verifyAccess: true,
      headers: { 'X-Requested-With': 'Clarin-Bots-a-u' },
    })
    expect(JSON.parse(String(request.mock.calls[1][1]?.body))).toEqual({ question: saved.question, expected: 'answer' })
    click('Probar caso 1')
    await screen.findByText(/Coincide el tipo/)
    expect(ask).toHaveBeenLastCalledWith(saved.question, [], { quality_case: true })
    click('Cerrar Casos de prueba')
    expect(opener).toHaveFocus()
    expect(chat).toHaveValue('Sí, por favor')
    expect(screen.queryByText('Puedes inscribirte por aquí.')).toBeNull()
    click('Enviar prueba a OpenAI')
    await screen.findByText('Te responderán aquí.')
    expect(ask).toHaveBeenLastCalledWith('Sí, por favor', [], {
      awaiting_confirmation: true, knowledge_version: 'agenda', confirmation_token: 'synthetic',
    })
  })
})

describe('Casos de prueba por agente', () => {
  it('añade una pregunta nueva y permite cancelar una salida o una eliminación antes de confirmar', async () => {
    request.mockResolvedValueOnce(response()).mockResolvedValueOnce(response([saved])).mockResolvedValueOnce(response())
    render(<QualityCasesDialog {...props} />)
    await screen.findByText('0 de 30')
    click('Nuevo caso')
    fireEvent.change(field(), { target: { value: saved.question } })
    fireEvent.keyDown(document, { key: 'Escape' })
    await screen.findByText('¿Descartar el caso?')
    click('Seguir editando')
    expect(field()).toHaveValue(saved.question)
    fireEvent.click(screen.getByRole('radio', { name: 'Responde la consulta' }))
    click('Guardar caso')
    await screen.findByText('1 de 30')
    click('Eliminar caso 1')
    click('Cancelar')
    expect(request).toHaveBeenCalledTimes(2)
    click('Eliminar caso 1')
    click('Eliminar caso')
    expect(await screen.findByText('Caso eliminado.')).toBeVisible()
    expect(screen.getByText('0 de 30')).toBeVisible()
    expect(request.mock.calls[2][0]).toBe('/api/ai-bots/luna/quality-cases/q1')
    expect(request.mock.calls[2][1]?.method).toBe('DELETE')
    expect(request.mock.calls[2][1]?.body).toBeUndefined()
    expect(props.onRun).not.toHaveBeenCalled()
  })

  it('rechaza una lista de otra cuenta y también descarta un resultado tardío al cambiar de agente', async () => {
    let resolve!: (value: ReturnType<typeof response>) => void
    request.mockReturnValueOnce(new Promise(r => { resolve = r }))
      .mockResolvedValueOnce(response([saved]))
      .mockResolvedValueOnce(response([], 'nora'))
    const { rerender } = render(<QualityCasesDialog {...props} />)
    rerender(<QualityCasesDialog {...props} bot="nora" />)
    await screen.findByText(/No pudimos cargar/)
    expect(request.mock.calls[0][1]?.signal?.aborted).toBe(true)
    click('Actualizar lista')
    await screen.findByText('0 de 30')
    await act(async () => resolve(response([saved])))
    expect(screen.queryByText(saved.question)).toBeNull()
    expect(screen.getByText('0 de 30')).toBeVisible()
  })

  it('al recuperar el acceso carga la lista sin repetir el guardado y conserva la edición en memoria', async () => {
    const interrupted = { success: false, status: 503, accessInterrupted: true }
    request.mockResolvedValueOnce(response()).mockResolvedValueOnce(interrupted).mockResolvedValueOnce(response())
    props.onAccessFailure.mockReturnValueOnce(false).mockReturnValueOnce(true)
    const { rerender } = render(<QualityCasesDialog {...props} />)
    await screen.findByText('0 de 30')
    click('Nuevo caso')
    fireEvent.change(field(), { target: { value: saved.question } })
    fireEvent.click(screen.getByRole('radio', { name: 'Responde la consulta' }))
    click('Guardar caso')
    await waitFor(() => expect(props.onAccessFailure).toHaveBeenCalledWith(interrupted, { action: 'cases' }))
    rerender(<QualityCasesDialog {...props} suspended />)
    expect(screen.queryByRole('dialog')).toBeNull()
    rerender(<QualityCasesDialog {...props} />)
    await waitFor(() => expect(btn('Guardar caso')).toBeEnabled())
    expect(field()).toHaveValue(saved.question)
    expect(request.mock.calls.map(call => call[1]?.method || 'GET')).toEqual(['GET', 'POST', 'GET'])
  })

  it('actualiza un conflicto una sola vez y no anuncia éxito ante una respuesta que conservó el caso eliminado', async () => {
    request.mockResolvedValueOnce(response()).mockResolvedValueOnce({ success: false, status: 409 })
      .mockResolvedValueOnce(response([saved])).mockResolvedValueOnce(response([saved]))
    render(<QualityCasesDialog {...props} seed={{ question: saved.question, observed: 'offer' }} />)
    await waitFor(() => expect(screen.queryByText(/Cargando casos/)).toBeNull())
    fireEvent.click(screen.getByRole('radio', { name: 'Responde la consulta' }))
    click('Guardar caso')
    await screen.findByText(/La lista cambió/)
    expect(screen.getByText('Ya guardaste esta pregunta.')).toBeVisible()
    expect(btn('Guardar caso')).toBeDisabled()
    click('Cancelar')
    click('Descartar')
    click('Eliminar caso 1')
    click('Eliminar caso')
    await screen.findByText(/No pudimos confirmar el cambio/)
    expect(screen.queryByText('Caso eliminado.')).toBeNull()
    expect(request.mock.calls.map(call => call[1]?.method || 'GET')).toEqual(['GET', 'POST', 'GET', 'DELETE'])
  })

  it('señala una diferencia, evita duplicar la prueba y no repite un error de OpenAI automáticamente', async () => {
    request.mockResolvedValueOnce(response([saved]))
    let resolve!: (value: Result) => void
    props.onRun.mockReturnValueOnce(new Promise(r => { resolve = r }))
      .mockResolvedValueOnce({ result: {}, trialError: 'Se alcanzó el límite de pruebas.' })
    render(<QualityCasesDialog {...props} />)
    await screen.findByText('1 de 30')
    click('Probar caso 1')
    expect(btn('Probar caso 1')).toBeDisabled()
    click('Probar caso 1')
    expect(props.onRun).toHaveBeenCalledTimes(1)
    await act(async () => resolve({ result: { outcome: 'clarify', reply: { handoff: false, text: '¿A cuál charla te refieres?' } } }))
    expect(screen.getByText(/Resultado distinto/)).toHaveTextContent('Pide una aclaración')
    expect(screen.getByText('¿A cuál charla te refieres?')).toBeVisible()
    click('Probar caso 1')
    expect(await screen.findByRole('alert')).toHaveTextContent(/límite de pruebas/)
    expect(screen.queryByText('¿A cuál charla te refieres?')).toBeNull()
    expect(props.onRun).toHaveBeenCalledTimes(2)
  })

  it('permite revisar sin ejecutar si el agente no está listo', async () => {
    request.mockResolvedValueOnce(response([saved]))
    render(<QualityCasesDialog {...props} runBlocked="Guarda el borrador." />)
    await screen.findByText('Guarda el borrador.')
    expect(btn('Probar caso 1')).toBeDisabled()
    expect(btn('Nuevo caso')).toBeEnabled()
    expect(props.onRun).not.toHaveBeenCalled()
  })

  it('permite corregir una pregunta rechazada sin reproducir datos personales en el aviso ni lanzar pruebas', async () => {
    const synthetic = '¿Envían información a ejemplo@example.invalid?'
    request.mockResolvedValueOnce(response()).mockResolvedValueOnce({ success: false, status: 400, error: synthetic })
      .mockResolvedValueOnce(response([saved]))
    render(<QualityCasesDialog {...props} />)
    await screen.findByText('0 de 30')
    click('Nuevo caso')
    fireEvent.change(field(), { target: { value: synthetic } })
    fireEvent.click(screen.getByRole('radio', { name: 'Responde la consulta' }))
    click('Guardar caso')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(/sin teléfonos, correos ni claves/)
    expect(alert).not.toHaveTextContent(synthetic)
    expect(request).toHaveBeenCalledTimes(2)
    fireEvent.change(field(), { target: { value: saved.question } })
    click('Guardar caso')
    await screen.findByText('Caso guardado.')
    expect(request).toHaveBeenCalledTimes(3)
    expect(props.onRun).not.toHaveBeenCalled()
  })
})
