import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Check, X } from 'lucide-react'
import {
  canConfigureContacts, contactRecipientChanged, connectionAccess, connectionEventSettings, connectionFilePolicy, editedClientPayload, eventAccess, noticesEnabled, usesSharedDot,
  type Connection, type Sender,
} from './accountMCP'
import { contactPermissions, contactPermissionsChanged } from './mcpContactTools'
import { ContactToolSummary, MCPContactFields } from './MCPContactFields'
import { AccessFields, EventSettingsFields, FilePolicyFields } from './MCPAccessFields'
import { primary, secondary } from './MCPSetup'

type Props = {
  connection: Connection
  activateDot: boolean
  senders: Sender[]
  senderListAvailable: boolean
  defaultOrigins?: string[]
  locked: boolean
  onCancel: () => void
  onSave: (body: object, showGuide: boolean) => void
}

export function MCPConnectionEditor({ connection, activateDot, senders, senderListAvailable, defaultOrigins, locked, onCancel, onSave }: Props) {
  const [initial] = useState(connection)
  const contactsOnly = !!initial.contacts_only
  const [access, setAccess] = useState(() => connectionAccess(initial))
  const [contacts, setContacts] = useState(() => contactPermissions(activateDot ? [] : initial.contact_tools ?? []))
  const [policy, setPolicy] = useState(() => connectionFilePolicy(initial))
  const [events, setEvents] = useState(() => {
    const saved = connectionEventSettings(initial)
    return activateDot ? { ...saved, enabled: true } : saved
  })
  const form = useRef<HTMLFormElement>(null)
  const [discard, setDiscard] = useState(false)
  const [confirmed, setConfirmed] = useState(false)
  const wasShared = usesSharedDot(connectionEventSettings(initial))
  const shared = usesSharedDot(events)
  const restricted = eventAccess(access, events)
  const changesMode = wasShared !== shared
  const changesLine = initial.events_enabled && events.enabled && connectionAccess(initial).epoch !== restricted.epoch
  const supportsContacts = canConfigureContacts(restricted.profile, events)
  const tools = supportsContacts ? contacts : []
  const changesContacts = contactPermissionsChanged(initial.contact_tools ?? [], tools) ||
    (tools.length > 0 && contactRecipientChanged(connectionEventSettings(initial), events))
  const needsConfirmation = (changesLine || changesMode || changesContacts) && (!contactsOnly || tools.length > 0)
  const payload = editedClientPayload(initial, restricted, senders, policy, events, tools)
  const stale = initial.contacts_only !== connection.contacts_only || initial.contact_revision !== connection.contact_revision || initial.events_revision !== connection.events_revision || initial.status !== connection.status ||
    initial.notice_revision !== connection.notice_revision || initial.notice_members_revision !== connection.notice_members_revision
  const canSave = !locked && !stale && payload && (!needsConfirmation || confirmed)
  const dirty = changesContacts || JSON.stringify([access, policy, events]) !== JSON.stringify([connectionAccess(initial), connectionFilePolicy(initial), connectionEventSettings(initial)])
  const cancel = () => {
    if (locked) return
    if (dirty && !stale) setDiscard(true)
    else onCancel()
  }
  useEffect(() => {
    form.current?.focus({ preventScroll: true })
    form.current?.scrollIntoView?.({ block: 'nearest' })
  }, [])
  return <form aria-label={'Editar ' + initial.name} className="min-w-0 space-y-4 outline-none" ref={form} tabIndex={-1}
    onChange={() => setDiscard(false)}
    onKeyDown={e => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault()
        if (discard) setDiscard(false)
        else cancel()
      }
    }}
    onSubmit={e => {
      e.preventDefault()
      if (!canSave || !payload || discard) return
      onSave(payload, events.enabled)
    }}>
    <fieldset disabled={locked || stale} className="min-w-0 space-y-4">
      <legend className="text-base font-semibold text-slate-900">{contactsOnly ? 'Permisos de esta conexión' : 'Permisos y línea de WhatsApp'}</legend>
      {!contactsOnly && <AccessFields access={restricted} multi={shared} senders={senders} senderListAvailable={senderListAvailable}
        onChange={value => {
          if (events.enabled && (value.epoch !== access.epoch || value.profile === 'read' || value.profile === 'none')) setContacts([])
          setAccess(value)
          if (value.profile === 'read' || value.profile === 'none') setEvents(prev => ({ ...prev, enabled: false }))
          setConfirmed(false)
        }} />}
      {!contactsOnly && <EventSettingsFields settings={events} access={restricted} senders={senders} locked={locked}
        onChange={value => {
          if (contactRecipientChanged(events, value)) setContacts([])
          setEvents(value)
          if (usesSharedDot(value) && access.profile === 'read_send') setAccess(current => ({ ...current, profile: 'send_only' }))
          setConfirmed(false)
        }} />}
      {supportsContacts && initial.contact_revision != null && <MCPContactFields tools={contacts} dot={events.enabled} required={contactsOnly} onChange={value => {
        setContacts(value)
        setDiscard(false)
        setConfirmed(false)
      }}/>}
      {shared && <p className="text-[13px] text-slate-600">Contactos requiere un solo número autorizado, sin menciones en grupos ni avisos privados.</p>}
      {initial.events_enabled && !events.enabled && <p className="text-[13px] font-medium text-amber-900">Al guardar se cancelarán la suscripción de Dot y las entregas pendientes.</p>}
      {!contactsOnly && <FilePolicyFields policy={policy} onChange={setPolicy} defaultOrigins={defaultOrigins} redirect={initial.oauth_redirect_uri}/>}
      {needsConfirmation && access.profile !== 'none' && <div className="space-y-1 rounded-xl border border-amber-200 bg-amber-50 p-3 text-[13px] text-amber-950">
        <p className="flex items-center gap-2 font-semibold"><AlertTriangle size={16} aria-hidden className="shrink-0" />{changesMode || changesContacts ? 'Cambian los permisos de esta conexión' : 'Vas a cambiar la línea de Dot'}</p>
        {changesContacts && <>
          {tools.length ? <ContactToolSummary tools={tools}/> : <p>La conexión perderá el acceso a Contactos al guardar.</p>}
          {tools.length > 0 && <p>Vuelve a autorizar la conexión en ChatGPT para usar estos permisos. Las sesiones anteriores perderán el acceso a Contactos.</p>}
        </>}
        {changesLine && <>
          <p>Se cancelarán la suscripción anterior y sus entregas pendientes. Si hay un envío en curso, comprueba el resultado antes de repetirlo.</p>
          {(noticesEnabled(initial) || noticesEnabled(events)) && <p>Revisa los avisos privados pendientes. La nueva línea necesita su propia autorización.</p>}
          {!changesMode && <p>Vuelve a autorizar esta conexión en ChatGPT y solicita una nueva suscripción de Dot.</p>}
        </>}
        {changesMode && <>
          <p>{shared && noticesEnabled(events)
            ? 'Dot podrá responder y enviar los avisos privados seleccionados. Se desactivarán el envío libre y la consulta del historial general.'
            : shared
            ? 'Dot solo podrá responder en el chat que recibió el mensaje. Esta conexión no podrá consultar el historial general ni iniciar envíos a otros destinos.'
            : access.profile === 'read'
              ? 'Con este cambio, ChatGPT podrá consultar el historial de chats de esta cuenta.'
              : 'Con este cambio, ChatGPT podrá iniciar envíos a otros destinatarios.' + (access.profile === 'read_send' ? ' También podrá leer el historial de la cuenta.' : '')}</p>
          <p>Se cerrarán las sesiones actuales. Tendrás que volver a autorizar la conexión en ChatGPT{events.enabled ? ' y renovar la suscripción de Dot' : ''}.</p>
        </>}
        <label className="flex min-h-11 cursor-pointer items-center gap-2 font-semibold">
          <input type="checkbox" className="h-4 w-4 shrink-0 accent-amber-800" checked={confirmed} onChange={e => setConfirmed(e.target.checked)} />
          {changesMode || changesContacts ? 'Confirmo el cambio de permisos' : 'Confirmo el cambio de línea'}
        </label>
      </div>}
    </fieldset>
    {stale && <p role="alert" className="text-sm text-amber-900">Otra sesión cambió esta conexión. Cancela la edición y vuelve a abrirla para revisar los datos actuales.</p>}
    <div className="sticky -bottom-3 sm:-bottom-6 flex flex-wrap items-center gap-2 border-t border-slate-200 bg-slate-50 py-2">
      {discard ? <>
        <p className="basis-full font-medium text-slate-900" role="status">¿Descartar los cambios sin guardar?</p>
        <button className={secondary} type="button" disabled={locked} onClick={() => setDiscard(false)}>Seguir editando</button>
        <button className="min-h-11 rounded-xl px-3 font-medium text-rose-700 hover:bg-rose-50" type="button" disabled={locked} onClick={onCancel}>Descartar cambios</button>
      </> : <>
        <button className={primary} type="submit" disabled={!canSave}><Check aria-hidden size={16}/> Guardar cambios</button>
        <button className={secondary} type="button" disabled={locked} onClick={cancel}><X aria-hidden size={15}/> Cancelar</button>
      </>}
    </div>
  </form>
}
