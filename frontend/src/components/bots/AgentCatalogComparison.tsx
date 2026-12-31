import { ChevronDown, Leaf } from 'lucide-react'
import { RequestFields } from './AgentTransferSections'
import { effectiveRequestPolicy, type Profile } from './botStudio'
import type { Official } from './agentTransfer'
import { purposes } from './designProfile'

const topics: Record<string, string> = {
  actividad: 'Información de actividades', interes: 'Interés en participar', requeridos: 'Datos obligatorios',
  opcionales: 'Datos opcionales', acompanantes: 'Acompañantes', revision: 'Revisión del equipo',
  cambios: 'Correcciones', equipo: 'Pase a una persona',
}

// Only catalog copies have stable source IDs. An imported file can be
// compared by exact content but never acquires the official provenance.
export function AgentCatalogComparison({ item, source, profile }: {
  item: Official; source: Record<string, string>; profile: Profile
}) {
  const remaining = new Map((profile.instructions || []).map(row => [row.id, row]))
  const reserved = new Set(Object.values(source))
  const rows = item.editable_instructions.map((original, index) => {
    const local = remaining.get(source[original.key]) || Array.from(remaining.values()).find(row =>
      !reserved.has(row.id) && row.text === original.text)
    if (local) remaining.delete(local.id)
    const same = local?.text === original.text && !!local?.disabled === !!original.disabled
    return { key: original.key, title: topics[original.key] || 'Instrucción ' + (index + 1), local, original, same }
  })
  const same = rows.filter(r => r.same).length
  const active = effectiveRequestPolicy(profile)
  const version = profile.voice?.split('@')[1]
  return <>
    <div className="space-y-2 rounded-2xl border border-emerald-100 bg-emerald-50/50 p-4 text-[13px] leading-5 text-emerald-950">
      <div className="flex items-center gap-2 font-semibold"><Leaf size={16} />Base de voz de Nueva Acrópolis</div>
      <p>{version === item.version ? 'Misma voz · ' + version : 'Tu voz · ' + version + ' · Catálogo · ' + item.version}</p>
      <p className="text-xs leading-5 text-slate-700">Esta vista compara la copia guardada. No restaura instrucciones ni cambia lo que responde tu agente.</p>
    </div>
    <details className="group rounded-xl border border-slate-200">
      <summary className="flex min-h-12 cursor-pointer list-none items-center justify-between gap-2 px-3 text-[13px] font-semibold text-slate-900">
        Datos que se solicitan
        <ChevronDown size={15} className="shrink-0 text-slate-500 group-open:rotate-180" />
      </summary>
      <div className="grid gap-3 p-3 pt-0 text-xs leading-5 text-slate-700 sm:grid-cols-2">
        <div><b className="block pb-1 font-semibold">Tu copia{active && ' · ' + purposes[active.purpose]}</b>
          {active ? <RequestFields policy={active} /> : <p>La recogida de solicitudes está desactivada.</p>}</div>
        <div><b className="block pb-1 font-semibold">Plantilla · {purposes[item.proposed_request_policy.purpose]}</b>
          <RequestFields policy={item.proposed_request_policy} /></div>
      </div>
    </details>
    <h4 className="text-[13px] font-semibold text-slate-800">Instrucciones coincidentes · {same} de {rows.length}</h4>
    <div className="divide-y divide-slate-100 overflow-hidden rounded-2xl border border-slate-200">
      {rows.map(({ key, title, original, local, same }) =>
        <details key={key} className="group">
          <summary className="flex min-h-12 cursor-pointer list-none items-center gap-2 px-3 py-2 hover:bg-slate-50">
            <span className="min-w-0 flex-1 text-[13px] font-semibold text-slate-900">{title}</span>
            <span className={'text-xs font-medium ' + (same ? 'text-slate-500' : 'text-emerald-800')}>
              {same ? 'Igual' : !local ? 'Solo plantilla' : local.disabled ? 'En pausa' : 'Personalizada'}
            </span>
            <ChevronDown size={15} className="shrink-0 text-slate-500 group-open:rotate-180" />
          </summary>
          <div className={'grid gap-3 px-3 pb-3 text-xs leading-5 text-slate-700 [overflow-wrap:anywhere]' + (local && !same ? ' sm:grid-cols-2' : '')}>
            {local && !same && <div className="rounded-xl bg-emerald-50/60 p-3"><b className="block font-semibold">Tu copia</b>{local.text}</div>}
            <div className="rounded-xl bg-slate-50 p-3">{!same && <b className="block font-semibold">Plantilla</b>}{original.text}</div>
          </div>
        </details>)}
    </div>
    {remaining.size > 0 && <details className="group rounded-xl border border-slate-200">
      <summary className="flex min-h-12 cursor-pointer list-none items-center justify-between gap-2 px-3 text-[13px] font-semibold text-slate-900">
        Solo en tu copia · {remaining.size}
        <ChevronDown size={15} className="shrink-0 text-slate-500 group-open:rotate-180" />
      </summary>
      <ul className="divide-y divide-slate-100 px-3 text-xs leading-5 text-slate-700 [overflow-wrap:anywhere]">
        {Array.from(remaining.values()).map(row => <li key={row.id} className="py-2">{row.disabled && <b>En pausa · </b>}{row.text}</li>)}
      </ul>
    </details>}
  </>
}
