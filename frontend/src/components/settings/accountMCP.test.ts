import { afterEach, describe, expect, it, vi } from 'vitest'
import { connectionAccess, connectionFilePolicy, connectionSender, editedClientPayload, filePolicyPayload, mcpRequest, newClientPayload, senderPayload, type Access, type Connection } from './accountMCP'

vi.mock('@/lib/authScope', () => ({ getAuthScope: () => 'session', isAuthIdentityChanging: () => false }))
afterEach(() => vi.unstubAllGlobals())

describe('account-scoped MCP', () => {
  const redirect = 'https://chatgpt.com/connector/oauth/qa'
  const first = { id:'device-1', epoch_id:'epoch-1', name:'Ventas', phone:'+12025550101' }
  const second = { id:'device-2', epoch_id:'epoch-2', name:'Ventas', phone:'+12025550102' }
  const senders = [first, second]
  const read = (epoch = ''): Access => ({profile: 'read', epoch})
  const send = (epoch = ''): Access => ({profile: 'read_send', epoch})
  const policy = connectionFilePolicy()
  const defaultFiles = {file_download_mode: 'restricted', file_origins: null}
  it('selects or clears a line for period reads without granting sends', () => {
    expect(newClientPayload(' QA ', redirect, read(), [], policy)).toEqual({name:'QA', oauth_redirect_uri:redirect, allow_send:false, send_only:false, ...defaultFiles})
    expect(senderPayload(read(first.epoch_id), senders)).toEqual({allow_send:false,send_only:false,line_device_id:first.id,line_epoch_id:first.epoch_id})
    expect(senderPayload(read(), senders)).toEqual({allow_send:false,send_only:false})
    expect(senderPayload(read('stale'), senders)).toBeNull()
    const connection: Connection = {id:'read', name:'QA', status:'active', oauth_redirect_uri:redirect, allow_send:false, line_device_id:first.id, line_epoch_id:first.epoch_id}
    expect(connectionSender(connection, senders)).toEqual(first)
    expect(connectionSender(connection, [{...first,epoch_id:'new'}])).toBeUndefined()
  })
  it('selects the exact connected device and epoch, including same-name lines', () => {
    expect(newClientPayload('QA', redirect, send(second.epoch_id), senders, policy)).toEqual({
      name:'QA', oauth_redirect_uri:redirect, allow_send:true, send_only:false, sender_device_id:second.id, sender_epoch_id:second.epoch_id, ...defaultFiles,
    })
    expect(senderPayload(send(), senders)).toBeNull()
    expect(senderPayload(send(first.epoch_id), [second])).toBeNull()
    expect(senderPayload(send(first.epoch_id), [{...first,epoch_id:'relinked'}])).toBeNull()
    const connection: Connection = {id:'client', name:'QA', status:'active', oauth_redirect_uri:redirect, allow_send:true, sender_device_id:first.id, sender_epoch_id:first.epoch_id}
    expect(connectionSender(connection, senders)).toEqual(first)
    expect(connectionSender(connection, [{...first,epoch_id:'relinked'}])).toBeUndefined()
    expect(connectionSender(connection, [{...first,id:'other'}])).toBeUndefined()
  })
  it.each(['', 'https://other.example/connector/oauth/qa', redirect + '?q=1', redirect + '#fragment', redirect + '/nested', redirect + '%2F', redirect + '.', 'https://chatgpt.com/connector/oauth/', 'https://chatgpt.com:443/connector/oauth/qa', 'https://name@chatgpt.com/connector/oauth/qa'])('rejects invalid callbacks: %s', value => {
    expect(newClientPayload('QA', value, read(), [], policy)).toBeNull()
  })
  it('submits through the current cookie session and refuses stale account scopes', async () => {
    const fetcher = vi.fn(async (_path: string, _options?: RequestInit) => ({ ok:true, json:async () => ({success:true}) }))
    vi.stubGlobal('fetch', fetcher)
    const payload = senderPayload(send(second.epoch_id), senders)!
    await mcpRequest('/api/settings/mcp/clients/client', 'session', new AbortController().signal, 'PATCH', payload)
    expect(fetcher.mock.calls[0][1]).toMatchObject({method:'PATCH', cache:'no-store', credentials:'same-origin', body:JSON.stringify(payload), headers:{'X-Requested-With':'Clarin-MCP'}})
    await expect(mcpRequest('/api/settings/mcp/clients', 'old', new AbortController().signal)).rejects.toThrow('sesión')
    expect(fetcher).toHaveBeenCalledTimes(1)
  })
  it('displays the server rejection when the selected sender changes before saving', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => ({ok:false,status:409,json:async () => ({error:'La línea seleccionada cambió.'})})))
    await expect(mcpRequest('/api/settings/mcp/clients/client', 'session', new AbortController().signal, 'PATCH', {})).rejects.toThrow('La línea seleccionada cambió.')
  })
  it('sets the limited send profile without granting history and keeps it on file-only edits', () => {
    const access: Access = {profile:'send_only', epoch:second.epoch_id}
    expect(senderPayload(access, senders)).toEqual({allow_send:true,send_only:true,sender_device_id:second.id,sender_epoch_id:second.epoch_id})
    const original: Connection = {id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:true,send_only:true,sender_epoch_id:second.epoch_id}
    expect(connectionAccess(original)).toEqual(access)
    expect(editedClientPayload(original, access, [], {...policy,mode:'trusted'})).toEqual({file_download_mode:'trusted'})
    expect(editedClientPayload(original, access, [], policy)).toBeNull()
    expect(editedClientPayload(original, send(second.epoch_id), senders, policy)).toEqual({allow_send:true,send_only:false,sender_device_id:second.id,sender_epoch_id:second.epoch_id})
  })
  it('distinguishes inherited origins, an explicit empty list and an exact allowlist', () => {
    expect(filePolicyPayload(policy)).toEqual(defaultFiles)
    expect(filePolicyPayload({...policy,source:'blocked'})).toEqual({...defaultFiles,file_origins:[]})
    expect(filePolicyPayload({...policy,source:'custom',domains:' CDN.Example.com \nhttps://cdn.example.com/\nfiles.example.com'})).toEqual({...defaultFiles,file_origins:['https://cdn.example.com','https://files.example.com']})
    const original: Connection = {id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:false,file_download_mode:'trusted',file_origins:['https://files.example.com']}
    const draft = connectionFilePolicy(original)
    expect(editedClientPayload(original,read(),[],{...draft,mode:'restricted'})).toEqual({file_download_mode:'restricted'})
    expect(editedClientPayload(original,read(),[],{...draft,source:'inherit'})).toEqual({file_origins:null})
  })
  it.each(['','https://*.example.com','https://cdn.example.com:443','https://user@cdn.example.com','https://cdn.example.com/?signed=abc','https://cdn.example.com/file','http://cdn.example.com','localhost','https://127.0.0.1','-wrong.example.com','https://cdn.example.com#fragment', Array.from({length:33},(_,i) => 'host' + i + '.example.com').join('\n')])('rejects invalid custom file origins', domains => {
    expect(filePolicyPayload({...policy,source:'custom',domains})).toBeNull()
  })
})
