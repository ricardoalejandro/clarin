import { useEffect, useId, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { Check, CircleAlert, Clock3, RefreshCw, RotateCcw, Smartphone, Unlink } from 'lucide-react'
import type { Device } from '@/types/chat'
import { canRetryDeletion, deviceDeletionView } from './deviceLifecycle'

type Props = {
  device: Device
  pending: boolean
  stale: boolean
  onCheck: () => Promise<boolean>
  onRetry: () => Promise<boolean>
  onConfirmUnlinked?: () => Promise<boolean>
}

function UnlinkedDeviceAction({ device, onConfirm }: { device: Device; onConfirm: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const title = useId()
  const summary = useId()
  const [open, setOpen] = useState(false)
  const [checked, setChecked] = useState(false)
  useEffect(() => {
    if (!open) return
    const modal = dialog.current!
    const previous = trigger.current
    modal.showModal()
    return () => {
      modal.close()
      if (previous?.isConnected) previous.focus()
    }
  }, [open])

  return <>
    <button type="button" ref={trigger} aria-haspopup="dialog" onClick={() => { setChecked(false); setOpen(true) }}
      className="inline-flex min-h-11 min-w-0 items-center justify-center gap-1.5 rounded-xl px-2 text-xs font-semibold text-slate-700 underline decoration-slate-300 underline-offset-4 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600">
      <Unlink aria-hidden="true" className="h-3.5 w-3.5 shrink-0" />
      Ya lo desvinculé en mi teléfono
    </button>
    {open && createPortal(
      <dialog ref={dialog} aria-labelledby={title} aria-describedby={summary}
        onCancel={event => { event.preventDefault(); setOpen(false) }}
        className="m-auto max-h-[calc(100dvh-2rem)] w-[min(28rem,calc(100vw-2rem))] max-w-none overflow-y-auto overscroll-contain rounded-3xl border border-slate-200 bg-white p-0 text-sm text-slate-700 shadow-2xl backdrop:bg-slate-950/45">
        <div className="space-y-3 p-5">
          <h2 id={title} className="text-lg font-semibold text-slate-900">Retirar dispositivo de Clarín</h2>
          <div id={summary} className="space-y-3 leading-relaxed">
            <div className="flex items-center gap-3 rounded-xl bg-slate-50 p-3">
              <Smartphone aria-hidden="true" className="h-5 w-5 shrink-0 text-slate-600" />
              <div className="min-w-0 [overflow-wrap:anywhere]">
                <p className="font-semibold text-slate-900">{device.name || 'WhatsApp Web'}</p>
                {device.phone && <p className="text-xs text-slate-600">{device.phone}</p>}
              </div>
            </div>
            <p>En el teléfono de esta línea, abre <strong>WhatsApp → Dispositivos vinculados</strong>. Si aún ves esta sesión, selecciónala y toca «Cerrar sesión». Si tienes dudas, cancela.</p>
            <p>Al retirar el dispositivo, Clarín borra la sesión guardada y libera una plaza. <strong>Conservamos los contactos y chats.</strong></p>
            <p className="text-xs text-amber-900">Esta acción no cierra la sesión en WhatsApp. Clarín no puede comprobar si ya la cerraste.</p>
          </div>
          <label className="flex min-h-11 cursor-pointer items-start gap-2.5 rounded-xl border border-slate-200 p-3 font-medium text-slate-900 focus-within:ring-2 focus-within:ring-emerald-600">
            <input className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700" type="checkbox" checked={checked} onChange={event => setChecked(event.target.checked)} />
            Confirmo que esta sesión ya no aparece en los dispositivos vinculados de mi teléfono.
          </label>
        </div>
        <div className="flex flex-wrap justify-end gap-2 border-t border-slate-100 px-5 py-3">
          <button type="button" onClick={() => setOpen(false)}
            className="min-h-11 rounded-xl px-3 font-medium text-slate-700 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-600">Cancelar</button>
          <button type="button" disabled={!checked} onClick={() => { if (checked) { setOpen(false); onConfirm() } }}
            className="min-h-11 rounded-xl bg-rose-700 px-3 font-semibold text-white hover:bg-rose-800 focus-visible:ring-2 focus-visible:ring-rose-700 focus-visible:ring-offset-2 disabled:bg-slate-100 disabled:text-slate-500">
            Retirar de Clarín
          </button>
        </div>
      </dialog>, document.body,
    )}
  </>
}

export function DeviceDeletionNotice({ device, pending, stale, onCheck, onRetry, onConfirmUnlinked }: Props) {
  const { deletion } = device
  const [checkState, setCheckState] = useState<'idle' | 'checking' | 'updated' | 'confirming'>('idle')
  const checking = checkState === 'checking'
  const confirming = checkState === 'confirming'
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
        {canRetryDeletion(deletion) && !confirming && (
          <button type="button" disabled={pending || checking || stale} onClick={() => { setCheckState('idle'); void onRetry() }}
            className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl bg-emerald-700 px-3 text-xs font-semibold text-white hover:bg-emerald-800 disabled:opacity-60">
            <RotateCcw aria-hidden="true" className={`h-3.5 w-3.5 shrink-0 ${pending ? 'motion-safe:animate-spin' : ''}`} />
            {pending ? 'Reintentando…' : 'Reintentar eliminación'}
          </button>
        )}
        {confirming && <span role="status" className="text-xs font-semibold text-slate-700">Retirando de Clarín…</span>}
        {onConfirmUnlinked && !pending && !stale && !checking && !confirming && (
          <UnlinkedDeviceAction
            key={JSON.stringify([device.id, device.account_id, device.name, device.phone, deletion?.operation_id, deletion?.attempts])}
            device={device}
            onConfirm={() => { setCheckState('confirming'); void onConfirmUnlinked().finally(() => setCheckState('idle')) }}
          />
        )}
      </div>
    </div>
  )
}
