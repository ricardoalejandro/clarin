import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import InboxSearchResults from './InboxSearchResults'
import { SearchHighlight, highlightFormattedText } from './chatSearchText'

const props = () => ({
  account: { current: 'mine' },
  query: 'ines-munoz',
  parameters: () => new URLSearchParams({ search: 'ines-munoz', device_ids: 'lineA', unread_only: 'true' }),
  showContacts: false,
  contactIds: new Set(['linked']),
  removed: new Set(['removed']),
  onMessage: vi.fn(),
  onContact: vi.fn(),
  onDenied: vi.fn(),
})
const hit = { id: 'one', chat_id: 'chat', name: 'Persona A', snippet: '😀 ¡INE\u0301S, Muñoz!', timestamp: '2025-01-01T00:00:00Z' }
const reply = (data: object) => Response.json({ success: true, account_id: 'mine', ...data })

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('Inbox search', () => {
  it('preserves visible punctuation, format and accents while highlighting matched phrases', () => {
    const { container } = render(<>
      {highlightFormattedText(<a href="/safe">{hit.snippet}</a>, 'ines munoz')}
      <SearchHighlight text="+51 902-18" query="ines 51 902" />
    </>)
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/safe')
    expect(container.querySelector('a')?.textContent).toBe(hit.snippet)
    expect(Array.from(container.querySelectorAll('mark'), node => node.textContent)).toEqual(['INE\u0301S, Muñoz', '51 902'])
  })

  it('opens a message without loading contacts, retaining line filters and cursor across pages', async () => {
    const options = props()
    const get = vi.fn(async (input: string) => input.includes('cursor=')
      ? reply({ messages: [hit, { ...hit, id: 'two', name: 'Persona B' }] })
      : reply({ messages: [hit, { ...hit, id: 'skip', chat_id: 'removed' }], next_cursor: 'next' }))
    vi.stubGlobal('fetch', get)
    render(<InboxSearchResults {...options} />)
    fireEvent.click(await screen.findByRole('button', { name: /Persona A/ }))
    expect(options.onMessage).toHaveBeenCalledWith(hit)
    fireEvent.click(screen.getByRole('button', { name: 'Ver más mensajes' }))
    await screen.findByText('Persona B')
    expect(screen.getAllByText('Persona A')).toHaveLength(1)
    expect(get).toHaveBeenCalledTimes(2)
    const url = new URL(get.mock.calls[1][0], 'http://localhost')
    expect(url.pathname).toBe('/api/chats/messages/search')
    expect(Object.fromEntries(url.searchParams)).toMatchObject({ cursor: 'next', device_ids: 'lineA', unread_only: 'true', limit: '20' })
  })

  it('only requests contacts at two letters and omits identities already in the chat list', async () => {
    const options = props()
    const contact = { id: 'candidate', name: 'Inés', phone: '12345' }
    const get = vi.fn(async () => reply({ contacts: [contact, { ...contact, id: 'linked' }] }))
    vi.stubGlobal('fetch', get)
    render(<InboxSearchResults {...options} query="in" showContacts />)
    fireEvent.click(await screen.findByRole('button', { name: /Nuevo chat/ }))
    expect(options.onContact).toHaveBeenCalledWith(contact)
    expect(get).toHaveBeenCalledTimes(1)
    expect(options.onMessage).not.toHaveBeenCalled()
  })

  it('never renders a message from another account and cancels stale requests', async () => {
    const get = vi.fn(async (_input: string, _init: RequestInit) => reply({ messages: [hit], account_id: 'foreign' }))
    vi.stubGlobal('fetch', get)
    const { unmount } = render(<InboxSearchResults {...props()} />)
    await screen.findByRole('alert')
    expect(screen.queryByText('Persona A')).toBeNull()
    unmount()
    expect(get.mock.calls[0][1].signal?.aborted).toBe(true)
  })
})
