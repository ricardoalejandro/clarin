import { afterEach, expect, it, vi } from 'vitest'
import { MAX_CHAT_DOWNLOADS, MediaFailure, readChatMedia, retryDelay, type MediaPriority } from './chatMediaQueue'

afterEach(() => { vi.restoreAllMocks(); vi.useRealTimers() })

it('bounds a burst independently of item count, cancels waiting jobs, and drains visible work before album prefetch', async () => {
  const log: number[] = []
  const pending: (() => void)[] = []
  const controllers = Array.from({ length: 101 }, () => new AbortController())
  let max = 0
  const all = controllers.map((controller, index) => {
    const priority: MediaPriority = index === 100 ? 'viewer' : index >= 50 ? 'visible' : 'prefetch'
    return readChatMedia(controller.signal, () => priority, () => new Promise<void>(resolve => {
      log.push(index)
      pending.push(resolve)
      max = Math.max(max, pending.length)
    })).catch(error => error.name)
  })
  expect(log).toEqual([0, 1, 2, 3])
  controllers[50].abort()
  while (pending.length) {
    pending.shift()!()
    await Promise.resolve()
  }
  expect((await Promise.all(all))[50]).toBe('AbortError')
  expect(log).toHaveLength(100)
  expect(log.slice(4, 7)).toEqual([100, 51, 52])
  expect(log.at(-1)).toBe(49)
  expect(max).toBe(MAX_CHAT_DOWNLOADS)
})

it('retries transient reads twice with jitter and respects a longer server cooldown', async () => {
  vi.useFakeTimers()
  vi.spyOn(Math, 'random').mockReturnValue(.5)
  const work = vi.fn()
    .mockRejectedValueOnce(new MediaFailure(429, '2'))
    .mockRejectedValueOnce(new MediaFailure(503))
    .mockResolvedValue('ready')
  const result = readChatMedia(new AbortController().signal, () => 'visible', work)
  await vi.advanceTimersByTimeAsync(1999)
  expect(work).toHaveBeenCalledOnce()
  await vi.advanceTimersByTimeAsync(3000)
  expect(work).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1)
  expect(await result).toBe('ready')
  expect(work).toHaveBeenCalledTimes(3)
  expect(retryDelay(new MediaFailure(503, new Date(7000).toUTCString()), 0, 2000)).toBe(5000)
  expect(retryDelay(new MediaFailure(429, '3600'), 0)).toBeNull()
  expect(retryDelay(new TypeError('network'), 0)).toBe(750)
  expect(retryDelay(new MediaFailure(503), 2)).toBeNull()
})

it('aborts both in-flight work and a waiting retry without consuming remaining download slots', async () => {
  vi.useFakeTimers()
  const controller = new AbortController()
  const busy = vi.fn().mockRejectedValue(new MediaFailure(503))
  const queued = readChatMedia(controller.signal, () => 'visible', busy).catch(error => error.name)
  await vi.advanceTimersByTimeAsync(1)
  controller.abort()
  expect(await queued).toBe('AbortError')
  const never = vi.fn((_signal: AbortSignal) => new Promise<void>(() => {}))
  const running = new AbortController()
  const pending = readChatMedia(running.signal, () => 'visible', never).catch(error => error.name)
  running.abort()
  expect(await pending).toBe('AbortError')
  expect(never.mock.calls[0][0].aborted).toBe(true)
  await vi.advanceTimersByTimeAsync(60_000)
  expect(busy).toHaveBeenCalledOnce()
  expect(vi.getTimerCount()).toBe(0)
})

it.each([401,403,404,410,415])('never retries an HTTP %d', async status => {
  const failure = new MediaFailure(status)
  const read = vi.fn().mockRejectedValue(failure)
  await expect(readChatMedia(new AbortController().signal, () => 'visible', read)).rejects.toBe(failure)
  expect(read).toHaveBeenCalledOnce()
})

it('frees a slot immediately even if a reader throws before returning its promise', async () => {
  const controller = new AbortController()
  const broken = () => readChatMedia(controller.signal, () => 'visible', () => { throw new MediaFailure(404) })
  const results = await Promise.allSettled(Array.from({ length: MAX_CHAT_DOWNLOADS + 1 }, broken))
  expect(results.every(result => result.status === 'rejected')).toBe(true)
  expect(await readChatMedia(controller.signal, () => 'visible', async () => 'ok')).toBe('ok')
})
