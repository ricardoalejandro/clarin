import { useCallback, useEffect, useRef, useState } from 'react'
import { getAuthScope } from '@/lib/authScope'
import { CONTACT_LIST_CHANGED, validateContactSnapshot } from './contactSearch'

export interface RelatedPage<T> {
  related?: T[]
  related_total?: number
  related_has_more?: boolean
  can_search_chats?: boolean
  snapshot?: string
}

export function includeRelated(params: URLSearchParams, offset = 0) {
  params.set('include_related', 'true')
  params.set('related_offset', String(offset))
  params.set('related_limit', '5')
}

/** Related pages never enter the direct list, its virtualizer, or its action payloads. */
export function useRelatedContacts<T extends { id: string }>(authScope: string, token: string | null, query: string) {
  const [page, setPage] = useState<RelatedPage<T>>({})
  const [loadingRelated, setLoading] = useState(false)
  const [relatedError, setError] = useState('')
  const controller = useRef<AbortController | null>(null)
  useEffect(() => () => controller.current?.abort(), [authScope, query])

  const resetRelated = useCallback((data?: RelatedPage<T>) => {
    controller.current?.abort()
    setLoading(false)
    setError('')
    setPage(data?.can_search_chats && data.related?.length ? {
      related: data.related, related_total: data.related_total,
      related_has_more: data.related_has_more, snapshot: data.snapshot,
    } : {})
  }, [])

  const loadRelated = async () => {
    if (!page.related_has_more || loadingRelated || !page.snapshot || !token || authScope !== getAuthScope()) return
    controller.current?.abort()
    const request = new AbortController()
    controller.current = request
    const current = () => !request.signal.aborted && authScope === getAuthScope()
    setLoading(true)
    setError('')
    try {
      const params = new URLSearchParams(query)
      const rows = page.related || []
      includeRelated(params, rows.length)
      params.set('limit', '1')
      params.set('offset', '0')
      params.set('has_phone', 'false')
      const response = await fetch('/api/contacts?' + params, { signal: request.signal, headers: { Authorization: 'Bearer ' + token } })
      const next = await response.json() as RelatedPage<T> & { success: boolean }
      if (!current()) return
      if (!response.ok || !next.success) throw new Error('No se pudieron cargar las fichas relacionadas.')
      if (!next.can_search_chats) { resetRelated(); return }
      validateContactSnapshot(next.snapshot, page.snapshot)
      const combined = rows.concat(next.related || [])
      if (!next.related?.length || next.related_total !== page.related_total || new Set(combined.map(row => row.id)).size !== combined.length) throw new Error(CONTACT_LIST_CHANGED)
      setPage({ ...page, related: combined, related_has_more: next.related_has_more })
    } catch {
      if (current()) setError('No se pudieron verificar las fichas relacionadas. Vuelve a cargar los resultados.')
    } finally {
      if (current()) setLoading(false)
    }
  }

  return { page, loadingRelated, relatedError, loadRelated, resetRelated }
}
