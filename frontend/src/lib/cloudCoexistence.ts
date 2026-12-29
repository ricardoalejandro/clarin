export type WhatsAppSync = {
  device_id: string
  lifecycle: 'connected' | 'offboarded' | 'paused' | 'reconnect'
  deadline: string
  kind: 'smb_app_state_sync' | 'history'
  state: 'idle' | 'pending' | 'requesting' | 'accepted' | 'receiving' | 'complete' | 'declined' | 'failed' | 'unknown' | 'expired'
  progress: number
  received: number
  skipped: number
  errors: number
  pending: number
  // Local to this open panel. The server owns the request state.
  unchangedSince?: number
}

export const isImportable = (item: WhatsAppSync, now = Date.now()) =>
  item.lifecycle === 'connected' && (item.state === 'idle' || item.state === 'failed') && Date.parse(item.deadline) > now

const awaitingBatch = (item: WhatsAppSync) => item.lifecycle === 'connected' && !item.pending &&
  (item.state === 'accepted' || item.state === 'receiving')

// Meta may omit empty phases entirely. A quiet interval pauses only the
// browser's polling. A late batch is still accepted by the server.
const quietInterval = 10 * 60_000
export function observeSync(previous: WhatsAppSync[], next: WhatsAppSync[], now = Date.now()) {
  return next.map(item => {
    if (!awaitingBatch(item)) return item
    const old = previous.find(row => row.device_id === item.device_id && row.kind === item.kind && row.deadline === item.deadline)
    const unchanged = old && awaitingBatch(old) && old.state === item.state && old.progress === item.progress &&
      old.received === item.received && old.skipped === item.skipped && old.errors === item.errors
    // The deadline limits initiation only. Use it as the latest possible
    // request time when opening an old session without a local observation.
    const first = !old && Date.parse(item.deadline) < now ? Date.parse(item.deadline) : now
    return { ...item, unchangedSince: unchanged ? old.unchangedSince ?? now : first }
  })
}

export const quietSync = (item: WhatsAppSync, now = Date.now()) =>
  awaitingBatch(item) && item.unchangedSince !== undefined && now - item.unchangedSince >= quietInterval

export const isImporting = (item: WhatsAppSync, now = Date.now()) =>
  item.lifecycle === 'connected' && (item.pending > 0 || item.state === 'pending' || item.state === 'requesting' ||
    (awaitingBatch(item) && !quietSync(item, now)))

export const waitForCompanion = (item: WhatsAppSync) => item.lifecycle === 'reconnect'

export function syncPollDelay(items: WhatsAppSync[], now = Date.now()) {
  if (!items.some(item => isImporting(item, now) || waitForCompanion(item))) return 0
  return items.some(item => item.lifecycle === 'connected' && (item.pending || item.state === 'pending' || item.state === 'requesting')) ? 4500 : 25000
}

export function syncLabel(item: WhatsAppSync, now = Date.now()) {
  if (waitForCompanion(item)) return 'Esperando a WhatsApp'
  if (item.lifecycle !== 'connected') return 'Sin conexión'
  if (item.errors) return 'Importación parcial'
  if (item.state === 'declined') return 'Sin permiso en el teléfono'
  if (item.pending > 0) return 'Procesando'
  if (quietSync(item, now)) return 'Sin novedades'
  if (item.state === 'idle' && !isImportable(item, now)) return 'Plazo vencido'
  return {
    pending: 'En cola', requesting: 'Solicitando', accepted: 'Esperando a Meta', receiving: 'Recibiendo',
    complete: 'Sincronizado', idle: 'Disponible', failed: 'Solicitud rechazada', expired: 'Plazo vencido',
    unknown: 'Envío sin confirmar',
  }[item.state]
}

const allowed = new Set(['https://www.facebook.com', 'https://web.facebook.com', 'https://business.facebook.com'])
const metaID = (value: unknown): value is string => typeof value === 'string' && /^\d{5,100}$/.test(value)

export type SignupResult =
  | { type: 'cancelled' | 'error' }
  | { type: 'success'; waba_id: string; phone_number_id?: string; business_id?: string }

export function readSignupEvent(origin: string, value: unknown): SignupResult | undefined {
  if (!allowed.has(origin)) return
  let raw = value
  if (typeof raw === 'string') {
    try { raw = JSON.parse(raw) } catch { return }
  }
  if (!raw || typeof raw !== 'object') return
  const { type, event, data } = raw as { type?: string; event?: string; data?: Record<string, unknown> }
  if (type !== 'WA_EMBEDDED_SIGNUP') return
  if (event === 'CANCEL') return { type: 'cancelled' }
  if (event === 'ERROR') return { type: 'error' }
  if (event !== 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING' && event !== 'FINISH') return
  if (!data || !metaID(data.waba_id) || (data.phone_number_id && !metaID(data.phone_number_id))) return { type: 'error' }
  return {
    type: 'success',
    waba_id: data.waba_id,
    phone_number_id: metaID(data.phone_number_id) ? data.phone_number_id : undefined,
    business_id: metaID(data.business_id) ? data.business_id : undefined,
  }
}

export function cloudTemplateVariables(text: string) {
  const matches = [...text.matchAll(/\{\{([1-9][0-9]?)\}\}/g)]
  const valid = matches.length <= 10 && !/[{}]/.test(text.replace(/\{\{([1-9][0-9]?)\}\}/g, '')) &&
    matches.every((match, index) => Number(match[1]) === index + 1)
  return { valid, names: matches.slice(0, 10).map(match => match[0]) }
}

export function previewTemplate(text: string, examples: string[]) {
  return text.replace(/\{\{([1-9][0-9]?)\}\}/g, (name, index) => examples[Number(index) - 1]?.trim() || name)
}
