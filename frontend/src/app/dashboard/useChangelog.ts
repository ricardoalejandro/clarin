import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'

type Build = { title: string; items: { emoji: string; text: string }[] }
type Section = { date: string; builds: Build[] }
type Changelog = { phase: 'loading' | 'error' } | { phase: 'ready'; sections: Section[] }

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
export function useChangelog(isOffline: boolean) {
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
      const { success, data } = await api<{ success: boolean; changelog: string }>('/api/changelog', {
        method: 'GET', cache: 'no-store', signal,
      })
      if (!current()) return
      if (!success || !data?.success || typeof data.changelog !== 'string') {
        setChangelog({ phase: 'error' })
        return
      }
      setChangelog({ phase: 'ready', sections: parseChangelog(data.changelog) })
    } catch {
      if (current()) setChangelog({ phase: 'error' })
    } finally {
      cancelTimeout()
      if (request.current === controller) request.current = null
    }
  }

  return { changelog: isOffline ? null : changelog, open, close }
}
