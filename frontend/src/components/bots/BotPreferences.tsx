'use client'

import { useMemo } from 'react'
import { BotStyle, BotLines } from './BotStyle'
import { ArrowRight, BriefcaseBusiness, Check, Clock3, Globe2, HeartHandshake, ShieldCheck, Sparkles, Zap } from 'lucide-react'
import { TaskSelectPicker } from '@/components/task-work/TaskSelectPicker'
import { type BotConfig, type BotLine, type Tone, field, label, subtitle } from './studio'

type Props = { value: BotConfig; change: (update: Partial<BotConfig>) => void }
const tones = [
  { id: 'cercano', title: 'Cercano', Icon: HeartHandshake, sample: '¡Hola! Con gusto te ayudo. ¿Qué evento te interesa?' },
  { id: 'formal', title: 'Formal', Icon: BriefcaseBusiness, sample: 'Buenos días. ¿Sobre qué evento desea recibir información?' },
  { id: 'directo', title: 'Directo', Icon: Zap, sample: 'Hola. ¿Qué evento quieres consultar?' },
] as const
export function BotProfile({ value, change, lines, next }: Props & { lines: BotLine[]; next: () => void }) {
  return <div className="space-y-5">
    <div className="flex flex-wrap gap-4">
      <label className={label + ' flex-[1_1_195px]'}>
        <span>Nombre del bot</span>
        <input className={field} value={value.name} maxLength={80} placeholder="Ej. Ana, asistente de eventos" onChange={e => change({ name: e.target.value })} />
      </label>
      <BotLines value={value} change={change} lines={lines} />
    </div>
    <BotStyle value={value} change={change} />
    <div className={label}>
      <span>¿Cómo quieres que responda?</span>
      <div className="flex flex-wrap gap-2" role="group" aria-label="Tono del bot">
        {tones.map(({ id, title, Icon }) => <button type="button" key={id} aria-pressed={value.tone === id} onClick={() => change({ tone: id as Tone })}
          className={'flex min-h-11 flex-[1_1_95px] items-center justify-center gap-1.5 rounded-xl border px-2 text-[13px] transition-colors ' +
            (value.tone === id ? 'border-emerald-600 bg-emerald-50 text-emerald-800 ring-1 ring-inset ring-emerald-600' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50')}>
          <Icon size={16} />{title}
        </button>)}
      </div>
      <p aria-live="polite" className={subtitle}>«{tones.find(t => t.id === value.tone)?.sample}»</p>
    </div>
    <label className={label}>
      <span>Otros temas que puede atender</span>
      <textarea rows={2} className={field + ' resize-y'} value={value.personality.topics} maxLength={600}
        onChange={e => change({ personality: { ...value.personality, topics: e.target.value } })} placeholder="Ej. Ubicaciones, horarios y medios de pago" />
      <span className={subtitle + ' block'}>Atiende los eventos vinculados y los temas autorizados. Ante mensajes ajenos a ellos, guarda silencio.</span>
    </label>
    <label className={label}>
      <span className="flex flex-wrap items-center justify-between gap-1">Instrucciones y contexto <span className="text-xs font-normal tabular-nums text-slate-500">{value.instructions.length} / 4000</span></span>
      <textarea className={field + ' resize-y leading-relaxed'} rows={4} maxLength={4000} value={value.instructions} onChange={e => change({ instructions: e.target.value })} placeholder="Cuéntale qué hace tu organización y cómo puede ayudar." />
      <span className={subtitle + ' block'}>Incluye solo información que puedas compartir. Las fechas y los precios se toman de cada evento.</span>
    </label>
    <button type="button" onClick={next} className="flex min-h-11 w-full items-center gap-3 rounded-xl bg-slate-50 px-3 py-3 text-left text-sm text-slate-700 transition-colors hover:bg-emerald-50">
      <ShieldCheck className="shrink-0 text-emerald-700" size={20} />
      <span className="flex-1">{value.events.length ? 'Revisar eventos vinculados' : 'Elegir los eventos que puede atender'}</span>
      <ArrowRight size={16} />
    </button>
  </div>
}

const delays = [5, 15, 30, 60, 120, 240, 360, 480, 720, 1440].map(n => ({
  label: n < 60 ? n + ' minutos' : n === 60 ? '1 hora' : n / 60 + ' horas', value: String(n), leading: <Clock3 size={16} />,
}))
const hourOptions = Array.from({ length: 25 }, (_, i) => ({ label: String(i).padStart(2, '0') + ':00', value: String(i), leading: <Clock3 size={16} /> }))
const start = hourOptions.slice(0, 24), end = hourOptions.slice(1)
export function BotFollowup({ value, change }: Props) {
  const zones = useMemo(() => [...new Set(['America/Lima', 'UTC', value.timezone, ...Intl.supportedValuesOf('timeZone')])]
    .map(zone => ({ value: zone, label: zone.replaceAll('_', ' '), leading: <Globe2 size={16} /> })), [value.timezone])
  const on = value.followup_minutes > 0
  return <div className="space-y-5">
    <button type="button" role="switch" aria-checked={on} aria-label="Seguimiento automático" onClick={() => change({ followup_minutes: on ? 0 : 240 })}
      className={'flex w-full items-center gap-4 rounded-2xl border p-4 text-left transition-colors ' + (on ? 'border-emerald-200 bg-emerald-50/60' : 'border-slate-200 hover:bg-slate-50')}>
      <span className="min-w-0 flex-1"><span className="block text-sm font-semibold text-slate-900">Si la persona deja de responder</span>
        <span className={subtitle}>Recordar una inscripción incompleta o retomar el contacto cuando la persona lo solicite.</span></span>
      <span className={'flex h-6 w-11 shrink-0 items-center rounded-full px-1 transition-colors ' + (on ? 'bg-emerald-700' : 'bg-slate-300')}>
        <span className={'h-4 w-4 rounded-full bg-white shadow-sm transition-transform motion-reduce:transition-none ' + (on ? 'translate-x-5' : '')} />
      </span>
    </button>
    {on && <>
      <div className="flex flex-wrap gap-3">
        <div className={label + ' flex-[1_1_145px]'}><span>Esperar</span><TaskSelectPicker label="Esperar" options={delays} value={String(value.followup_minutes)} onChange={v => change({ followup_minutes: Number(v) })} /></div>
        <div className={label + ' flex-[1_1_220px]'}><span>Zona horaria</span><TaskSelectPicker searchable label="Zona horaria" options={zones} value={value.timezone} onChange={timezone => change({ timezone })} /></div>
      </div>
      <div className="flex flex-wrap gap-3">
        <div className={label + ' flex-[1_1_130px]'}><span>Desde</span><TaskSelectPicker label="Desde" options={start} value={String(value.followup_start)} onChange={v => change({ followup_start: Number(v) })} /></div>
        <div className={label + ' flex-[1_1_130px]'}><span>Hasta</span><TaskSelectPicker label="Hasta" options={end} value={String(value.followup_end)} onChange={v => change({ followup_end: Number(v) })} /></div>
      </div>
      <label className={label}><span>Mensaje de seguimiento</span>
        <textarea rows={3} maxLength={600} className={field} value={value.followup_message} onChange={e => change({ followup_message: e.target.value })} />
      </label>
    </>}
    <div className="space-y-3 text-[13px] leading-5 text-slate-600">
      <h3 className="flex items-center gap-2 font-semibold text-slate-800"><Sparkles size={16} className="text-emerald-700" />Reglas de atención</h3>
      {['Si la persona responde, confirma o declina, se cancela el envío pendiente.',
        'Si interviene alguien del equipo, el bot se pausa en ese chat.',
        'Solo se envía otro recordatorio si la persona lo solicita. El seguimiento termina a las 72 horas.',
        'Se respeta «No contactar» en todas las líneas. Las invitaciones y avisos se gestionan aparte.'].map(item =>
          <p key={item} className="flex gap-2"><Check size={16} className="mt-0.5 shrink-0 text-emerald-700" />{item}</p>)}
    </div>
  </div>
}
