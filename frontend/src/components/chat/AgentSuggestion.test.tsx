import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { AgentSuggestion } from './AgentSuggestion'

afterEach(cleanup)

const text = '*Sábado* 👩🏽‍💻 🇵🇪\n- _Una opción_\n> *sin cerrar\nhttps://example.org/a_b\n<b>literal</b>'
function setup(expired=false) {
  const onAction=vi.fn()
  render(<AgentSuggestion draft={{id:'test',text,expires_at:new Date(Date.now()+(expired?-1:1)*90000).toISOString(),
    editable:true,regenerate:true}} account="a" user="u" busy={false} onAction={onAction} onRefresh={vi.fn()}/>)
  return onAction
}

it('copia el formato, edita el original y solo aprueba por acción expresa',()=>{
  const act=setup()
  const bold=screen.getByText('Sábado')
  expect(bold.tagName).toBe('STRONG')
  expect(screen.getByText('Una opción').tagName).toBe('EM')
  expect(screen.getByRole('link')).toHaveAttribute('href','https://example.org/a_b')
  expect(screen.getByRole('img',{name:'🇵🇪'})).toBeVisible()
  expect(bold.parentElement?.querySelector('b')).toBeNull()
  for (const [node,value] of [[bold.parentElement!,text],[bold,'*Sábado*']] as const) {
    const range=document.createRange()
    range.selectNodeContents(node)
    window.getSelection()?.removeAllRanges()
    window.getSelection()?.addRange(range)
    const setData=vi.fn()
    fireEvent.copy(bold,{clipboardData:{setData}})
    expect(setData).toHaveBeenCalledWith('text/plain',value)
  }
  fireEvent.click(screen.getByLabelText('Editar sugerencia'))
  expect(screen.getByRole('textbox')).toHaveValue(text)
  fireEvent.change(screen.getByRole('textbox'),{target:{value:'*Nuevo*'}})
  fireEvent.click(screen.getByLabelText('Cancelar edición'))
  expect(screen.getByText('Sábado')).toBeVisible()
  expect(act).not.toHaveBeenCalled()
  fireEvent.click(screen.getByLabelText('Aprobar y enviar'))
  expect(act).toHaveBeenCalledExactlyOnceWith('approve',undefined)
})
it('al vencer no permite aprobar',()=>{
  const act=setup(true)
  expect(screen.queryByLabelText('Aprobar y enviar')).toBeNull()
  expect(act).not.toHaveBeenCalled()
})

it('permite editar hasta el límite de caracteres sin cortar emojis ni perder los marcadores', () => {
  const act = setup()
  fireEvent.click(screen.getByLabelText('Editar sugerencia'))
  const editor = screen.getByRole('textbox')
  const body = '*Día*' + '😊'.repeat(1195)
  fireEvent.change(editor, { target: { value: body + '!' } })
  expect(screen.getByRole('alert')).toBeVisible()
  expect(screen.getByLabelText('Enviar edición')).toBeDisabled()
  fireEvent.change(editor, { target: { value: body } })
  fireEvent.click(screen.getByLabelText('Enviar edición'))
  expect(act).toHaveBeenCalledExactlyOnceWith('approve', body)
})
