'use client'

import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { deviceConnectionFailure } from './deviceAdministration'
import { applyDeviceDeletionResult, canConfirmUnlinked, canRetryDeletion, isDeviceDeleting, isLocalDeletionResult } from './deviceLifecycle'

const DEVICE_REQUEST_TIMEOUT = 20_000

export function useDeviceAdministration<T extends Device>(enabled: boolean, adminAccountId?: string) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const ready = enabled && !isAuthIdentityChanging(scope)
  const [devices, setDevices] = useState<T[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [mutationError, setMutationError] = useState<{ id: string; message: string; operation?: string; attempts?: number; confirmation?: boolean } | null>(null)
  const [lastDeletion, setLastDeletion] = useState<DeviceDeletionResult | null>(null)
  const [pendingIds, setPendingIds] = useState<Set<string>>(new Set())
  const [connectingIds, setConnectingIds] = useState<Set<string>>(new Set())
  const connectControllers = useRef(new Map<string, AbortController>())
  const stateScope = useRef(scope)
  const generation = useRef(0)
  const fetchSequence = useRef(0)
  const fetchController = useRef<AbortController | null>(null)
  const fetchPromise = useRef<Promise<boolean> | null>(null)
  const deleteControllers = useRef(new Map<string, AbortController>())
  const confirmableRows = useRef<T[]>([])

  // A dialog or callback retained across a refresh must never submit a
  // different attempt, device or account using the old confirmation.
  useLayoutEffect(() => {
    confirmableRows.current = ready && stateScope.current === scope && !error
      ? devices.filter(row => canConfirmUnlinked(row, adminAccountId)) : []
    return () => { confirmableRows.current = [] }
  }, [ready, scope, error, devices, adminAccountId])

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
    let timedOut = false
    const timeout = window.setTimeout(() => {
      timedOut = true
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
      setDevices(rows)
      // A lost response may already have been committed. Do not keep a
      // conflicting error on screen after a polling or WebSocket update.
      setMutationError(previous => {
        if (!previous) return null
        const row = rows.find(item => item.id === previous.id)
        if (!row) return null
        if (!previous.operation) return isDeviceDeleting(row) ? null : previous
        if (previous.confirmation) return row.deletion?.operation_id === previous.operation ? previous : null
        return row.deletion?.operation_id === previous.operation && row.deletion.attempts === previous.attempts &&
          canRetryDeletion(row.deletion) ? previous : null
      })
      setError('')
      return true
    } catch (reason) {
      if (current() && !timedOut) setError(reason instanceof Error ? reason.message : 'No se pudieron cargar los dispositivos')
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
  }, [ready, scope])

  useEffect(() => {
    stateScope.current = scope
    generation.current += 1
    setDevices([])
    setPendingIds(new Set())
    setConnectingIds(new Set())
    setError('')
    setMutationError(null)
    setLastDeletion(null)
    setLoading(ready)
    if (ready) void refreshDevices()
    return () => {
      generation.current += 1
      fetchController.current?.abort()
      connectControllers.current.forEach(controller => controller.abort())
      connectControllers.current.clear()
      deleteControllers.current.forEach(controller => controller.abort())
      deleteControllers.current.clear()
    }
  }, [scope, ready, refreshDevices])

  useEffect(() => {
    if (!ready) return
    const interval = window.setInterval(() => { void refreshDevices() }, 5000)
    const unsubscribe = subscribeWebSocket(value => {
      if (scope !== getAuthScope() || isAuthIdentityChanging()) return
      const event = value as { event?: string; data?: DeviceDeletionResult }
      if (event.event === 'device_deletion' && event.data?.device_id && event.data.operation_id && ['pending', 'completed'].includes(event.data.deletion_status)) {
        const result = event.data
        setDevices(previous => applyDeviceDeletionResult(previous, result))
        if (result.deletion_status === 'completed') setLastDeletion(result)
        // GET also confirms unknown operations and contains retry/phase checkpoints.
        fetchController.current?.abort()
        void refreshDevices()
      } else if (event.event === 'device_status' || event.event === 'qr_code') {
        // A read started before a scan/expiry may still contain the old QR.
        void refreshDevices(true)
      }
    })
    return () => { window.clearInterval(interval); unsubscribe() }
  }, [ready, scope, refreshDevices])

  const connectDevice = async (id: string, created?: T) => {
    if (!ready || scope !== getAuthScope() || connectControllers.current.has(id) || deleteControllers.current.has(id)) return
    const device = created ?? devices.find(item => item.id === id)
    if (!device || device.id !== id || device.provider === 'whatsapp_cloud_api' || isDeviceDeleting(device)) return
    if (created) {
      // A 201 is authoritative, even if /connect fails or the previous list
      // read has yet to finish. Retry against the same row, never POST it again.
      fetchController.current?.abort()
      fetchSequence.current += 1
      setDevices(previous => previous.some(d => d.id === id) ? previous : [...previous, created])
      setLoading(false)
    }
    const session = generation.current
    const controller = new AbortController()
    connectControllers.current.set(id, controller)
    setConnectingIds(new Set(connectControllers.current.keys()))
    const current = () => session === generation.current && scope === getAuthScope() && connectControllers.current.get(id) === controller
    const timeout = window.setTimeout(() => controller.abort(), 30000)
    let failure = ''
    let relinkRequired = false
    try {
      const response = await fetch(`/api/devices/${id}/connect`, {
        method: 'POST', headers: { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }, signal: controller.signal,
      })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success) {
        relinkRequired = response.status === 409 && data.code === 'whatsapp_relink_required'
        failure = relinkRequired
          ? 'La sesión anterior de WhatsApp ya no está disponible. Para continuar, vuelve a vincular el teléfono con un nuevo código QR.'
          : deviceConnectionFailure(response.status)
      }
    } catch {
      failure = 'No pudimos confirmar la conexión. Comprueba tu acceso a internet y vuelve a intentarlo.'
    } finally {
      window.clearTimeout(timeout)
    }
    if (!current()) return
    // The server may have committed a transition even after a network failure.
    await refreshDevices(true)
    if (!current()) return
    connectControllers.current.delete(id)
    setConnectingIds(new Set(connectControllers.current.keys()))
    return { failure, relinkRequired }
  }

  const requestDeletion = async (id: string, action: 'delete' | 'retry' | 'confirm-unlinked', target?: T) => {
    if (!ready || scope !== getAuthScope() || deleteControllers.current.has(id)) return false
    const device = devices.find(row => row.id === id)
    if (!device || device.provider === 'whatsapp_cloud_api') return false
    const confirmation = action === 'confirm-unlinked'
    const deletion = action === 'delete' ? null : device.deletion
    if (action === 'delete' && isDeviceDeleting(device)) return false
    if (action === 'retry' && (error || !canRetryDeletion(deletion))) return false
    if (confirmation && (target !== device || !deletion || !confirmableRows.current.includes(device))) return false
    const controller = new AbortController()
    const session = generation.current
    const current = () => session === generation.current && scope === getAuthScope() && deleteControllers.current.get(id) === controller
    deleteControllers.current.set(id, controller)
    // An already-started GET must not resurrect a row after a committed delete.
    fetchController.current?.abort()
    fetchSequence.current += 1
    setPendingIds(new Set(deleteControllers.current.keys()))
    setMutationError(null)
    const timeout = window.setTimeout(() => controller.abort(), DEVICE_REQUEST_TIMEOUT)
    const failure = confirmation ? 'No se pudo confirmar el retiro de Clarín. Comprueba el estado antes de volver a intentarlo'
      : action === 'retry' ? 'No se pudo confirmar el reintento. Comprueba el estado en unos instantes'
      : 'No se pudo confirmar la eliminación. Comprueba el estado antes de volver a intentarlo'
    let message = failure
    try {
      const headers = { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }
      const response = deletion
        ? await fetch(`/api/devices/${id}/deletion/${action}`, {
            method: 'POST', headers: { ...headers, 'Content-Type': 'application/json' }, signal: controller.signal,
            body: JSON.stringify({ operation_id: deletion.operation_id, attempts: deletion.attempts, ...(confirmation && { confirmed_unlinked: true }) }),
          })
        : await fetch(`/api/devices/${id}`, { method: 'DELETE', headers, signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return false
      if (controller.signal.aborted) throw new Error(failure)
      if (!response.ok || !data.success) {
        if (response.status === 401 || response.status === 403) message = 'Revisa tus permisos para eliminar dispositivos'
        else if (deletion && [404, 409].includes(response.status)) message = 'La eliminación cambió. Comprueba el estado actual'
        else if (!deletion && typeof data.error === 'string') message = data.error
        throw new Error(message)
      }
      if (data.device_id !== id || !data.operation_id) throw new Error(failure)
      if (confirmation) {
        if (response.status !== 200 || data.success !== true || !deletion || !isLocalDeletionResult(data, id, deletion.operation_id)) {
          throw new Error(failure)
        }
      } else if (deletion) {
        // Requeue acknowledges this request, not the outcome. The subsequent
        // GET or a completion event owns all visible state and counters.
        if (response.status !== 202 || data.operation_id !== deletion.operation_id || data.deletion_status !== 'pending') {
          throw new Error(failure)
        }
        return true
      }
      const result = data as DeviceDeletionResult
      if (!['pending', 'completed'].includes(result.deletion_status)) throw new Error(failure)
      setDevices(previous => applyDeviceDeletionResult(previous, result, action === 'delete'))
      setLastDeletion(previous => previous?.operation_id === result.operation_id && previous.deletion_status === 'completed' ? previous : result)
      return true
    } catch {
      if (current()) setMutationError({ id, message, operation: deletion?.operation_id, attempts: deletion?.attempts, confirmation })
      return false
    } finally {
      window.clearTimeout(timeout)
      if (current()) {
        // A 202, timeout or conflict can all precede a newer server state.
        // Never start another retry based on the pre-request attempt count.
        const refresh = refreshDevices(true)
        if (deletion) await refresh
      }
      if (current()) {
        deleteControllers.current.delete(id)
        setPendingIds(new Set(deleteControllers.current.keys()))
      }
    }
  }
  const visible = ready && stateScope.current === scope
  return {
    scope,
    devices: visible ? devices : [], setDevices, loading: visible && loading, setLoading, error: visible ? error || mutationError?.message || '' : '', stale: visible && Boolean(error),
    connectingIds: visible ? connectingIds : new Set<string>(), connectDevice,
    pendingIds: visible ? pendingIds : new Set<string>(), refreshDevices,
    deleteDevice: (id: string) => requestDeletion(id, 'delete'),
    retryDeletion: (id: string) => requestDeletion(id, 'retry'),
    confirmUnlinked: (target: T) => requestDeletion(target.id, 'confirm-unlinked', target),
    checkDevices: () => { setMutationError(null); return refreshDevices(true) },
    lastDeletion: visible ? lastDeletion : null,
    total: visible ? devices.length : 0, available: visible ? devices.filter(device => !isDeviceDeleting(device)).length : 0,
  }
}
