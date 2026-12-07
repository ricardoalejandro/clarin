'use client'

import { useEffect, useId, useRef, useState, useSyncExternalStore } from 'react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import {
  connectionAccess, connectionEventSettings, connectionEventStatus, connectionFilePolicy, connectionSender,
  editedClientPayload, eventDeliveryErrorLabel, eventSettingsProblem, eventStatusLabels, filePolicyPayload,
  mcpRequest, newClientPayload, profileLabels, stateLabels, validMCPRedirect,
  type Access, type AccessProfile, type Audit, type Connection, type EventSettingsDraft, type FilePolicyDraft, type Sender, type Session,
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

function EventSettingsFields({ settings, access, senders, onChange, locked }: {
  settings: EventSettingsDraft; access: Access; senders: Sender[]; onChange: (value: EventSettingsDraft) => void; locked: boolean
}) {
  const helpId = useId(), phoneHelpId = useId()
  const canEnable = access.profile !== 'read' && senders.some(s => s.epoch_id === access.epoch)
  const problem = eventSettingsProblem(settings, access, senders)
  return <fieldset className="min-w-0 space-y-2 border-t border-slate-200 pt-3" disabled={locked}>
    <legend className="pr-2 text-sm font-semibold text-slate-900">Mensajes hacia Dot</legend>
    <label className="flex min-h-11 cursor-pointer items-center gap-3 text-sm font-medium text-slate-900">
      <input type="checkbox" className="h-4 w-4 shrink-0 accent-emerald-700" checked={settings.enabled}
        disabled={!canEnable && !settings.enabled} aria-describedby={helpId}
        onChange={e => onChange({ ...settings, enabled: e.target.checked })} />
      <span>Recibir mis mensajes en Dot</span>
    </label>
    <p id={helpId} className="text-xs text-slate-600">Clarín verifica el número antes de crear o enviar eventos. Los mensajes de otros números no llegan a Dot.</p>
    {!canEnable && <p className="text-xs text-amber-800">Selecciona un permiso de envío y una línea conectada para activar la recepción.</p>}
    {settings.enabled && <>
      <label className="block text-sm">Número autorizado
        <input className={field} type="tel" inputMode="tel" autoComplete="tel" placeholder="+51900000000" maxLength={64}
          value={settings.phone} required aria-invalid={!!problem && canEnable} aria-describedby={phoneHelpId}
          onChange={e => onChange({ ...settings, phone: e.target.value })} />
      </label>
      <p id={phoneHelpId} className={'text-xs ' + (problem ? 'text-amber-800' : 'text-slate-600')}>{problem ?? 'Solo este número podrá enviar mensajes a Dot a través de esta conexión.'}</p>
      <p className="text-xs text-slate-600">Después de guardar, vuelve a autorizar esta conexión en ChatGPT y añade <code>mcp:events</code> a tus permisos de envío actuales. Luego pide a Dot que reciba tus mensajes. No necesitas otra conexión ni pegar una URL.</p>
    </>}
  </fieldset>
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
  const [eventSettings, setEventSettings] = useState<EventSettingsDraft>(() => connectionEventSettings())
  const [editing, setEditing] = useState<Connection | null>(null)
  const [editAccess, setEditAccess] = useState<Access>(readOnly)
  const [editFilePolicy, setEditFilePolicy] = useState<FilePolicyDraft>(() => connectionFilePolicy())
  const [editEventSettings, setEditEventSettings] = useState<EventSettingsDraft>(() => connectionEventSettings())
  const [error, setError] = useState(''), [notice, setNotice] = useState(''), [busy, setBusy] = useState(false)
  const [confirm, setConfirm] = useState('')
  const [generation, refresh] = useState(0)
  const task = useRef<AbortController | null>(null)
  const [loading, setLoading] = useState(true)
  const payload = newClientPayload(name, redirect, access, data?.senders ?? [], filePolicy, eventSettings)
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
      if (create) { setName(''); setRedirect(''); setAccess(readOnly); setFilePolicy(connectionFilePolicy()); setEventSettings(connectionEventSettings()) }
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
        <AccessFields access={access} onChange={value => {
          setAccess(value)
          if (value.profile === 'read') setEventSettings(current => ({ ...current, enabled: false }))
        }} senders={data.senders} senderListAvailable={data.senderListAvailable} />
        <EventSettingsFields settings={eventSettings} access={access} senders={data.senders} onChange={setEventSettings} locked={locked} />
        <FilePolicyFields policy={filePolicy} onChange={setFilePolicy} defaultOrigins={data.defaultOrigins} redirect={redirect} />
        <button className={primary} type="submit" disabled={!payload || locked}>Crear conexión</button>
      </form>
      <div className="space-y-2"><h3 className="font-semibold">Conexiones de esta cuenta</h3>
        <p className="break-words text-xs text-slate-600">En ChatGPT, usa <code>{typeof window === 'undefined' ? '' : window.location.origin}/mcp</code> con OAuth y el ID de la conexión. Deja vacío el secreto de cliente.</p>
        {!data.clients.length && <p className="text-sm text-slate-500">No hay conexiones.</p>}
        {data.clients.map(c => {
          const sender = connectionSender(c, data.senders)
          const phone = c.line_phone ?? c.sender_phone
          const receptionStatus = connectionEventStatus(c)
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
          <div className="space-y-1 border-t border-slate-100 pt-2" aria-label={'Recepción en Dot de ' + c.name}>
            <p className="text-xs text-slate-600">Recepción en Dot · <strong className={receptionStatus === 'error' ? 'text-amber-800' : receptionStatus === 'active' ? 'text-emerald-800' : 'text-slate-800'}>{eventStatusLabels[receptionStatus]}</strong></p>
            {c.events_enabled && <>
              <p className="break-words text-xs text-slate-600">Único número autorizado · <strong>{c.events_authorized_phone}</strong></p>
              {receptionStatus === 'pending' && <p className="text-xs text-slate-600">Añade <code>mcp:events</code> a los permisos de envío actuales de esta conexión en ChatGPT y pide a Dot que reciba tus mensajes. Se admite un único destino activo.</p>}
              {receptionStatus === 'error' && <p className="text-xs text-amber-800">{eventDeliveryErrorLabel(c.events_last_error)}</p>}
              <p className="text-xs text-slate-600">Clarín filtra el remitente antes de notificar a Dot. Desactivar la recepción conserva el envío.</p>
            </>}
          </div>
          {editing?.id === c.id && <form className="space-y-2 rounded-lg bg-slate-50 p-3" aria-label={'Editar ' + c.name} onSubmit={e => {
            e.preventDefault()
            if (editPayload) void save('/clients/' + c.id, 'PATCH', editPayload, 'Configuración de la conexión actualizada.')
          }}>
            <AccessFields access={editAccess} onChange={value => {
              setEditAccess(value)
              if (value.profile === 'read') setEditEventSettings(current => ({ ...current, enabled: false }))
            }} senders={data.senders} senderListAvailable={data.senderListAvailable} />
            <EventSettingsFields settings={editEventSettings} access={editAccess} senders={data.senders} onChange={setEditEventSettings} locked={locked} />
            <FilePolicyFields policy={editFilePolicy} onChange={setEditFilePolicy} defaultOrigins={data.defaultOrigins} redirect={c.oauth_redirect_uri} />
            <div className="flex flex-wrap gap-2">
              <button className={primary} type="submit" disabled={locked || !editPayload}>Guardar cambios</button>
              <button className={secondary} type="button" disabled={locked} onClick={() => setEditing(null)}>Cancelar</button>
            </div>
          </form>}
          {['active','blocked'].includes(c.status) && <div className="flex flex-wrap gap-2">
            {editing?.id !== c.id && <button type="button" className={secondary} disabled={locked} onClick={() => {
              setEditAccess(connectionAccess(c)); setEditFilePolicy(connectionFilePolicy(c)); setEditEventSettings(connectionEventSettings(c))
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
