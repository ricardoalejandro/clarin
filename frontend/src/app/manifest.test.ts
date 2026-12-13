import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it } from 'vitest'
import RootLayout, { metadata } from './layout'
import { GET } from './manifest.webmanifest/route'

describe('PWA manifest', () => {
  it('requests exactly one same-origin manifest with the preview session', () => {
    const html = renderToStaticMarkup(RootLayout({ children: null }))
    const doc = new DOMParser().parseFromString(html, 'text/html')
    const links = doc.head.querySelectorAll('link[rel="manifest"]')
    expect(metadata.manifest).toBeUndefined()
    expect(links).toHaveLength(1)
    expect(links[0].getAttribute('href')).toBe('/manifest.webmanifest')
    expect(links[0].getAttribute('crossorigin')).toBe('use-credentials')
  })

  it('opens the authenticated dashboard in standalone mode with installable icons', async () => {
    const response = GET()
    expect(response.headers.get('content-type')).toBe('application/manifest+json')
    expect(response.headers.get('cache-control')).toBe('public, max-age=0, must-revalidate')
    const value = await response.json()
    expect(value.start_url).toBe('/dashboard')
    expect(value.scope).toBe('/')
    expect(value.display).toBe('standalone')
    expect(value.icons).toEqual(expect.arrayContaining([
      expect.objectContaining({ src: '/icons/clarin-192.png', sizes: '192x192', purpose: 'any' }),
      expect.objectContaining({ src: '/icons/clarin-512.png', sizes: '512x512', purpose: 'any' }),
      expect.objectContaining({ src: '/icons/clarin-maskable-512.png', sizes: '512x512', purpose: 'maskable' }),
    ]))
  })
})
