'use client'

import { useRef, useState } from 'react'
import { ExternalLink, KeyRound, Loader2, LockKeyhole, ShieldAlert, Unplug } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { button, input, Note, primary, quiet } from './BotFields'
import type { Snapshot } from './botStudio'

export function OpenAIKeyDialog({ snapshot, busy, error, onClose, onSave }: {
  snapshot: Snapshot; busy: boolean; error: string; onClose: () => void; onSave: (key?: string) => void
}) {
  const [remove, setRemove] = useState(false)
  const [valid, setValid] = useState(false)
  const [confirmed, setConfirmed] = useState(false)
  const field = useRef<HTMLInputElement>(null)
  const { state, encryption_ready: ready } = snapshot
  const count = state.bots.filter(bot => bot.publication?.active).length
  const replacing = state.configured
  const allowed = !busy && (remove || (ready && valid)) && (!replacing || confirmed)
  const changeMode = (next: boolean) => { setRemove(next); setConfirmed(false); setValid(false) }
  function submit() {
    if (!allowed) return
    if (remove) { onSave(); return }
    if (!field.current) return
    const key = field.current.value.trim()
    field.current.value = ''
    setValid(false)
    setConfirmed(false)
    onSave(key)
  }

  return <AdminFormDialog open size="role" title={remove ? 'Desconectar OpenAI' : 'OpenAI'} icon={remove ? Unplug : KeyRound} busy={busy}
    description={remove ? 'Se eliminará la clave que usan los asistentes de esta cuenta.' : 'Una clave de API para todos los asistentes de esta cuenta.'}
    initialFocusRef={field} onClose={onClose} bodyClassName="space-y-4"
    footer={<>
      <button type="button" className={quiet} disabled={busy} onClick={() => remove ? changeMode(false) : onClose()}>{remove ? 'Volver' : 'Cancelar'}</button>
      <button type="button" className={remove ? button + ' bg-rose-700 text-white hover:bg-rose-800' : primary} disabled={!allowed} onClick={submit}>
        {busy && <Loader2 size={16} className="motion-safe:animate-spin" />}
        {remove ? 'Eliminar clave' : replacing ? 'Reemplazar clave' : 'Guardar clave'}
      </button>
    </>}>
    {!remove && <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-medium text-slate-800">Clave de la cuenta</span>
        <span className={'rounded-full px-2.5 py-1 text-xs font-medium ' + (replacing ? 'bg-emerald-50 text-emerald-800' : 'bg-slate-100 text-slate-600')}>
          {replacing ? 'Clave guardada' : 'Sin configurar'}
        </span>
      </div>
      {ready ? <>
        <label className="block space-y-2 text-[13px] font-semibold text-slate-800">{replacing ? 'Nueva clave de API' : 'Clave de API'}
          <input ref={field} type="password" autoComplete="new-password" autoCapitalize="off" spellCheck={false} maxLength={512} placeholder="sk-…"
            className={input + ' min-h-11 font-normal'} disabled={busy} onChange={e => setValid(/^sk-[A-Za-z0-9_-]{16,509}$/.test(e.target.value.trim()))} />
        </label>
        <a href="https://platform.openai.com/api-keys" target="_blank" rel="noopener noreferrer" className="inline-flex min-h-11 items-center gap-1.5 text-[13px] font-semibold text-emerald-700 hover:underline">Crear una clave en OpenAI<ExternalLink size={14} aria-hidden /></a>
        <Note icon={LockKeyhole}>Clarín cifra la clave en el servidor y no vuelve a mostrarla. La primera prueba verifica el acceso al modelo. OpenAI cobra por las consultas según tu proyecto.</Note>
      </> : <Note icon={ShieldAlert} warn>El cifrado de credenciales no está disponible. Pide al administrador del servidor que lo configure antes de guardar una clave.</Note>}
      {replacing && <button type="button" className={quiet + ' !px-1 text-rose-700 hover:bg-rose-50'} disabled={busy} onClick={() => changeMode(true)}><Unplug size={15} />Desconectar OpenAI</button>}
    </>}
    {replacing && (remove || ready) && <label className="flex min-h-11 cursor-pointer items-start gap-3 rounded-xl bg-amber-50 p-3 text-[13px] leading-5 text-amber-950">
      <input type="checkbox" checked={confirmed} disabled={busy} className="mt-0.5 h-4 w-4 shrink-0 accent-amber-700" onChange={e => setConfirmed(e.target.checked)} />
      <span>Confirmo que {remove ? 'quitar' : 'reemplazar'} la clave pausará {count === 1 ? '1 asistente activo' : 'los ' + count + ' asistentes activos'}. Habrá que repetir las pruebas antes de activarlos.</span>
    </label>}
    {error && <p role="alert" className="text-sm text-rose-700">{error}</p>}
  </AdminFormDialog>
}
