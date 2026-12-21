import { createRef, StrictMode } from 'react'
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import VoiceNotePlayer, { pauseVoiceNote } from './VoiceNotePlayer'

const onError = vi.fn()

beforeEach(() => {
  onError.mockClear()
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined)
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => {})
  vi.spyOn(HTMLMediaElement.prototype, 'load').mockImplementation(() => {})
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

function player(src = '/a.ogg') {
  const ref = createRef<HTMLAudioElement>()
  const element = (path: string) => (
    <StrictMode><VoiceNotePlayer src={path} playerRef={ref} onError={onError} /></StrictMode>
  )
  const view = render(element(src))
  const button = (name: string) => within(view.container).getByRole('button', { name })
  return {
    ref,
    audio: ref.current!,
    play: () => button('Reproducir nota de voz'),
    pause: () => button('Pausar nota de voz'),
    speed: (rate: number) => button(`Velocidad de reproducción, ${rate}x`),
    seek: () => within(view.container).getByRole('slider', { name: 'Posición de la nota de voz' }),
    change: (path: string) => view.rerender(element(path)),
    unmount: view.unmount,
  }
}

function duration(audio: HTMLAudioElement, value: number) {
  Object.defineProperty(audio, 'duration', { configurable: true, value })
  fireEvent.durationChange(audio)
}

it('defers the request until a gesture and avoids a fictitious zero duration', () => {
  const first = player()
  expect(first.audio).toHaveAttribute('preload', 'none')
  expect(first.audio).not.toHaveAttribute('controls')
  expect(first.audio).not.toHaveAttribute('hidden')
  expect(first.audio).toHaveAttribute('src', '/a.ogg')
  expect(first.audio.play).not.toHaveBeenCalled()
  expect(first.audio.load).not.toHaveBeenCalled()
  expect(screen.getByText('Nota de voz')).toBeInTheDocument()
  expect(first.seek()).toBeDisabled()
  duration(first.audio, Infinity)
  expect(first.seek()).toBeDisabled()
  expect(screen.queryByText(/NaN|0:00|Infinity/)).not.toBeInTheDocument()
  duration(first.audio, 73.52)
  expect(first.seek()).toBeEnabled()
  expect(screen.getByText('1:13')).toBeInTheDocument()
})

it('waits for a source and does not turn src="" into a request to the current page', () => {
  const first = player('')
  expect(first.audio).not.toHaveAttribute('src')
  expect(first.play()).toBeDisabled()
  first.change('/private.ogg')
  expect(first.play()).toBeEnabled()
})

it('plays, pauses, buffers, resumes and restores the initial display when ended', () => {
  const first = player()
  const { audio } = first
  fireEvent.click(first.play())
  expect(audio.play).toHaveBeenCalledOnce()
  expect(screen.getByText('Cargando…')).toBeInTheDocument()
  duration(audio, 61)
  fireEvent.playing(audio)
  audio.currentTime = 32.5
  fireEvent.timeUpdate(audio)
  expect(screen.getByText('0:32 / 1:01')).toBeInTheDocument()
  expect(first.seek()).toHaveAttribute('aria-valuetext', '0:32 de 1:01')
  fireEvent.waiting(audio)
  expect(screen.getByText('Cargando…')).toBeInTheDocument()
  fireEvent.click(first.pause())
  expect(audio.pause).toHaveBeenCalledOnce()
  expect(audio.currentTime).toBe(32.5)
  fireEvent.click(first.play())
  fireEvent.playing(audio)
  fireEvent.ended(audio)
  expect(first.play()).toBeEnabled()
  expect(first.seek()).toHaveValue('0')
  expect(screen.getByText('1:01')).toBeInTheDocument()
  expect(onError).not.toHaveBeenCalled()
})

it('reacts to external pause without requesting another play', () => {
  const first = player()
  fireEvent.click(first.play())
  fireEvent.playing(first.audio)
  fireEvent.pause(first.audio)
  expect(first.play()).toBeEnabled()
  act(() => pauseVoiceNote())
  expect(first.audio.pause).not.toHaveBeenCalled()
  expect(first.audio.play).toHaveBeenCalledOnce()
})

it('permits scrubbing and keyboard navigation but clamps seeks to the real bounds', () => {
  const first = player()
  duration(first.audio, 9.2)
  fireEvent.change(first.seek(), { target: { value: '3.1' } })
  expect(first.audio.currentTime).toBe(3.1)
  for (const [key, t] of [
    ['ArrowRight', 8.1], ['ArrowUp', 9.2], ['ArrowLeft', 4.2], ['ArrowDown', 0], ['End', 9.2], ['Home', 0],
  ] as const) {
    fireEvent.keyDown(first.seek(), { key })
    expect(first.audio.currentTime).toBeCloseTo(t)
  }
  expect(first.audio.play).not.toHaveBeenCalled()
})

it('keeps the selected speed through metadata and applies changes while playing', () => {
  const first = player()
  fireEvent.click(first.speed(1))
  expect(first.audio.playbackRate).toBe(1.5)
  expect(first.audio.play).not.toHaveBeenCalled()
  fireEvent.click(first.play())
  first.audio.playbackRate = 1
  fireEvent.loadedMetadata(first.audio)
  expect(first.audio.playbackRate).toBe(1.5)
  fireEvent.click(first.speed(1.5))
  expect(first.audio.playbackRate).toBe(2)
  fireEvent.click(first.speed(2))
  expect(first.audio.playbackRate).toBe(1)
})

it('interrupts a pending note before playing another, then stops that one for recording', async () => {
  const first = player()
  const second = player('/b.ogg')
  let reject!: (reason: Error) => void
  vi.mocked(first.audio.play).mockImplementationOnce(() => new Promise<void>((_, no) => { reject = no }))
  fireEvent.click(first.play())
  fireEvent.click(second.play())
  expect(vi.mocked(first.audio.pause).mock.contexts).toEqual([first.audio])
  expect(first.play()).toBeEnabled()
  await act(async () => reject(new DOMException('interrupted', 'NotSupportedError')))
  expect(onError).not.toHaveBeenCalled()
  fireEvent.playing(second.audio)
  act(() => pauseVoiceNote())
  expect(vi.mocked(second.audio.pause).mock.contexts).toEqual([first.audio, second.audio])
  expect(second.play()).toBeEnabled()
})

it('does not mix playback with a mounted recording or preview', () => {
  const first = player()
  const recording = render(<div data-voice-recorder="recording" />)
  fireEvent.click(first.play())
  expect(first.audio.play).not.toHaveBeenCalled()
  expect(screen.getByText('Finaliza la grabación')).toBeInTheDocument()
  recording.unmount()
  fireEvent.click(first.play())
  expect(first.audio.play).toHaveBeenCalledOnce()
  expect(screen.queryByText('Finaliza la grabación')).not.toBeInTheDocument()
})

it('drops active ownership and progress on source replacement and leaves release to the parent', () => {
  const first = player()
  duration(first.audio, 11)
  fireEvent.click(first.play())
  first.change('/other.ogg')
  act(() => pauseVoiceNote())
  expect(first.ref.current).not.toBe(first.audio)
  expect(first.audio.pause).not.toHaveBeenCalled()
  expect(first.audio.load).not.toHaveBeenCalled()
  expect(first.seek()).toBeDisabled()
  expect(first.play()).toBeEnabled()
  fireEvent.click(first.play())
  first.unmount()
  act(() => pauseVoiceNote())
  expect(first.audio.pause).not.toHaveBeenCalled()
})

it.each(['NotAllowedError', 'AbortError', 'NotSupportedError'])('handles %s from play()', async name => {
  const first = player()
  vi.mocked(first.audio.play).mockRejectedValueOnce(new DOMException('play()', name))
  await act(async () => { fireEvent.click(first.play()) })
  expect(onError).toHaveBeenCalledTimes(name === 'NotSupportedError' ? 1 : 0)
  expect(first.play()).toBeEnabled()
})

it('ignores intentional media aborts and reports genuine audio failures', () => {
  const first = player()
  Object.defineProperty(first.audio, 'error', { value: { code: 1 }, configurable: true })
  fireEvent.error(first.audio)
  expect(onError).not.toHaveBeenCalled()
  Object.defineProperty(first.audio, 'error', { value: { code: 2 } })
  fireEvent.error(first.audio)
  expect(onError).toHaveBeenCalledOnce()
})
