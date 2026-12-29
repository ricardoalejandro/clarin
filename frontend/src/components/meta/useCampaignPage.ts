'use client'

import { useEffect, useState } from 'react'
import { api } from '@/lib/api'
import { nextCampaignPage, readCampaignPage, type CampaignPage } from './campaigns'
import type { Owner } from './model'
import { messageFor, studioHeaders, type Studio } from './useStudio'

export function useCampaignPage({ account, user }: Owner, checkAccess: Studio['checkAccess'], path: string, refresh = 0) {
  const [page, setPage] = useState<{ path: string; value: CampaignPage }>()
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [more, setMore] = useState<{ path: string; refresh: number; query: string; value: CampaignPage }>()
  const [retry, setRetry] = useState(0)
  const [restart, setRestart] = useState(0)
  const data = page?.path === path ? page.value : undefined
  const position = more?.path === path && more.refresh === refresh ? more : undefined
  useEffect(() => {
    if (!path) return
    const ctl = new AbortController()
    const timeout = window.setTimeout(() => { ctl.abort(); setError('Se agotó el tiempo de espera.'); setLoading(false) }, 30000)
    setLoading(true)
    setError('')
    // Capture exactly the pages for this cursor. A cancelled read cannot
    // append its data to another campaign or account.
    void api<CampaignPage>('/api/meta' + path + (position?.query ?? ''), {
      signal: ctl.signal, cache: 'no-store', headers: studioHeaders({ account, user }),
    }).then(result => {
      if (ctl.signal.aborted || !checkAccess(result)) return
      if (!result.success) throw new Error(result.error || 'No se pudo consultar la actividad.')
      setPage({ path, value: readCampaignPage(path, result.data, position?.value) })
    }).catch(e => { if (!ctl.signal.aborted) setError(messageFor(e)) })
      .finally(() => {
        window.clearTimeout(timeout)
        if (!ctl.signal.aborted) setLoading(false)
      })
    return () => { window.clearTimeout(timeout); ctl.abort() }
  }, [account, user, checkAccess, path, position, refresh, retry, restart])
  const next = nextCampaignPage(data)
  return { data, loading, error, hasMore: !!next,
    more: () => { if (data && next && !loading) setMore({ path, refresh, query: next, value: data }) },
    retry: () => setRetry(n => n + 1),
    reset: () => { setMore(undefined); setPage(undefined); setRestart(n => n + 1) },
  }
}
