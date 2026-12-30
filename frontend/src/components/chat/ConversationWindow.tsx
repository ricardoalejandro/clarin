import { useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState, type ReactNode, type Ref, type RefObject } from 'react'
import { ChatMediaActive } from './chatInboxSession'
import { defaultRangeExtractor, useVirtualizer, type Range } from '@tanstack/react-virtual'
import type { Chat, Message } from '@/types/chat'
import { isGroupChat } from '@/utils/chatGroups'
import { ChatSenders, type OpenSender } from './ChatSender'
import { groupChatMessages } from './messageGrouping'
import { canonicalChatMediaUrl } from '@/utils/chatMediaUrl'
import { estimateHistoryRow, HISTORY_PAGE_SIZE } from './conversationHistory'
import { albumMember, conversationRows, type AlbumRow } from './mediaAlbums'
import { MediaAlbum } from './MediaAlbum'
import ImageViewer from './ImageViewer'

export type ConversationWindowHandle = { reveal: (id: string, center: boolean) => void }
type Album = { ids: string; grid: ReactNode; detail: boolean }
type Props = {
  ref: Ref<ConversationWindowHandle>
  anchor: RefObject<{ id?: string } | null>
  onVirtualLayout?: () => void
  viewport: RefObject<HTMLDivElement | null>
  rows: Message[]
  chat?: Chat
  active?: boolean
  author?: string
  onOpenSender?: OpenSender
  target?: string
  loadEarlier?: () => void
  children: (message: Message, index: number, album?: Album) => ReactNode
}

// Album membership is a display projection. Viewer selection follows the
// original message ID through prepends, WebSocket changes and virtual unmounts.
export function ConversationWindow({ ref, rows, chat, anchor, onVirtualLayout, viewport, active = true, author, onOpenSender, target, loadEarlier, children }: Props) {
  const isGroup = isGroupChat(chat)
  const groups = useMemo(() => conversationRows(rows, isGroup), [rows, isGroup])
  const [viewId, open] = useState('')
  const [selected, showDetail] = useState<{ id: string; target?: string }>()
  const items = active && viewId ? groups.find(row => row.items && albumMember(row, viewId))?.items : undefined
  const index = items?.findIndex(item => item.id === viewId) ?? -1
  const current = items?.[index]
  useEffect(() => {
    if (viewId && !current) open('')
  }, [viewId, current])

  // A 50-photo page can collapse to one card without any scrollable space.
  // Complete one page boundary automatically and keep explicit pagination
  // available for longer runs. Never advance an unrelated search context.
  const requested = useRef('')
  const leading = groups[0]?.items && active && loadEarlier ? groups[0].first.id : ''
  useEffect(() => {
    if (!leading || rows.length > HISTORY_PAGE_SIZE || requested.current === leading) return
    requested.current = leading
    loadEarlier?.()
  }, [leading, loadEarlier, rows.length])

  const renderRow = (row: AlbumRow) => {
    if (!row.items) return children(row.first, row.index)
    const result = albumMember(row, target)
    const focused = selected && selected.target === target ? albumMember(row, selected.id) : undefined
    const detail = focused ?? result
    const album = {
      ids: row.items.map(item => item.id).join(' '),
      grid: <MediaAlbum items={row.items} isGroup={isGroup} continued={groupChatMessages(rows[row.index - 1], row.first)} author={author} focused={detail} onOpen={open} onCollapse={focused && focused !== result ? () => showDetail(undefined) : undefined} />,
      detail: Boolean(detail),
    }
    return children(detail ?? row.first, row.index, album)
  }

  return <ChatMediaActive.Provider value={active}>
    {leading && <div className="flex justify-center"><button type="button" onClick={loadEarlier} className="min-h-11 rounded-xl bg-white px-3 text-xs font-medium text-emerald-800 shadow-sm hover:bg-emerald-50">Cargar mensajes anteriores</button></div>}
    <ChatSenders chat={chat} rows={rows} onOpenSender={onOpenSender}>
      {groups.length <= 100 ? groups.map(renderRow)
        : <MeasuredRows ref={ref} rows={groups} viewport={viewport} anchor={anchor} onVirtualLayout={onVirtualLayout}>{renderRow}</MeasuredRows>}
    </ChatSenders>
    {current && items && <ImageViewer src={canonicalChatMediaUrl(current.media_url)} isOpen messageId={current.id}
      album={{ items, index, onNavigate: open, onShowMessage: () => {
        showDetail({ id: current.id, target })
        requestAnimationFrame(() => {
          const selected = Array.from(viewport.current?.querySelectorAll<HTMLElement>('[data-chat-message-id]') ?? [])
            .find(element => element.dataset.chatMessageId === current.id)
          selected?.querySelector<HTMLElement>('[data-album-detail]')?.scrollIntoView?.({ block: 'center' })
          selected?.querySelector<HTMLElement>('[data-album-detail] button, [data-album-detail] [tabindex="0"]')?.focus({ preventScroll: true })
        })
      } }}
      onClose={() => open('')} />}
  </ChatMediaActive.Provider>
}

type MeasuredProps = Pick<Props, 'ref' | 'viewport' | 'anchor' | 'onVirtualLayout'> & {
  rows: AlbumRow[]
  children: (row: AlbumRow) => ReactNode
}

function estimate(row: AlbumRow) {
  return row.items ? (row.items.length === 2 ? 235 : 395) : estimateHistoryRow(row.first)
}

function MeasuredRows({ ref, rows, viewport, anchor, onVirtualLayout, children }: MeasuredProps) {
  const virtual = useVirtualizer<HTMLDivElement, HTMLDivElement>({
    count: rows.length,
    getScrollElement: () => viewport.current,
    getItemKey: useCallback((index: number) => rows[index].first.id, [rows]),
    // The first render after a prepend still has the previous scroll offset.
    // Keep a contiguous window around the same message until layout catches up.
    rangeExtractor: useCallback((range: Range) => {
      const id = anchor.current?.id
      if (!id) return defaultRangeExtractor(range)
      const index = rows.findIndex(row => albumMember(row, id))
      if (index < 0) return defaultRangeExtractor(range)
      return defaultRangeExtractor({ ...range, startIndex: index, endIndex: index + range.endIndex - range.startIndex })
    }, [anchor, rows]),
    initialOffset: () => {
      if (anchor.current?.id) {
        let offset = 0
        for (const row of rows) {
          if (albumMember(row, anchor.current.id)) return offset
          offset += estimate(row)
        }
      }
      return viewport.current?.scrollTop || 0
    },
    estimateSize: index => estimate(rows[index]),
    overscan: 10,
  })
  // Row measurements can commit independently of ChatPanel between frames.
  // Recheck the bubble after those commits, before the browser paints.
  useLayoutEffect(() => { onVirtualLayout?.() })
  useImperativeHandle(ref, () => ({
    reveal(id, center) {
      const index = rows.findIndex(row => albumMember(row, id))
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
          {children(rows[item.index])}
        </div>
      ))}
    </div>
  )
}
