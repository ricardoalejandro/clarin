import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, ArrowRight, ChevronLeft, ChevronRight, FileText, ImageOff, ImagePlus, Loader2, Trash2, X } from 'lucide-react'
import { PHOTO_BATCH_LIMIT, PHOTO_BATCH_MIB, movePhoto, type Attachment, type AttachmentDraft } from './chatAttachmentsDraft'
import { albumSwipe } from './mediaAlbums'

const control = 'inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-40'
const reorderType = 'application/x-clarin-photo'

function Thumbnail({ item }: { item: Attachment }) {
  const [source, setSource] = useState<string | null>()
  useEffect(() => {
    let current = true
    let url = ''
    void item.photo?.ready.then(() => {
      if (!current) return
      if (item.photo?.thumbnail) url = URL.createObjectURL(item.photo.thumbnail)
      setSource(url || null)
    })
    return () => { current = false; if (url) URL.revokeObjectURL(url) }
  }, [item.photo])
  if (source === null) return <ImageOff className="m-auto h-4 w-4 text-slate-500" />
  return source
    ? <img src={source} alt="" draggable={false} decoding="async" className="h-full w-full rounded-lg object-cover" />
    : <Loader2 className="m-auto h-4 w-4 text-emerald-600 motion-safe:animate-spin" />
}

type PreviewProps = {
  draft: AttachmentDraft
  onChange: (draft: AttachmentDraft) => void
  onAdd: () => void
  onRemove: () => void
  onClose: () => void
}

export function AttachmentPreview({ draft, onChange, onAdd, onRemove, onClose }: PreviewProps) {
  const { items, index } = draft
  const selected = items[index]
  const photos = selected.type === 'image'
  const multiple = items.length > 1
  const selectedRef = useRef<HTMLButtonElement>(null)
  const swipeStart = useRef<{ x: number; y: number } | null>(null)
  const [destination, setDestination] = useState<number>()
  const [failed, setFailed] = useState<string>()
  const select = (index: number) => { if (items[index]) onChange({ ...draft, index }) }
  const move = (to: number) => onChange(movePhoto(draft, index, to))
  useEffect(() => {
    selected.photo?.prioritize()
    selectedRef.current?.scrollIntoView?.({ block: 'nearest', inline: 'nearest' })
  }, [selected.id, selected.photo, index])
  const label = photos ? (multiple ? `Foto ${index + 1} de ${items.length}` : 'Imagen')
    : selected.type === 'video' ? 'Video' : selected.type === 'gif' ? 'GIF' : selected.type === 'audio' ? 'Audio' : 'Documento'
  return <>
    <div className="flex shrink-0 items-center gap-1 border-b border-slate-200 p-1">
      <button type="button" onClick={onClose} className={control} aria-label="Cancelar adjunto"><X className="h-5 w-5" /></button>
      <span className="min-w-0 flex-1 text-sm font-semibold text-slate-700" role="status">{label}</span>
      {multiple && <>
        <button type="button" className={control} disabled={!index} onClick={() => move(index - 1)} aria-label="Mover foto a la izquierda" title="Mover foto a la izquierda"><ArrowLeft className="h-4 w-4" /></button>
        <button type="button" className={control} disabled={index === items.length - 1} onClick={() => move(index + 1)} aria-label="Mover foto a la derecha" title="Mover foto a la derecha"><ArrowRight className="h-4 w-4" /></button>
        <button type="button" className={control + ' text-rose-600'} aria-label="Quitar foto seleccionada" onClick={onRemove} title="Quitar foto"><Trash2 className="h-4 w-4" /></button>
      </>}
      {photos && <button type="button" className={control + ' text-emerald-700'} disabled={items.length === PHOTO_BATCH_LIMIT} aria-label="Añadir fotos" title={`Añadir fotos (máximo ${PHOTO_BATCH_LIMIT})`} onClick={onAdd}><ImagePlus className="h-5 w-5" /></button>}
    </div>
    <div className="relative flex min-h-0 flex-1 items-center justify-center overflow-hidden bg-slate-50 p-2"
      onTouchStart={event => {
        const point = event.touches[0]
        swipeStart.current = multiple && event.touches.length === 1 ? { x: point.clientX, y: point.clientY } : null
      }}
      onTouchEnd={event => {
        const start = swipeStart.current
        swipeStart.current = null
        const point = event.changedTouches[0]
        if (!start || !point) return
        const step = albumSwipe(point.clientX - start.x, point.clientY - start.y)
        if (step) select(index + step)
      }}>
      {photos || selected.type === 'gif' ? (
        failed === selected.id ? <p role="alert" className="text-sm text-rose-700">No se pudo mostrar esta imagen.</p>
        : <img key={selected.id} src={selected.previewUrl} draggable={false} onError={() => setFailed(selected.id)} className="max-h-full max-w-full rounded-lg object-contain shadow-sm" alt={photos ? 'Vista previa del adjunto' : 'Vista previa del GIF'} />
      ) : selected.type === 'video' ? (
        <video src={selected.previewUrl} className="max-h-full max-w-full rounded-lg object-contain shadow-sm" controls playsInline />
      ) : (
        <div className="flex max-h-full max-w-sm flex-col items-center gap-2 overflow-y-auto rounded-2xl border border-slate-200 bg-white p-4 text-center shadow-sm">
          <FileText className="h-10 w-10 shrink-0 text-blue-500" />
          <p className="break-all text-sm font-semibold text-slate-800">{selected.file.name}</p>
          <p className="text-xs text-slate-500">{(selected.file.size / 1024 / 1024).toFixed(2)} MB</p>
        </div>
      )}
      {multiple && <>
        <button type="button" className={control + ' absolute left-1 bg-white/90 shadow-sm'} aria-label="Foto anterior" disabled={!index} onClick={() => select(index - 1)}><ChevronLeft className="h-5 w-5" /></button>
        <button type="button" className={control + ' absolute right-1 bg-white/90 shadow-sm'} aria-label="Foto siguiente" disabled={index === items.length - 1} onClick={() => select(index + 1)}><ChevronRight className="h-5 w-5" /></button>
      </>}
    </div>
    {photos && <span className="shrink-0 bg-slate-50 px-2 py-1 text-center text-xs text-slate-600">Hasta {PHOTO_BATCH_LIMIT} fotos · {PHOTO_BATCH_MIB} MB en total</span>}
    {multiple && <div role="group" aria-label="Fotos para enviar" className="flex min-w-0 shrink-0 gap-1 overflow-x-auto border-t border-slate-200 bg-white px-2 py-1.5">
      {items.map((item, position) => <button
        type="button" key={item.id} ref={position === index ? selectedRef : undefined}
        aria-label={`Foto ${position + 1} de ${items.length}${item.caption ? ', con pie de foto' : ''}`}
        aria-pressed={position === index}
        className={`relative flex h-14 w-14 shrink-0 items-center rounded-xl border-2 p-0.5 focus-visible:ring-2 focus-visible:ring-emerald-600 ${destination === position ? 'border-emerald-400 bg-emerald-100' : position === index ? 'border-emerald-600' : 'border-transparent'}`}
        onClick={() => select(position)}
        onKeyDown={event => {
          if (!['ArrowLeft', 'ArrowRight'].includes(event.key)) return
          event.preventDefault()
          const next = position + (event.key === 'ArrowLeft' ? -1 : 1)
          if (!items[next]) return
          if (event.altKey) onChange(movePhoto(draft, position, next))
          else {
            select(next)
            const button = event.currentTarget.parentElement?.children[next] as HTMLElement | undefined
            button?.focus()
          }
        }}
        draggable
        onDragStart={event => { event.dataTransfer.setData(reorderType, item.id); event.dataTransfer.effectAllowed = 'move' }}
        onDragOver={event => {
          if (!event.dataTransfer.types?.includes(reorderType)) return
          event.preventDefault()
          setDestination(position)
        }}
        onDragLeave={() => setDestination(undefined)}
        onDragEnd={() => setDestination(undefined)}
        onDrop={event => {
          if (!event.dataTransfer.types?.includes(reorderType)) return
          const from = items.findIndex(candidate => candidate.id === event.dataTransfer.getData(reorderType))
          if (from < 0) return
          event.preventDefault()
          setDestination(undefined)
          onChange(movePhoto(draft, from, position))
        }}
      >
        <Thumbnail item={item} />
        <span className="pointer-events-none absolute bottom-1 right-1 rounded-md bg-slate-950/75 px-1 text-[10px] font-bold text-white">{position + 1}</span>
      </button>)}
    </div>}
  </>
}
