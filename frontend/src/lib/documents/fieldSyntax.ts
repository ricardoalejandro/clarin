import type { Lead } from '@/types/contact'

// Go reads contact calendar days as UTC midnight and serializes them with Z.
// Interpret that exact representation as a local day only for known date
// fields. Keep actual timestamps (including explicit offsets) as instants.
export function documentDate(value: string, calendarField: boolean): Date {
  const dayOnly = /^\d{4}-\d{2}-\d{2}$/.test(value) ||
    (calendarField && /^\d{4}-\d{2}-\d{2}T00:00:00Z$/.test(value))
  return new Date(dayOnly ? `${value.slice(0, 10)}T00:00:00` : value)
}

export const FIELD_MAP: Record<string, (lead: Lead) => string> = {
  nombre: (l) => l.name || '',
  apellido: (l) => l.last_name || '',
  nombre_completo: (l) => `${l.name || ''} ${l.last_name || ''}`.trim(),
  dni: (l) => l.dni || '',
  telefono: (l) => l.phone || '',
  email: (l) => l.email || '',
  empresa: (l) => l.company || '',
  direccion: (l) => l.address || '',
  distrito: (l) => l.distrito || '',
  ocupacion: (l) => l.ocupacion || '',
  edad: (l) => l.age != null ? String(l.age) : '',
  fecha_nacimiento: (l) => {
    if (!l.birth_date) return ''
    try { return documentDate(l.birth_date, true).toLocaleDateString('es-PE', { day: '2-digit', month: '2-digit', year: 'numeric' }) }
    catch { return l.birth_date }
  },
  etapa: (l) => l.stage_name || '',
  pipeline: (l) => l.pipeline_id || '',
  tags: (l) => l.tags?.join(', ') || '',
  notas: (l) => l.notes || '',
  fecha_actual: () => new Date().toLocaleDateString('es-PE', { day: '2-digit', month: '2-digit', year: 'numeric' }),
  asignado: (l) => l.assigned_to || '',
  estado: (l) => l.status || '',
}

// The server creates slugs with letters, numbers and underscores. Keep the
// original unqualified markers and explicitly qualify ambiguous custom keys.
export function documentMarkers() {
  return /\{\{((?:personalizado:)?[\w-]+)\}\}/g
}

export function customDocumentSlug(key: string) {
  return key.replace(/^personalizado:/, '')
}
