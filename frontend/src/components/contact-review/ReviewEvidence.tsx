import { ChevronRight, GitMerge, MessageSquare } from 'lucide-react'
import type { Preview } from './contactReview'
import type { Member } from './ReviewActions'

type Props = { preview: Preview; members: Member[]; numbers: Map<string, number> }

const confidence = { high: 'Confianza alta', medium: 'Confianza media', low: 'Confianza baja', conflict: 'Conflicto', none: 'Sin coincidencia comprobada' }

export function IdentityEvidence({ preview, members, numbers }: Props) {
  if (members.length < 2) return null
  const evidence = preview.identity_evidence
  const totalPairs = members.length * (members.length - 1) / 2
  const pairs = evidence?.filter(item => item.contact_ids.length === 2) ?? []
  return <details className="group border-t border-slate-100">
    <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 font-semibold text-emerald-800">
      <ChevronRight aria-hidden className="h-4 w-4 shrink-0 group-open:rotate-90" />¿Por qué aparecen juntas?
    </summary>
    {!evidence ? <p>Información de coincidencias no disponible.</p> : !evidence.length ?
      <p>Selección manual. Clarín no encontró una coincidencia comprobada.</p> :
      <ul className="divide-y divide-slate-100">
        {evidence.map(item => {
          const ids = item.contact_ids.map(id => numbers.get(id)!).sort((a, b) => a - b)
          return <li key={item.contact_ids.join(':')} className="space-y-1 py-2">
            <div className="flex flex-wrap items-center gap-2">
              <span className="font-semibold text-slate-900">{ids.map(n => 'Ficha ' + n).join(' y ')}</span>
              <span className={'rounded-full px-2 py-0.5 text-xs font-semibold ' + (item.confidence === 'conflict' ? 'bg-rose-50 text-rose-800' : item.confidence === 'high' ? 'bg-emerald-50 text-emerald-800' : 'bg-slate-100 text-slate-700')}>{confidence[item.confidence]}</span>
            </div>
            {item.reason && <p>{item.reason}</p>}
            {preview.chats_visible !== false && item.kind === 'whatsapp_pair_current' && !!item.verified_lines?.length &&
              <p className="text-xs text-slate-600">Vínculo verificado en {item.verified_lines.join(' · ')}</p>}
          </li>
        })}
      </ul>}
    {evidence && members.length > 2 && pairs.length < totalPairs &&
      <p className="rounded-lg bg-amber-50 p-2 text-xs text-amber-900">Hay parejas sin vínculo comprobado. Revisa cada ficha antes de confirmar.</p>}
  </details>
}

export function Conversations({ preview, members, numbers }: Props) {
  const rows = preview.conversations
  if (!rows.length && !preview.chats_visible) return null
  const owners = new Set(rows.flatMap(row => row.origins?.map(origin => origin.contact_id) ?? []))
  const absent = rows.every(row => row.origins?.length) ? members.filter(member => !owners.has(member.id)) : []
  const grouped = rows.some(c => c.verified && c.sources > 1)
  return <section className="space-y-2 rounded-2xl border border-slate-200 bg-white p-3 sm:p-4">
    <h3 className="flex items-center gap-2 font-semibold text-slate-900">
      <MessageSquare aria-hidden className="h-4 w-4 shrink-0 text-emerald-700" />Conversaciones de WhatsApp
    </h3>
    {!preview.conflict && rows.length > 0 && <p className="text-slate-700">
      {rows.length === 1 ? 'Se conservará una ficha con una conversación.' : 'Se conservará una ficha con ' + rows.length + ' conversaciones independientes.'}
      {grouped ? ' Solo se agruparán historiales verificados del mismo destino y línea. Se conservarán los originales.' : ' Cada conversación seguirá en su línea.'}
    </p>}
    <ul className="divide-y divide-slate-100">
      {rows.map((row, index) => {
        const { line, destination, visible, sources, messages, conflict, verified, origins } = row
        const counts = new Map<string, number>()
        origins?.forEach(origin => counts.set(origin.contact_id, (counts.get(origin.contact_id) ?? 0) + 1))
        const copies = messages - visible
        return <li key={row.root_id ?? index} className="flex flex-wrap items-center justify-between gap-2 py-3">
          <div className="min-w-0 space-y-1">
            <p className="font-semibold text-slate-900">{line || 'Línea de WhatsApp'}</p>
            <p className="text-xs text-slate-600">{destination}</p>
            <div className="flex flex-wrap items-center gap-1 text-xs text-slate-600">
              {counts.size ? <>Origen
                {Array.from(counts, ([id, count]) => <span key={id} className="rounded-md bg-slate-100 px-2 py-1 font-medium text-slate-800">
                  Ficha {numbers.get(id)}{count > 1 && ' · ' + count + ' historiales'}
                </span>)}
              </> : 'Origen no disponible'}
            </div>
          </div>
          <div className="space-y-1 text-xs tabular-nums text-slate-600">
            {conflict ? <p className="font-semibold text-rose-700">Conflicto</p> :
              verified && sources > 1 ? <p className="flex items-center gap-1 font-semibold text-emerald-800"><GitMerge aria-hidden className="h-3 w-3" />{sources} historiales en 1</p> : null}
            <p><strong>{visible} {visible === 1 ? 'mensaje visible' : 'mensajes visibles'}</strong> · {messages} en total</p>
            {copies > 0 && <p>{copies} {copies === 1 ? 'copia oculta' : 'copias ocultas'}</p>}
            {!!row.ambiguous && <p className="text-amber-800">Se conservarán las posibles copias sin verificar.</p>}
          </div>
        </li>
      })}
    </ul>
    {!!absent.length && <p className="text-xs text-slate-600">Sin conversaciones para revisar · {absent.map(member => 'Ficha ' + member.number).join(', ')}</p>}
  </section>
}
