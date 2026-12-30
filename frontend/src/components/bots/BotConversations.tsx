'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import {
  Brain, AlertCircle, ArrowUpRight, Bot, CheckCircle2, Clock3, Hand, Headphones, Loader2, MessagesSquare,
  Pause, Play, RefreshCw, Search, ShieldCheck, UserRound, UsersRound, X,
} from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { ChatMemory } from './AgentMemory'
import { api } from '@/lib/api'
import { Avatar, input, primary, quiet, secondary } from './BotFields'
import { botOptions, type AccessInterruption } from './useBotWorkspace'
import { botConversationLink, type Publication } from './botStudio'

const states = {
  automatic: { label: 'Asistente', icon: Bot, style: 'bg-emerald-50 text-emerald-800' },
  paused: { label: 'Pausa manual', icon: Pause, style: 'bg-slate-100 text-slate-700' },
  human: { label: 'Equipo · 24 h', icon: Headphones, style: 'bg-sky-50 text-sky-800' },
  handoff: { label: 'Derivada · 24 h', icon: UsersRound, style: 'bg-amber-50 text-amber-800' },
  pending: { label: 'Envío en revisión', icon: Clock3, style: 'bg-amber-50 text-amber-800' },
  protected: { label: 'Pausa de seguridad', icon: ShieldCheck, style: 'bg-orange-50 text-orange-800' },
} as const
type Conversation = { id: string; name: string; phone: string; state: keyof typeof states; version: string; last_at?: string; handoff_reason?:string; handoff_status?:string }
const reasons:Record<string,string>={requested:'Solicitó una persona',accepted:'Aceptó el pase al equipo',declined:'Prefiere continuar con el agente',policy:'Por los límites de atención',opt_out:'Solicitó la baja',unsafe:'Mensaje protegido',loop:'Diálogo repetitivo',offer:'Atención humana ofrecida'}
const notices:Record<string,string>={confirming:'Esperando confirmación',notified:'Aviso enviado',failed:'Aviso fallido',uncertain:'Aviso sin confirmar',silent:'Sin aviso',expired:'Confirmación vencida',declined:'Pase rechazado'}
type Operation = { row: Conversation; action: 'takeover' | 'resume' }
type Data = { account_id: string; publication_id: string; conversations?: Conversation[] }
type Props = {
  account: string; user: string; bot: string; live: Publication; onClose: () => void
  onAccessFailure: (response: { status?: number; accessInterrupted?: boolean; error?: string }, attempt: AccessInterruption) => boolean
}

function usable(data: Data | undefined, account: string, publication: string): data is Data & { conversations: Conversation[] } {
  return data?.account_id === account && data.publication_id === publication &&
    Array.isArray(data.conversations) && data.conversations.length <= 25 &&
    data.conversations.every(row => row && typeof row.name === 'string' && typeof row.id === 'string' &&
      /^[a-z0-9-]+$/i.test(row.id) && /^[1-9]\d{6,14}$/.test(row.phone) &&
      /^[a-f0-9]{64}$/.test(row.version) && Object.hasOwn(states, row.state))
}

function Person({ row }: { row: Conversation }) {
  const state = states[row.state]
  return <div className="flex min-w-0 flex-1 items-center gap-3">
    {row.name ? <Avatar name={row.name} small /> : <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-slate-100 text-slate-500"><UserRound size={17} /></span>}
    <div className="min-w-0 flex-1">
      <p className="truncate text-sm font-semibold text-slate-900">{row.name || '+' + row.phone}</p>
      {row.name && <p className="mt-0.5 truncate text-xs tabular-nums text-slate-500">+{row.phone}</p>}
      <span className={'mt-1.5 inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11px] font-medium sm:hidden ' + state.style}>
        <state.icon size={13} aria-hidden />{state.label}
      </span>
    </div>
    <span className={'hidden shrink-0 items-center gap-1 rounded-lg px-2 py-1.5 text-xs font-medium sm:inline-flex ' + state.style}>
      <state.icon size={14} aria-hidden />{state.label}
    </span>
  </div>
}

export function BotConversations({ account, user, bot, live, onClose, onAccessFailure }: Props) {
  const [value, setValue] = useState('')
  const [filter, setFilter] = useState('')
  const [rows, setRows] = useState<Conversation[]>([])
  const [memory,setMemory]=useState<Conversation>()
  const [lockedMemory,setLockedMemory]=useState(false)
  const [selected, setSelected] = useState<Operation>()
  const [busy, setBusy] = useState<'read' | 'write'>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const task = useRef<AbortController | null>(null)
  const refresh = useCallback(async (phone: string, operation?: Operation) => {
    if (task.current) return
    const controller = new AbortController()
    task.current = controller
    const { signal } = controller
    const timer = window.setTimeout(() => controller.abort(), 15000)
    const endpoint = '/api/ai-bots/' + bot + '/conversations'
    const request = (path: string, data: object) => api<Data>(endpoint + path, {
      method: 'POST', signal, ...botOptions(account, user),
      body: JSON.stringify({ publication_id: live.id, ...data }),
    })
    setBusy(operation ? 'write' : 'read')
    setError('')
    setNotice('')
    setSelected(undefined)
    setRows([])
    setFilter(phone)
    try {
      if (operation) {
        const response = await request('/' + operation.row.id, { version: operation.row.version, action: operation.action, confirmed: true })
        if (task.current !== controller || signal.aborted) return
        if (onAccessFailure(response, { action: 'conversations' })) return
        if (!response.success || response.data?.account_id !== account || response.data?.publication_id !== live.id) {
          setError(response.error || 'No se pudo confirmar el cambio. Actualiza la lista para comprobarlo.')
          return
        }
        setNotice(operation.action === 'takeover' ? 'El equipo tiene el control de esta conversación.' : 'El asistente podrá atender el próximo mensaje.')
      }
      const response = await request('', { phone })
      if (task.current !== controller || signal.aborted) return
      if (onAccessFailure(response, { action: 'conversations' })) return
      if (!response.success || !usable(response.data, account, live.id)) {
        setError(response.error || 'No se pudo comprobar la atención de esta línea.')
        return
      }
      setRows(response.data.conversations)
    } catch {
      if (task.current === controller) setError('No se pudo consultar la línea. Actualiza la lista para comprobar el estado.')
    } finally {
      window.clearTimeout(timer)
      if (task.current === controller) {
        if (signal.aborted) setError('La consulta tardó demasiado. Actualiza la lista antes de volver a intentarlo.')
        task.current = null
        setBusy(undefined)
      }
    }
  }, [account, user, bot, live.id, onAccessFailure])
  useEffect(() => {
    void refresh('')
    return () => { task.current?.abort(); task.current = null }
  }, [refresh])

  const resume = selected?.action === 'resume'
  function search() {
    if (busy) return
    const phone = value.replace(/[\s()-]/g, '').replace(/^\+/, '')
    if (phone && !/^[1-9]\d{6,14}$/.test(phone)) {
      setError('Escribe el número completo con código de país.')
      return
    }
    void refresh(phone)
  }
  return <AdminFormDialog open size="user" icon={MessagesSquare} title="Conversaciones"
    description={live.name + ' · +' + live.phone + (live.audience === 'pilot' ? ' · Solo pruebas' : ' · Todos los chats privados')}
    onClose={onClose} busy={busy === 'write' || lockedMemory} bodyClassName="!p-0"
    footer={memory ? undefined : selected ? <>
      <button type="button" className={quiet} onClick={() => setSelected(undefined)}>Volver</button>
      <button type="button" className={primary} onClick={() => void refresh(filter, selected)}>
        {resume ? <Play size={15} /> : <Hand size={15} />}{resume ? 'Reanudar asistente' : 'Tomar control'}
      </button>
    </> : <>
      <button type="button" className={quiet} disabled={!!busy} onClick={() => void refresh(filter)}><RefreshCw size={15} />Actualizar lista</button>
      <button type="button" className={secondary} onClick={onClose} disabled={busy === 'write'}>Cerrar</button>
    </>}>
    {memory ? <ChatMemory key={memory.id} account={account} user={user} bot={bot} publication={live.id} chat={memory.id} name={memory.name || '+'+memory.phone}
      onLock={setLockedMemory} back={()=>setMemory(undefined)} onFailure={response=>onAccessFailure(response,{action:'conversations'})} /> : selected ? <div className="space-y-5 p-5 sm:p-6">
      <div className="flex items-center gap-3 rounded-2xl bg-slate-50 px-4 py-3"><Person row={selected.row} /></div>
      <div>
        <h3 className="text-base font-semibold text-slate-900">{resume ? '¿Reanudar la atención automática?' : '¿Dejar este chat en manos del equipo?'}</h3>
        <p className="mt-2 text-sm leading-6 text-slate-600">{resume
          ? 'El asistente solo responderá a mensajes nuevos. Si alguien del equipo vuelve a responder, la atención automática se pausará de nuevo.'
          : 'El asistente quedará en pausa para este número hasta que un administrador lo reanude. Los mensajes que WhatsApp ya esté enviando podrían llegar.'}</p>
      </div>
      <a className={secondary} href={botConversationLink(live, selected.row.id)} target="_blank" rel="noopener noreferrer">
        {live.provider === 'whatsapp_cloud_api' ? 'Abrir en Chat API' : 'Abrir en Chats'}<ArrowUpRight size={16} aria-hidden />
      </a>
    </div> : <>
      <div className="border-b border-slate-100 px-4 py-4 sm:px-6">
        <form className="flex gap-2" onSubmit={event => { event.preventDefault(); search() }}>
          <div className="relative min-w-0 flex-1">
            <input value={value} type="tel" inputMode="tel" maxLength={26} disabled={!!busy} onChange={e => setValue(e.target.value)}
              className={input + ' !pr-10'} placeholder="Número con código de país" aria-label="Número de WhatsApp" />
            {(value || filter) && <button type="button" aria-label="Limpiar búsqueda" disabled={!!busy} className={quiet + ' absolute inset-y-0 right-0 !px-2'}
              onClick={() => { setValue(''); void refresh('') }}><X size={15} /></button>}
          </div>
          <button type="submit" className={secondary + ' !px-3'} disabled={!!busy} aria-label="Buscar número"><Search size={16} /><span className="hidden sm:inline">Buscar</span></button>
        </form>
        <p className="mt-3 text-xs leading-5 text-slate-500">Una respuesta humana pausa el bot 24 h. Con «Tomar control», la pausa se mantiene hasta que decidas reanudarlo.</p>
      </div>
      {notice && <p role="status" className="flex gap-2 bg-emerald-50 px-4 py-3 text-sm text-emerald-900 sm:px-6"><CheckCircle2 size={18} className="shrink-0" />{notice}</p>}
      {error ? <p role="alert" className="flex gap-2 bg-amber-50 px-4 py-4 text-sm text-amber-900 sm:px-6"><AlertCircle size={18} className="shrink-0" />{error}</p> :
        busy ? <p role="status" className="flex min-h-32 items-center justify-center gap-2 px-4 py-6 text-sm text-slate-500"><Loader2 className="motion-safe:animate-spin" size={18} />{busy === 'write' ? 'Actualizando conversación…' : 'Consultando conversaciones…'}</p> :
        !rows.length ? <div className="flex flex-col items-center gap-2 px-5 py-9 text-center">
          <MessagesSquare size={26} className="text-slate-400" />
          <h3 className="text-sm font-semibold text-slate-900">{filter ? 'No hay coincidencias' : 'Aún no hay conversaciones'}</h3>
          <p className="max-w-xs text-xs leading-5 text-slate-500">Aquí aparecen los chats privados incluidos en el alcance de la publicación activa.</p>
        </div> :
        <ul aria-label="Atención por conversación" className="divide-y divide-slate-100">
          {rows.map(row => {
            const manual = row.state !== 'automatic'
            const locked = row.state === 'protected' || row.state === 'pending'
            return <li key={row.id} className="px-4 py-3 sm:px-6">
              <div className="flex items-center gap-2 sm:gap-4">
                <Person row={row} />
                <div className="flex shrink-0 flex-col items-end gap-1 sm:w-32">
                  {locked ? <a className={quiet + ' !px-2 !text-xs'} href={botConversationLink(live, row.id)} target="_blank" rel="noopener noreferrer">Ver chat<ArrowUpRight size={14} /></a> :
                    <button type="button" className={secondary + ' !px-2 !text-xs'} onClick={() => setSelected({ row, action: manual ? 'resume' : 'takeover' })}>
                      {manual ? <Play size={14} /> : <Hand size={14} />}{manual ? 'Reanudar' : 'Tomar control'}
                    </button>}
                  {(row.state === 'human' || row.state === 'handoff') && <button type="button" className="rounded-lg px-2 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50" onClick={() => setSelected({ row, action: 'takeover' })}>Mantener pausa</button>}
                </div>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-x-2">
                <span className="text-xs text-slate-600">{[reasons[row.handoff_reason || ''],notices[row.handoff_status || '']].filter(Boolean).join(' · ')}</span>
                <button type="button" className={quiet+' !px-2 !text-xs'} onClick={()=>setMemory(row)}><Brain size={15}/>Memoria</button>
              </div>
              {locked && <p className="mt-1.5 text-xs leading-5 text-slate-500">{row.state === 'protected'
                ? 'Pausa de 24 h por una solicitud de baja o un envío sin confirmar.'
                : 'Hay un envío reciente o pendiente. Verifica el chat y actualiza la lista.'}</p>}
            </li>
          })}
        </ul>}
      {rows.length === 25 && <p className="border-t border-slate-100 px-4 py-3 text-xs text-slate-500 sm:px-6">Se muestran los 25 chats más recientes. Busca el número completo para localizar otro.</p>}
    </>}
  </AdminFormDialog>
}
