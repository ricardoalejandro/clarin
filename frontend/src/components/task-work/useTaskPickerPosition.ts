'use client'

import { useLayoutEffect, useState, type CSSProperties } from 'react'

export function useTaskPickerPosition(open: boolean, triggerRef: React.RefObject<HTMLButtonElement | null>, minWidth = 280, maxHeight = 360) {
  const [style, setStyle] = useState<CSSProperties>({})
  useLayoutEffect(() => {
    if (!open) return
    const position = () => {
      const rect = triggerRef.current?.getBoundingClientRect()
      if (!rect) return
      const viewport = window.visualViewport
      const viewportLeft = viewport?.offsetLeft || 0
      const viewportTop = viewport?.offsetTop || 0
      const viewportWidth = viewport?.width || window.innerWidth
      const viewportHeight = viewport?.height || window.innerHeight
      const horizontalMargin = Math.min(12, Math.max(0, viewportWidth / 2))
      const verticalMargin = Math.min(12, Math.max(0, viewportHeight / 2))
      const availableWidth = Math.max(0, viewportWidth - horizontalMargin * 2)
      const availableHeight = Math.max(0, viewportHeight - verticalMargin * 2)
      const width = Math.min(Math.max(minWidth, rect.width), availableWidth)
      const left = Math.max(viewportLeft + horizontalMargin, Math.min(rect.left, viewportLeft + viewportWidth - width - horizontalMargin))
      const topLimit = viewportTop + verticalMargin
      const bottomLimit = viewportTop + viewportHeight - verticalMargin
      const roomBelow = bottomLimit - rect.bottom - 6
      const roomAbove = rect.top - 6 - topLimit
      const openAbove = roomBelow < Math.min(260, maxHeight) && roomAbove > roomBelow
      const panelHeight = Math.min(maxHeight, availableHeight, Math.max(180, openAbove ? roomAbove : roomBelow))
      // Anchor the edge next to the control. A short menu should not float
      // away from its trigger just because it has a generous maximum height.
      const attachAbove = openAbove && rect.top <= bottomLimit
      const top = attachAbove ? undefined : Math.max(topLimit, Math.min(rect.bottom + 6, bottomLimit - panelHeight))
      const bottom = attachAbove ? window.innerHeight - Math.min(bottomLimit, Math.max(rect.top - 6, topLimit + panelHeight)) : undefined
      setStyle(previous => previous.left === left && previous.top === top && previous.bottom === bottom && previous.width === width && previous.maxHeight === panelHeight
        ? previous
        : { left, top, bottom, width, maxHeight: panelHeight })
    }
    position()
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position, true)
    window.visualViewport?.addEventListener('resize', position)
    window.visualViewport?.addEventListener('scroll', position)
    return () => {
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position, true)
      window.visualViewport?.removeEventListener('resize', position)
      window.visualViewport?.removeEventListener('scroll', position)
    }
  }, [open, triggerRef, minWidth, maxHeight])
  return style
}
