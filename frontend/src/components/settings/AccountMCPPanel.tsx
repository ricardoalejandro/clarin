'use client'

import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Check, ChevronRight, History, Link2, Plus, RefreshCw } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { mcpRequest, type Audit, type Connection, type Sender, type Session } from './accountMCP'
import { isMCPPreview, primary, secondary } from './MCPSetup'
import { MCPWizard } from './MCPWizard'
import { MCPSessions } from './MCPSessions'
import { MCPConnectionRow, type OpenSection } from './MCPConnectionRow'

const base = '/api/settings/mcp'
const date = (value: string) => new Date(value).toLocaleString('es-PE')
type Snapshot = { clients: Connection[]; sessions: Session[]; events: Audit[]; senders: Sender[]; senderListAvailable: boolean; defaultOrigins?: string[] }

function AccountConnections({ scope, accountName, accountId, reviewId }: { scope: string; accountName: string; accountId: string; reviewId?: string }) {
  const [data, setData] = useState<Snapshot | null>(null)
  const [creating, setCreating] = useState(false)
  const [createdId, setCreatedId] = useState('')
  const [section, setSection] = useState<OpenSection | undefined>(reviewId ? {id: reviewId, action: 'guide'} : undefined)
  const editing = section?.action === 'edit' || section?.action === 'activate'
  const [stale, setStale] = useState(false)
  const banner = useRef<HTMLParagraphElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [generation, refresh] = useState(0)
  const [checkId, setCheckId] = useState('')
  const [checkedAt, setCheckedAt] = useState('')
  const task = useRef<AbortController | null>(null)
  const [loading, setLoading] = useState(true)
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true)
    setError('')
    void Promise.all([
      mcpRequest<{ clients: Connection[]; default_file_origins?: string[] }>(base + '/clients', scope, controller.signal),
      mcpRequest<{ sessions: Session[] }>(base + '/sessions', scope, controller.signal),
      mcpRequest<{ events: Audit[] }>(base + '/audit', scope, controller.signal),
      mcpRequest<{ senders: Sender[] }>(base + '/senders', scope, controller.signal).catch(() => null),
    ]).then(([{clients, default_file_origins}, {sessions}, {events}, lines]) => {
      if (![clients, sessions, events].every(Array.isArray)) throw new Error('Respuesta incompleta. Vuelve a cargar las conexiones.')
      if (controller.signal.aborted || getAuthScope() !== scope) return
      const senders = lines?.senders
      const senderListAvailable = Array.isArray(senders)
      setSection(previous => previous && clients.some(c => c.id === previous.id && (c.status === 'active' || c.status === 'blocked')) ? previous : undefined)
      setCheckedAt(new Date().toISOString())
      setStale(false)
      setData({ clients, sessions, events, senders: senderListAvailable ? senders : [], senderListAvailable, defaultOrigins: default_file_origins })
      if (!senderListAvailable) setError('No se pudieron consultar las líneas. Pulsa Actualizar para volver a intentarlo.')
    }).catch(e => {
      if (!controller.signal.aborted && getAuthScope() === scope) {
        setStale(true)
        setError(e instanceof Error ? e.message : 'No se pudieron cargar las conexiones.')
      }
    }).finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [scope, generation])
  useEffect(() => () => task.current?.abort(), [])
  async function save(path: string, method: string, body: object | undefined, message: string, guideId?: string) {
    if (task.current || scope !== getAuthScope() || loading || stale) return
    const controller = new AbortController()
    task.current = controller
    setBusy(true); setError(''); setNotice('')
    try {
      const result = await mcpRequest<{ client?: Connection }>(base + path, scope, controller.signal, method, body)
      if (controller.signal.aborted || scope !== getAuthScope()) return
      if (method === 'POST') {
        setCreating(false)
        setCreatedId(result.client?.id ?? '')
        setSection(result.client?.id ? { id: result.client.id, action: 'created' } : undefined)
        // A failed refresh must not suggest repeating an already successful creation.
        const client = result.client
        if (client?.id) setData(previous => previous && ({ ...previous, clients: [client, ...previous.clients.filter(c => c.id !== client.id)] }))
      } else {
        setCreatedId('')
        setSection(guideId ? { id: guideId, action: 'guide' } : undefined)
      }
      setCheckId(''); setNotice(message); setLoading(true); refresh(n => n + 1)
    } catch (e) {
      if (!controller.signal.aborted && scope === getAuthScope()) setError(e instanceof Error ? e.message : 'No se pudo guardar el cambio.')
    } finally { if (!controller.signal.aborted) { task.current = null; setBusy(false) } }
  }
  useEffect(() => {
    if (error) banner.current?.scrollIntoView?.({ block: 'nearest' })
    else if (createdId && notice) {
      title.current?.focus({ preventScroll: true })
      title.current?.scrollIntoView?.({ block: 'start' })
    }
  }, [error, notice, createdId])
  const locked = busy || loading || stale
  const lastExpiry = useRef(0)
  function reload(id = '') {
    if (busy || loading || task.current || getAuthScope() !== scope) return
    setNotice('')
    setCheckId(id)
    setLoading(true)
    refresh(n => n + 1)
  }
  // Use the server's remaining lifetime, even if the browser clock is off.
  // Re-read once per expiry. A renewed subscription will have a later deadline.
  useEffect(() => {
    if (locked || creating || !data || !checkedAt || (section && !['created', 'guide', 'setup'].includes(section.action))) return
    let expiry = Infinity
    let delay = 0
    for (const client of data.clients) {
      const check = client.events_check
      if (client.status !== 'active' || !client.events_enabled || !check?.expires_at ||
        !['active', 'offline', 'session_mismatch'].includes(check.state)) continue
      const end = Date.parse(check.expires_at)
      const remaining = end - Date.parse(check.checked_at)
      if (end > lastExpiry.current && end < expiry && remaining > 0 && remaining <= 86_401_000) {
        expiry = end
        delay = remaining
      }
    }
    if (!Number.isFinite(expiry)) return
    const due = Date.parse(checkedAt) + delay + 500
    const timer = window.setTimeout(() => {
      lastExpiry.current = expiry
      reload(section?.id)
    }, Math.max(0, due - Date.now()))
    return () => window.clearTimeout(timer)
  }, [locked, creating, data, checkedAt, scope, section])
  // Returning from ChatGPT should re-read the grant, never create a subscription.
  useEffect(() => {
    if (busy || loading || !section || !['created', 'guide', 'setup'].includes(section.action)) return
    const onReturn = () => {
      if (document.visibilityState === 'visible') reload(section.id)
    }
    document.addEventListener('visibilitychange', onReturn)
    return () => document.removeEventListener('visibilitychange', onReturn)
  }, [busy, loading, scope, section])
  function changeView(create: boolean) {
    setNotice(''); setCreatedId(''); setSection(undefined); setCreating(create)
    title.current?.focus({ preventScroll: true })
    title.current?.scrollIntoView?.({ block: 'start' })
  }
  const empty = data?.clients.length === 0
  const wizard = creating || empty
  const records = data?.clients ?? []
  const clients = createdId ? [...records.filter(c => c.id === createdId), ...records.filter(c => c.id !== createdId)] : records
  return <section className="mx-auto max-w-5xl space-y-4 text-sm leading-5 text-slate-700 [container-type:inline-size] [overflow-wrap:anywhere] [&_:focus-visible]:outline-emerald-700" aria-label="Conexiones MCP">
    <header className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 flex-[1_1_18rem] items-center gap-3">
        <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700"><Link2 size={21}/></span>
        <div className="min-w-0"><h2 tabIndex={-1} ref={title} className="text-lg font-semibold text-slate-900 outline-none">{wizard ? 'Conectar con ChatGPT' : 'Conexiones con ChatGPT'}</h2>
          <p className="text-[13px] text-slate-600">{accountName || 'Esta cuenta'} · WhatsApp Web y Contactos</p></div>
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={secondary} disabled={busy || loading} onClick={() => reload()}>
          <RefreshCw size={15} aria-hidden className={loading ? 'motion-safe:animate-spin' : ''}/> Actualizar
        </button>
        {data && !wizard && !editing && <button type="button" className={primary} disabled={locked} onClick={() => changeView(true)}><Plus size={16}/> Nueva conexión</button>}
      </div>
    </header>
    {notice && <p role="status" className="flex items-start gap-2 rounded-xl bg-emerald-50 p-3 text-emerald-900"><Check className="mt-0.5 shrink-0" size={16}/>{notice}</p>}
    {error && <p ref={banner} role="alert" className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-rose-900">{error}{stale && data && ' Mostramos la última información disponible. Pulsa Actualizar antes de hacer más cambios.'}</p>}
    {loading && !data && <p role="status" className="text-slate-600">Cargando conexiones…</p>}
    {data && <>
      {wizard ? <div className="mx-auto max-w-2xl space-y-4 rounded-2xl border border-slate-200 p-3 shadow-sm [@container(min-width:500px)]:p-5">
        <MCPWizard senders={data.senders} senderListAvailable={data.senderListAvailable} defaultOrigins={data.defaultOrigins}
          locked={locked} hasAssistant={clients.some(c => c.allow_send && c.status === 'active' && !c.events_enabled)}
          onCancel={empty ? undefined : () => changeView(false)}
          onCreate={body => void save('/clients', 'POST', body, isMCPPreview() ? 'Conexión de prueba creada en Clarín.' : 'Conexión creada en Clarín. Completa la autorización en ChatGPT.')} />
      </div> : <div className="divide-y divide-slate-200 rounded-2xl border border-slate-200 bg-white shadow-sm">
        {clients.map(c => <MCPConnectionRow key={c.id} connection={c}
          session={c.status === 'active' && (c.chatgpt_connected ?? data.sessions.some(s => s.client_id === c.id && s.status === 'active'))}
          senders={data.senders} senderListAvailable={data.senderListAvailable} defaultOrigins={data.defaultOrigins}
          locked={locked || (editing && section?.id !== c.id)}
          action={section?.id === c.id ? section.action : undefined}
          onOpen={action => {
            if (editing && section?.id !== c.id) return
            setCheckId('')
            setSection(action ? { id: c.id, action } : undefined)
            setNotice('')
            if (!action && c.id === createdId) setCreatedId('')
          }}
          onRefresh={() => reload(c.id)}
          checkResult={stale && !loading ? 'failed' : checkId !== c.id ? undefined : loading ? 'checking' : checkedAt}
          onUpdate={(body, guide) => void save('/clients/' + c.id, 'PATCH', body, guide
            ? 'Cambios guardados. Copia las instrucciones actualizadas en Dot y revisa la suscripción.'
            : c.status === 'active' && 'contact_tools' in body && Array.isArray(body.contact_tools) && body.contact_tools.length
            ? 'Permisos guardados. Pulsa «Autorizar Contactos» para revisar cómo vincularlos en ChatGPT.'
            : 'Configuración de la conexión actualizada.', guide ? c.id : undefined)}
          onRevoke={() => void save('/clients/' + c.id, 'DELETE', undefined, 'Conexión revocada.')}
        />)}
      </div>}
      {(!wizard || data.sessions.length + data.events.length > 0) && <div className="divide-y divide-slate-100 text-[13px]">
        <MCPSessions clients={data.clients} sessions={data.sessions} locked={locked || editing}
          onClose={id => void save('/sessions/' + encodeURIComponent(id), 'PATCH', { status: 'closed' }, 'Sesión cerrada.')} />
        <details className="group"><summary className="flex min-h-11 cursor-pointer items-center gap-2 py-2 font-medium text-slate-700"><History aria-hidden size={16}/> Actividad reciente ({data.events.length}) <ChevronRight aria-hidden size={16} className="ml-auto group-open:rotate-90"/></summary>
          {!data.events.length && <p>Sin actividad.</p>}
          {data.events.map(a => <div key={a.id} className="border-t py-2">{date(a.created_at)} · {a.client_name || 'Conexión'} · {a.event_type}{a.tool_name && ' · ' + a.tool_name}</div>)}
          <p className="mt-2 text-xs text-slate-600">ID de cuenta <code className="select-all">{accountId}</code></p>
        </details>
      </div>}
    </>}
  </section>
}
export default function AccountMCPPanel({ accountName, accountId, reviewId }: { accountName: string; accountId: string; reviewId?: string }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (scope === 'server' || isAuthIdentityChanging(scope)) return null
  return <AccountConnections key={scope} scope={scope} accountName={accountName} accountId={accountId} reviewId={reviewId} />
}
