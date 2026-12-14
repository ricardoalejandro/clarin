import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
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

import SettingsPage from '@/app/dashboard/settings/page'
import { CLOUD_DELETION_UNAVAILABLE, LOCAL_DEVICE_DELETION_MESSAGE } from './deviceAdministration'
const json = (body: unknown, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => body }) as Response
const device = { id: 'device-1', name: 'Synthetic channel', status: 'connected', provider: 'whatsapp_web', receive_messages: true, phone: '', jid: '', qr_code: '', last_seen_at: '' }
beforeEach(() => {
  mocks.leadsEnabled = true
  mocks.params = new URLSearchParams('tab=devices')
  localStorage.clear()
  localStorage.setItem('token', 'synthetic-settings-token')
  mocks.router.push.mockClear()
  vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: false, media, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  // Native modal focus management is exercised by the browser suite.
  Object.assign(HTMLDialogElement.prototype, {
    showModal(this: HTMLDialogElement) { this.open = true },
    close(this: HTMLDialogElement) { this.open = false },
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals(); mocks.listeners.clear() })
function fixture(devices: unknown[], mutation: (input: string, options: RequestInit) => Promise<Response>, membershipRole = 'admin') {
  const request = vi.fn((input: RequestInfo | URL, options: RequestInit = {}) => {
    const url = String(input)
    if (options.method === 'DELETE' || options.method === 'PUT' || options.method === 'POST') return mutation(url, options)
    if (url === '/api/devices') return Promise.resolve(json({ success: true, devices: [...devices] }))
    if (url === '/api/me') return Promise.resolve(json({ success: true, user: { id: 'actor', username: 'QA', email: '', account_id: 'synthetic-account', account_name: 'Synthetic Account', role: membershipRole, is_admin: true } }))
    return Promise.resolve(json({ success: false }))
  })
  vi.stubGlobal('fetch', request)
  return request
}
describe('device administration controls', () => {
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
    expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo confirmar la eliminación')
    expect(screen.getByTitle('Eliminar')).toBeEnabled()
    fireEvent.click(screen.getByTitle('Eliminar'))
    await screen.findByText('Eliminando')
    expect(screen.getByText(device.name)).toBeVisible()
    const card = screen.getByText(device.name).closest('article')!
    expect(within(card).getAllByRole('button')).toEqual([within(card).getByRole('button', { name: 'Comprobar estado' })])
    expect(screen.queryByTitle('Conectar')).toBeNull()
    expect(screen.queryByTitle('Ver QR')).toBeNull()
    expect(screen.getByText('1 dispositivo en la cuenta · 1 eliminación pendiente')).toBeVisible()
    expect(screen.getByText(/libera una plaza al finalizar/)).toBeVisible()
  })

  it('shows a blocked mobile removal and rechecks before offering a retry on that same operation', async () => {
    vi.stubGlobal('matchMedia', vi.fn((media: string) => ({ matches: true, media, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
    const deletion = { operation_id: 'operation-1', phase: 'pending', attempts: 6, state: 'paused', can_retry: true, error_code: 'whatsapp_cleanup_retry' }
    const rows = [{ ...device, status: 'deleting', deletion }]
    const request = fixture(rows, async () => {
      rows[0].deletion = { ...deletion, state: 'working', can_retry: false, attempts: 7 }
      return json({ success: true, device_id: device.id, operation_id: deletion.operation_id, deletion_status: 'pending' }, 202)
    })
    render(<SettingsPage />)
    await screen.findByText('Eliminación en pausa')
    expect(screen.getByText('6 intentos')).toBeVisible()
    expect(screen.getByText(/Revisa «Dispositivos vinculados»/)).toBeVisible()
    expect(screen.queryByRole('button', { name: /Acciones de/ })).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Comprobar estado' }))
    expect(await screen.findByRole('button', { name: 'Estado actualizado' })).toBeVisible()
    await waitFor(() => expect(screen.getByRole('button', { name: 'Reintentar eliminación' })).toBeEnabled())
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar eliminación' }))
    expect(await screen.findByText('7 intentos')).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Reintentar eliminación' })).toBeNull()
    expect(screen.queryByTitle('Eliminar')).toBeNull()
    expect(request.mock.calls.filter(([, options]) => options?.method === 'DELETE')).toHaveLength(0)
    const writes = request.mock.calls.filter(([, options]) => options?.method === 'POST')
    expect(writes).toHaveLength(1)
    expect(writes[0][0]).toBe('/api/devices/device-1/deletion/retry')
    expect(JSON.parse(String(writes[0][1]?.body))).toEqual({ operation_id: deletion.operation_id, attempts: 6 })
    rows.splice(0)
    fireEvent.click(screen.getByRole('button', { name: 'Comprobar estado' }))
    await screen.findByText('No hay dispositivos')
    expect(screen.getByText('0 dispositivos en la cuenta')).toBeVisible()
    expect(screen.queryByText(/libera una plaza/)).toBeNull()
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

describe('manual confirmation of phone unlink', () => {
  const deletion = {
    operation_id: 'operation-1', phase: 'pending', attempts: 5, state: 'paused', can_retry: true,
    can_confirm_unlinked: true, error_code: 'whatsapp_cleanup_connection',
  }
  const paused = { ...device, phone: '12025550123', status: 'deleting', deletion }
  const action = 'Ya lo desvinculé en mi teléfono'
  const confirmation = /Confirmo que esta sesión ya no aparece/

  it('requires the account role and server capability, even with a global admin flag', async () => {
    const request = fixture([paused], async () => json({ success: false }), 'agent')
    render(<SettingsPage />)
    await screen.findByText('Eliminación en pausa')
    expect(screen.queryByRole('button', { name: action })).toBeNull()
    expect(request.mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
  })

  it('requires a fresh acknowledgement after Cancel, then retires just the selected session', async () => {
    const rows = [paused]
    const request = fixture(rows, async () => {
      rows.splice(0)
      return json({ success: true, device_id: device.id, operation_id: deletion.operation_id, deletion_status: 'completed',
        cleanup_scope: 'local', devices_total: 0, devices_available: 0, contacts_detached: 0, chats_detached: 0 })
    })
    render(<SettingsPage />)
    const open = await screen.findByRole('button', { name: action })
    fireEvent.click(open)
    const dialog = screen.getByRole('dialog', { name: 'Retirar dispositivo de Clarín' })
    expect(dialog).toHaveTextContent(paused.name)
    expect(dialog).toHaveTextContent(paused.phone)
    expect(dialog).toHaveTextContent('WhatsApp → Dispositivos vinculados')
    expect(dialog).toHaveTextContent('Esta acción no cierra la sesión en WhatsApp')
    const submit = () => screen.getByRole('button', { name: 'Retirar de Clarín' })
    expect(submit()).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: confirmation }))
    expect(submit()).toBeEnabled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancelar' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(request.mock.calls.filter(([, options]) => options?.method)).toHaveLength(0)
    fireEvent.click(open)
    expect(submit()).toBeDisabled()
    fireEvent.click(screen.getByRole('checkbox', { name: confirmation }))
    fireEvent.click(submit())
    expect(await screen.findByText(LOCAL_DEVICE_DELETION_MESSAGE)).toBeVisible()
    expect(screen.queryByText(device.name)).toBeNull()
    expect(screen.getByText('0 dispositivos en la cuenta')).toBeVisible()
    const writes = request.mock.calls.filter(([, options]) => options?.method)
    expect(writes).toHaveLength(1)
    expect(writes[0][0]).toBe('/api/devices/device-1/deletion/confirm-unlinked')
    expect(writes[0][1]?.method).toBe('POST')
    expect(JSON.parse(String(writes[0][1]?.body))).toEqual({ operation_id: deletion.operation_id, attempts: 5, confirmed_unlinked: true })
  })

  it('discards the open confirmation on a newer attempt and after losing the capability', async () => {
    const rows = [paused]
    const request = fixture(rows, async () => json({ success: false }))
    const refresh = async () => act(async () => {
      mocks.listeners.forEach(listener => listener({ event: 'device_status', data: { device_id: device.id } }))
    })
    render(<SettingsPage />)
    fireEvent.click(await screen.findByRole('button', { name: action }))
    fireEvent.click(screen.getByRole('checkbox', { name: confirmation }))
    rows[0] = { ...paused, deletion: { ...deletion, attempts: 6 } }
    await refresh()
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: action }))
    expect(screen.getByRole('checkbox', { name: confirmation })).not.toBeChecked()
    rows[0] = { ...paused, deletion: { ...deletion, attempts: 6, can_confirm_unlinked: false } }
    await refresh()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.queryByRole('button', { name: action })).toBeNull()
    expect(request.mock.calls.filter(([, options]) => options?.method)).toHaveLength(0)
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
    expect(screen.getByText('Pendiente de escaneo')).toBeVisible()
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
