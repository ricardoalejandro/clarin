import { afterEach, expect, it, vi } from 'vitest'
import { focusOverflow } from './focusOverflow'

afterEach(() => vi.unstubAllGlobals())

it('adds keyboard scrolling only for long values and tracks wrapping on resize', () => {
  let measure = () => {}
  const disconnect = vi.fn()
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { measure = callback }
    observe() {}
    disconnect = disconnect
  })
  const value = document.createElement('dd')
  let height = 25
  Object.defineProperties(value, { scrollHeight: { get: () => height }, clientHeight: { value: 25 } })
  const dispose = focusOverflow(value)
  expect(value.hasAttribute('tabindex')).toBe(false)
  height = 160
  measure()
  expect(value.tabIndex).toBe(0)
  height = 25
  measure()
  expect(value.hasAttribute('tabindex')).toBe(false)
  dispose?.()
  expect(disconnect).toHaveBeenCalledTimes(1)
})
