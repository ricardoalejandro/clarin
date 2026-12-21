'use client'

import { useLayoutEffect, useRef, useState } from 'react'
import { Loader2, Pause, Play, RefreshCw, Send, Trash2, Mic } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'

type Props = {
  onCancel: () => void
  onSend: (recording: File) => boolean | void | Promise<boolean | void>
}
type Phase = 'requesting' | 'recording' | 'paused' | 'finishing' | 'submitting' | 'ready' | 'error'
const LIMIT_MS = 10 * 60_000
const MAX_BYTES = 16 * 1024 * 1024
const formats = ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4;codecs=mp4a.40.2', 'audio/mp4']
const button = 'inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-full transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:cursor-not-allowed disabled:opacity-40'

function clock(seconds: number) {
  return [Math.floor(seconds / 60), Math.floor(seconds % 60)].map(n => String(n).padStart(2, '0')).join(':')
}

function permissionError(error: unknown) {
  switch ((error as { name?: string })?.name) {
    case 'NotAllowedError':
    case 'SecurityError': return 'Permite el acceso al micrófono en tu navegador y vuelve a intentarlo.'
    case 'NotFoundError': return 'No se encontró un micrófono. Conecta uno y vuelve a intentarlo.'
    case 'NotReadableError': return 'No se pudo usar el micrófono. Comprueba si otra aplicación lo está usando.'
    default: return 'No se pudo iniciar la grabación. Revisa tu micrófono.'
  }
}

// Sample at 10 Hz without rerendering the composer or routing mic input to
// the speakers. A missing Web Audio API does not prevent native recording.
function voiceMeter(stream: MediaStream, canvas: HTMLCanvasElement | null) {
  if (!canvas || typeof AudioContext === 'undefined') return
  let context: AudioContext | undefined
  const close = () => { void context?.close().catch(() => {}) }
  try {
    const paint = canvas.getContext('2d')
    if (!paint) return
    context = new AudioContext()
    const source = context.createMediaStreamSource(stream)
    const analyser = context.createAnalyser()
    analyser.fftSize = 256
    source.connect(analyser)
    const samples = new Uint8Array(analyser.fftSize)
    const levels = new Float32Array(36)
    if (context.state === 'suspended') void context.resume().catch(() => {})
    return {
      close,
      draw() {
        analyser.getByteTimeDomainData(samples)
        let peak = 0
        for (const sample of samples) peak = Math.max(peak, Math.abs(sample - 128))
        levels.copyWithin(0, 1)
        levels[levels.length - 1] = Math.min(1, peak / 75)
        paint.clearRect(0, 0, canvas.width, canvas.height)
        paint.fillStyle = '#059669'
        levels.forEach((level, i) => {
          const height = 4 + level * (canvas.height - 4)
          paint.fillRect(i * 6, (canvas.height - height) / 2, 3, height)
        })
      },
    }
  } catch { close() }
}

// Mount only after an explicit microphone gesture. The parent owns the
// conversation and replaces this component when that conversation changes.
export default function VoiceRecorder({ onCancel, onSend }: Props) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const player = useRef<HTMLAudioElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const callbacks = useRef({ onCancel, onSend })
  const commands = useRef<{ cancel: () => void; toggle: () => void; send: () => void; listen: () => void } | null>(null)
  const [attempt, setAttempt] = useState(0)
  const [phase, setPhase] = useState<Phase>('requesting')
  const [seconds, setSeconds] = useState(0)
  const [playing, setPlaying] = useState(false)
  const [position, setPosition] = useState(0)
  const [notice, setNotice] = useState('')
  const [retryable, setRetryable] = useState(false)

  useLayoutEffect(() => { callbacks.current = { onCancel, onSend } })

  useLayoutEffect(() => {
    const auth = getAuthScope()
    const audio = player.current!
    let state: Phase = 'requesting'
    let closed = false
    let stream: MediaStream | undefined
    let recorder: MediaRecorder | undefined
    let meter: ReturnType<typeof voiceMeter>
    let mime = ''
    let bytes = 0
    const parts: Blob[] = []
    let started = 0
    let duration = 0
    let interval: number | undefined
    let timeout: number | undefined
    let preview = ''
    let requestedSend = false
    let cancelled = false
    const current = () => !closed && auth === getAuthScope() && !isAuthIdentityChanging(auth)
    const transition = (next: Phase) => { state = next; setPhase(next) }
    const elapsed = () => duration + (state === 'recording' ? performance.now() - started : 0)

    function clearPlayer() {
      if (!preview) return
      audio.pause()
      audio.removeAttribute('src')
      audio.load()
      URL.revokeObjectURL(preview)
      preview = ''
    }
    function stopClock() {
      window.clearInterval(interval)
      window.clearTimeout(timeout)
    }
    function releaseMic() {
      meter?.close()
      meter = undefined
      stream?.getTracks().forEach(track => { track.onended = null; track.stop() })
      stream = undefined
    }
    function dispose() {
      if (closed) return
      closed = true
      if (recorder) {
        recorder.ondataavailable = recorder.onstop = recorder.onerror = null
        try { if (recorder.state !== 'inactive') recorder.stop() } catch { /* Already stopped. */ }
      }
      stopClock()
      releaseMic()
      clearPlayer()
      parts.length = 0
    }
    function cancel() {
      if (cancelled || (closed && state !== 'error')) return
      cancelled = true
      dispose()
      callbacks.current.onCancel()
    }
    function fail(message: string, retry = true) {
      if (closed) return
      dispose()
      setNotice(message)
      setRetryable(retry)
      transition('error')
    }
    async function submit() {
      if (!current() || state !== 'ready') return
      transition('submitting')
      clearPlayer()
      setNotice('')
      setPlaying(false)
      setPosition(0)
      const extension = mime === 'audio/mp4' ? 'm4a' : mime === 'audio/ogg' ? 'ogg' : 'webm'
      const file = new File(parts, 'nota-de-voz.' + extension, { type: mime })
      try {
        const accepted = await callbacks.current.onSend(file)
        if (accepted !== false) { dispose(); return }
      } catch { /* The queue did not accept the recording; retain it locally. */ }
      if (!current()) return
      setNotice('No se pudo añadir la nota al envío. Puedes volver a intentarlo.')
      transition('ready')
    }
    function finalized() {
      if (!current() || state === 'submitting' || state === 'ready') return
      if (recorder) recorder.ondataavailable = recorder.onstop = recorder.onerror = null
      if (state === 'recording') duration = elapsed()
      stopClock()
      releaseMic()
      if (duration < 1000) return fail('La nota es demasiado corta. Graba al menos un segundo.')
      if (!bytes) return fail('No se recibió audio del micrófono. Vuelve a grabar la nota.')
      setSeconds(Math.min(600, Math.floor(duration / 1000)))
      transition('ready')
      if (requestedSend) void submit()
      else setNotice(duration >= LIMIT_MS ? 'Límite de 10 minutos alcanzado.' : 'El micrófono se desconectó. Revisa la nota antes de enviarla.')
    }
    function finish(send: boolean) {
      if (!current() || !recorder || (state !== 'recording' && state !== 'paused')) return
      duration = elapsed()
      requestedSend = send
      transition('finishing')
      clearPlayer()
      stopClock()
      // onstop follows the final dataavailable. Never submit a partial file.
      timeout = window.setTimeout(() => fail('No se pudo finalizar la nota. Vuelve a grabarla.'), 5000)
      try {
        if (recorder.state !== 'inactive') recorder.stop()
      } catch { fail('No se pudo finalizar la nota. Vuelve a grabarla.') }
      // Release the device immediately, even when delivery of the last chunk is delayed.
      releaseMic()
    }
    function startClock() {
      started = performance.now()
      transition('recording')
      interval = window.setInterval(() => {
        setSeconds(Math.min(600, Math.floor(elapsed() / 1000)))
        meter?.draw()
      }, 100)
      timeout = window.setTimeout(() => finish(false), LIMIT_MS - duration)
    }
    function toggle() {
      if (!current() || !recorder || !stream) return
      setNotice('')
      try {
        if (state === 'recording') {
          if (elapsed() >= LIMIT_MS) return finish(false)
          recorder.pause()
          duration = elapsed()
          stopClock()
          transition('paused')
          stream.getAudioTracks().forEach(track => { track.enabled = false })
          setSeconds(Math.floor(duration / 1000))
          // Flush the same recording for preview. Resuming keeps its container
          // and timestamps intact instead of concatenating separate files.
          try { recorder.requestData() } catch { /* Earlier chunks can still play. */ }
        } else if (state === 'paused') {
          clearPlayer()
          setPlaying(false)
          setPosition(0)
          stream.getAudioTracks().forEach(track => { track.enabled = true })
          recorder.resume()
          startClock()
        }
      } catch { finish(false) }
    }
    function listen() {
      if (!current() || (state !== 'paused' && state !== 'ready')) return
      if (!audio.paused) { audio.pause(); return }
      if (!bytes) { setNotice('Aún no hay audio para escuchar. Graba un poco más.'); return }
      setNotice('')
      if (!preview) {
        preview = URL.createObjectURL(new Blob(parts, { type: mime }))
        audio.src = preview
      }
      const source = preview
      void audio.play().catch(() => {
        if (current() && preview === source) setNotice('No se pudo reproducir la nota en este navegador.')
      })
    }
    async function start() {
      if (!current()) return
      if (document.hidden) return fail('Abre la pestaña de Clarín para grabar.')
      if (window.isSecureContext === false) return fail('Abre Clarín por HTTPS para usar el micrófono.', false)
      if (!navigator.mediaDevices?.getUserMedia || typeof MediaRecorder === 'undefined') {
        return fail('Este navegador no permite grabar notas de voz.', false)
      }
      const type = formats.find(format => !MediaRecorder.isTypeSupported || MediaRecorder.isTypeSupported(format))
      if (!type) return fail('Este navegador no admite un formato de audio compatible.', false)
      try {
        const source = await navigator.mediaDevices.getUserMedia({ audio: true, video: false })
        if (!current()) { source.getTracks().forEach(track => track.stop()); return }
        stream = source
        if (document.hidden) return fail('Vuelve a iniciar la grabación en esta pestaña.')
        if (!stream.getAudioTracks().length) return fail('No se encontró un micrófono.')
        recorder = new MediaRecorder(stream, { mimeType: type, audioBitsPerSecond: 32000 })
        mime = (recorder.mimeType || type).split(';')[0].trim().toLowerCase()
        recorder.ondataavailable = event => {
          if (!current() || !event.data?.size) return
          bytes += event.data.size
          if (bytes > MAX_BYTES) return fail('La nota supera los 16 MB. Graba una más corta.')
          parts.push(event.data)
        }
        recorder.onstop = finalized
        recorder.onerror = () => fail('Se interrumpió la grabación. Vuelve a intentarlo.')
        stream.getAudioTracks().forEach(track => { track.onended = () => finish(false) })
        recorder.start(1000)
        startClock()
        meter = voiceMeter(source, canvas.current)
      } catch (error) { fail(permissionError(error)) }
    }

    commands.current = {
      cancel, toggle, listen,
      send() {
        if (state === 'ready') void submit()
        else if (elapsed() >= 1000) finish(true)
      },
    }
    transition('requesting')
    setSeconds(0)
    setPosition(0)
    setNotice('')
    setPlaying(false)
    panel.current?.focus({ preventScroll: true })
    // StrictMode may immediately unmount its first probe. Ask only once.
    void Promise.resolve().then(start)
    const onKey = (event: KeyboardEvent) => {
      if (event.target instanceof Element && event.target.closest('dialog[open]')) return
      if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing) return
      event.preventDefault()
      event.stopImmediatePropagation()
      if (state !== 'submitting') cancel()
    }
    const onVisibility = () => {
      if (!document.hidden) return
      if (state === 'recording') toggle()
      if (preview) audio.pause()
    }
    const unsubscribe = subscribeAuthScope(() => { if (!current()) cancel() })
    window.addEventListener('keydown', onKey, true)
    window.addEventListener('pagehide', cancel)
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      unsubscribe()
      window.removeEventListener('keydown', onKey, true)
      window.removeEventListener('pagehide', cancel)
      document.removeEventListener('visibilitychange', onVisibility)
      commands.current = null
      dispose()
    }
  }, [attempt])

  const recording = phase === 'recording'
  const review = phase === 'paused' || phase === 'ready'
  const busy = phase === 'requesting' || phase === 'finishing' || phase === 'submitting'
  const failed = phase === 'error'
  const toggleLabel = recording ? 'Pausar grabación' : 'Reanudar grabación'
  const playLabel = playing ? 'Pausar reproducción' : 'Escuchar audio'

  return (
    <div ref={panel} role="group" aria-label="Nota de voz" tabIndex={-1} data-voice-recorder={phase} className="min-w-0 flex-1 outline-none">
      <div className="flex min-h-11 items-center gap-1">
        <button type="button" className={button + ' text-slate-500 hover:bg-rose-50 hover:text-rose-600'} aria-label="Descartar audio" title="Descartar audio" disabled={phase === 'submitting'} onClick={() => commands.current?.cancel()}><Trash2 aria-hidden className="h-5 w-5" /></button>
        {busy && <span role="status" className="flex min-w-0 flex-1 items-center gap-2 text-sm text-slate-600"><Loader2 aria-hidden className="h-4 w-4 shrink-0 motion-safe:animate-spin" />{phase === 'requesting' ? 'Esperando permiso del micrófono…' : 'Preparando audio…'}</span>}
        {failed && <span role="alert" className="min-w-0 flex-1 text-sm text-slate-700">{notice}</span>}
        {failed && retryable && <button type="button" className={button + ' text-emerald-700 hover:bg-emerald-50'} aria-label="Reintentar grabación" title="Reintentar grabación" onClick={() => setAttempt(value => value + 1)}><RefreshCw className="h-5 w-5" aria-hidden /></button>}
        <audio ref={player} preload="none" hidden onPlay={() => setPlaying(true)} onPause={() => setPlaying(false)} onTimeUpdate={e => setPosition(e.currentTarget.currentTime)} onEnded={() => { setPlaying(false); setPosition(0) }} />
        {review && <button type="button" className={button + ' text-slate-700 hover:bg-slate-100'} aria-label={playLabel} title={playLabel} onClick={() => commands.current?.listen()}>{playing ? <Pause className="h-5 w-5" aria-hidden /> : <Play className="h-5 w-5 fill-current" aria-hidden />}</button>}
        <div className={`min-w-0 flex-1 items-center gap-2 ${recording || review ? 'flex' : 'hidden'}`}>
          {recording && <span className="h-2 w-2 shrink-0 rounded-full bg-rose-500 motion-safe:animate-pulse" aria-hidden />}
          <span role="timer" className="shrink-0 text-sm font-medium tabular-nums text-slate-700">{clock(playing || position > 0 ? position : seconds)}</span>
          <div className="relative h-7 min-w-0 max-w-lg flex-1">
            <div aria-hidden className="absolute inset-x-0 top-1/2 border-t border-dotted border-emerald-300" />
            <canvas ref={canvas} width="216" height="56" className="absolute inset-0 h-full w-full" aria-hidden />
            {review && position > 0 && <div className="absolute inset-y-0 right-0 bg-white/65" style={{ width: `${Math.max(0, 100 - position * 100 / Math.max(seconds, 1))}%` }} />}
          </div>
        </div>
        {(recording || phase === 'paused') && <button type="button" className={button + (recording ? ' text-rose-600 hover:bg-rose-50' : ' text-emerald-700 hover:bg-emerald-50')} aria-label={toggleLabel} title={toggleLabel} onClick={() => commands.current?.toggle()}>{recording ? <Pause className="h-5 w-5 fill-current" aria-hidden /> : <Mic className="h-5 w-5" aria-hidden />}</button>}
        {(recording || review) && <button type="button" className={button + ' bg-emerald-600 text-white hover:bg-emerald-700'} aria-label="Enviar audio" title="Enviar audio" disabled={!seconds} onClick={() => commands.current?.send()}><Send className="h-5 w-5" aria-hidden /></button>}
      </div>
      {!failed && !busy && notice && <p role="status" className="px-2 pb-1 text-xs text-slate-600">{notice}</p>}
      {!failed && !notice && phase === 'paused' && !seconds && <p role="status" className="px-2 pb-1 text-xs text-slate-600">Graba al menos un segundo.</p>}
    </div>
  )
}
