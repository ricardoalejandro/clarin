'use client'

import { useState, useEffect, useCallback, useRef, useSyncExternalStore } from 'react'
import { X, FileText, Download, Loader2, Sparkles, ArrowLeft, Eye } from 'lucide-react'
import { api } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { prepareDocumentRecipients } from '@/lib/documents/prepareDocumentRecipients'
import { useDocumentLibrary } from '@/lib/documents/useDocumentLibrary'
import type { DocumentTemplate } from '@/types/document'
import type { Lead } from '@/types/contact'
import {
  generateForLead,
  downloadBlob,
  parseCanvasJson,
  substituteFields,
  type RenderOptions,
} from '@/utils/documentGeneration'

interface Props {
  lead: Lead
  onClose: () => void
}

export default function GenerateDocumentModal(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope)) return null
  return <DocumentPreview key={`${scope}:${props.lead.id}:${props.lead.contact_id}`} {...props} />
}

function DocumentPreview({ lead, onClose }: Props) {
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
  const [generating, setGenerating] = useState(false)
  const [error, setError] = useState('')
  const [previewUrl, setPreviewUrl] = useState<string | null>(null)
  const [previewBlob, setPreviewBlob] = useState<Blob | null>(null)
  const [previewFilename, setPreviewFilename] = useState('')
  const previewUrlRef = useRef<string | null>(null)

  // Cleanup object URL on unmount or when preview changes
  useEffect(() => {
    return () => {
      if (previewUrlRef.current) {
        URL.revokeObjectURL(previewUrlRef.current)
      }
    }
  }, [])



  const handleGenerate = useCallback(async () => {
    if (!selectedTemplate) return
    generation.current?.abort()
    const controller = new AbortController(); generation.current = controller
    const identity = getAuthScope()
    const current = () => !controller.signal.aborted && generation.current === controller && identity === getAuthScope()
    setGenerating(true)
    setError('')

    try {
      // Fetch full template with canvas_json (List endpoint omits it)
      const fullRes = await api<{ template: DocumentTemplate }>(`/api/document-templates/${selectedTemplate.id}`, { signal: controller.signal })
      if (!current()) return
      if (!fullRes.success || !fullRes.data?.template) {
        setError('Error al cargar la plantilla completa')
        setGenerating(false)
        return
      }
      const fullTemplate = fullRes.data.template

      const { recipients, issue } = await prepareDocumentRecipients(fullTemplate, [lead], controller.signal)
      if (!current()) return
      if (issue) {
        setError(issue.failures.get(lead.id) || 'No se pudieron consultar los campos personalizados.')
        return
      }

      const opts: RenderOptions = {
        format: 'png',
        scale: 4, // HD (~200 DPI)
        signal: controller.signal,
      }
      const blob = await generateForLead(fullTemplate, recipients[0], opts)
      if (!current()) return
      const leadName = `${lead.name || ''} ${lead.last_name || ''}`.trim() || lead.phone || 'documento'
      const safeName = leadName.replace(/[^a-zA-Z0-9áéíóúñÁÉÍÓÚÑ\s_-]/g, '').replace(/\s+/g, '_')
      const filename = `${safeName}_${selectedTemplate.name}.png`

      // Revoke previous preview URL if any
      if (previewUrlRef.current) {
        URL.revokeObjectURL(previewUrlRef.current)
      }
      const url = URL.createObjectURL(blob)
      previewUrlRef.current = url
      setPreviewUrl(url)
      setPreviewBlob(blob)
      setPreviewFilename(filename)
    } catch (err) {
      if (!current()) return
      console.error('Document generation error:', err)
      setError('Error al generar el documento')
    } finally {
      if (current()) setGenerating(false)
    }
  }, [selectedTemplate, lead])

  const handleDownload = useCallback(() => {
    if (previewBlob && previewFilename) {
      downloadBlob(previewBlob, previewFilename)
    }
  }, [previewBlob, previewFilename])

  const handleBackToOptions = useCallback(() => {
    if (previewUrlRef.current) {
      URL.revokeObjectURL(previewUrlRef.current)
      previewUrlRef.current = null
    }
    setPreviewUrl(null)
    setPreviewBlob(null)
    setPreviewFilename('')
  }, [])

  const leadFullName = `${lead.name || ''} ${lead.last_name || ''}`.trim() || lead.phone

  // Get preview of substituted fields for selected template
  const previewFields = selectedTemplate?.canvas_json ? (() => {
    const { elements } = parseCanvasJson(selectedTemplate)
    const dynamic = elements.filter(el => el.isDynamic && el.fieldName)
    if (dynamic.length === 0) return null
    const substituted = substituteFields(dynamic, lead)
    return dynamic.map((el, i) => ({
      field: el.fieldName!,
      value: substituted[i].content || '—',
    }))
  })() : null

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/40 backdrop-blur-sm" onClick={onClose}>
      <div
        className={`bg-white rounded-2xl shadow-2xl w-full mx-4 max-h-[85vh] overflow-hidden flex flex-col ${previewUrl ? 'max-w-3xl' : 'max-w-lg'}`}
        onClick={e => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-4 border-b border-slate-100">
          <div className="flex items-center gap-2.5">
            {previewUrl && (
              <button onClick={handleBackToOptions} className="p-1.5 hover:bg-slate-100 rounded-lg transition mr-1" title="Volver">
                <ArrowLeft className="w-4 h-4 text-slate-500" />
              </button>
            )}
            <div className="w-8 h-8 bg-emerald-100 rounded-lg flex items-center justify-center">
              {previewUrl ? <Eye className="w-4 h-4 text-emerald-600" /> : <FileText className="w-4 h-4 text-emerald-600" />}
            </div>
            <div>
              <h3 className="text-sm font-semibold text-slate-800">{previewUrl ? 'Vista previa' : 'Generar Documento'}</h3>
              <p className="text-xs text-slate-500">{previewUrl ? previewFilename : leadFullName}</p>
            </div>
          </div>
          <button onClick={onClose} aria-label="Cerrar" className="p-1.5 hover:bg-slate-100 rounded-lg transition">
            <X className="w-4 h-4 text-slate-400" />
          </button>
        </div>

        {/* Content */}
        <div className="flex-1 overflow-y-auto p-5 space-y-4">
          <div className="space-y-2">
            <input aria-label="Buscar plantillas" value={library.query} maxLength={256} onChange={e => library.setQuery(e.target.value)} placeholder="Buscar plantillas" className="min-h-11 w-full rounded-xl border border-slate-200 px-3 text-sm" />
            {library.pending && <p role="status" className="text-xs text-slate-500">Buscando…</p>}
            {library.error && <div role="alert" className="text-sm text-rose-700">{library.error}<button onClick={() => void library.retry()} className="ml-2 min-h-11 underline">Reintentar</button></div>}
            {library.cursor && <button disabled={loading} onClick={() => void library.loadMore()} className="min-h-11 rounded-xl border border-slate-200 px-3 text-sm disabled:opacity-40">Cargar más plantillas</button>}
          </div>
          {previewUrl ? (
            /* Preview view — always PNG */
            <div className="flex flex-col items-center">
              <img
                src={previewUrl}
                alt="Vista previa del documento"
                className="max-w-full rounded-lg border border-slate-200 shadow-sm"
              />
            </div>
          ) : loading && !templates.length ? (
            <div className="flex items-center justify-center py-12">
              <Loader2 className="w-6 h-6 text-emerald-500 animate-spin" />
            </div>
          ) : templates.length === 0 ? (
            <div className="text-center py-10 text-slate-500">
              <FileText className="w-10 h-10 mx-auto mb-3 text-slate-300" />
              <p className="text-sm font-medium">No hay plantillas disponibles</p>
              <p className="text-xs text-slate-400 mt-1">Crea una plantilla en el editor de documentos</p>
            </div>
          ) : (
            <>
              {/* Template selector */}
              <div>
                <label className="text-xs font-medium text-slate-600 mb-2 block">Seleccionar plantilla</label>
                <div className="grid grid-cols-2 gap-2">
                  {templates.map(t => (
                    <button
                      key={t.id}
                      disabled={generating}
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
                          {t.fields_used.length} campo{t.fields_used.length !== 1 ? 's' : ''} dinámico{t.fields_used.length !== 1 ? 's' : ''}
                        </span>
                      )}
                    </button>
                  ))}
                </div>
              </div>

              {/* Preview of substituted fields */}
              {selectedTemplate && previewFields && previewFields.length > 0 && (
                <div className="bg-slate-50 rounded-xl p-3 border border-slate-100">
                  <h4 className="text-xs font-semibold text-slate-500 mb-2 flex items-center gap-1.5">
                    <Sparkles className="w-3 h-3" />
                    Campos a sustituir
                  </h4>
                  <div className="space-y-1">
                    {previewFields.map((pf, i) => (
                      <div key={i} className="flex items-center justify-between text-xs">
                        <span className="text-slate-500">{pf.field}</span>
                        <span className="text-slate-800 font-medium truncate ml-2 max-w-[200px]">{pf.value}</span>
                      </div>
                    ))}
                  </div>
                </div>
              )}

            </>
          )}

          {error && (
            <p role="alert" className="text-sm text-rose-800 bg-rose-50 px-3 py-2 rounded-lg">{error}</p>
          )}
        </div>

        {/* Footer */}
        <div className="px-5 py-3 border-t border-slate-100 flex items-center justify-end gap-2">
          {previewUrl ? (
            <>
              <button
                onClick={handleBackToOptions}
                className="px-4 py-2 text-sm text-slate-600 hover:bg-slate-100 rounded-lg transition"
              >
                Volver
              </button>
              <button
                onClick={handleDownload}
                className="flex items-center gap-2 px-4 py-2 bg-emerald-600 text-white text-sm font-medium rounded-lg hover:bg-emerald-700 transition"
              >
                <Download className="w-4 h-4" />
                Descargar
              </button>
            </>
          ) : (
            <>
              <button
                onClick={onClose}
                className="px-4 py-2 text-sm text-slate-600 hover:bg-slate-100 rounded-lg transition"
              >
                Cancelar
              </button>
              <button
                onClick={handleGenerate}
                disabled={!selectedTemplate || generating}
                className="flex items-center gap-2 px-4 py-2 bg-emerald-600 text-white text-sm font-medium rounded-lg hover:bg-emerald-700 transition disabled:opacity-50 disabled:cursor-not-allowed"
              >
                {generating ? (
                  <>
                    <Loader2 className="w-4 h-4 animate-spin" />
                    Generando...
                  </>
                ) : (
                  <>
                    <Eye className="w-4 h-4" />
                    {error ? 'Reintentar' : 'Generar y previsualizar'}
                  </>
                )}
              </button>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
