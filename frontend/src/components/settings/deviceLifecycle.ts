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
