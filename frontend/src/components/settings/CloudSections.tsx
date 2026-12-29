'use client'

import { useId } from 'react'

const sections = ['Números', 'Plantillas', 'Actividad'] as const
export type CloudSection = typeof sections[number]

export function CloudSections({ active, onSelect, lines, templates }: {
  active: CloudSection
  onSelect: (section: CloudSection) => void
  lines: number
  templates: number
}) {
  const group = useId()
  return <nav className="flex gap-4 overflow-x-auto border-b border-slate-200 sm:gap-6" aria-label="Secciones de WhatsApp">
    {sections.map((tab, index) => {
      const count = tab === 'Números' ? lines : tab === 'Plantillas' ? templates : undefined
      const id = group + '-' + index
      return <div key={tab} className={`relative flex items-center gap-1.5 border-b-2 transition-colors ` +
        (tab === active ? 'border-emerald-700 text-emerald-800' : 'border-transparent text-slate-600 hover:text-slate-800')}>
        <button type="button" onClick={() => onSelect(tab)} aria-pressed={active === tab}
          aria-describedby={count !== undefined ? id : undefined}
          className="min-h-11 text-[13px] font-medium after:absolute after:inset-0 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-emerald-700">
          {tab}
        </button>
        {count !== undefined && <span id={id} className="pointer-events-none hidden rounded-full bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600 sm:inline">
          <span className="sr-only">Total </span>{count}
        </span>}
      </div>
    })}
  </nav>
}
