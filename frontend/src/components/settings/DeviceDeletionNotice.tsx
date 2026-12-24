import { Loader2, RotateCcw } from 'lucide-react'
import type { DeviceDeletionStatus } from '@/types/chat'
import { canRetryDeletion } from './deviceLifecycle'

function RetryButton({ onRetry }: { onRetry: () => void }) {
  return (
    <button type="button" onClick={onRetry}
      className="inline-flex min-h-11 items-center gap-2 rounded-xl border border-slate-200 bg-white px-3 font-semibold text-slate-700 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-emerald-600">
      <RotateCcw className="h-4 w-4" aria-hidden="true" />Reintentar
    </button>
  )
}

export function DeviceActionError({ message, onRetry }: { message: string; onRetry?: () => void }) {
  return (
    <div role="alert" className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-xs text-amber-900">
      <span>{message}</span>
      {onRetry && <RetryButton onRetry={onRetry} />}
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
  if (!pending && !failure && deletion?.state === 'retrying' && deletion.next_retry_at) {
    return (
      <div className="flex min-w-0 flex-wrap items-center justify-end gap-x-3 gap-y-1 text-xs text-slate-600">
        <span role="status" className="max-w-64">
          {deletion.phase === 'remote_unlinked' && 'WhatsApp ya está desvinculado. '}
          Clarín volverá a intentarlo automáticamente.
        </span>
        {canRetryDeletion(deletion) && <RetryButton onRetry={onRetry} />}
      </div>
    )
  }
  if (!pending && (canRetryDeletion(deletion) || deletion?.state === 'paused')) {
    return (
      <DeviceActionError
        message={failure?.message || 'No se pudo eliminar el dispositivo.'}
        onRetry={canRetryDeletion(deletion) && failure?.retryable !== false ? onRetry : undefined}
      />
    )
  }
  const progress = pending || !deletion
    ? 'Procesando solicitud'
    : deletion.state !== 'working'
      ? 'Solicitud recibida'
      : deletion.phase === 'pending' ? 'Desvinculando WhatsApp' : 'Finalizando en Clarín'
  return (
    <span role="status" aria-label="Eliminando dispositivo" className="inline-flex min-h-11 items-center gap-2 text-xs text-slate-600">
      <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden="true" />
      {progress}
    </span>
  )
}
