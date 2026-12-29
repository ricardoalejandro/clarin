import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  connectionAccess, connectionEventSettings, connectionEventStatus, connectionFilePolicy, connectionScopes, accessProfile, eventPhones, eventDraftPhones, usesSharedDot, connectionSender,
  dotLabel, editedClientPayload, eventDeliveryErrorLabel, eventSettingsPayload, eventSettingsProblem, filePolicyPayload,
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
  const defaultEvents = {events_enabled:false,events_authorized_phones:[]}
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
    const events = {enabled:true,phones:['+12025550199']}
    expect(connectionEventSettings()).toEqual({enabled:false,phones:[],groupMentions:false})
    expect(eventSettingsPayload(connectionEventSettings(), read(), [])).toEqual(defaultEvents)
    expect(eventSettingsPayload(events, read(first.epoch_id), senders)).toBeNull()
    expect(eventSettingsPayload(events, send('stale'), senders)).toBeNull()
    expect(eventSettingsPayload(events, send(first.epoch_id), [])).toBeNull()
    expect(eventSettingsProblem(events, send(first.epoch_id), [])).toContain('verificada')
    expect(newClientPayload('QA',redirect,{profile:'send_only',epoch:first.epoch_id},senders,policy,events)).toMatchObject({
      allow_send:true,send_only:true,events_enabled:true,events_authorized_phones:['+12025550199'],
    })
  })
  it('normalizes only international numbers and rejects the assistant line as its own authorized sender', () => {
    expect(normalizedEventPhone(' +1 (202) 555-0199 ')).toBe('+12025550199')
    expect(eventSettingsPayload({enabled:true,phones:[' +1 (202) 555-0199 ']},send(first.epoch_id),senders)).toEqual({events_enabled:true,events_authorized_phones:['+12025550199']})
    expect(eventSettingsPayload({enabled:true,phones:[first.phone]},send(first.epoch_id),senders)).toBeNull()
    expect(eventSettingsPayload({enabled:true,phones:[first.phone]},send(first.epoch_id),[{...first,phone:first.phone.slice(1)}])).toBeNull()
  })
  it.each(['','12025550199','+02025550199','+123456','+1234567890123456','+12025550199, +12025550198','+12025550199x2','+12025550199@lid','https://example.com'])('rejects unauthorized sender input: %s', phone => {
    expect(normalizedEventPhone(phone)).toBeNull()
    expect(eventSettingsPayload({enabled:true,phones:[phone]},send(first.epoch_id),senders)).toBeNull()
  })
  it('edits event settings without changing sending or file access and can disable reception while disconnected', () => {
    const access: Access = {profile:'send_only',epoch:first.epoch_id}
    const original: Connection = {
      id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:true,send_only:true,
      sender_device_id:first.id,sender_epoch_id:first.epoch_id,events_enabled:false,
    }
    const enabled = {enabled:true,phones:['+1 (202) 555-0199']}
    expect(editedClientPayload(original,access,senders,policy,enabled)).toEqual({events_enabled:true,events_authorized_phones:['+12025550199']})
    const active: Connection = {...original,events_enabled:true,events_authorized_phone:'+12025550199'}
    expect(editedClientPayload(active,access,[],policy,{enabled:false,phones:['+12025550199']})).toEqual({events_enabled:false})
    expect(editedClientPayload(active,access,[],{...policy,mode:'trusted'})).toEqual({file_download_mode:'trusted'})
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phones:['+1 (202) 555-0199']})).toBeNull()
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phones:['+12025550198']})).toEqual({events_authorized_phones:['+12025550198']})
    expect(editedClientPayload(active,access,senders,policy,{enabled:true,phones:['invalid']})).toBeNull()
    expect(editedClientPayload(active,read(first.epoch_id),senders,policy,{enabled:false,phones:['+12025550199']})).toEqual({allow_send:false,send_only:false,line_device_id:first.id,line_epoch_id:first.epoch_id,events_enabled:false})
  })
  it('handles up to twenty distinct numbers and rejects the whole batch on a bad entry', () => {
    const phones = Array.from({ length: 20 }, (_, i) => '+120255501' + (10 + i))
    const lists = { enabled: true, phones: phones.slice(0, 17), pending: '+1 (202) 555-0127, +12025550128\n+12025550129' }
    const access = send(first.epoch_id)
    expect(senderPayload({ profile: 'none', epoch: first.epoch_id }, senders)).toBeNull()
    expect(eventDraftPhones(lists)).toEqual(phones)
    expect(newClientPayload('QA', redirect, access, senders, policy, lists)).toMatchObject({
      events_enabled: true, events_authorized_phones: phones, send_only: true, allow_send: true,
    })
    expect(eventSettingsProblem({ enabled: true, phones, pending: second.phone }, access, senders)).toContain('20')
    for (const pending of ['+1 (202) 555-0110', 'invalid', first.phone]) {
      expect(newClientPayload('QA', redirect, access, senders, policy, { ...lists, pending })).toBeNull()
    }
  })
  it('preserves legacy settings, treats equal phone sets as no change and checks revision on update', () => {
    const c: Connection = { id: 'c', name: 'QA', status: 'active', oauth_redirect_uri: redirect,
      allow_send: true, send_only: true, sender_epoch_id: first.epoch_id,
      events_authorized_phone: second.phone, events_enabled: true, events_revision: 6 }
    const access = connectionAccess(c)
    expect(eventPhones(c)).toEqual([second.phone])
    expect(eventPhones({ ...c, events_authorized_phones: [] })).toEqual([])
    const multi = { ...c, events_authorized_phones: [second.phone, '+12025550199'] }
    const reorder = { enabled: true, phones: ['+1 (202) 555-0199', second.phone] }
    expect(editedClientPayload(multi, access, senders, policy, reorder)).toBeNull()
    expect(editedClientPayload(multi, access, senders, policy, connectionEventSettings(c))).toEqual({
      events_revision: 6, events_authorized_phones: [second.phone],
    })
    expect(editedClientPayload(multi, access, senders, policy, { ...reorder, pending: second.phone })).toBeNull()
    expect(editedClientPayload(c, access, senders, policy, reorder)).toEqual({
      events_revision: 6, events_authorized_phones: multi.events_authorized_phones,
    })
  })
  it('restricts replies with group mentions even if there is only one number, preserving disabled settings', () => {
    const c: Connection = { id: 'c', name: 'QA', status: 'active', oauth_redirect_uri: redirect,
      allow_send: true, send_only: false, sender_epoch_id: first.epoch_id, events_enabled: true,
      events_authorized_phones: [second.phone], events_revision: 2 }
    const draft = connectionEventSettings(c)
    const mentions = { ...draft, groupMentions: true }
    expect(usesSharedDot(draft)).toBe(false)
    expect(usesSharedDot(mentions)).toBe(true)
    expect(usesSharedDot({ ...mentions, enabled: false })).toBe(false)
    expect(editedClientPayload(c, connectionAccess(c), senders, policy, mentions)).toEqual({
      events_revision: 2, events_group_mentions: true, allow_send: true, send_only: true,
      sender_device_id: first.id, sender_epoch_id: first.epoch_id,
    })
    const active = { ...c, send_only: true, events_group_mentions: true }
    expect(editedClientPayload(active, connectionAccess(active), senders, policy, draft)).toEqual({
      events_revision: 2, events_group_mentions: false,
    })
    expect(editedClientPayload(active, connectionAccess(active), [], policy, { ...mentions, enabled: false })).toEqual({
      events_revision: 2, events_enabled: false,
    })
  })
  it('binds names to phones through normalization and sorting, without promoting existing sessions', () => {
    const original: Connection = {
      id: 'dot', name: 'Demo', oauth_redirect_uri: redirect, status: 'active', allow_send: true,
      events_enabled: true, sender_epoch_id: first.epoch_id, events_authorized_phone: second.phone,
      events_revision: 7, notice_revision: 3, notice_members_revision: 10,
    }
    const draft = { ...connectionEventSettings(original), notice_proactive: true, names: ['  Eva  '], consent: true }
    expect(usesSharedDot(draft)).toBe(true)
    expect(connectionScopes(original)).toBe('mcp:read mcp:send mcp:events')
    const update = editedClientPayload(original, connectionAccess(original), senders, policy, draft)
    expect(update).toEqual({
      send_only: true, allow_send: true, sender_device_id: first.id, sender_epoch_id: first.epoch_id,
      notice_members: [{ phone: second.phone, name: 'Eva' }], notice_proactive: true, notice_delegated: false,
      notice_team: false, notice_consent: true, notice_revision: 3, notice_members_revision: 10, events_revision: 7,
    })
    const withNotices = { ...original, ...update }
    expect(connectionScopes(withNotices)).toBe('mcp:send mcp:events mcp:send:authorized_outbound')
    expect(editedClientPayload(withNotices, connectionAccess(withNotices), senders, policy)).toBeNull()
    const team = { ...draft, phones: ['+12025550199'], names: ['Ana'], pending: '+1 (202) 555-0102', pendingName: 'Eva' }
    expect(newClientPayload('Equipo', redirect, send(first.epoch_id), senders, policy, team)).toMatchObject({
      send_only: true, notice_members: [{ phone: second.phone, name: 'Eva' }, { phone: '+12025550199', name: 'Ana' }],
      events_authorized_phones: [second.phone, '+12025550199'],
    })
    expect(editedClientPayload(withNotices, connectionAccess(withNotices), [], policy, { ...draft, enabled: false })).toMatchObject({
      events_enabled: false, notice_proactive: false, notice_members: [], notice_revision: 3, notice_members_revision: 10,
    })
  })
  it('matches saved emails by phone and sends explicit clearing only for removed addresses', () => {
    const original: Connection = {
      id: 'dot', name: 'Prueba', oauth_redirect_uri: redirect, status: 'active', allow_send: true, send_only: true,
      events_enabled: true, sender_epoch_id: first.epoch_id, events_authorized_phones: [second.phone, '+12025550199'],
      notice_members: [{ name: 'Ana', phone: '+12025550199', email: 'ana@example.org' }, { name: 'Eva', phone: second.phone }],
      events_revision: 7, notice_revision: 3, notice_members_revision: 10,
    }
    const draft = connectionEventSettings(original)
    expect(draft.emails).toEqual(['', 'ana@example.org'])
    const edit = (emails: string[]) => editedClientPayload(original, connectionAccess(original), senders, policy, { ...draft, emails })
    expect(edit(['', 'ana@example.org'])).toBeNull()
    for (const email of ['ana@', 'ana..ruiz@example.org', 'a\u202e@example.org', 'a@exam\nple.org', 'a@[127.0.0.1]', 'á'.repeat(128) + '@x.org']) {
      expect(edit(['', email])).toBeNull()
    }
    expect(edit(['', ''])).toMatchObject({
      notice_members: [{ phone: second.phone, name: 'Eva' }, { phone: '+12025550199', name: 'Ana', email: '' }],
      events_revision: 7, notice_revision: 3, notice_members_revision: 10,
    })
  })
  it('requires unique valid member names and consent for each private notice permission', () => {
    const access = send(first.epoch_id)
    for (const key of ['notice_proactive', 'notice_delegated', 'notice_team']) {
      const settings = { enabled: true, phones: [second.phone, '+12025550199'], [key]: true, consent: true }
      for (const names of [['Ana'], ['ANA', 'Ána'], ['Ana', '123'], ['Ana', 'X'.repeat(61)], ['Ana', 'Eva!']]) {
        expect(eventSettingsPayload({ ...settings, names }, access, senders)).toBeNull()
      }
      const names = ['Ana', 'Éva García']
      expect(eventSettingsPayload({ ...settings, names, consent: false }, access, senders)).toBeNull()
      expect(eventSettingsPayload({ ...settings, names }, access, senders)).toMatchObject({ [key]: true })
    }
  })
  it('projects reception states without exposing callback errors or changing a disabled connection', () => {
    const original: Connection = {id:'client',name:'QA',status:'active',oauth_redirect_uri:redirect,allow_send:true}
    expect(connectionEventStatus({...original,events_status:'active'})).toBe('disabled')
    expect(connectionEventStatus({...original,events_enabled:true})).toBe('pending')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'active'})).toBe('active')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'error'})).toBe('error')
    expect(connectionEventStatus({...original,events_enabled:true,events_status:'active',status:'blocked'})).toBe('error')
    const mismatch: Connection = {...original,events_enabled:true,events_status:'active',chatgpt_connected:true,
      events_check:{state:'session_mismatch',checked_at:'2026-12-17T18:00:00Z'}}
    expect(connectionEventStatus(mismatch)).toBe('pending')
    expect(dotLabel(mismatch)).toBe('Suscripción en otra sesión')
    expect(dotLabel({...mismatch,events_enabled:false})).toBe('Desactivado')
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
  expect(accessProfile(true,false)).toBe('read')
  expect(accessProfile(false,false)).toBe('none')
  expect(accessProfile(false,true)).toBe('send_only')
  expect(accessProfile(true,true)).toBe('read_send')
  expect(connectionScopes({...c,events_enabled:true})).toBe('mcp:read')
  expect(connectionScopes({...c,allow_send:true,send_only:true})).toBe('mcp:send')
  expect(connectionScopes({...c,allow_send:true,send_only:true,events_enabled:true})).toBe('mcp:send mcp:events')
  expect(connectionScopes({...c,allow_send:true,events_enabled:true})).toBe('mcp:read mcp:send mcp:events')
})

describe('contact permissions for a connection', () => {
  const connection: Connection = {
    id: 'id', name: 'QA', status: 'active', allow_send: false, oauth_redirect_uri: 'https://chatgpt.com/connector/oauth/qa',
    contact_revision: 6, contact_tools: ['update_contact', 'search_contacts'],
  }
  const draft = connectionAccess(connection)
  const policy = connectionFilePolicy()
  it('adds mcp:contacts only for compatible profiles with an explicit selection', () => {
    expect(connectionScopes(connection)).toBe('mcp:read mcp:contacts')
    expect(connectionScopes({ ...connection, allow_send: true })).toBe('mcp:read mcp:send mcp:contacts')
    expect(connectionScopes({ ...connection, allow_send: true, send_only: true })).toBe('mcp:send mcp:contacts')
    expect(connectionScopes({ ...connection, allow_send: true, events_enabled: true })).toBe('mcp:read mcp:send mcp:events')
    expect(connectionScopes({ ...connection, contact_tools: [] })).toBe('mcp:read')
  })
  it('creates and patches a dedicated profile without messaging defaults, even if senders exist', () => {
    const standalone = { ...connection, contacts_only: true, events_revision: 4 }
    const access = connectionAccess(standalone)
    expect(access).toEqual({ profile: 'contacts', epoch: '' })
    expect(connectionScopes(standalone)).toBe('mcp:contacts')
    expect(senderPayload(access, [])).toBeNull()
    expect(newClientPayload('QA', connection.oauth_redirect_uri, access, [], policy)).toBeNull()
    expect(newClientPayload('QA', connection.oauth_redirect_uri, access, [], policy, undefined, ['get_contact'])).toEqual({
      name: 'QA', oauth_redirect_uri: connection.oauth_redirect_uri, contacts_only: true, contact_tools: ['get_contact'],
    })
    expect(editedClientPayload(standalone, access, [], policy, undefined, ['get_contact'])).toEqual({ contact_revision: 6, contact_tools: ['get_contact'] })
    expect(editedClientPayload(standalone, access, [], policy, undefined, [])).toBeNull()
    expect(editedClientPayload(standalone, draft, [], policy)).toBeNull()
    expect(editedClientPayload(connection, access, [], policy)).toBeNull()
  })
  it('allows contacts for personal Dot only, with an explicit recipient and no notices or group access', () => {
    const personal = { ...connection, allow_send: true, send_only: true, events_enabled: true, events_authorized_phones: ['+12025550101'] }
    expect(connectionScopes(personal)).toBe('mcp:send mcp:events mcp:contacts')
    expect(connectionScopes({ ...personal, send_only: false })).toBe('mcp:read mcp:send mcp:events mcp:contacts')
    expect(connectionScopes({ ...personal, events_authorized_phones: [] })).toBe('mcp:send mcp:events')
    expect(connectionScopes({ ...personal, events_group_mentions: true })).toBe('mcp:send mcp:events')
    expect(connectionScopes({ ...personal, events_authorized_phones: ['+12025550101', '+12025550102'] })).toBe('mcp:send mcp:events')
    expect(connectionScopes({ ...personal, notice_proactive: true })).toBe('mcp:send mcp:events mcp:send:authorized_outbound')
  })
  it('preserves grants on unrelated edits and only sends an explicit, revision-checked diff', () => {
    expect(editedClientPayload(connection, draft, [], policy, undefined, ['search_contacts', 'update_contact'])).toBeNull()
    expect(editedClientPayload(connection, draft, [], { ...policy, mode: 'trusted' })).toEqual({ file_download_mode: 'trusted' })
    expect(editedClientPayload(connection, draft, [], policy, undefined, [])).toEqual({ contact_revision: 6, contact_tools: [] })
    expect(editedClientPayload({ ...connection, contact_revision: undefined }, draft, [], policy, undefined, [])).toBeNull()
    expect(editedClientPayload({ ...connection, contact_tools: ['future_contact_action'] }, draft, [], policy, undefined, [])).toBeNull()
  })
  it('supports independently consented contact grants without enabling chat read', () => {
    const sender = { id: 'd', epoch_id: 'e', name: 'QA', phone: '+12025550101' }
    const next = { profile: 'send_only', epoch: sender.epoch_id } as const
    expect(editedClientPayload(connection, next, [sender], policy, undefined, ['get_contact'])).toMatchObject({
      contact_tools: ['get_contact'], contact_revision: 6, send_only: true,
    })
    expect(newClientPayload('Test', connection.oauth_redirect_uri, next, [sender], policy, undefined, ['get_contact'])).toHaveProperty('contact_tools', ['get_contact'])
  })
})
