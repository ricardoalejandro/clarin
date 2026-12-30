import { expect, it, vi } from 'vitest'
import JSZip from 'jszip'
import { resolveFieldTyped, substituteDocumentFields, generateForLead, generateBulk, packageAsZip } from './documentGeneration'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
vi.mock('@/lib/fabric/export', () => ({ renderDocumentSnapshot: vi.fn().mockResolvedValue(new Blob(['png'])) }))
const template = { name: 'Ficha', page_width: 210, page_height: 140, canvas_json: { version: 3, fabricJson: { objects: [{ type: 'Group', objects: [{ type: 'DynamicText', text: '{{bio}}', isDynamic: true, fieldName: 'bio' }] }] }, background: { color: '#ffffff' } } } as any
const lead = { custom_field_values: [{ field_slug: 'bio', value_text: '<img src=x onerror="alert(1)"><b>Perú &amp; café</b>' }] } as any
it('mantiene el color elegido y resuelve la frase con datos personalizados una sola vez', () => {
  const objects = [
    { type: 'Textbox', text: '{{cod-cliente}}', isDynamic: true, fieldName: 'cod-cliente', fill: '#059669' },
    { type: 'Textbox', text: 'Para {{cod-cliente}} · {{bio}}', isDynamic: false, fieldName: '' },
  ]
  const copy = substituteDocumentFields({
    ...template, canvas_json: { ...template.canvas_json, fabricJson: { objects } },
  }, { ...lead, custom_field_values: [...lead.custom_field_values, { field_slug: 'cod-cliente', value_text: 'A-1 {{bio}}' }] }) as any
  expect(copy.fabricJson.objects[0]).toMatchObject({ text: 'A-1 {{bio}}', fill: '#059669' })
  expect(copy.fabricJson.objects[1].text).toBe('Para A-1 {{bio}} · Perú & café')
  expect(objects[0].text).toBe('{{cod-cliente}}')
})
it('elegir Notas personalizadas nunca incluye las notas internas, tampoco si falta el valor', () => {
  const objects = [
    { type: 'DynamicText', text: '{{personalizado:notas}}', isDynamic: true, fieldName: 'personalizado:notas' },
    { type: 'DynamicText', text: 'Detalle {{personalizado:notas}} · {{personalizado:edad}}', isDynamic: false },
  ]
  const doc = { ...template, canvas_json: { ...template.canvas_json, fabricJson: { objects } } }
  const person = { ...lead, notes: 'Interno', age: 43, custom_field_values: [
    { field_slug: 'notas', value_text: 'Autorizado' }, { field_slug: 'edad', value_number: 13 },
  ] }
  expect(resolveFieldTyped('notas', person).value).toBe('Interno')
  expect(resolveFieldTyped('edad', person).value).toBe(43)
  expect(resolveFieldTyped('personalizado:edad', person)).toEqual({ type: 'number', value: 13 })
  expect((substituteDocumentFields(doc, person) as any).fabricJson.objects.map((item: any) => item.text))
    .toEqual(['Autorizado', 'Detalle Autorizado · 13'])
  const blank = { ...person, custom_field_values: [] }
  expect(resolveFieldTyped('personalizado:notas', blank).type).toBe('empty')
  expect((substituteDocumentFields(doc, blank) as any).fabricJson.objects.map((item: any) => item.text))
    .toEqual(['', 'Detalle  · '])
})
it('substitutes hostile custom-field data only as inert text without mutating the design', () => {
 const result = substituteDocumentFields(template, lead) as any
 expect(result.fabricJson.objects[0].objects[0].text).toBe('Perú & café')
 expect(template.canvas_json.fabricJson.objects[0].objects[0].text).toBe('{{bio}}')
 expect(resolveFieldTyped('constructor', lead)).toEqual({ type: 'empty', value: '' })
})
it('generation uses the same bounded detached rendering path as the editor', async () => {
 await generateForLead(template, lead, { format: 'png', scale: 4 })
 expect(renderDocumentSnapshot).toHaveBeenCalledWith(expect.objectContaining({ width: 420, height: 280, canvasJson: expect.any(Object) }), expect.objectContaining({ format: 'png', multiplier: 4 }))
})

function dateRecipient(value: string) {
  return {
    ...lead, birth_date: value,
    custom_field_values: [{ field_slug: 'fecha_diploma', field_type: 'date', value_date: value }],
  }
}

it.each(['2028-02-29', '2028-02-29T00:00:00Z'])('preserves the calendar day for inline and formatted fields from %s', value => {
  const fields = ['fecha_nacimiento', 'fecha_diploma']
  const objects = [
    { type: 'Textbox', text: '{{fecha_nacimiento}} / {{fecha_diploma}}' },
    ...fields.map(fieldName => ({
      type: 'DynamicText', isDynamic: true, fieldName, text: `{{${fieldName}}}`,
      fieldFormat: { type: 'date', datePreset: 'dd/MM/yyyy' },
    })),
  ]
  const source = { ...template, canvas_json: { version: 3, fabricJson: { objects } } }
  const recipient = dateRecipient(value)
  const result = substituteDocumentFields(source, recipient) as typeof source.canvas_json
  expect(result.fabricJson.objects.map((object: { text: string }) => object.text)).toEqual([
    '29/02/2028 / 29/02/2028', '29/02/2028', '29/02/2028',
  ])
  for (const field of fields) {
    expect(resolveFieldTyped(field, recipient)).toEqual({ type: 'date', value: new Date(2028, 1, 29) })
  }
})

it.each(['2028-03-01T01:15:00Z', '2028-03-01T00:00:00+03:00', '2028-03-01T21:30:00-05:00'])(
  'keeps the instant and timezone semantics of %s', value => {
    const recipient = dateRecipient(value)
    const instant = new Date(value)
    const localDay = instant.toLocaleDateString('es-PE', { day: '2-digit', month: '2-digit', year: 'numeric' })
    for (const field of ['fecha_nacimiento', 'fecha_diploma']) {
      expect(resolveFieldTyped(field, recipient)).toEqual({ type: 'date', value: instant })
    }
    const objects = [{ type: 'Textbox', text: '{{fecha_nacimiento}} / {{fecha_diploma}}' }]
    const source = { ...template, canvas_json: { version: 3, fabricJson: { objects } } }
    const result = substituteDocumentFields(source, recipient) as typeof source.canvas_json
    expect(result.fabricJson.objects[0].text).toBe(`${localDay} / ${localDay}`)
  }
)

it('does not reinterpret an untyped UTC instant as a calendar-only custom field', () => {
  const value = '2028-02-29T00:00:00Z'
  const recipient = { ...lead, custom_field_values: [{ field_slug: 'instante', value_date: value }] }
  expect(resolveFieldTyped('instante', recipient)).toEqual({ type: 'date', value: new Date(value) })
})

async function readArchive(files: { filename: string; blob: Blob }[]) {
  const archive = await JSZip.loadAsync(await packageAsZip(files), { checkCRC32: true })
  return Promise.all(Object.values(archive.files).map(async entry => {
    expect(entry.dir).toBe(false)
    expect(entry.unsafeOriginalName).toBe(entry.name)
    return [entry.name, await entry.async('string')]
  }))
}

it('retains the correct certificate for every namesake in recipient order', async () => {
  const recipients = ['uno', 'dos', 'tres'].map(id => ({ ...lead, id, name: 'Ana', last_name: 'Ríos' }))
  for (const person of recipients) {
    vi.mocked(renderDocumentSnapshot).mockResolvedValueOnce(new Blob([person.id]))
  }
  const files = await generateBulk(template, recipients, { format: 'png' })
  expect(await readArchive(files)).toEqual([
    ['Ana_Ríos_Ficha.png', 'uno'],
    ['Ana_Ríos_Ficha (2).png', 'dos'],
    ['Ana_Ríos_Ficha (3).png', 'tres'],
  ])
})

it('reserves original names before numbering duplicates, even across mixed-case extensions', async () => {
  const names = ['Curso.pdf', 'Curso.pdf', 'Curso (2).pdf', 'curso (4).PDF', 'CURSO.PDF', 'Curso.png']
  const files = names.map((filename, index) => ({ filename, blob: new Blob([String(index)]) }))
  expect(await readArchive(files)).toEqual([
    ['Curso.pdf', '0'], ['Curso (3).pdf', '1'], ['Curso (2).pdf', '2'],
    ['curso (4).PDF', '3'], ['CURSO (5).PDF', '4'], ['Curso.png', '5'],
  ])
  expect(files.map(file => file.filename)).toEqual(names)
})

it('keeps Unicode basenames at the ZIP root and handles canonical equivalents and path separators', async () => {
  const names = ['../curso/Técnica.png', 'C:\\datos\\TE\u0301CNICA.PNG', 'datos／técnica (2).png', '日本語 🌍.png']
  const files = names.map((filename, index) => ({ filename, blob: new Blob([String(index)]) }))
  expect(await readArchive(files)).toEqual([
    ['Técnica.png', '0'], ['TÉCNICA (3).PNG', '1'], ['técnica (2).png', '2'], ['日本語 🌍.png', '3'],
  ])
})

it('keeps all 50 files in a full batch and starts fresh for every archive', async () => {
  const files = Array.from({ length: 50 }, (_, i) => ({ filename: 'Ficha.png', blob: new Blob([String(i)]) }))
  expect(await readArchive(files)).toEqual(files.map((_, i) => [i ? `Ficha (${i + 1}).png` : 'Ficha.png', String(i)]))
  expect(await readArchive(files.slice(0, 1))).toEqual([['Ficha.png', '0']])
  expect(await readArchive([])).toEqual([])
})
