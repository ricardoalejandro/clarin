import { act, cleanup, fireEvent, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ClarinHistoryGuard } from '@/lib/navigationHistory'
import { useDraftNavigation } from './useDraftNavigation'

function linkTo(href = '/dashboard/documents') {
  const link = document.createElement('a')
  link.href = href
  link.innerHTML = '<span>Plantillas</span>'
  const follow = vi.fn((event: Event) => event.preventDefault())
  link.addEventListener('click', follow)
  document.body.append(link)
  return { link, follow }
}

afterEach(() => {
  cleanup()
  document.querySelectorAll('a').forEach(link => link.remove())
  delete window.__CLARIN_NAVIGATION_HISTORY__
})

describe('unsaved studio drafts', () => {
  it('retains the exact link action only after confirmation and never submits twice', async () => {
    const { result } = renderHook(() => useDraftNavigation(true, 'draft'))
    const { link, follow } = linkTo()
    fireEvent.click(link.firstElementChild!)
    expect(result.current.confirming).toBe(true)
    expect(follow).not.toHaveBeenCalled()
    await act(async () => result.current.stay())
    expect(follow).not.toHaveBeenCalled()
    fireEvent.click(link)
    await act(async () => { result.current.leave(); result.current.leave() })
    expect(follow).toHaveBeenCalledOnce()
    expect(result.current.confirming).toBe(false)
  })

  it('does not redirect a changed link or discard a newer draft', async () => {
    const { result, rerender } = renderHook((draft: number) => useDraftNavigation(true, draft), { initialProps: 1 })
    const { link, follow } = linkTo()
    fireEvent.click(link)
    link.href = '/dashboard/tasks'
    await act(async () => result.current.leave())
    expect(follow).not.toHaveBeenCalled()
    fireEvent.click(link)
    rerender(2)
    await act(async () => result.current.leave())
    expect(follow).not.toHaveBeenCalled()
  })

  it('preserves new tabs, downloads, hash navigation and native reload protection', () => {
    const { result, rerender } = renderHook((enabled: boolean) => useDraftNavigation(enabled, 'draft'), { initialProps: true })
    const { link, follow } = linkTo()
    fireEvent.click(link, { ctrlKey: true })
    fireEvent.click(link, { metaKey: true })
    fireEvent.click(link, { shiftKey: true })
    link.target = '_blank'
    fireEvent.click(link)
    link.target = '_self'
    link.download = ''
    fireEvent.click(link)
    link.removeAttribute('download')
    link.href = '#help'
    fireEvent.click(link)
    expect(result.current.confirming).toBe(false)
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(false)
    rerender(false)
    link.href = '/dashboard/tasks'
    fireEvent.click(link)
    expect(follow).toHaveBeenCalledTimes(7)
    expect(window.dispatchEvent(new Event('beforeunload', { cancelable: true }))).toBe(true)
  })

  it('resolves a traversal once and cancels pending navigation on permission loss', async () => {
    let guard!: ClarinHistoryGuard
    const unregister = vi.fn()
    window.__CLARIN_NAVIGATION_HISTORY__ = { register: next => { guard = next; return unregister } }
    const { result, rerender } = renderHook((active: boolean) => useDraftNavigation(active, 'draft'), { initialProps: true })
    let permission!: Promise<boolean>
    act(() => { permission = guard.requestLeave() })
    expect(result.current.confirming).toBe(true)
    expect(await guard.requestLeave()).toBe(false)
    act(() => result.current.leave())
    expect(await permission).toBe(true)
    act(() => { permission = guard.requestLeave() })
    rerender(false)
    expect(await permission).toBe(false)
    expect(unregister).toHaveBeenCalledOnce()
    expect(result.current.confirming).toBe(false)
  })
})
