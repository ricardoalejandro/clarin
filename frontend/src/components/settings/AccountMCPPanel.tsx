'use client'

import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import {
  connectionAccess, connectionFilePolicy, connectionSender, editedClientPayload, filePolicyPayload,
  mcpRequest, newClientPayload, profileLabels, stateLabels, validMCPRedirect,
  type Access, type AccessProfile, type Audit, type Connection, type FilePolicyDraft, type Sender, type Session,
} from './accountMCP'

const base = '/api/settings/mcp'
const secondary = 'min-h-11 rounded-lg border border-slate-300 px-3 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50'
const primary = 'min-h-11 rounded-lg bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-50'
const field = 'min-h-11 w-full rounded-lg border border-slate-300 bg-white px-3 text-sm'
const date = (value: string) => new Date(value).toLocaleString('es-PE')
type Snapshot = { clients: Connection[]; sessions: Session[]; events: Audit[]; senders: Sender[]; senderListAvailable: boolean; defaultOrigins?: string[] }
const readOnly: Access = { profile: 'read', epoch: '' }

function AccessFields({ access, senders, senderListAvailable, onChange }: { access: Access; senders: Sender[]; senderListAvailable: boolean; onChange: (value: Access) => void }) {
  const current = senders.some(s => s.epoch_id === access.epoch)
  const send = access.profile !== 'read'
  const missingLine = access.epoch !== '' && !current
  return <>
    <label className="block text-sm">Permiso de la conexión
      <select className={field} value={access.profile} onChange={e => onChange({ ...access, profile: e.target.value as AccessProfile })}>
        {Object.entries(profileLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
    </label>
    <div className="space-y-1">
      <label className="block text-sm">{send ? 'Enviar desde' : 'Línea para consultar por período'}
        <select className={field} value={access.epoch} required={send} onChange={e => onChange({ ...access, epoch: e.target.value })}>
          <option value="">{send ? 'Selecciona una línea conectada' : 'Sin línea para consultas por período'}</option>
          {missingLine && <option value={access.epoch} disabled>Línea configurada fuera de la lista</option>}
          {senders.map(s => <option key={s.epoch_id} value={s.epoch_id}>{s.name} · {s.phone}</option>)}
        </select>
      </label>
      {senderListAvailable && !senders.length && <p className="text-sm text-amber-800">Conecta una línea de WhatsApp Web y pulsa Actualizar.</p>}
      {access.profile === 'send_only' && <p className="text-sm text-slate-600">Puede consultar esta línea, enviar al destinatario indicado y comprobar el estado de sus envíos.</p>}
      {access.profile === 'read_send' && <p className="text-sm text-slate-600">ChatGPT consultará el historial por período y enviará mensajes desde esta línea.</p>}
      {send && <p className="text-xs text-slate-600">La cuenta comparte un máximo de 50 envíos MCP cada 60 segundos.</p>}
    </div>
  </>
}

function FilePolicyFields({ policy, onChange, defaultOrigins, redirect }: {
  policy: FilePolicyDraft; onChange: (value: FilePolicyDraft) => void; defaultOrigins?: string[]; redirect: string
}) {
  const invalidList = policy.source === 'custom' && !filePolicyPayload(policy)
  return <fieldset className="min-w-0 space-y-2 border-t border-slate-200 pt-3">
    <legend className="pr-2 text-sm font-semibold text-slate-900">Descarga de adjuntos</legend>
    {validMCPRedirect(redirect) && <p className="text-xs text-slate-600">El retorno OAuth usa <code>{new URL(redirect.trim()).hostname}</code>. Los archivos pueden alojarse en otro dominio.</p>}
    <label className="block text-sm">Modo de descarga
      <select className={field} value={policy.mode} onChange={e => {
        const mode = e.target.value as FilePolicyDraft['mode']
        onChange({ ...policy, mode, source: mode === 'trusted' && invalidList ? 'blocked' : policy.source })
      }}>
        <option value="restricted">Restringido a dominios autorizados</option>
        <option value="trusted">De confianza</option>
      </select>
    </label>
    {policy.mode === 'trusted'
      ? <p role="note" className="rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-sm text-amber-950"><strong>Esta conexión podrá descargar archivos de cualquier dominio HTTPS público.</strong> Un enlace equivocado podría traer un archivo de terceros. Se mantienen los límites de tamaño y formato y el bloqueo de redes privadas.</p>
      : <>
        <label className="block text-sm">Dominios autorizados para adjuntos
          <select className={field} value={policy.source} onChange={e => onChange({ ...policy, source: e.target.value as FilePolicyDraft['source'] })}>
            <option value="inherit">Usar los dominios configurados en Clarín</option>
            <option value="custom">Elegir dominios para esta conexión</option>
            <option value="blocked">Bloquear todas las descargas</option>
          </select>
        </label>
        {policy.source === 'inherit' && defaultOrigins && <p className="break-all text-xs text-slate-600">{defaultOrigins.length ? defaultOrigins.join(' · ') : 'Clarín no tiene dominios de archivos autorizados.'}</p>}
        {policy.source === 'custom' && <label className="block text-sm">Un dominio HTTPS por línea
          <textarea rows={3} className={field + ' resize-y py-2 font-mono'} value={policy.domains} placeholder="https://files.oaiusercontent.com" aria-invalid={invalidList}
            onChange={e => onChange({ ...policy, domains: e.target.value })} />
          {invalidList && <span className="block text-xs text-amber-800">Introduce de 1 a 32 nombres de dominio exactos. Omite rutas, comodines, puertos y parámetros.</span>}
        </label>}
      </>}
  </fieldset>
}

function AccountConnections({ scope, accountName, accountId }: { scope: string; accountName: string; accountId: string }) {
  const [data, setData] = useState<Snapshot | null>(null)
  const [name, setName] = useState(''), [redirect, setRedirect] = useState('')
  const [access, setAccess] = useState<Access>(readOnly)
  const [filePolicy, setFilePolicy] = useState<FilePolicyDraft>(() => connectionFilePolicy())
  const [editing, setEditing] = useState<Connection | null>(null)
  const [editAccess, setEditAccess] = useState<Access>(readOnly)
  const [editFilePolicy, setEditFilePolicy] = useState<FilePolicyDraft>(() => connectionFilePolicy())
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState('')
  const [generation, refresh] = useState(0)
  const task = useRef<AbortController | null>(null)
  const [loading, setLoading] = useState(true)
  const payload = newClientPayload(name, redirect, access, data?.senders ?? [], filePolicy)
  const editPayload = editing && editedClientPayload(editing, editAccess, data?.senders ?? [], editFilePolicy)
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
      setData({ clients, sessions, events, senders: senderListAvailable ? senders : [], senderListAvailable, defaultOrigins: default_file_origins })
      if (!senderListAvailable) setError('No se pudieron consultar las líneas. Pulsa Actualizar para volver a intentarlo.')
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
      if (create) { setName(''); setRedirect(''); setAccess(readOnly); setFilePolicy(connectionFilePolicy()) }
      setEditing(null)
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
        {redirect.trim() && !validMCPRedirect(redirect) && <p className="text-xs text-amber-800">Copia la URL exacta que muestra ChatGPT, sin parámetros ni fragmentos.</p>}
        <AccessFields access={access} onChange={setAccess} senders={data.senders} senderListAvailable={data.senderListAvailable} />
        <FilePolicyFields policy={filePolicy} onChange={setFilePolicy} defaultOrigins={data.defaultOrigins} redirect={redirect} />
        <button className={primary} type="submit" disabled={!payload || locked}>Crear conexión</button>
      </form>
      <div className="space-y-2"><h3 className="font-semibold">Conexiones de esta cuenta</h3>
        <p className="break-words text-xs text-slate-600">En ChatGPT, usa <code>{typeof window === 'undefined' ? '' : window.location.origin}/mcp</code> con OAuth y el ID de la conexión. Deja vacío el secreto de cliente.</p>
        {!data.clients.length && <p className="text-sm text-slate-500">No hay conexiones.</p>}
        {data.clients.map(c => {
          const sender = connectionSender(c, data.senders)
          const phone = c.line_phone ?? c.sender_phone
          return <article className="space-y-2 rounded-xl border border-slate-200 p-3 text-sm" key={c.id}>
          <div className="flex flex-wrap items-baseline gap-2"><strong className="break-all">{c.name}</strong><span>{stateLabels[c.status] || c.status}</span><span className="text-slate-600">{profileLabels[connectionAccess(c).profile]}</span>
            {c.file_download_mode === 'trusted' && <strong className="rounded-md border border-amber-300 bg-amber-50 px-2 py-0.5 text-xs text-amber-900">Descarga de confianza</strong>}
          </div>
          {phone && <p>{c.allow_send ? 'Enviar desde ' : 'Línea para consultar por período '}<strong>{phone}</strong>{sender
            ? ' · ' + sender.name
            : <span className="text-amber-800"> · {data.senderListAvailable ? 'Línea desconectada o revinculada' : 'Estado de la línea sin verificar'}</span>}</p>}
          <div className="break-all text-xs text-slate-600">ID de cliente OAuth <code className="select-all">{c.oauth_client_id || c.id}</code></div>
          <div className="break-all text-xs text-slate-600">Retorno OAuth <code>{c.oauth_redirect_uri}</code></div>
          {c.file_download_mode !== 'trusted' && <p className="break-all text-xs text-slate-600">Dominios de adjuntos · {c.file_origins == null ? 'Configuración de Clarín' : c.file_origins.length ? c.file_origins.join(' · ') : 'Descargas bloqueadas'}</p>}
          {c.allow_send && <p className="text-xs text-slate-600">Para habilitar el envío en ChatGPT, selecciona {c.send_only ? <code>mcp:send</code> : <><code>mcp:read</code> y <code>mcp:send</code></>} en los alcances OAuth y autoriza la conexión.</p>}
          {editing?.id === c.id && <form className="space-y-2 rounded-lg bg-slate-50 p-3" aria-label={'Editar ' + c.name} onSubmit={e => {
            e.preventDefault()
            if (editPayload) void save('/clients/' + c.id, 'PATCH', editPayload, 'Configuración de la conexión actualizada.')
          }}>
            <AccessFields access={editAccess} onChange={setEditAccess} senders={data.senders} senderListAvailable={data.senderListAvailable} />
            <FilePolicyFields policy={editFilePolicy} onChange={setEditFilePolicy} defaultOrigins={data.defaultOrigins} redirect={c.oauth_redirect_uri} />
            <div className="flex flex-wrap gap-2">
              <button className={primary} type="submit" disabled={locked || !editPayload}>Guardar cambios</button>
              <button className={secondary} type="button" disabled={locked} onClick={() => setEditing(null)}>Cancelar</button>
            </div>
          </form>}
          {['active','blocked'].includes(c.status) && <div className="flex flex-wrap gap-2">
            {editing?.id !== c.id && <button type="button" className={secondary} disabled={locked} onClick={() => {
              setEditAccess(connectionAccess(c)); setEditFilePolicy(connectionFilePolicy(c))
              setEditing(c); setConfirm('')
            }}>Editar</button>}
            <button type="button" className={secondary} disabled={locked} onClick={() => void save('/clients/' + c.id, 'PATCH', { status: c.status === 'active' ? 'blocked' : 'active' }, 'Estado de conexión actualizado.')}>{c.status === 'active' ? 'Bloquear' : 'Reactivar'}</button>
            {confirm !== c.id ? <button type="button" className={secondary} disabled={locked} onClick={() => setConfirm(c.id)}>Revocar</button> : <div className="flex flex-wrap items-center gap-2"><span>La revocación es definitiva.</span><button type="button" className={secondary} disabled={locked} onClick={() => setConfirm('')}>Volver</button><button type="button" className={secondary + ' text-red-700'} disabled={locked} onClick={() => void save('/clients/' + c.id, 'DELETE', undefined, 'Conexión revocada.')}>Confirmar revocación</button></div>}
          </div>}
        </article>})}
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
