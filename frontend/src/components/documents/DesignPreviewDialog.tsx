'use client'
import { useEffect, useId, useRef, useState } from 'react'
import { AlertCircle, ArrowUpRight, CheckCircle2, ChevronLeft, ChevronRight, Images, Loader2, LockKeyhole, Scan, ZoomIn, ZoomOut } from 'lucide-react'
import { StorageDialog as DocumentDialog } from '@/components/storage/StorageDialog'
import { getAuthScope } from '@/lib/authScope'
import { withDocumentRequestDeadline, DocumentRequestTimeoutError } from '@/lib/documents/documentRequest'
import { previewDocument, type PreviewMode } from '@/lib/documents/designPreview'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
import type { FieldNotice } from '@/lib/fabric/fieldReview'
import { studioImageFormats, studioImageSize, type StudioImageFormat } from '@/lib/documents/studioImage'
import { useStudioImage } from './useStudioImage'
import type { DocumentTemplate } from '@/types/document'

const modes = { example: 'Datos de ejemplo', long: 'Nombre largo', markers: 'Marcadores' } as const

function OutputFormat({ value, disabled, onChange }: {
  value: StudioImageFormat; disabled: boolean; onChange: (format: StudioImageFormat) => void
}) {
  const group = useId()
  return <fieldset disabled={disabled} className="min-w-0">
    <legend className="sr-only">Formato de salida</legend>
    <div className="grid grid-cols-4 gap-0.5 rounded-xl bg-slate-100 p-1">
      {(Object.keys(studioImageFormats) as StudioImageFormat[]).map(key => {
        const { label, ratio, frame } = studioImageFormats[key]
        const name = frame ? label + ' de Instagram · ' + frame.width + ' × ' + frame.height + ' px' : label
        return <label key={key} className="relative min-w-0" title={name}>
          <input type="radio" name={group} value={key} checked={value === key} aria-label={name}
            onChange={() => onChange(key)} className="peer absolute inset-0 size-full cursor-pointer opacity-0 disabled:cursor-wait" />
          <span className="pointer-events-none flex min-h-11 flex-col items-center justify-center gap-0.5 rounded-lg text-[11px] font-medium leading-4 text-slate-600 peer-hover:bg-white/60 peer-checked:bg-white peer-checked:text-emerald-800 peer-checked:shadow-sm peer-checked:ring-1 peer-checked:ring-emerald-300 peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-emerald-700">
            {ratio ? <span className="text-xs font-semibold tabular-nums">{ratio}</span> : <Scan size={16} aria-hidden />}
            {label}
          </span>
        </label>
      })}
    </div>
  </fieldset>
}

type SelectLayer = (objectId: string) => void

function FieldReview({ notices, onSelectLayer }: { notices: FieldNotice[]; onSelectLayer?: SelectLayer }) {
  const [index, setIndex] = useState(0)
  const { layer, objectId, wrappedLines, outsidePage } = notices[index]
  const control = 'grid size-11 shrink-0 place-items-center rounded-xl hover:bg-amber-100 focus-visible:outline-emerald-700 disabled:opacity-35'
  return <section aria-label="Revisión antes de imprimir"
    className="mb-3 flex flex-wrap items-center gap-x-2 gap-y-1 rounded-2xl border border-amber-200 bg-amber-50 px-3 py-2 text-amber-950">
    <div className="flex min-w-0 flex-auto basis-56 items-start gap-2">
      <AlertCircle aria-hidden size={16} className="mt-0.5 shrink-0 text-amber-700" />
      <div className="min-w-0 text-xs leading-5" aria-live="polite" aria-atomic="true">
        <h3 className="font-semibold">Revisión antes de imprimir
          {notices.length > 1 && <span className="ml-2 whitespace-nowrap font-normal tabular-nums">{index + 1} de {notices.length}</span>}
        </h3>
        <p className="[overflow-wrap:anywhere]"><strong className="font-medium">{layer}</strong> · {wrappedLines
          ? `El texto ocupa ${wrappedLines} líneas${outsidePage ? ' y sale de la página' : ''}.`
          : 'El texto sale de la página.'}</p>
      </div>
    </div>
    <div className="ml-auto flex flex-wrap items-center justify-end gap-1">
      {objectId && onSelectLayer && <button type="button" aria-label={'Ir a capa ' + layer} onClick={() => onSelectLayer(objectId)}
        className="inline-flex min-h-11 items-center gap-1 rounded-xl px-2 text-xs font-semibold text-emerald-800 hover:bg-white focus-visible:outline-emerald-700">
        Ir a capa <ArrowUpRight aria-hidden size={15} />
      </button>}
      {notices.length > 1 && <>
        <button type="button" aria-label="Aviso anterior" className={control} disabled={index === 0}
          onClick={() => setIndex(index - 1)}><ChevronLeft aria-hidden size={17} /></button>
        <button type="button" aria-label="Aviso siguiente" className={control} disabled={index === notices.length - 1}
          onClick={() => setIndex(index + 1)}><ChevronRight aria-hidden size={17} /></button>
      </>}
    </div>
  </section>
}

export default function DesignPreviewDialog({ template, onClose, onSelectLayer }: {
  template: DocumentTemplate; onClose: () => void; onSelectLayer?: SelectLayer
}) {
  const hasFields = template.fields_used.length > 0
  const [fieldMode, setMode] = useState<PreviewMode>('example')
  const mode = hasFields ? fieldMode : 'markers'
  const [enlarged, setEnlarged] = useState(false)
  const [retry, setRetry] = useState(0)
  const [rendered, setPicture] = useState<{
    url: string; missing: string[]; mode: PreviewMode; notices: FieldNotice[]; source: DocumentTemplate; scope: string
  } | null>(null)
  const picture = rendered?.source === template && rendered.mode === mode && rendered.scope === getAuthScope() ? rendered : null
  const [error, setError] = useState('')
  const close = useRef<HTMLButtonElement>(null)
  const studioButton = useRef<HTMLButtonElement>(null)
  const studio = useStudioImage(template)
  const { review } = studio
  const reviewing = !!review
  const previous = useRef(false)
  const [inspect, setInspect] = useState(false)
  useEffect(() => {
    if (reviewing && !previous.current) {
      setInspect(false)
      close.current?.focus({ preventScroll: true })
    } else if (!reviewing && previous.current) {
      (studioButton.current || close.current)?.focus({ preventScroll: true })
    }
    previous.current = reviewing
  }, [reviewing])
  useEffect(() => {
    if (review?.stage === 'saved' || review?.stage === 'error') close.current?.focus({ preventScroll: true })
  }, [review?.stage])
  useEffect(() => {
    const controller = new AbortController(), scope = getAuthScope()
    const current = () => !controller.signal.aborted && scope === getAuthScope()
    let url = ''
    setPicture(null)
    setError('')
    setEnlarged(false)
    void withDocumentRequestDeadline(async signal => {
      const { snapshot, multiplier, missing, inlineLayers } = previewDocument(template, mode)
      let notices: FieldNotice[] = []
      const blob = await renderDocumentSnapshot(snapshot, {
        format: 'png', multiplier, signal, inlineLayers,
        onFieldReview: mode === 'markers' ? undefined : findings => { notices = findings },
      })
      if (!signal.aborted && current()) {
        url = URL.createObjectURL(blob)
        setPicture({ url, missing, mode, notices, source: template, scope })
      }
    }, controller.signal).catch(reason => {
      if (!current()) return
      setError(reason instanceof DocumentRequestTimeoutError
        ? 'La vista previa tardó más de 30 segundos.'
        : 'No se pudo preparar la vista previa. Revisa las imágenes y el tamaño de la plantilla.')
    })
    return () => { controller.abort(); if (url) URL.revokeObjectURL(url) }
  }, [template, mode, retry])

  if (review) {
    const image = 'image' in review ? review.image : null
    const format = review.stage === 'formatting' ? review.format : image?.format ?? 'original'
    const saving = review.stage === 'saving'
    const saved = review.stage === 'saved'
    const dismiss = saved ? onClose : studio.cancel
    return <DocumentDialog title={saved ? 'Imagen guardada' : 'Guardar en Estudio Meta'} wide initialFocusRef={close}
      description={saved || review.stage === 'error' ? 'Biblioteca privada · Estudio Meta' :
        format === 'original' ? 'Revisa la imagen antes de guardarla.' : 'Formato para Instagram · Página completa, sin recortes.'} onClose={dismiss} busy={saving}
      footer={<>
        <button ref={close} type="button" onClick={dismiss} disabled={saving}
          className="min-h-11 rounded-xl border border-slate-200 bg-white px-3 text-sm font-semibold text-slate-700 hover:bg-slate-100 disabled:opacity-50">
          {saved ? 'Volver al editor' : review.stage === 'error' ? 'Volver a la vista previa' : 'Cancelar'}
        </button>
        {!saved && review.stage !== 'error' && <button type="button" disabled={review.stage !== 'ready'} onClick={() => void studio.save()}
          className="flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-700 px-3 text-sm font-semibold text-white hover:bg-emerald-800 disabled:cursor-not-allowed disabled:opacity-50">
          {saving && <Loader2 aria-hidden className="size-4 animate-spin" />}{saving ? 'Guardando…' : 'Guardar copia privada'}
        </button>}
      </>}>
      {review.stage === 'error'
        ? <div role="alert" className="flex items-start gap-3 rounded-2xl bg-amber-50 p-4 text-sm leading-6 text-amber-950"><AlertCircle aria-hidden className="mt-0.5 size-5 shrink-0" />{review.message}</div>
        : review.stage === 'preparing'
          ? <p role="status" className="flex min-h-44 items-center justify-center gap-2 text-sm text-slate-600"><Loader2 aria-hidden className="size-5 animate-spin motion-reduce:animate-none" />Preparando el JPEG…</p>
          : <div className="grid min-w-0 items-center gap-3 md:grid-cols-[minmax(0,1fr)_16rem] md:gap-5">
            <div className="flex h-[clamp(7rem,25dvh,16rem)] min-w-0 overflow-auto rounded-2xl bg-slate-100 p-2.5 md:h-[clamp(17rem,46dvh,32rem)] md:p-3">
              {image ? <img key={image.url} src={image.url} alt="Copia JPEG para Estudio Meta"
                onLoad={event => studio.decoded(image, event.currentTarget.naturalWidth, event.currentTarget.naturalHeight)}
                onError={() => studio.decoded(image, 0, 0)}
                className={inspect ? 'm-auto max-w-none shrink-0 shadow' : 'm-auto max-h-full max-w-full object-contain shadow'} /> :
                <p role="status" className="m-auto flex items-center gap-2 text-sm text-slate-600"><Loader2 aria-hidden className="size-5 animate-spin motion-reduce:animate-none" />Ajustando el formato…</p>}
            </div>
            <div className="min-w-0 space-y-2.5 text-sm leading-5 text-slate-600 md:space-y-3">
              <div>
                <div className="flex items-center justify-between gap-2">
                  <div className="min-w-0">
                    <h3 className="flex items-center gap-2 text-[15px] font-semibold text-slate-950">
                      {saved ? <CheckCircle2 size={18} className="shrink-0 text-emerald-700" /> : <LockKeyhole size={17} className="shrink-0 text-emerald-700" />}
                      {saved ? 'Copia privada guardada' : 'Copia privada'}
                    </h3>
                    <p className="mt-1 min-h-4 break-words text-xs text-slate-600">{image?.name}</p>
                  </div>
                  <button type="button" disabled={!image} aria-label={inspect ? 'Ajustar JPEG' : 'Examinar JPEG al 100 %'} onClick={() => setInspect(value => !value)}
                    title={inspect ? 'Ajustar a la vista' : 'Examinar al 100 %'}
                    className="grid size-11 shrink-0 place-items-center rounded-xl border border-slate-200 bg-white text-slate-700 shadow-sm hover:text-emerald-700">
                    {inspect ? <ZoomOut size={18} /> : <ZoomIn size={18} />}
                  </button>
                </div>
                <p aria-live="polite" className="mt-1 min-h-4 text-xs tabular-nums text-slate-600">
                  {image && <>JPEG · {image.width} × {image.height} px · {studioImageSize(image.blob.size)}</>}
                </p>
              </div>
              {saved ? <p role="status">Ya puedes usar la imagen en Estudio Meta. No se publicó ni se modificó la plantilla.</p> : <>
                <OutputFormat value={format} disabled={saving} onChange={next => { setInspect(false); void studio.changeFormat(next) }} />
                <p>La copia usa cuota de almacenamiento. No se publicará en redes.</p>
                <p className="rounded-xl bg-emerald-50 p-2.5 text-[13px] text-emerald-950">
                  Revisa los datos privados.{template.fields_used.length > 0 && ' Los marcadores quedarán visibles, sin datos de ejemplo ni del CRM.'}
                </p>
                {saving && <p role="status" className="text-xs text-slate-700">Guardando en tu biblioteca…</p>}
              </>}
            </div>
          </div>}
    </DocumentDialog>
  }

  return <DocumentDialog title="Vista previa" wide initialFocusRef={close} onClose={onClose}
    description={template.name + ' · ' + template.page_width + ' × ' + template.page_height + ' mm'}
    footer={<>
      <p className="mr-auto max-w-md text-xs leading-relaxed text-slate-600">{hasFields
        ? 'Los datos de ejemplo solo se muestran aquí. La plantilla y su exportación conservan los marcadores.'
        : 'Para descargar el diseño, vuelve al editor y pulsa Exportar.'}</p>
      <button ref={close} onClick={onClose} className="min-h-11 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800">Volver al editor</button>
    </>}>
    <div className="mb-3 flex flex-wrap items-center gap-1">
      {hasFields && (Object.keys(modes) as PreviewMode[]).map(option =>
        <button key={option} type="button" aria-pressed={mode === option} onClick={() => setMode(option)}
          className={`min-h-11 rounded-xl px-3 text-xs font-medium ${mode === option ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-100'}`}>
          {modes[option]}
        </button>)}
      {studio.available && <button ref={studioButton} type="button" onClick={() => void studio.prepare()} disabled={!picture}
        className="ml-auto flex min-h-11 items-center justify-center gap-2 rounded-xl border border-slate-200 bg-white px-3 text-xs font-semibold text-slate-700 hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-800 disabled:opacity-50">
        <Images size={16} aria-hidden />Guardar en Estudio Meta
      </button>}
      <button aria-label={enlarged ? 'Ajustar vista previa' : 'Ampliar vista previa'} title={enlarged ? 'Ajustar' : 'Ampliar'}
        className={`${studio.available ? '' : 'ml-auto'} flex h-11 w-11 items-center justify-center rounded-xl border border-slate-200 disabled:opacity-40`}
        disabled={!picture} onClick={() => setEnlarged(value => !value)}>
        {enlarged ? <ZoomOut className="h-4 w-4" /> : <ZoomIn className="h-4 w-4" />}
      </button>
    </div>
    {!!picture?.missing.length && <p className="mb-3 break-words text-xs text-amber-800">
      Campos sin valor de ejemplo ({picture.missing.length}) · {picture.missing.slice(0, 6).join(', ')}{picture.missing.length > 6 ? '…' : ''}
    </p>}
    {!!picture?.notices.length && <FieldReview key={picture.url} notices={picture.notices}
      onSelectLayer={onSelectLayer && (id => { if (picture.scope === getAuthScope()) onSelectLayer(id) })} />}
    <div className="flex min-h-44 overflow-x-auto rounded-2xl bg-slate-100 p-3">
      {error ? <div role="alert" className="m-auto text-center text-sm text-rose-800">
        <p>{error}</p><button type="button" className="mt-2 min-h-11 rounded-xl border border-rose-200 px-4" onClick={() => setRetry(n => n + 1)}>Reintentar</button>
      </div> : picture
        ? <img src={picture.url} alt={'Vista previa · ' + (hasFields ? modes[mode] : template.name)} className={enlarged ? 'm-auto max-w-none shrink-0 shadow' : 'm-auto max-h-[55dvh] max-w-full object-contain shadow'} />
        : <p role="status" className="m-auto flex items-center gap-2 text-sm text-slate-600"><Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" />Preparando vista previa…</p>}
    </div>
  </DocumentDialog>
}
