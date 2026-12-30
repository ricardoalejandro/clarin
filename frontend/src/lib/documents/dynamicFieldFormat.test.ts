import { describe, expect, it } from 'vitest'
import { DATE_PRESETS, formatFieldValue, resolveDatePreset, type FieldFormat } from '../dynamicFieldFormat'
import { previewDocument } from './designPreview'
import type { DocumentTemplate } from '@/types/document'

describe('formatos de fecha en plantillas', () => {
  const sample = new Date(2026, 3, 21, 14, 30, 5)

  it('al cambiar el tipo elige un patrón real que incluye o excluye la hora', () => {
    let stored: FieldFormat = { type: 'general' }
    for (const type of ['date', 'datetime', 'date'] as const) {
      const datePreset = resolveDatePreset(type, stored)
      const expected = type === 'date' ? '21 de abril de 2026' : '21/04/2026 14:30'
      expect(DATE_PRESETS).toContainEqual({ value: datePreset, label: expected })
      stored = { type, datePreset }
      expect(formatFieldValue(sample, stored)).toBe(expected)
    }
  })

  it.each([
    ['date', 'date_long_es', '21 de abril de 2026'],
    ['datetime', 'datetime_short', '21/04/2026 14:30'],
    // The previous picker reused the hidden key when switching types.
    ['date', 'datetime_short', '21 de abril de 2026'],
    ['datetime', 'date_long_es', '21/04/2026 14:30'],
  ] as const)('interpreta el formato heredado %s / %s sin modificar la plantilla', (type, datePreset, expected) => {
    const stored = Object.freeze({ type, datePreset, prefix: 'Emitido el ', suffix: '.' })
    expect(formatFieldValue(sample, stored)).toBe(`Emitido el ${expected}.`)
    expect(formatFieldValue(null, stored)).toBe('')
    expect(formatFieldValue('', stored)).toBe('')
    expect(formatFieldValue('pendiente', stored)).toBe('Emitido el pendiente.')
  })

  it.each(DATE_PRESETS)('conserva el formato ya elegido $label', ({ value, label }) => {
    for (const type of ['date', 'datetime'] as const) {
      expect(formatFieldValue(sample, { type, datePreset: value })).toBe(label)
    }
  })

  it('mantiene el día y hora locales y los formatos por defecto de archivos sin patrón', () => {
    const midnight = new Date(2028, 1, 29)
    expect(formatFieldValue(midnight, { type: 'date' })).toBe('29/02/2028')
    expect(formatFieldValue(midnight, { type: 'datetime' })).toBe('29/02/2028 00:00')
    expect(formatFieldValue(midnight, { type: 'date', datePreset: '' })).toBe('29/02/2028')
  })

  it('respeta patrones personalizados, escapado y literales que parecen claves antiguas', () => {
    const custom: FieldFormat = { type: 'datetime', datePreset: "'date_long_es' yyyy/MM/dd 'a las' HH:mm:ss" }
    expect(formatFieldValue(sample, custom)).toBe('date_long_es 2026/04/21 a las 14:30:05')
    expect(formatFieldValue(sample, { type: 'date', datePreset: "dddd d 'de' MMMM" })).toBe('martes 21 de abril')
  })

  it('identifica solo las frases sustituidas para revisar el ajuste sin alterar la plantilla', () => {
    const objects = [
      { type: 'Textbox', objectId: 'phrase', text: 'Para {{nombre}} · {{email}}' },
      { type: 'Textbox', objectId: 'static', text: 'Texto libre' },
    ]
    const template: DocumentTemplate = {
      id: 'sample', account_id: 'sample', revision: 1, name: 'Ficha', description: '',
      page_width: 210, page_height: 297, page_orientation: 'portrait', thumbnail_url: '',
      created_at: '', updated_at: '', fields_used: ['nombre', 'email'],
      canvas_json: { version: 3, fabricJson: { objects } },
    }
    expect([...previewDocument(template, 'long').inlineLayers]).toEqual(['phrase'])
    expect(previewDocument(template, 'markers').inlineLayers.size).toBe(0)
    expect(objects[0].text).toBe('Para {{nombre}} · {{email}}')
  })

  it('sustituye las fechas en la vista previa y conserva intactos los marcadores al volver al editor', () => {
    const objects = [
      { type: 'date', datePreset: 'date_long_es' },
      { type: 'datetime', datePreset: 'datetime_short' },
      { type: 'date', datePreset: 'yyyy-MM-dd' },
    ].map(fieldFormat => ({
      type: 'DynamicText', isDynamic: true, fieldName: 'fecha_nacimiento', text: '{{fecha_nacimiento}}', fieldFormat,
    }))
    const template: DocumentTemplate = {
      id: 'sample', account_id: 'sample', revision: 1, name: 'Ficha', description: '',
      page_width: 210, page_height: 297, page_orientation: 'portrait', thumbnail_url: '',
      created_at: '', updated_at: '', fields_used: ['fecha_nacimiento'],
      canvas_json: { version: 3, fabricJson: { objects } },
    }
    const original = structuredClone(template)
    const proof = previewDocument(template, 'example')
    expect(proof.snapshot.canvasJson).toMatchObject({
      fabricJson: { objects: [
        { text: '15 de febrero de 1996' }, { text: '15/02/1996 12:00' }, { text: '1996-02-15' },
      ] },
    })
    expect(proof.missing).toEqual([])
    expect(previewDocument(template, 'markers').snapshot.canvasJson).toEqual(original.canvas_json)
    expect(template).toEqual(original)
  })
})
