import type { Lead } from '@/types/contact'
import type { DocumentTemplate } from '@/types/document'
import { resolveFieldTyped, substituteDocumentFields } from '@/utils/documentGeneration'
import { MM_TO_PX } from '@/lib/fabric/constants'

// This fictitious record lives entirely in memory, never in a saved template.
const example: Lead = {
  id: 'preview', jid: '', contact_id: null, name: 'Alex', last_name: 'Rivera Modelo', short_name: null,
  phone: '000 000 000', email: 'ejemplo@example.test', company: 'Estudio de ejemplo', age: 30, dni: '00000000',
  birth_date: '1996-02-15T12:00:00', address: 'Avenida de Ejemplo 123', distrito: 'Centro',
  ocupacion: 'Diseño editorial', status: 'open', pipeline_id: 'Admisión', stage_id: null, stage_name: 'Inscripción',
  stage_color: null, stage_position: null, notes: 'Texto de ejemplo', tags: ['Taller'], structured_tags: null,
  kommo_id: null, is_archived: false, archived_at: null, is_blocked: false, blocked_at: null, block_reason: '',
  kommo_deleted_at: null, assigned_to: 'Coordinación', created_at: '', updated_at: '',
}

export type PreviewMode = 'example' | 'long' | 'markers'

export function previewDocument(template: DocumentTemplate, mode: PreviewMode) {
  const person = mode === 'long'
    ? { ...example, name: 'Alex Valentina', last_name: 'Rivera de la Cruz Montenegro' }
    : example
  const width = template.page_width * MM_TO_PX, height = template.page_height * MM_TO_PX
  const inlineLayers = new Set<string>()
  return {
    inlineLayers,
    snapshot: {
      canvasJson: mode === 'markers' ? template.canvas_json : substituteDocumentFields(template, person, inlineLayers),
      width, height,
    },
    multiplier: Math.min(8, 1800 / Math.max(width, height)),
    missing: mode === 'markers' ? [] : template.fields_used.filter(key => resolveFieldTyped(key, person).type === 'empty'),
  }
}
