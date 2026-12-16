import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import { parseChangelog, useChangelog } from './useChangelog'

const { api } = vi.hoisted(() => ({ api: vi.fn() }))
vi.mock('@/lib/api', () => ({ api }))

const notes = '## 2026-11-20\n### Build 1 — Ejemplo\n- ✨ Vista amplia'
const success = { success: true, data: { success: true, changelog: notes } }

afterEach(() => {
  cleanup()
  completeAuthIdentityChange()
  api.mockReset()
  vi.useRealTimers()
})

describe('Novedades', () => {
  it('renders dated notes with or without Build, skipping development sections', () => {
    expect(parseChangelog(notes + '\n## Dev\n### Pendiente\n- Oculto\n## 2026-10-11\r\n### Chats\r\n- Grupos')).toEqual([
      { date: '2026-11-20', builds: [{ title: 'Build 1 — Ejemplo', items: [{ emoji: '✨', text: 'Vista amplia' }] }] },
      { date: '2026-10-11', builds: [{ title: 'Chats', items: [{ emoji: '', text: 'Grupos' }] }] },
    ])
  })

  it('only loads on demand via the protected, uncached client and discards data on close', async () => {
    api.mockResolvedValueOnce(success).mockResolvedValueOnce({ success: true, data: { success: true, changelog: '' } })
    const { result } = renderHook(() => useChangelog(false))
    expect(api).not.toHaveBeenCalled()
    await act(() => result.current.open())
    expect(api).toHaveBeenCalledWith('/api/changelog', {
      method: 'GET', cache: 'no-store', signal: expect.any(AbortSignal),
    })
    expect(result.current.changelog).toEqual({ phase: 'ready', sections: parseChangelog(notes) })
    act(() => result.current.close())
    expect(result.current.changelog).toBeNull()
    await act(() => result.current.open())
    expect(result.current.changelog).toEqual({ phase: 'ready', sections: [] })
  })

  it.each([
    { success: false, status: 401 },
    { success: false, status: 403 },
    { success: true, data: { success: false, changelog: notes } },
    { success: true, data: { success: true, changelog: 42 } },
  ])('handles invalid responses without a public fallback and allows retry (%#)', async invalid => {
    api.mockResolvedValueOnce(invalid).mockResolvedValueOnce(success)
    const { result } = renderHook(() => useChangelog(false))
    await act(() => result.current.open())
    expect(result.current.changelog?.phase).toBe('error')
    expect(api).toHaveBeenCalledTimes(1)
    await act(() => result.current.open())
    expect(result.current.changelog?.phase).toBe('ready')
    expect(api.mock.calls.map(args => args[0])).toEqual(['/api/changelog', '/api/changelog'])
  })

  it.each(['close', 'offline', 'identity', 'unmount'])('aborts pending work on %s and ignores stale responses', async action => {
    let resolve!: (response: typeof success) => void
    api.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const { result, rerender, unmount } = renderHook(offline => useChangelog(offline), { initialProps: false })
    act(() => { void result.current.open() })
    expect(result.current.changelog?.phase).toBe('loading')
    act(() => {
      if (action === 'identity') beginAuthIdentityChange()
      if (action === 'offline') rerender(true)
      if (action === 'close') result.current.close()
      if (action === 'unmount') unmount()
    })
    expect(api.mock.calls[0][1].signal.aborted).toBe(true)
    await act(async () => { resolve(success) })
    if (action !== 'unmount') expect(result.current.changelog).toBeNull()
  })

  it('clears displayed notes on account change and never fetches in offline mode', async () => {
    api.mockResolvedValue(success)
    const { result, rerender } = renderHook(offline => useChangelog(offline), { initialProps: true })
    await act(() => result.current.open())
    expect(api).not.toHaveBeenCalled()
    rerender(false)
    await act(() => result.current.open())
    expect(result.current.changelog?.phase).toBe('ready')
    act(() => { beginAuthIdentityChange() })
    expect(result.current.changelog).toBeNull()
    await act(() => result.current.open())
    expect(api).toHaveBeenCalledTimes(1)
  })

  it('stops loading after the timeout and permits a new request', async () => {
    vi.useFakeTimers()
    api.mockReturnValueOnce(new Promise(() => {})).mockResolvedValueOnce(success)
    const { result } = renderHook(() => useChangelog(false))
    act(() => { void result.current.open() })
    act(() => { vi.advanceTimersByTime(15000) })
    expect(api.mock.calls[0][1].signal.aborted).toBe(true)
    expect(result.current.changelog?.phase).toBe('error')
    await act(() => result.current.open())
    expect(result.current.changelog?.phase).toBe('ready')
  })
})
