import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { parseChangelog, useChangelog } from './useChangelog'

const { api } = vi.hoisted(() => ({ api: vi.fn() }))
vi.mock('@/lib/api', () => ({ api }))

const notes = '## 2026-11-20\n### Build 1 — Ejemplo\n- ✨ Vista amplia'
const success = { success: true, data: { success: true, changelog: notes } }

afterEach(() => {
  cleanup()
  completeAuthIdentityChange()
  vi.restoreAllMocks()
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

describe('Resumen al entrar', () => {
  const owner = () => ({
    scope: getAuthScope(),
    user: { id: 'ana', account_id: 'equipo', product_version: '1.0.70', product_build: 'qa', product_release_pending: true },
  })
  const response = { success: true, data: { success: true, show: true, version: '1.0.70', changelog: notes } }
  const tick = () => act(async () => { await vi.advanceTimersByTimeAsync(1) })

  it('claims once, only in a visible tab, for the verified user, account and build', async () => {
    vi.useFakeTimers()
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    api.mockResolvedValueOnce(response)
    const login = owner()
    const { result } = renderHook(() => useChangelog(false, login, 'qa'))
    await tick()
    expect(api).not.toHaveBeenCalled()
    hidden.mockReturnValue(false)
    await act(async () => { document.dispatchEvent(new Event('visibilitychange')) })
    expect(api).toHaveBeenCalledWith('/api/changelog/claim', {
      method: 'POST', authMode: 'background', cache: 'no-store', signal: expect.any(AbortSignal),
      body: JSON.stringify({ version: '1.0.70', build: 'qa', user_id: 'ana', account_id: 'equipo' }),
    })
    expect(result.current.changelog).toEqual({ phase: 'ready', summary: true, version: '1.0.70', sections: parseChangelog(notes) })
    act(() => result.current.close())
    await act(async () => { document.dispatchEvent(new Event('visibilitychange')) })
    expect(api).toHaveBeenCalledTimes(1)
    expect(result.current.changelog).toBeNull()
  })

  it.each(['seen', 'offline', 'not authenticated', 'build mismatch', 'stale account'])('skips requests when %s', async scenario => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    const login = owner()
    if (scenario === 'seen') login.user.product_release_pending = false
    if (scenario === 'stale account') login.scope += '-old'
    renderHook(() => useChangelog(scenario === 'offline', scenario === 'not authenticated' ? null : login,
      scenario === 'build mismatch' ? 'other' : 'qa'))
    await tick()
    expect(api).not.toHaveBeenCalled()
  })

  it.each([{ show: false }, { version: '1.0.71' }, { changelog: '' }, { success: false }])('silently skips unavailable or irrelevant summaries (%#)', async data => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    api.mockResolvedValueOnce({ ...response, data: { ...response.data, ...data } })
    const login = owner()
    const { result } = renderHook(() => useChangelog(false, login, 'qa'))
    await tick()
    expect(api).toHaveBeenCalledTimes(1)
    expect(result.current.changelog).toBeNull()
  })

  it('ignores the first session response after switching accounts', async () => {
    vi.useFakeTimers()
    vi.spyOn(document, 'hidden', 'get').mockReturnValue(false)
    let resolve!: (v: typeof response) => void
    api.mockReturnValueOnce(new Promise(done => { resolve = done }))
    const login = owner()
    const { result } = renderHook(() => useChangelog(false, login, 'qa'))
    await tick()
    act(() => { beginAuthIdentityChange() })
    expect(api.mock.calls[0][1].signal.aborted).toBe(true)
    await act(async () => { resolve(response) })
    expect(result.current.changelog).toBeNull()
  })

  it('keeps the optional technical archive separate from product notes', async () => {
    const product = '## 2026-12-21 · v1.0.70\n### Grupos\n- Toca el nombre'
    api.mockResolvedValueOnce({ success: true, data: { ...success.data, product_notes: product, version: '1.0.70' } })
    const { result } = renderHook(() => useChangelog(false))
    await act(() => result.current.open())
    expect(result.current.changelog).toEqual({
      phase: 'ready', sections: parseChangelog(product), technical: parseChangelog(notes), version: '1.0.70',
    })
  })
})
