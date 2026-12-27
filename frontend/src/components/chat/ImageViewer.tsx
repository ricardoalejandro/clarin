'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { AlertCircle, ChevronLeft, ChevronRight, Download, Loader2, MessageSquare, RefreshCw, RotateCw, X, ZoomIn, ZoomOut } from 'lucide-react'
import type { Message } from '@/types/chat'
import { canonicalChatMediaUrl } from '@/utils/chatMediaUrl'
import { useChatMedia } from './useChatMedia'
import { albumSwipe } from './mediaAlbums'
import { useImageViewportGestures } from '@/hooks/useImageViewportGestures'
import { OPERATIONAL_OVERLAY_LAYERS, useOperationalOverlayPortal, useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'

interface ImageViewerProps {
  src: string
  alt?: string
  messageId?: string
  providerId?: string
  mediaSize?: number
  album?: {
    items: Message[]
    index: number
    onNavigate: (id: string) => void
    onShowMessage: () => void
  }
  isOpen: boolean
  onClose: () => void
}

function AlbumArrow({ direction, disabled, navigate }: {
  direction: -1 | 1
  disabled: boolean
  navigate: (offset: number) => void
}) {
  const back = direction === -1
  const Icon = back ? ChevronLeft : ChevronRight
  return (
    <button type="button" aria-label={back ? 'Anterior' : 'Siguiente'} aria-keyshortcuts={back ? 'ArrowLeft' : 'ArrowRight'}
      disabled={disabled} onClick={() => navigate(direction)}
      className="group pointer-events-auto relative mx-2 sm:mx-5 inline-flex size-11 shrink-0 items-center justify-center rounded-full bg-black/60 text-white shadow-sm ring-1 ring-inset ring-white/25 transition-colors enabled:hover:bg-black/85 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white disabled:opacity-30 motion-reduce:transition-none">
      <Icon size={26} aria-hidden />
      <span aria-hidden className={`pointer-events-none absolute ${back ? 'left-full ml-2' : 'right-full mr-2'} whitespace-nowrap rounded-lg bg-black/85 px-2.5 py-1.5 text-xs opacity-0 transition-opacity group-hover:opacity-100 group-focus-visible:opacity-100 motion-reduce:transition-none`}>
        {back ? 'Anterior (←)' : 'Siguiente (→)'}
      </span>
    </button>
  )
}

export default function ImageViewer({ src, alt, isOpen, onClose, messageId, providerId, album, mediaSize }: ImageViewerProps) {
  const [rotation, setRotation] = useState(0)
  const [phase, setPhase] = useState<'loading' | 'ready' | 'error'>('loading')
  const [attempt, setAttempt] = useState(0)
  const item = album?.items[album.index]
  const video = item?.message_type === 'video'
  const mediaLabel = video ? 'video' : 'imagen'
  const previous = album?.items[album.index - 1]
  const next = album?.items[album.index + 1]
  const enabled = isOpen && phase !== 'error'
  const { src: source, issue, retry } = useChatMedia(src, video ? 'video' : 'full', enabled, messageId, item?.media_size ?? mediaSize, item?.message_id || providerId, { priority: 'viewer' })
  // Warm just the two neighboring stills, never whole albums or video files.
  useChatMedia(canonicalChatMediaUrl(previous?.media_url), 'full', enabled && previous?.message_type === 'image', previous?.id, previous?.media_size, previous?.message_id, { priority: 'prefetch' })
  useChatMedia(canonicalChatMediaUrl(next?.media_url), 'full', enabled && next?.message_type === 'image', next?.id, next?.media_size, next?.message_id, { priority: 'prefetch' })
  const imageSessionKey = `${isOpen}:${messageId}:${src}:${attempt}`
  const gestureStart = useRef<{ id: number; x: number; y: number } | null>(null)
  const navigate = useCallback((offset: number) => {
    if (!album) return
    const destination = album.items[album.index + offset]
    if (destination) album.onNavigate(destination.id)
  }, [album])
  const imageSessionRef = useRef(imageSessionKey)
  imageSessionRef.current = imageSessionKey
  const dialogRef = useRef<HTMLDivElement>(null)
  const onCloseRef = useRef(onClose)
  onCloseRef.current = onClose
  const historyMarkerRef = useRef(`image-${Date.now()}-${Math.random().toString(36).slice(2)}`)
  const historyActiveRef = useRef(false)
  const surfaceRef = useRef<HTMLDivElement>(null)
  const imageRef = useRef<HTMLImageElement>(null)
  const videoRef = useRef<HTMLVideoElement>(null)
  useEffect(() => {
    const player = videoRef.current
    if (!player) return
    return () => {
      if (player.isConnected) return
      player.pause()
      player.removeAttribute('src')
      player.load()
    }
  }, [source, imageSessionKey])
  const operationalPortal = useOperationalOverlayPortal()
  useOperationalOverlayRegistration(isOpen, 'chat-image-viewer')

  const closeViewer = useCallback(() => {
    if (historyActiveRef.current && window.history.state?.__clarinImageViewer === historyMarkerRef.current) {
      historyActiveRef.current = false
      window.history.back()
    }
    onCloseRef.current()
  }, [])

  useEffect(() => {
    if (!isOpen) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const openedURL = window.location.href
    let disposed = false
    // Wait for the effect to survive React's mount/cleanup replay. The microtask
    // runs before the next user input, without creating duplicate Back entries.
    queueMicrotask(() => {
      if (disposed) return
      const currentState = window.history.state && typeof window.history.state === 'object' ? window.history.state : {}
      window.history.pushState({ ...currentState, __clarinImageViewer: historyMarkerRef.current }, '')
      historyActiveRef.current = true
    })
    const focusFrame = requestAnimationFrame(() => dialogRef.current?.focus())
    const handleBack = (event: PopStateEvent) => {
      if (!historyActiveRef.current || event.state?.__clarinImageViewer === historyMarkerRef.current) return
      historyActiveRef.current = false
      onCloseRef.current()
    }
    window.addEventListener('popstate', handleBack)
    return () => {
      disposed = true
      cancelAnimationFrame(focusFrame)
      window.removeEventListener('popstate', handleBack)
      if (historyActiveRef.current && window.history.state?.__clarinImageViewer === historyMarkerRef.current) {
        historyActiveRef.current = false
        // A source/owner disappearing must not leave a marker on a new route.
        if (window.location.href === openedURL) window.history.back()
        else {
          const { __clarinImageViewer: _marker, ...rest } = window.history.state
          window.history.replaceState(rest, '')
        }
      }
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true })
    }
  }, [isOpen])

  useEffect(() => {
    setPhase('loading')
    setAttempt(0)
    setRotation(0)
    gestureStart.current = null
  }, [src, isOpen, messageId])

  useEffect(() => {
    if (!isOpen || phase !== 'loading' || issue) return
    const timeout = window.setTimeout(() => setPhase('error'), 30_000)
    return () => window.clearTimeout(timeout)
  }, [attempt, isOpen, phase, src, messageId, issue])

  const isCompactTouchViewer = useCallback(() => (
    typeof window !== 'undefined'
    && window.innerWidth < 768
    && window.matchMedia('(pointer: coarse)').matches
  ), [])

  const minimumScale = useCallback(() => isCompactTouchViewer() ? 1 : 0.25, [isCompactTouchViewer])

  const gestures = useImageViewportGestures({ sourceKey: imageSessionKey, active: isOpen && !video, viewportRef: surfaceRef, contentRef: imageRef, minScale: minimumScale, maxScale: 5, rotation, wheelMode: 'always', wheelScopeRef: dialogRef, doubleTapZoom: true })
  const view = gestures.transform
  const viewRef = useRef(view)
  viewRef.current = view
  const zoomAtPoint = gestures.zoomTo
  const resetView = useCallback(() => { setRotation(0); gestures.reset() }, [gestures.reset])
  useEffect(() => {
    if (!isOpen) return
    const previousOverflow = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => { document.body.style.overflow = previousOverflow }
  }, [isOpen])

  useEffect(() => {
    if (!isOpen) return
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Tab') {
        const controls = Array.from(dialogRef.current?.querySelectorAll<HTMLElement>('button:not([disabled]), a[href], video[controls], [tabindex="0"]') || [])
          .filter(element => !element.hidden && getComputedStyle(element).display !== 'none')
        const first = controls[0]
        const last = controls[controls.length - 1]
        if (event.shiftKey && (document.activeElement === first || document.activeElement === dialogRef.current)) {
          event.preventDefault()
          last?.focus()
        } else if (!event.shiftKey && (document.activeElement === last || document.activeElement === dialogRef.current)) {
          event.preventDefault()
          first?.focus()
        }
        return
      }
      if (album && !event.altKey && !event.ctrlKey && !event.metaKey && !(event.target instanceof HTMLVideoElement)) {
        const offset = event.key === 'ArrowLeft' ? -1 : event.key === 'ArrowRight' ? 1
          : event.key === 'Home' ? -album.index : event.key === 'End' ? album.items.length - 1 - album.index : undefined
        if (offset !== undefined) {
          event.preventDefault()
          event.stopPropagation()
          navigate(offset)
          return
        }
      }
      if ((video || event.altKey || event.ctrlKey || event.metaKey) && event.key !== 'Escape') return
      switch (event.key) {
        case 'Escape':
          event.preventDefault()
          event.stopPropagation()
          event.stopImmediatePropagation()
          closeViewer()
          break
        case '+':
        case '=':
          zoomAtPoint(viewRef.current.scale + 0.25)
          break
        case '-':
          zoomAtPoint(viewRef.current.scale - 0.25)
          break
        case 'r':
          setRotation(value => value + 90)
          break
        case '0':
          resetView()
          break
      }
    }
    window.addEventListener('keydown', handleKeyDown, true)
    return () => window.removeEventListener('keydown', handleKeyDown, true)
  }, [isOpen, closeViewer, resetView, zoomAtPoint, navigate, album, video])

  const rotate = () => setRotation(value => value + 90)

  const handleDownload = () => {
    if (!source) return
    const link = document.createElement('a')
    link.href = source
    link.download = item?.media_filename || alt || (album ? `${mediaLabel}-${album.index + 1}` : 'imagen')
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
  }

  if (!isOpen || typeof document === 'undefined') return null

  return createPortal(
    <div ref={dialogRef} tabIndex={-1} data-chat-overlay="image-viewer" className="app-viewport pointer-events-auto fixed flex flex-col overflow-hidden bg-black/90 outline-none" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }} role="dialog" aria-modal="true" aria-label={album ? 'Visor de álbum' : alt || 'Visor de imagen'}>
      <div className="safe-area-top safe-area-x flex min-h-14 shrink-0 items-center justify-between gap-2 bg-black/50 px-2 py-1 backdrop-blur-sm sm:px-4 sm:py-3">
        <div className="min-w-0 truncate text-sm font-medium text-white" aria-live="polite" aria-atomic="true">{album ? `${album.index + 1} de ${album.items.length}` : alt || 'Imagen'}</div>
        <div className="flex items-center gap-0.5 sm:gap-1">
          {!video && <>
          <button type="button" onClick={() => zoomAtPoint(viewRef.current.scale + 0.25)} className="hidden h-11 w-11 items-center justify-center rounded-xl text-white/80 transition hover:bg-white/10 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white sm:inline-flex sm:h-auto sm:w-auto sm:rounded-lg sm:p-2" title="Acercar (+)" aria-label="Acercar imagen"><ZoomIn className="h-5 w-5" /></button>
          <button type="button" onClick={() => zoomAtPoint(viewRef.current.scale - 0.25)} className="hidden h-11 w-11 items-center justify-center rounded-xl text-white/80 transition hover:bg-white/10 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white sm:inline-flex sm:h-auto sm:w-auto sm:rounded-lg sm:p-2" title="Alejar (-)" aria-label="Alejar imagen"><ZoomOut className="h-5 w-5" /></button>
          <span data-testid="image-viewer-scale" className="hidden min-w-[50px] px-1 text-center text-sm text-white/70 min-[375px]:inline">{Math.round(view.scale * 100)}%</span>
          <button type="button" onClick={rotate} className="flex h-11 w-11 items-center justify-center rounded-xl text-white/80 transition hover:bg-white/10 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white sm:h-auto sm:w-auto sm:rounded-lg sm:p-2" title="Rotar (R)" aria-label="Rotar imagen"><RotateCw className="h-5 w-5" /></button>
          </>}
          <button type="button" onClick={handleDownload} disabled={phase !== 'ready' || !source} className="flex h-11 w-11 items-center justify-center rounded-xl text-white/80 transition hover:bg-white/10 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white disabled:opacity-40 sm:h-auto sm:w-auto sm:rounded-lg sm:p-2" title="Descargar" aria-label={`Descargar ${mediaLabel}`}><Download className="h-5 w-5" /></button>
          <button type="button" onClick={closeViewer} className="flex h-11 w-11 items-center justify-center rounded-xl text-white/80 transition hover:bg-white/10 hover:text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white sm:h-auto sm:w-auto sm:rounded-lg sm:p-2" title="Cerrar (Esc)" aria-label="Cerrar visor"><X className="h-6 w-6" /></button>
        </div>
      </div>

      <div className="relative flex min-h-0 flex-1 flex-col">
        <div
          ref={surfaceRef}
          data-testid="image-viewer-surface"
          className={`flex min-h-0 flex-1 items-center justify-center overflow-hidden overscroll-none ${video ? '' : 'cursor-grab active:cursor-grabbing'}`}
          {...(video ? { style: { touchAction: 'pan-y' } } : gestures.viewportProps)}
          onPointerDownCapture={event => {
            gestureStart.current = album && event.pointerType === 'touch' && event.isPrimary && view.scale === 1
              ? { id: event.pointerId, x: event.clientX, y: event.clientY } : null
          }}
          onPointerCancelCapture={() => { gestureStart.current = null }}
          onPointerUpCapture={event => {
            const start = gestureStart.current
            gestureStart.current = null
            if (start?.id !== event.pointerId || view.scale !== 1) return
            const direction = albumSwipe(event.clientX - start.x, event.clientY - start.y)
            if (direction) navigate(direction)
          }}
          data-image-viewport
          data-image-scale={view.scale}
          data-image-x={view.x}
          data-image-y={view.y}
          onClick={event => { if (event.target === event.currentTarget && !isCompactTouchViewer()) closeViewer() }}
        >
          {phase === 'loading' && !issue && <div className="pointer-events-none absolute flex items-center gap-2 text-sm text-white/80" role="status"><Loader2 className="h-5 w-5 animate-spin motion-reduce:animate-none" aria-hidden />Cargando {mediaLabel}…</div>}
          {phase === 'error' || issue ? <div className="flex flex-col items-center gap-3 px-6 text-center text-white" role="alert" onPointerDown={event => event.stopPropagation()}><AlertCircle className="h-7 w-7 text-white/70" aria-hidden /><p className="text-sm">{issue === 'unavailable' ? 'Archivo no disponible.' : `No se pudo cargar ${video ? 'el video' : 'la imagen'}.`}</p>{issue !== 'unavailable' && <button type="button" onClick={() => { retry(); setAttempt(value => value + 1); setPhase('loading') }} className="inline-flex min-h-11 items-center gap-2 rounded-xl bg-white/10 px-4 text-sm font-semibold hover:bg-white/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-white"><RefreshCw className="h-4 w-4" aria-hidden />Reintentar {mediaLabel}</button>}</div> : source && (video ? (
            <video key={imageSessionKey} ref={videoRef} src={source} controls playsInline preload="metadata" aria-label="Video del álbum"
              className="max-h-full max-w-full object-contain"
              onLoadedMetadata={() => { if (imageSessionRef.current === imageSessionKey) setPhase('ready') }}
              onError={() => { if (imageSessionRef.current === imageSessionKey) setPhase('error') }} />
          ) : <img
            key={imageSessionKey}
            ref={imageRef}
            src={source}
            alt={alt || 'Imagen'}
            className={`max-h-[90%] max-w-[90%] select-none object-contain will-change-transform transition-opacity duration-150 motion-reduce:transition-none ${phase === 'ready' ? 'opacity-100' : 'opacity-0'}`}
            style={gestures.transformStyle}
            onLoad={() => { if (imageSessionRef.current === imageSessionKey) { setPhase('ready'); gestures.reclamp() } }}
            onError={() => { if (imageSessionRef.current === imageSessionKey) setPhase('error') }}
            draggable={false}
          />)}
        </div>

        {album && <div className="safe-area-x pointer-events-none absolute inset-0 flex items-center justify-between">
          <AlbumArrow direction={-1} disabled={!previous} navigate={navigate} />
          <AlbumArrow direction={1} disabled={!next} navigate={navigate} />
        </div>}
      </div>

      {album ? <div className="safe-area-bottom shrink-0 bg-black/60 text-sm text-white">
        {item?.body && <div className="mx-auto max-h-[20dvh] max-w-2xl overflow-y-auto whitespace-pre-wrap break-words px-4 py-1 text-center">{item.body}</div>}
        <div className="flex justify-center px-3 py-1">
          <button type="button" onClick={() => { closeViewer(); album.onShowMessage() }} className="inline-flex min-h-11 items-center justify-center gap-2 rounded-xl px-3 hover:bg-white/15 focus-visible:ring-2 focus-visible:ring-white"><MessageSquare className="h-4 w-4" aria-hidden />Ver mensaje</button>
        </div>
      </div> : <div className="safe-area-bottom shrink-0 py-2 text-center text-xs text-white/45">
        <span className="sm:hidden">Pellizca para ampliar · Arrastra para mover · Doble toque para acercar</span>
        <span className="hidden sm:inline">Scroll para zoom · Arrastra para mover · Esc para cerrar</span>
      </div>}
    </div>,
    operationalPortal || document.body,
  )
}
