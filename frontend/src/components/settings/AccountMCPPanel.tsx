'use client'

import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Check, ChevronDown, History, Link2, MessageCircle, Pencil, Plus, RefreshCw, ShieldCheck, Smartphone } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import {
  connectionAccess, connectionEventSettings, connectionEventStatus, connectionFilePolicy, connectionSender,
  editedClientPayload, eventStatusLabels, mcpRequest, profileLabels, stateLabels,
  type Access, type Audit, type Connection, type EventSettingsDraft, type FilePolicyDraft, type Sender, type Session,
} from './accountMCP'
import { AccessFields, EventSettingsFields, FilePolicyFields } from './MCPAccessFields'
import { ConnectionSetup, Progress, isMCPPreview, primary, secondary } from './MCPSetup'
import { MCPWizard } from './MCPWizard'
import { DotActivationGuide } from './DotActivationGuide'

const base = '/api/settings/mcp'
const date = (value: string) => new Date(value).toLocaleString('es-PE')
type Snapshot = { clients: Connection[]; sessions: Session[]; events: Audit[]; senders: Sender[]; senderListAvailable: boolean; defaultOrigins?: string[] }
const readOnly: Access = { profile: 'read', epoch: '' }

function AccountConnections({ scope, accountName, accountId }: { scope: string; accountName: string; accountId: string }) {
  const [data, setData] = useState<Snapshot | null>(null)
  const [creating, setCreating] = useState(false)
  const [createdId, setCreatedId] = useState('')
  const [expanded, setExpanded] = useState('')
  const banner = useRef<HTMLParagraphElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const [editing, setEditing] = useState<Connection | null>(null)
  const [editAccess, setEditAccess] = useState<Access>(readOnly)
  const [editFilePolicy, setEditFilePolicy] = useState<FilePolicyDraft>(() => connectionFilePolicy())
  const [editEventSettings, setEditEventSettings] = useState<EventSettingsDraft>(() => connectionEventSettings())
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState('')
  const [generation, refresh] = useState(0)
  const task = useRef<AbortController | null>(null)
  const [loading, setLoading] = useState(true)
  const editPayload = editing && editedClientPayload(editing, editAccess, data?.senders ?? [], editFilePolicy, editEventSettings)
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
      setEditing(previous => previous && clients.some(c => c.id === previous.id) ? previous : null)
      setData({ clients, sessions, events, senders: senderListAvailable ? senders : [], senderListAvailable, defaultOrigins: default_file_origins })
      if (!senderListAvailable) setError('No se pudieron consultar las líneas. Pulsa Actualizar para volver a intentarlo.')
    }).catch(e => {
      if (!controller.signal.aborted && getAuthScope() === scope) { setError(e instanceof Error ? e.message : 'No se pudieron cargar las conexiones.') }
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
      const result = await mcpRequest<{ client?: Connection }>(base + path, scope, controller.signal, method, body)
      if (controller.signal.aborted || scope !== getAuthScope()) return
      if (create) {
        setCreating(false)
        setCreatedId(result.client?.id ?? '')
        setExpanded(result.client?.id ?? '')
        // A failed refresh must not suggest repeating an already successful creation.
        const client = result.client
        if (client?.id) setData(previous => previous && ({ ...previous, clients: [client, ...previous.clients.filter(c => c.id !== client.id)] }))
      } else {
        setCreatedId('')
        setExpanded('')
      }
      setEditing(null)
      setNotice(message); setConfirm(''); setLoading(true); refresh(n => n + 1)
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
  const locked = busy || loading
  const reload = () => { if (!locked) refresh(n => n + 1) }
  function changeView(create: boolean) {
    setConfirm(''); setNotice(''); setCreatedId(''); setExpanded(''); setCreating(create)
    title.current?.focus({ preventScroll: true })
    title.current?.scrollIntoView?.({ block: 'start' })
  }
  function edit(c: Connection, activateDot = false) {
    setEditAccess(connectionAccess(c))
    setEditFilePolicy(connectionFilePolicy(c))
    setEditEventSettings(activateDot ? { enabled: true, phone: '' } : connectionEventSettings(c))
    setEditing(c); setConfirm(''); setNotice(''); setCreatedId(''); setExpanded('')
  }
  const empty = data?.clients.length === 0
  const wizard = creating || empty
  const records = data?.clients ?? []
  const clients = createdId ? [...records.filter(c => c.id === createdId), ...records.filter(c => c.id !== createdId)] : records
  return <section className="mx-auto max-w-4xl space-y-4 text-sm leading-5 text-slate-700 [container-type:inline-size] [overflow-wrap:anywhere] [&_:focus-visible]:outline-emerald-700" aria-label="Conexiones MCP">
    <header className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex min-w-0 flex-[1_1_18rem] items-center gap-3">
        <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700"><Link2 size={21}/></span>
        <div className="min-w-0"><h2 tabIndex={-1} ref={title} className="text-lg font-semibold text-slate-900 outline-none">{wizard ? 'Conectar con ChatGPT' : 'Conexiones con ChatGPT'}</h2>
          <p className="text-[13px] text-slate-600">{accountName || 'Esta cuenta'} · WhatsApp Web</p></div>
      </div>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={secondary} disabled={locked} onClick={reload}>
          <RefreshCw size={15} aria-hidden className={loading ? 'motion-safe:animate-spin' : ''}/> Actualizar
        </button>
        {data && !wizard && !editing && <button type="button" className={primary} disabled={locked} onClick={() => changeView(true)}><Plus size={16}/> Nueva conexión</button>}
      </div>
    </header>
    {notice && <p role="status" className="flex items-start gap-2 rounded-xl bg-emerald-50 p-3 text-emerald-900"><Check className="mt-0.5 shrink-0" size={16}/>{notice}</p>}
    {error && <p ref={banner} role="alert" className="rounded-xl border border-rose-200 bg-rose-50 p-3 text-rose-900">{error}</p>}
    {loading && !data && <p role="status" className="text-slate-600">Cargando conexiones…</p>}
    {data && <>
      {wizard ? <div className="mx-auto max-w-2xl space-y-4 rounded-2xl border border-slate-200 p-3 shadow-sm [@container(min-width:500px)]:p-5">
        <MCPWizard senders={data.senders} senderListAvailable={data.senderListAvailable} defaultOrigins={data.defaultOrigins}
          locked={locked} hasAssistant={clients.some(c => c.allow_send && c.status === 'active' && !c.events_enabled)}
          onCancel={empty ? undefined : () => changeView(false)}
          onCreate={body => void save('/clients', 'POST', body, isMCPPreview() ? 'Conexión de prueba creada en Clarín.' : 'Conexión creada en Clarín. Completa la autorización en ChatGPT.', true)} />
      </div> : clients.map(c => {
        const sender = connectionSender(c, data.senders)
        const phone = c.line_phone ?? c.sender_phone
        const status = connectionEventStatus(c)
        const active = c.status === 'active'
        const session = active && data.sessions.some(s => s.client_id === c.id && s.status === 'active')
        const isEditing = editing?.id === c.id
        const open = expanded === c.id
        const justCreated = createdId === c.id
        return <article className="space-y-3 rounded-2xl border border-slate-200 p-3 shadow-sm [@container(min-width:500px)]:p-5" key={c.id}>
          {justCreated && <Progress step={4}/>}
          <div className="flex flex-wrap items-start justify-between gap-2">
            <div className="min-w-0 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-base font-semibold text-slate-950">{c.name}</h3>
                <span className={'rounded-full px-2.5 py-0.5 text-xs font-medium ' + (session ? 'bg-emerald-50 text-emerald-800' : 'bg-slate-100 text-slate-700')}>
                  {active ? session ? 'Con sesión activa' : 'Sin sesión activa' : stateLabels[c.status] || 'No disponible'}</span>
              </div>
              <p className="flex items-center gap-1.5 text-[13px] text-slate-600"><ShieldCheck size={15} className="shrink-0"/>{profileLabels[connectionAccess(c).profile]}</p>
              {phone && <p className="text-[13px]"><Smartphone size={14} className="mr-1 inline"/> {c.allow_send ? 'Enviar desde ' : 'Línea para consultar por período '}<strong>{phone}</strong>{sender
                ? ' · ' + sender.name
                : <span className="text-amber-800"> · {data.senderListAvailable ? 'Línea desconectada o revinculada' : 'Estado de la línea sin verificar'}</span>}</p>}
              {c.file_download_mode === 'trusted' && <strong className="inline-block rounded-md bg-amber-50 px-2 py-0.5 text-xs text-amber-900">Descarga de confianza</strong>}
            </div>
            {['active','blocked'].includes(c.status) && !editing && <button type="button" className={secondary} disabled={locked} onClick={() => edit(c)}><Pencil size={14}/> Editar</button>}
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-2">
            <span className="text-[13px]">Recepción en Dot · <strong className={status === 'error' ? 'text-amber-800' : status === 'active' ? 'text-emerald-800' : 'text-slate-800'}>{eventStatusLabels[status]}</strong></span>
            {c.events_enabled ? <span className="text-[13px] text-slate-600">Número autorizado · <strong>{c.events_authorized_phone}</strong></span>
              : active && c.allow_send && !editing && <button type="button" disabled={locked} className={secondary} onClick={() => edit(c, true)}><MessageCircle size={15}/> Activar Dot</button>}
          </div>
          {isEditing ? <form className="space-y-3 rounded-xl bg-slate-50 p-3" aria-label={'Editar ' + c.name} onSubmit={e => {
            e.preventDefault()
            if (editPayload) void save('/clients/' + c.id, 'PATCH', editPayload, 'Configuración de la conexión actualizada.')
          }}>
            <fieldset disabled={locked} className="min-w-0 space-y-3">
              <AccessFields editing access={editAccess} onChange={value => {
                setEditAccess(value)
                if (value.profile === 'read') setEditEventSettings(current => ({ ...current, enabled: false }))
              }} senders={data.senders} senderListAvailable={data.senderListAvailable}/>
              <EventSettingsFields settings={editEventSettings} access={editAccess} senders={data.senders} onChange={setEditEventSettings} locked={locked}/>
              {c.events_enabled && !editEventSettings.enabled && <p className="text-[13px] text-amber-900">Al guardar se cancelarán la suscripción de Dot y sus entregas pendientes.</p>}
              <FilePolicyFields policy={editFilePolicy} onChange={setEditFilePolicy} defaultOrigins={data.defaultOrigins} redirect={c.oauth_redirect_uri}/>
              <div className="flex flex-wrap gap-2">
                <button className={primary} type="submit" disabled={locked || !editPayload}>Guardar cambios</button>
                <button className={secondary} type="button" disabled={locked} onClick={() => setEditing(null)}>Cancelar</button>
              </div>
            </fieldset>
          </form> : <>
            {active && <div className="space-y-2 border-t border-slate-100">
              <button type="button" aria-expanded={open} onClick={() => setExpanded(open ? '' : c.id)}
                className="flex min-h-11 w-full items-center justify-between gap-2 text-left font-semibold text-emerald-800">
                {session ? 'Configuración de ChatGPT' : 'Vincular con ChatGPT'} <ChevronDown size={16} className={open ? 'rotate-180' : ''}/>
              </button>
              {open && <ConnectionSetup connection={c} session={session} onRefresh={reload} locked={locked}/>}
            </div>}
            <DotActivationGuide connection={c} onRefresh={reload} refreshing={locked} lineConnected={data.senderListAvailable ? !!sender : undefined}/>
            {['active','blocked'].includes(c.status) && !editing && <div className="flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 pt-2">
              {justCreated && <button type="button" className={secondary} onClick={() => changeView(false)} disabled={locked}>Volver a mis conexiones</button>}
              <div className="ml-auto flex flex-wrap items-center gap-2">
                <button type="button" className={secondary} disabled={locked} onClick={() => void save('/clients/' + c.id, 'PATCH', { status: active ? 'blocked' : 'active' }, 'Estado de conexión actualizado.')}>{active ? 'Bloquear' : 'Reactivar'}</button>
                {confirm !== c.id ? <button type="button" className="min-h-11 px-2 font-medium text-rose-700 hover:underline" disabled={locked} onClick={() => setConfirm(c.id)}>Revocar</button>
                  : <div className="flex flex-wrap items-center gap-2"><span>La revocación es definitiva.</span><button type="button" className={secondary} disabled={locked} onClick={() => setConfirm('')}>Volver</button><button type="button" className={secondary + ' text-rose-700'} disabled={locked} onClick={() => void save('/clients/' + c.id, 'DELETE', undefined, 'Conexión revocada.')}>Confirmar revocación</button></div>}
              </div>
            </div>}
          </>}
        </article>
      })}
      {(!wizard || data.sessions.length + data.events.length > 0) && <div className="space-y-1 border-t border-slate-200 pt-2 text-[13px]">
        <details><summary className="min-h-11 cursor-pointer py-3 font-medium"><History className="mr-1 inline" size={15}/> Sesiones ({data.sessions.length})</summary>
          {!data.sessions.length && <p>Sin sesiones.</p>}
          {data.sessions.map(s => <div key={s.id} className="flex flex-wrap items-center gap-2 border-t py-2"><span>{s.client_name || 'Conexión'} · {stateLabels[s.status] || s.status} · {date(s.last_seen_at)}</span>
            {s.status === 'active' && <button type="button" className={secondary} disabled={locked || !!editing} onClick={() => void save('/sessions/' + s.id, 'PATCH', { status: 'closed' }, 'Sesión cerrada.')}>Cerrar sesión MCP</button>}</div>)}
        </details>
        <details><summary className="min-h-11 cursor-pointer py-3 font-medium">Actividad reciente ({data.events.length})</summary>
          {!data.events.length && <p>Sin actividad.</p>}
          {data.events.map(a => <div key={a.id} className="border-t py-2">{date(a.created_at)} · {a.client_name || 'Conexión'} · {a.event_type}{a.tool_name && ' · ' + a.tool_name}</div>)}
          <p className="mt-2 text-xs text-slate-600">ID de cuenta <code className="select-all">{accountId}</code></p>
        </details>
      </div>}
    </>}
  </section>
}
export default function AccountMCPPanel({ accountName, accountId }: { accountName: string; accountId: string }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (scope === 'server' || isAuthIdentityChanging(scope)) return null
  return <AccountConnections key={scope} scope={scope} accountName={accountName} accountId={accountId} />
}
