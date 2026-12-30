'use client'

import { useState, useEffect, useLayoutEffect, useCallback, useRef, useSyncExternalStore } from 'react'
import { X, FileText, Download, Loader2, Package, CheckSquare, Square } from 'lucide-react'
import { api } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { prepareDocumentRecipients, type DocumentFieldIssue } from '@/lib/documents/prepareDocumentRecipients'
import { useDocumentLibrary } from '@/lib/documents/useDocumentLibrary'
import type { DocumentTemplate } from '@/types/document'
import type { Lead } from '@/types/contact'
import {
  generateBulk,
  packageAsZip,
  downloadBlob,
  type RenderOptions,
  type BulkProgress,
} from '@/utils/documentGeneration'

type OutputMode = 'zip-individual'

interface Props {
  leads: Lead[]
  onClose: () => void
}

const BATCH_LIMIT = 50

// A live page can briefly include the same opportunity twice. Distinct
// opportunities for a shared contact still need their own copies.
function batchRows(leads: Lead[]) {
  const rows = new Map<string, Lead>()
  for (const lead of leads) {
    if (!rows.has(lead.id)) rows.set(lead.id, lead)
    if (rows.size === BATCH_LIMIT) break
  }
  return Array.from(rows.values())
}

function batchSelection(rows: Lead[]) {
  return new Map(rows.map(lead => [lead.id, lead.contact_id] as const))
}

export default function BulkGenerateDocumentModal(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope)) return null
  return <DocumentBatch key={scope} {...props} />
}

function DocumentBatch({ leads, onClose }: Props) {
  const library = useDocumentLibrary()
  const { templates, loading } = library
  const generation = useRef<AbortController | null>(null)
  useEffect(() => () => { generation.current?.abort() }, [])

  // Close on Escape — stop propagation so parent handlers don't fire
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation()
        e.stopImmediatePropagation()
        onClose()
      }
    }
    document.addEventListener('keydown', h, true)
    return () => document.removeEventListener('keydown', h, true)
  }, [onClose])
  const [selectedTemplate, setSelectedTemplate] = useState<DocumentTemplate | null>(null)
  const [step, setStep] = useState<'template' | 'options' | 'generating'>('template')

  // Options — PNG HD is fixed; only the output packaging is configurable.
  const [outputMode] = useState<OutputMode>('zip-individual')

  const rows = batchRows(leads)
  const [selection, setSelection] = useState(() => batchSelection(rows))
  const [selectionChanged, setSelectionChanged] = useState(false)
  const isSelected = (lead: Lead) => selection.has(lead.id) && selection.get(lead.id) === lead.contact_id
  const selectedLeads = rows.filter(isSelected)
  const allSelected = rows.length > 0 && selectedLeads.length === rows.length

  // Progress
  const [progress, setProgress] = useState<BulkProgress | null>(null)
  const [error, setError] = useState('')
  const [issue, setIssue] = useState<DocumentFieldIssue | null>(null)

  // Never generate for a row that has disappeared, moved beyond the visible
  // limit, or been reassigned to another contact while the modal was open.
  useLayoutEffect(() => {
    if (selectedLeads.length === selection.size) return
    generation.current?.abort()
    setSelection(batchSelection(selectedLeads))
    setSelectionChanged(true)
    setIssue(null)
    setError('')
    setProgress(null)
    setStep(current => current === 'generating' ? 'options' : current)
  }, [selectedLeads, selection.size])

  const toggleLead = (lead: Lead) => {
    setSelection(prev => {
      const next = new Map(prev)
      if (next.has(lead.id)) next.delete(lead.id)
      else next.set(lead.id, lead.contact_id)
      return next
    })
  }

  const toggleAll = () => {
    setSelection(batchSelection(allSelected ? [] : rows))
  }

  const failed = selectedLeads.filter(lead => issue?.failures.has(lead.id))
  const available = selectedLeads.filter(lead => lead.contact_id && issue?.values.has(lead.contact_id))

  const handleGenerate = useCallback(async () => {
    if (!selectedTemplate || selectedLeads.length === 0) return

    generation.current?.abort()
    const controller = new AbortController(); generation.current = controller
    const identity = getAuthScope()
    const current = () => !controller.signal.aborted && generation.current === controller && identity === getAuthScope()
    setSelectionChanged(false)
    setProgress(null)
    setError('')
    setStep('generating')
    // Fetch full template with canvas_json (List endpoint omits it)
    let fullTemplate: typeof selectedTemplate
    try {
      const fullRes = await api<{ template: typeof selectedTemplate }>(`/api/document-templates/${selectedTemplate.id}`, { signal: controller.signal })
      if (!current()) return
      if (!fullRes.success || !fullRes.data?.template) {
        setError('Error al cargar la plantilla completa')
        setStep('options')
        return
      }
      fullTemplate = fullRes.data.template
    } catch {
      if (!current()) return
      setError('Error al cargar la plantilla completa')
      setStep('options')
      return
    }

    try {
      const prepared = await prepareDocumentRecipients(fullTemplate, selectedLeads, controller.signal, issue)
      if (!current()) return
      setIssue(prepared.issue)
      // Never silently download a partial ZIP. Let the user retry the failed
      // contacts or explicitly narrow the selection to complete documents.
      if (prepared.issue) {
        setStep('options')
        return
      }

      const opts: RenderOptions = {
        format: 'png',
        scale: 4, // HD (~200 DPI)
        signal: controller.signal,
      }

      const onProgress = (p: BulkProgress) => {
        if (!current()) throw new DOMException('Solicitud cancelada', 'AbortError')
        setProgress(p)
      }

      const templateName = fullTemplate.name.replace(/[^a-zA-Z0-9áéíóúñÁÉÍÓÚÑ\s_-]/g, '').replace(/\s+/g, '_')

      const results = await generateBulk(fullTemplate, prepared.recipients, opts, onProgress)
      if (!current()) return
      if (results.length === 1) {
        downloadBlob(results[0].blob, results[0].filename)
      } else {
        const zipBlob = await packageAsZip(results)
        if (!current()) return
        downloadBlob(zipBlob, `${templateName}_${results.length}_documentos.zip`)
      }

      onClose()
    } catch (err) {
      if (!current()) return
      console.error('Bulk generation error:', err)
      setError('Error al generar documentos')
      setStep('options')
    }
  }, [selectedTemplate, selectedLeads, onClose, issue])

  const handleCancel = () => {
    generation.current?.abort()
    setStep('options')
    setProgress(null)
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 backdrop-blur-sm" onClick={onClose}>
      <div
        className="bg-white rounded-2xl shadow-2xl w-full max-w-xl mx-4 max-h-[85vh] overflow-hidden flex flex-col"
        onClick={e => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-100">
          <div className="flex items-center gap-2.5">
            <div className="w-8 h-8 bg-emerald-100 rounded-lg flex items-center justify-center">
              <Package className="w-4 h-4 text-emerald-600" />
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-800">Generación Masiva de Documentos</h3>
              <p className="text-xs text-slate-500">{leads.length} lead{leads.length !== 1 ? 's' : ''} disponible{leads.length !== 1 ? 's' : ''}</p>
            </div>
          </div>
          <button onClick={onClose} aria-label="Cerrar" className="p-1.5 hover:bg-slate-100 rounded-lg transition">
            <X className="w-4 h-4 text-slate-400" />
          </button>
        </div>

        {/* Content */}
        <div className="flex-1 overflow-y-auto p-5 space-y-4">
          {step === 'template' && <div className="space-y-2">
            <input aria-label="Buscar plantillas" value={library.query} maxLength={256} onChange={e => library.setQuery(e.target.value)} placeholder="Buscar plantillas" className="min-h-11 w-full rounded-xl border border-slate-200 px-3 text-sm" />
            {library.pending && <p role="status" className="text-xs text-slate-500">Buscando…</p>}
            {library.error && <div role="alert" className="text-sm text-rose-700">{library.error}<button onClick={() => void library.retry()} className="ml-2 min-h-11 underline">Reintentar</button></div>}
            {library.cursor && <button disabled={loading} onClick={() => void library.loadMore()} className="min-h-11 rounded-xl border border-slate-200 px-3 text-sm disabled:opacity-40">Cargar más plantillas</button>}
          </div>}
          {step === 'template' && loading && !templates.length ? (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="w-6 h-6 text-emerald-500 animate-spin" />
            </div>
          ) : step === 'generating' ? (
            /* Progress */
            <div className="py-8 space-y-4">
              <div className="text-center">
                <Loader2 className="w-8 h-8 text-emerald-500 animate-spin mx-auto mb-3" />
                <p className="text-sm font-medium text-slate-700">Generando documentos...</p>
                {progress && (
                  <p className="text-xs text-slate-500 mt-1">
                    {progress.current} de {progress.total} — {progress.leadName}
                  </p>
                )}
              </div>
              {progress && (
                <div className="w-full bg-slate-100 rounded-full h-2 overflow-hidden">
                  <div
                    className="bg-emerald-500 h-full rounded-full transition-all duration-300"
                    style={{ width: `${(progress.current / progress.total) * 100}%` }}
                  />
                </div>
              )}
              <button
                onClick={handleCancel}
                className="w-full px-4 py-2 text-sm text-slate-600 hover:bg-slate-100 rounded-lg transition"
              >
                Cancelar
              </button>
            </div>
          ) : step === 'template' ? (
            /* Template selector */
            <>
              {templates.length === 0 ? (
                <div className="text-center py-10 text-slate-500">
                  <FileText className="w-10 h-10 mx-auto mb-3 text-slate-300" />
                  <p className="text-sm font-medium">No hay plantillas disponibles</p>
                </div>
              ) : (
                <div>
                  <label className="text-xs font-medium text-slate-600 mb-2 block">Seleccionar plantilla</label>
                  <div className="grid grid-cols-2 gap-2">
                    {templates.map(t => (
                      <button
                        key={t.id}
                        onClick={() => { setSelectedTemplate(t); setError('') }}
                        className={`flex flex-col items-start p-3 rounded-xl border-2 transition text-left ${
                          selectedTemplate?.id === t.id
                            ? 'border-emerald-500 bg-emerald-50'
                            : 'border-slate-200 hover:border-slate-300 hover:bg-slate-50'
                        }`}
                      >
                        {t.thumbnail_url ? (
                          <img
                            src={t.thumbnail_url}
                            alt={t.name}
                            className="w-full h-20 object-cover rounded-lg mb-2 bg-slate-100"
                          />
                        ) : (
                          <div className="w-full h-20 bg-slate-100 rounded-lg mb-2 flex items-center justify-center">
                            <FileText className="w-6 h-6 text-slate-300" />
                          </div>
                        )}
                        <span className="text-xs font-medium text-slate-700 truncate w-full">{t.name}</span>
                        {t.fields_used && t.fields_used.length > 0 && (
                          <span className="text-[10px] text-slate-400 mt-0.5">
                            {t.fields_used.length} campo{t.fields_used.length !== 1 ? 's' : ''}
                          </span>
                        )}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </>
          ) : (
            /* Options step */
            <>
              {/* Lead selection */}
              <div>
                <div className="flex items-center justify-between mb-2">
                  <label className="text-xs font-medium text-slate-600">
                    Leads seleccionados ({selectedLeads.length}/{rows.length})
                  </label>
                  <button
                    disabled={!rows.length}
                    onClick={toggleAll}
                    className="text-xs text-emerald-600 hover:text-emerald-700 font-medium"
                  >
                    {allSelected ? 'Deseleccionar todos' : 'Seleccionar todos'}
                  </button>
                </div>
                <div className="border border-slate-200 rounded-xl max-h-40 overflow-y-auto">
                  {!rows.length && <p role="status" className="p-3 text-sm text-slate-600">Ya no hay destinatarios disponibles.</p>}
                  {rows.map(l => (
                    <button
                      key={l.id}
                      aria-pressed={isSelected(l)}
                      onClick={() => toggleLead(l)}
                      className="w-full flex items-center gap-2.5 px-3 py-2 text-left hover:bg-slate-50 transition text-sm border-b border-slate-50 last:border-b-0"
                    >
                      {isSelected(l) ? (
                        <CheckSquare className="w-4 h-4 text-emerald-500 flex-shrink-0" />
                      ) : (
                        <Square className="w-4 h-4 text-slate-300 flex-shrink-0" />
                      )}
                      <span className="text-slate-700 truncate">{l.name} {l.last_name || ''}</span>
                      {issue?.failures.has(l.id) && <span className="text-xs text-amber-800" title={issue.failures.get(l.id)}>Pendiente</span>}
                      {l.phone && <span className="text-slate-400 text-xs ml-auto flex-shrink-0">{l.phone}</span>}
                    </button>
                  ))}
                </div>
                {leads.length > BATCH_LIMIT && (
                  <p className="text-[10px] text-amber-600 mt-1">Máximo {BATCH_LIMIT} leads por lote. Mostrando los primeros {BATCH_LIMIT}.</p>
                )}
                {selectionChanged && rows.length > 0 && (
                  <p role="alert" className="mt-2 text-sm text-amber-900">Cambió la lista de destinatarios. Revisa la selección antes de generar los documentos.</p>
                )}
              </div>

              {failed.length > 0 && !error && (
                <div className="rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-950">
                  <div role="alert">
                    <p className="font-medium">{failed.length === 1 ? '1 documento pendiente' : `${failed.length} documentos pendientes`}</p>
                    <p>{Array.from(new Set(failed.map(lead => issue?.failures.get(lead.id)))).join(' ')}</p>
                  </div>
                  {available.length > 0 && (
                    <button type="button" className="mt-1 min-h-11 text-left font-medium underline underline-offset-2"
                      onClick={() => setSelection(batchSelection(available))}>
                      {available.length === 1 ? 'Seleccionar solo el disponible' : `Seleccionar solo los ${available.length} disponibles`}
                    </button>
                  )}
                </div>
              )}
              {/* Format & Quality — fixed to PNG HD, ZIP output */}
              <div className="rounded-lg border border-slate-200 bg-slate-50 px-3 py-2.5 text-xs text-slate-600">
                Los documentos se generarán como <span className="font-medium text-slate-800">PNG en alta calidad</span> y se entregarán
                {' '}en un <span className="font-medium text-slate-800">archivo ZIP</span> (o descarga directa si solo seleccionaste uno).
              </div>
            </>
          )}

          {error && (
            <p role="alert" className="text-sm text-rose-800 bg-rose-50 px-3 py-2 rounded-lg">{error}</p>
          )}
        </div>

        {/* Footer */}
        {step !== 'generating' && (
          <div className="px-5 py-3 border-t border-slate-100 flex items-center justify-between">
            {step === 'options' ? (
              <button
                onClick={() => { setIssue(null); setError(''); setStep('template') }}
                className="px-4 py-2 text-sm text-slate-600 hover:bg-slate-100 rounded-lg transition"
              >
                ← Volver
              </button>
            ) : (
              <div />
            )}
            <div className="flex items-center gap-2">
              <button
                onClick={onClose}
                className="px-4 py-2 text-sm text-slate-600 hover:bg-slate-100 rounded-lg transition"
              >
                Cancelar
              </button>
              {step === 'template' ? (
                <button
                  onClick={() => setStep('options')}
                  disabled={!selectedTemplate}
                  className="flex items-center gap-2 px-4 py-2 bg-emerald-600 text-white text-sm font-medium rounded-lg hover:bg-emerald-700 transition disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  Siguiente →
                </button>
              ) : (
                <button
                  onClick={handleGenerate}
                  disabled={selectedLeads.length === 0}
                  className="flex items-center gap-2 px-4 py-2 bg-emerald-600 text-white text-sm font-medium rounded-lg hover:bg-emerald-700 transition disabled:opacity-50 disabled:cursor-not-allowed"
                >
                  <Download className="w-4 h-4" />
                  {failed.length || error ? 'Reintentar' : `Generar ${selectedLeads.length} documento${selectedLeads.length !== 1 ? 's' : ''}`}
                </button>
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  )
}
