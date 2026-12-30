import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import EditorFontPicker from './EditorFontPicker'

const fonts = ['Arial', 'Times New Roman', 'Georgia', 'Trebuchet MS']

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

function open() {
  const change = vi.fn()
  render(<EditorFontPicker value="Times New Roman" fonts={fonts} onChange={change} />)
  const anchor = screen.getByRole('button', { name: /Fuente/ })
  anchor.focus()
  fireEvent.click(anchor)
  return { change, anchor, search: screen.getByLabelText('Buscar fuente') }
}

it('protege las fuentes anteriores mientras cambia la búsqueda y elige con Enter a los 500 ms', () => {
  const { change, anchor, search } = open()
  const previous = screen.getByRole('option', { name: 'Arial' })
  fireEvent.change(search, { target: { value: ' georG ' } })
  expect(previous).toBeDisabled()
  fireEvent.click(previous)
  act(() => vi.advanceTimersByTime(SEARCH_DEBOUNCE_MS - 1))
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(change).not.toHaveBeenCalled()
  act(() => vi.advanceTimersByTime(1))
  expect(screen.getByRole('option', { name: 'Georgia' })).toBeEnabled()
  expect(screen.queryByRole('option', { name: 'Arial' })).toBeNull()
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(change).toHaveBeenCalledExactlyOnceWith('Georgia')
  expect(anchor).toHaveFocus()
})

it('anuncia la tipografía y recorre la lista sin modificar la selección hasta confirmar', () => {
  const { change, anchor, search } = open()
  expect(anchor).toHaveAccessibleName('Fuente Times New Roman')
  const selected = screen.getByRole('option', { selected: true })
  expect(selected).toHaveAccessibleName('Times New Roman')
  expect(search).toHaveAttribute('aria-activedescendant', selected.id)
  fireEvent.keyDown(search, { key: 'ArrowDown' })
  expect(search).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: 'Georgia' }).id)
  fireEvent.keyDown(search, { key: 'Enter', isComposing: true })
  expect(change).not.toHaveBeenCalled()
  fireEvent.keyDown(search, { key: 'ArrowUp' })
  fireEvent.keyDown(search, { key: 'ArrowUp' })
  fireEvent.keyDown(search, { key: 'Enter' })
  expect(change).toHaveBeenCalledExactlyOnceWith('Arial')
})

it('admite búsqueda vacía, borrado inmediato, Escape y reapertura sin filtros previos', () => {
  const { change, anchor, search } = open()
  fireEvent.change(search, { target: { value: 'Inexistente' } })
  act(() => vi.advanceTimersByTime(500))
  expect(screen.getByRole('status')).toHaveTextContent('Sin resultados')
  expect(search).not.toHaveAttribute('aria-activedescendant')
  fireEvent.keyDown(search, { key: 'Enter' })
  fireEvent.change(search, { target: { value: '' } })
  expect(screen.getByRole('option', { name: 'Arial' })).toBeEnabled()
  fireEvent.change(search, { target: { value: 'geor' } })
  fireEvent.keyDown(search, { key: 'Escape' })
  act(() => vi.advanceTimersByTime(500))
  expect(anchor).toHaveFocus()
  expect(change).not.toHaveBeenCalled()
  fireEvent.click(anchor)
  expect(screen.getByLabelText('Buscar fuente')).toHaveValue('')
  fireEvent.click(screen.getByRole('option', { name: 'Trebuchet MS' }))
  expect(change).toHaveBeenCalledExactlyOnceWith('Trebuchet MS')
})
