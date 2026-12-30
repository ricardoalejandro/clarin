'use client'

import { useRef } from 'react'
import { Loader2 } from 'lucide-react'

interface Props {
  id: string
  mode: 'manual' | 'automatic'
  inputValue: string
  canonicalManualValue: number
  effectiveProgress: number
  completed: boolean
  disabled?: boolean
  pending?: boolean
  error?: string
  subtaskDone?: number
  subtaskCount?: number
  onModeChange: (mode: 'manual' | 'automatic') => void
  onInputChange: (value: string) => void
  onCommit: () => void
  onReset: () => void
  onFocus?: () => void
}

export default function TaskProgressControl({ id, mode, inputValue, canonicalManualValue, effectiveProgress, completed, disabled = false, pending = false, error = '', subtaskDone = 0, subtaskCount = 0, onModeChange, onInputChange, onCommit, onReset, onFocus }: Props) {
  const skipBlurRef = useRef(false)
  const previewValue = /^\d+$/.test(inputValue.trim()) ? Math.min(100, Number(inputValue.trim())) : canonicalManualValue

  const percentage = completed ? 100 : mode === 'automatic' ? effectiveProgress : previewValue

  return <div className="space-y-2 text-xs font-semibold text-slate-600">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <span className="mr-auto">Progreso</span>
      <div className="flex rounded-xl bg-slate-100 p-1" role="group" aria-label="Fuente del progreso">
        {(['manual', 'automatic'] as const).map(nextMode => <button key={nextMode} type="button" disabled={disabled || pending || completed} aria-pressed={mode === nextMode} onClick={() => onModeChange(nextMode)} className={`min-h-8 rounded-lg px-2.5 py-1 text-xs font-semibold transition [@media(pointer:coarse)]:min-h-11 disabled:cursor-not-allowed disabled:opacity-50 ${mode === nextMode ? 'bg-white text-emerald-700 shadow-sm' : 'text-slate-600 hover:text-slate-700'}`}>{nextMode === 'manual' ? 'Manual' : 'Automático'}</button>)}
      </div>
      {completed ? <span className="text-emerald-700" title="Al reabrir se conserva el último porcentaje manual.">100% completado</span> : mode === 'automatic' ?
        <div className="text-right leading-4">
          <span className="block text-emerald-700">{effectiveProgress}% calculado</span>
          <span className="block text-[11px] font-medium text-slate-500">{subtaskDone}/{subtaskCount} subtareas</span>
        </div> :
        <div className={`flex min-h-10 w-20 shrink-0 items-center rounded-xl border bg-white px-2 focus-within:ring-2 [@media(pointer:coarse)]:min-h-11 ${error ? 'border-rose-300 focus-within:ring-rose-100' : 'border-slate-200 focus-within:border-emerald-300 focus-within:ring-emerald-100'}`}>
          <input id={id} aria-label="Porcentaje manual" aria-invalid={Boolean(error)} aria-describedby={error ? `${id}-error` : undefined} type="number" min="0" max="100" step="1" inputMode="numeric" value={inputValue} disabled={disabled || pending} onFocus={onFocus} onChange={event => onInputChange(event.target.value)} onBlur={() => { if (skipBlurRef.current) { skipBlurRef.current = false; return }; onCommit() }} onKeyDown={event => { if (event.nativeEvent.isComposing) return; if (event.key === 'Enter' && !event.metaKey && !event.ctrlKey) { event.preventDefault(); event.currentTarget.blur() } else if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); skipBlurRef.current = true; onReset(); event.currentTarget.blur() } }} className="min-w-0 flex-1 appearance-none bg-transparent text-right text-base font-black text-emerald-700 outline-none disabled:opacity-50 [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none" />
          <span className="ml-1 text-sm font-bold text-slate-600">%</span>{pending && <Loader2 aria-label="Guardando progreso" className="ml-2 h-3.5 w-3.5 animate-spin text-emerald-600" />}
        </div>}
    </div>
    <div role="progressbar" aria-label="Progreso" aria-valuenow={percentage} className="h-1 overflow-hidden rounded-full bg-slate-100">
      <div className="h-full rounded-full bg-emerald-600 transition-[width] motion-reduce:transition-none" style={{ width: `${percentage}%` }} />
    </div>
    {mode === 'manual' && !completed && error && <p id={`${id}-error`} role="alert" className="text-xs font-semibold text-rose-600">{error}</p>}
  </div>
}
