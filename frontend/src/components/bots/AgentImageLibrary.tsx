'use client'

import { useEffect, useRef, useState } from 'react'
import {
  Check,
  Image as Picture,
  ImagePlus,
  Loader2,
  Maximize2,
  RefreshCw,
  Sparkles,
  Trash2,
  UploadCloud,
} from 'lucide-react'
import { apiBlob } from '@/lib/api'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { botOptions } from './useBotWorkspace'
import { imageSize, libraryPath, type AgentImage, type AgentImageLibrary, type ImageScope } from './agentImages'
import { botModelName } from './botStudio'
import { primary, quiet, secondary } from './BotFields'

type ScopeProps = ImageScope & { image: AgentImage }
// Show the small cached preview immediately. Only the latest visible trial
// and an explicitly opened viewer need the original. Share the same object
// URL between them and release it on close, scope change or a new turn.
function useOriginal({ account, user, image }: ScopeProps, enabled: boolean) {
  const [src, setSrc] = useState('')
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    setSrc('')
    setFailed(false)
    if (!enabled) return
    const abort = new AbortController()
    const timer = window.setTimeout(() => {
      abort.abort()
      setFailed(true)
    }, 15000)
    let url = ''
    void apiBlob(libraryPath + '/' + image.id, {
      signal: abort.signal,
      headers: botOptions(account, user).headers,
      authMode: 'passive',
    })
      .then((res) => {
        if (abort.signal.aborted) return
        if (
          res.success &&
          res.blob &&
          ['image/jpeg', 'image/png'].includes(res.blob.type) &&
          res.blob.size === image.size
        ) {
          url = URL.createObjectURL(res.blob)
          setSrc(url)
        } else setFailed(true)
      })
      .catch(() => {
        if (!abort.signal.aborted) setFailed(true)
      })
      .finally(() => window.clearTimeout(timer))
    return () => {
      window.clearTimeout(timer)
      abort.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [account, user, image.id, image.size, enabled])
  return { src: (enabled && src) || 'data:image/jpeg;base64,' + image.thumbnail, failed }
}

function FullImage(props: ScopeProps) {
  const preview = useOriginal(props, true)
  return <OriginalPreview {...preview} name={props.image.name} />
}

function OriginalPreview({ src, failed, name }: { src: string; failed: boolean; name: string }) {
  return (
    <div className="flex min-h-32 flex-col items-center justify-center rounded-xl bg-slate-50 p-2">
      <img src={src} alt={name} className="max-h-[52dvh] w-full rounded-lg object-contain" />
      {failed && (
        <span className="mt-2 text-xs text-amber-800" role="status">
          Solo se pudo cargar la miniatura.
        </span>
      )}
    </div>
  )
}

type ThumbProps = ScopeProps & { large?: boolean; latest?: boolean }

export function ImageThumb(props: ThumbProps) {
  const { account, user, image } = props
  return <ScopedThumb key={account + '/' + user + '/' + image.id} {...props} />
}

function ScopedThumb({ account, user, image, large = false, latest = false }: ThumbProps) {
  const [show, setShow] = useState(false)
  const { src, failed } = useOriginal({ account, user, image }, show || (large && latest))
  return (
    <>
      <button
        type="button"
        onClick={() => setShow(true)}
        aria-label={'Ampliar ' + image.name}
        className={
          'group relative block shrink-0 overflow-hidden rounded-lg bg-slate-100 ring-1 ring-black/5 ' +
          (large ? 'mb-2 w-full' : 'h-16 w-16')
        }
      >
        <img
          src={src}
          className={large ? 'mx-auto max-h-52 w-full object-contain' : 'h-full w-full object-cover'}
          alt={image.name}
        />
        <span className="absolute bottom-1 right-1 rounded-md bg-black/45 p-1 text-white transition-colors group-hover:bg-black/70">
          <Maximize2 size={12} />
        </span>
      </button>
      {show && (
        <AdminFormDialog
          open
          title="Vista de la imagen"
          icon={Picture}
          description={
            <span className="block truncate">
              {image.name} · {imageSize(image.size)}
            </span>
          }
          size="user"
          onClose={() => setShow(false)}
          footer={
            <button type="button" className={secondary} onClick={() => setShow(false)}>
              Cerrar
            </button>
          }
        >
          <OriginalPreview src={src} failed={failed} name={image.name} />
        </AdminFormDialog>
      )}
    </>
  )
}

function pickerFileText(selected: AgentImage | undefined) {
  return selected ? selected.name + ' · ' + imageSize(selected.size) : 'Selecciona o sube una imagen para esta ficha.'
}

export function AgentImagePicker({
  library,
  used,
  initial,
  onClose,
  onChoose,
}: {
  library: AgentImageLibrary
  used: string[]
  initial?: string
  onClose: () => void
  onChoose: (image: AgentImage) => void
}) {
  const file = useRef<HTMLInputElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const [selected, setSelected] = useState(initial)
  const [confirm, setConfirm] = useState(false)
  const [feedback, setFeedback] = useState('')
  const [dragging, setDragging] = useState(false)
  const { action, images, loaded, error } = library
  const current = images.find((row) => row.id === selected)
  const busy = !!action
  const full = images.length >= 40
  const taken = !!current && used.includes(current.id)
  async function upload(file?: File) {
    if (!file || busy || full) return
    setConfirm(false)
    setFeedback('')
    const result = await library.upload(file)
    if (!result?.image) return
    setSelected(result.image.id)
    setFeedback(
      result.existing ? 'Ya estaba guardada. Hemos seleccionado esa imagen.' : 'Imagen guardada en la biblioteca.'
    )
    list.current?.scrollTo?.({ top: 0 })
  }
  function pick(id: string) {
    setSelected(id)
    setFeedback('')
    setConfirm(false)
    library.clearError()
  }
  return (
    <AdminFormDialog
      open
      icon={Picture}
      title="Biblioteca de imágenes"
      size="user"
      description="Solo sube material que puedas compartir con clientes. La biblioteca se comparte entre los agentes de esta cuenta."
      busy={busy && action !== 'list'}
      onClose={onClose}
      footer={
        confirm && current ? (
          <div className="flex w-full flex-wrap items-center justify-between gap-2">
            <span className="min-w-36 flex-1 text-xs leading-5 text-slate-700">
              Se quitará de la biblioteca. Los chats conservarán sus imágenes.
            </span>
            <button type="button" className={quiet} disabled={busy} onClick={() => setConfirm(false)}>
              Cancelar
            </button>
            <button
              type="button"
              disabled={busy}
              className={primary + ' !bg-rose-700'}
              onClick={async () => {
                const res = await library.remove(current.id)
                if (res) {
                  setSelected(undefined)
                  setFeedback('Imagen retirada.')
                }
                setConfirm(false)
              }}
            >
              {action === 'remove' ? 'Quitando…' : 'Quitar de la biblioteca'}
            </button>
          </div>
        ) : (
          <>
            <button type="button" disabled={busy} className={quiet} onClick={onClose}>
              Cancelar
            </button>
            <button
              type="button"
              className={primary}
              disabled={busy || !current || taken}
              onClick={() => current && !taken && onChoose(current)}
            >
              <Check size={16} />
              Usar imagen
            </button>
          </>
        )
      }
    >
      <div className="min-w-0 space-y-3">
        <input
          className="hidden"
          type="file"
          accept="image/jpeg,image/png,.jpg,.jpeg,.png"
          ref={file}
          aria-label="Archivo de imagen"
          onChange={(e) => {
            void upload(e.currentTarget.files?.[0])
            e.currentTarget.value = ''
          }}
        />
        <button
          type="button"
          className={
            'flex min-h-[90px] w-full flex-wrap items-center justify-center gap-3 rounded-xl border border-dashed p-3 text-left outline-offset-2 transition-colors disabled:opacity-65 ' +
            (dragging
              ? 'border-emerald-600 bg-emerald-100'
              : 'border-emerald-300 bg-emerald-50/60 hover:border-emerald-500 hover:bg-emerald-50')
          }
          disabled={busy || full}
          onClick={() => file.current?.click()}
          onDragOver={(e) => {
            e.preventDefault()
            setDragging(true)
          }}
          onDragLeave={() => setDragging(false)}
          onDrop={(e) => {
            e.preventDefault()
            setDragging(false)
            if (e.dataTransfer.files.length !== 1) {
              library.report('Suelta una sola imagen.')
              return
            }
            void upload(e.dataTransfer.files[0])
          }}
        >
          <span className="grid size-10 shrink-0 place-items-center rounded-xl border border-emerald-100 bg-white text-emerald-700">
            {action === 'upload' ? <Loader2 className="animate-spin" size={20} /> : <UploadCloud size={20} />}
          </span>
          <span className="min-w-0">
            <span className="block text-sm font-semibold text-emerald-900">
              {action === 'upload' ? 'Subiendo imagen…' : full ? 'Biblioteca llena' : 'Subir imagen'}
            </span>
            <span className="mt-0.5 block text-xs leading-5 text-slate-600">
              {full ? 'Retira una imagen para liberar un espacio.' : 'Elige o arrastra un JPG o PNG de hasta 5 MB.'}
            </span>
          </span>
        </button>
        <div className="flex items-center justify-between gap-2">
          <p className="text-[13px] font-semibold text-slate-800">
            Imágenes de la cuenta <span className="ml-1 font-normal text-slate-500">{images.length}/40</span>
          </p>
          <button
            type="button"
            aria-label="Actualizar biblioteca"
            disabled={busy}
            className={quiet + ' !px-2'}
            onClick={() => {
              setFeedback('')
              setConfirm(false)
              void library.refresh()
            }}
          >
            <RefreshCw size={15} className={action === 'list' ? 'animate-spin' : ''} />
          </button>
        </div>
        {error && (
          <p role="alert" className="rounded-xl bg-rose-50 p-3 text-xs text-rose-800">
            {error}
          </p>
        )}
        {feedback && (
          <p className="text-xs text-emerald-800" role="status">
            {feedback}
          </p>
        )}
        {!images.length && loaded ? (
          <div className="grid justify-items-center gap-2 rounded-xl border border-slate-100 bg-slate-50/75 px-4 py-7 text-center text-xs text-slate-600">
            <ImagePlus className="text-slate-400" size={25} />
            Aquí podrás reutilizar afiches, horarios y fotos de productos.
          </div>
        ) : (
          <div ref={list} className="grid max-h-[40dvh] grid-cols-2 gap-2 overflow-y-auto p-1.5 sm:grid-cols-4">
            {images.map((image) => {
              const checked = current?.id === image.id
              const linked = used.includes(image.id)
              return (
                <button
                  type="button"
                  key={image.id}
                  aria-pressed={checked}
                  title={image.name}
                  disabled={busy}
                  onClick={() => pick(image.id)}
                  className={
                    'relative min-w-0 overflow-hidden rounded-xl border bg-white p-1 text-left transition-colors ' +
                    (checked
                      ? 'border-emerald-600 ring-2 ring-emerald-100'
                      : 'border-slate-200 hover:border-emerald-500')
                  }
                >
                  <img
                    src={'data:image/jpeg;base64,' + image.thumbnail}
                    alt=""
                    className="aspect-[4/3] w-full rounded-lg bg-slate-50 object-contain"
                  />
                  {checked && (
                    <span className="absolute right-2 top-2 grid h-5 w-5 place-items-center rounded-full bg-emerald-700 text-white ring-2 ring-white">
                      <Check size={13} />
                    </span>
                  )}
                  <span className="block truncate px-1 pb-1 pt-2 text-xs font-medium text-slate-800">{image.name}</span>
                  {linked && (
                    <span className="block px-1 pb-1 text-[11px] font-medium text-emerald-700">Ya vinculada</span>
                  )}
                </button>
              )
            })}
          </div>
        )}
        <div className="flex min-h-11 items-center justify-between gap-2 text-xs text-slate-600">
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {taken ? 'Esta imagen ya está en otra ficha del agente.' : pickerFileText(current)}
          </span>
          {current && !taken && !confirm && current.id !== initial && (
            <button
              type="button"
              disabled={busy}
              className={quiet + ' !px-2 hover:!bg-rose-50 hover:!text-rose-700'}
              aria-label="Quitar de la biblioteca"
              title="Quitar de la biblioteca"
              onClick={() => {
                library.clearError()
                setConfirm(true)
              }}
            >
              <Trash2 size={16} />
            </button>
          )}
        </div>
      </div>
    </AdminFormDialog>
  )
}

export function ReadAgentImage({
  image,
  model,
  keyRevision,
  library,
  text,
  remaining,
  onApply,
  onClose,
  ...scope
}: ScopeProps & {
  model: string
  keyRevision: number
  library: AgentImageLibrary
  text: string
  remaining: number
  onApply: (text: string) => void
  onClose: () => void
}) {
  const [review, setReview] = useState<string>()
  const [mode, setMode] = useState<'append' | 'replace'>(text ? 'append' : 'replace')
  const busy = library.action === 'read'
  const proposed = (mode === 'append' && text.trim() ? text.trim() + '\n\n' : '') + (review || '').trim()
  const tooLong = Array.from(proposed).length > remaining
  return (
    <AdminFormDialog
      open
      icon={Sparkles}
      size="account"
      title={review === undefined ? 'Leer imagen con IA' : 'Revisar información'}
      busy={busy}
      description={
        review === undefined
          ? 'Se enviará esta imagen a OpenAI con ' +
            botModelName(model) +
            '. Esta lectura usa saldo y cuenta como una consulta de configuración.'
          : 'Comprueba el texto, las fechas y los importes antes de añadirlos al borrador.'
      }
      onClose={onClose}
      footer={
        <>
          <button type="button" className={quiet} onClick={onClose} disabled={busy}>
            Cancelar
          </button>
          {review === undefined ? (
            <button
              type="button"
              className={primary}
              disabled={!!library.action}
              onClick={async () => {
                const result = await library.read(image.id, model, keyRevision)
                if (result?.text) setReview(result.text)
              }}
            >
              {busy ? <Loader2 size={16} className="animate-spin" /> : <Sparkles size={16} />}
              {busy ? 'Leyendo…' : 'Enviar a OpenAI'}
            </button>
          ) : (
            <button
              type="button"
              className={primary}
              disabled={tooLong || !review.trim()}
              onClick={() => onApply(proposed)}
            >
              Aplicar a la ficha
            </button>
          )}
        </>
      }
    >
      <div className="space-y-3">
        {review === undefined ? (
          <FullImage key={scope.account + '/' + scope.user + '/' + image.id} {...scope} image={image} />
        ) : (
          <>
            <div className="flex items-center gap-3">
              <img
                className="h-14 w-14 rounded-lg bg-slate-50 object-contain"
                src={'data:image/jpeg;base64,' + image.thumbnail}
                alt=""
              />
              <p className="truncate text-sm font-medium">{image.name}</p>
            </div>
            <label className="block text-xs font-medium text-slate-700">
              Texto sugerido
              <textarea
                value={review}
                onChange={(e) => setReview(e.target.value)}
                rows={7}
                className="mt-2 block w-full resize-y rounded-xl border border-slate-200 p-3 text-sm font-normal leading-6 outline-emerald-600"
              />
            </label>
            {text.trim() && (
              <div className="flex flex-wrap gap-4 text-xs">
                {(['append', 'replace'] as const).map((value) => (
                  <label key={value} className="flex items-center gap-2 py-2">
                    <input
                      type="radio"
                      className="accent-emerald-700"
                      name="readMode"
                      checked={mode === value}
                      onChange={() => setMode(value)}
                    />
                    {value === 'append' ? 'Añadir al contenido' : 'Reemplazar contenido'}
                  </label>
                ))}
              </div>
            )}
            {tooLong && (
              <p role="alert" className="text-xs text-amber-800">
                Reduce el contenido a {remaining} caracteres como máximo.
              </p>
            )}
          </>
        )}
        {library.error && (
          <p role="alert" className="rounded-xl bg-rose-50 p-3 text-xs text-rose-800">
            {library.error}
          </p>
        )}
      </div>
    </AdminFormDialog>
  )
}
