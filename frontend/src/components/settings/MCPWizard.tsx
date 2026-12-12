import { useRef, useState } from 'react'
import { ArrowLeft, ArrowRight, ChevronRight, Info } from 'lucide-react'
import {
  connectionFilePolicy, eventSettingsProblem, filePolicyPayload, goalAccess, newClientPayload, profileLabels, senderPayload, validMCPRedirect,
  type ConnectionGoal, type Sender,
} from './accountMCP'
import { DotPrompt } from './DotActivationGuide'
import { AccessFields, EventSettingsFields, FilePolicyFields } from './MCPAccessFields'
import { GoalPicker, Progress, RegisterFields, primary, secondary } from './MCPSetup'

export function MCPWizard({ senders, senderListAvailable, defaultOrigins, locked, hasAssistant, onCancel, onCreate }: {
  senders: Sender[]; senderListAvailable: boolean; defaultOrigins?: string[]; locked: boolean; hasAssistant: boolean
  onCancel?: () => void; onCreate: (body: object) => void
}) {
  const [step, setStep] = useState<1 | 2 | 3>(1)
  const [goal, setGoal] = useState<ConnectionGoal>('read')
  const [history, setHistory] = useState(false)
  const [epoch, setEpoch] = useState('')
  const [phone, setPhone] = useState('')
  const [name, setName] = useState('')
  const [redirect, setRedirect] = useState('')
  const [files, setFiles] = useState(() => connectionFilePolicy())
  const form = useRef<HTMLFormElement>(null)
  const dot = goal === 'dot'
  const access = { profile: goalAccess(goal, history), epoch }
  const events = { enabled: dot, phone: dot ? phone : '' }
  const line = senders.find(sender => sender.epoch_id === epoch)
  const canProceed = !!senderPayload(access, senders) && !eventSettingsProblem(events, access, senders) && !!filePolicyPayload(files)
  const payload = newClientPayload(name, redirect, access, senders, files, events)
  function move(next: 1 | 2 | 3) {
    setStep(next)
    form.current?.focus({ preventScroll: true })
    form.current?.scrollIntoView?.({ block: 'start' })
  }
  function choose(next: ConnectionGoal) {
    if (goal === next) return
    setGoal(next)
    setHistory(false)
    setPhone('')
    setEpoch('')
    setFiles(connectionFilePolicy())
  }
  function cancel() {
    if ((epoch || phone || name || redirect || history || files.source !== 'inherit' || files.mode !== 'restricted') &&
        !window.confirm('¿Descartar los datos de la nueva conexión?')) return
    onCancel?.()
  }
  return <form ref={form} tabIndex={-1} aria-label="Nueva conexión de ChatGPT" className="space-y-5 outline-none"
    onSubmit={event => {
      event.preventDefault()
      if (locked) return
      if (step === 1) move(2)
      else if (step === 2 && canProceed) move(3)
      else if (step === 3 && payload) onCreate(payload)
    }}>
    <Progress step={step}/>
    <fieldset className="min-w-0 space-y-3" disabled={locked}>
      {step === 1 && <>
        <GoalPicker value={goal} onChange={choose}/>
        {dot && hasAssistant && <p className="rounded-xl bg-emerald-50 p-3 text-emerald-950">¿Ya envías mensajes con el asistente? Vuelve a tus conexiones y pulsa <strong>Activar Dot</strong> en esa misma conexión.</p>}
        {dot && <div className="rounded-xl bg-slate-50 px-3 pt-3 text-[13px] text-slate-700">
          <p className="flex gap-2"><Info size={16} className="mt-0.5 shrink-0"/>Necesitas dos números distintos y un Dot de ChatGPT que admita suscripciones.</p>
          <details>
            <summary className="min-h-11 cursor-pointer py-3 font-semibold text-emerald-800">¿Qué le escribo a Dot?</summary>
            <div className="pb-3">
              <p>Una vez que autorices la conexión, selecciónala en tu Dot y envíale este mensaje. Podrás comprobar la suscripción en Clarín.</p>
              <DotPrompt/>
            </div>
          </details>
        </div>}
      </>}
      {step === 2 && <>
        <h3 className="text-lg font-semibold text-slate-900">{dot ? '¿Desde qué números vas a hablar?' : goal === 'read' ? 'Consulta tus conversaciones' : 'Elige la línea de envío'}</h3>
        {dot && <p>Elige la línea que recibirá tus mensajes y enviará las respuestas de Dot.</p>}
        <AccessFields access={access} senders={senders} senderListAvailable={senderListAvailable} dot={dot} onChange={value => setEpoch(value.epoch)}/>
        {dot && senders.length > 0 && <EventSettingsFields required settings={events} access={access} senders={senders} locked={locked} onChange={value => setPhone(value.phone)}/>}
        {goal !== 'read' && senders.length > 0 && <>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-xl bg-slate-50 p-3">
            <input className="h-4 w-4 shrink-0 accent-emerald-700" type="checkbox" checked={history} onChange={e => setHistory(e.target.checked)}/>
            <span><span className="block font-medium text-slate-900">Permitir también la lectura del historial</span>
              <span className="block text-[13px] text-slate-600">Opcional. Da acceso a los chats disponibles de esta cuenta.</span></span>
          </label>
          <FilePolicyFields policy={files} defaultOrigins={defaultOrigins} redirect={redirect} onChange={setFiles}/>
        </>}
      </>}
      {step === 3 && <>
        <RegisterFields name={name} redirect={redirect} onName={setName} onRedirect={setRedirect} invalid={!!redirect.trim() && !validMCPRedirect(redirect)}/>
        <div className="space-y-1 rounded-xl bg-slate-50 p-3 text-[13px] text-slate-700">
          <p className="font-semibold text-slate-900">{profileLabels[access.profile]}</p>
          {line && <p>{line.name} · {line.phone}</p>}
          {dot && <p>Solo los mensajes nuevos de {phone.trim()} podrán llegar a Dot.</p>}
          {goal !== 'read' && <p>ChatGPT podrá enviar mensajes directamente desde esta línea.</p>}
          {files.mode === 'trusted' && <p className="font-medium text-amber-900">Se admitirán archivos de cualquier dominio HTTPS público.</p>}
          {!canProceed && <p role="alert" className="text-amber-900">La línea ya no está disponible. Vuelve al paso anterior para elegir otra.</p>}
        </div>
      </>}
    </fieldset>
    <div className="sticky bottom-0 flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 bg-white py-2">
      <div className="flex flex-wrap items-center gap-2">
        {step > 1 && <button className={secondary} type="button" disabled={locked} onClick={() => move(step === 3 ? 2 : 1)}><ArrowLeft size={15}/> Atrás</button>}
        {onCancel && <button type="button" className="min-h-11 px-2 text-slate-600 hover:underline" disabled={locked} onClick={cancel}>Cancelar</button>}
        {step === 1 && !onCancel && <span className="text-xs text-slate-600">Paso 1 de 4</span>}
      </div>
      {step < 3 ? <button type="submit" className={primary} disabled={locked || (step === 2 && !canProceed)}>Continuar <ArrowRight size={16}/></button>
        : <button type="submit" className={primary} disabled={!payload || locked}>Crear conexión <ChevronRight size={16}/></button>}
    </div>
  </form>
}
