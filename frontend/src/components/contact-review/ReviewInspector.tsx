import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, ChevronLeft, ChevronRight, Loader2, UserRound } from 'lucide-react'
import { api } from '@/lib/api'
import { getAuthScope } from '@/lib/authScope'
import { whatsappUsername } from '@/lib/whatsappUsername'
import { ContactReference, shortReference } from './ContactReference'
import { ContactLink, referenceLabel, type Member } from './ReviewActions'
import { contactName, type IdentityEvidence, type ReviewContact } from './contactReview'

type DetailSection = {
  key: string; title: string; total: number
  items: { id: string; label: string; hint?: string }[]
}
type Detail = {
  contact: ReviewContact & {
    dni?: string; address?: string; distrito?: string; company?: string; ocupacion?: string
    age?: number | null; birth_date?: string; source?: string; created_at?: string; updated_at?: string
    do_not_contact?: boolean; google_sync?: boolean; notes?: string
  }
  phones?: string[]
  tags?: { name: string; color: string }[]
  fields?: { name: string; value: string }[]
  sections?: DetailSection[]
}
type Props = {
  current: Member
  members: Member[]
  comparing: boolean
  links?: IdentityEvidence[]
  stale: string
  close: () => void
  select: (next: Member) => void
}

const action = 'inline-flex min-h-11 min-w-11 items-center justify-center gap-1.5 rounded-lg px-2 text-sm font-semibold text-emerald-800 hover:bg-emerald-50 disabled:opacity-40 focus-visible:outline-2 focus-visible:outline-emerald-600'
const panel = 'rounded-2xl border border-slate-200 bg-white p-4'
const heading = 'text-sm font-semibold text-slate-900'
const unavailable = 'La ficha no está disponible o ya no tienes acceso.'
const failed = 'No se pudo consultar la ficha.'
const endpoint = (id: string) => '/api/contacts/' + encodeURIComponent(id) + '/review-detail'

function dateLabel(value?: string, dateOnly = false) {
  if (!value) return
  const date = new Date(dateOnly ? value.slice(0, 10) + 'T00:00:00' : value)
  return Number.isNaN(date.getTime()) ? undefined : date.toLocaleString('es', { dateStyle: 'medium', timeStyle: dateOnly ? undefined : 'short' })
}

function Properties({ title, rows }: { title: string; rows: [string, string | null | undefined][] }) {
  const values = rows.filter(([, value]) => value?.trim())
  if (!values.length) return null
  return <section className={panel}>
    <h4 className={heading}>{title}</h4>
    <dl className="mt-3 grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,12rem),1fr))]">
      {values.map(([label, value], i) => <div key={i} className="min-w-0">
        <dt className="text-xs text-slate-600">{label}</dt>
        <dd className="whitespace-pre-wrap text-slate-900">{value}</dd>
      </div>)}
    </dl>
  </section>
}

function Relation({ id, section, onUnavailable }: { id: string; section: DetailSection; onUnavailable: () => void }) {
  const [items, setItems] = useState(section.items ?? [])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const pending = useRef<AbortController | null>(null)
  useEffect(() => () => { pending.current?.abort(); pending.current = null }, [])

  async function more() {
    if (pending.current) return
    const scope = getAuthScope()
    const controller = new AbortController()
    pending.current = controller
    setLoading(true)
    setError(false)
    const timeout = window.setTimeout(() => controller.abort(), 30_000)
    try {
      const params = new URLSearchParams({ section: section.key, offset: String(items.length) })
      const result = await api<{ detail: Detail }>(endpoint(id) + '?' + params, { signal: controller.signal, cache: 'no-store' })
      if (pending.current !== controller || scope !== getAuthScope()) return
      const detail = result.data?.detail
      const next = detail?.sections?.find(s => s.key === section.key)
      if ([401, 403, 404].includes(result.status ?? 0) || (result.success && !next)) {
        onUnavailable()
        return
      }
      const prior = new Set(items.map(item => item.id))
      if (controller.signal.aborted || !result.success || detail?.contact?.id !== id || !next?.items?.length ||
          next.total !== section.total || next.items.some(item => prior.has(item.id))) {
        setError(true)
        return
      }
      setItems([...items, ...next.items])
    } catch {
      if (pending.current === controller) setError(true)
    } finally {
      clearTimeout(timeout)
      if (pending.current === controller) {
        pending.current = null
        setLoading(false)
      }
    }
  }

  return <details className="group border-b border-slate-100 last:border-0">
    <summary className="flex min-h-12 cursor-pointer list-none items-center gap-2 text-sm font-semibold text-slate-800">
      <ChevronRight aria-hidden className="h-4 w-4 shrink-0 text-slate-500 group-open:rotate-90" />
      {section.title}<span className="ml-auto rounded-full bg-slate-100 px-2 py-0.5 text-xs tabular-nums text-slate-700">{section.total}</span>
    </summary>
    <ul className="divide-y divide-slate-100 pl-6">{items.map(item => <li key={item.id} className="py-2">
      <p className="whitespace-pre-wrap">{item.label}</p>
      {item.hint && <p className="text-xs text-slate-600">{item.hint}</p>}
    </li>)}</ul>
    {!section.total && <p className="pb-3 pl-6 text-xs text-slate-600">Sin registros</p>}
    {error && <p role="alert" className="text-xs text-rose-800">No se pudo cargar la siguiente página. Si hubo cambios, vuelve a abrir el detalle.</p>}
    {items.length < section.total && <button type="button" className={action} disabled={loading} onClick={more}>
      {loading ? 'Cargando…' : error ? 'Reintentar' : 'Ver más'} · {section.title} ({items.length} de {section.total})
    </button>}
  </details>
}

function Profile({ current: member, links, members, select }: Pick<Props, 'current' | 'links' | 'members' | 'select'>) {
  const [data, setData] = useState<Detail>()
  const [error, setError] = useState('')
  const [attempt, retry] = useState(0)
  const { id } = member
  useEffect(() => {
    const scope = getAuthScope()
    const controller = new AbortController()
    const timeout = window.setTimeout(() => {
      controller.abort()
      setError('La consulta tardó demasiado.')
    }, 30_000)
    void api<{ detail: Detail }>(endpoint(id), { signal: controller.signal, cache: 'no-store' }).then(result => {
      if (controller.signal.aborted || getAuthScope() !== scope) return
      const detail = result.data?.detail
      if (!result.success || detail?.contact?.id !== id || detail.contact.is_group) {
        setError([401, 403, 404].includes(result.status ?? 0) ? unavailable : failed)
      } else setData(detail)
    }).catch(() => { if (!controller.signal.aborted) setError(failed) }).finally(() => clearTimeout(timeout))
    return () => { controller.abort(); clearTimeout(timeout) }
  }, [id, attempt])

  const contact = data?.contact
  const observed = whatsappUsername({ observed_whatsapp_username: contact?.observed_whatsapp_username })
  const saved = whatsappUsername({ whatsapp_username: contact?.whatsapp_username })
  const label = referenceLabel(member)
  const related = links?.filter(item => item.kind === 'whatsapp_pair_current' && item.contact_ids.length === 2 && item.contact_ids.includes(id))
  return <div className="min-h-0 flex-1 overflow-y-auto bg-slate-50/75 p-3 text-sm text-slate-800 [overflow-wrap:anywhere] sm:p-5">
    <div className="mx-auto max-w-4xl space-y-3">
      <section className={panel}>
        <p className="text-xs font-semibold text-emerald-800">Ficha {member.number} · {shortReference(id, member.length)} · Solo lectura</p>
        {contact && <h3 className="mt-1 flex items-center gap-2 text-lg font-semibold text-slate-900">
          <UserRound aria-hidden className="h-5 w-5 shrink-0 text-slate-500" />{contactName(contact)}
        </h3>}
        <div className="flex flex-wrap items-center justify-between gap-x-2">
          <ContactReference id={id} full prefixLength={member.length} label={'la ficha ' + member.number} />
          <ContactLink id={id} label={label} />
        </div>
        {contact && <div className="mt-2 flex flex-wrap gap-2 text-xs">
          {contact.do_not_contact && <span className="rounded-lg bg-rose-50 px-2 py-1 font-semibold text-rose-800">No contactar</span>}
          {typeof contact.google_sync === 'boolean' && <span className="rounded-lg bg-slate-100 px-2 py-1">Sincronización con Google {contact.google_sync ? 'activa' : 'inactiva'}</span>}
          {data.tags?.map((tag, i) => <span key={i} className="inline-flex max-w-full items-center gap-1.5 rounded-lg bg-slate-100 px-2 py-1">
            <span className="h-2 w-2 shrink-0 rounded-full bg-slate-400" style={{ backgroundColor: tag.color }} />{tag.name}
          </span>)}
        </div>}
      </section>
      {error ? <p role="alert" className="rounded-xl bg-rose-50 px-3 text-rose-900">{error} <button className={action} type="button"
        onClick={() => { setError(''); retry(n => n + 1) }}>Reintentar</button></p> :
        !contact ? <p role="status" className="flex items-center justify-center gap-2 py-8"><Loader2 className="h-4 w-4 motion-safe:animate-spin" />Consultando ficha {member.number}…</p> :
        <>
          <Properties title="Datos de esta ficha" rows={[
            ['Teléfono principal', contact.phone || (Array.isArray(data.phones) && !data.phones.length ? 'Sin teléfono registrado' : 'Sin teléfono principal')],
            ['Teléfonos adicionales', data.phones?.join(' · ')], ['Usuario guardado', saved], ['Usuario observado en WhatsApp', observed],
            ['Correo electrónico', contact.email], ['Nombre visible', contact.custom_name], ['Nombre', contact.name],
            ['Apellidos', contact.last_name], ['Nombre corto', contact.short_name], ['Nombre de perfil', contact.push_name],
          ]} />
          {!!related?.length && <section className={panel}>
            <h4 className={heading}>Vínculos verificados por WhatsApp</h4>
            <p className="mt-1 text-xs text-slate-600">Los datos de las otras fichas se mantienen separados hasta confirmar.</p>
            {related.map(item => {
              const other = members.find(candidate => candidate.id !== id && item.contact_ids.includes(candidate.id))
              return other && <div key={other.id} className="flex flex-wrap items-center gap-x-2">
                <button type="button" className={action} onClick={() => select(other)}>Ver {referenceLabel(other)}</button>
                {!!item.verified_lines?.length && <span className="text-xs text-slate-600">{item.verified_lines.join(' · ')}</span>}
              </div>
            })}
          </section>}
          {!!data.sections?.length && <section className={panel + ' !py-1'}>
            <h4 className="sr-only">Registros vinculados</h4>
            {data.sections.map(section => <Relation key={section.key} section={section} id={id} onUnavailable={() => { setData(undefined); setError(unavailable) }} />)}
          </section>}
          <Properties title="Perfil" rows={[
            ['Organización', contact.company], ['DNI', contact.dni], ['Dirección', contact.address], ['Distrito', contact.distrito],
            ['Ocupación', contact.ocupacion], ['Cumpleaños', dateLabel(contact.birth_date, true)], ['Edad', contact.age?.toString()],
          ]} />
          <Properties title="Campos personalizados" rows={(data.fields ?? []).map(field => [field.name, field.value])} />
          <Properties title="Procedencia" rows={[['Fuente', contact.source], ['Creación', dateLabel(contact.created_at)], ['Actualización', dateLabel(contact.updated_at)]]} />
          {contact.notes?.trim() && <section className={panel}><h4 className={heading}>Notas</h4><p className="mt-2 whitespace-pre-wrap">{contact.notes}</p></section>}
        </>}
    </div>
  </div>
}

export default function ReviewInspector({ current, members, comparing, stale, close, select, links }: Props) {
  const back = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    const focused = document.activeElement
    if (!back.current?.parentElement?.contains(focused) || focused?.matches(':disabled')) back.current?.focus({ preventScroll: true })
  }, [current.id])
  const index = members.findIndex(member => member.id === current.id)
  return <>
    <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 border-b border-slate-200 px-2">
      <button ref={back} type="button" className={action} onClick={close}>
        <ArrowLeft aria-hidden className="h-4 w-4" />{comparing ? 'Volver a la comparación' : 'Volver a sugerencias'}
      </button>
      {members.length > 1 && <div className="ml-auto flex items-center gap-1">
        <button type="button" aria-label="Ficha anterior" disabled={!index} className={action} onClick={() => select(members[index - 1])}><ChevronLeft className="h-4 w-4" /></button>
        <span className="text-xs font-semibold tabular-nums text-slate-700" aria-live="polite">Ficha {current.number}</span>
        <button type="button" aria-label="Ficha siguiente" disabled={index === members.length - 1} className={action} onClick={() => select(members[index + 1])}><ChevronRight className="h-4 w-4" /></button>
      </div>}
    </div>
    {stale && <p role="alert" className="bg-amber-50 px-3 py-2 text-xs text-amber-900">{stale}</p>}
    <Profile key={current.id} current={current} members={members} links={stale ? undefined : links} select={select} />
  </>
}
