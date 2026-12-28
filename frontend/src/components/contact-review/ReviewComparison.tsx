import { Check, CircleAlert, GitMerge, Link2, Tag, UserRound, X } from 'lucide-react'
import { contactHint, contactName, editable, type Preview, type ReviewContact, type ReviewDraft, type ReviewField } from './contactReview'
import ReviewActions, { referenceLabel, type Inspect, type Member } from './ReviewActions'
import { Conversations, IdentityEvidence } from './ReviewEvidence'

type Props = {
  members: Member[]
  inspect: Inspect
  preview: Preview
  draft: ReviewDraft
  change: (draft: ReviewDraft) => void
  keep: (id: string) => void
  remove: (id: string) => void
  split: boolean
  reason?: string
}
const section = 'space-y-3 rounded-2xl border border-slate-200 bg-white p-3 sm:p-4'
const title = 'flex items-center gap-2 text-sm font-semibold text-slate-900'
const grid = 'grid gap-3 [grid-template-columns:repeat(auto-fit,minmax(min(100%,15rem),1fr))]'
const control = 'block min-h-11 w-full min-w-0 rounded-xl border border-slate-300 bg-white px-3 py-2 text-sm font-normal text-slate-900 placeholder:text-slate-400 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-100'
const labels: Record<string, string> = { custom_name: 'Nombre visible', name: 'Nombre de WhatsApp', address: 'Dirección', email: 'Correo electrónico', company: 'Organización', ocupacion: 'Ocupación' }

function ResultField({ field, contacts, numbers, value, update }: { numbers: Map<string, number>; field: ReviewField; contacts: ReviewContact[]; value: string; update: (value: string) => void }) {
  const notes = field.field === 'notes'
  const changed = value !== (field.final_value ?? '')
  const source = numbers.get(field.source_id ?? '')
  const label = labels[field.field] || field.label
  const maxLength = field.field === 'dni' ? 50 : field.field === 'short_name' ? 100 : field.field === 'address' || notes ? 50000 : 255
  return <div className={`min-w-0 space-y-1.5 ${notes ? 'col-span-full' : ''}`}>
    <label className="block space-y-1 text-xs font-semibold text-slate-700">
      <span>{label}</span>
      {notes ? <textarea className={control} rows={4} maxLength={maxLength} value={value} onChange={e => update(e.target.value)} /> :
        <input className={control} type="text" maxLength={maxLength} value={value} placeholder={field.field === 'custom_name' ? 'Usar nombre de la ficha' : 'Sin datos'} onChange={e => update(e.target.value)} />}
    </label>
    {changed && <button type="button" className="text-left text-xs font-medium text-emerald-800 hover:underline" onClick={() => update(field.final_value ?? '')}>{!value.trim() ? 'Se vaciará este campo · ' : ''}Restaurar propuesta</button>}
    {!changed && !field.conflict && source && <p className="text-[11px] text-slate-500">Ficha {source}</p>}
    {field.conflict && <div className="flex flex-wrap gap-1">
      {!notes && field.candidates?.map(option => {
        const owner = contacts.find(c => String(c[field.field as keyof ReviewContact] || '').trim() === option)
        return <button type="button" key={option} className="min-h-8 max-w-full rounded-lg border border-slate-200 px-2 text-left text-xs text-slate-600 hover:border-emerald-400 aria-pressed:border-emerald-300 aria-pressed:bg-emerald-50 aria-pressed:text-emerald-900 [@media(pointer:coarse)]:min-h-11" aria-pressed={value === option} onClick={() => update(option)}>
          {owner && <span className="font-medium">Ficha {numbers.get(owner.id)} · </span>}{option}
        </button>
      })}
      {notes && <span className="text-xs text-slate-600">La propuesta incluye las notas distintas de las fichas.</span>}
    </div>}
  </div>
}

export default function ReviewComparison({ preview, draft, change, keep, remove, split, reason, members, inspect }: Props) {
  const fields = preview.fields.filter(f => editable.has(f.field) && f.field !== 'phone')
  const phone = draft.edits.phone ?? preview.fields.find(f => f.field === 'phone')?.final_value
  const edit = (key: string, value: string) => change({ ...draft, edits: { ...draft.edits, [key]: value } })
  const counts = preview.counts
  const relations: [number, string][] = counts ? [[counts.leads, 'Oportunidades'], [counts.tasks, 'Tareas'], [counts.interactions, 'Interacciones'], [counts.events, 'Eventos'], [counts.programs, 'Programas'], [counts.campaign_recipients, 'Participaciones en campañas'], [counts.custom_fields, 'Campos personalizados']] : []
  const numbers = new Map(members.map(member => [member.id, member.number]))
  const byId = new Map(preview.contacts.map(contact => [contact.id, contact]))
  const lines = new Map<string, string[]>()
  for (const conversation of preview.conversations) {
    if (!conversation.line) continue
    for (const id of new Set(conversation.origins?.map(origin => origin.contact_id))) {
      const names = lines.get(id) ?? []
      names.push(conversation.line)
      lines.set(id, names)
    }
  }
  return <div className="mx-auto max-w-5xl space-y-3 text-sm text-slate-700 [overflow-wrap:anywhere]">
    <section className={section}>
      <h3 className={title}><UserRound className="h-4 w-4 text-slate-500" />{split ? 'Una ficha con varios historiales' : 'Ficha principal'}</h3>
      {reason && !preview.identity_evidence && <p className="text-xs text-slate-600">{reason}</p>}
      {!split && <p className="text-xs text-slate-600">Elige la ficha que se conservará. Al cambiarla, se recalculará la propuesta.</p>}
      <div className={grid}>
        {members.map(member => {
          const contact = byId.get(member.id)!
          const chosen = !split && contact.id === preview.keep_id
          return <div key={contact.id} className={`flex min-w-0 flex-col rounded-xl border ${chosen ? 'border-emerald-400 bg-emerald-50/60' : 'border-slate-200'}`}>
            <div className="flex flex-1 items-center">
              <label className={`flex min-w-0 flex-1 items-center gap-2 p-3 ${split ? '' : 'cursor-pointer'}`}>
                {!split && <input type="radio" name="contact-review-keep" aria-label={'Conservar ' + contactName(contact)} aria-description={referenceLabel(member)} checked={chosen} onChange={() => keep(contact.id)} className="h-4 w-4 shrink-0 accent-emerald-600" />}
                <span className="min-w-0">
                  <span className="block text-xs font-semibold text-slate-600">Ficha {member.number}{chosen && ' · Principal'}</span>
                  <span className="block font-semibold text-slate-900">{contactName(contact)}</span>
                  <span className="text-xs text-slate-600">{contactHint(contact)}{contact.email && contact.email !== contactName(contact) ? ' · ' + contact.email : ''}</span>
                  {lines.has(contact.id) && <span className="block text-xs text-slate-600">WhatsApp · {lines.get(contact.id)?.join(' · ')}</span>}
                </span>
              </label>
              {preview.contacts.length > 2 && <button type="button" aria-label={'Retirar ' + contactName(contact) + ' de la comparación'} aria-description={referenceLabel(member)} onClick={() => remove(contact.id)} className="grid h-11 w-11 shrink-0 place-items-center rounded-lg text-slate-500 hover:bg-slate-100"><X className="h-4 w-4" /></button>}
            </div>
            <ReviewActions member={member} members={members} inspect={inspect} />
          </div>
        })}
      </div>
      <IdentityEvidence preview={preview} members={members} numbers={numbers} />
    </section>
    {preview.conflict && <div role="alert" className="flex gap-2 rounded-xl border border-rose-200 bg-rose-50 p-3 text-rose-900"><CircleAlert className="h-4 w-4 shrink-0" /><div><p className="font-semibold">Unificación bloqueada</p>{preview.conflict}</div></div>}
    {!split && preview.warnings.map((message, i) => <p key={i} className="rounded-xl bg-amber-50 px-3 py-2 text-sm text-amber-900">{message}</p>)}

    <Conversations preview={preview} members={members} numbers={numbers} />

    {!split && <>
      <section className={section}>
        <h3 className={title}><GitMerge className="h-4 w-4 text-emerald-700" />Contacto resultante</h3>
        <p className="text-xs text-slate-600">Edita los datos o elige entre los valores de origen. Los cambios se guardarán al confirmar.</p>
        <div className={grid}>
          {fields.map(f => <ResultField key={f.field} field={f} contacts={preview.contacts} numbers={numbers} value={draft.edits[f.field] ?? f.final_value ?? ''} update={value => edit(f.field, value)} />)}
        </div>
        {preview.phones.length > 0 && <fieldset className="space-y-2">
          <legend className="text-xs font-semibold text-slate-700">Teléfono principal</legend>
          <div className="flex flex-wrap gap-2">{preview.phones.map(option => <label key={option} className="inline-flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 text-sm has-[:checked]:border-emerald-400 has-[:checked]:bg-emerald-50">
            <input type="radio" name="review-phone" checked={option === phone} className="accent-emerald-600" onChange={() => edit('phone', option)} />{option}
            {preview.whatsapp_phones?.includes(option) && <span className="text-xs font-medium text-emerald-800">Propuesto por WhatsApp</span>}
          </label>)}</div>
          {preview.phones.length > 1 && <p className="text-xs text-slate-600">Los demás números se conservarán como secundarios.</p>}
        </fieldset>}
        {preview.tags.length > 0 && <fieldset className="space-y-2">
          <legend className="text-xs font-semibold text-slate-700">Etiquetas que se conservarán</legend>
          <div className="flex flex-wrap gap-2">{preview.tags.map(tag => {
            const active = draft.tag_ids.includes(tag.id)
            return <button type="button" aria-pressed={active} key={tag.id} onClick={() => change({ ...draft, tag_ids: active ? draft.tag_ids.filter(id => id !== tag.id) : [...draft.tag_ids, tag.id] })}
              className="inline-flex min-h-10 max-w-full items-center gap-1.5 rounded-full border border-slate-200 px-3 text-xs font-medium aria-pressed:border-emerald-300 aria-pressed:bg-emerald-50 aria-pressed:text-emerald-800">
              {active ? <Check className="h-3.5 w-3.5 shrink-0" /> : <Tag className="h-3.5 w-3.5 shrink-0" />}{tag.name}
            </button>
          })}</div>
        </fieldset>}
      </section>

      {preview.google_ids.length > 0 && <section className={section}>
        <h3 className={title}><Link2 className="h-4 w-4 text-blue-600" />Google Contacts</h3>
        <p className="text-xs text-slate-600">{preview.google_ids.length > 1 ? 'Elige el vínculo que conservará Clarín.' : 'Se conservará el vínculo actual.'} Esta operación no modifica ni combina fichas en Google.</p>
        <div className={grid}>{preview.contacts.map(c => preview.google_ids.includes(c.id) && <label key={c.id} className="flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 has-[:checked]:border-emerald-400 has-[:checked]:bg-emerald-50">
          <input type="radio" name="review-google" checked={draft.google_id === c.id} className="shrink-0 accent-emerald-600" onChange={() => change({ ...draft, google_id: c.id })} />
          <span>Ficha {numbers.get(c.id)} · {contactName(c)}<span className="block text-xs text-slate-600">{contactHint(c)}</span></span>
        </label>)}</div>
      </section>}

      {preview.events.length > 0 && <section className={section}>
        <h3 className={title}>Etapas de eventos</h3>
        <p className="text-xs text-slate-600">Hay inscripciones en etapas distintas. Elige cuál conservar en cada evento.</p>
        {preview.events.map(event => <fieldset key={event.event_id}>
          <legend className="mb-1 font-semibold text-slate-800">{event.name}</legend>
          <div className="flex flex-wrap gap-2">{event.stages.map(stage => <label key={stage.id} className="flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border border-slate-200 px-3 py-2 has-[:checked]:border-emerald-400 has-[:checked]:bg-emerald-50">
            <input type="radio" name={'review-event-' + event.event_id} checked={draft.event_stages[event.event_id] === stage.id} className="shrink-0 accent-emerald-600" onChange={() => change({ ...draft, event_stages: { ...draft.event_stages, [event.event_id]: stage.id } })} />
            {stage.name}
          </label>)}</div>
        </fieldset>)}
      </section>}

      {relations.some(([count]) => count > 0) && <section className={section}>
        <h3 className={title}>Registros vinculados visibles</h3>
        <dl className="flex flex-wrap gap-2">
          {relations.filter(([count]) => count > 0).map(([count, name]) => <div key={name} className="inline-flex items-center gap-2 rounded-lg bg-slate-100 px-2.5 py-1.5 text-xs"><dt>{name}</dt><dd className="font-bold tabular-nums">{count}</dd></div>)}
        </dl>
        {preview.leads.length > 0 && <details>
          <summary className="cursor-pointer text-sm font-semibold text-slate-700">Ver oportunidades independientes</summary>
          <ul className="mt-2 divide-y divide-slate-100">{preview.leads.map(lead => <li key={lead.id} className="flex flex-wrap justify-between gap-1 py-2 text-xs">
            <span>{numbers.has(lead.contact_id) && 'Ficha ' + numbers.get(lead.contact_id) + ' · '}{lead.name || 'Oportunidad'}{lead.is_archived && ' · Archivada'}</span>
            <span className="text-slate-600">{lead.pipeline_name} · {lead.stage_name || 'Sin etapa'}</span>
          </li>)}</ul>
        </details>}
      </section>}
    </>}
  </div>
}
