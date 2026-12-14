'use client'

import { useCallback, useEffect, useRef, useState, useSyncExternalStore, type SetStateAction } from 'react'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { deviceConnectionFailure } from './deviceAdministration'
import { applyDeviceDeletionResult, canRetryDeletion, isDeviceDeleting } from './deviceLifecycle'

const DEVICE_REQUEST_TIMEOUT = 20_000
type Action = 'delete' | 'retry' | 'disconnect' | 'connect' | 'reset'
type ActionFailure = {
  action: 'delete' | 'retry' | 'disconnect'
  message: string
  retryable: boolean
  operation?: string
  attempts?: number
}

function stillApplies(failure: ActionFailure, device?: Device) {
  if (!device) return false
  if (failure.action === 'disconnect') return device.status === 'connected' && !isDeviceDeleting(device)
  if (failure.action === 'delete') return !isDeviceDeleting(device)
  return device.deletion?.operation_id === failure.operation && device.deletion?.attempts === failure.attempts &&
    canRetryDeletion(device.deletion)
}

export function useDeviceAdministration<T extends Device>(enabled: boolean) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const ready = enabled && !isAuthIdentityChanging(scope)
  const [devices, updateDevices] = useState<T[]>([])
  // A reset response and a removal event can arrive before React paints.
  // Validate follow-up requests against the latest accepted list in that gap.
  const currentDevices = useRef<T[]>([])
  const findDevice = useCallback((id: string) => currentDevices.current.find(row => row.id === id), [])
  const setDevices = useCallback((next: SetStateAction<T[]>) => {
    currentDevices.current = typeof next === 'function' ? next(currentDevices.current) : next
    updateDevices(currentDevices.current)
  }, [])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [failures, setFailures] = useState(new Map<string, ActionFailure>())
  const [lastDeletion, setLastDeletion] = useState<DeviceDeletionResult | null>(null)
  const [actions, setActions] = useState(new Map<string, Action>())
  const requests = useRef(new Map<string, { action: Action; controller: AbortController }>())
  const stateScope = useRef(scope)
  const generation = useRef(0)
  const fetchSequence = useRef(0)
  const fetchController = useRef<AbortController | null>(null)
  const fetchPromise = useRef<Promise<boolean> | null>(null)

  const refreshDevices = useCallback(async (fresh = false) => {
    if (!ready || scope !== getAuthScope()) return false
    // Polling joins a running read. Cancelling it every five seconds would
    // prevent a valid slow response from ever finishing.
    if (fresh) fetchController.current?.abort()
    if (fetchController.current && !fetchController.current.signal.aborted && fetchPromise.current) return fetchPromise.current
    const controller = new AbortController()
    fetchController.current = controller
    const sequence = ++fetchSequence.current
    const session = generation.current
    const sameSession = () => sequence === fetchSequence.current && session === generation.current && scope === getAuthScope()
    const current = () => !controller.signal.aborted && sameSession()
    const timeout = window.setTimeout(() => {
      controller.abort()
      if (sameSession()) {
        setError('La carga de dispositivos tardó demasiado. Comprueba la conexión y pulsa «Actualizar lista»')
        setLoading(false)
      }
    }, DEVICE_REQUEST_TIMEOUT)
    const operation = (async () => { try {
      const response = await fetch('/api/devices', { cache: 'no-store', headers: { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }, signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return false
      if (!response.ok || !data.success || (data.devices !== null && !Array.isArray(data.devices))) {
        throw new Error('No se pudieron cargar los dispositivos')
      }
      const rows: T[] = data.devices ?? []
      if (rows.some(row => !row || typeof row.id !== 'string' || !row.id)) {
        throw new Error('No se pudieron cargar los dispositivos')
      }
      setDevices(rows)
      // A lost response may already have been committed. Do not keep a
      // conflicting error on screen after a polling or WebSocket update.
      setFailures(previous => {
        if (!previous.size) return previous
        return new Map([...previous].filter(([id, failure]) => stillApplies(failure, rows.find(row => row.id === id))))
      })
      setError('')
      return true
    } catch {
      if (current()) setError('No se pudieron actualizar los dispositivos.')
      return false
    } finally {
      window.clearTimeout(timeout)
      if (sameSession()) setLoading(false)
      if (fetchController.current === controller) {
        fetchController.current = null
        fetchPromise.current = null
      }
    } })()
    fetchPromise.current = operation
    return operation
  }, [ready, scope, setDevices])

  useEffect(() => {
    stateScope.current = scope
    generation.current += 1
    setDevices([])
    setActions(new Map())
    setError('')
    setFailures(new Map())
    setLastDeletion(null)
    setLoading(ready)
    if (ready) void refreshDevices()
    return () => {
      generation.current += 1
      fetchController.current?.abort()
      requests.current.forEach(({ controller }) => controller.abort())
      requests.current.clear()
    }
  }, [scope, ready, refreshDevices, setDevices])

  const recordDeletion = useCallback((result: DeviceDeletionResult, fromRequest = false) => {
    const target = findDevice(result.device_id)
    if (!target || (target.deletion && target.deletion.operation_id !== result.operation_id)) return
    setDevices(previous => applyDeviceDeletionResult(previous, result, fromRequest))
    if (result.deletion_status === 'completed' && (fromRequest || target.deletion || requests.current.get(target.id)?.action === 'delete')) {
      setLastDeletion(result)
    }
  }, [findDevice, setDevices])

  useEffect(() => {
    if (!ready) return
    const interval = window.setInterval(() => { void refreshDevices() }, 5000)
    const unsubscribe = subscribeWebSocket(value => {
      if (scope !== getAuthScope() || isAuthIdentityChanging()) return
      const event = value as { event?: string; data?: DeviceDeletionResult }
      if (event.event === 'device_deletion' && event.data?.device_id && event.data.operation_id && ['pending', 'completed'].includes(event.data.deletion_status)) {
        recordDeletion(event.data)
        // A GET also confirms unknown operations and includes retry checkpoints.
        void refreshDevices(true)
      } else if (event.event === 'device_status' || event.event === 'qr_code') {
        // A read started before a scan/expiry may still contain the old QR.
        void refreshDevices(true)
      }
    })
    return () => { window.clearInterval(interval); unsubscribe() }
  }, [ready, scope, refreshDevices, recordDeletion])

  // All mutually exclusive actions share the same per-device guard, including
  // the time spent verifying a lost response. Other devices stay usable.
  const beginAction = (id: string, action: Action) => {
    if (!ready || scope !== getAuthScope() || requests.current.has(id)) return
    const session = generation.current
    const controller = new AbortController()
    requests.current.set(id, { action, controller })
    setActions(previous => new Map(previous).set(id, action))
    setFailures(previous => {
      if (!previous.has(id)) return previous
      const next = new Map(previous)
      next.delete(id)
      return next
    })
    const current = () => session === generation.current && scope === getAuthScope() && requests.current.get(id)?.controller === controller
    const timeout = window.setTimeout(() => controller.abort(),
      action === 'connect' || action === 'reset' ? 30_000 : DEVICE_REQUEST_TIMEOUT)
    const finish = async () => {
      window.clearTimeout(timeout)
      if (!current()) return false
      // A newer WebSocket notification or another row can supersede this read.
      // In that case join its replacement before re-enabling the controls.
      let read = refreshDevices(true)
      while (!await read && current() && fetchPromise.current && fetchPromise.current !== read) {
        read = fetchPromise.current
      }
      if (!current()) return false
      requests.current.delete(id)
      setActions(previous => {
        const next = new Map(previous)
        next.delete(id)
        return next
      })
      return true
    }
    const headers = { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }
    return { current, finish, headers, signal: controller.signal }
  }

  const connectDevice = async (id: string, created?: T, reset = false) => {
    const device = created ?? findDevice(id)
    if (!device || device.id !== id || device.provider === 'whatsapp_cloud_api' || isDeviceDeleting(device)) return
    if (!created && (error || device.status === 'connecting' || (!reset && device.status === 'connected'))) return
    const request = beginAction(id, reset ? 'reset' : 'connect')
    if (!request) return
    if (created) {
      // A 201 is authoritative, even if /connect fails or the previous list
      // read has yet to finish. Retry against the same row, never POST it again.
      fetchController.current?.abort()
      fetchSequence.current += 1
      setDevices(previous => previous.some(d => d.id === id) ? previous : [...previous, created])
      setLoading(false)
    }
    const { headers, signal, current, finish } = request
    let failure = ''
    let relinkRequired = false
    let resetting = reset
    try {
      if (reset) {
        const response = await fetch(`/api/devices/${id}/reset`, { method: 'POST', headers, signal })
        const data = await response.json()
        const latest = findDevice(id)
        if (!current() || signal.aborted || !response.ok || !data.success || !latest || isDeviceDeleting(latest)) throw new Error()
        resetting = false
        setDevices(previous => previous.map(row => row.id === id && !isDeviceDeleting(row)
          ? { ...row, status: 'disconnected', jid: '', phone: '', qr_code: null } : row))
      }
      const response = await fetch(`/api/devices/${id}/connect`, { method: 'POST', headers, signal })
      const data = await response.json()
      if (!response.ok || !data.success) {
        relinkRequired = response.status === 409 && data.code === 'whatsapp_relink_required'
        failure = relinkRequired
          ? 'La sesión anterior de WhatsApp ya no está disponible. Para continuar, vuelve a vincular el teléfono con un nuevo código QR.'
          : deviceConnectionFailure(response.status)
      }
    } catch {
      relinkRequired = resetting
      failure = resetting ? 'No se pudo confirmar el cierre de la sesión anterior. Vuelve a intentarlo.'
        : 'No pudimos confirmar la conexión. Vuelve a intentarlo.'
    }
    if (await finish()) return { failure, relinkRequired, resetFailed: resetting }
  }

  const requestRemoval = async (id: string, action: ActionFailure['action']) => {
    const device = findDevice(id)
    if (error || !device || device.provider === 'whatsapp_cloud_api') return false
    if (action === 'disconnect' && device.status !== 'connected') return false
    const deletion = action === 'retry' ? device.deletion : null
    if (action === 'retry' ? !canRetryDeletion(deletion) : isDeviceDeleting(device)) return false
    const request = beginAction(id, action)
    if (!request) return false
    const { headers, signal, current, finish } = request
    const disconnect = action === 'disconnect'
    let message = disconnect ? 'No se pudo confirmar la desconexión.'
      : deletion ? 'No se pudo confirmar el reintento.' : 'No se pudo confirmar la eliminación.'
    let retryable = true
    try {
      const url = `/api/devices/${id}`
      const response = deletion
        ? await fetch(`${url}/deletion/retry`, {
            method: 'POST', headers: { ...headers, 'Content-Type': 'application/json' }, signal,
            body: JSON.stringify({ operation_id: deletion.operation_id, attempts: deletion.attempts }),
          })
        : disconnect ? await fetch(`${url}/disconnect`, { method: 'POST', headers, signal })
          : await fetch(url, { method: 'DELETE', headers, signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return false
      if (signal.aborted) throw new Error()
      if (!response.ok || !data.success) {
        if (response.status === 401 || response.status === 403) {
          message = 'Revisa tus permisos para administrar este dispositivo.'
          retryable = false
        } else if (response.status === 503 && data.code === 'device_lifecycle_busy') {
          message = disconnect ? 'No se pudo desconectar el dispositivo.' : 'No se pudo eliminar el dispositivo.'
        } else if (response.status === 409 && data.code === 'device_session_identity_conflict') {
          message = 'La sesión cambió. Revisa el dispositivo antes de continuar.'
          retryable = false
        }
        throw new Error()
      }
      if (disconnect) return true
      if (data.device_id !== id || !data.operation_id) throw new Error()
      if (deletion) {
        // Retry acknowledgement cannot advance the attempt counter. Wait for GET.
        if (response.status !== 202 || data.operation_id !== deletion.operation_id || data.deletion_status !== 'pending') {
          throw new Error()
        }
        return true
      }
      const result = data as DeviceDeletionResult
      if (!(response.status === 202 && result.deletion_status === 'pending') &&
          !(response.status === 200 && result.deletion_status === 'completed')) throw new Error()
      recordDeletion(result, true)
      return true
    } catch {
      if (current()) setFailures(previous => new Map(previous).set(id, {
        action, message, retryable, operation: deletion?.operation_id, attempts: deletion?.attempts,
      }))
      return false
    } finally {
      await finish()
    }
  }
  const visible = ready && stateScope.current === scope
  return {
    scope, findDevice,
    devices: visible ? devices : [], setDevices, loading: visible && loading, setLoading,
    error: visible ? error : '', stale: visible && Boolean(error),
    actions: visible ? actions : new Map<string, Action>(),
    failures: visible ? failures : new Map<string, ActionFailure>(),
    connectDevice, refreshDevices,
    disconnectDevice: (id: string) => requestRemoval(id, 'disconnect'),
    deleteDevice: (id: string) => requestRemoval(id, 'delete'),
    retryDeletion: (id: string) => requestRemoval(id, 'retry'),
    checkDevices: () => refreshDevices(true),
    lastDeletion: visible ? lastDeletion : null,
    total: visible ? devices.length : 0,
  }
}
