import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { clearTyping, updateTyping, useChatTyping } from './chatTyping'

const row = { id:'chat',account_id:'a',device_id:'d',jid:'peer@s.whatsapp.net',name:'QA',last_message:'',last_message_at:'',unread_count:0 }
afterEach(() => {cleanup(); clearTyping(); vi.useRealTimers()})
describe('provider presence', () => {
  it('ignores availability and wrong account, device, peer, self or stale session across a burst', () => {
    const s = getAuthScope()
    const { result } = renderHook(() => useChatTyping(row))
    act(() => {
      for (let i=0; i<2000; i++) {
        const valid = { ...row, composing:true }
        updateTyping(s,'a','presence',{...valid, available:true})
        updateTyping(s,'a','typing',{...valid, account_id:'other'})
        updateTyping(s,'a','typing',{...valid, device_id:'elsewhere'})
        updateTyping(s,'a','typing',{...valid, jid:'another'})
        updateTyping(s,'a','typing',{...valid, is_from_me:true})
      }
    })
    expect(result.current).toBeUndefined()
    act(() => updateTyping(s,'a','typing',{...row,composing:true}))
    expect(result.current).toBe('composing')
    act(() => updateTyping(s,'a','new_message',{chat_jid:row.jid,message:row}))
    expect(result.current).toBeUndefined()
    act(() => completeAuthIdentityChange())
    act(() => updateTyping(s,'a','typing',{...row,composing:true}))
    expect(result.current).toBeUndefined()
  })
  it('keeps group writers independent, handles audio and expires after a lost pause', () => {
    vi.useFakeTimers()
    const group = {...row,jid:'qa@g.us'}
    const s=getAuthScope()
    const { result } = renderHook(() => useChatTyping(group))
    const signal=(sender:string,composing:boolean,media='text') => act(() => updateTyping(s,'a','typing',{...group,sender,composing,media}))
    signal('one',true)
    signal('two',true,'audio')
    expect(result.current).toBe('recording')
    signal('two',false)
    expect(result.current).toBe('composing')
    act(() => vi.advanceTimersByTime(12000))
    expect(result.current).toBeUndefined()
    signal('one',true)
    act(() => clearTyping('d'))
    expect(result.current).toBeUndefined()
  })
})
