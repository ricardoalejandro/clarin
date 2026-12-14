import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { MCPWizard } from './MCPWizard'

afterEach(cleanup)

const line = { id: 'device', epoch_id: 'epoch', name: 'Pruebas', phone: '+12025550100' }
const people = Array.from({ length: 20 }, (_, i) => '+120255501' + (10 + i))
const next = () => screen.getByRole('button', { name: 'Continuar' })
const group = () => screen.getByRole('checkbox', { name: 'Responder a menciones en grupos' })
const input = () => screen.getByLabelText('Número con código de país')
const add = () => screen.getByRole('button', { name: 'Añadir número' })
const fill = (value: string) => fireEvent.change(input(), { target: { value } })

function start(dot = true) {
  const onCreate = vi.fn()
  render(<MCPWizard senders={[line]} senderListAvailable hasAssistant={false} locked={false} onCreate={onCreate}/>)
  expect(screen.getAllByRole('radio')).toHaveLength(2)
  if (dot) fireEvent.click(screen.getByRole('radio', { name: 'Hablar con Dot por WhatsApp' }))
  fireEvent.click(next())
  if (dot) fireEvent.change(screen.getByLabelText('WhatsApp del asistente'), { target: { value: line.epoch_id } })
  return onCreate
}

function create() {
  fireEvent.click(next())
  fireEvent.change(screen.getByLabelText('Nombre de la conexión'), { target: { value: 'Conexión de prueba' } })
  fireEvent.change(screen.getByLabelText('URL de retorno de ChatGPT'), { target: { value: 'https://chatgpt.com/connector/oauth/demo' } })
  fireEvent.click(screen.getByRole('button', { name: 'Crear conexión' }))
}

it('keeps ChatGPT read and send choices independent and never submits a missing grant', () => {
  const onCreate = start(false)
  const read = screen.getByRole('checkbox', { name: 'Consultar chats' })
  const send = screen.getByRole('checkbox', { name: 'Enviar mensajes' })
  expect(read).toBeChecked()
  expect(send).not.toBeChecked()
  fireEvent.click(read)
  expect(next()).toBeDisabled()
  fireEvent.click(send)
  expect(next()).toBeDisabled()
  fireEvent.change(screen.getByLabelText('Enviar desde'), { target: { value: line.epoch_id } })
  expect(next()).toBeEnabled()
  fireEvent.click(read)
  expect(send).toBeChecked()
  fireEvent.click(read)
  create()
  expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({
    allow_send: true, send_only: true, events_enabled: false, events_authorized_phones: [],
  }))
})

it('stages twenty pasted numbers, shows validation and supports removal without an intermediate save', () => {
  const onCreate = start()
  expect(group()).not.toBeChecked()
  expect(next()).toBeDisabled()
  fireEvent.paste(input(), { clipboardData: { getData: () => [...people, '+12025550199'].join('\r\n') } })
  expect(screen.getByText(/Se admiten hasta 20/)).toBeVisible()
  expect(next()).toBeDisabled()
  fill('')
  fireEvent.paste(input(), { clipboardData: { getData: () => people.join('\n') } })
  fireEvent.click(add())
  expect(screen.getByText('20 de 20')).toBeVisible()
  expect(input()).toBeDisabled()
  expect(add()).toBeDisabled()
  expect(screen.queryByRole('checkbox', { name: /lectura del historial/ })).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Quitar ' + people[0] }))
  expect(screen.getByText('19 de 20')).toBeVisible()
  expect(input()).toBeEnabled()
  fill('+1 (202) 555-0111')
  expect(screen.getByText(/Quita el duplicado/)).toBeVisible()
  expect(next()).toBeDisabled()
  fill(people[0])
  fireEvent.keyDown(input(), { key: 'Enter' })
  expect(input()).toHaveValue('')
  expect(onCreate).not.toHaveBeenCalled()
  create()
  expect(onCreate).toHaveBeenCalledTimes(1)
  expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({
    allow_send: true, send_only: true, events_enabled: true, events_authorized_phones: people,
  }))
  expect(onCreate.mock.calls[0][0]).not.toHaveProperty('events_group_mentions')
})

it('only grants group mentions explicitly and removes general history for group replies', () => {
  const onCreate = start()
  fill(people[0])
  const history = () => screen.queryByRole('checkbox', { name: /lectura del historial/ })
  fireEvent.click(history()!)
  fireEvent.click(group())
  expect(history()).toBeNull()
  expect(group()).toHaveAccessibleDescription(/grupos habilitados/)
  expect(screen.getByText(/Todos los miembros verán/)).toBeVisible()
  fireEvent.click(group())
  expect(history()).not.toBeChecked()
  fireEvent.click(group())
  fireEvent.click(add())
  expect(group()).toBeChecked()
  create()
  expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({
    allow_send: true, send_only: true, events_enabled: true, events_authorized_phones: [people[0]], events_group_mentions: true,
  }))
})

it('separates a Dot draft from a new read-only connection', () => {
  const onCreate = start()
  fill(people[0])
  fireEvent.click(group())
  fireEvent.click(screen.getByRole('button', { name: 'Atrás' }))
  fireEvent.click(screen.getByRole('radio', { name: 'Gestionar WhatsApp desde ChatGPT' }))
  fireEvent.click(next())
  create()
  expect(onCreate).toHaveBeenCalledWith(expect.objectContaining({
    events_enabled: false, events_authorized_phones: [], allow_send: false,
  }))
  expect(onCreate.mock.calls[0][0]).not.toHaveProperty('events_group_mentions')
})
