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
  const onReview = vi.fn()
  const ui = (current: Profile, revision = 8, recoveredRevision?: number) => <DesignChat profile={current} snapshot={account} visible busy={false} sending={false}
    revision={revision} recoveredRevision={recoveredRevision}
    stale={false} onReview={onReview} onAsk={onAsk} onPending={onPending} onKey={onKey} onApply={onApply} />
  const view = render(ui(profile))
  const input = screen.getByLabelText('Instrucciones para configurar el asistente')
  const submit = screen.getByLabelText('Enviar instrucciones a OpenAI')
  fireEvent.change(input, { target: { value: question } })
  return { input, submit, onApply, onReview, onAsk, onPending, onKey, update: (newProfile: Profile, revision?: number, recoveredRevision?: number) => view.rerender(ui(newProfile, revision, recoveredRevision)) }
}

describe('Asistente de configuración', () => {
  const first = { id: 'b31eda6d-35ad-48e5-b0d6-c4e525014c65', text: 'Usa un emoji al saludar.' }
  const paused = { id: '3b7734f0-5f28-4952-93cf-a4e351c73e3c', text: 'Recomienda los talleres.', disabled: true }
  const added = { id: '987c6f3e-0dfa-49be-b5eb-68ee1f5c157c', text: 'Pide una fecha antes de sugerir un turno.' }
  const updated = { ...first, text: 'Responde sin emojis.' }
  const original = { ...proposed, instructions: [first, paused] }
  const suggestion = { ...original, instructions: [updated, paused, added] }

  it('conserva la propuesta de texto solo al recuperar una copia local de la revisión exacta', async () => {
    const { submit, onAsk, update, onApply } = setup(original)
    onAsk.mockResolvedValueOnce(response(suggestion))
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    const apply = screen.getByRole('button', { name: 'Aplicar al borrador' })
    update(original, 9)
    expect(apply).toBeDisabled()
    update(original, 0, 7)
    expect(apply).toBeDisabled()
    update({ ...original, knowledge: 'Otra agenda' }, 0, 8)
    expect(apply).toBeDisabled()
    update(original, 0, 8)
    expect(apply).toBeEnabled()
    fireEvent.click(apply)
    expect(onApply).toHaveBeenCalledWith(suggestion)
  })

  it('revisa todas las filas, aplica solo las elegidas y puede deshacerlas', async () => {
    const { submit, onAsk, onApply, update } = setup(original)
    onAsk.mockResolvedValueOnce(response(suggestion))
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    expect(onAsk).toHaveBeenCalledWith(original, question, [], expect.objectContaining({ deep: false, engine: expect.objectContaining({ model: 'gpt-6.3-astra', effort: 'low' }) }))
    expect(screen.getByText('Antes').parentElement).toHaveTextContent(first.text)
    expect(screen.getByText('Editada')).toBeVisible()
    expect(screen.getByText('Nueva')).toBeVisible()
    expect(screen.queryByText('Instrucción 2')).toBeNull()
    fireEvent.click(screen.getByLabelText('Incluir instrucción 3'))
    fireEvent.click(screen.getByText('Aplicar al borrador'))
    const selected = { ...original, instructions: [updated, paused] }
    expect(onApply).toHaveBeenCalledWith(selected)
    update(selected)
    fireEvent.click(screen.getByText('Deshacer'))
    expect(onApply).toHaveBeenLastCalledWith(original)
  })
  it('usa la propuesta seleccionada al refinar y descarta el contexto si el operador cambió una fila', async () => {
    const { input, submit, onAsk, update } = setup(original)
    onAsk.mockResolvedValueOnce(response(suggestion)).mockResolvedValueOnce(response(suggestion)).mockResolvedValueOnce(response(original))
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    fireEvent.click(screen.getByLabelText('Incluir instrucción 3'))
    fireEvent.change(input, { target: { value: 'Y ahora pide una fecha' } })
    fireEvent.click(submit)
    expect(onAsk).toHaveBeenLastCalledWith({ ...original, instructions: [updated, paused] }, 'Y ahora pide una fecha', [], expect.objectContaining({ deep: false, engine: expect.objectContaining({ model: 'gpt-6.3-astra', effort: 'low' }) }))
    await screen.findByText('Y ahora pide una fecha')
    const local = { ...original, instructions: [{ ...first, text: 'Pregunta siempre el nombre.' }, paused] }
    update(local)
    expect(screen.getByText('Aplicar al borrador')).toBeDisabled()
    fireEvent.change(input, { target: { value: 'Revisa el último borrador' } })
    fireEvent.click(submit)
    expect(onAsk).toHaveBeenLastCalledWith(local, 'Revisa el último borrador', [], expect.objectContaining({ deep: false, engine: expect.objectContaining({ model: 'gpt-6.3-astra', effort: 'low' }) }))
    await screen.findByText('Revisa el último borrador')
  })
  it('respeta el descarte de una nueva fila aunque el refinamiento asigne otro identificador', async () => {
    const { input, submit, onAsk, onApply } = setup(original)
    const regenerated = { ...added, id: '44aac628-f0e6-4902-9c12-2a92bb4a1307' }
    onAsk.mockResolvedValueOnce(response(suggestion))
      .mockResolvedValueOnce(response({ ...original, name: 'Luna', instructions: [updated, paused, regenerated] }))
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    fireEvent.click(screen.getByLabelText('Incluir instrucción 3'))
    fireEvent.change(input, { target: { value: 'Cambia el nombre a Luna' } })
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 3 cambios'))
    expect(screen.getByLabelText('Incluir instrucción 3')).not.toBeChecked()
    fireEvent.click(screen.getByText('Aplicar al borrador'))
    expect(onApply).toHaveBeenCalledWith({ ...original, name: 'Luna', instructions: [updated, paused] })
  })
  it('cuenta emojis como caracteres y conserva la petición al bloquear un borrador excesivo', () => {
    const text = 'a'.repeat(995) + '😊'.repeat(5)
    const { submit, input, update } = setup({ ...original, instructions: [{ ...first, text }] })
    expect(submit).toBeEnabled()
    update({ ...original, instructions: [{ ...first, text: text + '😊' }] })
    expect(submit).toBeDisabled()
    expect(screen.getByText(/1000 caracteres por instrucción/)).toBeVisible()
    update({ ...original, personality: text + '😊' })
    expect(submit).toBeDisabled()
    update({ ...original, personality: text })
    expect(submit).toBeEnabled()
    expect(input).toHaveValue(question)
  })
  it('retira el error solo al corregir el borrador sobre el que se solicitó la revisión', async () => {
    const { input, submit, update, onAsk, onReview } = setup(original)
    onAsk.mockResolvedValueOnce(response(suggestion))
      .mockResolvedValueOnce({ result: { status: 'failed', issue: { code: 'field_limit', field: 'instructions', number: 1, actual: 1001, limit: 1000 } } })
    fireEvent.click(submit)
    await screen.findByText('Revisar 2 cambios')
    update({ ...original, name: 'Editado' })
    fireEvent.change(input, { target: { value: 'Amplía la regla' } })
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar instrucción 1'))
    expect(onReview).toHaveBeenCalledWith(expect.objectContaining({ row: first.id, section: 'instructions' }))
    update({ ...original, instructions: [paused, first] })
    expect(screen.queryByRole('alert')).toBeNull()
    expect(input).toHaveValue('Amplía la regla')
  })
  it('no arrastra instrucciones antiguas tras una aclaración y una edición manual', async () => {
    const { input, submit, onAsk, update } = setup(original)
    const local = { ...original, instructions: [updated, paused] }
    onAsk.mockResolvedValueOnce(response(original)).mockResolvedValueOnce(response(local))
    fireEvent.click(submit)
    await screen.findByText('¿Quieres ajustar algo?')
    expect(screen.queryByText('Aplicar al borrador')).toBeNull()
    update(local)
    fireEvent.change(input, { target: { value: 'Revisa los cambios' } })
    fireEvent.click(submit)
    expect(onAsk).toHaveBeenLastCalledWith(local, 'Revisa los cambios', [], expect.objectContaining({ deep: false, engine: expect.objectContaining({ model: 'gpt-6.3-astra', effort: 'low' }) }))
    await screen.findByText('Revisa los cambios')
  })
  it('no permite que una segunda propuesta copie una regla pausada del borrador a una fila activa', async () => {
    const { input, submit, onAsk, onApply } = setup(original)
    const edited = { ...original, instructions: [updated, paused] }
    const moved = { ...edited, instructions: [...edited.instructions, { ...added, text: paused.text }] }
    onAsk.mockResolvedValueOnce(response(edited)).mockResolvedValueOnce(response(moved))
    fireEvent.click(submit)
    await screen.findByText('Revisar 1 cambio')
    const followUp = 'Revisa también las demás pautas'
    fireEvent.change(input, { target: { value: followUp } })
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toBeVisible()
    expect(input).toHaveValue(followUp)
    fireEvent.click(screen.getByText('Aplicar al borrador'))
    expect(onApply).toHaveBeenCalledWith(edited)
  })
  it.each([
    ['reescribir una pausa', [first, {...paused, text: 'Cambio'}]], ['borrar', [first]], ['reordenar', [paused, first]],
    ['reanudar', [first, { ...paused, disabled: false }]], ['duplicar ID', [first, paused, { ...added, id: first.id }]],
    ['duplicar texto', [first, paused, { ...added, text: '  USA  UN EMOJI AL SALUDAR. ' }]],
    ['trasladar el texto a otra fila', [updated, paused, { ...added, text: first.text }]],
    ['reemplazar la identidad', [added, paused]], ['crear en pausa', [first, paused, { ...added, disabled: true }]],
    ['incluir un canal', [{ ...first, device: 'otro' }, paused]], ['omitir las filas', undefined],
  ] as const)('rechaza propuestas que intentan %s', async (_label, instructions) => {
    const { submit, input, onAsk, onApply } = setup(original)
    onAsk.mockResolvedValueOnce(response({ ...original, instructions: instructions ? [...instructions] : undefined }))
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toBeVisible()
    expect(input).toHaveValue(question)
    expect(onApply).not.toHaveBeenCalled()
  })
  it('bloquea una selección parcial que excede el límite total del borrador', async () => {
    const full = Array.from({ length: 8 }, (_, i) => ({
      id: first.id.slice(0, -1) + i, text: i + 'a'.repeat(999),
    }))
    const { input, submit, onAsk } = setup({ ...original, instructions: full })
    const shorter = { ...full[0], text: 'Pide una sede.' }
    onAsk.mockResolvedValueOnce(response({ ...original, instructions: [shorter, ...full.slice(1), added] }))
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    fireEvent.click(screen.getByLabelText('Incluir instrucción 1'))
    expect(screen.getByRole('alert')).toHaveTextContent('8000 caracteres')
    expect(screen.getByText('Aplicar al borrador')).toBeDisabled()
    fireEvent.change(input, { target: { value: 'Continúa' } })
    expect(submit).toBeDisabled()
    fireEvent.click(screen.getByLabelText('Incluir instrucción 1'))
    expect(screen.getByText('Aplicar al borrador')).toBeEnabled()
    expect(submit).toBeEnabled()
  })
  it('permite empezar sin nombre, revisar, aplicar y deshacer sin publicar', async () => {
    const { input, onApply, onAsk, onPending, update } = setup()
    onAsk.mockResolvedValueOnce(response(proposed))
    fireEvent.keyDown(input, { key: 'Enter', shiftKey: true })
    expect(onAsk).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter' })
    const apply = await screen.findByText('Aplicar al borrador')
    expect(onAsk).toHaveBeenCalledWith(blankProfile, question, [], expect.objectContaining({ deep: false, engine: expect.objectContaining({ model: 'gpt-6.3-astra', effort: 'low' }) }))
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

describe('Recuperación del diseñador', () => {
  it('conserva las exclusiones y el texto al fallar un segundo intento', async () => {
    const row = { id: '340db37d-ef8b-49b0-8ecd-a471ea99f60e', text: 'Horarios' }
    const draft = { ...proposed, instructions: [row] }
    const { input, submit, onAsk, onApply } = setup(draft)
    onAsk.mockResolvedValueOnce(response({ ...draft, name:'Leo 2', instructions:[{ ...row, text:'Fechas y horarios' }] }))
      .mockResolvedValueOnce({ result: { status: 'failed', issue: {code:'field_limit',field:'instructions',number:1,actual:1001,limit:1000} } })
    fireEvent.click(submit)
    fireEvent.click(await screen.findByText('Revisar 2 cambios'))
    fireEvent.click(screen.getByLabelText('Incluir nombre'))
    fireEvent.change(input,{target:{value:'Amplía el horario'}})
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toHaveTextContent('La instrucción 1')
    expect(screen.getByLabelText('Incluir nombre')).not.toBeChecked()
    expect(input).toHaveValue('Amplía el horario')
    expect(onAsk).toHaveBeenCalledTimes(2)
    expect(onApply).not.toHaveBeenCalled()
  })
  it.each(['complete', 'partial'] as const)('distingue un rechazo local de un fallo remoto con estado %s', async status => {
    const { onAsk, submit, input, onApply } = setup(proposed)
    onAsk.mockResolvedValueOnce({ result: {
      status, detail: 'Hallazgo de un revisor', proposal: { message: 'Contenido no validado', profile: blankProfile },
    } })
    fireEvent.click(submit)
    expect(await screen.findByRole('alert')).toHaveTextContent('el editor no pudo validar')
    expect(screen.queryByText(/Revisión parcial|Hallazgo de un revisor|Contenido no validado/)).toBeNull()
    expect(input).toHaveValue(question)
    expect(onApply).not.toHaveBeenCalled()
  })
  it('indica cuando el resultado ya estaba listo al cancelar y no lo presenta', async () => {
    const { submit, input, onAsk, onApply } = setup(proposed)
    onAsk.mockResolvedValueOnce({ result: { status: 'discarded' } })
    fireEvent.click(submit)
    expect(await screen.findByText(/Descartamos el resultado/)).toBeVisible()
    expect(input).toHaveValue(question)
    expect(screen.queryByText('Aplicar al borrador')).toBeNull()
    expect(onApply).not.toHaveBeenCalled()
  })
  it('separa el modelo de respuesta y conserva máximo hasta otra revisión', async () => {
    const profile = {...proposed,model:'gpt-6.1-terra'}
    const { input,submit,update,onAsk }=setup(profile)
    fireEvent.click(screen.getByRole('button',{name:/Modelo de diseño.*bajo/}))
    fireEvent.click(screen.getByRole('radio',{name:/Astra.*máximo/}))
    onAsk.mockResolvedValue({result:{status:'failed',choose_engine:true,detail:'Elige otro modelo.'}})
    fireEvent.click(submit)
    await screen.findByRole('alert')
    expect(input).toHaveValue(question)
    expect(onAsk).toHaveBeenCalledTimes(1)
    fireEvent.click(submit)
    await screen.findByRole('alert')
    expect(onAsk).toHaveBeenCalledTimes(2)
    expect(onAsk).toHaveBeenLastCalledWith(profile, question, [], expect.objectContaining({engine:{model:'gpt-6.3-astra',effort:'max'}, deep:false}))
    update(profile,9)
    expect(screen.getByRole('button',{name:/Modelo de diseño.*bajo/})).toBeVisible()
  })
  it.each([2,3])('con %i consultas mantiene la opción normal y protege la revisión', (trial_limit) => {
    const {submit,onAsk}=setup(proposed,{...snapshot,trial_limit})
    expect(submit).toBeEnabled()
    const review=screen.getByRole('button',{name:/Revisión profunda/})
    expect(review.hasAttribute('disabled')).toBe(trial_limit===2)
    expect(onAsk).not.toHaveBeenCalled()
  })
})
