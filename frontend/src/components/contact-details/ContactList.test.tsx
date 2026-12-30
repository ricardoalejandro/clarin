import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { StrictMode, type ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ api: vi.fn(), exportRows: vi.fn(), width: 1200, leadsEnabled: true, virtualRows: false, listeners: new Set<(value: unknown) => void>() }))
vi.mock('xlsx', () => ({ utils: { book_new: vi.fn(), json_to_sheet: mocks.exportRows, book_append_sheet: vi.fn() }, writeFile: vi.fn() }))
vi.mock('@/components/LeadPolicyProvider', () => ({ useLeadPolicy: () => ({ leadsEnabled: mocks.leadsEnabled }) }))
vi.mock('next/navigation', () => ({ useRouter: () => ({ push: vi.fn() }) }))
vi.mock('@tanstack/react-virtual', () => ({ useVirtualizer: ({ count }: { count: number }) => ({ getVirtualItems: () => mocks.virtualRows ? Array.from({ length: count }, (_, index) => ({ index, key: index, start: index * 72, size: 72, end: (index + 1) * 72 })) : [], getTotalSize: () => count * 72, measureElement: () => {}, scrollToIndex: () => {} }) }))
vi.mock('@/components/offline-v5/ClarinRuntimeProvider', () => ({ useClarinRuntime: () => ({ requireOnline: () => true }) }))
vi.mock('@/components/responsive/useContainerWidth', () => ({ useContainerWidth: () => ({ ref: { current: null }, width: mocks.width }) }))
vi.mock('@/components/crm-detail/useCrmWindowStorageScope', () => ({ default: () => 'synthetic-scope' }))
vi.mock('@/lib/api', () => ({ api: mocks.api, subscribeWebSocket: (listener: (value: unknown) => void) => { mocks.listeners.add(listener); return () => mocks.listeners.delete(listener) } }))
vi.mock('@/components/ImportCSVModal', () => ({ default: () => null }))
vi.mock('@/components/TagInput', () => ({ default: () => null }))
vi.mock('@/components/CreateCampaignModal', () => ({ default: () => null }))
vi.mock('@/components/CreateContactModal', () => ({ default: () => null }))
vi.mock('@/components/PasteFromExcelModal', () => ({ default: () => null }))
vi.mock('@/components/contact-details/ContactDetailSurface', () => ({ default: ({ contactId, readOnly }: { contactId: string; readOnly: boolean }) => <div data-testid="canonical-contact-detail" data-readonly={readOnly}>{contactId}</div> }))
vi.mock('@/components/chat/ChatPanel', () => ({ default: ({ chatId, expectedContactId }: { chatId: string; expectedContactId: string }) =>
  <div data-testid="open-chat" data-contact={expectedContactId}>{chatId}</div> }))
vi.mock('@/components/WhatsAppDevicePicker', () => ({ default: () => null }))
vi.mock('@/components/operational-window/OperationalWindowShell', () => ({ default: ({ children }: { children: ReactNode }) => <div>{children}</div> }))
vi.mock('@/components/crm-detail/CrmDetailWorkspace', () => ({ default: ({ detail, chat }: { detail: ReactNode; chat: ReactNode }) => <div>{detail}{chat}</div> }))
vi.mock('@/components/FormulaEditor', () => ({ default: () => null }))
vi.mock('@/components/BulkGenerateDocumentModal', () => ({ default: vi.fn(() => null) }))

import ContactsPage from '@/app/dashboard/contacts/page'
import BulkGenerateDocumentModal from '@/components/BulkGenerateDocumentModal'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'

const definition = { id: 'synthetic-field-1', name: 'Calidad QA', slug: 'calidad_qa', field_type: 'text', config: {}, sort_order: 0 }
let requestUrls: string[] = []
beforeEach(() => {
  mocks.width = 1200
  mocks.exportRows.mockClear()
  mocks.leadsEnabled = true
  mocks.virtualRows = false
  window.history.replaceState({}, '', '/dashboard/contacts')
  localStorage.clear()
  localStorage.setItem('token', 'synthetic-audit-token')
  requestUrls = []
  vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    requestUrls.push(url)
    let body: unknown = { success: true }
    if (url.startsWith('/api/contacts?')) body = { success: true, snapshot: 'default', contacts: [], total: 0 }
    if (url === '/api/devices') body = { success: true, devices: [] }
    if (url === '/api/tags') body = { success: true, tags: [] }
    if (url === '/api/custom-fields') body = { success: true, definitions: [definition] }
    if (url === '/api/google/status') body = { success: true, connected: false }
    return { ok: true, status: 200, json: async () => body } as Response
  }))
})

describe('Contact deep links and identity initialization', () => {
  it('keeps the initial contact intent until the current request opens the canonical detail', async () => {
    window.history.replaceState({}, '', '/dashboard/contacts?contact_id=45de67fa-1000-4000-8000-000000000002&keep=1')
    const base = vi.mocked(fetch).getMockImplementation()!
    const requests: Array<{ resolve: (response: Response) => void; signal: AbortSignal | null | undefined }> = []
    vi.mocked(fetch).mockImplementation((input, init) => String(input) === '/api/contacts/45de67fa-1000-4000-8000-000000000002'
      ? new Promise<Response>(resolve => { requests.push({ resolve, signal: init?.signal }) })
      : base(input, init))
    render(<StrictMode><ContactsPage /></StrictMode>)
    await waitFor(() => expect(requests.length).toBeGreaterThan(0))
    expect(new URLSearchParams(window.location.search).get('contact_id')).toBe('45de67fa-1000-4000-8000-000000000002')
    await act(async () => {
      requests.forEach(request => request.resolve({ ok: true, json: async () => ({ success: true, contact: { id: '45de67fa-1000-4000-8000-000000000002', name: 'Synthetic contact', tags: [], structured_tags: [] } }) } as Response))
    })
    expect(await screen.findByTestId('canonical-contact-detail')).toHaveTextContent('45de67fa-1000-4000-8000-000000000002')
    expect(new URLSearchParams(window.location.search).has('contact_id')).toBe(false)
    expect(new URLSearchParams(window.location.search).get('keep')).toBe('1')
  })

  it('aborts the old account request and rejects its completion while preserving a new account request', async () => {
    window.history.replaceState({}, '', '/dashboard/contacts?contact_id=45de67fa-1000-4000-8000-000000000002')
    const base = vi.mocked(fetch).getMockImplementation()!
    const requests: Array<{ resolve: (response: Response) => void; signal: AbortSignal | null | undefined }> = []
    vi.mocked(fetch).mockImplementation((input, init) => String(input) === '/api/contacts/45de67fa-1000-4000-8000-000000000002'
      ? new Promise<Response>(resolve => { requests.push({ resolve, signal: init?.signal }) })
      : base(input, init))
    render(<ContactsPage />)
    await waitFor(() => expect(requests).toHaveLength(1))
    await act(async () => { beginAuthIdentityChange() })
    expect(requests[0].signal?.aborted).toBe(true)
    await act(async () => { completeAuthIdentityChange() })
    await waitFor(() => expect(requests).toHaveLength(2))
    await act(async () => {
      requests[0].resolve({ ok: true, json: async () => ({ success: true, contact: { id: '45de67fa-1000-4000-8000-000000000002', name: 'Old account' } }) } as Response)
    })
    expect(screen.queryByTestId('canonical-contact-detail')).not.toBeInTheDocument()
    expect(new URLSearchParams(window.location.search).get('contact_id')).toBe('45de67fa-1000-4000-8000-000000000002')
    await act(async () => {
      requests[1].resolve({ ok: true, json: async () => ({ success: true, contact: { id: '45de67fa-1000-4000-8000-000000000002', name: 'Current account', tags: [], structured_tags: [] } }) } as Response)
    })
    expect(await screen.findByTestId('canonical-contact-detail')).toHaveTextContent('45de67fa-1000-4000-8000-000000000002')
    expect(window.location.search).toBe('')
  })
})
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks(); mocks.listeners.clear() })

describe('Contact lead module policy', () => {
  it('keeps canonical Contact detail available without querying disabled opportunities', async () => {
    mocks.leadsEnabled = false
    window.history.replaceState({}, '', '/dashboard/contacts?contact_id=45de67fa-1000-4000-8000-000000000002')
    const original = globalThis.fetch
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => String(input) === '/api/contacts/45de67fa-1000-4000-8000-000000000002'
      ? { ok: true, json: async () => ({ success: true, contact: { id: '45de67fa-1000-4000-8000-000000000002', name: 'Contact without CRM', tags: [], structured_tags: [], lead_count: 4 } }) } as Response
      : original(input, init)))
    render(<ContactsPage />)
    expect(await screen.findByTestId('canonical-contact-detail')).toHaveTextContent('45de67fa-1000-4000-8000-000000000002')
    expect(screen.queryByText('Leads')).not.toBeInTheDocument()
    expect(requestUrls.some(url => /\/contacts\/[^/]+\/leads/.test(url))).toBe(false)
  })

  it('removes commercial sorting immediately when policy is disabled', async () => {
    const rendered = render(<ContactsPage />)
    const header = await screen.findByText('Leads')
    fireEvent.click(header)
    await waitFor(() => expect(requestUrls.some(url => url.includes('sort_by=lead_count'))).toBe(true))
    mocks.leadsEnabled = false
    rendered.rerender(<ContactsPage />)
    expect(screen.queryByText('Leads')).not.toBeInTheDocument()
    await waitFor(() => expect(requestUrls.filter(url => url.startsWith('/api/contacts?')).at(-1)).not.toContain('sort_by=lead_count'))
  })
})

describe('Contact row actions portal', () => {
  it.each([1200, 375])('opens one menu outside the row at width %s and preserves contact targeting through mousedown', async width => {
    mocks.width = width
    mocks.virtualRows = true
    const base = vi.mocked(fetch).getMockImplementation()!
    const contacts = [{ id: 'contact-a', name: 'Contacto primero', phone: '51912345678', tags: [], structured_tags: [] }, { id: 'contact-b', name: 'Contacto segundo', phone: '51912345679', tags: [], structured_tags: [] }]
    vi.mocked(fetch).mockImplementation((input, options) => String(input).startsWith('/api/contacts?')
      ? Promise.resolve({ ok: true, json: async () => ({ success: true, contacts, total: 2 }) } as Response)
      : base(input, options))
    render(<ContactsPage />)
    const trigger = await screen.findByRole('button', { name: 'Acciones de Contacto primero' })
    fireEvent.click(trigger)
    const menu = screen.getByRole('menu', { name: 'Acciones de Contacto primero' })
    expect(menu.parentElement).toBe(document.body)
    expect(menu.closest('[data-contact-id]')).toBeNull()
    expect(screen.queryByTestId('canonical-contact-detail')).not.toBeInTheDocument()
    fireEvent.mouseOver(screen.getByText('Contacto segundo'))
    fireEvent.mouseDown(within(menu).getByRole('menuitem', { name: 'Ver detalle' }))
    expect(menu).toBeInTheDocument()
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Ver detalle' }))
    expect(await screen.findByTestId('canonical-contact-detail')).toHaveTextContent('contact-a')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })
})

describe('explicit Contact review selection', () => {
  it.each([375, 1200])('keeps pruned all-selection ineligible and prepares exactly the individually marked contacts at %s px', async width => {
    mocks.width = width
    mocks.virtualRows = true
    const base = vi.mocked(fetch).getMockImplementation()!
    const contacts = ['A', 'B', 'C'].map(id => ({ id, name: 'Prueba ' + id, tags: [], structured_tags: [] }))
    vi.mocked(fetch).mockImplementation((input, options) => String(input).startsWith('/api/contacts?')
      ? Promise.resolve({ ok: true, json: async () => ({ success: true, contacts, total: 3 }) } as Response)
      : base(input, options))
    mocks.api.mockReset().mockResolvedValue({ success: true, data: { preview: {
      keep_id: 'A', merge_ids: ['B'], contacts: contacts.slice(0, 2), token: 'demo', fields: [],
    } } })
    render(<ContactsPage />)
    await screen.findByText('Prueba A')
    fireEvent.click(screen.getByTitle('Más acciones'))
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar contactos' }))
    const reviewAction = () => {
      if (width === 375) fireEvent.click(screen.getByRole('button', { name: 'Acciones para contactos seleccionados' }))
      return screen.getByRole('button', { name: 'Unificar contactos' })
    }
    fireEvent.click(screen.getByText('Todos'))
    fireEvent.click(screen.getByText('Prueba C'))
    expect(reviewAction()).toBeDisabled()
    if (width === 375) fireEvent.keyDown(document, { key: 'Escape' })
    fireEvent.click(screen.getByRole('button', { name: 'Limpiar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Prueba A' }))
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Prueba B' }))
    fireEvent.click(reviewAction())
    expect(await screen.findByRole('button', { name: 'Confirmar unificación' })).toBeEnabled()
    expect(mocks.api).toHaveBeenCalledTimes(1)
    expect(JSON.parse(mocks.api.mock.calls[0][1].body)).toEqual({ kind: 'contacts', keep_id: 'A', merge_ids: ['B'] })
  })
})

describe('mobile Contact actions portal', () => {
  it('keeps a portaled action mounted through mousedown and opens the export dialog on click', async () => {
    mocks.width = 375
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    fireEvent.click(screen.getByTitle('Más acciones'))
    const menu = screen.getByRole('dialog', { name: 'Más acciones de contactos' })
    const exportAction = within(menu).getByRole('button', { name: 'Exportar contactos' })

    fireEvent.mouseDown(exportAction)
    expect(menu).toBeInTheDocument()
    fireEvent.mouseUp(exportAction)
    fireEvent.click(exportAction)

    expect(await screen.findByRole('heading', { name: 'Exportar Contactos' })).toBeVisible()
    expect(screen.queryByRole('dialog', { name: 'Más acciones de contactos' })).not.toBeInTheDocument()
  })

  it('dismisses the portaled actions on an outside mousedown and keeps the trigger usable', async () => {
    mocks.width = 375
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    const trigger = screen.getByTitle('Más acciones')
    fireEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Más acciones de contactos' })).toBeVisible()

    fireEvent.mouseDown(document.body)
    expect(screen.queryByRole('dialog', { name: 'Más acciones de contactos' })).not.toBeInTheDocument()
    fireEvent.mouseDown(trigger)
    fireEvent.click(trigger)
    expect(screen.getByRole('dialog', { name: 'Más acciones de contactos' })).toBeVisible()
    fireEvent.mouseDown(within(screen.getByRole('dialog', { name: 'Más acciones de contactos' })).getByRole('button', { name: 'Cerrar acciones' }))
    fireEvent.click(screen.getByRole('button', { name: 'Cerrar acciones' }))
    expect(screen.queryByRole('dialog', { name: 'Más acciones de contactos' })).not.toBeInTheDocument()
  })
})

describe('applied Contact list filters and columns', () => {
  it('keeps focus in search without opening filters until the explicit control is activated', async () => {
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    const search = screen.getByRole('textbox', { name: /Buscar por nombre/ })
    fireEvent.focus(search)
    expect(screen.getByRole('button', { name: 'Abrir filtros y orden' })).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('Campos')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Abrir filtros y orden' }))
    expect(screen.getByText('Campos')).toBeVisible()
  })

  it('debounces exactly 500 ms, aborts a predecessor, and accepts a fresh A after A → B → A', async () => {
    const base = vi.mocked(fetch).getMockImplementation()!
    let resolveStale!: (response: Response) => void
    let firstSignal: AbortSignal | undefined
    let aRequests = 0
    vi.mocked(fetch).mockImplementation((input: RequestInfo | URL, options?: RequestInit) => {
      const url = String(input)
      if (url.startsWith('/api/contacts?') && new URL(url, 'http://test.invalid').searchParams.get('search') === 'A') {
        aRequests += 1
        if (aRequests === 1) { firstSignal = options?.signal || undefined; return new Promise<Response>(resolve => { resolveStale = resolve }) }
        return Promise.resolve({ ok: true, json: async () => ({ success: true, snapshot: 'first', contacts: Array.from({ length: 7 }, (_, i) => ({ id: String(i) })), total: 7 }) } as Response)
      }
      return base(input, options)
    })
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    vi.useFakeTimers()
    const input = screen.getByRole('textbox', { name: /Buscar por nombre/ })
    fireEvent.change(input, { target: { value: 'A' } })
    await act(async () => { await vi.advanceTimersByTimeAsync(499) })
    expect(aRequests).toBe(0)
    await act(async () => { await vi.advanceTimersByTimeAsync(1) })
    expect(aRequests).toBe(1)
    fireEvent.change(input, { target: { value: 'B' } })
    expect(firstSignal?.aborted).toBe(true)
    fireEvent.change(input, { target: { value: 'A' } })
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(aRequests).toBe(2)
    expect(screen.getByText('Mostrando 7 de 7 contactos')).toBeVisible()
    await act(async () => { resolveStale({ ok: true, json: async () => ({ success: true, contacts: [], total: 999 }) } as Response) })
    expect(screen.getByText('Mostrando 7 de 7 contactos')).toBeVisible()
  })
  it('applying only a custom field filter must query the server with cf_filter', async () => {
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 650)) })
    fireEvent.click(screen.getByRole('button', { name: 'Abrir filtros y orden' }))
    const fieldsLabel = await screen.findByText('Campos')
    const addFilter = fieldsLabel.parentElement?.parentElement?.querySelector('button')
    expect(addFilter).toBeTruthy()
    fireEvent.click(addFilter!)
    fireEvent.change(screen.getByPlaceholderText('Valor...'), { target: { value: 'AuditValue' } })
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 550)) })
    expect(requestUrls.some(url => url.includes('cf_filter='))).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    await waitFor(() => expect(requestUrls.some(url => url.startsWith('/api/contacts?') && url.includes('cf_filter='))).toBe(true))
  })

  it('showing a custom field column must query canonical custom_field_values', async () => {
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 650)) })
    fireEvent.click(await screen.findByTitle('Columnas personalizadas'))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Calidad QA' }))
    await waitFor(() => expect(requestUrls.some(url => url.startsWith('/api/contacts?') && url.includes('include_custom_fields=true'))).toBe(true))
  })
})

describe('Contact list continuity and deletion feedback', () => {
  it('silently revalidates every loaded page on realtime changes without dropping the loaded tail', async () => {
    mocks.width = 375
    const base = vi.mocked(fetch).getMockImplementation()!
    const all = Array.from({ length: 150 }, (_, index) => ({ id: `contact-${index}`, name: `Persona ${index}`, phone: `519${String(index).padStart(8, '0')}`, tags: [], structured_tags: [] }))
    let refreshed = false
    const offsets: number[] = []
    vi.mocked(fetch).mockImplementation((input, options) => {
      const url = String(input)
      if (!url.startsWith('/api/contacts?')) return base(input, options)
      const params = new URL(url, 'http://test.invalid').searchParams
      const offset = Number(params.get('offset'))
      offsets.push(offset)
      return Promise.resolve({ ok: true, json: async () => ({ success: true, contacts: all.slice(offset, offset + 50).map(contact => refreshed && contact.id === 'contact-120' ? { ...contact, name: 'Persona actualizada' } : contact), total: all.length }) } as Response)
    })
    render(<ContactsPage />)
    await screen.findByText('Mostrando 50 de 150 contactos')
    const scroll = document.querySelector('[data-contact-id]')!.parentElement!.parentElement!
    fireEvent.scroll(scroll)
    await screen.findByText('Mostrando 100 de 150 contactos')
    fireEvent.scroll(scroll)
    await screen.findByText('Mostrando 150 de 150 contactos')
    refreshed = true
    offsets.length = 0
    act(() => { mocks.listeners.forEach(listener => listener({ event: 'contact_update', data: { id: 'contact-120' } })) })
    expect(screen.getByText('Persona 149')).toBeVisible()
    expect(screen.queryByText('Cargando más...')).not.toBeInTheDocument()
    await screen.findByText('Persona actualizada')
    expect(screen.getByText('Persona 149')).toBeVisible()
    expect(screen.getByText('Mostrando 150 de 150 contactos')).toBeVisible()
    expect(offsets).toEqual([0, 50, 100])
  }, 15000)

  it('prevents duplicate deletion and retains the contact with an actionable failure', async () => {
    mocks.width = 375
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const base = vi.mocked(fetch).getMockImplementation()!
    let finishDelete!: (response: Response) => void
    let deleteRequests = 0
    vi.mocked(fetch).mockImplementation((input, options) => {
      if (options?.method === 'DELETE') { deleteRequests++; return new Promise(resolve => { finishDelete = resolve }) }
      if (String(input).startsWith('/api/contacts?')) return Promise.resolve({ ok: true, json: async () => ({ success: true, contacts: [{ id: 'contact-1', name: 'Persona segura', phone: '51999999999', tags: [], structured_tags: [] }], total: 1 }) } as Response)
      return base(input, options)
    })
    render(<ContactsPage />)
    await screen.findByText('Persona segura')
    fireEvent.click(screen.getByRole('button', { name: 'Acciones de Persona segura' }))
    fireEvent.click(screen.getByRole('menuitem', { name: /^Eliminar$/ }))
    expect(screen.getByRole('status')).toHaveTextContent('Eliminando')
    fireEvent.click(screen.getByRole('button', { name: 'Acciones de Persona segura' }))
    const secondDelete = screen.getByRole('menuitem', { name: /^Eliminar$/ })
    expect(secondDelete).toBeDisabled()
    fireEvent.click(secondDelete)
    expect(deleteRequests).toBe(1)
    await act(async () => { finishDelete({ ok: false, status: 403, json: async () => ({ success: false, error: 'No tienes permiso para eliminar' }) } as Response) })
    expect(screen.getByRole('alert')).toHaveTextContent('No tienes permiso para eliminar')
    expect(screen.getByRole('button', { name: 'Reintentar eliminación' })).toBeEnabled()
    expect(screen.getByRole('heading', { name: 'Persona segura' })).toBeVisible()
  })
})

const syntheticA = '45de67fa-1000-4000-8000-000000000002'
const syntheticB = '45de67fa-2000-4000-8000-000000000003'
const direct = { id: syntheticA, name: 'Prueba Jaime', phone: '51900000003', has_extra_phone: false, match_reasons: [{ kind: 'phone', label: 'Teléfono principal' }] }
const linked = { id: syntheticB, has_extra_phone: false, match_reasons: [{ kind: 'related', label: 'Perfil vinculado' }] }
const searchBox = () => screen.getByRole('textbox', { name: /Buscar por nombre/ })
const paste = (text: string) => fireEvent.paste(searchBox(), { clipboardData: { getData: () => text } })
const enterQuery = async (text: string) => {
  vi.useFakeTimers()
  fireEvent.change(searchBox(), { target: { value: text } })
  await act(async () => { await vi.advanceTimersByTimeAsync(500) })
  vi.useRealTimers()
}

function mockIdentification(result: (params: URLSearchParams) => Record<string, unknown>, options = { chats: true, google: false }) {
  mocks.virtualRows = true
  const queries: URLSearchParams[] = []
  const base = vi.mocked(fetch).getMockImplementation()!
  const reply = (body: unknown) => Promise.resolve({ ok: true, json: async () => body } as Response)
  vi.mocked(fetch).mockImplementation((input, init) => {
    const url = String(input)
    if (url === '/api/devices') return reply({ success: true, devices: [{ id: 'source', name: 'Ventas' }, { id: 'line', name: 'Soporte' }] })
    if (url === '/api/google/status' && options.google) return reply({ success: true, connected: true })
    if (!url.startsWith('/api/contacts?')) return base(input, init)
    const params = new URL(url, window.location.origin).searchParams
    queries.push(params)
    return reply({ success: true, can_search_chats: options.chats, contacts: [], total: 0, snapshot: 's1', ...result(params) })
  })
  return queries
}

describe('Contact ID paste, evidence and deep links', () => {
  it.each([375, 1200])('immediately resolves a pasted URL using only the canonical UUID, keeps copy isolated at width %s', async width => {
    mocks.width = width
    const queries = mockIdentification(params => params.has('search')
      ? { contacts: [{ ...linked, match_reasons: [{ kind: 'id', label: 'ID de contacto' }] }], total: 1 }
      : {})
    const writeText = vi.fn().mockRejectedValueOnce(new Error('denied')).mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    vi.useFakeTimers()
    await act(async () => { paste(window.location.origin + '/dashboard/contacts?contact_id=' + syntheticB.replaceAll('-', '').toUpperCase() + '&private=neverForward') })
    expect(queries).toHaveLength(2)
    expect(queries[1].get('search_mode')).toBe('identify')
    expect(queries[1].get('search')).toBe(syntheticB)
    expect(queries[1].has('include_related')).toBe(false)
    expect(queries[1].toString()).not.toContain('neverForward')
    expect(searchBox()).toHaveValue(syntheticB)
    expect(screen.getByText('Sin nombre')).toBeVisible()
    expect(screen.getByText('ID de contacto')).toBeVisible()
    const copy = screen.getByRole('button', { name: /Copiar ID/ })
    await act(async () => { fireEvent.click(copy) })
    expect(screen.getByLabelText(/ID completo/)).toHaveValue(syntheticB)
    expect(screen.queryByTestId('canonical-contact-detail')).toBeNull()
    await act(async () => { fireEvent.click(copy) })
    expect(writeText).toHaveBeenLastCalledWith(syntheticB)
    expect(screen.queryByTestId('canonical-contact-detail')).toBeNull()
    await act(async () => { await vi.advanceTimersByTimeAsync(500) })
    expect(queries).toHaveLength(2)
    await act(async () => { paste('https://foreign.test/dashboard/contacts?contact_id=' + syntheticA) })
    expect(screen.getByRole('alert')).toHaveTextContent('enlace')
    expect(queries).toHaveLength(2)
    expect(screen.queryByText('Sin nombre')).toBeNull()
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Limpiar búsqueda de contactos' })) })
    expect(queries).toHaveLength(3)
    expect(queries[2].has('search')).toBe(false)
  })

  it('does not open an ambiguous prefix automatically or widen a malformed explicit ID', async () => {
    const queries = mockIdentification(params => params.has('search') ? {
      contacts: [direct, linked].map(row => ({ ...row, match_reasons: [{ kind: 'id_prefix', label: 'Inicio del ID' }] })), total: 2,
    } : {})
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await enterQuery('id:45de67fa')
    expect(screen.getByText(/Varias fichas comparten/)).toBeVisible()
    expect(screen.getByText('ID 45de67fa1')).toBeVisible()
    expect(screen.getByText('ID 45de67fa2')).toBeVisible()
    expect(screen.queryByTestId('canonical-contact-detail')).toBeNull()
    await enterQuery('id:123')
    expect(screen.getByRole('alert')).toHaveTextContent('8 caracteres')
    expect(queries).toHaveLength(2)
  })

  it('checks the contact before loading dependent details, neutralizes account errors and retries', async () => {
    window.history.replaceState({}, '', '/dashboard/contacts?contact_id=' + syntheticA + '&keep=1')
    const base = vi.mocked(fetch).getMockImplementation()!
    let attempt = 0
    vi.mocked(fetch).mockImplementation((input, init) => String(input) === '/api/contacts/' + syntheticA
      ? Promise.resolve(++attempt === 1
        ? { ok: false, status: 404, json: async () => ({ error: 'private diagnostic' }) } as Response
        : { ok: true, json: async () => ({ success: true, contact: direct }) } as Response)
      : base(input, init))
    render(<ContactsPage />)
    expect(await screen.findByRole('alert')).toHaveTextContent('cuenta activa')
    expect(screen.queryByText('private diagnostic')).toBeNull()
    expect(requestUrls.some(url => url.endsWith('/leads'))).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByTestId('canonical-contact-detail')).toHaveTextContent(syntheticA)
    expect(window.location.search).toBe('?keep=1')
    expect(requestUrls.some(url => url.endsWith('/leads'))).toBe(true)
  })
})

describe('Direct and related contact scope', () => {
  it('passes the contact district and occupation to document templates without mixing recipients', async () => {
    mockIdentification(() => ({
      contacts: [
        { ...direct, distrito: 'Distrito de prueba', ocupacion: 'Diseño', birth_date: '2000-02-29T00:00:00Z' },
        { ...linked, name: 'Otra persona' },
      ],
      total: 2,
    }))
    render(<ContactsPage />)
    fireEvent.click(await screen.findByTitle('Más acciones'))
    const generate = await screen.findByRole('button', { name: /^Generar documentos$/i })
    await waitFor(() => expect(generate).toBeEnabled())
    fireEvent.click(generate)
    expect(vi.mocked(BulkGenerateDocumentModal).mock.lastCall?.[0].leads).toMatchObject([
      { contact_id: syntheticA, distrito: 'Distrito de prueba', ocupacion: 'Diseño', birth_date: '2000-02-29T00:00:00Z' },
      { contact_id: syntheticB, distrito: null, ocupacion: null, birth_date: null },
    ])
  })

  it('combines source, line, absence and ID, and clears filters without losing the search', async () => {
    const queries = mockIdentification(() => ({}))
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    paste(syntheticA)
    await screen.findByText('Sin coincidencias directas')
    fireEvent.click(screen.getByRole('button', { name: 'Abrir filtros y orden' }))
    fireEvent.change(screen.getByRole('combobox', { name: 'Línea de chat' }), { target: { value: 'line' } })
    fireEvent.change(screen.getByRole('combobox', { name: 'Dispositivo de origen' }), { target: { value: 'source' } })
    fireEvent.click(screen.getByRole('checkbox', { name: 'Sin nombre' }))
    fireEvent.click(screen.getByRole('checkbox', { name: 'Sin teléfono' }))
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    await screen.findByText('Sin coincidencias directas')
    expect(Object.fromEntries(queries.at(-1)!)).toMatchObject({ search: syntheticA, chat_line_id: 'line', device_id: 'source', missing_name: 'true', missing_phone: 'true' })
    fireEvent.click(screen.getByRole('button', { name: 'Quitar filtro Sin nombre' }))
    await screen.findByText('Sin coincidencias directas')
    expect(queries.at(-1)?.has('missing_name')).toBe(false)
    expect(queries.at(-1)?.get('missing_phone')).toBe('true')
    fireEvent.click(screen.getByRole('button', { name: 'Limpiar filtros y volver a buscar' }))
    await screen.findByText('Sin coincidencias directas')
    expect(queries.at(-1)?.get('search')).toBe(syntheticA)
    expect(queries.at(-1)?.has('chat_line_id')).toBe(false)
    expect(queries.at(-1)?.has('missing_phone')).toBe(false)
  })

  it('distinguishes the absence shortcut from a literal name, omitting unauthorized chat filters', async () => {
    const queries = mockIdentification(() => ({}), { chats: false, google: false })
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await enterQuery('Sin nombre')
    expect(queries.at(-1)?.get('missing_name')).toBe('true')
    fireEvent.click(screen.getByRole('button', { name: 'Buscar como texto' }))
    await screen.findByText('Sin coincidencias directas')
    expect(queries.at(-1)?.get('search')).toBe('nombre:Sin nombre')
    expect(queries.at(-1)?.has('missing_name')).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: 'Abrir filtros y orden' }))
    expect(screen.queryByRole('combobox', { name: 'Línea de chat' })).toBeNull()
    expect(screen.queryByRole('combobox', { name: 'Dispositivo de origen' })).toBeNull()
  })

  it.each([375, 1500])('keeps related results out of campaigns, export and batch actions at %s px', async width => {
    mocks.width = width
    const queries = mockIdentification(params => params.has('search') ? {
      contacts: [direct], total: 1, related: [linked], related_total: 1,
    } : {}, { chats: true, google: true })
    mocks.api.mockReset().mockResolvedValue({ success: true, data: { preview: {
      keep_id: syntheticA, merge_ids: [syntheticB], contacts: [direct, linked], token: 'demo', fields: [],
    } } })
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await enterQuery('+51 900 000 003')
    const region = screen.getByRole('region', { name: /Posibles fichas relacionadas/ })
    expect(within(region).getByText('Sin teléfono')).toBeVisible()
    expect(within(region).queryByText(direct.phone)).toBeNull()
    expect(document.querySelectorAll('[data-contact-id]')).toHaveLength(1)
    expect(queries.at(-1)?.get('include_related')).toBe('true')
    fireEvent.click(screen.getByTitle('Más acciones'))
    expect(screen.getByRole('button', { name: 'Masivo' })).toBeDisabled()
    expect(screen.getByText(/Para crear una campaña/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Exportar contactos' }))
    fireEvent.click(screen.getByRole('button', { name: 'Exportar' }))
    await waitFor(() => expect(mocks.exportRows).toHaveBeenCalledTimes(1))
    expect(mocks.exportRows.mock.calls[0][0]).toHaveLength(1)
    expect(queries.at(-1)?.has('include_related')).toBe(false)
    expect(queries.at(-1)?.get('search')).toBe('+51 900 000 003')
    fireEvent.click(within(region).getByRole('button', { name: 'Añadir a comparación' }))
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Prueba Jaime' }))
    expect(screen.getByRole('button', { name: 'Todos' })).toBeDisabled()
    if (width === 375) fireEvent.click(screen.getByRole('button', { name: 'Acciones para contactos seleccionados' }))
    expect(screen.getByRole('button', { name: /^Eliminar/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: /Google Sync|Sincronizar con Google/ })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Unificar contactos' }))
    await waitFor(() => expect(mocks.api).toHaveBeenCalledOnce())
    expect(JSON.parse(mocks.api.mock.calls[0][1].body)).toEqual({ kind: 'contacts', keep_id: syntheticA, merge_ids: [syntheticB] })
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).startsWith('/api/campaigns'))).toBe(false)
  })
})

describe('Contact identification safeguards', () => {
  it('rejects an unacknowledged extended query before rendering or exporting a wider list', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    mockIdentification(params => params.has('search') ? { contacts: [direct], total: 1, snapshot: undefined } : {})
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    paste(syntheticB)
    expect(await screen.findByRole('alert')).toHaveTextContent('servidor')
    expect(screen.queryByText(direct.name)).toBeNull()
    fireEvent.click(screen.getByTitle('Más acciones'))
    expect(screen.getByRole('button', { name: 'Masivo' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Exportar contactos' })).toBeDisabled()
  })

  it('combines typed custom fields, preserves zero and prevents campaign draft creation', async () => {
    const queries = mockIdentification(() => ({ contacts: [direct], total: 1 }))
    const base = vi.mocked(fetch).getMockImplementation()!
    const definitions = [
      { ...definition, id: 'colors', name: 'Cohorte', field_type: 'multi_select', config: { options: [{ label: 'Azul', value: 'blue' }, { label: 'Verde', value: 'green' }] } },
      { ...definition, id: 'number', name: 'Nivel', field_type: 'number' },
      { ...definition, id: 'boolean', name: 'Inscrito', field_type: 'checkbox' },
    ]
    vi.mocked(fetch).mockImplementation((input, init) => String(input) === '/api/custom-fields'
      ? Promise.resolve({ ok: true, json: async () => ({ success: true, definitions }) } as Response)
      : base(input, init))
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    fireEvent.click(screen.getByRole('button', { name: 'Abrir filtros y orden' }))
    const add = screen.getByRole('button', { name: 'Añadir filtro de campo personalizado' })
    const apply = screen.getByRole('button', { name: 'Aplicar' })
    fireEvent.click(add)
    expect(apply).toBeDisabled()
    fireEvent.change(screen.getByLabelText('Condición de Cohorte'), { target: { value: 'contains_all' } })
    fireEvent.click(screen.getByLabelText('Azul'))
    fireEvent.click(screen.getByLabelText('Verde'))
    fireEvent.click(add)
    fireEvent.change(screen.getByLabelText('Campo personalizado 2'), { target: { value: 'number' } })
    const number = screen.getByLabelText('Valor de Nivel')
    fireEvent.change(number, { target: { value: '0' } })
    expect(number).toHaveValue(0)
    fireEvent.click(add)
    fireEvent.change(screen.getByLabelText('Campo personalizado 3'), { target: { value: 'boolean' } })
    fireEvent.change(screen.getByLabelText('Valor de Inscrito'), { target: { value: 'false' } })
    fireEvent.click(apply)
    await screen.findByText(direct.name)
    expect(JSON.parse(queries.at(-1)!.get('cf_filter')!)).toEqual([
      { field_id: 'colors', operator: 'contains_all', value: ['blue', 'green'] },
      { field_id: 'number', operator: 'eq', value: 0 },
      { field_id: 'boolean', operator: 'eq', value: false },
    ])
    fireEvent.click(screen.getByTitle('Más acciones'))
    expect(screen.getByRole('button', { name: 'Masivo' })).toBeDisabled()
    expect(screen.getByText(/Para crear una campaña/)).toHaveTextContent('campos personalizados')
  })

  it('loads related pages independently and opens a linked record in read-only mode', async () => {
    const queries = mockIdentification(params => {
      if (!params.get('search')) return {}
      const more = params.get('related_offset') === '1'
      return {
        contacts: [direct], total: 1, related: more ? [{ id: 'related2', name: 'Perfil privado' }] : [linked],
        related_total: 2, related_has_more: !more,
      }
    })
    render(<ContactsPage />)
    await screen.findByText('Contactos')
    await enterQuery(direct.phone)
    fireEvent.click(screen.getByRole('button', { name: 'Ver más relacionadas' }))
    await screen.findByText('Perfil privado')
    expect(queries.at(-1)?.get('related_offset')).toBe('1')
    expect(document.querySelectorAll('[data-contact-id]')).toHaveLength(1)
    fireEvent.click(screen.getAllByRole('button', { name: 'Ver detalle' })[0])
    const detail = screen.getByTestId('canonical-contact-detail')
    expect(detail).toHaveTextContent(syntheticB)
    expect(detail).toHaveAttribute('data-readonly', 'true')
    expect(requestUrls.some(url => url.endsWith('/leads'))).toBe(false)
  })

  it('invalidates a second page on a different snapshot despite an unchanged count', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    mocks.width = 375
    mockIdentification(params => Number(params.get('offset')) === 0
      ? { contacts: Array.from({ length: 50 }, (_, i) => ({ ...direct, id: String(i), name: 'Persona ' + i })), total: 51 }
      : { contacts: [linked], total: 51, snapshot: 'different' })
    render(<ContactsPage />)
    await screen.findByText('Mostrando 50 de 51 contactos')
    fireEvent.scroll(document.querySelector('[data-contact-id]')!.parentElement!.parentElement!)
    expect(await screen.findByRole('alert')).toHaveTextContent('La lista cambió')
    expect(screen.getByText('Persona 49')).toBeVisible()
    expect(screen.queryByText('Sin nombre')).toBeNull()
  })
})

it.each([375, 1200])('opens a verified private history by Contact ID without any JID or telephone in the list at %s px', async width => {
  mocks.width = width
  mockIdentification(() => ({ contacts: [linked], total: 1 }))
  const base = vi.mocked(fetch).getMockImplementation()!
  const existing = { id: 'existing-chat', contact_id: syntheticB, device_id: 'line', jid: '81512001@lid', kind: 'direct', binding_state: 'verified_continuity' }
  const device = {
    id: 'line', name: 'Soporte', status: 'connected', provider: 'whatsapp_web', phone: '51900000001',
    runtime_capabilities: { can_start_chat: false, can_check_whatsapp: false }, existing_chat: existing,
  }
  vi.mocked(fetch).mockImplementation((input, init) => String(input) === '/api/chats/resolve-whatsapp?contact_id=' + syntheticB
    ? Promise.resolve(new Response(JSON.stringify({ success: true, mode: 'open_direct', devices: [device] }), { status: 200 }))
    : base(input, init))
  render(<ContactsPage />)
  fireEvent.click(await screen.findByRole('button', { name: 'Acciones de Sin nombre' }))
  fireEvent.click(screen.getByRole('menuitem', { name: 'Enviar mensaje' }))
  const chat = await screen.findByTestId('open-chat')
  expect(chat).toHaveTextContent('existing-chat')
  expect(chat).toHaveAttribute('data-contact', syntheticB)
  const lookups = vi.mocked(fetch).mock.calls.filter(([url]) => String(url).startsWith('/api/chats'))
  expect(lookups).toHaveLength(1)
  expect(lookups[0][1]?.method).not.toBe('POST')
})
