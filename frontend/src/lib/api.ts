// API helper for Clarin frontend
import { beginAuthIdentityChange, completeAuthIdentityChange, getAuthScope, isAuthIdentityChanging, isAuthScopeSynchronized, subscribeAuthScope } from '@/lib/authScope'
import { fetchAuthCookie } from '@/lib/authCookieLock'
import { parseOnlineSession, sessionDeadline, sessionTimerDelay, verifiedSessionDenial, type OnlineSession } from './onlineSession'

const API_BASE = process.env.NEXT_PUBLIC_API_URL || ''
const SESSION_MARKER = 'cookie-session'

// ─── Token Refresh ────────────────────────────────────────────────────────────
// Transparently refreshes the JWT when it expires (401), using the httpOnly
// refresh-token cookie. Only one refresh request runs at a time.

export type AuthRefreshOutcome = 'refreshed' | 'expired' | 'unavailable'

let _refreshPromise: Promise<AuthRefreshOutcome> | null = null
let _refreshScope: string | null = null
let _expiredRefreshScope: { request: string; cleared: string } | null = null

function requestIsCurrent(scope: string, signal?: AbortSignal | null) {
  return !signal?.aborted && getAuthScope() === scope
}

function scopeAfterRefresh(scope: string, outcome: AuthRefreshOutcome) {
  return outcome === 'expired' && _expiredRefreshScope?.request === scope
    ? _expiredRefreshScope.cleared : scope
}

const cancelledRequest = () => ({ success: false as const, error: 'Solicitud cancelada' })
// Set only while the canonical UI is backed by the encrypted browser copy.
// Authentication, WebSockets and binary transfers must not bypass the v5
// interceptor during that window.
let _offlineRuntimeActive = false

const IDLE_TIMEOUT_MS = 30 * 60 * 1000 // 30 minutes
const HEARTBEAT_INTERVAL_MS = 5 * 60 * 1000
const ACTIVITY_THROTTLE_MS = 15 * 1000
const ACCESS_TOKEN_REFRESH_MS = 20 * 60 * 1000
const LAST_ACTIVITY_KEY = 'clarin:last_activity_at'
const LOGOUT_EVENT_KEY = 'clarin:logout_at'
const AUTH_REFRESHED_KEY = 'clarin:auth_refreshed_at'
const SESSION_SYNC_KEY = 'clarin:online_session_sync'

type OnlineSessionNotice = 'none' | 'warning' | 'continuing' | 'continue-error' | 'checking' | 'unavailable'
let onlineSession: OnlineSession | null = null
let verifiedAuthScope: string | null = null
let onlineDeadline: ReturnType<typeof sessionDeadline> | null = null
let sessionNotice: OnlineSessionNotice = 'none'
const sessionListeners = new Set<() => void>()

export function subscribeOnlineSessionNotice(listener: () => void) {
  sessionListeners.add(listener)
  return () => { sessionListeners.delete(listener) }
}

export function getOnlineSessionNotice() { return sessionNotice }

/** Safe diagnostic metadata: never exposes cookies or credentials. */
export function getOnlineSessionTiming() {
  return onlineSession && onlineDeadline ? { session: { ...onlineSession }, deadlineAt: onlineDeadline.at } : null
}

/** A local cache hint only. Private content always requires server-side authorization. */
export function getTrustedSessionScope(accountId: string): string | null {
  if (typeof window === 'undefined' || _offlineRuntimeActive || !accountId ||
      !onlineSession?.trusted_device || onlineSession.account_id !== accountId ||
      !onlineDeadline || Date.now() >= onlineDeadline.at || isAuthIdentityChanging() ||
      verifiedAuthScope !== getAuthScope() || hasNewerSessionScope(onlineSession.scope)) return null
  return onlineSession.scope
}

function setSessionNotice(notice: OnlineSessionNotice) {
  if (sessionNotice === notice) return
  sessionNotice = notice
  sessionListeners.forEach(listener => listener())
}

function setOnlineSession(value: unknown, receivedAt = Date.now(), broadcast = true) {
  const next = parseOnlineSession(value)
  if (!next) return
  if (onlineSession?.scope === next.scope && Date.parse(next.server_now) < Date.parse(onlineSession.server_now)) return
  // Storage events can synchronize activity only. They must never grant trust,
  // change modes, replace an account or move an absolute deadline.
  if (!broadcast && (!onlineSession || onlineSession.scope !== next.scope ||
    onlineSession.account_id !== next.account_id || onlineSession.trusted_device !== next.trusted_device ||
    onlineSession.incognito !== next.incognito || onlineSession.idle_timeout_minutes !== next.idle_timeout_minutes ||
    onlineSession.absolute_expires_at !== next.absolute_expires_at)) return
  if (broadcast) verifiedAuthScope = getAuthScope()
  const changed = !onlineSession || next.scope !== onlineSession.scope || next.idle_expires_at !== onlineSession.idle_expires_at
  onlineSession = next
  onlineDeadline = sessionDeadline(next, receivedAt)
  if (changed) sessionListeners.forEach(listener => listener())
  if (typeof window !== 'undefined') {
    localStorage.removeItem(LAST_ACTIVITY_KEY)
    if (broadcast && changed) localStorage.setItem(SESSION_SYNC_KEY, JSON.stringify({ session: next, receivedAt }))
  }
  if (_idleInitialized) scheduleIdleCheck()
}

function readSessionSync(value: string | null) {
  try {
    const envelope = JSON.parse(value || 'null') as { session?: unknown; receivedAt?: number } | null
    const session = parseOnlineSession(envelope?.session)
    if (!session || typeof envelope?.receivedAt !== 'number' || !Number.isFinite(envelope.receivedAt)) return null
    return { session, receivedAt: envelope.receivedAt }
  } catch {
    return null
  }
}

function hasNewerSessionScope(scope: string) {
  const latest = readSessionSync(localStorage.getItem(SESSION_SYNC_KEY))
  return onlineSession?.scope !== scope || Boolean(latest && latest.session.scope !== scope)
}

export type LogoutReason = 'manual' | 'idle' | 'expired'

export function getLoginRedirectForLogout(reason: LogoutReason = 'manual') {
  return reason === 'manual' ? '/login' : `/login?reason=${reason}`
}

export function getLoginNoticeForLogoutReason(reason: string | null) {
  if (reason === 'idle') {
    return 'Tu sesión se cerró por inactividad. Inicia sesión para continuar.'
  }
  if (reason === 'expired') {
    return 'Tu sesión expiró. Inicia sesión nuevamente para continuar.'
  }
  return ''
}

export function clearAuthState() {
  if (typeof window === 'undefined') return
  // Expiry can originate in any online tab. Notify an already-running offline
  // worker without provisioning storage or a profile for ordinary users.
  void invalidateOfflineBeforeIdentityChange().catch(() => {})
  localStorage.removeItem('token')
  localStorage.removeItem('kommo_enabled')
  localStorage.removeItem(LAST_ACTIVITY_KEY)
  localStorage.removeItem(AUTH_REFRESHED_KEY)
  localStorage.removeItem(SESSION_SYNC_KEY)
  onlineSession = null
  verifiedAuthScope = null
  onlineDeadline = null
  sessionListeners.forEach(listener => listener())
  clearIdleTimeout()
}

export async function invalidateOfflineBeforeIdentityChange() {
  if (typeof window === 'undefined') return
  const transitionScope = beginAuthIdentityChange()
  // Both browser-only generations may still exist while v5 replaces the
  // former recovery shell. Invalidate them before any online identity switch
  // so a delayed worker response can never write under the prior actor.
  try {
    if (!isAuthScopeSynchronized()) throw new Error('No se pudo coordinar el cambio de sesión entre pestañas. Libera almacenamiento del navegador y vuelve a intentarlo.')
    const [v4, v5] = await Promise.all([
      import('@/offline-v4/client'),
      import('@/offline-v5/client'),
    ])
    await Promise.all([
      v4.invalidateActiveOfflineSession(),
      v5.invalidateActiveOfflineV5Session(),
      // A refresh already sent may still set its cookie. Complete it before
      // sending the new identity so the new cookie is the final write.
      _refreshPromise,
    ])
    if (getAuthScope() !== transitionScope) throw new DOMException('La sesión cambió durante la operación.', 'AbortError')
    return transitionScope
  } catch (error) {
    // A refused offline barrier precedes every server identity mutation. Keep
    // the still-valid online identity usable; an expiry has already cleared it.
    if (getAuthScope() === transitionScope && localStorage.getItem('token')) completeAuthIdentityChange()
    throw error
  }
}

export function markAuthActivity(force = false) {
  if (typeof window === 'undefined') return
  if (onlineSession) return
  if (!localStorage.getItem('token')) return
  const now = Date.now()
  const previous = Number(localStorage.getItem(LAST_ACTIVITY_KEY) || '0')
  if (!force && previous && now - previous < ACTIVITY_THROTTLE_MS) return
  localStorage.setItem(LAST_ACTIVITY_KEY, String(now))
}

/** Record a valid cookie session without claiming that the access JWT changed. */
export function markAuthSessionDetected(session?: unknown, requestedAt?: number) {
  if (typeof window === 'undefined') return false
  const next = parseOnlineSession(session)
  if (session != null && !next) return false
  if (next && requestedAt !== undefined) {
    const latest = readSessionSync(localStorage.getItem(SESSION_SYNC_KEY))
    if (latest && latest.session.scope !== next.scope && latest.receivedAt >= requestedAt) return false
  }
  setOnlineSession(session)
  localStorage.setItem('token', SESSION_MARKER)
  markAuthActivity(true)
  return true
}

/** Record an endpoint response that issued a fresh access JWT. */
export function markAuthTokenRefreshed(session?: unknown) {
  if (typeof window === 'undefined') return
  markAuthSessionDetected(session)
  localStorage.setItem(AUTH_REFRESHED_KEY, String(Date.now()))
}

export function isAuthIdleExpired() {
  if (typeof window === 'undefined') return false
  if (onlineSession || readSessionSync(localStorage.getItem(SESSION_SYNC_KEY))) return false // The server confirms canonical expiry, including after reload.
  const lastActivity = Number(localStorage.getItem(LAST_ACTIVITY_KEY) || '0')
  return lastActivity > 0 && Date.now() - lastActivity >= IDLE_TIMEOUT_MS
}

export async function logoutFromBrowser(
  reason: LogoutReason = 'manual',
  options: { redirect?: boolean } = {},
) {
  if (typeof window === 'undefined') return
  const scope = onlineSession?.scope
  if (scope && hasNewerSessionScope(scope)) return
  const transitionScope = await invalidateOfflineBeforeIdentityChange()
  if (getAuthScope() !== transitionScope) return
  if (reason === 'manual' || (reason === 'idle' && !scope)) {
    try {
      await fetchAuthCookie(`${API_BASE}/api/auth/logout`, {
        method: 'POST',
        credentials: 'include',
        signal: AbortSignal.timeout(10_000),
      }, transitionScope)
    } catch (error) {
      if ((error as { code?: string })?.code === 'auth_cookie_lock_unavailable') {
        if (getAuthScope() === transitionScope) completeAuthIdentityChange()
        throw error
      }
      // The local state still needs to be cleared even if the network is gone.
    }
  }
  if (getAuthScope() !== transitionScope) return
  clearAuthState()
  localStorage.setItem(LOGOUT_EVENT_KEY, JSON.stringify({ at: Date.now(), reason, scope }))
  if (options.redirect !== false) window.location.href = getLoginRedirectForLogout(reason)
}

export async function tryRefreshTokenOutcome(
  options: { redirectOnIdle?: boolean; onDenied?: (reason: 'idle' | 'expired') => void } = {},
): Promise<AuthRefreshOutcome> {
  const scope = getAuthScope()
  if (isAuthIdentityChanging(scope)) return 'unavailable'
  // A manual exit while disconnected can leave an HttpOnly credential in
  // the browser. Never use it again without a new successful login.
  if (typeof window !== 'undefined' && !localStorage.getItem('token') && localStorage.getItem(LOGOUT_EVENT_KEY)) return 'expired'
  if (isAuthIdleExpired()) {
    // Some credential-preserving callbacks own their allow-listed return path.
    // They still revoke the idle session and clear local auth state, but must
    // navigate only after their bounded sessionStorage state is ready.
    await logoutFromBrowser('idle', { redirect: options.redirectOnIdle !== false })
    return 'expired'
  }
  // Deduplicate concurrent refresh attempts
  if (_refreshPromise) return _refreshScope === scope ? _refreshPromise : 'unavailable'

  const expectedScope = onlineSession?.scope
  if (expectedScope && hasNewerSessionScope(expectedScope)) return 'unavailable'
  _refreshScope = scope
  _expiredRefreshScope = null

  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 10_000)
  _refreshPromise = (async (): Promise<AuthRefreshOutcome> => {
    try {
      const res = await fetchAuthCookie(`${API_BASE}/api/auth/refresh`, {
        method: 'POST',
        credentials: 'include', // sends httpOnly refresh-token cookie
        signal: controller.signal,
      }, scope)
      if (!requestIsCurrent(scope, controller.signal)) return 'unavailable'
      if (!res.ok) {
        if (res.status === 401 || res.status === 403) {
          const denial = await res.json().catch(() => null)
          if (!requestIsCurrent(scope, controller.signal) || !verifiedSessionDenial(res, denial)) return 'unavailable'
          options.onDenied?.(denial.code === 'session_idle_expired' ? 'idle' : 'expired')
          if (expectedScope) {
            if (hasNewerSessionScope(expectedScope)) return 'unavailable'
            // The activity check owns confirmation and the scoped login notice.
            if (_idleInitialized && !sessionProbe) {
              void checkOnlineSession(false)
              return 'unavailable'
            }
            return 'expired'
          }
          clearAuthState()
          _expiredRefreshScope = { request: scope, cleared: getAuthScope() }
          return 'expired'
        }
        return 'unavailable'
      }
      const data = await res.json().catch(() => undefined) as { success?: boolean; session?: unknown } | undefined
      if (!requestIsCurrent(scope, controller.signal)) return 'unavailable'
      if (data?.success) {
        if (data.session != null && !parseOnlineSession(data.session)) return 'unavailable'
        if (expectedScope && hasNewerSessionScope(expectedScope)) return 'unavailable'
        const next = parseOnlineSession(data.session)
        if (expectedScope && next && next.scope !== expectedScope) {
          window.location.replace('/dashboard')
          return 'unavailable'
        }
        markAuthTokenRefreshed(data.session)
        return 'refreshed'
      }
      // A malformed or ambiguous successful response is not proof that the
      // session ended. Preserve it and let a later attempt recover.
      return 'unavailable'
    } catch {
      return 'unavailable'
    }
  })().finally(() => {
    clearTimeout(timeout)
    _refreshPromise = null
    _refreshScope = null
  })

  return _refreshPromise
}

/** Compatibility wrapper for callers that only need to know if refresh succeeded. */
export async function tryRefreshToken(
  options: { redirectOnIdle?: boolean } = {},
): Promise<boolean> {
  return (await tryRefreshTokenOutcome(options)) === 'refreshed'
}

async function refreshAccessTokenIfStale(): Promise<AuthRefreshOutcome> {
  if (typeof window === 'undefined') return 'refreshed'
  if (!localStorage.getItem('token')) return 'refreshed'
  const refreshedAt = Number(localStorage.getItem(AUTH_REFRESHED_KEY) || '0')
  if (refreshedAt && Date.now() - refreshedAt < ACCESS_TOKEN_REFRESH_MS) return 'refreshed'
  return tryRefreshTokenOutcome()
}

let _idleTimer: ReturnType<typeof setTimeout> | null = null
let _heartbeatTimer: ReturnType<typeof setInterval> | null = null
let _idleInitialized = false
let _storageListener: ((event: StorageEvent) => void) | null = null
let _idleAuthUnsubscribe: (() => void) | null = null
const _activityEvents = ['mousemove', 'keydown', 'click', 'touchstart', 'scroll', 'visibilitychange']
const canonicalActivityEvents = ['pointermove', 'pointerdown', 'keydown', 'wheel', 'touchstart', 'visibilitychange']
let activityEvents: string[] = []
let lastReportedActivity = 0
let sessionProbe: { scope: string; interaction: boolean; controller: AbortController; result: Promise<boolean> } | null = null

function getRemainingIdleMs() {
  const lastActivity = Number(localStorage.getItem(LAST_ACTIVITY_KEY) || '0')
  if (!lastActivity) return IDLE_TIMEOUT_MS
  return Math.max(0, IDLE_TIMEOUT_MS - (Date.now() - lastActivity))
}

function scheduleIdleCheck() {
  if (_idleTimer) clearTimeout(_idleTimer)
  if (onlineDeadline) {
    const remaining = onlineDeadline.at - Date.now()
    if (remaining <= 0) {
      if (sessionNotice !== 'unavailable') void checkOnlineSession(false, true)
      return
    }
    const warning = onlineDeadline.reason === 'idle' && remaining <= 60_000
    if (!warning) setSessionNotice('none')
    else if (sessionNotice !== 'continuing' && sessionNotice !== 'continue-error') setSessionNotice('warning')
    _idleTimer = setTimeout(scheduleIdleCheck, sessionTimerDelay(remaining - (!warning && onlineDeadline.reason === 'idle' ? 60_000 : 0)))
    return
  }
  const remaining = getRemainingIdleMs()
  _idleTimer = setTimeout(() => {
    if (isAuthIdleExpired()) {
      void logoutFromBrowser('idle')
      return
    }
    scheduleIdleCheck()
  }, Math.max(remaining, 1000))
}

function handleUserActivity(event: Event) {
  if (onlineSession) {
    if (event.type === 'visibilitychange') {
      if (document.visibilityState === 'visible') scheduleIdleCheck()
      return
    }
    if (!event.isTrusted || !onlineDeadline || Date.now() >= onlineDeadline.at || sessionNotice === 'continuing') return
    if (event.type === 'pointermove' && sessionNotice !== 'none') return
    if (Date.now() - lastReportedActivity >= ACTIVITY_THROTTLE_MS) {
      lastReportedActivity = Date.now()
      void checkOnlineSession(true)
    }
    return
  }
  markAuthActivity()
  scheduleIdleCheck()
}

async function sendActivityHeartbeat() {
  if (typeof window === 'undefined') return
  if (_offlineRuntimeActive) return
  if (!localStorage.getItem('token')) return
  let requestScope = getAuthScope()
  if (isAuthIdentityChanging(requestScope)) return
  if (onlineSession) {
    if (onlineDeadline && Date.now() >= onlineDeadline.at) scheduleIdleCheck()
    else void checkOnlineSession(false)
    return
  }
  if (isAuthIdleExpired()) {
    await logoutFromBrowser('idle')
    return
  }
  const refreshOutcome = await refreshAccessTokenIfStale()
  requestScope = scopeAfterRefresh(requestScope, refreshOutcome)
  if (!requestIsCurrent(requestScope)) return
  if (refreshOutcome === 'expired') {
    await logoutFromBrowser('expired')
    return
  }
  if (refreshOutcome === 'unavailable') return
  try {
    const res = await fetch(`${API_BASE}/api/auth/activity`, {
      method: 'POST',
      credentials: 'include',
    })
    if (!requestIsCurrent(requestScope)) return
    if (res.status === 401) {
      const outcome = await tryRefreshTokenOutcome()
      requestScope = scopeAfterRefresh(requestScope, outcome)
      if (!requestIsCurrent(requestScope)) return
      if (outcome === 'expired') await logoutFromBrowser('expired')
    }
  } catch {
    // Avoid logging out on transient network hiccups; the next API call will validate.
  }
}

function resumeSessionVerification() {
  if (_idleInitialized && !_offlineRuntimeActive && sessionNotice === 'unavailable') void retryOnlineSession()
}

export function initIdleTimeout() {
  if (typeof window === 'undefined' || _idleInitialized || _offlineRuntimeActive) return
  _idleInitialized = true
  if (!onlineSession && !localStorage.getItem(LAST_ACTIVITY_KEY)) markAuthActivity(true)

  activityEvents = onlineSession ? canonicalActivityEvents : _activityEvents
  activityEvents.forEach(evt => window.addEventListener(evt, handleUserActivity, { passive: true }))
  _idleAuthUnsubscribe = subscribeAuthScope(() => {
    if (!onlineSession) return
    sessionProbe?.controller.abort()
    sessionProbe = null
    if (!isAuthIdentityChanging()) {
      if (sessionNotice === 'continuing') setSessionNotice('warning')
      scheduleIdleCheck()
    }
  })
  _storageListener = (event: StorageEvent) => {
    // A suspended tab can receive a backlog spanning logout and a new
    // login. Never let a delayed event clear or replace the newer session.
    if (event.key === SESSION_SYNC_KEY && onlineSession) {
      if (event.newValue !== localStorage.getItem(SESSION_SYNC_KEY)) return
      const incoming = readSessionSync(event.newValue)
      if (!incoming) return
      if (incoming.session.scope !== onlineSession.scope) {
        window.location.replace('/dashboard')
        return
      }
      setOnlineSession(incoming.session, incoming.receivedAt, false)
      return
    }
    if (event.key === LOGOUT_EVENT_KEY) {
      if (localStorage.getItem('token') || event.newValue !== localStorage.getItem(LOGOUT_EVENT_KEY)) return
      let reason = event.newValue?.split(':').pop()
      try {
        const message = JSON.parse(event.newValue || 'null')
        if (message?.scope && onlineSession?.scope !== message.scope) return
        reason = message?.reason || reason
      } catch { /* Support a logout from a tab on the previous frontend build. */ }
      clearAuthState()
      window.location.href = getLoginRedirectForLogout(reason === 'idle' || reason === 'expired' ? reason : 'manual')
      return
    }
    if (event.key === LAST_ACTIVITY_KEY) scheduleIdleCheck()
  }
  window.addEventListener('storage', _storageListener)
  window.addEventListener('online', resumeSessionVerification)
  scheduleIdleCheck()
  _heartbeatTimer = setInterval(() => {
    void sendActivityHeartbeat()
  }, HEARTBEAT_INTERVAL_MS)
}

export function clearIdleTimeout() {
  if (_idleTimer) {
    clearTimeout(_idleTimer)
    _idleTimer = null
  }
  if (_heartbeatTimer) {
    clearInterval(_heartbeatTimer)
    _heartbeatTimer = null
  }
  if (typeof window !== 'undefined') {
    activityEvents.forEach(evt => window.removeEventListener(evt, handleUserActivity))
    if (_storageListener) window.removeEventListener('storage', _storageListener)
    window.removeEventListener('online', resumeSessionVerification)
  }
  _storageListener = null
  _idleAuthUnsubscribe?.()
  _idleAuthUnsubscribe = null
  activityEvents = []
  _idleInitialized = false
  sessionProbe?.controller.abort()
  sessionProbe = null
  lastReportedActivity = 0
  setSessionNotice('none')
}

async function fetchOnlineSession(scope: string, identityScope: string, interaction: boolean, signal: AbortSignal) {
  const request = () => fetch(`${API_BASE}/api/auth/activity`, {
    method: 'POST',
    credentials: 'include',
    headers: { 'Content-Type': 'application/json' },
    body: interaction ? JSON.stringify({ interaction: true, scope }) : undefined,
    signal,
  })
  let response = await request()
  let data = await response.json().catch(() => null)
  if ((response.status === 401 || response.status === 403) && !verifiedSessionDenial(response, data)) return { status: 503, data: null }
  if (response.status === 401 && data?.code !== 'session_idle_expired' && requestIsCurrent(identityScope, signal)) {
    const outcome = await tryRefreshTokenOutcome({ onDenied: reason => {
      if (reason === 'idle') data.code = 'session_idle_expired'
    } })
    if (outcome === 'refreshed' && requestIsCurrent(identityScope, signal)) {
      response = await request()
      data = await response.json().catch(() => null)
      // Another tab can rotate the new access JWT before this retry.
      if ((response.status === 401 || response.status === 403) && (!verifiedSessionDenial(response, data)
        || (response.status === 401 && data?.code !== 'session_idle_expired'))) {
        return { status: 503, data: null }
      }
    } else if (outcome === 'unavailable') {
      return { status: 503, data: null }
    }
  }
  return { status: response.status, data }
}

function checkOnlineSession(interaction: boolean, lock = false): Promise<boolean> {
  const current = onlineSession
  const identityScope = getAuthScope()
  if (!current || _offlineRuntimeActive || isAuthIdentityChanging(identityScope)) return Promise.resolve(false)
  if (lock) setSessionNotice('checking')
  if (sessionProbe?.scope === current.scope) {
    if (!interaction || sessionProbe.interaction) return sessionProbe.result
    return sessionProbe.result.then(() => requestIsCurrent(identityScope) && onlineSession?.scope === current.scope ? checkOnlineSession(true) : false)
  }
  const controller = new AbortController()
  const timeout = setTimeout(() => controller.abort(), 8_000)
  const request = { scope: current.scope, interaction, controller, result: Promise.resolve(false) }
  const stillCurrent = () => requestIsCurrent(identityScope) && onlineSession?.scope === current.scope && sessionProbe === request
  const unavailable = () => {
    if (onlineDeadline && Date.now() >= onlineDeadline.at) setSessionNotice('unavailable')
    else if (sessionNotice === 'continuing') setSessionNotice('continue-error')
  }
  sessionProbe = request
  request.result = (async () => {
    try {
      const { status, data } = await fetchOnlineSession(current.scope, identityScope, interaction, controller.signal)
      if (!stillCurrent()) return false
      if (controller.signal.aborted) { unavailable(); return false }
      const next = parseOnlineSession(data?.session)
      if (status === 409 || hasNewerSessionScope(current.scope) || (next && next.scope !== current.scope)) {
        window.location.replace('/dashboard')
        return false
      }
      if (status === 401 || status === 403) {
        const reason = data?.code === 'session_idle_expired' || (onlineDeadline?.reason === 'idle' && Date.now() >= onlineDeadline.at) ? 'idle' : 'expired'
        clearAuthState()
        localStorage.setItem(LOGOUT_EVENT_KEY, JSON.stringify({ at: Date.now(), reason, scope: current.scope }))
        window.location.replace(getLoginRedirectForLogout(reason))
        return false
      }
      if (status !== 200 || !next) { unavailable(); return false }
      sessionProbe = null
      setOnlineSession(next)
      return true
    } catch {
      if (stillCurrent()) unavailable()
      return false
    } finally {
      clearTimeout(timeout)
      if (sessionProbe === request) sessionProbe = null
    }
  })()
  return request.result
}

// A resource may reject a stale access JWT just rotated in another tab. Do
// not revoke the shared cookie or replay the operation a second time.
function ambiguousAccessRejection() {
  if (_idleInitialized && onlineSession) void checkOnlineSession(false)
  return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
}

export function continueOnlineSession() {
  if (!onlineDeadline || Date.now() >= onlineDeadline.at) return checkOnlineSession(false, true)
  setSessionNotice('continuing')
  return checkOnlineSession(true)
}

export function retryOnlineSession() { return checkOnlineSession(false, true) }

// ─── Version Detection ────────────────────────────────────────────────────────
// Tracks server version from X-Clarin-Version header and notifies listeners
let _latestServerVersion: string | null = null
const _versionListeners = new Set<(version: string) => void>()

export function getLatestServerVersion(): string | null {
  return _latestServerVersion
}

export function onServerVersionChange(cb: (version: string) => void): () => void {
  _versionListeners.add(cb)
  return () => _versionListeners.delete(cb)
}

function checkVersionHeader(res: Response) {
  const serverVersion = res.headers.get('x-clarin-version')
  if (serverVersion && serverVersion !== _latestServerVersion) {
    _latestServerVersion = serverVersion
    _versionListeners.forEach(cb => {
      try { cb(serverVersion) } catch (e) { console.error('Version listener error:', e) }
    })
  }
}

interface FetchOptions extends RequestInit {
  skipAuth?: boolean
  /** For sensitive JSON workflows. An access page is not a permission
   * decision. Never repeat a write after a credential rotation in this mode. */
  verifyAccess?: boolean
  /**
   * Sends the existing cookie credentials without refreshing them or recording
   * activity. Reserved for background authorization probes such as a
   * whiteboard collaboration-ticket retry. `background` retains normal
   * credential refresh and session validation but never records activity;
   * use it for autosave and loading a saved document.
   */
  authMode?: 'active' | 'passive' | 'background'
}

function unverifiedAccess() {
  return { success: false, status: 503, accessInterrupted: true, error: 'No se pudo verificar el acceso a Clarín.' }
}

function accessPage(response: Response) {
  if (response.type === 'opaqueredirect') return true
  const type = response.headers.get('content-type')?.toLowerCase() || ''
  if (response.status === 401 || response.status === 403) {
    return response.headers.get('X-Clarin-Response') !== '1' || !type.includes('application/json')
  }
  // Some access gateways return the sign-in document with HTTP 200.
  return response.ok && (response.redirected || type.includes('text/html'))
}

function rateLimitHeaders(response: Response) {
  return response.status === 429 ? { retryAfter: response.headers?.get?.('Retry-After') ?? null } : {}
}

export async function api<T>(
  endpoint: string,
  options: FetchOptions = {}
): Promise<{ success: boolean; data?: T; error?: string; status?: number; accessInterrupted?: boolean; retryAfter?: string | null }> {
  const { skipAuth = false, authMode = 'active', verifyAccess = false, ...fetchOptions } = options
  const activeAuth = !skipAuth && authMode !== 'passive'
  const recordActivity = !skipAuth && authMode === 'active'
  let requestScope = getAuthScope()
  const isCurrent = () => requestIsCurrent(requestScope, fetchOptions.signal)
  if (!isCurrent() || (activeAuth && isAuthIdentityChanging(requestScope))) return cancelledRequest()

  try {
    if (activeAuth && !_offlineRuntimeActive && isAuthIdleExpired()) {
      await logoutFromBrowser('idle')
      return { success: false, error: 'Sesión expirada por inactividad', status: 401 }
    }

    if (activeAuth && !_offlineRuntimeActive) {
      const refreshOutcome = await refreshAccessTokenIfStale()
      requestScope = scopeAfterRefresh(requestScope, refreshOutcome)
      if (!isCurrent()) return cancelledRequest()
      if (refreshOutcome === 'expired') {
        await logoutFromBrowser('expired')
        return { success: false, error: 'Sesión expirada', status: 401 }
      }
      if (refreshOutcome === 'unavailable') {
        if (verifyAccess) return unverifiedAccess()
        return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
      }
    }
  } catch (error) {
    if (error instanceof Error && error.name === 'AbortError') return cancelledRequest()
    if (verifyAccess) return unverifiedAccess()
    return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
  }

  const headers = new Headers(fetchOptions.headers)
  if (!(fetchOptions.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }

  try {
    const res = await fetch(`${API_BASE}${endpoint}`, {
      ...fetchOptions,
      headers,
      credentials: fetchOptions.credentials ?? 'include',
    })
    if (!isCurrent()) return cancelledRequest()

    if (verifyAccess && accessPage(res)) return unverifiedAccess()
    // Check for server version changes
    checkVersionHeader(res)

    // Handle empty responses (204 No Content, etc.)
    if (res.ok && (res.status === 204 || res.headers.get('content-length') === '0')) {
      return { success: true, data: undefined as unknown as T, status: res.status }
    }

    let data: any
    try {
      data = await res.json()
      if (!isCurrent()) return cancelledRequest()
    } catch {
      if (!isCurrent()) return cancelledRequest()
      // Response body is not JSON (empty or non-JSON)
      if (verifyAccess && (res.status === 401 || res.status === 403)) return unverifiedAccess()
      if (res.ok) return { success: true, data: undefined as unknown as T, status: res.status }
      return { success: false, error: `Error ${res.status}`, status: res.status, ...rateLimitHeaders(res) }
    }

    if (!res.ok) {
      if (verifyAccess && (res.status === 401 || res.status === 403) && !verifiedSessionDenial(res, data)) return unverifiedAccess()
      // Handle 401 - try to refresh token before giving up
      if (res.status === 401 && typeof window !== 'undefined' && activeAuth && !_offlineRuntimeActive) {
        const refreshOutcome = await tryRefreshTokenOutcome()
        requestScope = scopeAfterRefresh(requestScope, refreshOutcome)
        if (!isCurrent()) return cancelledRequest()
        if (refreshOutcome === 'refreshed') {
          if (verifyAccess && (fetchOptions.method || 'GET').toUpperCase() !== 'GET') return unverifiedAccess()
          const retryRes = await fetch(`${API_BASE}${endpoint}`, {
            ...fetchOptions,
            headers,
            credentials: fetchOptions.credentials ?? 'include',
          })
          if (!isCurrent()) return cancelledRequest()
          if (verifyAccess && accessPage(retryRes)) return unverifiedAccess()
          checkVersionHeader(retryRes)
          if (retryRes.ok && (retryRes.status === 204 || retryRes.headers.get('content-length') === '0')) {
            if (recordActivity) markAuthActivity()
            return { success: true, data: undefined as unknown as T, status: retryRes.status }
          }
          const retryData = await retryRes.json().catch(() => undefined) as T & { error?: string } | undefined
          if (!isCurrent()) return cancelledRequest()
          if (verifyAccess && (retryRes.status === 401 || retryRes.status === 403) && !verifiedSessionDenial(retryRes, retryData)) return unverifiedAccess()
          if (retryRes.ok) {
            if (recordActivity) markAuthActivity()
            return { success: true, data: retryData as T, status: retryRes.status }
          }
          if (retryRes.status === 401) return verifyAccess ? unverifiedAccess() : ambiguousAccessRejection()
          return {
            success: false,
            data: retryData as T,
            error: retryData?.error || `Error ${retryRes.status}`,
            status: retryRes.status,
            ...rateLimitHeaders(retryRes),
          }
        } else if (refreshOutcome === 'unavailable') {
          if (verifyAccess) return unverifiedAccess()
          return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
        }
        // Only a verified rejection of the refresh credential ends a session.
        await logoutFromBrowser('expired')
        return { success: false, error: 'Sesión expirada', status: res.status }
      }
      return { success: false, data: data as T, error: data?.error || `Error ${res.status}`, status: res.status, ...rateLimitHeaders(res) }
    }

    if (recordActivity && !_offlineRuntimeActive) markAuthActivity()
    return { success: true, data: data as T, status: res.status }
  } catch (err) {
    if (!isCurrent() || (err instanceof Error && err.name === 'AbortError')) {
      return { success: false, error: 'Solicitud cancelada' }
    }
    console.error('API Error:', err)
    return { success: false, error: 'Error de conexión' }
  }
}

// Convenience methods
export const apiGet = <T>(endpoint: string, options: { signal?: AbortSignal } = {}) => api<T>(endpoint, { method: 'GET', signal: options.signal })

export const apiPost = <T>(endpoint: string, body: unknown) =>
  api<T>(endpoint, {
    method: 'POST',
    body: JSON.stringify(body),
  })

export const apiPut = <T>(endpoint: string, body: unknown) =>
  api<T>(endpoint, {
    method: 'PUT',
    body: JSON.stringify(body),
  })

export const apiPatch = <T>(endpoint: string, body: unknown) =>
  api<T>(endpoint, {
    method: 'PATCH',
    body: JSON.stringify(body),
  })

export const apiDelete = <T>(endpoint: string, body?: unknown) =>
	api<T>(endpoint, {
		method: 'DELETE',
		...(body === undefined ? {} : { body: JSON.stringify(body) }),
	})

export async function apiBlob(endpoint: string, options: { signal?: AbortSignal; method?: string; body?: BodyInit; headers?: HeadersInit; authMode?: 'active' | 'passive' | 'background' } = {}): Promise<{ success: boolean; blob?: Blob; filename?: string; contentVersion?: string; error?: string; status?: number }> {
  if (_offlineRuntimeActive) {
    return { success: false, error: 'Este archivo no forma parte de la copia offline preparada.', status: 503 }
  }
  let requestScope = getAuthScope()
  const isCurrent = () => requestIsCurrent(requestScope, options.signal)
  if (!isCurrent() || isAuthIdentityChanging(requestScope)) return cancelledRequest()
  const request = () => fetch(`${API_BASE}${endpoint}`, {
    credentials: 'include', signal: options.signal, method: options.method, body: options.body, headers: options.headers,
  })
  try {
    let response = await request()
    if (!isCurrent()) return cancelledRequest()
    if (response.status === 401 && !options.signal?.aborted && options.authMode !== 'passive') {
      const refreshOutcome = await tryRefreshTokenOutcome()
      requestScope = scopeAfterRefresh(requestScope, refreshOutcome)
      if (!isCurrent()) return cancelledRequest()
      if (refreshOutcome === 'unavailable') {
        return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
      }
      if (refreshOutcome === 'expired') {
        await logoutFromBrowser('expired')
        return { success: false, error: 'Sesión expirada', status: 401 }
      }
      response = await request()
      if (!isCurrent()) return cancelledRequest()
      if (response.status === 401) return ambiguousAccessRejection()
    }
    if (!response.ok) {
      const payload = await response.json().catch(() => undefined) as { error?: string } | undefined
      if (!isCurrent()) return cancelledRequest()
      return { success: false, error: payload?.error || `No se pudo abrir el archivo (${response.status})`, status: response.status }
    }
    if (!options.authMode || options.authMode === 'active') markAuthActivity()
    const disposition = response.headers.get('content-disposition') || ''
    const filename = disposition.match(/filename="?([^";]+)"?/i)?.[1]
    const blob = await response.blob()
    if (!isCurrent()) return cancelledRequest()
    const contentVersion = response.headers.get('X-Content-Version')
    return { success: true, blob, filename, status: response.status, ...(contentVersion !== null ? { contentVersion } : {}) }
  } catch (error) {
    if (!isCurrent() || (error instanceof Error && error.name === 'AbortError') || options.signal?.aborted) {
      return { success: false, error: 'Solicitud cancelada' }
    }
    return { success: false, error: 'No se pudo descargar la vista previa' }
  }
}

export async function apiUpload<T = any>(endpoint: string, formData: FormData, options: { signal?: AbortSignal } = {}): Promise<{ success: boolean; data?: T; error?: string; status?: number }> {
  if (_offlineRuntimeActive) {
    return { success: false, error: 'Los archivos requieren conexión y no se guardaron.', status: 503 }
  }
  let requestScope = getAuthScope()
  const isCurrent = () => requestIsCurrent(requestScope, options.signal)
  if (!isCurrent() || isAuthIdentityChanging(requestScope)) return cancelledRequest()
  if (isAuthIdleExpired()) {
    try { await logoutFromBrowser('idle') }
    catch (error) {
      if (error instanceof Error && error.name === 'AbortError') return cancelledRequest()
      return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
    }
    return { success: false, error: 'Sesión expirada por inactividad' }
  }

  const doFetch = async () => {
    return fetch(`${API_BASE}${endpoint}`, {
      method: 'POST',
      body: formData,
      credentials: 'include',
      signal: options.signal,
    })
  }

  try {
    let res = await doFetch()
    if (!isCurrent()) return cancelledRequest()
    if (res.status === 401 && typeof window !== 'undefined') {
      const refreshOutcome = await tryRefreshTokenOutcome()
      requestScope = scopeAfterRefresh(requestScope, refreshOutcome)
      if (!isCurrent()) return cancelledRequest()
      if (refreshOutcome === 'refreshed') {
        res = await doFetch()
        if (!isCurrent()) return cancelledRequest()
        if (res.status === 401) return ambiguousAccessRejection()
      } else if (refreshOutcome === 'expired') {
        await logoutFromBrowser('expired')
        return { success: false, error: 'Sesión expirada', status: 401 }
      } else {
        return { success: false, error: 'No se pudo verificar la sesión temporalmente', status: 503 }
      }
    }
    const data = await res.json().catch(() => undefined)
    if (!isCurrent()) return cancelledRequest()
    if (!res.ok) return { success: false, error: (data as any)?.error || `Error ${res.status}`, status: res.status }
    markAuthActivity()
    return { success: true, data: data as T, status: res.status }
  } catch (err) {
    if (!isCurrent() || (err instanceof Error && err.name === 'AbortError')) {
      return { success: false, error: 'Solicitud cancelada' }
    }
    console.error('Upload Error:', err)
    return { success: false, error: 'Error de conexión' }
  }
}

// WebSocket helper with auto-reconnect and exponential backoff
export function createWebSocket(
  onMessage: (data: unknown) => void,
  onConnect?: (send: (data: string) => void) => void
) {
  if (typeof window === 'undefined') return null

  if (_offlineRuntimeActive) return null

  if (!localStorage.getItem('token')) return null

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const wsUrl = `${protocol}//${window.location.host}/ws`

  let ws: WebSocket | null = null
  let reconnectAttempts = 0
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null
  let intentionallyClosed = false

  function connect() {
    if (_offlineRuntimeActive) return
    ws = new WebSocket(wsUrl)

    ws.onopen = () => {
      console.log('WebSocket connected')
      reconnectAttempts = 0
      if (onConnect) {
        onConnect((data: string) => {
          if (ws && ws.readyState === WebSocket.OPEN) ws.send(data)
        })
      }
    }

    ws.onmessage = (event) => {
      try {
        const data = JSON.parse(event.data)
        onMessage(data)
      } catch (err) {
        console.error('WebSocket parse error:', err)
      }
    }

    ws.onerror = () => {
      // Error is logged by the browser natively
    }

    ws.onclose = () => {
      if (intentionallyClosed || _offlineRuntimeActive) return
      const delay = Math.min(1000 * Math.pow(2, reconnectAttempts), 30000)
      reconnectAttempts++
      console.log(`WebSocket reconnecting in ${delay / 1000}s...`)
      reconnectTimer = setTimeout(connect, delay)
    }
  }

  connect()

  // Return proxy that delegates to current ws instance
  return {
    close() {
      intentionallyClosed = true
      if (reconnectTimer) clearTimeout(reconnectTimer)
      if (ws) ws.close()
    },
    get readyState() {
      return ws ? ws.readyState : WebSocket.CLOSED
    },
    send(data: string) {
      if (ws && ws.readyState === WebSocket.OPEN) ws.send(data)
    },
  }
}

// ─── Shared WebSocket Singleton ───────────────────────────────────────────────
// A single WS connection shared across all components. Components subscribe to
// events via callbacks and unsubscribe on unmount. This prevents the
// "WebSocket closed before the connection is established" error caused by
// multiple components each opening/closing their own WS rapidly during navigation.

type WSListener = (data: unknown) => void
type WSConnectListener = (send: (data: string) => void) => void
type WSDisconnectListener = (event: CloseEvent) => void

let _sharedWS: WebSocket | null = null
let _sharedReconnectTimer: ReturnType<typeof setTimeout> | null = null
let _sharedReconnectAttempts = 0
let _sharedIntentionallyClosed = false
let _sharedOfflineSuppressed = false
let _sharedRefCount = 0
let _sharedAuthUnsubscribe: (() => void) | null = null
const _sharedListeners = new Set<WSListener>()
const _sharedConnectListeners = new Set<WSConnectListener>()
const _sharedDisconnectListeners = new Set<WSDisconnectListener>()

function _sharedSend(data: string) {
  if (_sharedWS && _sharedWS.readyState === WebSocket.OPEN) {
    _sharedWS.send(data)
  }
}

// A background tab can still be waiting on the exponential backoff after
// connectivity returns. Consume that one retry, never create a second WS.
function _retrySharedConnection() {
  if (_sharedReconnectTimer === null) return
  clearTimeout(_sharedReconnectTimer)
  _sharedReconnectTimer = null
  if (_sharedRefCount > 0 && !_sharedIntentionallyClosed) _sharedConnect()
}

function _resumeSharedConnection() {
  if (!document.hidden && navigator.onLine) _retrySharedConnection()
}

function _sharedConnect() {
  if (typeof window === 'undefined') return

  if (_sharedOfflineSuppressed) return
  const connectionScope = getAuthScope()
  if (isAuthIdentityChanging(connectionScope)) return

  if (!localStorage.getItem('token')) return

  // Don't create a new connection if one is already open/connecting
  if (_sharedWS && (_sharedWS.readyState === WebSocket.OPEN || _sharedWS.readyState === WebSocket.CONNECTING)) {
    return
  }
  if (_sharedReconnectTimer !== null) {
    clearTimeout(_sharedReconnectTimer)
    _sharedReconnectTimer = null
  }

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
  const wsUrl = `${protocol}//${window.location.host}/ws`

  const connection = new WebSocket(wsUrl)
  _sharedWS = connection
  const current = () => _sharedWS === connection && getAuthScope() === connectionScope && !isAuthIdentityChanging(connectionScope)

  connection.onopen = () => {
    if (!current()) return
    console.log('WebSocket connected')
    _sharedReconnectAttempts = 0
    _sharedConnectListeners.forEach(cb => {
      try { cb(_sharedSend) } catch (e) { console.error('WS connect listener error:', e) }
    })
  }

  connection.onmessage = (event) => {
    if (!current()) return
    try {
      const data = JSON.parse(event.data)
      _sharedListeners.forEach(cb => {
        try { cb(data) } catch (e) { console.error('WS listener error:', e) }
      })
    } catch (err) {
      console.error('WebSocket parse error:', err)
    }
  }

  connection.onerror = () => {
    // Logged natively by the browser
  }

  connection.onclose = (event) => {
    if (!current()) return
    _sharedWS = null
    if (_sharedIntentionallyClosed || _sharedRefCount <= 0) return
    _sharedDisconnectListeners.forEach(cb => {
      try { cb(event) } catch (e) { console.error('WS disconnect listener error:', e) }
    })
    const delay = Math.min(1000 * Math.pow(2, _sharedReconnectAttempts), 30000)
    _sharedReconnectAttempts++
    console.log(`WebSocket reconnecting in ${delay / 1000}s...`)
    _sharedReconnectTimer = setTimeout(_retrySharedConnection, delay)
  }
}

/**
 * Subscribe to the shared WebSocket. Returns an unsubscribe function.
 * The WS connection is opened on first subscribe, closed when all unsubscribe.
 */
export function subscribeWebSocket(
  onMessage: WSListener,
  onConnect?: WSConnectListener,
  onDisconnect?: WSDisconnectListener,
): () => void {
  _sharedListeners.add(onMessage)
  if (onConnect) _sharedConnectListeners.add(onConnect)
  if (onDisconnect) _sharedDisconnectListeners.add(onDisconnect)

  _sharedRefCount++
  if (_sharedRefCount === 1 && typeof window !== 'undefined') {
    window.addEventListener('online', _resumeSharedConnection)
    document.addEventListener('visibilitychange', _resumeSharedConnection)
  }
  _sharedIntentionallyClosed = false
  if (!_sharedAuthUnsubscribe) _sharedAuthUnsubscribe = subscribeAuthScope(() => {
    if (_sharedReconnectTimer) { clearTimeout(_sharedReconnectTimer); _sharedReconnectTimer = null }
    const previous = _sharedWS; _sharedWS = null
    previous?.close()
    _sharedReconnectAttempts = 0
    if (_sharedRefCount > 0) _sharedConnect()
  })

  // Ensure connection is alive
  _sharedConnect()

  // If already connected, fire onConnect immediately
  if (onConnect && _sharedWS && _sharedWS.readyState === WebSocket.OPEN) {
    try { onConnect(_sharedSend) } catch (e) { console.error('WS connect listener error:', e) }
  }

  // Return unsubscribe function
  return () => {
    _sharedListeners.delete(onMessage)
    if (onConnect) _sharedConnectListeners.delete(onConnect)
    if (onDisconnect) _sharedDisconnectListeners.delete(onDisconnect)
    _sharedRefCount--

    if (_sharedRefCount <= 0) {
      _sharedRefCount = 0
      if (typeof window !== 'undefined') {
        window.removeEventListener('online', _resumeSharedConnection)
        document.removeEventListener('visibilitychange', _resumeSharedConnection)
      }
      _sharedAuthUnsubscribe?.(); _sharedAuthUnsubscribe = null
      _sharedIntentionallyClosed = true
      if (_sharedReconnectTimer) {
        clearTimeout(_sharedReconnectTimer)
        _sharedReconnectTimer = null
      }
      if (_sharedWS) {
        _sharedWS.close()
        _sharedWS = null
      }
    }
  }
}

/**
 * Keep the canonical pages mounted while they use their encrypted local data,
 * but prevent their existing realtime subscriptions from leaking a stale
 * online cookie or creating an endless reconnect loop. Restoring online mode
 * reconnects the same subscriptions without forcing a page reload.
 */
export function setSharedWebSocketOfflineSuppressed(suppressed: boolean) {
  _offlineRuntimeActive = suppressed
  if (_sharedOfflineSuppressed === suppressed) return
  _sharedOfflineSuppressed = suppressed
  if (suppressed) {
    _sharedIntentionallyClosed = true
    if (_sharedReconnectTimer) {
      clearTimeout(_sharedReconnectTimer)
      _sharedReconnectTimer = null
    }
    if (_sharedWS) {
      _sharedWS.close()
      _sharedWS = null
    }
    return
  }
  _sharedIntentionallyClosed = false
  if (_sharedRefCount > 0) _sharedConnect()
}

/** Send a message through the shared WebSocket */
export function sendSharedWS(data: string) {
  _sharedSend(data)
}

// Type definitions for API responses
export interface ApiResponse<T> {
  success: boolean
  data?: T
  error?: string
}

export interface Device {
  id: string
  name: string
  phone_number: string
  status: string
  last_seen: string
  created_at: string
}

export interface Chat {
  id: string
  jid: string
  name: string
  last_message: string
  last_message_at: string
  unread_count: number
}

export interface Message {
  id: string
  message_id: string
  from_jid: string
  from_name: string
  body: string
  message_type: string
  media_deleted?: boolean
  is_from_me: boolean
  is_read: boolean
  status: string
  timestamp: string
}

export interface Tag {
  id: string
  account_id: string
  name: string
  color: string
  created_at: string
}

export interface Lead {
  id: string
  jid: string
  contact_id: string | null
  name: string
  last_name: string | null
  short_name: string | null
  phone: string
  email: string
  company: string | null
  age: number | null
  dni: string | null
  birth_date: string | null
  status: string
  notes: string
  tags: string[]
  structured_tags: Tag[] | null
  assigned_to: string
  created_at: string
  updated_at: string
}

export interface Contact {
  id: string
  account_id: string
  device_id: string | null
  jid: string
  phone: string | null
  name: string | null
  custom_name: string | null
  push_name: string | null
  avatar_url: string | null
  avatar_media_asset_id?: string | null
  avatar_source?: 'legacy' | 'whatsapp' | 'manual' | null
  avatar_updated_at?: string | null
  avatar_revision?: number
  email: string | null
  company: string | null
  tags: string[] | null
  structured_tags: Tag[] | null
  notes: string | null
  source: string | null
  is_group: boolean
  created_at: string
  updated_at: string
}

export interface User {
  id: string
  email: string
  name: string
  role: string
}

export interface Account {
  id: string
  name: string
  slug: string
  plan: string
  created_at: string
}

export interface QuickReply {
  id: string
  account_id: string
  shortcut: string
  title: string
  body: string
  created_at: string
  updated_at: string
}
