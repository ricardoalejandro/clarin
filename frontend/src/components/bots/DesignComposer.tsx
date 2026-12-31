'use client'

import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import { ArrowUp, ImagePlus, Loader2, Maximize2, Minimize2, ScanSearch, Square, X, ZoomIn, ZoomOut } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { imageSize, uploadProblem } from './agentImages'
import { primary, quiet } from './BotFields'
import layout from './DesignComposer.module.css'

type Capture = { file: File; url?: string; error?: string; transient?: boolean }

function CapturePreview({
  url,
  index,
  close,
  remove,
}: {
  url: string
  index: number
  close: () => void
  remove: () => void
}) {
  const [zoom, setZoom] = useState(false)
  return (
    <AdminFormDialog
      open
      title={'Captura ' + (index + 1)}
      description="Revisa que no haya datos personales antes de enviarla a OpenAI."
      icon={ImagePlus}
      size="user"
      onClose={close}
      footer={
        <div className="flex w-full flex-wrap justify-between gap-2">
          <button type="button" className={quiet + ' !text-rose-700'} onClick={remove}>
            Retirar
          </button>
          <button type="button" className={primary} onClick={close}>
            Volver al editor
          </button>
        </div>
      }
    >
      <div className="relative rounded-xl bg-slate-100">
        <div className="max-h-[54svh] overflow-auto overscroll-contain rounded-xl" tabIndex={0}>
          <img
            alt={'Vista previa de la captura ' + (index + 1)}
            src={url}
            className={zoom ? 'mx-auto max-w-none' : 'mx-auto max-h-[54svh] object-contain'}
          />
        </div>
        <button
          type="button"
          onClick={() => setZoom(!zoom)}
          className={quiet + ' absolute bottom-2 right-2 !bg-white shadow'}
          aria-label={zoom ? 'Ajustar a la ventana' : 'Ver en tamaño real'}
        >
          {zoom ? <ZoomOut size={18} aria-hidden /> : <ZoomIn size={18} aria-hidden />}
        </button>
      </div>
    </AdminFormDialog>
  )
}
const max = 3
const bytes = 8 * 1024 * 1024
const tooLarge = 'Hasta tres capturas y 8 MB en total.'

export function useDesignScreens() {
  const [items, setItems] = useState<Capture[]>([])
  const [notice, setNotice] = useState('')
  const urls = useRef(new Set<string>())
  const release = () => {
    for (const url of urls.current) URL.revokeObjectURL(url)
    urls.current.clear()
  }
  useEffect(() => release, [])
  function add(files: File[]) {
    const next = [...items]
    setNotice('')
    for (const file of files) {
      if (next.length >= max) {
        setNotice(tooLarge)
        break
      }
      const error = uploadProblem(file)
      const url = !error ? URL.createObjectURL(file) : undefined
      if (url) urls.current.add(url)
      next.push({ file, error, url })
    }
    setItems(next)
  }
  function remove(index: number) {
    const url = items[index]?.url
    if (url) {
      URL.revokeObjectURL(url)
      urls.current.delete(url)
    }
    setItems((prev) => prev.filter((_, i) => i !== index))
    setNotice('')
  }
  function clear() {
    release()
    setItems([])
    setNotice('')
  }
  function mark(file: File, error: string, transient = false) {
    setItems((prev) => prev.map((row) => (row.file === file ? { ...row, error, transient } : row)))
  }
  const overLimit = items.reduce((sum, item) => sum + item.file.size, 0) > bytes
  return {
    add,
    remove,
    clear,
    mark,
    items,
    notice: overLimit ? tooLarge : notice,
    invalid: overLimit || items.some((item) => item.error && !item.transient),
  }
}

type Props = {
  composer: RefObject<HTMLTextAreaElement | null>
  question: string
  edit: (value: string) => void
  screens: ReturnType<typeof useDesignScreens>
  disabled: boolean
  ready: boolean
  deepReady: boolean
  remaining: number
  sending: boolean
  pending: boolean
  onSubmit: (deep?: boolean) => void
  cancel: () => void
}

export function DesignComposer({
  composer,
  question,
  edit,
  screens,
  disabled,
  ready,
  deepReady,
  remaining,
  sending,
  pending,
  onSubmit,
  cancel,
}: Props) {
  const [expanded, setExpanded] = useState(false)
  const [preview, setPreview] = useState<string>()
  const selection = useRef<{
    start: number
    end: number
    direction: HTMLTextAreaElement['selectionDirection']
    scroll: number
  } | null>(null)
  const picker = useRef<HTMLInputElement>(null)
  const composing = useRef(false)
  const collapsed = useRef<{ top: number; text: string; clamped: number } | null>(null)
  const wasSending = useRef(false)
  const count = Array.from(question).length
  useEffect(() => {
    if (!sending && wasSending.current && !question) setExpanded(false)
    wasSending.current = sending
  }, [sending, question])
  const resize = () => {
    const area = composer.current
    if (area) {
      const prior = collapsed.current
      const scroll =
        expanded && prior && prior.text === question && prior.clamped === area.scrollTop ? prior.top : area.scrollTop
      selection.current = {
        start: area.selectionStart,
        end: area.selectionEnd,
        direction: area.selectionDirection,
        scroll,
      }
    }
    setExpanded((current) => !current)
  }
  useLayoutEffect(() => {
    const area = composer.current
    const saved = selection.current
    if (area && saved) {
      area.focus({ preventScroll: true })
      area.setSelectionRange(saved.start, saved.end, saved.direction)
      area.scrollTop = saved.scroll
      // Expanding can clamp scrollTop to zero when the entire text now fits.
      collapsed.current = expanded ? { top: saved.scroll, clamped: area.scrollTop, text: area.value } : null
      selection.current = null
    }
  }, [expanded, composer])

  return (
    <>
      {!!screens.items.length && (
        <div className="space-y-1.5">
          <div className="flex flex-wrap gap-2">
            {screens.items.map(({ file, url, error }, i) => (
              <div
                key={(url || file.name) + i}
                className={
                  'min-w-0 max-w-full rounded-xl border ' +
                  (error ? 'border-rose-300 bg-rose-50' : 'border-slate-200 bg-slate-50')
                }
              >
                <div className="flex min-h-11 items-center gap-1 pl-1">
                  {url && (
                    <button
                      type="button"
                      disabled={disabled}
                      aria-label={'Ampliar captura ' + (i + 1)}
                      className="min-h-11 rounded-lg focus-visible:ring-2 focus-visible:ring-emerald-700"
                      onClick={() => setPreview(url)}
                    >
                      <img
                        src={url}
                        alt={'Captura ' + (i + 1)}
                        className="h-10 w-12 rounded-lg object-cover"
                        title={file.name + ' · ' + imageSize(file.size)}
                        onLoad={(event) => {
                          const { naturalHeight: h, naturalWidth: w } = event.currentTarget
                          if (!h || !w || w > 16384 || h > 16384 || h * w > 16000000)
                            screens.mark(file, 'La imagen supera 16 megapíxeles.')
                        }}
                        onError={() => screens.mark(file, 'No se pudo leer la captura.')}
                      />
                    </button>
                  )}
                  {!!url && preview === url && !disabled && (
                    <CapturePreview
                      url={url}
                      index={i}
                      close={() => setPreview(undefined)}
                      remove={() => {
                        setPreview(undefined)
                        screens.remove(i)
                        requestAnimationFrame(() => composer.current?.focus({ preventScroll: true }))
                      }}
                    />
                  )}
                  {!url && <span className="max-w-36 truncate px-2 text-xs">{file.name}</span>}
                  <button
                    type="button"
                    className={quiet + ' !px-1'}
                    disabled={disabled}
                    aria-label={'Retirar captura ' + (i + 1)}
                    onClick={() => screens.remove(i)}
                  >
                    <X size={16} aria-hidden />
                  </button>
                </div>
                {error && (
                  <p role="alert" className="break-words px-2 pb-1 text-xs text-rose-800">
                    {error}
                  </p>
                )}
              </div>
            ))}
          </div>
          {!!screens.notice && (
            <p role="alert" className="text-xs text-amber-800">
              {screens.notice}
            </p>
          )}
          <p className="rounded-lg bg-amber-50 px-2 py-1.5 text-[11px] leading-4 text-amber-900">
            OpenAI recibirá las capturas. Oculta los datos personales antes de enviarlas. Clarín las descarta al
            finalizar.
          </p>
        </div>
      )}
      <div
        className={
          'space-y-0.5 rounded-2xl border border-slate-200 bg-white p-1 focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-600/10 ' +
          (expanded ? layout.expandedEditor : sending ? '' : layout.inlineEditor)
        }
      >
        <div className="flex min-w-0 items-start">
          <textarea
            ref={composer}
            className={
              'min-h-11 min-w-0 flex-1 resize-none bg-transparent px-2 py-1.5 text-sm leading-5 text-slate-900 outline-none placeholder:text-slate-500 ' +
              (expanded ? 'h-[min(32svh,18rem)]' : 'h-[3.25rem]')
            }
            rows={expanded ? 10 : 2}
            aria-label="Instrucciones para configurar el asistente"
            aria-invalid={count > 2000}
            placeholder={pending ? 'Aclara o ajusta la propuesta…' : 'Describe tu agente…'}
            value={question}
            disabled={disabled}
            onChange={(e) => edit(e.target.value)}
            onCompositionStart={() => {
              composing.current = true
            }}
            onCompositionEnd={() => {
              composing.current = false
            }}
            onPaste={(event) => {
              const files = Array.from(event.clipboardData.files)
              if (!files.length) return
              event.preventDefault()
              screens.add(files)
            }}
            onKeyDown={(event) => {
              if (
                event.key === 'Enter' &&
                !event.shiftKey &&
                !event.repeat &&
                !event.nativeEvent.isComposing &&
                !composing.current &&
                event.keyCode !== 229
              ) {
                event.preventDefault()
                if (ready) onSubmit()
              }
              if (expanded && event.key === 'Escape') {
                event.stopPropagation()
                resize()
              }
            }}
          />
          <button
            type="button"
            aria-label={expanded ? 'Contraer editor' : 'Ampliar editor'}
            title={expanded ? 'Contraer editor' : 'Ampliar editor'}
            disabled={disabled}
            className={quiet + ' !px-1'}
            onMouseDown={(event) => event.preventDefault()}
            onClick={resize}
          >
            {expanded ? <Minimize2 size={16} aria-hidden /> : <Maximize2 size={16} aria-hidden />}
          </button>
        </div>
        <div className="flex min-w-0 items-center gap-1">
          <input
            className="hidden"
            aria-label="Seleccionar capturas"
            type="file"
            ref={picker}
            accept="image/jpeg,image/png"
            multiple
            disabled={disabled}
            onChange={(event) => {
              screens.add(Array.from(event.target.files ?? []))
              event.target.value = ''
            }}
          />
          <button
            type="button"
            aria-label="Adjuntar capturas"
            title="Adjuntar capturas o pegar desde el portapapeles"
            className={quiet + ' !px-1'}
            disabled={disabled || screens.items.length >= max}
            onClick={() => picker.current?.click()}
          >
            <ImagePlus size={18} aria-hidden />
          </button>
          <span
            className={
              'min-w-0 flex-1 text-[11px] tabular-nums ' +
              (count > 2000 ? 'font-semibold text-rose-700' : 'text-slate-500')
            }
          >
            {count}/2000
          </span>
          {sending && (
            <button type="button" className={quiet + ' !px-1 !text-xs !text-rose-700'} onClick={cancel}>
              <Square size={13} fill="currentColor" aria-hidden />
              Cancelar
            </button>
          )}
          <button
            type="button"
            aria-label="Enviar instrucciones a OpenAI"
            className={primary + ' !px-1'}
            disabled={!ready}
            onClick={() => onSubmit()}
          >
            {sending ? (
              <Loader2 size={18} className="motion-safe:animate-spin" aria-hidden />
            ) : (
              <ArrowUp size={20} aria-hidden />
            )}
          </button>
        </div>
      </div>
      {count > 2000 && (
        <p role="alert" className="text-xs text-rose-700">
          Acorta tu mensaje a 2000 caracteres para enviarlo.
        </p>
      )}
      <div className="flex min-w-0 flex-wrap items-center justify-between gap-1">
        <button
          type="button"
          className={quiet + ' !min-w-0 !flex-1 !justify-start !gap-1.5 !px-1 !text-xs !text-emerald-800'}
          disabled={!deepReady || remaining < 3}
          aria-label="Revisión profunda"
          title="Dos revisores y una síntesis. Hasta 3 consultas privadas."
          onClick={() => onSubmit(true)}
        >
          <ScanSearch size={15} aria-hidden />
          <span className="text-left">Revisión profunda</span>
          <span className="ml-auto text-right text-[11px] font-normal text-slate-500">
            {remaining < 3 ? 'Necesitas 3 consultas' : 'Hasta 3 consultas'}
          </span>
        </button>
      </div>
    </>
  )
}
