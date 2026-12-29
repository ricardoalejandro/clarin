import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AccountMCPPanel from './AccountMCPPanel'
import type { Connection } from './accountMCP'

vi.mock('@/lib/authScope', () => ({
  getAuthScope: () => 'test-account',
  isAuthIdentityChanging: () => false,
  subscribeAuthScope: () => () => {},
}))

afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals() })

it('warns before enabling trust, reconciles the badge and restores the saved restricted policy', async () => {
  const connection: Connection = {
    id: 'client', name: 'Asistente de prueba', status: 'active', allow_send: true, send_only: true,
    sender_epoch_id: 'offline', oauth_redirect_uri: 'https://chatgpt.com/connector/oauth/fixture',
    file_download_mode: 'restricted', file_origins: ['https://files.example.com'],
  }
  const writes: object[] = []
  let fail = true
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
    let response = {}
    if (init.method === 'PATCH') {
      const update = JSON.parse(String(init.body))
      writes.push(update)
      if (fail) return { ok:false, status:409, json:async () => ({error:'Vuelve a intentarlo.'}) }
      Object.assign(connection, update)
    } else if (path.endsWith('/clients')) {
      response = {clients:[{ ...connection }],default_file_origins:['https://default.example.com']}
    } else if (path.endsWith('/senders')) {
      response = {senders:[]}
    } else if (path.endsWith('/sessions')) {
      response = {sessions:[]}
    } else {
      response = {events:[]}
    }
    return {ok:true, status:200, json:async () => ({success:true, ...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  const card = within(await screen.findByRole('article'))
  expect(card.getByText('Envío sin acceso al historial')).toBeInTheDocument()
  fireEvent.click(card.getByRole('button', {name:'Editar'}))
  const editing = within(card.getByRole('form'))
  fireEvent.click(editing.getByText(/Opciones avanzadas de adjuntos/))
  expect(editing.getByRole('textbox')).toHaveValue('https://files.example.com')
  fireEvent.change(editing.getByLabelText('Modo de descarga'), {target:{value:'trusted'}})
  expect(editing.getByRole('note')).toHaveTextContent('cualquier dominio HTTPS público')
  expect(writes).toHaveLength(0)
  fireEvent.click(editing.getByRole('button', {name:'Guardar cambios'}))
  expect(await screen.findByRole('alert')).toHaveTextContent('Vuelve a intentarlo')
  expect(card.queryByText('Adjuntos de cualquier sitio HTTPS público')).toBeNull()
  fail = false
  fireEvent.click(editing.getByRole('button', {name:'Guardar cambios'}))
  expect(await card.findByText('Adjuntos de cualquier sitio HTTPS público')).toBeInTheDocument()
  expect(writes).toEqual([{file_download_mode:'trusted'}, {file_download_mode:'trusted'}])
  fireEvent.click(card.getByRole('button', {name:'Editar'}))
  const restore = within(card.getByRole('form'))
  fireEvent.change(restore.getByLabelText('Modo de descarga'), {target:{value:'restricted'}})
  expect(restore.getByRole('textbox')).toHaveValue('https://files.example.com')
  fireEvent.click(restore.getByRole('button', {name:'Guardar cambios'}))
  await waitFor(() => expect(card.queryByText('Adjuntos de cualquier sitio HTTPS público')).toBeNull())
  expect(writes.at(-1)).toEqual({file_download_mode:'restricted'})
})

it('enables reception in the existing assistant connection only after saving a distinct authorized number', async () => {
  const sender = {id:'device',epoch_id:'epoch',name:'Asistente',phone:'+12025550101'}
  const connection: Connection = {
    id:'assistant',name:'Asistente de prueba',status:'active',allow_send:true,send_only:true,
    sender_device_id:sender.id,sender_epoch_id:sender.epoch_id,sender_phone:sender.phone,
    oauth_redirect_uri:'https://chatgpt.com/connector/oauth/fixture',events_enabled:false,
  }
  const writes: Record<string, unknown>[] = []
  let fail = true
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
    let response = {}
    if (init.method === 'PATCH') {
      const update = JSON.parse(String(init.body))
      writes.push(update)
      if (fail) return {ok:false,status:409,json:async () => ({error:'La configuración cambió. Vuelve a intentarlo.'})}
      Object.assign(connection,update,{events_status:update.events_enabled === false ? 'disabled' : 'pending'})
    } else if (path.endsWith('/clients')) response = {clients:[{...connection}]}
    else if (path.endsWith('/senders')) response = {senders:[sender]}
    else if (path.endsWith('/sessions')) response = {sessions:[]}
    else response = {events:[]}
    return {ok:true,status:200,json:async () => ({success:true,...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  const card = within(await screen.findByRole('article'))
  expect(card.getByText('Desactivado')).toBeInTheDocument()
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const editing = within(card.getByRole('form'))
  const checkbox = editing.getByRole('checkbox',{name:'Activar Dot en WhatsApp'})
  expect(checkbox).not.toBeChecked()
  expect(editing.queryByLabelText('Número con código de país')).toBeNull()
  fireEvent.click(checkbox)
  const phone = editing.getByLabelText('Número con código de país')
  expect(editing.getByText(/Solo los números de esta lista/)).toBeInTheDocument()
  expect(checkbox).toHaveAccessibleDescription(/Dot recibirá el número verificado y un identificador de quien lo envió/)
  expect(editing.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  fireEvent.change(phone,{target:{value:sender.phone}})
  expect(phone).toHaveAttribute('aria-invalid','true')
  expect(editing.getByText(/distinto de la línea del asistente/)).toBeInTheDocument()
  expect(editing.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  fireEvent.change(phone,{target:{value:'+1 (202) 555-0199'}})
  expect(editing.getByRole('button',{name:'Guardar cambios'})).toBeEnabled()
  expect(writes).toHaveLength(0)
  fireEvent.click(editing.getByRole('button',{name:'Guardar cambios'}))
  expect(await screen.findByRole('alert')).toHaveTextContent('La configuración cambió')
  expect(phone).toHaveValue('+1 (202) 555-0199')
  expect(card.getByText('Desactivado')).toBeInTheDocument()
  fail = false
  fireEvent.click(editing.getByRole('button',{name:'Guardar cambios'}))
  expect(await card.findByText('Por comprobar')).toBeInTheDocument()
  expect(card.getByText('1 de 20 números autorizados')).toBeInTheDocument()
  expect(card.queryByText('+12025550199')).toBeNull()
  expect(writes).toEqual([
    {events_enabled:true,events_authorized_phones:['+12025550199']},
    {events_enabled:true,events_authorized_phones:['+12025550199']},
  ])
  expect(card.getByText('Envío sin acceso al historial')).toBeInTheDocument()
  expect(card.getByText(/Clarín filtra el remitente antes de notificar a Dot/)).toBeInTheDocument()
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const disable = within(card.getByRole('form'))
  fireEvent.click(disable.getByRole('checkbox',{name:'Activar Dot en WhatsApp'}))
  fireEvent.click(disable.getByRole('button',{name:'Guardar cambios'}))
  expect(await card.findByText('Desactivado')).toBeInTheDocument()
  expect(writes.at(-1)).toEqual({events_enabled:false})
  expect(connection.allow_send).toBe(true)
  expect(connection.send_only).toBe(true)
})

it('keeps a new read-only connection opted out and requires a verified line before opt-in', async () => {
  const sender = {id:'device',epoch_id:'epoch',name:'Asistente',phone:'+12025550101'}
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    const response = path.endsWith('/clients') ? {clients:[]} : path.endsWith('/senders') ? {senders:[sender]} : path.endsWith('/sessions') ? {sessions:[]} : {events:[]}
    return {ok:true,status:200,json:async () => ({success:true,...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  expect(await screen.findByRole('radio',{name:'Gestionar WhatsApp desde ChatGPT'})).toBeChecked()
  const next = () => fireEvent.click(screen.getByRole('button',{name:'Continuar'}))
  const back = () => fireEvent.click(screen.getByRole('button',{name:'Atrás'}))
  next()
  expect(screen.queryByLabelText('Número con código de país')).toBeNull()
  expect(screen.getByLabelText('Línea para consultar por período')).toHaveValue('')
  back()
  fireEvent.click(screen.getByRole('radio',{name:'Hablar con Dot por WhatsApp'}))
  fireEvent.click(screen.getByText('¿Qué le escribo a Dot?'))
  expect(screen.queryByRole('button',{name:'Copiar mensaje'})).toBeNull()
  expect(screen.getByText(/Después de guardar la conexión/)).toBeVisible()
  next()
  expect(screen.getByRole('button',{name:'Continuar'})).toBeDisabled()
  fireEvent.change(screen.getByLabelText('WhatsApp del asistente'),{target:{value:sender.epoch_id}})
  const phone = screen.getByLabelText('Número con código de país')
  fireEvent.change(phone,{target:{value:sender.phone}})
  expect(screen.getByRole('button',{name:'Continuar'})).toBeDisabled()
  fireEvent.change(phone,{target:{value:'+12025550199'}})
  expect(screen.getByRole('button',{name:'Continuar'})).toBeEnabled()
  expect(screen.getByRole('checkbox',{name:/Permitir también la lectura/})).not.toBeChecked()
  expect(screen.getByRole('checkbox',{name:'Responder a menciones en grupos'})).not.toBeChecked()
  next()
  expect(screen.getByText('Envío sin acceso al historial')).toBeVisible()
  back()
  expect(screen.getByLabelText('Número con código de país')).toHaveValue('+12025550199')
  back()
  fireEvent.click(screen.getByRole('radio',{name:'Gestionar WhatsApp desde ChatGPT'}))
  next()
  expect(screen.queryByLabelText('Número con código de país')).toBeNull()
  expect(screen.getByLabelText('Línea para consultar por período')).toHaveValue('')
  next()
  expect(screen.getByText('Solo lectura')).toBeVisible()
  expect(screen.queryByText(/12025550199/)).toBeNull()
})

it('shows event delivery errors without rendering private callback details', async () => {
  const connection: Connection = {
    id:'assistant',name:'Asistente de prueba',status:'active',allow_send:true,send_only:true,
    oauth_redirect_uri:'https://chatgpt.com/connector/oauth/fixture',events_enabled:true,
    events_authorized_phone:'+12025550199',events_status:'error',
    events_last_error:'https://receiver.example/private-callback?secret=hidden',
  }
  vi.stubGlobal('fetch', vi.fn(async (path: string) => {
    const response = path.endsWith('/clients') ? {clients:[connection]} : path.endsWith('/senders') ? {senders:[]} : path.endsWith('/sessions') ? {sessions:[]} : {events:[]}
    return {ok:true,status:200,json:async () => ({success:true,...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  const card = within(await screen.findByRole('article'))
  expect(card.getByText('Error')).toBeInTheDocument()
  expect(card.getByText(/La recepción no está disponible/)).toBeInTheDocument()
  expect(screen.queryByText(/private-callback/)).toBeNull()
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const checkbox = card.getByRole('checkbox',{name:'Activar Dot en WhatsApp'})
  expect(checkbox).toBeChecked()
  expect(checkbox).toBeEnabled()
  fireEvent.click(checkbox)
  expect(card.getByRole('button',{name:'Guardar cambios'})).toBeEnabled()
})

it('keeps the creation draft through failures, posts only once per attempt and checks the correct session', async () => {
  const writes: unknown[] = []
  let client: object | undefined
  let linked = false
  const clipboard = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('navigator', { clipboard: {writeText: clipboard} })
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === 'POST') {
      const body = JSON.parse(String(init.body))
      writes.push(body)
      if (writes.length === 1) return {ok:false,status:409,json:async () => ({error:'Intenta con otro nombre.'})}
      client = {...body, id:'created',oauth_client_id:'oauth-id',status:'active'}
      return {ok:true,status:201,json:async () => ({success:true,client})}
    }
    const sessions = [{id:'x',client_id:linked ? 'created' : 'other',status:'active',client_name:'Test',last_seen_at:'2026-01-01'}]
    const response = path.endsWith('/clients') ? {clients:client ? [client] : []} : path.endsWith('/senders') ? {senders:[]} : path.endsWith('/sessions') ? {sessions} : {events:[]}
    return {ok:true,status:200,json:async () => ({success:true,...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  fireEvent.click(await screen.findByRole('button',{name:'Continuar'}))
  fireEvent.click(screen.getByRole('button',{name:'Continuar'}))
  expect(screen.getByText(/Entorno de prueba/)).toBeVisible()
  fireEvent.change(screen.getByLabelText('Nombre de la conexión'), {target:{value:'Test'}})
  fireEvent.change(screen.getByLabelText('URL de retorno de ChatGPT'), {target:{value:'https://example.com'}})
  const create = screen.getByRole('button',{name:'Crear conexión'})
  expect(create).toBeDisabled()
  fireEvent.click(screen.getByRole('button',{name:'Usar URL de ejemplo'}))
  fireEvent.click(create)
  expect(await screen.findByRole('alert')).toHaveTextContent('Intenta con otro nombre.')
  expect(screen.getByLabelText('Nombre de la conexión')).toHaveValue('Test')
  fireEvent.click(create)
  fireEvent.click(create)
  expect(await screen.findByText('Sin sesión de ChatGPT')).toBeVisible()
  expect(writes).toHaveLength(2)
  expect(writes[1]).toMatchObject({allow_send:false,events_enabled:false,events_authorized_phones:[],file_download_mode:'restricted'})
  fireEvent.click(screen.getByRole('button',{name:'Copiar ID de cliente'}))
  expect(await screen.findByText('Copiado')).toBeVisible()
  expect(clipboard).toHaveBeenCalledWith('oauth-id')
  linked = true
  fireEvent.click(screen.getByRole('button',{name:'Comprobar sesión'}))
  expect(await screen.findByText('ChatGPT conectado')).toBeVisible()
})

it('lets an administrator use the current assistant without creating another client', async () => {
  const sender = {id:'device',epoch_id:'epoch',name:'Asistente',phone:'+12025550101'}
  const client = {id:'a',name:'Dot QA',oauth_redirect_uri:'https://chatgpt.com/connector/oauth/test',status:'active',allow_send:true,send_only:true,sender_device_id:'device',sender_epoch_id:'epoch'}
  const fetcher = vi.fn(async (path: string, init: RequestInit) => {
    const response = path.endsWith('/clients') ? {clients:[client]} : path.endsWith('/senders') ? {senders:[sender]} : path.endsWith('/sessions') ? {sessions:[]} : {events:[]}
    return {ok:true,status:200,json:async () => ({success:true,...response})}
  })
  vi.stubGlobal('fetch', fetcher)
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  fireEvent.click(await screen.findByRole('button',{name:'Activar Dot'}))
  expect(screen.getByLabelText('Enviar desde')).toHaveValue('epoch')
  expect(screen.getByRole('checkbox',{name:'Activar Dot en WhatsApp'})).toBeChecked()
  expect(screen.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  expect(fetcher.mock.calls.every(([,init]) => init.method === 'GET')).toBe(true)
})

async function existingAssistant(phones: string[], history = false) {
  const sender = {id:'line', epoch_id:'e1', name:'Asistente QA', phone:'+12025550101'}
  const connection: Connection = {
    id:'example', name:'Dot demo', status:'active', oauth_redirect_uri:'https://chatgpt.com/connector/oauth/test',
    sender_device_id:sender.id, sender_epoch_id:sender.epoch_id, sender_phone:sender.phone, allow_send:true, send_only:!history,
    events_enabled:true, events_status:'active', events_revision:3, events_authorized_phones:phones,
  }
  const writes: object[] = []
  const fixture = { connection, writes, unavailable: false }
  vi.stubGlobal('fetch', vi.fn(async (path:string, init:RequestInit) => {
    let response = {}
    if (init.method === 'PATCH') {
      const patch = JSON.parse(String(init.body))
      writes.push(patch)
      Object.assign(connection, patch, {events_status:patch.events_enabled === false ? 'disabled' : 'pending', events_revision:4})
    } else if (path.endsWith('/clients')) {
      if (fixture.unavailable) return {ok:false, status:503, json:async () => ({})}
      response = {clients:[{...connection}]}
    } else if (path.endsWith('/senders')) response = {senders:[sender]}
    else if (path.endsWith('/sessions')) response = {sessions:[{id:'s1', client_id:'example', status:'active', last_seen_at:'2026-01-01'}]}
    else response = {events:[]}
    return {ok:true, status:200, json:async () => ({success:true,...response})}
  }))
  render(<AccountMCPPanel accountName="Prueba" accountId="test-account" />)
  return {fixture, card:within(await screen.findByRole('article', {name:'Dot demo'}))}
}

it('summarizes the authorized list without exposing numbers and separates help and destructive actions', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  expect(card.getByText('ChatGPT conectado')).toBeVisible()
  expect(card.getByText('Activo')).toBeVisible()
  expect(card.getByText('2 de 20 números autorizados')).toBeVisible()
  expect(card.getByText('Solo respuestas en el chat de origen')).toBeVisible()
  expect(card.queryByText(/1202555011[12]/)).toBeNull()
  expect(card.queryByRole('region',{name:'Guía de Dot'})).toBeNull()
  expect(card.queryByRole('button',{name:'Revocar'})).toBeNull()
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  expect(card.getByRole('region',{name:'Guía de Dot'})).toBeVisible()
  expect(card.getByText(/Hola, Dot/)).toBeVisible()
  const options = card.getByRole('button',{name:'Más opciones'})
  fireEvent.click(options)
  expect(card.queryByRole('region',{name:'Guía de Dot'})).toBeNull()
  fireEvent.click(card.getByRole('button',{name:'Revocar'}))
  const revoke = card.getByRole('button',{name:'Confirmar revocación'})
  fireEvent.keyDown(revoke,{key:'Escape'})
  expect(options).toHaveFocus()
  expect(revoke).not.toBeInTheDocument()
  expect(fixture.writes).toHaveLength(0)
})

it('requires a confirmed change from existing history access to shared Dot and then shows one renewal guide', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111'], true)
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  expect(form.getByRole('checkbox',{name:'Consultar chats'})).toBeChecked()
  const save = form.getByRole('button',{name:'Guardar cambios'})
  const phone = form.getByLabelText('Número con código de país')
  fireEvent.change(phone,{target:{value:'+1 202 555 0112'}})
  expect(form.queryByRole('checkbox',{name:'Consultar chats'})).toBeNull()
  expect(form.getByText(/Se cerrarán las sesiones actuales/)).toBeVisible()
  expect(save).toBeDisabled()
  fireEvent.click(form.getByRole('checkbox',{name:'Confirmo el cambio de permisos'}))
  expect(save).toBeEnabled()
  fireEvent.change(phone,{target:{value:'+1 202 555 0113'}})
  expect(save).toBeDisabled()
  fireEvent.click(form.getByRole('checkbox',{name:'Confirmo el cambio de permisos'}))
  fireEvent.click(save)
  fireEvent.click(save)
  expect(await card.findByText('2 de 20 números autorizados')).toBeVisible()
  expect(card.getByRole('button',{name:'Copiar mensaje'})).toBeEnabled()
  expect(card.getByText(/una vez para toda la lista/)).toBeVisible()
  expect(fixture.writes).toEqual([{
    events_revision:3, events_authorized_phones:['+12025550111', '+12025550113'],
    allow_send:true,send_only:true,sender_device_id:'line',sender_epoch_id:'e1',
  }])
})

it.each(['remove', 'disable'])('requires consent before restoring direct sending for a shared connection (%s)', async choice => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  if (choice === 'remove') fireEvent.click(form.getByRole('button',{name:'Quitar +12025550112'}))
  else fireEvent.click(form.getByRole('checkbox',{name:'Activar Dot en WhatsApp'}))
  const save = form.getByRole('button',{name:'Guardar cambios'})
  expect(save).toBeDisabled()
  expect(form.getByText(/podrá iniciar envíos a otros destinatarios/)).toBeVisible()
  fireEvent.click(form.getByRole('checkbox',{name:'Confirmo el cambio de permisos'}))
  fireEvent.click(save)
  expect(await card.findByText(choice === 'remove' ? '1 de 20 números autorizados' : 'Desactivado')).toBeVisible()
  expect(fixture.writes).toEqual([choice === 'remove'
    ? { events_revision:3, events_authorized_phones:['+12025550111'] }
    : { events_revision:3, events_enabled:false }])
})

it('offers the revised Dot instructions after a profile-only edit without changing the authorized numbers', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  fireEvent.change(form.getByLabelText('Nombre del integrante 2'), {target:{value:'María'}})
  fireEvent.change(form.getByLabelText('Correo del integrante 2'), {target:{value:'maria@example.org'}})
  expect(card.queryByRole('button',{name:'Copiar mensaje'})).toBeNull()
  fireEvent.click(form.getByRole('button',{name:'Guardar cambios'}))
  fireEvent.click(await card.findByRole('button',{name:'Ver mensaje'}))
  expect(card.getByText(/DIRECTORIO GUARDADO/)).toHaveTextContent(/12025550112.*María.*maria@example.org/)
  expect(fixture.writes).toHaveLength(1)
  expect(fixture.writes[0]).not.toHaveProperty('events_authorized_phones')
})

it('renews changes inside a shared list without expanding permissions and prevents edits until a failed refresh recovers', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  fireEvent.change(form.getByLabelText('Número con código de país'),{target:{value:'+12025550113'}})
  expect(form.queryByRole('checkbox',{name:'Confirmo el cambio de permisos'})).toBeNull()
  fixture.unavailable = true
  fireEvent.click(form.getByRole('button',{name:'Guardar cambios'}))
  expect(await screen.findByText(/última información disponible/)).toHaveAttribute('role', 'alert')
  expect(card.queryByRole('button',{name:'Copiar mensaje'})).toBeNull()
  expect(card.getByRole('button',{name:'Comprobar suscripción'})).toBeEnabled()
  expect(card.queryByText(/Hola, Dot/)).toBeNull()
  expect(card.getByRole('button',{name:'Editar'})).toBeDisabled()
  fixture.unavailable = false
  fireEvent.click(screen.getByRole('button',{name:'Actualizar'}))
  expect(await card.findByText('3 de 20 números autorizados')).toBeVisible()
  expect(card.getByRole('button',{name:'Editar'})).toBeEnabled()
  expect(fixture.writes).toEqual([{events_revision:3,events_authorized_phones:['+12025550111','+12025550112','+12025550113']}])
})

it('protects edits against a newer server revision and requires detaching a dirty draft before leaving', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  const edit = card.getByRole('button',{name:'Editar'})
  fireEvent.click(edit)
  const form = within(card.getByRole('form'))
  const phone = form.getByLabelText('Número con código de país')
  fireEvent.change(phone,{target:{value:'+12025550113'}})
  fireEvent.keyDown(phone,{key:'Escape'})
  fireEvent.click(form.getByRole('button',{name:'Seguir editando'}))
  expect(phone).toHaveValue('+12025550113')
  fixture.connection.events_revision = 4
  fireEvent.click(screen.getByRole('button',{name:'Actualizar'}))
  expect(await form.findByRole('alert')).toHaveTextContent('Otra sesión cambió esta conexión')
  expect(form.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  fireEvent.click(form.getByRole('button',{name:'Cancelar'}))
  expect(card.getByRole('button',{name:'Editar'})).toHaveFocus()
  expect(fixture.writes).toHaveLength(0)
})

it('enables group mentions with only one authorized number after confirming the reply restriction', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111'], true)
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  const toggle = form.getByRole('checkbox',{name:'Responder a menciones en grupos'})
  expect(toggle).not.toBeChecked()
  fireEvent.click(toggle)
  expect(form.getByText(/Todos los miembros verán la respuesta/)).toBeVisible()
  expect(form.queryByRole('checkbox',{name:'Consultar chats'})).toBeNull()
  expect(form.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  fireEvent.click(form.getByRole('checkbox',{name:'Confirmo el cambio de permisos'}))
  fireEvent.click(form.getByRole('button',{name:'Guardar cambios'}))
  expect(await card.findByText('Menciones en grupos')).toBeVisible()
  expect(card.getByText('Solo respuestas en el chat de origen')).toBeVisible()
  fireEvent.click(card.getByRole('button', {name:'Ver mensaje'}))
  expect(card.getByText(/Responde en el mismo grupo citando el mensaje/)).toBeVisible()
  expect(fixture.writes).toEqual([{
    events_revision:3, events_group_mentions:true,
    allow_send:true,send_only:true,sender_device_id:'line',sender_epoch_id:'e1',
  }])
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  fireEvent.click(card.getByRole('checkbox',{name:'Responder a menciones en grupos'}))
  expect(card.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  expect(card.getByText(/podrá iniciar envíos a otros destinatarios/)).toBeVisible()
})

it('asks to renew Dot once for group mentions without broadening permissions in an existing shared list', async () => {
  const {card,fixture} = await existingAssistant(['+12025550111', '+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  fireEvent.click(card.getByRole('checkbox',{name:'Responder a menciones en grupos'}))
  expect(card.queryByRole('checkbox',{name:'Confirmo el cambio de permisos'})).toBeNull()
  fireEvent.click(card.getByRole('button',{name:'Guardar cambios'}))
  expect(await card.findByText('Menciones en grupos')).toBeVisible()
  expect(card.getByText(/una vez para toda la lista/)).toBeVisible()
  expect(fixture.writes).toEqual([{events_revision:3,events_group_mentions:true}])
})

it('rechecks Dot even when the status is unchanged and recovers from a failed read without any writes', async () => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  const check = () => fireEvent.click(card.getByRole('button',{name:'Comprobar suscripción'}))
  fixture.connection.events_check = {
    state:'active', checked_at:'2026-12-14T17:00:00Z', expires_at:'2026-12-15T11:00:00Z',
    last_delivered_at:'2026-12-14T16:00:00Z',
  }
  check()
  expect(await card.findByRole('status')).toHaveTextContent(/Comprobado el .*Activo.*Vigente hasta .*ChatGPT aceptó.*no confirma que Dot haya respondido/)
  fixture.unavailable = true
  check()
  expect(await card.findByRole('alert')).toHaveTextContent(/No pudimos actualizar/)
  expect(card.queryByRole('status')).toBeNull()
  expect(card.queryByText(/Hola, Dot/)).toBeNull()
  fixture.unavailable = false
  fixture.connection.events_check = { state:'offline', checked_at:'2026-12-14T17:30:00Z' }
  fixture.connection.events_status = 'pending'
  check()
  expect(await card.findByRole('status')).toHaveTextContent(/Comprobado el .*WhatsApp desconectado/)
  expect(card.getByText('Dot sigue vinculado')).toBeVisible()
  expect(card.queryByRole('button', {name:'Copiar mensaje'})).toBeNull()
  expect(fixture.writes).toEqual([])
})

it('reconciles a mismatched subscription on return, failed refresh and recovery without writes', async () => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  fixture.connection.chatgpt_connected = true
  fixture.connection.events_status = 'pending'
  fixture.connection.events_check = {state:'session_mismatch', checked_at:'2026-12-17T18:00:00Z'}
  fireEvent(document, new Event('visibilitychange'))
  expect(await card.findByText('Suscripción en otra sesión')).toBeVisible()
  expect(card.getByText('ChatGPT conectado')).toBeVisible()
  expect(card.queryByText(/Hola, Dot|Suscripción activa/)).toBeNull()
  const check = card.getByRole('button',{name:'Comprobar suscripción'})
  fixture.unavailable = true
  fireEvent.click(check)
  expect(await card.findByText('Sin verificar')).toBeVisible()
  expect(card.queryByText('Reconectar')).toBeNull()
  fixture.unavailable = false
  fixture.connection.events_check = {state:'active', checked_at:'2026-12-17T18:01:00Z'}
  fireEvent.click(check)
  expect(await card.findByText('Activo')).toBeVisible()
  expect(card.getByText(/Hola, Dot/)).toBeVisible()
  expect(card.queryByText(/sesión anterior|Suscripción en otra sesión/)).toBeNull()
  expect(fixture.writes).toEqual([])
})

it('rereads Dot at the server deadline, follows a renewal and explains expiry without changing access', async () => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  vi.useFakeTimers()
  vi.setSystemTime(new Date('2030-01-01T00:00:00Z'))
  fixture.connection.chatgpt_connected = true
  fixture.connection.events_check = {state:'active', checked_at:'2026-12-14T04:57:20Z', expires_at:'2026-12-14T04:57:23Z'}
  await act(async () => { fireEvent.click(card.getByRole('button',{name:'Comprobar suscripción'})) })
  const calls = () => vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith('/clients')).length
  const baseline = calls()
  fixture.connection.events_check = {state:'active', checked_at:'2026-12-14T04:57:24Z', expires_at:'2026-12-14T04:57:30Z'}
  await act(() => vi.advanceTimersByTimeAsync(2900))
  expect(calls()).toBe(baseline)
  await act(() => vi.advanceTimersByTimeAsync(600))
  expect(calls()).toBe(baseline + 1)
  expect(card.getByText(/Suscripción activa/)).toBeVisible()
  fixture.connection.events_check = {state:'expired', checked_at:'2026-12-14T04:57:31Z', expires_at:'2026-12-14T04:57:30Z'}
  await act(() => vi.advanceTimersByTimeAsync(6500))
  expect(card.getByText(/La tarea de ChatGPT puede seguir activa/)).toBeVisible()
  expect(card.queryByText(/Complementos de ChatGPT/)).toBeNull()
  expect(card.queryByText(/Hola, Dot/)).toBeNull()
  await act(() => vi.advanceTimersByTimeAsync(60000))
  expect(calls()).toBe(baseline + 2)
  expect(fixture.writes).toEqual([])
})

it.each(['offline', 'session_mismatch'] as const)('defers %s expiry checks until editing ends and stops after a failed read', async state => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  vi.useFakeTimers()
  fixture.connection.events_check = {state, checked_at:'2026-12-14T04:57:20Z', expires_at:'2026-12-14T04:57:23Z'}
  await act(async () => { fireEvent.click(screen.getByRole('button',{name:'Actualizar'})) })
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const count = vi.mocked(fetch).mock.calls.length
  fixture.unavailable = true
  await act(() => vi.advanceTimersByTimeAsync(6000))
  expect(vi.mocked(fetch).mock.calls).toHaveLength(count)
  fireEvent.click(card.getByRole('button',{name:'Cancelar'}))
  await act(() => vi.advanceTimersByTimeAsync(100))
  expect(screen.getByRole('alert')).toHaveTextContent(/última información disponible/)
  const failed = vi.mocked(fetch).mock.calls.length
  await act(() => vi.advanceTimersByTimeAsync(10000))
  expect(vi.mocked(fetch).mock.calls).toHaveLength(failed)
  expect(fixture.writes).toEqual([])
})

it('uses effective ChatGPT access over a stale session row and rechecks on return from ChatGPT', async () => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  fixture.connection.chatgpt_connected = false
  fixture.connection.events_check = {state:'permission', checked_at:'2026-12-14T17:30:00Z'}
  fireEvent(document, new Event('visibilitychange'))
  expect(await card.findByText('Sin sesión de ChatGPT')).toBeVisible()
  expect(card.getByText(/No hay una sesión activa/)).toBeVisible()
  expect(card.queryByText(/Hola, Dot/)).toBeNull()
  expect(fixture.writes).toEqual([])
})

it('a failed general refresh leaves the open guide retryable without stale assurance', async () => {
  const {card,fixture} = await existingAssistant(['+12025550112'])
  fireEvent.click(card.getByRole('button',{name:'Probar Dot'}))
  fixture.unavailable = true
  fireEvent.click(screen.getByRole('button',{name:'Actualizar'}))
  expect(await card.findByText('Sin verificar')).toBeVisible()
  expect(card.queryByText(/Suscripción activa/)).toBeNull()
  expect(card.queryByText('Comprobando…')).toBeNull()
  fixture.unavailable = false
  fireEvent.click(card.getByRole('button',{name:'Comprobar suscripción'}))
  expect(await card.findByRole('status')).toHaveTextContent(/Comprobado el .*Activo/)
  expect(fixture.writes).toEqual([])
})

it('requires an explicit line selection and acknowledgement before moving Dot to a new binding', async () => {
  const {fixture, card} = await existingAssistant(['+12025550112'])
  fixture.connection.sender_device_id = 'retired'
  fixture.connection.sender_epoch_id = 'previous'
  fixture.connection.chatgpt_connected = true
  fixture.connection.events_check = {state:'replaced',checked_at:'2026-12-17T18:00:00Z'}
  fireEvent.click(screen.getByRole('button',{name:'Actualizar'}))
  expect(await card.findByText('Línea revinculada')).toBeVisible()
  expect(card.getByText('ChatGPT conectado')).toBeVisible()
  expect(card.getByText(/Dot no recibe mensajes/)).toBeVisible()
  fireEvent.click(card.getByRole('button',{name:'Revisar Dot'}))
  expect(card.queryByText(/Vuelve a conectarla|Hola, Dot/)).toBeNull()
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const form = within(card.getByRole('form'))
  const select = form.getByLabelText('Enviar desde')
  const save = form.getByRole('button',{name:'Guardar cambios'})
  expect(select).toHaveValue('previous')
  expect(save).toBeDisabled()
  fireEvent.change(select,{target:{value:'e1'}})
  expect(form.getByText(/entregas pendientes/)).toBeVisible()
  expect(save).toBeDisabled()
  fireEvent.click(form.getByRole('checkbox',{name:'Confirmo el cambio de línea'}))
  expect(fixture.writes).toEqual([])
  expect(save).toBeEnabled()
  fireEvent.click(save)
  await waitFor(() => expect(fixture.writes).toEqual([{allow_send:true, send_only:true,
    sender_device_id:'line', sender_epoch_id:'e1', events_revision:3}]))
})

it('requires fresh confirmation for changes, shows pending consent until verified and protects stale revisions', async () => {
  const client: Connection = {
    id: 'contacts', name: 'Datos QA', status: 'active', allow_send: false, oauth_redirect_uri: '',
    contact_tools: [], contact_revision: 5, contacts_connected: false, chatgpt_connected: true,
  }
  const changes: object[] = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === 'PATCH') {
      const body = JSON.parse(String(init.body))
      changes.push(body)
      Object.assign(client, { contact_tools: body.contact_tools, contact_revision: 6 })
    }
    return { ok: true, status: 200, json: async () => ({ success: true, clients: [{ ...client }], sessions: [], senders: [], events: [] }) }
  }))
  render(<AccountMCPPanel accountName="QA" accountId="test-account" />)
  const card = within(await screen.findByRole('article', { name: 'Datos QA' }))
  const edit = () => fireEvent.click(card.getByRole('button', { name: 'Editar' }))
  edit()
  fireEvent.click(card.getByRole('button', { name: /Contactos de Clarín/ }))
  const save = card.getByRole('button', { name: 'Guardar cambios' })
  fireEvent.click(card.getByRole('checkbox', { name: 'Crear etiquetas' }))
  expect(save).toBeDisabled()
  const confirm = card.getByRole('checkbox', { name: 'Confirmo el cambio de permisos' })
  fireEvent.click(confirm)
  expect(save).toBeEnabled()
  fireEvent.click(card.getByRole('checkbox', { name: 'Añadir observaciones' }))
  expect(confirm).not.toBeChecked()
  expect(save).toBeDisabled()
  fireEvent.click(confirm)
  expect(changes).toEqual([])
  fireEvent.click(save)
  const review = await card.findByRole('button', { name: 'Autorizar Contactos' })
  await waitFor(() => expect(review).toBeEnabled())
  expect(changes).toEqual([{ contact_tools: ['create_contact_tag', 'add_contact_observation'], contact_revision: 5 }])
  expect(card.getByText(/Por autorizar/)).toBeVisible()
  fireEvent.click(review)
  expect(card.getByText('mcp:read mcp:contacts')).toBeVisible()
  expect(card.getByText(/Reconecta el complemento/)).toBeVisible()
  client.contacts_connected = true
  fireEvent.click(screen.getByRole('button', { name: 'Comprobar sesión' }))
  expect(await card.findByText(/· Autorizado/)).toBeVisible()
  edit()
  fireEvent.click(card.getByRole('button', { name: /Contactos de Clarín/ }))
  const tag = card.getByRole('checkbox', { name: 'Crear etiquetas' })
  expect(tag).toBeChecked()
  fireEvent.click(tag)
  client.contact_revision = 7
  fireEvent.click(screen.getByRole('button', { name: 'Actualizar' }))
  expect(await card.findByRole('alert')).toHaveTextContent('Otra sesión cambió esta conexión')
  expect(card.getByRole('button', { name: 'Guardar cambios' })).toBeDisabled()
  expect(changes).toHaveLength(1)
})

it('keeps three independent contacts-only connections and edits just one without WhatsApp controls', async () => {
  const clients = ['Ventas', 'Lectura', 'Seguimiento'].map((name, index) => ({
    id: 'contact-' + index, name, status: 'active', allow_send: false, oauth_redirect_uri: '',
    contacts_only: true, contact_tools: ['create_contact'], contact_revision: 3, events_revision: 4,
    contacts_connected: index !== 1, chatgpt_connected: index !== 1,
  }))
  const changes: object[] = []
  vi.stubGlobal('fetch', vi.fn(async (path: string, init: RequestInit) => {
    if (init.method === 'PATCH') {
      const body = JSON.parse(String(init.body))
      changes.push({ path, body })
      clients[1] = { ...clients[1], contact_tools: body.contact_tools, contact_revision: 4 }
    }
    return { ok: true, status: 200, json: async () => ({ success: true, clients, sessions: [], senders: [], events: [] }) }
  }))
  render(<AccountMCPPanel accountName="QA" accountId="test-account" />)
  const card = within(await screen.findByRole('article', { name: 'Lectura' }))
  expect(screen.getAllByText('Solo Contactos de Clarín')).toHaveLength(3)
  expect(screen.getAllByText('ChatGPT conectado')).toHaveLength(2)
  fireEvent.click(card.getByRole('button', { name: 'Autorizar Contactos' }))
  expect(card.getByText('mcp:contacts')).toBeVisible()
  expect(card.getByText(/Solo enuméralas/)).toBeVisible()
  expect(card.queryByText(/WhatsApp|tres chats/)).toBeNull()
  fireEvent.click(card.getByRole('button', { name: 'Editar' }))
  expect(card.queryByRole('combobox')).toBeNull()
  expect(card.queryByRole('checkbox', { name: /chats|Dot|Enviar mensajes/ })).toBeNull()
  fireEvent.click(card.getByRole('button', { name: 'Limpiar' }))
  const save = card.getByRole('button', { name: 'Guardar cambios' })
  expect(save).toBeDisabled()
  fireEvent.click(card.getByRole('checkbox', { name: 'Ver la ficha y sus etiquetas' }))
  expect(save).toBeDisabled()
  fireEvent.click(card.getByRole('checkbox', { name: 'Confirmo el cambio de permisos' }))
  fireEvent.click(save)
  await waitFor(() => expect(changes).toEqual([{ path: '/api/settings/mcp/clients/contact-1', body: {
    contact_tools: ['get_contact'], contact_revision: 3,
  } }]))
  expect(await card.findByText(/1 consulta/)).toBeVisible()
  expect(screen.getAllByText(/1 permiso de cambio/)).toHaveLength(2)
})
