import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'

export interface Connection {
  id: string; name: string; status: string; allow_send: boolean; oauth_redirect_uri: string; oauth_client_id?: string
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

export function senderPayload(allowSend: boolean, epoch: string, senders: Sender[]) {
  if (!allowSend && !epoch) return { allow_send: false }
  const sender = senders.find(s => s.epoch_id === epoch)
  if (!sender) return null
  return allowSend
    ? { allow_send: true, sender_device_id: sender.id, sender_epoch_id: sender.epoch_id }
    : { allow_send: false, line_device_id: sender.id, line_epoch_id: sender.epoch_id }
}

export function validMCPRedirect(redirect: string) {
  return /^https:\/\/chatgpt\.com\/connector\/oauth\/[A-Za-z0-9_-]{1,256}$/.test(redirect.trim())
}

export function newClientPayload(name: string, redirect: string, allowSend: boolean, epoch: string, senders: Sender[]) {
  const uri = redirect.trim()
  const access = senderPayload(allowSend, epoch, senders)
  if (!access || !name.trim() || Array.from(name.trim()).length > 100 || !validMCPRedirect(uri)) return null
  return { name: name.trim(), oauth_redirect_uri: uri, ...access }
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
