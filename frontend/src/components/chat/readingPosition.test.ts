import { describe, expect, it } from 'vitest'
import { captureConversationAnchor, restoreConversationAnchor } from './chatExperience'

function at(element: Element, top: number, bottom = top + 40) {
  element.getBoundingClientRect = () => new DOMRect(0, top, 200, bottom - top)
}

function history() {
  const viewport = document.createElement('div')
  viewport.innerHTML = `
    <div data-chat-message-id="hidden"></div>
    <div data-chat-message-id="visible"><time data-chat-day></time><div data-chat-direction="in"></div></div>`
  const row = viewport.querySelector<HTMLElement>('[data-chat-message-id="visible"]')!
  at(viewport, 110, 630)
  at(viewport.firstElementChild!, 40, 106)
  at(row, 98, 170)
  at(row.lastElementChild!, 136, 170)
  viewport.scrollTop = 24
  return { viewport, row }
}

describe('conversation reading position', () => {
  it('keeps the first visible bubble in place when its date moves to the preceding page', () => {
    const { viewport, row } = history()
    const anchor = captureConversationAnchor(viewport, 'one')
    expect(anchor).toEqual({ chatId: 'one', id: 'visible', offset: 26, scrollTop: 24 })
    row.firstElementChild!.remove()
    at(row, 2400)
    expect(restoreConversationAnchor(viewport, anchor, 'one')).toBe('adjusted')
    expect(viewport.scrollTop).toBe(2288)
    at(row, 136.5)
    expect(restoreConversationAnchor(viewport, anchor, 'one')).toBe('aligned')
    expect(viewport.scrollTop).toBe(2288)
  })

  it('waits for a virtual row and follows its message when it becomes part of an album', () => {
    const { viewport, row } = history()
    const anchor = captureConversationAnchor(viewport, 'one')
    row.remove()
    viewport.scrollTop = 620
    expect(restoreConversationAnchor(viewport, anchor, 'one', true)).toBe('missing')
    expect(viewport.scrollTop).toBe(620)
    const album = document.createElement('div')
    album.dataset.chatMessageId = 'other'
    album.dataset.chatAlbumIds = 'other visible'
    at(album, 162)
    viewport.append(album)
    restoreConversationAnchor(viewport, anchor, 'one')
    expect(viewport.scrollTop).toBe(646)
  })

  it.each([false, true])('pins a dated album to the grid even when a detail is open (%s)', expanded => {
    const { viewport, row } = history()
    row.dataset.chatAlbumIds = 'visible sibling'
    if (expanded) {
      const detail = document.createElement('div')
      detail.dataset.chatDirection = 'in'
      at(detail, 420)
      row.append(detail)
    }
    const anchor = captureConversationAnchor(viewport, 'one')
    expect(anchor.offset).toBe(26)
    row.firstElementChild!.remove()
    at(row, 254)
    restoreConversationAnchor(viewport, anchor, 'one')
    expect(viewport.scrollTop).toBe(142)
  })

  it('does not apply the fallback to a different chat', () => {
    const { viewport, row } = history()
    const anchor = captureConversationAnchor(viewport, 'one')
    row.remove()
    viewport.scrollTop = 1730
    restoreConversationAnchor(viewport, anchor, 'two')
    expect(viewport.scrollTop).toBe(1730)
    restoreConversationAnchor(viewport, anchor, 'one')
    expect(viewport.scrollTop).toBe(24)
  })
})
