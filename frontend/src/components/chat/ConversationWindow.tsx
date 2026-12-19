import { useCallback, useImperativeHandle, type ReactNode, type Ref, type RefObject } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import type { Message } from '@/types/chat'
import { estimateHistoryRow, initialHistoryOffset } from './conversationHistory'

export type ConversationWindowHandle = { reveal: (id: string, center: boolean) => void }
type Props = {
  ref: Ref<ConversationWindowHandle>
  anchor: RefObject<{ id?: string } | null>
  viewport: RefObject<HTMLDivElement | null>
  rows: Message[]
  children: (message: Message, index: number) => ReactNode
}

// Short histories need no observer or estimated geometry. Longer ones use
// stable message IDs so prepending a page preserves already measured heights.
export function ConversationWindow(props: Props) {
  return props.rows.length <= 100 ? <>{props.rows.map(props.children)}</> : <MeasuredRows {...props} />
}

function MeasuredRows({ ref, rows, viewport, anchor, children }: Props) {
  const virtual = useVirtualizer<HTMLDivElement, HTMLDivElement>({
    count: rows.length,
    getScrollElement: () => viewport.current,
    getItemKey: useCallback((index: number) => rows[index].id, [rows]),
    initialOffset: () => initialHistoryOffset(rows, anchor.current?.id, viewport.current?.scrollTop || 0),
    estimateSize: index => estimateHistoryRow(rows[index]),
    overscan: 10,
  })
  useImperativeHandle(ref, () => ({
    reveal(id, center) {
      const index = rows.findIndex(m => m.id === id || m.message_id === id)
      if (index < 0) return
      const offset = virtual.getOffsetForIndex(index, center ? 'center' : 'start')
      if (offset && viewport.current) viewport.current.scrollTop = offset[0]
    },
  }), [rows, virtual, viewport])
  const items = virtual.getVirtualItems()
  const top = items[0]?.start || 0
  const end = items[items.length - 1]?.end || 0
  return (
    <div data-chat-history-window style={{ paddingTop: top, paddingBottom: Math.max(0, virtual.getTotalSize() - end) }}>
      {items.map(item => (
        <div key={item.key} data-index={item.index} ref={virtual.measureElement} className="flow-root">
          {children(rows[item.index], item.index)}
        </div>
      ))}
    </div>
  )
}
