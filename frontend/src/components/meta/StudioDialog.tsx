'use client'

import { useEffect, useId, useRef, type ReactNode } from 'react'
import { X } from 'lucide-react'

interface StudioDialogProps {
  title: string
  caption?: string
  children: ReactNode
  onClose: () => void
  busy?: boolean
  wide?: boolean
  footer?: ReactNode
  returnFocus?: Element | null
}

/** The browser provides focus containment, inert background and Escape. */
export function StudioDialog({ title, caption, children, busy, onClose, wide, footer, returnFocus }: StudioDialogProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const titleID = useId()
  useEffect(() => {
    const opener = returnFocus instanceof HTMLElement ? returnFocus : document.activeElement as HTMLElement | null
    const dialog = ref.current!
    dialog.showModal()
    if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      dialog.animate?.([{ opacity: 0, transform: 'translateY(5px)' }, { opacity: 1, transform: 'translateY(0)' }], { duration: 160, easing: 'ease-out' })
    }
    return () => {
      dialog.close()
      if (opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [returnFocus])
  return (
    <dialog ref={ref} aria-labelledby={titleID} onCancel={event => { event.preventDefault(); if (!busy) onClose() }}
      className={`m-auto w-[calc(100%-1.5rem)] overflow-hidden rounded-2xl bg-white p-0 text-sm text-slate-800 shadow-2xl backdrop:bg-slate-950/35 ${wide ? 'max-w-3xl' : 'max-w-md'}`}>
      <div className="flex max-h-[calc(100dvh-3rem)] flex-col">
        <header className="flex shrink-0 items-start gap-3 border-b border-slate-100 py-3 pl-5 pr-2.5">
          <div className="my-auto min-w-0 flex-1">
            <h2 id={titleID} className="text-base font-semibold leading-6 text-slate-900">{title}</h2>
            {caption && <p className="mt-0.5 truncate text-xs text-slate-500">{caption}</p>}
          </div>
          <button type="button" onClick={onClose} disabled={busy} className="flex size-11 shrink-0 items-center justify-center rounded-full text-slate-500 hover:bg-slate-100 disabled:opacity-40" aria-label="Cerrar">
            <X className="size-5" aria-hidden />
          </button>
        </header>
        <div className="min-h-0 overflow-y-auto overscroll-contain p-4 sm:p-5">{children}</div>
        {footer && <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-slate-100 px-4 py-3">{footer}</footer>}
      </div>
    </dialog>
  )
}

export const studioField = 'min-h-11 w-full min-w-0 rounded-xl border border-slate-200 bg-white px-3 py-2 text-sm font-normal text-slate-900 outline-none placeholder:text-slate-400 focus:border-emerald-600 focus:ring-2 focus:ring-emerald-600/10 disabled:bg-slate-50'
export const studioButton = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl px-3.5 py-2 text-sm font-medium transition-colors duration-150 motion-reduce:transition-none disabled:cursor-not-allowed disabled:opacity-50'
export const studioPrimary = studioButton + ' bg-emerald-700 text-white hover:bg-emerald-800'
export const studioSecondary = studioButton + ' border border-slate-200 bg-white text-slate-700 hover:bg-slate-50'
export const studioQuiet = studioButton + ' text-slate-600 hover:bg-slate-100'
