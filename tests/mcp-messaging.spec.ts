import { expect, test, type Page } from '@playwright/test'

const base = 'http://127.0.0.1:3011'
const settings = base + '/dashboard/settings?tab=mcp'
const clientID = '00000000-0000-4000-a000-000000000001'
const accountID = '10000000-0000-4000-a000-000000000001'
const redirect = 'https://chatgpt.com/connector/oauth/fixture'
const first = {id:'30000000-0000-4000-a000-000000000001',epoch_id:'40000000-0000-4000-a000-000000000001',name:'Ventas',phone:'+12025550101'}
const second = {id:'30000000-0000-4000-a000-000000000002',epoch_id:'40000000-0000-4000-a000-000000000002',name:'Ventas',phone:'+12025550102'}
type Connection = {
  chatgpt_connected?:boolean;events_check?:{state:string;checked_at:string;last_delivered_at?:string}
  id:string;name:string;status:string;oauth_redirect_uri:string;allow_send:boolean;send_only?:boolean
  sender_device_id?:string;sender_epoch_id?:string;sender_phone?:string;line_device_id?:string;line_epoch_id?:string;line_phone?:string
  events_enabled?:boolean;events_authorized_phone?:string;events_authorized_phones?:string[];events_status?:string;events_last_error?:string
  events_group_mentions?:boolean;events_revision?:number
  notice_revision?:number; notice_members_revision?:number
}
async function setup(page: Page, admin = true, globalAdmin = false) {
  const fixture = {
    senders:[first, second], linked:false, client:null as Connection | null, changes:[] as {method:string;body:Record<string, unknown> | null}[],
  }
  // Supply every API response locally, including authenticated settings data.
  await page.context().route('**/*', route => new URL(route.request().url()).origin === base ? route.fallback() : route.abort('blockedbyclient'))
  await page.routeWebSocket(url => !(url.origin === 'ws://127.0.0.1:3011' && url.pathname === '/_next/hmr'), socket => socket.close())
  await page.context().addCookies([{name:'refresh-token',value:'synthetic-session-marker',url:base,httpOnly:true,sameSite:'Lax'}])
  await page.addInitScript(() => {
    localStorage.setItem('token','cookie-session')
    localStorage.setItem('clarin:auth_refreshed_at',String(Date.now()))
    localStorage.setItem('clarin:last_activity_at',String(Date.now()))
  })
  await page.route('**/api/**', async route => {
    const req = route.request(), url = new URL(req.url())
    if (url.origin !== base) return route.abort('blockedbyclient')
    const path = url.pathname, method = req.method()
    const ok = (data: object = {}) => route.fulfill({json:{success:true,...data}})
    if (path === '/api/me') return ok({user:{id:'qa-user',username:'qa',account_id:accountID,account_name:'Cuenta QA',is_admin:admin || globalAdmin,is_super_admin:globalAdmin,role:admin ? 'admin' : 'agent',permissions:admin ? ['*'] : ['chats']}})
    if (path === '/api/settings/mcp/senders') return ok({senders:fixture.senders})
    if (path === '/api/settings/mcp/sessions') return ok({sessions:fixture.linked
      ? [{id:'qa-session',client_id:clientID,client_name:fixture.client?.name,status:'active',last_seen_at:'2026-01-01T00:00:00Z'}] : []})
    if (path === '/api/settings/mcp/audit') return ok({events:[]})
    if (path === '/api/settings/mcp/clients' && method === 'GET') return ok({clients:fixture.client ? [fixture.client] : []})
    if (path === '/api/settings/mcp/clients' || path === '/api/settings/mcp/clients/' + clientID) {
      expect(req.headers()['x-requested-with']).toBe('Clarin-MCP')
      const body = req.postData() ? req.postDataJSON() : null
      fixture.changes.push({method, body})
      if (method === 'DELETE') fixture.client = null
      else {
        const next = {...fixture.client, ...body, id:clientID, status:'active'} as Connection
        if (method === 'POST' || ['allow_send','sender_device_id','sender_epoch_id','line_device_id','line_epoch_id'].some(key => Object.hasOwn(body,key))) {
          const line = fixture.senders.find(s => s.id === (body.line_device_id ?? body.sender_device_id) && s.epoch_id === (body.line_epoch_id ?? body.sender_epoch_id))
          const sender = next.allow_send ? line : undefined
          Object.assign(next,{sender_device_id:sender?.id,sender_epoch_id:sender?.epoch_id,sender_phone:sender?.phone,
            line_device_id:line?.id,line_epoch_id:line?.epoch_id,line_phone:line?.phone})
        }
        if (['events_enabled','events_authorized_phones','events_group_mentions'].some(key => Object.hasOwn(body,key))) {
          next.events_status = next.events_enabled ? 'pending' : 'disabled'
          if (next.events_revision != null) next.events_revision++
        }
        if (method === 'POST' && body.notice_members) {
          Object.assign(next, {events_revision:2, notice_revision:3, notice_members_revision:4})
        }
        fixture.client = next
      }
      return ok({client:fixture.client})
    }
    return ok()
  })
  return fixture
}
const directPayload = (s: typeof first) => ({allow_send:true,send_only:false,sender_device_id:s.id,sender_epoch_id:s.epoch_id})
const readPayload = (s: typeof first) => ({allow_send:false,send_only:false,line_device_id:s.id,line_epoch_id:s.epoch_id})
const creationDefaults = {file_download_mode:'restricted',file_origins:null,events_enabled:false,events_authorized_phones:[]}
const openSettings = (page: Page) => page.goto(settings, {waitUntil:'domcontentloaded'})
async function startCreation(page: Page, goal = 'Gestionar WhatsApp desde ChatGPT') {
  await openSettings(page)
  await expect(page.getByRole('radio')).toHaveCount(3)
  await page.getByRole('radio', {name:goal}).check()
  await page.getByRole('button',{name:'Continuar'}).click()
}
async function finishCreation(page: Page) {
  await page.getByRole('button',{name:'Continuar'}).click()
  await page.getByLabel('Nombre de la conexión').fill('ChatGPT QA')
  await page.getByLabel('URL de retorno de ChatGPT').fill(redirect)
  await page.getByRole('button',{name:'Crear conexión'}).click()
  await expect(page.getByRole('button',{name:'Copiar ID de cliente'})).toBeVisible()
}

test('creates a read-only connection without choosing a line and revokes it explicitly', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page)
  await expect(page.getByLabel('Enviar desde')).toHaveCount(0)
  await expect(page.getByRole('checkbox',{name:'Activar Dot en WhatsApp'})).toHaveCount(0)
  await finishCreation(page)
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  await expect(entry.getByRole('button',{name:'Revocar',exact:true})).toHaveCount(0)
  await entry.getByRole('button',{name:'Más opciones'}).click()
  await entry.getByRole('button',{name:'Revocar',exact:true}).click()
  expect(fixture.changes).toEqual([{method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,allow_send:false,send_only:false,...creationDefaults}}])
  await entry.getByRole('button',{name:'Confirmar revocación'}).click()
  await expect(page.getByRole('radio',{name:'Gestionar WhatsApp desde ChatGPT'})).toBeChecked()
  await expect(entry).toHaveCount(0)
  expect(fixture.changes[1]).toEqual({method:'DELETE',body:null})
})

test('requires a connected line, allows changing it and reverting to read-only', async ({page}) => {
  await page.setViewportSize({width:390,height:844})
  const fixture = await setup(page)
  await startCreation(page)
  await expect(page.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  await expect(page.getByRole('checkbox',{name:'Enviar mensajes'})).not.toBeChecked()
  await page.getByRole('checkbox',{name:'Enviar mensajes'}).check()
  await expect(page.getByRole('button',{name:'Continuar'})).toBeDisabled()
  await page.getByLabel('Enviar desde').selectOption({label:'Ventas · ' + first.phone})
  await expect(page.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  await finishCreation(page)
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText(first.phone,{exact:true})).toBeVisible()
  expect(fixture.changes[0]).toEqual({method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,...directPayload(first),...creationDefaults}})
  await entry.getByRole('button',{name:'Editar'}).click()
  const edit = page.getByRole('form',{name:'Editar ChatGPT QA'})
  await expect(edit.getByLabel('Enviar desde')).toHaveValue(first.epoch_id)
  await edit.getByLabel('Enviar desde').selectOption({label:'Ventas · ' + second.phone})
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(second.phone,{exact:true})).toBeVisible()
  expect(fixture.changes[1]).toEqual({method:'PATCH',body:directPayload(second)})
  await entry.getByRole('button',{name:'Editar'}).click()
  await edit.getByRole('checkbox',{name:'Enviar mensajes'}).uncheck()
  await expect(edit.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  expect(fixture.changes[2]).toEqual({method:'PATCH',body:readPayload(second)})
})

test('creates, changes and clears a period line while remaining read-only', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page)
  const label = 'Línea para consultar por período'
  await page.getByLabel(label).selectOption(first.epoch_id)
  await finishCreation(page)
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText(first.phone,{exact:true})).toBeVisible()
  const edit = entry.getByRole('form',{name:'Editar ChatGPT QA'})
  await entry.getByRole('button',{name:'Editar'}).click()
  await expect(edit.getByLabel(label)).toHaveValue(first.epoch_id)
  await edit.getByLabel(label).selectOption(second.epoch_id)
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(second.phone,{exact:true})).toBeVisible()
  await entry.getByRole('button',{name:'Editar'}).click()
  await edit.getByLabel(label).selectOption('')
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(second.phone,{exact:true})).toHaveCount(0)
  expect(fixture.changes).toEqual([
    {method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,...readPayload(first),...creationDefaults}},
    {method:'PATCH',body:readPayload(second)},
    {method:'PATCH',body:{allow_send:false,send_only:false}},
  ])
})

test('requires explicit reselection after relinking the same device', async ({page}) => {
  const fixture = await setup(page)
  fixture.client = {id:clientID,name:'ChatGPT QA',status:'active',oauth_redirect_uri:redirect,...directPayload(first),sender_phone:first.phone}
  fixture.senders = []
  await openSettings(page)
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText(/Línea desconectada o revinculada/)).toBeVisible()
  await entry.getByRole('button',{name:'Editar'}).click()
  const edit = page.getByRole('form',{name:'Editar ChatGPT QA'})
  await expect(edit.getByText('Conecta una línea de WhatsApp Web y pulsa Actualizar.')).toBeVisible()
  await expect(edit.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  fixture.senders = [{...first,epoch_id:second.epoch_id}]
  await page.getByRole('button',{name:'Actualizar',exact:true}).click()
  await expect(edit.getByLabel('Enviar desde').locator('option')).toHaveCount(3)
  await expect(edit.getByLabel('Enviar desde')).toHaveValue(first.epoch_id)
  await edit.getByLabel('Enviar desde').selectOption(second.epoch_id)
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(/Línea desconectada o revinculada/)).toHaveCount(0)
  expect(fixture.changes).toEqual([{method:'PATCH',body:{allow_send:true,send_only:false,sender_device_id:first.id,sender_epoch_id:second.epoch_id}}])
})

test('a global administrator with only agent membership cannot manage connections for this account', async ({page}) => {
  await setup(page, false, true)
  await openSettings(page)
  await expect(page.getByRole('alert').filter({hasText:'Necesitas administrar esta cuenta'})).toBeVisible()
  await expect(page.getByRole('button',{name:'Crear conexión'})).toHaveCount(0)
})

test('unavailable sender inventory still permits removing sending permission', async ({page}) => {
  const fixture = await setup(page)
  fixture.client = {id:clientID,name:'ChatGPT QA',status:'active',oauth_redirect_uri:redirect,...directPayload(first),sender_phone:first.phone}
  await page.route('**/api/settings/mcp/senders', route => route.fulfill({status:503,json:{success:false}}))
  await openSettings(page)
  await expect(page.getByRole('alert').filter({hasText:'No se pudieron consultar las líneas'})).toBeVisible()
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText(/Estado de la línea sin verificar/)).toBeVisible()
  await entry.getByRole('button',{name:'Editar'}).click()
  const edit = page.getByRole('form',{name:'Editar ChatGPT QA'})
  await expect(edit.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  await edit.getByRole('checkbox',{name:'Enviar mensajes'}).uncheck()
  await expect(edit.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  await edit.getByLabel('Línea para consultar por período').selectOption('')
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  expect(fixture.changes).toEqual([{method:'PATCH',body:{allow_send:false,send_only:false}}])
})

test('opts the existing assistant into Dot reception and disables it without changing sending', async ({page}) => {
  await page.setViewportSize({width:375,height:812})
  const fixture = await setup(page)
  fixture.client = {id:clientID,name:'Asistente QA',status:'active',oauth_redirect_uri:redirect,...directPayload(first),send_only:true,sender_phone:first.phone}
  await openSettings(page)
  const entry = page.locator('article').filter({hasText:'Asistente QA'})
  await expect(entry.getByText('Desactivado',{exact:true})).toBeVisible()
  await entry.getByRole('button',{name:'Editar'}).click()
  const edit = entry.getByRole('form',{name:'Editar Asistente QA'})
  const reception = edit.getByRole('checkbox',{name:'Activar Dot en WhatsApp'})
  await expect(reception).not.toBeChecked()
  await expect(reception).toBeEnabled()
  await reception.focus()
  await expect(reception).toBeFocused()
  await reception.press('Space')
  await expect(reception).toBeChecked()
  await expect(edit.getByText(/Solo los números de esta lista podrán hablar con Dot/)).toBeVisible()
  const phone = edit.getByLabel('Número con código de país')
  await reception.press('Tab')
  await expect(phone).toBeFocused()
  await phone.fill('2025550199')
  await expect(phone).toHaveAttribute('aria-invalid','true')
  await expect(edit.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  await phone.fill(first.phone)
  await expect(edit.getByText(/distinto de la línea del asistente/)).toBeVisible()
  await expect(edit.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  await phone.fill('+1 (202) 555-0199')
  await expect(edit.getByRole('button',{name:'Guardar cambios'})).toBeEnabled()
  expect(fixture.changes).toEqual([])
  await expect(page.locator('body')).toHaveJSProperty('scrollWidth',await page.evaluate(() => document.documentElement.clientWidth))
  const save = edit.getByRole('button',{name:'Guardar cambios'})
  await save.focus()
  await expect(save).toBeFocused()
  await save.press('Enter')
  await expect(entry.getByText('Por comprobar',{exact:true})).toBeVisible()
  expect(fixture.changes).toEqual([{method:'PATCH',body:{events_enabled:true,events_authorized_phones:['+12025550199']}}])
  expect(fixture.client).toMatchObject({...directPayload(first),send_only:true,events_enabled:true})
  await expect(entry.getByText('Envío sin acceso al historial',{exact:true})).toBeVisible()
  await expect(entry.getByText(/Clarín filtra el remitente antes de notificar a Dot/)).toBeVisible()
  await expect(entry.getByRole('button',{name:'Copiar mensaje'})).toBeVisible()
  fixture.linked = true
  fixture.client!.events_status = 'active'
  await page.getByRole('button',{name:'Actualizar',exact:true}).click()
  await expect(entry.getByText('Activo',{exact:true})).toBeVisible()
  await entry.getByRole('button',{name:'Editar'}).click()
  await reception.focus()
  await expect(reception).toBeFocused()
  await reception.press('Space')
  await expect(reception).not.toBeChecked()
  await expect(edit.getByLabel('Número con código de país')).toHaveCount(0)
  await save.focus()
  await expect(save).toBeFocused()
  await save.press('Enter')
  await expect(entry.getByText('Desactivado',{exact:true})).toBeVisible()
  expect(fixture.changes[1]).toEqual({method:'PATCH',body:{events_enabled:false}})
  expect(fixture.client).toMatchObject({...directPayload(first),send_only:true,events_enabled:false,events_authorized_phones:['+12025550199']})
})

test('does not activate reception from an unknown status and hides private callback error details', async ({page}) => {
  const fixture = await setup(page)
  fixture.client = {id:clientID,name:'Asistente QA',status:'active',oauth_redirect_uri:redirect,...directPayload(first),sender_phone:first.phone,
    events_enabled:false,events_status:'unrecognized-event-state',events_last_error:'https://receiver.example/private-callback?secret=hidden'}
  await openSettings(page)
  const entry = page.locator('article').filter({hasText:'Asistente QA'})
  await expect(entry.getByText('Desactivado',{exact:true})).toBeVisible()
  await expect(entry.getByText('unrecognized-event-state',{exact:true})).toHaveCount(0)
  await expect(page.getByText(/private-callback/)).toHaveCount(0)
  fixture.client!.events_enabled = true
  fixture.client!.events_authorized_phone = '+12025550199'
  await page.getByRole('button',{name:'Actualizar',exact:true}).click()
  await expect(entry.getByText('Por comprobar',{exact:true})).toBeVisible()
  await expect(entry.getByText('Activo',{exact:true})).toHaveCount(0)
  fixture.client!.events_status = 'error'
  await page.getByRole('button',{name:'Actualizar',exact:true}).click()
  await expect(entry.getByText('Error',{exact:true})).toBeVisible()
  await expect(entry.getByText(/La recepción no está disponible/)).toBeVisible()
  await expect(page.getByText(/private-callback/)).toHaveCount(0)
  expect(fixture.changes).toEqual([])
})

test('walks through Dot without granting history and keeps the subscription pending until verified', async ({page}) => {
  const fixture = await setup(page)
  await page.setViewportSize({width:320,height:740})
  await startCreation(page,'Hablar con Dot por WhatsApp')
  await page.getByLabel('WhatsApp del asistente').selectOption(first.epoch_id)
  await page.getByLabel('Número con código de país').fill(first.phone)
  await expect(page.getByRole('button',{name:'Continuar'})).toBeDisabled()
  await page.getByLabel('Número con código de país').fill('+1 (202) 555-0199')
  await page.getByRole('button',{name:'Continuar'}).click()
  await page.getByLabel('Nombre de la conexión').fill('Asistente')
  await page.getByRole('button',{name:'Usar URL de ejemplo'}).click()
  await page.getByRole('button',{name:'Atrás'}).click()
  await expect(page.getByLabel('Número con código de país')).toHaveValue('+1 (202) 555-0199')
  await page.getByRole('button',{name:'Continuar'}).click()
  await expect(page.getByLabel('Nombre de la conexión')).toHaveValue('Asistente')
  await page.getByRole('button',{name:'Crear conexión'}).click()
  await expect(page.getByText('mcp:send mcp:events',{exact:true})).toBeVisible()
  await expect(page.getByText('Por comprobar',{exact:true})).toBeVisible()
  await page.getByRole('button',{name:'Ver mensaje'}).click()
  await expect(page.getByText(/suscríbete a los mensajes nuevos/)).toBeVisible()
  expect(fixture.changes).toEqual([{method:'POST',body:{...creationDefaults,...directPayload(first),name:'Asistente',oauth_redirect_uri:'https://chatgpt.com/connector/oauth/ejemplo',send_only:true,events_enabled:true,events_authorized_phones:['+12025550199']}}])
  await expect(page.locator('body')).toHaveJSProperty('scrollWidth',await page.evaluate(() => document.documentElement.clientWidth))
  fixture.linked = true
  fixture.client!.events_status = 'active'
  await page.getByRole('button',{name:'Comprobar suscripción'}).click()
  await expect(page.getByText('Activo',{exact:true})).toBeVisible()
  await expect(page.getByText(/Hola, Dot/)).toBeVisible()
  expect(fixture.changes).toHaveLength(1)
})

async function expectPanelFits(page: Page) {
  const panel = page.getByRole('region', {name:'Conexiones MCP'})
  await expect(panel).toBeVisible()
  expect(await panel.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
  await expect(page.locator('body')).toHaveJSProperty('scrollWidth',await page.evaluate(() => document.documentElement.clientWidth))
}

const authorized = Array.from({ length: 20 }, (_, i) => '+120255501' + (10 + i))

test('stages private notices, verifies consent, and edits the same member list without general chat access', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page,'Hablar con Dot por WhatsApp')
  await page.getByLabel('WhatsApp del asistente').selectOption(first.epoch_id)
  const input = page.getByLabel('Número con código de país')
  await input.fill(authorized.slice(0, 2).join(', '))
  await input.press('Enter')
  await page.getByRole('checkbox',{name:'Por iniciativa de Dot'}).check()
  await page.getByRole('checkbox',{name:'A todo el equipo'}).check()
  await expect(page.getByText('Solo respuestas.')).toHaveCount(0)
  await page.getByLabel('Nombre del integrante 1').fill('Ana')
  await page.getByLabel('Nombre del integrante 2').fill('Ána')
  await expect(page.getByText(/Hay nombres repetidos/)).toBeVisible()
  await page.getByLabel('Nombre del integrante 2').fill('Ana Ruiz')
  await page.getByLabel('Correo del integrante 2').fill('ana@example.org')
  await expect(page.getByRole('button',{name:'Continuar'})).toBeDisabled()
  const consent = page.getByRole('checkbox',{name:/Confirmo que los integrantes/})
  await consent.check()
  await page.getByRole('checkbox',{name:'Por encargo individual'}).check()
  await expect(consent).not.toBeChecked()
  await consent.check()
  for (const width of [320, 375, 768, 1024, 1280, 1440]) {
    await page.setViewportSize({width, height:800})
    await expectPanelFits(page)
  }
  expect(fixture.changes).toHaveLength(0)
  await finishCreation(page)
  const row = page.getByRole('article',{name:'ChatGPT QA'})
  await expect(row.getByText('Respuestas y avisos privados')).toBeVisible()
  await expect(row.getByText('mcp:send mcp:events mcp:send:authorized_outbound',{exact:true})).toBeVisible()
  await expect(row.getByText(/ana@example.org/)).toHaveCount(0)
  await row.getByRole('button',{name:'Ver mensaje'}).click()
  const instructions = row.getByText(/send_authorized_whatsapp_message/)
  await expect(instructions).toContainText('Ana Ruiz')
  await expect(instructions).toContainText('ana@example.org')
  await expect(instructions).toContainText('self=true')
  await expectPanelFits(page)
  expect(fixture.changes).toEqual([{method:'POST', body:{
    ...creationDefaults,...directPayload(first),name:'ChatGPT QA',oauth_redirect_uri:redirect,send_only:true,events_enabled:true,
    events_authorized_phones:authorized.slice(0,2), notice_proactive:true, notice_delegated:true, notice_team:true, notice_consent:true,
    notice_members:[{phone:authorized[0],name:'Ana'}, {phone:authorized[1],name:'Ana Ruiz',email:'ana@example.org'}],
  }}])
  await page.setViewportSize({width:375,height:812})
  await row.getByRole('button',{name:'Editar'}).click()
  await expect(row.getByLabel('Nombre del integrante 2')).toHaveValue('Ana Ruiz')
  await expect(row.getByLabel('Correo del integrante 2')).toHaveValue('ana@example.org')
  await row.getByRole('button',{name:'Quitar ' + authorized[0]}).click()
  await expect(row.getByRole('checkbox',{name:'Consultar chats'})).toHaveCount(0)
  await expect(row.getByText(/podrá iniciar envíos a otros destinatarios/)).toHaveCount(0)
  await expectPanelFits(page)
  await row.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(row.getByText('1 de 20 números autorizados')).toBeVisible()
  expect(fixture.changes[1].body).toMatchObject({
    events_authorized_phones:[authorized[1]],notice_members:[{phone:authorized[1],name:'Ana Ruiz',email:'ana@example.org'}],notice_consent:true,
    events_revision:2, notice_revision:3, notice_members_revision:4,
  })
  await row.getByRole('button',{name:'Editar'}).click()
  for (const name of ['Por iniciativa de Dot','Por encargo individual','A todo el equipo']) {
    await row.getByRole('checkbox',{name}).uncheck()
  }
  await expect(row.getByText(/podrá iniciar envíos a otros destinatarios/)).toBeVisible()
  await expect(row.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
})

test('adds 20 numbers on mobile and rejects the entire 21-number draft without granting chat history', async ({page}) => {
  await page.setViewportSize({width:320,height:740})
  const fixture = await setup(page)
  await startCreation(page,'Hablar con Dot por WhatsApp')
  await page.getByLabel('WhatsApp del asistente').selectOption(first.epoch_id)
  const input = page.getByLabel('Número con código de país')
  const proceed = page.getByRole('button',{name:'Continuar'})
  const add = page.getByRole('button',{name:'Añadir número'})
  await input.fill([...authorized, '+12025550130'].join(', '))
  await expect(page.getByText(/Se admiten hasta 20 números/)).toBeVisible()
  await expect(input).toHaveAttribute('aria-invalid','true')
  await expect(proceed).toBeDisabled()
  await expect(add).toBeDisabled()
  await expect(page.getByRole('list',{name:'Números autorizados'})).toHaveCount(0)
  expect(fixture.changes).toEqual([])
  await input.fill(authorized.join(', '))
  await add.click()
  await expect(page.getByRole('list',{name:'Números autorizados'}).getByRole('listitem')).toHaveCount(20)
  await expect(input).toBeDisabled()
  await expect(page.getByRole('checkbox',{name:/Permitir también la lectura/})).toHaveCount(0)
  await expect(page.getByRole('checkbox',{name:'Responder a menciones en grupos'})).not.toBeChecked()
  await expectPanelFits(page)
  await page.getByRole('button',{name:'Quitar ' + authorized[0]}).click()
  await expect(input).toBeFocused()
  await input.fill(authorized[0])
  await input.press('Enter')
  await expect(input).toBeDisabled()
  await finishCreation(page)
  const row = page.getByRole('article',{name:'ChatGPT QA'})
  await expect(row.getByText('20 de 20 números autorizados')).toBeVisible()
  await expect(row.getByText('Solo respuestas en el chat de origen')).toBeVisible()
  await row.getByRole('button',{name:'Ver mensaje'}).click()
  await expect(row.getByText(/event_id.*como único destino/)).toBeVisible()
  await expect(row.getByText(authorized[0],{exact:true})).toHaveCount(0)
  await expectPanelFits(page)
  expect(fixture.changes).toEqual([{method:'POST',body:{
    ...creationDefaults,...directPayload(first),name:'ChatGPT QA',oauth_redirect_uri:redirect,
    send_only:true,events_enabled:true,events_authorized_phones:authorized,
  }}])
})

test('keeps one group-enabled sender in reply-only mode and explains real mentions and chat visibility', async ({page}) => {
  await page.setViewportSize({width:375,height:812})
  const fixture = await setup(page)
  await startCreation(page,'Hablar con Dot por WhatsApp')
  await page.getByLabel('WhatsApp del asistente').selectOption(first.epoch_id)
  await page.getByLabel('Número con código de país').fill(authorized[0])
  const history = page.getByRole('checkbox',{name:/Permitir también la lectura/})
  await history.check()
  const mentions = page.getByRole('checkbox',{name:'Responder a menciones en grupos'})
  await mentions.check()
  await expect(history).toHaveCount(0)
  await expect(page.getByText(/Todos los miembros verán la respuesta/)).toBeVisible()
  await expectPanelFits(page)
  await finishCreation(page)
  const row = page.getByRole('article',{name:'ChatGPT QA'})
  await expect(row.getByText('Menciones en grupos',{exact:true})).toBeVisible()
  await expect(row.getByText('mcp:send mcp:events',{exact:true})).toBeVisible()
  await row.getByRole('button',{name:'Ver mensaje'}).click()
  await expect(row.getByText(/Responde en el mismo grupo citando el mensaje/)).toBeVisible()
  await expect(row.getByText(/Escribe @, selecciona al asistente/)).toBeVisible()
  await expect(row.getByText('Sin sesión de ChatGPT')).toBeVisible()
  fixture.linked = true
  await row.getByRole('button',{name:'Comprobar sesión'}).click()
  await expect(row.getByText('ChatGPT conectado')).toBeVisible()
  await expect(row.getByText('Por comprobar',{exact:true})).toBeVisible()
  await expect(row.getByRole('region',{name:'Guía de Dot'}).getByRole('status')).toContainText('Suscripción sin confirmar')
  fixture.client!.events_status = 'active'
  await row.getByRole('button',{name:'Comprobar suscripción'}).click()
  await expect(row.getByText('Activo',{exact:true})).toBeVisible()
  await row.getByRole('button',{name:'Volver a mis conexiones'}).click()
  await expect(row.getByRole('region',{name:'Guía de Dot'})).toHaveCount(0)
  await row.getByRole('button',{name:'Probar Dot'}).click()
  await expect(row.getByText(/Todos los miembros podrán verla/)).toBeVisible()
  await expectPanelFits(page)
  expect(fixture.changes).toEqual([{method:'POST',body:{
    ...creationDefaults,...directPayload(first),name:'ChatGPT QA',oauth_redirect_uri:redirect,
    send_only:true,events_enabled:true,events_authorized_phones:[authorized[0]],events_group_mentions:true,
  }}])
})

test('edits a legacy assistant and asks before restricting or restoring direct sends on the same connection', async ({page}) => {
  const fixture = await setup(page)
  fixture.client = {
    id:clientID,name:'Equipo QA',status:'active',oauth_redirect_uri:redirect,...directPayload(first),sender_phone:first.phone,
    events_enabled:true,events_authorized_phone:authorized[0],events_revision:5,events_status:'active',
  }
  fixture.linked = true
  await openSettings(page)
  const row = page.getByRole('article',{name:'Equipo QA'})
  const edit = row.getByRole('form',{name:'Editar Equipo QA'})
  const confirm = edit.getByRole('checkbox',{name:'Confirmo el cambio de permisos'})
  const save = edit.getByRole('button',{name:'Guardar cambios'})
  await expect(row.getByText('1 de 20 números autorizados')).toBeVisible()
  await row.getByRole('button',{name:'Editar'}).click()
  await expect(edit.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  const phone = edit.getByLabel('Número con código de país')
  await phone.fill(authorized[1])
  await phone.press('Enter')
  await expect(edit.getByRole('checkbox',{name:'Consultar chats'})).toHaveCount(0)
  await expect(save).toBeDisabled()
  await expect(edit.getByText(/Se cerrarán las sesiones actuales/)).toBeVisible()
  await confirm.check()
  await expect(save).toBeEnabled()
  expect(fixture.changes).toEqual([])
  fixture.linked = false
  await save.click()
  await expect(row.getByText('2 de 20 números autorizados')).toBeVisible()
  await expect(row.getByText('Por comprobar',{exact:true})).toBeVisible()
  await expect(row.getByText(/una vez para toda la lista/)).toBeVisible()
  expect(fixture.changes).toEqual([{method:'PATCH',body:{
    ...directPayload(first),send_only:true,events_authorized_phones:authorized.slice(0,2),events_revision:5,
  }}])
  await page.setViewportSize({width:375,height:812})
  await row.getByRole('button',{name:'Editar'}).click()
  await edit.getByRole('button',{name:'Quitar ' + authorized[0]}).click()
  await expect(edit.getByText(/podrá iniciar envíos a otros destinatarios/)).toBeVisible()
  await expect(save).toBeDisabled()
  await expectPanelFits(page)
  await confirm.check()
  await save.click()
  await expect(row.getByText('1 de 20 números autorizados')).toBeVisible()
  await expect(row.getByText('Envío sin acceso al historial')).toBeVisible()
  expect(fixture.changes).toHaveLength(2)
  expect(fixture.changes[1]).toEqual({method:'PATCH',body:{events_authorized_phones:[authorized[1]],events_revision:6}})
})

test('keeps connection rows compact, scopes help to one assistant and restores keyboard focus at every width', async ({page}) => {
  const fixture = await setup(page)
  fixture.linked = true
  const assistant = {
    id:clientID,name:'Equipo comercial',status:'active',oauth_redirect_uri:redirect,...directPayload(first),sender_phone:first.phone,
    send_only:true,events_enabled:true,events_authorized_phones:authorized,events_status:'active',events_group_mentions:true,
  }
  const reader = {id:'reader',name:'Consultas de la cuenta ' + 'N'.repeat(60),status:'active',oauth_redirect_uri:redirect,...readPayload(second),line_phone:second.phone}
  await page.route('**/api/settings/mcp/clients', route => route.fulfill({json:{success:true,clients:[assistant,reader]}}))
  await openSettings(page)
  const panel = page.getByRole('region',{name:'Conexiones MCP'})
  const row = panel.getByRole('article',{name:'Equipo comercial'})
  await expect(panel.getByRole('article')).toHaveCount(2)
  await expect(row.getByText('ChatGPT conectado')).toBeVisible()
  await expect(panel.getByRole('article',{name:/Consultas de la cuenta/}).getByText('Sin sesión de ChatGPT')).toBeVisible()
  await expect(panel.getByRole('region',{name:'Guía de Dot'})).toHaveCount(0)
  await expect(panel.getByText(authorized[0],{exact:true})).toHaveCount(0)
  await expect(panel.getByRole('button',{name:'Revocar'})).toHaveCount(0)
  for (const width of [1440,1280,1024,768,375,320]) {
    await page.setViewportSize({width,height:800})
    await expectPanelFits(page)
    const more = row.getByRole('button',{name:'Más opciones'})
    await more.focus()
    await more.press('Enter')
    await expect(row.getByRole('button',{name:'Bloquear'})).toBeVisible()
    await expectPanelFits(page)
    await row.getByRole('button',{name:'Revocar',exact:true}).click()
    const confirm = row.getByRole('button',{name:'Confirmar revocación'})
    await expect(confirm).toBeVisible()
    await confirm.press('Escape')
    await expect(more).toBeFocused()
    await expect(confirm).toHaveCount(0)
  }
  expect(fixture.changes).toEqual([])
})

test('distinguishes another Dot session from active ChatGPT access and recovers without a write', async ({page}) => {
  const fixture = await setup(page)
  fixture.linked = true
  fixture.client = {
    id:clientID, name:'Asistente QA', status:'active', oauth_redirect_uri:redirect, ...directPayload(first),
    sender_phone:first.phone, events_enabled:true, events_authorized_phones:[authorized[0]], events_status:'pending',
    chatgpt_connected:true, events_check:{state:'session_mismatch', checked_at:'2026-12-17T18:00:00Z'},
  }
  await openSettings(page)
  const row = page.getByRole('article',{name:'Asistente QA'})
  await expect(row.getByText('ChatGPT conectado')).toBeVisible()
  await expect(row.getByText('Suscripción en otra sesión',{exact:true})).toBeVisible()
  await expect(row.getByRole('button',{name:'Probar Dot'})).toHaveCount(0)
  await row.getByRole('button',{name:'Revisar Dot'}).press('Enter')
  const guide = row.getByRole('region',{name:'Guía de Dot'})
  await expect(guide.getByRole('heading',{name:/sesión anterior/})).toBeVisible()
  await expect(guide.getByText('Autorizar y actualizar Dot')).toBeVisible()
  await expect(guide.getByText(/Hola, Dot|Suscripción activa/)).toHaveCount(0)
  await guide.getByRole('button',{name:'Ver mensaje'}).press('Enter')
  await expect(guide.getByText(/Vuelve a suscribirte desde la sesión actual/)).toContainText('el mismo destino')
  await expect(guide).not.toContainText(authorized[0])
  for (const width of [320,375,768,1024,1280,1440]) {
    await page.setViewportSize({width,height:800})
    await expectPanelFits(page)
  }
  fixture.client.events_status = 'active'
  fixture.client.events_check = {state:'active', checked_at:'2026-12-17T18:01:00Z'}
  await guide.getByRole('button',{name:'Comprobar suscripción'}).click()
  await expect(guide.getByRole('status')).toContainText('Activo')
  await expect(guide.getByText(/Hola, Dot/)).toBeVisible()
  await expect(guide.getByRole('button',{name:'Ver mensaje'})).toHaveAttribute('aria-expanded','false')
  await guide.getByRole('button',{name:'Comprobar suscripción'}).press('Escape')
  await expect(row.getByRole('button',{name:'Probar Dot'})).toBeFocused()
  expect(fixture.changes).toEqual([])
})

test('shows an existing Dot while WhatsApp is offline and verifies the server state without writing', async ({page}) => {
  await page.setViewportSize({width:360,height:768})
  const fixture = await setup(page)
  fixture.linked = true
  fixture.client = {
    id:clientID, name:'Asistente QA', status:'active', oauth_redirect_uri:redirect, ...directPayload(first),
    sender_phone:first.phone, events_enabled:true, events_authorized_phones:[authorized[0]], events_status:'pending',
    chatgpt_connected:true, events_check:{state:'offline',checked_at:'2026-11-02T11:21:00Z'},
  }
  fixture.senders = []
  await openSettings(page)
  const row = page.getByRole('article',{name:'Asistente QA'})
  await row.getByRole('button',{name:'Revisar Dot'}).click()
  await expect(row.getByText('Dot sigue vinculado')).toBeVisible()
  await expect(row.getByRole('button',{name:'Copiar mensaje'})).toHaveCount(0)
  const check = row.getByRole('button',{name:'Comprobar suscripción'})
  await check.click()
  await expect(row.getByRole('status')).toContainText('WhatsApp desconectado')
  fixture.senders = [first]
  fixture.client.events_check = {state:'active',checked_at:'2026-11-02T11:27:00Z',last_delivered_at:'2026-11-02T11:25:00Z'}
  await check.click()
  await expect(row.getByRole('status')).toContainText('no confirma que Dot haya respondido')
  await expect(row.getByText(/Hola, Dot/)).toBeVisible()
  await page.getByText('Sesiones de ChatGPT', {exact:false}).first().click()
  await expect(page.getByText('1 activa en 1 conexión')).toBeVisible()
  await expectPanelFits(page)
  expect(fixture.changes).toEqual([])
})

test('registers a contacts-only connection without devices or chat permissions at desktop and mobile widths', async ({page}) => {
  const fixture = await setup(page)
  fixture.senders = []
  await openSettings(page)
  await page.getByRole('radio', {name:'Gestionar Clarín desde ChatGPT'}).check()
  const next = page.getByRole('button', {name:'Continuar'})
  await expect(next).toBeDisabled()
  await page.getByLabel('Nombre de la conexión').fill('Contactos QA')
  for (const width of [1440, 1280, 1024, 768, 375, 320]) {
    await page.setViewportSize({width, height:800})
    await expectPanelFits(page)
  }
  await next.press('Enter')
  await expect(next).toBeDisabled()
  await expect(page.getByRole('combobox')).toHaveCount(0)
  await page.getByRole('button', {name:'Solo lectura'}).click()
  await page.getByRole('button', {name:'Personalizar'}).click()
  await expect(page.getByRole('checkbox', {checked:true})).toHaveCount(6)
  await page.getByRole('button', {name:'Limpiar'}).click()
  await page.getByRole('checkbox', {name:'Crear contactos'}).check()
  await page.getByRole('checkbox', {name:'Asignar y quitar etiquetas'}).check()
  for (const width of [1440, 1280, 1024, 768, 375, 320]) {
    await page.setViewportSize({width, height:800})
    await expectPanelFits(page)
  }
  await next.click()
  await page.getByRole('button', {name:'Usar URL de ejemplo'}).click()
  await page.getByRole('button', {name:'Crear conexión'}).click()
  const card = page.getByRole('article', {name:'Contactos QA'})
  await expect(card.getByText('mcp:contacts', {exact:true})).toBeVisible()
  await expect(card.getByText(/tres chats|WhatsApp/)).toHaveCount(0)
  await expectPanelFits(page)
  expect(fixture.changes).toEqual([{method:'POST', body:{
    name:'Contactos QA', oauth_redirect_uri:'https://chatgpt.com/connector/oauth/ejemplo',
    contacts_only:true, contact_tools:['create_contact', 'set_contact_tags'],
  }}])
})

test('includes event and contact scopes for a single private Dot contact without history', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page, 'Hablar con Dot por WhatsApp')
  await page.getByLabel('WhatsApp del asistente').selectOption(first.epoch_id)
  await page.getByLabel('Número con código de país').fill(authorized[0])
  await page.getByRole('button', {name:/Contactos de Clarín/}).click()
  await page.getByRole('checkbox', {name:'Buscar contactos'}).check()
  await finishCreation(page)
  const card = page.getByRole('article', {name:'ChatGPT QA'})
  await expect(card.getByText('mcp:send mcp:events mcp:contacts', {exact:true})).toBeVisible()
  await card.getByRole('button', {name:'Ver mensaje'}).click()
  await expect(card.getByText(/Contactos de Clarín.*chat privado.*event_id/)).toBeVisible()
  expect(fixture.changes).toEqual([{method:'POST', body:{
    ...creationDefaults, ...directPayload(first), name:'ChatGPT QA', oauth_redirect_uri:redirect,
    send_only:true, events_enabled:true, events_authorized_phones:[authorized[0]], contact_tools:['search_contacts'],
  }}])
})
