import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useTaskPickerPosition } from './useTaskPickerPosition'

describe('Work picker alignment', () => {
  afterEach(() => {
    cleanup()
    vi.unstubAllGlobals()
  })

  function setup(y: number) {
    vi.stubGlobal('innerWidth', 375)
    vi.stubGlobal('innerHeight', 800)
    const trigger = document.createElement('button')
    trigger.getBoundingClientRect = () => new DOMRect(300, y, 44, 44)
    const ref = { current: trigger }
    return renderHook(() => useTaskPickerPosition(true, ref))
  }

  it('anchors short menus just above a low trigger and keeps them inside the right margin', () => {
    const { result } = setup(700)
    expect(result.current).toMatchObject({ left: 83, bottom: 106, width: 280, maxHeight: 360 })
    expect(result.current.top).toBeUndefined()
  })

  it('follows the smaller visible area when a mobile keyboard appears', () => {
    const viewport = Object.assign(new EventTarget(), { offsetLeft: 0, offsetTop: 0, width: 375, height: 800 })
    vi.stubGlobal('visualViewport', viewport)
    const { result } = setup(350)
    expect(result.current.top).toBe(400)
    const initial = result.current
    act(() => viewport.dispatchEvent(new Event('scroll')))
    expect(result.current).toBe(initial)
    act(() => {
      Object.assign(viewport, { width: 268, height: 420, offsetTop: 45 })
      viewport.dispatchEvent(new Event('resize'))
    })
    expect(result.current).toMatchObject({ left: 12, bottom: 456, width: 244, maxHeight: 287 })
    expect(result.current.top).toBeUndefined()
  })
})
