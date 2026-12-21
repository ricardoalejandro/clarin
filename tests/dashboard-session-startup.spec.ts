import { expect, test, type Page } from '@playwright/test'

const origin = new URL(process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011').origin
const devicesURL = origin + '/dashboard/settings?tab=devices'
const changing = 'changing:qa-previous-session'
const active = 'active:qa-current-session'

test.skip(!['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname), 'Local frontend only')
test.use({ serviceWorkers: 'block' })
test.setTimeout(90_000)

// Seed once per browser context. A reload or redirect must not restore a marker the app cleared.
function sessionState(scope: string, withMarker = true) {
  const localStorage = [
    { name: 'clarin:auth_scope', value: scope },
    { name: 'clarin:auth_refreshed_at', value: String(Date.now()) },
  ]
  if (withMarker) localStorage.push({ name: 'token', value: 'cookie-session' })
  return { cookies: [], origins: [{ origin, localStorage }] }
}

async function mockSession(page: Page, mode: 'unavailable' | 'stalled' | 'ready' | 'refresh' | 'expired' | 'interstitial' | 'challenge') {
  // Reproduce a return after the access JWT expired. Only /api/auth can see the refresh cookie.
  await page.context().addCookies([{ name: 'refresh-token', value: 'synthetic-session-marker', domain: new URL(origin).hostname, path: '/api/auth', httpOnly: true, sameSite: 'Strict' }])
  await page.routeWebSocket(url => url.host !== new URL(origin).host || !url.pathname.startsWith('/_next/'), socket => socket.close())
  const calls = { me: 0, auth: [] as string[], mode }
  await page.route('**/*', async route => {
    const url = new URL(route.request().url())
    const path = url.pathname
    if (path.startsWith('/api/auth/')) calls.auth.push(path)
    if (url.origin !== origin) return route.abort('blockedbyclient')
    if (!path.startsWith('/api/')) return route.continue()
    const ok = (data: object = {}) => route.fulfill({ headers: { 'X-Clarin-Response': '1' }, json: { success: true, ...data } })
    const unauthorized = () => route.fulfill({ status: 401, headers: { 'X-Clarin-Response': '1' }, json: { success: false } })
    if (path === '/api/auth/login' && calls.mode === 'challenge') return ok({
      requires_account_selection: true, login_ticket: 'qa-only', expires_in: 180, preferred_account_id: 'second', total: 2,
      has_more: false, accounts: [
        { account_id: 'first', account_name: 'Primera cuenta', account_slug: 'primera', role: 'admin' },
        { account_id: 'second', account_name: 'Segunda cuenta', account_slug: 'segunda', role: 'admin' },
      ],
    })
    if (path === '/api/auth/login/select') {
      const request = route.request().postDataJSON()
      expect(request).toEqual({ login_ticket: 'qa-only', account_id: 'first', incognito: true })
      return ok({ user: { id: 'qa-user', account_id: 'first' }, session: {
        account_id: 'first', scope: 'qa-only', incognito: true, trusted_device: true, idle_timeout_minutes: 43200,
        server_now: new Date().toISOString(), idle_expires_at: new Date(Date.now() + 30 * 86400000).toISOString(),
        absolute_expires_at: new Date(Date.now() + 30 * 86400000).toISOString(),
      } })
    }
    if (path === '/api/auth/refresh') return calls.mode === 'expired' ? unauthorized() : ok()
    if (path === '/api/me') {
      calls.me++
      if (calls.mode === 'interstitial') return route.fulfill({ status: 403, contentType: 'text/html', body: 'Temporary outage' })
      if (calls.mode === 'expired' || (calls.mode === 'refresh' && calls.me === 1)) return unauthorized()
      if (calls.mode === 'stalled') return // Leave the request pending until the client aborts it.
      if (calls.mode === 'unavailable') return route.fulfill({ status: 503, json: { success: false } })
      return ok({ user: {
        id: 'qa-user', username: 'qa', account_id: calls.mode === 'challenge' ? 'first' : 'qa-account', account_name: 'Cuenta QA',
        is_admin: true, role: 'admin', permissions: ['*'],
      } })
    }
    if (path === '/api/devices') return ok({ devices: [] })
    if (path === '/api/settings/lead-policy') return ok({ policy: {
      account_id: 'qa-account', leads_enabled: true, lead_automation_enabled: true, leads_policy_version: 1,
    } })
    return ok()
  })
  return calls
}

for (const withMarker of [false, true]) {
  test.describe(`interrupted session switch ${withMarker ? 'with' : 'without'} a local marker`, () => {
    test.use({ storageState: sessionState(changing, withMarker) })

    test('returns to login without validating the previous identity or clearing shared state', async ({ page }) => {
      const calls = await mockSession(page, 'ready')
      const response = await page.goto(devicesURL, { waitUntil: 'domcontentloaded' })
      expect(response?.url()).toBe(devicesURL)
      await expect(page).toHaveURL(url => url.pathname === '/login', { timeout: 12_000 })
      expect(calls.me).toBe(0)
      expect(calls.auth).toEqual([])
      expect(await page.evaluate(() => localStorage.getItem('clarin:auth_scope'))).toBe(changing)
      expect(await page.evaluate(() => localStorage.getItem('token'))).toBe(withMarker ? 'cookie-session' : null)
      expect(await page.evaluate(() => localStorage.getItem('clarin:auth_refreshed_at'))).not.toBeNull()
    })
  })
}

test.describe('dashboard session verification', () => {
  test.use({ storageState: sessionState(active) })

  test('resumes /login through server verification, then keeps a manual logout closed on reload', async ({ page }) => {
    const calls = await mockSession(page, 'refresh')
    await page.goto(origin + '/login', { waitUntil: 'domcontentloaded' })
    await expect(page).toHaveURL(origin + '/dashboard', { timeout: 15_000 })
    const logout = page.getByTitle('Cerrar Sesión', { exact: true })
    await expect(logout).toBeVisible({ timeout: 15_000 })
    expect(calls.me).toBeGreaterThanOrEqual(2)
    await logout.click()
    await expect(page).toHaveURL(origin + '/login', { timeout: 15_000 })
    await page.reload()
    await expect(page.getByLabel('Contraseña', { exact: true })).toBeVisible()
    expect(calls.auth).toEqual(['/api/auth/refresh', '/api/auth/logout'])
    expect(await page.evaluate(() => localStorage.getItem('token'))).toBeNull()
  })

  test('recovers from an unverified 403 without sharing identity or forcing a second login', async ({ page }) => {
    const calls = await mockSession(page, 'interstitial')
    await page.goto(origin + '/login', { waitUntil: 'domcontentloaded' })
    await expect(page.getByText('No pudimos verificar tu sesión')).toBeVisible({ timeout: 16_500 })
    expect(calls.auth).toEqual([])
    expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('cookie-session')
    calls.mode = 'ready'
    await page.getByRole('button', { name: 'Reintentar' }).click()
    await expect(page.getByTitle('Cerrar Sesión', { exact: true })).toBeVisible({ timeout: 15_000 })
  })

  test('recovers a valid session once and retains the requested tab', async ({ page }) => {
    const calls = await mockSession(page, 'refresh')
    expect((await page.context().cookies(devicesURL)).map(item => item.name)).not.toContain('refresh-token')
    expect((await page.context().cookies(origin + '/api/auth/refresh')).map(item => item.name)).toContain('refresh-token')
    await page.goto(devicesURL, { waitUntil: 'domcontentloaded' })
    await expect(page.getByRole('heading', { name: 'Dispositivos WhatsApp', exact: true })).toBeVisible({ timeout: 15_000 })
    await expect(page).toHaveURL(devicesURL)
    expect(calls.me).toBeGreaterThanOrEqual(2)
    expect(calls.auth).toEqual(['/api/auth/refresh'])
  })

  test('returns to login on a rejected refresh without retrying', async ({ page }) => {
    const calls = await mockSession(page, 'expired')
    await page.goto(devicesURL, { waitUntil: 'domcontentloaded' })
    await expect(page).toHaveURL(url => url.pathname === '/login', { timeout: 12_000 })
    expect(calls.me).toBe(1)
    expect(calls.auth).toEqual(['/api/auth/refresh'])
    expect(await page.evaluate(() => localStorage.getItem('token'))).toBeNull()
  })

  for (const mode of ['unavailable', 'stalled'] as const) {
    test(`offers recovery when /api/me is ${mode}`, async ({ page }) => {
      const calls = await mockSession(page, mode)
      await Promise.all([
        page.waitForRequest(req => new URL(req.url()).pathname === '/api/me'),
        page.goto(devicesURL, { waitUntil: 'domcontentloaded' }),
      ])
      // Allow a little rendering time after the 15-second startup deadline.
      await expect(page.getByText('No pudimos verificar tu sesión', { exact: true })).toBeVisible({ timeout: 16_500 })
      const retry = page.getByRole('button', { name: 'Reintentar', exact: true })
      const login = page.getByText('Iniciar sesión', { exact: true })
      await expect(retry).toBeEnabled()
      await expect(login).toBeVisible()
      await expect(page).toHaveURL(devicesURL)
      expect(calls.auth).toEqual([])
      expect(await page.evaluate(() => localStorage.getItem('clarin:auth_scope'))).toBe(active)
      expect(await page.evaluate(() => localStorage.getItem('token'))).toBe('cookie-session')

      if (mode === 'stalled') {
        await login.click()
        await expect(page).toHaveURL(url => url.pathname === '/login', { timeout: 12_000 })
        return
      }
      expect(calls.me).toBeGreaterThan(1)
      const beforeRetry = calls.me
      calls.mode = 'ready'
      await retry.click()
      await expect(page.getByRole('heading', { name: 'Dispositivos WhatsApp', exact: true })).toBeVisible({ timeout: 15_000 })
      await expect(page).toHaveURL(devicesURL)
      expect(calls.me).toBeGreaterThan(beforeRetry)
      expect(calls.auth).toEqual([])
      expect(await page.evaluate(() => localStorage.getItem('clarin:auth_scope'))).toBe(active)
    })
  }
})


test('stages the first account and visibility before opening an authenticated dashboard', async ({ page }) => {
  const calls = await mockSession(page, 'challenge')
  await page.setViewportSize({ width: 320, height: 640 })
  await Promise.all([
    page.waitForResponse(response => new URL(response.url()).pathname === '/api/public/security-config'),
    page.goto(origin + '/login', { waitUntil: 'domcontentloaded' }),
  ])
  await expect(page.getByRole('checkbox')).toHaveCount(1)
  await page.getByLabel('Usuario', { exact: true }).fill('qa-operator')
  await page.getByLabel('Contraseña', { exact: true }).fill('qa-synthetic')
  await page.getByRole('checkbox', { name: /Mantener mi sesión/ }).check()
  await page.getByRole('button', { name: 'Iniciar sesión' }).click()
  const picker = page.getByRole('button', { name: /Elegir cuenta, Segunda cuenta/ })
  await expect(picker).toBeVisible()
  await picker.click()
  await expect(page.getByRole('combobox')).toBeFocused()
  await page.getByRole('option', { name: /Primera cuenta/ }).click()
  await expect(page.getByRole('button', { name: /Elegir cuenta, Primera cuenta/ })).toBeFocused()
  await page.getByRole('checkbox', { name: /Entrar en modo incógnito/ }).check()
  expect(calls.me).toBe(0)
  expect(calls.auth).toEqual(['/api/auth/login'])
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  expect(await page.evaluate(() => [localStorage, sessionStorage].some(storage => JSON.stringify(storage).includes('qa-only')))).toBe(false)
  await page.setViewportSize({ width: 1280, height: 768 })
  await page.getByRole('button', { name: 'Entrar', exact: true }).click()
  await expect(page).toHaveURL(origin + '/dashboard', { timeout: 15_000 })
  await expect(page.getByTitle('Cerrar Sesión', { exact: true })).toBeVisible({ timeout: 15_000 })
  expect(calls.auth).toEqual(['/api/auth/login', '/api/auth/login/select'])
})
