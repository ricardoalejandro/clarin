'use client'

import { useId, useState } from 'react'
import { focusOverflow } from './focusOverflow'
import { ChevronDown, CodeXml, ListChecks, Info } from 'lucide-react'
import { creationArguments, fieldTitle, fieldType, pausedCreation, statusField, toolFields, valueTitle } from './ads'
import { adGuide } from './adGuidance'
import { AdGuideFields } from './AdGuideFields'
import { CatalogFileFields } from './CatalogFileFields'
import { Picker, field } from './Controls'
import { parseArguments, type AdDraft, type Fields, type Schema, type Tool } from './model'
import { studioField, studioQuiet } from './StudioDialog'

type Setter = (value: unknown, incomplete?: string) => void

function ComplexField({ id, kind, value, incomplete, set }: { id: string; kind: string; value: unknown; incomplete?: string; set: Setter }) {
  const [buffer, setRaw] = useState('')
  const parsed = parseArguments('{"field":' + buffer + '}')
  const same = parsed && Object.keys(parsed).length === 1 && JSON.stringify(parsed.field) === JSON.stringify(value)
  const raw = incomplete ?? (same ? buffer : value == null ? '' : JSON.stringify(value, null, 2))
  function change(raw: string) {
    setRaw(raw)
    if (!raw.trim()) { set(undefined); return }
    const object = parseArguments('{"field":' + raw + '}')
    if (!object || Object.keys(object).length !== 1 || (kind === 'array' && !Array.isArray(object.field)) ||
      (kind === 'object' && (!object.field || Array.isArray(object.field) || typeof object.field !== 'object'))) {
      // Keep incomplete input outside the request, including after collapse.
      set(undefined, raw)
    } else set(object.field)
  }
  return <>
    <textarea id={id} aria-invalid={!!incomplete} aria-describedby={incomplete ? id + 'Error' : undefined} spellCheck={false} rows={3}
      className={studioField + ' resize-y font-mono !text-xs leading-5'} placeholder={kind === 'array' ? '[ ]' : '{ }'} value={raw} onChange={e => change(e.target.value)} />
    {incomplete && <span id={id + 'Error'} className="text-xs text-rose-700">Completa el valor en formato JSON.</span>}
  </>
}

function AdField({ name, schema, required, value, incomplete, set, paused, tool, trigger }: {
  tool: Tool; trigger?: unknown
  name: string; schema: Schema; required: boolean; value: unknown; incomplete?: string; set: Setter; paused: boolean
}) {
  const id = useId()
  const [help, setHelp] = useState(false)
  const kind = fieldType(schema)
  const label = fieldTitle(name, schema)
  const choices = schema.enum || (kind === 'boolean' ? [true, false] : undefined)
  const numeric = kind === 'number' || kind === 'integer'
  const wide = ['object', 'array', 'json'].includes(kind) || ['message', 'description', 'body', 'text', 'targeting'].includes(name)
  const description = schema.description?.trim()
  const complex = ['object', 'array', 'json'].includes(kind)
  const guide = complex && !incomplete && !choices ? adGuide(name, schema, tool.inputSchema, tool.name, value) : undefined
  const [advanced, setAdvanced] = useState(false)
  const guided = !!guide && !advanced
  return <div className={field + (wide ? ' col-span-full' : '')}>
    <div className="mb-1 flex min-h-6 items-center gap-1">
      <label htmlFor={guided ? undefined : id} className="min-w-0 break-words">{label}{required && <span aria-hidden className="ml-0.5 text-emerald-700">*</span>}</label>
      {guide && <button type="button" onClick={() => setAdvanced(v => !v)} className="ml-auto inline-flex min-h-9 shrink-0 items-center gap-1 rounded-lg px-2 text-xs text-slate-600 hover:bg-slate-100"
        aria-label={guided ? 'Editar ' + label + ' como JSON' : 'Editar ' + label + ' con controles'}>
        {guided ? <><CodeXml size={14} aria-hidden />JSON</> : <><ListChecks size={14} aria-hidden />Formulario</>}
      </button>}
      {description && <button type="button" className={(guide ? '' : 'ml-auto ') + 'flex size-7 shrink-0 items-center justify-center rounded-full text-slate-500 hover:bg-slate-100'}
        aria-label={'Ayuda de ' + label} aria-controls={id + 'Info'} aria-expanded={help} onClick={() => setHelp(v => !v)}><Info size={14} aria-hidden /></button>}
    </div>
    {help && <p className="mb-1.5 max-h-36 overflow-y-auto break-words rounded-lg bg-slate-50 p-2 text-xs font-normal leading-5 text-slate-600" id={id + 'Info'}>{description}</p>}
    {paused || schema.const !== undefined ? <input id={id} className={studioField} readOnly
      value={paused ? value === 'PAUSED' ? 'En pausa' : String(value) : String(schema.const)} /> :
      choices ? <Picker value={value == null ? '' : JSON.stringify(value)} title={label} clearable={!required} placeholder="Seleccionar"
        options={choices.filter(v => v != null).map(v => ({ value: JSON.stringify(v), label: typeof v === 'boolean' ? v ? 'Sí' : 'No' : valueTitle(String(v)), hint: typeof v === 'string' && valueTitle(v) !== v ? v : '' }))}
        onChange={raw => set(raw ? JSON.parse(raw) : undefined)} /> :
        guided && guide ? <AdGuideFields guide={guide} name={name} value={value} set={set} /> :
        complex ? <ComplexField id={id} kind={kind} incomplete={incomplete} value={value} set={set} /> :
          wide ? <textarea id={id} required={required} className={studioField + ' resize-y'} rows={3} maxLength={schema.maxLength} value={String(value ?? '')}
            onChange={e => set(e.target.value || undefined)} /> :
          <input id={id} className={studioField} type={numeric ? 'number' : schema.format === 'uri' ? 'url' : 'text'} required={required}
            disabled={name === 'threshold' && tool.name === 'clarin_change_ads_rule' && !trigger}
            step={kind === 'integer' ? 1 : 'any'} min={schema.minimum} max={schema.maximum} minLength={schema.minLength} maxLength={schema.maxLength}
            placeholder={schema.default == null ? undefined : 'Por defecto · ' + String(schema.default)}
            value={String(value ?? '')} onChange={e => set(e.target.value ? numeric ? Number(e.target.value) : e.target.value : undefined)} />}
    {name === 'threshold' && tool.name === 'clarin_change_ads_rule' && <p className="mt-1 text-xs font-normal text-amber-900">
      {trigger === 'percentage_change' ? 'Escribe 20 para indicar un 20 %.' : trigger ? 'Escribe 5000 para indicar 50 unidades de la moneda de tu cuenta.' : 'Primero indica cuándo bloquear.'}
    </p>}
    {/budget|bid_amount|spend_cap/.test(name) && numeric && <p className="mt-1 text-xs font-normal text-amber-800">Comprueba la moneda y la unidad indicadas por Meta.</p>}
  </div>
}

export function AdFields({ tool, draft, edit }: { tool: Tool; draft: AdDraft; edit: (next: Partial<AdDraft>) => void }) {
  const [showAll, setShowAll] = useState(false)
  const parsed = parseArguments(draft.raw)
  const args = parsed && creationArguments(tool, parsed)
  const fields = toolFields(tool, args)
  const required = fields.filter(f => f.required)
  const wantsJSON = draft.json || !args || (!fields.length && tool.inputSchema.additionalProperties !== false && draft.raw !== '{}')
  const main = required.length > 0 ? required : fields.slice(0, 4)
  const extra = fields.filter(f => !main.includes(f))
  const fieldInput = ({ key, schema, required }: typeof fields[number]) => <AdField key={key} name={key} tool={tool} trigger={args?.trigger_type}
    schema={schema} required={required} value={args?.[key]} incomplete={draft.incomplete?.[key]}
    paused={statusField(key) && pausedCreation(tool.name)}
    set={(next, issue) => {
      const incomplete = { ...draft.incomplete }
      if (issue) incomplete[key] = issue
      else delete incomplete[key]
      const updated: Fields = { ...args, [key]: next }
      if (tool.name === 'clarin_change_ads_rule') {
        // The same integer could mean a percentage or an amount in cents.
        if (key === 'trigger_type' && next !== args?.trigger_type) delete updated.threshold
        if (key === 'asset_type') { delete updated.action; delete updated.asset_id }
        if (key === 'action' || key === 'asset_type') {
          delete updated.trigger_type; delete updated.threshold; delete updated.budget_dimension
        }
      }
      edit({ raw: JSON.stringify(updated, null, 2), incomplete: Object.keys(incomplete).length ? incomplete : undefined })
    }} />
  const grid = 'grid min-w-0 gap-x-4 gap-y-3 [@container(min-width:490px)]:grid-cols-2'
  return <div className="space-y-3 [container-type:inline-size]">
    {wantsJSON ? <>
      <label className={field}>Parámetros JSON
        <textarea value={draft.raw} spellCheck={false} onChange={e => edit({ raw: e.target.value, json: true })}
          aria-invalid={!args} className={studioField + ' mt-1 min-h-52 resize-y bg-slate-50 font-mono !text-xs leading-5'} />
      </label>
      {!args && <p role="alert" className="text-xs text-rose-700">Revisa que sea un objeto JSON. Escribe los identificadores largos entre comillas.</p>}
    </> : <>
      {tool.name === 'ads_create_upload_url' && <CatalogFileFields fields={fields} onSelect={metadata => {
        edit({ raw: JSON.stringify({ ...args, ...metadata }, null, 2) })
        if (extra.some(({ key }) => Object.hasOwn(metadata, key))) setShowAll(true)
      }} />}
      {!!main.length && <div className={grid}>{main.map(fieldInput)}</div>}
      {!fields.length && <p className="rounded-xl bg-slate-50 p-3 text-[13px] text-slate-600">Esta herramienta no exige parámetros.</p>}
      {!!extra.length && <div>
        <button type="button" aria-expanded={showAll} className={studioQuiet + ' !px-0 !text-[13px]'} onClick={() => setShowAll(v => !v)}>
          <ChevronDown size={15} className={showAll ? 'rotate-180' : ''} aria-hidden />Opciones adicionales ({extra.length}){!showAll && extra.some(row => draft.incomplete?.[row.key]) && <span className="text-rose-700">Revisar campos</span>}
        </button>
        {showAll && <div className={grid}>{extra.map(fieldInput)}</div>}
      </div>}
    </>}
    <div className="flex flex-wrap items-center justify-between gap-1 text-xs text-slate-500">
      <span>{required.length > 0 ? '* Campos obligatorios' : ''}</span>
      <button type="button" className={studioQuiet + ' !min-h-10 !px-1 !text-xs'} disabled={!args || !!draft.incomplete}
        onClick={() => edit(args !== parsed ? { raw: JSON.stringify(args, null, 2), json: !wantsJSON } : { json: !wantsJSON })}>
        {wantsJSON ? <><ListChecks size={15} />Ver formulario</> : <><CodeXml size={15} />Editar JSON</>}</button>
    </div>
    {wantsJSON && <details className="text-xs text-slate-600">
      <summary className="cursor-pointer py-2">Esquema de parámetros</summary>
      <pre ref={focusOverflow} className="focus-visible:outline-emerald-700 focus-visible:-outline-offset-2 max-h-64 overflow-auto rounded-xl bg-slate-50 p-3">{JSON.stringify(tool.inputSchema, null, 2)}</pre>
    </details>}
  </div>
}
