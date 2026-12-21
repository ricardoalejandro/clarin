// Only idempotent GETs initiated by the chat preview layer go through this
// queue. Manual range playback and downloads remain native to the browser.
export const MAX_CHAT_DOWNLOADS = 4
export type MediaPriority = 'viewer' | 'visible' | 'prefetch'
const weight = { viewer: 2, visible: 1, prefetch: 0 }
type Job = { start: () => void; priority: () => MediaPriority }

const waiting = new Set<Job>()
let running = 0

function drain() {
  while (running < MAX_CHAT_DOWNLOADS && waiting.size) {
    let first: Job | undefined
    for (const job of waiting) {
      if (!first || weight[job.priority()] > weight[first.priority()]) first = job
    }
    if (!first) break
    waiting.delete(first)
    first.start()
  }
}

const cancelled = () => new DOMException('Cancelled', 'AbortError')

function enqueue<T>(signal: AbortSignal, priority: Job['priority'], work: (signal: AbortSignal) => Promise<T>) {
  return new Promise<T>((resolve, reject) => {
    if (signal.aborted) return reject(cancelled())
    const attempt = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    let settled = false
    const finish = () => {
      if (settled) return false
      settled = true
      clearTimeout(timer)
      signal.removeEventListener('abort', onAbort)
      if (!waiting.delete(job)) running--
      drain()
      return true
    }
    const onAbort = () => {
      attempt.abort()
      if (finish()) reject(cancelled())
    }
    const job: Job = {
      priority,
      start() {
        running++
        timer = setTimeout(() => {
          attempt.abort()
          if (finish()) reject(new MediaFailure(408))
        }, 25_000)
        const fail = (error: unknown) => { if (finish()) reject(error) }
        try {
          work(attempt.signal).then(result => { if (finish()) resolve(result) }, fail)
        } catch (error) {
          fail(error)
        }
      },
    }
    signal.addEventListener('abort', onAbort, { once: true })
    waiting.add(job)
    drain()
  })
}

export class MediaFailure extends Error {
  constructor(readonly status: number, readonly retryAfter?: string | null) {
    super('Media unavailable')
  }
  get transient() {
    return [408, 429, 500, 502, 503, 504].includes(this.status)
  }
}

export function retryDelay(error: unknown, retry: number, now = Date.now()) {
  if (retry >= 2) return null
  const jitter = (retry ? 2000 : 500) * (1 + Math.random())
  // fetch rejects with TypeError on network failures. Never retry a denial,
  // an invalid payload or an abort. Long server cooldowns need a manual retry.
  if (error instanceof TypeError) return jitter
  if (!(error instanceof MediaFailure) || !error.transient) return null
  if (!error.retryAfter) return jitter
  const ms = /^\d+$/.test(error.retryAfter) ? Number(error.retryAfter) * 1000 : Date.parse(error.retryAfter) - now
  if (ms > 30_000) return null
  return Number.isFinite(ms) ? Math.max(jitter, ms) : jitter
}

function pause(ms: number, signal: AbortSignal) {
  return new Promise<void>((resolve, reject) => {
    if (signal.aborted) return reject(cancelled())
    const onAbort = () => {
      clearTimeout(timer)
      reject(cancelled())
    }
    const timer = setTimeout(() => {
      signal.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal.addEventListener('abort', onAbort, { once: true })
  })
}

export async function readChatMedia<T>(signal: AbortSignal, priority: Job['priority'], work: (signal: AbortSignal) => Promise<T>): Promise<T> {
  for (let retry = 0; ; retry++) {
    try {
      return await enqueue(signal, priority, work)
    } catch (error) {
      const ms = retryDelay(error, retry)
      if (ms === null || signal.aborted || priority() === 'prefetch') throw error
      // Let other visible resources proceed while a dependency recovers.
      await pause(ms, signal)
    }
  }
}
