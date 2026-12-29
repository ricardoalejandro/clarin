import { describe, expect, it } from 'vitest'
import type { DocumentTemplate } from '@/types/document'
import { DYNAMIC_FIELD_CATEGORIES, MM_TO_PX } from '@/lib/fabric/constants'
import { buildDocumentDesign, chooseDesign, DESIGN_PALETTES, DOCUMENT_DESIGNS, designIds, socialDesignSize, type DesignPalette } from './designs'
import { studioImageFormats } from './studioImage'
import { previewDocument } from './designPreview'
import { validateDocumentTemplate } from './documentValidation'

const record = { id: 'test', account_id: 'test', revision: 1, description: '', thumbnail_url: '', created_at: '', updated_at: '' }
const supported = new Set(DYNAMIC_FIELD_CATEGORIES.flatMap(section => section.fields.map(field => field.key)))

describe.each(designIds)('editable design %s', id => {
  const model = DOCUMENT_DESIGNS[id]
  it.each(Object.keys(DESIGN_PALETTES) as DesignPalette[])('creates a valid, self-contained V3 document in %s', palette => {
    const design = buildDocumentDesign({ id, palette })
    expect(validateDocumentTemplate({ ...design, name: model.name })).toBeNull()
    expect(design.page_orientation).toBe(design.page_width > design.page_height ? 'landscape' : 'portrait')
    expect(design.canvas_json.background.color).toBe(DESIGN_PALETTES[palette].paper)
    const fields = new Set<string>()
    for (const object of design.canvas_json.fabricJson.objects) {
      expect(object.left).toBeGreaterThanOrEqual(0)
      expect(object.top).toBeGreaterThanOrEqual(0)
      expect(object.elementName.trim()).not.toBe('')
      const width = object.type === 'Circle' ? 2 * object.radius
        : object.type === 'Polygon' ? Math.max(...object.points.map(p => p.x)) : object.width
      const height = object.type === 'Circle' ? 2 * object.radius
        : object.type === 'Polygon' ? Math.max(...object.points.map(p => p.y))
        : object.type === 'DynamicText' ? object.fontSize : object.height
      expect(object.left + width).toBeLessThanOrEqual(model.width * MM_TO_PX)
      expect(object.top + height).toBeLessThanOrEqual(model.height * MM_TO_PX)
      expect(Object.values(DESIGN_PALETTES[palette])).toContain(object.fill)
      if (object.type === 'DynamicText' && object.fieldName) {
        expect(object.text).toBe('{{' + object.fieldName + '}}')
        expect(object.isDynamic).toBe(true)
        expect(supported.has(object.fieldName)).toBe(true)
        fields.add(object.fieldName)
      }
    }
    const dimensions = socialDesignSize(id)
    if (dimensions) {
      expect(fields.size).toBe(0)
      expect(studioImageFormats[dimensions.format].frame).toEqual({ width: dimensions.width, height: dimensions.height })
    } else {
      expect(fields.has('nombre_completo')).toBe(true)
    }
    expect([...fields]).toEqual(design.fields_used)
    expect(JSON.stringify(design)).not.toMatch(/https?:|data:|blob:/)
  })

  it('substitutes only the preview and reports unresolved account fields', () => {
    const template: DocumentTemplate = { ...record, name: model.name, ...buildDocumentDesign(chooseDesign(id)) }
    const before = JSON.stringify(template)
    const proof = previewDocument(template, 'example')
    const long = previewDocument(template, 'long')
    if (socialDesignSize(id)) {
      expect(proof.snapshot.canvasJson).toEqual(template.canvas_json)
      expect(long.snapshot.canvasJson).toEqual(template.canvas_json)
      expect(JSON.stringify(proof.snapshot)).not.toMatch(/Rivera|Modelo/)
    } else {
      expect(JSON.stringify(proof.snapshot)).toContain('Alex Rivera Modelo')
      expect(JSON.stringify(long.snapshot)).toContain('Alex Valentina Rivera de la Cruz Montenegro')
    }
    expect(JSON.stringify(long.snapshot)).not.toContain('{{')
    expect(proof.missing).toEqual([])
    expect(Math.max(proof.snapshot.width, proof.snapshot.height) * proof.multiplier).toBeLessThanOrEqual(1800.001)
    expect(previewDocument(template, 'markers').snapshot.canvasJson).toEqual(template.canvas_json)
    expect(previewDocument({ ...template, fields_used: ['extra_de_la_cuenta'] }, 'example').missing).toEqual(['extra_de_la_cuenta'])
    expect(JSON.stringify(template)).toBe(before)
  })
})
