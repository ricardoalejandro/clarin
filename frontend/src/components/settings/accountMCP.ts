import { contactPermissions, contactPermissionsChanged, type ContactTool } from './mcpContactTools'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'

export interface DotCheck {
  state: 'active' | 'offline' | 'expired' | 'permission' | 'unavailable' | 'retired' | 'replaced' | 'incomplete' | 'error' | 'missing' | 'changed' | 'session_mismatch'
  checked_at: string
  expires_at?: string
  last_delivered_at?: string
}

type NoticePermissions = { notice_proactive?: boolean; notice_delegated?: boolean; notice_team?: boolean }
type Member = { phone: string; name: string; email?: string }

export interface Connection extends NoticePermissions {
  chatgpt_connected?: boolean
  contacts_only?: boolean
  contact_tools?: string[] | null
  contact_revision?: number
  contacts_connected?: boolean
  dot_connection_ref?: string
  events_check?: DotCheck
  id: string; name: string; status: string; allow_send: boolean; oauth_redirect_uri: string; oauth_client_id?: string
  send_only?: boolean
  file_download_mode?: 'restricted' | 'trusted'
  file_origins?: string[] | null
  sender_device_id?: string | null; sender_epoch_id?: string | null; sender_phone?: string
  line_device_id?: string | null; line_epoch_id?: string | null; line_phone?: string
  events_enabled?: boolean; events_authorized_phones?: string[] | null; events_authorized_phone?: string; events_revision?: number
  events_group_mentions?: boolean
  notice_members?: Member[] | null
  notice_revision?: number
  notice_members_revision?: number
  events_status?: 'disabled' | 'pending' | 'active' | 'error'; events_last_error?: string
}
export interface Sender { id: string; epoch_id: string; name: string; phone: string }
export interface Session {
  contact_tools?: string[] | null
  id: string; client_id?: string; client_name?: string; status: string; dot_subscription?: boolean
  first_seen_at?: string; last_seen_at: string; disconnected_at?: string | null; expires_at?: string | null
}
export interface Audit { id: string; event_type: string; tool_name?: string; client_name?: string; created_at: string }

export const stateLabels: Record<string, string> = {
  active: 'Activa', blocked: 'Bloqueada', revoked: 'Revocada', closed: 'Cerrada',
}

export function connectionSender(connection: Connection, senders: Sender[]) {
  const device = connection.line_device_id ?? connection.sender_device_id
  const epoch = connection.line_epoch_id ?? connection.sender_epoch_id
  return senders.find(s => s.id === device && s.epoch_id === epoch)
}

// 'none' exists only while the administrator is changing checkboxes. It can never be saved.
export type AccessProfile = 'read' | 'read_send' | 'send_only' | 'contacts' | 'none'
export type Access = { profile: AccessProfile; epoch: string }
export const profileLabels: Record<AccessProfile, string> = {
  none: 'Sin permisos seleccionados',
  read: 'Solo lectura',
  contacts: 'Solo Contactos de Clarín',
  read_send: 'Lectura y envío directo',
  send_only: 'Envío sin acceso al historial',
}

export function connectionAccess(connection: Connection): Access {
  if (connection.contacts_only) return { profile: 'contacts', epoch: '' }
  return {
    profile: connection.allow_send ? (connection.send_only ? 'send_only' : 'read_send') : 'read',
    epoch: connection.line_epoch_id ?? connection.sender_epoch_id ?? '',
  }
}

export function senderPayload(access: Access, senders: Sender[]) {
  const { profile, epoch } = access
  if (profile === 'none' || profile === 'contacts') return null
  if (profile === 'read' && !epoch) return { allow_send: false, send_only: false }
  const sender = senders.find(s => s.epoch_id === epoch)
  if (!sender) return null
  if (profile === 'read') return { allow_send: false, send_only: false, line_device_id: sender.id, line_epoch_id: sender.epoch_id }
  return { allow_send: true, send_only: profile === 'send_only', sender_device_id: sender.id, sender_epoch_id: sender.epoch_id }
}

export const MAX_DOT_PHONES = 20
export type EventSettingsDraft = NoticePermissions & {
  enabled: boolean; phones: string[]; pending?: string; groupMentions?: boolean
  names?: string[]; pendingName?: string; emails?: string[]; pendingEmail?: string; consent?: boolean
}

export function noticesEnabled(value: NoticePermissions) {
  return !!(value.notice_proactive || value.notice_delegated || value.notice_team)
}

export function noticeSummary(value: NoticePermissions) {
  return [value.notice_proactive && 'iniciativa de Dot', value.notice_delegated && 'encargos individuales',
    value.notice_team && 'avisos al equipo'].filter(Boolean).join(' · ')
}

export function noticePermissionsChanged(before: NoticePermissions, next: NoticePermissions) {
  return !!before.notice_proactive !== !!next.notice_proactive || !!before.notice_delegated !== !!next.notice_delegated ||
    !!before.notice_team !== !!next.notice_team
}

function noticePermissions(value: NoticePermissions) {
  return { notice_proactive: !!value.notice_proactive, notice_delegated: !!value.notice_delegated, notice_team: !!value.notice_team }
}

export function eventPhones(connection: Connection): string[] {
  // A plural list, including an explicit empty one, is authoritative.
  return connection.events_authorized_phones ?? (connection.events_authorized_phone ? [connection.events_authorized_phone] : [])
}

export function connectionEventSettings(connection?: Connection): EventSettingsDraft {
  const phones = connection ? eventPhones(connection) : []
  const draft = { enabled: connection?.events_enabled === true, phones, groupMentions: !!connection?.events_group_mentions }
  if (!connection || (!connection.notice_members?.length && !noticesEnabled(connection))) return draft
  const members = new Map(connection.notice_members?.map(member => [member.phone, member]))
  return {
    ...draft, ...noticePermissions(connection), consent: noticesEnabled(connection),
    names: phones.map(phone => members.get(phone)?.name ?? ''),
    emails: phones.map(phone => members.get(phone)?.email ?? ''),
  }
}

export function normalizedEventPhone(value: string) {
  const phone = value.trim().replace(/[\s()-]/g, '')
  return /^\+[1-9][0-9]{6,14}$/.test(phone) ? phone : null
}

// Include valid unsaved input on Continue/Save, even if the user did not click Add.
// Keep invalid rows so validation rejects the entire change instead of silently dropping them.
export function eventDraftPhones(settings: EventSettingsDraft) {
  const pending = settings.pending?.trim()
  // Strip blank separators, but never accept a paste consisting only of delimiters.
  const entries = pending ? pending.split(/[,;\t\r\n]+/).filter(row => row.trim()) : []
  if (pending && !entries.length) entries.push(pending)
  return [...settings.phones, ...entries].map(row => normalizedEventPhone(row) ?? row.trim())
}

export function eventPhoneProblem(settings: EventSettingsDraft, access: Access, senders: Sender[]) {
  if (!settings.enabled) return null
  if (access.profile === 'read' || access.profile === 'none') return 'Activa «Enviar mensajes» para que Dot pueda responder.'
  const sender = senders.find(s => s.epoch_id === access.epoch)
  if (!sender) return 'Selecciona una línea conectada y verificada para recibir mensajes.'
  const phones = eventDraftPhones(settings)
  if (!phones.length) return 'Añade al menos un número con + y código de país.'
  if (phones.length > MAX_DOT_PHONES) return `Se admiten hasta ${MAX_DOT_PHONES} números. Quita los que sobren antes de continuar.`
  const senderPhone = normalizedEventPhone(sender.phone.startsWith('+') ? sender.phone : '+' + sender.phone)
  const seen = new Set<string>()
  for (const [i, phone] of phones.entries()) {
    if (!normalizedEventPhone(phone)) return `Revisa el número ${i + 1}. Usa + y código de país, con 7 a 15 dígitos en total.`
    if (phone === senderPhone) return `El número ${i + 1} debe ser distinto de la línea del asistente.`
    if (seen.has(phone)) return `El número ${i + 1} ya está en la lista. Quita el duplicado.`
    seen.add(phone)
  }
  return null
}

export function eventDraftMembers(settings: EventSettingsDraft): Member[] {
  return eventDraftPhones(settings).map((phone, index) => {
    const pending = index === settings.phones.length
    const name = pending ? settings.pendingName : settings.names?.[index]
    const email = (pending ? settings.pendingEmail : settings.emails?.[index])?.trim()
    return { phone, name: (name ?? '').normalize('NFC').trim().replace(/\s+/g, ' '), ...(email ? { email } : {}) }
  })
}

function validMemberEmail(email: string) {
  if (new TextEncoder().encode(email).length > 254 || /[\p{Cc}\p{Cf}\s<>\[\],;:()"\\]/u.test(email)) return false
  return /^[^.@]+(?:\.[^.@]+)*@[^.@]+(?:\.[^.@]+)+$/.test(email)
}

export function noticeProblem(settings: EventSettingsDraft) {
  if (!settings.enabled) return null
  const members = eventDraftMembers(settings)
  if ((settings.pendingName?.trim() || settings.pendingEmail?.trim()) && members.length !== settings.phones.length + 1) {
    return 'Indica un solo número para ese nombre o correo. Para pegar varios números, deja ambos campos vacíos.'
  }
  const seen = new Set<string>()
  for (const [index, member] of members.entries()) {
    const { name, email } = member
    if (email && !name) return 'Escribe el nombre del integrante ' + (index + 1) + ' para asociar su correo.'
    if (email && !validMemberEmail(email)) {
      return 'Revisa el correo del integrante ' + (index + 1) + '. Usa una dirección como nombre@ejemplo.com.'
    }
    if (!name && !noticesEnabled(settings)) continue
    if (!name) return 'Para enviar avisos, escribe el nombre de cada integrante. Si pegaste varios números, pulsa Añadir número.'
    if (!/^\p{L}[\p{L}\p{M}\p{N} .'’\-]{0,59}$/u.test(name)) return `Revisa el nombre del integrante ${index + 1}. Debe comenzar por una letra y tener hasta 60 caracteres.`
    const key = name.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase()
    if (seen.has(key)) return 'Hay nombres repetidos. Añade un apellido para distinguir a cada integrante.'
    seen.add(key)
  }
  if (noticesEnabled(settings) && !settings.consent) return 'Confirma el consentimiento del equipo para los avisos seleccionados.'
  return null
}

export function eventSettingsProblem(settings: EventSettingsDraft, access: Access, senders: Sender[]) {
  return eventPhoneProblem(settings, access, senders) ?? noticeProblem(settings)
}

function memberSettings(settings: EventSettingsDraft) {
  const notice_members = settings.enabled
    ? eventDraftMembers(settings).filter(m => m.name).sort((a, b) => a.phone.localeCompare(b.phone)) : []
  return {
    notice_members, ...noticePermissions(settings.enabled ? settings : {}),
    ...(settings.enabled && noticesEnabled(settings) && settings.consent ? { notice_consent: true } : {}),
  }
}

export function eventSettingsPayload(settings: EventSettingsDraft, access: Access, senders: Sender[]) {
  if (eventSettingsProblem(settings, access, senders)) return null
  const notices = memberSettings(settings)
  return {
    events_enabled: settings.enabled,
    events_authorized_phones: settings.enabled ? eventDraftPhones(settings).sort() : [],
    ...(settings.enabled && settings.groupMentions ? { events_group_mentions: true } : {}),
    ...(notices.notice_members.length ? notices : {}),
  }
}

export function usesSharedDot(settings: EventSettingsDraft) {
  return settings.enabled && (noticesEnabled(settings) || !!settings.groupMentions || eventDraftPhones(settings).length > 1)
}

export function canConfigureContacts(profile: AccessProfile, events: EventSettingsDraft) {
  if (!events.enabled) return profile !== 'none'
  const phones = eventDraftPhones(events)
  return (profile === 'read_send' || profile === 'send_only') && !usesSharedDot(events) &&
    phones.length === 1 && !!normalizedEventPhone(phones[0])
}

// A draft grant must never follow a different Dot recipient, even when
// changing back to a private connection after briefly choosing a team.
export function contactRecipientChanged(before: EventSettingsDraft, after: EventSettingsDraft) {
  return before.enabled !== after.enabled || (after.enabled && (
    usesSharedDot(after) || eventDraftPhones(before)[0] !== eventDraftPhones(after)[0]
  ))
}

export function eventAccess(access: Access, settings: EventSettingsDraft): Access {
  return usesSharedDot(settings) && access.profile === 'read_send'
    ? { ...access, profile: 'send_only' } : access
}

export const eventStatusLabels = {
  disabled: 'Desactivado', pending: 'Por comprobar', active: 'Activo', error: 'Error',
}

export function connectionEventStatus(connection: Connection): keyof typeof eventStatusLabels {
  if (!connection.events_enabled) return 'disabled'
  if (connection.status !== 'active') return 'error'
  const state = connection.events_check?.state
  if (state) {
    if (state === 'active' || state === 'offline') return 'active'
    return state === 'error' ? 'error' : 'pending'
  }
  return connection.events_status === 'active' || connection.events_status === 'error' ? connection.events_status : 'pending'
}

const dotLabels: Record<DotCheck['state'], string> = {
  active: 'Activo', offline: 'Vinculado · WhatsApp desconectado', unavailable: 'Revisar línea',
  retired: 'Línea retirada', replaced: 'Línea revinculada', incomplete: 'Configuración incompleta',
  expired: 'Suscripción vencida', permission: 'Revisar permiso', missing: 'Sin suscripción',
  changed: 'Revisar cambios', error: 'Error', session_mismatch: 'Suscripción en otra sesión',
}

export function dotLineIssue(state?: DotCheck['state']) {
  switch (state) {
    case 'retired': return 'Dot sigue asociado a un equipo que se eliminó. Vincula el equipo correcto en Dispositivos antes de elegirlo en Editar.'
    case 'replaced': return 'Hay una nueva vinculación para el mismo titular. En Editar, selecciona en «Enviar desde» la línea que reconoces. Los permisos anteriores no se transfieren.'
    case 'incomplete': return 'Falta completar la configuración. En Editar, revisa la línea de envío y los números autorizados.'
    case 'unavailable': return 'La línea elegida ya no está disponible. Revisa el dispositivo y selecciona su línea en Editar.'
  }
}

export function dotLabel(connection: Connection, lineConnected?: boolean) {
  const status = connectionEventStatus(connection)
  if (status === 'disabled' || status === 'error') return eventStatusLabels[status]
  if (status === 'active' && lineConnected === false) return dotLabels.offline
  const state = connection.events_check?.state
  return (state && dotLabels[state]) || eventStatusLabels[status]
}

export function eventDeliveryErrorLabel(reason?: string) {
  if (reason === 'timeout') return 'ChatGPT no respondió a tiempo.'
  if (reason === 'challenge_failed') return 'No se pudo verificar la recepción en ChatGPT.'
  if (reason === 'tls_error' || reason === 'connection_refused' || reason === 'http_4xx' || reason === 'http_5xx') {
    return 'No se pudo entregar la notificación a ChatGPT.'
  }
  return 'La recepción no está disponible. Revisa la línea y la autorización de eventos en ChatGPT.'
}

export function validMCPRedirect(redirect: string) {
  return /^https:\/\/chatgpt\.com\/connector\/oauth\/[A-Za-z0-9_-]{1,256}$/.test(redirect.trim())
}

export type FilePolicyDraft = {
  mode: 'restricted' | 'trusted'
  source: 'inherit' | 'custom' | 'blocked'
  domains: string
}

export function connectionFilePolicy(connection?: Connection): FilePolicyDraft {
  const origins = connection?.file_origins
  return {
    mode: connection?.file_download_mode ?? 'restricted',
    source: origins == null ? 'inherit' : origins.length ? 'custom' : 'blocked',
    domains: origins?.join('\n') ?? '',
  }
}

export function filePolicyPayload(policy: FilePolicyDraft) {
  let origins: string[] | null = null
  if (policy.source === 'blocked') origins = []
  if (policy.source === 'custom') {
    const hosts = policy.domains.trim().split(/\r?\n/).map(line => line.trim()).filter(Boolean)
    if (!hosts.length) return null
    const parsed = new Set<string>()
    for (const entry of hosts) {
      const host = entry.toLowerCase().replace(/^https:\/\//, '').replace(/\/$/, '')
      const labels = host.split('.')
      if (host.length > 253 || labels.length < 2 || !/^[a-z][a-z0-9-]*$/i.test(labels[labels.length - 1]) ||
          labels.some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return null
      parsed.add('https://' + host)
    }
    if (parsed.size > 32) return null
    origins = [...parsed].sort()
  }
  return { file_download_mode: policy.mode, file_origins: origins }
}

export function newClientPayload(name: string, redirect: string, draft: Access, senders: Sender[], policy: FilePolicyDraft, events: EventSettingsDraft = connectionEventSettings(), contacts: ContactTool[] = []) {
  const uri = redirect.trim()
  if (!name.trim() || Array.from(name.trim()).length > 100 || !validMCPRedirect(uri)) return null
  const tools = canConfigureContacts(draft.profile, events) ? contactPermissions(contacts) : []
  if (draft.profile === 'contacts') {
    if (draft.epoch || !tools.length) return null
    return { name: name.trim(), oauth_redirect_uri: uri, contacts_only: true, contact_tools: tools }
  }
  const access = senderPayload(eventAccess(draft, events), senders)
  const files = filePolicyPayload(policy)
  const reception = eventSettingsPayload(events, draft, senders)
  if (!access || !files || !reception) return null
  return { name: name.trim(), oauth_redirect_uri: uri, ...access, ...files, ...reception, ...(tools.length ? { contact_tools: tools } : {}) }
}

export function editedClientPayload(original: Connection, draft: Access, senders: Sender[], policy: FilePolicyDraft, events: EventSettingsDraft = connectionEventSettings(original), contacts = contactPermissions(original.contact_tools ?? [])) {
  const access = eventAccess(draft, events)
  const before = connectionAccess(original)
  const tools = canConfigureContacts(access.profile, events) ? contactPermissions(contacts) : []
  const changesTools = contactPermissionsChanged(original.contact_tools ?? [], tools)
  // Never overwrite unknown permissions or save an edit without its original revision.
  if (changesTools && (original.contact_revision == null || (original.contact_tools ?? []).length !== contactPermissions(original.contact_tools ?? []).length)) return null
  const contactChange = changesTools ? { contact_tools: tools, contact_revision: original.contact_revision } : null
  if (original.contacts_only || access.profile === 'contacts') {
    if (!original.contacts_only || access.profile !== 'contacts' || access.epoch || !tools.length) return null
    return contactChange
  }
  let change = {}
  if (before.profile !== access.profile || before.epoch !== access.epoch) {
    const sender = senderPayload(access, senders)
    if (!sender) return null
    change = sender
  }
  const files = filePolicyPayload(policy)
  if (!files) return null
  const stored = filePolicyPayload(connectionFilePolicy(original))
  if (files.file_download_mode !== stored?.file_download_mode) change = { ...change, file_download_mode: files.file_download_mode }
  if (JSON.stringify(files.file_origins) !== JSON.stringify(stored?.file_origins)) change = { ...change, file_origins: files.file_origins }
  const beforeEvents = connectionEventSettings(original)
  const beforeNotices = memberSettings(beforeEvents)
  const notices = memberSettings(events)
  if (noticeProblem(events)) return null
  if (noticePermissionsChanged(beforeNotices, notices) || JSON.stringify(beforeNotices.notice_members) !== JSON.stringify(notices.notice_members)) {
    // Older clients omit this field. Only an explicit empty string clears a saved address.
    const savedEmails = new Set(beforeNotices.notice_members.filter(m => m.email).map(m => m.phone))
    const notice_members = notices.notice_members.map(m => !m.email && savedEmails.has(m.phone) ? { ...m, email: '' } : m)
    change = { ...change, ...notices, notice_members, notice_revision: original.notice_revision, notice_members_revision: original.notice_members_revision }
  }
  const listChanged = events.enabled && JSON.stringify(eventDraftPhones(beforeEvents).sort()) !== JSON.stringify(eventDraftPhones(events).sort())
  const mentionsChanged = events.enabled && !!beforeEvents.groupMentions !== !!events.groupMentions
  const eventsChanged = beforeEvents.enabled !== events.enabled || listChanged || mentionsChanged
  if (eventsChanged || (events.enabled && (before.profile !== access.profile || before.epoch !== access.epoch))) {
    const reception = eventSettingsPayload(events, access, senders)
    if (!reception) return null
    if (beforeEvents.enabled !== reception.events_enabled) change = { ...change, events_enabled: reception.events_enabled }
    if (listChanged) change = { ...change, events_authorized_phones: reception.events_authorized_phones }
    if (mentionsChanged) change = { ...change, events_group_mentions: !!events.groupMentions }
  }
  if (contactChange) change = { ...change, ...contactChange }
  if (!Object.keys(change).length) return null
  return original.events_revision == null ? change : { ...change, events_revision: original.events_revision }
}

export async function mcpRequest<T>(path: string, scope: string, signal: AbortSignal, method = 'GET', body?: object): Promise<T> {
  if (signal.aborted || isAuthIdentityChanging(scope) || getAuthScope() !== scope) throw new Error('La sesión ha cambiado.')
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-Requested-With'] = 'Clarin-MCP'
  if (body) headers['Content-Type'] = 'application/json'
  const response = await fetch(path, {
    method, headers, signal: AbortSignal.any([signal, AbortSignal.timeout(30_000)]), credentials: 'same-origin', cache: 'no-store',
    ...(body ? { body: JSON.stringify(body) } : {}),
  })
  if (signal.aborted || getAuthScope() !== scope) throw new Error('La sesión ha cambiado.')
  if (response.status === 401) throw new Error('Inicia sesión en Clarín para continuar.')
  if (response.status === 403 || response.status === 404) throw new Error('Este recurso no está disponible para tu sesión y cuenta.')
  const result = await response.json().catch(() => null)
  if ((response.status === 400 || response.status === 409) && typeof result?.error === 'string') throw new Error(result.error)
  if (!response.ok || !result?.success) throw new Error('No se pudo completar la solicitud. Actualiza el estado antes de reintentar.')
  return result as T
}

export type ConnectionGoal = 'chatgpt' | 'dot' | 'contacts'

export function accessProfile(read: boolean, send: boolean): AccessProfile {
  if (send) return read ? 'read_send' : 'send_only'
  return read ? 'read' : 'none'
}

export function connectionScopes(connection: Connection) {
  const profile = connectionAccess(connection).profile
  if (profile === 'contacts') return 'mcp:contacts'
  const scopes = profile === 'read' ? ['mcp:read'] : profile === 'read_send' ? ['mcp:read', 'mcp:send'] : ['mcp:send']
  if (profile !== 'read' && connection.events_enabled) {
    scopes.push('mcp:events')
    if (noticesEnabled(connection)) scopes.push('mcp:send:authorized_outbound')
  }
  if (canConfigureContacts(profile, connectionEventSettings(connection)) && connection.contact_tools?.length) scopes.push('mcp:contacts')
  return scopes.join(' ')
}
