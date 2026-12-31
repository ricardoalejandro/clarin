import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import EventConfigurationWindow from './EventConfigurationWindow'
import type { EventRuleDraft } from './eventConfiguration'

const { mockApi, socketListeners } = vi.hoisted(() => ({ mockApi: vi.fn(), socketListeners: new Set<(message: unknown) => void>() }))
vi.mock('@/lib/api', () => ({ api: mockApi, subscribeWebSocket: (listener: (message: unknown) => void) => { socketListeners.add(listener); return () => socketListeners.delete(listener) } }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => 'account:user', subscribeAuthScope: () => () => {} }))
vi.mock('@/components/operational-window/OperationalWindowShell', () => ({ default: ({ open, children, footer }: { open: boolean; children: ReactNode; footer: ReactNode }) => open ? <section>{children}{footer}</section> : null }))
vi.mock('@/components/task-work/TaskContainerAppearance', () => ({ TaskColorPicker: () => <span>Color</span> }))
vi.mock('@/components/task-work/TaskSelectPicker', () => ({ TaskSelectPicker: ({ value, options, onChange, label }: { value: string; options: Array<{ value: string; label: string }>; onChange: (value: string) => void; label: string }) => <select aria-label={label} value={value} onChange={event => onChange(event.target.value)}>{options.map(option => <option key={option.value} value={option.value}>{option.label}</option>)}</select> }))
vi.mock('./EventStageEditor', () => ({ default: ({ stages, onChange }: { stages: Array<{ name: string }>; onChange: (stages: Array<{ name: string }>) => void }) => <input aria-label="Etapa de prueba" value={stages[0]?.name || ''} onChange={event => onChange(stages.map((stage, index) => index ? stage : { ...stage, name: event.target.value }))} /> }))
vi.mock('./EventRulesEditor', () => ({ default: ({ value, onChange }: { value: EventRuleDraft; onChange: (rule: EventRuleDraft) => void }) =>
  <><span>Reglas cargadas</span><button onClick={() => onChange({ ...value, tags: [{ id: 'tag', name: 'Tarde', color: '#123456' }] })}>Añadir Tarde</button>
    {value.tags.map(tag => <span key={tag.id}>{tag.name}</span>)}</> }))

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

describe('rule application', () => {
  function rulesFixture(policy: 'strict' | 'audit_only', status = 'active') {
    const rules = { policy_mode: policy, has_rules: true, rule_revision: 1 }
    const preview = { ...rules, event_status: status, created: 42, activated: 3, deactivated: 4, unchanged: 1, applied: false, fingerprint: 'impact' }
    const applied = { ...preview, applied: true, created: 2, activated: 1, deactivated: 0, rule_revision: 2 }
    let current = { ...event, status }
    mockApi.mockImplementation(async (url: string, options?: RequestInit) => {
      const success = (data: object) => ({ success: true, data: { success: true, ...data } })
      if (url.endsWith('/tags/preview')) return success({ impact: preview })
      if (url.endsWith('/tags')) {
        if (options?.method === 'PUT') return success({ impact: policy === 'strict' && status === 'active' ? applied : preview })
        return success({ ...rules, tags: [] })
      }
      if (options?.method === 'PUT') {
        current = { ...current, status: 'active' }
        return success({ event: current, membership_impact: policy === 'strict' ? applied : preview })
      }
      return success({ event: current })
    })
  }
  it('keeps a rule entered before creating the draft and previews it before writing', async () => {
    rulesFixture('strict', 'draft')
    render(<EventConfigurationWindow open onClose={vi.fn()} />)
    fireEvent.change(screen.getByLabelText('Nombre del evento'), { target: { value: 'Nuevo' } })
    fireEvent.click(screen.getByRole('tab', { name: 'Reglas' }))
    fireEvent.click(await screen.findByText('Añadir Tarde'))
    fireEvent.click(screen.getByRole('button', { name: 'Crear borrador y revisar impacto' }))
    const dialog = within(await screen.findByRole('alertdialog', { name: 'Impacto de las reglas' }))
    const preview = mockApi.mock.calls.find(([url]) => url.endsWith('/tags/preview'))!
    expect(JSON.parse(preview[1].body)).toMatchObject({include_tag_ids:['tag']})
    expect(mockApi.mock.calls.some(([,options]) => options?.method === 'PUT')).toBe(false)
    fireEvent.click(dialog.getByRole('button', { name: 'Guardar reglas' }))
    await waitFor(() => expect(mockApi.mock.calls.filter(([,options]) => options?.method === 'PUT')).toHaveLength(1))
    const write = mockApi.mock.calls.find(([,options]) => options?.method === 'PUT')!
    expect(JSON.parse(write[1].body)).toMatchObject({include_tag_ids:['tag'],preview_fingerprint:'impact'})
  })

  async function edit() {
    render(<EventConfigurationWindow open eventId="event-a" initialSection="rules" onClose={vi.fn()} />)
    fireEvent.click(await screen.findByText('Añadir Tarde'))
    fireEvent.click(screen.getByRole('button', { name: 'Revisar impacto' }))
    return within(await screen.findByRole('alertdialog', { name: 'Impacto de las reglas' }))
  }
  it.each([
    ['audit_only', 'active', 'Guardar reglas', 'Simulación en modo auditoría', 'En modo auditoría no se realizaron altas'],
    ['strict', 'draft', 'Guardar reglas', 'Estimación para el borrador', 'Reglas guardadas en el borrador'],
    ['strict', 'active', 'Aplicar reglas', 'Al confirmar se actualizarán', 'Altas 2 · Reactivaciones 1 · Bajas 0'],
  ] as const)('shows projected and actual changes for %s in %s', async (policy, status, label, confirmation, notice) => {
    rulesFixture(policy, status)
    const dialog = await edit()
    expect(dialog.getByText('42')).toBeVisible()
    expect(dialog.getByText(new RegExp(confirmation))).toBeVisible()
    expect(mockApi.mock.calls.some(([, options]) => options?.method === 'PUT')).toBe(false)
    fireEvent.click(dialog.getByRole('button', { name: label }))
    await screen.findByText(new RegExp(notice))
    expect(screen.queryByText(/Altas 42/)).not.toBeInTheDocument()
    const writes = mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')
    expect(writes).toHaveLength(1)
    expect(JSON.parse(writes[0][1].body)).toMatchObject({ expected_rule_revision: 1, preview_fingerprint: 'impact', include_tag_ids: ['tag'] })
  })
  it.each(['strict', 'audit_only'] as const)('explains draft activation and uses membership_impact for %s', async policy => {
    rulesFixture(policy, 'draft')
    render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
    fireEvent.change(await screen.findByLabelText('Estado del evento'), { target: { value: 'active' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar datos' }))
    const dialog = within(await screen.findByRole('alertdialog', { name: 'Activar el evento' }))
    expect(dialog.getByText(policy === 'strict' ? /Se aplicarán las reglas/ : /cuenta está en modo auditoría/)).toBeVisible()
    fireEvent.click(dialog.getByRole('button', { name: 'Activar evento' }))
    await screen.findByText(policy === 'strict' ? /Evento activado.*Altas 2/ : /Evento activado.*modo auditoría/)
  })
  it('invalidates a pending confirmation on a remote rule change and preserves the draft', async () => {
    rulesFixture('strict')
    await edit()
    await act(async () => socketListeners.forEach(listener => listener({ event: 'event_update', data: { event_id: 'event-a', action: 'rule_updated', rule_revision: 2 } })))
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    expect(screen.getByText('Tarde')).toBeVisible()
    expect(screen.getByText(/Las reglas cambiaron/)).toBeVisible()
    expect(mockApi.mock.calls.some(([, options]) => options?.method === 'PUT')).toBe(false)
  })
  it('keeps the pending edit when the server rejects a stale preview', async () => {
    rulesFixture('strict')
    const dialog = await edit()
    mockApi.mockResolvedValueOnce({ success: false, error: 'Impacto desactualizado', status: 409 })
    fireEvent.click(dialog.getByRole('button', { name: 'Aplicar reglas' }))
    await screen.findByText('Impacto desactualizado')
    expect(screen.getByText('Tarde')).toBeVisible()
    expect(screen.queryByText(/Reglas aplicadas/)).not.toBeInTheDocument()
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

it('requires confirmation and binds reactivation to the exact closed version', async () => {
  mockApi.mockImplementation(async (url: string) => ({ success: true, data: { success: true,
    event: url.endsWith('/reactivate') ? event : { ...event, status: 'completed' } } }))
  render(<EventConfigurationWindow open eventId={event.id} onClose={vi.fn()} />)
  fireEvent.click(await screen.findByRole('button', { name: 'Reactivar evento' }))
  expect(mockApi.mock.calls.some(([url]) => url.endsWith('/reactivate'))).toBe(false)
  fireEvent.click(screen.getAllByRole('button', { name: 'Reactivar evento' }).at(-1)!)
  await waitFor(() => expect(mockApi).toHaveBeenCalledWith('/api/events/event-a/reactivate', expect.objectContaining({
    method: 'POST', body: expect.any(String),
  })))
  const write = mockApi.mock.calls.find(([url]) => url.endsWith('/reactivate'))!
  expect(JSON.parse(write[1].body)).toMatchObject({ confirm: true, expected_updated_at: event.updated_at })
})

it('saves several explicit dates and removes an intermediate date without shifting the others', async () => {
  render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
  await screen.findByLabelText('Nombre del evento')
  fireEvent.click(screen.getByRole('button', { name:'Fechas específicas' }))
  for (let n=1; n<=4; n++) {
    if (n>1) fireEvent.click(screen.getByRole('button', { name:'Añadir fecha' }))
    const label = 'Inicio de la fecha ' + n
    fireEvent.change(screen.getByRole('textbox', { name:label }), {target:{value:'0'+n+'/02/2031'}})
    fireEvent.change(screen.getByRole('textbox', { name:label+': hora' }), {target:{value:'19:30'}})
  }
  fireEvent.click(screen.getByRole('button', {name:'Quitar fecha 2'}))
  expect(screen.getByRole('textbox', { name:'Inicio de la fecha 2' })).toHaveValue('03/02/2031')
  const session_dates = [1,3,4].map(day => ({ starts_at:'2031-02-0'+day+'T19:30:00-05:00' }))
  mockApi.mockResolvedValueOnce({success:true,data:{success:true,event:{...event,session_dates:session_dates.map((row,i)=>({...row,id:'id-'+i}))}}})
  fireEvent.click(screen.getByRole('button', {name:'Guardar datos'}))
  await waitFor(() => expect(mockApi.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(1))
  const write = mockApi.mock.calls.find(([, options]) => options?.method === 'PUT')!
  expect(JSON.parse(write[1].body).session_dates).toEqual(session_dates)
  await waitFor(() => expect(screen.getByRole('button', {name:'Guardar datos'})).toBeDisabled())
})

it('can return to an interval without filling an untouched blank date', async () => {
  render(<EventConfigurationWindow open eventId="event-a" onClose={vi.fn()} />)
  await screen.findByLabelText('Nombre del evento')
  fireEvent.click(screen.getByRole('button', { name:'Fechas específicas' }))
  fireEvent.click(screen.getByRole('button', { name:'Intervalo' }))
  expect(screen.getByRole('textbox', {name:'Inicio del evento'})).toHaveValue('')
  expect(screen.getByRole('button', {name:'Guardar datos'})).toBeDisabled()
})
