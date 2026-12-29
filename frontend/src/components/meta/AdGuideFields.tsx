'use client'

import { useId, useState } from 'react'
import { Check, X } from 'lucide-react'
import { getLeaf, guideProblem, setLeaf, splitValues, type Guide, type GuideEntry } from './adGuidance'
import { fieldTitle, fieldType, valueTitle } from './ads'
import { InlineError, Picker } from './Controls'
import { studioField } from './StudioDialog'

type Setter = (value: unknown) => void

function MultiValue({ label, values, choices, limit, set }: {
  label: string; values: unknown[]; choices: unknown[]; limit?: number; set: Setter
}) {
  function toggle(value: unknown) {
    const next = values.includes(value) ? values.filter(item => item !== value) : [...values, value]
    set(next.length ? next : undefined)
  }
  const full = limit != null && values.length >= limit
  const search = choices.length > 10
  return <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1.5">
    {search && <div className="w-full"><Picker title={label} value="" placeholder={'Añadir a ' + label.toLocaleLowerCase('es')}
      options={choices.filter(v => !values.includes(v)).map(v => ({ value: JSON.stringify(v), label: valueTitle(String(v)) }))}
      onChange={raw => toggle(JSON.parse(raw))} disabled={full || choices.length === values.length} /></div>}
    {(search ? values : choices).map((option, index) => {
      const active = values.includes(option)
      return <button type="button" key={index} aria-pressed={active} onClick={() => toggle(option)} disabled={!active && full}
        className={'inline-flex min-h-10 max-w-full items-center gap-1.5 rounded-xl border px-3 py-1 text-left text-[13px] font-medium motion-safe:transition-colors focus-visible:outline-emerald-700 disabled:opacity-45 ' +
          (active ? 'border-emerald-200 bg-emerald-50 text-emerald-900' : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50')}>
        {active && !search && <Check size={14} aria-hidden className="shrink-0" />}
        <span className="[overflow-wrap:anywhere]">{valueTitle(String(option))}</span>
        {search && <X size={14} aria-hidden className="shrink-0" />}
      </button>
    })}
  </div>
}

function ListText({ name, title, values, set }: { name: string; title: string; values: string[]; set: Setter }) {
  const hint = useId()
  const codes = name === 'countries' || name === 'special_ad_category_country'
  const [buffer, setBuffer] = useState('')
  // A resumed draft can have the same id. Respect the external value even
  // when React reuses the field, preserving only current input whitespace.
  const raw = JSON.stringify(splitValues(name, buffer)) === JSON.stringify(values) ? buffer : values.join(codes ? ', ' : '\n')
  function change(v: string) {
    setBuffer(v)
    const parsed = splitValues(name, v)
    set(parsed.length ? parsed : undefined)
  }
  return <>
    {codes ? <input className={studioField} aria-label={title} aria-describedby={hint} placeholder="PE, CO, MX" autoCapitalize="characters"
      value={raw} onChange={e => change(e.target.value)} /> :
      <textarea spellCheck={false} rows={3} className={studioField + ' resize-y'} aria-label={title}
        aria-describedby={hint} value={raw} onChange={e => change(e.target.value)} />}
    <div className="mt-1 text-xs font-normal leading-5 text-slate-500" id={hint}>
      {codes ? 'Códigos de dos letras separados por comas.' : 'Un valor por línea.'}
    </div>
  </>
}

function GuideControl({ entry, name, value, set }: { entry: GuideEntry; name: string; value: unknown; set: Setter }) {
  const { path, schema, required } = entry
  const key = path[path.length - 1] || name
  const title = path.map(k => fieldTitle(k)).join(' · ') || fieldTitle(name)
  const kind = fieldType(schema)
  const values = Array.isArray(value) ? value : []
  const choices = schema.enum || (kind === 'boolean' ? [true, false] : undefined)
  const numeric = kind === 'integer' || kind === 'number'
  return <div className={'min-w-0' + (kind === 'array' ? ' col-span-full' : '')}>
    {path.length > 0 && <p className="mb-1 text-[13px] font-medium leading-5 text-slate-700">{title}{required ? ' *' : ''}</p>}
    {kind === 'array' ? schema.items?.enum?.length ?
      <MultiValue label={title} choices={schema.items.enum} limit={schema.maxItems} values={values} set={set} /> :
      <ListText title={title} name={key} values={values} set={set} /> :
      choices ? <Picker title={title} value={value == null ? '' : JSON.stringify(value)} clearable placeholder="Seleccionar"
        options={choices.map(v => ({ value: JSON.stringify(v), label: typeof v === 'boolean' ? v ? 'Sí' : 'No' : valueTitle(String(v)) }))}
        onChange={raw => set(raw ? JSON.parse(raw) : undefined)} /> :
        <input aria-label={title} value={String(value ?? '')} className={studioField}
          type={numeric ? 'number' : schema.format === 'date' ? 'date' : 'text'} min={schema.minimum} max={schema.maximum}
          maxLength={schema.maxLength} step={kind === 'integer' ? 1 : 'any'}
          onChange={e => set(e.target.value ? numeric ? Number(e.target.value) : e.target.value : undefined)} />}
  </div>
}

export function AdGuideFields({ guide, name, value, set }: { guide: Guide; name: string; value: unknown; set: Setter }) {
  const nested = guide.entries.some(row => row.path.length)
  const error = guideProblem(name, guide, value)
  return <div className={nested ? 'space-y-3 rounded-2xl border border-slate-200 bg-slate-50/60 p-3' : 'space-y-2'}>
    <div className="grid min-w-0 gap-3 [@container(min-width:490px)]:grid-cols-2">
      {guide.entries.map(entry => <GuideControl key={JSON.stringify(entry.path)} entry={entry} name={name}
        value={getLeaf(value, entry.path)} set={next => set(setLeaf(value, entry.path, next))} />)}
    </div>
    {name === 'targeting' && <p className="text-xs font-normal leading-5 text-slate-600">Elige solo los criterios que quieras fijar. Meta aplica las restricciones de tu campaña y de cada país.</p>}
    {guide.advanced > 0 && <p className="text-xs font-normal leading-5 text-amber-800">Se conservan otros ajustes. Puedes revisarlos en el editor JSON.</p>}
    <InlineError message={error} />
  </div>
}
