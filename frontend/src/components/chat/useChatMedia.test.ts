import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import { clearChatMedia, mediaRequest, useChatMedia } from './useChatMedia'

vi.mock('@/lib/api',()=>({getTrustedSessionScope:()=>null,tryRefreshTokenOutcome:async()=> 'expired'}))
const account = '10000000-0000-4000-a000-000000000001'
const id = '10000000-0000-4000-a000-000000000002'
const src = '/api/media/file/'+account+'/uploads/qa.jpg'
const usePhoto = () => useChatMedia(src,'thumb',true,id).src

afterEach(() => {
  cleanup()
  clearChatMedia()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  completeAuthIdentityChange()
})

it('selects local playback for short clips and byte ranges for long or unknown clips',()=>{
  expect(mediaRequest(src,'video',id,300000)?.stream).toBe(false)
  expect(mediaRequest(src,'video',id,5000000)?.stream).toBe(true)
  expect(mediaRequest(src,'video',id)?.stream).toBe(true)
  expect(mediaRequest('blob:fixture','thumb',id)).toBeNull()
  expect(mediaRequest(src,'thumb','../bad')).toBeNull()
  expect(mediaRequest(src,'thumb',id)?.path).toBe('/api/chats/media/'+id+'?view=thumb')
})
it('shares concurrent requests, reuses a warm object and drops it on identity change', async()=>{
  const revoke = vi.fn()
  vi.stubGlobal('URL',{createObjectURL:()=> 'blob:qa',revokeObjectURL:revoke})
  const fetchMock=vi.fn(async()=>({status:200,ok:true,headers:new Headers({'X-Chat-Cache':'session'}),blob:async()=>new Blob(['qa'],{type:'image/jpeg'})}))
  vi.stubGlobal('fetch',fetchMock)
  const a=renderHook(usePhoto)
  const b=renderHook(usePhoto)
  await waitFor(()=>expect(a.result.current).toBe('blob:qa'))
  expect(b.result.current).toBe('blob:qa')
  a.unmount()
  b.unmount()
  await Promise.resolve()
  const c=renderHook(usePhoto)
  expect(c.result.current).toBe('blob:qa')
  act(()=>clearChatMedia('other-chat'))
  expect(revoke).not.toHaveBeenCalled()
  expect(c.result.current).toBe('blob:qa')
  expect(fetchMock).toHaveBeenCalledTimes(1)
  act(()=>{beginAuthIdentityChange()})
  expect(c.result.current).toBeUndefined()
  expect(revoke).toHaveBeenCalledWith('blob:qa')
})
it('discards an in-flight download during account change', async()=>{
  let signal:AbortSignal | undefined
  vi.stubGlobal('fetch',(_path:string,opts:RequestInit)=>{signal=opts.signal!;return new Promise(()=>{})})
  const a=renderHook(usePhoto)
  act(()=>{beginAuthIdentityChange()})
  expect(signal?.aborted).toBe(true)
  expect(a.result.current).toBeUndefined()
})
