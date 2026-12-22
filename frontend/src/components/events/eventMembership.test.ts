import { afterEach, expect, it, vi } from 'vitest'
import { membershipHistoryLabel, membershipRefreshQueue, restoreParticipantWindow } from './eventMembership'

afterEach(() => { vi.useRealTimers() })

it('uses the recorded origin even when an eligible manual signup has a rule revision', () => {
  expect(membershipHistoryLabel('created', 'manual_add', 'manual')).toBe('Alta manual')
  expect(membershipHistoryLabel('created', 'contact_tag_change', 'rule')).toBe('Alta por regla')
  expect(membershipHistoryLabel('created', '', undefined)).toBe('Alta')
})
it('coalesces echoes without starving refresh under continuous updates and cancels on navigation', () => {
  vi.useFakeTimers()
  const refresh = vi.fn()
  const queue = membershipRefreshQueue(refresh)
  queue.schedule()
  vi.advanceTimersByTime(149)
  queue.schedule()
  expect(refresh).not.toHaveBeenCalled()
  vi.advanceTimersByTime(1)
  expect(refresh).toHaveBeenCalledTimes(1)
  queue.schedule()
  queue.cancel()
  vi.runAllTimers()
  expect(refresh).toHaveBeenCalledTimes(1)
})
it('reconciles the previously loaded window in bounded pages and discards obsolete members', async () => {
  const rows = Array.from({ length: 280 }, (_, i) => ({ id: String(i) }))
  const read = vi.fn(async (offset, limit) => rows.slice(offset, offset + limit))
  expect(await restoreParticipantWindow(rows.slice(0, 50), rows.length, 300, read)).toEqual(rows)
  expect(read.mock.calls).toEqual([[50, 200], [250, 30]])
  expect(await restoreParticipantWindow([], 0, 300, read)).toEqual([])
  expect(await restoreParticipantWindow(rows.slice(0, 50), rows.length, 0, read)).toHaveLength(50)
  expect(read).toHaveBeenCalledTimes(2)
})
