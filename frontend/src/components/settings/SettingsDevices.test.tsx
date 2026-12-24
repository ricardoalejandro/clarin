import { act, cleanup, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ leadsEnabled: true, params: new URLSearchParams('tab=devices'), listeners: new Set<(value: unknown) => void>(), router: { replace: vi.fn(), push: vi.fn() } }))
vi.mock('@/components/LeadPolicyProvider', () => ({ useLeadPolicy: () => ({ leadsEnabled: mocks.leadsEnabled }) }))
vi.mock('next/navigation', () => ({ useSearchParams: () => mocks.params, useRouter: () => mocks.router }))
vi.mock('@/lib/api', () => ({ logoutFromBrowser: vi.fn(), subscribeWebSocket: (listener: (value: unknown) => void) => { mocks.listeners.add(listener); return () => mocks.listeners.delete(listener) } }))
vi.mock('@/components/NotificationProvider', () => ({ useNotifications: () => ({ refreshSettings: vi.fn() }) }))
vi.mock('@/lib/notificationSounds', () => ({ getNotificationSettings: async () => null, saveNotificationSettings: vi.fn(), playNotificationSound: vi.fn(), requestNotificationPermission: vi.fn(), SOUND_OPTIONS: [] }))
vi.mock('@/components/settings/OfflineAccessPanelV5', () => ({ default: () => null }))
vi.mock('@/components/settings/QuickRepliesSettings', () => ({ default: () => null }))
vi.mock('@/components/WhatsAppAPISettingsPanel', () => ({ default: () => null }))
vi.mock('@/components/pipelines/PipelineStageManager', () => ({ default: () => null }))
vi.mock('@/components/pipelines/PipelineManagementDialog', () => ({ default: () => null }))

import { getAuthScope, completeAuthIdentityChange } from '@/lib/authScope'
import { useMCPDeviceImpact } from './MCPDeviceImpact'
import SettingsPage from '@/app/dashboard/settings/page'
import { CLOUD_DELETION_UNAVAILABLE, LOCAL_DEVICE_DELETION_MESSAGE } from './deviceAdministration'
const json = (body: unknown, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => body }) as Response
const device = { id: 'device-1', name: 'Synthetic channel', status: 'connected', provider: 'whatsapp_web', receive_messages: true, phone: '', jid: '', qr_code: '', last_seen_at: '' }
beforeEach(() => {
  // Native modal focus management is exercised by the browser suite.
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) { this.open = true },
    close(this: HTMLDialogElement) { this.open = false },
  })
  mocks.leadsEnabled = true
  mocks.params = new URLSearchParams('tab=devices')
  localStorage.clear()
  localStorage.setItem('token', 'synthetic-settings-token')
  mocks.router.push.mockClear()
  vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.spyOn(window, 'confirm').mockReturnValue(true)
})
afterEach(() => { cleanup(); vi.unstubAllGlobals(); mocks.listeners.clear() })
function fixture(devices: unknown[], mutation: (input: string, options: RequestInit) => Promise<Response>,
  impact: (url: string) => Promise<Response> = async () => json({success: true, connections: []}), role = 'admin') {
  const request = vi.fn((input: RequestInfo | URL, options: RequestInit = {}) => {
    const url = String(input)
    if (options.method === 'DELETE' || options.method === 'PUT' || options.method === 'POST') return mutation(url, options)
    if (url.startsWith('/api/settings/mcp/device-impact')) return impact(url)
    if (url === '/api/devices') return Promise.resolve(json({ success: true, devices: [...devices] }))
    if (url === '/api/me') return Promise.resolve(json({ success: true, user: { id: 'actor', username: 'QA', email: '', account_id: 'synthetic-account', account_name: 'Synthetic Account', role, is_admin: true } }))
    return Promise.resolve(json({ success: false }))
  })
  vi.stubGlobal('fetch', request)
  return request
}
describe('device administration controls', () => {
  it('hides the previous impact immediately when device or account changes without a remount', async () => {
    const data = (name: string) => json({ success: true, connections: [{ client_id: 'qa', name, deliveries: 1, notices: 0 }] })
    const fetcher = vi.fn().mockResolvedValueOnce(data('first')).mockResolvedValueOnce(data('second'))
      .mockImplementation(() => new Promise(() => {}))
    vi.stubGlobal('fetch', fetcher)
    const scope = getAuthScope()
    const { result, rerender } = renderHook(({ scope, id }) => useMCPDeviceImpact(scope, id),
      { initialProps: { scope, id: 'first' } })
    await waitFor(() => expect(result.current?.[0]?.name).toBe('first'))
    rerender({scope, id:'second'})
    expect(result.current).toBeUndefined()
    await waitFor(() => expect(result.current?.[0]?.name).toBe('second'))
    completeAuthIdentityChange()
    rerender({scope:getAuthScope(), id:'second'})
    expect(result.current).toBeUndefined()
  })

  it('shows impacted connections before removal and reviews a stale binding without mutating it', async () => {
    const mutate = vi.fn(async () => json({ success: false }))
    const request = fixture([device], mutate, async url => json({ success: true, connections: [
      {client_id:'assistant', name:url.includes('?device_id=') ? 'Asistente QA' : 'Dot anterior', notices:1, deliveries:2},
    ]}))
    render(<SettingsPage />)
    fireEvent.click(await screen.findByTitle('Eliminar'))
    const dialog = within(screen.getByRole('dialog'))
    expect(await dialog.findByRole('note')).toHaveTextContent('Asistente QA · Entregas 2 · Avisos 1')
    expect(request.mock.calls.some(([url]) => url === '/api/settings/mcp/device-impact?device_id=device-1')).toBe(true)
    fireEvent.click(dialog.getByRole('button',{name:'Cancelar'}))
    fireEvent.click(await screen.findByRole('button',{name:'Revisar Dot anterior'}))
    await waitFor(() => expect(request.mock.calls.some(([url]) => url === '/api/settings/mcp/clients')).toBe(true))
    expect(mutate).not.toHaveBeenCalled()
  })

  it('does not request or display MCP dependencies for a device manager without account authority', async () => {
    const impact = vi.fn(async () => json({ success: true, connections: [] }))
    fixture([device], async () => json({ success: false }), impact, 'user')
    render(<SettingsPage />)
    fireEvent.click(await screen.findByTitle('Eliminar'))
    expect(screen.getByRole('button',{name:'Eliminar dispositivo'})).toBeEnabled()
    expect(impact).not.toHaveBeenCalled()
  })

  it('distinguishes a failed dependency check from an empty list', async () => {
    fixture([device], async () => json({success:false}), async () => json({success:false},503))
    render(<SettingsPage />)
    fireEvent.click(await screen.findByTitle('Eliminar'))
    expect(await within(screen.getByRole('dialog')).findByRole('alert')).toHaveTextContent('No pudimos comprobar')
  })

  it('keeps account controls but hides commercial settings and queries when Leads is disabled', async () => {
    mocks.leadsEnabled = false
    mocks.params = new URLSearchParams('tab=account')
    const request = fixture([], async () => json({ success: false }))
    render(<SettingsPage />)
    expect(await screen.findByText('Zona de Peligro')).toBeInTheDocument()
    expect(screen.queryByText('Etapa de Leads Entrantes')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mover oportunidades a papelera' })).not.toBeInTheDocument()
    expect(request.mock.calls.some(([url]) => String(url).startsWith('/api/pipelines'))).toBe(false)
    expect(request.mock.calls.some(([url]) => String(url).startsWith('/api/leads'))).toBe(false)
  })

  it('routes official signup to Meta without offering a rejected manual POST', async () => {
    const request = fixture([], async () => json({ success: false }))
    render(<SettingsPage />)
    await screen.findByText('No hay dispositivos')
    fireEvent.click(screen.getByRole('button', { name: 'Agregar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Conectar con Meta' }))
    expect(mocks.router.push).toHaveBeenCalledWith('/dashboard/settings?tab=whatsapp-api')
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(0)
    expect(screen.queryByRole('button', { name: 'Crear Canal' })).toBeNull()
  })

  it('single-flights Enter while a create is pending and rejects an oversized name', async () => {
    const request = fixture([], async () => new Promise<Response>(() => {}))
    render(<SettingsPage />)
    await screen.findByText('No hay dispositivos')
    fireEvent.click(screen.getByRole('button', { name: 'Agregar' }))
    const name = screen.getByPlaceholderText('Nombre del canal')
    // HTML maxlength counts UTF-16 units; 255 Unicode code points may need
    // 510 units. The logical validation still rejects 256 ASCII characters.
    expect(name).toHaveAttribute('maxlength', '510')
    fireEvent.change(name, { target: { value: '😀'.repeat(255) } })
    expect(screen.getByRole('button', { name: 'Crear y Conectar' })).toBeEnabled()
    fireEvent.change(name, { target: { value: 'N'.repeat(256) } })
    expect(screen.getByRole('button', { name: 'Crear y Conectar' })).toBeDisabled()
    fireEvent.keyDown(name, { key: 'Enter' })
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(0)
    fireEvent.change(name, { target: { value: 'Synthetic pending device' } })
    fireEvent.keyDown(name, { key: 'Enter' })
    fireEvent.keyDown(name, { key: 'Enter' })
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(1)
    expect(screen.getByRole('button', { name: 'Creando...' })).toBeDisabled()
  })

  it('rolls back a failed row receive mutation, reports the error, and permits retry', async () => {
    let complete!: (response: Response) => void
    const request = fixture([device], async () => new Promise<Response>(resolve => { complete = resolve }))
    render(<SettingsPage />)
    await screen.findByText(device.name)
    const toggle = screen.getByTitle('Recepción activa — clic para desactivar')
    fireEvent.click(toggle)
    fireEvent.click(toggle)
    expect(request.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(1)
    expect(toggle).toBeDisabled()
    await act(async () => { complete(json({ success: false, error: 'Recepción no guardada' }, 500)) })
    expect(await screen.findByRole('alert')).toHaveTextContent('Recepción no guardada')
    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    expect(toggle).toBeEnabled()
  })

  it('stages receive editing until Save, allows Cancel without writes, and retains a failed draft', async () => {
    const request = fixture([device], async () => json({ success: false, error: 'No se guardó el canal' }, 500))
    render(<SettingsPage />)
    await screen.findByText(device.name)
    fireEvent.click(screen.getByTitle('Editar'))
    let editor = screen.getByText('Editar Canal').closest('header')!.parentElement!
    let toggle = within(editor).getAllByRole('button').find(button => button.hasAttribute('aria-pressed'))!
    fireEvent.click(toggle)
    expect(request.mock.calls.filter(([, options]) => options?.method === 'PUT')).toHaveLength(0)
    fireEvent.click(within(editor).getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByTitle('Editar'))
    editor = screen.getByText('Editar Canal').closest('header')!.parentElement!
    toggle = within(editor).getAllByRole('button').find(button => button.hasAttribute('aria-pressed'))!
    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    fireEvent.click(toggle)
    fireEvent.click(within(editor).getByRole('button', { name: 'Guardar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('No se guardó el canal')
    expect(toggle).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTitle('Recepción activa — clic para desactivar')).toHaveAttribute('aria-pressed', 'true')
    const update = request.mock.calls.find(([, options]) => options?.method === 'PUT')!
    expect(JSON.parse(String(update[1]?.body))).toEqual({ name: device.name, receive_messages: false })
    expect(screen.getByText('Editar Canal')).toBeVisible()
  })

  it('reflects enabled Cloud sending and explains its unavailable delete before interaction', async () => {
    const request = fixture([{ ...device, provider: 'whatsapp_cloud_api', api_sending_enabled: true, api_billing_status: 'configured' }], async () => json({ success: false }))
    render(<SettingsPage />)
    await screen.findByText(device.name)
    expect(screen.getByText('Envío activo')).toBeVisible()
    expect(screen.getByText('Facturación configurada')).toBeVisible()
    const unavailable = screen.getByTitle(CLOUD_DELETION_UNAVAILABLE)
    expect(unavailable).toBeDisabled()
    fireEvent.click(unavailable)
    expect(request.mock.calls.filter(([, options]) => options?.method === 'DELETE')).toHaveLength(0)
  })

  it('announces canonical local-only completion without claiming WhatsApp was unlinked', async () => {
    const pending = { ...device, status: 'deleting', deletion: { operation_id: 'operation-1', phase: 'pending', attempts: 1 } }
    const rows = [pending]
    fixture(rows, async () => json({ success: false }))
    render(<SettingsPage />)
    await screen.findByText(device.name)
    rows.splice(0)
    await act(async () => { mocks.listeners.forEach(listener => listener({ event: 'device_deletion', data: { device_id: device.id, operation_id: 'operation-1', deletion_status: 'completed', cleanup_scope: 'local', devices_total: 0, devices_available: 0, contacts_detached: 0, chats_detached: 0 } })) })
    expect(await screen.findByText(LOCAL_DEVICE_DELETION_MESSAGE)).toBeVisible()
    expect(screen.queryByText(device.name)).toBeNull()
  })
  it('keeps a failed delete visible and a 202 pending row disables every operational action', async () => {
    let fail = true
    const rows = [device] as Array<typeof device & { deletion?: { operation_id: string; phase: string; attempts: number } }>
    fixture(rows, async () => {
      if (fail) { fail = false; return json({ success: false, error: 'No se pudo confirmar la eliminación' }, 500) }
      rows[0] = { ...device, status: 'deleting', deletion: { operation_id: 'operation-1', phase: 'pending', attempts: 0 } }
      return json({ success: true, device_id: device.id, operation_id: 'operation-1', deletion_status: 'pending', devices_total: 1, devices_available: 0, contacts_detached: 2, chats_detached: 3 }, 202)
    })
    render(<SettingsPage />)
    await screen.findByText(device.name)
    fireEvent.click(screen.getByTitle('Eliminar'))
    const dialog = screen.getByRole('dialog')
    expect(dialog).toHaveTextContent('Podrías perder mensajes o archivos')
    expect(within(dialog).getByRole('button', {name:'Volver a vincular'})).toBeVisible()
    fireEvent.click(within(dialog).getByRole('button', {name:'Cancelar'}))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(fail).toBe(true)
    fireEvent.click(screen.getByTitle('Eliminar'))
    await waitFor(() => expect(screen.getByRole('button', {name:'Eliminar dispositivo'})).toBeEnabled())
    fireEvent.click(screen.getByRole('button', {name:'Eliminar dispositivo'}))
    expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo confirmar la eliminación')
    expect(screen.getByTitle('Eliminar')).toBeEnabled()
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    await waitFor(() => expect(screen.getByRole('button', {name:'Eliminar dispositivo'})).toBeEnabled())
    fireEvent.click(screen.getByRole('button', {name:'Eliminar dispositivo'}))
    const indicator = await screen.findByRole('status', { name: 'Eliminando dispositivo' })
    const card = screen.getByText(device.name).closest('article')!
    expect(card).toContainElement(indicator)
    expect(within(card).getByText('Desconectado')).toBeVisible()
    expect(within(card).queryAllByRole('button')).toHaveLength(0)
    expect(screen.getByText('1 dispositivo en la cuenta')).toBeVisible()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(card).not.toHaveTextContent(/Eliminando|intentos|plaza|pendiente/i)
  })

  it.each(['desktop', 'mobile'])('retries the same server operation without exposing diagnostics on %s', async mode => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: mode === 'mobile', media, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
    const deletion = { operation_id: 'operation-1', phase: 'pending', attempts: 5, state: 'paused', can_retry: true, error_code: 'whatsapp_cleanup_provider' }
    const rows = [{ ...device, status: 'deleting', deletion }]
    const request = fixture(rows, async () => {
      rows[0].deletion = { ...deletion, state: 'working', can_retry: false, attempts: 6 }
      return json({ success: true, device_id: device.id, operation_id: deletion.operation_id, deletion_status: 'pending' }, 202)
    })
    render(<SettingsPage />)
    const row = (await screen.findByText(device.name)).closest('article')!
    expect(row).toHaveTextContent('No se pudo eliminar el dispositivo.')
    expect(row).not.toHaveTextContent(/intentos|en pausa|plaza|proveedor|whatsapp_cleanup|servicio|reintento/i)
    const retry = within(row).getByRole('button', { name: 'Reintentar' })
    expect(within(row).getAllByRole('button')).toEqual([retry])
    const writes = () => request.mock.calls.filter(([, options]) => options?.method === 'POST' || options?.method === 'DELETE')
    expect(writes()).toHaveLength(0)
    fireEvent.click(retry)
    await within(row).findByRole('status', { name: 'Eliminando dispositivo' })
    expect(writes()).toHaveLength(1)
    expect(writes()[0][0]).toBe('/api/devices/device-1/deletion/retry')
    expect(JSON.parse(String(writes()[0][1]?.body))).toEqual({ operation_id: deletion.operation_id, attempts: 5 })
    expect(screen.getByText('1 dispositivo en la cuenta')).toBeVisible()
    expect(screen.queryByText(LOCAL_DEVICE_DELETION_MESSAGE)).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
    rows.splice(0)
    await act(async () => { mocks.listeners.forEach(listener => listener({ event: 'device_status' })) })
    await screen.findByText('No hay dispositivos')
    expect(screen.getByText('0 dispositivos en la cuenta')).toBeVisible()
  })

  it('keeps a busy rejection distinct from an unconfirmed request and clears it on remote completion', async () => {
    const rows = [device]
    const request = fixture(rows, async () => json({ success: false, code: 'device_lifecycle_busy', error: 'Internal sync details' }, 503))
    render(<SettingsPage />)
    fireEvent.click(await screen.findByTitle('Eliminar'))
    await waitFor(() => expect(screen.getByRole('button', {name:'Eliminar dispositivo'})).toBeEnabled())
    fireEvent.click(screen.getByRole('button', {name:'Eliminar dispositivo'}))
    expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo eliminar el dispositivo.')
    expect(screen.queryByText(/Internal sync/)).toBeNull()
    expect(screen.getByRole('button', { name: 'Reintentar' })).toBeEnabled()
    expect(screen.getByText('1 dispositivo en la cuenta')).toBeVisible()
    rows.splice(0)
    await act(async () => { mocks.listeners.forEach(listener => listener({ event: 'device_deletion', data: { device_id: device.id, operation_id: 'other-user', deletion_status: 'completed' } })) })
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByText('0 dispositivos en la cuenta')).toBeVisible()
    expect(request.mock.calls.filter(([, options]) => options?.method === 'DELETE')).toHaveLength(1)
  })

  it('disables competing actions while disconnecting, then shows the canonical state', async () => {
    let finish!: (response: Response) => void
    const rows = [device]
    const request = fixture(rows, async () => new Promise(resolve => { finish = resolve }))
    render(<SettingsPage />)
    const disconnect = await screen.findByTitle('Desconectar')
    fireEvent.click(disconnect)
    expect(disconnect).toHaveAttribute('aria-busy', 'true')
    for (const title of ['Desconectar', 'Editar', 'Eliminar', 'Re-vincular con un nuevo código QR']) {
      expect(screen.getByTitle(title)).toBeDisabled()
      fireEvent.click(screen.getByTitle(title))
    }
    expect(screen.getByText('Conectado')).toBeVisible()
    rows[0] = { ...device, status: 'logged_out' }
    await act(async () => finish(json({ success: false, error: 'Technical failure' }, 500)))
    expect(screen.getByText('Desconectado')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Conectar' })).toBeEnabled()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(request.mock.calls.filter(([, options]) => options?.method && options.method !== 'GET')).toHaveLength(1)
  })

  it('renames Cloud channels with name only and retains the editor with a network error', async () => {
    const cloud = { ...device, provider: 'whatsapp_cloud_api', phone_number_id: 'synthetic-meta-number', waba_id: 'synthetic-meta-account' }
    const request = fixture([cloud], async () => { throw new TypeError('Synthetic network failure') })
    render(<SettingsPage />)
    await screen.findByText(device.name)
    fireEvent.click(screen.getByTitle('Editar'))
    expect(screen.getByLabelText('Phone Number ID administrado por Meta')).toHaveAttribute('readonly')
    expect(screen.getByLabelText('WABA ID administrado por Meta')).toHaveAttribute('readonly')
    const editor = screen.getByText('Editar Canal').closest('header')!.parentElement!
    const name = within(editor).getAllByRole('textbox').find(input => (input as HTMLInputElement).value === device.name)!
    fireEvent.change(name, { target: { value: 'Nombre nuevo' } })
    fireEvent.click(within(editor).getByRole('button', { name: 'Guardar' }))
    await screen.findByText('No se pudo guardar el dispositivo. Inténtalo de nuevo.')
    expect(screen.getByText('Editar Canal')).toBeVisible()
    const write = request.mock.calls.find(([, options]) => options?.method === 'PUT')!
    expect(JSON.parse(String(write[1]?.body))).toEqual({ name: 'Nombre nuevo' })
    await waitFor(() => expect(within(editor).getByRole('button', { name: 'Guardar' })).toBeEnabled())
  })
})

describe('WhatsApp pairing', () => {
  const firstCode = 'data:image/png;base64,b25l'
  const secondCode = 'data:image/png;base64,dHdv'
  const offline = { ...device, status: 'disconnected' }
  const scanning = { ...device, status: 'connecting', qr_code: firstCode }
  const emit = async (event: string) => act(async () => {
    mocks.listeners.forEach(listener => listener({ event, data: { device_id: device.id } }))
  })

  it('keeps a 201 when WhatsApp is unavailable, retries only /connect, rotates the QR and closes on connection', async () => {
    const rows: typeof device[] = []
    let attempts = 0
    const request = fixture(rows, async url => {
      if (url === '/api/devices') {
        rows.push(offline)
        return json({ success: true, device: offline }, 201)
      }
      if (url !== '/api/devices/device-1/connect') throw new Error('Unexpected mutation')
      if (++attempts === 1) return json({ success: false, error: 'internal provider failure' }, 503)
      rows[0] = scanning
      return json({ success: true })
    })
    render(<SettingsPage />)
    await screen.findByText('No hay dispositivos')
    fireEvent.click(screen.getByRole('button', { name: 'Agregar' }))
    fireEvent.change(screen.getByPlaceholderText('Nombre del canal'), { target: { value: device.name } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear y Conectar' }))
    const dialog = await screen.findByRole('dialog', { name: 'No se pudo conectar' })
    expect(dialog).toHaveTextContent('Dispositivo creado')
    expect(dialog).toHaveTextContent('No se pudo conectar con WhatsApp')
    expect(dialog).not.toHaveTextContent('internal provider failure')
    expect(screen.getByText('Desconectado')).toBeVisible()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reintentar conexión' }))
    expect(await within(dialog).findByRole('img')).toHaveAttribute('src', firstCode)
    expect(screen.getByText('Conectando…')).toBeVisible()
    expect(screen.queryByText('Pendiente de escaneo')).toBeNull()
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST').map(([url]) => url)).toEqual([
      '/api/devices', '/api/devices/device-1/connect', '/api/devices/device-1/connect',
    ])
    rows[0] = { ...scanning, qr_code: secondCode }
    await emit('qr_code')
    expect(within(dialog).getByRole('img')).toHaveAttribute('src', secondCode)
    rows[0] = { ...scanning, qr_code: '' }
    await emit('device_status')
    expect(within(dialog).queryByRole('img')).toBeNull()
    expect(dialog).toHaveTextContent('Verificando la vinculación')
    rows[0] = { ...device, qr_code: secondCode }
    await emit('device_status')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByText('Dispositivo conectado a WhatsApp.')).toBeVisible()
  })

  it('opens immediately during a slow initial connection and renders the code even before POST resolves', async () => {
    const rows: typeof device[] = []
    let finish!: (response: Response) => void
    fixture(rows, async url => {
      if (url === '/api/devices') {
        rows.push(offline)
        return json({ success: true, device: offline }, 201)
      }
      return new Promise(resolve => { finish = resolve })
    })
    render(<SettingsPage />)
    await screen.findByText('No hay dispositivos')
    fireEvent.click(screen.getByRole('button', { name: 'Agregar' }))
    fireEvent.change(screen.getByPlaceholderText('Nombre del canal'), { target: { value: device.name } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear y Conectar' }))
    const dialog = await screen.findByRole('dialog', { name: 'Preparando el código QR' })
    expect(within(dialog).queryByRole('img')).toBeNull()
    rows[0] = scanning
    await emit('qr_code')
    expect(within(dialog).getByRole('img')).toHaveAttribute('src', firstCode)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cerrar' }))
    await act(async () => finish(json({ success: true })))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('button', { name: 'Ver QR' })).toBeVisible()
  })

  it('stops showing an expired code on a state-only change and retries on the same device', async () => {
    const rows = [scanning]
    const request = fixture(rows, async () => {
      rows[0] = { ...scanning, qr_code: secondCode }
      return json({ success: true })
    })
    render(<SettingsPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Ver QR' }))
    const dialog = screen.getByRole('dialog', { name: 'Escanea el código QR' })
    rows[0] = { ...scanning, status: 'disconnected' }
    await emit('device_status')
    expect(within(dialog).queryByRole('img')).toBeNull()
    expect(dialog).toHaveTextContent('El código caducó')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Reintentar conexión' }))
    expect(await within(dialog).findByRole('img')).toHaveAttribute('src', secondCode)
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(1)
  })

  it('requires explicit confirmation before resetting a lost session and can retry a failed reset', async () => {
    const rows = [{ ...offline, jid: 'saved-session' }]
    const writes: string[] = []
    let resetAttempts = 0
    fixture(rows, async url => {
      writes.push(url)
      if (url.endsWith('/reset')) {
        if (++resetAttempts === 1) return json({ success: false }, 503)
        rows[0] = offline
        return json({ success: true })
      }
      if (rows[0].jid) return json({ success: false, code: 'whatsapp_relink_required' }, 409)
      rows[0] = scanning
      return json({ success: true })
    })
    render(<SettingsPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Conectar' }))
    const dialog = await screen.findByRole('dialog', { name: 'Vuelve a vincular el teléfono' })
    expect(within(dialog).queryByRole('button', { name: 'Reintentar conexión' })).toBeNull()
    vi.mocked(window.confirm).mockReturnValueOnce(false)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Re-vincular' }))
    expect(writes).toEqual(['/api/devices/device-1/connect'])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Re-vincular' }))
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('No se pudo confirmar el cierre')
    expect(writes).toEqual(['/api/devices/device-1/connect', '/api/devices/device-1/reset'])
    fireEvent.click(within(dialog).getByRole('button', { name: 'Re-vincular' }))
    expect(await within(dialog).findByRole('img')).toHaveAttribute('src', firstCode)
    expect(writes).toEqual(['/api/devices/device-1/connect', '/api/devices/device-1/reset', '/api/devices/device-1/reset', '/api/devices/device-1/connect'])
  })

  it('keeps QR images and new pairing requests off phones and explains where to complete the scan', async () => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: true, media, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
    const request = fixture([scanning], async () => json({ success: false }))
    render(<SettingsPage />)
    fireEvent.click(await screen.findByRole('button', { name: 'Acciones de Synthetic channel' }))
    fireEvent.click(screen.getByRole('button', { name: 'Completar vinculación en computadora' }))
    expect(screen.getByRole('alertdialog')).toHaveTextContent('desde una computadora')
    expect(screen.queryByAltText('Código QR de WhatsApp')).toBeNull()
    expect(request.mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
  })
})
