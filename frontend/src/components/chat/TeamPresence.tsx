'use client'

import { createContext, useContext, useEffect, useRef, useState, useSyncExternalStore, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { EyeOff, RefreshCw, UsersRound, X } from 'lucide-react'
import { api, getOnlineSessionTiming, subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'

type User = { id: string; account_id: string; is_super_admin: boolean }
type Viewer = { account_id: string; viewer_id: string }
type Member = { user_id: string; name: string; connected_at?: string; offline?: boolean; last_activity_at: string }
type Snapshot = Viewer & { members: Member[]; revision: number; away_minutes: number; can_report: boolean; server_now: string }
type Change = { revision: number; action: 'enter' | 'leave' | 'update'; member: Member }
type ReportRow = Pick<Member, 'user_id' | 'name' | 'last_activity_at'> & { connected_minutes: number; active_minutes: number }
type Report = Viewer & { days: number; report: ReportRow[]; server_now: string }
type TeamContext = {
  scope: string
  snapshot: Snapshot | null
  incognito: boolean
  status: 'loading' | 'ready' | 'error' | 'disconnected'
  refresh: () => void
  closeRoster: () => void
  clockOffset: number
}
const Team = createContext<TeamContext | null>(null)

function applyChange(snapshot: Snapshot, change: Change) {
  if (change.revision <= snapshot.revision) return snapshot
  const members = snapshot.members.filter(member => member.user_id !== change.member.user_id)
  members.push(change.action === 'leave' ? { ...change.member, offline: true } : change.member)
  return { ...snapshot, revision: change.revision, members }
}

// Keep one account-scoped subscription on the existing dashboard socket.
// Session activity is observed on the server. Loading this view never renews it.
export function TeamPresenceProvider({ user, enabled, children }: { user: User; enabled: boolean; children: ReactNode }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, getAuthScope)
  const active = enabled && !isAuthIdentityChanging(scope)
  const [state, setState] = useState<TeamContext | null>(null)
  const [notice, setNotice] = useState('')
  const { account_id: accountID, id: userID, is_super_admin: superAdmin } = user

  useEffect(() => {
    if (!active) return
    const incognito = Boolean(superAdmin && getOnlineSessionTiming()?.session.incognito)
    let request: AbortController | null = null
    let pending: Change[] = []
    let latest = 0
    let includeOffline = false
    let connected = false
    let disposed = false
    let hide: ReturnType<typeof setTimeout> | undefined
    const current = () => !disposed && getAuthScope() === scope
    function refresh() {
      includeOffline = true
      void load()
    }
    function closeRoster() { includeOffline = false }
    function reset(status: TeamContext['status']) {
      request?.abort()
      request = null
      pending = []
      latest = 0
      clearTimeout(hide)
      setNotice('')
      setState({ scope, snapshot: null, status, clockOffset: 0, incognito, refresh, closeRoster })
    }
    async function load() {
      if (!current() || !connected) return
      request?.abort()
      const controller = new AbortController()
      request = controller
      pending = []
      const path = includeOffline ? '/api/team-presence?include_offline=1' : '/api/team-presence'
      const response = await api<Snapshot>(path, { authMode: 'passive', signal: controller.signal })
      if (!current() || controller.signal.aborted) return
      request = null
      const data = response.data
      if (!response.success || !data || data.account_id !== accountID || data.viewer_id !== userID) {
        reset('error')
        return
      }
      const snapshot = pending.reduce(applyChange, data)
      latest = snapshot.revision
      pending = []
      setState({ scope, snapshot, status: 'ready', clockOffset: Date.parse(data.server_now) - Date.now(), incognito, refresh, closeRoster })
    }
    reset('loading')
    const unsubscribe = subscribeWebSocket(raw => {
      const event = raw as { event?: string; account_id?: string; data?: Change } | null
      if (event?.event !== 'team_presence' || event.account_id !== accountID || !connected || !current()) return
      const change = event.data
      if (!change?.member?.user_id || change.revision <= latest || !['enter', 'leave', 'update'].includes(change.action)) return
      latest = change.revision
      if (request) pending.push(change)
      setState(previous => previous?.snapshot ? { ...previous, snapshot: applyChange(previous.snapshot, change) } : previous)
      if (change.action === 'update' || change.member.user_id === userID || document.hidden) return
      setNotice(change.member.name + (change.action === 'enter' ? ' se conectó' : ' se desconectó'))
      clearTimeout(hide)
      hide = setTimeout(() => setNotice(''), 3200)
    }, () => {
      connected = true
      void load()
    }, () => {
      connected = false
      reset('disconnected')
    })
    return () => {
      disposed = true
      request?.abort()
      clearTimeout(hide)
      unsubscribe()
      setState(null)
      setNotice('')
    }
  }, [active, scope, userID, accountID, superAdmin])

  const current = active && state?.scope === scope
  return <Team.Provider value={current ? state : null}>
    {children}
    {current && notice && createPortal(
      <div role="status" className="pointer-events-none fixed inset-x-3 top-[max(1rem,env(safe-area-inset-top))] z-[180] mx-auto w-fit max-w-[90vw] truncate rounded-full border border-slate-200 bg-white/95 px-4 py-2 text-xs font-medium text-slate-700 shadow-md">
        {notice}
      </div>, document.body)}
  </Team.Provider>
}

function duration(minutes: number) {
  if (minutes < 60) return minutes + ' min'
  return Math.floor(minutes / 60) + ' h' + (minutes % 60 ? ' ' + minutes % 60 + ' min' : '')
}

const limaDate = new Intl.DateTimeFormat('es-PE', { timeZone: 'America/Lima', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
function elapsed(timestamp: string, now: number) {
  const minutes = Math.floor((now - Date.parse(timestamp)) / 60000)
  if (minutes < 1) return 'ahora'
  if (minutes >= 1440) return limaDate.format(new Date(timestamp))
  return 'hace ' + duration(minutes)
}

function LiveTeam({ team, snapshot }: { team: TeamContext; snapshot: Snapshot }) {
  const [tick, setTick] = useState(Date.now)
  useEffect(() => {
    const interval = setInterval(() => setTick(Date.now()), 15000)
    return () => clearInterval(interval)
  }, [])
  const now = Math.max(Date.parse(snapshot.server_now), tick + team.clockOffset)
  const away = (member: Member) => now - Date.parse(member.last_activity_at) >= snapshot.away_minutes * 60000
  const rank = (member: Member) => member.offline ? 2 : away(member) ? 1 : 0
  const members = [...snapshot.members].sort((a, b) => rank(a) - rank(b)
    || (a.offline ? Date.parse(b.last_activity_at) - Date.parse(a.last_activity_at) : 0)
    || a.name.localeCompare(b.name, 'es'))
  return <>
    <p className="text-xs leading-5 text-slate-600">Ausente tras {snapshot.away_minutes} min sin interacción en Clarín.</p>
    {members.length === 0 && <p className="py-6 text-center text-sm text-slate-500">Sin actividad registrada.</p>}
    <ul className="divide-y divide-slate-100">
      {members.map(member => <li key={member.user_id} className="flex items-center gap-3 py-3">
        <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${member.offline ? 'bg-slate-300' : away(member) ? 'bg-amber-400' : 'bg-emerald-500'}`} />
        <div className="min-w-0 flex-1 text-sm">
          <div className="flex items-center justify-between gap-2">
            <strong className="break-words font-semibold text-slate-900">{member.name}{member.user_id === snapshot.viewer_id && ' (tú)'}</strong>
            <span className={`shrink-0 text-xs font-medium ${member.offline ? 'text-slate-500' : away(member) ? 'text-amber-800' : 'text-emerald-700'}`}>
              {member.offline ? 'Sin conexión' : away(member) ? 'Ausente' : 'En línea'}
            </span>
          </div>
          <p className="mt-1 text-xs text-slate-600">Última interacción {elapsed(member.last_activity_at, now)}</p>
          {!member.offline && member.connected_at && <p className="mt-0.5 text-xs text-slate-500">Se conectó {elapsed(member.connected_at, now)}</p>}
        </div>
      </li>)}
    </ul>
  </>
}

function TeamReport({ viewer, days }: { viewer: Viewer; days: number }) {
  const [report, setReport] = useState<Report | null>(null)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    void api<Report>('/api/team-presence/report?days=' + days, { authMode: 'passive', signal: controller.signal }).then(({ success, data }) => {
      if (controller.signal.aborted) return
      if (!success || !data || data.account_id !== viewer.account_id || data.viewer_id !== viewer.viewer_id || data.days !== days) setFailed(true)
      else setReport(data)
    })
    return () => controller.abort()
  }, [viewer.account_id, viewer.viewer_id, days, attempt])
  if (failed) return <p role="alert" className="text-sm text-slate-700">No se pudo cargar el informe. <button type="button" className="min-h-11 px-2 font-semibold text-emerald-700" onClick={() => { setFailed(false); setAttempt(value => value + 1) }}>Reintentar</button></p>
  if (!report) return <p role="status" className="py-5 text-center text-sm text-slate-500">Cargando informe…</p>
  return <>
    <p className="text-xs leading-5 text-slate-600">Hora de Lima · {limaDate.format(new Date(report.server_now))}. Los tiempos se estiman por minuto. La actividad incluye hasta 10 min tras cada interacción.</p>
    {report.report.length === 0 && <p className="py-6 text-center text-sm text-slate-500">Sin actividad registrada en este periodo.</p>}
    <ul className="divide-y divide-slate-100">
      {report.report.map(row => <li key={row.user_id} className="py-3 text-sm text-slate-700">
        <strong className="break-words font-semibold text-slate-900">{row.name}</strong>
        <p className="mt-0.5 text-xs text-slate-600">Última interacción · {limaDate.format(new Date(row.last_activity_at))}</p>
        <div className="mt-2 grid grid-cols-2 gap-2 text-xs tabular-nums">
          <span>Conexión <b>{duration(row.connected_minutes)}</b></span>
          <span className="text-emerald-800">Actividad <b>{duration(row.active_minutes)}</b></span>
        </div>
      </li>)}
    </ul>
  </>
}

export default function TeamPresence() {
  const team = useContext(Team)
  return team ? <TeamButton team={team} /> : null
}

function TeamButton({ team }: { team: TeamContext }) {
  const [open, setOpen] = useState(false)
  const [days, setDays] = useState(0)
  const panel = useRef<HTMLDivElement>(null)
  const close = () => { team.closeRoster(); setOpen(false) }
  useEffect(() => team.closeRoster, [team.closeRoster])
  useAccessibleDialog(open, panel, close)
  const { snapshot, incognito, status } = team
  const count = snapshot?.members.filter(member => !member.offline).length
  const title = 'Equipo' + (count === undefined ? '' : ' · ' + count + (count === 1 ? ' conectado' : ' conectados')) + (incognito ? ' · Modo incógnito' : '')
  return <>
    <button type="button" className="relative flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 sm:h-10 sm:w-10"
      aria-haspopup="dialog" aria-expanded={open} aria-label={title} title={title}
      onClick={() => { setDays(0); setOpen(true); team.refresh() }}>
      {incognito ? <EyeOff className="h-[18px] w-[18px]" /> : <UsersRound className="h-[18px] w-[18px]" />}
      {count !== undefined && <span className="absolute right-0.5 top-0.5 min-w-4 rounded-full bg-emerald-700 px-1 text-[10px] font-semibold leading-4 text-white ring-2 ring-white">{count > 99 ? '99+' : count}</span>}
    </button>
    {open && createPortal(
      <div className="fixed inset-0 z-[225] flex items-end justify-center bg-slate-950/40 sm:items-center sm:p-4" onMouseDown={event => { if (event.target === event.currentTarget) close() }}>
        <div ref={panel} role="dialog" aria-modal="true" aria-labelledby="team-title" tabIndex={-1}
          className="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-t-3xl bg-white text-left shadow-2xl outline-none sm:max-h-[min(640px,90dvh)] sm:max-w-md sm:rounded-3xl">
          <header className="shrink-0 border-b border-slate-100 px-4 py-3">
            <div className="flex items-center justify-between">
              <h2 id="team-title" className="text-lg font-semibold text-slate-900">Equipo</h2>
              <button type="button" aria-label="Cerrar equipo" onClick={close} className="flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100"><X className="h-5 w-5" /></button>
            </div>
            {incognito && <p className="mb-2 flex items-center gap-2 text-xs font-medium text-slate-600"><EyeOff className="h-4 w-4" />Modo incógnito · Tu presencia está oculta</p>}
            {snapshot?.can_report && <div role="group" aria-label="Periodo del informe de actividad" className="grid grid-cols-3 rounded-xl bg-slate-100 p-1">
              {([0, 1, 7] as const).map((value, index) => <button key={value} type="button" aria-pressed={days === value} onClick={() => setDays(value)}
                className={`min-h-11 rounded-lg px-1 text-xs font-semibold ${days === value ? 'bg-white text-emerald-800 shadow-sm' : 'text-slate-600 hover:text-slate-900'}`}>
                {['En vivo', 'Hoy', 'Últimos 7 días'][index]}
              </button>)}
            </div>}
          </header>
          <div className="min-h-0 overflow-y-auto overscroll-contain px-5 py-4">
            {snapshot ? days && snapshot.can_report ? <TeamReport key={days} viewer={snapshot} days={days} /> : <LiveTeam team={team} snapshot={snapshot} />
              : status === 'error' ? <button type="button" onClick={team.refresh} className="inline-flex min-h-11 items-center gap-2 text-sm text-emerald-700"><RefreshCw className="h-4 w-4" />No se pudo cargar. Reintentar</button>
              : <p role="status" className="py-5 text-center text-sm text-slate-500">{status === 'disconnected' ? 'Reconectando con el equipo…' : 'Consultando al equipo…'}</p>}
          </div>
        </div>
      </div>, document.body)}
  </>
}
