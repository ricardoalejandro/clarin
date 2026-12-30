import { useLayoutEffect, useRef } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import WhatsAppTextInput, { type WhatsAppTextInputHandle } from '../WhatsAppTextInput'

afterEach(cleanup)

function Caption({ value }: { value: string }) {
  const ref = useRef<WhatsAppTextInputHandle>(null)
  useLayoutEffect(() => {
    ref.current?.setSelection?.({ start: value.length, end: value.length })
  }, [value])
  return <WhatsAppTextInput ref={ref} value={value} onChange={vi.fn()} singleLine />
}

it('positions the caret after an external reply before the next animation frame', () => {
  const view = render(<Caption value="/hora" />)
  const text = 'El sábado a las seis.'
  view.rerender(<Caption value={text} />)
  const editor = screen.getByRole('textbox')
  expect(editor).toHaveFocus()
  const selection = window.getSelection()!
  expect(selection.isCollapsed).toBe(true)
  expect(editor.contains(selection.focusNode)).toBe(true)
  const prefix = selection.getRangeAt(0).cloneRange()
  prefix.setStart(editor, 0)
  expect(prefix.toString()).toBe(text)
})
