import { describe, expect, it } from 'vitest'
import { parseOnlineSession, sessionDeadline, sessionTimerDelay, verifiedSessionDenial } from './onlineSession'

const session = {
  scope: 'opaque', account_id: 'account', idle_timeout_minutes: 10,
  server_now: '2026-11-05T09:00:00Z', idle_expires_at: '2026-11-05T09:10:00Z', absolute_expires_at: '2026-11-06T09:00:00Z',
}

describe('online session deadline', () => {
  it('projects the server deadline onto the local clock', () => {
    expect(parseOnlineSession(session)).toEqual(session)
    expect(sessionDeadline(session, 30_000)).toEqual({ at: 630_000, reason: 'idle' })
    expect(sessionDeadline({ ...session, absolute_expires_at: '2026-11-05T09:01:00Z' }, 30_000)).toEqual({ at: 90_000, reason: 'expired' })
  })

  it('accepts the full rolling window only with explicit server trust', () => {
    const extended = { ...session, idle_timeout_minutes: 43_200, trusted_device: true, incognito: true }
    expect(parseOnlineSession(extended)).toEqual(extended)
    expect(parseOnlineSession({ ...extended, trusted_device: 'true' })).toBeNull()
    expect(parseOnlineSession({ ...extended, trusted_device: false })).toBeNull()
    expect(parseOnlineSession({ ...extended, idle_timeout_minutes: 43_201 })).toBeNull()
    expect(parseOnlineSession({ ...extended, incognito: 'false' })).toBeNull()
    expect(parseOnlineSession({ ...extended, idle_timeout_minutes: 0 })).toBeNull()
  })

  it('limits long timers to the browser maximum and expires absolutely even after a recent interaction', () => {
    const day = 86_400_000
    const now = Date.parse(session.server_now)
    const absolute = new Date(now + 30 * day).toISOString()
    const snapshot = { ...session, idle_expires_at: absolute, absolute_expires_at: absolute }
    expect(sessionDeadline(snapshot, now)).toEqual({ at: now + 30 * day, reason: 'expired' })
    expect(sessionTimerDelay(30 * day)).toBe(2_147_483_647)
    expect(sessionTimerDelay(10_000)).toBe(10_000)
    expect(sessionDeadline({ ...snapshot, server_now: new Date(now + 29 * day).toISOString(),
      idle_expires_at: new Date(now + 59 * day).toISOString() }, now + 29 * day)).toEqual({ at: now + 30 * day, reason: 'expired' })
  })

  it('only accepts a verified denial from the authentication service', () => {
    const response = new Response(null, { status: 401, headers: { 'X-Clarin-Response': '1', 'Content-Type': 'application/json' } })
    expect(verifiedSessionDenial(response, { success: false })).toBe(true)
    expect(verifiedSessionDenial(response, null)).toBe(false)
    expect(verifiedSessionDenial(new Response(null, { status: 403 }), { success: false })).toBe(false)
  })

  it('rejects incomplete and invalid snapshots', () => {
    expect(parseOnlineSession({ ...session, idle_timeout_minutes: 4 })).toBeNull()
    expect(parseOnlineSession({ ...session, idle_expires_at: 'invalid' })).toBeNull()
    expect(parseOnlineSession({ ...session, scope: '' })).toBeNull()
  })
})
