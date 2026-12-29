'use client'

import { useId, useState, type KeyboardEvent } from 'react'

export function useTaskPickerKeyboard<T>(options: T[], searching: boolean, choose: (option: T) => void, close: () => void) {
  const listId = useId()
  const [highlighted, setHighlighted] = useState(0)
  const optionId = (index: number) => `${listId}-option-${index}`
  const activeId = !searching && options[highlighted] !== undefined ? optionId(highlighted) : undefined

  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    const { key, nativeEvent, target } = event
    if (key !== 'Enter' && key !== 'Escape' && key !== 'ArrowDown' && key !== 'ArrowUp') return
    event.stopPropagation()
    // La confirmación de texto del IME y los botones enfocados conservan su acción nativa.
    if (nativeEvent.isComposing || nativeEvent.keyCode === 229) return
    if (target instanceof HTMLButtonElement && key !== 'Escape') return
    event.preventDefault()
    if (key === 'Escape') {
      close()
      return
    }
    // No confirmar la lista anterior ni enviar el formulario mientras se filtra o sin resultados.
    if (searching || !options.length) return
    if (key === 'Enter') {
      if (activeId && !event.repeat) choose(options[highlighted])
      return
    }
    const delta = key === 'ArrowDown' ? 1 : -1
    setHighlighted(current => Math.max(0, Math.min(options.length - 1, current + delta)))
  }

  return { listId, optionId, activeId, highlighted, setHighlighted, onKeyDown }
}
