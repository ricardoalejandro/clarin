import { useRef, useState } from 'react'
import { ArrowLeft, ArrowRight, ChevronRight, Info } from 'lucide-react'
import {
  canConfigureContacts, contactRecipientChanged, connectionEventSettings, connectionFilePolicy, eventAccess, eventDraftPhones, eventSettingsProblem, filePolicyPayload,
  eventDraftMembers, newClientPayload, noticesEnabled, noticeSummary, profileLabels, senderPayload, usesSharedDot, validMCPRedirect, type Access, type ConnectionGoal, type Sender,
} from './accountMCP'
import type { ContactTool } from './mcpContactTools'
import { ContactToolSummary, MCPContactFields } from './MCPContactFields'
import { AccessFields, EventSettingsFields, FilePolicyFields } from './MCPAccessFields'
import { ConnectionName, GoalPicker, Progress, RegisterFields, primary, secondary } from './MCPSetup'

export function MCPWizard({ senders, senderListAvailable, defaultOrigins, locked, hasAssistant, onCancel, onCreate }: {
  senders: Sender[]; senderListAvailable: boolean; defaultOrigins?: string[]; locked: boolean; hasAssistant: boolean
  onCancel?: () => void; onCreate: (body: object) => void
}) {
  const [step, setStep] = useState<1 | 2 | 3>(1)
  const [goal, setGoal] = useState<ConnectionGoal>('chatgpt')
  const [draft, setDraft] = useState<Access>({ profile: 'read', epoch: '' })
  const [contacts, setContacts] = useState<ContactTool[]>([])
  const [events, setEvents] = useState(() => connectionEventSettings())
  const [name, setName] = useState('')
  const [redirect, setRedirect] = useState('')
  const [files, setFiles] = useState(() => connectionFilePolicy())
  const form = useRef<HTMLFormElement>(null)
  const dot = goal === 'dot'
  const contactsOnly = goal === 'contacts'
  const needsName = contactsOnly && !name.trim()
  const phones = eventDraftPhones(events)
  const multi = usesSharedDot(events)
  const notices = noticesEnabled(events)
  const access = eventAccess(draft, events)
  const line = senders.find(sender => sender.epoch_id === access.epoch)
  const sending = access.profile === 'send_only' || access.profile === 'read_send'
  const policy = sending ? files : connectionFilePolicy()
  const canProceed = contactsOnly ? contacts.length > 0
    : !!senderPayload(access, senders) && !eventSettingsProblem(events, access, senders) && !!filePolicyPayload(policy)
  const supportsContacts = canConfigureContacts(access.profile, events)
  const payload = newClientPayload(name, redirect, access, senders, policy, events, contacts)
  function move(next: 1 | 2 | 3) {
    setStep(next)
    form.current?.focus({ preventScroll: true })
    form.current?.scrollIntoView?.({ block: 'start' })
  }
  function choose(next: ConnectionGoal) {
    if (goal === next) return
    setGoal(next)
    setContacts([])
    setRedirect('')
    setDraft({ profile: next === 'dot' ? 'send_only' : next === 'contacts' ? 'contacts' : 'read', epoch: '' })
    setEvents({ enabled: next === 'dot', phones: [] })
    setFiles(connectionFilePolicy())
  }
  function cancel() {
    if ((access.epoch || contacts.length || phones.length || name || redirect || access.profile !== 'read' || files.source !== 'inherit' || files.mode !== 'restricted') &&
        !window.confirm('¿Descartar los datos de la nueva conexión?')) return
    onCancel?.()
  }
  return <form ref={form} tabIndex={-1} aria-label="Nueva conexión de ChatGPT" className="space-y-5 outline-none"
    onSubmit={event => {
      event.preventDefault()
      if (locked) return
      if (step === 1 && !needsName) move(2)
      else if (step === 2 && canProceed) move(3)
      else if (step === 3 && payload) onCreate(payload)
    }}>
    <Progress step={step} contactsOnly={contactsOnly}/>
    <fieldset className="min-w-0 space-y-3" disabled={locked}>
      {step === 1 && <>
        <GoalPicker value={goal} onChange={choose}/>
        {contactsOnly && <div className="space-y-1.5">
          <ConnectionName name={name} onName={setName}/>
          <p className="text-[13px] text-slate-600">Crea una conexión por cada cuenta de ChatGPT. Puedes elegir permisos distintos para cada una.</p>
        </div>}
        {dot && hasAssistant && <p className="rounded-xl bg-emerald-50 p-3 text-emerald-950">¿Ya envías mensajes con el asistente? Vuelve a tus conexiones y pulsa <strong>Activar Dot</strong> en esa misma conexión.</p>}
        {dot && <div className="rounded-xl bg-slate-50 px-3 pt-3 text-[13px] text-slate-700">
          <p className="flex gap-2"><Info aria-hidden size={16} className="mt-0.5 shrink-0"/>Necesitas una línea para el asistente y un Dot de ChatGPT que admita suscripciones. Cada persona le escribirá desde su propio WhatsApp.</p>
          <details>
            <summary className="min-h-11 cursor-pointer py-3 font-semibold text-emerald-800">¿Qué le escribo a Dot?</summary>
            <p className="pb-3">Después de guardar la conexión, podrás copiar el mensaje con los integrantes y permisos elegidos. Pégalo en Dot y comprueba la suscripción en Clarín.</p>
          </details>
        </div>}
      </>}
      {step === 2 && <>
        <h3 className="text-lg font-semibold text-slate-900">{dot ? 'Configura el WhatsApp de Dot' : contactsOnly ? <>Permisos de <bdi>{name}</bdi></> : '¿Qué podrá hacer ChatGPT?'}</h3>
        {!contactsOnly && <AccessFields access={access} senders={senders} senderListAvailable={senderListAvailable} dot={dot} multi={multi} onChange={value => {
          if (dot && value.epoch !== access.epoch) setContacts([])
          setDraft(value)
        }}/>}
        {dot && senders.length > 0 && <EventSettingsFields required settings={events} access={access} senders={senders} locked={locked} onChange={value => {
          if (contactRecipientChanged(events, value)) setContacts([])
          setEvents(value)
          if (usesSharedDot(value)) setDraft(current => ({ ...current, profile: 'send_only' }))
        }}/>}
        {dot && !multi && senders.length > 0 &&
          <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-xl bg-slate-50 p-3">
            <input className="h-4 w-4 shrink-0 accent-emerald-700" type="checkbox" checked={access.profile === 'read_send'}
              onChange={e => setDraft({ ...access, profile: e.target.checked ? 'read_send' : 'send_only' })}/>
            <span><span className="block font-medium text-slate-900">Permitir también la lectura del historial</span>
              <span className="block text-[13px] text-slate-600">Opcional para un único número. Permite consultar los chats disponibles de esta cuenta.</span></span>
          </label>
        }
        {supportsContacts && <MCPContactFields tools={contacts} required={contactsOnly} dot={dot} onChange={setContacts}/>}
        {dot && multi && <p className="text-[13px] text-slate-600">Contactos requiere un solo número autorizado, sin menciones en grupos ni avisos privados.</p>}
        {sending && senders.length > 0 && <FilePolicyFields policy={files} defaultOrigins={defaultOrigins} redirect={redirect} onChange={setFiles}/>}
      </>}
      {step === 3 && <>
        <RegisterFields name={name} redirect={redirect} onName={contactsOnly ? undefined : setName} onRedirect={setRedirect} invalid={!!redirect.trim() && !validMCPRedirect(redirect)}/>
        <div className="space-y-1 rounded-xl bg-slate-50 p-3 text-[13px] text-slate-700">
          <p className="font-semibold text-slate-900">{contactsOnly ? profileLabels.contacts : notices ? 'Dot · Respuestas y avisos privados' : multi ? 'Dot · Solo respuestas en el chat de origen' : (supportsContacts && contacts.length ? 'WhatsApp · ' : '') + profileLabels[access.profile]}</p>
          {supportsContacts && <ContactToolSummary tools={contacts}/>}
          {line && <p>{line.name} · {line.phone}</p>}
          {dot && <p>Dot recibirá mensajes nuevos de {phones.length > 1 ? `estos ${phones.length} números` : 'este número'}.</p>}
          {dot && <ul className="tabular-nums [overflow-wrap:anywhere]">
            {eventDraftMembers(events).map(({ phone, name, email }) => <li key={phone}>{name && <bdi>{name} · </bdi>}{phone}{email && <bdi> · {email}</bdi>}</li>)}
          </ul>}
          {notices && <p className="font-medium">Permisos de avisos · {noticeSummary(events)}</p>}
          {events.groupMentions && <p>También responderá a menciones de la lista en grupos habilitados. Todo el grupo podrá ver la respuesta.</p>}
          {multi && <p>Todos usarán el mismo Dot y podrán compartir información de trabajo del equipo. Las instrucciones incluirán el directorio de integrantes.</p>}
          {sending && !multi && <p>ChatGPT podrá enviar mensajes directamente desde esta línea.</p>}
          {policy.mode === 'trusted' && <p className="font-medium text-amber-900">Se admitirán archivos de cualquier dominio HTTPS público.</p>}
          {!canProceed && <p role="alert" className="text-amber-900">La línea ya no está disponible. Vuelve al paso anterior para elegir otra.</p>}
        </div>
      </>}
    </fieldset>
    <div className="sticky -bottom-3 sm:-bottom-6 flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 bg-white py-2">
      <div className="flex flex-wrap items-center gap-2">
        {step > 1 && <button className={secondary} type="button" disabled={locked} onClick={() => move(step === 3 ? 2 : 1)}><ArrowLeft size={15}/> Atrás</button>}
        {onCancel && <button type="button" className="min-h-11 px-2 text-slate-600 hover:underline" disabled={locked} onClick={cancel}>Cancelar</button>}
        {step === 1 && !onCancel && <span className="text-xs text-slate-600">Paso 1 de 4</span>}
      </div>
      {step < 3 ? <button type="submit" className={primary} disabled={locked || (step === 1 ? needsName : !canProceed)}>Continuar <ArrowRight size={16}/></button>
        : <button type="submit" className={primary} disabled={!payload || locked}>Crear conexión <ChevronRight size={16}/></button>}
    </div>
  </form>
}
