import { afterEach, describe, expect, it, vi } from 'vitest'
import { recordWhiteboardSave } from './whiteboardSaveDiagnostics'

afterEach(() => { vi.unstubAllGlobals() })

describe('diagnóstico local de guardado', () => {
  const sample = { transport: 'PATCH', outcome: 'rejected', status: 413, code: 'whiteboard_patch_too_large',
    changedElements: 1500, patchBytes: 1050123, sceneBytes: 1100000, elapsedMs: 30 } as const
  it('conserva solo la última medida, sin copiar campos libres ni respuestas del servidor', () => {
    const trace: PerformanceMeasureOptions[] = []
    const clearMeasures = vi.fn(() => { trace.length = 0 })
    vi.stubGlobal('performance', { now: () => 42, clearMeasures, measure: (_: string, data: PerformanceMeasureOptions) => trace.push(data) })
    recordWhiteboardSave(sample)
    expect(clearMeasures).toHaveBeenCalledWith('clarin.whiteboard.save')
    expect(trace[0]).toMatchObject({ start: 12, end: 42, detail: { transport: 'PATCH', outcome: 'rejected',
      status: 413, code: sample.code, patchBytes: sample.patchBytes, sceneBytes: sample.sceneBytes, changedElements: 1500 } })
    const untrusted = { ...sample, code: 'mensaje privado', account: 'cuenta', operation_id: 'operación',
      url: 'enlace', scene: 'contenido', changedElements: -1, status: 1000 }
    recordWhiteboardSave(untrusted)
    expect(trace).toHaveLength(1)
    expect(trace[0]?.detail).toEqual({ transport: 'PATCH', outcome: 'rejected', patchBytes: sample.patchBytes,
      sceneBytes: sample.sceneBytes, status: undefined, code: undefined, changedElements: undefined })
  })
  it('una medición no disponible nunca interrumpe el guardado', () => {
    vi.stubGlobal('performance', { now: () => 20, clearMeasures: () => { throw new Error('no disponible') } })
    expect(() => recordWhiteboardSave(sample)).not.toThrow()
  })
})
