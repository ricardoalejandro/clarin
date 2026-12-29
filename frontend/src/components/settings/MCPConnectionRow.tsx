import { useEffect, useId, useRef } from 'react'
import { AtSign, Ban, BookUser, ChevronDown, CircleCheck, CirclePause, Ellipsis, Link2, MessageCircle, Pencil, Power, ShieldCheck, Smartphone, TriangleAlert, Users } from 'lucide-react'
import {
  connectionAccess, connectionEventSettings, connectionEventStatus, connectionSender, eventDeliveryErrorLabel, eventPhones,
  dotLabel, dotLineIssue, MAX_DOT_PHONES, noticesEnabled, profileLabels, stateLabels, usesSharedDot, type Connection, type Sender,
} from './accountMCP'
import { ConnectionSetup, Progress, secondary } from './MCPSetup'
import { contactPermissionCount } from './mcpContactTools'
import { DotActivationGuide } from './DotActivationGuide'
import { MCPConnectionEditor } from './MCPConnectionEditor'

export type ConnectionAction = 'edit' | 'activate' | 'options' | 'setup' | 'guide' | 'revoke' | 'block' | 'created'
export type OpenSection = { id: string; action: ConnectionAction }
type Props = {
  connection: Connection
  session: boolean
  senders: Sender[]
  senderListAvailable: boolean
  defaultOrigins?: string[]
  locked: boolean
  action?: ConnectionAction
  onOpen: (action?: ConnectionAction) => void
  onUpdate: (change: object, guide?: boolean) => void
  onRevoke: () => void
  checkResult?: string
  onRefresh: () => void
}

const textAction = 'inline-flex min-h-11 max-w-full items-center justify-center gap-2 rounded-xl px-2.5 py-1.5 text-[13px] font-semibold text-emerald-800 hover:bg-emerald-50 disabled:opacity-50'
const subtleAction = 'inline-flex min-h-11 min-w-11 max-w-full items-center justify-center gap-2 rounded-xl px-2.5 py-1.5 text-[13px] font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50'
const dangerAction = 'inline-flex min-h-11 max-w-full items-center justify-center gap-2 rounded-xl px-2.5 py-1.5 text-[13px] font-medium text-rose-700 hover:bg-rose-50 disabled:opacity-50'

export function MCPConnectionRow({ connection: c, session, senders, senderListAvailable, defaultOrigins, locked, action, checkResult, onOpen, onUpdate, onRevoke, onRefresh }: Props) {
  const labelId = useId(), contentId = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const contextual = useRef<HTMLButtonElement>(null)
  const authorize = useRef<HTMLButtonElement>(null)
  const edit = useRef<HTMLButtonElement>(null)
  const details = useRef<HTMLDivElement>(null)
  const previous = useRef<ConnectionAction | undefined>(undefined)
  const sender = connectionSender(c, senders)
  const phone = sender?.phone || c.line_phone || c.sender_phone
  const contacts = c.contact_tools?.length ? c.contact_tools : undefined
  const status = checkResult === 'failed' && c.events_enabled ? 'pending' : connectionEventStatus(c)
  const active = c.status === 'active'
  const authorizeContacts = !!contacts && active && !c.contacts_connected
  const blocked = c.status === 'blocked'
  const canEdit = active || blocked
  const count = eventPhones(c).length
  const shared = usesSharedDot(connectionEventSettings(c))
  const editing = action === 'edit' || action === 'activate'
  const options = action === 'options' || action === 'revoke' || action === 'block'
  const setup = action === 'created' || action === 'setup'
  const guide = action === 'created' || action === 'guide'
  const lineConnected = senderListAvailable ? !!sender : undefined
  const lineIssue = active && c.events_enabled && checkResult !== 'failed' && !!dotLineIssue(c.events_check?.state)
  const warnLine = lineIssue || (active && (!sender || c.events_check?.state === 'offline') && (!!phone || c.allow_send))
  const mismatch = active && c.events_enabled && c.events_check?.state === 'session_mismatch'
  const Identity = mismatch || lineIssue ? TriangleAlert : c.contacts_only ? BookUser : c.events_enabled ? MessageCircle : Link2
  const toggle = (next: ConnectionAction) => onOpen(next === action ? undefined : next)
  useEffect(() => {
    if (previous.current && !action && !locked) {
      const target = previous.current === 'edit' ? edit
        : previous.current === 'setup' && authorize.current ? authorize
        : ['activate', 'guide', 'setup'].includes(previous.current) && contextual.current ? contextual : trigger
      if (document.activeElement === document.body || details.current?.contains(document.activeElement)) {
        target.current?.focus({ preventScroll: true })
      }
    }
    if (action && previous.current !== action && !editing && action !== 'created') {
      details.current?.focus({ preventScroll: true })
      details.current?.scrollIntoView?.({ block: 'nearest' })
    }
    if (!locked || action) previous.current = action
  }, [action, editing, locked])

  return <article aria-labelledby={labelId} className="min-w-0"
    onKeyDown={e => {
      if (e.key === 'Escape' && action && !editing && !locked && !e.defaultPrevented) {
        e.preventDefault()
        onOpen()
      }
    }}>
    {action === 'created' && <div className="px-4 pt-4"><Progress step={4} contactsOnly={c.contacts_only}/></div>}
    <div className="grid min-w-0 items-center gap-x-3 gap-y-2 px-3 py-4 [@container(min-width:500px)]:px-5 [@container(min-width:730px)]:grid-cols-[minmax(0,1fr)_auto]">
      <div className="flex min-w-0 items-start gap-3">
        <span className={'hidden h-10 w-10 shrink-0 place-items-center rounded-xl [@container(min-width:410px)]:grid ' + (mismatch || lineIssue ? 'bg-amber-50 text-amber-800' : c.events_enabled && active ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-600')}>
          <Identity size={20} aria-hidden />
        </span>
        <div className="min-w-0 space-y-1.5">
          <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1.5">
            <h3 id={labelId} className="min-w-0 text-base font-semibold text-slate-950"><bdi>{c.name}</bdi></h3>
            <span className={'inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium ' + (session && !mismatch && !lineIssue ? 'bg-emerald-50 text-emerald-800' : 'bg-slate-100 text-slate-700')}>
              {session && !mismatch && !lineIssue && <CircleCheck size={13} aria-hidden />}
              {active ? session ? 'ChatGPT conectado' : 'Sin sesión de ChatGPT' : stateLabels[c.status] || 'No disponible'}
            </span>
          </div>
          <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px] text-slate-600">
            {phone && <span className="inline-flex min-w-0 flex-wrap items-center gap-x-1.5">
              <Smartphone size={14} aria-hidden className="shrink-0"/>
              {sender && <bdi>{sender.name}</bdi>}
              <span className="tabular-nums text-slate-700">{phone}</span>
            </span>}
            <span className="inline-flex items-center gap-1.5">
              <ShieldCheck size={15} aria-hidden className="shrink-0"/>
              {c.contacts_only ? profileLabels.contacts : shared && noticesEnabled(c) ? 'Respuestas y avisos privados' : shared ? 'Solo respuestas en el chat de origen' : (contacts ? 'WhatsApp · ' : '') + profileLabels[connectionAccess(c).profile]}
            </span>
          </div>
          {contacts && canEdit && <p className="text-[13px] text-slate-600">
            <span className="font-medium text-slate-800">Contactos</span> · {contactPermissionCount(contacts)}
            {active && (authorizeContacts
              ? <span className="font-medium text-amber-900"> · Por autorizar</span>
              : <span className="text-emerald-800"> · Autorizado</span>)}
          </p>}
          {active && (c.events_enabled || c.allow_send) && <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[13px]">
            <span>Dot · <strong className={status === 'error' || status === 'pending' || (warnLine && status === 'active') ? 'text-amber-800' : status === 'active' ? 'text-emerald-800' : 'font-medium text-slate-500'}>{checkResult === 'failed' && c.events_enabled ? 'Sin verificar' : dotLabel(c, lineConnected)}</strong></span>
            {c.events_enabled && <span className="inline-flex items-center gap-1.5 text-slate-600"><Users size={15} aria-hidden className="shrink-0"/>{count} de {MAX_DOT_PHONES} números autorizados</span>}
            {c.events_enabled && c.events_group_mentions && <span className="inline-flex items-center gap-1.5 text-slate-600"><AtSign size={14} aria-hidden className="shrink-0"/>Menciones en grupos</span>}
          </div>}
          {c.file_download_mode === 'trusted' && !editing && <p className="text-xs text-amber-800">Adjuntos de cualquier sitio HTTPS público</p>}
          {lineIssue && !editing && <p className="text-[13px] font-medium text-amber-900">Dot no recibe mensajes. Revisa la línea en Editar.</p>}
          {warnLine && !lineIssue && (!senderListAvailable || !c.events_check || !c.events_enabled) && <p className="text-[13px] font-medium text-amber-800">{senderListAvailable ? 'Línea desconectada o revinculada' : 'Estado de la línea sin verificar'}</p>}
          {active && status === 'error' && !guide && <p className="text-[13px] text-amber-900">{eventDeliveryErrorLabel(c.events_last_error)}</p>}
        </div>
      </div>
      {!editing && canEdit && <div className="flex min-w-0 flex-wrap items-center gap-1 [@container(min-width:410px)]:pl-[52px] [@container(min-width:730px)]:pl-0">
        {active && c.events_enabled && action !== 'created' && <button type="button" disabled={locked} ref={contextual} className={textAction} aria-expanded={guide} aria-controls={contentId} onClick={() => toggle('guide')}>
          {guide ? 'Ocultar guía' : status === 'active' && !warnLine ? 'Probar Dot' : 'Revisar Dot'}
          <ChevronDown size={15} aria-hidden className={guide ? 'rotate-180' : ''}/>
        </button>}
        {active && !c.events_enabled && c.allow_send && <button type="button" disabled={locked} ref={contextual} className={textAction} onClick={() => onOpen('activate')}><MessageCircle size={15} aria-hidden />Activar Dot</button>}
        {authorizeContacts && action !== 'created' && <button type="button" className={textAction} ref={authorize} disabled={locked} aria-expanded={setup} aria-controls={contentId} onClick={() => toggle('setup')}>Autorizar Contactos</button>}
        {!authorizeContacts && active && !c.allow_send && !session && action !== 'created' && <button type="button" className={textAction} ref={contextual} disabled={locked} aria-expanded={setup} aria-controls={contentId} onClick={() => toggle('setup')}>Vincular con ChatGPT</button>}
        {blocked && <button type="button" className={textAction} disabled={locked} onClick={() => onUpdate({ status: 'active' })}><Power size={15} aria-hidden />Reactivar</button>}
        <button type="button" className={secondary} disabled={locked} ref={edit} onClick={() => onOpen('edit')}><Pencil size={14} aria-hidden/>Editar</button>
        <button type="button" disabled={locked} ref={trigger} aria-label="Más opciones" title="Más opciones" aria-expanded={options} aria-controls={contentId}
          className={subtleAction + (options ? ' bg-slate-100' : '')} onClick={() => onOpen(options ? undefined : 'options')}><Ellipsis size={20} aria-hidden/></button>
      </div>}
    </div>
    <div id={contentId} ref={details} tabIndex={-1} hidden={!action || !canEdit} className="min-w-0 space-y-4 border-t border-slate-100 bg-slate-50 px-3 py-3 outline-none [@container(min-width:500px)]:px-5 [@container(min-width:800px)]:px-8">
      {action === 'options' && <div className="flex flex-wrap items-center gap-2">
        {active && (session || c.allow_send) && <button type="button" className={subtleAction} disabled={locked} onClick={() => onOpen('setup')}><Link2 aria-hidden size={16}/>{session ? 'Configuración de ChatGPT' : 'Vincular con ChatGPT'}</button>}
        {active && <button type="button" className={subtleAction} disabled={locked} onClick={() => onOpen('block')}><CirclePause aria-hidden size={16}/>Bloquear</button>}
        <button type="button" className={dangerAction} disabled={locked} onClick={() => onOpen('revoke')}><Ban aria-hidden size={16}/>Revocar</button>
      </div>}
      {(action === 'revoke' || action === 'block') && <div className="space-y-2">
        <p className="font-semibold text-slate-900">{action === 'block' ? '¿Bloquear esta conexión?' : '¿Revocar esta conexión definitivamente?'}</p>
        <p>{action === 'block' ? 'Se detendrán los accesos de ChatGPT. Podrás reactivar la conexión.' : 'Se cerrarán las sesiones de esta conexión. Para volver a usarla tendrás que crear otra.'}</p>
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className={secondary} disabled={locked} onClick={() => onOpen('options')}>Volver</button>
          <button type="button" className={dangerAction} disabled={locked} onClick={() => action === 'revoke' ? onRevoke() : onUpdate({ status: 'blocked' })}>
            {action === 'revoke' ? 'Confirmar revocación' : 'Confirmar bloqueo'}
          </button>
        </div>
      </div>}
      {editing && <MCPConnectionEditor connection={c} activateDot={action === 'activate'} senders={senders} senderListAvailable={senderListAvailable}
        defaultOrigins={defaultOrigins} locked={locked} onCancel={() => onOpen()} onSave={onUpdate}/>}
      {active && setup && <ConnectionSetup connection={c} session={session} onRefresh={onRefresh} locked={locked}/>}
      {active && guide && c.events_enabled && <>
        {action === 'guide' && !session && !lineIssue && status !== 'active' && <button type="button" className={secondary} disabled={locked} onClick={() => onOpen('setup')}><Link2 size={15} aria-hidden/>Vincular con ChatGPT</button>}
        <DotActivationGuide connection={c} onRefresh={onRefresh} session={session} checkResult={checkResult} refreshing={locked && checkResult !== 'failed'} lineConnected={lineConnected}/>
      </>}
      {setup && <button type="button" className={secondary} disabled={locked} onClick={() => onOpen()}>Volver a mis conexiones</button>}
    </div>
  </article>
}
