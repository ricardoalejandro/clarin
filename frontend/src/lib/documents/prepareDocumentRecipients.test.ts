import { beforeEach, expect, it, vi } from 'vitest'
import type { Lead } from '@/types/contact'
import type { DocumentTemplate } from '@/types/document'
import { prepareDocumentRecipients } from './prepareDocumentRecipients'

const mocks = vi.hoisted(() => ({ api: vi.fn(), scope: 'qa' }))
vi.mock('@/lib/api', () => ({ api: mocks.api }))
vi.mock('@/lib/authScope', () => ({ getAuthScope: () => mocks.scope }))
const template = {
  id: 'a', revision: 1, fields_used: [],
  canvas_json: { version: 2, elements: [
    { type: 'text', isDynamic: true, fieldName: 'cod-curso', content: '{{nombre}}' },
    { type: 'text', content: '{{nombre}} {{personalizado:edad}}' },
  ] },
} as unknown as DocumentTemplate
const field = (contact_id: string, field_slug: string) => ({ contact_id, field_slug })
const contact = (id: string, fields?: unknown[]) => ({
  id: `lead-${id}`, contact_id: id, custom_field_values: fields,
}) as Lead
const signal = () => new AbortController().signal
const empty = { success: true, data: { success: true, values: [] } }

beforeEach(() => { mocks.api.mockReset(); mocks.scope = 'qa' })

it('no solicita campos eliminados que solo figuran en el índice antiguo', async () => {
  const native = {
    ...template, fields_used: ['cod-curso', 'personalizado:edad'],
    canvas_json: { version: 2, elements: [
      { type: 'text', isDynamic: true, fieldName: 'Nombre Completo', content: '{{cod-curso}}' },
      { type: 'text', content: '{{dni}} · {{fecha_actual}}' },
    ] },
  }
  const leads = [contact('a'), contact('b')]
  const result = await prepareDocumentRecipients(native, leads, signal())
  expect(result.issue).toBeNull()
  expect(result.recipients).toBe(leads)
  expect(mocks.api).not.toHaveBeenCalled()
})

it.each([
  { version: 2, elements: [
    { type: 'text', content: '{{nombre}}' },
    { type: 'text', isDynamic: true, fieldName: 'cod-curso', content: '{{cod-curso}}', visible: false },
    { type: 'text', content: '{{personalizado:edad}}', opacity: 0 },
  ] },
  { version: 3, fabricJson: { objects: [
    { type: 'DynamicText', text: '{{nombre}}' },
    { type: 'Group', visible: false, objects: [{ type: 'Textbox', text: 'Código {{cod-curso}}' }] },
    { type: 'Group', opacity: 0, objects: [{ type: 'DynamicText', text: '{{personalizado:edad}}' }] },
  ] } },
])('omite las consultas de capas y grupos ocultos en la versión $version', async canvas_json => {
  mocks.api.mockResolvedValue({ success: false, status: 403 })
  const leads = [contact('a'), { ...contact('b'), contact_id: null }]
  const source = { ...template, fields_used: ['cod-curso', 'personalizado:edad'], canvas_json }
  const { recipients, issue } = await prepareDocumentRecipients(source, leads, signal())
  expect(mocks.api).not.toHaveBeenCalled()
  expect(recipients).toBe(leads)
  expect(issue).toBeNull()
})

it('sí verifica el permiso si el marcador está dentro de un grupo parcialmente visible', async () => {
  mocks.api.mockResolvedValue({ success: false, status: 403 })
  const source = { ...template, canvas_json: { version: 3, fabricJson: { objects: [
    { type: 'Group', opacity: .1, objects: [{ type: 'Textbox', text: 'Código {{cod-curso}}' }] },
  ] } } }
  const { recipients, issue } = await prepareDocumentRecipients(source, [contact('a')], signal())
  expect(mocks.api).toHaveBeenCalledOnce()
  expect(recipients).toEqual([])
  expect(issue?.failures.get('lead-a')).toMatch(/permiso/)
})

it('usa valores completos del propio contacto y consulta una sola vez los parciales o de otro contacto', async () => {
  const loaded = [
    { ...field('a', 'cod-curso'), value_bool: false },
    { ...field('a', 'edad'), value_number: 0 },
  ]
  const leads = [contact('a', loaded), contact('b', [field('b', 'edad')]), contact('c', loaded)]
  const original = structuredClone(leads)
  mocks.api.mockResolvedValue(empty)
  const { recipients, issue } = await prepareDocumentRecipients(template, leads, signal())
  expect(mocks.api.mock.calls.map(([url]) => url)).toEqual(['/api/contacts/b/custom-fields', '/api/contacts/c/custom-fields'])
  expect(issue).toBeNull()
  expect(recipients.map(item => item.custom_field_values)).toEqual([loaded, [], []])
  expect(leads).toEqual(original)
})

it.each([
  { success: false, status: 500 },
  { success: true, data: { success: false, values: [] } },
  { success: true, data: { values: null } },
  { success: true, data: { values: [null] } },
  { success: true, data: { values: [field('otro', 'edad')] } },
  { success: true, data: { values: [field('a', '')] } },
  { success: true, data: undefined },
])('evita emitir documentos con una consulta fallida o inválida %#', async response => {
  mocks.api.mockResolvedValue(response)
  const result = await prepareDocumentRecipients(template, [contact('a')], signal())
  expect(result.recipients).toEqual([])
  expect(result.issue?.failures.get('lead-a')).toBeTruthy()
  expect(result.issue?.values.size).toBe(0)
})

it('nunca usa el ID del lead como si fuera el de un contacto ausente', async () => {
  const result = await prepareDocumentRecipients(template, [{ ...contact('a'), contact_id: null }], signal())
  expect(result.recipients).toEqual([])
  expect(result.issue?.failures.get('lead-a')).toContain('vincular un contacto')
  expect(mocks.api).not.toHaveBeenCalled()
})

it.each(['account', 'template', 'revision'])('descarta los datos del reintento si cambia %s', async change => {
  mocks.api.mockResolvedValueOnce(empty).mockResolvedValueOnce({ success: false, status: 404 }).mockResolvedValue(empty)
  const leads = [contact('a'), contact('b')]
  const { issue } = await prepareDocumentRecipients(template, leads, signal())
  expect(issue?.failures.get('lead-b')).toContain('no está disponible')
  if (change === 'account') mocks.scope = 'other'
  const next = { ...template, id: change === 'template' ? 'b' : 'a', revision: change === 'revision' ? 2 : 1 }
  const retry = await prepareDocumentRecipients(next, leads, signal(), issue)
  expect(retry.issue).toBeNull()
  expect(mocks.api).toHaveBeenCalledTimes(4)
})

it('limita las consultas simultáneas y abandona la cola al cancelar', async () => {
  const controller = new AbortController()
  let release!: () => void
  const work = new Promise<void>(resolve => { release = resolve })
  mocks.api.mockImplementation(async () => { await work; return empty })
  const recipients = Array.from({ length: 50 }, (_, i) => contact(String(i)))
  const pending = prepareDocumentRecipients(template, recipients, controller.signal)
  expect(mocks.api).toHaveBeenCalledTimes(6)
  controller.abort()
  release()
  await expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  expect(mocks.api).toHaveBeenCalledTimes(6)
})
