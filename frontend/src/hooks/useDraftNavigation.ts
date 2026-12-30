'use client'

import { useLayoutEffect, useRef, useState } from 'react'

/**
 * Keep unsaved work in memory. Only user navigation needs a decision. Login,
 * permission revocations and programmatic redirects must never be blocked.
 */
export function useDraftNavigation(active: boolean, draft: unknown, otherDraft?: unknown) {
  const [confirming, setConfirming] = useState(false)
  const decision = useRef<((leave: boolean) => void) | null>(null)
  const revision = useRef(0)
  useLayoutEffect(() => { revision.current++ }, [draft, otherDraft])

  const finish = (leave: boolean) => {
    const resolve = decision.current
    decision.current = null
    setConfirming(false)
    resolve?.(leave)
  }

  useLayoutEffect(() => {
    if (!active) {
      setConfirming(false)
      return
    }
    let disposed = false
    let replay: HTMLAnchorElement | null = null
    const requestLeave = () => {
      if (decision.current || disposed) return Promise.resolve(false)
      return new Promise<boolean>(resolve => {
        decision.current = resolve
        setConfirming(true)
      })
    }
    const beforeUnload = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    const follow = (event: MouseEvent) => {
      if (event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return
      const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[href]') : null
      if (!link || link === replay || link.hasAttribute('download') || (link.target && link.target.toLowerCase() !== '_self')) return
      if (link.origin !== location.origin || !(link.pathname === '/dashboard' || link.pathname.startsWith('/dashboard/'))) return
      if (link.pathname === location.pathname && link.search === location.search) return
      event.preventDefault()
      event.stopPropagation()
      const href = link.href
      const original = location.href
      const version = revision.current
      void requestLeave().then(leave => {
        if (!leave || disposed || version !== revision.current || !link.isConnected || link.href !== href || location.href !== original) return
        // Preserve Next's Link handler and the mobile menu's own close action.
        replay = link
        try { link.click() } finally { replay = null }
      })
    }
    const unregister = window.__CLARIN_NAVIGATION_HISTORY__?.register({
      requestLeave,
      revision: () => String(revision.current),
    })
    document.addEventListener('click', follow, true)
    window.addEventListener('beforeunload', beforeUnload)
    return () => {
      disposed = true
      unregister?.()
      decision.current?.(false)
      decision.current = null
      document.removeEventListener('click', follow, true)
      window.removeEventListener('beforeunload', beforeUnload)
    }
  }, [active])

  return { confirming: active && confirming, stay: () => finish(false), leave: () => finish(true) }
}
