import { expect, test, type Page } from '@playwright/test'

// The fixture intercepts every API request. Never point this suite at a real account.
const base = 'http://127.0.0.1:3011'
const id = '00000000-0000-4000-a000-000000000001'
const accountID = '10000000-0000-4000-a000-000000000001'
const chatID = '20000000-0000-4000-a000-000000000001'
const twinChatID = '20000000-0000-4000-a000-000000000002'
const secondApproval = '00000000-0000-4000-a000-000000000002'
const textBody = '  Línea 1\n\nLínea 2  \n'
const approvalPage = base + '/dashboard/mcp/approvals/' + id
async function setup(page: Page, admin = true, initial = 'pending', globalAdmin = false, kind = 'group', senderUnavailable = false) {
  let state = initial
  let connection: { name: string; oauth_redirect_uri: string; allow_write: boolean; id: string; status: string } | null = null
  const decisions: string[] = [], writes: string[] = []
  // Block third-party requests in all browser contexts, including static content.
  // The per-page API fixture below supplies all data for the authenticated UI.
  await page.context().route('**/*', route => {
    const url = new URL(route.request().url())
    return url.origin === base ? route.fallback() : route.abort('blockedbyclient')
  })
  // Next's development runtime waits for its own HMR socket before hydration.
  // Keep that socket available while closing application and third-party sockets.
  await page.routeWebSocket(url => !(url.origin === 'ws://127.0.0.1:3011' && url.pathname === '/_next/hmr'), socket => socket.close())
  await page.context().addCookies([{ name: 'refresh-token', value:'synthetic-session-marker', url:base, httpOnly:true, sameSite:'Lax' }])
  await page.addInitScript(() => { localStorage.setItem('token','cookie-session'); localStorage.setItem('clarin:auth_refreshed_at',String(Date.now())); localStorage.setItem('clarin:last_activity_at',String(Date.now())) })
  await page.route('**/api/**', async route => {
    const url = new URL(route.request().url())
    if (url.origin !== base) return route.abort('blockedbyclient')
    const path = url.pathname, method = route.request().method()
    const ok = (data: object = {}) => route.fulfill({json:{success:true,...data}})
    if (path === '/api/me') return ok({user:{id:'qa-user',username:'qa',account_id:accountID,account_name:'Cuenta QA',is_admin:admin || globalAdmin,is_super_admin:globalAdmin,role:admin ? 'admin' : 'agent',permissions:admin ? ['*'] : ['chats']}})
    if (path === '/api/settings/mcp/sessions') return ok({sessions:[]})
    if (path === '/api/settings/mcp/audit') return ok({events:[]})
    if (path === '/api/settings/mcp/clients' && method === 'GET') return ok({clients:connection ? [connection] : []})
    if (path === '/api/settings/mcp/clients' && method === 'POST') {
      const data = route.request().postDataJSON()
      expect(route.request().headers()['x-requested-with']).toBe('Clarin-MCP')
      expect(Object.keys(data).sort()).toEqual(['allow_write','name','oauth_redirect_uri'])
      writes.push(method); connection = {...data,id,status:'active'}; return ok({client:connection})
    }
    if (path === '/api/settings/mcp/clients/' + id && method === 'DELETE') {
      expect(route.request().headers()['x-requested-with']).toBe('Clarin-MCP')
      writes.push(method); connection = null; return ok()
    }
    const reviewID = [id,secondApproval].find(key => path === '/api/mcp/chat-approvals/' + key || path === '/api/mcp/chat-approvals/' + key + '/decision')
    if (reviewID) {
      if (!admin) return route.fulfill({status:403, json:{success:false}})
      if (method === 'POST') {
        const body = route.request().postDataJSON()
        expect(Object.keys(body)).toEqual(['decision'])
        expect(route.request().headers()['x-mcp-csrf']).toBe('synthetic-challenge')
        decisions.push(body.decision)
        state = body.decision === 'approve' ? 'sent' : 'cancelled'
      }
      return ok({csrf_token:'synthetic-challenge',approval:{id:reviewID,account_id:accountID,account_name:'Cuenta QA',chat_id:reviewID === id ? chatID : twinChatID,chat_name:'Grupo QA',device_name:'Dispositivo QA',kind,sender_unavailable:senderUnavailable,reply_to:{id:'cited-qa',author:'Autora QA',body:'Mensaje citado',type:'text'},body:state === 'pending' ? textBody : '',state,expires_at:new Date(Date.now()+600000).toISOString(),client_name:'Cliente QA'}})
    }
    return ok()
  })
  return {decisions,writes}
}

test('account administrator creates a read-only connection and explicitly revokes it', async ({page}) => {
  const {writes} = await setup(page)
  await page.goto(base + '/dashboard/settings?tab=mcp')
  await expect(page.getByText('No hay conexiones.',{exact:true})).toBeVisible()
  await expect(page.getByText(accountID,{exact:true})).toBeVisible()
  await page.getByLabel('Nombre de la conexión').fill('ChatGPT QA')
  await page.getByLabel('URL de retorno de ChatGPT').fill('https://chatgpt.com/connector/oauth/fixture')
  await page.getByRole('button',{name:'Crear conexión'}).click()
  await expect(page.getByText('Solo lectura',{exact:true})).toBeVisible()
  await page.getByRole('button',{name:'Revocar',exact:true}).click()
  expect(writes).toEqual(['POST'])
  await page.getByRole('button',{name:'Confirmar revocación'}).click()
  await expect(page.getByText('No hay conexiones.',{exact:true})).toBeVisible()
  expect(writes).toEqual(['POST','DELETE'])
})

for (const decision of ['approve','cancel'] as const) {
  test('review does nothing until the administrator chooses ' + decision, async ({page}) => {
    await page.setViewportSize({width:375,height:812})
    const {decisions} = await setup(page)
    await page.goto(approvalPage)
    await expect(page.getByText('Grupo QA · Grupo')).toBeVisible()
    await expect(page.getByText('Dispositivo QA')).toBeVisible()
    await expect(page.getByText('En respuesta a Autora QA')).toBeVisible()
    await expect(page.getByText('Mensaje citado', {exact:true})).toBeVisible()
    expect(await page.getByRole('region',{name:'Revisión de envío MCP'}).locator('pre').textContent()).toBe(textBody)
    expect(decisions).toEqual([])
    await page.getByRole('button',{name: decision === 'approve' ? 'Aprobar y enviar' : 'Cancelar envío'}).click()
    await expect(page.getByRole('status').filter({hasText: decision === 'approve' ? 'Enviado' : 'Cancelado'})).toBeVisible()
    await expect(page.getByRole('button',{name:'Aprobar y enviar'})).toHaveCount(0)
    await page.reload()
    await expect(page.getByText('Grupo QA · Grupo')).toBeVisible()
    expect(decisions).toEqual([decision])
  })
}
test('denial never renders the text or an approval control', async ({page}) => {
  const {decisions} = await setup(page,false)
  await page.goto(approvalPage)
  await expect(page.getByRole('alert').filter({hasText:'no está disponible'})).toBeVisible()
  await expect(page.getByRole('button',{name:'Aprobar y enviar'})).toHaveCount(0)
  await expect(page.getByRole('region',{name:'Revisión de envío MCP'}).locator('pre')).toHaveCount(0)
  expect(decisions).toEqual([])
})

test('a changed sending device disables approval and still allows cancellation', async ({page}) => {
  const {decisions} = await setup(page, true, 'pending', false, 'group', true)
  await page.goto(approvalPage)
  await expect(page.getByRole('alert').filter({hasText:'Ya no se puede verificar la sesión de WhatsApp'})).toBeVisible()
  await expect(page.getByRole('button',{name:'Aprobar y enviar'})).toBeDisabled()
  expect(decisions).toEqual([])
  await page.getByRole('button',{name:'Cancelar envío'}).click()
  await expect(page.getByRole('status').filter({hasText:'Cancelado'})).toBeVisible()
  expect(decisions).toEqual(['cancel'])
})

test('a global administrator with only agent membership cannot manage connections in this account', async ({page}) => {
  await setup(page, false, 'pending', true)
  await page.goto(base + '/dashboard/settings?tab=mcp')
  await expect(page.getByRole('alert').filter({hasText:'Necesitas administrar esta cuenta'})).toBeVisible()
  await expect(page.getByRole('button',{name:'Crear conexión'})).toHaveCount(0)
})

for (const kind of ['group','direct']) test('distinguishes same-name chats on the same device · ' + kind, async ({page}) => {
  const {decisions} = await setup(page, true, 'pending', false, kind)
  const review = page.getByRole('region',{name:'Revisión de envío MCP'})
  for (const [requestID,destination] of [[id,chatID],[secondApproval,twinChatID]]) {
    await page.goto(base + '/dashboard/mcp/approvals/' + requestID)
    await expect(review.getByText(accountID, {exact:true})).toBeVisible()
    await expect(review.getByText('Cuenta QA', {exact:true})).toBeVisible()
    await expect(review.getByText(destination, {exact:true})).toBeVisible()
    await expect(review.getByText('Grupo QA · ' + (kind === 'group' ? 'Grupo' : 'Chat individual'))).toBeVisible()
    await expect(review.getByText('Dispositivo QA', {exact:true})).toBeVisible()
    await expect(review.getByRole('link',{name:'Abrir esta conversación en otra pestaña'})).toHaveAttribute('href','/dashboard/chats?open=' + destination)
    expect(await review.locator('pre').textContent()).toBe(textBody)
  }
  expect(decisions).toEqual([])
})
