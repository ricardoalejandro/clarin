'use client'

import { useDndMonitor } from '@dnd-kit/core'
import { useEffect, useLayoutEffect, useRef, type ReactNode } from 'react'
import { useKanbanPan } from '@/lib/useKanbanPan'

// At the very edge move at most 720 px/s. A wide board should never
// auto-scroll just because the user is aiming at a nearby column.
export function edgeVelocity(position: number, start: number, end: number) {
  if (position < start || position > end || end <= start) return 0
  const band = Math.min(48, (end - start) / 6)
  const distance = Math.min(position - start, end - position)
  return distance >= band ? 0 : (position < start + band ? -1 : 1) * 720 * (1 - distance / band)
}

// A scroll event can arrive a frame after setting scrollLeft. Ignore that
// echo if the other end has already moved on (fast pan or edge scrolling).
export function kanbanScrollPair(body: HTMLElement, bar: HTMLElement) {
  const mirrored = new Map<HTMLElement, number>()
  const copy = (source: HTMLElement, destination: HTMLElement) => {
    const previous = mirrored.get(source)
    mirrored.delete(source)
    if (previous === source.scrollLeft || Math.abs(source.scrollLeft - destination.scrollLeft) <= .5) return
    destination.scrollLeft = source.scrollLeft
    mirrored.set(destination, destination.scrollLeft)
  }
  return {
    syncBody: () => copy(bar, body),
    syncBar: () => copy(body, bar),
    reset: () => { mirrored.clear(); copy(body, bar) },
  }
}

export default function CrmPipelineViewport({ children }: { children: ReactNode }) {
  const board = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLDivElement>(null)
  const spacer = useRef<HTMLDivElement>(null)
  const stopScrolling = useRef<() => void>(() => {})
  useKanbanPan(board)

  useLayoutEffect(() => {
    const body = board.current!, bar = top.current!, track = spacer.current!
    const { syncBody, syncBar, reset } = kanbanScrollPair(body, bar)
    const measure = () => {
      track.style.width = body.scrollWidth + 'px'
      bar.style.height = body.scrollWidth > body.clientWidth ? '12px' : '0'
      reset()
    }
    const observer = new ResizeObserver(measure)
    observer.observe(body)
    observer.observe(content.current!)
    measure()
    bar.addEventListener('scroll', syncBody)
    body.addEventListener('scroll', syncBar)
    return () => {
      observer.disconnect()
      bar.removeEventListener('scroll', syncBody)
      body.removeEventListener('scroll', syncBar)
    }
  }, [])

  useEffect(() => () => stopScrolling.current(), [])

  // DndKit's default auto-scroller traverses every scrollable ancestor,
  // including the page and the *source* column. Only the board owns X,
  // and only the column under the pointer owns Y. KeyboardSensor handles
  // its own navigation. Keep scrolling even while the pointer is held still.
  useDndMonitor({
    onDragStart({ activatorEvent }) {
      stopScrolling.current()
      if (activatorEvent instanceof KeyboardEvent) return
      let frame = 0
      let last = performance.now()
      let x = -1, y = -1
      const move = (event: MouseEvent | TouchEvent) => {
        const point = 'touches' in event ? event.touches[0] : event
        if (point) { x = point.clientX; y = point.clientY }
      }
      const tick = (time: number) => {
        const body = board.current
        if (!body) return
        const rect = body.getBoundingClientRect()
        const dt = Math.max(0, Math.min(32, time - last)) / 1000
        last = time
        if (x >= rect.left && x < rect.right && y >= rect.top && y < rect.bottom) {
          const hit = document.elementFromPoint(x, y)
          if (hit && body.contains(hit)) {
            const column = hit.closest<HTMLElement>('[data-crm-pipeline-stage]')
            const bounds = column?.getBoundingClientRect()
            const dx = edgeVelocity(x, rect.left, rect.right)
            const dy = bounds ? edgeVelocity(y, bounds.top, bounds.bottom) : 0
            if (dx) body.scrollLeft += dx * dt
            if (dy && column) column.scrollTop += dy * dt
          }
        }
        frame = requestAnimationFrame(tick)
      }
      window.addEventListener('mousemove', move, true)
      window.addEventListener('touchmove', move, true)
      frame = requestAnimationFrame(tick)
      stopScrolling.current = () => {
        cancelAnimationFrame(frame)
        window.removeEventListener('mousemove', move, true)
        window.removeEventListener('touchmove', move, true)
      }
    },
    onDragCancel: () => stopScrolling.current(),
    onDragEnd: () => stopScrolling.current(),
  })

  return (
    <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
      <div ref={top} className="kanban-scroll-top shrink-0 overflow-x-auto overflow-y-hidden overscroll-x-contain">
        <div ref={spacer} className="h-px" />
      </div>
      <div ref={board} className="kanban-scroll min-h-0 flex-1 overflow-x-auto overflow-y-hidden overscroll-x-contain">
        <div ref={content} className="flex h-full w-max min-w-full gap-3">{children}</div>
      </div>
    </div>
  )
}
