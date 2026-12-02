import { approvalID } from '@/lib/mcpApprovalPath'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'

export interface Connection {
  id: string; name: string; status: string; allow_write: boolean; oauth_redirect_uri: string; oauth_client_id?: string
}
export interface Session { id: string; client_name?: string; status: string; last_seen_at: string }
export interface Audit { id: string; event_type: string; tool_name?: string; client_name?: string; created_at: string }
export interface Approval {
  account_id: string; account_name: string; reply_unavailable?: boolean; sender_unavailable?: boolean
  id: string; chat_id: string; chat_name: string; kind: string; device_name: string; body: string
  state: string; expires_at: string; client_name: string
  reply_to?: { id: string; author: string; body: string; type: string }
}
export interface ApprovalResult { approval: Approval; csrf_token?: string }

export const stateLabels: Record<string, string> = {
  active: 'Activa', blocked: 'Bloqueada', revoked: 'Revocada', closed: 'Cerrada',
  pending: 'Pendiente', sending: 'En proceso de envío', sent: 'Enviado', cancelled: 'Cancelado',
  expired: 'Vencido', failed: 'Fallido', uncertain: 'Entrega sin confirmar',
}

export function canDecide(approval: Approval, csrf: string | undefined, now: number) {
  return approval.state === 'pending' && Boolean(csrf) && Date.parse(approval.expires_at) > now
}

export function canApprove(approval: Approval, csrf: string | undefined, now: number) {
  return canDecide(approval, csrf, now) && approvalID.test(approval.account_id) && approvalID.test(approval.chat_id)
    && (approval.kind === 'direct' || approval.kind === 'group') && Boolean(approval.body?.trim()) && !approval.reply_unavailable && !approval.sender_unavailable
}

export function newClientPayload(name: string, redirect: string, write: boolean) {
  const uri = redirect.trim()
  // Preserve the exact spelling of the callback that the operator registers.
  if (!name.trim() || Array.from(name.trim()).length > 100 || !/^https:\/\/chatgpt\.com\/connector\/oauth\/[A-Za-z0-9_-]{1,256}$/.test(uri)) return null
  return { name: name.trim(), oauth_redirect_uri: uri, allow_write: write }
}

export async function mcpRequest<T>(path: string, scope: string, signal: AbortSignal, method = 'GET', body?: object, csrf?: string): Promise<T> {
  if (signal.aborted || isAuthIdentityChanging(scope) || getAuthScope() !== scope) throw new Error('La sesión ha cambiado.')
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['X-Requested-With'] = 'Clarin-MCP'
  if (body) headers['Content-Type'] = 'application/json'
  if (csrf) headers['X-MCP-CSRF'] = csrf
  const response = await fetch(path, {
    method, headers, signal: AbortSignal.any([signal, AbortSignal.timeout(method === 'POST' && csrf ? 50_000 : 30_000)]), credentials: 'same-origin', cache: 'no-store',
    ...(body ? { body: JSON.stringify(body) } : {}),
  })
  if (signal.aborted || getAuthScope() !== scope) throw new Error('La sesión ha cambiado.')
  if (response.status === 401) throw new Error('Inicia sesión en Clarín para continuar.')
  if (response.status === 403 || response.status === 404) throw new Error('Este recurso no está disponible para tu sesión y cuenta.')
  const result = await response.json().catch(() => null)
  if (!response.ok || !result?.success) throw new Error('No se pudo completar la solicitud. Actualiza el estado antes de reintentar.')
  return result as T
}
