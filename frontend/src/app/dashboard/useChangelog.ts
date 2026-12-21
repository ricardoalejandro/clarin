import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'

type Build = { title: string; items: { emoji: string; text: string }[] }
type Section = { date: string; builds: Build[] }
export type Changelog = { phase: 'loading' | 'error' } | { phase: 'ready'; sections: Section[]; version?: string; summary?: boolean; technical?: Section[] }

export function parseChangelog(source: string): Section[] {
  const sections: Section[] = []
  let current: Section | undefined
  for (const line of source.split(/\r?\n/)) {
    if (line.startsWith('## ')) {
      current = line.startsWith('## Dev') ? undefined : { date: line.slice(3).trim(), builds: [] }
      if (current) sections.push(current)
    } else if (line.startsWith('### ') && current) {
      current.builds.push({ title: line.slice(4).trim(), items: [] })
    } else if (line.startsWith('- ') && current?.builds.length) {
      const text = line.slice(2).trim()
      const emoji = ['✨', '🐛', '💄', '⚡', '🔧'].find(value => text.startsWith(value)) || ''
      current.builds[current.builds.length - 1].items.push({ emoji, text: text.slice(emoji.length).trim() })
    }
  }
  return sections.filter(section => section.builds.length > 0)
}

// Novedades belongs to the current session. Never reuse it in another account
// or ask the public version probe for protected content.
type ReleaseOwner = {
  user: { id: string; account_id: string; product_version?: string; product_build?: string; product_release_pending?: boolean }
  scope: string
}

export function useChangelog(isOffline: boolean, owner?: ReleaseOwner | null, build = 'dev') {
  const [changelog, setChangelog] = useState<Changelog | null>(null)
  const request = useRef<AbortController | null>(null)

  const close = useCallback(() => {
    request.current?.abort()
    setChangelog(null)
  }, [])

  useEffect(() => {
    const unsubscribe = subscribeAuthScope(close)
    return () => {
      unsubscribe()
      request.current?.abort()
    }
  }, [close])

  useEffect(() => {
    if (isOffline) close()
  }, [isOffline, close])

  // Claim only from a visible, authenticated dashboard running the same build.
  // The server chooses one tab/device and sends only this release's product text.
  // No request is made after /me reports that this login has seen it.
  useEffect(() => {
    if (!owner || isOffline) return
    const { user, scope } = owner
    if (!user.product_release_pending || !user.product_version || !user.product_build ||
        (build !== 'dev' && build !== user.product_build)) return
    const controller = new AbortController()
    const current = () => !controller.signal.aborted && getAuthScope() === scope && !isAuthIdentityChanging(scope)
    let started = false
    const claim = async () => {
      if (started || document.hidden || !current() || request.current) return
      started = true
      request.current = controller
      const timeout = window.setTimeout(() => controller.abort(), 10000)
      try {
        const { success, data } = await api<{ success: boolean; show: boolean; version: string; changelog: string }>('/api/changelog/claim', {
          method: 'POST', authMode: 'background', cache: 'no-store', signal: controller.signal,
          body: JSON.stringify({ version: user.product_version, build: user.product_build, user_id: user.id, account_id: user.account_id }),
        })
        if (!current() || !success || !data?.success || data.show !== true || data.version !== user.product_version || typeof data.changelog !== 'string') return
        const sections = parseChangelog(data.changelog)
        if (sections.length) setChangelog({ phase: 'ready', summary: true, version: data.version, sections: sections.slice(0, 1) })
      } catch {
        // The user's work must remain available. The full history is always on demand.
      } finally {
        window.clearTimeout(timeout)
        if (request.current === controller) request.current = null
      }
    }
    const timer = window.setTimeout(claim, 0)
    document.addEventListener('visibilitychange', claim)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', claim)
      controller.abort()
      if (request.current === controller) request.current = null
    }
  }, [owner, isOffline, build])

  const open = async () => {
    const scope = getAuthScope()
    if (isOffline || isAuthIdentityChanging(scope)) return
    request.current?.abort()
    const controller = new AbortController()
    request.current = controller
    const { signal } = controller
    const current = () => !signal.aborted && scope === getAuthScope()
    setChangelog({ phase: 'loading' })
    const timeout = window.setTimeout(() => {
      if (current()) {
        controller.abort()
        setChangelog({ phase: 'error' })
      }
    }, 15000)
    const cancelTimeout = () => window.clearTimeout(timeout)
    signal.addEventListener('abort', cancelTimeout, { once: true })
    try {
      const { success, data } = await api<{ success: boolean; changelog: string; product_notes?: string; version?: string }>('/api/changelog', {
        method: 'GET', cache: 'no-store', signal,
      })
      if (!current()) return
      if (!success || !data?.success || typeof data.changelog !== 'string') {
        setChangelog({ phase: 'error' })
        return
      }
      const hasArchive = typeof data.product_notes === 'string'
      setChangelog({
        phase: 'ready', sections: parseChangelog(data.product_notes ?? data.changelog),
        ...(data.version ? { version: data.version } : {}),
        ...(hasArchive ? { technical: parseChangelog(data.changelog) } : {}),
      })
    } catch {
      if (current()) setChangelog({ phase: 'error' })
    } finally {
      cancelTimeout()
      if (request.current === controller) request.current = null
    }
  }

  return { changelog: isOffline ? null : changelog, open, close }
}
