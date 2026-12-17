// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'

describe('OAuth browser consent proxy', () => {
  it.each(['allow', 'deny'])('preserves state and returns a single callback on %s', async decision => {
    vi.stubEnv('MCP_INTERNAL_URL', '')
    vi.resetModules()
    const { GET, POST } = await import('./route')
    const state = 'opaque+/=%&?# state'
    const callback = 'https://chatgpt.com/connector/oauth/fixture'
    const query = new URLSearchParams({ state, redirect_uri: callback, response_type: 'code' })
    const endpoint = 'https://clarin.naperu.cloud/oauth/authorize?' + query
    const result = new URLSearchParams({ state })
    if (decision === 'allow') result.set('code', 'mock-code')
    else result.set('error', 'access_denied')
    const location = callback + '?' + result
    const fetcher = vi.fn(async (_url: URL, options: RequestInit) => options.method === 'GET'
      ? new Response('consent', { headers: { 'cache-control': 'no-store' } })
      : new Response(null, { status: 303, headers: { location, 'cache-control': 'no-store' } }))
    vi.stubGlobal('fetch', fetcher)
    try {
      const cookie = 'refresh-token=mock-refresh; auth-token=mock-login; unrelated=fixture'
      const page = await GET(new Request(endpoint, { headers: { cookie } }))
      expect(page.status).toBe(200)
      expect(page.headers.get('cache-control')).toBe('no-store')
      const body = 'consent=fixture&decision=' + decision
      const response = await POST(new Request(endpoint, {
        method: 'POST', body,
        headers: { cookie, origin: 'https://clarin.naperu.cloud', 'content-type': 'application/x-www-form-urlencoded' },
      }))
      expect(fetcher.mock.calls.map(([, options]) => options.method)).toEqual(['GET', 'POST'])
      for (const [url, options] of fetcher.mock.calls) {
        expect(url.href).toBe('http://backend:8081/oauth/authorize?' + query)
        expect(url.searchParams.getAll('state')).toEqual([state])
        expect(options).toMatchObject({ redirect: 'manual', cache: 'no-store' })
        expect(new Headers(options.headers).get('cookie')).toBe('auth-token=mock-login')
      }
      const options = fetcher.mock.calls[1][1]
      expect(new Headers(options.headers).get('content-type')).toBe('application/x-www-form-urlencoded')
      expect(new Headers(options.headers).get('origin')).toBe('https://clarin.naperu.cloud')
      expect(new TextDecoder().decode(options.body as Uint8Array<ArrayBuffer>)).toBe(body)
      expect(response.status).toBe(303)
      expect(response.headers.get('location')).toBe(location)
      expect(response.headers.get('cache-control')).toBe('no-store')
    } finally { vi.unstubAllGlobals(); vi.unstubAllEnvs() }
  })
  it('rejects an oversized form without sending it upstream', async () => {
    const { POST } = await import('./route')
    const fetcher = vi.fn()
    vi.stubGlobal('fetch', fetcher)
    try {
      const response = await POST(new Request('https://clarin.naperu.cloud/oauth/authorize', {method:'POST', body:'x'.repeat(4097)}))
      expect(response.status).toBe(413)
      expect(fetcher).not.toHaveBeenCalled()
    } finally { vi.unstubAllGlobals() }
  })
})
