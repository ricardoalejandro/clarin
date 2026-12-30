import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TaskSelectPicker } from './TaskSelectPicker'
import TaskUserCombobox from './TaskUserCombobox'
import TaskCollaboratorPicker from './TaskCollaboratorPicker'

const users = [
  { id: 'owner', display_name: 'Persona responsable', username: 'owner', role: 'Administrador' },
  { id: 'alpha', display_name: 'Ana Alpha', username: 'alpha', role: 'Agente' },
  { id: 'beta', display_name: 'Beto Beta', username: 'beta', role: 'Agente' },
]

async function advance(milliseconds: number) {
  await act(async () => { vi.advanceTimersByTime(milliseconds) })
}

const pickers = [
  { kind: 'responsable', trigger: /selecciona una persona/i, placeholder: 'Escribe un nombre o usuario…', expected: 'beta' },
  { kind: 'colaborador', trigger: /añadir colaborador/i, placeholder: 'Buscar por nombre, usuario o rol…', expected: ['beta'] },
  { kind: 'catálogo', trigger: /selecciona una opción/i, placeholder: 'Buscar…', expected: 'beta' },
] as const

function openPicker(picker: typeof pickers[number]) {
  const onChange = vi.fn()
  const onParentEnter = vi.fn()
  render(<form onKeyDown={event => { if (event.key === 'Enter') onParentEnter() }}>
    {picker.kind === 'responsable'
      ? <TaskUserCombobox users={users} value="" excludeIds={['owner']} onChange={onChange} />
      : picker.kind === 'colaborador'
        ? <TaskCollaboratorPicker users={users} ownerID="owner" value={[]} onChange={onChange} />
        : <TaskSelectPicker value="" searchable label="Elegir catálogo" options={users.slice(1).map(user => ({ value: user.id, label: user.display_name }))} onChange={onChange} />}
  </form>)
  const trigger = screen.getByRole('button', { name: picker.trigger })
  fireEvent.click(trigger)
  const input = screen.getByPlaceholderText(picker.placeholder)
  const list = screen.getByRole('listbox')
  const enter = (extra = {}) => fireEvent.keyDown(input, { key: 'Enter', ...extra })
  return { onChange, onParentEnter, input, list, trigger, enter }
}

describe('searchable task pickers', () => {
  afterEach(() => { cleanup(); vi.useRealTimers() })

  describe.each(pickers)('$kind', picker => {
    it('consumes Enter while the query settles and chooses the new match exactly once at 500 ms', async () => {
      vi.useFakeTimers()
      const { onChange, onParentEnter, input, list, trigger, enter } = openPicker(picker)
      fireEvent.change(input, { target: { value: 'beto' } })
      await advance(499)
      expect(enter()).toBe(false)
      expect(onChange).not.toHaveBeenCalled()
      expect(enter({ ctrlKey: true })).toBe(false)
      expect(onChange).not.toHaveBeenCalled()
      expect(onParentEnter).not.toHaveBeenCalled()
      expect(list).toHaveAttribute('aria-busy', 'true')
      expect(input).not.toHaveAttribute('aria-activedescendant')
      expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
      await advance(1)
      const option = screen.getByRole('option', { name: /Beto Beta/ })
      expect(list).toHaveAttribute('aria-busy', 'false')
      expect(input).toHaveAccessibleName(/Buscar/)
      expect(list.id).toBeTruthy()
      expect(option.id).toBeTruthy()
      expect(trigger).toHaveAttribute('aria-controls', list.id)
      expect(input).toHaveAttribute('aria-controls', list.id)
      expect(input).toHaveAttribute('aria-activedescendant', option.id)
      expect(enter({ repeat: true })).toBe(false)
      expect(onChange).not.toHaveBeenCalled()
      expect(enter()).toBe(false)
      expect(onChange).toHaveBeenCalledExactlyOnceWith(picker.expected)
      expect(onParentEnter).not.toHaveBeenCalled()
      expect(trigger).not.toHaveAttribute('aria-controls')
      expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
    })

    it('keeps an empty result open, clears immediately and announces the option reached by the arrow key', async () => {
      vi.useFakeTimers()
      const { onChange, onParentEnter, input, enter } = openPicker(picker)
      fireEvent.change(input, { target: { value: 'sin coincidencias' } })
      await advance(500)
      fireEvent.keyDown(input, { key: 'ArrowDown' })
      expect(enter()).toBe(false)
      expect(onChange).not.toHaveBeenCalled()
      expect(onParentEnter).not.toHaveBeenCalled()
      expect(input).not.toHaveAttribute('aria-activedescendant')
      fireEvent.change(input, { target: { value: '' } })
      expect(input).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: /Ana Alpha/ }).id)
      fireEvent.keyDown(input, { key: 'ArrowDown' })
      expect(input).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: /Beto Beta/ }).id)
      enter()
      expect(onChange).toHaveBeenCalledExactlyOnceWith(picker.expected)
    })

    it('leaves IME confirmation alone and accepts one explicit mouse selection', () => {
      const { input, onChange, onParentEnter, enter } = openPicker(picker)
      expect(enter({ isComposing: true })).toBe(true)
      expect(enter({ keyCode: 229 })).toBe(true)
      expect(onParentEnter).not.toHaveBeenCalled()
      expect(onChange).not.toHaveBeenCalled()
      expect(input).toBeInTheDocument()
      const beta = screen.getByRole('option', { name: /Beto Beta/ })
      fireEvent.mouseEnter(beta)
      expect(input).toHaveAttribute('aria-activedescendant', beta.id)
      fireEvent.click(beta)
      expect(onChange).toHaveBeenCalledExactlyOnceWith(picker.expected)
    })

    it('keeps a deliberate click on a visible option immediate during the delay', () => {
      const { input, onChange } = openPicker(picker)
      fireEvent.change(input, { target: { value: 'beto' } })
      fireEvent.click(screen.getByRole('option', { name: /Beto Beta/ }))
      expect(onChange).toHaveBeenCalledExactlyOnceWith(picker.expected)
    })
  })

  it('leaves the native Enter action on the clear button to that button alone', async () => {
    vi.useFakeTimers()
    const { input, onChange } = openPicker(pickers[2])
    fireEvent.change(input, { target: { value: 'beto' } })
    await advance(500)
    const clear = screen.getByRole('button', { name: 'Limpiar búsqueda' })
    clear.focus()
    expect(fireEvent.keyDown(clear, { key: 'Enter' })).toBe(true)
    fireEvent.click(clear)
    expect(onChange).not.toHaveBeenCalled()
    expect(input).toHaveFocus()
    expect(input).toHaveValue('')
    expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
  })

  it('keeps keyboard selection and disabled options working without a search field', () => {
    const onChange = vi.fn()
    render(<TaskSelectPicker value="" onChange={onChange} options={[
      { value: 'alpha', label: 'Alpha', disabled: true },
      { value: 'beta', label: 'Beta' },
    ]} />)
    fireEvent.click(screen.getByRole('button', { name: /selecciona una opción/i }))
    const list = screen.getByRole('listbox')
    expect(fireEvent.keyDown(list, { key: 'Enter' })).toBe(false)
    expect(onChange).not.toHaveBeenCalled()
    fireEvent.keyDown(list, { key: 'ArrowDown' })
    expect(list).toHaveAttribute('aria-activedescendant', screen.getByRole('option', { name: 'Beta' }).id)
    fireEvent.keyDown(list, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledExactlyOnceWith('beta')
  })

  it('filters a generic local catalogue at exactly 500 ms', async () => {
    vi.useFakeTimers()
    render(<TaskSelectPicker value="" searchable label="Elegir catálogo" onChange={() => {}} options={[
      { value: 'alpha', label: 'Alpha' },
      { value: 'beta', label: 'Beta' },
    ]} />)
    fireEvent.click(screen.getByRole('button', { name: /selecciona una opción/i }))
    const listbox = screen.getByRole('listbox', { name: 'Elegir catálogo' })
    const input = screen.getByRole('combobox', { name: 'Buscar una opción' })
    expect(input).toHaveAttribute('aria-controls', listbox.id)
    expect(listbox).not.toContainElement(input)
    fireEvent.change(input, { target: { value: 'beta' } })
    expect(within(listbox).getByText('Alpha')).toBeInTheDocument()
    expect(screen.getByLabelText('Esperando para buscar')).toBeInTheDocument()
    await advance(499)
    expect(within(listbox).getByText('Alpha')).toBeInTheDocument()
    await advance(1)
    expect(within(listbox).queryByText('Alpha')).not.toBeInTheDocument()
    expect(within(listbox).getByText('Beta')).toBeInTheDocument()
  })

  it('delays responsible-user matching without delaying the typed text', async () => {
    vi.useFakeTimers()
    render(<TaskUserCombobox users={users} value="" onChange={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: /selecciona una persona/i }))
    const input = screen.getByPlaceholderText('Escribe un nombre o usuario…')
    fireEvent.change(input, { target: { value: 'beto' } })
    expect(input).toHaveValue('beto')
    expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
    await advance(499)
    expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
    await advance(1)
    expect(screen.queryByText('Ana Alpha')).not.toBeInTheDocument()
    expect(screen.getByText('Beto Beta')).toBeInTheDocument()
  })

  it('delays collaborator matching and keeps clearing immediate', async () => {
    vi.useFakeTimers()
    render(<TaskCollaboratorPicker users={users} value={[]} ownerID="owner" onChange={() => {}} />)
    fireEvent.click(screen.getByRole('button', { name: /añadir colaborador/i }))
    const input = screen.getByPlaceholderText('Buscar por nombre, usuario o rol…')
    fireEvent.change(input, { target: { value: 'beto' } })
    await advance(499)
    expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
    await advance(1)
    expect(screen.queryByText('Ana Alpha')).not.toBeInTheDocument()
    fireEvent.change(input, { target: { value: '' } })
    expect(screen.getByText('Ana Alpha')).toBeInTheDocument()
  })
})
