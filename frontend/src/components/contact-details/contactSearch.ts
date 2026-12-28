import type { ContactListFilters } from './contactListFilters'

export const INVALID_CONTACT_LINK = 'Pega un enlace de Contactos de este Clarín con un único ID válido.'
export const CONTACT_LIST_CHANGED = 'La lista cambió. Vuelve a cargar los resultados antes de continuar.'
export const CONTACT_SEARCH_LABEL = 'Buscar por nombre, teléfono, @usuario, correo, DNI o ID'

const uuid = /^(?:[a-f0-9]{32}|[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12})$/i
export function contactIdFromText(value: string): string | null {
  if (!uuid.test(value)) return null
  const hex = value.replaceAll('-', '').toLowerCase()
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

/** A pasted link is only a local reference. Never navigate to it or forward its query. */
export function contactIdFromLink(value: string, origin: string): string | null {
  if (value.length > 4096 || !/^(?:https?:\/\/[^/?#@]+)?\/dashboard\/contacts\?/i.test(value) || /[\\\r\n\t]/.test(value)) return null
  try {
    const link = new URL(value, origin)
    const configured = process.env.NEXT_PUBLIC_APP_URL
    if (link.origin !== origin && (!configured || new URL(configured).origin !== link.origin)) return null
    if (link.pathname !== '/dashboard/contacts' || link.username || link.password) return null
    const keys = Array.from(link.searchParams.keys())
    if (keys.length !== new Set(keys).size) return null
    return contactIdFromText(link.searchParams.get('contact_id') || '')
  } catch {
    return null
  }
}

export interface ContactSearch {
  query: string
  error?: string
  exactId?: boolean
  absence?: 'missingName' | 'missingPhone'
}

export function parseContactSearch(value: string, origin: string): ContactSearch {
  const term = value.trim()
  if (!term) return { query: '' }
  if (/^(?:[a-z][a-z0-9+.-]*:\/\/|(?:https?|javascript|data|file|blob):|[\\/]|www\.)|[?&]contact_id=/i.test(term)) {
    const id = contactIdFromLink(term, origin)
    return id ? { query: id, exactId: true } : { query: '', error: INVALID_CONTACT_LINK }
  }
  const explicit = /^id:/i.test(term)
  const candidate = explicit ? term.slice(3).trim() : term
  const id = contactIdFromText(candidate)
  if (id) return { query: id, exactId: true }
  if (explicit) {
    const hex = candidate.replaceAll('-', '')
    const canonical = [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].filter(Boolean).join('-')
    if (!/^[a-f0-9]{8,31}$/i.test(hex) || candidate !== hex && canonical !== candidate) {
      return { query: '', error: 'Escribe el ID completo o al menos 8 caracteres del inicio, del 0 al 9 y de la A a la F.' }
    }
    return { query: 'id:' + hex.toLowerCase() }
  }
  const words = term.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replace(/\s+/g, ' ')
  if (words === 'sin nombre') return { query: '', absence: 'missingName' }
  if (words === 'sin telefono') return { query: '', absence: 'missingPhone' }
  if (Array.from(term).length > 256) return { query: '', error: 'Usa como máximo 256 caracteres en la búsqueda.' }
  return { query: term }
}

export function requiresIdentitySearch(filters: ContactListFilters, term: string) {
  return Boolean(term.trim() || filters.missingName || filters.missingPhone || filters.chatLineId || filters.customFields.length)
}

export function validateContactSnapshot(snapshot: unknown, expected?: string) {
  if (typeof snapshot !== 'string' || !snapshot) throw new Error('El servidor aún no admite esta búsqueda de contactos. Actualiza Clarín y vuelve a intentarlo.')
  if (expected && expected !== snapshot) throw new Error(CONTACT_LIST_CHANGED)
  return snapshot
}
