import type { MetadataRoute } from 'next'

// Keep the static artifact used by Offline V5 without injecting a second link via app/manifest.ts.
export const dynamic = 'force-static'

export function GET() {
  const manifest: MetadataRoute.Manifest = {
    id: '/',
    name: 'Clarin',
    short_name: 'Clarin',
    description: 'Chats, contactos, programas, encuestas y tareas de Clarin.',
    start_url: '/dashboard',
    scope: '/',
    display: 'standalone',
    background_color: '#f8fafc',
    theme_color: '#0f172a',
    lang: 'es-PE',
    orientation: 'any',
    categories: ['business', 'productivity'],
    icons: [
      {
        src: '/icons/clarin-192.png',
        sizes: '192x192',
        type: 'image/png',
        purpose: 'any',
      },
      {
        src: '/icons/clarin-512.png',
        sizes: '512x512',
        type: 'image/png',
        purpose: 'any',
      },
      {
        src: '/icons/clarin-maskable-512.png',
        sizes: '512x512',
        type: 'image/png',
        purpose: 'maskable',
      },
    ],
  }
  return Response.json(manifest, {
    headers: {
      'Content-Type': 'application/manifest+json',
      'Cache-Control': 'public, max-age=0, must-revalidate',
    },
  })
}
