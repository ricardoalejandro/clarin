'use client'

import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Check, ChevronDown } from 'lucide-react'
import { SEARCH_DEBOUNCE_MS, useDebouncedValue } from '@/lib/useDebouncedValue'
import EditorPopover from './EditorPopover'

type Props = { value: string; fonts: string[]; onChange: (font: string) => void }

export default function EditorFontPicker({ value, fonts, onChange }: Props) {
  const anchor = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  return <>
    <button ref={anchor} type="button" onClick={() => setOpen(!open)} aria-haspopup="dialog" aria-expanded={open}
      className="flex min-h-11 w-full items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 text-left text-sm hover:border-emerald-500 focus-visible:outline-emerald-700">
      <span className="sr-only">Fuente</span>
      <span className="min-w-0 flex-1 truncate" style={{ fontFamily: value }}>{value}</span>
      <ChevronDown size={15} aria-hidden className="shrink-0 text-slate-500" />
    </button>
    {open && <EditorPopover label="Elegir fuente" anchor={anchor.current} onClose={() => setOpen(false)}>
      <FontList value={value} fonts={fonts} onChange={font => {
        if (font !== value) onChange(font)
        setOpen(false)
      }} />
    </EditorPopover>}
  </>
}

function FontList({ value, fonts, onChange }: Props) {
  const id = useId()
  const [query, setQuery] = useState('')
  const [settled, setSettled] = useDebouncedValue(query, SEARCH_DEBOUNCE_MS)
  const [cursor, setCursor] = useState(value)
  const pending = query !== settled
  const filter = settled.trim().toLowerCase()
  const results = fonts.filter(font => font.toLowerCase().includes(filter))
  const index = Math.max(results.indexOf(cursor), 0)
  const active = !pending && results.length ? id + '-' + index : undefined

  useLayoutEffect(() => {
    if (active) document.getElementById(active)?.scrollIntoView?.({ block: 'nearest' })
  }, [active])

  const keyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing || event.nativeEvent.keyCode === 229) return
    if (!['ArrowUp', 'ArrowDown', 'Enter'].includes(event.key)) return
    event.preventDefault()
    if (pending || !results.length) return
    if (event.key === 'Enter') onChange(results[index])
    else setCursor(results[(index + (event.key === 'ArrowUp' ? -1 : 1) + results.length) % results.length])
  }
  return <>
    <input type="text" role="combobox" aria-label="Buscar fuente" aria-expanded="true" aria-autocomplete="list"
      aria-controls={id} aria-activedescendant={active} value={query} onKeyDown={keyDown}
      onChange={event => {
        const text = event.target.value
        setQuery(text)
        setCursor(text.trim() ? '' : value)
        if (!text) setSettled('')
      }}
      placeholder="Buscar fuente…" className="mb-2 h-11 w-full rounded-xl border border-slate-200 bg-white px-3 focus-visible:outline-emerald-700" />
    <div role="listbox" aria-label="Fuentes" id={id} aria-busy={pending} className="max-h-72 overflow-y-auto">
      {results.map((font, i) => <button type="button" key={font} id={id + '-' + i} role="option" tabIndex={-1}
        aria-selected={font === value} disabled={pending} onClick={() => onChange(font)}
        className={`flex min-h-11 w-full items-center justify-between gap-2 rounded-lg px-3 text-left disabled:opacity-50 ${!pending && i === index ? 'bg-emerald-50 text-emerald-900 ring-1 ring-inset ring-emerald-600' : 'hover:bg-slate-50'}`}>
        <span style={{ fontFamily: font }}>{font}</span>
        {font === value && <Check aria-hidden className="text-emerald-700" size={16} />}
      </button>)}
    </div>
    <p role="status" className="px-3 py-2 text-xs text-slate-600">
      {pending ? 'Buscando…' : !results.length ? 'Sin resultados. Prueba con otro nombre.' : results.length === 1 ? '1 fuente' : results.length + ' fuentes'}
    </p>
  </>
}
