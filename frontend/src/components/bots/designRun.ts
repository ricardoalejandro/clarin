import { api } from '@/lib/api'
import { trialFailure } from './botStudio'
import { newInstructionId } from './instructions'
import type { BotResult, botOptions } from './useBotWorkspace'

export const designEngines = [
  { model: 'gpt-6.3-astra', effort: 'max' },
  { model: 'gpt-6.3-astra', effort: 'low' },
  { model: 'gpt-6.2-sol', effort: 'low' },
  { model: 'gpt-6.1-terra', effort: 'none' },
  { model: 'gpt-6-luna', effort: 'none' },
] as const
export type DesignEngine = (typeof designEngines)[number]
export const effortName = { max: 'máximo', low: 'bajo', none: 'sin razonamiento' }
export type Decision = { id: string; revision: number; scope: string; question: string; answer: string }
export type Finding = { source: string; number: number; evidence: string; effect: string; suggestion: string }
type Phase = 'running' | 'complete' | 'failed' | 'stale' | 'cancelled'
export type Progress = {
  status:
    | 'uploading'
    | 'recovering'
    | 'designing'
    | 'reviewing'
    | 'synthesizing'
    | 'complete'
    | 'partial'
    | 'failed'
    | 'stale'
    | 'cancelled'
  rules?: Phase
  scenarios?: Phase
  waiting_for_capacity?: boolean
}
export type DesignResponse = Partial<Progress> & {
  error?: string
  operation_id?: string
  engine?: DesignEngine
  detail?: string
  choose_engine?: boolean
  missing?: 'rules' | 'scenarios'
  findings?: Finding[]
}
export type DesignAttempt = {
  engine: DesignEngine
  deep: boolean
  decisions: Decision[]
  files: File[]
  progress: (state: Progress) => void
  fileError: (file: File, message: string) => void
  signal: AbortSignal
}

const root = '/api/ai-bots/design'
const terminal = ['complete', 'partial', 'cancelled', 'stale', 'failed']
const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    if (signal.aborted) return resolve()
    const finish = () => {
      window.clearTimeout(timer)
      signal.removeEventListener('abort', finish)
      resolve()
    }
    const timer = window.setTimeout(finish, ms)
    signal.addEventListener('abort', finish, { once: true })
  })
type Result = Awaited<ReturnType<typeof api<BotResult>>>
const failure = (error: string, status = 422): Result => ({
  success: false,
  error,
  status,
  data: { success: false, error },
})
const validFindings = (items: Finding[] | undefined) =>
  items === undefined ||
  (Array.isArray(items) &&
    items.length <= 12 &&
    items.every(
      (item) =>
        item &&
        Number.isInteger(item.number) &&
        typeof item.source === 'string' &&
        [item.evidence, item.effect, item.suggestion].every(
          (value) => typeof value === 'string' && !!value.trim() && Array.from(value).length <= 300
        )
    ))

// A lost response never replays a POST. Reconnect by reading the original
// operation. No drafts, answers, identifiers or captures go into web storage.
export async function runDesign(
  account: string,
  options: ReturnType<typeof botOptions>,
  data: unknown,
  attempt: DesignAttempt,
  parent: AbortSignal
): Promise<Result> {
  const id = newInstructionId()
  const progressPath = root + '/reviews/' + id
  const pipeline = new AbortController()
  const { signal } = pipeline
  let submitted = false
  const files: string[] = []
  const cancel = () => pipeline.abort()
  const remove = async (path: string) => {
    const task = new AbortController()
    const timeout = window.setTimeout(() => task.abort(), 5000)
    try {
      await api(path, { ...options, signal: task.signal, method: 'DELETE', authMode: 'background' })
    } finally {
      window.clearTimeout(timeout)
    }
  }
  const cancelled: Result = { success: true, data: { status: 'cancelled' } }
  if (parent.aborted || attempt.signal.aborted) return cancelled
  parent.addEventListener('abort', cancel, { once: true })
  attempt.signal.addEventListener('abort', cancel, { once: true })
  try {
    if (attempt.files.length) attempt.progress({ status: 'uploading' })
    let size = 0
    for (const file of attempt.files) {
      if (signal.aborted) return cancelled
      const body = new FormData()
      // Use a neutral name. Screenshot metadata and even the original filename
      // might identify the sender. The server decodes and re-encodes the image.
      body.append('file', file, /\.png$/i.test(file.name) ? 'captura.png' : 'captura.jpg')
      const response = await api<{ id: string; account_id: string; size: number }>(root + '/attachments', {
        ...options,
        method: 'POST',
        body,
        signal,
      })
      if (signal.aborted) return cancelled
      if (response.accessInterrupted || response.status === 401 || response.status === 403)
        return { ...response, data: undefined }
      const image = response.data
      if (
        !response.success ||
        !image ||
        image.account_id !== account ||
        typeof image.id !== 'string' ||
        !/^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/.test(image.id) ||
        !Number.isInteger(image.size) ||
        image.size < 1
      ) {
        const message =
          response.status && response.status < 500
            ? trialFailure(response.data, response.status)
            : 'No se pudo preparar esta captura. Vuelve a intentarlo.'
        attempt.fileError(file, message)
        return failure(message)
      }
      files.push(image.id)
      size += image.size
      if (size > 8 * 1024 * 1024) {
        const message = 'Las capturas procesadas superan 8 MB. Retira una imagen.'
        attempt.fileError(file, message)
        return failure(message)
      }
    }
    const { model, effort } = attempt.engine
    const body = JSON.stringify({
      ...(data as object),
      operation_id: id,
      engine: { model, effort },
      ...(files.length ? { attachments: files } : {}),
      ...(attempt.deep ? { deep_review_confirmed: true } : {}),
      ...(attempt.decisions.length ? { decisions: attempt.decisions } : {}),
    })
    if (signal.aborted) return cancelled
    submitted = true
    attempt.progress({ status: attempt.deep ? 'reviewing' : 'designing' })
    let result = await api<BotResult>(attempt.deep ? root + '/reviews' : root, {
      ...options,
      method: 'POST',
      body,
      signal,
    })
    if (signal.aborted) return cancelled
    // A gateway can lose the 202 even if the worker has already started.
    // Recover only by reading the id we generated, never by retrying the POST.
    if (!result.success && (result.accessInterrupted || (result.status && (result.status < 500 || result.data))))
      return result
    let uncertain = result.success ? undefined : result
    let notFound = 0
    let failedReads = 0
    let polls = 0
    while (!signal.aborted) {
      const view = result.data
      if (result.success) {
        if (uncertain && !view?.operation_id) return uncertain
        if (
          view?.success !== true ||
          view.operation_id !== id ||
          view.account_id !== account ||
          view.engine?.model !== model ||
          view.engine.effort !== effort ||
          !view.status ||
          !validFindings(view.findings) ||
          (view.missing !== undefined && !['rules', 'scenarios'].includes(view.missing)) ||
          (view.detail !== undefined && typeof view.detail !== 'string') ||
          (view.waiting_for_capacity !== undefined && typeof view.waiting_for_capacity !== 'boolean') ||
          (view.choose_engine !== undefined && typeof view.choose_engine !== 'boolean') ||
          (view.proposal && !['complete', 'partial'].includes(view.status))
        )
          return failure('No se pudo verificar la propuesta para esta cuenta.')
        files.length = 0 // transferred atomically to the job
        uncertain = undefined
        if (terminal.includes(view.status)) return result
        if (!['reviewing', 'synthesizing', 'designing'].includes(view.status))
          return failure('Actualiza el editor para leer la consulta de diseño.')
        attempt.progress({ status: view.status, rules: view.rules, scenarios: view.scenarios,
          waiting_for_capacity: view.waiting_for_capacity })
        failedReads = 0
      } else {
        if (result.accessInterrupted) return result
        if (result.status === 404 && uncertain) {
          // The first lookup may precede registration on a slow connection.
          if (++notFound >= 2) return uncertain
        } else if (result.status && result.status < 500 && result.status !== 429) return result
        failedReads++
        attempt.progress({ status: 'recovering' })
      }
      const delay = failedReads ? Math.min(5000, failedReads * 950) : polls++ < 4 ? 450 : 1300
      await pause(delay, signal)
      if (signal.aborted) return cancelled
      result = await api<BotResult>(progressPath, { ...options, signal, authMode: 'background' })
    }
    return cancelled
  } finally {
    parent.removeEventListener('abort', cancel)
    attempt.signal.removeEventListener('abort', cancel)
    if (submitted && signal.aborted) await remove(progressPath)
    for (const file of files) void remove(root + '/attachments/' + file)
  }
}
