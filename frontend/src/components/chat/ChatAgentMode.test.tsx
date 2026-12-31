import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { OperationalOverlayProvider } from '@/components/operational-window/OperationalOverlayContext'
import { completeAuthIdentityChange, getAuthScope } from '@/lib/authScope'
import { AgentChatNotice } from './AgentChatNotice'
import { ChatInboxSession } from './chatInboxSession'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/lib/api', () => ({ api: request, getOnlineSessionTiming: () => null }))

const id = '00000000-1111-2222-3333-444444444444'
const other = '00000000-1111-2222-3333-555555555555'
const row = {
  id, bot_id: '00000000-1111-2222-3333-666666666666', publication_id: '00000000-1111-2222-3333-777777777777',
  phone: '51900000001', version: 'a'.repeat(64), agent_name: 'Clara', state: 'automatic',
}
const reply = (fields: object | null = {}) => ({
  success: true, data: { success: true, account_id: 'a', conversation: fields && { ...row, ...fields } },
})
const ok = { success: true, data: { success: true, account_id: 'a', publication_id: row.publication_id } }
const manual = 'Mi respuesta'
const auto = 'Agente IA'
const trigger = (label: string) => screen.getByRole('button', { name: 'Modo de respuesta: ' + label })
const option = (name: string) => screen.getByRole('menuitemradio', { name })
const writes = () => request.mock.calls.filter(([, options]) => options.method === 'POST')
const onOpen = vi.fn()
const remove = vi.fn()
const registerOverlay = vi.fn(() => remove)
let slot: HTMLSpanElement
let overlay: HTMLDivElement
let editor: HTMLTextAreaElement

function ui(properties: object = {}, compact = false) {
  const actor = { scope: getAuthScope(), userId: 'u', accountId: 'a' }
  const chat = { id, device_id: 'dev', jid: row.phone + '@s.whatsapp.net', name: 'Cliente', last_message: '', last_message_at: '1', unread_count: 0, ...properties }
  return <ChatInboxSession.Provider value={{ id: actor.userId, account_id: actor.accountId, scope: actor.scope, canManageAIAgents: true }}>
    <OperationalOverlayProvider portalTarget={overlay} registerOverlay={registerOverlay}>
      <AgentChatNotice actor={actor} chat={chat} modeTarget={slot} compact={compact} onOpenMode={onOpen} />
    </OperationalOverlayProvider>
  </ChatInboxSession.Provider>
}
async function tick(ms = 300) { await act(() => vi.advanceTimersByTimeAsync(ms)) }
beforeEach(() => {
  vi.useFakeTimers()
  completeAuthIdentityChange()
  request.mockReset()
  onOpen.mockClear()
  registerOverlay.mockClear()
  remove.mockClear()
  const composer = document.createElement('div')
  composer.dataset.chatComposer = 'desktop'
  slot = document.createElement('span')
  editor = document.createElement('textarea')
  overlay = document.createElement('div')
  composer.append(editor, slot)
  document.body.append(composer, overlay)
})
afterEach(() => {
  cleanup()
  slot.parentElement?.remove()
  overlay.remove()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

it('uses one state for the notice and the menu in a CRM modal; Escape closes only that menu', async () => {
  request.mockResolvedValue(reply({ state: 'handoff', handoff_status: 'notified' }))
  const view = render(ui({}, true))
  await tick()
  expect(screen.getByText(/Aviso enviado/)).toBeVisible()
  expect(screen.queryByRole('button', { name: 'Reanudar' })).toBeNull()
  expect(trigger(manual)).toHaveAttribute('data-compact')
  const button = trigger(manual)
  fireEvent.keyDown(button, { key: 'ArrowDown' })
  expect(onOpen).toHaveBeenCalledOnce()
  expect(registerOverlay).toHaveBeenCalledOnce()
  expect(within(overlay).getByRole('menu', { name: 'Modo de respuesta' })).toBeVisible()
  expect(screen.getAllByRole('menuitemradio')).toHaveLength(3)
  expect(option(manual)).toHaveAttribute('aria-checked', 'true')
  fireEvent.keyDown(option(manual), { key: 'ArrowDown' })
  expect(option(auto)).toHaveFocus()
  const escape = vi.fn()
  document.addEventListener('keydown', escape)
  try { fireEvent.keyDown(option(auto), { key: 'Escape' }) } finally { document.removeEventListener('keydown', escape) }
  expect(escape).not.toHaveBeenCalled()
  expect(button).toHaveFocus()
  expect(remove).toHaveBeenCalledOnce()
  expect(screen.queryByRole('menu')).toBeNull()
  view.rerender(ui())
  fireEvent.click(trigger(manual))
  fireEvent.pointerDown(document.body)
  expect(screen.queryByRole('menu')).toBeNull()
  await tick(60000)
  expect(request).toHaveBeenCalledOnce()
})

it('keeps keyboard focus on the mode button after the server confirms the new state', async () => {
  request.mockResolvedValueOnce(reply()).mockResolvedValueOnce(ok)
    .mockResolvedValueOnce(reply({ state: 'paused', version: 'b'.repeat(64) }))
  render(ui())
  await tick()
  trigger(auto).focus()
  fireEvent.keyDown(trigger(auto), { key: 'ArrowDown' })
  await act(async () => { fireEvent.click(option(manual)) })
  await tick()
  expect(trigger(manual)).toHaveFocus()
})

it('takes over and resumes only on explicit selection; preserves the draft and uses the latest version', async () => {
  request.mockResolvedValueOnce(reply()).mockResolvedValueOnce(ok)
    .mockResolvedValueOnce(reply({ state: 'paused', version: 'b'.repeat(64) }))
    .mockResolvedValueOnce(ok).mockResolvedValueOnce(reply())
  render(ui())
  await tick()
  editor.value = 'Borrador sin enviar'
  editor.focus()
  editor.setSelectionRange(2, 5)
  fireEvent.pointerDown(trigger(auto))
  fireEvent.click(trigger(auto))
  await act(async () => { fireEvent.click(option(manual)) })
  await tick()
  expect(editor).toHaveValue('Borrador sin enviar')
  expect(editor).toHaveFocus()
  expect([editor.selectionStart, editor.selectionEnd]).toEqual([2, 5])
  expect(screen.getByText('Pausa manual del agente')).toBeVisible()
  fireEvent.click(trigger(manual))
  await act(async () => { fireEvent.click(option(auto)) })
  await tick()
  expect(trigger(auto)).toHaveTextContent(auto)
  expect(screen.getByText('Agente IA activo para los próximos mensajes.')).toBeVisible()
  const calls = writes()
  expect(calls).toHaveLength(2)
  for (const [url, options] of calls) {
    expect(url).toBe('/api/ai-bots/' + row.bot_id + '/conversations/' + id)
    expect(options).toMatchObject({ verifyAccess: true, redirect: 'manual', headers: { 'X-Requested-With': 'Clarin-Bots-a-u' } })
  }
  expect(calls.map(([, args]) => JSON.parse(args.body))).toEqual([
    { action: 'takeover', confirmed: true, publication_id: row.publication_id, version: row.version },
    { action: 'resume', confirmed: true, publication_id: row.publication_id, version: 'b'.repeat(64) },
  ])
  expect(request).toHaveBeenCalledTimes(5)
})

it.each(['excluded', 'protected', 'pending'])('explains a %s chat without offering a policy bypass', async state => {
  request.mockResolvedValue(reply({ state }))
  render(ui())
  await tick()
  fireEvent.click(trigger(manual))
  for (const name of [manual, auto, 'Sugerencia']) {
    expect(option(name)).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(option(name))
  }
  expect(writes()).toHaveLength(0)
})

it.each(['human', 'handoff'])('can keep a temporary %s pause until explicit resume', async state => {
  request.mockResolvedValueOnce(reply({ state })).mockResolvedValueOnce(ok).mockResolvedValueOnce(reply({ state: 'paused' }))
  render(ui())
  await tick()
  fireEvent.click(trigger(manual))
  expect(option(manual)).toHaveAccessibleDescription('Mantener la pausa hasta que actives el agente.')
  await act(async () => { fireEvent.click(option(manual)) })
  await tick()
  expect(JSON.parse(writes()[0][1].body).action).toBe('takeover')
  expect(screen.getByText('Pausa manual del agente')).toBeVisible()
})

it.each([409, 503])('reconciles failed control %s with one read and never retries the write', async status => {
  request.mockResolvedValueOnce(reply()).mockResolvedValueOnce({ success: false, status })
    .mockResolvedValueOnce(reply({ state: 'paused' }))
  render(ui())
  await tick()
  fireEvent.click(trigger(auto))
  await act(async () => { fireEvent.click(option(manual)) })
  await tick(800)
  expect(screen.getByRole('alert')).toHaveTextContent(status === 409 ? 'La conversación cambió' : 'No se pudo confirmar')
  expect(trigger(manual)).toBeVisible()
  await tick(60000)
  expect(writes()).toHaveLength(1)
  expect(request).toHaveBeenCalledTimes(3)
})

it('aborts a pending control when switching chats and ignores its late response', async () => {
  const pending = Promise.withResolvers<typeof ok>()
  request.mockResolvedValueOnce(reply()).mockReturnValueOnce(pending.promise).mockResolvedValueOnce(reply(null))
  const view = render(ui())
  await tick()
  fireEvent.click(trigger(auto))
  fireEvent.click(option(manual))
  fireEvent.click(trigger(auto))
  expect(screen.queryByRole('menu')).toBeNull()
  view.rerender(ui({ id: other }))
  expect(writes()[0][1].signal.aborted).toBe(true)
  await act(async () => pending.resolve(ok))
  await tick()
  expect(screen.queryByRole('button')).toBeNull()
  expect(screen.queryByRole('status')).toBeNull()
  expect(request).toHaveBeenCalledTimes(3)
})

it('discards offline actions, rechecks once on reconnect and coalesces foreground events', async () => {
  request.mockResolvedValueOnce(reply()).mockResolvedValueOnce(reply({ state: 'paused' })).mockResolvedValueOnce(reply(null))
  render(ui())
  await tick()
  fireEvent.click(trigger(auto))
  fireEvent(window, new Event('offline'))
  expect(screen.queryByRole('menu')).toBeNull()
  expect(screen.queryByRole('button')).toBeNull()
  await tick(5000)
  expect(request).toHaveBeenCalledOnce()
  fireEvent(window, new Event('online'))
  await tick()
  expect(trigger(manual)).toBeVisible()
  await tick(6000)
  fireEvent(window, new Event('focus'))
  fireEvent(document, new Event('visibilitychange'))
  await tick()
  expect(screen.queryByRole('button')).toBeNull()
  expect(request).toHaveBeenCalledTimes(3)
  expect(writes()).toHaveLength(0)
})

it('selects suggestions without sending, approves an edit independently of the composer and stays in that mode', async () => {
  const draft = { id: other, text: 'Horario habitual', expires_at: new Date(Date.now()+120000).toISOString(), editable: true, regenerate: true }
  const suggestion = { suggestions: true, suggestion: draft, version: 'b'.repeat(64) }
  request.mockResolvedValueOnce(reply()).mockResolvedValueOnce(ok).mockResolvedValueOnce(reply(suggestion))
    .mockResolvedValueOnce({ success: true, data: { ...ok.data, id: other, chat_id: id } }).mockResolvedValueOnce(reply({ suggestions: true }))
  const panel = document.createElement('div')
  slot.parentElement?.prepend(panel)
  const wrap = () => {
    const actor = { scope: getAuthScope(), userId: 'u', accountId: 'a' }
    return <ChatInboxSession.Provider value={{ id: actor.userId, account_id: actor.accountId, scope: actor.scope, canManageAIAgents: true }}>
      <AgentChatNotice actor={actor} chat={{ id, device_id: 'dev', jid: row.phone+'@s.whatsapp.net', name:'Cliente', last_message:'',last_message_at:'1',unread_count:0 }} modeTarget={slot} suggestionTarget={panel} />
    </ChatInboxSession.Provider>
  }
  render(wrap())
  await tick()
  editor.value = 'Un borrador distinto'
  fireEvent.click(trigger(auto))
  await act(async () => { fireEvent.click(option('Sugerencia')) })
  await tick()
  expect(trigger('Sugerencia')).toBeVisible()
  expect(JSON.parse(writes()[0][1].body).action).toBe('suggest')
  expect(within(panel).getByText(draft.text)).toBeVisible()
  fireEvent.click(screen.getByRole('button',{name:'Editar sugerencia'}))
  fireEvent.change(screen.getByLabelText('Editar respuesta sugerida'), {target:{value:'Horario editado'}})
  expect(writes()).toHaveLength(1)
  await act(async () => { fireEvent.click(screen.getByRole('button',{name:'Enviar edición'})) })
  await tick()
  expect(JSON.parse(writes()[1][1].body)).toEqual({action:'approve',confirmed:true,id:other,publication_id:row.publication_id,version:suggestion.version,text:'Horario editado'})
  expect(editor).toHaveValue('Un borrador distinto')
  expect(within(panel).queryByRole('region')).toBeNull()
  expect(trigger('Sugerencia')).toBeVisible()
})

it('announces an upcoming follow-up even with suggestions and hides it during a manual pause', async () => {
  const pending = { suggestions: true, follows: [{ title:'Filosofía', status:'waiting', due_at:new Date(Date.now()+600000).toISOString(), expires_at:new Date(Date.now()+1600000).toISOString() }] }
  request.mockResolvedValueOnce(reply(pending)).mockResolvedValueOnce(reply({ ...pending,state:'paused' }))
  const page = render(ui())
  await tick()
  expect(screen.getByText(/Seguimiento automático.*Filosofía/)).toBeVisible()
  expect(trigger('Sugerencia')).toBeVisible()
  page.rerender(ui({ last_message_at:'2' }))
  await tick()
  expect(screen.queryByText(/Seguimiento automático/)).toBeNull()
  expect(trigger(manual)).toBeVisible()
})
