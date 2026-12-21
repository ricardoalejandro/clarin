import { StrictMode } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import VoiceRecorder from './VoiceRecorder'

const access = vi.fn()
const onCancel = vi.fn()
const onSend = vi.fn()
const track = { enabled: true, stop: vi.fn(), onended: null as (() => void) | null }
const stream = { getTracks: () => [track], getAudioTracks: () => [track] }
let recorder: Recorder
let paused = true

class Recorder {
  static isTypeSupported = vi.fn()
  state: RecordingState = 'inactive'
  mimeType: string
  ondataavailable: ((event: { data: Blob }) => void) | null = null
  onstop: (() => void) | null = null
  onerror: (() => void) | null = null
  constructor(_stream: MediaStream, options: MediaRecorderOptions) {
    recorder = this
    this.mimeType = options.mimeType!
  }
  data(text: string) {
    this.ondataavailable?.({ data: new Blob([text], { type: this.mimeType }) })
  }
  start = vi.fn(() => { this.state = 'recording' })
  pause = vi.fn(() => { this.state = 'paused' })
  requestData = vi.fn(() => this.data('pause'))
  resume = vi.fn(() => { this.state = 'recording' })
  stop = vi.fn(() => { this.state = 'inactive' })
  // In a browser the last chunk and the stop event arrive asynchronously.
  flush() { this.data('last'); this.onstop?.() }
}

const button = (name: string) => screen.getByRole('button', { name })
const send = () => button('Enviar audio')
const pause = () => fireEvent.click(button('Pausar grabación'))
const clock = () => screen.getByRole('timer')
const elapse = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })
const flush = async () => { await act(async () => recorder.flush()) }
async function mount() {
  const view = render(<StrictMode><VoiceRecorder onCancel={onCancel} onSend={onSend} /></StrictMode>)
  await act(async () => {})
  return view
}

beforeEach(() => {
  vi.useFakeTimers()
  onSend.mockReset()
  onCancel.mockReset()
  track.enabled = true
  track.stop.mockReset()
  track.onended = null
  paused = true
  access.mockReset().mockResolvedValue(stream)
  Recorder.isTypeSupported.mockReset().mockReturnValue(true)
  vi.stubGlobal('MediaRecorder', Recorder)
  vi.stubGlobal('isSecureContext', true)
  Object.defineProperty(navigator, 'mediaDevices', { configurable: true, value: { getUserMedia: access } })
  vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:note')
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => {})
  vi.spyOn(HTMLMediaElement.prototype, 'paused', 'get').mockImplementation(() => paused)
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockImplementation(async function (this: HTMLAudioElement) {
    paused = false
    this.dispatchEvent(new Event('play'))
  })
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(function (this: HTMLAudioElement) {
    paused = true
    this.dispatchEvent(new Event('pause'))
  })
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
})

afterEach(() => {
  cleanup()
  completeAuthIdentityChange()
  Reflect.deleteProperty(navigator, 'mediaDevices')
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

it('requests the microphone only once on mount and waits a second before allowing an explicit send', async () => {
  expect(access).not.toHaveBeenCalled()
  await mount()
  expect(access).toHaveBeenCalledExactlyOnceWith({ audio: true, video: false })
  expect(recorder.start).toHaveBeenCalledOnce()
  expect(screen.getByRole('group', { name: 'Nota de voz' })).toHaveFocus()
  elapse(999)
  expect(send()).toBeDisabled()
  fireEvent.click(send())
  expect(recorder.stop).not.toHaveBeenCalled()
  elapse(1)
  expect(clock()).toHaveTextContent('00:01')
  expect(send()).toBeEnabled()
  expect(onSend).not.toHaveBeenCalled()
})

it.each([
  ['audio/webm;codecs=opus', 'audio/webm', 'webm'],
  ['audio/ogg;codecs=opus', 'audio/ogg', 'ogg'],
  ['audio/mp4;codecs=mp4a.40.2', 'audio/mp4', 'm4a'],
  ['audio/mp4', 'audio/mp4', 'm4a'],
])('waits for the last chunk and sends one %s file', async (supported, type, extension) => {
  Recorder.isTypeSupported.mockImplementation(format => format === supported)
  await mount()
  elapse(1500)
  recorder.data('first')
  const control = send()
  fireEvent.click(control)
  fireEvent.click(control)
  expect(recorder.stop).toHaveBeenCalledOnce()
  expect(track.stop).toHaveBeenCalledOnce()
  expect(onSend).not.toHaveBeenCalled()
  await flush()
  expect(onSend).toHaveBeenCalledOnce()
  expect(onSend.mock.calls[0][0]).toMatchObject({ name: 'nota-de-voz.' + extension, type, size: 9 })
})

it('pauses, listens privately and resumes the same recording without including paused time', async () => {
  await mount()
  elapse(1200)
  pause()
  expect(recorder.state).toBe('paused')
  expect(track.enabled).toBe(false)
  expect(recorder.requestData).toHaveBeenCalledOnce()
  elapse(600_100)
  expect(clock()).toHaveTextContent('00:01')
  expect(track.stop).not.toHaveBeenCalled()
  fireEvent.click(button('Escuchar audio'))
  expect(HTMLMediaElement.prototype.play).toHaveBeenCalledOnce()
  fireEvent.click(button('Pausar reproducción'))
  fireEvent.click(button('Escuchar audio'))
  fireEvent.click(button('Reanudar grabación'))
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:note')
  expect(track.enabled).toBe(true)
  expect(recorder.resume).toHaveBeenCalledOnce()
  expect(access).toHaveBeenCalledOnce()
  elapse(900)
  expect(clock()).toHaveTextContent('00:02')
  expect(onSend).not.toHaveBeenCalled()
  fireEvent.click(send())
  await flush()
  expect(onSend).toHaveBeenCalledOnce()
  expect(onSend.mock.calls[0][0].size).toBe(9)
})

it('pauses on tab hide without automatically resuming', async () => {
  await mount()
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  act(() => { document.dispatchEvent(new Event('visibilitychange')) })
  expect(track.enabled).toBe(false)
  expect(send()).toBeDisabled()
  expect(screen.getByText('Graba al menos un segundo.')).toBeInTheDocument()
  hidden.mockReturnValue(false)
  act(() => { document.dispatchEvent(new Event('visibilitychange')) })
  expect(recorder.resume).not.toHaveBeenCalled()
  expect(button('Reanudar grabación')).toBeEnabled()
  expect(onSend).not.toHaveBeenCalled()
})

it('stops after ten minutes, leaving the note available for review with no automatic send', async () => {
  await mount()
  elapse(1200)
  pause()
  elapse(3000)
  fireEvent.click(button('Reanudar grabación'))
  elapse(598_799)
  expect(recorder.stop).not.toHaveBeenCalled()
  elapse(1)
  expect(recorder.stop).toHaveBeenCalledOnce()
  expect(track.stop).toHaveBeenCalledOnce()
  await flush()
  expect(clock()).toHaveTextContent('10:00')
  expect(button('Escuchar audio')).toBeEnabled()
  expect(onSend).not.toHaveBeenCalled()
  fireEvent.click(send())
  expect(onSend).toHaveBeenCalledOnce()
})

it('rejects an oversized recording even if the overflow arrives after Send', async () => {
  await mount()
  elapse(1500)
  fireEvent.click(send())
  act(() => recorder.ondataavailable?.({ data: { size: 16 * 1024 * 1024 + 1 } as Blob }))
  await flush()
  expect(screen.getByRole('alert')).toHaveTextContent('16 MB')
  expect(track.stop).toHaveBeenCalledOnce()
  expect(onSend).not.toHaveBeenCalled()
})

it.each(['discard', 'escape', 'pagehide', 'unmount', 'session'])('releases the device and preview after %s without sending', async mode => {
  const view = await mount()
  elapse(1400)
  pause()
  fireEvent.click(button('Escuchar audio'))
  if (mode === 'discard') fireEvent.click(button('Descartar audio'))
  if (mode === 'escape') fireEvent.keyDown(window, { key: 'Escape' })
  if (mode === 'pagehide') act(() => { window.dispatchEvent(new Event('pagehide')) })
  if (mode === 'unmount') view.unmount()
  if (mode === 'session') act(() => { beginAuthIdentityChange() })
  expect(onCancel).toHaveBeenCalledTimes(mode === 'unmount' ? 0 : 1)
  expect(track.stop).toHaveBeenCalledOnce()
  expect(recorder.stop).toHaveBeenCalledOnce()
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:note')
  await flush()
  expect(onSend).not.toHaveBeenCalled()
})

it.each(['escape', 'unmount', 'session'])('stops a late permission grant after %s', async mode => {
  let grant!: () => void
  access.mockImplementation(() => new Promise(resolve => { grant = () => resolve(stream) }))
  const view = await mount()
  expect(screen.getByRole('status')).toHaveTextContent('Esperando permiso')
  if (mode === 'escape') fireEvent.keyDown(window, { key: 'Escape' })
  if (mode === 'unmount') view.unmount()
  if (mode === 'session') act(() => { beginAuthIdentityChange() })
  await act(async () => grant())
  expect(track.stop).toHaveBeenCalledOnce()
  expect(onSend).not.toHaveBeenCalled()
})

it('keeps a stopped recording after a queue rejection or exception and serializes explicit retries', async () => {
  let reject!: () => void
  onSend.mockImplementationOnce(() => new Promise(resolve => { reject = () => resolve(false) }))
    .mockRejectedValueOnce(new Error('Offline')).mockResolvedValueOnce(true)
  await mount()
  elapse(1500)
  pause()
  fireEvent.click(send())
  await flush()
  expect(screen.queryByRole('button', { name: 'Enviar audio' })).toBeNull()
  expect(button('Descartar audio')).toBeDisabled()
  fireEvent.keyDown(window, { key: 'Escape' })
  expect(onCancel).not.toHaveBeenCalled()
  expect(onSend).toHaveBeenCalledOnce()
  await act(async () => reject())
  expect(button('Escuchar audio')).toBeEnabled()
  expect(screen.getByRole('status')).toHaveTextContent('volver a intentarlo')
  await act(async () => { fireEvent.click(send()) })
  expect(button('Escuchar audio')).toBeEnabled()
  await act(async () => { fireEvent.click(send()) })
  expect(onSend.mock.calls.map(([file]) => file.size)).toEqual([9, 9, 9])
  expect(track.stop).toHaveBeenCalledOnce()
  expect(recorder.stop).toHaveBeenCalledOnce()
  expect(access).toHaveBeenCalledOnce()
})

it('drops an in-flight final chunk if the user changes accounts before the send is handed off', async () => {
  await mount()
  elapse(1300)
  fireEvent.click(send())
  act(() => { beginAuthIdentityChange() })
  await flush()
  expect(onSend).not.toHaveBeenCalled()
})

it('handles empty data and a missing stop event without sending a truncated file', async () => {
  await mount()
  elapse(1000)
  fireEvent.click(send())
  act(() => recorder.onstop?.())
  expect(screen.getByRole('alert')).toHaveTextContent('No se recibió audio')
  await act(async () => { fireEvent.click(button('Reintentar grabación')) })
  elapse(1200)
  fireEvent.click(send())
  elapse(5000)
  expect(screen.getByRole('alert')).toHaveTextContent('No se pudo finalizar')
  expect(track.stop).toHaveBeenCalledTimes(2)
  expect(onSend).not.toHaveBeenCalled()
})

it('lets the user retry denied permission without automatic capture retries', async () => {
  access.mockRejectedValueOnce(new DOMException('Denied', 'NotAllowedError'))
  await mount()
  expect(screen.getByRole('alert')).toHaveTextContent('Permite el acceso')
  elapse(5000)
  expect(access).toHaveBeenCalledOnce()
  await act(async () => { fireEvent.click(button('Reintentar grabación')) })
  expect(button('Pausar grabación')).toBeEnabled()
  expect(access).toHaveBeenCalledTimes(2)
})

it('does not ask for access when no supported recording format exists', async () => {
  Recorder.isTypeSupported.mockReturnValue(false)
  await mount()
  expect(screen.getByRole('alert')).toHaveTextContent('formato de audio compatible')
  expect(access).not.toHaveBeenCalled()
  expect(screen.queryByRole('button', { name: 'Reintentar grabación' })).toBeNull()
  fireEvent.click(button('Descartar audio'))
  expect(onCancel).toHaveBeenCalledOnce()
})

it('does not start recording in the background when permission arrives after the tab was hidden', async () => {
  let grant!: () => void
  access.mockImplementation(() => new Promise(resolve => { grant = () => resolve(stream) }))
  await mount()
  vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
  await act(async () => grant())
  expect(track.stop).toHaveBeenCalledOnce()
  expect(screen.getByRole('alert')).toHaveTextContent('Vuelve a iniciar')
  expect(onSend).not.toHaveBeenCalled()
})

it('keeps an interrupted recording for manual review and never sends on a disconnect', async () => {
  await mount()
  elapse(1800)
  act(() => track.onended?.())
  await flush()
  expect(screen.getByRole('status')).toHaveTextContent('se desconectó')
  expect(track.stop).toHaveBeenCalledOnce()
  expect(button('Escuchar audio')).toBeEnabled()
  expect(onSend).not.toHaveBeenCalled()
})

it('releases the microphone on a recorder error', async () => {
  await mount()
  elapse(2000)
  act(() => recorder.onerror?.())
  expect(track.stop).toHaveBeenCalledOnce()
  expect(screen.getByRole('alert')).toHaveTextContent('interrumpió')
  expect(onSend).not.toHaveBeenCalled()
})

it('releases the audio meter and stops drawing while paused', async () => {
  const close = vi.fn().mockResolvedValue(undefined)
  const sample = vi.fn()
  const connect = vi.fn()
  const paint = { clearRect: vi.fn(), fillRect: vi.fn() }
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue(paint as unknown as CanvasRenderingContext2D)
  vi.stubGlobal('AudioContext', class {
    close = close
    createMediaStreamSource() { return { connect } }
    createAnalyser() { return { getByteTimeDomainData: sample } }
  })
  const view = await mount()
  elapse(1000)
  expect(sample).toHaveBeenCalledTimes(10)
  expect(paint.fillRect).toHaveBeenCalled()
  pause()
  elapse(500)
  expect(sample).toHaveBeenCalledTimes(10)
  view.unmount()
  expect(close).toHaveBeenCalledOnce()
})
