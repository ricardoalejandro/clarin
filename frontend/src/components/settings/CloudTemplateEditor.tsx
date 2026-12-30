'use client'

import { useId, useRef, useState } from 'react'
import { ArrowLeft, ArrowRight, FileText, Loader2, Plus, Send } from 'lucide-react'
import chatPanel from '@/components/chat/ChatPanel.module.css'
import { apiPost } from '@/lib/api'
import { cloudTemplateVariables, previewTemplate } from '@/lib/cloudCoexistence'
import { StudioDialog, studioField, studioPrimary, studioQuiet } from '@/components/meta/StudioDialog'

interface Props {
  id: string
  name: string
  onClose: () => void
  onSent: () => void
}

const labelClass = 'grid min-w-0 gap-1.5 text-[13px] font-medium text-slate-700'

export function CloudTemplateEditor({ id, name, onClose, onSent }: Props) {
  const [slug, setSlug] = useState('')
  const [language, setLanguage] = useState('es')
  const [category, setCategory] = useState('UTILITY')
  const [header, setHeader] = useState('')
  const [body, setBody] = useState('')
  const [footer, setFooter] = useState('')
  const [examples, setExamples] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [review, setReview] = useState(false)
  const formID = useId()
  const text = useRef<HTMLTextAreaElement>(null)
  const submitting = useRef(false)
  const variables = cloudTemplateVariables(body)
  const preview = previewTemplate(body, examples)
  const insert = () => {
    const start = text.current?.selectionStart ?? body.length
    const end = text.current?.selectionEnd ?? start
    const variable = '{{' + (variables.names.length + 1) + '}}'
    const next = body.slice(0, start) + variable + body.slice(end)
    if (next.length > 1024) return
    setBody(next)
    requestAnimationFrame(() => {
      text.current?.focus()
      text.current?.setSelectionRange(start + variable.length, start + variable.length)
    })
  }
  const submit = async () => {
    if (submitting.current || !review) return
    setBusy(true)
    submitting.current = true
    setError('')
    const response = await apiPost('/api/whatsapp-api/connections/' + id + '/templates/submit', {
      name: slug.trim(), language, category, header: header.trim(), body: body.trim(), footer: footer.trim(),
      examples: variables.names.map((_, index) => examples[index]?.trim()), confirm: true,
    })
    if (response.success) { onSent(); return }
    setError(response.error || 'No se pudo confirmar la entrega. Sincroniza con Meta antes de volver a intentarlo.')
    submitting.current = false
    setBusy(false)
  }
  return (
    <StudioDialog title={review ? 'Revisar plantilla' : 'Nueva plantilla de WhatsApp'} caption={name} wide={!review} busy={busy} onClose={onClose}
      footer={review ? <>
        <button type="button" className={studioQuiet} disabled={busy} onClick={() => setReview(false)}><ArrowLeft size={16} />Editar</button>
        <button type="button" className={studioPrimary} disabled={busy} onClick={() => void submit()}>
          {busy ? <Loader2 className="animate-spin" size={16} /> : <Send size={16} />}Enviar a Meta
        </button>
      </> : <>
        <button type="button" className={studioQuiet} onClick={onClose}>Cancelar</button>
        <button form={formID} type="submit" className={studioPrimary} disabled={!variables.valid}>Revisar <ArrowRight size={16} /></button>
      </>}>
      <div className={review ? 'space-y-4' : 'grid items-start gap-5 md:grid-cols-[1fr_290px]'}>
        {review ? <div className="flex items-start gap-3">
          <FileText className="mt-1 size-5 shrink-0 text-emerald-700" />
          <div className="min-w-0">
            <div className="break-all font-semibold">{slug}</div>
            <div className="mt-1 text-xs text-slate-600">{category === 'UTILITY' ? 'Utilidad' : 'Marketing'} · {language}</div>
          </div>
        </div> : (
          <form id={formID} className="grid min-w-0 gap-3.5" onSubmit={event => {
            event.preventDefault()
            if (!variables.valid || !body.trim() || variables.names.some((_, i) => !examples[i]?.trim())) {
              setError('Completa el mensaje y los ejemplos.'); return
            }
            setError('')
            setReview(true)
          }}>
            <label className={labelClass}>Nombre de la plantilla
              <input className={studioField} value={slug} onChange={event => setSlug(event.target.value.toLowerCase().replace(/ /g, '_'))} placeholder="confirmacion_de_reserva" pattern="[a-z0-9_]+" title="Usa minúsculas, números y guiones bajos" required maxLength={128} />
            </label>
            <div className="grid grid-cols-2 gap-2">
              <label className={labelClass}>Categoría
                <select className={studioField} value={category} onChange={e => setCategory(e.target.value)}>
                  <option value="UTILITY">Utilidad</option><option value="MARKETING">Marketing</option>
                </select>
              </label>
              <label className={labelClass}>Idioma
                <select className={studioField} value={language} onChange={e => setLanguage(e.target.value)}>
                  <option value="es">Español</option><option value="es_MX">Español (México)</option><option value="en_US">Inglés</option><option value="pt_BR">Portugués</option><option value="fr">Francés</option>
                </select>
              </label>
            </div>
            <label className={labelClass}>Encabezado <input value={header} onChange={e => setHeader(e.target.value)} maxLength={60} pattern="[^{}]*" className={studioField} placeholder="Opcional" /></label>
            <div>
              <label className={labelClass}>Mensaje
                <textarea ref={text} className={studioField + ' resize-y leading-relaxed'} rows={4} maxLength={1024} value={body} required
                  onChange={e => setBody(e.target.value)} placeholder="Tu reserva está confirmada para el…" />
              </label>
              <div className="flex items-center justify-between gap-3">
                <button className="inline-flex min-h-10 items-center gap-1 text-xs font-semibold text-emerald-700 hover:underline disabled:opacity-40" type="button" onClick={insert} disabled={!variables.valid || variables.names.length >= 10 || body.length > 1018}>
                  <Plus size={14} />Agregar variable
                </button>
                <span className="text-xs tabular-nums text-slate-500">{body.length} / 1024</span>
              </div>
              {!variables.valid && <p className="text-xs text-red-700" role="alert">Usa hasta diez variables numeradas en orden desde {'{{1}}'}.</p>}
            </div>
            <label className={labelClass}>Pie de página <input value={footer} onChange={e => setFooter(e.target.value)} maxLength={60} pattern="[^{}]*" className={studioField} placeholder="Opcional" /></label>
          </form>
        )}
        <aside className="min-w-0 space-y-4">
          <div className={chatPanel.panel + ' rounded-2xl px-4 pb-6 pt-4'}>
          <h3 className="mb-4 text-xs font-medium text-slate-700">Vista previa</h3>
          <div className="w-fit max-w-full whitespace-pre-wrap [overflow-wrap:anywhere] rounded-xl rounded-tl-sm bg-white px-3 py-2.5 text-[14px] leading-5 text-[#111b21] shadow-sm">
            {header && <strong className="mb-1.5 block">{header}</strong>}
            {preview || <span className="text-slate-500">Tu mensaje aparecerá aquí.</span>}
            {footer && <p className="mt-2 text-xs text-slate-500">{footer}</p>}
          </div>
          </div>
            {!review && variables.valid && variables.names.length > 0 && (
              <fieldset className="grid min-w-0 gap-2.5 rounded-xl bg-slate-50 p-3">
                <p className="text-xs text-slate-600">Usa datos ficticios en los ejemplos para Meta.</p>
                {variables.names.map((token, index) => <label className={labelClass} key={token}>Ejemplo para {token}
                  <input form={formID} className={studioField} maxLength={160} required value={examples[index] || ''} onChange={event => {
                    const copy = [...examples]
                    copy[index] = event.target.value
                    setExamples(copy)
                  }} />
                </label>)}
              </fieldset>
            )}
        </aside>
        {review && <p className="text-sm leading-6 text-slate-600">Meta recibirá la plantilla y los ejemplos para su aprobación. Los contactos no recibirán mensajes.</p>}
      </div>
      {error && <p role="alert" className="mt-3 rounded-xl bg-rose-50 px-3 py-2 text-sm text-rose-800">{error}</p>}
    </StudioDialog>
  )
}
