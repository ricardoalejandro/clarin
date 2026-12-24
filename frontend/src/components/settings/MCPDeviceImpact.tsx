import { useEffect, useState } from 'react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { mcpRequest } from './accountMCP'

type Impact = { client_id: string; name: string; deliveries: number; notices: number }

// Mounted only for an account administrator. Never reuse an earlier page's
// result when the tenant, selected device or observed bindings change.
export function useMCPDeviceImpact(scope?: string, deviceId?: string) {
  const [result, setResult] = useState<{scope: string; deviceId?: string; rows: Impact[] | null}>()
  useEffect(() => {
    setResult(undefined)
    if (!scope || isAuthIdentityChanging(scope)) return
    const controller = new AbortController()
    const query = deviceId ? '?device_id=' + encodeURIComponent(deviceId) : ''
    void mcpRequest<{connections: Impact[]}>('/api/settings/mcp/device-impact' + query, scope, controller.signal)
      .then(data => {
        if (!controller.signal.aborted && getAuthScope() === scope) {
          setResult({ scope, deviceId, rows: Array.isArray(data.connections) ? data.connections : null })
        }
      })
      .catch(() => {
        if (!controller.signal.aborted && getAuthScope() === scope) setResult({ scope, deviceId, rows: null })
      })
    return () => controller.abort()
  }, [scope, deviceId])
  if (!scope) return []
  if (scope !== getAuthScope() || isAuthIdentityChanging(scope)) return undefined
  return result?.scope === scope && result.deviceId === deviceId ? result.rows : undefined
}

export function MCPDeviceReview({ scope, onReview }: { scope: string; onReview: (id: string) => void }) {
  const issues = useMCPDeviceImpact(scope)
  if (!issues?.length) return null
  return <aside className="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-950">
    <p>Dot no recibe mensajes en estas conexiones. Revisa la línea antes de volver a autorizarla.</p>
    {issues.map(c => <button key={c.client_id} type="button" onClick={() => onReview(c.client_id)}
      className="mr-3 min-h-11 max-w-full break-words text-left font-semibold underline underline-offset-4">
      Revisar <bdi>{c.name}</bdi>
    </button>)}
  </aside>
}
