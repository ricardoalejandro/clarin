export const TRUSTED_IDLE_MAX_MINUTES = 30 * 24 * 60

export interface OnlineSession {
  scope: string
  account_id: string
  trusted_device?: boolean
  incognito?: boolean
  idle_timeout_minutes: number
  server_now: string
  idle_expires_at: string
  absolute_expires_at: string
}

export function parseOnlineSession(value: unknown): OnlineSession | null {
  if (!value || typeof value !== 'object') return null
  const session = value as Partial<OnlineSession>
  if (typeof session.scope !== 'string' || !session.scope || typeof session.account_id !== 'string' || !session.account_id) return null
  if ((session.trusted_device !== undefined && typeof session.trusted_device !== 'boolean') ||
      (session.incognito !== undefined && typeof session.incognito !== 'boolean')) return null
  const maxIdle = session.trusted_device === true ? TRUSTED_IDLE_MAX_MINUTES : 24 * 60
  if (typeof session.idle_timeout_minutes !== 'number' || !Number.isInteger(session.idle_timeout_minutes) || session.idle_timeout_minutes < 5 || session.idle_timeout_minutes > maxIdle) return null
  const timestamps = [session.server_now, session.idle_expires_at, session.absolute_expires_at]
  if (timestamps.some(timestamp => typeof timestamp !== 'string' || !Number.isFinite(Date.parse(timestamp)))) return null
  return { ...session } as OnlineSession
}

export function sessionDeadline(session: OnlineSession, receivedAt: number) {
  const idle = Date.parse(session.idle_expires_at)
  const absolute = Date.parse(session.absolute_expires_at)
  return {
    at: receivedAt + Math.min(idle, absolute) - Date.parse(session.server_now),
    reason: idle < absolute ? 'idle' as const : 'expired' as const,
  }
}

// Above 2^31−1 milliseconds, browsers clamp setTimeout to ~1ms. Recheck
// long windows in chunks instead of spinning for the first five days.
export function sessionTimerDelay(ms: number) {
  return Math.min(2_147_483_647, Math.max(1, ms))
}

/** Interstitials and proxy errors cannot prove that a session was revoked. */
export function verifiedSessionDenial(response: Response, body: unknown) {
  return (response.status === 401 || response.status === 403 || response.status === 404)
    && response.headers.get('X-Clarin-Response') === '1'
    && Boolean(response.headers.get('content-type')?.includes('application/json'))
    && (body as { success?: unknown } | null)?.success === false
}
