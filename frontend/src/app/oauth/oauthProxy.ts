const MCP_INTERNAL_URL = process.env.MCP_INTERNAL_URL || 'http://backend:8081'

export const dynamic = 'force-dynamic'

// Apply the same form limits as the Go handlers before buffering an untrusted body.
async function readForm(request: Request, limit: number): Promise<Uint8Array<ArrayBuffer> | null> {
  if (Number(request.headers.get('content-length')) > limit) return null
  const reader = request.body?.getReader()
  if (!reader) return new Uint8Array()
  const buffer = new Uint8Array(limit)
  let used = 0
  try {
    for (;;) {
      const {done, value} = await reader.read()
      if (done) return buffer.subarray(0, used)
      if (value.length > limit - used) { await reader.cancel(); return null }
      buffer.set(value, used)
      used += value.length
    }
  } finally { reader.releaseLock() }
}

export async function proxyOAuthRequest(request: Request, pathname: string) {
  const incomingURL = new URL(request.url)
  const targetURL = new URL(pathname, MCP_INTERNAL_URL)
  targetURL.search = incomingURL.search

  const headers = new Headers()
  for (const key of ['accept', 'content-type', 'user-agent', 'origin', 'authorization']) {
    const value = request.headers.get(key)
    if (value) headers.set(key, value)
  }
  // Consent checks the current dashboard login. The token endpoint does not use
  // browser cookies, and the refresh cookie is never needed at either endpoint.
  if (pathname === '/oauth/authorize') {
    const login = request.headers.get('cookie')?.split(';').map(value => value.trim()).find(value => value.startsWith('auth-token='))
    if (login) headers.set('cookie', login)
  }

  const hasBody = request.method !== 'GET' && request.method !== 'HEAD'
  const body = hasBody ? await readForm(request, pathname === '/oauth/authorize' ? 4096 : 16384) : undefined
  if (body === null) return new Response(null, { status: 413, headers:{ 'cache-control':'no-store' } })
  const upstream = await fetch(targetURL, {
    method: request.method, headers, body, signal: request.signal, cache: 'no-store', redirect: 'manual',
  })
  const responseHeaders = new Headers(upstream.headers)
  responseHeaders.delete('content-encoding')
  responseHeaders.delete('content-length')
  responseHeaders.delete('transfer-encoding')

  return new Response(upstream.body, {
    status: upstream.status, statusText: upstream.statusText, headers: responseHeaders,
  })
}
