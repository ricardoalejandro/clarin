import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { Group, Rect, type Canvas, type FabricObject } from '@/lib/fabric/runtime'
import { applyObjectLock, ensureObjectIds } from '@/lib/fabric/editorModel'
import EditorLayers from './EditorLayers'

function layer(name: string) {
  return Object.assign(new Rect({ width: 20, height: 20 }), { elementName: name })
}
function setup(objects: FabricObject[], selected: FabricObject[] = []) {
  ensureObjectIds(objects)
  let active: FabricObject | undefined = selected[0]
  const canvas = {
    getActiveObject: () => active,
    setActiveObject: vi.fn((obj: FabricObject) => { active = obj }),
    discardActiveObject: vi.fn(() => { active = undefined }),
    requestRenderAll: vi.fn(),
    getObjects: () => [...objects],
    moveObjectTo: vi.fn((object: FabricObject, index: number) => {
      objects.splice(objects.indexOf(object), 1)
      objects.splice(index, 0, object)
    }),
  }
  const onChange = vi.fn(), onEditGroup = vi.fn()
  render(<EditorLayers objects={objects} canvas={canvas as unknown as Canvas} selected={selected}
    onChange={onChange} onEditGroup={onEditGroup} />)
  return { canvas, onChange, onEditGroup }
}
const button = (name: string) => screen.getByRole('button', { name })
afterEach(() => { cleanup(); vi.useRealTimers() })

it('debounces 500 ms, expands matching groups and restores sorting immediately on clear', () => {
  vi.useFakeTimers()
  const title = layer('Título')
  const group = Object.assign(new Group([title]), { elementName: 'Cabecera' })
  const { onChange } = setup([group, layer('Fondo')])
  expect(screen.queryByTitle('Título')).toBeNull()
  const search = screen.getByRole('searchbox', { name: 'Buscar capas' })
  fireEvent.change(search, { target: { value: 'tít' } })
  act(() => { vi.advanceTimersByTime(499) })
  expect(button('Fondo')).toBeVisible()
  act(() => { vi.advanceTimersByTime(1) })
  expect(screen.queryByTitle('Fondo')).toBeNull()
  expect(button('Título')).toBeVisible()
  expect(button('Mover capa Título')).toBeDisabled()
  fireEvent.change(search, { target: { value: 'ninguna' } })
  act(() => { vi.advanceTimersByTime(500) })
  expect(screen.getByText('Ninguna capa coincide.')).toBeVisible()
  fireEvent.click(button('Limpiar búsqueda de capas'))
  expect(button('Mover capa Fondo')).toBeEnabled()
  expect(onChange).not.toHaveBeenCalled()
})

it('commits a rename only on confirmation and lets the keyboard reorder an unlocked layer', () => {
  const original = layer('Nombre')
  const objects = [original, layer('Marco')]
  const { onChange, canvas } = setup(objects, [original])
  expect(button('Renombrar capa')).toHaveTextContent('Renombrar')
  for (const key of ['Escape', 'Enter']) {
    fireEvent.click(button('Renombrar capa'))
    const input = screen.getByRole('textbox', { name: 'Nombre de capa' })
    fireEvent.change(input, { target: { value: '  Nombre visible  ' } })
    fireEvent.keyDown(input, { key })
    expect(original.elementName).toBe(key === 'Escape' ? 'Nombre' : 'Nombre visible')
  }
  expect(onChange).toHaveBeenCalledTimes(1)
  fireEvent.keyDown(button('Mover capa Nombre visible'), { key: 'ArrowUp' })
  expect(canvas.moveObjectTo).toHaveBeenCalledOnce()
  expect(objects[1]).toBe(original)
  expect(onChange).toHaveBeenCalledTimes(2)
})

it('protects locked groups, exits editing when the ancestor is hidden and never moves hidden selections', () => {
  const child = layer('Título')
  const parent = Object.assign(new Group([child]), { elementName: 'Cabecera' })
  const { canvas, onEditGroup, onChange } = setup([parent], [child])
  fireEvent.click(button('Ocultar Cabecera'))
  expect(canvas.discardActiveObject).toHaveBeenCalledOnce()
  expect(onEditGroup).toHaveBeenCalledWith(null)
  expect(parent.visible).toBe(false)
  expect(onChange).toHaveBeenCalledOnce()
  applyObjectLock(parent, true)
  fireEvent.click(button('Expandir grupo'))
  expect(button('Desbloquear Título')).toBeDisabled()
  expect(button('Ocultar Título')).toBeDisabled()
  expect(button('Mover capa Título')).toBeDisabled()
  fireEvent.click(button('Título'))
  expect(canvas.setActiveObject).not.toHaveBeenCalled()
})

it('opens only the editable ancestors of a field in a locked group', () => {
  const child = layer('Nombre completo')
  const locked = Object.assign(new Group([child]), { elementName: 'Datos' })
  const root = Object.assign(new Group([locked]), { elementName: 'Certificado' })
  applyObjectLock(locked, true)
  const { canvas, onEditGroup, onChange } = setup([root])
  fireEvent.click(button('Expandir grupo'))
  fireEvent.click(button('Expandir grupo'))
  fireEvent.click(button('Nombre completo'))
  expect(canvas.getActiveObject()).toBe(locked)
  expect(onEditGroup).toHaveBeenCalledExactlyOnceWith(root)
  expect(root.interactive).toBe(true)
  expect(locked.interactive).toBe(false)
  expect(locked.lockMovementX).toBe(true)
  expect(onChange).not.toHaveBeenCalled()
})
