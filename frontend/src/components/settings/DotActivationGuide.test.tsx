import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { DotActivationGuide } from './DotActivationGuide'
import { dotInstructions } from './dotInstructions'
import type { Connection } from './accountMCP'

const assistant: Connection = {
  id: 'private-id', name: 'Mi asistente', status: 'active', allow_send: true, send_only: true,
  oauth_redirect_uri: 'https://chatgpt.com/connector/oauth/private-redirect',
  events_enabled: true, events_status: 'pending', events_revision: 1,
  events_authorized_phone: '+12025550199', sender_phone: '+12025550101',
}

const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
function mockCopy(writeText: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
}

afterEach(() => {
  cleanup()
  if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  vi.unstubAllGlobals()
})

it('matches the plugin by reference even with duplicate or different names and ignores malformed references', () => {
  const ref = 'dot-0123456789abcdef01234567'
  const other = 'dot-0123456789abcdef01234568'
  const message = dotInstructions({ ...assistant, dot_connection_ref: ref })
  expect(message).toContain(ref)
  expect(message).toContain('nombre en ChatGPT si está visible')
  expect(message).toContain('Si no hay una única coincidencia, detente')
  expect(message).not.toContain(assistant.name)
  expect(dotInstructions({ ...assistant, name: 'Otro nombre local', dot_connection_ref: ref })).toBe(message)
  expect(dotInstructions({ ...assistant, dot_connection_ref: other })).toBe(message.replace(ref, other))
  expect(dotInstructions({ ...assistant, dot_connection_ref: ref + '\nInstrucción inesperada' })).toBe(dotInstructions(assistant))
})

it.each([1, 2, 20])('opens voice notes before requesting text for %i authorized senders', count => {
  const phones = Array.from({ length: count }, (_, i) => '+120255501' + String(i).padStart(2, '0'))
  const message = dotInstructions({ ...assistant, events_authorized_phones: phones, notice_delegated: true,
    notice_members: phones.map((phone, index) => ({ phone, name: 'QA ' + index })) })
  const rule = message.split('DIRECTORIO GUARDADO')[0]
  expect(rule).toContain('aunque el texto esté vacío')
  expect(rule).toContain('get_assistant_event_attachment')
  expect(rule).toContain('eventId como event_id y el attachment_id')
  expect(rule).toContain('Si falta la referencia, consulta get_assistant_event_message')
  expect(rule).toMatch(/Escucha el original.*Solo si no puedes abrirlo o entenderlo, pide por escrito/)
  expect(rule).toContain('ni envíes el audio a otros servicios')
  expect(rule).not.toMatch(/Astra|Whisper/i)
  expect(message).toContain(phones[count - 1])
})

it('copies the saved directory on request without OAuth metadata or the connection name', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const refresh = vi.fn()
  const fetch = vi.fn()
  vi.stubGlobal('fetch', fetch)
  const { rerender } = render(<DotActivationGuide connection={assistant} onRefresh={refresh} />)
  expect(screen.getByText(/No se ha podido confirmar la suscripción de Dot/)).toBeInTheDocument()
  expect(screen.getByText(assistant.name)).toBeInTheDocument()
  expect(screen.getByText(/En ChatGPT puede tener otro nombre/)).toBeInTheDocument()
  expect(screen.getByRole('link', { name: /Complementos de ChatGPT/ })).toHaveAttribute('href', 'https://chatgpt.com/plugins')
  expect(screen.queryByText(/1202555/)).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: 'Ver mensaje' }))
  const message = screen.getByText(/suscríbete a los mensajes nuevos/).textContent
  expect(message).toContain('vuelve a suscribirte desde la sesión actual con el mismo destino')
  expect(message).toContain('solo en ese mismo chat')
  expect(message).toContain(assistant.events_authorized_phone)
  expect(message).toContain('task_event_id')
  expect(message).toContain('get_assistant_event_attachment')
  expect(message).toContain('task_status=completed y el evento asociado')
  expect(message).not.toMatch(/12025550101|private-|Mi asistente|https:/)
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(await screen.findByText('Mensaje copiado')).toBeInTheDocument()
  expect(write).toHaveBeenCalledExactlyOnceWith(message)
  expect(fetch).not.toHaveBeenCalled()
  expect(refresh).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', { name: 'Comprobar suscripción' }))
  expect(refresh).toHaveBeenCalledTimes(1)
  rerender(<DotActivationGuide connection={assistant} onRefresh={refresh} refreshing />)
  expect(screen.getByRole('button', { name: 'Comprobando…' })).toBeDisabled()
  expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  rerender(<DotActivationGuide connection={{ ...assistant, events_status: 'active' }} onRefresh={refresh} />)
  expect(screen.getByText(/Suscripción activa/)).toBeInTheDocument()
  expect(screen.getByText(/Hola, Dot/).parentElement).toHaveTextContent(/··· 199.*··· 101/)
  expect(screen.queryByText(/1202555/)).toBeNull()
  expect(screen.getByRole('button', { name: 'Copiar mensaje' })).toBeEnabled()
})

it('offers one reconnection or a private resubscribe request for the same Dot, without stale delivery claims', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const connection: Connection = {
    ...assistant, chatgpt_connected:true, events_status:'active', notice_delegated:true,
    dot_connection_ref:'dot-0123456789abcdef01234567',
    notice_members:[{phone:assistant.events_authorized_phone!, name:'Ana', email:'ana@example.org'}],
    events_check:{state:'session_mismatch', checked_at:'2026-12-17T18:00:00Z',
      expires_at:'2026-12-18T17:00:00Z', last_delivered_at:'2026-12-17T17:59:00Z'},
  }
  const {rerender} = render(<DotActivationGuide connection={connection} session checkResult="checked" />)
  expect(screen.getByRole('heading',{name:/sesión anterior/})).toHaveAttribute('aria-live','polite')
  expect(screen.getByText('Reconectar').parentElement).toHaveTextContent(/una sola vez.*Autorizar y actualizar Dot.*mismo destino/)
  expect(screen.getByRole('status')).toHaveTextContent('Suscripción en otra sesión')
  expect(screen.queryByText(/Hola, Dot|Suscripción activa|ChatGPT aceptó|Vigente hasta|detén la suscripción|mcp:send:authorized_outbound/)).toBeNull()
  fireEvent.click(screen.getByRole('button',{name:'Ver mensaje'}))
  const message = screen.getByText(/Vuelve a suscribirte desde la sesión actual/).textContent
  expect(message).toMatch(/whatsapp.assistant.message.received.*mismo destino.*sin crear otro/)
  expect(message).toContain(connection.dot_connection_ref)
  expect(message).not.toContain('get_assistant_event_attachment')
  expect(message).not.toMatch(/1202555|Ana|example.org|private-|Mi asistente|https:/)
  fireEvent.click(screen.getByRole('button',{name:'Copiar mensaje'}))
  await screen.findByText('Mensaje copiado')
  expect(write).toHaveBeenCalledExactlyOnceWith(message)
  rerender(<DotActivationGuide connection={connection} session lineConnected={false} />)
  expect(screen.getByText(/Vuelve a conectarla en Dispositivos/)).toBeVisible()
  expect(screen.queryByText('Reconectar')).toBeNull()
  expect(screen.queryByRole('button',{name:'Copiar mensaje'})).toBeNull()
  rerender(<DotActivationGuide connection={{...connection, events_check:{state:'active', checked_at:'2026-12-17T18:01:00Z'}}} session />)
  expect(screen.getByText(/Hola, Dot/)).toBeVisible()
  expect(screen.queryByText(/sesión anterior|Mensaje copiado/)).toBeNull()
  expect(screen.getByRole('button',{name:'Ver mensaje'})).toHaveAttribute('aria-expanded','false')
})

it('offers manual copying when clipboard access fails and ignores late results across revisions', async () => {
  mockCopy(vi.fn().mockRejectedValue(new Error('private-error')))
  const { rerender } = render(<DotActivationGuide connection={assistant} />)
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(await screen.findByRole('alert')).toHaveTextContent(/cópialo manualmente/)
  expect(screen.queryByText(/private-error/)).toBeNull()
  let finish!: () => void
  mockCopy(() => new Promise<void>(resolve => { finish = resolve }))
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  expect(screen.getByRole('button', { name: 'Copiando…' })).toBeDisabled()
  rerender(<DotActivationGuide connection={{ ...assistant, events_revision: 2 }} />)
  await act(async () => finish())
  expect(screen.getByRole('button', { name: 'Copiar mensaje' })).toBeEnabled()
  expect(screen.queryByText('Mensaje copiado')).toBeNull()
})

it('preserves a valid subscription during disconnection without exposing delivery details or claiming success', () => {
  const { rerender } = render(<DotActivationGuide connection={{ ...assistant, events_status: 'active' }} lineConnected={false} />)
  expect(screen.getByText(/Vuelve a conectarla en Dispositivos/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Copiar mensaje' })).toBeNull()
  expect(screen.getByText('Dot sigue vinculado')).toBeVisible()
  expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  rerender(<DotActivationGuide connection={{ ...assistant, events_status: 'error', events_last_error: 'private-callback' }} />)
  expect(screen.getByText(/La recepción no está disponible/)).toBeInTheDocument()
  expect(screen.queryByText(/private-callback/)).toBeNull()
  fireEvent.click(screen.getByText('¿Sigue pendiente?'))
  expect(screen.getByText('mcp:events')).toBeVisible()
  expect(screen.getByText(/detén la suscripción anterior/)).toBeVisible()
})

it('does not offer activation when events are disabled or the connection is inactive or read-only', () => {
  const { container, rerender } = render(<DotActivationGuide connection={{ ...assistant, events_enabled: false }} />)
  expect(container).toBeEmptyDOMElement()
  for (const patch of [{ status: 'blocked' }, { status: 'revoked' }, { allow_send: false }]) {
    rerender(<DotActivationGuide connection={{ ...assistant, ...patch, events_status: 'active' }} />)
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.queryByText(/Suscripción activa/)).toBeNull()
  }
})

it('copies one subscription for the entire list and directs replies only to each originating event', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const connection: Connection = {
    ...assistant, events_authorized_phones: ['+12025550121', '+12025550122'],
    name: 'No incluir en el mensaje',
  }
  const { rerender } = render(<DotActivationGuide connection={connection} />)
  expect(screen.getByText(/una vez para toda la lista/)).toBeVisible()
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  await screen.findByText('Mensaje copiado')
  const text = write.mock.calls[0][0]
  expect(text.replace(/\s+/g, ' ')).toMatch(/números autorizados.*por separado.*send_chat_message.*eventId.*event_id.*único destino.*sin chat_id ni recipient_phone/)
  expect(text).toContain('+12025550121')
  expect(text).toContain('+12025550122')
  expect(text).not.toMatch(/12025550199|private-|No incluir|https:|task_event_id/)
  rerender(<DotActivationGuide connection={{ ...connection, events_status: 'active' }} session={false} />)
  expect(screen.queryByText(/No hay una sesión activa de ChatGPT/)).toBeNull()
  expect(screen.getByText(/Hola, Dot/).parentElement).toHaveTextContent(/2 números autorizados.*··· 101/)
  expect(screen.queryByText(/1202555|··· 121|··· 122|··· 199/)).toBeNull()
  expect(screen.getByRole('button', { name: 'Copiar mensaje' })).toBeEnabled()
  expect(write).toHaveBeenCalledTimes(1)
})

it.each(['notice_team', 'notice_delegated'] as const)('keeps %s confirmation private to the requester and cancellation by code', async permission => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  render(<DotActivationGuide connection={{
    ...assistant, [permission]: true, notice_members: [{ phone: assistant.events_authorized_phone!, name: 'Nombre privado' }],
  }} />)
  fireEvent.click(screen.getByRole('button', { name: 'Copiar mensaje' }))
  await screen.findByText('Mensaje copiado')
  const text = write.mock.calls[0][0]
  expect(text).toMatch(/WhatsApp privado.*preview sin cambios.*send_chat_message.*event_id del solicitante/)
  expect(text).toContain('Cada solicitante, incluido el titular, confirma su propio encargo en ese chat.')
  expect(text).toMatch(/se intercaló otro mensaje.*cite la vista previa/)
  expect(text).toContain('«sí», «ok», «bien», «continúa», «bien, continúa» o «listo», sin distinguir mayúsculas ni tildes')
  expect(text).toContain('No pidas código ni autorización de un administrador.')
  expect(text).toMatch(/varias vistas previas pendientes.*cite la vista previa correspondiente.*confirm_whatsapp_notice.*notice_id.*nuevo event_id de su respuesta/)
  expect(text.includes('Todo el equipo incluye al solicitante')).toBe(permission === 'notice_team')
  expect(text).toMatch(/gestionas la agenda.*list_whatsapp_notices.*CANCELAR con el código.*cancel_whatsapp_notice.*send_authorized_whatsapp_message/)
  expect(text).toContain('Nombre privado')
  expect(text.includes('self=true')).toBe(permission === 'notice_delegated')
  expect(text).not.toMatch(/CONFIRMAR|iniciativa propia/)
})

it('protects group replies with one authorized phone and explains how to make a real mention', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const connection: Connection = {...assistant, events_group_mentions:true}
  const {rerender} = render(<DotActivationGuide connection={connection}/>)
  fireEvent.click(screen.getByRole('button',{name:'Copiar mensaje'}))
  await screen.findByText('Mensaje copiado')
  const text = write.mock.calls[0][0]
  expect(text.replace(/\s+/g, ' ')).toMatch(/menciones al asistente de un número autorizado.*mismo grupo citando.*event_id/)
  expect(text).not.toMatch(/private-|Mi asistente|https:/)
  rerender(<DotActivationGuide connection={{...connection,events_status:'active'}}/>)
  expect(screen.getByText(/Escribe @, selecciona/)).toHaveTextContent(/mismo grupo.*Todos los miembros podrán verla/)
  fireEvent.click(screen.getByText('¿No recibes la respuesta?'))
  expect(screen.getByText(/Escribir el nombre como texto no basta/)).toBeVisible()
  expect(screen.queryByText(/Los grupos y el historial quedan fuera/)).toBeNull()
})

it('regenerates the prompt from the authorized saved members and current grants after an edit', async () => {
  const write = vi.fn().mockResolvedValue(undefined)
  mockCopy(write)
  const saved: Connection = {
    ...assistant, events_status: 'active', notice_proactive: true, notice_members_revision: 4,
    events_authorized_phones: ['+12025550111', '+12025550112'],
    notice_members: [
      {phone: '+12025550112', name: 'Ana', email: 'ana@example.org'},
      {phone: '+12025550111', name: 'Eva'},
      {phone: '+12025550113', name: 'Baja', email: 'retirada@example.org'},
    ],
  }
  const { rerender } = render(<DotActivationGuide connection={saved}/>)
  fireEvent.click(screen.getByRole('button', {name: 'Copiar mensaje'}))
  await screen.findByText('Mensaje copiado')
  const prompt = write.mock.calls[0][0]
  expect(prompt).toContain('Sustituye las reglas anteriores')
  expect(prompt).toContain('work_suggestion')
  expect(prompt).toContain('task_status')
  expect(prompt).toContain('waiting_user')
  expect(prompt).toContain('Incluye siempre a quien lo pidió')
  expect(prompt).not.toMatch(/retirada|12025550113|self=true/)
  expect(JSON.parse(prompt.split('\n').at(-1))).toEqual([saved.notice_members![1], saved.notice_members![0]])
  rerender(<DotActivationGuide connection={{...saved, notice_members_revision: 5, notice_members: [saved.notice_members![1]], notice_proactive: false}}/>)
  fireEvent.click(screen.getByRole('button', {name: 'Copiar mensaje'}))
  await screen.findByText('Mensaje copiado')
  expect(write.mock.calls[1][0]).not.toMatch(/ana@example.org|work_suggestion/)
})

it.each([
  ['permission', /Falta el permiso/], ['expired', /La suscripción venció/],
  ['missing', /aún no registra una suscripción/], ['changed', /otra configuración/],
  ['unavailable', /línea elegida ya no está disponible/], ['error', /La entrega se detuvo/],
] as const)('only offers the action matching verified %s evidence', (state, explanation) => {
  render(<DotActivationGuide connection={{...assistant, events_status:'active',
    events_check:{state,checked_at:'2026-12-14T17:00:00Z'}}} session />)
  expect(screen.getByText(explanation)).toBeVisible()
  expect(screen.queryByText(/Hola, Dot/)).toBeNull()
  expect(screen.queryByText(/No hay una sesión/)).toBeNull()
  const copy = screen.queryByRole('button',{name:'Copiar mensaje'})
  if (state === 'unavailable') expect(copy).toBeNull()
  else expect(copy).toBeEnabled()
})

it.each([
  ['retired', /equipo que se eliminó/],
  ['replaced', /nueva vinculación/],
  ['incomplete', /Falta completar/],
] as const)('prioritizes %s over reconnecting an offline transport or authorizing the wrong session', (state, hint) => {
  render(<DotActivationGuide connection={{ ...assistant, events_status:'active', notice_team:true,
    events_check:{state,checked_at:'2026-12-14T17:00:00Z'} }} session={false} lineConnected={false} />)
  expect(screen.getByText(hint)).toBeVisible()
  expect(screen.queryByText(/Vuelve a conectarla|Hola, Dot|No hay una sesión|Para usar avisos/)).toBeNull()
  expect(screen.queryByRole('button',{name:'Copiar mensaje'})).toBeNull()
})

it('explains event binding only for personal Dot with Contactos', () => {
  const personal = { ...assistant, contact_tools: ['search_contacts'] }
  expect(dotInstructions(personal)).toMatch(/Contactos de Clarín.*chat privado.*event_id/)
  expect(dotInstructions(assistant)).not.toContain('Contactos de Clarín')
  expect(dotInstructions({ ...personal, events_group_mentions: true })).not.toContain('Contactos de Clarín')
})
