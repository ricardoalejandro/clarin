'use client'

import { useState } from 'react'
import { Bot, Check, ChevronDown, Heart, History, Leaf, Moon, Radio, Smile, Sparkles, Sun, Text } from 'lucide-react'
import { TaskSelectPicker } from '@/components/task-work/TaskSelectPicker'
import { type BotConfig, type BotLine, type BotPersonality, botLines, field, label, lineName, noLine, subtitle } from './studio'

type Props = { value: BotConfig; change: (update: Partial<BotConfig>) => void }
const avatars = [
  { value: 'bot', title: 'Asistente', Icon: Bot, color: 'bg-emerald-50 text-emerald-700' },
  { value: 'sun', title: 'Sol', Icon: Sun, color: 'bg-amber-50 text-amber-700' },
  { value: 'sparkles', title: 'Estrellas', Icon: Sparkles, color: 'bg-violet-50 text-violet-700' },
  { value: 'leaf', title: 'Hoja', Icon: Leaf, color: 'bg-teal-50 text-teal-700' },
  { value: 'heart', title: 'Corazón', Icon: Heart, color: 'bg-rose-50 text-rose-700' },
  { value: 'moon', title: 'Luna', Icon: Moon, color: 'bg-indigo-50 text-indigo-700' },
]
export function BotAvatar({ name }: { name?: string }) {
  const { Icon, color } = avatars.find(a => a.value === name) ?? avatars[0]
  return <span className={'grid h-10 w-10 shrink-0 place-items-center rounded-xl ' + color}><Icon size={21} /></span>
}
const lengths = [['short','Muy breves'],['balanced','Equilibradas'],['detailed','Detalladas']].map(([value,label]) => ({ value, label, leading: <Text size={15} /> }))
const emojis = [['none','Sin emojis'],['few','Con moderación'],['often','Con frecuencia']].map(([value,label]) => ({ value, label, leading: <Smile size={15} /> }))

export function BotStyle({ value, change }: Props) {
  const p = value.personality
  const style = (patch: Partial<BotPersonality>) => change({ personality: { ...p, ...patch } })
  return <details className="group rounded-xl border border-slate-200">
    <summary className="flex min-h-14 cursor-pointer list-none items-center gap-3 px-3 py-2 text-sm font-semibold text-slate-800">
      <BotAvatar name={p.avatar} />
      <span className="min-w-0 flex-1">Personalidad y memoria
        <span className={subtitle + ' block'}>{lengths.find(i => i.value === p.length)?.label || 'Equilibradas'} · {emojis.find(i => i.value === p.emoji)?.label || 'Con moderación'}</span>
      </span>
      <ChevronDown size={16} className="shrink-0 text-slate-500 group-open:rotate-180" />
    </summary>
    <div className="space-y-4 px-3 pb-4 pt-2">
      <div role="group" aria-label="Avatar del bot" className="flex flex-wrap gap-2">
        {avatars.map(a => <button type="button" className="grid h-11 w-11 place-items-center rounded-xl aria-pressed:ring-2 aria-pressed:ring-emerald-700" aria-label={a.title}
          title={a.title} aria-pressed={a.value === (p.avatar || 'bot')} key={a.value} onClick={() => style({ avatar: a.value })}><BotAvatar name={a.value} /></button>)}
      </div>
      <div className="flex flex-wrap gap-3">
        <div className={label + ' flex-[1_1_164px]'}><span>Respuestas</span><TaskSelectPicker label="Extensión de respuestas" value={p.length || 'balanced'} options={lengths} onChange={length => style({ length })} /></div>
        <div className={label + ' flex-[1_1_164px]'}><span>Emojis</span><TaskSelectPicker label="Uso de emojis" value={p.emoji || 'few'} options={emojis} onChange={emoji => style({ emoji })} /></div>
      </div>
      <div className="space-y-2 rounded-xl bg-slate-50 p-3">
        <h3 className="flex items-center gap-2 text-sm font-semibold"><History size={16} className="text-emerald-700" /> Memoria del chat</h3>
        <p className={subtitle}>Conserva un resumen y hasta 12 mensajes recientes para retomar el hilo. Los datos de contacto y las inscripciones se consultan en Clarín.</p>
        <label className="flex cursor-pointer items-start gap-2 text-[13px] font-medium leading-5">
          <input type="checkbox" className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700" checked={!!p.history} onChange={e => style({ history: e.target.checked })} />
          Permitir consultas sobre asistencias propias a eventos vinculados con ficha habilitada, incluso si finalizaron.
        </label>
      </div>
    </div>
  </details>
}

export function BotLines({ value, lines, change }: Props & { lines: BotLine[] }) {
  const [expanded, setExpanded] = useState(false)
  const [search, setSearch] = useState('')
  const selected = botLines(value, lines)
  const available = lines.filter(l => l.provider === 'whatsapp_web' && lineName(l).toLowerCase().includes(search.toLowerCase()))
  const count = selected.length
  function toggle(id: string) {
    const ids = value.device_ids.includes(id) ? value.device_ids.filter(x => x !== id) : [...value.device_ids,id]
    change({ device_id: ids[0] || noLine, device_ids: ids })
  }
  return <div className={label + ' flex-[1.2_1_215px]'}>
    <span>Líneas de WhatsApp Web</span>
    <button className={field + ' flex items-center gap-2 text-left'} type="button" aria-label="Elegir líneas de WhatsApp Web" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
      <Radio size={16} className="shrink-0 text-emerald-700" />
      <span className="min-w-0 flex-1 truncate">{!count ? 'Elegir líneas' : count === 1 ? lineName(selected[0]) : count + ' líneas seleccionadas'}</span>
      <ChevronDown size={16} className={'shrink-0 text-slate-500 ' + (expanded ? 'rotate-180' : '')} />
    </button>
    {expanded && <div className="space-y-2 rounded-xl border border-slate-200 p-2">
      {lines.length > 5 && <input aria-label="Buscar una línea" className={field} placeholder="Buscar por nombre o número" value={search} onChange={e => setSearch(e.target.value)} />}
      <div className="max-h-56 overflow-y-auto">
        {available.map(l => {
          const taken = !!l.bot_id && l.bot_id !== value.id
          const checked = value.device_ids.includes(l.id)
          return <button type="button" role="checkbox" aria-checked={checked} disabled={taken || value.enabled} key={l.id} onClick={() => toggle(l.id)}
            className="flex min-h-12 w-full items-center gap-2 rounded-lg p-2 text-left hover:bg-slate-50 disabled:opacity-60">
            <span className={'grid h-5 w-5 shrink-0 place-items-center rounded-md border ' + (checked ? 'border-emerald-700 bg-emerald-700 text-white' : 'border-slate-300')}>{checked && <Check size={14} />}</span>
            <span className="min-w-0 break-words text-[13px]">{lineName(l)}<span className={subtitle + ' block text-xs'}>{taken ? 'Asignada a otro bot' : l.ready ? 'Conectada' : 'Sin conexión'}</span></span>
          </button>
        })}
        {!available.length && <p className={subtitle}>{search ? 'Sin resultados.' : 'Conecta una línea de WhatsApp Web en Dispositivos para activar este bot.'}</p>}
      </div>
      <p className={subtitle}>{value.enabled ? 'Pausa el bot para cambiar de línea.' : 'Cada línea solo puede pertenecer a un bot. Puedes probarlo sin asignar líneas.'}</p>
    </div>}
  </div>
}
