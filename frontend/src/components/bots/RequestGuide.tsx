'use client'

import { useState } from 'react'
import { CalendarCheck2, ChevronDown, ClipboardList, Sparkles } from 'lucide-react'
import { quiet } from './BotFields'
import { allowsAutoReservation, effectiveRequestPolicy, type Profile } from './botStudio'
import { fieldList, policyRows, purposes } from './designProfile'

export const configureRequests =
  'Quiero recibir solicitudes en el chat. Ayúdame a definir la finalidad, los datos necesarios y los opcionales. Revisa todas las instrucciones y corrige las que se contradigan.'
export const reconcileRequests =
  'Revisa los datos que pedimos y sus instrucciones vinculadas, incluidos los cambios en las reglas. Propón los ajustes necesarios para que coincidan. Respeta lo que he pausado o retirado.'

type Props = {
  profile: Profile
  previous?: Profile
  review: boolean
  accepted: boolean
  onAccept: (value: boolean) => void
  onDesign: (prompt: string) => void
  onAgenda: () => void
}

export function RequestGuide({ profile, previous, review, accepted, onAccept, onDesign, onAgenda }: Props) {
  const [show, setShow] = useState(false)
  const current = effectiveRequestPolicy(profile)
  const source = profile.request_policy
  const prior = previous && effectiveRequestPolicy(previous)
  const inactive = source?.enabled && !current
  const removed = !current && !!prior
  const limited =
    current &&
    (((source?.optional.length || prior?.optional.length) && !current.optional.length) ||
      ((source?.allow_companions || prior?.allow_companions) && !current.allow_companions))
  const expanded = show || (review && !accepted)
  const rows = policyRows(source).flatMap((id) => {
    const index = (profile.instructions || []).findIndex((row) => row.id === id)
    const row = profile.instructions?.[index]
    if (!row) return []
    const label =
      id === source?.optional_instruction_id
        ? 'Opcionales'
        : id === source?.companion_instruction_id
          ? 'Acompañantes'
          : 'Datos necesarios'
    return [label + ' · ' + (index + 1) + (row.disabled ? ' en pausa' : '')]
  })
  return (
    <section
      aria-label="Solicitudes del agente"
      className={
        'rounded-xl border px-3 py-2 ' +
        (inactive || removed || limited || (review && !accepted)
          ? 'border-amber-200 bg-amber-50/60'
          : 'border-emerald-100 bg-emerald-50/40')
      }
    >
      <div className="flex flex-wrap items-center gap-x-2">
        <button
          type="button"
          className="flex min-h-11 min-w-32 flex-1 items-center gap-2 text-left"
          aria-expanded={expanded}
          disabled={review && !accepted}
          onClick={() => setShow(!show)}
        >
          <ClipboardList size={17} aria-hidden className="shrink-0 text-emerald-700" />
          <span className="min-w-0 flex-1">
            <span className="block font-semibold text-slate-900">Solicitudes</span>
            <span className="block text-xs leading-5 text-slate-600">
              {current
                ? purposes[current.purpose]
                : inactive
                  ? 'En pausa'
                  : removed
                    ? 'Desactivadas en el borrador'
                    : 'Sin configurar'}
            </span>
          </span>
          <ChevronDown
            aria-hidden
            size={15}
            className={'text-slate-500 motion-safe:transition-transform ' + (expanded ? 'rotate-180' : '')}
          />
        </button>
        <button
          type="button"
          className={quiet + ' !gap-1.5 !px-1.5 !text-xs !text-emerald-800'}
          onClick={() => onDesign(source?.enabled || prior ? reconcileRequests : configureRequests)}
        >
          <Sparkles aria-hidden size={14} />
          {current ? 'Revisar con IA' : 'Configurar solicitudes'}
        </button>
      </div>
      {(inactive || removed || limited) && (
        <p role="status" className="mt-1 text-xs leading-5 text-amber-900">
          {!current
            ? 'Falta una instrucción principal activa. Esta versión no pedirá datos para solicitudes.'
            : 'Una regla vinculada se pausó o retiró. El agente solo podrá pedir los datos que ves aquí.'}
        </p>
      )}
      {expanded && (
        <div className="space-y-2 pb-1 pt-2 text-xs leading-5 text-slate-700">
          {current ? (
            <>
              <dl className="grid gap-2 border-b border-slate-200/70 pb-2">
                <div>
                  <dt className="font-semibold">Necesarios por persona</dt>
                  <dd>{fieldList(current.required)}</dd>
                </div>
                <div>
                  <dt className="font-semibold">Opcionales · se ofrecen una vez</dt>
                  <dd>{fieldList(current.optional) || 'Ninguno'}</dd>
                </div>
                <div>
                  <dt className="font-semibold">Acompañantes</dt>
                  <dd>
                    {!current.allow_companions
                      ? 'Sin acompañantes'
                      : current.shared_when_explicit.length
                        ? 'Una solicitud por persona. Solo se comparte con permiso expreso · ' +
                          fieldList(current.shared_when_explicit)
                        : 'Una solicitud por persona, sin compartir datos'}
                  </dd>
                </div>
              </dl>
              {allowsAutoReservation(current) ? <>
                <p>Elige en Agenda qué actividades se confirman al guardar los datos. Para ellas, la IA sigue tus instrucciones y ejemplos de cierre.
                  La revisión en Chats es interna.</p>
                <button type="button" onClick={onAgenda} className={quiet + ' !px-1 !text-xs !text-emerald-800'}>
                  <CalendarCheck2 size={15} aria-hidden />Configurar reservas en Agenda
                </button>
              </> : <p>El equipo revisa las solicitudes en Chats. Para confirmar reservas automáticamente,
                configura una actividad o reserva con fecha de participación obligatoria.</p>}
            </>
          ) : (
            <p>
              Configura qué datos puede solicitar el agente y para qué. Te propondremos instrucciones que podrás revisar
              antes de guardar.
            </p>
          )}
          {!!rows.length && (
            <div className="flex flex-wrap gap-1">
              {rows.map((row) => (
                <span className="rounded-full border border-slate-200 bg-white px-2 py-0.5 text-[11px]" key={row}>
                  {row}
                </span>
              ))}
            </div>
          )}
        </div>
      )}
      {review && (
        <label className="flex min-h-11 items-center gap-2 border-t border-slate-200/70 py-1.5 text-xs font-semibold leading-5 text-slate-800">
          <input
            type="checkbox"
            className="h-4 w-4 shrink-0 accent-emerald-700"
            checked={accepted}
            onChange={(event) => onAccept(event.target.checked)}
          />
          He revisado los datos y coinciden con mis instrucciones
        </label>
      )}
    </section>
  )
}
