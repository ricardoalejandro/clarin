/**
 * Document Generation Engine — Fabric.js v6
 * Renders document templates with lead data substitution using Fabric StaticCanvas.
 * No html2canvas — exports via native Canvas 2D API.
 */

import type { Lead } from '@/types/contact'
import type { CustomFieldValue } from '@/types/custom-field'
import type { DocumentTemplate } from '@/types/document'
import { formatFieldValue, type FieldFormat } from '@/lib/dynamicFieldFormat'
import { documentPlainText } from '@/lib/documents/documentText'
import { customDocumentSlug, documentDate, documentMarkers, FIELD_MAP } from '@/lib/documents/fieldSyntax'
import { validateDocumentTemplate } from '@/lib/documents/documentValidation'
import { safeDocumentFilename } from '@/lib/documents/documentLibrary'
import { renderDocumentSnapshot } from '@/lib/fabric/export'

// ─── Types ────────────────────────────────────────────────────────────────────

/** Legacy V2 canvas element (kept for backward compat preview). */
export interface CanvasElement {
  id: string
  type: 'text' | 'rect' | 'circle' | 'image' | 'line'
  x: number; y: number; width: number; height: number
  rotation: number
  content?: string
  fontSize?: number; fontFamily?: string; fontWeight?: string; fontStyle?: string
  textAlign?: string; textDecoration?: string; lineHeight?: number
  letterSpacing?: number; verticalAlign?: string; color?: string
  fill?: string; stroke?: string; strokeWidth?: number
  opacity?: number; borderRadius?: number; src?: string
  isDynamic?: boolean; fieldName?: string
  visible?: boolean; locked?: boolean; name?: string
  shadow?: { offsetX: number; offsetY: number; blur: number; spread: number; color: string }
  groupId?: string
}

export interface RenderOptions {
  format: 'png' | 'pdf'
  signal?: AbortSignal
  scale?: number // multiplier for export resolution (default 4 = ~200 DPI)
}

export interface BulkProgress {
  current: number
  total: number
  leadName: string
}

// ─── Constants ────────────────────────────────────────────────────────────────

const MM_TO_PX = 2

// ─── Field Substitution Map ──────────────────────────────────────────────────

/**
 * Fields that represent native types (not string). Used by resolveFieldTyped so
 * the formatter can apply number/date presentations correctly.
 */
const FIELD_TYPES: Record<string, 'number' | 'date' | 'bool' | 'text'> = {
  edad: 'number',
  fecha_nacimiento: 'date',
  fecha_actual: 'date',
}

export type ResolvedField =
  | { type: 'number'; value: number }
  | { type: 'date'; value: Date }
  | { type: 'bool'; value: boolean }
  | { type: 'text'; value: string }
  | { type: 'empty'; value: '' }

/**
 * Resolve a field to its native typed value so the formatter can present it
 * according to the configured `FieldFormat`. Falls back to text when the type
 * can't be inferred.
 */
export function resolveFieldTyped(key: string, lead: Lead): ResolvedField {
  const normalized = key.toLowerCase().replace(/\s+/g, '_').replace(/^\{\{|\}\}$/g, '')

  // Native fields with explicit types
  const typeHint = FIELD_TYPES[normalized]
  if (typeHint === 'number' && lead.age != null) return { type: 'number', value: lead.age }
  if (typeHint === 'date') {
    if (normalized === 'fecha_actual') return { type: 'date', value: new Date() }
    if (normalized === 'fecha_nacimiento' && lead.birth_date) {
      const d = documentDate(lead.birth_date, true)
      if (!isNaN(d.getTime())) return { type: 'date', value: d }
    }
  }

  // Other mapped fields → text
  const resolver = Object.hasOwn(FIELD_MAP, normalized) ? FIELD_MAP[normalized] : undefined
  if (resolver) {
    const v = resolver(lead)
    return v === '' ? { type: 'empty', value: '' } : { type: 'text', value: v }
  }

  // Custom field lookup by slug
  const cfv = lead.custom_field_values
  if (cfv && Array.isArray(cfv)) {
    const slug = customDocumentSlug(normalized)
    const match = cfv.find((v: CustomFieldValue) => v.field_slug?.toLowerCase() === slug)
    if (match) {
      if (match.value_number != null) return { type: 'number', value: match.value_number }
      if (match.value_date != null) {
        const d = documentDate(match.value_date, match.field_type === 'date')
        if (!isNaN(d.getTime())) return { type: 'date', value: d }
      }
      if (match.value_bool != null) return { type: 'bool', value: match.value_bool }
      if (match.value_text != null) {
        const raw = match.value_text
        return { type: 'text', value: documentPlainText(raw) }
      }
      if (match.value_json != null && Array.isArray(match.value_json)) {
        return { type: 'text', value: match.value_json.join(', ') }
      }
    }
  }

  return { type: 'empty', value: '' }
}

function resolveField(key: string, lead: Lead): string {
  const normalized = key.toLowerCase().replace(/\s+/g, '_').replace(/^\{\{|\}\}$/g, '')
  const resolver = Object.hasOwn(FIELD_MAP, normalized) ? FIELD_MAP[normalized] : undefined
  if (resolver) return resolver(lead)

  // Fallback: look up custom field values by slug
  const cfv = lead.custom_field_values
  if (cfv && Array.isArray(cfv)) {
    const slug = customDocumentSlug(normalized)
    const match = cfv.find((v: CustomFieldValue) => v.field_slug?.toLowerCase() === slug)
    if (match) {
      if (match.value_text != null) {
        // If the stored text contains HTML tags (rich text variant), strip them for plain render.
        const raw = match.value_text
        return documentPlainText(raw)
      }
      if (match.value_number != null) return String(match.value_number)
      if (match.value_date != null) {
        try { return documentDate(match.value_date, match.field_type === 'date').toLocaleDateString('es-PE', { day: '2-digit', month: '2-digit', year: 'numeric' }) }
        catch { return match.value_date }
      }
      if (match.value_bool != null) return match.value_bool ? 'Sí' : 'No'
      if (match.value_json != null && Array.isArray(match.value_json)) return match.value_json.join(', ')
    }
  }

  return ''
}

// ─── Legacy V2 helpers (for preview and backwards compat) ─────────────────────

export function parseCanvasJson(template: DocumentTemplate): { elements: CanvasElement[], background: { color: string; imageUrl?: string } } {
  const cj = template.canvas_json as any
  if (cj?.version === 3) {
    // V3 Fabric format — extract elements from fabricJson.objects
    const fabricObjs = cj.fabricJson?.objects || []
    const elements: CanvasElement[] = fabricObjs
      .filter((o: any) => o.type === 'DynamicText')
      .map((o: any) => ({
        id: o.id || '',
        type: 'text' as const,
        x: o.left || 0, y: o.top || 0,
        width: o.width || 200, height: o.height || 50,
        rotation: o.angle || 0,
        content: o.text || '',
        isDynamic: o.isDynamic || false,
        fieldName: o.fieldName || '',
        name: o.elementName || '',
        visible: o.visible !== false,
      }))
    return {
      elements,
      background: cj.background || { color: '#ffffff' },
    }
  }
  // V2 legacy
  return {
    elements: cj?.elements || [],
    background: cj?.background || { color: '#ffffff' },
  }
}

export function substituteFields(elements: CanvasElement[], lead: Lead): CanvasElement[] {
  return elements.map(el => {
    if (el.type !== 'text') return el
    const copy = { ...el }
    if (copy.isDynamic && copy.fieldName) {
      copy.content = resolveField(copy.fieldName, lead)
      return copy
    }
    if (copy.content && copy.content.includes('{{')) {
      copy.content = copy.content.replace(documentMarkers(), (_, field: string) => {
        return resolveField(field, lead)
      })
    }
    return copy
  })
}

// ─── Fabric.js Rendering Engine ──────────────────────────────────────────────

/** Substitute only text slots in a cloned, validated design. Never feed data
 * values into HTML, image URLs, object types or other executable properties. */
export function substituteDocumentFields(template: DocumentTemplate, lead: Lead, inlineLayers?: Set<string>): Record<string, unknown> {
  const invalid = validateDocumentTemplate(template)
  if (invalid) throw new Error(invalid)
  const design = JSON.parse(JSON.stringify(template.canvas_json)) as Record<string, unknown>
  function visit(node: unknown) {
    if (!node || typeof node !== 'object') return
    if (Array.isArray(node)) { node.forEach(visit); return }
    const object = node as Record<string, any>
    const textKey = typeof object.text === 'string' ? 'text' : typeof object.content === 'string' ? 'content' : null
    if (textKey && object.isDynamic && typeof object.fieldName === 'string') {
      const fmt = object.fieldFormat as FieldFormat | undefined
      object[textKey] = fmt && fmt.type !== 'general' ? formatFieldValue(resolveFieldTyped(object.fieldName, lead).value, fmt) : resolveField(object.fieldName, lead)
      // Only legacy documents stored the green placeholder as the actual ink.
      if (design.version !== 3 && object.fill === '#059669') object.fill = '#000000'
    } else if (textKey) {
      object[textKey] = object[textKey].replace(documentMarkers(), (_: string, field: string) => {
        // Track layer identity only during preview. Never persist marker
        // metadata or substituted values back into the editable document.
        if (typeof object.objectId === 'string' && object.objectId.trim()) inlineLayers?.add(object.objectId)
        return resolveField(field, lead)
      })
    }
    for (const value of Object.values(object)) visit(value)
  }
  visit(design)
  return design
}
export async function renderDocument(template: DocumentTemplate, elements: CanvasElement[], background: { color: string; imageUrl?: string }, options: RenderOptions): Promise<Blob> {
  const invalid = validateDocumentTemplate(template); if (invalid) throw new Error(invalid)
  const canvasJson = template.canvas_json.version === 3 ? template.canvas_json : { ...template.canvas_json, elements, background }
  return renderDocumentSnapshot({ canvasJson, width: template.page_width * MM_TO_PX, height: template.page_height * MM_TO_PX }, { format: options.format, multiplier: options.scale ?? 4, signal: options.signal })
}
export async function generateForLead(template: DocumentTemplate, lead: Lead, options: RenderOptions): Promise<Blob> {
  return renderDocumentSnapshot({ canvasJson: substituteDocumentFields(template, lead), width: template.page_width * MM_TO_PX, height: template.page_height * MM_TO_PX }, { format: options.format, multiplier: options.scale ?? 4, signal: options.signal })
}

// ─── Bulk Document Generation ────────────────────────────────────────────────

export async function generateBulk(
  template: DocumentTemplate,
  leads: Lead[],
  options: RenderOptions,
  onProgress?: (progress: BulkProgress) => void
): Promise<{ blob: Blob; filename: string }[]> {
  const ext = options.format === 'png' ? 'png' : 'pdf'
  const results: { blob: Blob; filename: string }[] = []

  for (let i = 0; i < leads.length; i++) {
    const lead = leads[i]
    const leadName = `${lead.name || ''} ${lead.last_name || ''}`.trim() || lead.phone || lead.id
    const safeName = leadName.replace(/[^a-zA-Z0-9áéíóúñÁÉÍÓÚÑ\s_-]/g, '').replace(/\s+/g, '_')
    onProgress?.({ current: i + 1, total: leads.length, leadName })

    const blob = await generateForLead(template, lead, options)
    results.push({ blob, filename: `${safeName}_${safeDocumentFilename(template.name)}.${ext}` })
  }

  return results
}

export async function packageAsZip(files: { blob: Blob; filename: string }[]): Promise<Blob> {
  const JSZip = (await import('jszip')).default
  const zip = new JSZip()
  // Keep the archive flat. Normalize before splitting, as Unicode compatibility
  // characters can become path separators during extraction.
  const names = files.map(({ filename }) => {
    const basename = filename.normalize('NFKC').split(/[\\/]/).pop() || ''
    return basename.replace(/[:*?"<>|\u0000-\u001f]/g, '_').trim().replace(/[. ]+$/, '') || 'documento'
  })
  // JSZip replaces same-name entries. Reserve even later recipients' original
  // names before assigning suffixes, including on case-insensitive filesystems.
  const reserved = new Set(names.map(name => name.toUpperCase()))
  const nextSuffix = new Map<string, number>()
  for (const [index, name] of names.entries()) {
    const key = name.toUpperCase()
    let entry = name
    let suffix = nextSuffix.get(key)
    if (suffix !== undefined) {
      const dot = name.lastIndexOf('.')
      const stem = dot > 0 ? name.slice(0, dot) : name
      const extension = dot > 0 ? name.slice(dot) : ''
      do {
        entry = `${stem} (${suffix++})${extension}`
      } while (reserved.has(entry.toUpperCase()))
      reserved.add(entry.toUpperCase())
    }
    nextSuffix.set(key, suffix ?? 2)
    zip.file(entry, files[index].blob)
  }
  return zip.generateAsync({ type: 'blob', compression: 'DEFLATE' })
}

export async function mergePdfs(
  template: DocumentTemplate,
  leads: Lead[],
  options: Omit<RenderOptions, 'format'> & { format?: 'pdf' },
  onProgress?: (progress: BulkProgress) => void
): Promise<Blob> {
  const { jsPDF } = await import('jspdf')
  const docW = template.page_width
  const docH = template.page_height
  const orientation = docW > docH ? 'l' : 'p'
  const pdf = new jsPDF({ orientation, unit: 'mm', format: [docW, docH] })
  const multiplier = options.scale || 4

  for (let i = 0; i < leads.length; i++) {
    const lead = leads[i]
    const leadName = `${lead.name || ''} ${lead.last_name || ''}`.trim() || lead.phone || lead.id
    onProgress?.({ current: i + 1, total: leads.length, leadName })

    if (i > 0) pdf.addPage([docW, docH], orientation)

    const image = await generateForLead(template, lead, { format: 'png', scale: multiplier, signal: options.signal })
    pdf.addImage(new Uint8Array(await image.arrayBuffer()), 'PNG', 0, 0, docW, docH)
  }

  return pdf.output('blob')
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

export function downloadBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}
