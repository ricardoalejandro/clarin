import { useEffect, useRef } from 'react'
import { RefreshCw } from 'lucide-react'
import { useMCPDeviceImpact } from './MCPDeviceImpact'
import { DEVICE_DELETION_CONFIRMATION } from './deviceAdministration'

type Props = { name: string; deviceId: string; mcpScope?: string; onCancel: () => void; onRemove: () => void; onRelink?: () => void }
export default function RemoveDeviceDialog({name,deviceId,mcpScope,onCancel,onRemove,onRelink}: Props) {
  const impact = useMCPDeviceImpact(mcpScope, deviceId)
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
    {impact === undefined ? <p className="mt-2 text-sm text-slate-600" role="status">Comprobando conexiones MCP…</p>
      : impact === null ? <p role="alert" className="mt-2 text-sm text-amber-900">No pudimos comprobar qué conexiones dependen del equipo. Revisa Conexiones MCP antes de eliminarlo.</p>
      : impact.length > 0 && <div role="note" className="mt-3 rounded-xl bg-amber-50 p-3 text-sm text-amber-950">
        <p>Estas conexiones MCP dejarán de usar la línea. Revisa las entregas y los avisos pendientes o en curso antes de continuar.</p>
        <ul className="mt-2 max-h-36 space-y-1 overflow-y-auto">
          {impact.map(item => <li key={item.client_id} className="break-words">
            <bdi className="font-semibold">{item.name}</bdi> · Entregas {item.deliveries} · Avisos {item.notices}
          </li>)}
        </ul>
        <p className="mt-2">Si vuelves a vincularla, revisa la conexión existente y vuelve a autorizar Dot.</p>
      </div>}
    <div className="mt-4 flex flex-wrap justify-end gap-2">
      <button type="button" onClick={onCancel} className="min-h-11 rounded-xl px-3 text-sm font-medium text-slate-700 hover:bg-slate-100">Cancelar</button>
      <button type="button" onClick={onRemove} disabled={impact === undefined} className="disabled:opacity-50 min-h-11 rounded-xl px-3 text-sm font-medium text-red-700 hover:bg-red-50">Eliminar dispositivo</button>
    </div>
  </dialog>
}
