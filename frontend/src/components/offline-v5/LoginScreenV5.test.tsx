import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  replace: vi.fn(),
  navigateOnline: vi.fn(),
  unlock: vi.fn(),
  select: vi.fn(),
  fallback: vi.fn(),
  replaceOnlineLogin: vi.fn(),
  hasAnyPreparedCopy: vi.fn(),
  hasPreparedCopyForUsername: vi.fn(),
  dismissFallback: vi.fn(),
  subscribe: vi.fn(),
  lock: vi.fn(),
  invalidate: vi.fn(),
  beginOnline: vi.fn(),
  cancelOnline: vi.fn(),
  completeOnline: vi.fn(),
  markAuthTokenRefreshed: vi.fn(),
  hasWorkerRegistration: vi.fn(),
  storeExpectation: vi.fn(),
  runtimeActive: false,
  runtimeMode: 'online' as 'online' | 'locked',
  workerMode: 'online' as 'online' | 'offline',
  expectation: null as null | { version: 3; user_id: string; account_id: string; issued_at: number },
}))

vi.mock('next/navigation', () => ({ useRouter: () => ({ push: mocks.push, replace: mocks.replace, refresh: vi.fn() }) }))
vi.mock('@/lib/onlineLoginNavigation', () => ({ navigateAfterOnlineLogin: mocks.navigateOnline }))
vi.mock('next/script', () => ({ default: () => null }))
vi.mock('@/components/branding/ClarinBrandMark', () => ({ default: () => <span aria-label="Clarin" /> }))
vi.mock('@/lib/api', () => ({
  getLoginNoticeForLogoutReason: () => '',
  invalidateOfflineBeforeIdentityChange: mocks.invalidate,
  markAuthTokenRefreshed: mocks.markAuthTokenRefreshed,
}))
// Cookie ordering is covered against a shared LockManager in authCookieLock.test.ts.
// These component tests simulate the HTTP result and the offline transition.
vi.mock('@/lib/authCookieLock', () => ({ fetchAuthCookie: (url: string, init: RequestInit) => fetch(url, init) }))
vi.mock('@/offline-v3/offlineReauth', () => ({
  clearOfflineReauthExpectation: vi.fn(),
  readOfflineReauthExpectation: () => mocks.expectation,
  storeOfflineReauthExpectation: (_storage: Storage, actor: { user_id: string; account_id: string }) => {
    const expectation = { version: 3 as const, ...actor, issued_at: Date.now() }
    mocks.storeExpectation(actor)
    return expectation
  },
}))
vi.mock('@/offline-v3/availability', () => ({ classifyRemoteResponse: () => ({ state: 'auth_denied' }) }))
vi.mock('@/lib/whiteboardPublicLibraries', () => ({ WHITEBOARD_PUBLIC_LIBRARY_CALLBACK_PATH: '/public-library' }))
vi.mock('@/offline-v5/client', () => ({ browserOfflineV5Client: { lock: mocks.lock } }))
vi.mock('@/lib/offlineV5ServiceWorker', () => ({
  getOfflineV5ServiceWorkerStatus: () => Promise.resolve({ mode: mocks.workerMode }),
  hasOfflineV5ServiceWorkerRegistration: mocks.hasWorkerRegistration,
}))
vi.mock('@/lib/offlineV5Runtime', () => ({
  beginOfflineV5OnlineTransition: mocks.beginOnline,
  cancelOfflineV5OnlineTransition: mocks.cancelOnline,
  completeOfflineV5OnlineTransition: mocks.completeOnline,
  getOfflineV5RuntimeSnapshot: () => ({
    active: mocks.runtimeActive,
    mode: mocks.runtimeActive ? 'offline' : mocks.runtimeMode,
    canEnterOffline: false,
    ...(mocks.runtimeActive ? {
      userId: '11111111-1111-4111-8111-111111111111',
      accountId: '22222222-2222-4222-8222-222222222222',
    } : {}),
    authorizedModules: [],
    selectedRoots: {},
    capabilities: [],
    pendingCount: 0,
    conflictCount: 0,
  }),
  refreshOfflineV5FallbackState: mocks.fallback,
  replaceStaleOfflineLoginWithOnline: mocks.replaceOnlineLogin,
  hasAnyPreparedOfflineV5Copy: mocks.hasAnyPreparedCopy,
  hasPreparedOfflineV5CopyForUsername: mocks.hasPreparedCopyForUsername,
  dismissOfflineV5FallbackOffer: mocks.dismissFallback,
  subscribeOfflineV5Runtime: mocks.subscribe,
  unlockOfflineV5User: mocks.unlock,
  selectOfflineV5Account: mocks.select,
}))

import LoginScreen from '@/components/LoginScreen'

beforeEach(() => {
  vi.clearAllMocks()
  localStorage.clear()
  window.history.replaceState({}, '', '/login')
  mocks.expectation = null
  mocks.runtimeActive = false
  mocks.runtimeMode = 'online'
  mocks.workerMode = 'online'
  mocks.fallback.mockResolvedValue({ offer: true, reloadOnlineLogin: false })
  mocks.hasAnyPreparedCopy.mockResolvedValue(true)
  mocks.hasPreparedCopyForUsername.mockResolvedValue(true)
  mocks.dismissFallback.mockResolvedValue(undefined)
  mocks.subscribe.mockImplementation((listener: () => void) => { listener(); return () => {} })
  mocks.lock.mockResolvedValue(undefined)
  mocks.beginOnline.mockResolvedValue(undefined)
  mocks.cancelOnline.mockResolvedValue(undefined)
  mocks.completeOnline.mockResolvedValue({ active: false, mode: 'online' })
  mocks.hasWorkerRegistration.mockResolvedValue(true)
  mocks.unlock.mockResolvedValue({
    accounts: [
      { grantId: 'grant-a', accountId: 'account-a', accountName: 'Cuenta A' },
      { grantId: 'grant-b', accountId: 'account-b', accountName: 'Cuenta B' },
    ],
  })
  mocks.select.mockResolvedValue({
    active: true,
    mode: 'offline',
    canEnterOffline: true,
    accountId: 'account-b',
    authorizedModules: ['contacts'],
    selectedRoots: { contacts: ['contact-b'] },
    capabilities: ['contacts.update'],
    pendingCount: 0,
    conflictCount: 0,
  })
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async () => new Response(JSON.stringify({
    success: true,
    user: { id: 'qa-user', account_id: 'qa-account' },
    login_enabled: true,
    login_turnstile_required: false,
  }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })))
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('Login normal con copias Offline v5', () => {
  it('opts into a trusted device only for the entered user', async () => {
    vi.mocked(fetch).mockImplementation(async input => {
      const result = String(input).includes('/api/auth/login')
        ? { success: true, user: { id: 'user', account_id: 'account' } }
        : { success: true, login_enabled: true, login_turnstile_required: false }
      return new Response(JSON.stringify(result), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })
    render(<LoginScreen />)
    const trust = screen.getByRole('checkbox', { name: /Mantener mi sesión iniciada hasta 30 días/ })
    expect(trust).not.toBeChecked()
    fireEvent.click(trust)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'synthetic' } })
    expect(trust).not.toBeChecked()
    fireEvent.click(trust)
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'synthetic-only' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))
    await vi.waitFor(() => expect(mocks.navigateOnline).toHaveBeenCalledOnce())
    const [, request] = vi.mocked(fetch).mock.calls.find(([url]) => url === '/api/auth/login')!
    expect(JSON.parse(String(request?.body)).trusted_device).toBe(true)
    expect(JSON.parse(String(request?.body))).not.toHaveProperty('incognito')
  })

  const accounts = [
    { account_id: 'one', account_name: 'Equipo uno', account_slug: 'uno', role: 'admin', is_default: true },
    { account_id: 'two', account_name: 'Equipo dos', account_slug: 'dos', role: 'admin', is_default: false },
  ]
  const challenge = { success: true, requires_account_selection: true, preferred_account_id: 'two',
    login_ticket: 'synthetic-one-time', expires_in: 180, total: 2, has_more: false, accounts }
  const session = { scope: 'server', account_id: 'two', incognito: true,
    idle_timeout_minutes: 30, server_now: '2026-01-01T00:00:00Z',
    idle_expires_at: '2026-01-01T00:30:00Z', absolute_expires_at: '2026-01-08T00:00:00Z' }
  const success = { success: true, session, user: { id: 'operator', account_id: session.account_id } }
  const reply = (body: unknown, status = 200) => new Response(JSON.stringify(body), {
    status, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' },
  })
  async function startLogin(select: () => Response, query?: () => Response) {
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input) === '/api/auth/login') return reply(challenge)
      if (String(input) === '/api/auth/login/select') return select()
      if (String(input) === '/api/auth/login/accounts' && query) return query()
      return reply({ success: true, login_enabled: true, login_turnstile_required: false })
    })
    render(<LoginScreen />)
    expect(screen.queryByText(/superadministrador/i)).toBeNull()
    expect(screen.queryByRole('checkbox', { name: /incógnito/ })).toBeNull()
    fireEvent.change(screen.getByLabelText('Usuario'), { target: { value: 'synthetic' } })
    fireEvent.change(screen.getByLabelText('Contraseña'), { target: { value: 'synthetic-only' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))
    await screen.findByRole('heading', { name: 'Elige tu cuenta' })
    expect(screen.getByRole('button', { name: /Elegir cuenta, Equipo dos/ })).toBeInTheDocument()
    expect(screen.queryByLabelText('Contraseña')).toBeNull()
    expect(JSON.stringify(localStorage)).not.toContain(challenge.login_ticket)
    expect(JSON.stringify(sessionStorage)).not.toContain(challenge.login_ticket)
    expect(document.body.textContent).not.toContain(challenge.login_ticket)
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
    const login = vi.mocked(fetch).mock.calls.find(([url]) => url === '/api/auth/login')
    expect(JSON.parse(String(login?.[1]?.body))).not.toHaveProperty('incognito')
    expect(JSON.parse(String(login?.[1]?.body))).toMatchObject({ supports_account_selection: true })
    return screen.getByRole('checkbox', { name: /Entrar en modo incógnito/ })
  }

  it('validates credentials before choosing a mode and never falls back to a visible session when denied', async () => {
    const mode = await startLogin(() => reply({ success: false, code: 'incognito_not_allowed', error: 'Se requiere superadministración.' }, 403))
    expect(mode).not.toBeChecked()
    fireEvent.click(mode)
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByText('Se requiere superadministración.')).toBeInTheDocument()
    const choices = vi.mocked(fetch).mock.calls.filter(([url]) => url === '/api/auth/login/select')
    expect(choices).toHaveLength(1)
    expect(JSON.parse(String(choices[0][1]?.body))).toEqual({ login_ticket: challenge.login_ticket, account_id: 'two', incognito: true })
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('signs in invisibly only after confirmation, preserving an authorized callback', async () => {
    window.history.replaceState({}, '', '/login?next=%2Foauth%2Fauthorize')
    const mode = await startLogin(() => reply(success))
    fireEvent.click(mode)
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await vi.waitFor(() => expect(mocks.navigateOnline).toHaveBeenCalledExactlyOnceWith('/oauth/authorize'))
    expect(mocks.markAuthTokenRefreshed).toHaveBeenCalledExactlyOnceWith(session)
    expect(mocks.invalidate).toHaveBeenCalledOnce()
  })

  it('stages a different account without creating a session or sending credentials again', async () => {
    await startLogin(() => reply({ ...success, user: { id: 'operator', account_id: 'one' },
      session: { ...session, account_id: 'one', incognito: false } }))
    fireEvent.click(screen.getByRole('button', { name: /Elegir cuenta, Equipo dos/ }))
    fireEvent.click(await screen.findByRole('option', { name: /Equipo uno/ }))
    expect(screen.getByRole('button', { name: /Elegir cuenta, Equipo uno/ })).toBeInTheDocument()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
    expect(vi.mocked(fetch).mock.calls.filter(([url]) => url === '/api/auth/login/select')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    await vi.waitFor(() => expect(mocks.navigateOnline).toHaveBeenCalledOnce())
    const choice = vi.mocked(fetch).mock.calls.find(([url]) => url === '/api/auth/login/select')
    expect(JSON.parse(String(choice?.[1]?.body))).toEqual({ login_ticket: challenge.login_ticket, account_id: 'one', incognito: false })
  })

  it('keeps search in the temporary login scope and waits 500 ms after the final keystroke', async () => {
    const query = vi.fn(() => reply({ success: true, total: 1, has_more: false, accounts: [accounts[0]] }))
    await startLogin(() => reply(success), query)
    fireEvent.click(screen.getByRole('button', { name: /Elegir cuenta, Equipo dos/ }))
    await screen.findByRole('option', { name: /Equipo uno/ })
    const input = screen.getByRole('combobox')
    vi.useFakeTimers()
    try {
      fireEvent.change(input, { target: { value: 'u' } })
      fireEvent.change(input, { target: { value: 'uno' } })
      await act(async () => { await vi.advanceTimersByTimeAsync(499) })
      expect(query).not.toHaveBeenCalled()
      await act(async () => { await vi.advanceTimersByTimeAsync(1) })
      expect(query).toHaveBeenCalledOnce()
      const page = vi.mocked(fetch).mock.calls.find(([url]) => url === '/api/auth/login/accounts')
      expect(JSON.parse(String(page?.[1]?.body))).toEqual({ login_ticket: challenge.login_ticket, query: 'uno', cursor: '', limit: 50 })
      expect(screen.getAllByRole('option')).toHaveLength(1)
    } finally { vi.useRealTimers() }
  })

  it('returns to the public form without retaining a password or visibility choice', async () => {
    fireEvent.click(await startLogin(() => reply(success)))
    fireEvent.click(screen.getByRole('button', { name: 'Volver' }))
    expect(screen.getByLabelText('Contraseña')).toHaveValue('')
    expect(screen.queryByRole('checkbox', { name: /incógnito/ })).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
  })

  it('discards the challenge and password after ticket expiry', async () => {
    await startLogin(() => reply({ success: false, code: 'login_ticket_expired' }, 401))
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Venció el tiempo')
    expect(screen.getByLabelText('Contraseña')).toHaveValue('')
    expect(screen.queryByRole('checkbox', { name: /incógnito/ })).toBeNull()
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('discards a challenge when another tab changes identity', async () => {
    const { beginAuthIdentityChange } = await import('@/lib/authScope')
    await startLogin(() => reply(success))
    act(() => { beginAuthIdentityChange() })
    expect(screen.getByRole('alert')).toHaveTextContent('La sesión cambió')
    expect(screen.queryByText('Equipo dos')).toBeNull()
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
  })

  it('rejects a session for another account even if the server reports success', async () => {
    fireEvent.click(await startLogin(() => reply({ ...success, session: { ...session, account_id: 'other' } })))
    fireEvent.click(screen.getByRole('button', { name: 'Entrar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('No pudimos confirmar la cuenta')
    expect(mocks.markAuthTokenRefreshed).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
    expect(vi.mocked(fetch).mock.calls.filter(([url]) => url === '/api/auth/logout')).toHaveLength(1)
  })

  it('leaves the login document after ordinary online authentication so its CSP cannot block local previews', async () => {
    mocks.hasWorkerRegistration.mockResolvedValue(false)
    window.history.replaceState({}, '', '/login?next=%2Fwhiteboards%2Flibrary-import')
    render(<LoginScreen />)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'qa-local' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'synthetic-test-password' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))

    await vi.waitFor(() => expect(mocks.navigateOnline).toHaveBeenCalledExactlyOnceWith('/whiteboards/library-import'))
    expect(mocks.push).not.toHaveBeenCalled()
    expect(mocks.completeOnline).not.toHaveBeenCalled()
  })

  it('does not start the offline runtime or expose controls when this browser never prepared a copy', async () => {
    mocks.hasWorkerRegistration.mockResolvedValue(false)
    render(<LoginScreen />)
    await vi.waitFor(() => expect(mocks.hasWorkerRegistration).toHaveBeenCalled())
    expect(mocks.subscribe).not.toHaveBeenCalled()
    expect(mocks.fallback).not.toHaveBeenCalled()
    expect(mocks.hasPreparedCopyForUsername).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'Entrar en modo offline' })).not.toBeInTheDocument()
  })

  it('no ofrece ni menciona Offline cuando Cloudflare falla y no existe una copia local preparada', async () => {
    mocks.fallback.mockResolvedValue({ offer: false, reloadOnlineLogin: false })
    // Another user may have a prepared copy in the same browser. It must not
    // alter this user's ordinary login or reveal that Offline exists.
    mocks.hasAnyPreparedCopy.mockResolvedValue(true)
    mocks.hasPreparedCopyForUsername.mockResolvedValue(false)
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) throw new TypeError('network unavailable')
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })

    render(<LoginScreen />)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))

    expect(await screen.findByText('No se pudo conectar con Clarin. Puedes esperar y volver a intentarlo.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Entrar en modo offline' })).not.toBeInTheDocument()
    expect(screen.queryByText(/copia offline autorizada/i)).not.toBeInTheDocument()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('replaces a revoked offline shell with the ordinary online login', async () => {
    mocks.fallback.mockResolvedValue({ offer: false, reloadOnlineLogin: true })

    render(<LoginScreen />)

    await vi.waitFor(() => expect(mocks.replaceOnlineLogin).toHaveBeenCalledOnce())
    expect(screen.queryByRole('button', { name: 'Entrar en modo offline' })).not.toBeInTheDocument()
  })

  it('no revela cuentas antes de verificar la contraseña y conserva una sola pantalla de login', async () => {
    render(<LoginScreen />)
    expect(screen.queryByRole('button', { name: 'Entrar en modo offline' })).not.toBeInTheDocument()
    expect(screen.queryByText('Cuenta A')).not.toBeInTheDocument()

    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) throw new TypeError('network unavailable')
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))
    expect(await screen.findByRole('button', { name: 'Entrar en modo offline' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Entrar en modo offline' }))

    expect(await screen.findByText('Cuenta A')).toBeInTheDocument()
    expect(screen.getByText('Cuenta B')).toBeInTheDocument()
    expect(mocks.unlock).toHaveBeenCalledWith('ricardo', 'contraseña actual segura')
    expect(screen.getByPlaceholderText('tu contraseña')).toHaveValue('')

    fireEvent.click(screen.getByRole('button', { name: /Cuenta B/i }))
    await vi.waitFor(() => expect(mocks.select).toHaveBeenCalledWith('grant-b'))
    expect(mocks.push).toHaveBeenCalledWith('/dashboard')
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('completes only the v5 transition after Clarin verifies the exact offline identity', async () => {
    const userId = '11111111-1111-4111-8111-111111111111'
    const accountId = '22222222-2222-4222-8222-222222222222'
    const session = {
      scope: 'login-scope', account_id: accountId, idle_timeout_minutes: 30,
      server_now: '2026-11-05T19:00:00Z', idle_expires_at: '2026-11-05T19:30:00Z', absolute_expires_at: '2026-11-12T19:00:00Z',
    }
    mocks.expectation = { version: 3, user_id: userId, account_id: accountId, issued_at: Date.now() }
    window.history.replaceState({}, '', '/login?offline_reauth=1')
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) return new Response(JSON.stringify({ success: true, user: { id: userId, account_id: accountId }, session }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })

    render(<LoginScreen />)
    expect(await screen.findByText(/exactamente el mismo usuario/i)).toBeInTheDocument()
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar sesión/i }))

    await vi.waitFor(() => expect(mocks.completeOnline).toHaveBeenCalledOnce())
    expect(mocks.beginOnline).toHaveBeenCalledOnce()
    expect(mocks.invalidate).not.toHaveBeenCalled()
    expect(mocks.lock).not.toHaveBeenCalled()
    expect(mocks.markAuthTokenRefreshed).toHaveBeenCalledExactlyOnceWith(session)
    expect(mocks.navigateOnline).toHaveBeenCalledExactlyOnceWith(null)
    expect(mocks.completeOnline.mock.invocationCallOrder[0]).toBeLessThan(mocks.navigateOnline.mock.invocationCallOrder[0])
    expect(mocks.push).not.toHaveBeenCalled()
  })

  it('cancels the v5 latch after rejected authentication without locking or losing the offline session', async () => {
    mocks.expectation = {
      version: 3,
      user_id: '11111111-1111-4111-8111-111111111111',
      account_id: '22222222-2222-4222-8222-222222222222',
      issued_at: Date.now(),
    }
    window.history.replaceState({}, '', '/login?offline_reauth=1')
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) return new Response(JSON.stringify({ success: false, error: 'Credenciales incorrectas' }), { status: 401, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })

    render(<LoginScreen />)
    await screen.findByText(/exactamente el mismo usuario/i)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'incorrecta' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar sesión/i }))

    await vi.waitFor(() => expect(mocks.cancelOnline).toHaveBeenCalledOnce())
    expect(mocks.completeOnline).not.toHaveBeenCalled()
    expect(mocks.lock).not.toHaveBeenCalled()
    expect(await screen.findByText('Credenciales incorrectas')).toBeInTheDocument()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('keeps the current document when the offline worker cannot complete the online transition', async () => {
    const userId = '11111111-1111-4111-8111-111111111111'
    const accountId = '22222222-2222-4222-8222-222222222222'
    mocks.expectation = { version: 3, user_id: userId, account_id: accountId, issued_at: Date.now() }
    mocks.completeOnline.mockRejectedValue(new Error('Worker unavailable'))
    window.history.replaceState({}, '', '/login?offline_reauth=1')
    vi.mocked(fetch).mockImplementation(async input => new Response(JSON.stringify(String(input).includes('/api/auth/login')
      ? { success: true, user: { id: userId, account_id: accountId } }
      : { success: true, login_enabled: true, login_turnstile_required: false }), {
      status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' },
    }))
    render(<LoginScreen />)
    await screen.findByText(/exactamente el mismo usuario/i)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'qa-local' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'synthetic-test-password' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar sesión/i }))

    expect(await screen.findByText(/no pudo cerrar el modo offline de forma segura/i)).toBeInTheDocument()
    expect(mocks.cancelOnline).toHaveBeenCalledOnce()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
    expect(mocks.push).not.toHaveBeenCalled()
    expect(mocks.lock).not.toHaveBeenCalled()
  })

  it('cancels an explicit transition and returns to the still-active canonical offline session', async () => {
    mocks.runtimeActive = true
    mocks.expectation = {
      version: 3,
      user_id: '11111111-1111-4111-8111-111111111111',
      account_id: '22222222-2222-4222-8222-222222222222',
      issued_at: Date.now(),
    }
    window.history.replaceState({}, '', '/login?offline_reauth=1')
    render(<LoginScreen />)
    fireEvent.click(await screen.findByRole('button', { name: 'Cancelar y volver offline' }))
    await vi.waitFor(() => expect(mocks.cancelOnline).toHaveBeenCalledOnce())
    expect(mocks.replace).toHaveBeenCalledWith('/dashboard')
    expect(mocks.lock).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).not.toHaveBeenCalled()
  })

  it('lets a locked user explicitly choose a fresh online login without an installer or v4 shell', async () => {
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) throw new TypeError('network unavailable')
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })
    render(<LoginScreen />)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /^Iniciar sesión$/i }))
    fireEvent.click(await screen.findByRole('button', { name: 'Iniciar sesión online' }))
    await vi.waitFor(() => expect(mocks.replace).toHaveBeenCalledWith('/login?offline_fresh_login=1'))
    expect(mocks.beginOnline).toHaveBeenCalledOnce()
    expect(mocks.lock).not.toHaveBeenCalled()
  })

  it('arms a fresh v5 transition before an ordinary login when local logout left the shell offline', async () => {
    mocks.runtimeMode = 'locked'
    mocks.workerMode = 'offline'
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) return new Response(JSON.stringify({ success: true, user: { id: 'new-user', account_id: 'new-account' } }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })

    render(<LoginScreen />)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'otro.usuario' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar sesión/i }))

    await vi.waitFor(() => expect(mocks.completeOnline).toHaveBeenCalledOnce())
    expect(mocks.beginOnline.mock.invocationCallOrder[0]).toBeLessThan(mocks.invalidate.mock.invocationCallOrder[0])
    expect(mocks.replace).toHaveBeenCalledWith('/login?offline_fresh_login=1')
    expect(mocks.lock).not.toHaveBeenCalled()
    expect(mocks.navigateOnline).toHaveBeenCalledExactlyOnceWith(null)
    expect(mocks.completeOnline.mock.invocationCallOrder[0]).toBeLessThan(mocks.navigateOnline.mock.invocationCallOrder[0])
    expect(mocks.push).not.toHaveBeenCalled()
  })

  it('upgrades an ordinary login to exact reauthentication while a local identity is active', async () => {
    const userId = '11111111-1111-4111-8111-111111111111'
    const accountId = '22222222-2222-4222-8222-222222222222'
    mocks.runtimeActive = true
    vi.mocked(fetch).mockImplementation(async input => {
      if (String(input).includes('/api/auth/login')) return new Response(JSON.stringify({ success: true, user: { id: userId, account_id: accountId } }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
      return new Response(JSON.stringify({ success: true, login_enabled: true, login_turnstile_required: false }), { status: 200, headers: { 'Content-Type': 'application/json', 'X-Clarin-Response': '1' } })
    })

    render(<LoginScreen />)
    fireEvent.change(screen.getByPlaceholderText('usuario o correo'), { target: { value: 'ricardo' } })
    fireEvent.change(screen.getByPlaceholderText('tu contraseña'), { target: { value: 'contraseña actual segura' } })
    fireEvent.click(screen.getByRole('button', { name: /Iniciar sesión/i }))

    await vi.waitFor(() => expect(mocks.completeOnline).toHaveBeenCalledOnce())
    expect(mocks.storeExpectation).toHaveBeenCalledWith({ user_id: userId, account_id: accountId })
    expect(mocks.invalidate).not.toHaveBeenCalled()
    expect(mocks.replace).toHaveBeenCalledWith('/login?offline_reauth=1')
  })
})
