import { useEffect, useRef, type MouseEvent, type TouchEvent } from 'react'

export function useKanbanCardSelection(enabled: boolean, selecting: boolean, toggle: (shift: boolean) => void, open: () => void) {
  const hold = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  const origin = useRef<{ x: number; y: number } | null>(null)
  const consumed = useRef(false)
  const cancel = () => {
    clearTimeout(hold.current)
    origin.current = null
  }
  useEffect(() => cancel, [enabled])
  return {
    onClick: (event: MouseEvent) => {
      if (consumed.current) { consumed.current = false; return }
      if (enabled && (selecting || event.ctrlKey || event.metaKey || event.shiftKey)) {
        event.preventDefault()
        toggle(event.shiftKey)
      } else if (!selecting) open()
    },
    onTouchStart: (event: TouchEvent) => {
      cancel()
      consumed.current = false
      if (!enabled || selecting || event.touches.length !== 1 ||
          (event.target as Element).closest('button, a, input, textarea, select, [data-no-crm-drag]')) return
      origin.current = { x: event.touches[0].clientX, y: event.touches[0].clientY }
      hold.current = setTimeout(() => { consumed.current = true; toggle(false) }, 420)
    },
    onTouchMove: (event: TouchEvent) => {
      const touch = event.touches[0]
      if (origin.current && (!touch || Math.hypot(touch.clientX - origin.current.x, touch.clientY - origin.current.y) > 8)) cancel()
    },
    onTouchEnd: cancel, onTouchCancel: cancel,
  }
}
