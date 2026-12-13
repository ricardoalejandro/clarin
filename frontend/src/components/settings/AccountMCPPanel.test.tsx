import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AccountMCPPanel from './AccountMCPPanel'
import type { Connection } from './accountMCP'

vi.mock('@/lib/authScope', () => ({
  getAuthScope: () => 'test-account',
  isAuthIdentityChanging: () => false,
  subscribeAuthScope: () => () => {},
}))

afterEach(() => { cleanup(); vi.unstubAllGlobals() })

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
  expect(card.queryByText('Descarga de confianza')).toBeNull()
  fail = false
  fireEvent.click(editing.getByRole('button', {name:'Guardar cambios'}))
  expect(await card.findByText('Descarga de confianza')).toBeInTheDocument()
  expect(writes).toEqual([{file_download_mode:'trusted'}, {file_download_mode:'trusted'}])
  fireEvent.click(card.getByRole('button', {name:'Editar'}))
  const restore = within(card.getByRole('form'))
  fireEvent.change(restore.getByLabelText('Modo de descarga'), {target:{value:'restricted'}})
  expect(restore.getByRole('textbox')).toHaveValue('https://files.example.com')
  fireEvent.click(restore.getByRole('button', {name:'Guardar cambios'}))
  await waitFor(() => expect(card.queryByText('Descarga de confianza')).toBeNull())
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
  const checkbox = editing.getByRole('checkbox',{name:'Recibir mis mensajes en Dot'})
  expect(checkbox).not.toBeChecked()
  expect(editing.queryByLabelText('Número autorizado')).toBeNull()
  fireEvent.click(checkbox)
  const phone = editing.getByLabelText('Número autorizado')
  expect(editing.getByText(/Clarín verifica el número antes/)).toBeInTheDocument()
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
  expect(await card.findByText('Pendiente de vincular')).toBeInTheDocument()
  expect(card.getByText('+12025550199')).toBeInTheDocument()
  expect(writes).toEqual([
    {events_enabled:true,events_authorized_phone:'+12025550199'},
    {events_enabled:true,events_authorized_phone:'+12025550199'},
  ])
  expect(card.getByText('Envío sin acceso al historial')).toBeInTheDocument()
  expect(card.getByText(/Clarín filtra el remitente antes de notificar a Dot/)).toBeInTheDocument()
  fireEvent.click(card.getByRole('button',{name:'Editar'}))
  const disable = within(card.getByRole('form'))
  fireEvent.click(disable.getByRole('checkbox',{name:'Recibir mis mensajes en Dot'}))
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
  expect(await screen.findByRole('radio',{name:'Consultar mis chats'})).toBeChecked()
  const next = () => fireEvent.click(screen.getByRole('button',{name:'Continuar'}))
  const back = () => fireEvent.click(screen.getByRole('button',{name:'Atrás'}))
  next()
  expect(screen.queryByLabelText('Tu número con código de país')).toBeNull()
  expect(screen.getByLabelText('Línea para consultar por período')).toHaveValue('')
  back()
  fireEvent.click(screen.getByRole('radio',{name:'Hablar con Dot por WhatsApp'}))
  fireEvent.click(screen.getByText('¿Qué le escribo a Dot?'))
  expect(screen.getByRole('button',{name:'Copiar mensaje'})).toBeVisible()
  next()
  expect(screen.getByRole('button',{name:'Continuar'})).toBeDisabled()
  fireEvent.change(screen.getByLabelText('WhatsApp del asistente'),{target:{value:sender.epoch_id}})
  const phone = screen.getByLabelText('Tu número con código de país')
  fireEvent.change(phone,{target:{value:sender.phone}})
  expect(screen.getByRole('button',{name:'Continuar'})).toBeDisabled()
  fireEvent.change(phone,{target:{value:'+12025550199'}})
  expect(screen.getByRole('button',{name:'Continuar'})).toBeEnabled()
  expect(screen.getByRole('checkbox')).not.toBeChecked()
  next()
  expect(screen.getByText('Envío sin acceso al historial')).toBeVisible()
  back()
  expect(screen.getByLabelText('Tu número con código de país')).toHaveValue('+12025550199')
  back()
  fireEvent.click(screen.getByRole('radio',{name:'Consultar mis chats'}))
  next()
  expect(screen.queryByLabelText('Tu número con código de país')).toBeNull()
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
  const checkbox = card.getByRole('checkbox',{name:'Recibir mis mensajes en Dot'})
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
  expect(await screen.findByText('Sin sesión activa')).toBeVisible()
  expect(writes).toHaveLength(2)
  expect(writes[1]).toMatchObject({allow_send:false,events_enabled:false,events_authorized_phone:'',file_download_mode:'restricted'})
  fireEvent.click(screen.getByRole('button',{name:'Copiar ID de cliente'}))
  expect(await screen.findByText('Copiado')).toBeVisible()
  expect(clipboard).toHaveBeenCalledWith('oauth-id')
  linked = true
  fireEvent.click(screen.getByRole('button',{name:'Comprobar sesión'}))
  expect(await screen.findByText('Con sesión activa')).toBeVisible()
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
  expect(screen.getByRole('checkbox',{name:'Recibir mis mensajes en Dot'})).toBeChecked()
  expect(screen.getByRole('button',{name:'Guardar cambios'})).toBeDisabled()
  expect(fetcher.mock.calls.every(([,init]) => init.method === 'GET')).toBe(true)
})
