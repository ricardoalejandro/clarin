import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Chat } from '@/types/chat'
import { matchLoadedChats, remoteChatQuery, useChatListSearch } from './useChatListSearch'
import { chatReactionRange } from './chatReactionRange'

describe('inbox-only search timing', () => {
  beforeEach(() => { vi.useFakeTimers() })
  afterEach(() => { cleanup(); vi.useRealTimers() })
  const tick = (ms: number) => act(() => { vi.advanceTimersByTime(ms) })

  it('settles the last query locally and remotely at exactly 500 ms', () => {
    const cancel = vi.fn()
    const { result } = renderHook(() => useChatListSearch(cancel))
    act(() => result.current.change('an'))
    tick(499)
    expect(result.current.preview).toBe('')
    expect(result.current.pending).toBe(true)
    tick(1)
    expect(result.current.preview).toBe('an')
    expect(result.current.remote).toEqual({ query: 'an', revision: 1 })
    act(() => result.current.change('ana'))
    expect(cancel).toHaveBeenCalledOnce()
    tick(200)
    act(() => result.current.change(' ana p '))
    tick(499)
    expect(result.current.preview).toBe('an')
    expect(result.current.remote.revision).toBe(1)
    tick(1)
    expect(result.current.remote).toEqual({ query: 'ana p', revision: 2 })
    expect(result.current.pending).toBe(false)
  })

  it('keeps single characters local, flushes Enter once and cancels pending work on clear', () => {
    const { result } = renderHook(() => useChatListSearch(vi.fn()))
    act(() => result.current.change('  a '))
    tick(900)
    expect(result.current.preview).toBe('a')
    expect(result.current.remote.revision).toBe(0)
    expect(remoteChatQuery(' 🧭 ')).toBe('')
    act(() => result.current.change('an'))
    act(() => result.current.submit())
    expect(result.current.remote.query).toBe('an')
    act(() => result.current.submit())
    tick(50)
    act(() => result.current.change('ana'))
    act(() => result.current.submit())
    expect(result.current.remote).toEqual({ query: 'ana', revision: 2 })
    act(() => result.current.change('anas'))
    tick(300)
    act(() => result.current.change(''))
    expect(result.current.preview).toBe('')
    expect(result.current.pending).toBe(false)
    tick(1500)
    expect(result.current.remote).toEqual({ query: '', revision: 3 })
  })

  it('can issue an identical query again after an intervening change aborts it', () => {
    const { result } = renderHook(() => useChatListSearch(vi.fn()))
    act(() => result.current.change('mi'))
    tick(500)
    act(() => result.current.change('mil'))
    act(() => result.current.change('mi'))
    tick(500)
    expect(result.current.remote).toEqual({ query: 'mi', revision: 2 })
  })

  it('matches visible identities and phone numbers without exposing WhatsApp technical identifiers', () => {
    const direct = { id: 'd', jid: '519246@s.whatsapp.net', contact_name: 'Inés', contact_custom_name: 'Mi contacto' } as Chat
    const lid = { id: 'l', jid: '87654@lid', contact_phone: '87654', identity_pending: true } as Chat
    const group = { id: 'g', jid: '87654@g.us', group: { subject: 'Grupo local' } } as Chat
    const rows = [direct, lid, group]
    expect(matchLoadedChats(rows, 'INÉS')).toEqual([direct])
    expect(matchLoadedChats(rows, 'ines +51 92')).toEqual([direct])
    expect(matchLoadedChats(rows, 'In-eś')).toEqual([])
    expect(matchLoadedChats(rows, 'IN.ES')).toEqual([direct])
    expect(matchLoadedChats(rows, '%%')).toEqual([])
    expect(matchLoadedChats(rows, '9246')).toEqual([direct])
    expect(matchLoadedChats(rows, 'grupo')).toEqual([group])
    expect(matchLoadedChats(rows, '87654')).toEqual([])
  })
})

describe('reaction calendar', () => {
  it('starts Hoy at local midnight and uses the same calendar for both range boundaries', () => {
    const noon = new Date(2026, 9, 10, 12).getTime()
    const today = chatReactionRange('1d', noon, '', '')
    expect(today.since).toEqual(new Date(2026, 9, 10))
    expect(chatReactionRange('custom', noon, '2026-10-10', '2026-10-11')).toEqual({
      since: new Date(2026, 9, 10), until: new Date(2026, 9, 11, 23, 59, 59, 999),
    })
    expect(chatReactionRange('any', noon, '', '')).toEqual({})
  })
})
