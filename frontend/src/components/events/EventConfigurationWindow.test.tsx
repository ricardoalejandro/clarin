import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import EventConfigurationWindow from './EventConfigurationWindow'

const { mockApi, socketListeners } = vi.hoisted(() => ({ mockApi: vi.fn(), socketListeners: new Set<(message: unknown) => void>() }))
vi.mock('@/lib/api', () => ({ api: mockApi, subscribeWebSocket: (listener: (message: unknown) => void) => { socketListeners.add(listener); return () => socketListeners.delete(listener) } }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => 'account:user', subscribeAuthScope: () => () => {} }))
vi.mock('@/components/operational-window/OperationalWindowShell', () => ({ default: ({ open, children, footer }: { open: boolean; children: ReactNode; footer: ReactNode }) => open ? <section>{children}{footer}</section> : null }))
vi.mock('@/components/task-work/TaskContainerAppearance', () => ({ TaskColorPicker: () => <span>Color</span> }))
vi.mock('@/components/task-work/TaskSelectPicker', () => ({ TaskSelectPicker: ({ value, options, onChange, label }: { value: string; options: Array<{ value: string; label: string }>; onChange: (value: string) => void; label: string }) => <select aria-label={label} value={value} onChange={event => onChange(event.target.value)}>{options.map(option => <option key={option.value} value={option.value}>{option.label}</option>)}</select> }))
vi.mock('./EventStageEditor', () => ({ default: ({ stages, onChange }: { stages: Array<{ name: string }>; onChange: (stages: Array<{ name: string }>) => void }) => <input aria-label="Etapa de prueba" value={stages[0]?.name || ''} onChange={event => onChange(stages.map((stage, index) => index ? stage : { ...stage, name: event.target.value }))} /> }))
vi.mock('./EventRulesEditor', () => ({ default: () => <span>Reglas cargadas</span> }))

const event = { id: 'event-a', name: 'Evento original', color: '#123456', status: 'active', updated_at: '2026-10-12T12:00:00Z' }
const layout = { success: true, pipeline_id: 'pipeline-a', revision: 2, stages: [{ id: 'stage-a', name: 'Invitados', color: '#123456', position: 0, participant_count: 20 }] }
afterEach(cleanup)
beforeEach(() => {
  vi.clearAllMocks()
  mockApi.mockImplementation(async (url: string, options?: RequestInit) => {
    if (url.endsWith('/stages/layout')) return { success: true, data: layout }
    if (url.endsWith('/tags')) return { success: true, data: { success: true, tags: [], formula_mode: 'OR', tag_formula_type: 'simple' } }
    return { success: true, data: { success: true, event: options?.method === 'PUT' ? { ...event, ...JSON.parse(String(options.body)) } : event } }
  })
})
describe('event configuration sections', () => {
  it('keeps incomplete dates in their section and submits the latest valid date and time', async () => {
    render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
    await screen.findByLabelText('Nombre del evento')
    const start = screen.getByRole('textbox', { name: 'Inicio del evento' })
    fireEvent.change(start, { target: { value: '14/10/' } })
    expect(screen.getByRole('button', { name: 'Guardar datos' })).toBeDisabled()
    fireEvent.click(screen.getByRole('tab', { name: 'Etapas' }))
    expect(screen.getByRole('tab', { name: /Datos/ })).toHaveAttribute('aria-selected', 'true')
    expect(start).toHaveValue('14/10/')
    expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar' }))
    expect(screen.getByRole('alertdialog', { name: 'Descartar cambios pendientes' })).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.change(start, { target: { value: '14/10/2026' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Inicio del evento: hora' }), { target: { value: '14:35' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    await waitFor(() => expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(1))
    const write = mockApi.mock.calls.find(([, options]) => options?.method === 'PUT')!
    expect(JSON.parse(write[1].body)).toMatchObject({ event_date: new Date('2026-10-14T14:35').toISOString() })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Guardar datos' })).toBeDisabled())
  })

  it('saves only metadata and leaves the window open', async () => {
    const saved = vi.fn(), close = vi.fn()
    render(<EventConfigurationWindow open eventId="event-a" onClose={close} onSaved={saved} />)
    const name = await screen.findByLabelText('Nombre del evento')
    fireEvent.change(name, { target: { value: 'Nueva jornada' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    await waitFor(() => expect(saved).toHaveBeenCalledWith('event-a', 'data', expect.anything()))
    const mutations = mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')
    expect(mutations).toHaveLength(1)
    expect(mutations[0][0]).toBe('/api/events/event-a')
    expect(JSON.parse(mutations[0][1].body)).toMatchObject({ name: 'Nueva jornada', expected_updated_at: event.updated_at })
    expect(mockApi.mock.calls.some(([url]) => url.includes('/tags'))).toBe(false)
    expect(close).not.toHaveBeenCalled()
    expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Nueva jornada')
  })
  it('preserves independent drafts across tabs and a failed stage save', async () => {
    const saved = vi.fn()
    render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} onSaved={saved} />)
    fireEvent.change(await screen.findByLabelText('Nombre del evento'), { target: { value: 'Borrador de datos' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Etapas' }))
    fireEvent.change(await screen.findByLabelText('Etapa de prueba'), { target: { value: 'Primer contacto' } })
    fireEvent.click(screen.getByRole('tab', { name: /Datos/ }))
    expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Borrador de datos')
    fireEvent.click(screen.getByRole('tab', { name: /Etapas/ }))
    expect(screen.getByLabelText('Etapa de prueba')).toHaveValue('Primer contacto')
    mockApi.mockResolvedValueOnce({ success: false, error: 'Sin conexión', status: 503 })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar etapas' }))
    expect(await screen.findByText('Sin conexión')).toBeVisible()
    expect(screen.getByLabelText('Etapa de prueba')).toHaveValue('Primer contacto')
    expect(saved).not.toHaveBeenCalled()
  })
  it('retains a conflict draft and requires explicit reload', async () => {
    render(<EventConfigurationWindow open eventId="event-a" initialSection="stages" onClose={vi.fn()} />)
    fireEvent.change(await screen.findByLabelText('Etapa de prueba'), { target: { value: 'Pendiente local' } })
    mockApi.mockResolvedValueOnce({ success: false, error: 'Etapas cambiaron', status: 409 })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar etapas' }))
    await screen.findByText('Etapas cambiaron')
    expect(screen.getByLabelText('Etapa de prueba')).toHaveValue('Pendiente local')
    expect(screen.getByRole('button', { name: 'Guardar etapas' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Recargar esta sección' }))
    expect(screen.getByRole('alertdialog', { name: 'Recargar la sección' })).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    expect(screen.getByLabelText('Etapa de prueba')).toHaveValue('Pendiente local')
  })
  it('creates a safe draft and enables configuration without navigating away', async () => {
    const created = vi.fn()
    mockApi.mockResolvedValue({ success: true, data: { success: true, event: { ...event, status: 'draft' } } })
    render(<EventConfigurationWindow open onClose={vi.fn()} onCreated={created} folderId="folder-a" />)
    fireEvent.change(screen.getByLabelText('Nombre del evento'), { target: { value: 'Jornada nueva' } })
    expect(screen.getByRole('tab', { name: 'Etapas' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Crear borrador' }))
    await waitFor(() => expect(created).toHaveBeenCalledWith('event-a'))
    expect(JSON.parse(mockApi.mock.calls[0][1].body)).toMatchObject({ status: 'draft', folder_id: 'folder-a' })
    expect(screen.getByRole('tab', { name: 'Etapas' })).toBeEnabled()
  })
})

describe('metadata baseline after contextual saves', () => {
  it('preserves a dirty data draft and uses the canonical version after saving stages', async () => {
    const saved = vi.fn()
    let metadataReads = 0
    mockApi.mockImplementation(async (url: string, options?: RequestInit) => {
      if (url.endsWith('/stages/layout')) return { success: true, data: layout }
      if (options?.method === 'PUT') return { success: true, data: { success: true, event: { ...event, ...JSON.parse(String(options.body)) } } }
      metadataReads++
      return { success: true, data: { success: true, event: { ...event, updated_at: metadataReads > 1 ? '2026-10-12T13:00:00Z' : event.updated_at } } }
    })
    render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} onSaved={saved} />)
    fireEvent.change(await screen.findByLabelText('Nombre del evento'), { target: { value: 'Mi borrador' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Etapas' }))
    fireEvent.change(await screen.findByLabelText('Etapa de prueba'), { target: { value: 'Contacto inicial' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar etapas' }))
    await waitFor(() => expect(saved).toHaveBeenCalledWith('event-a', 'stages', expect.anything()))
    fireEvent.click(screen.getByRole('tab', { name: /Datos/ }))
    expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Mi borrador')
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    await waitFor(() => expect(saved).toHaveBeenCalledWith('event-a', 'data', expect.anything()))
    const dataWrite = mockApi.mock.calls.find(([url, options]) => url === '/api/events/event-a' && options?.method === 'PUT')
    expect(JSON.parse(dataWrite![1].body)).toMatchObject({ name: 'Mi borrador', expected_updated_at: '2026-10-12T13:00:00Z' })
  })
  it('does not bless a stale data draft when another editor changed metadata', async () => {
    const saved = vi.fn()
    let metadataReads = 0
    mockApi.mockImplementation(async (url: string) => {
      if (url.endsWith('/stages/layout')) return { success: true, data: layout }
      metadataReads++
      return { success: true, data: { success: true, event: metadataReads > 1 ? { ...event, name: 'Cambio remoto', updated_at: '2026-10-12T13:00:00Z' } : event } }
    })
    render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} onSaved={saved} />)
    fireEvent.change(await screen.findByLabelText('Nombre del evento'), { target: { value: 'Mi borrador' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Etapas' }))
    fireEvent.change(await screen.findByLabelText('Etapa de prueba'), { target: { value: 'Contacto inicial' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar etapas' }))
    await waitFor(() => expect(saved).toHaveBeenCalledWith('event-a', 'stages', expect.anything()))
    fireEvent.click(screen.getByRole('tab', { name: /Datos/ }))
    expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Mi borrador')
    expect(screen.getByRole('button', { name: 'Guardar datos' })).toBeDisabled()
    expect(screen.getByText(/Los datos cambiaron en otra sesión/)).toBeVisible()
  })
})

it('freezes an open window after a remote close while preserving the local draft', async () => {
  render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
  fireEvent.change(await screen.findByLabelText('Nombre del evento'), { target: { value: 'Borrador local' } })
  mockApi.mockResolvedValueOnce({ success: true, data: { success: true, event: { ...event, status: 'completed', updated_at: '2026-10-12T14:00:00Z' } } })
  socketListeners.forEach(listener => listener({ event: 'event_update', data: { event_id: 'event-a' } }))
  await screen.findByText('Este evento está cerrado. Su configuración e historial se conservan.')
  expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Borrador local')
  expect(screen.getByLabelText('Nombre del evento')).toBeDisabled()
  expect(screen.queryByRole('button', { name: 'Guardar datos' })).not.toBeInTheDocument()
  expect(screen.getByText(/Los datos cambiaron en otra sesión/)).toBeVisible()
})

it('navigates external section requests without resetting drafts', async () => {
  const props = { open: true, eventId: 'event-a', onClose: vi.fn() }
  const view = render(<EventConfigurationWindow {...props} initialSection="data" />)
  fireEvent.change(await screen.findByLabelText('Nombre del evento'), { target: { value: 'Nombre pendiente' } })
  view.rerender(<EventConfigurationWindow {...props} initialSection="stages" />)
  fireEvent.change(await screen.findByLabelText('Etapa de prueba'), { target: { value: 'Etapa pendiente' } })
  view.rerender(<EventConfigurationWindow {...props} initialSection="rules" />)
  await screen.findByText('Reglas cargadas')
  fireEvent.click(screen.getByRole('tab', { name: /Datos/ }))
  expect(screen.getByLabelText('Nombre del evento')).toHaveValue('Nombre pendiente')
  fireEvent.click(screen.getByRole('tab', { name: /Etapas/ }))
  expect(screen.getByLabelText('Etapa de prueba')).toHaveValue('Etapa pendiente')
  expect(mockApi.mock.calls.filter(([url]) => url === '/api/events/event-a')).toHaveLength(1)
})

it('dismisses a pending lifecycle mutation when the event closes remotely', async () => {
  render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
  await screen.findByLabelText('Nombre del evento')
  fireEvent.change(screen.getByLabelText('Estado del evento'), { target: { value: 'completed' } })
  fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
  expect(screen.getByRole('alertdialog', { name: 'Cerrar el evento' })).toBeVisible()
  mockApi.mockResolvedValueOnce({ success: true, data: { success: true, event: { ...event, status: 'completed', updated_at: '2026-10-12T14:00:00Z' } } })
  socketListeners.forEach(listener => listener({ event: 'event_update', data: { event_id: 'event-a' } }))
  await waitFor(() => expect(screen.queryByRole('alertdialog', { name: 'Cerrar el evento' })).not.toBeInTheDocument())
  expect(screen.getByLabelText('Nombre del evento')).toBeDisabled()
  expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(0)
})

describe('public bot profile in an event', () => {
  const profile = {
    revision: 4, enabled: false, registration_open: false, description: '', location: '', price: '', image_url: '', requirements: '', faq: '',
    timezone: 'America/Lima', schedule_mode: 'legacy', sessions: [], stage_map: {},
  }
  const install = (canEdit = true) => {
    let saved = profile
    mockApi.mockImplementation(async (url: string, options?: RequestInit) => {
      if (url.endsWith('/stages/layout')) return { success: true, data: layout }
      if (url.endsWith('/bot-profile')) {
        if (options?.method === 'PUT') saved = { ...JSON.parse(String(options.body)), revision: 5 }
        return { success: true, data: { success: true, can_edit: canEdit, profile: saved } }
      }
      if (url.includes('/bot-interests?')) return { success: true, data: { success: true, total: 1, interests: [
        { name: 'Contacto de prueba', contact_id: 'one', status: 'evaluating', session_ids: [], updated_at: '2027-02-20T10:00:00Z' },
      ] } }
      return { success: true, data: { success: true, event: { ...event, description: 'Información privada', location: 'Privado' } } }
    })
  }
  it('does not expose internal data, preserves bot drafts across visits and requires confirmation on first publication', async () => {
    install()
    const saved = vi.fn()
    render(<EventConfigurationWindow open eventId="event-a" initialSection="bot" onClose={vi.fn()} onSaved={saved} />)
    const description = await screen.findByLabelText('Descripción pública')
    expect(description).toHaveValue('')
    expect(screen.getByLabelText('Lugar o enlace público')).toHaveValue('')
    expect(screen.getByRole('radio', { name: 'Solo el equipo' })).toBeChecked()
    fireEvent.click(screen.getByRole('radio', { name: 'Informar' }))
    fireEvent.change(description, { target: { value: 'Encuentro abierto' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Consultas' }))
    expect(await screen.findByText('Contacto de prueba')).toBeVisible()
    expect(screen.getByText('Evaluando')).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Guardar ficha' })).toBeNull()
    fireEvent.click(screen.getByRole('tab', { name: /Ficha del bot/ }))
    expect(screen.getByLabelText('Descripción pública')).toHaveValue('Encuentro abierto')
    fireEvent.click(screen.getByRole('button', { name: 'Guardar ficha' }))
    expect(screen.getByRole('alertdialog', { name: 'Compartir la ficha' })).toBeVisible()
    expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar y guardar' }))
    await waitFor(() => expect(saved).toHaveBeenCalledWith('event-a', 'bot', expect.anything()))
    const writes = mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')
    expect(writes).toHaveLength(1)
    expect(writes[0][0]).toBe('/api/events/event-a/bot-profile')
    expect(JSON.parse(writes[0][1].body)).toEqual({ ...profile, description: 'Encuentro abierto', enabled: true })
    expect(screen.getByRole('button', { name: 'Guardar ficha' })).toBeDisabled()
  })
  it('keeps incomplete date edits and submits independent shifts without changing internal dates', async () => {
    install()
    render(<EventConfigurationWindow open eventId="event-a" initialSection="bot" onClose={vi.fn()} />)
    fireEvent.change(await screen.findByLabelText('Modalidad de inscripción'), { target: { value: 'choice' } })
    fireEvent.change(screen.getByLabelText('Inicio de fecha 1'), { target: { value: '20/02/' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Datos' }))
    expect(screen.getByLabelText('Inicio de fecha 1')).toHaveValue('20/02/')
    for (const n of [1, 2]) {
      fireEvent.change(screen.getByLabelText('Inicio de fecha ' + n), { target: { value: '20/02/2027' } })
      fireEvent.change(screen.getByLabelText('Inicio de fecha ' + n + ': hora'), { target: { value: n === 1 ? '10:00' : '16:00' } })
    }
    fireEvent.change(screen.getByLabelText('Cupos de fecha 1'), { target: { value: '25' } })
    fireEvent.change(screen.getByLabelText('Descripción pública'), { target: { value: 'Música' } })
    fireEvent.click(screen.getByRole('radio', { name: 'Informar e inscribir' }))
    fireEvent.click(screen.getByRole('button', { name: 'Guardar ficha' }))
    fireEvent.click(screen.getByRole('button', { name: 'Confirmar y guardar' }))
    await waitFor(() => expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(1))
    const write = mockApi.mock.calls.find(([, options]) => options?.method === 'PUT')!
    expect(JSON.parse(write[1].body)).toMatchObject({
      enabled: true, registration_open: true, schedule_mode: 'choice',
      sessions: [{ starts_at: new Date('2027-02-20T10:00').toISOString(), capacity: 25 }, { starts_at: new Date('2027-02-20T16:00').toISOString(), capacity: 0 }],
    })
  })
  it('freezes the draft on conflict and reloads only with consent', async () => {
    install()
    render(<EventConfigurationWindow open eventId="event-a" initialSection="bot" onClose={vi.fn()} />)
    fireEvent.change(await screen.findByLabelText('Descripción pública'), { target: { value: 'Borrador local' } })
    mockApi.mockResolvedValueOnce({ success: false, status: 409, error: 'Ficha modificada' })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar ficha' }))
    expect(await screen.findByText('Ficha modificada')).toBeVisible()
    expect(screen.getByLabelText('Descripción pública')).toHaveValue('Borrador local')
    expect(screen.getByRole('button', { name: 'Guardar ficha' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Recargar esta sección' }))
    fireEvent.click(screen.getByRole('button', { name: 'Reemplazar mi borrador' }))
    expect(await screen.findByLabelText('Descripción pública')).toHaveValue('')
  })
  it('previews only public content and does not fetch an external image before being asked', async () => {
    install()
    render(<EventConfigurationWindow open eventId="event-a" initialSection="bot" onClose={vi.fn()} />)
    fireEvent.change(await screen.findByLabelText('Descripción pública'), { target: { value: 'Taller para jóvenes' } })
    fireEvent.change(screen.getByLabelText('Enlace público de la imagen'), { target: { value: 'https://example.org/poster.jpg' } })
    fireEvent.click(screen.getByRole('button', { name: 'Vista previa' }))
    const preview = within(screen.getByRole('region', { name: 'Vista previa de la ficha' }))
    expect(preview.getByText('Taller para jóvenes')).toBeVisible()
    expect(preview.queryByText('Información privada')).toBeNull()
    expect(preview.queryByText('Privado')).toBeNull()
    expect(preview.queryByRole('img')).toBeNull()
    fireEvent.click(preview.getByRole('button', { name: 'Mostrar imagen externa' }))
    const poster = preview.getByRole('img')
    expect(poster).toHaveAttribute('src', 'https://example.org/poster.jpg')
    expect(poster).toHaveAttribute('referrerpolicy', 'no-referrer')
    fireEvent.error(poster)
    expect(preview.getByRole('alert')).toHaveTextContent('No se pudo mostrar')
    fireEvent.click(screen.getByRole('button', { name: 'Volver a la ficha' }))
    expect(screen.getByLabelText('Descripción pública')).toHaveValue('Taller para jóvenes')
    expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(0)
  })
  it('keeps editor controls read-only without bot permissions', async () => {
    install(false)
    render(<EventConfigurationWindow open eventId="event-a" initialSection="bot" onClose={vi.fn()} />)
    expect(await screen.findByLabelText('Descripción pública')).toBeDisabled()
    expect(screen.getByRole('radio', { name: 'Informar e inscribir' })).toBeDisabled()
    expect(screen.queryByRole('button', { name: 'Guardar ficha' })).toBeNull()
  })
})
