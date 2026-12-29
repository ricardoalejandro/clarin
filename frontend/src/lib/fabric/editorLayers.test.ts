import { describe, expect, it } from 'vitest'
import { orderLayers, resolveEditorLayerTarget, selectLayerRange } from './editorLayers'
import { applyObjectLock } from './editorModel'
import { Group, Rect } from './runtime'
import { editorShortcutCommand } from './editorCommands'
import { fitEditorBounds, rulerSteps, supportsDockedPanel } from './editorViewport'
import { MM_TO_PX, ZOOM_MAX, ZOOM_MIN } from './constants'

describe('page layers', () => {
  const stack = ['a', 'b', 'c', 'd', 'e']
  it('stops at the outermost locked group and refuses any hidden layer in the path', () => {
    const child = new Rect({ width: 20, height: 10 })
    const inner = new Group([child])
    const outer = new Group([inner])
    expect(resolveEditorLayerTarget(child)).toBe(child)
    applyObjectLock(inner, true)
    expect(resolveEditorLayerTarget(child)).toBe(inner)
    applyObjectLock(outer, true)
    expect(resolveEditorLayerTarget(child)).toBe(outer)
    inner.set('visible', false)
    expect(resolveEditorLayerTarget(child)).toBeNull()
    inner.set('visible', true)
    child.set('visible', false)
    expect(resolveEditorLayerTarget(child)).toBeNull()
    expect(outer.interactive).toBe(false)
    expect(inner.interactive).toBe(false)
    expect(child.lockMovementX).toBe(false)
  })
  it('moves contiguous and disjoint selections without changing their relative order', () => {
    expect(orderLayers(stack, ['c', 'b'], 'up')).toEqual(['a', 'd', 'b', 'c', 'e'])
    expect(orderLayers(stack, ['d', 'b'], 'up')).toEqual(['a', 'c', 'b', 'e', 'd'])
    expect(orderLayers(stack, ['b', 'c'], 'down')).toEqual(['b', 'c', 'a', 'd', 'e'])
    expect(orderLayers(stack, ['d', 'b'], 'front')).toEqual(['a', 'c', 'e', 'b', 'd'])
    expect(orderLayers(stack, ['d', 'b'], 'back')).toEqual(['b', 'd', 'a', 'c', 'e'])
    expect(orderLayers(stack, ['d', 'e'], 'up')).toEqual(stack)
    expect(orderLayers(stack, ['a', 'b'], 'down')).toEqual(stack)
    expect(stack).toEqual(['a', 'b', 'c', 'd', 'e'])
  })
  it('drops on both sides and ignores stale or self targets', () => {
    expect(orderLayers(stack, ['b', 'c'], { target: 'e' })).toEqual(['a', 'd', 'e', 'b', 'c'])
    expect(orderLayers(stack, ['e'], { target: 'b' })).toEqual(['a', 'e', 'b', 'c', 'd'])
    expect(orderLayers(stack, ['a'], { target: 'a' })).toBe(stack)
    expect(orderLayers(stack, ['a'], { target: 'x' })).toBe(stack)
    expect(orderLayers(stack, ['a', 'x'], 'front')).toBe(stack)
  })
  it('respects visible siblings, toggles membership and accepts a range in either direction', () => {
    expect(selectLayerRange(stack, ['c'], 'b', 'c', 'toggle')).toEqual(['b', 'c'])
    expect(selectLayerRange(stack, ['b', 'c'], 'b', 'c', 'toggle')).toEqual(['c'])
    expect(selectLayerRange(stack, ['e'], 'c', 'e', 'range')).toEqual(['c', 'd', 'e'])
    expect(selectLayerRange(stack, [], 'd', 'b', 'range')).toEqual(['b', 'c', 'd'])
    expect(selectLayerRange(stack, [], 'd', 'x', 'range')).toEqual(['d'])
    expect(selectLayerRange(stack, ['a'], 'x', undefined, 'single')).toEqual(['a'])
  })
})

describe('studio viewport and commands', () => {
  it('centers translated content, limits both zoom extremes and reserves drawing space', () => {
    expect(fitEditorBounds(600, 300, { left: -20, top: 80, width: 100, height: 100 }, 0)).toEqual({ zoom: 3, x: 210, y: -240 })
    expect(fitEditorBounds(20, 40, { left: 0, top: 0, width: 4000, height: 4000 }).zoom).toBe(ZOOM_MIN)
    expect(fitEditorBounds(1440, 900, { left: 0, top: 0, width: 1, height: 1 }).zoom).toBe(ZOOM_MAX)
    expect(supportsDockedPanel(850)).toBe(false)
    expect(supportsDockedPanel(1024)).toBe(true)
  })
  it('bounds ruler nodes to the viewport and preserves legible major intervals at every zoom', () => {
    for (const zoom of [ZOOM_MIN, .38, 1, 5, ZOOM_MAX]) {
      const ticks = rulerSteps(2000, zoom, -150, 430)
      const major = ticks.filter(tick => tick.major)
      expect(ticks.length).toBeLessThan(30)
      if (major.length >= 2) expect((major[1].mm - major[0].mm) * MM_TO_PX * zoom).toBeGreaterThanOrEqual(34)
    }
    expect(rulerSteps(20, 1, -200, 150)).toHaveLength(0)
  })
  it('uses physical digit keys for non-English layouts and keeps modified commands separate', () => {
    const key = (key: string, modifiers?: KeyboardEventInit) => editorShortcutCommand(new KeyboardEvent('keydown', { key, ...modifiers }))
    expect(key('!', { shiftKey: true, code: 'Digit1' })).toBe('fit')
    expect(key('"', { shiftKey: true, code: 'Digit2' })).toBe('fitSelection')
    expect(key('?', { shiftKey: true })).toBe('shortcuts')
    expect(key('p')).toBe('preview')
    expect(key('p', { ctrlKey: true })).toBeUndefined()
    expect(key('ArrowDown', { altKey: true })).toBe('backward')
    expect(key('ArrowUp', { altKey: true, shiftKey: true })).toBe('front')
    expect(key('ArrowUp', { altKey: true, ctrlKey: true })).toBeUndefined()
  })
})
