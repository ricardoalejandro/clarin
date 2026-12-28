import { contactIdFromRealtimeEvent } from '@/lib/contactProfileEvents'
import { whatsappUsername, type WhatsAppHandle } from '@/lib/whatsappUsername'

export type Selection = { ids: Set<string>; bulk: boolean }
type SelectionAction =
  | { type: 'toggle'; id: string }
  | { type: 'clear' }
  | { type: 'remove' | 'all'; ids: string[] }

export function updateSelection(state: Selection, action: SelectionAction): Selection {
  if (action.type === 'clear') return { ids: new Set(), bulk: false }
  if (action.type === 'all') return { ids: new Set(action.ids), bulk: action.ids.length > 0 }
  const ids = new Set(state.ids)
  if (action.type === 'toggle') {
    if (ids.has(action.id)) ids.delete(action.id)
    else ids.add(action.id)
  } else action.ids.forEach(id => ids.delete(id))
  return { ids, bulk: ids.size > 0 && state.bulk }
}

export type ReviewContact = WhatsAppHandle & {
  id: string
  name?: string | null
  custom_name?: string | null
  last_name?: string | null
  push_name?: string | null
  short_name?: string | null
  email?: string | null
  phone?: string | null
  has_extra_phone?: boolean
  is_group?: boolean
}
export function contactName(c: ReviewContact) {
  return c.custom_name?.trim() || [c.name?.trim(), c.last_name?.trim()].filter(Boolean).join(' ') || c.short_name?.trim() || c.push_name?.trim() || whatsappUsername(c) || c.email?.trim() || 'Sin nombre'
}
export function contactHint(c: ReviewContact) {
  const digits = c.phone?.replace(/\D/g, '')
  const phone = digits ? '…' + digits.slice(-4) : c.has_extra_phone ? 'Con teléfono adicional' : c.has_extra_phone === false ? 'Sin teléfono registrado' : 'Sin teléfono principal'
  return [phone, whatsappUsername(c)].filter(value => value && value !== contactName(c)).join(' · ')
}

type Counts = {
  leads: number; chats: number; tasks: number; interactions: number; events: number
  programs: number; campaign_recipients: number; custom_fields: number; tags: number
}
export type ReviewView = 'pending' | 'conflict' | 'low' | 'dismissed' | 'history' | 'all'
type ReviewKind = 'contacts' | 'chats'
export type Suggestion = {
  group_key: string
  confidence: 'high' | 'medium' | 'low' | 'conflict'
  kind: ReviewKind
  reason: string
  dismissed: boolean
  recommended_keep_id?: string
  contacts: { contact: ReviewContact; counts: Counts }[]
}
export type ReviewPage = {
  groups: Suggestion[]
  count: number
  total: number
  history: { id: string; created_at: string; actor: string; name: string; sources: number; kind: ReviewKind }[]
}
export type ReviewField = { field: string; label: string; final_value?: string | null; conflict: boolean; candidates?: string[]; source_id?: string }
export const editable = new Set(['custom_name', 'name', 'last_name', 'short_name', 'phone', 'email', 'company', 'notes', 'address', 'distrito', 'ocupacion', 'dni'])
export type ReviewTarget = { kind: ReviewKind; keep_id: string; merge_ids: string[] }
export type IdentityEvidence = {
  contact_ids: string[]
  kind: 'whatsapp_pair_current' | 'historical' | 'direct' | 'manual' | 'conflict'
  confidence: 'high' | 'medium' | 'low' | 'conflict' | 'none'
  verified_lines?: string[]
  reason?: string
}
export type Conversation = {
  root_id?: string; line: string; destination: string; sources: number; messages: number; visible: number
  conflict?: string; verified: boolean; ambiguous?: number; origins?: { contact_id: string; chat_id: string }[]
}
export type Preview = {
  keep_id: string
  merge_ids: string[]
  token: string
  expires_at?: string
  conflict?: string
  warnings: string[]
  contacts: ReviewContact[]
  counts: Counts
  fields: ReviewField[]
  leads: { id: string; contact_id: string; name?: string; pipeline_name?: string; stage_name?: string; is_archived?: boolean }[]
  phones: string[]
  whatsapp_phones?: string[]
  tags: { id: string; name: string; color: string }[]
  google_ids: string[]
  events: { event_id: string; name: string; stages: { id: string; name: string }[] }[]
  conversations: Conversation[]
  identity_evidence?: IdentityEvidence[]
  chats_visible?: boolean
}

export function reviewTarget(ids: string[], kind: ReviewKind = 'contacts', keep?: string): ReviewTarget | null {
  const unique = Array.from(new Set(ids))
  if (kind === 'chats' ? unique.length !== 1 : unique.length < 2) return null
  const keep_id = keep && unique.includes(keep) ? keep : unique[0]
  return { kind, keep_id, merge_ids: unique.filter(id => id !== keep_id) }
}

function sameMembers(expected: string[], actual: string[]) {
  const ids = new Set(actual)
  return ids.size === actual.length && expected.length === actual.length && expected.every(id => ids.has(id))
}

// Missing provenance on older servers is allowed. Inconsistent provenance must never be attributed to another member.
function validOrigins(preview: Preview, target: ReviewTarget) {
  const members = new Set(preview.contacts.map(c => c.id))
  const chats = new Set<string>()
  if (preview.conversations && !Array.isArray(preview.conversations)) return false
  for (const conversation of preview.conversations ?? []) {
    if (!conversation) return false
    const origins = conversation.origins
    if (origins == null) continue
    if (!Array.isArray(origins) || !origins.length || (conversation.root_id && !origins.some(o => o?.chat_id === conversation.root_id))) return false
    for (const origin of origins) {
      if (!origin?.chat_id || chats.has(origin.chat_id) || !members.has(origin.contact_id)) return false
      chats.add(origin.chat_id)
    }
  }
  if (preview.identity_evidence && !Array.isArray(preview.identity_evidence)) return false
  return (preview.identity_evidence ?? []).every(pair => Array.isArray(pair?.contact_ids)
    && (pair.contact_ids.length === 1 || (target.kind === 'contacts' && pair.contact_ids.length === 2))
    && new Set(pair.contact_ids).size === pair.contact_ids.length
    && pair.contact_ids.every(id => members.has(id)))
}

export function readPreview(target: ReviewTarget, preview?: Preview): Preview | null {
  if (!preview || preview.keep_id !== target.keep_id || (!preview.token && !preview.conflict)
    || !sameMembers(target.merge_ids, preview.merge_ids ?? [])
    || !Array.isArray(preview.contacts) || preview.contacts.some(c => !c?.id || c.is_group)
    || !sameMembers([target.keep_id, ...target.merge_ids], preview.contacts.map(c => c.id))
    || !validOrigins(preview, target)) return null
  return {
    ...preview, merge_ids: target.merge_ids, warnings: preview.warnings ?? [], fields: preview.fields ?? [],
    leads: preview.leads ?? [], phones: preview.phones ?? [], tags: preview.tags ?? [],
    google_ids: preview.google_ids ?? [], events: preview.events ?? [],
    conversations: preview.chats_visible === false ? [] : preview.conversations ?? [],
  }
}

export type ReviewDraft = {
  edits: Record<string, string>
  tag_ids: string[]
  event_stages: Record<string, string>
  google_id?: string
}
export function initialDraft(preview: Preview): ReviewDraft {
  return {
    edits: {}, tag_ids: preview.tags.map(tag => tag.id), event_stages: {},
    google_id: preview.google_ids.length === 1 ? preview.google_ids[0] : undefined,
  }
}

export function missingChoice(preview: Preview, draft: ReviewDraft) {
  if (preview.conflict) return preview.conflict
  if (preview.google_ids.length && !preview.google_ids.includes(draft.google_id || '')) return 'Elige qué vínculo con Google conservar.'
  if (preview.events.some(e => !e.stages.some(s => s.id === draft.event_stages[e.event_id]))) return 'Elige la etapa que se conservará en cada evento.'
  if ('phone' in draft.edits && !preview.phones.includes(draft.edits.phone)) return 'Elige un teléfono de las fichas revisadas.'
  return ''
}

export function confirmation(target: ReviewTarget, preview: Preview, draft: ReviewDraft) {
  if (!readPreview(target, preview) || !preview.token || preview.conflict) return null
  const request = { ...target, token: preview.token }
  if (target.kind === 'chats') return request
  if (missingChoice(preview, draft)) return null
  const edits = Object.fromEntries(Object.entries(draft.edits).filter(([field, value]) =>
    editable.has(field) && preview.fields.some(f => f.field === field && value !== (f.final_value ?? ''))))
  return { ...request, ...draft, edits }
}

type Change = { action?: string; contact_id?: string; id?: string; merge_ids?: string[] }
export function contactChange(raw: unknown) {
  const message = raw as { event?: string; data?: Change } & Change
  if (message?.event !== 'contact_update') return null
  const change = message.data ?? message
  const removed = change.action === 'merged' && Array.isArray(change.merge_ids) ? change.merge_ids : []
  return { action: change.action, contactId: contactIdFromRealtimeEvent(raw) ?? change.id, removed }
}
export function reviewChanged(raw: unknown) {
  const action = contactChange(raw)?.action
  return action === 'review_changed' || action === 'merged'
}
export function invalidatesPreview(raw: unknown, target: ReviewTarget) {
  const contact = contactChange(raw)
  const members = new Set([target.keep_id, ...target.merge_ids])
  if (contact) return contact.action === 'review_changed' || Boolean(contact.contactId && members.has(contact.contactId)) || contact.removed.some(id => members.has(id))
  const msg = raw as { event?: string; data?: { contact_id?: string } }
  if (!['whatsapp_identity_updated', 'whatsapp_crm_identity_updated', 'chat_identity_reconciled', 'chat_continuity_reconciled', 'device_deletion'].includes(msg?.event || '')) return false
  return !msg.data?.contact_id || members.has(msg.data.contact_id)
}
