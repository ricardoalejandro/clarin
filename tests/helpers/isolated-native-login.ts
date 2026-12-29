import {expect, type BrowserContext, type Page, type Response} from '@playwright/test'

type AuthState = Awaited<ReturnType<BrowserContext['storageState']>>
const sessions = new Map<string, AuthState>()

// Reuse only a session obtained by the normal native login. Keep credentials and
// session material in worker memory, never in reports, traces or committed files.
export async function isolatedNativeLogin(page: Page, base: string, actor: {username: string; password: string}) {
  const origin = new URL(base).origin
  if (!['localhost', '127.0.0.1'].includes(new URL(origin).hostname)) throw new Error('Only isolated loopback browser QA')
  const key = `${origin}:${actor.username}`
  const state = sessions.get(key)
  if (state) {
    await page.context().addCookies(state.cookies)
    await page.addInitScript(({origin, entries}) => {
      if (location.origin === origin) for (const {name, value} of entries) localStorage.setItem(name, value)
    }, {origin, entries: state.origins.find(entry => entry.origin === origin)?.localStorage || []})
    await page.goto(origin + '/dashboard/documents', {waitUntil: 'domcontentloaded'})
    await expect(page.getByRole('heading', {name: 'Plantillas', exact: true})).toBeVisible()
    return
  }
  const ready = page.waitForResponse(response => new URL(response.url()).pathname === '/api/public/security-config')
  await page.goto(origin + '/login', {waitUntil: 'domcontentloaded'})
  expect((await ready).status()).toBe(200)
  await page.getByPlaceholder('usuario o correo').fill(actor.username)
  try { await page.getByPlaceholder('tu contraseña').fill(actor.password) } catch { throw new Error('Unable to fill private QA login') }
  const signed = page.waitForResponse(response => new URL(response.url()).pathname === '/api/auth/login' && response.request().method() === 'POST')
  await page.getByRole('button', {name: 'Iniciar sesión', exact: true}).click()
  await confirmFixtureAccount(page, await signed)
  await page.waitForURL(/\/dashboard(?:\/|$|\?)/)
  sessions.set(key, await page.context().storageState())
}


// A superadmin is still unauthenticated until the account is confirmed.
// Exercise the same picker as a person, without logging the ticket.
export async function confirmFixtureAccount(page: Page, response: Response) {
  const url = new URL(response.url())
  if (!['localhost', '127.0.0.1'].includes(url.hostname) || url.origin !== new URL(page.url()).origin) {
    throw new Error('Only isolated loopback browser QA')
  }
  expect(response.status()).toBe(200)
  // Chromium can release the login response body as soon as navigation
  // commits. Observe the two real UI outcomes without reading a ticket.
  const confirm = page.getByRole('button', { name: 'Entrar', exact: true })
  const dashboard = () => {
    const current = new URL(page.url())
    return current.origin === url.origin && /^\/dashboard(?:\/|$)/.test(current.pathname)
  }
  await expect.poll(async () => dashboard() || await confirm.isVisible(), { timeout: 30_000 }).toBe(true)
  if (dashboard()) return
  const selected = page.waitForResponse(reply => new URL(reply.url()).pathname === '/api/auth/login/select' && reply.request().method() === 'POST')
  await confirm.click()
  expect((await selected).status()).toBe(200)
}
