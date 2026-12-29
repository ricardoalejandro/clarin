'use client'
import { useRef, useState } from 'react'
import { Braces, ChevronDown, TextCursorInput } from 'lucide-react'
import DynamicFieldsPicker, { type DynamicField, type DynamicFieldCategory } from '@/components/DynamicFieldsPicker'
import { fieldContextHint, findDocumentField, rebindDocumentText, type DocumentTextBinding } from '@/lib/documents/fieldBinding'
import EditorConfirmDialog from './EditorConfirmDialog'

interface Props {
  binding: DocumentTextBinding
  categories: DynamicFieldCategory[]
  onApply: (changes: ReturnType<typeof rebindDocumentText>) => boolean
  onSave: () => void
}

export default function LinkedFieldPanel({ binding, categories, onApply, onSave }: Props) {
  const anchor = useRef<HTMLButtonElement>(null)
  const editor = useRef<HTMLTextAreaElement>(null)
  const [picking, setPicking] = useState(false)
  const [phrase, setPhrase] = useState<string | null>(null)
  const field = findDocumentField(categories, binding.fieldName)
  const label = field?.label || binding.fieldName
  const linked = binding.isDynamic && Boolean(binding.fieldName)
  const hint = fieldContextHint(binding.fieldName)
  const formatted = binding.fieldFormat && binding.fieldFormat.type !== 'general'
  const apply = (target: DynamicField | string, save = false) => {
    const next = rebindDocumentText(binding, target, categories)
    if (next.text !== binding.text || next.fieldName !== binding.fieldName) {
      if (!onApply(next)) return
    }
    setPicking(false)
    setPhrase(null)
    if (save) onSave()
    anchor.current?.focus({ preventScroll: true })
  }
  const insert = (value: string) => {
    const input = editor.current
    if (!value || !input) return
    input.setRangeText(value, input.selectionStart, input.selectionEnd, 'end')
    setPhrase(input.value)
    input.focus({ preventScroll: true })
  }
  return <section aria-label={linked ? 'Campo vinculado' : 'Texto con campos'}
    className={linked ? 'space-y-2 rounded-xl border border-emerald-200 bg-emerald-50/60 p-3' : ''}>
    {linked && <>
    <h3 className="flex items-center gap-2 text-xs font-semibold text-emerald-900"><Braces aria-hidden size={15} />Campo vinculado</h3>
    <button type="button" ref={anchor} aria-label={'Cambiar campo de ' + label} disabled={phrase !== null}
      aria-expanded={picking} aria-haspopup="dialog" onClick={() => setPicking(open => !open)}
      className="flex min-h-11 w-full items-center gap-2 rounded-lg border border-emerald-200 bg-white px-3 py-1.5 text-left text-sm font-medium text-slate-900 shadow-sm hover:border-emerald-500 focus-visible:outline-emerald-700">
      <span className="min-w-0 flex-1 truncate" title={label}>{label}</span>
      <span className="text-xs text-emerald-700">Cambiar</span><ChevronDown aria-hidden size={14} className="text-emerald-700" />
    </button>
    <DynamicFieldsPicker open={picking} anchorRef={anchor} categories={categories} onSelect={apply} onClose={() => setPicking(false)} />
    {hint && <p className="text-xs leading-5 text-amber-900">{hint}</p>}
    {formatted && <p className="text-xs leading-5 text-slate-700">Al cambiar de campo o usar una frase se aplicará el formato general.</p>}
    </>}
    <button type="button" className="flex min-h-11 w-full items-center gap-2 rounded-lg px-2 text-xs font-medium text-emerald-800 hover:bg-emerald-100"
      onClick={() => setPhrase(binding.text)}>
      <TextCursorInput aria-hidden size={15} />{linked ? 'Usar en una frase' : 'Editar texto y campos'}
    </button>
    {phrase !== null && <div data-editor-input onKeyDown={e => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        e.stopPropagation()
        if (!e.nativeEvent.isComposing && phrase.trim()) apply(phrase, true)
      }
    }}>
      <EditorConfirmDialog title="Editar texto y campos" onCancel={() => setPhrase(null)} actions={<>
        <button type="button" onClick={() => setPhrase(null)} className="min-h-11 rounded-xl px-3 font-medium hover:bg-slate-50">Cancelar</button>
        <button type="button" disabled={!phrase.trim() || phrase === binding.text} onClick={() => apply(phrase)}
          className="min-h-11 rounded-xl bg-emerald-700 px-4 font-semibold text-white hover:bg-emerald-800 disabled:opacity-40">Aplicar</button>
      </>}>
        <label className="block font-medium text-slate-800">Texto con campos
          <textarea ref={editor} autoFocus value={phrase} onChange={e => setPhrase(e.target.value)} rows={4}
            className="mt-1.5 block min-h-24 w-full resize-y rounded-xl border border-slate-300 bg-white p-3 text-sm font-normal text-slate-900 focus:border-emerald-600 focus:outline-emerald-600" />
        </label>
        <select aria-label="Insertar campo" value="" onChange={e => insert(e.target.value)}
          className="mt-2 min-h-11 w-full truncate rounded-xl border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 focus:outline-emerald-600">
          <option value="" disabled>Insertar campo en el cursor…</option>
          {categories.map(group => <optgroup key={group.label} label={group.label}>
            {group.fields.map(item => <option key={item.key} value={item.template}>{item.label}</option>)}
          </optgroup>)}
        </select>
        <p className="mt-3 text-xs leading-5">Cada campo entre llaves se sustituye al generar el documento. Si los quitas todos, quedará texto fijo.</p>
        {formatted && <p className="mt-2 text-xs leading-5 text-amber-900">La frase usará el formato general.</p>}
      </EditorConfirmDialog>
    </div>}
  </section>
}
