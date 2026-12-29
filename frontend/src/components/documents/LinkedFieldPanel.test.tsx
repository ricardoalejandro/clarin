import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import LinkedFieldPanel from './LinkedFieldPanel'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'

const categories = [
  { label: 'Datos personales', fields: [
    { key: 'nombre', label: 'Nombre', template: '{{nombre}}' },
    { key: 'dni', label: 'DNI', template: '{{dni}}' },
  ] },
  { label: 'Sistema', fields: [{ key: 'qr_code', label: 'Código QR', template: '{{qr_code}}' }] },
  { label: 'Personalizados', fields: [{ key: 'ciudad', label: 'Ubicación', template: '{{ciudad}}' }] },
]
const binding = { text: '{{nombre}}', fieldName: 'nombre', elementName: 'Nombre', isDynamic: true }

beforeEach(() => {
  vi.useFakeTimers()
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value(this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value(this: HTMLDialogElement) { this.open = false } },
  })
  vi.stubGlobal('innerWidth', 320)
  vi.stubGlobal('innerHeight', 480)
})
afterEach(() => {
  cleanup()
  Reflect.deleteProperty(HTMLDialogElement.prototype, 'showModal')
  Reflect.deleteProperty(HTMLDialogElement.prototype, 'close')
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function setup(locked = false) {
  const onApply = vi.fn(() => true), onSave = vi.fn()
  render(<fieldset disabled={locked}><LinkedFieldPanel binding={binding} categories={categories}
    onApply={onApply} onSave={onSave} /></fieldset>)
  const anchor = screen.getByRole('button', { name: 'Cambiar campo de Nombre' })
  return { anchor, onApply, onSave }
}

it('el teclado no elige resultados caducos y la búsqueda admite tildes y campos personalizados', () => {
  const { anchor, onApply } = setup()
  fireEvent.click(anchor)
  const popover = screen.getByRole('dialog', { name: 'Campos dinámicos' })
  expect(popover).toHaveStyle({ width: '304px' })
  const search = within(popover).getByRole('textbox', { name: 'Buscar campo' })
  const old = within(popover).getByRole('button', { name: /DNI/ })
  fireEvent.change(search, { target: { value: 'UBICACION' } })
  expect(old).toBeDisabled()
  fireEvent.click(old)
  act(() => vi.advanceTimersByTime(SEARCH_DEBOUNCE_MS - 1))
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(onApply).not.toHaveBeenCalled()
  act(() => vi.advanceTimersByTime(1))
  expect(within(popover).getByRole('status')).toHaveTextContent('1 de 4')
  fireEvent.keyDown(search, { key: 'Enter', isComposing: true })
  expect(onApply).not.toHaveBeenCalled()
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(onApply).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    text: '{{ciudad}}', fieldName: 'ciudad', isDynamic: true, elementName: 'Ubicación',
  }))
  expect(screen.queryByRole('dialog')).toBeNull()
  expect(anchor).toHaveFocus()
})

it('busca en secciones cerradas, permite limpiar de inmediato y al salir restaura el foco', () => {
  const { anchor, onApply } = setup()
  fireEvent.click(anchor)
  expect(screen.queryByText('Código QR')).toBeNull()
  const search = screen.getByLabelText('Buscar campo')
  fireEvent.change(search, { target: { value: 'codigo' } })
  act(() => vi.advanceTimersByTime(SEARCH_DEBOUNCE_MS))
  expect(screen.getByText('Valor de texto · sin imagen')).toBeInTheDocument()
  fireEvent.change(search, { target: { value: '' } })
  expect(screen.queryByText('Código QR')).toBeNull()
  fireEvent.keyDown(search, { key: 'Escape' })
  expect(onApply).not.toHaveBeenCalled()
  expect(anchor).toHaveFocus()
  fireEvent.click(anchor)
  fireEvent.keyDown(screen.getByLabelText('Buscar campo'), { key: 'ArrowDown' })
  fireEvent.keyDown(screen.getByLabelText('Buscar campo'), { key: 'Enter' })
  expect(onApply).toHaveBeenCalledWith(expect.objectContaining({ fieldName: 'dni' }))
})

it('un campo bloqueado no admite cambios', () => {
  const { anchor } = setup(true)
  expect(anchor).toBeDisabled()
  expect(screen.getByRole('button', { name: 'Usar en una frase' })).toBeDisabled()
})

it('permite cancelar la frase y luego guardar una combinación con Ctrl+S sin perder el texto', () => {
  const { onApply, onSave } = setup()
  const start = screen.getByRole('button', { name: 'Usar en una frase' })
  fireEvent.click(start)
  const input = () => screen.getByLabelText('Texto con campos') as HTMLTextAreaElement
  fireEvent.change(input(), { target: { value: 'Un valor descartado' } })
  fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
  expect(onApply).not.toHaveBeenCalled()
  fireEvent.click(start)
  expect(input().value).toBe('{{nombre}}')
  fireEvent.change(input(), { target: { value: 'Para {{nombre}} · ' } })
  fireEvent.change(screen.getByLabelText('Insertar campo'), { target: { value: '{{dni}}' } })
  expect(input().value).toBe('Para {{nombre}} · {{dni}}')
  fireEvent.keyDown(input(), { key: 's', ctrlKey: true })
  expect(onApply).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    isDynamic: false, text: 'Para {{nombre}} · {{dni}}', fieldName: '',
  }))
  expect(onSave).toHaveBeenCalledTimes(1)
  expect(onApply.mock.invocationCallOrder[0]).toBeLessThan(onSave.mock.invocationCallOrder[0])
})

it('impide texto vacío pero permite que una frase pase a ser texto fijo', () => {
  const { onApply, onSave } = setup()
  fireEvent.click(screen.getByRole('button', { name: 'Usar en una frase' }))
  const field = screen.getByLabelText('Texto con campos')
  fireEvent.change(field, { target: { value: '   ' } })
  expect(screen.getByRole('button', { name: 'Aplicar' })).toBeDisabled()
  fireEvent.keyDown(field, { key: 's', metaKey: true })
  expect(onSave).not.toHaveBeenCalled()
  fireEvent.change(field, { target: { value: 'Participante' } })
  fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
  expect(onApply).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    isDynamic: false, text: 'Participante', fieldName: '',
  }))
  expect(onSave).not.toHaveBeenCalled()
})
