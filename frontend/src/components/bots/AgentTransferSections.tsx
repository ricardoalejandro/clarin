import type { ReactNode } from 'react'
import { BookOpen, CalendarDays, Check, ChevronDown, CircleUserRound, ClipboardList, FileUp, Images, Leaf, ListChecks, MessagesSquare, Speech } from 'lucide-react'
import { button } from './BotFields'
import { effectiveRequestPolicy, type AIRequestPolicy, type Profile } from './botStudio'
import { fieldList, purposes } from './designProfile'
import { changeSection, hasContent, rowsByKind, toggle, type Choice, type Picture, type SectionKey } from './agentTransfer'

export function NewAgentSources({ catalog, onStart }: {
  catalog: boolean; onStart: (mode: 'blank' | 'catalog' | 'import') => void
}) {
  const common = button + ' min-w-0 !shrink !gap-1.5 !px-2.5 !text-xs leading-[17px]'
  return <div className="flex flex-wrap items-stretch gap-1 rounded-2xl bg-slate-100/80 p-1" role="group" aria-label="Cómo crear tu agente">
    <button type="button" aria-pressed="true" onClick={() => onStart('blank')} className={common + ' flex-auto bg-white text-emerald-800 shadow-sm'}>
      <Check size={15} className="shrink-0" />Empezar en blanco
    </button>
    {catalog && <button type="button" onClick={() => onStart('catalog')} className={common + ' flex-auto text-slate-700 hover:bg-white'}>
      <Leaf size={15} className="shrink-0 text-emerald-700" />Importar skill Nueva Acrópolis
    </button>}
    <button type="button" onClick={() => onStart('import')} className={common + ' flex-auto text-slate-700 hover:bg-white'}>
      <FileUp size={15} className="shrink-0" />Importar archivo
    </button>
  </div>
}

const sections = {
  voice: { name: 'Base de voz', icon: Speech },
  personality: { name: 'Personalidad y tono', icon: CircleUserRound },
  instructions: { name: 'Instrucciones de atención', icon: ListChecks },
  requests: { name: 'Reglas de solicitudes', icon: ClipboardList },
  examples: { name: 'Ejemplos ficticios', icon: MessagesSquare },
  knowledge: { name: 'Información verificada', icon: BookOpen },
  agenda: { name: 'Agenda', icon: CalendarDays },
  images: { name: 'Imágenes', icon: Images },
}
function amount(n: number, singular: string, plural: string) {
  return n + ' ' + (n === 1 ? singular : plural)
}
const tones = { friendly: 'Cercano', professional: 'Profesional', concise: 'Directo', inherit: 'Heredado de la voz' }

function summary(k: SectionKey, p: Profile, pictures?: Picture[]) {
  switch (k) {
    case 'voice': return 'Nueva Acrópolis · Estilo y presentación'
    case 'personality': return tones[p.tone] + (p.personality ? ' · Ajustes locales' : '')
    case 'instructions': return amount(rowsByKind(p, false).length, 'fila', 'filas') + ' · Temas y límites'
    case 'requests': return amount(rowsByKind(p, true).length, 'fila vinculada', 'filas vinculadas') + ' · ' + (purposes[p.request_policy?.purpose || ''] || 'Datos permitidos')
    case 'examples': return amount(p.dialogues?.length || 0, 'diálogo', 'diálogos') + (p.examples ? ' y texto anterior' : '')
    case 'knowledge': return p.knowledge ? 'Texto anterior' : amount(p.knowledge_entries?.length || 0, 'entrada', 'entradas')
    case 'agenda': return amount(p.articles?.length || 0, 'ficha', 'fichas') + ' · ' + amount(p.sessions?.length || 0, 'sesión', 'sesiones')
    case 'images': return amount(pictures?.length || p.articles?.filter(a => !!a.image_id).length || 0, 'imagen', 'imágenes') + ' · Solo de las fichas'
  }
}

export function RequestFields({ policy }: { policy: AIRequestPolicy }) {
  return <div className="space-y-1 rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-600">
    <p><b className="font-semibold text-slate-800">Obligatorios</b> · {fieldList(policy.required)}</p>
    <p><b className="font-semibold text-slate-800">Opcionales</b> · {fieldList(policy.optional) || 'Ninguno'}</p>
    {policy.allow_companions && <p>Una solicitud por persona. {policy.shared_when_explicit.length > 0 && <>Solo con permiso pueden compartir {fieldList(policy.shared_when_explicit)}.</>}</p>}
  </div>
}

function RequestPreview({ p }: { p: Profile }) {
  const policy = p.request_policy
  if (!policy?.enabled) return null
  const active = effectiveRequestPolicy(p)
  const partial = active && (active.allow_companions !== policy.allow_companions || active.optional.length !== policy.optional.length)
  return <>
    <RequestFields policy={policy} />
    {(!active || partial) && <p className="rounded-xl bg-amber-50 p-2.5 text-xs leading-5 text-amber-900">
      {!active ? 'La recogida de solicitudes está en pausa.' :
        [active.optional.length !== policy.optional.length && 'Los datos opcionales están en pausa.',
          active.allow_companions !== policy.allow_companions && 'Las solicitudes para acompañantes están en pausa.'].filter(Boolean).join(' ')}
    </p>}
  </>
}

function Detail({ title, disabled, children }: { title?: string; disabled?: boolean; children?: ReactNode }) {
  if (!children) return null
  return <div className="space-y-1 text-xs leading-5 text-slate-700">
    {!!(title || disabled) && <div className="font-semibold text-slate-900">{title}
      {disabled && <span className="ml-1 rounded-md bg-amber-50 px-1.5 py-0.5 text-[11px] font-medium text-amber-900">En pausa</span>}
    </div>}
    <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{children}</p>
  </div>
}

function Contents({ kind, p, pictures }: { kind: SectionKey; p: Profile; pictures?: Picture[] }) {
  switch (kind) {
    case 'voice': return <Detail title="Nueva Acrópolis">Se presenta como asistente virtual y usa un trato cálido y servicial. Esta base por sí sola no recoge datos.{p.voice && '\nVersión ' + p.voice.split('@')[1]}</Detail>
    case 'personality': return <Detail title={tones[p.tone]}>{p.personality || 'Sin ajustes adicionales.'}</Detail>
    case 'instructions': return <>
      <Detail title="Temas">{p.topics}</Detail><Detail title="Límites">{p.boundaries}</Detail>
      {rowsByKind(p, false).map((row, i) => <Detail key={row.id} title={'Instrucción ' + (i + 1)} disabled={row.disabled}>{row.text}</Detail>)}
    </>
    case 'requests': return <>
      <RequestPreview p={p} />
      {rowsByKind(p, true).map((row, i) => <Detail key={row.id} title={'Regla ' + (i + 1)} disabled={row.disabled}>{row.text}</Detail>)}
    </>
    case 'examples': return <>
      <Detail>{p.examples}</Detail>
      {p.dialogues?.map(d => <Detail key={d.id} disabled={d.disabled} title={d.question}>{d.answer}</Detail>)}
    </>
    case 'knowledge': return <>
      <Detail>{p.knowledge}</Detail>
      {p.knowledge_entries?.map(e => <Detail key={e.id} title={e.title} disabled={e.disabled}>{e.text}</Detail>)}
    </>
    case 'agenda': return <>
      {p.articles?.map(a => <Detail key={a.id} title={a.title} disabled={a.disabled}>
        {[a.text, a.from && 'Desde ' + a.from, a.until && 'Hasta ' + a.until, a.image_id && ('Con imagen' + (a.send_when ? ' · ' + a.send_when : ''))].filter(Boolean).join('\n')}
      </Detail>)}
      {p.sessions?.map(s => <Detail key={s.id} title={s.title} disabled={s.disabled}>{[s.starts_at.replace('T', ' '), s.location,
        s.auto_reserve ? 'Reserva automática' : 'Revisión del equipo', s.manual_reminder && 'Recordatorio a cargo del equipo'].filter(Boolean).join(' · ')}</Detail>)}
    </>
    case 'images': return <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
      {pictures?.map((picture, i) => <figure key={i} className="space-y-1">
        {/* Only server-validated JPEG and PNG data, never file-provided URLs. */}
        {/* eslint-disable-next-line @next/next/no-img-element */}
        <img src={picture.src} alt={picture.label} className="aspect-square w-full rounded-xl border border-slate-200 bg-slate-50 object-contain" />
        <figcaption className="truncate text-xs text-slate-600">{picture.label}</figcaption>
      </figure>)}
    </div>
  }
}

export function ReviewSections({ selected, profile, before, replace, pictures, same }: {
  selected: SectionKey[]; profile: Profile; before?: Profile; replace?: SectionKey[]; pictures: Picture[]; same?: boolean
}) {
  return <div className="divide-y divide-slate-100 overflow-hidden rounded-2xl border border-slate-200">
    {selected.map(k => {
      const { name, icon: Icon } = sections[k]
      const equal = k !== 'images' && (same || k === 'voice' && before?.voice === profile.voice)
      const compare = before && !equal && k !== 'images' && (hasContent(before, k) || k === 'personality')
      return <details key={k} className="group">
        <summary className="flex min-h-14 cursor-pointer list-none items-center gap-3 px-3 py-2 hover:bg-slate-50 focus-visible:outline-emerald-700">
          <Icon size={17} className="shrink-0 text-emerald-700" />
          <span className="min-w-0 flex-1">
            <span className="block text-[13px] font-semibold text-slate-900">{name}</span>
            <span className="block text-xs leading-5 text-slate-600">{summary(k, profile, pictures)}</span>
          </span>
          {before && <span className="shrink-0 text-[11px] font-semibold text-emerald-800">{equal ? 'Sin cambios' : replace?.includes(k) ? 'Reemplazar' : compare ? 'Combinar' : 'Añadir'}</span>}
          <ChevronDown size={15} className="shrink-0 text-slate-500 transition-transform group-open:rotate-180 motion-reduce:transition-none" />
        </summary>
        <div className={'grid gap-4 p-3 pt-1 [overflow-wrap:anywhere]' + (compare ? ' sm:grid-cols-2' : '')}>
          {compare && <div className="min-w-0 space-y-3 rounded-xl bg-slate-50 p-3">
            <h4 className="text-xs font-semibold text-slate-600">Actual</h4>
            <Contents kind={k} p={before} />
          </div>}
          <div className={'min-w-0 space-y-3 ' + (compare ? 'rounded-xl bg-emerald-50/60 p-3' : 'px-1')}>
            {compare && <h4 className="text-xs font-semibold text-emerald-800">Después de importar</h4>}
            <Contents kind={k} p={profile} pictures={pictures} />
          </div>
        </div>
      </details>
    })}
  </div>
}

const checkStyle = 'size-4 shrink-0 cursor-pointer accent-emerald-700 focus-visible:outline-emerald-700'
export function TransferOptions({ available, source, choice, change, target, importing, pictures }: {
  available: SectionKey[]; source: Profile; choice: Choice; change: (choice: Choice) => void
  target?: Profile; importing: boolean; pictures?: Picture[]
}) {
  return <div className="divide-y divide-slate-100 rounded-2xl border border-slate-200">
    {available.map(k => {
      const { name, icon: Icon } = sections[k]
      const selected = choice.sections.includes(k)
      const conflict = !!target && hasContent(target, k) && k !== 'images' && !(k === 'voice' && source.voice === target.voice)
      const mergeable = !['voice', 'personality', 'requests'].includes(k)
      return <div key={k} className={'first:rounded-t-2xl last:rounded-b-2xl ' + (selected ? 'bg-emerald-50/45' : 'hover:bg-slate-50')}>
        <label className="flex min-h-14 cursor-pointer items-center gap-3 rounded-xl px-3 py-2 focus-within:ring-2 focus-within:ring-inset focus-within:ring-emerald-500">
          <input type="checkbox" aria-label={name} checked={selected} onChange={() => change(changeSection(choice, k))} className={checkStyle} />
          <Icon size={17} className={'hidden shrink-0 sm:block ' + (selected ? 'text-emerald-700' : 'text-slate-500')} />
          <span className="min-w-0">
            <span className="block text-[13px] font-semibold text-slate-900">{name}</span>
            <span className="block text-xs leading-5 text-slate-600">{summary(k, source, pictures)}</span>
          </span>
        </label>
        {selected && <div className="px-3 sm:pl-10">
          {conflict && <label className="flex min-h-11 cursor-pointer items-center gap-2 pb-1 text-xs leading-5 text-slate-700">
            <input type="checkbox" checked={choice.replace.includes(k)} className={checkStyle}
              onChange={() => change({ ...choice, replace: toggle(choice.replace, k) })} />
            <span><b className="font-semibold">Reemplazar</b> {name.toLowerCase()} del borrador.{mergeable && ' Sin marcar, se añade a lo existente.'}</span>
          </label>}
          {k === 'instructions' && importing && !!rowsByKind(source, false).length && <details className="group">
            <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-xs font-semibold text-emerald-800">
              Elegir filas{choice.skip_rows.length ? ' · ' + choice.skip_rows.length + ' sin importar' : ''}<ChevronDown size={14} className="group-open:rotate-180" />
            </summary>
            <div className="mb-2 divide-y divide-slate-100 rounded-xl bg-white px-3">
              {rowsByKind(source, false).map(row => <label key={row.id} className="flex min-h-11 cursor-pointer items-start gap-2 py-2.5 text-xs leading-5 text-slate-700">
                <input type="checkbox" className={checkStyle + ' mt-0.5'} checked={!choice.skip_rows.includes(row.id)} onChange={() => change({ ...choice, skip_rows: toggle(choice.skip_rows, row.id) })} />
                <span className="min-w-0 [overflow-wrap:anywhere]">{row.disabled && <b>En pausa · </b>}{row.text}</span>
              </label>)}
            </div>
          </details>}
          {k === 'requests' && importing && source.request_policy && <>
            <RequestPreview p={source} />
            <label className="flex min-h-11 cursor-pointer items-center gap-2 py-2 text-xs font-semibold leading-5 text-emerald-900">
              <input type="checkbox" className={checkStyle} checked={choice.accept_policy} onChange={() => change({ ...choice, accept_policy: !choice.accept_policy })} />
              Acepto estas reglas de recogida de datos para el borrador
            </label>
          </>}
        </div>}
      </div>
    })}
  </div>
}
