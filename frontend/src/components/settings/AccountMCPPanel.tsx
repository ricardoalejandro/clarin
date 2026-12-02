'use client'

import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { mcpRequest, newClientPayload, stateLabels, type Connection, type Session, type Audit } from './accountMCP'

const base = '/api/settings/mcp'
const secondary = 'min-h-11 rounded-lg border border-slate-300 px-3 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50'
const primary = 'min-h-11 rounded-lg bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-50'
const field = 'min-h-11 w-full rounded-lg border border-slate-300 bg-white px-3 text-sm'
const date = (value: string) => new Date(value).toLocaleString('es-PE')
type Snapshot = { clients: Connection[]; sessions: Session[]; events: Audit[] }

function AccountConnections({ scope, accountName, accountId }: { scope: string; accountName: string; accountId: string }) {
  const [data, setData] = useState<Snapshot | null>(null)
  const [name, setName] = useState(''), [redirect, setRedirect] = useState(''), [write, setWrite] = useState(false)
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState('')
  const [generation, refresh] = useState(0)
  const task = useRef<AbortController | null>(null)
  const [loading, setLoading] = useState(true)
  const payload = newClientPayload(name, redirect, write)
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    void Promise.all([
      mcpRequest<{ clients: Connection[] }>(base + '/clients', scope, controller.signal),
      mcpRequest<{ sessions: Session[] }>(base + '/sessions', scope, controller.signal),
      mcpRequest<{ events: Audit[] }>(base + '/audit', scope, controller.signal),
    ]).then(([{clients}, {sessions}, {events}]) => {
      if (![clients, sessions, events].every(Array.isArray)) throw new Error('Respuesta incompleta. Vuelve a cargar las conexiones.')
      if (!controller.signal.aborted && getAuthScope() === scope) setData({ clients, sessions, events })
    }).catch(e => {
      if (!controller.signal.aborted && getAuthScope() === scope) { setError(e.message); setData(null) }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [scope, generation])
  useEffect(() => () => task.current?.abort(), [])
  async function save(path: string, method: string, body: object | undefined, message: string, create = false) {
    if (task.current || scope !== getAuthScope() || loading) return
    const controller = new AbortController()
    task.current = controller
    setBusy(true); setError(''); setNotice('')
    try {
      await mcpRequest(base + path, scope, controller.signal, method, body)
      if (controller.signal.aborted || scope !== getAuthScope()) return
      if (create) { setName(''); setRedirect(''); setWrite(false) }
      setNotice(message); setConfirm(''); setLoading(true); refresh(n => n + 1)
    } catch (e) {
      if (!controller.signal.aborted && scope === getAuthScope()) setError(e instanceof Error ? e.message : 'No se pudo guardar el cambio.')
    } finally { if (!controller.signal.aborted) { task.current = null; setBusy(false) } }
  }
  const locked = busy || loading
  return <section className="space-y-5" aria-label="Conexiones MCP">
    <header className="flex flex-wrap items-start justify-between gap-2">
      <div className="min-w-0"><h2 className="text-lg font-semibold text-slate-900">Conexiones MCP</h2>
        <p className="break-words text-sm text-slate-600">Gestiona el acceso a los chats individuales y grupales de {accountName || 'esta cuenta'}.</p><p className="break-all text-xs text-slate-600">ID de cuenta <code className="select-all">{accountId}</code></p></div>
      <button type="button" className={secondary} disabled={locked} onClick={() => refresh(n => n + 1)}>Actualizar</button>
    </header>
    {error && <p role="alert" className="text-sm text-red-700">{error}</p>}
    {notice && <p role="status" className="text-sm text-emerald-800">{notice}</p>}
    {loading && <p role="status" className="text-sm text-slate-500">Actualizando conexiones…</p>}
    {data && <>
      <form className="space-y-3 rounded-xl border border-slate-200 p-4" onSubmit={e => { e.preventDefault(); if (payload) void save('/clients', 'POST', payload, 'Conexión creada. Ya puedes copiar su ID para configurar ChatGPT.', true) }}>
        <h3 className="font-semibold text-slate-900">Nueva conexión de ChatGPT</h3>
        <label className="block text-sm">Nombre de la conexión<input className={field} value={name} onChange={e => setName(e.target.value)} maxLength={100} required /></label>
        <label className="block text-sm">URL de retorno de ChatGPT<input className={field} type="url" value={redirect} onChange={e => setRedirect(e.target.value)} placeholder="https://chatgpt.com/connector/oauth/…" required /></label>
        {redirect.trim() && !newClientPayload('x', redirect, false) && <p className="text-xs text-amber-800">Copia la URL exacta que muestra ChatGPT, sin parámetros ni fragmentos.</p>}
        <label className="flex min-h-11 items-center gap-2 text-sm"><input type="checkbox" checked={write} onChange={e => setWrite(e.target.checked)} />Permitir preparar mensajes para envío</label>
        <p className="text-sm text-slate-600">La lectura está incluida. Cada envío requiere que un administrador revise el texto y el destino en Clarín.</p>
        <button className={primary} type="submit" disabled={!payload || locked}>Crear conexión</button>
      </form>
      <div className="space-y-2"><h3 className="font-semibold">Conexiones de esta cuenta</h3>
        <p className="break-words text-xs text-slate-600">En ChatGPT, usa <code>{typeof window === 'undefined' ? '' : window.location.origin}/mcp</code> con OAuth y el ID de la conexión. Deja vacío el secreto de cliente.</p>
        {!data.clients.length && <p className="text-sm text-slate-500">No hay conexiones.</p>}
        {data.clients.map(c => <article className="space-y-2 rounded-xl border border-slate-200 p-3 text-sm" key={c.id}>
          <div className="flex flex-wrap items-baseline gap-2"><strong className="break-all">{c.name}</strong><span>{stateLabels[c.status] || c.status}</span><span className="text-slate-600">{c.allow_write ? 'Lectura y preparación de envíos' : 'Solo lectura'}</span></div>
          <div className="break-all text-xs text-slate-600">ID de cliente OAuth <code className="select-all">{c.oauth_client_id || c.id}</code></div>
          <div className="break-all text-xs text-slate-600">{c.oauth_redirect_uri}</div>
          {['active','blocked'].includes(c.status) && <div className="flex flex-wrap gap-2">
            <button type="button" className={secondary} disabled={locked} onClick={() => void save('/clients/' + c.id, 'PATCH', { status: c.status === 'active' ? 'blocked' : 'active' }, 'Estado de conexión actualizado.')}>{c.status === 'active' ? 'Bloquear' : 'Reactivar'}</button>
            {confirm !== c.id ? <button type="button" className={secondary} disabled={locked} onClick={() => setConfirm(c.id)}>Revocar</button> : <div className="flex flex-wrap items-center gap-2"><span>La revocación es definitiva.</span><button type="button" className={secondary} disabled={locked} onClick={() => setConfirm('')}>Volver</button><button type="button" className={secondary + ' text-red-700'} disabled={locked} onClick={() => void save('/clients/' + c.id, 'DELETE', undefined, 'Conexión revocada.')}>Confirmar revocación</button></div>}
          </div>}
        </article>)}
      </div>
      <details className="rounded-xl border p-3 text-sm"><summary className="cursor-pointer font-semibold">Sesiones ({data.sessions.length})</summary>
        {!data.sessions.length && <p className="mt-2">Sin sesiones.</p>}
        {data.sessions.map(s => <div key={s.id} className="mt-2 flex flex-wrap items-center gap-2 border-t pt-2"><span className="break-all">{s.client_name || 'Conexión'} · {stateLabels[s.status] || s.status} · {date(s.last_seen_at)}</span>
          {s.status === 'active' && <button type="button" className={secondary} disabled={locked} onClick={() => void save('/sessions/' + s.id, 'PATCH', { status: 'closed' }, 'Sesión cerrada.')}>Cerrar sesión MCP</button>}</div>)}
      </details>
      <details className="rounded-xl border p-3 text-sm"><summary className="cursor-pointer font-semibold">Actividad reciente ({data.events.length})</summary>
        {!data.events.length && <p className="mt-2">Sin actividad.</p>}
        {data.events.map(a => <div key={a.id} className="mt-2 break-all border-t pt-2">{date(a.created_at)} · {a.client_name || 'Conexión'} · {a.event_type}{a.tool_name && ' · ' + a.tool_name}</div>)}
      </details>
    </>}
  </section>
}
export default function AccountMCPPanel({ accountName, accountId }: { accountName: string; accountId: string }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (scope === 'server' || isAuthIdentityChanging(scope)) return null
  return <AccountConnections key={scope} scope={scope} accountName={accountName} accountId={accountId} />
}
