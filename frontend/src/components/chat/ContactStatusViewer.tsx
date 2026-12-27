'use client'

import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { ChevronLeft, ChevronRight, Loader2, Mic, Pause, Play, RefreshCw, Volume2, VolumeX, X } from 'lucide-react'
import { useChatDialogEscape } from './useChatDialogEscape'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import { getAuthScope } from '@/lib/authScope'
import type { Chat } from '@/types/chat'
import { getChatDisplayName } from '@/utils/chat'
import { matchesInboxAccount } from './chatInboxSession'
import { albumSwipe } from './mediaAlbums'
import { liveStatus, statusColors, statusPath, statusRequest, type StatusContent, type ContactStatus, type StatusOwner } from './contactStatuses'
import { useChatHistoryLayer } from './useChatHistoryLayer'
import { ContactStatusReply } from './ContactStatusReply'

interface ViewerProps {
  owner: StatusOwner
  chat: Chat
  items: ContactStatus[]
  canReply?: boolean
  onViewed: (item: ContactStatus) => void
  onClose: () => void
}

const control = 'inline-flex size-11 shrink-0 items-center justify-center rounded-full hover:bg-white/15 focus-visible:outline focus-visible:outline-2 focus-visible:outline-white'
const timestamp = new Intl.DateTimeFormat('es-PE', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })

export default function ContactStatusViewer(props: ViewerProps) {
  const { items, onClose, chat } = props
  const dialog = useRef<HTMLDivElement>(null)
  const [id, setId] = useState(() => (items.find(item => !item.viewed) || items[0]).id)
  const [attempt, retry] = useState(0)
  const pause = useRef<HTMLButtonElement>(null)
  const position = items.findIndex(item => item.id === id)
  const navigate = useCallback((delta: number) => {
    const next = items[position + delta]
    if (next) setId(next.id)
    else if (delta > 0) onClose()
  }, [items, position, onClose])
  useChatDialogEscape(dialog, onClose)
  useAccessibleDialog(true, dialog, onClose, dialog)
  useEffect(() => {
    // Moving to the next status unmounts its predecessor's focused controls.
    if (document.activeElement === document.body) dialog.current?.focus({ preventScroll: true })
  }, [id, attempt])
  useChatHistoryLayer(true, '__clarinContactStatus', onClose)
  useEffect(() => {
    if (position < 0) onClose()
  }, [position, onClose])

  if (position < 0) return null
  return createPortal(
    <div ref={dialog} tabIndex={-1} role="dialog" aria-modal="true" data-chat-overlay="contact-status"
      aria-label={`Estados de ${getChatDisplayName(chat)}`}
      className="app-viewport safe-area-top safe-area-bottom safe-area-x fixed z-[120] flex items-center justify-center bg-slate-950/95 text-white outline-none"
      onClick={event => { if (event.target === event.currentTarget) onClose() }}
      onKeyDown={event => {
        if (event.target instanceof HTMLInputElement || event.nativeEvent.isComposing) return
        if (event.key === 'Tab' && event.shiftKey && event.target === event.currentTarget) {
          // The dialog itself starts focused, before the first control.
          event.preventDefault()
          event.stopPropagation()
          Array.from(event.currentTarget.querySelectorAll<HTMLElement>('button:enabled, input:enabled')).at(-1)?.focus()
        } else if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
          event.preventDefault()
          navigate(event.key === 'ArrowRight' ? 1 : -1)
        } else if (event.key === ' ' && event.target === event.currentTarget) {
          event.preventDefault()
          pause.current?.click()
        }
      }}>
      <Slide pause={pause} key={id + ':' + attempt} {...props} position={position} navigate={navigate} retry={() => retry(n => n + 1)} />
    </div>, document.body,
  )
}

type SlideProps = ViewerProps & { position: number; navigate: (delta: number) => void; retry: () => void; pause: RefObject<HTMLButtonElement | null> }

function Slide({ owner, chat, items, position, onViewed, onClose, navigate, retry, pause, canReply }: SlideProps) {
  // Each slide is a separate fetch, playback and receipt lifetime. A receipt
  // echo or a new status must not restart the visible slide.
  const item = items[position]
  const initial = useRef(item).current
  const [content, setContent] = useState<StatusContent & { url?: string }>()
  const [failed, setFailed] = useState(false)
  const [ready, setReady] = useState(false)
  const [paused, setPaused] = useState(item.kind === 'audio')
  const [muted, setMuted] = useState(item.kind === 'video')
  const [hidden, setHidden] = useState(() => document.hidden)
  const [receiptError, setReceiptError] = useState(false)
  const progress = useRef<HTMLDivElement>(null)
  const player = useRef<HTMLMediaElement | null>(null)
  const Player = item.kind === 'audio' ? 'audio' : 'video'
  const elapsed = useRef(0)
  const touch = useRef<{ x: number; y: number } | null>(null)
  const playingMedia = item.kind === 'audio' || item.kind === 'video'
  const running = !paused && !hidden && !failed
  const next = useRef(navigate)
  next.current = navigate

  useEffect(() => {
    const visibility = () => setHidden(document.hidden)
    const blur = () => setHidden(true)
    window.addEventListener('blur', blur)
    window.addEventListener('focus', visibility)
    document.addEventListener('visibilitychange', visibility)
    return () => {
      document.removeEventListener('visibilitychange', visibility)
      window.removeEventListener('blur', blur)
      window.removeEventListener('focus', visibility)
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    let url: string | undefined
    const timer = window.setTimeout(() => { controller.abort(); setFailed(true) }, 30_000)
    const load = async () => {
      const response = await statusRequest(owner, statusPath(initial), controller.signal)
      const data = await response.json()
      const detail = data?.status as StatusContent
      if (!data?.success || !detail || !matchesInboxAccount(owner.account_id, data, detail)
        || detail.id !== initial.id || detail.device_id !== initial.device_id || detail.chat_id !== initial.chat_id
        || detail.kind !== initial.kind || !liveStatus(detail, Date.now()) || !liveStatus(initial, Date.now())
        || (detail.text != null && typeof detail.text !== 'string') || (detail.kind === 'text' && !detail.text?.trim())) throw Error('status')
      if (detail.kind !== 'text') {
        const media = await statusRequest(owner, statusPath(initial, '/media'), controller.signal)
        const blob = await media.blob()
        if (!blob.type.startsWith(detail.kind + '/') || blob.type.startsWith('image/svg') || !blob.size) throw Error('media')
        if (controller.signal.aborted || owner.scope !== getAuthScope()) return
        url = URL.createObjectURL(blob)
      }
      if (controller.signal.aborted || owner.scope !== getAuthScope()) return
      setContent({ ...detail, url })
      if (detail.kind === 'text') setReady(true)
    }
    void load().catch(() => { if (!controller.signal.aborted) setFailed(true) }).finally(() => window.clearTimeout(timer))
    return () => {
      window.clearTimeout(timer)
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [initial, owner])

  useEffect(() => {
    if (!player.current) return
    const media = player.current
    if (running) void media.play().catch(error => {
      if (media.isConnected && error?.name !== 'AbortError') setPaused(true)
    })
    else media.pause()
    return () => media.pause()
  }, [content, running])

  // An unsupported codec can leave a player pending after a successful HTTP response.
  useEffect(() => {
    if (!content || ready || !running) return
    const timeout = window.setTimeout(() => setFailed(true), 12_000)
    return () => window.clearTimeout(timeout)
  }, [content, ready, running])

  // A hidden tab, a failed download or an audio awaiting the play gesture
  // cannot acknowledge a view. Never issue a separate 'played' receipt.
  useEffect(() => {
    if (content?.viewed && !item.viewed) onViewed(initial)
  }, [content, initial, item.viewed, onViewed])
  const presented = ready && !hidden && !failed && !item.viewed && !content?.viewed
  useEffect(() => {
    if (!presented || receiptError) return
    const controller = new AbortController()
    let timeout: number
    const timer = window.setTimeout(async () => {
      if (document.hidden || !liveStatus(initial, Date.now())) return
      timeout = window.setTimeout(() => { controller.abort(); setReceiptError(true) }, 12_000)
      try {
        const response = await statusRequest(owner, statusPath(initial, '/view'), controller.signal, 'POST')
        const result = await response.json()
        if (!result?.success || !result.viewed || !matchesInboxAccount(owner.account_id, result)) throw Error('receipt')
        if (!controller.signal.aborted && owner.scope === getAuthScope()) onViewed(initial)
      } catch {
        if (!controller.signal.aborted) setReceiptError(true)
      } finally { window.clearTimeout(timeout) }
    }, 180)
    return () => { window.clearTimeout(timer); window.clearTimeout(timeout); controller.abort() }
  }, [presented, receiptError, initial, owner, onViewed])

  useEffect(() => {
    if (!running || !ready || playingMedia || receiptError) return
    const duration = Math.min(24, 6 + (content?.text?.length || 0) / 34) * 1000
    const start = performance.now() - elapsed.current
    const tick = window.setInterval(() => {
      elapsed.current = performance.now() - start
      if (progress.current) progress.current.style.transform = `scaleX(${Math.min(1, elapsed.current / duration)})`
      if (elapsed.current >= duration) { window.clearInterval(tick); next.current(1) }
    }, 60)
    return () => window.clearInterval(tick)
  }, [content, playingMedia, ready, running, receiptError])

  const name = getChatDisplayName(chat)
  const toggle = () => setPaused(value => !value)
  return <section className="relative flex h-full min-h-0 w-full max-w-[540px] flex-col overflow-hidden bg-slate-950 sm:max-h-[960px] sm:rounded-2xl">
    <div className="mx-3 mt-3 flex h-1 shrink-0" style={{ gap: `min(4px, ${25 / items.length}%)` }} aria-hidden>
      {items.map((status, idx) => <div key={status.id} className="min-w-0 flex-1 overflow-hidden rounded-full bg-white/30">
        <div ref={idx === position ? progress : undefined} className="h-full origin-left bg-white" style={{ transform: `scaleX(${idx < position ? 1 : 0})` }} />
      </div>)}
    </div>
    <header className="flex shrink-0 items-center gap-1 px-2 py-2">
      <div className="min-w-0 flex-1 pl-2" aria-live="polite">
        <h2 className="truncate text-sm font-semibold">{name}</h2>
        <p className="truncate text-xs text-slate-300">{timestamp.format(new Date(item.posted_at))} · {position + 1} de {items.length}</p>
      </div>
      {content && !failed && <>
        {playingMedia && <button type="button" className={control} aria-label={muted ? 'Activar sonido' : 'Silenciar'} onClick={() => setMuted(m => !m)}>
          {muted ? <VolumeX size={19} /> : <Volume2 size={19} />}
        </button>}
        <button type="button" className={control} ref={pause} aria-label={paused ? 'Reanudar estado' : 'Pausar estado'} onClick={toggle}>
          {paused ? <Play size={19} /> : <Pause size={19} />}
        </button>
      </>}
      <button type="button" className={control} aria-label="Cerrar estados" onClick={onClose}><X /></button>
    </header>
    <div className="relative flex min-h-0 flex-1 flex-col items-center justify-center"
      onTouchStart={e => { const point = e.touches[0]; touch.current = point ? { x: point.clientX, y: point.clientY } : null }}
      onTouchEnd={e => {
        const point = e.changedTouches[0]
        if (touch.current && point) {
          const delta = albumSwipe(point.clientX - touch.current.x, point.clientY - touch.current.y)
          if (delta) navigate(delta)
        }
        touch.current = null
      }}>
      {failed ? <div className="px-14 text-center text-sm" role="alert">
        <p>Este estado ya no está disponible o no pudo cargarse.</p>
        <button type="button" onClick={retry} className="mt-3 inline-flex min-h-11 items-center gap-2 rounded-full bg-white/15 px-4"><RefreshCw size={16} />Reintentar</button>
      </div> : <>
        {!ready && !(content && playingMedia && paused) && <div role="status" className="absolute flex items-center gap-2 text-sm"><Loader2 className="motion-safe:animate-spin" size={18} />Cargando estado…</div>}
        {content?.kind === 'text' && <div className="flex h-full w-full overflow-y-auto px-12 py-6 text-center" style={statusColors(content.background_color)}>
          <p dir="auto" className="m-auto whitespace-pre-wrap text-balance text-[clamp(1.25rem,5vw,2rem)] font-semibold leading-snug [overflow-wrap:anywhere]">{content.text}</p>
        </div>}
        {content?.kind === 'image' && <img src={content.url} alt={content.text || 'Imagen de estado'} className="min-h-0 max-h-full w-full object-contain" onLoad={() => setReady(true)} onError={() => setFailed(true)} />}
        {content && playingMedia && <Player ref={element => { player.current = element }} src={content.url} playsInline muted={muted} preload="auto"
          className={item.kind === 'audio' ? 'absolute h-px w-px opacity-0' : 'min-h-0 max-h-full w-full object-contain'}
          onPlaying={() => setReady(true)} onError={() => setFailed(true)} onEnded={() => { if (receiptError) setPaused(true); else next.current(1) }}
          onTimeUpdate={event => {
            const { duration, currentTime } = event.currentTarget
            if (progress.current && duration > 0) progress.current.style.transform = `scaleX(${Math.min(1, currentTime / duration)})`
          }} />}
        {content && playingMedia && (paused || item.kind === 'audio') && (
          <button type="button" onClick={toggle} className="absolute inline-flex min-h-14 items-center gap-3 rounded-full bg-white/20 px-5 py-3 text-sm font-semibold backdrop-blur-sm" aria-label={paused ? 'Reproducir estado' : 'Pausar audio'}>
            {paused ? <Play /> : <Pause />}{item.kind === 'audio' && <><Mic size={18} />Nota de voz</>}
          </button>
        )}
      </>}
      {position > 0 && <button type="button" className={control + ' absolute left-0.5 bg-black/35'} aria-label="Estado anterior" onClick={() => navigate(-1)}><ChevronLeft /></button>}
      {position < items.length - 1 && <button type="button" className={control + ' absolute right-0.5 bg-black/35'} aria-label="Estado siguiente" onClick={() => navigate(1)}><ChevronRight /></button>}
    </div>
    {content?.kind !== 'text' && content?.text && !failed && <p dir="auto" className="max-h-[25%] overflow-y-auto whitespace-pre-wrap break-words px-4 py-3 text-center text-sm">{content.text}</p>}
    {receiptError && !item.viewed && <div className="flex items-center justify-between gap-1 px-3 text-xs" role="alert">
      No se confirmó el visto.
      <button type="button" onClick={() => setReceiptError(false)} className="min-h-11 rounded-full px-2 font-semibold underline">Reintentar</button>
    </div>}
    {canReply && ready && !failed && content && (
      <ContactStatusReply item={item} owner={owner} chat={chat} onCompose={() => setPaused(true)} />
    )}
  </section>
}
