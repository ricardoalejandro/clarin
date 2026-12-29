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
  expect(screen.getAllByRole('radio')).toHaveLength(3)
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

it('requires explicit consent to enable private notices and resets consent after changing the recipients', () => {
  const onCreate = start()
  fill(people.slice(0, 2).join(','))
  fireEvent.click(add())
  fireEvent.click(screen.getByRole('checkbox', { name: 'Por iniciativa de Dot' }))
  expect(screen.queryByText(/Basta con responder «OK»/)).toBeNull()
  fireEvent.click(screen.getByRole('checkbox', { name: 'A todo el equipo' }))
  expect(screen.getByText(/Basta con responder «OK»/)).toHaveTextContent(/titular.*chat privado.*varias vistas previas.*cita la que quieres confirmar/)
  expect(screen.queryByText('Solo respuestas.')).toBeNull()
  const consent = screen.getByRole('checkbox', { name: /Confirmo que los integrantes/ })
  const member = (n: number, value: string) => fireEvent.change(screen.getByLabelText('Nombre del integrante ' + n), { target: { value } })
  member(1, 'Eva')
  member(2, 'Éva')
  expect(screen.getByText(/Hay nombres repetidos/)).toBeVisible()
  member(2, 'Eva Cruz')
  expect(next()).toBeDisabled()
  fireEvent.click(consent)
  expect(next()).toBeEnabled()
  fireEvent.change(screen.getByLabelText('WhatsApp del integrante 2'), { target: { value: people[2] } })
  expect(consent).not.toBeChecked()
  expect(next()).toBeDisabled()
  fireEvent.click(consent)
  create()
  expect(onCreate).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    events_authorized_phones: [people[0], people[2]], notice_proactive: true, notice_delegated: false, notice_team: true, notice_consent: true, send_only: true,
    notice_members: [{ name: 'Eva', phone: people[0] }, { name: 'Eva Cruz', phone: people[2] }],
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

it('validates optional email, preserves the surviving row and sends the last unadded member', () => {
  const onCreate = start()
  fill(people[1])
  const email = screen.getByLabelText('Correo electrónico (opcional)')
  const name = screen.getByLabelText('Nombre')
  fireEvent.change(email, {target: {value: 'eva@equipo'}})
  expect(screen.getByText(/nombre del integrante 1 para asociar/)).toBeVisible()
  fireEvent.change(name, {target: {value: 'Eva'}})
  expect(screen.getByText(/Revisa el correo del integrante 1/)).toBeVisible()
  expect(next()).toBeDisabled()
  fireEvent.change(email, {target: {value: 'eva@example.org'}})
  fireEvent.click(add())
  fill(people[2])
  fireEvent.change(email, {target: {value: 'ana@example.org'}})
  fireEvent.change(name, {target: {value: 'Ana'}})
  fireEvent.click(add())
  fireEvent.click(screen.getByRole('button', { name: 'Quitar ' + people[1] }))
  expect(screen.getByLabelText('Correo del integrante 1')).toHaveValue('ana@example.org')
  fill(people[0])
  fireEvent.change(email, {target: {value: 'pedro@example.org'}})
  fireEvent.change(name, {target: {value: 'Pedro'}})
  create()
  expect(onCreate).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    notice_members: [{ phone: people[0], name: 'Pedro', email: 'pedro@example.org' },
      { phone: people[2], name: 'Ana', email: 'ana@example.org' }],
  }))
})

it('stages only the chosen contact tools without requiring a sending line or granting related access', () => {
  const onCreate = start(false)
  const toggle = screen.getByRole('button', { name: /Contactos de Clarín/ })
  expect(toggle).toHaveTextContent('Sin acceso')
  expect(screen.queryByRole('checkbox', { name: 'Buscar contactos' })).toBeNull()
  fireEvent.click(toggle)
  const choose = (name: string) => fireEvent.click(screen.getByRole('checkbox', { name }))
  const tools = ['Buscar contactos', 'Consultar por lotes y detectar duplicados', 'Ver la ficha y sus etiquetas', 'Crear contactos']
  for (const name of tools) choose(name)
  expect(screen.getByText(/Para etiquetar al crear/)).toBeVisible()
  expect(screen.getByRole('checkbox', { name: 'Leer observaciones' })).not.toBeChecked()
  expect(screen.getByRole('checkbox', { name: 'Ver el estado de Google Contacts' })).not.toBeChecked()
  choose('Asignar y quitar etiquetas')
  expect(screen.getByText(/contactos de eventos activos/)).toBeVisible()
  expect(screen.queryByText(/Para etiquetar al crear/)).toBeNull()
  choose('Sincronizar con Google Contacts')
  expect(screen.getByText(/cuenta de Google vinculada/)).toBeVisible()
  expect(toggle).toHaveTextContent(/3 consultas · 3 permisos de cambio/)
  fireEvent.click(toggle)
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  expect(onCreate).not.toHaveBeenCalled()
  create()
  expect(screen.getByText('WhatsApp · Solo lectura')).toBeVisible()
  expect(screen.getByText(/Crear contactos · Asignar y quitar etiquetas/)).toBeVisible()
  expect(onCreate).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    allow_send: false, send_only: false,
    contact_tools: ['search_contacts', 'lookup_contacts', 'get_contact', 'create_contact', 'set_contact_tags', 'sync_contact_google'],
  }))
})

it('discards contact permissions when switching to Dot even with chat history enabled', () => {
  const onCreate = start(false)
  fireEvent.click(screen.getByRole('button', { name: /Contactos de Clarín/ }))
  fireEvent.click(screen.getByRole('checkbox', { name: 'Añadir observaciones' }))
  fireEvent.click(screen.getByRole('button', { name: 'Atrás' }))
  fireEvent.click(screen.getByRole('radio', { name: 'Hablar con Dot por WhatsApp' }))
  fireEvent.click(next())
  fireEvent.change(screen.getByLabelText('WhatsApp del asistente'), { target: { value: line.epoch_id } })
  fill(people[0])
  fireEvent.click(screen.getByRole('checkbox', { name: /lectura del historial/ }))
  fireEvent.click(screen.getByRole('button', { name: /Contactos de Clarín/ }))
  expect(screen.getByRole('checkbox', { name: 'Añadir observaciones' })).not.toBeChecked()
  create()
  expect(onCreate.mock.calls[0][0]).not.toHaveProperty('contact_tools')
})

it('creates a dedicated connection with a name and granular permissions even without WhatsApp', () => {
  const onCreate = vi.fn()
  render(<MCPWizard senders={[]} senderListAvailable={false} hasAssistant={false} locked={false} onCreate={onCreate}/>)
  fireEvent.click(screen.getByRole('radio', { name: 'Gestionar Clarín desde ChatGPT' }))
  expect(next()).toBeDisabled()
  fireEvent.change(screen.getByLabelText('Nombre de la conexión'), { target: { value: 'Ventas' } })
  fireEvent.click(next())
  expect(screen.queryByRole('combobox')).toBeNull()
  expect(screen.queryByRole('checkbox', { name: 'Consultar chats' })).toBeNull()
  expect(screen.queryByLabelText('Número con código de país')).toBeNull()
  expect(next()).toBeDisabled()
  const click = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
  click('Seleccionar todos')
  expect(screen.getByText('6 consultas · 6 permisos de cambio')).toBeVisible()
  click('Solo lectura')
  expect(screen.getByText('6 consultas')).toBeVisible()
  click('Personalizar')
  expect(screen.getAllByRole('checkbox', { checked: true })).toHaveLength(6)
  expect(screen.getByRole('checkbox', { name: 'Crear contactos' })).not.toBeChecked()
  click('Limpiar')
  expect(next()).toBeDisabled()
  fireEvent.click(screen.getByRole('checkbox', { name: 'Crear contactos' }))
  fireEvent.click(next())
  expect(screen.getByText('Solo Contactos de Clarín')).toBeVisible()
  expect(screen.getByText('Ventas')).toBeVisible()
  click('Usar URL de ejemplo')
  click('Crear conexión')
  expect(onCreate).toHaveBeenCalledExactlyOnceWith({
    name: 'Ventas', oauth_redirect_uri: 'https://chatgpt.com/connector/oauth/ejemplo', contacts_only: true, contact_tools: ['create_contact'],
  })
})

it('grants Contactos explicitly to a single private Dot contact without general history', () => {
  const onCreate = start()
  fill(people[0])
  fireEvent.click(screen.getByRole('button', { name: /Contactos de Clarín/ }))
  expect(screen.getByText(/podrá pedir estas operaciones a Dot/)).toBeVisible()
  fireEvent.click(screen.getByRole('checkbox', { name: 'Buscar contactos' }))
  create()
  expect(onCreate).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
    send_only: true, events_enabled: true, events_authorized_phones: [people[0]], contact_tools: ['search_contacts'],
  }))
})

it('drops draft grants on changing recipients, including when switching back from shared Dot', () => {
  const onCreate = start()
  fill(people[0])
  const toggle = () => screen.getByRole('button', { name: /Contactos de Clarín/ })
  fireEvent.click(toggle())
  fireEvent.click(screen.getByRole('checkbox', { name: 'Buscar contactos' }))
  fill(people[1])
  expect(toggle()).toHaveTextContent('Sin acceso')
  fireEvent.click(screen.getByRole('checkbox', { name: 'Buscar contactos' }))
  fireEvent.click(group())
  expect(screen.queryByRole('button', { name: /Contactos de Clarín/ })).toBeNull()
  fireEvent.click(group())
  expect(toggle()).toHaveTextContent('Sin acceso')
  create()
  expect(onCreate.mock.calls[0][0]).not.toHaveProperty('contact_tools')
})
