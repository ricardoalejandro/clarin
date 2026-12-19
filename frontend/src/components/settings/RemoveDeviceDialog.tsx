import { useEffect, useRef } from 'react'
import { RefreshCw } from 'lucide-react'
import { DEVICE_DELETION_CONFIRMATION } from './deviceAdministration'

type Props = { name: string; onCancel: () => void; onRemove: () => void; onRelink?: () => void }
export default function RemoveDeviceDialog({name,onCancel,onRemove,onRelink}: Props) {
  const ref = useRef<HTMLDialogElement>(null)
  useEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  },[])
  return <dialog ref={ref} aria-labelledby="remove-device-title" aria-describedby="remove-device-risk" onCancel={onCancel}
    className="m-auto w-[min(27rem,94vw)] rounded-2xl bg-white p-5 shadow-xl backdrop:bg-slate-950/40">
    <h2 id="remove-device-title" className="break-words text-base font-semibold text-slate-900">¿Eliminar {name}?</h2>
    <p className="mt-2 text-sm text-slate-700">Si perdiste la conexión, puedes volver a vincular este dispositivo desde una computadora y escanear el nuevo código QR.</p>
    {onRelink && <button type="button" onClick={onRelink} className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-xl bg-emerald-700 px-3 text-sm font-semibold text-white hover:bg-emerald-800">
      <RefreshCw className="h-4 w-4" aria-hidden />Volver a vincular
    </button>}
    <p id="remove-device-risk" className="mt-4 text-sm text-slate-600">{DEVICE_DELETION_CONFIRMATION}</p>
    <div className="mt-4 flex flex-wrap justify-end gap-2">
      <button type="button" onClick={onCancel} className="min-h-11 rounded-xl px-3 text-sm font-medium text-slate-700 hover:bg-slate-100">Cancelar</button>
      <button type="button" onClick={onRemove} className="min-h-11 rounded-xl px-3 text-sm font-medium text-red-700 hover:bg-red-50">Eliminar dispositivo</button>
    </div>
  </dialog>
}
