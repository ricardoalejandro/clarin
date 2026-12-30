'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { ChevronDown, Gauge, Loader2, Timer } from 'lucide-react'
import { AdminFormDialog } from '@/components/admin/AdminFormDialog'
import { Avatar, button, input, primary, quiet, secondary } from './BotFields'
import { dailyMax, limitsDraft, prepareLimits, rateMax, type AgentLimits, type LimitField, type LimitsChange } from './agentLimits'
import type { Assistant, Snapshot } from './botStudio'

type Props = {
  limits: AgentLimits
  snapshot: Snapshot
  bot?: Assistant
  agentLimit: string
  busy: boolean
  stale: boolean
  suspended: boolean
  error: string
  onPending: (pending: boolean) => void
  onClose: () => void
  onSave: (data: LimitsChange) => void
  onReload: () => Promise<Snapshot | undefined>
}

export function AgentLimitsDialog({ limits, snapshot, bot, agentLimit, busy, stale, suspended, error, onPending, onClose, onSave, onReload }: Props) {
  const id = useId()
  const [draft, setDraft] = useState(() => limitsDraft(limits, agentLimit))
  const [expanded, setExpanded] = useState(false)
  const frequency = useRef<HTMLDivElement>(null)
  const [discard, setDiscard] = useState(false)
  const { errors, next, changed, change, daily, exceeds } = prepareLimits(draft, limits, bot)
  const { requests, trials, bots } = snapshot.state
  const rateError = errors.account_minute || errors.private_minute || errors.chat_ten_minutes
  const affected = bots.filter(other => other.id !== bot?.id && other.publication && other.publication.daily_limit > next.account_daily)
  const live = bot?.publication
  const pending = changed && !stale
  useEffect(() => {
    if (expanded) frequency.current?.scrollIntoView?.({ block: 'nearest' })
  }, [expanded])
  useEffect(() => {
    onPending(pending)
    return () => onPending(false)
  }, [onPending, pending])

  function close() {
    if (pending) setDiscard(value => !value)
    else onClose()
  }

  async function reload() {
    const fresh = await onReload()
    if (!fresh) return
    if (!fresh.limits) { onClose(); return }
    const publication = fresh.state.bots.find(current => current.id === bot?.id)?.publication
    setDraft(limitsDraft(fresh.limits, publication ? String(publication.daily_limit) : agentLimit))
  }

  function field(key: LimitField, label: string, hint: string, max = dailyMax) {
    const invalid = errors[key]
    return <div className="py-2">
      <label className="flex min-w-0 items-center justify-between gap-2">
        <span className="min-w-0 text-[13px] font-semibold leading-5 text-slate-900">{label}
          <span id={id + key} className="block text-xs font-normal leading-[18px] text-slate-600">{hint}</span>
        </span>
        <input type="number" aria-label={label} min={1} max={max} step={1} inputMode="numeric"
          aria-invalid={!!invalid} aria-describedby={id + key + (invalid ? ' ' + id + key + '-error' : '')}
          className={input + ' min-h-11 max-w-28 text-right font-medium tabular-nums aria-invalid:border-rose-400'}
          value={draft[key]} onChange={event => setDraft({ ...draft, [key]: event.target.value })} />
      </label>
      {invalid && <p id={id + key + '-error'} className="mt-1 text-xs leading-5 text-rose-700" role="alert">{invalid}</p>}
    </div>
  }

  return <AdminFormDialog open={!suspended} size="account" icon={Gauge} title="Límites de consultas"
    description="El consumo diario se reinicia a las 00:00 UTC." busy={busy} onClose={close} bodyClassName="!py-3"
    footer={<div className="w-full space-y-2">
      {stale || error ? <p role="alert" className="text-xs leading-5 text-rose-800">{error || 'Actualiza los límites antes de continuar.'}</p>
        : discard ? <p role="alert" className="text-sm font-medium text-slate-900">¿Descartar los cambios de límites?</p>
        : <p className="text-xs leading-[18px] text-slate-600">Los cambios se aplican de inmediato y conservan el consumo de hoy. Aumentar los límites puede elevar el gasto en OpenAI.</p>}
      <div className="flex flex-wrap items-center justify-end gap-2">
        {discard ? <>
          <button type="button" className={secondary + ' !px-2'} onClick={() => setDiscard(false)}>Seguir editando</button>
          <button type="button" className={button + ' bg-rose-700 !px-2 text-white hover:bg-rose-800'} onClick={onClose}>Descartar cambios</button>
        </> : <>
          <button type="button" className={quiet} disabled={busy} onClick={close}>Cancelar</button>
          {stale ? <button type="button" className={primary} disabled={busy} onClick={reload}>Actualizar límites</button>
            : <button type="button" className={primary} disabled={busy || !change} onClick={() => change && onSave(change)}>
              {busy && <Loader2 size={16} aria-hidden className="motion-safe:animate-spin" />}Guardar límites
            </button>}
        </>}
      </div>
    </div>}>
    <fieldset disabled={busy || stale || discard} className="min-w-0 text-[13px] leading-5">
      {bot && live ? <div className="mt-1 rounded-2xl border border-emerald-100 bg-emerald-50/60 px-3 pt-3">
        <div className="flex min-w-0 items-center gap-2">
          <Avatar name={bot.profile.name} avatar={bot.profile.avatar} small />
          <div className="min-w-0">
            <h3 className="truncate font-semibold text-slate-900">{bot.profile.name}</h3>
            <p className="text-xs text-emerald-900">{live.active ? 'Mantiene la línea y los destinatarios.' : 'Seguirá en pausa.'} El borrador queda sin publicar.</p>
          </div>
        </div>
        {field('agent_daily', 'Agente por día', bot.usage.requests + ' de ' + live.daily_limit + ' usadas hoy en WhatsApp')}
        {!errors.agent_daily && exceeds && <p className="pb-2 text-xs text-amber-900">El cupo de la cuenta limitará a este agente.</p>}
        {!errors.agent_daily && change?.agent && daily <= bot.usage.requests && <p className="pb-2 text-xs text-amber-900">Este agente ya agotó el nuevo cupo de hoy.</p>}
      </div> : <p className="mt-1 rounded-xl bg-slate-50 px-3 py-2.5 text-xs text-slate-600">Elige el límite del agente en WhatsApp al activarlo.</p>}

      <h3 className="mt-4 font-semibold text-slate-900">Cuenta compartida</h3>
      <p className="text-xs leading-[18px] text-slate-600">El total incluye todos los agentes de WhatsApp y las consultas privadas.</p>
      {field('account_daily', 'Cuenta por día', requests + ' de ' + limits.account_daily + ' usadas hoy')}
      {exceeds && <button type="button" className={secondary + ' mb-1 w-full !text-emerald-800'} onClick={() => setDraft({ ...draft, account_daily: String(daily) })}>
        Igualar al agente · {daily}
      </button>}
      {!errors.account_daily && next.account_daily <= requests && <p className="mb-1 text-xs text-amber-900">Ya se agotó el cupo de hoy para toda la cuenta.</p>}
      {!errors.account_daily && affected.length > 0 && <p className="mb-1 text-xs text-amber-900" role="status">
        {affected.length === 1 ? 'Otro agente tiene' : affected.length + ' agentes tienen'} un límite mayor. El total compartido prevalece.
      </p>}
      {field('private_daily', 'Privadas por día', trials + ' de ' + limits.private_daily + ' usadas hoy en pruebas, configuración por chat y lectura de imágenes')}
      {!errors.private_daily && next.private_daily <= trials && <p className="mb-1 text-xs text-amber-900">Ya se agotaron las consultas privadas de hoy.</p>}

      <div ref={frequency} className="mt-2 border-t border-slate-200 pt-1">
        <button type="button" aria-controls={id + '-rates'} aria-expanded={expanded} onClick={() => setExpanded(value => !value)}
          className={quiet + ' w-full !justify-start !px-1 text-slate-800'}>
          <Timer size={16} aria-hidden />Frecuencia de consultas
          <ChevronDown size={16} aria-hidden className={'ml-auto motion-safe:transition-transform ' + (expanded ? 'rotate-180' : '')} />
        </button>
        {!expanded && rateError && <p role="alert" className="text-xs text-rose-700">Revisa la frecuencia de consultas.</p>}
        <div id={id + '-rates'} hidden={!expanded}>
          {field('account_minute', 'Cuenta por minuto', 'Incluye las privadas.', rateMax)}
          {field('private_minute', 'Privadas por minuto', 'Compartidas entre agentes.', rateMax)}
          {field('chat_ten_minutes', 'Por chat en 10 minutos', 'Para cada conversación en WhatsApp.', rateMax)}
        </div>
      </div>
    </fieldset>
  </AdminFormDialog>
}
