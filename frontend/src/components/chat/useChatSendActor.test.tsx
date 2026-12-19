import { cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { ChatInboxSession } from './chatInboxSession'
import { sendActorIsCurrent, useChatSendActor } from './useChatSendActor'

vi.mock('@/lib/api', () => ({ getOnlineSessionTiming: () => null }))

describe('sender identity', () => {
  beforeEach(() => { completeAuthIdentityChange() })
  afterEach(() => { cleanup(); vi.unstubAllGlobals() })

  it('uses the verified dashboard owner without an extra request and never adopts an old owner after switching', () => {
    const fetcher = vi.fn()
    vi.stubGlobal('fetch', fetcher)
    const owner = { id: 'user', account_id: 'account', scope: getAuthScope(), sessionScope: 'session' }
    const wrapper = ({ children }: { children: ReactNode }) => <ChatInboxSession.Provider value={owner}>{children}</ChatInboxSession.Provider>
    const hook = renderHook(({ scope }) => useChatSendActor(scope), { initialProps: { scope: owner.scope }, wrapper })
    const actor = hook.result.current.actor!
    expect(actor).toEqual({ userId: 'user', accountId: 'account', scope: owner.scope, sessionScope: 'session' })
    expect(sendActorIsCurrent(actor)).toBe(true)
    hook.rerender({ scope: completeAuthIdentityChange() })
    expect(hook.result.current.actor).toBeNull()
    expect(sendActorIsCurrent(actor)).toBe(false)
    expect(fetcher).not.toHaveBeenCalled()
  })

  it('checks /me for a standalone panel and rejects mixed account data', async () => {
    const fetcher = vi.fn()
      .mockResolvedValueOnce(Response.json({ user: { id: 'a', account_id: 'one' }, session: { scope: 'session', account_id: 'two' } }))
      .mockResolvedValueOnce(Response.json({ user: { id: 'b', account_id: 'two' }, session: { scope: 'session', account_id: 'two' } }))
    vi.stubGlobal('fetch', fetcher)
    const hook = renderHook(({ scope }) => useChatSendActor(scope), { initialProps: { scope: getAuthScope() } })
    await waitFor(() => expect(fetcher).toHaveBeenCalledWith('/api/me', expect.objectContaining({ cache: 'no-store' })))
    expect(hook.result.current.actor).toBeNull()
    hook.rerender({ scope: completeAuthIdentityChange() })
    await waitFor(() => expect(hook.result.current.actor).toMatchObject({ userId: 'b', accountId: 'two', sessionScope: 'session' }))
  })
})
