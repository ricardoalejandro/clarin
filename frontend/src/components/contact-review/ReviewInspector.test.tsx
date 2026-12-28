import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import ContactReviewWindow from './ContactReviewWindow'
import { contactPrefixLengths, ContactReference } from './ContactReference'
import { readPreview, reviewTarget, type Preview } from './contactReview'

const mocks = vi.hoisted(() => ({ api: vi.fn(), listeners: new Set<(event: unknown) => void>() }))
vi.mock('@/lib/api', () => ({
  api: mocks.api,
  subscribeWebSocket: (listener: (event: unknown) => void) => {
    mocks.listeners.add(listener)
    return () => mocks.listeners.delete(listener)
  },
}))
vi.mock('@/components/offline-v5/ClarinRuntimeProvider', () => ({ useClarinRuntime: () => ({ requireOnline: () => true, isOffline: false }) }))

const a = '12ab34cd-a110-4000-8000-000000000001'
const b = '12ab34cd-a120-4000-8000-000000000002'
const c = 'e3307741-1210-4000-8000-000000000003'
const preview = {
  kind: 'contacts', keep_id: a, merge_ids: [b, c], token: 'permit',
  contacts: [{ id: b, has_extra_phone: false }, { id: c, name: 'Tercera' }, { id: a, name: 'Primera' }],
  fields: [{ field: 'custom_name', source_id: b, final_value: 'Propuesta' }],
  phones: ['51900000001'], whatsapp_phones: ['51900000001'],
  identity_evidence: [{ contact_ids: [b, a], kind: 'whatsapp_pair_current', reason: 'Número vinculado al perfil privado.',
    confidence: 'high', verified_lines: ['Norte', 'Sur'] }],
  chats_visible: true,
  conversations: [
    { line: 'Sur', sources: 1, visible: 0, messages: 0, origins: [{ chat_id: 'sur', contact_id: b }] },
    { line: 'Norte', sources: 1, visible: 6, messages: 6, origins: [{ chat_id: 'norte', contact_id: a }] },
  ],
}
const props = { onClose: vi.fn(), onMerged: vi.fn(), onRemove: vi.fn(), storageScope: 'test' }
const success = (data: object) => ({ success: true, data })
const detail = (id: string, overrides = {}) => success({ detail: { contact: { id, company: 'Empresa ' + id }, ...overrides } })
const button = (name: string | RegExp) => screen.getByRole('button', { name })
const open = async () => {
  render(<ContactReviewWindow {...props} manualIds={new Set([a, b, c])} />)
  await screen.findByDisplayValue('Propuesta')
  return button(/Ver detalle de la ficha 2/)
}
const writeText = vi.fn()
const clipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')

beforeEach(() => {
  vi.resetAllMocks()
  Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
  mocks.api.mockResolvedValue(success({ preview }))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  if (clipboard) Object.defineProperty(navigator, 'clipboard', clipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
})

describe('identificación y navegación de fichas', () => {
  it('distingue referencias en colisión, copia exclusivamente el UUID y ofrece copia manual si falla el permiso', async () => {
    const lengths = contactPrefixLengths([b, a, c, b])
    expect([lengths.get(a), lengths.get(b), lengths.get(c)]).toEqual([11, 11, 8])
    const row = vi.fn()
    render(<div onClick={row} onKeyDown={row}><ContactReference id={b} prefixLength={lengths.get(b)} label="la ficha 2" compact /></div>)
    expect(screen.getByText('ID 12ab34cda12')).toBeVisible()
    expect(writeText).not.toHaveBeenCalled()
    const copy = button('Copiar ID de la ficha 2 · 12ab34cda12')
    fireEvent.keyDown(copy, { key: 'Enter' })
    fireEvent.click(copy)
    expect(await screen.findByText('ID de la ficha 2 copiado')).toBeInTheDocument()
    expect(writeText).toHaveBeenCalledWith(b)
    writeText.mockRejectedValueOnce(new Error('denied'))
    fireEvent.click(copy)
    const input = await screen.findByRole<HTMLInputElement>('textbox', { name: /ID completo/ })
    expect(input).toHaveAttribute('readonly')
    expect(input).toHaveValue(b)
    expect(input.selectionEnd).toBe(b.length)
    expect(row).not.toHaveBeenCalled()
  })

  it('mantiene casillas y página de sugerencias al consultar o copiar, sin solicitar comparaciones', async () => {
    const group = { group_key: 'group', kind: 'contacts', confidence: 'high', reason: 'Ejemplo',
      contacts: preview.contacts.map(contact => ({ contact, counts: {} })) }
    mocks.api.mockResolvedValueOnce(success({ groups: [group], total: 1 })).mockResolvedValueOnce(detail(b))
    render(<ContactReviewWindow {...props} />)
    const checked = await screen.findByRole('checkbox', { name: 'Comparar Primera' })
    fireEvent.click(checked)
    const trigger = button(/Ver detalle de la ficha 1/)
    const copy = button(/Copiar ID de la ficha 1/)
    expect(copy.closest('label')).toBeNull()
    expect(trigger.closest('label')).toBeNull()
    fireEvent.click(copy)
    await waitFor(() => expect(writeText).toHaveBeenCalledWith(b))
    fireEvent.click(trigger)
    await screen.findByText('Empresa ' + b)
    fireEvent.click(button('Volver a sugerencias'))
    expect(checked).toBeChecked()
    expect(screen.getByRole('checkbox', { name: 'Comparar Sin nombre' })).not.toBeChecked()
    expect(trigger).toHaveFocus()
    expect(mocks.api.mock.calls.map(call => call[0])).toEqual(['/api/contacts/duplicates?view=pending&offset=0&limit=25', '/api/contacts/' + b + '/review-detail'])
  })

  it('preserva foco, selección, borrador y desplazamiento con Escape, aun al cambiar de ficha', async () => {
    const trigger = await open()
    mocks.api.mockResolvedValueOnce(detail(b, {
      contact: { id: b, whatsapp_username: 'crm', observed_whatsapp_username: 'visible', google_sync: false, notes: 'Notas de la ficha' },
      phones: ['51999999999'], fields: [{ name: 'Cohorte', value: 'Azul' }],
    })).mockResolvedValueOnce(detail(c))
    const input = screen.getByDisplayValue('Propuesta')
    fireEvent.change(input, { target: { value: 'Borrador' } })
    const scroll = input.closest('.overflow-y-auto')!
    scroll.scrollTop = 480
    const link = screen.getByRole('link', { name: /Abrir en Contactos · la ficha 2/ })
    expect(link).toHaveAttribute('href', '/dashboard/contacts?contact_id=' + b)
    expect(link).toHaveAttribute('rel', 'noopener noreferrer')
    expect(link).toHaveAttribute('target', '_blank')
    expect(link.closest('label')).toBeNull()
    fireEvent.click(trigger)
    await screen.findByText('@crm')
    expect(button('Volver a la comparación')).toHaveFocus()
    expect(screen.getByText('@visible', { selector: 'dd' })).toBeVisible()
    expect(screen.getByText('51999999999')).toBeVisible()
    expect(screen.getByText('Notas de la ficha')).toBeVisible()
    expect(screen.getByText('Azul')).toBeVisible()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Confirmar unificación' })).toBeNull()
    fireEvent.click(button('Ficha siguiente'))
    await screen.findByText('Empresa ' + c)
    expect(screen.queryByText('@crm')).toBeNull()
    fireEvent.keyDown(window, { key: 'Escape' })
    expect(props.onClose).not.toHaveBeenCalled()
    expect(trigger).toHaveFocus()
    expect(screen.getByDisplayValue('Borrador')).toBe(input)
    expect(scroll.scrollTop).toBe(480)
    expect(screen.getByRole('radio', { name: 'Conservar Primera' })).toBeChecked()
    expect(mocks.api.mock.calls.map(call => call[1].method ?? 'GET')).toEqual(['POST', 'GET', 'GET'])
  })

  it('cancela lecturas tardías y usa un error neutro sin cambiar la propuesta', async () => {
    const trigger = await open()
    let resolve!: (result: unknown) => void
    mocks.api.mockReturnValueOnce(new Promise(done => { resolve = done }))
      .mockResolvedValueOnce({ success: false, status: 404, error: 'privado' })
      .mockResolvedValueOnce(detail(c))
    fireEvent.click(trigger)
    fireEvent.click(button('Ficha siguiente'))
    expect(mocks.api.mock.calls[1][1].signal.aborted).toBe(true)
    await act(async () => resolve(detail(b)))
    expect(await screen.findByRole('alert')).toHaveTextContent('La ficha no está disponible')
    expect(screen.queryByText('privado')).toBeNull()
    expect(screen.queryByText('Empresa ' + b)).toBeNull()
    fireEvent.click(button('Reintentar'))
    await screen.findByText('Empresa ' + c)
    act(() => mocks.listeners.forEach(fn => fn({ event: 'contact_update', data: { contact_id: b } })))
    fireEvent.click(button('Volver a la comparación'))
    expect(screen.getByRole('alert')).toHaveTextContent('Cambió la información')
    expect(button('Actualizar revisión')).toBeEnabled()
    expect(mocks.api.mock.calls.filter(call => call[1].method === 'POST')).toHaveLength(1)
  })

  it('pagina una relación de lectura y retira todo el detalle al cambiar de cuenta', async () => {
    const trigger = await open()
    const page = (text: string) => detail(b, { sections: [{ key: 'observations', title: 'Observaciones', total: 2,
      items: [{ id: text, label: text }] }] })
    mocks.api.mockResolvedValueOnce(page('Primera observación')).mockResolvedValueOnce(page('Segunda observación'))
    fireEvent.click(trigger)
    fireEvent.click(await screen.findByText('Observaciones'))
    fireEvent.click(button(/Ver más · Observaciones/))
    await screen.findByText('Segunda observación')
    expect(screen.getByText('Primera observación')).toBeVisible()
    expect(mocks.api.mock.calls[2][0]).toBe('/api/contacts/' + b + '/review-detail?section=observations&offset=1')
    act(() => { beginAuthIdentityChange() })
    expect(screen.queryByText('Segunda observación')).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(props.onClose).toHaveBeenCalledOnce()
    act(() => { completeAuthIdentityChange() })
  })

  it('consulta diez veces sin renovar la revisión ni modificar Google, eventos, etiquetas o destino', async () => {
    mocks.api.mockResolvedValueOnce(success({ preview: {
      ...preview, google_ids: [a, b], tags: [{ id: 'tag', name: 'Seguimiento' }],
      events: [{ event_id: 'event', name: 'Jornada', stages: [{ id: 'yes', name: 'Asistirá' }] }],
    } })).mockResolvedValue(detail(b))
    const trigger = await open()
    fireEvent.click(screen.getByRole('radio', { name: /Ficha 2 · Sin nombre/ }))
    fireEvent.click(screen.getByRole('radio', { name: 'Asistirá' }))
    fireEvent.click(button('Seguimiento'))
    for (let i = 0; i < 10; i++) {
      fireEvent.click(trigger)
      await screen.findByText('Empresa ' + b)
      fireEvent.keyDown(window, { key: 'Escape' })
    }
    expect(mocks.api).toHaveBeenCalledTimes(11)
    for (const [url, init] of mocks.api.mock.calls.slice(1)) {
      expect(url).toBe('/api/contacts/' + b + '/review-detail')
      expect(init.method ?? 'GET').toBe('GET')
      expect(init.cache).toBe('no-store')
    }
    mocks.api.mockResolvedValueOnce(success({ contact: { id: a } }))
    fireEvent.click(button('Confirmar unificación'))
    await screen.findByRole('link', { name: 'Ver ficha resultante' })
    expect(JSON.parse(mocks.api.mock.calls[11][1].body)).toEqual({
      token: 'permit', kind: 'contacts', keep_id: a, merge_ids: [b, c], edits: {},
      tag_ids: [], event_stages: { event: 'yes' }, google_id: b,
    })
  })
})

describe('origen, confianza y efecto de la confirmación', () => {
  it('asocia por ID pese al orden y conserva los ordinales al cambiar principal y retirar una ficha', async () => {
    await open()
    const origin = (line: string) => within(screen.getByText(line).closest('li')!)
    expect(origin('Sur').getByText('Ficha 2')).toBeVisible()
    expect(origin('Norte').getByText('Ficha 1')).toBeVisible()
    expect(screen.getByText(/2 conversaciones independientes/)).toBeVisible()
    expect(screen.getByText(/Sin conversaciones para revisar · Ficha 3/)).toBeVisible()
    expect(screen.getByText('Propuesto por WhatsApp')).toBeVisible()
    fireEvent.click(screen.getByText('¿Por qué aparecen juntas?'))
    expect(screen.getByText('Ficha 1 y Ficha 2')).toBeVisible()
    expect(screen.getByText(/Vínculo verificado en Norte · Sur/)).toBeVisible()
    expect(screen.getByText(/parejas sin vínculo comprobado/)).toBeVisible()
    const next = { ...preview, keep_id: b, merge_ids: [a, c] }
    mocks.api.mockResolvedValueOnce(success({ preview: next }))
      .mockResolvedValueOnce(success({ preview: { ...next, merge_ids: [c], contacts: next.contacts.slice(0, 2),
        conversations: next.conversations.slice(0, 1), identity_evidence: [] } }))
    fireEvent.click(screen.getByRole('radio', { name: 'Conservar Sin nombre' }))
    await screen.findByText('Ficha 2 · Principal')
    fireEvent.click(button('Retirar Primera de la comparación'))
    await screen.findByText('Ficha 2 · Principal')
    expect(button(/Ver detalle de la ficha 3 · e3307741/)).toBeEnabled()
    expect(origin('Sur').getByText('Ficha 2')).toBeVisible()
    expect(screen.queryByText('Ficha 1')).toBeNull()
  })

  it('muestra los dos orígenes de historiales agrupados sin perder los mensajes físicos', async () => {
    const [sur, norte] = preview.conversations
    mocks.api.mockResolvedValueOnce(success({ preview: { ...preview, conversations: [{ ...norte, messages: 8, sources: 2,
      verified: true, origins: [...norte.origins, ...sur.origins] }] } }))
    await open()
    const row = screen.getByText('Norte').closest('li')!
    expect(row).toHaveTextContent('Ficha 1')
    expect(row).toHaveTextContent('Ficha 2')
    expect(row).toHaveTextContent('2 historiales en 1')
    expect(row).toHaveTextContent('6 mensajes visibles · 8 en total')
    expect(row).toHaveTextContent('2 copias ocultas')
  })

  it('identifica dos historiales de una ficha sin inventar otra al agrupar chats', async () => {
    const contact = { id: a, name: 'Única' }
    const group = { kind: 'chats', group_key: 'history', confidence: 'high', contacts: [{ contact, counts: { chats: 2 } }] }
    mocks.api.mockResolvedValueOnce(success({ groups: [group], total: 1 })).mockResolvedValueOnce(success({ preview: {
      ...preview, contacts: [contact], kind: 'chats', merge_ids: [], identity_evidence: [{ contact_ids: [a], confidence: 'high' }],
      conversations: [{ line: 'Norte', root_id: 'one', sources: 2, messages: 5, visible: 5, verified: true,
        origins: [{ chat_id: 'one', contact_id: a }, { chat_id: 'two', contact_id: a }] }],
    } }))
    render(<ContactReviewWindow {...props} />)
    fireEvent.click(await screen.findByRole('button', { name: 'Revisar historiales' }))
    expect(await screen.findByText('Ficha 1 · 2 historiales')).toBeVisible()
    expect(screen.queryByText(/Ficha 2/)).toBeNull()
    expect(screen.queryByRole('radio')).toBeNull()
    expect(button('Confirmar agrupación')).toBeEnabled()
  })

  it('omite chats y líneas de verificación al faltar permisos, incluso al inspeccionar', async () => {
    mocks.api.mockResolvedValueOnce(success({ preview: { ...preview, chats_visible: false } })).mockResolvedValueOnce(detail(b))
    const trigger = await open()
    fireEvent.click(screen.getByText('¿Por qué aparecen juntas?'))
    expect(screen.queryByText(/Conversaciones de WhatsApp/)).toBeNull()
    expect(screen.queryByText(/Norte|Sur/)).toBeNull()
    fireEvent.click(trigger)
    await screen.findByText('Empresa ' + b)
    expect(screen.queryByText(/Vínculos verificados|Norte|Sur/)).toBeNull()
  })

  it('no atribuye una conversación antigua a la principal ni simula datos faltantes', async () => {
    mocks.api.mockResolvedValueOnce(success({ preview: {
      ...preview, identity_evidence: undefined, chats_visible: undefined,
      conversations: [{ line: 'Línea anterior', sources: 1, messages: 1, visible: 1 }],
    } }))
    await open()
    const row = screen.getByText('Línea anterior').closest('li')!
    expect(row).toHaveTextContent('Origen no disponible')
    expect(row).not.toHaveTextContent('Ficha 1')
    expect(screen.queryByText(/Sin conversaciones para revisar/)).toBeNull()
    fireEvent.click(screen.getByText('¿Por qué aparecen juntas?'))
    expect(screen.getByText('Información de coincidencias no disponible.')).toBeVisible()
  })

  it('bloquea referencias ajenas y duplicadas, admite respuestas antiguas y respeta el permiso de Chats', () => {
    const target = reviewTarget([a, b, c])!
    const plan = preview as unknown as Preview
    const row = plan.conversations[0]
    expect(readPreview(target, { ...plan, conversations: [row, row] })).toBeNull()
    expect(readPreview(target, { ...plan, conversations: [{ ...row, origins: [{ chat_id: 'sur', contact_id: 'other' }] }] })).toBeNull()
    expect(readPreview(target, { ...plan, identity_evidence: [{ ...plan.identity_evidence![0], contact_ids: [a, 'other'] }] })).toBeNull()
    expect(readPreview(target, { ...plan, conversations: [{ ...row, origins: undefined }] })).not.toBeNull()
    expect(readPreview(target, { ...plan, chats_visible: false })?.conversations).toEqual([])
  })

  it('impide confirmar al vencer el token durante una consulta sin renovarlo', async () => {
    const now = Date.now()
    mocks.api.mockResolvedValueOnce(success({ preview: { ...preview, expires_at: new Date(now + 60_000).toISOString() } }))
      .mockResolvedValueOnce(detail(b))
    const trigger = await open()
    fireEvent.click(trigger)
    await screen.findByText('Empresa ' + b)
    vi.useFakeTimers()
    vi.setSystemTime(now + 61_000)
    fireEvent.focus(window)
    fireEvent.click(button('Volver a la comparación'))
    expect(screen.getByRole('alert')).toHaveTextContent('La revisión venció')
    expect(screen.queryByRole('button', { name: 'Confirmar unificación' })).toBeNull()
    expect(mocks.api).toHaveBeenCalledTimes(2)
  })
})
