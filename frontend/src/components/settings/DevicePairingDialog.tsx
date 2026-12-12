import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Clock3, Loader2, QrCode, RefreshCw, TriangleAlert, X } from 'lucide-react'
import { deviceConnectionPhase, type PairingDevice } from './deviceAdministration'

interface PairingDialogProps {
  device: PairingDevice & { name: string }
  created: boolean
  pending: boolean
  relinkRequired?: boolean
  failure: string
  stale: boolean
  onClose: () => void
  onRetry: () => void
  onRefresh: () => Promise<void>
}

export default function DevicePairingDialog({ device, created, pending, relinkRequired, failure, stale, onClose, onRetry, onRefresh }: PairingDialogProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const [hasCode, setHasCode] = useState(false)
  const [slow, setSlow] = useState(false)
  const [refreshing, setRefreshing] = useState(false)
  const phase = deviceConnectionPhase(device)
  const scan = phase === 'scan' && !stale
  const ended = !pending && phase === 'disconnected'
  const checkStatus = stale || (!scan && !ended && (slow || Boolean(failure)))
  const reconnecting = hasCode || phase === 'reconnecting' || (pending && device.jid)
  const title = scan ? 'Escanea el código QR'
    : checkStatus ? 'Comprueba la conexión'
      : ended ? (relinkRequired ? 'Vuelve a vincular el teléfono' : failure ? 'No se pudo conectar' : 'La vinculación terminó')
        : hasCode ? 'Verificando la vinculación' : reconnecting ? 'Reconectando con WhatsApp' : 'Preparando el código QR'

  useEffect(() => {
    const dialog = ref.current!
    const previous = document.activeElement
    dialog.showModal()
    return () => {
      dialog.close()
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus()
    }
  }, [])

  useEffect(() => {
    if (phase === 'scan') setHasCode(true)
    if (phase === 'disconnected') setHasCode(false)
    setSlow(false)
    if (phase === 'scan' || (phase === 'disconnected' && !pending)) return
    const timer = window.setTimeout(() => setSlow(true), 15000)
    return () => window.clearTimeout(timer)
  }, [phase, pending])

  const refresh = async () => {
    setRefreshing(true)
    try { await onRefresh() } finally { setRefreshing(false) }
  }
  return createPortal(
    <dialog ref={ref} aria-labelledby="pairing-title" aria-describedby="pairing-device"
      onCancel={event => { event.preventDefault(); onClose() }}
      className="m-auto max-h-[calc(100dvh-2rem)] w-[min(27rem,calc(100vw-2rem))] max-w-none overflow-y-auto overscroll-contain rounded-3xl border border-slate-200 bg-white p-0 text-slate-900 shadow-2xl backdrop:bg-slate-950/45 backdrop:backdrop-blur-sm">
      <header className="flex items-start gap-3 border-b border-slate-100 py-4 pl-5 pr-3">
        <div className="min-w-0 flex-1">
          <h2 id="pairing-title" aria-live="polite" className="text-lg font-semibold">{title}</h2>
          <p id="pairing-device" className="mt-0.5 break-words text-sm text-slate-600">
            {created && <span className="font-medium text-emerald-700">Dispositivo creado · </span>}{device.name}
          </p>
        </div>
        <button type="button" aria-label="Cerrar" onClick={onClose} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600"><X className="h-5 w-5" /></button>
      </header>
      <div className="space-y-4 p-5 text-sm leading-relaxed text-slate-700">
        {scan ? (
          <>
            <div className="mx-auto w-fit rounded-2xl border border-slate-200 bg-white p-1.5">
              <img src={device.qr_code!} width={256} height={256} alt="Código QR de WhatsApp" className="h-auto max-w-full" />
            </div>
            <ol className="list-decimal space-y-1 pl-5 marker:font-semibold marker:text-emerald-700">
              <li>Abre WhatsApp en el teléfono que quieres vincular.</li>
              <li>En el menú o en Configuración, pulsa <strong>Dispositivos vinculados</strong>.</li>
              <li>Toca <strong>Vincular un dispositivo</strong> y escanea este código.</li>
            </ol>
            <p className="flex items-center gap-2 rounded-xl bg-emerald-50 px-3 py-2 text-xs font-medium text-emerald-800">
              <QrCode className="h-4 w-4 shrink-0" /> Esperando el escaneo. No compartas este código.
            </p>
          </>
        ) : checkStatus || ended ? (
          <>
            <div role="alert" className="flex items-start gap-2 rounded-xl bg-amber-50 p-3 text-amber-900">
              {failure || stale ? <TriangleAlert className="mt-0.5 h-5 w-5 shrink-0" /> : <Clock3 className="mt-0.5 h-5 w-5 shrink-0" />}
              <p>{checkStatus ? (stale ? 'No pudimos actualizar el estado del dispositivo. Compruébalo antes de continuar.' : 'WhatsApp está tardando más de lo habitual. Comprueba si la conexión sigue en curso.')
                : failure || 'El código caducó o se interrumpió la conexión. Vuelve a intentarlo con este mismo dispositivo.'}</p>
            </div>
            <button type="button" disabled={refreshing} onClick={checkStatus ? refresh : onRetry}
              className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-xl bg-emerald-700 px-4 font-semibold text-white hover:bg-emerald-800 disabled:opacity-60">
              <RefreshCw className={`h-4 w-4 ${refreshing ? 'motion-safe:animate-spin' : ''}`} />
              {checkStatus ? (refreshing ? 'Actualizando…' : 'Actualizar estado') : relinkRequired ? 'Re-vincular' : 'Reintentar conexión'}
            </button>
          </>
        ) : (
          <div className="flex items-center gap-3 py-4" role="status">
            <Loader2 className="h-6 w-6 shrink-0 text-emerald-700 motion-safe:animate-spin" />
            {reconnecting ? 'Comprobando la sesión del teléfono…' : 'En unos instantes aparecerá aquí el código para escanear con tu teléfono.'}
          </div>
        )}
      </div>
    </dialog>, document.body,
  )
}
