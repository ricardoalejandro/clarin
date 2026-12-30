import { expect, test } from '@playwright/test'

const baseURL = process.env.CLARIN_E2E_BASE_URL || 'https://clarin.naperu.cloud'
const baseOrigin = new URL(baseURL).origin
const localLab = ['127.0.0.1', 'localhost', '[::1]'].includes(new URL(baseURL).hostname)
const idleNotice = 'Tu sesión se cerró por inactividad. Inicia sesión para continuar.'

function dispatchChunkLoadError() {
  const reason = Object.assign(new Error('Loading chunk 9999 failed'), { name: 'ChunkLoadError' })
  window.dispatchEvent(new PromiseRejectionEvent('unhandledrejection', {
    promise: Promise.resolve(),
    reason,
  }))
}

test.describe('PWA runtime recovery', () => {
  test('keeps login network-first across ordinary reloads with stale offline latches', async ({ page }) => {
    // Register from a neutral document. The app correctly retires disabled
    // workers on startup, which previously raced setup of the stale state.
    const seed = baseOrigin + '/__test__/pwa-recovery'
    await page.route(seed, route => route.fulfill({ contentType: 'text/html', body: '<!doctype html><title>Inicio</title>' }))
    await page.goto(seed)
    await page.evaluate(async () => {
      await navigator.serviceWorker.register('/sw.js', { scope: '/' })
      await navigator.serviceWorker.ready
    })
    await page.unroute(seed)

    await page.evaluate(async () => {
      const staleMeta = {
        enabled: false,
        mode: 'offline',
        online_transition: false,
        online_transition_expires_at: 0,
        fallback_offer: false,
        shell_generations: [],
        pwa_generations: [],
      }
      await Promise.all([
        caches.open('clarin-offline-v4-meta-v1').then(cache => cache.put(
          '/offline-v4/.runtime-meta.json',
          new Response(JSON.stringify(staleMeta), { headers: { 'Content-Type': 'application/json' } }),
        )),
        caches.open('clarin-offline-v5-meta-v1').then(cache => cache.put(
          '/offline-v5/.runtime-meta.json',
          new Response(JSON.stringify(staleMeta), { headers: { 'Content-Type': 'application/json' } }),
        )),
      ])
    })

    for (let reload = 0; reload < 2; reload += 1) {
      let blockedReads = 0
      const [response, config] = await Promise.all([
        reload ? page.reload({ waitUntil: 'domcontentloaded' }) : page.goto(baseURL + '/login', { waitUntil: 'domcontentloaded' }),
        page.waitForResponse(reply => {
          if (reply.url() !== baseOrigin + '/api/public/security-config') return false
          // A stale v5 worker can block the first read until local authority
          // is retired. Only this local denial may precede the server reply.
          if (reply.fromServiceWorker() && reply.status() === 503 && reply.headers()['x-clarin-offline'] === '5') {
            blockedReads++
            return false
          }
          return true
        }),
      ])
      expect(blockedReads).toBeLessThanOrEqual(reload ? 0 : 1)
      if (!reload) expect(response?.fromServiceWorker()).toBe(true)
      expect(response?.status()).toBe(200)
      expect(response?.headers()['x-clarin-offline-route']).toBeUndefined()
      expect(config.status()).toBe(200)
      expect(config.headers()['x-clarin-response']).toBe('1')
      const settings = await config.json()
      expect(settings.success).toBe(true)
      expect(new URL(page.url()).pathname).toBe('/login')
      await expect(page.getByRole('status').filter({ hasText: /sin conexión|sin internet/i })).toHaveCount(0)
      await expect(page.getByRole('heading', { name: 'Clarin' })).toBeVisible()
      await expect(page.getByText('Cloudflare no pudo cargar la verificación')).toHaveCount(0)
      if (localLab && !settings.turnstile_site_key) {
        // The loopback laboratory has no Cloudflare site. Still verify the
        // server's login policy and the absence of a third-party request.
        expect(settings).toMatchObject({ login_turnstile_required: false, login_enabled: true })
        await expect(page.getByRole('button', { name: 'Iniciar sesión' })).toBeEnabled()
        await expect(page.locator('script[src*="challenges.cloudflare.com/turnstile"]')).toHaveCount(0)
      } else {
        expect(settings.turnstile_site_key).toBeTruthy()
        await expect.poll(() => page.evaluate(() => Boolean((window as Window & { turnstile?: unknown }).turnstile)), {
          timeout: 30_000,
        }).toBe(true)
      }
    }
  })

  test('loads login resources and exposes the deployed PWA contract', async ({ page, request }) => {
    const failedSameOriginRequests: string[] = []
    const chunkErrors: string[] = []

    page.on('requestfailed', failed => {
      if (new URL(failed.url()).origin === baseOrigin) failedSameOriginRequests.push(failed.url())
    })
    page.on('console', message => {
      if (message.type() === 'error' && /ChunkLoadError|Application error|Loading chunk/i.test(message.text())) {
        chunkErrors.push(message.text())
      }
    })

    const navigation = await page.goto(`${baseURL}/login?reason=idle`, { waitUntil: 'domcontentloaded' })
    expect(navigation?.status()).toBe(200)
    await expect(page.getByRole('status')).toHaveText(idleNotice)
    await page.waitForTimeout(1_000)

    const manifest = await request.get(`${baseURL}/manifest.webmanifest`)
    expect(manifest.status()).toBe(200)
    expect(manifest.headers()['content-type']).toContain('application/manifest+json')
    expect(await manifest.json()).toMatchObject({
      name: 'Clarin',
      start_url: '/dashboard',
      display: 'standalone',
    })

    const serviceWorker = await request.get(`${baseURL}/sw.js`)
    expect(serviceWorker.status()).toBe(200)
    expect(serviceWorker.headers()['cache-control']).toContain('no-store')
    const serviceWorkerSource = await serviceWorker.text()
    expect(serviceWorkerSource).toContain('STATIC_FETCH_TIMEOUT_MS = 10000')
    expect(serviceWorkerSource).toContain("fetchWithTimeout(asset, 'reload')")
    expect(serviceWorkerSource).toContain('if (await onlyLoginWindowsAreOpen()) await self.skipWaiting()')
    expect(serviceWorkerSource).not.toContain('self.clients.claim()')

    expect(failedSameOriginRequests).toEqual([])
    expect(chunkErrors).toEqual([])
  })

  test('reloads once for a chunk failure and then shows a recoverable screen', async ({ page }) => {
    await page.goto(`${baseURL}/login`, { waitUntil: 'domcontentloaded' })

    // A history.replaceState during hydration also triggers waitForNavigation.
    // The second fault must reach the new document after the actual reload.
    const original = await page.evaluate(() => performance.timeOrigin)
    await page.evaluate(dispatchChunkLoadError)
    await page.waitForFunction(first => performance.timeOrigin !== first && document.readyState !== 'loading', original)
    await expect(page.getByRole('heading', { name: 'Clarin' })).toBeVisible()
    expect(await page.evaluate(() => Object.keys(sessionStorage).filter(key => key.startsWith('clarin:chunk-recovery:')))).toHaveLength(1)

    await page.evaluate(dispatchChunkLoadError)
    await expect(page.getByRole('heading', { name: 'Clarin necesita actualizarse' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Reintentar' })).toBeVisible()

    const recovered = await page.evaluate(() => performance.timeOrigin)
    await page.getByRole('button', { name: 'Reintentar' }).click()
    await page.waitForFunction(first => performance.timeOrigin !== first && document.readyState !== 'loading', recovered)
    await expect(page.getByRole('heading', { name: 'Clarin' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Reintentar' })).toHaveCount(0)
    expect(await page.evaluate(() => Object.keys(sessionStorage).filter(key => key.startsWith('clarin:chunk-recovery:')))).toHaveLength(0)
  })

  test('keeps login and the inactivity notice usable at mobile width', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await page.goto(`${baseURL}/login?reason=idle`, { waitUntil: 'domcontentloaded' })

    await expect(page.getByRole('status')).toHaveText(idleNotice)
    await expect(page.getByRole('button', { name: 'Iniciar sesión' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

    const submitBox = await page.getByRole('button', { name: 'Iniciar sesión' }).boundingBox()
    expect(submitBox).not.toBeNull()
    expect(submitBox!.x).toBeGreaterThanOrEqual(0)
    expect(submitBox!.x + submitBox!.width).toBeLessThanOrEqual(375)
  })
})
