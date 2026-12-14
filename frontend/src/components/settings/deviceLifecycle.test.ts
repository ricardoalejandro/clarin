import { describe, expect, it } from 'vitest'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { applyDeviceDeletionResult, canRetryDeletion, isDeviceDeleting } from './deviceLifecycle'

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
  it('retains the verified checkpoint even when a late pending event carries less information', () => {
    for (const phase of ['remote_unlinked', 'local_detached'] as const) {
      const rows = [{ ...device, status: 'deleting', deletion: { operation_id: 'operation-1', phase, attempts: 2 } }]
      const updated = applyDeviceDeletionResult(rows, { ...pending, error_code: 'whatsapp_cleanup_retry' })
      expect(updated[0].deletion?.phase).toBe(phase)
      expect(canRetryDeletion(updated[0].deletion)).toBe(false)
    }
  })
  it('preserves the checkpoint on a late pending echo and gates retries by the server capability', () => {
    const paused = {
      operation_id: pending.operation_id, phase: 'pending' as const, attempts: 6, state: 'paused' as const, can_retry: true,
      requested_at: '2026-10-07T01:00:00Z', next_retry_at: '2026-10-07T03:00:00Z', error_code: 'whatsapp_cleanup_timeout',
    }
    expect(applyDeviceDeletionResult([{ ...device, deletion: paused }], pending)[0].deletion).toEqual(paused)
    expect(canRetryDeletion(paused)).toBe(true)
    expect(canRetryDeletion({ ...paused, state: 'retrying' })).toBe(true)
    expect(canRetryDeletion({ ...paused, state: 'working' })).toBe(false)
    expect(canRetryDeletion({ ...paused, can_retry: false })).toBe(false)
    expect(canRetryDeletion({ ...paused, operation_id: '' })).toBe(false)
    expect(canRetryDeletion({ ...paused, attempts: 0 })).toBe(false)
    expect(canRetryDeletion({ ...paused, attempts: -1 })).toBe(false)
  })
})
