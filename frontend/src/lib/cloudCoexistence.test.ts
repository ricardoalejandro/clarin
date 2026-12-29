import { describe, expect, it } from 'vitest'
import type { Message } from '@/types/chat'
import {
  cloudTemplateVariables, isImportable, isImporting, observeSync, previewTemplate, quietSync, readSignupEvent,
  syncLabel, syncPollDelay, type WhatsAppSync,
} from './cloudCoexistence'
import {
  CloudPageCorrections, cloudCorrection, cloudPageSize, correctCloudTimeline, directCloudChat, mergeCloudTimeline, olderCloudOffset, reloadCloudHistory,
} from './cloudTimeline'

const signup = { type: 'WA_EMBEDDED_SIGNUP', event: 'FINISH_WHATSAPP_BUSINESS_APP_ONBOARDING', data: { waba_id: '1000080' } }
const facebook = 'https://www.facebook.com'

describe('Alta de Coexistencia', () => {
  it('admite solo los orígenes de Meta y sesiones completas', () => {
    for (const origin of ['https://www.facebook.com.example.org', 'null', 'http://www.facebook.com', 'https://example.org']) {
      expect(readSignupEvent(origin, signup)).toBeUndefined()
    }
    expect(readSignupEvent(facebook, '{')).toBeUndefined()
    expect(readSignupEvent(facebook, null)).toBeUndefined()
    expect(readSignupEvent(facebook, { ...signup, type: 'other' })).toBeUndefined()
    expect(readSignupEvent(facebook, { ...signup, data: { waba_id: 77 } })).toEqual({ type: 'error' })
    expect(readSignupEvent(facebook, { ...signup, event: 'CANCEL' })).toEqual({ type: 'cancelled' })
  })
  it('permite el evento con o sin id de línea y filtra campos externos', () => {
    expect(readSignupEvent(facebook, JSON.stringify(signup))).toMatchObject({ type: 'success', waba_id: '1000080' })
    const result = readSignupEvent(facebook, { ...signup, event: 'FINISH', data: { waba_id: '1000080', phone_number_id: '1000090', unknown: 'text' } })
    expect(result).toEqual({ type: 'success', phone_number_id: '1000090', waba_id: '1000080' })
  })
})

describe('Solicitudes de sincronización', () => {
  const now = Date.parse('2027-01-01T12:00:00Z')
  const item: WhatsAppSync = { kind: 'history', lifecycle: 'connected', state: 'idle', deadline: new Date(now + 1).toISOString(), device_id: 'line', received: 0, skipped: 0, errors: 0, progress: 0, pending: 0 }
  it('respeta el plazo exacto y no repite solicitudes de resultado incierto', () => {
    expect(isImportable(item, now)).toBe(true)
    expect(isImportable(item, now + 1)).toBe(false)
    expect(syncLabel(item, now + 1)).toBe('Plazo vencido')
    expect(isImportable({ ...item, state: 'failed' }, now)).toBe(true)
    for (const state of ['accepted', 'pending', 'requesting', 'complete', 'unknown', 'declined'] as const) {
      expect(isImportable({ ...item, state }, now)).toBe(false)
    }
    expect(isImportable({ ...item, lifecycle: 'paused' }, now)).toBe(false)
    const waiting = { ...item, lifecycle: 'reconnect' as const }
    expect(isImportable(waiting, now)).toBe(false)
    expect(isImporting(waiting)).toBe(false)
    expect(syncLabel(waiting, now)).toBe('Esperando a WhatsApp')
  })
  it('prioriza lotes pendientes y errores aun con un 100% informado', () => {
    const pending = { ...item, progress: 100, pending: 5 }
    expect(isImporting(pending)).toBe(true)
    expect(syncLabel(pending)).toBe('Procesando')
    expect(syncLabel({ ...pending, errors: 1 })).toBe('Importación parcial')
    expect(isImporting({ ...pending, lifecycle: 'offboarded' })).toBe(false)
  })

  it.each(['accepted', 'receiving'] as const)('pausa únicamente la consulta tras diez minutos sin novedades en %s', state => {
    const waiting = { ...item, state, deadline: new Date(now + 3600_000).toISOString() }
    const start = observeSync([], [waiting], now)
    const limit = now + 600_000
    const still = observeSync(start, [waiting], limit - 1)
    expect(syncPollDelay(still, limit - 1)).toBe(25000)
    expect(syncPollDelay(still, limit)).toBe(0)
    expect(syncLabel(still[0], limit)).toBe('Sin novedades')
    expect(isImportable(still[0], limit)).toBe(false)
    expect(still[0].state).toBe(state)
    const manual = observeSync(still, [waiting], limit + 5000)
    expect(quietSync(manual[0], limit + 5000)).toBe(true)
    const late = observeSync(manual, [{ ...waiting, received: 1 }], limit + 6000)
    expect(syncPollDelay(late, limit + 6000)).toBe(25000)
    expect(syncPollDelay([...manual, { ...waiting, pending: 1 }], limit + 7000)).toBe(4500)
    expect(syncPollDelay([...manual, { ...item, lifecycle: 'reconnect' }], limit + 7000)).toBe(25000)
  })

  it('distingue líneas y tipos de solicitud, sin declarar concluidos los históricos antiguos', () => {
    const old = { ...item, state: 'accepted' as const, deadline: new Date(now - 900_000).toISOString() }
    const previous = observeSync([], [old], now)
    expect(syncLabel(previous[0], now)).toBe('Sin novedades')
    const current = observeSync(previous, [
      { ...old, state: 'receiving', progress: 10 },
      { ...old, device_id: 'otra' },
      { ...old, kind: 'smb_app_state_sync' },
      { ...old, deadline: item.deadline },
    ], now)
    expect(current.map(row => syncLabel(row, now))).toEqual(['Recibiendo', 'Sin novedades', 'Sin novedades', 'Esperando a Meta'])
    const done = observeSync(current, [{ ...old, state: 'complete' }], now + 1000)
    expect(syncLabel(done[0], now + 1000)).toBe('Sincronizado')
    expect(syncPollDelay(done, now + 1000)).toBe(0)
  })
})

describe('Plantillas e historial de Chat API', () => {
  it.each(['{{0}}', '{{2}}', '{{1}} {{1}}', '{1}', '{{1}} {{3}}', '{{name}}', '{}'])('rechaza %s', input => {
    expect(cloudTemplateVariables(input).valid).toBe(false)
  })
  it('sustituye ejemplos completos sin evaluarlos como variables adicionales', () => {
    const body = 'Hola {{1}}, cita {{2}}'
    expect(cloudTemplateVariables(body)).toEqual({ valid: true, names: ['{{1}}', '{{2}}'] })
    expect(previewTemplate(body, ['{{2}}', 'mañana'])).toBe('Hola {{2}}, cita mañana')
  })
  it('une páginas sin duplicar mensajes ni reasignarlos a un chat distinto', () => {
    const row = (n: number, chat = 'chat'): Message => ({
      id: 'db-' + n, message_id: 'wa-' + n, is_from_me: false, is_read: true, chat_id: chat, status: 'received', timestamp: new Date(1000 * n).toISOString(),
    })
    const result = mergeCloudTimeline([row(2), { ...row(3), is_revoked: true }], [row(3), row(1), row(4, 'otro')], 'chat', true)
    expect(result.map(m => m.id)).toEqual(['db-1', 'db-2', 'db-3'])
    expect(result[2].is_revoked).toBe(true)
    expect(mergeCloudTimeline(result, [row(3)], 'chat')[2].is_revoked).toBe(true)
  })
})

function entry(index: number, changes?: Partial<Message>): Message {
  return {
    id: 'row-' + index, chat_id: 'active', message_id: 'cloud-' + index,
    timestamp: new Date(index * 1000).toISOString(), body: 'Texto ' + index,
    status: 'received', is_read: false, is_from_me: false, ...changes,
  }
}

describe('Historial de Chat API', () => {
  it('revisa adjuntos antiguos e inserciones de importación sin cargar más páginas por cada aviso', async () => {
    const previous = Array.from({ length: 240 }, (_, i) => entry(i + 1))
    previous[0] = entry(1, { message_type: 'media_placeholder' })
    const photo = entry(1, { message_type: 'image', media_url: '/imagen' })
    const extra = entry(9.5, { body: 'Llegó después' })
    const history = [entry(0), photo, ...previous.slice(1, 9), extra, ...previous.slice(9)]
    const calls: number[][] = []
    const result = await reloadCloudHistory(previous, async (limit, offset) => {
      calls.push([limit, offset])
      return history.slice(Math.max(0, history.length - offset - limit), history.length - offset)
    }, 'import')
    const merged = mergeCloudTimeline([...previous, entry(241)], result!.messages, 'active')
    expect(calls).toEqual([[200, 0], [80, 200]])
    expect(result?.more).toBe(true)
    expect(merged).toEqual([...history.slice(1), entry(241)])
    expect(merged[0]).toEqual(photo)
    expect(merged[9]).toEqual(extra)
    expect(await reloadCloudHistory(previous, async () => undefined, 'import')).toBeUndefined()
  })

  it('una importación corta sí llena la primera página y una masiva conserva las filas visibles', async () => {
    const first = await reloadCloudHistory([entry(1)], async () => [entry(0), entry(1)], 'import')
    expect(first).toEqual({ messages: [entry(0), entry(1)], more: false })
    const history = Array.from({ length: 1000 }, (_, i) => entry(i + 1))
    const older = [entry(0)]
    const result = await reloadCloudHistory(older, async (limit, offset) =>
      history.slice(history.length - offset - limit, history.length - offset), 'import')
    expect(result?.more).toBe(true)
    expect(result!.messages.length).toBeLessThan(300)
    const merged = mergeCloudTimeline(older, result!.messages, 'active')
    expect(merged[0]).toEqual(entry(0))
    expect(olderCloudOffset(merged, result?.boundary)).toEqual(result!.messages.length)
    expect(olderCloudOffset([...merged, entry(1001)], result?.boundary)).toEqual(result!.messages.length + 1)
    expect(olderCloudOffset(merged)).toEqual(merged.length)
  })

  it('al reconectar recupera hasta la primera fila visible y preserva los mensajes que llegan durante la lectura', async () => {
    const previous = Array.from({ length: 240 }, (_, i) => entry(i))
    const history = [entry(0, { is_revoked: true, body: undefined }), ...previous.slice(1), entry(240)]
    const calls: number[][] = []
    const result = await reloadCloudHistory(previous, async (limit, offset) => {
      calls.push([limit, offset])
      return history.slice(Math.max(0, history.length - offset - limit), history.length - offset)
    })
    expect(calls).toEqual([[200, 0], [80, 200]])
    expect(result?.more).toBe(false)
    const merged = mergeCloudTimeline([...previous, entry(241)], result!.messages, 'active', false, previous)
    expect(merged).toEqual([...history, entry(241)])
    expect(await reloadCloudHistory(previous, async () => undefined)).toBeUndefined()
  })

  it('exige que el perfil, la cuenta, la línea y el proveedor coincidan al seguir un enlace', () => {
    const chat = { id: 'active', jid: 'hidden@bsuid', name: 'Perfil', device_id: 'line', account_id: 'account',
      unread_count: 1, last_message: '', last_message_at: '', cloud_address_retired_at: new Date().toISOString() }
    const device = { id: chat.device_id, provider: 'whatsapp_cloud_api', account_id: chat.account_id }
    const result = { success: true, chat, device }
    expect(directCloudChat(result, 'account', 'active', 'line')).toBe(chat)
    for (const [account, id, channel] of [['another', 'active', 'line'], ['account', 'another', 'line'], ['account', 'active', 'other']]) {
      expect(directCloudChat(result, account, id, channel)).toBeUndefined()
    }
    for (const change of [
      { success: false }, { device: undefined }, { device: { ...device, provider: 'whatsapp_web' } },
      { device: { ...device, id: 'another' } }, { device: { ...device, account_id: 'another' } },
      { chat: { ...chat, canonical_chat_id: 'another' } }, { chat: { ...chat, device_id: undefined } },
    ]) expect(directCloudChat({ ...result, ...change }, 'account', 'active')).toBeUndefined()
  })

  it('actualiza una página en tránsito, descarta ediciones antiguas y da prioridad a la revocación', () => {
    const original = entry(1, { account_id: 'a', device_id: 'd', media_url: 'adjunto' })
    const payload = { ...original, provider: 'whatsapp_cloud_api', new_body: 'Versión final', cloud_mutation_at: '2027-01-01T12:00:02Z' }
    const edit = cloudCorrection('message_edited', payload, 'a')!
    const remove = cloudCorrection('message_revoked', payload, 'a')!
    const older = { ...edit, cloud_mutation_at: '2027-01-01T12:00:01Z', new_body: 'Versión intermedia' }
    const inFlight = new CloudPageCorrections()
    const request = new AbortController()
    const other = new AbortController()
    inFlight.begin(request.signal)
    inFlight.begin(other.signal)
    inFlight.record(edit)
    inFlight.record(older)
    const fresh = inFlight.finish(request.signal, [original])
    expect(fresh[0]).toMatchObject({ body: 'Versión final', is_edited: true, media_url: 'adjunto' })
    const old = correctCloudTimeline([original], older)
    expect(mergeCloudTimeline(fresh, old, 'active')).toEqual(fresh)
    expect(mergeCloudTimeline(old, fresh, 'active', true)).toEqual(fresh)
    inFlight.record(remove)
    const removed = inFlight.finish(other.signal, [original])
    expect(removed[0]).toMatchObject({ body: undefined, media_url: undefined, is_revoked: true, is_edited: false })
    expect(correctCloudTimeline(removed, edit)).toBe(removed)
    expect(mergeCloudTimeline(removed, fresh, 'active')).toEqual(removed)
    expect(inFlight.finish(request.signal, [original])).toEqual([original])
  })

  it('ignora correcciones de otro remitente, cuenta, chat, proveedor o línea', () => {
    const messages = [entry(1, { account_id: 'a', device_id: 'd' })]
    const payload = { ...messages[0], provider: 'whatsapp_cloud_api', cloud_mutation_at: '2027-01-01T12:00:02Z' }
    const event = cloudCorrection('message_revoked', payload, 'a')!
    for (const change of [{ is_from_me: true }, { message_id: 'other' }, { chat_id: 'other' }, { account_id: 'other' }, { device_id: 'other' }]) {
      expect(correctCloudTimeline(messages, { ...event, ...change })).toBe(messages)
    }
    expect(cloudCorrection('message_edited', payload, 'a')).toBeUndefined()
    expect(cloudCorrection('message_revoked', payload, 'another')).toBeUndefined()
    for (const change of [{ provider: 'whatsapp_web' }, { is_from_me: undefined }, { device_id: '' }, { cloud_mutation_at: 'bad' }]) {
      expect(cloudCorrection('message_revoked', { ...payload, ...change }, 'a')).toBeUndefined()
    }
  })

  it('mantiene páginas antiguas y mensajes nuevos al refrescar la cola tras una importación', () => {
    const rows = Array.from({ length: 3 * cloudPageSize }, (_, i) => entry(i))
    const tail = rows.slice(-cloudPageSize)
    const withIncoming = mergeCloudTimeline(tail, [entry(rows.length), entry(rows.length)], 'active')
    const loaded = mergeCloudTimeline(withIncoming, rows.slice(cloudPageSize, 2 * cloudPageSize + 2), 'active', true)
    const refreshed = mergeCloudTimeline(loaded, [entry(rows.length, { is_read: true }), ...tail], 'active')
    expect(refreshed.map(message => message.id)).toEqual([...rows.slice(cloudPageSize), entry(rows.length)].map(message => message.id))
    expect(refreshed.at(-1)?.is_read).toBe(true)
    expect(tail).toHaveLength(cloudPageSize)
  })

  it('desempata por identificador y conserva la edición frente a un eco tardío', () => {
    const timestamp = new Date(0).toISOString()
    const edited = entry(2, { timestamp, is_edited: true, body: 'Corregido' })
    const original = entry(2, { timestamp })
    const updated = mergeCloudTimeline([edited], [entry(3, { timestamp }), original, entry(1, { timestamp })], 'active')
    expect(updated.map(message => message.body)).toEqual(['Texto 1', 'Corregido', 'Texto 3'])
    const revoked = entry(2, { timestamp, is_revoked: true, body: '' })
    expect(mergeCloudTimeline(updated, [revoked, edited], 'active')[1]).toEqual(revoked)
  })

  it('rechaza mensajes de otra conversación o sin identificador externo incluso al paginar', () => {
    const other = entry(1, { chat_id: 'other', body: 'Otra sesión' })
    for (const older of [true, false]) {
      expect(mergeCloudTimeline([entry(1)], [other, entry(2, { message_id: '' })], 'active', older)).toEqual([entry(1)])
    }
  })
})
