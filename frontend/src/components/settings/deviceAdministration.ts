export const DEVICE_NAME_MAX_LENGTH = 255

export function deviceNameError(value: string) {
  const name = value.trim()
  if (!name) return 'El nombre del dispositivo es obligatorio'
  if (Array.from(name).length > DEVICE_NAME_MAX_LENGTH) return `El nombre admite hasta ${DEVICE_NAME_MAX_LENGTH} caracteres`
  return ''
}

export function cloudDeviceBadges(device: { api_sending_enabled?: boolean; api_billing_status?: string }) {
  const billing = device.api_billing_status || 'unknown'
  return {
    sending: { enabled: Boolean(device.api_sending_enabled), label: device.api_sending_enabled ? 'Envío activo' : 'Envío inactivo' },
    billing: {
      enabled: ['configured', 'active', 'paid'].includes(billing),
      label: ['configured', 'active', 'paid'].includes(billing) ? 'Facturación configurada' : billing === 'not_configured' ? 'Facturación no configurada' : 'Facturación no verificada',
    },
  }
}

export const CLOUD_DELETION_UNAVAILABLE = 'La baja de canales oficiales todavía no está disponible. El canal se conserva en Clarin y en Meta.'
export const LOCAL_DEVICE_DELETION_MESSAGE = 'Se retiró el dispositivo de Clarín y se liberó una plaza. Conservamos los contactos y chats. Clarín no puede confirmar el cierre en WhatsApp. Revisa «Dispositivos vinculados» en tu teléfono.'
export const DEVICE_DELETION_CONFIRMATION = '¿Eliminar este dispositivo de Clarin? Conservaremos sus contactos y chats. Si existe una sesión disponible, también intentaremos desvincular WhatsApp. Si la sesión local se perdió, retiraremos solo el registro de Clarin; deberás revisar Dispositivos vinculados en WhatsApp.'

export type PairingDevice = {
  status: string
  qr_code?: string | null
  jid?: string | null
  provider?: string
  deletion?: unknown
}

// A fresh channel has no saved WhatsApp session. Only a live code means
// that the user can scan. Never expose a leftover image on a terminal state.
export function deviceConnectionPhase(device: PairingDevice) {
  if (device.status === 'deleting' || device.deletion) return 'deleting'
  if (device.provider === 'whatsapp_cloud_api') return 'cloud'
  if (device.status === 'connected') return 'connected'
  if (device.status !== 'connecting') return 'disconnected'
  if (device.qr_code?.startsWith('data:image/png;base64,')) return 'scan'
  return device.jid ? 'reconnecting' : 'preparing'
}

export function deviceConnectionFailure(status: number) {
  if (status === 401 || status === 403) return 'Comprueba que tienes permiso para vincular dispositivos en esta cuenta.'
  if (status === 404 || status === 409) return 'El estado del dispositivo cambió. Revisa la lista antes de volver a conectarlo.'
  return 'No se pudo conectar con WhatsApp. Vuelve a intentarlo en unos instantes.'
}
