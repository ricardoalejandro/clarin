import { afterEach, describe, expect, it, vi } from 'vitest'
import { canApprove, canDecide, mcpRequest, newClientPayload, type Approval } from './accountMCP'

vi.mock('@/lib/authScope', () => ({ getAuthScope: () => 'session', isAuthIdentityChanging: () => false }))
afterEach(() => vi.unstubAllGlobals())

describe('account-scoped MCP', () => {
  const redirect = 'https://chatgpt.com/connector/oauth/qa'
  it('preserves the exact callback, sends no selectable account and starts read-only', () => {
    expect(newClientPayload(' QA ', redirect, false)).toEqual({name: 'QA', oauth_redirect_uri: redirect, allow_write: false})
    expect(newClientPayload('QA', redirect, true)?.allow_write).toBe(true)
  })
  it.each(['', 'https://other.example/connector/oauth/qa', redirect + '?q=1', redirect + '#fragment', redirect + '/nested', redirect + '%2F', redirect + '.', 'https://chatgpt.com/connector/oauth/', 'https://chatgpt.com:443/connector/oauth/qa', 'https://name@chatgpt.com/connector/oauth/qa'])('rejects an unregistered callback format: %s', value => {
    expect(newClientPayload('QA', value, true)).toBeNull()
  })
  const pending = { state: 'pending', expires_at: '2031-01-01T00:00:00Z' } as Approval
  it('requires pending state, a live deadline and a browser-only challenge', () => {
    const before = Date.parse(pending.expires_at) - 1
    expect(canDecide(pending, 'fixture', before)).toBe(true)
    expect(canDecide(pending, 'fixture', before + 1)).toBe(false)
    expect(canDecide(pending, '', before)).toBe(false)
    for (const state of ['sent', 'sending','uncertain','cancelled','failed','expired','unknown']) expect(canDecide({...pending, state}, 'fixture', before)).toBe(false)
  })
  it('prevents dispatch of an ambiguous destination or an unavailable quote, while retaining cancellation', () => {
    const before = Date.parse(pending.expires_at) - 1
    const exact = {...pending, account_id:'00000000-0000-4000-a000-000000000001', chat_id:'00000000-0000-4000-a000-000000000002', body:'  texto\n', kind:'direct'}
    expect(canApprove(exact,'fixture',before)).toBe(true)
    for (const patch of [{account_id:''},{chat_id:'ambiguous'},{kind:'unknown'},{body:' '},{reply_unavailable:true},{sender_unavailable:true}]) {
      const candidate = {...exact, ...patch}
      expect(canApprove(candidate,'fixture',before)).toBe(false)
      expect(canDecide(candidate,'fixture',before)).toBe(true)
    }
  })
  it('sends the immutable decision with a session cookie, CSRF header and no body override', async () => {
    const fetcher = vi.fn(async (_path: string, _options?: RequestInit) => ({ ok: true, json: async () => ({success:true}) }))
    vi.stubGlobal('fetch', fetcher)
    await mcpRequest('/api/mcp/chat-approvals/fixture/decision', 'session', new AbortController().signal, 'POST', {decision:'approve'}, 'test-challenge')
    expect(fetcher).toHaveBeenCalledTimes(1)
    expect(fetcher.mock.calls[0][1]).toMatchObject({method:'POST', cache:'no-store',credentials:'same-origin',body:'{"decision":"approve"}', headers:{'X-MCP-CSRF':'test-challenge','X-Requested-With':'Clarin-MCP'}})
    await expect(mcpRequest('/api/settings/mcp/clients', 'old', new AbortController().signal)).rejects.toThrow('sesión')
    expect(fetcher).toHaveBeenCalledTimes(1)
  })
})
