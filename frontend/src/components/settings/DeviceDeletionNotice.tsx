import { Loader2, RotateCcw } from 'lucide-react'
import type { DeviceDeletionStatus } from '@/types/chat'
import { canRetryDeletion } from './deviceLifecycle'

export function DeviceActionError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-amber-900">
      <span>{message}</span>
      {onRetry && (
        <button type="button" onClick={onRetry}
          className="inline-flex min-h-11 items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 font-semibold text-slate-700 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-emerald-600">
          <RotateCcw className="h-4 w-4" aria-hidden="true" />Reintentar
        </button>
      )}
    </div>
  )
}

interface Props {
  deletion?: DeviceDeletionStatus | null
  pending: boolean
  stale: boolean
  failure?: { message: string; retryable: boolean }
  onRetry: () => void
}

export function DeviceDeletionNotice({ deletion, pending, stale, failure, onRetry }: Props) {
  if (stale) return null
  if (!pending && (canRetryDeletion(deletion) || deletion?.state === 'paused')) {
    return (
      <DeviceActionError
        message={failure?.message || 'No se pudo eliminar el dispositivo.'}
        onRetry={canRetryDeletion(deletion) && failure?.retryable !== false ? onRetry : undefined}
      />
    )
  }
  return (
    <span role="status" aria-label="Eliminando dispositivo" className="inline-flex h-11 w-11 items-center justify-center text-slate-500">
      <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />
    </span>
  )
}
