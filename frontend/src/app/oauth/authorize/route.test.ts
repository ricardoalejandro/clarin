// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'

describe('OAuth browser consent proxy', () => {
  it('passes the browser session and form to the backend without following its redirect', async () => {
    vi.stubEnv('MCP_INTERNAL_URL', '')
    vi.resetModules()
    const { POST } = await import('./route')
    const fetcher = vi.fn(async (_url: URL, _options: RequestInit) => new Response(null, { status:303, headers:{location:'/finished'} }))
    vi.stubGlobal('fetch', fetcher)
    try {
      const response = await POST(new Request('https://clarin.naperu.cloud/oauth/authorize', {method:'POST', headers:{cookie:'refresh-token=mock-refresh; auth-token=mock-login; unrelated=fixture',origin:'https://clarin.naperu.cloud','content-type':'application/x-www-form-urlencoded'},body:'decision=deny'}))
      const [url,options] = fetcher.mock.calls[0]
      expect(url.href).toBe('http://backend:8081/oauth/authorize')
      expect(options).toMatchObject({method:'POST',redirect:'manual',cache:'no-store'})
      expect(new Headers(options.headers).get('content-type')).toBe('application/x-www-form-urlencoded')
      expect(new Headers(options.headers).get('cookie')).toBe('auth-token=mock-login')
      expect(new Headers(options.headers).get('origin')).toBe('https://clarin.naperu.cloud')
      expect(new TextDecoder().decode(options.body as Uint8Array<ArrayBuffer>)).toBe('decision=deny')
      expect(response.status).toBe(303)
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
