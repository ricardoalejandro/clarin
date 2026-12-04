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
