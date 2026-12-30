import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createRef, type ReactNode } from 'react'
import { api } from '@/lib/api'
import type { ContactProfileContact } from '@/types/contact-profile'
import ContactDetailSurface, { type ContactDetailSurfaceHandle } from './ContactDetailSurface'

const mocks = vi.hoisted(() => ({ updateContact: vi.fn(), refreshObservations: vi.fn(), googleSync: vi.fn(), createObservation: vi.fn(), loadMoreObservations: vi.fn(), profileOverrides: {} as Record<string, unknown> }))

function EmbeddedPanel({ children }: { embedded?: boolean; onCountChange?: (count: number) => void; children: ReactNode }) {
  return <div>{children}</div>
}

const contact: ContactProfileContact = {
  id: 'contact-1',
  name: 'Gabriela',
  custom_name: 'Gaby',
  phone: '51999999999',
  birth_date: '1992-05-04',
  structured_tags: [],
  extra_phones: [],
  custom_field_values: [{
    id: 'value-1',
    field_id: 'field-date',
    contact_id: 'contact-1',
    field_name: 'Renovación',
    field_type: 'date',
    value_date: '2026-06-15',
    created_at: '',
    updated_at: '',
  }],
}

vi.mock('./ContactMemberships', () => ({default: () => null}))
vi.mock('@/components/task-work/RelatedTasksPanel', () => ({default: () => <div>Tareas CRM</div>}))
vi.mock('@/lib/api', () => ({ api: vi.fn() }))

vi.mock('./useContactProfile', () => ({
  useContactProfile: () => ({
    contact,
    capabilities: { can_view: true, can_edit: true, can_manage_avatar: true, can_manage_observations: true, can_create_tags: true },
    availableTags: [],
    customFieldDefinitions: [{ id: 'field-date', name: 'Renovación', slug: 'renovacion', field_type: 'date', is_required: false }],
    loading: false,
    refreshing: false,
    error: '',
    saving: false,
    observations: [],
    observationCount: 0,
    observationsLoaded: false,
    observationsLoading: false,
    observationsError: '',
    savingObservation: false,
    refresh: vi.fn(),
    refreshObservations: mocks.refreshObservations,
    updateContact: mocks.updateContact,
    updateAvatarLocally: vi.fn(),
    updateGoogleSyncLocally: vi.fn(),
    createObservation: mocks.createObservation,
    loadMoreObservations: mocks.loadMoreObservations,
    deleteObservation: vi.fn(),
    updateObservation: vi.fn(),
    setObservationPinned: vi.fn(),
    ...mocks.profileOverrides,
  }),
}))

vi.mock('./useGoogleContactSync', () => ({
  useGoogleContactSync: () => mocks.googleSync(),
}))

vi.mock('@/components/ContactAvatarControl', () => ({ default: () => <div data-testid="avatar" /> }))
afterEach(() => { cleanup(); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

beforeEach(() => {
  vi.mocked(api).mockReset().mockResolvedValue({ success: true, data: { success: true, tags: [], can_create: true } })
  mocks.profileOverrides = {}
  mocks.createObservation.mockReset().mockResolvedValue({ success: true })
  mocks.loadMoreObservations.mockReset().mockResolvedValue(undefined)
  mocks.updateContact.mockReset().mockResolvedValue({ success: true, contact })
  mocks.refreshObservations.mockReset().mockResolvedValue(undefined)
  mocks.googleSync.mockReset().mockReturnValue({
    statusLoading: false,
    connected: false,
    permissionDenied: false,
    synced: false,
    mutation: null,
    statusError: '',
    actionError: '',
    feedback: '',
    retryStatus: vi.fn(),
    sync: vi.fn(),
    desync: vi.fn(),
  })
})

describe('ContactDetailSurface date editing', () => {
  it('blocks partial and impossible dates while preserving their text and other edits', async () => {
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByLabelText('Nombre visible'), { target: { value: 'Nombre pendiente' } })
    const birthday = screen.getByRole('textbox', { name: 'Fecha de nacimiento' })
    fireEvent.change(birthday, { target: { value: '31/02/1992' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Editar contacto' }))
    expect(mocks.updateContact).not.toHaveBeenCalled()
    expect(birthday).toHaveValue('31/02/1992')
    expect(screen.getByLabelText('Nombre visible')).toHaveValue('Nombre pendiente')
    fireEvent.change(birthday, { target: { value: '09/05/1992' } })
    const customDate = screen.getByRole('textbox', { name: 'Renovación' })
    fireEvent.change(customDate, { target: { value: '20/06/' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Editar contacto' }))
    expect(mocks.updateContact).not.toHaveBeenCalled()
    expect(customDate).toHaveValue('20/06/')
    fireEvent.change(customDate, { target: { value: '20/06/2026' } })
    fireEvent.submit(screen.getByRole('form', { name: 'Editar contacto' }))
    await waitFor(() => expect(mocks.updateContact).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({
      custom_name: 'Nombre pendiente', birth_date: '1992-05-09',
      custom_field_values: [expect.objectContaining({ field_id: 'field-date', value_date: '2026-06-20' })],
    })))
  })

  it('treats a partial date as dirty and preserves it while the editor is paused', () => {
    const ref = createRef<ContactDetailSurfaceHandle>()
    const props = { contactId: 'contact-1', context: { type: 'contact' as const, id: 'contact-1' }, onClose: vi.fn() }
    const view = render(<ContactDetailSurface ref={ref} {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Fecha de nacimiento' }), { target: { value: '04/05/' } })
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    expect(ref.current?.requestClose()).toBe(false)
    expect(props.onClose).not.toHaveBeenCalled()
    view.rerender(<ContactDetailSurface ref={ref} {...props} readOnly />)
    view.rerender(<ContactDetailSurface ref={ref} {...props} />)
    expect(screen.getByRole('textbox', { name: 'Fecha de nacimiento' })).toHaveValue('04/05/')
    expect(screen.getByRole('button', { name: 'Guardar contacto' })).toBeDisabled()
  })

  it('keeps Contact identity read-only while Observation opens only the module composer', () => {
    const prepare = vi.fn()
    const contextObservation = vi.fn()
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'program_participant', id: 'participant-1' }} initialContact={contact} onClose={vi.fn()} readOnly onAddContextObservation={contextObservation} onPrepareMessage={prepare} onSendMessage={vi.fn()} onDeleteContact={vi.fn()} />)
    expect(prepare).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: 'Editar' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Enviar mensaje a/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Eliminar contacto' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Integraciones/ })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Añadir nota general' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Observación' }))
    expect(contextObservation).toHaveBeenCalledOnce()
    expect(screen.queryByRole('textbox', { name: 'Nota general del contacto' })).not.toBeInTheDocument()
    expect(mocks.createObservation).not.toHaveBeenCalled()
    expect(screen.getByText('Gaby')).toBeInTheDocument()
  })

  it('blocks stale general-note and message callbacks and restores the desktop note draft', async () => {
    const send = vi.fn()
    const props = { contactId: 'contact-1', context: { type: 'program_participant' as const, id: 'participant-1' }, initialContact: contact, onClose: vi.fn(), onSendMessage: send }
    const view = render(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Observación' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Nota general del contacto' }), { target: { value: 'Nota general pendiente' } })
    const callback = (element: HTMLElement) => (element as any)[Object.keys(element).find(key => key.startsWith('__reactProps$'))!].onClick
    const save = callback(screen.getByRole('button', { name: 'Guardar nota' }))
    const message = callback(screen.getByRole('button', { name: /Enviar mensaje a/ }))
    view.rerender(<ContactDetailSurface {...props} readOnly onAddContextObservation={vi.fn()} />)
    await act(async () => { await save(); message() })
    expect(mocks.createObservation).not.toHaveBeenCalled()
    expect(send).not.toHaveBeenCalled()
    expect(screen.queryByRole('textbox', { name: 'Nota general del contacto' })).not.toBeInTheDocument()
    view.rerender(<ContactDetailSurface {...props} />)
    expect(screen.getByRole('textbox', { name: 'Nota general del contacto' })).toHaveValue('Nota general pendiente')
  })

  it('retains a hidden inert contact editor, blocks its saved submit, and restores its fields', async () => {
    const props = { contactId: 'contact-1', context: { type: 'program_participant' as const, id: 'participant-1' }, initialContact: contact, onClose: vi.fn() }
    const view = render(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByLabelText('Nombre visible'), { target: { value: 'Nombre sin guardar' } })
    const form = screen.getByRole('form', { name: 'Editar contacto' })
    const key = Object.keys(form).find(value => value.startsWith('__reactProps$'))!
    const submit = (form as any)[key].onSubmit
    view.rerender(<ContactDetailSurface {...props} readOnly onAddContextObservation={vi.fn()} />)
    expect(form.closest('[hidden][inert]')).not.toBeNull()
    expect(screen.queryByRole('form', { name: 'Editar contacto' })).not.toBeInTheDocument()
    await act(async () => submit({ preventDefault: vi.fn() }))
    expect(mocks.updateContact).not.toHaveBeenCalled()
    view.rerender(<ContactDetailSurface {...props} />)
    expect(screen.getByLabelText('Nombre visible')).toHaveValue('Nombre sin guardar')
    fireEvent.click(screen.getByRole('button', { name: 'Guardar contacto' }))
    await waitFor(() => expect(mocks.updateContact).toHaveBeenCalledOnce())
    expect(mocks.updateContact.mock.calls[0][0]).toMatchObject({ custom_name: 'Nombre sin guardar' })
  })

  it('protects a paused Contact draft through its public close handle', () => {
    const ref = createRef<ContactDetailSurfaceHandle>()
    const onClose = vi.fn()
    const props = { contactId: 'contact-1', context: { type: 'program_participant' as const, id: 'participant-1' }, onClose }
    const view = render(<ContactDetailSurface {...props} ref={ref} />)
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByLabelText('Nombre visible'), { target: { value: 'Pendiente en escritorio' } })
    view.rerender(<ContactDetailSurface {...props} ref={ref} readOnly />)
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    expect(ref.current?.canClose()).toBe(false)
    expect(ref.current?.requestClose()).toBe(false)
    expect(onClose).not.toHaveBeenCalled()
    view.rerender(<ContactDetailSurface {...props} ref={ref} />)
    expect(screen.getByLabelText('Nombre visible')).toHaveValue('Pendiente en escritorio')
  })

  it('pauses a general-note deletion confirmation and rejects its saved desktop callback', async () => {
    const remove = vi.fn().mockResolvedValue({ success: true })
    mocks.profileOverrides = { observationsLoaded: true, deleteObservation: remove, observations: [
      { id: 'owned-note', type: 'note', notes: 'Nota general', created_at: '2026-01-02T00:00:00Z', can_pin: true, can_edit: true, can_delete: true },
    ] }
    const props = { contactId: 'contact-1', context: { type: 'program_participant' as const, id: 'participant-1' }, onClose: vi.fn() }
    const view = render(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: /Historial general del contacto/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Eliminar nota' }))
    const button = screen.getByRole('button', { name: 'Confirmar' })
    const confirm = (button as any)[Object.keys(button).find(key => key.startsWith('__reactProps$'))!].onClick
    view.rerender(<ContactDetailSurface {...props} readOnly />)
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    await act(async () => { confirm() })
    expect(remove).not.toHaveBeenCalled()
    view.rerender(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(remove).toHaveBeenCalledOnce())
  })

  it('pauses Google removal until an explicit desktop confirmation', async () => {
    const desync = vi.fn().mockResolvedValue(undefined)
    mocks.googleSync.mockReturnValue({ statusLoading: false, connected: true, permissionDenied: false, synced: true, mutation: null, statusError: '', actionError: '', feedback: '', retryStatus: vi.fn(), sync: vi.fn(), desync })
    const props = { contactId: 'contact-1', context: { type: 'program_participant' as const, id: 'participant-1' }, onClose: vi.fn() }
    const view = render(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Quitar contacto de Google Contacts' }))
    const button = screen.getByRole('button', { name: 'Confirmar' })
    const confirm = (button as any)[Object.keys(button).find(key => key.startsWith('__reactProps$'))!].onClick
    view.rerender(<ContactDetailSurface {...props} readOnly />)
    await act(async () => { confirm() })
    expect(desync).not.toHaveBeenCalled()
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    view.rerender(<ContactDetailSurface {...props} />)
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar' }))
    await waitFor(() => expect(desync).toHaveBeenCalledOnce())
  })

  it('can open a linked conversation without using LID digits as a phone', () => {
    const prepare = vi.fn(), open = vi.fn()
    mocks.profileOverrides = { contact: { ...contact, phone: null, jid: '12345678@lid' } }
    render(<ContactDetailSurface contactId={contact.id} context={{ type: 'lead', id: 'lead' }} onClose={vi.fn()} onPrepareMessage={prepare} onSendMessage={open} />)
    expect(prepare).toHaveBeenCalledWith('')
    fireEvent.click(screen.getByRole('button', { name: /Enviar mensaje a/ }))
    expect(open).toHaveBeenCalledWith('')
  })

  it('enables Mensaje after saving an eligible alias and opens the exact linked chat inside the panel', async () => {
    const prepare = vi.fn(), onUsernameLinked = vi.fn(), refresh = vi.fn()
    const props = {
      contactId: contact.id, context: { type: 'lead' as const, id: 'lead' }, onClose: vi.fn(),
      onPrepareMessage: prepare, onSendMessage: vi.fn(), onUsernameLinked, canStartUsername: true,
      messageDisabled: true, messageNotice: 'Sin historial',
    }
    const manual = { ...contact, phone: null, jid: 'manual_1@clarin.contact' }
    const capabilities = { can_view: true, can_edit: true, can_lookup_whatsapp_username: true }
    mocks.profileOverrides = { contact: manual, refresh }
    const fetcher = vi.fn()
      .mockResolvedValueOnce(Response.json({ success: true, devices: [{ id: 'line', name: 'Línea', status: 'connected', runtime_capabilities: { can_start_chat: true, can_check_whatsapp: true } }] }))
      .mockResolvedValueOnce(Response.json({ success: true, proof: 'ok', expires: 100 }))
      .mockResolvedValueOnce(Response.json({ success: true, chat_id: 'linked' }))
    vi.stubGlobal('fetch', fetcher)
    const view = render(<ContactDetailSurface {...props} />)
    const message = () => screen.getByRole('button', { name: /Enviar mensaje a/ })
    expect(message()).toBeDisabled()
    mocks.profileOverrides = { contact: { ...manual, whatsapp_username: 'anotado' }, capabilities, refresh }
    view.rerender(<ContactDetailSurface {...props} />)
    expect(prepare).toHaveBeenCalledTimes(2)
    expect(message()).toBeEnabled()
    expect(screen.queryByText('Sin historial')).toBeNull()
    expect(fetcher).not.toHaveBeenCalled()
    fireEvent.click(message())
    const confirm = await screen.findByRole('button', { name: /Vincular y abrir/ })
    expect(onUsernameLinked).not.toHaveBeenCalled()
    fireEvent.click(confirm)
    await waitFor(() => expect(onUsernameLinked).toHaveBeenCalledWith('linked', 'line', contact.id))
    expect(refresh).toHaveBeenCalledOnce()
    expect(props.onSendMessage).not.toHaveBeenCalled()
    expect(fetcher.mock.calls.map(([url]) => url)).toEqual(['/api/devices', '/api/chats/username/resolve', '/api/chats/username/open'])
    for (const [, options] of fetcher.mock.calls.slice(1)) {
      expect(JSON.parse(options.body)).toMatchObject({ contact_id: contact.id, device_id: 'line', username: '@anotado' })
    }
    expect(screen.queryByRole('dialog', { name: 'Mensaje por WhatsApp' })).toBeNull()
  })

  it('keeps history as first choice and prevents username lookup without eligibility', () => {
    const props = { contactId: contact.id, context: { type: 'contact' as const, id: contact.id }, onClose: vi.fn(),
      onSendMessage: vi.fn(), onUsernameLinked: vi.fn(), canStartUsername: true, messageDisabled: true }
    const manual = { ...contact, phone: null, jid: 'manual_1@clarin.contact', whatsapp_username: 'anotado' }
    const capabilities = { can_view: true, can_edit: true, can_lookup_whatsapp_username: true }
    mocks.profileOverrides = { contact: manual, capabilities }
    const view = render(<ContactDetailSurface {...props} canStartUsername={false} messageDisabled={false} messageLabel="Ver conversación" />)
    fireEvent.click(screen.getByRole('button', { name: /Ver conversación de/ }))
    expect(props.onSendMessage).toHaveBeenCalledWith('')
    view.rerender(<ContactDetailSurface {...props} readOnly />)
    expect(screen.queryByRole('button', { name: /Enviar mensaje a/ })).toBeNull()
    for (const changes of [{ phone: '51999999999' }, { do_not_contact: true }, { whatsapp_username: '' }]) {
      mocks.profileOverrides = { contact: { ...manual, ...changes }, capabilities }
      view.rerender(<ContactDetailSurface {...props} />)
      expect(screen.getByRole('button', { name: /Enviar mensaje a/ })).toBeDisabled()
    }
    mocks.profileOverrides = { contact: manual }
    view.rerender(<ContactDetailSurface {...props} />)
    expect(screen.getByRole('button', { name: /Enviar mensaje a/ })).toBeDisabled()
  })

  it('distinguishes declared and observed usernames, saving only the declared field', async () => {
    mocks.profileOverrides = { contact: { ...contact, whatsapp_username: 'inicial', observed_whatsapp_username: 'observado' } }
    render(<ContactDetailSurface contactId={contact.id} context={{ type: 'contact', id: contact.id }} onClose={vi.fn()} />)
    expect(screen.getByText('@inicial')).toBeVisible()
    expect(screen.getByText('@observado')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    const field = screen.getByRole('textbox', { name: 'Usuario de WhatsApp' })
    expect(field).toHaveValue('inicial')
    fireEvent.change(field, { target: { value: '12345678' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar contacto' }))
    expect(mocks.updateContact).not.toHaveBeenCalled()
    fireEvent.change(field, { target: { value: ' @nuevo.1 ' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar contacto' }))
    await waitFor(() => expect(mocks.updateContact).toHaveBeenCalledOnce())
    expect(mocks.updateContact.mock.calls[0][0]).toMatchObject({ whatsapp_username: 'nuevo.1' })
    expect(mocks.updateContact.mock.calls[0][0]).not.toHaveProperty('observed_whatsapp_username')
  })

  it('checks message availability and presents no-channel guidance without an error alert', () => {
    const prepare = vi.fn()
    const retry = vi.fn()
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} onSendMessage={vi.fn()} onPrepareMessage={prepare} messageDisabled messageNotice="Para enviar mensajes, conecta un dispositivo de WhatsApp Web." onRetryMessage={retry} />)
    expect(prepare).toHaveBeenCalledWith(contact.phone)
    expect(screen.getByRole('button', { name: /Enviar mensaje a/ })).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('conecta un dispositivo')
    expect(screen.queryByRole('alert')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Actualizar disponibilidad' }))
    expect(retry).toHaveBeenCalledOnce()
  })

  it('keeps the historical conversation action available without a sending channel', () => {
    const open = vi.fn()
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} onSendMessage={open} messageLabel="Ver conversación" messageNotice="Puedes consultar esta conversación." />)
    fireEvent.click(screen.getByRole('button', { name: /Ver conversación de/ }))
    expect(open).toHaveBeenCalledWith(contact.phone)
  })

  it('renders assigned tag text with contrast without changing its saved background', () => {
    mocks.profileOverrides = { contact: { ...contact, structured_tags: [
      { id: 'indigo-tag', name: 'Seguimiento', color: '#6366f1' },
      { id: 'yellow-tag', name: 'Prioridad', color: '#FFFF00' },
    ] } }
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'chat', id: 'chat-1' }} initialContact={contact} onClose={vi.fn()} />)

    expect(screen.getByText('Seguimiento').parentElement).toHaveStyle({ backgroundColor: '#6366f1', color: '#FFFFFF' })
    expect(screen.getByText('Prioridad').parentElement).toHaveStyle({ backgroundColor: '#FFFF00', color: '#0F172A' })
    expect(screen.getByRole('button', { name: 'Quitar etiqueta Seguimiento' }).querySelector('svg')).toHaveAttribute('stroke', 'currentColor')
    expect(mocks.updateContact).not.toHaveBeenCalled()
  })

  it('focuses a general note and protects its draft when the detail closes', async () => {
    const ref = createRef<ContactDetailSurfaceHandle>()
    const onClose = vi.fn()
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    render(<ContactDetailSurface ref={ref} contactId="contact-1" context={{ type: 'chat', id: 'chat-1' }} initialContact={contact} onClose={onClose} />)
    fireEvent.click(screen.getByRole('button', { name: /^Observación$/ }))
    const composer = screen.getByRole('textbox', { name: 'Nota general del contacto' })
    await waitFor(() => expect(composer).toHaveFocus())
    fireEvent.change(composer, { target: { value: 'Pendiente de terminar' } })
    expect(ref.current?.requestClose()).toBe(false)
    expect(confirm).toHaveBeenCalledWith('Hay una nota sin guardar. ¿Deseas cerrar y descartarla?')
    expect(onClose).not.toHaveBeenCalled()
    expect(composer).toHaveValue('Pendiente de terminar')
    confirm.mockReturnValue(true)
    expect(ref.current?.canClose()).toBe(true)
    expect(onClose).not.toHaveBeenCalled()
  })

  it('preserves typing made while a note is saving and deduplicates a double click', async () => {
    let resolveSave!: (value: unknown) => void
    mocks.createObservation.mockImplementation(() => new Promise(resolve => { resolveSave = resolve }))
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'chat', id: 'chat-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /^Observación$/ }))
    const composer = screen.getByRole('textbox', { name: 'Nota general del contacto' })
    fireEvent.change(composer, { target: { value: 'Nota enviada' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar nota' }))
    fireEvent.click(screen.getByRole('button', { name: 'Guardar nota' }))
    expect(mocks.createObservation).toHaveBeenCalledTimes(1)
    fireEvent.change(composer, { target: { value: 'La siguiente nota' } })
    fireEvent.click(screen.getByRole('button', { name: 'Formato' }))
    await act(async () => { resolveSave({ success: true }) })
    expect(composer).toHaveValue('La siguiente nota')
    expect(screen.getByRole('button', { name: 'Formato' })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('status')).toHaveTextContent('Nota guardada.')
  })

  it('saves formatting only on the requested contact note', async () => {
    mocks.createObservation.mockResolvedValue({ success: true })
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'chat', id: 'chat-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /^Observación$/ }))
    const composer = screen.getByRole('textbox', { name: 'Nota general del contacto' })
    const toggle = screen.getByRole('button', { name: 'Formato' })
    const save = screen.getByRole('button', { name: 'Guardar nota' })
    expect(toggle).toHaveAttribute('aria-pressed', 'false')
    fireEvent.click(toggle)
    fireEvent.change(composer, { target: { value: '*Pago*' } })
    fireEvent.click(save)
    await waitFor(() => expect(composer).toHaveValue(''))
    expect(mocks.createObservation).toHaveBeenCalledWith('*Pago*', true)
    expect(toggle).toHaveAttribute('aria-pressed', 'false')
    fireEvent.change(composer, { target: { value: '*Pago*' } })
    fireEvent.click(save)
    await waitFor(() => expect(composer).toHaveValue(''))
    expect(mocks.createObservation).toHaveBeenLastCalledWith('*Pago*', false)
  })

  it('allows disabling formatting without changing a note’s text', async () => {
    const update = vi.fn().mockResolvedValue({ success: true })
    const note = { id: 'a', type: 'note', notes: '*Pago*', formatted: true, created_at: '2026-01-02T00:00:00Z', can_edit: true }
    mocks.profileOverrides = { observationsLoaded: true, updateObservation: update, observations: [note] }
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'program_participant', id: 'participant-1' }} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /Historial general del contacto/ }))
    expect(screen.getByText('Pago').tagName).toEqual('STRONG')
    fireEvent.click(screen.getByRole('button', { name: 'Editar nota' }))
    const toggle = screen.getByRole('button', { name: 'Formato' })
    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(toggle)
    fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(update).toHaveBeenCalledWith(note, '*Pago*', false))
  })

  it('opens the general composer from the primary action while history stays collapsed, including errors', async () => {
    mocks.createObservation.mockResolvedValue({ success: false, error: 'Fallo controlado de guardado' })
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'chat', id: 'chat-1' }} initialContact={contact} onClose={vi.fn()} />)
    expect(screen.getByRole('region', {name: 'Observaciones del contacto'})).toBeVisible()
    expect(screen.queryByText('Ver menos')).toBeNull()
    expect(screen.getByRole('button', { name: 'Añadir nota general' })).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /^Observación$/ }))
    fireEvent.change(screen.getByPlaceholderText(/Escribe una observación/), { target: { value: 'Nueva nota' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar nota' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Fallo controlado de guardado')
    expect(screen.queryByText('Ver menos')).toBeNull()
    expect(mocks.refreshObservations).not.toHaveBeenCalled()
    expect(screen.getByPlaceholderText(/Escribe una observación/)).toHaveValue('Nueva nota')
  })

  it('gates pin by the note permission and disables every note control while pending', () => {
    mocks.profileOverrides = { observations: [
      { id: 'other-note', type: 'note', notes: 'Otra autora', created_at: '2026-01-01T00:00:00Z', can_pin: false, can_edit: false, can_delete: false },
      { id: 'owned-note', type: 'note', notes: 'Propia', created_at: '2026-01-02T00:00:00Z', can_pin: true, can_edit: true, can_delete: true },
    ], pendingObservationIds: new Set(['owned-note']), observationsLoaded: true }
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /Historial general del contacto/ }))
    expect(screen.getAllByRole('button', { name: 'Fijar nota' })).toHaveLength(1)
    expect(screen.getByRole('button', { name: 'Fijar nota' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Editar nota' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Eliminar nota' })).toBeDisabled()
  })

  it('requests another history page at the end of the local window', async () => {
    mocks.profileOverrides = { observations: Array.from({ length: 50 }, (_, index) => ({ id: `note-${index}`, type: 'note', notes: `Fila ${index}`, created_at: '2026-01-01T00:00:00Z' })), observationsLoaded: true, observationsHasMore: true }
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /Historial general del contacto/ }))
    for (let index = 0; index < 5; index++) { fireEvent.click(screen.getByRole('button', { name: 'Mostrar más' })); await waitFor(() => expect(screen.getByText(`Fila ${Math.min(14 + index * 10, 49)}`, { exact: true })).toBeVisible()) }
    expect(mocks.loadMoreObservations).toHaveBeenCalledTimes(1)
  })

  it('offers a retry when the initial history request failed', () => {
    mocks.profileOverrides = { observationsError: 'Fallo temporal del historial', observationsLoaded: false }
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: /Historial general del contacto/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar historial' }))
    expect(mocks.refreshObservations).toHaveBeenCalledTimes(2)
  })

  it('always exposes Google Contacts without requiring an accordion', () => {
    mocks.googleSync.mockReturnValue({
      statusLoading: false,
      connected: true,
      permissionDenied: false,
      synced: false,
      mutation: null,
      statusError: '',
      actionError: '',
      feedback: '',
      retryStatus: vi.fn(),
      sync: vi.fn(),
      desync: vi.fn(),
    })
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={vi.fn()} />)

    expect(screen.getByRole('region', { name: 'Google Contacts' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Sincronizar contacto con Google Contacts' })).toBeVisible()
  })

  it('renders one timeline, its origin and the latest observations without an extra click', () => {
    mocks.profileOverrides = {observationCount:3, observationsLoaded:true, observations:['primera','segunda','tercera'].map((notes,id) => ({id:String(id), notes, type:'note', source_label:'Oportunidad · Taller', created_at:'2026-01-01T00:00:00Z'}))}
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'lead', id: 'lead-1' }} initialContact={contact}
        onClose={vi.fn()} contextSummary={<div>Contexto comercial</div>} relatedTasks={<EmbeddedPanel>Tareas CRM</EmbeddedPanel>} />)
    expect(screen.getAllByRole('region',{name:'Observaciones del contacto'})).toHaveLength(1)
    expect(screen.getAllByText(/Oportunidad · Taller/)).toHaveLength(2)
    expect(screen.queryByText('tercera')).toBeNull()
    fireEvent.click(screen.getByRole('button',{name:/Historial general/}))
    expect(screen.getByText('tercera')).toBeVisible()
    expect(screen.getByText('Contexto comercial')).toBeVisible()
  })

  it('saves only the username from the quick editor', async () => {
    mocks.updateContact.mockResolvedValue({success:true})
    render(<ContactDetailSurface contactId="contact-1" context={{type:'contact',id:'contact-1'}} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByText('+ Usuario de WhatsApp'))
    fireEvent.change(screen.getByLabelText('Usuario de WhatsApp'), {target:{value:'@nuevo_2026'}})
    fireEvent.click(screen.getByRole('button',{name:'Guardar'}))
    await waitFor(() => expect(mocks.updateContact).toHaveBeenCalledWith({whatsapp_username:'nuevo_2026'}))
  })

  it('uses date-only drafts for birth and custom fields and writes only on Guardar contacto', async () => {
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'event_participant', id: 'participant-1' }} initialContact={contact} onClose={vi.fn()} />)

    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    expect(screen.getByRole('form', { name: 'Editar contacto' })).toBeInTheDocument()
    expect(document.querySelector('input[type="date"]')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Renovación: 15/06/2026' })).toBeInTheDocument()

    const birthTrigger = screen.getByRole('button', { name: 'Fecha de nacimiento: 04/05/1992' })
    fireEvent.click(birthTrigger)
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(screen.getByRole('form', { name: 'Editar contacto' })).toBeInTheDocument()
    expect(screen.queryByRole('dialog', { name: 'Elegir Fecha de nacimiento' })).not.toBeInTheDocument()
    expect(mocks.updateContact).not.toHaveBeenCalled()

    fireEvent.click(birthTrigger)
    fireEvent.click(document.querySelector('[data-date-key="1992-05-08"]') as HTMLButtonElement)
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    expect(screen.getByText('Cambios sin guardar')).toBeInTheDocument()
    expect(mocks.updateContact).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: 'Guardar contacto' }))
    await waitFor(() => expect(mocks.updateContact).toHaveBeenCalledTimes(1))
    expect(mocks.updateContact).toHaveBeenCalledWith(expect.objectContaining({
      birth_date: '1992-05-08',
      custom_field_values: [expect.objectContaining({ field_id: 'field-date', value_date: '2026-06-15' })],
    }))
  })

  it('waits for tag creation before saving the complete Contact editor', async () => {
    vi.useFakeTimers()
    let complete!: (result: any) => void
    vi.mocked(api).mockResolvedValueOnce({ success: true, data: { success: true, tags: [], can_create: true } }).mockReturnValueOnce(new Promise(resolve => { complete = resolve }))
    render(<ContactDetailSurface contactId="contact-1" context={{ type: 'lead', id: 'lead-1' }} initialContact={contact} onClose={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByPlaceholderText('Nombre sincronizado o registrado'), { target: { value: 'Editado' } })
    fireEvent.change(screen.getByRole('combobox'), { target: { value: 'Nueva' } })
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    fireEvent.click(screen.getByRole('option', { name: 'Crear “Nueva”' }))
    expect(screen.getByRole('button', { name: 'Guardar contacto' })).toBeDisabled()
    fireEvent.submit(screen.getByRole('form', { name: 'Editar contacto' }))
    expect(mocks.updateContact).not.toHaveBeenCalled()
    await act(async () => { complete({ success: true, data: { success: true, tag: { id: 'new-id', name: 'Nueva', color: '#6366F1' } } }) })
    expect(screen.getByRole('button', { name: 'Guardar contacto' })).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Guardar contacto' }))
    await act(async () => { await Promise.resolve() })
    expect(mocks.updateContact).toHaveBeenCalledWith(expect.objectContaining({ tag_ids: ['new-id'] }))
  }, 10000)

  it('exposes the same dirty-draft close guard to an owning operational window', () => {
    const ref = createRef<ContactDetailSurfaceHandle>()
    const onClose = vi.fn()
    const confirmClose = vi.spyOn(window, 'confirm').mockReturnValue(false)
    render(<ContactDetailSurface ref={ref} contactId="contact-1" context={{ type: 'contact', id: 'contact-1' }} initialContact={contact} onClose={onClose} />)

    fireEvent.click(screen.getByRole('button', { name: 'Editar' }))
    fireEvent.change(screen.getByLabelText('Nombre visible'), { target: { value: 'Gabriela actualizada' } })

    expect(ref.current?.requestClose()).toBe(false)
    expect(confirmClose).toHaveBeenCalledWith('Hay cambios del contacto sin guardar. ¿Deseas cerrar y descartarlos?')
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('form', { name: 'Editar contacto' })).toBeInTheDocument()

    confirmClose.mockReturnValue(true)
    expect(ref.current?.requestClose()).toBe(true)
    expect(onClose).toHaveBeenCalledTimes(1)
  })
})

it('shows the complete contact reference and never calls an extra-only profile phone-less', () => {
  const id = '45de67fa-1000-4000-8000-000000000002'
  mocks.profileOverrides = { contact: { ...contact, id, phone: null, extra_phones: [{ id: 'extra', phone: '51900000003' }] } }
  render(<ContactDetailSurface contactId={id} context={{ type: 'contact', id }} onClose={vi.fn()} />)
  expect(screen.getByText('ID ' + id)).toBeVisible()
  expect(screen.getByRole('button', { name: /Copiar ID/ })).toBeVisible()
  expect(screen.getByText('Sin teléfono principal')).toBeVisible()
  expect(screen.queryByText('Sin teléfono registrado')).toBeNull()
})

it('does not assert absence before all registered numbers are known', () => {
  const props = { contactId: contact.id, context: { type: 'contact' as const, id: contact.id }, onClose: vi.fn() }
  const phoneLess = { ...contact, phone: null, extra_phones: [] }
  mocks.profileOverrides = { contact: phoneLess, error: 'Sin conexión' }
  const view = render(<ContactDetailSurface {...props} />)
  expect(screen.getByText('Sin teléfono principal')).toBeVisible()
  mocks.profileOverrides = { contact: phoneLess, refreshing: true }
  view.rerender(<ContactDetailSurface {...props} />)
  expect(screen.getByText('Sin teléfono principal')).toBeVisible()
  mocks.profileOverrides = { contact: phoneLess }
  view.rerender(<ContactDetailSurface {...props} />)
  expect(screen.getByText('Sin teléfono registrado')).toBeVisible()
})
