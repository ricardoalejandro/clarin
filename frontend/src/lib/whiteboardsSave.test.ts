import { describe, expect, it, vi } from 'vitest'
import { buildWhiteboardSavePayload, whiteboardSceneSaveMethod, type WhiteboardSavePayload } from './whiteboards'
import { dispatchWhiteboardSave, prepareWhiteboardSave, whiteboardRetryAfterMs } from './whiteboardsSave'

const MiB = 1024 * 1024
const bytes = (value: unknown) => new TextEncoder().encode(JSON.stringify(value)).byteLength

function scene(text = 'hola', sceneSequence = 8) {
  return buildWhiteboardSavePayload({
    sceneSequence,
    operationID: 'same-operation',
    reason: 'autosave',
    elements: [{ id: 'text', type: 'text', text }],
    appState: { viewBackgroundColor: '#fefefe' },
    includePatch: true,
  })
}

function prepare(payload = scene(), guest = false) {
  return prepareWhiteboardSave({ payload, capturedVersion: 3, guest, allowExport: !guest })
}

describe('serialized whiteboard write limits', () => {
  it.each([0, 8, 123_456])('counts both sequence envelopes and app_state at the exact limit, sequence %d', sequence => {
    const patch = scene('', sequence).patch
    const hashed = { client_base_sequence: sequence, ...patch }
    const stored = { base_sequence: sequence, ...(sequence ? { client_base_sequence: sequence } : {}), ...patch }
    const remaining = MiB - Math.max(bytes(hashed), bytes(stored))
    const fits = prepare(scene('x'.repeat(remaining), sequence))
    expect(fits.metrics.patchBytes).toBe(MiB)
    expect(whiteboardSceneSaveMethod(fits.payload)).toBe('PATCH')
    const exceeds = prepare(scene('x'.repeat(remaining + 1), sequence))
    expect(exceeds.metrics.patchBytes).toBe(MiB + 1)
    expect(whiteboardSceneSaveMethod(exceeds.payload)).toBe('PUT')
    expect(exceeds.realtimePatch).toBeNull()
    expect(exceeds.payload.expected_sequence).toBe(sequence)
    expect(exceeds.payload.scene.elements).toHaveLength(1)
  })

  it('includes UTF-8, escaped HTML, line separators and multibyte app state', () => {
    const text = '<>&\u2028\u2029😀á'
    const payload = scene(text)
    const expected = bytes({ base_sequence: 8, client_base_sequence: 8, ...payload.patch }) + 3 * 5 + 2 * 3
    expect(prepare(payload).metrics.patchBytes).toBe(expected)
    for (const large of ['😀'.repeat(270_000), '&'.repeat(180_000)]) {
      const value = scene(large)
      expect(JSON.stringify(value.patch).length).toBeLessThan(MiB)
      expect(prepare(value).payload.patch).toBeUndefined()
    }
    const state = scene()
    state.patch!.app_state = { viewBackgroundColor: 'á'.repeat(525_000) }
    expect(prepare(state).payload.patch).toBeUndefined()
  })

  it('uses PUT when a burst of 1,600 individual notes is too heavy or exceeds 2,000 changes', () => {
    const value = scene()
    value.scene.elements = value.patch!.elements = Array.from({ length: 1_600 }, (_, n) => ({ id: n, text: 'a'.repeat(740) }))
    const save = prepare(value)
    expect(save.metrics.changedElements).toBe(1_600)
    expect(save.realtimePatch).toBeNull()
    expect(save.payload.patch).toBeUndefined()
    expect(save.payload.scene.elements).toEqual(value.scene.elements)
    value.scene.elements = value.patch!.elements = Array.from({ length: 2_001 }, (_, n) => ({ id: n }))
    expect(prepare(value).payload.patch).toBeUndefined()
  })

  it('fits a guest PATCH only when the full REST body fits its separate quota', () => {
    const value = scene('x'.repeat(200_000))
    value.scene.extension = ''
    const extra = 16 * MiB + 128 * 1024 - bytes(value)
    value.scene.extension = 'x'.repeat(extra)
    expect(prepare(value, true).payload.patch).toBeDefined()
    value.scene.extension += 'a'
    expect(prepare(value, true).payload.patch).toBeUndefined()
    expect(prepare(value).payload.patch).toBeDefined()
  })

  it('preserves an editable copy at 16 MiB and suggests export only if permitted', () => {
    const full = scene()
    full.scene.extension = ''
    const available = 16 * MiB - bytes(full.scene)
    full.scene.extension = '&'.repeat(Math.floor(available / 6)) + 'a'.repeat(available % 6)
    expect(prepare(full).metrics.sceneBytes).toBe(16 * MiB)
    full.scene.extension += 'a'
    expect(() => prepare(full)).toThrow(/16 MiB.*Exporta una copia editable/)
    expect(() => prepare(full, true)).toThrow(/16 MiB.*pide ayuda/)
    expect(() => prepare(full, true)).not.toThrow(/Exporta/)
    const tooMany = scene()
    tooMany.scene.elements = new Array(50_001)
    expect(() => prepare(tooMany)).toThrow(/50 000 elementos/)
  })
})

describe('whiteboard write acknowledgement', () => {
  it('accepts valid websocket ACKs without issuing a second REST write', async () => {
    const save = prepare()
    const rest = vi.fn()
    const sendPatch = vi.fn().mockResolvedValue({ event: 'ack', sequence: 9 })
    await expect(dispatchWhiteboardSave(save, { sendPatch }, true, rest)).resolves.toMatchObject({ kind: 'confirmed', sequence: 9 })
    expect(sendPatch).toHaveBeenCalledWith(save.realtimePatch)
    expect(rest).not.toHaveBeenCalled()
  })

  it.each([
    { sequence: 10, data: { sync_required: true } },
    { sequence: 9, rebased: true },
    { sequence: 10 },
    { sequence: 8 },
    { sequence: 7 },
    { sequence: 9, scene: {} },
  ])('waits for the canonical scene when the WS ACK is incomplete or stale (%j)', async ack => {
    const save = prepare()
    const confirmed = { sequence: 10, scene: { elements: [...save.capturedElements, { id: 'remote' }] } }
    const sendPatch = vi.fn().mockResolvedValue({ event: 'ack', ...ack })
    const rest = vi.fn().mockResolvedValue({ success: true, data: { result: { scene: confirmed } } })
    await expect(dispatchWhiteboardSave(save, { sendPatch }, true, rest))
      .resolves.toMatchObject({ kind: 'confirmed', ...confirmed })
    expect(rest).toHaveBeenCalledExactlyOnceWith(save.payload)
  })

  it('uses a complete canonical rebase immediately and rejects a stale REST record', async () => {
    const save = prepare()
    const scene = { elements: [{ id: 'remote' }, ...save.capturedElements] }
    const sendPatch = vi.fn().mockResolvedValue({ sequence: 12, rebased: true, scene })
    const rest = vi.fn().mockResolvedValue({ success: true, status: 200, data: { result: { scene: { sequence: 8, scene } } } })
    await expect(dispatchWhiteboardSave(save, { sendPatch }, true, rest)).resolves.toMatchObject({ kind: 'confirmed', sequence: 12, scene })
    expect(rest).not.toHaveBeenCalled()
    await expect(dispatchWhiteboardSave(save, null, true, rest)).resolves.toMatchObject({ kind: 'failed' })
    expect(save.uncertain).toBe(true)
  })

  it.each([false, true])('recovers missing files from the REST rejection unless a previous attempt timed out (%s)', async earlierTimeout => {
    const save = prepare()
    save.uncertain = earlierTimeout
    const sendPatch = vi.fn().mockRejectedValue({ code: 'whiteboard_assets_missing' })
    const rest = vi.fn().mockResolvedValue({ status: 422, success: false, data: { code: 'whiteboard_assets_missing', missing_file_ids: ['a'] } })
    await expect(dispatchWhiteboardSave(save, { sendPatch }, true, rest))
      .resolves.toMatchObject({ kind: 'failed', missingAssets: earlierTimeout ? [] : ['a'] })
    expect(Boolean(save.rebuild)).toBe(!earlierTimeout)
  })

  it.each(['rate_limited', 'whiteboard_patch_too_large', 'whiteboard_scene_too_large', 'invalid_whiteboard_payload'])('avoids a second write after explicit websocket rejection %s', async code => {
    const save = prepare()
    const rest = vi.fn()
    const sendPatch = vi.fn().mockRejectedValue({ code, retryAfterMs: 4_200 })
    const result = await dispatchWhiteboardSave(save, { sendPatch }, true, rest)
    expect(result).toMatchObject({ kind: 'failed' })
    expect(save.rebuild).toBe(true)
    if (code === 'rate_limited') expect(result).toMatchObject({ retryAfterMs: 4_200 })
    else expect(save.automaticRetryBlockReason).toBe('terminal')
    expect(rest).not.toHaveBeenCalled()
  })

  it.each([400, 413, 422, 429])('keeps the original operation after a lost ACK, even if REST then returns %d', async status => {
    const save = prepare()
    const original = JSON.stringify(save.payload)
    const sendPatch = vi.fn().mockRejectedValue(new Error('socket closed'))
    const write = vi.fn().mockResolvedValue({ success: false, status, data: { code: 'whiteboard_assets_missing', missing_file_ids: ['a'] } })
    const result = await dispatchWhiteboardSave(save, { sendPatch }, true, write)
    expect(result).toMatchObject({ kind: 'failed', status, missingAssets: [] })
    expect(save.uncertain).toBe(true)
    expect(save.rebuild).toBeFalsy()
    expect(JSON.stringify(write.mock.calls[0][0])).toBe(original)
    expect(JSON.stringify(save.payload)).toBe(original)
  })

  it('bounds failures of fetch, a malformed HTTP ACK and a proxy failure', async () => {
    const save = prepare()
    const rest = vi.fn().mockRejectedValueOnce(new TypeError('network')).mockResolvedValueOnce({ success: true, status: 200 }).mockResolvedValueOnce({ success: false, status: 502 })
    for (let attempt = 1; attempt <= 3; attempt++) {
      expect(await dispatchWhiteboardSave(save, null, true, rest)).toMatchObject({ kind: 'failed' })
      expect(save.automaticFailures).toBe(attempt)
      expect(save.automaticRetryBlockReason).toBe(attempt === 3 ? 'transient_exhausted' : null)
    }
    expect(save.uncertain).toBe(true)
    expect(save.rebuild).toBeFalsy()
  })

  it('respects either Retry-After format and the longer JSON delay, with a safe default', () => {
    expect(whiteboardRetryAfterMs(' 8 ', 4_200)).toBe(8_000)
    expect(whiteboardRetryAfterMs('1', 4_200)).toBe(4_200)
    expect(whiteboardRetryAfterMs(null, 15)).toBe(1_000)
    expect(whiteboardRetryAfterMs('invalid', Number.NaN)).toBe(60_000)
    const date = new Date(Date.now() + 30_000).toUTCString()
    expect(whiteboardRetryAfterMs(date)).toBeGreaterThan(28_900)
    expect(whiteboardRetryAfterMs(date)).toBeLessThanOrEqual(30_000)
  })
})
