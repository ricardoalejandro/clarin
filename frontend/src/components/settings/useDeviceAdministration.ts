'use client'

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import type { Device, DeviceDeletionResult } from '@/types/chat'
import { deviceConnectionFailure } from './deviceAdministration'
import { applyDeviceDeletionResult, isDeviceDeleting } from './deviceLifecycle'

export function useDeviceAdministration<T extends Device>(enabled: boolean) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const ready = enabled && !isAuthIdentityChanging(scope)
  const [devices, setDevices] = useState<T[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [mutationError, setMutationError] = useState('')
  const [lastDeletion, setLastDeletion] = useState<DeviceDeletionResult | null>(null)
  const [pendingIds, setPendingIds] = useState<Set<string>>(new Set())
  const [connectingIds, setConnectingIds] = useState<Set<string>>(new Set())
  const connectControllers = useRef(new Map<string, AbortController>())
  const stateScope = useRef(scope)
  const generation = useRef(0)
  const fetchSequence = useRef(0)
  const fetchController = useRef<AbortController | null>(null)
  const fetchPromise = useRef<Promise<void> | null>(null)
  const deleteControllers = useRef(new Map<string, AbortController>())

  const refreshDevices = useCallback(async (fresh = false) => {
    if (!ready || scope !== getAuthScope()) return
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
        setError('La carga de dispositivos tardó demasiado. Comprueba la conexión y pulsa Reintentar')
        setLoading(false)
      }
    }, 20000)
    const operation = (async () => { try {
      const response = await fetch('/api/devices', { headers: { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }, signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudieron cargar los dispositivos')
      setDevices(Array.isArray(data.devices) ? data.devices : [])
      setError('')
    } catch (reason) {
      if (current() && !timedOut) setError(reason instanceof Error ? reason.message : 'No se pudieron cargar los dispositivos')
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
    setMutationError('')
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

  const deleteDevice = async (id: string) => {
    if (!ready || scope !== getAuthScope() || deleteControllers.current.has(id)) return false
    const controller = new AbortController()
    const session = generation.current
    const current = () => !controller.signal.aborted && session === generation.current && scope === getAuthScope()
    deleteControllers.current.set(id, controller)
    // An already-started GET must not resurrect a row after a committed delete.
    fetchController.current?.abort()
    fetchSequence.current += 1
    setPendingIds(new Set(deleteControllers.current.keys()))
    setMutationError('')
    try {
      const response = await fetch(`/api/devices/${id}`, { method: 'DELETE', headers: { Authorization: `Bearer ${localStorage.getItem('token') || ''}` }, signal: controller.signal })
      const data = await response.json().catch(() => ({}))
      if (!current()) return false
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo eliminar el dispositivo')
      const result = data as DeviceDeletionResult
      if (result.device_id !== id || !result.operation_id || !['pending', 'completed'].includes(result.deletion_status)) throw new Error('No se pudo confirmar el estado de eliminación')
      setDevices(previous => applyDeviceDeletionResult(previous, result, true))
      setLastDeletion(previous => previous?.operation_id === result.operation_id && previous.deletion_status === 'completed' ? previous : result)
      void refreshDevices(true)
      return true
    } catch (reason) {
      if (current()) setMutationError(reason instanceof Error ? reason.message : 'No se pudo eliminar el dispositivo')
      return false
    } finally {
      if (deleteControllers.current.get(id) === controller) deleteControllers.current.delete(id)
      if (current()) setPendingIds(new Set(deleteControllers.current.keys()))
    }
  }
  const visible = ready && stateScope.current === scope
  return {
    scope,
    devices: visible ? devices : [], setDevices, loading: visible && loading, setLoading, error: visible ? mutationError || error : '', stale: visible && Boolean(error),
    connectingIds: visible ? connectingIds : new Set<string>(), connectDevice,
    pendingIds: visible ? pendingIds : new Set<string>(), refreshDevices, deleteDevice,
    lastDeletion: visible ? lastDeletion : null,
    total: visible ? devices.length : 0, available: visible ? devices.filter(device => !isDeviceDeleting(device)).length : 0,
  }
}
