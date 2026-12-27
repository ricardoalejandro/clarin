'use client'

import { useState } from 'react'
import { X } from 'lucide-react'
import FormulaEditor from '../FormulaEditor'
import TagPicker from '../tags/TagPicker'
import { eventRuleStatus, type EventRuleDraft, type EventRuleStatus, type EventRuleTag } from './eventConfiguration'

export default function EventRulesEditor({ value, onChange, disabled = false, status, saved = {}, onCreatingChange }: {
  value: EventRuleDraft; onChange: (rule: EventRuleDraft) => void; disabled?: boolean
  onCreatingChange?: (busy: boolean) => void; status?: string; saved?: EventRuleStatus
}) {
  const [exclude, setExclude] = useState(false)
  const [creating, setCreating] = useState(false)
  const [error, setError] = useState('')
  const add = (tag: EventRuleTag) => {
    setError('')
    if (value.tag_formula_type === 'advanced') {
      if (tag.name.includes('"')) { setError('Usa el modo Por etiquetas para nombres que incluyen comillas.'); return }
      const text = value.tag_formula.trimEnd()
      const separator = !text || text.endsWith('(') ? '' : /(?:^|\s)(?:and|or|not|in)$/i.test(text) ? ' ' : ' and '
      onChange({ ...value, tag_formula: text + separator + '"' + tag.name + '"' })
    } else {
      onChange({ ...value, tags: [...value.tags.filter(item => item.id !== tag.id), { ...tag, negate: exclude }] })
    }
  }
  const picker = <TagPicker key={value.tag_formula_type + String(exclude)} catalogContext="event_rules" selected={[]} showSelected={false}
    disabled={disabled} mode="single" onChange={items => items[0] && add(items[0])}
    onCreatingChange={busy => { setCreating(busy); onCreatingChange?.(busy) }} />
  const audit = saved.policy_mode === 'audit_only'
  const active = status === 'active' && saved.policy_mode === 'strict' && saved.has_rules
  return <div className="space-y-5">
    <div>
      <h3 className="text-base font-semibold text-slate-900">Reglas de incorporación</h3>
      {status !== 'completed' && status !== 'cancelled' && <div className={'mt-2 rounded-xl border px-3 py-2.5 text-sm leading-5 ' + (audit ? 'border-amber-200 bg-amber-50 text-amber-900' : active ? 'border-emerald-100 bg-emerald-50 text-emerald-800' : 'border-slate-200 bg-slate-50 text-slate-700')}>
        <p className="font-semibold">{eventRuleStatus(status, saved)}</p>
        {audit && <p>En esta cuenta puedes guardar reglas y revisar coincidencias. Los cambios de etiquetas no inscriben ni retiran contactos automáticamente.</p>}
        {active && <p>Quienes cumplan las reglas guardadas entrarán al evento. Quienes dejen de cumplirlas pasarán al historial.</p>}
        {status === 'draft' && saved.has_rules && saved.policy_mode === 'strict' && <p>Las reglas guardadas se aplicarán al activar el evento.</p>}
      </div>}
    </div>
    <div className="inline-flex rounded-xl border border-slate-200 bg-slate-50 p-1" role="group" aria-label="Tipo de regla">
      {(['simple', 'advanced'] as const).map(mode => <button key={mode} type="button" disabled={disabled || creating} aria-pressed={value.tag_formula_type === mode} onClick={() => onChange({ ...value, tag_formula_type: mode })} className={'min-h-11 rounded-lg px-4 text-sm font-medium ' + (value.tag_formula_type === mode ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-500')}>{mode === 'simple' ? 'Por etiquetas' : 'Fórmula avanzada'}</button>)}
    </div>
    {value.tag_formula_type === 'advanced' ? <div className="space-y-3">
      <fieldset disabled={disabled || creating} className="min-w-0">
        <FormulaEditor value={value.tag_formula} onChange={tag_formula => onChange({ ...value, tag_formula })}
          tags={value.tags} eventCatalog rows={4} placeholder={'"Invitados" and not "No contactar"'} />
      </fieldset>
      <p className="text-xs leading-5 text-slate-500">Combina etiquetas entre comillas con AND, OR, NOT y paréntesis. Puedes insertar o crear una etiqueta aquí.</p>
      {picker}
      {error && <p role="alert" className="text-sm text-rose-600">{error}</p>}
    </div> : <>
      <div className="space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2"><span className="text-sm font-medium text-slate-700">Coincidencia de etiquetas incluidas</span><div className="flex rounded-lg bg-slate-100 p-1">{(['OR', 'AND'] as const).map(mode => <button key={mode} type="button" disabled={disabled || creating} aria-pressed={value.formula_mode === mode} onClick={() => onChange({ ...value, formula_mode: mode })} className={'min-h-11 rounded-lg px-3 text-xs font-medium ' + (value.formula_mode === mode ? 'bg-white text-slate-900 shadow-sm' : 'text-slate-500')}>{mode === 'OR' ? 'Cualquiera (OR)' : 'Todas (AND)'}</button>)}</div></div>
        {([false, true] as const).map(negate => <div key={String(negate)} className="rounded-xl border border-slate-200 p-3"><h4 className="mb-2 text-xs font-semibold text-slate-600">{negate ? 'Excluir siempre' : 'Incluir'}</h4><div className="flex flex-wrap gap-2">{value.tags.filter(tag => Boolean(tag.negate) === negate).map(tag => <span key={tag.id} className="inline-flex min-h-11 items-center gap-2 rounded-lg bg-slate-100 pl-2.5 text-sm text-slate-700"><span className="h-2 w-2 rounded-full" style={{ backgroundColor: tag.color }} />{tag.name}<button type="button" disabled={disabled} aria-label={'Quitar regla ' + tag.name} onClick={() => onChange({ ...value, tags: value.tags.filter(item => item.id !== tag.id) })} className="flex h-11 w-11 items-center justify-center rounded-lg hover:bg-slate-200"><X className="h-3.5 w-3.5" /></button></span>)}{!value.tags.some(tag => Boolean(tag.negate) === negate) && <span className="text-xs text-slate-400">Sin etiquetas</span>}</div></div>)}
      </div>
      <div className="space-y-2">
        <div className="flex items-center gap-2"><span className="text-xs text-slate-500">Añadir etiqueta a</span><button type="button" disabled={disabled || creating} aria-pressed={!exclude} onClick={() => setExclude(false)} className={'min-h-11 rounded-lg px-3 text-xs font-semibold ' + (!exclude ? 'bg-emerald-50 text-emerald-700' : 'text-slate-500')}>Incluir</button><button type="button" disabled={disabled || creating} aria-pressed={exclude} onClick={() => setExclude(true)} className={'min-h-11 rounded-lg px-3 text-xs font-semibold ' + (exclude ? 'bg-rose-50 text-rose-700' : 'text-slate-500')}>Excluir</button></div>
        {picker}
      </div>
    </>}
    {!value.tags.length && value.tag_formula_type === 'simple' && <p className="rounded-xl bg-slate-50 p-3 text-sm leading-6 text-slate-600">Sin reglas, puedes incorporar contactos manualmente. Quitar reglas no reactiva automáticamente participaciones históricas.</p>}
  </div>
}
