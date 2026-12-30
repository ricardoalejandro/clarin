// Bounded User Timing trace for local diagnosis. Never retain a scene,
// operation, URL, account, session or raw error from the server.
const measurement = 'clarin.whiteboard.save'
const codes = new Set([
  'invalid_whiteboard_payload', 'whiteboard_patch_too_large', 'whiteboard_scene_too_large',
  'whiteboard_guest_snapshot_payload_too_large', 'rate_limited', 'whiteboard_rate_limited',
  'access_revoked', 'whiteboard_missing_assets', 'sequence_conflict', 'base_sequence_mismatch',
  'whiteboard_guest_save_rate_limited', 'whiteboard_assets_missing', 'whiteboard_conflict',
  'timeout', 'network_error', 'offline',
])
const transports = ['ws', 'PATCH', 'PUT'] as const
const outcomes = ['confirmed', 'rejected', 'uncertain', 'rate_limited', 'retry', 'fallback'] as const

type WhiteboardSaveDiagnostic = {
  transport: typeof transports[number]
  status?: number
  code?: string
  patchBytes?: number
  sceneBytes?: number
  changedElements?: number
  elapsedMs: number
  outcome: typeof outcomes[number]
}

function count(value?: number) {
  if (value !== undefined && Number.isSafeInteger(value) && value >= 0) return value
}

export function recordWhiteboardSave(sample: WhiteboardSaveDiagnostic) {
  if (!transports.includes(sample.transport) || !outcomes.includes(sample.outcome) ||
      !Number.isFinite(sample.elapsedMs) || sample.elapsedMs < 0) return
  try {
    const clock = window.performance
    const end = clock.now()
    // Only the last sample survives. A developer can attach a local
    // PerformanceObserver during a diagnosis without keeping a long history.
    clock.clearMeasures(measurement)
    clock.measure(measurement, {
      start: Math.max(0, end - sample.elapsedMs),
      end,
      detail: {
        transport: sample.transport,
        outcome: sample.outcome,
        status: sample.status && sample.status >= 100 && sample.status <= 599 ? count(sample.status) : undefined,
        code: sample.code && codes.has(sample.code) ? sample.code : undefined,
        patchBytes: count(sample.patchBytes),
        sceneBytes: count(sample.sceneBytes),
        changedElements: count(sample.changedElements),
      },
    })
  } catch {
    // A browser without these APIs can still save, retry and reconcile.
  }
}
