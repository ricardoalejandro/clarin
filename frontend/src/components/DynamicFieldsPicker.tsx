'use client'

import { useEffect, useMemo, useRef, useState, useCallback } from 'react'
import { createPortal } from 'react-dom'
import {
  Search, X, ChevronDown, ChevronRight, Loader2,
  Type, Hash, AtSign, Calendar, Tag, MapPin, Phone, CreditCard,
  Briefcase, FileText, QrCode, Workflow, GraduationCap, CalendarClock,
} from 'lucide-react'
import { SEARCH_DEBOUNCE_MS, useDebouncedValue } from '@/lib/useDebouncedValue'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { fieldContextHint } from '@/lib/documents/fieldBinding'

export interface DynamicField {
  key: string
  label: string
  template: string
}

export interface DynamicFieldCategory {
  label: string
  fields: DynamicField[]
}

interface Props {
  open: boolean
  anchorRef: React.RefObject<HTMLElement | null>
  categories: DynamicFieldCategory[]
  onSelect: (field: DynamicField) => void
  onClose: () => void
}

// Map field key (or label) to a representative icon
function iconForField(field: DynamicField) {
  const k = field.key.toLowerCase()
  const l = field.label.toLowerCase()
  if (k.includes('email') || l.includes('email') || l.includes('correo')) return AtSign
  if (k.includes('fecha') || l.includes('fecha')) return Calendar
  if (k.includes('telefono') || k.includes('phone') || l.includes('teléfono')) return Phone
  if (k.includes('dni') || l.includes('dni')) return CreditCard
  if (k.includes('direccion') || k.includes('distrito') || l.includes('dirección')) return MapPin
  if (k.includes('empresa') || k.includes('ocupacion') || l.includes('empresa')) return Briefcase
  if (k.includes('edad') || k.includes('numero') || k.includes('cantidad')) return Hash
  if (k.includes('tag') || l.includes('etiqueta')) return Tag
  if (k.includes('pipeline') || k.includes('etapa')) return Workflow
  if (k.includes('programa')) return GraduationCap
  if (k.includes('evento') || k.includes('sesion')) return CalendarClock
  if (k.includes('qr')) return QrCode
  if (k.includes('nota') || k.includes('descripcion')) return FileText
  return Type
}

const CATEGORY_DEFAULT_OPEN: Record<string, boolean> = {
  'Datos personales': true,
  'CRM': true,
  'Programa / Evento': false,
  'Sistema': false,
  'Personalizados': true,
}

export default function DynamicFieldsPicker({
  open, anchorRef, categories, onSelect, onClose,
}: Props) {
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useDebouncedValue(query, SEARCH_DEBOUNCE_MS)
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({})
  const [activeIdx, setActiveIdx] = useState(0)
  const [pos, setPos] = useState<{ left: number; top: number; width: number } | null>(null)
  const popoverRef = useRef<HTMLDivElement>(null)
  const itemRefs = useRef<(HTMLButtonElement | null)[]>([])

  // Position with auto-flip
  useEffect(() => {
    if (!open) return
    const update = () => {
      const el = anchorRef.current
      if (!el) return
      const r = el.getBoundingClientRect()
      const margin = 8
      const width = Math.max(0, Math.min(336, window.innerWidth - 2 * margin))
      const spaceRight = window.innerWidth - r.right - margin
      const left = spaceRight >= width + margin ? r.right + margin : Math.max(margin, r.left - width - margin)
      // Vertical: prefer top-aligned with anchor; clamp into viewport
      const maxH = Math.min(520, window.innerHeight * 0.75)
      let top = r.top
      if (top + maxH > window.innerHeight - margin) {
        top = Math.max(margin, window.innerHeight - maxH - margin)
      }
      setPos(current => current && current.top === top && current.left === left && current.width === width
        ? current : { left, top, width })
    }
    update()
    window.addEventListener('resize', update)
    window.addEventListener('scroll', update, true)
    return () => {
      window.removeEventListener('resize', update)
      window.removeEventListener('scroll', update, true)
    }
  }, [open, anchorRef])

  // Reset query when reopened, focus input
  useEffect(() => {
    if (open) {
      setQuery('')
      setDebouncedQuery('')
      setActiveIdx(0)
      setCollapsed({})
    }
  }, [open])

  // Click outside / Esc
  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => {
      const t = e.target as Node
      if (popoverRef.current?.contains(t)) return
      if (anchorRef.current?.contains(t)) return
      onClose()
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose()
        anchorRef.current?.focus({ preventScroll: true })
      }
    }
    document.addEventListener('mousedown', onDown, true)
    document.addEventListener('keydown', onKey, true)
    return () => {
      document.removeEventListener('mousedown', onDown, true)
      document.removeEventListener('keydown', onKey, true)
    }
  }, [open, onClose, anchorRef])

  // Filtered categories
  const filtered = useMemo(() => {
    const fold = (value: string) => value.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '')
    const q = fold(debouncedQuery.trim())
    if (!q) return categories
    return categories
      .map(cat => ({
        ...cat,
        fields: cat.fields.filter(f =>
          fold(f.label).includes(q) || fold(f.key).includes(q),
        ),
      }))
      .filter(cat => cat.fields.length > 0)
  }, [categories, debouncedQuery])

  // Flat list of visible fields (for keyboard nav)
  const flat = useMemo(() => {
    const out: { cat: string; field: DynamicField }[] = []
    filtered.forEach(cat => {
      const isCollapsed = debouncedQuery.trim() ? false : (collapsed[cat.label] ?? !(CATEGORY_DEFAULT_OPEN[cat.label] ?? true))
      if (!isCollapsed) {
        cat.fields.forEach(field => out.push({ cat: cat.label, field }))
      }
    })
    return out
  }, [filtered, collapsed, debouncedQuery])

  // Reset active when list shrinks
  useEffect(() => {
    if (activeIdx >= flat.length) setActiveIdx(Math.max(0, flat.length - 1))
  }, [flat.length, activeIdx])

  // Scroll active into view
  useEffect(() => {
    const el = itemRefs.current[activeIdx]
    el?.scrollIntoView?.({ block: 'nearest' })
  }, [activeIdx])

  const handleKey = useCallback((e: React.KeyboardEvent) => {
    if (e.nativeEvent.isComposing) return
    if (query !== debouncedQuery || !flat.length) {
      if (e.key === 'Enter') e.preventDefault()
      return
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setActiveIdx(i => Math.min(flat.length - 1, i + 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setActiveIdx(i => Math.max(0, i - 1))
    } else if (e.key === 'Enter') {
      e.preventDefault()
      const item = flat[activeIdx]
      if (item) onSelect(item.field)
    }
  }, [flat, activeIdx, onSelect, query, debouncedQuery])

  if (!open || !pos || typeof document === 'undefined') return null

  const total = categories.reduce((s, c) => s + c.fields.length, 0)
  const filteredCount = filtered.reduce((s, c) => s + c.fields.length, 0)
  const queryPending = query !== debouncedQuery

  let runningIdx = 0

  return createPortal(
    <div
      ref={popoverRef}
      role="dialog"
      aria-label="Campos dinámicos"
      data-editor-input
      className="fixed flex flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white text-slate-900 shadow-xl shadow-slate-900/15"
      style={{
        left: `${pos.left}px`,
        top: `${pos.top}px`,
        width: pos.width,
        maxHeight: 'min(520px, 75dvh)',
        zIndex: OPERATIONAL_OVERLAY_LAYERS.picker,
      }}
      onMouseDown={(e) => e.stopPropagation()}
    >
      {/* Header */}
      <div className="flex items-center justify-between pb-1.5 pl-4 pr-1.5 pt-2">
        <div>
          <p className="text-sm font-semibold tracking-tight">Campos dinámicos</p>
          <p className="text-xs text-slate-600" role="status">
            {debouncedQuery ? `${filteredCount} de ${total}` : `${total} campos disponibles`}
          </p>
        </div>
        <button
          type="button"
          onClick={() => { onClose(); anchorRef.current?.focus({ preventScroll: true }) }}
          className="grid h-11 w-11 place-items-center rounded-xl text-slate-600 hover:bg-slate-100 hover:text-slate-900"
          title="Cerrar (Esc)"
        >
          <X className="w-4 h-4" />
        </button>
      </div>

      {/* Search */}
      <div className="border-b border-slate-100 px-3 pb-3">
        <div className="relative">
          <Search className="absolute left-2 top-1/2 -translate-y-1/2 w-3.5 h-3.5 text-slate-500 pointer-events-none" />
          <input
            autoFocus
            type="text"
            value={query}
            onChange={e => {
              const next = e.target.value
              setQuery(next)
              if (!next) setDebouncedQuery('')
              setActiveIdx(0)
            }}
            onKeyDown={handleKey}
            placeholder="Buscar campo…"
            aria-label="Buscar campo"
            className="h-11 w-full rounded-xl border border-slate-200 bg-slate-50 pl-8 pr-8 text-sm text-slate-900 outline-none placeholder:text-slate-500 focus:border-emerald-600 focus:bg-white focus:ring-2 focus:ring-emerald-600/10"
          />
          {queryPending && <Loader2 className="absolute right-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-slate-500" aria-label="Buscando campos" />}
        </div>
      </div>

      {/* List */}
      <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-1.5 [scrollbar-width:thin]" aria-busy={queryPending}>
        {filtered.length === 0 ? (
          <div className="px-4 py-8 text-center text-xs text-slate-500">
            No se encontraron campos para <span className="break-words font-medium text-slate-800">«{debouncedQuery}»</span>
          </div>
        ) : (
          filtered.map(cat => {
            const isCollapsed = debouncedQuery.trim() ? false : (collapsed[cat.label] ?? !(CATEGORY_DEFAULT_OPEN[cat.label] ?? true))
            return (
              <div key={cat.label} className="mb-0.5">
                <button
                  type="button"
                  aria-expanded={!isCollapsed}
                  disabled={!!debouncedQuery.trim()}
                  onClick={() => setCollapsed(c => ({ ...c, [cat.label]: !isCollapsed }))}
                  className="flex min-h-11 w-full items-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-slate-600 enabled:hover:bg-slate-50"
                >
                  {isCollapsed
                    ? <ChevronRight className="w-3 h-3" />
                    : <ChevronDown className="w-3 h-3" />}
                  <span>{cat.label}</span>
                  <span className="ml-auto text-slate-600 font-normal normal-case tracking-normal">{cat.fields.length}</span>
                </button>
                {!isCollapsed && cat.fields.map(field => {
                  const idx = runningIdx++
                  const Icon = iconForField(field)
                  const isActive = idx === activeIdx
                  const hint = fieldContextHint(field.key)
                  return (
                    <button
                      type="button"
                      disabled={queryPending}
                      title={hint || field.label}
                      key={field.key}
                      ref={(el) => { itemRefs.current[idx] = el }}
                      onMouseDown={(e) => { e.preventDefault(); e.stopPropagation() }}
                      onMouseEnter={() => setActiveIdx(idx)}
                      onClick={() => onSelect(field)}
                      className={`flex min-h-11 w-full items-center gap-2.5 rounded-xl px-2.5 py-1.5 text-left disabled:opacity-60 ${
                        isActive
                          ? 'bg-emerald-50 text-emerald-900'
                          : 'text-slate-800 hover:bg-slate-50'
                      }`}
                    >
                      <span className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-lg ${
                        isActive ? 'bg-emerald-100 text-emerald-800' : 'bg-slate-100 text-slate-600'
                      }`}>
                        <Icon className="w-3.5 h-3.5" />
                      </span>
                      <span className="min-w-0 flex-1">
                        <span className="block truncate text-[13px] font-medium">{field.label}</span>
                        <span className="block truncate text-[11px] text-slate-600">
                          {hint ? (field.key === 'qr_code' ? 'Valor de texto · sin imagen' : 'Requiere datos personalizados') : field.template}
                        </span>
                      </span>
                    </button>
                  )
                })}
              </div>
            )
          })
        )}
      </div>

      {/* Footer hints */}
      <div className="hidden items-center justify-between border-t border-slate-100 bg-slate-50 px-3 py-2 text-[11px] text-slate-600 sm:flex [&_kbd]:rounded-md [&_kbd]:border [&_kbd]:border-slate-200 [&_kbd]:bg-white [&_kbd]:px-1.5 [&_kbd]:py-0.5">
        <div className="flex items-center gap-2">
          <kbd>↑↓</kbd>
          <span>navegar</span>
          <kbd>↵</kbd>
          <span>elegir</span>
        </div>
        <div className="flex items-center gap-1">
          <kbd>Esc</kbd>
          <span>cerrar</span>
        </div>
      </div>
    </div>,
    document.body,
  )
}
