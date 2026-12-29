import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  api,
  apiGet,
  apiPost,
  apiBlob,
  apiUpload,
  clearIdleTimeout,
  clearAuthState,
  continueOnlineSession,
  getOnlineSessionNotice,
  getOnlineSessionTiming,
  getTrustedSessionScope,
  subscribeOnlineSessionNotice,
  initIdleTimeout,
  isAuthIdleExpired,
  getLoginNoticeForLogoutReason,
  getLoginRedirectForLogout,
  markAuthSessionDetected,
  markAuthTokenRefreshed,
  retryOnlineSession,
  setSharedWebSocketOfflineSuppressed,
  subscribeWebSocket,
  tryRefreshToken,
  tryRefreshTokenOutcome,
} from './api'
import { beginAuthIdentityChange, completeAuthIdentityChange } from './authScope'
// JSDOM has no Web Locks. Cross-tab cookie serialization is exercised against
// a shared lock manager in authCookieLock.test.ts; these tests own API leases.
vi.mock('./authCookieLock', () => ({ fetchAuthCookie: (url: string, init: RequestInit) => fetch(url, init) }))

class FakeSharedWebSocket {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  static instances: FakeSharedWebSocket[] = []

  readyState = FakeSharedWebSocket.CONNECTING
  onopen: (() => void) | null = null
  onmessage: ((event: MessageEvent) => void) | null = null
  onerror: (() => void) | null = null
  onclose: ((event: CloseEvent) => void) | null = null

  constructor(public readonly url: string) {
    FakeSharedWebSocket.instances.push(this)
  }

  open() {
    this.readyState = FakeSharedWebSocket.OPEN
    this.onopen?.()
  }

  serverClose(code = 1006) {
    this.readyState = FakeSharedWebSocket.CLOSED
    this.onclose?.({ code, wasClean: false } as CloseEvent)
  }

  close() {
    this.readyState = FakeSharedWebSocket.CLOSED
  }

  send() {}
}

const AUTH_REFRESHED_KEY = 'clarin:auth_refreshed_at'
const LAST_ACTIVITY_KEY = 'clarin:last_activity_at'

beforeEach(() => {
  localStorage.clear()
  vi.spyOn(Date, 'now').mockReturnValue(1_750_000_000_000)
})

afterEach(() => {
  setSharedWebSocketOfflineSuppressed(false)
  clearIdleTimeout()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
})

describe('shared general WebSocket lifecycle', () => {
  it('keeps old subscriptions compatible and notifies optional unexpected disconnects', () => {
    vi.stubGlobal('WebSocket', FakeSharedWebSocket)
    FakeSharedWebSocket.instances = []
    localStorage.setItem('token', 'test-session')
    const onDisconnect = vi.fn()
    const unsubscribe = subscribeWebSocket(vi.fn(), vi.fn(), onDisconnect)
    const socket = FakeSharedWebSocket.instances[0]
    expect(socket.url).toMatch(/\/ws$/)
    socket.open()
    socket.serverClose()
    expect(onDisconnect).toHaveBeenCalledWith(expect.objectContaining({ code: 1006, wasClean: false }))
    expect(() => unsubscribe()).not.toThrow()

    const legacyUnsubscribe = subscribeWebSocket(vi.fn())
    expect(FakeSharedWebSocket.instances.length).toBeGreaterThanOrEqual(2)
    expect(() => legacyUnsubscribe()).not.toThrow()
  })

  it('suspends existing realtime connections during local mode and reconnects the same subscriptions afterwards', () => {
    vi.stubGlobal('WebSocket', FakeSharedWebSocket)
    FakeSharedWebSocket.instances = []
    localStorage.setItem('token', 'test-session')
    const unsubscribe = subscribeWebSocket(vi.fn())
    expect(FakeSharedWebSocket.instances).toHaveLength(1)
    const first = FakeSharedWebSocket.instances[0]

    setSharedWebSocketOfflineSuppressed(true)
    expect(first.readyState).toBe(FakeSharedWebSocket.CLOSED)
    subscribeWebSocket(vi.fn())()
    expect(FakeSharedWebSocket.instances).toHaveLength(1)

    setSharedWebSocketOfflineSuppressed(false)
    expect(FakeSharedWebSocket.instances).toHaveLength(2)
    unsubscribe()
  })

  it('keeps canonical JSON on the local interceptor and blocks binary transport while offline', async () => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749998700000')
    localStorage.setItem(LAST_ACTIVITY_KEY, '1749990000000')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ success: true, tasks: [] }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    ))

    setSharedWebSocketOfflineSuppressed(true)

    await expect(apiPost('/api/tasks', { title: 'Local' })).resolves.toMatchObject({
      success: true,
      status: 200,
    })
    await expect(apiBlob('/api/tasks/export')).resolves.toMatchObject({
      success: false,
      status: 503,
    })
    await expect(apiUpload('/api/media/upload', new FormData())).resolves.toMatchObject({
      success: false,
      status: 503,
    })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/tasks')
  })
})

describe('logout navigation', () => {
  it('explains inactivity and expiry on the login route', () => {
    expect(getLoginRedirectForLogout('idle')).toBe('/login?reason=idle')
    expect(getLoginRedirectForLogout('expired')).toBe('/login?reason=expired')
    expect(getLoginRedirectForLogout('manual')).toBe('/login')
  })

  it('renders an explicit notice only for automatic session expiry', () => {
    expect(getLoginNoticeForLogoutReason('idle')).toContain('por inactividad')
    expect(getLoginNoticeForLogoutReason('expired')).toBe('Tu sesión expiró. Inicia sesión nuevamente para continuar.')
    expect(getLoginNoticeForLogoutReason('manual')).toBe('')
    expect(getLoginNoticeForLogoutReason('unexpected')).toBe('')
    expect(getLoginNoticeForLogoutReason(null)).toBe('')
  })
})

describe('auth session evidence', () => {
  it.each(['json', 'blob', 'upload'] as const)('ignores a late 401 from the previous account for %s requests', async kind => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, String(Date.now()))
    let release!: (response: Response) => void
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    const pending = kind === 'json' ? apiGet('/api/synthetic/contact')
      : kind === 'blob' ? apiBlob('/api/synthetic/photo') : apiUpload('/api/synthetic/photo', new FormData())
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce())
    completeAuthIdentityChange()
    release(new Response('{"error":"expired"}', { status: 401 }))
    await expect(pending).resolves.toEqual({ success: false, error: 'Solicitud cancelada' })
    expect(fetchMock).toHaveBeenCalledOnce()
    expect(localStorage.getItem('token')).toBe('cookie-session')
  })

  it('preserves the current account when a previous refresh returns a rejection', async () => {
    localStorage.setItem('token', 'cookie-session')
    let release!: (response: Response) => void
    vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    const pending = tryRefreshTokenOutcome()
    completeAuthIdentityChange()
    release(new Response('{}', { status: 401 }))
    await expect(pending).resolves.toBe('unavailable')
    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBeNull()
  })

  it('does not send a cancelled request after its shared proactive refresh finishes', async () => {
    localStorage.setItem('token', 'cookie-session')
    const controller = new AbortController()
    let release!: (response: Response) => void
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() => new Promise(resolve => { release = resolve }))
    const pending = apiGet('/api/synthetic/contact', { signal: controller.signal })
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalledOnce())
    controller.abort()
    release(new Response('{"success":true}', { status: 200 }))
    await expect(pending).resolves.toEqual({ success: false, error: 'Solicitud cancelada' })
    expect(fetchMock.mock.calls.map(call => call[0])).toEqual(['/api/auth/refresh'])
  })

  it('records a detected cookie session without pretending the access token was refreshed', () => {
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749999999000')

    markAuthSessionDetected()

    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(LAST_ACTIVITY_KEY)).toBe('1750000000000')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1749999999000')
  })

  it('does not create a refresh timestamp when only the cookie session was detected', () => {
    markAuthSessionDetected()

    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBeNull()
  })

  it('records a refresh timestamp only when a token was actually issued', () => {
    markAuthTokenRefreshed()

    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(LAST_ACTIVITY_KEY)).toBe('1750000000000')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1750000000000')
  })

  it('marks a successful refresh response as a real token refresh', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ success: true }),
      { status: 200, headers: { 'Content-Type': 'application/json' } },
    ))

    await expect(tryRefreshToken()).resolves.toBe(true)

    expect(fetchMock).toHaveBeenCalledWith('/api/auth/refresh', expect.objectContaining({
      method: 'POST',
      credentials: 'include',
      signal: expect.any(AbortSignal),
    }))
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1750000000000')
  })

  it('clears stale auth markers when refresh is rejected', async () => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749999999000')
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ success: false }),
      { status: 401, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } },
    ))

    await expect(tryRefreshToken()).resolves.toBe(false)

    expect(localStorage.getItem('token')).toBeNull()
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBeNull()
  })

  it.each([
    ['a 503 response', () => Promise.resolve(new Response(
      JSON.stringify({ success: false, code: 'authorization_unavailable' }),
      { status: 503, headers: { 'Content-Type': 'application/json' } },
    ))],
    ['an interstitial', () => Promise.resolve(new Response('<html>maintenance</html>', { status: 403 }))],
    ['an unmarked API denial', () => Promise.resolve(new Response('{"success":false}', { status: 401,
      headers: { 'Content-Type': 'application/json' } }))],
    ['a malformed response', () => Promise.resolve(new Response('{}', { status: 401,
      headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } }))],
    ['a network failure', () => Promise.reject(new TypeError('network unavailable'))],
  ] as const)('preserves auth markers when refresh has %s', async (_label, refreshResult) => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749999999000')
    localStorage.setItem(LAST_ACTIVITY_KEY, '1750000000000')
    vi.spyOn(globalThis, 'fetch').mockImplementation(refreshResult)

    await expect(tryRefreshTokenOutcome()).resolves.toBe('unavailable')

    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1749999999000')
    expect(localStorage.getItem(LAST_ACTIVITY_KEY)).toBe('1750000000000')
  })

  it.each(['json', 'blob', 'upload'])('keeps the session if a fresh JWT is rejected in a single %s request', async kind => {
    markAuthTokenRefreshed()
    const denied = () => new Response('{"success":false}', { status: 401 })
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(denied())
      .mockResolvedValueOnce(new Response('{"success":true}'))
      .mockResolvedValueOnce(denied())
    const response = kind === 'json' ? await api('/api/example')
      : kind === 'blob' ? await apiBlob('/api/example') : await apiUpload('/api/example', new FormData())
    expect(response).toMatchObject({ success: false, status: 503 })
    expect(fetchMock).toHaveBeenCalledTimes(3)
    expect(localStorage.getItem('token')).toBe('cookie-session')
  })

  it('returns a recoverable 503 instead of logging out when proactive refresh is unavailable', async () => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749998700000')
    localStorage.setItem(LAST_ACTIVITY_KEY, '1750000000000')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ success: false, code: 'authorization_unavailable' }),
      { status: 503, headers: { 'Content-Type': 'application/json' } },
    ))

    await expect(apiPost('/api/whiteboards/board-1/collab-ticket', {})).resolves.toEqual({
      success: false,
      error: 'No se pudo verificar la sesión temporalmente',
      status: 503,
    })

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/auth/refresh')
    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1749998700000')
  })

  it('recovers on the next API attempt after a temporary refresh failure', async () => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749998700000')
    localStorage.setItem(LAST_ACTIVITY_KEY, '1750000000000')
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(
        JSON.stringify({ success: false, code: 'authorization_unavailable' }),
        { status: 503, headers: { 'Content-Type': 'application/json' } },
      ))
      .mockResolvedValueOnce(new Response(
        JSON.stringify({ success: true }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ))
      .mockResolvedValueOnce(new Response(
        JSON.stringify({ success: true, ticket: 'ticket-after-recovery' }),
        { status: 201, headers: { 'Content-Type': 'application/json' } },
      ))

    await expect(apiPost('/api/whiteboards/board-1/collab-ticket', {})).resolves.toMatchObject({
      success: false,
      status: 503,
    })
    await expect(apiPost<{ ticket: string }>('/api/whiteboards/board-1/collab-ticket', {})).resolves.toMatchObject({
      success: true,
      data: { success: true, ticket: 'ticket-after-recovery' },
      status: 201,
    })

    expect(fetchMock.mock.calls.map(call => call[0])).toEqual([
      '/api/auth/refresh',
      '/api/auth/refresh',
      '/api/whiteboards/board-1/collab-ticket',
    ])
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1750000000000')
  })

  it('does not log out from the heartbeat when refresh is temporarily unavailable', async () => {
    vi.useFakeTimers()
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, '1749998700000')
    localStorage.setItem(LAST_ACTIVITY_KEY, '1750000000000')
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(
      JSON.stringify({ success: false, code: 'authorization_unavailable' }),
      { status: 503, headers: { 'Content-Type': 'application/json' } },
    ))

    const { initIdleTimeout } = await import('./api')
    initIdleTimeout()
    await vi.advanceTimersByTimeAsync(5 * 60 * 1000)

    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/auth/refresh')
    expect(fetchMock.mock.calls.some(call => call[0] === '/api/auth/logout')).toBe(false)
    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe('1749998700000')
  })
})

describe('verified access for sensitive JSON operations', () => {
  const endpoint = '/api/ai-bots'
  const json = { 'Content-Type': 'application/json; charset=utf-8' }
  const verified = { ...json, 'X-Clarin-Response': '1' }
  const html = { 'Content-Type': 'text/html; charset=utf-8' }
  const portal = '<html>Private access portal</html>'
  const denial = '{"success":false,"error":"Sin permiso para gestionar asistentes."}'
  const interrupted = { success: false, status: 503, accessInterrupted: true, error: 'No se pudo verificar el acceso a Clarín.' }

  beforeEach(() => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, String(Date.now() - 1000))
  })

  it.each([
    ['HTML 401', 401, portal, html],
    ['HTML 403', 403, portal, html],
    ['HTML 200', 200, portal, html],
    ['empty 401', 401, null, { 'Content-Length': '0' }],
    ['empty marked 401', 401, null, { ...verified, 'Content-Length': '0' }],
    ['unmarked JSON 401', 401, denial, json],
    ['unmarked JSON 403', 403, denial, json],
    ['malformed marked 403', 403, '{"error":"Private access portal"}', verified],
  ] as const)('treats %s as an interruption without relaying the body, refreshing or logging out', async (_, status, body, headers) => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(body, { status, headers }))
    await expect(api(endpoint, { verifyAccess: true })).resolves.toEqual(interrupted)
    expect(fetchMock).toHaveBeenCalledOnce()
    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe(String(Date.now() - 1000))
  })

  it('honors a verified Clarín permission denial', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(denial, { status: 403, headers: verified }))
    await expect(api(endpoint, { verifyAccess: true })).resolves.toEqual({
      success: false, status: 403, data: JSON.parse(denial), error: 'Sin permiso para gestionar asistentes.',
    })
    expect(fetchMock).toHaveBeenCalledOnce()
  })

  it.each(['POST', 'PUT', 'DELETE'])('refreshes a rejected credential without replaying a %s', async method => {
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(denial, { status: 401, headers: verified }))
      .mockResolvedValue(new Response('{"success":true}', { headers: verified }))
    await expect(api(endpoint, { verifyAccess: true, method, body: '{}' })).resolves.toEqual(interrupted)
    expect(fetchMock.mock.calls.map(([url, init]) => [url, init?.method, init?.credentials])).toEqual([
      [endpoint, method, 'include'], ['/api/auth/refresh', 'POST', 'include'],
    ])
    expect(localStorage.getItem(AUTH_REFRESHED_KEY)).toBe(String(Date.now()))
  })

  it.each([
    ['valid account data', 200, '{"account_id":"a"}', json, { success: true, status: 200, data: { account_id: 'a' } }],
    ['a sign-in page', 200, portal, html, interrupted],
    ['an empty rejection', 401, null, { ...verified, 'Content-Length': '0' }, interrupted],
    ['another verified 401', 401, denial, verified, interrupted],
    ['a verified 403', 403, denial, verified, { success: false, status: 403, error: 'Sin permiso para gestionar asistentes.' }],
  ] as const)('rechecks the response when a GET after cookie renewal returns %s', async (_, status, body, headers, expected) => {
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(denial, { status: 401, headers: verified }))
      .mockResolvedValueOnce(new Response('{"success":true}', { headers: verified }))
      .mockResolvedValue(new Response(body, { status, headers }))
    await expect(api(endpoint, { verifyAccess: true })).resolves.toMatchObject(expected)
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([endpoint, '/api/auth/refresh', endpoint])
    expect(localStorage.getItem('token')).toBe('cookie-session')
  })

  it.each(['proactive', 'after a 401'])('stops a mutation if the portal intercepts credential renewal (%s)', async when => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(portal, { status: 401, headers: html }))
    if (when === 'proactive') localStorage.setItem(AUTH_REFRESHED_KEY, String(Date.now() - 30 * 60_000))
    else fetchMock.mockResolvedValueOnce(new Response(denial, { status: 401, headers: verified }))
    await expect(api(endpoint, { verifyAccess: true, method: 'POST', body: '{}' })).resolves.toEqual(interrupted)
    const expected = when === 'proactive' ? ['/api/auth/refresh'] : [endpoint, '/api/auth/refresh']
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(expected)
    expect(localStorage.getItem('token')).toBe('cookie-session')
  })

  it('cancels the original read when the browser changes accounts during renewal', async () => {
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(denial, { status: 401, headers: verified }))
      .mockImplementation(async () => {
        completeAuthIdentityChange()
        return new Response('{"success":true}', { headers: verified })
      })
    await expect(api(endpoint, { verifyAccess: true })).resolves.toEqual({ success: false, error: 'Solicitud cancelada' })
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([endpoint, '/api/auth/refresh'])
  })
})

describe('rate-limited API calls', () => {
  const path = '/api/whiteboards/example/scene'
  const headers = { 'Retry-After': '12' }

  it.each(['{"error":"Espera"}', '', '<html>Busy</html>'])('keeps the wait time with a %j response', async body => {
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(new Response(body, { status: 429, headers }))
    await expect(api(path, { method: 'PUT', body: '{}' })).resolves.toMatchObject({ success: false, status: 429, retryAfter: '12' })
    expect(fetchMock).toHaveBeenCalledOnce()
  })

  it('keeps the wait time on a request retried after refreshing the session', async () => {
    localStorage.setItem('token', 'cookie-session')
    localStorage.setItem(AUTH_REFRESHED_KEY, String(Date.now() - 1000))
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('{}', { status: 401 }))
      .mockResolvedValueOnce(new Response('{"success":true}'))
      .mockResolvedValueOnce(new Response(null, { status: 429, headers }))
    await expect(api(path)).resolves.toMatchObject({ success: false, status: 429, retryAfter: '12' })
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([path, '/api/auth/refresh', path])
  })

  it('does not change the contract of other errors', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(new Response(null, { status: 413, headers }))
    await expect(api(path)).resolves.toEqual({ success: false, status: 413, error: 'Error 413' })
  })
})

describe('account session policy', () => {
  it('returns the exact content version with downloaded utility bytes', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(new Response('saved', { headers: { 'X-Content-Version': '17', 'Content-Type': 'text/plain' } }))
    const result = await apiBlob('/api/utilities/documents/one/content/panel-a', { authMode: 'background' })
    expect(result).toMatchObject({ success: true, contentVersion: '17' })
    const text = await new Promise<string>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(String(reader.result))
      reader.onerror = () => reject(reader.error)
      reader.readAsText(result.blob!)
    })
    expect(text).toBe('saved')
  })
  it('notifies diagnostic readers of the canonical deadline without extending it for utility autosave', async () => {
    clearAuthState()
    completeAuthIdentityChange()
    const listener = vi.fn()
    const unsubscribe = subscribeOnlineSessionNotice(listener)
    const now = Date.now()
    const snapshot = session(now, now + 180 * 60_000)
    snapshot.idle_timeout_minutes = 180
    markAuthSessionDetected(snapshot)
    expect(listener).toHaveBeenCalled()
    const timing = getOnlineSessionTiming()
    expect(timing?.session.idle_timeout_minutes).toBe(180)
    expect(timing?.deadlineAt).toBe(now + 180 * 60_000)
    if (timing) timing.session.idle_timeout_minutes = 5
    expect(getOnlineSessionTiming()?.session.idle_timeout_minutes).toBe(180)
    vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({ success: true })))
    expect((await api('/api/utilities/documents/one/changes', { method: 'POST', body: '{}', authMode: 'background' })).success).toBe(true)
    expect((await apiBlob('/api/utilities/documents/one/content/panel-a', { authMode: 'background' })).success).toBe(true)
    expect(getOnlineSessionTiming()?.deadlineAt).toBe(timing?.deadlineAt)
    clearAuthState()
    expect(getOnlineSessionTiming()).toBeNull()
    unsubscribe()
  })

  it('refreshes background autosave credentials without creating user activity', async () => {
    clearAuthState()
    completeAuthIdentityChange()
    const now = Date.now()
    const snapshot = session(now, now + 180 * 60_000)
    snapshot.idle_timeout_minutes = 180
    markAuthTokenRefreshed(snapshot)
    const deadline = getOnlineSessionTiming()?.deadlineAt
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: 'expired JWT' }), { status: 401 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ success: true, session: snapshot })))
      .mockResolvedValueOnce(new Response(JSON.stringify({ success: true })))
    const result = await api('/api/utilities/documents/one/changes', { method: 'POST', body: '{}', authMode: 'background' })
    expect(result, JSON.stringify({ result, calls: fetchMock.mock.calls.map(([url]) => url) })).toMatchObject({ success: true })
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(['/api/utilities/documents/one/changes', '/api/auth/refresh', '/api/utilities/documents/one/changes'])
    expect(getOnlineSessionTiming()?.deadlineAt).toBe(deadline)
    expect(localStorage.getItem(LAST_ACTIVITY_KEY)).toBeNull()
  })
  function session(now: number, idleAt: number) {
    return {
      scope: 'login-scope-a', account_id: 'account-a', idle_timeout_minutes: 5,
      server_now: new Date(now).toISOString(), idle_expires_at: new Date(idleAt).toISOString(),
      absolute_expires_at: new Date(now + 7 * 86_400_000).toISOString(),
    }
  }

  afterEach(() => clearAuthState())

  it('confines trust to a verified online login, account and identity generation', () => {
    clearAuthState()
    completeAuthIdentityChange()
    const now = Date.now()
    const trusted = { ...session(now, now + 604800000), trusted_device: true, idle_timeout_minutes: 10080 }
    markAuthSessionDetected(trusted)
    initIdleTimeout()
    expect(getTrustedSessionScope('account-a')).toBe('login-scope-a')
    expect(getTrustedSessionScope('account-b')).toBeNull()
    setSharedWebSocketOfflineSuppressed(true)
    expect(getTrustedSessionScope('account-a')).toBeNull()
    setSharedWebSocketOfflineSuppressed(false)
    expect(getTrustedSessionScope('account-a')).toBe('login-scope-a')
    beginAuthIdentityChange()
    expect(getTrustedSessionScope('account-a')).toBeNull()
    completeAuthIdentityChange()
    expect(getTrustedSessionScope('account-a')).toBeNull()
    clearAuthState()
  })

  it('does not grant trust from a storage event or a stale login marker', async () => {
    clearAuthState()
    completeAuthIdentityChange()
    const now = Date.now()
    const shared = session(now, now + 300_000)
    markAuthSessionDetected(shared)
    initIdleTimeout()
    const forged = { ...shared, trusted_device: true, idle_timeout_minutes: 10080 }
    window.dispatchEvent(new StorageEvent('storage', { key: 'clarin:online_session_sync',
      newValue: JSON.stringify({ session: forged, receivedAt: now }) }))
    expect(getTrustedSessionScope('account-a')).toBeNull()
    expect(getOnlineSessionTiming()?.session.idle_timeout_minutes).toBe(5)
    clearAuthState()
    completeAuthIdentityChange()
    localStorage.setItem('clarin:logout_at', 'logged-out')
    const fetchMock = vi.spyOn(globalThis, 'fetch')
    expect(await tryRefreshTokenOutcome()).toBe('expired')
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it('ignores legacy activity on reload after adopting the server deadline', () => {
    const now = Date.now()
    const legacyActivity = String(now - 31 * 60_000)
    localStorage.setItem(LAST_ACTIVITY_KEY, legacyActivity)
    expect(isAuthIdleExpired()).toBe(true)

    markAuthSessionDetected(session(now, now + 60 * 60_000))
    const persisted = localStorage.getItem('clarin:online_session_sync')
    expect(persisted).not.toBeNull()
    expect(localStorage.getItem(LAST_ACTIVITY_KEY)).toBeNull()

    clearAuthState()
    localStorage.setItem('clarin:online_session_sync', persisted!)
    localStorage.setItem(LAST_ACTIVITY_KEY, legacyActivity)
    expect(isAuthIdleExpired()).toBe(false)
  })

  it('uses the server deadline and sends an explicit scope-bound continuation', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_750_000_000_000)
    const now = Date.now()
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response(JSON.stringify({
      success: true, session: session(Date.now(), Date.now() + 300_000),
    })))

    markAuthSessionDetected(session(now, now + 300_000))
    initIdleTimeout()
    await vi.advanceTimersByTimeAsync(239_999)
    expect(getOnlineSessionNotice()).toBe('none')
    await vi.advanceTimersByTimeAsync(1)
    expect(getOnlineSessionNotice()).toBe('warning')
    expect(fetchMock).not.toHaveBeenCalled()

    await expect(continueOnlineSession()).resolves.toBe(true)
    expect(fetchMock).toHaveBeenCalledWith('/api/auth/activity', expect.objectContaining({
      body: JSON.stringify({ interaction: true, scope: 'login-scope-a' }),
    }))
    expect(getOnlineSessionNotice()).toBe('none')
  })

  it('does not extend the deadline on visibility, API traffic, or transient failure', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_750_000_000_000)
    const now = Date.now()
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementation(async () => new Response('{}', { status: 503 }))
    markAuthTokenRefreshed(session(now, now + 61_000))
    initIdleTimeout()
    document.dispatchEvent(new Event('visibilitychange', { bubbles: true }))
    await apiPost('/api/tasks', {})
    await vi.advanceTimersByTimeAsync(61_000)

    expect(getOnlineSessionNotice()).toBe('unavailable')
    expect(fetchMock).toHaveBeenCalledWith('/api/auth/activity', expect.objectContaining({ body: undefined }))
    expect(fetchMock.mock.calls.some(([url]) => url === '/api/auth/logout')).toBe(false)
    expect(localStorage.getItem('token')).toBe('cookie-session')

    fetchMock.mockImplementation(async () => new Response(JSON.stringify({ success: true, session: session(Date.now(), Date.now() + 300_000) })))
    await expect(retryOnlineSession()).resolves.toBe(true)
    expect(getOnlineSessionNotice()).toBe('none')
    expect(fetchMock.mock.lastCall?.[1]?.body).toBeUndefined()
  })

  it('retries a paused session once when connectivity returns without recording activity', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_750_000_000_000)
    const now = Date.now()
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(new Response('NOT AVAILABLE', { status: 403 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ success: true, session: session(now + 61_000, now + 300_000) })))
    markAuthTokenRefreshed(session(now, now + 61_000))
    initIdleTimeout()
    await vi.advanceTimersByTimeAsync(61_000)
    expect(getOnlineSessionNotice()).toBe('unavailable')
    window.dispatchEvent(new Event('online'))
    window.dispatchEvent(new Event('online'))
    await vi.advanceTimersByTimeAsync(1)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(fetchMock.mock.lastCall?.[1]?.body).toBeUndefined()
    expect(getOnlineSessionNotice()).toBe('none')
    expect(localStorage.getItem('token')).toBe('cookie-session')
  })

  it('ignores an old logout event delivered after the browser has signed in again', () => {
    const now = Date.now()
    const logout = JSON.stringify({ at: now - 5000, reason: 'manual' })
    localStorage.setItem('clarin:logout_at', logout)
    markAuthTokenRefreshed(session(now, now + 61_000))
    initIdleTimeout()
    window.dispatchEvent(new StorageEvent('storage', { key: 'clarin:logout_at', newValue: logout }))
    expect(localStorage.getItem('token')).toBe('cookie-session')
    expect(getOnlineSessionTiming()?.session.account_id).toBe('account-a')
  })

  it('discards a bootstrap response from the account active before a tab switch', () => {
    const now = Date.now()
    const current = { ...session(now, now + 300_000), scope: 'login-scope-b', account_id: 'account-b' }
    markAuthTokenRefreshed(current)
    expect(markAuthSessionDetected(session(now - 100, now + 299_900), now - 100)).toBe(false)
    expect(localStorage.getItem('clarin:online_session_sync')).toContain('login-scope-b')
  })

  it('does not refresh or renew a request that outlives its browser identity', async () => {
    const now = Date.now()
    markAuthSessionDetected(session(now, now + 300_000))
    initIdleTimeout()
    let release!: (response: Response) => void
    const fetchMock = vi.spyOn(globalThis, 'fetch').mockImplementationOnce(() => new Promise(resolve => { release = resolve }))

    const pending = continueOnlineSession()
    beginAuthIdentityChange()
    release(new Response('{}', { status: 401 }))

    await expect(pending).resolves.toBe(false)
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual(['/api/auth/activity'])
  })

  it('rechecks a snapshot that reaches its deadline while the response is returned', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_750_000_000_000)
    const now = Date.now()
    const fetchMock = vi.spyOn(globalThis, 'fetch')
      .mockImplementationOnce(async () => new Response(JSON.stringify({ success: true, session: session(Date.now(), Date.now()) })))
      .mockImplementation(async () => new Response('{}', { status: 503 }))
    markAuthSessionDetected(session(now, now + 61_000))
    initIdleTimeout()
    await vi.advanceTimersByTimeAsync(61_000)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(getOnlineSessionNotice()).toBe('unavailable')
  })

  it('returns a recoverable outcome when the refresh request cannot complete', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_750_000_000_000)
    vi.spyOn(globalThis, 'fetch').mockImplementation((_url, options) => new Promise((_resolve, reject) => {
      options?.signal?.addEventListener('abort', () => reject(new DOMException('Timeout', 'AbortError')), { once: true })
    }))
    const outcome = tryRefreshTokenOutcome()
    await vi.advanceTimersByTimeAsync(10_000)
    await expect(outcome).resolves.toBe('unavailable')
  })
})
