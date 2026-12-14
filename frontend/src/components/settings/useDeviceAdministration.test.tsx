import { act, cleanup, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { beginAuthIdentityChange, completeAuthIdentityChange } from '@/lib/authScope'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { useDeviceAdministration } from './useDeviceAdministration'

const ws = vi.hoisted(() => ({ listeners: new Set<(event: unknown) => void>() }))
vi.mock('@/lib/api', () => ({ subscribeWebSocket: (listener: (event: unknown) => void) => { ws.listeners.add(listener); return () => ws.listeners.delete(listener) } }))
const device: Device = { id: 'device-1', name: 'Synthetic channel', status: 'connected' }
const pending: DeviceDeletionResult = { device_id: device.id, operation_id: 'operation-1', deletion_status: 'pending', devices_total: 1, devices_available: 0, contacts_detached: 2, chats_detached: 3 }
const paused: Device = {
  ...device, status: 'deleting', deletion: {
    operation_id: pending.operation_id, phase: 'pending', attempts: 6, state: 'paused', can_retry: true, error_code: 'whatsapp_cleanup_retry',
  },
}
const json = (body: unknown, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => body }) as Response
beforeEach(() => { localStorage.clear(); localStorage.setItem('token', 'synthetic-device-token') })
afterEach(() => { cleanup(); vi.useRealTimers(); vi.unstubAllGlobals(); ws.listeners.clear() })

describe('device administration canonical state', () => {
  it('replaces a stale read after a mutation while ordinary polling joins it', async () => {
    const reads: ((response: Response) => void)[] = []
    const fetchMock = vi.fn(() => new Promise<Response>(resolve => { reads.push(resolve) }))
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    act(() => { void view.result.current.refreshDevices() })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    act(() => { void view.result.current.refreshDevices(true) })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    await act(async () => { reads[1](json({ success: true, devices: [{ ...device, name: 'Canonical new name' }] })) })
    await act(async () => { reads[0](json({ success: true, devices: [device] })) })
    expect(view.result.current.devices[0]?.name).toBe('Canonical new name')
  })
  it('never starts a QR connection for a missing, deleted or official channel', async () => {
    const rows: Device[] = [{ ...device, provider: 'whatsapp_cloud_api' }, { ...device, id: 'removing', status: 'deleting' }]
    const request = vi.fn(async () => json({ success: true, devices: rows }))
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.total).toBe(2))
    for (const id of ['missing', 'removing', device.id]) {
      expect(await view.result.current.connectDevice(id)).toBeUndefined()
    }
    expect(request).toHaveBeenCalledTimes(1)
  })

  it('guards the 201 snapshot against earlier reads, prevents duplicate connects and cancels the old account', async () => {
    let stale!: (response: Response) => void
    let late!: (response: Response) => void
    let signal!: AbortSignal
    const created = { ...device, status: 'disconnected' }
    const fetchMock = vi.fn((_input: RequestInfo | URL, options?: RequestInit) => new Promise<Response>(resolve => {
      if (options?.method === 'POST') { signal = options.signal!; late = resolve }
      else stale = resolve
    }))
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    let connection!: ReturnType<typeof view.result.current.connectDevice>
    act(() => { connection = view.result.current.connectDevice(created.id, created) })
    await act(async () => {
      await view.result.current.connectDevice(created.id)
      stale(json({ success: true, devices: [] }))
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(view.result.current.devices).toEqual([created])
    expect(view.result.current.actions.has(created.id)).toBe(true)
    act(() => { beginAuthIdentityChange() })
    expect(signal.aborted).toBe(true)
    await act(async () => {
      late(json({ success: true }))
      expect(await connection).toBeUndefined()
    })
    expect(view.result.current.devices).toEqual([])
    expect(view.result.current.actions.size).toBe(0)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    act(() => { completeAuthIdentityChange() })
  })

  it('ends a stalled connection and reconciles the same device after timeout', async () => {
    vi.useFakeTimers()
    const offline = { ...device, status: 'disconnected' }
    const fetchMock = vi.fn((_input: RequestInfo | URL, options?: RequestInit) => {
      if (options?.method !== 'POST') return Promise.resolve(json({ success: true, devices: [offline] }))
      return new Promise<Response>((_, reject) => options.signal!.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError'))))
    })
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => {})
    let connection!: ReturnType<typeof view.result.current.connectDevice>
    act(() => { connection = view.result.current.connectDevice(device.id) })
    await act(async () => { await vi.advanceTimersByTimeAsync(30000) })
    expect((await connection)?.failure).toContain('confirmar la conexión')
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.devices).toEqual([offline])
    expect(fetchMock.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(1)
  })

  it('allows a six-second initial response to finish without polling cancellation', async () => {
    vi.useFakeTimers()
    let aborts = 0
    const fetchMock = vi.fn((_: RequestInfo | URL, options: RequestInit = {}) => new Promise<Response>((resolve, reject) => {
      const timer = setTimeout(() => resolve(json({ success: true, devices: [device] })), 6000)
      options.signal?.addEventListener('abort', () => { aborts++; clearTimeout(timer); reject(new DOMException('Aborted', 'AbortError')) })
    }))
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => { await vi.advanceTimersByTimeAsync(6000) })
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(aborts).toBe(0)
    expect(view.result.current.devices).toEqual([device])
    expect(view.result.current.loading).toBe(false)
  })

  it('ends initial loading with an actionable timeout instead of an endless spinner', async () => {
    vi.useFakeTimers()
    vi.stubGlobal('fetch', vi.fn((_: RequestInfo | URL, options: RequestInit = {}) => new Promise<Response>((_, reject) => {
      options.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')))
    })))
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => { await vi.advanceTimersByTimeAsync(20000) })
    expect(view.result.current.loading).toBe(false)
    expect(view.result.current.error).toContain('Actualizar lista')
  })
  it('preserves a failed delete, single-flights a request, polls retries, and removes only on completion', async () => {
    let rows: Device[] = [device]
    let fail = true
    let resolveDelete!: (response: Response) => void
    const fetchMock = vi.fn((input: RequestInfo | URL, options?: RequestInit) => {
      if (options?.method === 'DELETE') {
        if (fail) { fail = false; return Promise.resolve(json({ success: false, error: 'Fallo controlado' }, 500)) }
        return new Promise<Response>(resolve => { resolveDelete = resolve })
      }
      return Promise.resolve(json({ success: true, devices: rows }))
    })
    vi.stubGlobal('fetch', fetchMock)
    vi.useFakeTimers()
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => {})
    expect(view.result.current.total).toBe(1)
    await act(async () => { expect(await view.result.current.deleteDevice(device.id)).toBe(false) })
    expect(view.result.current.devices).toEqual([device])
    expect(view.result.current.failures.get(device.id)?.message).toBe('No se pudo confirmar la eliminación.')
    let operation!: Promise<boolean>
    act(() => { operation = view.result.current.deleteDevice(device.id) })
    expect(view.result.current.actions.has(device.id)).toBe(true)
    await act(async () => { expect(await view.result.current.deleteDevice(device.id)).toBe(false) })
    rows = [{ ...device, status: 'deleting', deletion: { operation_id: pending.operation_id, phase: 'pending', attempts: 0 } }]
    await act(async () => { resolveDelete(json({ success: true, ...pending }, 202)); expect(await operation).toBe(true) })
    expect(view.result.current.total).toBe(1)
    expect(view.result.current.actions.size).toBe(0)
    rows = [{ ...rows[0], deletion: { ...rows[0].deletion!, attempts: 1, next_retry_at: '2026-10-07T03:00:00Z', error_code: 'whatsapp_cleanup_retry' } }]
    await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
    expect(view.result.current.devices[0].deletion?.attempts).toBe(1)
    expect(fetchMock.mock.calls.filter(([, options]) => options?.method === 'DELETE')).toHaveLength(2)
    rows = []
    await act(async () => { ws.listeners.forEach(listener => listener({ event: 'device_deletion', data: { ...pending, deletion_status: 'completed', devices_total: 0, devices_available: 0 } })) })
    expect(view.result.current.total).toBe(0)
    expect(view.result.current.devices).toEqual([])
  })

  it('bounds a stalled DELETE, refreshes a committed operation and never resends it automatically', async () => {
    vi.useFakeTimers()
    let row = device
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method !== 'DELETE') return Promise.resolve(json({ success: true, devices: [row] }))
      return new Promise<Response>((_, reject) => init.signal!.addEventListener('abort', () => {
        row = paused
        reject(new DOMException('Aborted', 'AbortError'))
      }))
    })
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => {})
    act(() => { void view.result.current.deleteDevice(device.id) })
    expect(view.result.current.actions.has(device.id)).toBe(true)
    await act(async () => { await vi.advanceTimersByTimeAsync(20_000) })
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.devices).toEqual([paused])
    expect(view.result.current.error).toBe('')
    expect(view.result.current.failures.size).toBe(0)
    expect(await view.result.current.deleteDevice(device.id)).toBe(false)
    expect(request.mock.calls.filter(([, init]) => init?.method === 'DELETE')).toHaveLength(1)
  })

  it.each(['delete', 'disconnect'])('keeps %s guarded through a slow read after timeout and never resends it on poll', async action => {
    vi.useFakeTimers()
    let timeout = false
    let reconcile!: (response: Response) => void
    let rows = [device]
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method) {
        return new Promise<Response>((_, reject) => init.signal!.addEventListener('abort', () => {
          timeout = true
          reject(new DOMException('Aborted', 'AbortError'))
        }))
      }
      if (timeout) return new Promise<Response>(resolve => { reconcile = resolve })
      return Promise.resolve(json({ success: true, devices: rows }))
    })
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await act(async () => {})
    act(() => {
      const remove = action === 'delete' ? view.result.current.deleteDevice : view.result.current.disconnectDevice
      void remove(device.id)
    })
    await act(async () => { await vi.advanceTimersByTimeAsync(20_000) })
    expect(view.result.current.actions.get(device.id)).toBe(action)
    expect(view.result.current.total).toBe(1)
    expect(await view.result.current.deleteDevice(device.id)).toBe(false)
    expect(await view.result.current.disconnectDevice(device.id)).toBe(false)
    expect(await view.result.current.connectDevice(device.id, undefined, true)).toBeUndefined()
    timeout = false
    await act(async () => { reconcile(json({ success: true, devices: rows })) })
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.failures.get(device.id)?.message).toContain('No se pudo confirmar')
    rows = action === 'delete' ? [paused] : [{ ...device, status: 'logged_out' }]
    await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
    expect(view.result.current.devices).toEqual(rows)
    expect(view.result.current.failures.size).toBe(0)
    expect(request.mock.calls.filter(([, init]) => init?.method)).toHaveLength(1)
  })

  it('locks a single device through disconnect and cancels it on account switch', async () => {
    const other = { ...device, id: 'device-2' }
    let finish!: (response: Response) => void
    let signal!: AbortSignal
    const request = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      if (!init?.method) return Promise.resolve(json({ success: true, devices: [device, other] }))
      if (String(input).endsWith('/disconnect')) {
        signal = init.signal!
        return new Promise<Response>(resolve => { finish = resolve })
      }
      return Promise.resolve(json({ success: false, code: 'device_lifecycle_busy' }, 503))
    })
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.total).toBe(2))
    await act(async () => {
      void view.result.current.disconnectDevice(device.id)
      expect(await view.result.current.disconnectDevice(device.id)).toBe(false)
      expect(await view.result.current.deleteDevice(device.id)).toBe(false)
      await view.result.current.deleteDevice(other.id)
    })
    expect(view.result.current.actions.get(device.id)).toBe('disconnect')
    expect(view.result.current.failures.get(other.id)?.message).toBe('No se pudo eliminar el dispositivo.')
    expect(request.mock.calls.filter(([, init]) => init?.method)).toHaveLength(2)
    act(() => { beginAuthIdentityChange() })
    expect(signal.aborted).toBe(true)
    act(() => { completeAuthIdentityChange() })
    await act(async () => finish(json({ success: false }, 500)))
    expect(view.result.current.failures.size).toBe(0)
    expect(view.result.current.actions.size).toBe(0)
  })

  it('blocks incompatible actions during a reset and never reconnects on a rejected reset', async () => {
    let finish!: (response: Response) => void
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => init?.method
      ? new Promise<Response>(resolve => { finish = resolve })
      : Promise.resolve(json({ success: true, devices: [device] })))
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.total).toBe(1))
    await act(async () => {
      void view.result.current.connectDevice(device.id, undefined, true)
      expect(await view.result.current.disconnectDevice(device.id)).toBe(false)
      expect(await view.result.current.deleteDevice(device.id)).toBe(false)
      expect(await view.result.current.connectDevice(device.id, undefined, true)).toBeUndefined()
    })
    expect(view.result.current.actions.get(device.id)).toBe('reset')
    await act(async () => finish(json({ success: false, code: 'device_lifecycle_busy' }, 503)))
    expect(view.result.current.actions.size).toBe(0)
    expect(request.mock.calls.filter(([, init]) => init?.method).map(([url]) => url)).toEqual(['/api/devices/device-1/reset'])
  })

  it('does not reconnect after another client removed the device while reset was outstanding', async () => {
    let finish!: (response: Response) => void
    let rows = [device]
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => init?.method
      ? new Promise<Response>(resolve => { finish = resolve })
      : Promise.resolve(json({ success: true, devices: rows })))
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.total).toBe(1))
    act(() => { void view.result.current.connectDevice(device.id, undefined, true) })
    rows = [paused]
    await act(async () => {
      ws.listeners.forEach(listener => listener({ event: 'device_deletion', data: pending }))
      finish(json({ success: true }))
    })
    expect(view.result.current.devices).toEqual(rows)
    expect(view.result.current.actions.size).toBe(0)
    expect(request.mock.calls.filter(([, init]) => init?.method).map(([url]) => url)).toEqual(['/api/devices/device-1/reset'])
  })

  it('ignores an unrelated completion and keeps the current operation visible', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ success: true, devices: [paused] })))
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.total).toBe(1))
    await act(async () => {
      ws.listeners.forEach(listener => listener({ event: 'device_deletion', data: { ...pending, operation_id: 'old', deletion_status: 'completed', cleanup_scope: 'local' } }))
    })
    expect(view.result.current.devices).toEqual([paused])
    expect(view.result.current.lastDeletion).toBeNull()
  })

  it('reconciles an obsolete retry with another attempt and an already removed row without sending a second DELETE', async () => {
    let rows = [paused]
    let complete!: (response: Response) => void
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => init?.method === 'POST'
      ? new Promise<Response>(resolve => { complete = resolve })
      : Promise.resolve(json({ success: true, devices: rows })))
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.devices).toEqual(rows))
    let first!: Promise<boolean>
    act(() => { first = view.result.current.retryDeletion(device.id) })
    expect(await view.result.current.retryDeletion(device.id)).toBe(false)
    expect(view.result.current.actions.has(device.id)).toBe(true)
    rows = [{ ...paused, deletion: { ...paused.deletion!, attempts: 7 } }]
    await act(async () => { complete(json({ success: false }, 409)); expect(await first).toBe(false) })
    expect(view.result.current.devices).toEqual(rows)
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.error).toBe('')
    expect(view.result.current.failures.size).toBe(0)
    await act(async () => {
      const second = view.result.current.retryDeletion(device.id)
      rows = []
      complete(json({ success: false }, 404))
      expect(await second).toBe(false)
    })
    expect(view.result.current.total).toBe(0)
    expect(view.result.current.error).toBe('')
    expect(view.result.current.failures.size).toBe(0)
    const writes = request.mock.calls.filter(([, init]) => init?.method)
    expect(writes.map(([, init]) => init?.method)).toEqual(['POST', 'POST'])
    expect(writes.map(([, init]) => JSON.parse(String(init?.body)).attempts)).toEqual([6, 7])
  })

  it('does not claim completion or allow a retry from a malformed list, and recovers on a fresh read', async () => {
    let response: unknown = [paused]
    const request = vi.fn(async (_: RequestInfo | URL, _init?: RequestInit) => json({ success: true, devices: response }))
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.devices).toEqual([paused]))
    response = {}
    await act(async () => { await view.result.current.refreshDevices(true) })
    expect(view.result.current.stale).toBe(true)
    expect(view.result.current.devices).toEqual([paused])
    expect(await view.result.current.retryDeletion(device.id)).toBe(false)
    response = null
    await act(async () => { await view.result.current.checkDevices() })
    expect(view.result.current.stale).toBe(false)
    expect(view.result.current.total).toBe(0)
    expect(request.mock.calls.filter(([, init]) => init?.method)).toHaveLength(0)
  })

  it('aborts a retry across account changes and discards a late 202 with the same device ID', async () => {
    let resolve!: (response: Response) => void
    let signal!: AbortSignal
    let rows = [paused]
    const request = vi.fn((_: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method !== 'POST') return Promise.resolve(json({ success: true, devices: rows }))
      signal = init.signal!
      return new Promise<Response>(done => { resolve = done })
    })
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.devices).toEqual([paused]))
    act(() => { void view.result.current.retryDeletion(device.id) })
    act(() => { beginAuthIdentityChange() })
    expect(signal.aborted).toBe(true)
    rows = [device]
    act(() => { completeAuthIdentityChange() })
    await waitFor(() => expect(view.result.current.devices).toEqual([device]))
    await act(async () => { resolve(json({ success: true, ...pending }, 202)) })
    expect(view.result.current.devices).toEqual([device])
    expect(view.result.current.lastDeletion).toBeNull()
    expect(view.result.current.actions.size).toBe(0)
    expect(request).toHaveBeenCalledTimes(3)
  })

  it('rejects a mismatched acknowledgement, keeps the paused device and hides private backend details', async () => {
    let unavailable = false
    const request = vi.fn(async (_: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method !== 'POST') return json({ success: true, devices: [paused] })
      if (unavailable) return json({ success: false, error: 'internal cleanup error' }, 503)
      return json({ success: true, ...pending, operation_id: 'other-operation' }, 202)
    })
    vi.stubGlobal('fetch', request)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.devices).toEqual([paused]))
    await act(async () => { expect(await view.result.current.retryDeletion(device.id)).toBe(false) })
    expect(view.result.current.failures.get(device.id)?.message).toContain('No se pudo confirmar el reintento')
    expect(view.result.current.lastDeletion).toBeNull()
    unavailable = true
    await act(async () => { expect(await view.result.current.retryDeletion(device.id)).toBe(false) })
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.devices).toEqual([paused])
    expect(view.result.current.failures.get(device.id)?.message).not.toContain('internal')
    await act(async () => { await view.result.current.checkDevices() })
    expect(view.result.current.failures.get(device.id)?.action).toBe('retry')
    expect(request.mock.calls.filter(([, options]) => options?.method === 'POST')).toHaveLength(2)
  })

  it('rejects an old account completion even if fetch ignores cancellation', async () => {
    let resolve!: (response: Response) => void
    const fetchMock = vi.fn().mockImplementationOnce(() => new Promise<Response>(done => { resolve = done })).mockImplementation(() => Promise.resolve(json({ success: true, devices: [{ ...device, id: 'fresh-device' }] })))
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    act(() => { beginAuthIdentityChange() })
    expect(view.result.current.devices).toEqual([])
    await act(async () => { resolve(json({ success: true, devices: [device] })) })
    expect(view.result.current.devices).toEqual([])
    act(() => { completeAuthIdentityChange() })
    await waitFor(() => expect(view.result.current.devices[0]?.id).toBe('fresh-device'))
  })

  it('keeps canonical completion when a delayed HTTP 202 arrives after its WebSocket and empty GET', async () => {
    let rows: Device[] = [device]
    let resolveDelete!: (response: Response) => void
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => init?.method === 'DELETE'
      ? new Promise<Response>(resolve => { resolveDelete = resolve })
      : Promise.resolve(json({ success: true, devices: rows })))
    vi.stubGlobal('fetch', fetchMock)
    const view = renderHook(() => useDeviceAdministration<Device>(true))
    await waitFor(() => expect(view.result.current.devices).toEqual([device]))
    let deletion!: Promise<boolean>
    act(() => { deletion = view.result.current.deleteDevice(device.id) })
    expect(view.result.current.actions.has(device.id)).toBe(true)

    rows = []
    await act(async () => {
      ws.listeners.forEach(listener => listener({ event: 'device_deletion', data: { ...pending, deletion_status: 'completed', cleanup_scope: 'local', devices_total: 0, devices_available: 0 } }))
    })
    await waitFor(() => expect(view.result.current.devices).toEqual([]))
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method !== 'DELETE')).toHaveLength(2)
    expect(view.result.current.total).toBe(0)

    await act(async () => {
      resolveDelete(json({ success: true, ...pending }, 202))
      expect(await deletion).toBe(true)
    })
    await waitFor(() => expect(fetchMock.mock.calls.filter(([, init]) => init?.method !== 'DELETE')).toHaveLength(3))
    expect(view.result.current.devices).toEqual([])
    expect(view.result.current.total).toBe(0)
    expect(view.result.current.actions.size).toBe(0)
    expect(view.result.current.error).toBe('')
    expect(view.result.current.failures.size).toBe(0)
    expect(view.result.current.lastDeletion?.cleanup_scope).toBe('local')
    expect(fetchMock.mock.calls.filter(([, init]) => init?.method === 'DELETE')).toHaveLength(1)
  })
})
