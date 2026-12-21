'use client'

import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useChatMedia } from './useChatMedia'
import VoiceNotePlayer from './VoiceNotePlayer'
import { AlertCircle, RefreshCw } from 'lucide-react'

interface Props {
  src: string
  kind: 'image' | 'video' | 'gif' | 'audio'
  audioSender?: ReactNode
  outgoing?: boolean
  voiceNote?: boolean
  originalGIF?: boolean
  messageId?: string
  providerId?: string
  size?: number
  onOpen?: () => void
}

export function useMediaActivation(initial: boolean, retain = true) {
  const containerRef = useRef<HTMLDivElement>(null)
  const [activated, setActivated] = useState(initial)
  const done = activated && retain
  useEffect(() => {
    if (done) return
    const node = containerRef.current
    if (!node) return
    if (typeof IntersectionObserver === 'undefined') {
      setActivated(true)
      return
    }
    const observer = new IntersectionObserver(entries => {
      const visible = entries.some(entry => entry.isIntersecting)
      if (visible || !retain) setActivated(visible)
      if (visible && retain) observer.disconnect()
    })
    observer.observe(node)
    return () => observer.disconnect()
  }, [done, retain])

  return [containerRef, activated, setActivated] as const
}

// Once activated, a player retains its source while scrolling. In particular,
// moving an already playing video outside the viewport must not interrupt it.
export default function ChatMessageMedia({ src, kind, audioSender, outgoing, voiceNote, originalGIF, onOpen, messageId, providerId, size }: Props) {
  const playerRef = useRef<HTMLMediaElement>(null)
  const [loaded, setLoaded] = useState(false)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const isImage = kind === 'image' || (kind === 'gif' && originalGIF)
  const label = kind === 'audio' ? 'audio' : kind === 'image' ? 'imagen' : kind === 'gif' ? 'GIF' : 'video'

  const [containerRef, activated, setActivated] = useMediaActivation(kind === 'audio' || (kind === 'image' && !messageId), !messageId || loaded || kind === 'audio')
  const media = useChatMedia(src, kind === 'audio' ? 'audio' : isImage ? 'thumb' : 'video', activated && !failed, messageId, size, providerId)
  const source = media.src
  useEffect(() => {
    const player = playerRef.current
    if (!player) return
    return () => {
      // Leave active playback alone on scroll; release it when its message or
      // source disappears so switching chats cannot leave invisible audio.
      // StrictMode replays effects while the same player is still connected.
      if (player.isConnected) return
      player.pause()
      player.removeAttribute('src')
      player.load()
    }
  }, [activated, attempt, failed, source])

  const retry = () => {
    media.retry()
    setFailed(false)
    setLoaded(false)
    setActivated(true)
    setAttempt(value => value + 1)
  }

  const frame = kind === 'audio'
    ? audioSender ? 'mb-1 w-[336px] max-w-full' : 'mb-1 w-[280px] max-w-full'
    : isImage
      ? `relative w-[330px] max-w-full overflow-hidden bg-slate-100 ${loaded && !failed ? '' : 'min-h-48'}`
      : 'relative aspect-video w-[330px] max-w-full overflow-hidden bg-black'

  return (
    <div ref={containerRef} className={frame} data-chat-media={kind}>
      {failed || !src || media.issue ? (
        <div className={`flex min-h-24 flex-col items-center justify-center gap-2 bg-slate-100 px-4 py-3 text-center text-slate-600 ${kind === 'audio' ? 'rounded-lg' : isImage ? 'h-full min-h-48' : 'h-full'}`} role="status">
          <AlertCircle className="h-5 w-5" aria-hidden />
          <span className="text-xs">{media.issue === 'unavailable' ? 'Archivo no disponible.' : `No se pudo cargar ${label === 'imagen' ? 'la imagen' : 'el ' + label}.`}</span>
          {src && media.issue !== 'unavailable' && <button type="button" onClick={retry} className="inline-flex min-h-11 items-center gap-2 rounded-lg px-3 text-xs font-semibold text-emerald-700 transition-colors hover:bg-emerald-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label={`Reintentar cargar ${label}`}><RefreshCw className="h-4 w-4" aria-hidden />Reintentar</button>}
        </div>
      ) : isImage ? (
        <div role={onOpen ? 'button' : undefined} tabIndex={onOpen ? 0 : undefined} aria-label={onOpen ? `Abrir ${label}` : undefined} onClick={onOpen} onKeyDown={event => {
          if (!onOpen || (event.key !== 'Enter' && event.key !== ' ')) return
          event.preventDefault()
          event.stopPropagation()
          onOpen()
        }} className={onOpen ? 'cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500' : ''}>
          {!loaded && <div className="absolute inset-0 flex items-center justify-center text-xs text-slate-500" role="status">{kind === 'gif' && !activated ? 'GIF' : 'Cargando…'}</div>}
          {activated && source && <img key={attempt} src={source} alt={label === 'imagen' ? 'Imagen' : 'GIF'} loading="lazy" decoding="async" onLoad={() => setLoaded(true)} onError={() => setFailed(true)} className={`block w-full transition-opacity duration-150 motion-reduce:transition-none ${loaded ? 'opacity-100' : 'opacity-0'}`} />}
        </div>
      ) : kind === 'audio' ? (
        <div className={`flex min-w-0 items-center gap-2 ${outgoing ? 'flex-row-reverse' : ''}`}>
          {voiceNote
            ? <VoiceNotePlayer key={attempt} playerRef={playerRef as React.RefObject<HTMLAudioElement | null>} src={source} onError={() => setFailed(true)} />
            : <audio ref={playerRef as React.RefObject<HTMLAudioElement>} key={attempt} src={source} controls preload="none" className="h-11 min-w-0 flex-1" aria-label="Mensaje de audio" onError={() => setFailed(true)} />}
          {audioSender}
        </div>
      ) : (
        <>
          {!activated && <button type="button" onClick={() => setActivated(true)} className="absolute inset-0 flex items-center justify-center text-sm font-medium text-white focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-400">Cargar {label}</button>}
          {activated && source && <video ref={playerRef as React.RefObject<HTMLVideoElement>} key={attempt} src={source} controls={kind === 'video'} autoPlay={kind === 'gif'} loop={kind === 'gif'} muted={kind === 'gif'} playsInline preload="metadata" className="h-full w-full object-contain" aria-label={kind === 'gif' ? 'GIF animado' : 'Video del mensaje'} onLoadedMetadata={() => setLoaded(true)} onError={() => setFailed(true)} />}
          {activated && !loaded && <span className="pointer-events-none absolute inset-x-0 top-3 text-center text-xs text-white/80" role="status">Cargando {label}…</span>}
        </>
      )}
      {kind === 'gif' && !failed && !media.issue && <span className="pointer-events-none absolute bottom-2 left-2 rounded bg-black/60 px-1.5 py-0.5 text-[10px] font-bold text-white">GIF</span>}
    </div>
  )
}
