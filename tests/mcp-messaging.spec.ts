import { expect, test, type Page } from '@playwright/test'

const base = 'http://127.0.0.1:3011'
const settings = base + '/dashboard/settings?tab=mcp'
const clientID = '00000000-0000-4000-a000-000000000001'
const accountID = '10000000-0000-4000-a000-000000000001'
const redirect = 'https://chatgpt.com/connector/oauth/fixture'
const first = {id:'30000000-0000-4000-a000-000000000001',epoch_id:'40000000-0000-4000-a000-000000000001',name:'Ventas',phone:'+12025550101'}
const second = {id:'30000000-0000-4000-a000-000000000002',epoch_id:'40000000-0000-4000-a000-000000000002',name:'Ventas',phone:'+12025550102'}
type Connection = {id:string;name:string;status:string;oauth_redirect_uri:string;allow_send:boolean;sender_device_id?:string;sender_epoch_id?:string;sender_phone?:string;line_device_id?:string;line_epoch_id?:string;line_phone?:string}
async function setup(page: Page, admin = true, globalAdmin = false) {
  const fixture = {
    senders:[first, second], client:null as Connection | null, changes:[] as {method:string;body:Record<string, unknown> | null}[],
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
    if (path === '/api/settings/mcp/sessions') return ok({sessions:[]})
    if (path === '/api/settings/mcp/audit') return ok({events:[]})
    if (path === '/api/settings/mcp/clients' && method === 'GET') return ok({clients:fixture.client ? [fixture.client] : []})
    if (path === '/api/settings/mcp/clients' || path === '/api/settings/mcp/clients/' + clientID) {
      expect(req.headers()['x-requested-with']).toBe('Clarin-MCP')
      const body = req.postData() ? req.postDataJSON() : null
      fixture.changes.push({method, body})
      if (method === 'DELETE') fixture.client = null
      else {
        const line = fixture.senders.find(s => s.id === (body.line_device_id ?? body.sender_device_id) && s.epoch_id === (body.line_epoch_id ?? body.sender_epoch_id))
        const sender = body.allow_send ? line : undefined
        fixture.client = {...fixture.client, ...body, id:clientID, status:'active', sender_device_id:sender?.id,sender_epoch_id:sender?.epoch_id,sender_phone:sender?.phone,
          line_device_id:line?.id,line_epoch_id:line?.epoch_id,line_phone:line?.phone}
      }
      return ok({client:fixture.client})
    }
    return ok()
  })
  return fixture
}
const directPayload = (s: typeof first) => ({allow_send:true,sender_device_id:s.id,sender_epoch_id:s.epoch_id})
const readPayload = (s: typeof first) => ({allow_send:false,line_device_id:s.id,line_epoch_id:s.epoch_id})
const openSettings = (page: Page) => page.goto(settings, {waitUntil:'domcontentloaded'})
async function startCreation(page: Page) {
  await openSettings(page)
  await page.getByLabel('Nombre de la conexión').fill('ChatGPT QA')
  await page.getByLabel('URL de retorno de ChatGPT').fill(redirect)
}

test('creates a read-only connection without choosing a line and revokes it explicitly', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page)
  await expect(page.getByLabel('Enviar desde')).toHaveCount(0)
  await page.getByRole('button',{name:'Crear conexión'}).click()
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  await entry.getByRole('button',{name:'Revocar',exact:true}).click()
  expect(fixture.changes).toEqual([{method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,allow_send:false}}])
  await entry.getByRole('button',{name:'Confirmar revocación'}).click()
  await expect(page.getByText('No hay conexiones.',{exact:true})).toBeVisible()
  expect(fixture.changes[1]).toEqual({method:'DELETE',body:null})
})

test('requires a connected line, allows changing it and reverting to read-only', async ({page}) => {
  await page.setViewportSize({width:390,height:844})
  const fixture = await setup(page)
  await startCreation(page)
  await page.getByLabel('Permiso de la conexión').selectOption('send')
  await expect(page.getByRole('button',{name:'Crear conexión'})).toBeDisabled()
  await page.getByLabel('Enviar desde').selectOption({label:'Ventas · ' + first.phone})
  await page.getByRole('button',{name:'Crear conexión'}).click()
  const entry = page.locator('article').filter({hasText:'ChatGPT QA'})
  await expect(entry.getByText(first.phone,{exact:true})).toBeVisible()
  expect(fixture.changes[0]).toEqual({method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,...directPayload(first)}})
  await entry.getByRole('button',{name:'Editar'}).click()
  const edit = page.getByRole('form',{name:'Editar ChatGPT QA'})
  await expect(edit.getByLabel('Enviar desde')).toHaveValue(first.epoch_id)
  await edit.getByLabel('Enviar desde').selectOption({label:'Ventas · ' + second.phone})
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(second.phone,{exact:true})).toBeVisible()
  expect(fixture.changes[1]).toEqual({method:'PATCH',body:directPayload(second)})
  await entry.getByRole('button',{name:'Editar'}).click()
  await edit.getByLabel('Permiso de la conexión').selectOption('read')
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  expect(fixture.changes[2]).toEqual({method:'PATCH',body:readPayload(second)})
})

test('creates, changes and clears a period line while remaining read-only', async ({page}) => {
  const fixture = await setup(page)
  await startCreation(page)
  const label = 'Línea para consultar por período'
  await page.getByLabel(label).selectOption(first.epoch_id)
  await page.getByRole('button',{name:'Crear conexión'}).click()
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
    {method:'POST',body:{name:'ChatGPT QA',oauth_redirect_uri:redirect,...readPayload(first)}},
    {method:'PATCH',body:readPayload(second)},
    {method:'PATCH',body:{allow_send:false}},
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
  await expect(edit.getByLabel('Enviar desde').locator('option')).toHaveCount(2)
  await expect(edit.getByLabel('Enviar desde')).toHaveValue('')
  await edit.getByLabel('Enviar desde').selectOption(second.epoch_id)
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText(/Línea desconectada o revinculada/)).toHaveCount(0)
  expect(fixture.changes).toEqual([{method:'PATCH',body:{allow_send:true,sender_device_id:first.id,sender_epoch_id:second.epoch_id}}])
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
  await edit.getByLabel('Permiso de la conexión').selectOption('read')
  await edit.getByRole('button',{name:'Guardar cambios'}).click()
  await expect(entry.getByText('Solo lectura',{exact:true})).toBeVisible()
  expect(fixture.changes).toEqual([{method:'PATCH',body:{allow_send:false}}])
})
