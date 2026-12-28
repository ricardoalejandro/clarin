import { Loader2, X } from 'lucide-react'
import { ContactReference } from '@/components/contact-review/ContactReference'
import type { ContactListFilters } from './contactListFilters'
import type { ContactSearch } from './contactSearch'

interface FilterProps {
  filters: ContactListFilters
  lineName?: string
  onRemove: (filter: 'chatLineId' | NonNullable<ContactSearch['absence']>) => void
  onLiteral?: () => void
}

export function ContactSearchFilters({ filters, lineName, onRemove, onLiteral }: FilterProps) {
  const active = [
    { key: 'missingName', value: filters.missingName, label: 'Sin nombre' },
    { key: 'missingPhone', value: filters.missingPhone, label: 'Sin teléfono' },
    { key: 'chatLineId', value: filters.chatLineId, label: lineName ? 'Línea de chat · ' + lineName : 'Línea de chat' },
  ] as const
  if (!active.some(item => item.value)) return null
  return <div className="mb-2 flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs">
    {active.filter(item => item.value).map(({ key, label }) => <button key={key} type="button" aria-label={'Quitar filtro ' + label}
      className="inline-flex min-h-8 max-w-full items-center gap-2 rounded-full border border-emerald-200 bg-emerald-50 px-3 font-medium text-emerald-900 hover:bg-emerald-100 [@media(pointer:coarse)]:min-h-11"
      onClick={() => onRemove(key)}>
      <span className="truncate">{label}</span><X aria-hidden className="h-3.5 w-3.5 shrink-0" />
    </button>)}
    {onLiteral && <button type="button" className="min-h-9 font-medium text-emerald-800 underline underline-offset-2 [@media(pointer:coarse)]:min-h-11" onClick={onLiteral}>Buscar como texto</button>}
  </div>
}

export function EmptyContactSearch({ filtered, searching, onClear }: { filtered: boolean; searching: boolean; onClear: () => void }) {
  if (!filtered && !searching) return <>
    <p className="font-medium">No hay contactos</p>
    <p className="mt-1 text-xs leading-relaxed">Los contactos se sincronizan automáticamente desde tus dispositivos WhatsApp.</p>
  </>
  return <div role="status">
    <p className="font-medium">Sin coincidencias directas</p>
    {filtered
      ? <button type="button" onClick={onClear} className="mt-1 min-h-11 text-sm font-semibold text-emerald-800 hover:underline">Limpiar filtros y volver a buscar</button>
      : <p className="mt-1 text-sm">Comprueba los datos de búsqueda y la cuenta activa.</p>}
  </div>
}

export function ContactMatch({ reasons }: { reasons?: { kind: string; label: string }[] }) {
  const label = reasons?.[0]?.label
  if (!label) return null
  return <p className="mt-0.5 break-words text-xs font-medium text-emerald-800"><span className="sr-only">Coincidencia por </span>{label}</p>
}

interface RelatedProps<T> {
  contacts: T[]
  total: number
  prefixLengths: Map<string, number>
  selected: Set<string>
  disabled: boolean
  hasMore: boolean
  loading: boolean
  error: string
  onMore: () => void
  onReload: () => void
  title: (contact: T) => string
  coordinates: (contact: T) => string
  onDetail: (contact: T) => void
  onCompare: (id: string) => void
}

export function RelatedContactResults<T extends { id: string }>({
  contacts, total, prefixLengths, selected, disabled, hasMore, loading, error, onMore, onReload, title, coordinates, onDetail, onCompare,
}: RelatedProps<T>) {
  if (!contacts.length) return null
  return <section aria-labelledby="contact-related-title" className="mx-1 my-3 rounded-xl border border-slate-200 bg-white sm:mx-3">
    <div className="rounded-t-xl bg-slate-50 px-3 py-3 sm:px-4">
      <h2 id="contact-related-title" className="text-sm font-semibold text-slate-900">Posibles fichas relacionadas <span className="font-normal text-slate-600">({total})</span></h2>
      <p className="mt-0.5 text-xs leading-5 text-slate-600">WhatsApp relacionó {total === 1 ? 'este perfil' : 'estos perfiles'} con el número buscado. Estas fichas se pueden comparar y quedan fuera de las acciones masivas.</p>
    </div>
    <ul className="divide-y divide-slate-100">
      {contacts.map(contact => <li key={contact.id} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-t border-slate-100 px-3 py-2.5 sm:px-4">
        <div className="min-w-0 flex-1 basis-48">
          <h3 className="break-words text-sm font-semibold text-slate-900">{title(contact)}</h3>
          <p className="text-xs text-slate-600 [overflow-wrap:anywhere]">{coordinates(contact)}</p>
          <ContactReference id={contact.id} prefixLength={prefixLengths.get(contact.id)} compact />
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <button type="button" onClick={() => onDetail(contact)} className="min-h-11 rounded-xl px-2 text-xs font-semibold text-slate-700 hover:bg-slate-100">Ver detalle</button>
          <button type="button" disabled={disabled} aria-pressed={selected.has(contact.id)} onClick={() => onCompare(contact.id)}
            className="min-h-11 rounded-xl border border-emerald-200 px-3 text-xs font-semibold text-emerald-800 hover:bg-emerald-50 disabled:opacity-50 aria-pressed:bg-emerald-100">
            {selected.has(contact.id) ? 'Quitar de comparación' : 'Añadir a comparación'}
          </button>
        </div>
      </li>)}
    </ul>
    {error ? <div className="px-3 text-sm text-red-800" role="alert">{error} <button type="button" className="min-h-11 font-medium underline" onClick={onReload}>Recargar</button></div>
      : hasMore && <button type="button" onClick={onMore} disabled={loading} className="flex min-h-11 w-full items-center justify-center gap-1 text-sm font-semibold text-emerald-800 disabled:opacity-60">
        {loading && <Loader2 aria-hidden className="h-4 w-4 animate-spin" />}Ver más relacionadas
      </button>}
  </section>
}
