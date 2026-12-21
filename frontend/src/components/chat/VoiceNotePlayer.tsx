'use client'

import { useEffect, useRef, useState, type RefObject } from 'react'
import { Pause, Play } from 'lucide-react'

interface Props {
  src?: string
  playerRef: RefObject<HTMLAudioElement | null>
  onError: () => void
}

// A pending play() also owns the slot. Switching notes or starting a recording
// must interrupt it before the browser has fetched the first audio packet.
let active: { audio: HTMLAudioElement; pause: () => void } | null = null

export function pauseVoiceNote() {
  active?.pause()
}

const controls = 'inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full text-slate-600 transition-colors hover:bg-emerald-600/10 hover:text-emerald-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-40'
const clock = (n: number) => `${Math.floor(n / 60)}:${String(Math.floor(n % 60)).padStart(2, '0')}`
const clamp = (t: number, duration: number) => Math.max(0, Math.min(t, duration))

export default function VoiceNotePlayer(props: Props) {
  return <Player key={props.src} {...props} />
}

function Player({ src, playerRef, onError }: Props) {
  const [phase, setPhase] = useState<'paused' | 'waiting' | 'playing'>('paused')
  const [duration, setDuration] = useState(0)
  const [time, setTime] = useState(0)
  const [speed, setSpeed] = useState(1)
  const [notice, setNotice] = useState('')
  const attempt = useRef(0)
  const playing = phase !== 'paused'

  useEffect(() => {
    const audio = playerRef.current
    return () => {
      attempt.current++
      if (active?.audio === audio) active = null
      // ChatMessageMedia handles stopping and releasing the detached source.
    }
  }, [playerRef])

  useEffect(() => {
    if (!notice) return
    const timeout = window.setTimeout(() => setNotice(''), 2500)
    return () => window.clearTimeout(timeout)
  }, [notice])

  function reset(audio: HTMLAudioElement) {
    if (active?.audio === audio) active = null
    attempt.current++
    setPhase('paused')
  }

  async function toggle() {
    const audio = playerRef.current
    if (!audio || !src) return
    if (active?.audio === audio) return pauseVoiceNote()
    if (document.querySelector('[data-voice-recorder]')) {
      setNotice('Finaliza la grabación')
      return
    }
    pauseVoiceNote()
    active = { audio, pause() { reset(audio); audio.pause() } }
    const ticket = ++attempt.current
    setNotice('')
    setPhase('waiting')
    try {
      audio.playbackRate = speed
      await audio.play()
    } catch (error) {
      if (ticket !== attempt.current || active?.audio !== audio) return
      reset(audio)
      const name = error && typeof error === 'object' && 'name' in error ? error.name : ''
      if (name === 'NotSupportedError') onError()
      else if (name !== 'AbortError') setNotice('Pulsa para reintentar')
    }
  }

  function update(audio: HTMLAudioElement) {
    const total = Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : 0
    setDuration(total)
    setTime(audio.ended ? 0 : audio.currentTime || 0)
  }

  function seek(position: number) {
    const audio = playerRef.current
    if (!audio || !duration) return
    audio.currentTime = clamp(position, duration)
    setTime(audio.currentTime)
  }

  const length = clock(Math.max(1, duration))
  const position = clamp(time, duration)
  let text = time > 0 ? clock(time) : 'Nota de voz'
  if (duration) text = playing || time > 0 ? `${clock(time)} / ${length}` : length
  if (phase === 'waiting') text = 'Cargando…'

  return (
    <div className="relative flex h-11 min-w-0 flex-1 items-center gap-1" data-voice-note-player="" onClick={event => event.stopPropagation()}>
      <audio ref={playerRef} src={src || undefined} preload="none" aria-label="Mensaje de audio"
        className="pointer-events-none absolute inset-0 block h-full w-full opacity-0"
        onLoadedMetadata={event => {
          event.currentTarget.playbackRate = speed
          update(event.currentTarget)
        }}
        onDurationChange={event => update(event.currentTarget)}
        onTimeUpdate={event => update(event.currentTarget)}
        onWaiting={event => { if (active?.audio === event.currentTarget) setPhase('waiting') }}
        onPlaying={event => {
          const audio = event.currentTarget
          if (active?.audio !== audio) audio.pause()
          else setPhase('playing')
        }}
        onPause={event => { if (event.currentTarget.paused) reset(event.currentTarget) }}
        onEnded={event => { reset(event.currentTarget); setTime(0) }}
        onError={event => {
          const audio = event.currentTarget
          if (!audio.isConnected || !audio.hasAttribute('src')) return
          reset(audio)
          if (audio.error?.code !== 1) onError()
        }}
      />
      <button type="button" className={controls} disabled={!src} onClick={toggle}
        aria-label={playing ? 'Pausar nota de voz' : 'Reproducir nota de voz'}>
        {playing ? <Pause className="h-6 w-6" fill="currentColor" aria-hidden /> : <Play className="h-6 w-6" fill="currentColor" aria-hidden />}
      </button>
      <div className="relative h-full min-w-0 flex-1 rounded focus-within:ring-2 focus-within:ring-emerald-600">
        <div aria-hidden className="pointer-events-none absolute inset-x-1.5 top-[13px] h-1 rounded-full bg-slate-400/40">
          {duration > 0 && <div className="relative h-full rounded-full bg-emerald-600" style={{ width: `${100 * position / duration}%` }}>
            <span className="absolute -right-1.5 -top-1 h-3 w-3 rounded-full bg-emerald-600" />
          </div>}
        </div>
        <input type="range" aria-label="Posición de la nota de voz"
          aria-valuetext={duration ? `${clock(position)} de ${length}` : 'Duración por determinar'}
          min={0} max={duration || 1} step="any" value={position} disabled={!duration}
          onChange={event => seek(event.currentTarget.valueAsNumber)}
          onKeyDown={event => {
            const target = { ArrowLeft: time - 5, ArrowRight: time + 5, ArrowDown: time - 5, ArrowUp: time + 5, Home: 0, End: duration }[event.key]
            if (typeof target !== 'number') return
            event.preventDefault()
            event.stopPropagation()
            seek(target)
          }}
          className="absolute inset-0 h-full w-full cursor-pointer opacity-0 disabled:cursor-default"
        />
        <span className="pointer-events-none absolute inset-x-0 bottom-0 truncate text-[11px] leading-4 tabular-nums text-slate-600">
          {notice || text}
        </span>
      </div>
      <button type="button" className={controls}
        aria-label={`Velocidad de reproducción, ${speed}x`}
        onClick={() => {
          const next = speed === 1 ? 1.5 : speed === 1.5 ? 2 : 1
          if (playerRef.current) playerRef.current.playbackRate = next
          setSpeed(next)
        }}>
        <span className="min-w-9 rounded-full bg-slate-600 px-1 py-0.5 text-xs font-semibold tabular-nums text-white">{speed}x</span>
      </button>
    </div>
  )
}
