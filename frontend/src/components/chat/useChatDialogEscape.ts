import { useEffect, useRef, type RefObject } from 'react'
import { chatEscapeOwner } from './chatExperience'

// The conversation, search and details can all be mounted underneath a portal.
// Own Escape before their document listeners, even while a pending send has
// disabled the focused button. The caller can then decline to close safely.
export function useChatDialogEscape(ref: RefObject<HTMLElement | null>, onEscape: () => void) {
  const close = useRef(onEscape)
  close.current = onEscape
  useEffect(() => {
    const handle = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || !ref.current || !chatEscapeOwner()?.contains(ref.current)) return
      event.stopImmediatePropagation()
      if (event.isComposing || event.defaultPrevented) return
      event.preventDefault()
      close.current()
    }
    window.addEventListener('keydown', handle, true)
    return () => window.removeEventListener('keydown', handle, true)
  }, [ref])
}
