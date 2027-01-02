'use client'

import { ChevronDown, ClipboardList, Smartphone, UserRound, CircleHelp } from 'lucide-react'
import type { AIRequestPolicy } from './botStudio'
import { toLimaInput } from './SessionAgenda'
import { hasReservation, ReservationStatus } from '../chat/ReservationStatus'

const phoneStates = [
  ['present', 'Con número', Smartphone, 'WhatsApp muestra el número'],
  ['absent', 'Solo usuario', UserRound, 'WhatsApp solo indica un usuario o LID'],
  ['unknown', 'Sin verificar', CircleHelp, 'No se pudo comprobar el teléfono'],
] as const
export type TrialPhone = typeof phoneStates[number][0]
export type TrialParticipant = {
  activity: string
  role: 'primary' | 'companion'
  state: 'draft' | 'pending'
  session?: string
  channel_consent?: boolean
  reserved?: boolean
  manual_reminder?: boolean
  sample_slot?: string
  kind: string
  fields: Record<string, string>
}

// The operator sees and may edit this synthetic phrase before a private
// model call. Never interpolate a real name, address, age or phone here.
export function nextTrialExample(rows: TrialParticipant[], policy?: AIRequestPolicy) {
  if (!policy || (policy.purpose !== 'event_interest' && policy.purpose !== 'reservation') ||
      !policy.required.every(key => ['full_name', 'email', 'participation_date'].includes(key))) return
  const drafts = rows.filter(r => r.state === 'draft')
  if (drafts.length === 1) {
    const row = drafts[0]
    const needed = policy.required.filter(field => !row.fields[field])
    const parts: string[] = []
    const companion = row.role === 'companion'
    if (needed.includes('full_name')) parts.push(companion ? 'Diego Prado' : 'Elena Prado')
    if (needed.includes('email')) parts.push(companion ? 'diego@example.invalid' : 'elena@example.invalid')
    const slot = row.sample_slot && Date.parse(row.sample_slot) > Date.now() && toLimaInput(row.sample_slot)
    if (needed.includes('participation_date') && slot) {
      const [date, time] = slot.split('T')
      parts.push('el ' + date.split('-').reverse().join('/') + ' a las ' + time)
    }
    if (parts.length) return {label: 'Completar con datos ficticios', text: (companion ? 'Para mi acompañante, ' : '') + parts.join(', ') + '.'}
    if (needed.includes('participation_date') && !slot) return {note: 'Añade una sesión futura en Agenda para ensayar la fecha de participación.'}
  }
  if (rows.length === 1 && rows[0].role === 'primary' && rows[0].state === 'pending' &&
      rows[0].kind !== 'cancellation' && policy.allow_companions && policy.required.includes('full_name')) {
    const share = ['email', 'participation_date'].every(key => policy.shared_when_explicit.includes(key) && rows[0].fields[key])
    return {label: 'Probar con acompañante', text: 'También irá mi hermano Diego Prado.' + (share ? ' Usaremos el mismo correo y la misma fecha.' : '')}
  }
}

export function TrialIdentity({ value, onChange, busy }: { value: TrialPhone; onChange: (value: TrialPhone) => void; busy: boolean }) {
  return <fieldset className="w-full max-w-sm" disabled={busy}>
    <legend className="mb-1.5 w-full text-center text-xs font-medium text-slate-700">Simular a quien escribe</legend>
    <div className="grid grid-cols-3 gap-0.5 rounded-2xl border border-white/80 bg-white/70 p-1 shadow-sm">
      {phoneStates.map(([key, label, Icon, title]) => <label key={key} title={title} className={
        'relative flex min-h-14 cursor-pointer flex-col items-center justify-center gap-1 rounded-xl px-1 text-center text-[11px] font-medium leading-3.5 transition-colors focus-within:ring-2 focus-within:ring-emerald-600 motion-reduce:transition-none ' +
        (key === value ? 'bg-emerald-700 text-white shadow-sm' : 'text-slate-700 hover:bg-white')}>
        <input className="sr-only" type="radio" checked={value === key} value={key} name="trial-identity" onChange={() => onChange(key)} />
        <Icon size={16} aria-hidden />{label}
      </label>)}
    </div>
  </fieldset>
}

const labels: Record<string,string> = {full_name:'Nombre', email:'Correo', participation_date:'Fecha', age:'Edad', mobile:'Celular', service:'Servicio', city:'Ciudad', quantity:'Cantidad'}

export function TrialParticipants({ rows }: { rows: TrialParticipant[] }) {
  const ready = rows.filter(row => row.state === 'pending').length
  const confirmed = rows.filter(hasReservation).length
  return <details className="group mx-auto w-full max-w-sm rounded-2xl border border-emerald-100 bg-white/95 text-xs text-slate-700 shadow-sm">
    <summary className="flex min-h-12 cursor-pointer list-none items-center gap-2 rounded-2xl px-3 py-2 hover:bg-emerald-50 focus-visible:outline-emerald-700 [&::-webkit-details-marker]:hidden">
      <ClipboardList size={17} className="shrink-0 text-emerald-700" aria-hidden />
      <span className="min-w-0 flex-1 leading-5">
        <b className="block font-semibold text-slate-900">Solicitudes simuladas</b>
        {!!confirmed && <span className="block text-emerald-800">{confirmed} {confirmed === 1 ? 'reserva confirmada' : 'reservas confirmadas'}</span>}
        {ready} de {rows.length} para revisión{confirmed > 0 && ' interna'}
      </span>
      <ChevronDown size={16} aria-hidden className="shrink-0 text-slate-500 group-open:rotate-180" />
    </summary>
    <div className="space-y-2 border-t border-slate-100 p-3">
      <p className="text-[11px] text-slate-500">Solo en este ensayo. No se crean reservas ni fichas reales en Chats.</p>
      {rows.map((row,i) => <div key={i} className="rounded-xl bg-slate-50 p-2.5 leading-5 [overflow-wrap:anywhere]">
        <div className="flex flex-wrap items-center justify-between gap-1">
          <span className="font-semibold text-slate-900">{row.fields.full_name || (row.role === 'primary' ? 'Titular' : 'Acompañante')}</span>
          <span className={'rounded-full px-2 text-[11px] font-medium '+(row.state === 'pending' ? 'bg-emerald-100 text-emerald-900' : 'bg-amber-100 text-amber-900')}>
            {row.state === 'pending' ? row.kind === 'cancellation' ? 'Cancelación por revisar' : hasReservation(row) ? 'Revisión interna' : 'Por revisar' : 'Faltan datos'}
          </span>
        </div>
        <div className="mb-1 text-slate-600">{row.activity}</div>
        <ReservationStatus row={row} />
        <dl className="grid grid-cols-[auto_1fr] gap-x-2">
          {row.channel_consent !== undefined && <><dt className="text-slate-500">WhatsApp</dt><dd>{row.channel_consent ? 'Autorizado para esta solicitud' : 'No autorizado'}</dd></>}
          {Object.entries(row.fields).filter(([k]) => k !== 'full_name' && labels[k]).map(([key,v]) => <div key={key} className="contents">
            <dt className="text-slate-500">{labels[key]}</dt><dd>{key === 'participation_date' ? row.session || v : v}</dd>
          </div>)}
        </dl>
      </div>)}
    </div>
  </details>
}
