import { api } from '@/lib/api'
import { getAuthScope } from '@/lib/authScope'
import type { Lead } from '@/types/contact'
import type { CustomFieldValue } from '@/types/custom-field'
import type { DocumentTemplate } from '@/types/document'
import { customDocumentSlug, documentMarkers, FIELD_MAP } from './fieldSyntax'

// Derive requirements from the full design. Older fields_used lists can omit
// markers in phrases and nested groups, or refer to fields that were removed.
function customFieldsIn(template: DocumentTemplate) {
  const fields = new Set<string>()
  function add(key: string) {
    const normalized = key.toLowerCase().replace(/\s+/g, '_').replace(/^\{\{|\}\}$/g, '')
    if (normalized && !Object.hasOwn(FIELD_MAP, normalized)) fields.add(customDocumentSlug(normalized))
  }
  function visit(node: unknown) {
    if (!node || typeof node !== 'object') return
    if (Array.isArray(node)) { node.forEach(visit); return }
    const item = node as Record<string, unknown>
    // Fabric omits an invisible object and its entire subtree. A hidden
    // placeholder must not trigger a contact read or block a visible copy.
    if (item.visible === false || item.opacity === 0) return
    const text = typeof item.text === 'string' ? item.text : item.content
    if (typeof text === 'string') {
      if (item.isDynamic && typeof item.fieldName === 'string') add(item.fieldName)
      else for (const match of text.matchAll(documentMarkers())) add(match[1])
    }
    for (const child of Object.values(item)) visit(child)
  }
  visit(template.canvas_json)
  return fields
}

// Only a failed attempt keeps a snapshot, in the open dialog, for an explicit
// retry. Contact IDs identify lookups, lead IDs identify individual copies.
export interface DocumentFieldIssue {
  scope: string
  templateId: string
  revision: number
  values: Map<string, CustomFieldValue[]>
  failures: Map<string, string>
}

function contactValues(value: unknown, contactId: string): value is CustomFieldValue[] {
  return Array.isArray(value) && value.every(entry =>
    entry?.contact_id === contactId && typeof entry.field_slug === 'string' && entry.field_slug.length > 0)
}

function lookupError(status?: number) {
  if (status === 401) return 'Vuelve a iniciar sesión para consultar los campos personalizados.'
  if (status === 403) return 'No tienes permiso para consultar estos campos personalizados.'
  if (status === 404) return 'El contacto ya no está disponible.'
  if (status === 429) return 'Hay demasiadas consultas. Vuelve a intentarlo en unos segundos.'
  return 'No se pudieron consultar los campos personalizados. Vuelve a intentarlo.'
}

export async function prepareDocumentRecipients(
  template: DocumentTemplate,
  leads: Lead[],
  signal: AbortSignal,
  retry?: DocumentFieldIssue | null,
): Promise<{ recipients: Lead[]; issue: DocumentFieldIssue | null }> {
  const required = customFieldsIn(template)
  if (!required.size) return { recipients: leads, issue: null }

  const scope = getAuthScope()
  const current = () => !signal.aborted && getAuthScope() === scope
  const reusable = retry?.scope === scope && retry.templateId === template.id && retry.revision === template.revision
  const values = new Map<string, CustomFieldValue[]>()
  const pending = new Set<string>()
  for (const { contact_id: id, custom_field_values: loaded } of leads) {
    if (!id || values.has(id)) continue
    const prior = reusable && retry.values.get(id)
    if (prior) values.set(id, prior)
    else if (contactValues(loaded, id)) {
      const available = new Set(loaded.map(field => field.field_slug!.toLowerCase()))
      if (Array.from(required).every(key => available.has(key))) values.set(id, loaded)
    }
    if (!values.has(id)) pending.add(id)
  }

  const errors = new Map<string, string>()
  const queue = Array.from(pending).filter(id => !values.has(id))
  async function loadContacts() {
    while (current()) {
      const id = queue.shift()
      if (!id) break
      try {
        const request = AbortSignal.any([signal, AbortSignal.timeout(20_000)])
        const result = await api<{ success?: boolean; values: unknown }>(
          `/api/contacts/${encodeURIComponent(id)}/custom-fields`, { signal: request })
        if (!current()) return
        const loaded = result.data?.values
        if (!result.success || result.data?.success === false) errors.set(id, lookupError(result.status))
        // The API returns values: [] for a successful read without stored data.
        else if (contactValues(loaded, id)) values.set(id, loaded)
        else errors.set(id, 'No se recibieron datos válidos de los campos personalizados.')
      } catch {
        errors.set(id, lookupError())
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(6, queue.length) }, loadContacts))
  if (!current()) throw new DOMException('Solicitud cancelada', 'AbortError')

  const failures = new Map<string, string>()
  const recipients: Lead[] = []
  for (const lead of leads) {
    const id = lead.contact_id
    const fields = id && values.get(id)
    if (fields) recipients.push({ ...lead, custom_field_values: fields })
    else failures.set(lead.id, id ? errors.get(id) || lookupError() : 'Falta vincular un contacto para consultar los campos personalizados.')
  }
  return {
    recipients,
    issue: failures.size ? { scope, templateId: template.id, revision: template.revision, values, failures } : null,
  }
}
