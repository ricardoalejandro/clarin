import { useEffect, useState } from 'react'
import { Check, CircleAlert, Clock3, RefreshCw, RotateCcw } from 'lucide-react'
import type { DeviceDeletionStatus } from '@/types/chat'
import { canRetryDeletion, deviceDeletionView } from './deviceLifecycle'

type Props = {
  deletion?: DeviceDeletionStatus | null
  pending: boolean
  stale: boolean
  onCheck: () => Promise<boolean>
  onRetry: () => Promise<boolean>
}

export function DeviceDeletionNotice({ deletion, pending, stale, onCheck, onRetry }: Props) {
  const [checkState, setCheckState] = useState<'idle' | 'checking' | 'updated'>('idle')
  const checking = checkState === 'checking'
  const updated = checkState === 'updated' && !stale && !pending
  const CheckIcon = updated ? Check : RefreshCw
  const view = deviceDeletionView(deletion)
  const paused = deletion?.state === 'paused'
  const Icon = paused || stale ? CircleAlert : Clock3
  useEffect(() => {
    if (checkState !== 'updated') return
    const timeout = window.setTimeout(() => setCheckState('idle'), 2200)
    return () => window.clearTimeout(timeout)
  }, [checkState])
  const check = async () => {
    setCheckState('checking')
    setCheckState(await onCheck() ? 'updated' : 'idle')
  }

  return (
    <div className="mt-3 flex min-w-0 flex-wrap items-center gap-x-5 gap-y-2 rounded-xl bg-slate-50 px-3 py-2.5 md:mt-0 md:flex-[3_1_30rem]">
      <div className="min-w-0 flex-[1_1_17rem] text-xs leading-relaxed" role="status">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className={`inline-flex items-center gap-1.5 font-semibold ${paused || stale ? 'text-amber-800' : 'text-slate-800'}`}>
            <Icon aria-hidden="true" className="h-4 w-4 shrink-0" />
            {stale ? 'Estado sin actualizar' : view.status}
          </span>
          {view.detail && !stale && <span className="text-slate-600">{view.detail}</span>}
        </div>
        <p className="mt-1 text-slate-700">{stale ? 'Comprueba el estado antes de continuar.' : view.reason}</p>
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <button type="button" disabled={pending || checking} onClick={check}
          className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-100 disabled:opacity-60">
          <CheckIcon aria-hidden="true" className={`h-3.5 w-3.5 shrink-0 ${checking ? 'motion-safe:animate-spin' : ''}`} />
          <span aria-live="polite">{checking ? 'Comprobando…' : updated ? 'Estado actualizado' : 'Comprobar estado'}</span>
        </button>
        {canRetryDeletion(deletion) && (
          <button type="button" disabled={pending || checking || stale} onClick={() => { setCheckState('idle'); void onRetry() }}
            className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl bg-emerald-700 px-3 text-xs font-semibold text-white hover:bg-emerald-800 disabled:opacity-60">
            <RotateCcw aria-hidden="true" className={`h-3.5 w-3.5 shrink-0 ${pending ? 'motion-safe:animate-spin' : ''}`} />
            {pending ? 'Reintentando…' : 'Reintentar eliminación'}
          </button>
        )}
      </div>
    </div>
  )
}
