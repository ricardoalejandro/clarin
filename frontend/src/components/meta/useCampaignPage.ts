'use client'

import { useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { nextCampaignPage, readCampaignPage, type CampaignPage } from './campaigns'
import type { Owner } from './model'
import { messageFor, studioHeaders, type Studio } from './useStudio'

type Loaded = { scope: string; depth: number; value: CampaignPage }

export function useCampaignPage({ account, user }: Owner, checkAccess: Studio['checkAccess'], path: string, refresh = 0, poll = 0) {
  const [page, setPage] = useState<Loaded>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [more, setMore] = useState<Loaded & { version: number; query: string }>()
  const [retry, setRetry] = useState(0)
  const [restart, setRestart] = useState(0)
  const previousPoll = useRef(poll)
  const scope = account + ':' + user + ':' + path
  const version = refresh + poll
  const data = page?.scope === scope ? page.value : undefined
  const position = more?.scope === scope ? more : undefined
  useEffect(() => {
    if (!path) return
    const passive = previousPoll.current !== poll
    previousPoll.current = poll
    const ctl = new AbortController()
    const timeout = window.setTimeout(() => { ctl.abort(); setError('Se agotó el tiempo de espera.'); setLoading(false) }, 30000)
    setLoading(true)
    setError('')
    // A changed operation can move across cursors. Rebuild only the pages
    // already requested, then replace the visible snapshot in one step.
    const load = async () => {
      const append = position?.version === version ? position : undefined
      const depth = position ? position.depth + 1 : 1
      let value = append?.value
      let query = append?.query ?? ''
      for (let n = (append?.depth ?? 0) + 1; n <= depth; n++) {
        const result = await api<CampaignPage>('/api/meta' + path + query, {
          signal: ctl.signal, cache: 'no-store', headers: studioHeaders({ account, user }), authMode: passive ? 'passive' : 'active',
        })
        if (ctl.signal.aborted || !checkAccess(result)) return
        if (!result.success) throw new Error(result.error || 'No se pudo consultar la actividad.')
        value = readCampaignPage(path, result.data, value)
        const next = nextCampaignPage(value)
        if (value.has_more && (!next || next === query)) throw new Error('La actividad cambió. Actualiza para continuar.')
        if (!next || n === depth) {
          setPage({ scope, value, depth: n })
          return
        }
        query = next
      }
    }
    void load().catch(e => { if (!ctl.signal.aborted) setError(messageFor(e)) })
      .finally(() => {
        window.clearTimeout(timeout)
        if (!ctl.signal.aborted) setLoading(false)
      })
    return () => { window.clearTimeout(timeout); ctl.abort() }
  }, [account, user, checkAccess, path, position, scope, version, poll, retry, restart])
  const next = nextCampaignPage(data)
  return { data, loading, error, hasMore: !error && !!next,
    more: () => { if (page?.scope === scope && next && !loading && !error) setMore({ ...page, version, query: next }) },
    retry: () => setRetry(n => n + 1),
    reset: () => { setMore(undefined); setPage(undefined); setRestart(n => n + 1) },
  }
}
