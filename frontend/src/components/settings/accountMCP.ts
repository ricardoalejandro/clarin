import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'

export interface Connection {
  id: string; name: string; status: string; allow_send: boolean; oauth_redirect_uri: string; oauth_client_id?: string
  send_only?: boolean
  file_download_mode?: 'restricted' | 'trusted'
  file_origins?: string[] | null
  sender_device_id?: string | null; sender_epoch_id?: string | null; sender_phone?: string
  line_device_id?: string | null; line_epoch_id?: string | null; line_phone?: string
}
export interface Sender { id: string; epoch_id: string; name: string; phone: string }
export interface Session { id: string; client_name?: string; status: string; last_seen_at: string }
export interface Audit { id: string; event_type: string; tool_name?: string; client_name?: string; created_at: string }

export const stateLabels: Record<string, string> = {
  active: 'Activa', blocked: 'Bloqueada', revoked: 'Revocada', closed: 'Cerrada',
}

export function connectionSender(connection: Connection, senders: Sender[]) {
  const device = connection.line_device_id ?? connection.sender_device_id
  const epoch = connection.line_epoch_id ?? connection.sender_epoch_id
  return senders.find(s => s.id === device && s.epoch_id === epoch)
}

export type AccessProfile = 'read' | 'read_send' | 'send_only'
export type Access = { profile: AccessProfile; epoch: string }
export const profileLabels: Record<AccessProfile, string> = {
  read: 'Solo lectura',
  read_send: 'Lectura y envío directo',
  send_only: 'Envío sin acceso al historial',
}

export function connectionAccess(connection: Connection): Access {
  return {
    profile: connection.allow_send ? (connection.send_only ? 'send_only' : 'read_send') : 'read',
    epoch: connection.line_epoch_id ?? connection.sender_epoch_id ?? '',
  }
}

export function senderPayload(access: Access, senders: Sender[]) {
  const { profile, epoch } = access
  if (profile === 'read' && !epoch) return { allow_send: false, send_only: false }
  const sender = senders.find(s => s.epoch_id === epoch)
  if (!sender) return null
  if (profile === 'read') return { allow_send: false, send_only: false, line_device_id: sender.id, line_epoch_id: sender.epoch_id }
  return { allow_send: true, send_only: profile === 'send_only', sender_device_id: sender.id, sender_epoch_id: sender.epoch_id }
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

export function newClientPayload(name: string, redirect: string, draft: Access, senders: Sender[], policy: FilePolicyDraft) {
  const uri = redirect.trim()
  const access = senderPayload(draft, senders)
  const files = filePolicyPayload(policy)
  if (!access || !files || !name.trim() || Array.from(name.trim()).length > 100 || !validMCPRedirect(uri)) return null
  return { name: name.trim(), oauth_redirect_uri: uri, ...access, ...files }
}

export function editedClientPayload(original: Connection, access: Access, senders: Sender[], policy: FilePolicyDraft) {
  const before = connectionAccess(original)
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
  return Object.keys(change).length ? change : null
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
