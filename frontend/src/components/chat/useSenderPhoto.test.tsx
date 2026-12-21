import { act, cleanup, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import { ChatInboxSession, ChatMediaActive } from './chatInboxSession'
import { AudioSender, ChatSenders } from './ChatSender'
import type { Chat, Message } from '@/types/chat'
import { useSenderPhoto } from './useSenderPhoto'

const apiBlob = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ apiBlob }))

const scope = { accountId: 'tenant', chatId: 'group', deviceId: 'line', revision: '1' }
const owner = { id: 'actor', account_id: 'tenant', sessionScope: 'first' }
const sender = '123456789@lid'
const photo = () => ({ success: true, status: 200, blob: new Blob(['preview'], { type: 'image/jpeg' }) })
const watched = new Map<Element, IntersectionObserverCallback>()
const create = vi.fn()
const revoke = vi.fn()

type Props = {
  group?: typeof scope | null
  user?: typeof owner | null
  active?: boolean
  senders?: string[]
}

function Avatar({ group, jid }: { group: typeof scope | null; jid?: string }) {
  const { ref, src } = useSenderPhoto(group && { ...group, kind: 'group', jid })
  return <span ref={ref}>{src && <img src={src} alt="" />}</span>
}

function Fixture({ group = scope, user = owner, active = true, senders = [sender] }: Props) {
  return <ChatInboxSession.Provider value={user}>
    <ChatMediaActive.Provider value={active}>
      {senders.map((jid, i) => <Avatar key={i} group={group} jid={jid} />)}
    </ChatMediaActive.Provider>
  </ChatInboxSession.Provider>
}

function intersect(visible = true, nodes = Array.from(watched.keys())) {
  act(() => {
    for (const node of nodes) watched.get(node)?.([{ target: node, isIntersecting: visible } as IntersectionObserverEntry], {} as IntersectionObserver)
  })
}
async function elapse(ms = 120) {
  await act(() => vi.advanceTimersByTimeAsync(ms))
}

beforeEach(() => {
  vi.useFakeTimers()
  apiBlob.mockReset().mockResolvedValue(photo())
  vi.spyOn(URL, 'createObjectURL').mockImplementation(create.mockReset().mockImplementation(() => 'blob:photo-' + create.mock.calls.length))
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(revoke.mockReset())
  vi.stubGlobal('IntersectionObserver', class {
    constructor(private notify: IntersectionObserverCallback) {}
    observe(node: Element) { watched.set(node, this.notify) }
    unobserve(node: Element) { watched.delete(node) }
    disconnect() { watched.clear() }
  })
})

afterEach(() => {
  cleanup()
  completeAuthIdentityChange()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

it('does not query inactive, unverified, invalid or invisible participants', async () => {
  const view = render(<Fixture active={false} />)
  expect(watched.size).toBe(0)
  for (const props of [
    { user: null }, { user: { ...owner, account_id: 'other' } }, { group: null },
    { group: { ...scope, deviceId: '' } }, { group: { ...scope, chatId: '..' } },
    { senders: ['', 'a@lid', '123@g.us', '123@broadcast', '../123@lid', '123%40lid', '123@s.whatsapp.net?other'] },
  ]) {
    view.rerender(<Fixture {...props} />)
    expect(watched.size).toBe(0)
  }
  view.rerender(<Fixture />)
  await elapse(1000)
  intersect()
  await elapse(119)
  intersect(false)
  await elapse(1000)
  expect(apiBlob).not.toHaveBeenCalled()
})

it('shares the verified line preview across sent notes, never using the recipient or a previous binding', async () => {
  const direct: Chat = {
    id: 'private', account_id: owner.account_id, device_id: 'line', name: 'Ana', jid: '12000001@s.whatsapp.net',
    binding_state: 'verified_continuity', contact_avatar_url: '/recipient.jpg', last_message: '', last_message_at: '', unread_count: 0,
  }
  const note: Message = {
    id: 'note', message_id: 'note', chat_id: direct.id, account_id: owner.account_id, device_id: 'line',
    message_type: 'audio', audio_ptt: true, is_from_me: true, status: 'sent', is_read: true, timestamp: '',
  }
  const show = (chat: Chat, row = note) => <ChatInboxSession.Provider value={owner}>
    <ChatSenders chat={chat} rows={[row]}>
      <AudioSender message={row} /><AudioSender message={{ ...row, id: 'next' }} />
    </ChatSenders>
  </ChatInboxSession.Provider>
  const view = render(show(direct))
  const images = () => Array.from(view.container.querySelectorAll('img'), img => img.getAttribute('src'))
  expect(images()).toEqual([])
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledOnce()
  expect(apiBlob.mock.calls[0][0]).toBe('/api/chats/private/line-avatar?device_id=line&binding_revision=0')
  expect(images()).toEqual(['blob:photo-1', 'blob:photo-1'])
  for (const invalid of [show({ ...direct, binding_state: 'conflict' }), show({ ...direct, binding_state: undefined }),
    show({ ...direct, binding_revision: -1 }), show({ ...direct, identity_pending: true }),
    show({ ...direct, device_id: 'other' }), show({ ...direct, account_id: 'other' }), show(direct, { ...note, chat_id: 'different' })]) {
    view.rerender(invalid)
    expect(images()).toEqual([])
    expect(watched.size).toBe(0)
  }
  view.rerender(show({ ...direct, binding_revision: 3 }))
  expect(images()).toEqual([])
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
  expect(apiBlob.mock.calls[1][0]).toContain('binding_revision=3')
  expect(images()).toEqual(['blob:photo-2', 'blob:photo-2'])
  view.rerender(show(direct, { ...note, is_from_me: false }))
  expect(images()).toEqual(['/recipient.jpg', '/recipient.jpg'])
})

it('shares one read and one object URL across the group row, audio and history remount', async () => {
  const view = render(<Fixture senders={[sender, '123456789:2@lid']} />)
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledExactlyOnceWith(
    '/api/chats/group/group/participants/123456789%40lid/avatar?preview=true&device_id=line',
    { authMode: 'passive', signal: expect.any(AbortSignal) },
  )
  expect(Array.from(view.container.querySelectorAll('img'), image => image.src)).toEqual(['blob:photo-1', 'blob:photo-1'])
  view.unmount()
  const second = render(<Fixture />)
  intersect()
  expect(second.container.querySelector('img')).toHaveAttribute('src', 'blob:photo-1')
  expect(apiBlob).toHaveBeenCalledOnce()
  second.unmount()
  await elapse(300_001)
  expect(revoke).toHaveBeenCalledWith('blob:photo-1')
  render(<Fixture />)
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
})

it('aborts after the last consumer leaves, including an inactive panel and hidden tab', async () => {
  apiBlob.mockImplementation(() => new Promise(() => {}))
  const view = render(<Fixture senders={[sender, sender]} />)
  const [first, second] = Array.from(watched.keys())
  intersect()
  await elapse()
  const signal: AbortSignal = apiBlob.mock.calls[0][1].signal
  intersect(false, [first])
  expect(signal.aborted).toBe(false)
  intersect(false, [second])
  expect(signal.aborted).toBe(true)
  intersect()
  await elapse()
  view.rerender(<Fixture active={false} />)
  expect(apiBlob.mock.calls[1][1].signal.aborted).toBe(true)
  view.rerender(<Fixture />)
  intersect()
  await elapse()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  act(() => { document.dispatchEvent(new Event('visibilitychange')) })
  expect(apiBlob.mock.calls[2][1].signal.aborted).toBe(true)
  expect(watched.size).toBe(0)
})

it('reserves at most two low-priority slots and skips obsolete queued participants', async () => {
  const responses: (() => void)[] = []
  apiBlob.mockImplementation(() => new Promise(resolve => responses.push(() => resolve(photo()))))
  const senders = Array.from({ length: 100 }, (_, i) => (10000000 + i) + '@s.whatsapp.net')
  render(<Fixture senders={senders} />)
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
  intersect(false, Array.from(watched.keys()).slice(2, 99))
  await act(async () => responses[0]())
  expect(apiBlob).toHaveBeenCalledTimes(3)
  expect(apiBlob.mock.calls[2][0]).toContain('10000099%40s.whatsapp.net')
  await act(async () => { responses[1](); responses[2]() })
  expect(create).toHaveBeenCalledTimes(3)
})

it.each([403, 404])('remembers HTTP %i without polling and permits a later visible request', async status => {
  apiBlob.mockResolvedValueOnce({ success: false, status })
  const view = render(<Fixture />)
  intersect()
  await elapse()
  intersect(false)
  intersect()
  await elapse(60_001)
  expect(apiBlob).toHaveBeenCalledOnce()
  expect(view.container.querySelector('img')).toBeNull()
  intersect(false)
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
  expect(view.container.querySelector('img')).toHaveAttribute('src', 'blob:photo-1')
})

it('does not cache a network failure or treat it as a private avatar', async () => {
  apiBlob.mockResolvedValueOnce({ success: false, status: 503 })
  render(<Fixture />)
  intersect()
  await elapse(15_000)
  expect(apiBlob).toHaveBeenCalledOnce()
  intersect(false)
  intersect()
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
  expect(create).toHaveBeenCalledOnce()
})

it('isolates revisions, groups, lines, accounts, operators and sessions without flashing stale bytes', async () => {
  const view = render(<Fixture />)
  const cases: Props[] = [
    { group: { ...scope, revision: '2' } }, { group: { ...scope, chatId: 'newGroup' } },
    { group: { ...scope, deviceId: 'newLine' } }, { user: { ...owner, id: 'another' } },
    { user: { ...owner, sessionScope: 'another-session' } },
    { user: { ...owner, account_id: 'other' }, group: { ...scope, accountId: 'other' } }, {},
  ]
  intersect()
  await elapse()
  for (const props of cases) {
    view.rerender(<Fixture {...props} />)
    expect(view.container.querySelector('img')).toBeNull()
    intersect()
    await elapse()
    expect(view.container.querySelector('img')).toHaveAttribute('src', 'blob:photo-' + create.mock.calls.length)
  }
  expect(apiBlob).toHaveBeenCalledTimes(cases.length + 1)
  act(() => { beginAuthIdentityChange() })
  expect(view.container.querySelector('img')).toBeNull()
  expect(revoke).toHaveBeenCalledTimes(create.mock.calls.length)
})

it('ignores stale bytes after a session change even if the transport ignores abort', async () => {
  let finish!: () => void
  apiBlob.mockImplementationOnce(() => new Promise(resolve => { finish = () => resolve(photo()) }))
  const view = render(<Fixture />)
  intersect()
  await elapse()
  act(() => { beginAuthIdentityChange() })
  expect(apiBlob.mock.calls[0][1].signal.aborted).toBe(true)
  await act(async () => finish())
  expect(view.container.querySelector('img')).toBeNull()
  expect(create).not.toHaveBeenCalled()
})

it('revalidates an expired avatar for both consumers when another row becomes visible', async () => {
  const view = render(<Fixture senders={[sender, sender]} />)
  const [first, second] = Array.from(watched.keys())
  intersect(true, [first])
  await elapse(300_500)
  expect(apiBlob).toHaveBeenCalledOnce()
  intersect(true, [second])
  expect(revoke).toHaveBeenCalledWith('blob:photo-1')
  await elapse()
  expect(apiBlob).toHaveBeenCalledTimes(2)
  expect(Array.from(view.container.querySelectorAll('img'), image => image.src)).toEqual(['blob:photo-2', 'blob:photo-2'])
})

it('rechecks intersection after the tab is shown again instead of fetching hidden history', async () => {
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  render(<Fixture senders={[sender, '777@lid']} />)
  await elapse(200)
  expect(apiBlob).not.toHaveBeenCalled()
  hidden.mockReturnValue(false)
  act(() => { document.dispatchEvent(new Event('visibilitychange')) })
  await elapse(200)
  expect(apiBlob).not.toHaveBeenCalled()
  intersect(true, [Array.from(watched.keys())[1]])
  await elapse()
  expect(apiBlob).toHaveBeenCalledOnce()
  expect(apiBlob.mock.calls[0][0]).toContain('777%40lid')
})
