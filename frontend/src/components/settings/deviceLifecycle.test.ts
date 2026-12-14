import { describe, expect, it } from 'vitest'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { applyDeviceDeletionResult, canRetryDeletion, deviceDeletionView, isDeviceDeleting } from './deviceLifecycle'

const device: Device = { id: 'device-1', name: 'Synthetic channel', status: 'connected' }
const pending: DeviceDeletionResult = { device_id: device.id, operation_id: 'operation-1', deletion_status: 'pending', devices_total: 1, devices_available: 0, contacts_detached: 2, chats_detached: 3 }
describe('device deletion lifecycle', () => {
  it('retains the committed pending row and disables all runtime capabilities', () => {
    const rows = applyDeviceDeletionResult([device], pending)
    expect(rows).toHaveLength(1)
    expect(isDeviceDeleting(rows[0])).toBe(true)
    expect(Object.values(rows[0].runtime_capabilities!)).toEqual(Array(8).fill(false))
    expect(applyDeviceDeletionResult(rows, pending)).toEqual(rows)
  })
  it('accepts only completion of the current operation and is idempotent', () => {
    const rows = applyDeviceDeletionResult([device], pending)
    expect(applyDeviceDeletionResult(rows, { ...pending, operation_id: 'old-operation', deletion_status: 'completed' })).toEqual(rows)
    expect(applyDeviceDeletionResult([device], { ...pending, deletion_status: 'completed' })).toEqual([device])
    const completed = applyDeviceDeletionResult(rows, { ...pending, deletion_status: 'completed' })
    expect(completed).toEqual([])
    expect(applyDeviceDeletionResult(completed, pending)).toEqual([])
  })
  it('preserves the remote-unlinked checkpoint and describes automatic retry', () => {
    const rows = [{ ...device, status: 'deleting', deletion: { operation_id: 'operation-1', phase: 'remote_unlinked' as const, attempts: 2 } }]
    const updated = applyDeviceDeletionResult(rows, { ...pending, next_retry_at: '2026-10-07T03:00:00Z', error_code: 'whatsapp_cleanup_retry' })
    expect(updated[0].deletion?.phase).toBe('remote_unlinked')
    expect(deviceDeletionView(updated[0].deletion).reason).toContain('WhatsApp ya se desvinculó')
    const retry = { ...updated[0].deletion!, phase: 'pending' as const }
    expect(deviceDeletionView(retry, Date.parse('2026-10-07T02:00:00Z')).detail).toContain('Próximo intento automático')
    expect(deviceDeletionView(retry, Date.parse('2026-10-07T04:00:00Z')).status).toBe('Eliminación en espera')
    expect(canRetryDeletion(retry)).toBe(false)
  })
  it('distinguishes local detachment and a missing or conflicting session from remote logout', () => {
    const local = { operation_id: 'operation-1', phase: 'local_detached' as const, attempts: 1 }
    const awaiting = { ...local, phase: 'pending' as const }
    expect(deviceDeletionView(awaiting).reason).toContain('comprobará si puede desvincular')
    expect(deviceDeletionView(local).reason).toContain('No se desvinculó WhatsApp')
    expect(deviceDeletionView(local).reason).not.toContain('WhatsApp ya se desvinculó')
    expect(deviceDeletionView({ ...awaiting, error_code: 'whatsapp_session_missing' }).reason).toContain('Solo se podrá retirar el registro de Clarín')
    expect(deviceDeletionView({ ...awaiting, error_code: 'whatsapp_session_identity_conflict' }).reason).toContain('evitar cerrar otra sesión')
  })
  it('only recommends a phone check for paused transport failures awaiting WhatsApp', () => {
    const paused = { operation_id: pending.operation_id, phase: 'pending' as const, attempts: 5, state: 'paused' as const, error_code: 'whatsapp_cleanup_provider' }
    for (const reason of ['provider', 'connection', 'logout', 'unavailable', 'timeout']) {
      expect(deviceDeletionView({ ...paused, error_code: `whatsapp_cleanup_${reason}` }).showPhoneCheck).toBe(true)
    }
    expect(deviceDeletionView(paused).reason).toContain('WhatsApp informó de un fallo del servicio')
    for (const error_code of ['whatsapp_session_missing', 'whatsapp_session_identity_conflict', 'whatsapp_cleanup_storage']) {
      expect(deviceDeletionView({ ...paused, error_code }).showPhoneCheck).toBe(false)
    }
    for (const phase of ['remote_unlinked', 'local_detached'] as const) {
      expect(deviceDeletionView({ ...paused, phase }).showPhoneCheck).toBe(false)
    }
    for (const state of ['working', 'retrying', 'queued'] as const) {
      expect(deviceDeletionView({ ...paused, state }).showPhoneCheck).toBe(false)
    }
    expect(deviceDeletionView().showPhoneCheck).toBe(false)
  })
  it('displays a real pause, preserves the checkpoint on a late pending echo and gates retries by the server capability', () => {
    const paused = {
      operation_id: pending.operation_id, phase: 'pending' as const, attempts: 6, state: 'paused' as const, can_retry: true,
      requested_at: '2026-10-07T01:00:00Z', next_retry_at: '2026-10-07T03:00:00Z', error_code: 'whatsapp_cleanup_timeout',
    }
    const view = deviceDeletionView(paused, Date.parse('2026-10-07T02:00:00Z'))
    expect(view.status).toBe('Eliminación en pausa')
    expect(view.reason).toContain('tiempo de espera')
    expect(view.detail).toMatch(/Desde .* · 6 intentos$/)
    expect(view.detail).not.toContain('automático')
    expect(applyDeviceDeletionResult([{ ...device, deletion: paused }], pending)[0].deletion).toEqual(paused)
    expect(canRetryDeletion(paused)).toBe(true)
    expect(canRetryDeletion({ ...paused, state: 'retrying' })).toBe(true)
    expect(canRetryDeletion({ ...paused, state: 'working' })).toBe(false)
    expect(canRetryDeletion({ ...paused, can_retry: false })).toBe(false)
    expect(canRetryDeletion({ ...paused, operation_id: '' })).toBe(false)
    expect(canRetryDeletion({ ...paused, attempts: 0 })).toBe(false)
    expect(canRetryDeletion({ ...paused, attempts: -1 })).toBe(false)
    expect(deviceDeletionView({ ...paused, state: 'working', attempts: 1 }).reason).not.toContain('tiempo de espera')
    expect(deviceDeletionView({ ...paused, requested_at: 'invalid', attempts: 1 }).detail).toBe('1 intento')
  })
})
