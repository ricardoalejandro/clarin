import { useEffect, useId, useState } from 'react'
import { ChevronRight, Clock3, MessageCircle } from 'lucide-react'
import type { Connection, Session } from './accountMCP'
import { contactPermissionCount } from './mcpContactTools'
import { secondary } from './MCPSetup'

type Props = {
  clients: Pick<Connection, 'id' | 'name' | 'events_check'>[]
  sessions: Session[]
  locked: boolean
  onClose: (sessionId: string) => void
}
type SessionGroup = { key: string; name: string; rows: Session[]; active: number; mismatch: boolean }

export function groupSessions(clients: Props['clients'], sessions: Session[]) {
  const byID = new Map(clients.map(client => [client.id, client]))
  const open = new Map<string, SessionGroup>()
  const history = new Map<string, SessionGroup>()
  let active = 0
  let inactive = 0
  let clientsKnown = true
  // Preserve the API priority for Dot and other active sessions. A revoked client's sessions can still appear
  // in history and two different clients can have the same display name.
  for (const session of sessions) {
    const key = session.client_id || 'unknown:' + session.id
    const groups = session.status === 'active' || session.status === 'inactive' ? open : history
    const client = byID.get(key)
    const name = client?.name || session.client_name || 'Conexión sin nombre'
    const group: SessionGroup = groups.get(key) ?? { key, name, rows: [], active: 0, mismatch: client?.events_check?.state === 'session_mismatch' }
    if (session.status === 'active') {
      if (!session.client_id) clientsKnown = false
      group.active++
      active++
    } else if (session.status === 'inactive') inactive++
    group.rows.push(session)
    groups.set(key, group)
  }
  const current = [...open.values()]
  return {
    current, history: [...history.values()], active, inactive,
    connections: clientsKnown ? current.filter(group => group.active > 0).length : undefined,
    archived: sessions.length - active - inactive,
  }
}

const dateFormat = new Intl.DateTimeFormat('es-PE', { dateStyle: 'medium', timeStyle: 'medium' })
function SessionDate({ label, value }: { label: string; value?: string | null }) {
  if (!value || !Number.isFinite(Date.parse(value))) return null
  return <span>{label} <time dateTime={value}>{dateFormat.format(new Date(value))}</time></span>
}

const pastLabels: Record<string, string> = {
  expired: 'Caducada', revoked: 'Revocada', closed: 'Cerrada', blocked: 'Bloqueada',
}

function ActiveSession({ session, mismatch, locked, onClose, confirm, onConfirm }: Pick<Props, 'locked' | 'onClose'> & {
  session: Session; mismatch: boolean; confirm: boolean; onConfirm: (id: string) => void
}) {
  const description = useId()
  const dot = session.dot_subscription === true
  return <li className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 py-2"
    onKeyDown={event => {
      if (confirm && event.key === 'Escape') {
        event.stopPropagation()
        onConfirm('')
        event.currentTarget.querySelector('button')?.focus()
      }
    }}>
    <div id={description} className="flex min-w-0 flex-[1_1_15rem] flex-col gap-0.5 text-xs text-slate-600">
      {dot && <span className={'inline-flex w-fit max-w-full items-center gap-1 rounded-full px-2 py-0.5 font-medium ' +
        (mismatch ? 'bg-amber-50 text-amber-900' : 'bg-emerald-50 text-emerald-800')}>
        <MessageCircle aria-hidden size={13} className="shrink-0"/>Usada por Dot{mismatch && ' · Sesión anterior'}
      </span>}
      {session.status === 'inactive' && <span className="font-medium text-amber-800">Sin permiso de acceso</span>}
      {session.status === 'active' && session.contact_tools && <span>Contactos · {contactPermissionCount(session.contact_tools)}</span>}
      <SessionDate label="Última actividad" value={session.last_seen_at} />
      <SessionDate label="Inicio" value={session.first_seen_at} />
      {confirm && <span role="status" className="mt-1 font-medium text-amber-900">
        {dot ? 'Al cerrar esta sesión, Dot dejará de recibir mensajes de esta conexión.' : '¿Cerrar solo esta sesión? Las demás seguirán abiertas.'}
      </span>}
    </div>
    <div className="flex flex-wrap items-center gap-2">
      <button type="button" className={secondary} disabled={locked} aria-describedby={description}
        onClick={() => onConfirm(confirm ? '' : session.id)}>{confirm ? 'Cancelar' : 'Cerrar sesión'}</button>
      {confirm && <button type="button" disabled={locked} aria-describedby={description}
        className="inline-flex min-h-11 items-center rounded-xl bg-rose-700 px-3 font-semibold text-white hover:bg-rose-800 disabled:opacity-50"
        onClick={() => { onConfirm(''); onClose(session.id) }}>Confirmar cierre</button>}
    </div>
  </li>
}

export function MCPSessions({ clients, sessions, locked, onClose }: Props) {
  const [confirming, setConfirming] = useState('')
  useEffect(() => { setConfirming('') }, [sessions, locked])
  const { current, history, active, inactive, connections, archived } = groupSessions(clients, sessions)
  const count = (n: number) => n === 1 ? '1 activa' : n + ' activas'
  const summary = !active ? 'Sin sesiones activas' : !connections ? count(active)
    : count(active) + ' en ' + (connections === 1 ? '1 conexión' : connections + ' conexiones')
  return <details className="group/sessions" onToggle={event => { if (!event.currentTarget.open) setConfirming('') }}>
    <summary className="flex min-h-11 cursor-pointer items-center gap-2 py-2 font-medium text-slate-700">
      <Clock3 aria-hidden size={16} className="shrink-0"/>
      <span className="flex flex-wrap items-baseline gap-x-2">Sesiones de ChatGPT
        <span className="text-xs font-normal text-slate-600">{summary}</span>
      </span>
      <ChevronRight aria-hidden size={16} className="ml-auto shrink-0 group-open/sessions:rotate-90"/>
    </summary>
    <div className="space-y-2 pb-3">
      <p className="text-slate-600">ChatGPT puede abrir varias sesiones con una misma conexión. Si cierras una, las demás siguen abiertas.</p>
      {sessions.length >= 200 && <p className="text-xs text-slate-600">Se muestran hasta 200 sesiones. Primero aparecen las que usa Dot y las demás activas, seguidas de los accesos recientes.</p>}
      {inactive > 0 && <p className="text-xs text-amber-800">Las sesiones sin permiso siguen abiertas, pero no pueden acceder a Clarín.</p>}
      {current.map(group => <details key={group.key} className="group/client rounded-xl border border-slate-200"
        onToggle={event => { if (!event.currentTarget.open && group.rows.some(row => row.id === confirming)) setConfirming('') }}>
        <summary className="flex min-h-11 cursor-pointer items-center gap-2 px-3 py-2">
          <ChevronRight size={15} aria-hidden className="shrink-0 group-open/client:rotate-90" />
          <span className="min-w-0 flex-1 font-medium text-slate-900">{group.name}</span>
          <span className="shrink-0 text-xs text-slate-600">{group.active ? count(group.active) : 'Sin permiso'}</span>
        </summary>
        <ul className="mx-3 divide-y divide-slate-100 border-t border-slate-100">
          {group.rows.map(row => <ActiveSession key={row.id} session={row} mismatch={group.mismatch} locked={locked || !row.id} onClose={onClose}
            confirm={!!confirming && confirming === row.id} onConfirm={setConfirming} />)}
        </ul>
      </details>)}
      {archived > 0 && <details className="group/history">
        <summary className="flex min-h-11 cursor-pointer items-center gap-2 font-medium text-slate-700">
          <ChevronRight aria-hidden size={15} className="shrink-0 group-open/history:rotate-90"/>Historial ({archived})
        </summary>
        <p className="mb-2 text-xs text-slate-600">Incluye sesiones de conexiones anteriores. Estos accesos ya terminaron.</p>
        {history.map(group => <div key={group.key} className="border-t border-slate-100 py-2">
          <p className="font-medium text-slate-800">{group.name}</p>
          <ul>{group.rows.map(row => <li key={row.id} className="flex flex-wrap gap-x-4 gap-y-1 py-1 text-xs text-slate-600">
            <span className="font-medium">{pastLabels[row.status] || 'Finalizada'}</span>
            <SessionDate label="Inicio" value={row.first_seen_at} />
            <SessionDate label="Última actividad" value={row.last_seen_at} />
            {row.status === 'expired' ? <SessionDate label="Caducó el" value={row.expires_at} /> : <SessionDate label="Cierre" value={row.disconnected_at} />}
          </li>)}</ul>
        </div>)}
      </details>}
    </div>
  </details>
}
