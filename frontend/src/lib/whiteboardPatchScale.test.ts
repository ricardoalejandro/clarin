import { describe, expect, it } from 'vitest'
import { buildWhiteboardSceneWritePlan, closeWhiteboardElementPatch, reconcileWhiteboardCanonicalAck } from './whiteboards'

describe('whiteboard patch closure at scale', () => {
  it('keeps an imported replacement complete during a cooldown and a concurrent sync', () => {
    const old = { id: 'old', version: 1 }
    const remote = { id: 'concurrent', version: 1 }
    const imported = { id: 'replacement', version: 1 }
    const result = reconcileWhiteboardCanonicalAck({
      canonicalElements: [old, remote], capturedElements: [old], currentElements: [imported],
      canonicalAppState: { viewBackgroundColor: '#111111' }, currentAppState: { viewBackgroundColor: '#123456' },
      replacingScene: true,
    })
    expect(result.elements).toEqual([remote, imported])
    expect(result.appState.viewBackgroundColor).toBe('#123456')
    expect(buildWhiteboardSceneWritePlan(result.elements, [old, remote], true)).toEqual({ kind: 'snapshot', elements: [] })
    expect(buildWhiteboardSceneWritePlan(result.elements, [old, remote])).toEqual({ kind: 'patch', elements: [imported] })
  })

  it('does bounded linear membership work before falling back to a snapshot', () => {
    let idReads = 0
    const count = 3_000
    const elements = Array.from({ length: count }, (_, index) => ({
      get id() { idReads += 1; return `element-${index}` },
      type: 'rectangle', version: 1, versionNonce: index + 1,
    }))
    expect(buildWhiteboardSceneWritePlan(elements, []).kind).toBe('snapshot')
    // Count work instead of asserting machine-dependent milliseconds.
    expect(idReads).toBeLessThan(count * 40)
  })

  it('preserves scene order and both directions of relational closure', () => {
    const frame = { id: 'frame', version: 1, type: 'frame' }
    const box = { id: 'box', version: 1, frameId: 'frame', boundElements: [{ id: 'text' }] }
    const text = { id: 'text', version: 1, containerId: 'box' }
    const unrelated = { id: 'other', version: 1 }
    const external = { id: 'external', version: 2 }
    expect(closeWhiteboardElementPatch([unrelated, frame, box, text], [text, external]))
      .toEqual([frame, box, text, external])
  })
})
