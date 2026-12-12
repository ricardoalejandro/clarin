import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  connectionAccess, connectionEventSettings, connectionEventStatus, connectionFilePolicy, connectionScopes, goalAccess, connectionSender,
  editedClientPayload, eventDeliveryErrorLabel, eventSettingsPayload, eventSettingsProblem, filePolicyPayload,
  mcpRequest, newClientPayload, normalizedEventPhone, senderPayload, type Access, type Connection,
} from './accountMCP'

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
  const defaultEvents = {events_enabled:false,events_authorized_phone:''}
  it('selects or clears a line for period reads without granting sends', () => {
    expect(newClientPayload(' QA ', redirect, read(), [], policy)).toEqual({name:'QA', oauth_redirect_uri:redirect, allow_send:false, send_only:false, ...defaultFiles, ...defaultEvents})
    expect(senderPayload(read(first.epoch_id), senders)).toEqual({allow_send:false,send_only:false,line_device_id:first.id,line_epoch_id:first.epoch_id})
    expect(senderPayload(read(), senders)).toEqual({allow_send:false,send_only:false})
    expect(senderPayload(read('stale'), senders)).toBeNull()
    const connection: Connection = {id:'read', name:'QA', status:'active', oauth_redirect_uri:redirect, allow_send:false, line_device_id:first.id, line_epoch_id:first.epoch_id}
    expect(connectionSender(connection, senders)).toEqual(first)
    expect(connectionSender(connection, [{...first,epoch_id:'new'}])).toBeUndefined()
  })
  it('selects the exact connected device and epoch, including same-name lines', () => {
    expect(newClientPayload('QA', redirect, send(second.epoch_id), senders, policy)).toEqual({
      name:'QA', oauth_redirect_uri:redirect, allow_send:true, send_only:false, sender_device_id:second.id, sender_epoch_id:second.epoch_id, ...defaultFiles, ...defaultEvents,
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
  it('keeps reception disabled until an explicit opt-in and requires a connected send line', () => {
    const events = {enabled:true,phone:'+12025550199'}
    expect(connectionEventSettings()).toEqual({enabled:false,phone:''})
    expect(eventSettingsPayload(connectionEventSettings(), read(), [])).toEqual(defaultEvents)
    expect(eventSettingsPayload(events, read(first.epoch_id), senders)).toBeNull()
    expect(eventSettingsPayload(events, send('stale'), senders)).toBeNull()
    expect(eventSettingsPayload(events, send(first.epoch_id), [])).toBeNull()
    expect(eventSettingsProblem(events, send(first.epoch_id), [])).toContain('verificada')
    expect(newClientPayload('QA',redirect,{profile:'send_only',epoch:first.epoch_id},senders,policy,events)).toMatchObject({
      allow_send:true,send_only:true,events_enabled:true,events_authorized_phone:'+12025550199',
    })
  })
  it('normalizes only international numbers and rejects the assistant line as its own authorized sender', () => {
    expect(normalizedEventPhone(' +1 (202) 555-0199 ')).toBe('+12025550199')
    expect(eventSettingsPayload({enabled:true,phone:' +1 (202) 555-0199 '},send(first.epoch_id),senders)).toEqual({events_enabled:true,events_authorized_phone:'+12025550199'})
    expect(eventSettingsPayload({enabled:true,phone:first.phone},send(first.epoch_id),senders)).toBeNull()
    expect(eventSettingsPayload({enabled:true,phone:first.phone},send(first.epoch_id),[{...first,phone:first.phone.slice(1)}])).toBeNull()
  })
  it.each(['','12025550199','+02025550199','+123456','+1234567890123456','+12025550199, +12025550198','+12025550199x2','+12025550199@lid','https://example.com'])('rejects unauthorized sender input: %s', phone => {
    expect(normalizedEventPhone(phone)).toBeNull()
    expect(eventSettingsPayload({enabled:true,phone},send(first.epoch_id),senders)).toBeNull()
  })
  it('edits event settings without changing sending or file access and can disable reception while disconnected', () => {
    const access: Access = {profile:'send_only',epoch:first.epoch_id}
    const original: Connection = {
      id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:true,send_only:true,
      sender_device_id:first.id,sender_epoch_id:first.epoch_id,events_enabled:false,
    }
    const enabled = {enabled:true,phone:'+1 (202) 555-0199'}
    expect(editedClientPayload(original,access,senders,policy,enabled)).toEqual({events_enabled:true,events_authorized_phone:'+12025550199'})
    const active: Connection = {...original,events_enabled:true,events_authorized_phone:'+12025550199'}
    expect(editedClientPayload(active,access,[],policy,{enabled:false,phone:'+12025550199'})).toEqual({events_enabled:false})
    expect(editedClientPayload(active,access,[],{...policy,mode:'trusted'})).toEqual({file_download_mode:'trusted'})
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phone:'+1 (202) 555-0199'})).toBeNull()
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phone:'+12025550198'})).toEqual({events_authorized_phone:'+12025550198'})
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phone:'invalid'})).toBeNull()
    expect(editedClientPayload(active,read(first.epoch_id),senders,policy,{enabled:false,phone:'+12025550199'})).toEqual({allow_send:false,send_only:false,line_device_id:first.id,line_epoch_id:first.epoch_id,events_enabled:false})
  })
  it('projects reception states without exposing callback errors or changing a disabled connection', () => {
    const original: Connection = {id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:true}
    expect(connectionEventStatus({...original,events_status:'active'})).toBe('disabled')
    expect(connectionEventStatus({...original,events_enabled:true})).toBe('pending')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'active'})).toBe('active')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'error'})).toBe('error')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'active',status:'blocked'})).toBe('error')
    expect(eventDeliveryErrorLabel('timeout')).toContain('tiempo')
    expect(eventDeliveryErrorLabel('challenge_failed')).toContain('verificar')
    expect(eventDeliveryErrorLabel('https://private.example/callback?secret=hidden')).not.toContain('hidden')
  })
  it.each(['','https://*.example.com','https://cdn.example.com:443','https://user@cdn.example.com','https://cdn.example.com/?signed=abc','https://cdn.example.com/file','http://cdn.example.com','localhost','https://127.0.0.1','-wrong.example.com','https://cdn.example.com#fragment', Array.from({length:33},(_,i) => 'host' + i + '.example.com').join('\n')])('rejects invalid custom file origins', domains => {
    expect(filePolicyPayload({...policy,source:'custom',domains})).toBeNull()
  })
})

it('requests only the scopes that match the saved profile and optional reception', () => {
  const c = { id:'a', name:'Test', status:'active', oauth_redirect_uri:'', allow_send:false }
  expect(goalAccess('read',true)).toBe('read')
  expect(goalAccess('dot',false)).toBe('send_only')
  expect(goalAccess('send',false)).toBe('send_only')
  expect(goalAccess('send',true)).toBe('read_send')
  expect(connectionScopes({...c,events_enabled:true})).toBe('mcp:read')
  expect(connectionScopes({...c,allow_send:true,send_only:true})).toBe('mcp:send')
  expect(connectionScopes({...c,allow_send:true,send_only:true,events_enabled:true})).toBe('mcp:send mcp:events')
  expect(connectionScopes({...c,allow_send:true,events_enabled:true})).toBe('mcp:read mcp:send mcp:events')
})
