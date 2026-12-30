'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { api } from '@/lib/api'
import { botOptions, type useBotWorkspace } from './useBotWorkspace'
import { caseListValid, type CaseInput, type CaseList } from './trialQuality'

export type CaseScope = {
  account: string
  user: string
  bot: string
  suspended?: boolean
  onAccessFailure: ReturnType<typeof useBotWorkspace>['accessFailure']
}
type Change = { add: CaseInput } | { remove: string }

export function useQualityCases({ account, user, bot, suspended, onAccessFailure }: CaseScope) {
  const [list, setList] = useState<CaseList>()
  const [pending, setPending] = useState<'read' | 'write' | undefined>('read')
  const [failure, setFailure] = useState('')
  const active = useRef<AbortController | null>(null)

  const request = useCallback(async (change?: Change) => {
    if (active.current || suspended) return
    if (!account || !user || !/^[a-zA-Z0-9_-]{1,64}$/.test(bot)) {
      setFailure('No se pudo comprobar el agente. Actualiza los datos.')
      setPending(undefined)
      return
    }
    const task = new AbortController()
    active.current = task
    const timeout = window.setTimeout(() => task.abort(), 15000)
    const url = '/api/ai-bots/' + bot + '/quality-cases'
    const options = { ...botOptions(account, user), signal: task.signal }
    const live = () => active.current === task && !task.signal.aborted
    const unverified = change
      ? 'No pudimos confirmar el cambio. Actualiza la lista antes de volver a intentarlo.'
      : 'No pudimos cargar los casos. Vuelve a intentarlo.'
    const fail = () => {
      setList(undefined)
      setFailure(unverified)
    }
    setPending(change ? 'write' : 'read')
    setFailure('')
    try {
      let res = change && 'add' in change
        ? await api<CaseList>(url, { ...options, method: 'POST', body: JSON.stringify(change.add) })
        : change
          ? await api<CaseList>(url + '/' + change.remove, { ...options, method: 'DELETE' })
          : await api<CaseList>(url, options)
      if (!live() || onAccessFailure(res, { action: 'cases' })) return
      if (change && res.status === 400) {
        setFailure('Usa una pregunta ficticia de hasta 600 caracteres, sin teléfonos, correos ni claves.')
        return
      }
      // Reconcile a concurrent edit with a read only. Do not repeat a write.
      const conflict = !!change && res.status === 409
      if (conflict) {
        res = await api<CaseList>(url, options)
        if (!live() || onAccessFailure(res, { action: 'cases' })) return
      }
      const data = res.data
      if (!res.success || !caseListValid(data, account, bot) ||
          (change && !conflict && ('add' in change
            ? !data.cases.some(row => row.question === change.add.question && row.expected === change.add.expected)
            : data.cases.some(row => row.id === change.remove)))) {
        fail()
        return
      }
      setList(data)
      if (conflict) {
        setFailure('La lista cambió. Revisa los casos actualizados.')
        return
      }
      return data
    } catch {
      if (live()) fail()
    } finally {
      window.clearTimeout(timeout)
      if (active.current === task) {
        if (task.signal.aborted) fail()
        active.current = null
        setPending(undefined)
      }
    }
  }, [account, user, bot, suspended, onAccessFailure])

  useEffect(() => {
    if (suspended) {
      setList(undefined)
      setPending(undefined)
      return
    }
    void request()
    return () => {
      active.current?.abort()
      active.current = null
    }
  }, [request, suspended])

  return { list, pending, failure, request, clearFailure: () => setFailure('') }
}
