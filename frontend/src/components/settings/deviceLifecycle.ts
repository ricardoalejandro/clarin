import type { Device, DeviceDeletionResult, DeviceDeletionStatus } from '@/types/chat'

export function isDeviceDeleting(device?: { status?: string | null; deletion?: DeviceDeletionStatus | null } | null) {
  return Boolean(device && (device.status === 'deleting' || device.deletion))
}

export const deletingCapabilities: Device['runtime_capabilities'] = {
  can_start_chat: false, can_check_whatsapp: false, can_send_sticker: false,
  can_send_animated_sticker: false, can_send_reaction: false, can_publish_status: false,
  can_publish_status_link: false, can_sync_own_status: false,
}

export function applyDeviceDeletionResult<T extends Device>(devices: T[], result: DeviceDeletionResult, fromRequestedDelete = false): T[] {
  const existing = devices.find(device => device.id === result.device_id)
  if (!existing) return devices
  if (existing.deletion && existing.deletion.operation_id !== result.operation_id) return devices
  if (result.deletion_status === 'completed') {
    if (!existing.deletion && !fromRequestedDelete) return devices
    return devices.filter(device => device.id !== result.device_id)
  }
  return devices.map(device => device.id !== result.device_id ? device : {
    ...device, status: 'deleting', qr_code: '', runtime_capabilities: deletingCapabilities,
    // A late pending echo carries less information than the reconciled GET.
    deletion: device.deletion?.state ? device.deletion : {
      operation_id: result.operation_id,
      phase: device.deletion?.phase || 'pending',
      attempts: device.deletion?.attempts || 0,
      next_retry_at: result.next_retry_at ?? device.deletion?.next_retry_at,
      error_code: result.error_code ?? device.deletion?.error_code,
    },
  })
}

export function canRetryDeletion(deletion?: DeviceDeletionStatus | null) {
  return Boolean(deletion?.operation_id && deletion.can_retry === true &&
    Number.isSafeInteger(deletion.attempts) && deletion.attempts > 0 &&
    (deletion.state === 'paused' || deletion.state === 'retrying'))
}

export function canConfirmUnlinked(device: Device, adminAccountId?: string) {
  const deletion = device.deletion
  return Boolean(adminAccountId && (!device.account_id || device.account_id === adminAccountId) &&
    device.provider === 'whatsapp_web' && device.status === 'deleting' &&
    deletion?.can_confirm_unlinked === true && deletion.operation_id &&
    deletion.phase === 'pending' && deletion.state === 'paused' && !deletion.next_retry_at &&
    Number.isSafeInteger(deletion.attempts) && deletion.attempts > 0)
}

export function isLocalDeletionResult(result: DeviceDeletionResult, id: string, operationId: string) {
  return result.device_id === id && result.operation_id === operationId &&
    result.deletion_status === 'completed' && result.cleanup_scope === 'local' &&
    [result.devices_total, result.devices_available, result.contacts_detached, result.chats_detached]
      .every(value => Number.isSafeInteger(value) && value >= 0) &&
    result.devices_available <= result.devices_total
}

function deletionReason(deletion: DeviceDeletionStatus) {
  if (deletion.phase === 'local_detached') return 'No se desvinculó WhatsApp. Revisa «Dispositivos vinculados» en tu teléfono. Solo queda retirar el registro de Clarín.'
  if (deletion.phase === 'remote_unlinked') return 'WhatsApp ya se desvinculó. Solo queda retirar el registro de Clarín.'
  if (deletion.state === 'working') return 'Clarín está comprobando si puede desvincular la sesión de WhatsApp.'
  switch (deletion.error_code) {
    case 'whatsapp_session_missing': return 'Falta la sesión local. Solo se podrá retirar el registro de Clarín. Revisa «Dispositivos vinculados» en tu teléfono.'
    case 'whatsapp_session_identity_conflict': return 'La sesión cambió o está en uso. Verifica el dispositivo en tu teléfono para evitar cerrar otra sesión.'
    case 'whatsapp_cleanup_timeout': return 'Se agotó el tiempo de espera para completar la eliminación.'
    case 'whatsapp_cleanup_connection': return 'Clarín no pudo conectarse con WhatsApp.'
    case 'whatsapp_cleanup_logout': return 'WhatsApp aún no confirmó el cierre de sesión. Revisa «Dispositivos vinculados» en tu teléfono.'
    case 'whatsapp_cleanup_storage': return 'Clarín no pudo guardar el avance de la eliminación.'
    case 'whatsapp_cleanup_unavailable': return 'La sesión de WhatsApp no está disponible en este momento.'
    default: return deletion.error_code || deletion.state === 'paused'
      ? 'No se pudo completar la eliminación. Revisa «Dispositivos vinculados» en tu teléfono.'
      : 'Clarín comprobará si puede desvincular la sesión de WhatsApp.'
  }
}

function deletionTime(time: number, now: number) {
  const date = new Date(time)
  return date.toLocaleString('es-PE', {
    ...(date.toDateString() === new Date(now).toDateString() ? {} : { day: 'numeric', month: 'short' }),
    hour: '2-digit', minute: '2-digit', hour12: false,
  })
}

export function deviceDeletionView(deletion?: DeviceDeletionStatus | null, now = Date.now()) {
  const requested = Date.parse(deletion?.requested_at ?? '')
  const retry = Date.parse(deletion?.next_retry_at ?? '')
  const paused = deletion?.state === 'paused'
  const waiting = deletion?.state === 'retrying' || (!deletion?.state && deletion?.error_code)
  const scheduled = waiting && retry > now
  const status = paused ? 'Eliminación en pausa'
    : scheduled ? 'Reintento programado'
    : deletion?.state === 'queued' || waiting ? 'Eliminación en espera'
    : 'Eliminando'
  const details = []
  if (Number.isFinite(requested)) details.push(`Desde ${deletionTime(requested, now)}`)
  if (deletion?.attempts) details.push(`${deletion.attempts} ${deletion.attempts === 1 ? 'intento' : 'intentos'}`)
  if (scheduled) details.push(`Próximo intento automático · ${deletionTime(retry, now)}`)
  return {
    status,
    reason: deletion ? deletionReason(deletion) : 'Clarín está verificando el estado de esta eliminación.',
    detail: details.join(' · '),
  }
}
