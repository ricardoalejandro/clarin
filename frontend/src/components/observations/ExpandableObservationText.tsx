'use client'

import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { ObservationText } from '@/components/observations/ObservationText'

type Props = {
  text: string
  formatted?: boolean
  className: string
  lines?: 2 | 3
  aside?: ReactNode
}

export function ExpandableObservationText({ text, formatted, className, lines = 2, aside }: Props) {
  const id = useId()
  const body = useRef<HTMLParagraphElement>(null)
  const [overflow, setOverflow] = useState(false)
  const [expanded, setExpanded] = useState(false)

  // A long note can fit on a wide screen and overflow once a side panel opens.
  useLayoutEffect(() => {
    const node = body.current
    if (!node) return
    setExpanded(false)
    const measure = () => {
      if (!node.clientHeight) return
      const lineHeight = parseFloat(getComputedStyle(node).lineHeight)
      const clipped = node.scrollHeight > lineHeight * lines + 1
      setOverflow(clipped)
      if (!clipped) setExpanded(false)
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(node)
    return () => observer.disconnect()
  }, [text, formatted, lines])

  // Formatted lists and quotes may contain inline boxes taller than one line.
  const limit = lines === 2 ? 'line-clamp-2 max-h-[2lh]' : 'line-clamp-3 max-h-[3lh]'
  const toggle = overflow && (
    <button type="button" aria-expanded={expanded} aria-controls={id}
      className="min-h-5 rounded text-[11px] font-semibold text-emerald-700 hover:underline focus-visible:ring-2 focus-visible:ring-emerald-600 [@media(pointer:coarse)]:min-h-11"
      onClick={event => { event.stopPropagation(); setExpanded(value => !value) }}>
      {expanded ? 'Ver menos' : 'Ver más'}
    </button>
  )

  return <>
    <p id={id} ref={body} className={`min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere] ${expanded ? '' : limit} ${className}`}>
      <ObservationText text={text} formatted={formatted} />
    </p>
    {aside ? <div className="flex w-[30%] max-w-24 shrink-0 flex-col items-end text-right">
      {aside}
      {toggle}
    </div> : toggle}
  </>
}
