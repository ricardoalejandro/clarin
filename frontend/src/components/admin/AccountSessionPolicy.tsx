'use client'

import { useEffect, useRef, useState } from 'react'
import { TRUSTED_IDLE_MAX_MINUTES } from '@/lib/onlineSession'
import { Clock } from 'lucide-react'
import { apiPut, getOnlineSessionTiming, subscribeOnlineSessionNotice } from '@/lib/api'

interface Props {
  accountId: string
  minutes: number
  trustedMinutes: number
  disabled: boolean
  onBusyChange: (busy: boolean) => void
  onSaved: (minutes: number, trustedMinutes: number) => void
}

export function AccountSessionPolicy({ accountId, minutes, trustedMinutes, disabled, onBusyChange, onSaved }: Props) {
  const [draft, setDraft] = useState(String(minutes))
  const [trustedDraft, setTrustedDraft] = useState(String(trustedMinutes))
  const unchanged = draft === String(minutes) && trustedDraft === String(trustedMinutes)
  const [pending, setPending] = useState(false)
  const [notice, setNotice] = useState<{ error: boolean; message: string } | null>(null)
  const requestInProgress = useRef(false)
  const [timing, setTiming] = useState<ReturnType<typeof getOnlineSessionTiming>>(null)
  useEffect(() => {
    const update = () => setTiming(getOnlineSessionTiming())
    update()
    return subscribeOnlineSessionNotice(update)
  }, [])
  const currentSession = timing?.session.account_id === accountId ? timing : null
  const effectiveMinutes = currentSession?.session.trusted_device ? trustedMinutes : minutes

  async function save() {
    if (requestInProgress.current || disabled || unchanged) return
    const value = Number(draft)
    if (!/^\d+$/.test(draft) || value < 5 || value > 1440) {
      setNotice({ error: true, message: 'Ingresa un número entero entre 5 y 1440 minutos.' })
      return
    }
    const trusted = Number(trustedDraft)
    if (!/^\d+$/.test(trustedDraft) || (trusted !== 0 && (trusted < 5 || trusted > TRUSTED_IDLE_MAX_MINUTES))) {
      setNotice({ error: true, message: 'Para equipos de confianza, usa 0 para desactivar o entre 5 y 43200 minutos.' })
      return
    }
    requestInProgress.current = true
    setPending(true)
    onBusyChange(true)
    setNotice(null)
    try {
      const result = await apiPut<{ session_idle_timeout_minutes: number; trusted_session_idle_timeout_minutes: number }>(
        `/api/admin/accounts/${accountId}/session-policy`, {
          session_idle_timeout_minutes: value,
          ...(trusted === trustedMinutes ? {} : { trusted_session_idle_timeout_minutes: trusted }),
        })
      const saved = result.data?.session_idle_timeout_minutes
      const savedTrusted = result.data?.trusted_session_idle_timeout_minutes
      if (!result.success || typeof saved !== 'number' || typeof savedTrusted !== 'number') {
        setNotice({ error: true, message: result.error || 'No se pudo guardar el plazo. Inténtalo nuevamente.' })
        return
      }
      setDraft(String(saved))
      setTrustedDraft(String(savedTrusted))
      onSaved(saved, savedTrusted)
      setNotice({ error: false, message: 'Plazo guardado para el próximo ingreso o cambio de cuenta. Por seguridad, las sesiones abiertas conservan su plazo actual.' })
    } catch {
      setNotice({ error: true, message: 'No se pudo guardar el plazo. Inténtalo nuevamente.' })
    } finally {
      requestInProgress.current = false
      setPending(false)
      onBusyChange(false)
    }
  }

  return (
    <section aria-labelledby="account-session-policy-title" className="space-y-3 rounded-2xl border border-slate-200 bg-slate-50/60 p-4">
      <h3 id="account-session-policy-title" className="flex items-center gap-2 text-sm font-semibold text-slate-800"><Clock aria-hidden="true" size={16} /> Seguridad de sesión</h3>
      <p id="account-session-policy-help" className="text-xs leading-5 text-slate-600">El plazo se aplica al iniciar sesión o elegir la cuenta. En equipos compartidos, la sesión dura hasta 7 días en total. En equipos de confianza, hasta 30 días en total, incluso con actividad.</p>
      <dl className="grid gap-2 text-xs sm:grid-cols-2">
        <div><dt className="text-slate-500">Equipos compartidos</dt><dd className="mt-0.5 font-semibold text-slate-800">{minutes} minutos por inactividad</dd></div>
        <div><dt className="text-slate-500">Equipos de confianza</dt><dd className="mt-0.5 font-semibold text-slate-800">{trustedMinutes === 0 ? 'Desactivado' : trustedMinutes % 1440 === 0 ? `${trustedMinutes / 1440} ${trustedMinutes === 1440 ? 'día' : 'días'} por inactividad` : `${trustedMinutes} minutos por inactividad`}</dd></div>
        {currentSession && <div><dt className="text-slate-500">Plazo efectivo de esta sesión</dt><dd className="mt-0.5 font-semibold text-slate-800">{currentSession.session.idle_timeout_minutes} minutos por inactividad</dd></div>}
      </dl>
      {currentSession && <p className="text-xs leading-5 text-slate-600">Vencimiento estimado sin nueva actividad: <time dateTime={new Date(currentSession.deadlineAt).toISOString()}>{new Date(currentSession.deadlineAt).toLocaleString('es-PE', { dateStyle: 'short', timeStyle: 'short' })}</time>.{currentSession.session.idle_timeout_minutes !== effectiveMinutes && ' El plazo configurado es diferente del de esta sesión. Vuelve a iniciar sesión para adoptar el nuevo plazo.'}</p>}
      <div className="grid gap-3 sm:grid-cols-2">
        <label className="min-w-0 flex-1 text-sm font-medium text-slate-700">
          Cerrar por inactividad (minutos)
          <input
            type="text"
            inputMode="numeric"
            maxLength={4}
            value={draft}
            onChange={event => { setDraft(event.target.value); setNotice(null) }}
            onKeyDown={event => { if (event.key === 'Enter') { event.preventDefault(); void save() } }}
            disabled={pending || disabled}
            aria-invalid={notice?.error || undefined}
            aria-describedby={`account-session-policy-help${notice ? ' account-session-policy-notice' : ''}`}
            className="mt-1.5 block min-h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-sm outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 disabled:bg-slate-100"
          />
          <span className="mt-1 block text-xs font-normal text-slate-600">Compartidos · De 5 a 1440 minutos</span>
        </label>
        <label className="min-w-0 flex-1 text-sm font-medium text-slate-700">
          De confianza (minutos)
          <input
            type="text"
            inputMode="numeric"
            maxLength={5}
            value={trustedDraft}
            onChange={event => { setTrustedDraft(event.target.value); setNotice(null) }}
            onKeyDown={event => { if (event.key === 'Enter') { event.preventDefault(); void save() } }}
            disabled={pending || disabled}
            aria-invalid={notice?.error || undefined}
            aria-describedby={`account-session-policy-help${notice ? ' account-session-policy-notice' : ''}`}
            className="mt-1.5 block min-h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-sm outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 disabled:bg-slate-100"
          />
          <span className="mt-1 block text-xs font-normal text-slate-600">De 5 a 43200 minutos · 0 desactiva la opción</span>
        </label>
        <button type="button" onClick={() => void save()} disabled={pending || disabled || unchanged} className="min-h-11 rounded-xl border border-emerald-200 bg-white px-3 text-sm font-semibold text-emerald-800 hover:bg-emerald-50 disabled:border-slate-200 disabled:text-slate-500">
          {pending ? 'Guardando…' : 'Guardar plazo'}
        </button>
      </div>
      {notice && <p id="account-session-policy-notice" role={notice.error ? 'alert' : 'status'} className={`text-xs font-medium ${notice.error ? 'text-red-700' : 'text-emerald-800'}`}>{notice.message}</p>}
    </section>
  )
}
