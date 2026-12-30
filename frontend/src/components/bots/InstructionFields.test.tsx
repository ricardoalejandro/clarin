import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { InstructionFields } from './InstructionFields'
import { maxInstructionLength, maxInstructions, maxInstructionTotal, type Instruction } from './instructions'

afterEach(cleanup)

function row(index: number, text = 'Regla ' + index): Instruction {
  return { id: '10000000-0000-4000-8000-' + String(index).padStart(12, '0'), text }
}

function setup(initial: Instruction[] = [], disabled = false) {
  const onChange = vi.fn<(rows: Instruction[]) => void>()
  const onDesign = vi.fn()
  const onPending = vi.fn()
  const ui = (rows: Instruction[], blocked: boolean, suspended = false) =>
    <InstructionFields instructions={rows} onChange={onChange} onDesign={onDesign} disabled={blocked} onPending={onPending} suspendDialog={suspended} />
  const view = render(ui(initial, disabled))
  return {
    onChange, onDesign, onPending,
    suspend: (suspended: boolean) => view.rerender(ui(initial, disabled, suspended)),
    update: (rows = onChange.mock.lastCall?.[0] ?? initial, blocked = false) => view.rerender(ui(rows, blocked)),
  }
}

const button = (name: string | RegExp) => screen.getByRole('button', { name })
const click = (name: string | RegExp) => fireEvent.click(button(name))
const field = () => screen.getByRole('textbox', { name: 'Instrucción' })
const write = (value: string) => fireEvent.change(field(), { target: { value } })

describe('Instrucciones del borrador', () => {
  it.each(['Añadir instrucción', /^Editar instrucción .*Regla 1 (Activa|Pausada)$/])('protege el texto local y recupera el foco tras cancelar la salida de %s', async action => {
    const { onPending, onChange, suspend } = setup([row(1)])
    click(action)
    const original = action === 'Añadir instrucción' ? '' : 'Regla 1'
    expect(onPending).not.toHaveBeenCalled()
    write('Pregunta por el horario.')
    expect(onPending).toHaveBeenLastCalledWith(true)
    suspend(true)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(onPending).toHaveBeenCalledTimes(1)
    suspend(false)
    await waitFor(() => expect(field()).toHaveFocus())
    expect(field()).toHaveValue('Pregunta por el horario.')
    expect(onChange).not.toHaveBeenCalled()
    write(original)
    expect(onPending).toHaveBeenLastCalledWith(false)
    write('Confirma el nombre.')
    expect(onPending).toHaveBeenLastCalledWith(true)
    click('Cancelar')
    expect(onPending).toHaveBeenLastCalledWith(false)
    expect(onChange).not.toHaveBeenCalled()
  })

  it('permite configurar por chat o revisar ejemplos sin aplicar nada al seleccionarlos', async () => {
    const { onChange, onDesign, update } = setup()
    expect(screen.getByText(/Solo editas el borrador/)).toBeVisible()
    click('Configurar por chat')
    expect(onDesign).toHaveBeenCalledOnce()
    const example = button(/Usa como máximo un emoji/)
    example.focus()
    fireEvent.click(example)
    expect(field()).toHaveValue(example.textContent)
    await waitFor(() => expect(field()).toHaveFocus())
    fireEvent.keyDown(document, { key: 'Escape' })
    expect(example).toHaveFocus()
    expect(onChange).not.toHaveBeenCalled()

    click('Añadir instrucción')
    expect(button('Guardar')).toBeDisabled()
    const custom = 'Haz una pregunta a la vez.'
    write(custom)
    click('Emojis')
    expect(field()).toHaveValue(example.textContent)
    click('Precios')
    expect(field()).toHaveValue(button(/Comparte solo precios/).textContent)
    write('Comparte solo los precios del catálogo.')
    click('Recuperar mi texto')
    expect(field()).toHaveValue(custom)
    click('Mensajes')
    const selected = button(/Escribe mensajes breves/).textContent
    expect(field()).toHaveValue(selected)
    expect(onChange).not.toHaveBeenCalled()
    click('Guardar')
    expect(onChange).toHaveBeenCalledOnce()
    expect(onChange).toHaveBeenCalledWith([{ id: expect.stringMatching(/^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$/), text: selected }])
    update()
    expect(button(/^Editar instrucción .*Regla 1 (Activa|Pausada)$/)).toHaveFocus()
    expect(screen.getByText('Activa')).toBeVisible()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('pausa, edita y reanuda la misma regla sin alterar las demás ni sus posiciones', () => {
    const rows = [row(1), row(2, 'Pregunta por la sede.'), row(3)]
    const { onChange, update } = setup(rows)
    click('Pausar instrucción 2')
    const paused = { ...rows[1], disabled: true }
    expect(onChange).toHaveBeenCalledWith([rows[0], paused, rows[2]])
    update()
    expect(button(/^Editar instrucción .*Regla 2 (Activa|Pausada)$/)).toHaveAccessibleName('Editar instrucción Pregunta por la sede. Regla 2 Pausada')
    expect(button('Reanudar instrucción 2')).toHaveAccessibleDescription(/Regla 2 Pausada/)
    expect(screen.getByText(/revisar las instrucciones pausadas con IA/)).toBeVisible()
    click(/^Editar instrucción .*Regla 2 (Activa|Pausada)$/)
    expect(field()).toHaveValue(rows[1].text)
    expect(button('Guardar')).toBeDisabled()
    const text = 'Saluda al inicio.\nUsa un tono cordial.'
    write('  ' + text + '  ')
    fireEvent.keyDown(field(), { key: 'Enter' })
    fireEvent.keyDown(field(), { key: 'Enter', metaKey: true, isComposing: true })
    expect(onChange).toHaveBeenCalledOnce()
    fireEvent.keyDown(field(), { key: 'Enter', ctrlKey: true })
    expect(onChange).toHaveBeenLastCalledWith([rows[0], { ...paused, text }, rows[2]])
    update()
    click('Reanudar instrucción 2')
    expect(onChange).toHaveBeenLastCalledWith([rows[0], { ...rows[1], text, disabled: false }, rows[2]])
    update()
    expect(screen.getAllByText('Activa')).toHaveLength(3)
    expect(rows[1]).toEqual(row(2, 'Pregunta por la sede.'))
  })

  it('confirma antes de eliminar, conserva las filas contiguas y devuelve la lista vacía explícita', () => {
    const rows = [row(1), row(2)]
    const { onChange, update } = setup(rows)
    click('Eliminar instrucción 1')
    expect(within(screen.getByRole('dialog', { name: '¿Eliminar la instrucción?' })).getByText('Regla 1')).toBeVisible()
    click('Cancelar')
    expect(onChange).not.toHaveBeenCalled()
    click('Eliminar instrucción 1')
    update(rows.map(item => ({ ...item })))
    click('Eliminar')
    expect(onChange).toHaveBeenCalledWith([rows[1]])
    update()
    expect(button(/^Editar instrucción .*Regla 1 (Activa|Pausada)$/)).toHaveFocus()
    click('Eliminar instrucción 1')
    click('Eliminar')
    expect(onChange).toHaveBeenLastCalledWith([])
    update()
    expect(button('Añadir instrucción')).toHaveFocus()
    expect(screen.queryByRole('list')).toBeNull()
  })

  it('rechaza vacíos y duplicados de reglas pausadas y permite corregir un texto largo sin truncarlo', () => {
    const paused = { ...row(1, 'Usa frases breves'), disabled: true }
    const { onChange } = setup([paused])
    click('Añadir instrucción')
    write('  ')
    expect(button('Guardar')).toBeDisabled()
    write('  USA   frases\nbreves  ')
    expect(screen.getByRole('alert')).toHaveTextContent(/ya existe/)
    expect(button('Guardar')).toBeDisabled()
    const valid = '🌿'.repeat(maxInstructionLength)
    write(valid + '😊')
    expect(field()).not.toHaveAttribute('maxlength')
    expect(field()).toHaveValue(valid + '😊')
    expect(field()).toHaveAccessibleDescription(/1001\/1000/)
    expect(field()).toHaveAttribute('aria-invalid', 'true')
    fireEvent.keyDown(field(), { key: 'Enter', metaKey: true })
    expect(onChange).not.toHaveBeenCalled()
    write(valid)
    expect(field()).toHaveAccessibleDescription(/1000\/1000/)
    expect(screen.queryByRole('alert')).toBeNull()
    click('Guardar')
    expect(onChange).toHaveBeenCalledWith([paused, expect.objectContaining({ text: valid })])
  })

  it('cuenta el total en Unicode, incluye filas pausadas y permite acortar una regla al llegar al límite', () => {
    const rows = Array.from({ length: maxInstructionTotal / maxInstructionLength }, (_, i) =>
      row(i, String(i) + '🌿'.repeat(maxInstructionLength - 1)))
    rows[0].disabled = true
    const { update, onChange } = setup(rows.slice(0, -1).concat(row(9, 'x')))
    click('Añadir instrucción')
    write('🙌'.repeat(maxInstructionLength))
    expect(screen.getByRole('alert')).toHaveTextContent(/8000/)
    expect(button('Guardar')).toBeDisabled()
    click('Cancelar')
    expect(onChange).not.toHaveBeenCalled()
    update(rows)
    expect(button('Añadir instrucción')).toBeDisabled()
    click(/^Editar instrucción .*Regla 1 (Activa|Pausada)$/)
    write('Una regla corta.')
    click('Guardar')
    update()
    expect(button('Añadir instrucción')).toBeEnabled()
    update(Array.from({ length: maxInstructions }, (_, i) => row(i)))
    expect(button('Añadir instrucción')).toBeDisabled()
    expect(button(/^Editar instrucción .*Regla 20 (Activa|Pausada)$/)).toBeEnabled()
  })

  it('respeta el bloqueo también dentro del portal y protege una edición ante una actualización externa', () => {
    const rows = [row(1)]
    const { onChange, update } = setup(rows, true)
    screen.getAllByRole('button').forEach(control => expect(control).toBeDisabled())
    update(rows)
    click(/^Editar instrucción .*Regla 1 (Activa|Pausada)$/)
    write('Cambios pendientes')
    update(rows, true)
    expect(field()).toBeDisabled()
    expect(button('Guardar')).toBeDisabled()
    expect(button('Precios')).toBeDisabled()
    update([row(1, 'Nuevo texto')])
    expect(screen.getByRole('alert')).toHaveTextContent(/cambió/)
    expect(field()).toHaveValue('Cambios pendientes')
    expect(button('Guardar')).toBeDisabled()
    fireEvent.keyDown(field(), { key: 'Enter', ctrlKey: true })
    click('Cancelar')
    expect(onChange).not.toHaveBeenCalled()
    expect(screen.getByText('Nuevo texto')).toBeVisible()
  })
})
