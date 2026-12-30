'use client'

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Loader2, Search, X } from 'lucide-react'
import type { TaskFolder, TaskList } from '@/types/task'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { TaskContainerIcon } from './TaskContainerAppearance'
import { TASK_OVERLAY_LAYERS } from './taskOverlayLayers'
import { TaskRemoteListPicker } from './TaskRemoteHierarchyPicker'
import { useTaskPickerPosition } from './useTaskPickerPosition'
import { useTaskPickerKeyboard } from './useTaskPickerKeyboard'

export interface TaskSelectOption {
  value: string
  label: string
  description?: string
  group?: string
  leading?: ReactNode
  badge?: string
  disabled?: boolean
}

export function TaskSelectPicker({ value, options, onChange, placeholder = 'Selecciona una opción', label = 'Seleccionar opción', searchable = false, disabled = false, className = '' }: {
  value: string
  options: TaskSelectOption[]
  onChange: (value: string) => void
  placeholder?: string
  label?: string
  searchable?: boolean
  disabled?: boolean
  className?: string
}) {
  const triggerRef = useRef<HTMLButtonElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [debouncedQuery, setDebouncedQuery] = useDebouncedValue(query)
  const inputRef = useRef<HTMLInputElement>(null)
  const selected = options.find(option => option.value === value)
  const visible = useMemo(() => {
    const needle = debouncedQuery.trim().toLocaleLowerCase('es')
    return options.filter(option => !needle || `${option.label} ${option.description || ''} ${option.group || ''}`.toLocaleLowerCase('es').includes(needle))
  }, [debouncedQuery, options])
  const style = useTaskPickerPosition(open, triggerRef)
  const close = () => { setOpen(false); requestAnimationFrame(() => triggerRef.current?.focus()) }
  const choose = (option: TaskSelectOption) => {
    if (disabled || option.disabled) return
    if (option.value !== value) onChange(option.value)
    close()
  }
  const searching = query !== debouncedQuery
  const { listId, optionId, activeId, highlighted, setHighlighted, onKeyDown } = useTaskPickerKeyboard(visible, searching, choose, close)
  useEffect(() => {
    if (open) listRef.current?.querySelectorAll<HTMLElement>('[role="option"]')[highlighted]?.scrollIntoView?.({ block: 'nearest' })
  }, [open, highlighted, visible])
  useEffect(() => {
    if (!open) return
    setQuery('')
    setDebouncedQuery('')
    setHighlighted(Math.max(0, options.findIndex(option => option.value === value)))
    if (!searchable) requestAnimationFrame(() => listRef.current?.focus())
  }, [open, options, searchable, setDebouncedQuery, setHighlighted, value])
  let previousGroup = ''
  // Search and clear are controls next to the list, never options in it.
  const listbox = { id: listId, role: 'listbox', 'aria-label': label, 'aria-busy': searching }
  return <>
    <button ref={triggerRef} type="button" disabled={disabled} aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? listId : undefined} onClick={() => setOpen(current => !current)} className={`flex min-h-11 w-full items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 py-2 text-left text-sm outline-none transition hover:border-slate-300 focus:border-emerald-400 focus:ring-4 focus:ring-emerald-100 disabled:opacity-50 ${className}`}><span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-50 text-slate-500">{selected?.leading || <Search className="h-3.5 w-3.5" />}</span><span className="min-w-0 flex-1"><span className={`block truncate font-semibold ${selected ? 'text-slate-700' : 'text-slate-400'}`}>{selected?.label || placeholder}</span>{selected?.description && <span className="block truncate text-[10px] text-slate-400">{selected.description}</span>}</span>{selected?.badge && <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[9px] font-bold text-slate-500">{selected.badge}</span>}<ChevronDown className={`h-4 w-4 text-slate-400 transition ${open ? 'rotate-180' : ''}`} /></button>
    {open && typeof document !== 'undefined' && createPortal(<>
      <button type="button" aria-label={`Cerrar ${label}`} data-task-picker-backdrop className="fixed inset-0 cursor-default" style={{ zIndex: TASK_OVERLAY_LAYERS.pickerBackdrop }} onMouseDown={close} />
      <div ref={listRef} data-task-select-picker-portal {...(!searchable && listbox)} aria-activedescendant={searchable ? undefined : activeId} tabIndex={-1} style={{ ...style, zIndex: TASK_OVERLAY_LAYERS.picker }} onKeyDown={onKeyDown} className="fixed flex flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white p-1.5 shadow-2xl shadow-slate-900/15 outline-none">
        {searchable && <div className="mb-1 flex items-center gap-2 rounded-xl bg-slate-50 px-3">
          <Search className="h-4 w-4 text-slate-400" />
          <input ref={inputRef} autoFocus role="combobox" aria-label="Buscar una opción" aria-expanded={open} aria-controls={listId} aria-activedescendant={activeId} aria-autocomplete="list" value={query} onChange={event => { const next = event.target.value; setQuery(next); if (!next) setDebouncedQuery(''); setHighlighted(0) }} placeholder="Buscar…" className="min-w-0 flex-1 bg-transparent py-2.5 text-sm outline-none" />
          {searching && <Loader2 aria-label="Esperando para buscar" className="h-3.5 w-3.5 animate-spin text-emerald-500" />}
          {query && <button type="button" aria-label="Limpiar búsqueda" onClick={() => { setQuery(''); setDebouncedQuery(''); setHighlighted(0); inputRef.current?.focus() }} className="text-slate-400"><X className="h-3.5 w-3.5" /></button>}
        </div>}
        <div {...(searchable && listbox)} className="min-h-0 overflow-y-auto">
          {visible.map((option, index) => {
            const showGroup = Boolean(option.group && option.group !== previousGroup)
            previousGroup = option.group || previousGroup
            return <div key={option.value}>
              {showGroup && <div className="px-3 pb-1 pt-2 text-[9px] font-black uppercase tracking-[0.14em] text-slate-400">{option.group}</div>}
              <button id={optionId(index)} type="button" role="option" aria-selected={option.value === value} disabled={disabled || option.disabled} onMouseEnter={() => { if (!searching) setHighlighted(index) }} onClick={() => choose(option)} className={`flex w-full items-center gap-3 rounded-xl px-3 py-2.5 text-left disabled:opacity-40 ${highlighted === index ? 'bg-emerald-50' : 'hover:bg-slate-50'}`}>
                <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-white text-slate-500 shadow-sm">{option.leading}</span>
                <span className="min-w-0 flex-1"><span className="block truncate text-sm font-semibold text-slate-700">{option.label}</span>{option.description && <span className="block truncate text-[10px] text-slate-400">{option.description}</span>}</span>
                {option.badge && <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[9px] font-bold text-slate-500">{option.badge}</span>}
                {option.value === value && <Check className="h-4 w-4 text-emerald-600" />}
              </button>
            </div>
          })}
          {!visible.length && <div className="p-6 text-center text-xs text-slate-400">Sin resultados</div>}
        </div>
      </div>
    </>, document.body)}
  </>
}

export function TaskListPicker({ value, lists, folders, environmentId, selectedLabel, selectedDescription, onChange, onItemsLoaded, disabled, compact, className }: {
  value: string
  lists: TaskList[]
  folders?: TaskFolder[]
  environmentId?: string
  compact?: boolean
  selectedLabel?: string
  selectedDescription?: string
  onChange: (value: string, list?: TaskList) => void
  onItemsLoaded?: (lists: TaskList[], folders: TaskFolder[]) => void
  disabled?: boolean
  className?: string
}) {
  const remoteEnvironmentID = environmentId || lists.find(list => list.environment_id)?.environment_id || ''
  if (remoteEnvironmentID) {
    return <TaskRemoteListPicker compact={compact} environmentId={remoteEnvironmentID} value={value} initialLists={lists} initialFolders={folders} selectedLabel={selectedLabel} selectedDescription={selectedDescription} onChange={onChange} onItemsLoaded={onItemsLoaded} disabled={disabled} className={className} />
  }
  const folderByID = new Map((folders || []).map(folder => [folder.id, folder]))
  const options = [...lists].sort((a, b) => Number(Boolean(b.is_default)) - Number(Boolean(a.is_default)) || a.sort_order - b.sort_order).map(list => {
    const folder = list.folder_id ? folderByID.get(list.folder_id) : undefined
    return { value: list.id, label: list.name, group: list.is_default ? 'Bandeja general' : folder ? folder.name : 'Listas independientes', description: folder ? `${folder.name} / ${list.name}` : list.is_default ? 'Lista fija de la cuenta' : 'Nivel principal', leading: <span style={{ color: list.color }}><TaskContainerIcon value={list.icon || (list.is_default ? 'inbox' : 'list')} className="h-4 w-4" /></span>, badge: list.is_default ? 'BASE' : undefined }
  })
  return <TaskSelectPicker value={value} options={options} onChange={onChange} placeholder="Selecciona una lista" label="Seleccionar lista" searchable disabled={disabled} className={compact ? `!py-1 !text-xs [&>span>span:nth-child(2)]:sr-only ${className || ''}` : className} />
}
