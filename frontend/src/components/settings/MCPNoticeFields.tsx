import { useId } from 'react'
import { Check, ShieldCheck } from 'lucide-react'
import { noticeProblem, noticesEnabled, usesSharedDot, type EventSettingsDraft } from './accountMCP'

const choices = [
  { key: 'notice_proactive', label: 'Por iniciativa de Dot', help: 'Dot puede escribir a un integrante aunque aún no le haya enviado un mensaje.' },
  { key: 'notice_delegated', label: 'Por encargo individual', help: 'Cada integrante puede programar sus propios recordatorios o pedir que Dot avise a otro en su nombre.' },
  { key: 'notice_team', label: 'A todo el equipo', help: 'Cada integrante recibe un mensaje privado, incluso quien lo solicita.' },
] as const

export function MCPNoticeFields({ settings, onChange, canEnable }: {
  settings: EventSettingsDraft
  onChange: (settings: EventSettingsDraft) => void
  canEnable: boolean
}) {
  const id = useId()
  const notices = noticesEnabled(settings)
  const problem = noticeProblem(settings)
  return <fieldset className="min-w-0 space-y-2 pt-2">
    <legend className="text-sm font-semibold text-slate-900">Avisos privados de Dot</legend>
    <div className="divide-y divide-slate-200 rounded-xl border border-slate-200 bg-white">
      {choices.map(({ key, label, help }) => <label key={key}
        className="flex min-h-11 cursor-pointer items-start gap-2.5 px-3 py-2.5 has-[:disabled]:cursor-not-allowed has-[:disabled]:text-slate-500">
        <input type="checkbox" checked={!!settings[key]} aria-label={label} aria-describedby={id + key} disabled={!canEnable && !settings[key]}
          className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700"
          onChange={e => onChange({ ...settings, [key]: e.target.checked, consent: e.target.checked ? false : settings.consent })}/>
        <span>
          <span className="block font-medium text-slate-900">{label}</span>
          <span id={id + key} className="block text-[13px] text-slate-600">{help}</span>
        </span>
      </label>)}
    </div>
    {notices ? <>
      <div className="space-y-1.5 rounded-xl bg-emerald-50 px-3 py-2.5 text-[13px] text-emerald-950">
        <p className="flex items-start gap-2"><ShieldCheck aria-hidden size={17} className="mt-0.5 shrink-0"/>
          <span>Dot solo podrá enviar avisos a esta lista y responder en el chat de origen. No tendrá acceso al historial general.</span></p>
        {settings.notice_delegated && <p>Los recordatorios personales se programan en Dot y solo quien los pide puede recibirlos, consultarlos y cancelarlos.</p>}
        {(settings.notice_delegated || settings.notice_team) && <p>Quien pide un aviso para otras personas, incluido el titular, lo confirma en su chat privado con Dot. Basta con responder «OK». Si hay varias vistas previas, cita la que quieres confirmar. Cualquier integrante puede cancelar estos avisos antes del envío.</p>}
        {settings.notice_team && <p>Los avisos ya confirmados excluyen tanto a las incorporaciones posteriores como a quienes dejen el equipo.</p>}
      </div>
      <label className="flex min-h-11 cursor-pointer items-start gap-2.5 py-2 font-medium text-slate-900">
        <input type="checkbox" className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700" checked={!!settings.consent}
          onChange={e => onChange({ ...settings, consent: e.target.checked })}/>
        Confirmo que los integrantes aceptaron recibir estos avisos por WhatsApp.
      </label>
    </> : usesSharedDot(settings) && <p className="flex items-start gap-2 rounded-xl bg-emerald-50 p-3 text-[13px] text-emerald-950">
      <Check aria-hidden size={17} className="mt-0.5 shrink-0"/>
      <span><strong>Solo respuestas.</strong> Dot solo puede responder en el chat donde recibió el mensaje. No puede iniciar otros chats ni consultar el historial general.</span>
    </p>}
    {problem && <p role="status" className="text-[13px] text-amber-900">{problem}</p>}
  </fieldset>
}
