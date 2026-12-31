'use client'

import { AlarmClock, ArrowUpRight, CalendarClock, Clock3, MessageCircleHeart } from 'lucide-react'
import { input, quiet } from './BotFields'
import type { ProfilePanel } from './AgentTraining'
import { initialFollow, followIssue, type FollowPolicy } from './followUp'

const days = ['Domingo', 'Lunes', 'Martes', 'Miércoles', 'Jueves', 'Viernes', 'Sábado']
const hours = Array.from({ length: 25 }, (_, i) => i)

export function FollowSettings({ profile, onChange, onManage }: ProfilePanel & { onManage?: () => void }) {
  const p = profile.follow_up ?? initialFollow
  const update = (patch: Partial<FollowPolicy>) => onChange({ follow_up: { ...p, ...patch } })
  const issue = followIssue(p)
  const minutes = profile.conversation_context?.minutes ?? 10080
  return (
    <div className="space-y-4 text-[13px] leading-5 text-slate-600">
      <section className="overflow-hidden rounded-2xl border border-slate-200 bg-white">
        <button
          type="button"
          role="switch"
          aria-checked={p.enabled}
          aria-label="Seguimiento automático"
          className="flex w-full items-center gap-3 p-4 text-left hover:bg-slate-50"
          onClick={() =>
            p.enabled && issue ? onChange({ follow_up: undefined }) : update({ enabled: !p.enabled })
          }
        >
          <span className="grid size-10 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700">
            <CalendarClock size={20} />
          </span>
          <span className="flex-1">
            <strong className="block text-sm text-slate-900">Seguimiento automático</strong>
            {p.enabled
              ? 'El agente revisará cada pendiente antes de escribir.'
              : 'Actívalo para dar continuidad a nuevas consultas.'}
          </span>
          <span
            className={
              'flex h-6 w-11 shrink-0 items-center rounded-full p-1 ' +
              (p.enabled ? 'bg-emerald-700' : 'bg-slate-300')
            }
          >
            <span
              className={
                'size-4 rounded-full bg-white shadow-sm motion-safe:transition-transform ' +
                (p.enabled ? 'translate-x-5' : '')
              }
            />
          </span>
        </button>
        <div className="border-t border-slate-100 bg-slate-50 px-4 py-3 text-xs leading-[18px]">
          Solo con permiso. Si el cliente pide un recordatorio, recibirá como máximo uno. Para una secuencia,
          confirma su autorización en Conversaciones. El agente también hace los seguimientos en modo
          Sugerencia. «Mi respuesta» los detiene.
        </div>
        {onManage && (
          <button type="button" onClick={onManage} className={quiet + ' mx-2 my-1 text-emerald-800'}>
            Ver conversaciones <ArrowUpRight size={15} />
          </button>
        )}
      </section>
      {p.enabled && (
        <>
          <section className="space-y-3 rounded-2xl border border-slate-200 p-4">
            <h3 className="flex items-center gap-2 text-sm font-semibold text-slate-900">
              <AlarmClock size={17} className="text-emerald-700" />
              Momentos de revisión
            </h3>
            <p>
              Horas desde el último mensaje del cliente. Una respuesta nueva detiene la secuencia anterior.
            </p>
            <div className="grid grid-cols-3 gap-2">
              {(['first', 'second', 'third'] as const).map((key, i) => (
                <label key={key} className="min-w-0 text-xs font-semibold text-slate-700">
                  {['Primera', 'Segunda', 'Tercera'][i]}
                  <span className="relative mt-1.5 block">
                    <input
                      className={input + ' min-h-11 !pr-6 tabular-nums'}
                      type="number"
                      step={1}
                      min={i ? 0 : 1}
                      max={167}
                      value={p[key] || ''}
                      placeholder={i ? 'Omitir' : 'Horas'}
                      disabled={i === 2 && p.second === 0}
                      onChange={(e) =>
                        update({
                          [key]: Number(e.target.value),
                          ...(i === 1 && !Number(e.target.value) ? { third: 0 } : {}),
                        })
                      }
                    />
                    {p[key] > 0 && (
                      <span className="absolute right-2 top-3 font-normal text-slate-500">h</span>
                    )}
                  </span>
                </label>
              ))}
            </div>
            <p className="text-xs">
              Deja vacías las revisiones opcionales para omitirlas. Cada revisión puede consumir una consulta
              de OpenAI.
            </p>
            {[p.first, p.second, p.third].some((h) => h * 60 >= minutes) && (
              <p role="status" className="text-amber-800">
                El agente omitirá las revisiones que excedan el periodo de memoria.
              </p>
            )}
          </section>
          <section className="space-y-3 rounded-2xl border border-slate-200 p-4">
            <h3 className="flex items-center gap-2 text-sm font-semibold text-slate-900">
              <Clock3 size={17} className="text-emerald-700" />
              Horario de envío{' '}
              <span className="ml-auto text-xs font-normal text-slate-500">Hora de Lima</span>
            </h3>
            <div className="grid grid-cols-7 gap-1">
              {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                <button
                  key={d}
                  type="button"
                  aria-label={days[d]}
                  aria-pressed={!!(p.days & (1 << d))}
                  className="min-h-11 rounded-xl border border-slate-200 text-xs font-semibold aria-pressed:border-emerald-300 aria-pressed:bg-emerald-50 aria-pressed:text-emerald-900"
                  onClick={() => update({ days: p.days ^ (1 << d) })}
                >
                  {days[d].slice(0, 2)}
                </button>
              ))}
            </div>
            <div className="grid grid-cols-2 gap-3">
              {(['start', 'end'] as const).map((key) => (
                <label key={key} className="text-xs font-medium">
                  {key === 'start' ? 'Desde' : 'Hasta'}
                  <select
                    className={input + ' mt-1 min-h-11'}
                    value={p[key]}
                    onChange={(e) => update({ [key]: Number(e.target.value) })}
                  >
                    {hours
                      .filter((h) => (key === 'start' ? h < 24 : h > 0))
                      .map((h) => (
                        <option value={h} key={h}>
                          {String(h).padStart(2, '0')}:00
                        </option>
                      ))}
                  </select>
                </label>
              ))}
            </div>
            <p className="text-xs">
              Fuera de horario se espera a la siguiente apertura. El seguimiento termina al vencer la
              actividad, la memoria o la ventana de WhatsApp API de 24 h, lo que ocurra primero.
            </p>
          </section>
          <label className="block">
            <span className="mb-1.5 flex items-center gap-2 font-semibold text-slate-900">
              <MessageCircleHeart size={16} />
              Estilo del seguimiento
            </span>
            <textarea
              rows={3}
              className={input}
              maxLength={600}
              placeholder="Ej. Sé breve y cordial. Pregunta si necesita ayuda para elegir una fecha."
              value={p.instructions}
              onChange={(e) => update({ instructions: e.target.value })}
            />
          </label>
        </>
      )}
      {issue && (
        <p role="alert" className="rounded-xl bg-amber-50 p-3 text-amber-900">
          {issue}
        </p>
      )}
    </div>
  )
}
