'use client'

import { useEffect, useRef, useState } from 'react'
import { Check, ChevronDown, ChevronRight, Loader2, Pencil, ScanSearch, X } from 'lucide-react'
import { input, primary, quiet } from './BotFields'
import { botModelName, type Profile } from './botStudio'
import { dialogueError, tones, validProposal, type DraftChange } from './designProposal'
import { designEngines, effortName, type DesignEngine, type DesignResponse, type Progress } from './designRun'
import { knowledgeError } from './designProfile'
import { instructionError } from './instructions'

type EngineProps = {
  engine: DesignEngine
  onChange: (value: DesignEngine) => void
  onClose: () => void
}

export function EnginePanel({ engine, onChange, onClose }: EngineProps) {
  const pointer = useRef(false)
  return (
    <fieldset
      className="min-w-0 border-b border-slate-100 bg-white px-3 pb-3"
      onKeyDown={(event) => {
        pointer.current = false
        if (event.key === 'Escape' || event.key === 'Enter') {
          event.preventDefault()
          event.stopPropagation()
          onClose()
        }
      }}
    >
      <legend className="sr-only">Modelo de diseño</legend>
      <div className="flex items-center justify-between gap-2">
        <p className="text-xs text-slate-600">
          Solo cambia esta configuración. La prueba y WhatsApp conservan el modelo elegido en Perfil.
        </p>
        <button type="button" className={quiet + ' !px-1'} onClick={onClose} aria-label="Cerrar modelos de diseño">
          <X size={15} />
        </button>
      </div>
      <div className="grid grid-cols-2 gap-1.5">
        {designEngines.map((option) => {
          const checked = option.model === engine.model && option.effort === engine.effort
          return (
            <label
              key={option.model + option.effort}
              onPointerDown={() => {
                pointer.current = true
              }}
              className={
                'flex min-h-11 cursor-pointer items-center gap-1.5 rounded-xl border px-2.5 py-1.5 text-xs leading-4 focus-within:ring-2 focus-within:ring-emerald-600 ' +
                (checked
                  ? 'border-emerald-600 bg-emerald-50 text-emerald-900'
                  : 'border-slate-200 text-slate-700 hover:bg-slate-50')
              }
            >
              <input
                type="radio"
                name="design-model"
                checked={checked}
                className="sr-only"
                onChange={() => {
                  onChange(option)
                  if (pointer.current) onClose()
                }}
              />
              <span className="min-w-0 flex-1">
                <strong className="block">{botModelName(option.model)}</strong>
                {effortName[option.effort]}
              </span>
              {checked && <Check size={14} className="shrink-0" aria-hidden />}
            </label>
          )
        })}
      </div>
    </fieldset>
  )
}

const phases: Record<Progress['status'], string> = {
  uploading: 'Preparando capturas…',
  designing: 'Preparando la propuesta…',
  reviewing: 'Contrastando el borrador…',
  synthesizing: 'Uniendo los hallazgos…',
  recovering: 'Recuperando la consulta sin repetir el envío…',
  complete: 'Revisión completa',
  partial: 'Revisión parcial',
  cancelled: 'Consulta cancelada',
  failed: 'Revisión sin completar',
  stale: 'Cambió el borrador',
}
const steps = { rules: 'Reglas y excepciones', scenarios: 'Conversaciones de prueba' }
const labels: Record<string, string> = {
  instructions: 'Instrucción',
  dialogues: 'Ejemplo',
  knowledge_entries: 'Información verificada',
  agenda: 'Agenda vigente',
  topics: 'Alcance',
  knowledge: 'Información anterior',
  examples: 'Ejemplos anteriores',
  boundaries: 'Límites',
  personality: 'Personalidad',
  handoff_prompt: 'Pregunta de pase',
  handoff_notice: 'Aviso de pase',
}

export function ProgressPanel({ state }: { state: Progress }) {
  const [elapsed, setElapsed] = useState(0)
  useEffect(() => {
    const started = performance.now()
    const timer = window.setInterval(() => setElapsed(Math.floor((performance.now() - started) / 1000)), 1000)
    return () => window.clearInterval(timer)
  }, [])
  return (
    <div
      className="space-y-2 rounded-xl border border-emerald-100 bg-white p-3 text-xs text-emerald-900 shadow-sm"
    >
      <div className="flex items-center gap-2 font-semibold">
        <Loader2 size={15} className="shrink-0 motion-safe:animate-spin" aria-hidden />
        <span className="flex-1" role="status">{state.waiting_for_capacity ? 'Esperando un turno disponible…' : phases[state.status]}</span>
        {elapsed >= 5 && <time dateTime={`PT${elapsed}S`} className="text-[11px] font-medium tabular-nums text-slate-500">
          {Math.floor(elapsed / 60)}:{String(elapsed % 60).padStart(2, '0')}
        </time>}
      </div>
      {(['rules', 'scenarios'] as const).map(
        (key) =>
          state[key] && (
            <p key={key} className="flex items-center justify-between gap-1 text-slate-600">
              {steps[key]}
              <span>{state[key] === 'complete' ? 'Listo' : state[key] === 'failed' ? 'Pendiente' : 'En curso'}</span>
            </p>
          )
      )}
      {state.waiting_for_capacity ? <p className="border-t border-emerald-100 pt-2 leading-5 text-slate-600">
        Se alcanzó el límite por minuto. Conservamos lo avanzado y continuaremos en cuanto haya cupo. Puedes cancelar la revisión.
      </p> : elapsed >= 20 && <p className="border-t border-emerald-100 pt-2 leading-5 text-slate-600">
        El análisis puede tardar unos minutos. Si cancelas, conservas tus indicaciones y el borrador.
      </p>}
    </div>
  )
}

export function ReviewReport({ result }: { result: DesignResponse }) {
  const [show, setShow] = useState(false)
  const rows = result.findings || []
  return (
    <div
      className={
        'mt-3 rounded-xl border px-3 text-xs ' +
        (result.status === 'partial' || result.status === 'failed'
          ? 'border-amber-200 bg-amber-50 text-amber-950'
          : 'border-emerald-100 bg-emerald-50/70 text-emerald-950')
      }
    >
      <button
        type="button"
        className="flex min-h-11 w-full items-center gap-2 text-left font-semibold"
        disabled={!rows.length}
        onClick={() => setShow(!show)}
        aria-expanded={show && !!rows.length}
      >
        <ScanSearch size={16} aria-hidden />
        <span className="flex-1">
          {result.status && phases[result.status]} · {rows.length} {rows.length === 1 ? 'hallazgo' : 'hallazgos'}
        </span>
        {!!rows.length && (show ? <ChevronDown size={15} /> : <ChevronRight size={15} />)}
      </button>
      {result.missing && (
        <p className="mb-2 leading-5">
          Falta completar «{steps[result.missing]}». {result.detail}
        </p>
      )}
      {show && (
        <ol className="divide-y divide-slate-100 rounded-lg bg-white px-3 text-slate-700">
          {rows.map((row, index) => (
            <li key={index} className="space-y-1.5 py-3 leading-5 [overflow-wrap:anywhere]">
              <strong>
                {labels[row.source] || 'Fuente'} {row.number || ''}
              </strong>
              <p className="border-l-2 border-emerald-300 pl-2 text-slate-500">«{row.evidence}»</p>
              <p>{row.effect}</p>
              <p className="font-medium text-emerald-800">{row.suggestion}</p>
            </li>
          ))}
        </ol>
      )}
    </div>
  )
}

const plain: Record<string, number> = {
  name: 64,
  tone: 20,
  personality: 1000,
  topics: 1500,
  boundaries: 1500,
  knowledge: 8000,
  handoff_prompt: 500,
  handoff_notice: 500,
}
export function editableChange(change: DraftChange) {
  return (
    !!change.rule ||
    change.id.startsWith('entry-') ||
    change.id.startsWith('example-') ||
    Object.hasOwn(plain, change.id)
  )
}

type EditProps = {
  change: DraftChange
  base: Profile
  proposed: Profile
  close: () => void
  onChange: (next: Profile) => void
}

export function EditChange({ change, base, proposed, close, onChange }: EditProps) {
  const { id } = change
  const entry = proposed.knowledge_entries?.find((row) => 'entry-' + row.id === id)
  const example = proposed.dialogues?.find((row) => 'example-' + row.id === id)
  const [value, setValue] = useState(id === 'tone' ? proposed.tone : (entry?.text ?? example?.answer ?? change.after))
  const [title, setTitle] = useState(entry?.title ?? example?.question ?? '')
  const max = entry ? 8000 : example ? 1200 : change.rule ? 1000 : plain[id]
  const text = value.trim()
  const next = { ...proposed }
  if (change.rule) next.instructions = proposed.instructions?.map((row) => (row.id === id ? { ...row, text } : row))
  else if (entry)
    next.knowledge_entries = proposed.knowledge_entries?.map((row) =>
      row.id === entry.id ? { ...row, title: title.trim(), text } : row
    )
  else if (example)
    next.dialogues = proposed.dialogues?.map((row) =>
      row.id === example.id ? { ...row, question: title.trim(), answer: text } : row
    )
  else if (Object.hasOwn(plain, id)) Object.assign(next, { [id]: text })
  const error =
    instructionError(next.instructions || []) ||
    knowledgeError(next) ||
    dialogueError(next) ||
    (!text ||
    Array.from(text).length > max ||
    (id === 'name' && /[\r\n\t]/.test(text)) ||
    !validProposal({ message: 'Revisar', profile: next }, base)
      ? 'Revisa el contenido y el límite de caracteres.'
      : '')
  return (
    <div className="space-y-1.5">
      {(entry || example) && (
        <input
          className={input}
          value={title}
          aria-label={entry ? 'Título propuesto' : 'Pregunta propuesta'}
          maxLength={entry ? 100 : 600}
          onChange={(event) => setTitle(event.target.value)}
        />
      )}
      {id === 'tone' ? (
        <select
          className={input + ' min-h-11'}
          aria-label="Editar tono de voz"
          autoFocus
          value={value}
          onChange={(event) => setValue(event.target.value)}
        >
          {Object.entries(tones)
            .filter(([key]) => key !== 'inherit' || !!base.voice)
            .map(([key, label]) => (
              <option key={key} value={key}>
                {label}
              </option>
            ))}
        </select>
      ) : (
        <textarea
          className={input + ' resize-y'}
          autoFocus
          rows={4}
          aria-label={'Editar ' + change.label.toLowerCase()}
          value={value}
          onChange={(event) => setValue(event.target.value)}
        />
      )}
      {error && (
        <p role="alert" className="text-xs text-rose-700">
          {error}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-1">
        <span className="mr-auto text-[11px] text-slate-500">
          {id !== 'tone' && Array.from(value).length + '/' + max}
        </span>
        <button type="button" className={quiet + ' !px-2 !text-xs'} onClick={close}>
          Cancelar
        </button>
        <button type="button" className={primary + ' !px-2 !text-xs'} disabled={!!error} onClick={() => onChange(next)}>
          <Pencil size={13} aria-hidden />
          Listo
        </button>
      </div>
    </div>
  )
}
