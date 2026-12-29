import {
  buildWhiteboardRealtimePatch,
  isWhiteboardSceneSequence,
  sanitizeWhiteboardAppState,
  WHITEBOARD_REALTIME_MAX_ELEMENTS,
  whiteboardSaveFailureAction,
  whiteboardSceneSaveMethod,
  type WhiteboardSavePayload,
  type WhiteboardSaveRetryBlockReason,
  type WhiteboardSceneDocument,
  type WhiteboardScenePatch,
  type WhiteboardSceneRecord,
} from './whiteboards'
import type { WhiteboardRealtimeOperationError, WhiteboardRealtimeRoom } from './whiteboardsApi'
import { whiteboardMissingAssetIDs } from './whiteboardSaveState'
import { recordWhiteboardSave } from './whiteboardSaveDiagnostics'

const MAX_SCENE_BYTES = 16 * 1024 * 1024
const MAX_GUEST_BODY_BYTES = MAX_SCENE_BYTES + 128 * 1024
const MAX_PATCH_BYTES = 1024 * 1024
const MAX_SCENE_ELEMENTS = 50_000

export interface PendingWhiteboardSave {
  operationID: string
  payload: WhiteboardSavePayload
  realtimePatch: WhiteboardScenePatch | null
  capturedVersion: number
  capturedElements: readonly unknown[]
  capturedAppState: Record<string, unknown>
  automaticFailures: number
  automaticRetryBlockReason: WhiteboardSaveRetryBlockReason
  notFoundDiagnosed?: boolean
  uncertain?: boolean
  rebuild?: boolean
  metrics: { sceneBytes: number; patchBytes?: number; changedElements?: number }
}

// Measure the wire representation and the canonical Go encoding separately.
// json.Marshal escapes HTML-sensitive characters and line separators. Counting
// those escapes here avoids creating another entire copy of a large scene.
function jsonBytes(json: string) {
  const wire = /[\u0080-\uFFFF]/.test(json) ? new TextEncoder().encode(json).byteLength : json.length
  let canonical = wire
  const escapes = /[<>&\u2028\u2029]/g
  while (escapes.test(json)) {
    canonical += json.charCodeAt(escapes.lastIndex - 1) < 128 ? 5 : 3
    if (canonical > MAX_SCENE_BYTES) break
  }
  return { wire, canonical }
}

function sizeMessage(allowExport: boolean, tooManyElements = false) {
  const limit = tooManyElements ? '50 000 elementos' : '16 MiB'
  return 'La pizarra supera el límite de ' + limit + '. Tus cambios siguen aquí. ' +
    (allowExport ? 'Exporta una copia editable antes de reducir la pizarra y volver a guardar.' : 'Reduce la pizarra o pide ayuda a quien la compartió antes de cerrar.')
}

// Called once, after Excalidraw serializes the immutable capture, never from
// pointer events. PATCH still includes scene for REST compatibility.
export function prepareWhiteboardSave(input: {
  payload: WhiteboardSavePayload
  capturedVersion: number
  guest?: boolean
  allowExport: boolean
  automaticFailures?: number
}): PendingWhiteboardSave {
  const { payload, capturedVersion, guest, allowExport } = input
  if (payload.scene.elements.length > MAX_SCENE_ELEMENTS) throw new Error(sizeMessage(allowExport, true))
  const sceneBytes = jsonBytes(JSON.stringify(payload.scene))
  if (sceneBytes.canonical > MAX_SCENE_BYTES) throw new Error(sizeMessage(allowExport))
  const { patch, ...snapshot } = payload
  const sequence = payload.expected_sequence
  let patchBytes: number | undefined
  let usePatch = false
  if (patch?.elements.length && patch.elements.length <= WHITEBOARD_REALTIME_MAX_ELEMENTS) {
    const deltaBytes = jsonBytes(JSON.stringify(patch))
    // Joining two JSON objects replaces the closing and opening braces with
    // one comma. The hash always includes client_base_sequence, even at zero.
    const hash = { client_base_sequence: sequence }
    const stored = { base_sequence: sequence, ...(sequence ? hash : {}) }
    patchBytes = deltaBytes.canonical + Math.max(JSON.stringify(hash).length, JSON.stringify(stored).length) - 1
    usePatch = patchBytes <= MAX_PATCH_BYTES
    if (guest && usePatch) {
      const envelope = jsonBytes(JSON.stringify({ ...payload, scene: 0, patch: 0 })).wire - 2
      usePatch = envelope + sceneBytes.wire + deltaBytes.wire <= MAX_GUEST_BODY_BYTES
    }
  }
  const realtimePatch = usePatch && patch ? buildWhiteboardRealtimePatch({
    sceneSequence: sequence,
    operationID: payload.operation_id,
    elements: patch.elements,
    appState: patch.app_state,
  }) : null
  return {
    operationID: payload.operation_id,
    capturedVersion,
    payload: usePatch ? payload : snapshot,
    realtimePatch,
    capturedElements: payload.scene.elements,
    capturedAppState: sanitizeWhiteboardAppState(payload.scene.appState),
    automaticFailures: input.automaticFailures ?? 0,
    automaticRetryBlockReason: null,
    metrics: { sceneBytes: sceneBytes.canonical, patchBytes, changedElements: patch?.elements.length },
  }
}

export function whiteboardRetryAfterMs(header?: string | null, bodyMs?: number) {
  const value = header?.trim()
  let wait = typeof bodyMs === 'number' && Number.isSafeInteger(bodyMs) && bodyMs > 0 ? bodyMs : 0
  if (value) {
    const ms = /^\d+$/.test(value) ? Number(value) * 1_000 : Date.parse(value) - Date.now()
    if (Number.isSafeInteger(ms) && ms > 0) wait = Math.max(wait, ms)
  }
  return wait ? Math.max(1_000, wait) : 60_000
}

export interface WhiteboardWriteBody {
  error?: string
  code?: string
  retry_after_ms?: number
  missing_file_ids?: string[]
  result?: { scene: WhiteboardSceneRecord }
}

interface WhiteboardWriteResponse {
  success: boolean
  data?: WhiteboardWriteBody
  error?: string
  status?: number
  retryAfter?: string | null
}

type WhiteboardSaveResult =
  | { kind: 'offline' }
  | { kind: 'confirmed'; sequence: number; scene?: WhiteboardSceneDocument; updatedAt?: string }
  | { kind: 'failed'; status?: number; error?: string; retryAfterMs?: number; missingAssets: string[] }

function failedSave(pending: PendingWhiteboardSave, response: WhiteboardWriteResponse, allowExport: boolean): WhiteboardSaveResult {
  const { status, data } = response
  if (!status || status < 400 || status >= 500 || status === 408) pending.uncertain = true
  const action = whiteboardSaveFailureAction(status, ++pending.automaticFailures)
  // Reconnecting the room does not reset a rate budget. After three denied
  // attempts only an explicit save may restart it, once the wait has elapsed.
  pending.automaticRetryBlockReason = action === 'retry' ? null : status === 429 ? 'terminal' : action
  const missingAssets = whiteboardMissingAssetIDs(data?.code, data?.missing_file_ids)
  let error = response.error || data?.error
  // A later terminal rejection cannot prove that an earlier timed-out write
  // never committed. In that case only replay the exact original operation.
  if (!pending.uncertain) {
    if (status === 429 || status === 400 || status === 413 || missingAssets.length) pending.rebuild = true
    if (status === 413 && (data?.code === 'whiteboard_scene_too_large' || !pending.payload.patch)) {
      error = sizeMessage(allowExport)
    } else if (status === 413) {
      error = 'El cambio supera el límite de guardado parcial. Al reintentar se guardará la última versión completa de la pizarra.'
    } else if (status === 400) {
      error = 'Clarin rechazó este cambio. Al reintentar se guardará la última versión completa de la pizarra.'
    }
  } else if (action === 'terminal') {
    error = 'No se pudo confirmar el guardado anterior. Tus cambios siguen aquí. Verifica la conexión antes de reintentar.'
  }
  return {
    kind: 'failed',
    status,
    error,
    missingAssets: pending.uncertain ? [] : missingAssets,
    retryAfterMs: status === 429 ? whiteboardRetryAfterMs(response.retryAfter, data?.retry_after_ms) : undefined,
  }
}

export async function dispatchWhiteboardSave(
  pending: PendingWhiteboardSave,
  room: Pick<WhiteboardRealtimeRoom, 'sendPatch'> | null,
  allowExport: boolean,
  write: (payload: WhiteboardSavePayload) => Promise<WhiteboardWriteResponse | null>,
): Promise<WhiteboardSaveResult> {
  let started = performance.now()
  let transport: 'ws' | 'PATCH' | 'PUT' = 'ws'
  function record(outcome: Parameters<typeof recordWhiteboardSave>[0]['outcome'], status?: number, code?: string) {
    recordWhiteboardSave({ ...pending.metrics, transport, outcome, status, code, elapsedMs: performance.now() - started })
  }
  if (pending.realtimePatch && room) {
    try {
      const socketWrite = room.sendPatch(pending.realtimePatch)
      if (socketWrite) {
        const ack = await socketWrite
        // A bounded ACK can confirm the operation without carrying the
        // concurrent scene. Do not allow a later PUT to use that sequence
        // with only our own capture. Replay the same idempotent PATCH over
        // HTTP while the editor is still in the saving state.
        const syncRequired = (ack.data as { sync_required?: boolean } | undefined)?.sync_required === true
        const base = pending.payload.expected_sequence
        const hasScene = Array.isArray(ack.scene?.elements)
        if (!syncRequired && isWhiteboardSceneSequence(ack.sequence) && ack.sequence > base &&
            (hasScene || (!ack.scene && !ack.rebased && ack.sequence === base + 1))) {
          record('confirmed')
          return { kind: 'confirmed', sequence: ack.sequence, scene: ack.scene }
        }
        pending.uncertain = true
        record('fallback')
      }
    } catch (cause) {
      const error = cause as WhiteboardRealtimeOperationError | undefined
      const code = error?.code
      if (code === 'rate_limited' || code === 'whiteboard_patch_too_large' || code === 'whiteboard_scene_too_large' || code === 'invalid_whiteboard_payload') {
        const status = code === 'rate_limited' ? 429 : code === 'invalid_whiteboard_payload' ? 400 : 413
        record(status === 429 ? 'rate_limited' : 'rejected', status, code)
        return failedSave(pending, { success: false, status, data: { code, retry_after_ms: error?.retryAfterMs } }, allowExport)
      }
      // The socket reports missing files without their IDs. REST returns
      // them for the same rejected write so the next capture can re-upload.
      // A previous timeout, however, remains uncertain until confirmed.
      if (code !== 'whiteboard_assets_missing' && code !== 'scene_conflict') pending.uncertain = true
      record('fallback', undefined, code)
    }
  }

  transport = whiteboardSceneSaveMethod(pending.payload)
  started = performance.now()
  let response: WhiteboardWriteResponse | null
  try {
    response = await write(pending.payload)
  } catch {
    // Guest fetch can throw instead of returning a status. Count this attempt
    // in the same bounded retry budget as a proxy error or a malformed ACK.
    response = { success: false, error: 'No se pudo confirmar el guardado. Tus cambios siguen en pantalla.' }
  }
  if (!response) return { kind: 'offline' }
  const result = response.data?.result?.scene
  if (response.success && result && Array.isArray(result.scene?.elements) &&
      isWhiteboardSceneSequence(result.sequence) && result.sequence > pending.payload.expected_sequence) {
    record('confirmed', response.status)
    return { kind: 'confirmed', sequence: result.sequence, scene: result.scene, updatedAt: result.updated_at }
  }
  const failure = failedSave(pending, response, allowExport)
  record(response.status === 429 ? 'rate_limited' : pending.uncertain ? 'uncertain' : 'rejected', response.status, response.data?.code)
  return failure
}
