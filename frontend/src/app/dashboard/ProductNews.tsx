import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { ArrowLeft, ArrowRight, ChevronDown, X } from 'lucide-react'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import type { Changelog } from './useChangelog'

type NewsProps = {
  changelog: Changelog
  version: string
  build: string
  onLoad: () => void
  onClose: () => void
}

function dateLabel(header: string) {
  const [date, version] = header.split(' · ')
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return header
  const day = new Date(date + 'T12:00:00Z')
  if (!Number.isFinite(day.getTime())) return header
  const formatted = day.toLocaleDateString('es-PE', { day: 'numeric', month: 'long', year: 'numeric', timeZone: 'UTC' })
  return version ? version + ' · ' + formatted : formatted
}

export function ProductNews({ changelog, version, build, onLoad, onClose }: NewsProps) {
  const dialog = useRef<HTMLDivElement>(null)
  const close = useRef<HTMLButtonElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const [archive, setArchive] = useState(false)
  useAccessibleDialog(true, dialog, onClose, close)

  const ready = changelog.phase === 'ready' ? changelog : null
  const summary = Boolean(ready?.summary)
  const technical = archive && ready?.technical?.length
  const sections = (technical ? ready?.technical : ready?.sections) ?? []
  const heading = summary ? 'Lo nuevo en Clarín' : technical ? 'Historial técnico' : 'Novedades'
  useEffect(() => {
    if (body.current) body.current.scrollTop = 0
    close.current?.focus({ preventScroll: true })
  }, [heading])

  return createPortal(
    <div className="app-viewport fixed inset-0 z-[240] flex items-center justify-center bg-slate-950/45 p-3 backdrop-blur-[2px] sm:p-5"
      onMouseDown={event => { if (event.target === event.currentTarget) onClose() }}>
      <div ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby="product-news-title"
        className={'animate-view-enter flex max-h-[min(90dvh,46rem)] w-full flex-col overflow-hidden rounded-3xl bg-white text-slate-900 shadow-2xl outline-none motion-reduce:animate-none ' + (summary ? 'max-w-md' : 'max-w-xl')}>
        <header className="relative shrink-0 px-6 pb-4 pt-6 sm:px-8 sm:pt-7">
          <p className="text-xs font-semibold tracking-wide text-emerald-700">Versión {ready?.version || version}</p>
          <h2 id="product-news-title" className="mt-1.5 pr-7 text-2xl font-semibold tracking-tight">{heading}</h2>
          <button ref={close} type="button" aria-label="Cerrar novedades" onClick={onClose}
            className="absolute right-3 top-3 grid h-11 w-11 place-items-center rounded-full text-slate-500 transition-colors hover:bg-slate-100 focus-visible:outline-emerald-600">
            <X className="h-5 w-5" />
          </button>
        </header>
        <div ref={body} className="min-h-0 overflow-y-auto overscroll-contain px-6 pb-1 sm:px-8">
          {changelog.phase === 'loading' ? <p role="status" className="py-8 text-center text-sm">Cargando novedades…</p>
            : changelog.phase === 'error' ? (
              <div role="alert" className="py-6 text-center text-sm">
                No se pudieron cargar las novedades.
                <button type="button" onClick={onLoad} className="mx-auto mt-2 block min-h-11 px-4 font-semibold text-emerald-700">Reintentar</button>
              </div>
            ) : !sections.length ? <p role="status" className="py-8 text-sm text-slate-600">Aún no hay novedades publicadas.</p>
              : sections.map((section, index) => {
                const content = <div className="space-y-4 pb-4 pt-1">
                  {section.builds.map((item, i) => (
                    <section key={i} className="break-words">
                      <h3 className="text-[15px] font-semibold leading-6">{item.title}</h3>
                      <ul className={'mt-0.5 space-y-1 text-sm leading-[1.5] text-slate-600 ' + (item.items.length > 1 ? 'list-disc pl-4 marker:text-emerald-600' : '')}>
                        {item.items.map((entry, j) => <li key={j}>{entry.text}</li>)}
                      </ul>
                    </section>
                  ))}
                </div>
                return summary ? <div key={index}>{content}</div> : (
                  <details key={heading + index} open={index === 0} className="group border-t border-slate-100">
                    <summary className="flex min-h-12 cursor-pointer list-none items-center justify-between gap-3 py-2 text-sm font-medium text-slate-700 focus-visible:outline-emerald-600">
                      {dateLabel(section.date)}
                      <ChevronDown className="h-4 w-4 shrink-0 text-slate-400 group-open:rotate-180" />
                    </summary>
                    {content}
                  </details>
                )
              })}
          {!summary && ready && <p className="break-all border-t border-slate-100 py-4 text-xs text-slate-500">Compilación {build}</p>}
        </div>
        <footer className="flex shrink-0 flex-wrap items-center justify-between gap-1 border-t border-slate-100 px-5 py-3 sm:px-7">
          {summary ? (
            <button type="button" onClick={onLoad} className="inline-flex min-h-11 items-center gap-2 rounded-xl px-1 text-sm font-medium text-slate-600 hover:text-slate-950">
              Ver historial <ArrowRight className="h-4 w-4" />
            </button>
          ) : ready?.technical?.length ? (
            <button type="button" onClick={() => setArchive(!archive)} className="inline-flex min-h-11 items-center gap-1 rounded-xl px-1 text-sm font-medium text-slate-600 hover:text-slate-950">
              {archive ? <><ArrowLeft className="h-4 w-4" /> Novedades</> : 'Historial técnico'}
            </button>
          ) : null}
          <button type="button" onClick={onClose}
            className="ml-auto min-h-11 rounded-full bg-slate-900 px-5 text-sm font-semibold text-white transition-colors hover:bg-slate-700 focus-visible:outline-emerald-600">
            {summary ? 'Entendido' : 'Cerrar'}
          </button>
        </footer>
      </div>
    </div>, document.body,
  )
}
