import { ExternalLink, FileSearch } from 'lucide-react'
import { ContactReference, contactPrefixLengths, shortReference } from './ContactReference'

export type Member = { id: string; number: number; length: number }
export type Inspect = (current: Member, members: Member[], trigger: HTMLButtonElement) => void

// The server puts the principal first, so retain the operator's original sequence, even after removal.
export function reviewMembers(order: string[], lengths = contactPrefixLengths(order)) {
  return order.map((id, index) => ({ id, number: index + 1, length: lengths.get(id) ?? 8 }))
}

export function referenceLabel(member: Member) {
  return 'la ficha ' + member.number + ' · ' + shortReference(member.id, member.length)
}

const action = 'inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg px-1.5 text-xs font-semibold hover:bg-emerald-100 focus-visible:outline-2 focus-visible:outline-emerald-600 [@media(pointer:coarse)]:min-h-11'

export function ContactLink({ id, label, result }: { id: string; label?: string; result?: boolean }) {
  const title = result ? 'Ver ficha resultante' : 'Abrir en Contactos'
  return <a className={action + ' text-emerald-800'} href={'/dashboard/contacts?contact_id=' + encodeURIComponent(id)}
    target="_blank" rel="noopener noreferrer" aria-label={label ? title + ' · ' + label + ' (otra pestaña)' : title} title="Se abre en otra pestaña">
    {title}<ExternalLink aria-hidden className="h-3.5 w-3.5 shrink-0" />
  </a>
}

export default function ReviewActions({ member, members, inspect, disabled }: {
  member: Member; members: Member[]; inspect: Inspect; disabled?: boolean
}) {
  const label = referenceLabel(member)
  return <div className="mt-auto flex flex-wrap items-center justify-between gap-x-1 border-t border-slate-200/75 px-2.5 py-1">
    <ContactReference id={member.id} prefixLength={member.length} label={'la ficha ' + member.number} />
    <div className="flex min-w-0 flex-1 basis-[15rem] flex-wrap items-center justify-between">
      <button type="button" disabled={disabled} aria-label={'Ver detalle de ' + label}
        onClick={e => inspect(member, members, e.currentTarget)} className={action + ' text-emerald-800 disabled:opacity-50'}>
        <FileSearch aria-hidden className="h-4 w-4" />Ver detalle
      </button>
      <ContactLink id={member.id} label={label} />
    </div>
  </div>
}
