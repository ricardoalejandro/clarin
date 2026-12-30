'use client'

import { useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { AlertCircle, Check, ChevronDown, Facebook, Infinity as Meta, Instagram, Loader2, Search } from 'lucide-react'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { StudioDialog, studioField } from './StudioDialog'
import type { Platform } from './model'

export const panel = 'min-w-0 rounded-2xl border border-slate-200 bg-white shadow-[0_1px_3px_rgba(15,23,42,.03)]'
export const field = 'block min-w-0 text-[13px] font-medium leading-5 text-slate-800'
export const subtle = 'text-[13px] font-normal leading-5 text-slate-500'
export const iconButton = 'inline-flex size-11 shrink-0 items-center justify-center rounded-xl text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-800 disabled:opacity-40 motion-reduce:transition-none'
export const flexLine = 'flex items-center gap-2'

export function InlineError({ message }: { message?: string }) {
  if (!message) return null
  return <div role="alert" className="flex min-w-0 items-start gap-2 rounded-xl bg-rose-50 px-3 py-2.5 text-[13px] leading-5 text-rose-800">
    <AlertCircle size={16} className="mt-0.5 shrink-0" aria-hidden />
    <span className="[overflow-wrap:anywhere]">{message}</span>
  </div>
}
export function Spinner() { return <Loader2 size={16} aria-hidden className="shrink-0 animate-spin motion-reduce:animate-none" /> }

export function NetworkIcon({ platform, small }: { platform: Platform | 'ads'; small?: boolean }) {
  const Icon = platform === 'facebook' ? Facebook : platform === 'instagram' ? Instagram : Meta
  return <span className={`inline-flex shrink-0 items-center justify-center rounded-full ` + (small ? 'size-5 ' : 'size-9 ') +
    (platform === 'instagram' ? 'bg-gradient-to-tr from-amber-400 via-pink-600 to-violet-600 text-white' :
      platform === 'facebook' ? 'bg-[#0866ff] text-white' : 'bg-blue-50 text-blue-600') }>
    <Icon size={small ? 13 : 21} strokeWidth={platform === 'ads' ? 2.5 : 2} fill={platform === 'facebook' ? 'currentColor' : 'none'} aria-hidden />
  </span>
}

type Option = { value: string; label: string; hint?: string; icon?: ReactNode }
export function Picker({ title, value, options, onChange, placeholder, disabled, clearable }: {
  title: string; value: string; options: Option[]; onChange: (value: string) => void; placeholder: string; disabled?: boolean; clearable?: boolean
}) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [term, reset] = useDebouncedValue(search)
  const [max, setMax] = useState(50)
  const current = options.find(row => row.value === value)
  const id = useId()
  const list = useRef<HTMLDivElement>(null)
  const matching = useMemo(() => {
    const normalize = (s: string) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '')
    const q = normalize(term.trim())
    return q ? options.filter(opt => normalize(opt.label + ' ' + (opt.hint || '') + ' ' + opt.value).includes(q)) : options
  }, [options, term])
  const close = () => { setSearch(''); reset(''); setOpen(false); setMax(50) }
  useEffect(() => { list.current?.scrollTo?.(0, 0) }, [term])
  return <>
    <button type="button" aria-label={title + ' · ' + (current?.label || placeholder)} aria-haspopup="dialog" aria-expanded={open} disabled={disabled}
      onClick={() => setOpen(true)} className={studioField + ' flex items-center gap-2 text-left hover:border-slate-300'}>
      {current?.icon}<span className="min-w-0 flex-1 truncate">{current?.label || placeholder}</span>
      <ChevronDown className="shrink-0 text-slate-500" size={16} aria-hidden />
    </button>
    {open && <StudioDialog onClose={close} title={title}>
      {options.length > 7 && <div className="relative mb-2">
        <Search aria-hidden size={16} className="absolute left-3 top-3.5 text-slate-400" />
        <input aria-label={'Buscar en ' + title} autoFocus type="search" value={search} onChange={e => { setSearch(e.target.value); setMax(50) }}
          className={studioField + ' !pl-9'} placeholder="Buscar…" aria-controls={id} />
      </div>}
      <div id={id} ref={list} className="max-h-[min(56dvh,420px)] space-y-0.5 overflow-y-auto overscroll-contain" aria-busy={term !== search}
        onKeyDown={event => {
          if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault()
            const buttons = Array.from(list.current?.querySelectorAll('button') || [])
            const next = buttons.indexOf(event.target as HTMLButtonElement) + (event.key === 'ArrowDown' ? 1 : -1)
            buttons.at(next % buttons.length)?.focus()
          }
        }}>
        {clearable && !search && <button type="button" onClick={() => { onChange(''); close() }} className="min-h-11 w-full rounded-xl px-3 text-left text-sm text-slate-500 hover:bg-slate-50">Sin seleccionar</button>}
        {matching.slice(0, max).map(row => <button type="button" key={row.value} aria-pressed={row.value === value}
          onClick={() => { onChange(row.value); close() }} disabled={term !== search}
          className={'flex min-h-11 w-full items-center gap-2.5 rounded-xl px-3 py-2 text-left text-sm transition-colors motion-reduce:transition-none ' +
            (row.value === value ? 'bg-emerald-50 text-emerald-800' : 'text-slate-800 hover:bg-slate-50')}>
          {row.icon}<span className="min-w-0 flex-1 break-words">{row.label}
            {row.hint && <span className="block text-xs text-slate-500">{row.hint}</span>}</span>
          {row.value === value && <Check size={16} aria-hidden className="shrink-0" />}
        </button>)}
        {matching.length > max && <button type="button" className="min-h-11 w-full text-sm font-medium text-emerald-700" onClick={() => setMax(v => v + 50)}>Mostrar más</button>}
        {!matching.length && <p className="p-3 text-center text-sm text-slate-500">Sin coincidencias</p>}
      </div>
    </StudioDialog>}
  </>
}
