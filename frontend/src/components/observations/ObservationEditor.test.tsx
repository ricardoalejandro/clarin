import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ObservationEditor } from './ObservationEditor'
import { ObservationText } from './ObservationText'

afterEach(cleanup)

function Composer({ initial = 'Reunión', maxLength, onSave }: {
  initial?: string; maxLength?: number; onSave?: () => void
}) {
  const [value, setValue] = useState(initial)
  const [formatted, setFormatted] = useState(false)
  return <ObservationEditor value={value} formatted={formatted} onTextChange={setValue}
    onFormatChange={setFormatted} maxLength={maxLength}
    onKeyDown={event => { if (event.ctrlKey && event.key === 'Enter') onSave?.() }} />
}

const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const editor = () => screen.getByRole('textbox') as HTMLTextAreaElement

describe('Edición de observaciones', () => {
  it('solo da formato al activarlo y conserva el texto editable al desactivarlo', () => {
    const { container } = render(<Composer />)
    expect(screen.queryByRole('group')).toBeNull()
    editor().setSelectionRange(0, 7)
    fireEvent.keyDown(editor(), { ctrlKey: true, key: 'b' })
    expect(editor().value).toBe('Reunión')
    click('Formato')
    click('Negrita')
    expect(editor().value).toBe('*Reunión*')
    expect(container.querySelector('strong')?.textContent).toBe('Reunión')
    click('Formato')
    expect(container.querySelector('strong')).toBeNull()
    expect(editor().value).toBe('*Reunión*')
    expect(screen.queryByText('Vista previa')).toBeNull()
  })

  it('respeta el atajo de guardar y permite aplicar cursiva con el teclado', () => {
    const save = vi.fn()
    const { container } = render(<Composer onSave={save} />)
    click('Formato')
    editor().select()
    fireEvent.keyDown(editor(), { ctrlKey: true, key: 'i' })
    expect(container.querySelector('em')?.textContent).toBe('Reunión')
    fireEvent.keyDown(editor(), { ctrlKey: true, key: 'Enter' })
    expect(save).toHaveBeenCalledOnce()
  })

  it.each([['Viñetas', '- '], ['Lista numerada', '1. '], ['Cita', '> ']])('edita líneas con %s', (name, prefix) => {
    render(<Composer initial={'Uno\nDos'} />)
    click('Formato')
    editor().select()
    click(name)
    expect(editor().value).toBe(prefix + 'Uno\n' + (prefix === '1. ' ? '2. ' : prefix) + 'Dos')
  })

  it('respeta el límite al insertar marcadores y permite seguir escribiendo', () => {
    render(<Composer maxLength={8} />)
    click('Formato')
    editor().select()
    click('Tachado')
    expect(editor().value).toBe('Reunión')
    expect(screen.getByRole('alert').textContent).toContain('8 caracteres')
    fireEvent.change(editor(), { target: { value: 'Otra' } })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('permite iniciar una lista en blanco y dar formato a varias líneas', () => {
    const { container } = render(<Composer initial="" />)
    click('Formato')
    click('Viñetas')
    expect(editor().value).toBe('- ')
    fireEvent.change(editor(), { target: { value: 'Lunes\n\nMartes' } })
    editor().select()
    click('Negrita')
    expect(editor().value).toBe('*Lunes*\n\n*Martes*')
    expect(container.querySelectorAll('strong')).toHaveLength(2)
    editor().select()
    click('Negrita')
    expect(editor().value).toBe('Lunes\n\nMartes')
  })

  it('mantiene observaciones antiguas literales y nunca ejecuta HTML', () => {
    const text = '*Entrega* <img src=x onerror="alert(1)">'
    const { container, rerender } = render(<ObservationText text={text} />)
    expect(container.textContent).toBe(text)
    expect(container.querySelector('strong, img')).toBeNull()
    rerender(<ObservationText text={text} formatted />)
    expect(container.querySelector('strong')?.textContent).toBe('Entrega')
    expect(container.querySelector('img')).toBeNull()
    expect(container.textContent).toContain('<img')
  })
})
