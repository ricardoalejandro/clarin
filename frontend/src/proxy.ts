import { NextResponse } from 'next/server'
import type { NextRequest } from 'next/server'

const APP_HOST = 'clarin.naperu.cloud'
const MARKETING_HOST = 'landing.clarin.naperu.cloud'
const APP_URL = process.env.NEXT_PUBLIC_APP_URL || `https://${APP_HOST}`

function getHost(request: NextRequest) {
  return (request.headers.get('host') || '').split(':')[0].toLowerCase()
}

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl
  const host = getHost(request)
  const isMarketingHost = host === MARKETING_HOST

  if (
    isMarketingHost &&
    (pathname.startsWith('/api') || pathname.startsWith('/ws') || pathname.startsWith('/mcp') || pathname.startsWith('/oauth') || pathname.startsWith('/.well-known') || pathname === '/health')
  ) {
    return new NextResponse('Not found', { status: 404 })
  }

  if (pathname === '/signup') {
    return NextResponse.redirect(new URL('/login', isMarketingHost ? APP_URL : request.url))
  }

  if (isMarketingHost && (pathname === '/login' || pathname.startsWith('/dashboard'))) {
    return NextResponse.redirect(new URL(`${pathname}${request.nextUrl.search}`, APP_URL))
  }

  // /dashboard cannot see the HttpOnly refresh cookie scoped to /api/auth.
  // Its neutral loading shell verifies /me and recovers credentials before
  // rendering private pages. Authorization remains enforced by each API.
  return NextResponse.next()
}

export const config = {
  matcher: ['/', '/login', '/signup', '/dashboard/:path*', '/api/:path*', '/ws/:path*', '/mcp/:path*', '/oauth/:path*', '/.well-known/:path*', '/health'],
}
