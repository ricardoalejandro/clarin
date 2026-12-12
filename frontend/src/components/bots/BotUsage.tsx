'use client'

import { useCallback, useEffect, useState, useSyncExternalStore } from 'react'
import { AlertCircle, Check, ChevronDown, Coins, Gauge, Loader2, Pencil, RefreshCw, Users } from 'lucide-react'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import type { BotAIProviderStatus } from './BotAIConnection'
import { useBotPanelRequest } from './BotAIConnectionRequest'
import { base, field, ghost, label, primary, secondary, subtitle } from './studio'

type Props = { botId?: string; onChange?: () => void }
type Metrics = {
  used_tokens: number; used_input_tokens: number; used_output_tokens: number
  unconfirmed_tokens: number; estimated_usd: number
}
type BotMetrics = Metrics & { bot_id: string; name: string; monthly_token_limit: number }
type Usage = BotAIProviderStatus & Metrics & {
  monthly_bot_token_limit: number; daily_contact_token_limit: number
  contacts_at_daily_limit: number; contacts_near_daily_limit: number
  input_usd_per_million: number; output_usd_per_million: number
  usage_by_bot: BotMetrics[]
}
type Reply = { success: boolean; provider: Usage }
type EditMode = 'limits' | 'prices' | 'custom'
type Edit = { mode: EditMode; bot?: BotMetrics }
const endpoint = base + '-provider'
const spin = <Loader2 className="shrink-0 motion-safe:animate-spin" size={16} aria-hidden />
const fmt = new Intl.NumberFormat('es-PE')
const price = new Intl.NumberFormat('es-PE', { minimumFractionDigits: 2, maximumFractionDigits: 6 })
const usd = (v: number) => v > 0 && v < 0.000001 ? '< USD 0.000001' : 'USD ' + price.format(v)
const validMetric = (m: Metrics) => !!m && [m.estimated_usd, m.used_tokens, m.used_input_tokens, m.used_output_tokens, m.unconfirmed_tokens].every(n => Number.isFinite(n) && n >= 0)
function validUsage(data?: Usage): data is Usage {
  return !!data?.account_id && validMetric(data) && Number.isSafeInteger(data.revision) &&
    [data.monthly_token_limit, data.monthly_bot_token_limit, data.daily_contact_token_limit].every(v => Number.isSafeInteger(v) && v > 0) &&
    [data.input_usd_per_million, data.output_usd_per_million, data.contacts_at_daily_limit, data.contacts_near_daily_limit].every(n => Number.isFinite(n) && n >= 0) &&
    Array.isArray(data.usage_by_bot) && data.usage_by_bot.every(b => validMetric(b) && b.bot_id && typeof b.name === 'string' && b.monthly_token_limit >= 0)
}

export function usageThreshold(used: number, limit: number) {
  return [100, 95, 80, 50].find(n => used * 100 >= limit * n) ?? 0
}

function Meter({ name, data, limit }: { name: string; data: Metrics; limit: number }) {
  const level = usageThreshold(data.used_tokens, limit)
  const pct = Math.floor(data.used_tokens * 100 / limit)
  const color = level >= 95 ? 'text-rose-800' : level >= 80 ? 'text-amber-800' : level >= 50 ? 'text-blue-800' : 'text-slate-600'
  const bar = level >= 95 ? 'bg-rose-600' : level >= 80 ? 'bg-amber-500' : level >= 50 ? 'bg-blue-600' : 'bg-emerald-600'
  return <div className="min-w-0 space-y-2">
    <div className="flex flex-wrap items-baseline justify-between gap-1">
      <p className="min-w-0 font-semibold text-slate-900 [overflow-wrap:anywhere]">{name}</p>
      <span className="text-sm font-semibold tabular-nums text-slate-800">{usd(data.estimated_usd)}</span>
    </div>
    <div role="progressbar" aria-label={'Consumo de ' + name} aria-valuemin={0} aria-valuemax={limit}
      aria-valuenow={Math.min(data.used_tokens, limit)} aria-valuetext={fmt.format(data.used_tokens) + ' de ' + fmt.format(limit) + ' tokens'}
      className="h-2 overflow-hidden rounded-full bg-slate-100">
      <div className={'h-full rounded-full ' + bar} style={{ width: Math.min(100, data.used_tokens * 100 / limit) + '%' }} />
    </div>
    <div className="flex flex-wrap items-center justify-between gap-1 text-xs tabular-nums text-slate-600">
      <span>{fmt.format(data.used_tokens)} de {fmt.format(limit)} tokens</span>
      <span className={'font-semibold ' + color}>{fmt.format(pct)} %</span>
    </div>
    {level > 0 && <p className={'flex items-start gap-1.5 text-xs leading-5 ' + color}>
      <AlertCircle size={14} className="mt-0.5 shrink-0" aria-hidden />
      {level === 100 ? 'Límite alcanzado. Las consultas de IA quedan suspendidas hasta que haya saldo.' :
        level === 95 ? 'Se usó al menos el 95 %. Revisa el límite para evitar interrupciones.' :
          level === 80 ? 'Se usó al menos el 80 % del límite.' : 'Se consumió al menos la mitad del límite.'}
    </p>}
    <p className="text-xs leading-5 text-slate-600">
      Entrada {fmt.format(data.used_input_tokens)} · Salida {fmt.format(data.used_output_tokens)}
      {!!data.unconfirmed_tokens && <> · Pendientes de confirmar {fmt.format(data.unconfirmed_tokens)}</>}
    </p>
  </div>
}

export default function BotUsage(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope) || scope === 'server') return null
  return <UsagePanel key={scope + ':' + (props.botId || '')} scope={scope} {...props} />
}

function UsagePanel({ scope, botId, onChange }: Props & { scope: string }) {
  const { request, busy } = useBotPanelRequest(scope)
  const [usage, setUsage] = useState<Usage>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [edit, setEdit] = useState<Edit>()
  const load = useCallback(async () => {
    const result = await request<Reply>('load', endpoint)
    if (!result) return
    setNotice('')
    if (!result.success || !result.data?.success || !validUsage(result.data.provider)) {
      if (result.status === 403) setUsage(undefined)
      setError(result.status === 403 ? 'Necesitas acceso a Bots para ver el consumo.' : 'No se pudo actualizar el consumo.')
      return
    }
    setError('')
    setUsage(result.data.provider)
  }, [request])
  useEffect(() => { void load() }, [load])

  const selected = usage?.usage_by_bot.find(bot => bot.bot_id === botId)
  const others = usage?.usage_by_bot.filter(bot => bot.bot_id !== botId)
  const alerts = usage && others?.filter(bot => usageThreshold(bot.used_tokens, bot.monthly_token_limit || usage.monthly_bot_token_limit))
  const locked = !!busy || !!error
  const showBot = (bot: BotMetrics) => usage && <div key={bot.bot_id} className="space-y-1.5 py-4">
    <Meter name={bot.name} data={bot} limit={bot.monthly_token_limit || usage.monthly_bot_token_limit} />
    <div className="flex flex-wrap items-center justify-between gap-1">
      <p className="text-xs text-slate-600">{bot.monthly_token_limit ? 'Límite personalizado' : 'Límite predeterminado'}</p>
      {usage.can_manage && <button type="button" className={ghost} aria-label={'Ajustar límite de ' + bot.name} disabled={locked}
        onClick={() => setEdit({ mode: 'custom', bot })}><Pencil size={14} aria-hidden /> Ajustar</button>}
    </div>
  </div>

  return <section className="min-w-0 space-y-4 text-sm text-slate-700" aria-label="Consumo de IA">
    <div className="flex flex-wrap items-center justify-between gap-1">
      <div>
        <h3 className="text-base font-semibold text-slate-900">Consumo de IA</h3>
        <p className={subtitle}>Mes actual · Horario UTC</p>
      </div>
      <button type="button" className={ghost} disabled={!!busy} onClick={load}>
        {busy ? spin : <RefreshCw size={16} aria-hidden />} {error ? 'Reintentar' : 'Actualizar'}
      </button>
    </div>
    {error && <p role="alert" className="text-rose-700">{error}</p>}
    {notice && <p role="status" className="text-emerald-800">{notice}</p>}
    {!usage && !error && <span role="status" className={subtitle}>Consultando consumo…</span>}
    {usage && <>
      <div className="rounded-2xl border border-slate-200 p-4">
        <Meter name="Toda la cuenta" data={usage} limit={usage.monthly_token_limit} />
        <p className="mt-2 text-xs leading-5 text-slate-600">Las simulaciones también usan tokens. El importe solo estima el consumo confirmado desde que se activó la medición.</p>
      </div>
      <div>
        <div className="flex flex-wrap items-center justify-between gap-1">
          <h4 className="flex items-center gap-2 font-semibold text-slate-900"><Gauge size={16} aria-hidden /> Límites de la cuenta</h4>
          {usage.can_manage && <button type="button" disabled={locked} className={ghost} onClick={() => setEdit({ mode: 'limits' })}>
            <Pencil size={14} aria-hidden /> Editar límites
          </button>}
        </div>
        <dl className="mt-2 space-y-2 text-[13px]">
          <div className="flex flex-wrap justify-between gap-1"><dt>Por bot al mes</dt>
            <dd className="font-medium tabular-nums">{fmt.format(usage.monthly_bot_token_limit)} tokens</dd></div>
          <div className="flex flex-wrap justify-between gap-1"><dt>Por contacto al día</dt>
            <dd className="font-medium tabular-nums">{fmt.format(usage.daily_contact_token_limit)} tokens</dd></div>
        </dl>
        <p className="mt-2 flex items-start gap-2 rounded-xl bg-slate-50 p-3 text-xs leading-5">
          <Users size={15} className="mt-0.5 shrink-0" aria-hidden />
          <span>Contactos de hoy · {fmt.format(usage.contacts_near_daily_limit)} entre el 80 % y el límite · {fmt.format(usage.contacts_at_daily_limit)} en el límite diario.</span>
        </p>
      </div>
      <div className="divide-y divide-slate-100 border-y border-slate-100">
        {selected && showBot(selected)}
        {!!others?.length && <details className="group">
          <summary className="flex min-h-12 cursor-pointer items-center justify-between gap-2 font-semibold text-slate-800">
            <span className="flex flex-wrap items-center gap-2 py-2">
              {selected ? 'Otros bots' : 'Consumo por bot'} ({others.length})
              {!!alerts?.length && <span className="rounded-lg bg-amber-50 px-2 py-1 text-xs text-amber-800">
                {alerts.length === 1 ? '1 alerta' : alerts.length + ' alertas'}
              </span>}
            </span>
            <ChevronDown size={16} className="shrink-0 group-open:rotate-180" aria-hidden />
          </summary>
          <div className="divide-y divide-slate-100">{others.map(showBot)}</div>
        </details>}
        {!usage.usage_by_bot.length && <p className="py-4 text-slate-600">Cuando guardes el primer bot verás su consumo aquí.</p>}
        <div className="space-y-2 py-3">
          <div className="flex flex-wrap items-center justify-between gap-1">
            <h4 className="flex items-center gap-2 font-semibold text-slate-900"><Coins size={16} aria-hidden /> Tarifas de referencia</h4>
            {usage.can_manage && <button type="button" disabled={locked} className={ghost} onClick={() => setEdit({ mode: 'prices' })}>
              <Pencil size={14} aria-hidden /> Editar tarifas
            </button>}
          </div>
          <p className="break-words text-[13px]">{usage.model} · Por millón de tokens</p>
          <p className="text-[13px]">Entrada {usd(usage.input_usd_per_million)} · Salida {usd(usage.output_usd_per_million)}</p>
          <p className="text-xs leading-5 text-slate-600">El cálculo no incluye descuentos de caché. Consulta la factura de OpenAI para conocer el cargo real.</p>
        </div>
      </div>
      <p className={subtitle}>El consumo incluye las reservas de consultas en curso. Las alertas aparecen al llegar al 50 %, 80 % y 95 %. Al agotarse un límite se detienen las consultas afectadas.</p>
      {!usage.can_manage && <p className={subtitle}>Solo un administrador de la cuenta puede ajustar los límites y las tarifas.</p>}
      {edit && <BudgetDialog edit={edit} usage={usage} scope={scope} close={() => setEdit(undefined)}
        reload={() => { setEdit(undefined); void load() }}
        commit={fresh => { setEdit(undefined); setUsage(fresh); setNotice(edit.mode === 'prices' ? 'Tarifas actualizadas.' : 'Límites actualizados.'); onChange?.() }} />}
    </>}
  </section>
}

const validLimit = (text: string) => /^\d+$/.test(text) && Number(text) >= 10_000 && Number(text) <= 100_000_000
const decimal = (text: string) => Number(text.replace(',', '.'))
const validPrice = (text: string) => /^\d+([.,]\d{1,6})?$/.test(text) && decimal(text) <= 10000

function BudgetDialog({ scope, usage, edit, close, reload, commit }: {
  scope: string; usage: Usage; edit: Edit; close: () => void; reload: () => void; commit: (data: Usage) => void
}) {
  const { request, busy } = useBotPanelRequest(scope)
  const { mode, bot } = edit
  const prices = mode === 'prices'
  const [account, setAccount] = useState(String(usage.monthly_token_limit))
  const [perBot, setPerBot] = useState(String(usage.monthly_bot_token_limit))
  const [daily, setDaily] = useState(String(usage.daily_contact_token_limit))
  const [override, setOverride] = useState(String(bot?.monthly_token_limit || usage.monthly_bot_token_limit))
  const [defaults, setDefaults] = useState(!bot?.monthly_token_limit)
  const [input, setInput] = useState(String(usage.input_usd_per_million))
  const [output, setOutput] = useState(String(usage.output_usd_per_million))
  const [error, setError] = useState('')
  const [obsolete, setObsolete] = useState(false)
  const [discard, setDiscard] = useState(false)
  const customLimit = defaults ? 0 : Number(override)
  const valid = prices ? validPrice(input) && validPrice(output) :
    bot ? defaults || validLimit(override) : [account, perBot, daily].every(validLimit)
  const dirty = prices ? decimal(input) !== usage.input_usd_per_million || decimal(output) !== usage.output_usd_per_million :
    bot ? customLimit !== bot.monthly_token_limit :
      Number(account) !== usage.monthly_token_limit || Number(perBot) !== usage.monthly_bot_token_limit || Number(daily) !== usage.daily_contact_token_limit
  const suspension = valid && !prices && (bot
    ? (customLimit || usage.monthly_bot_token_limit) <= bot.used_tokens
    : Number(account) <= usage.used_tokens || usage.usage_by_bot.some(b => !b.monthly_token_limit && b.used_tokens >= Number(perBot)))
  const cancel = () => {
    if (busy) return
    if (discard) setDiscard(false)
    else if (dirty && !obsolete) setDiscard(true)
    else close()
  }
  const save = async () => {
    if (busy || !dirty || !valid || obsolete) return
    const changes = prices ? { input_usd_per_million: decimal(input), output_usd_per_million: decimal(output) } :
      bot ? { bot_limits: { [bot.bot_id]: customLimit } } :
        { monthly_token_limit: Number(account), monthly_bot_token_limit: Number(perBot), daily_contact_token_limit: Number(daily) }
    const result = await request<Reply>('save', endpoint, {
      method: 'PUT', body: { ...changes, account_id: usage.account_id, revision: usage.revision },
    })
    if (!result) return
    const canonical = result.data?.provider
    if (result.success && result.data?.success && validUsage(canonical) && canonical.account_id === usage.account_id) {
      commit(canonical)
      return
    }
    if (result.status === 409 || result.success || !result.status || result.status === 408) {
      setError('Los datos cambiaron o no se confirmó el resultado. Recarga el consumo para ver los valores guardados y descartar esta edición.')
      setObsolete(true)
    } else setError(result.status === 403 ? 'Necesitas administrar la cuenta para hacer este cambio.' : 'No se pudo guardar. Vuelve a intentarlo.')
  }
  const entry = (name: string, value: string, set: (v: string) => void) => (
    <label className={label}>{name}
      <input type="text" className={field} inputMode={prices ? 'decimal' : 'numeric'} aria-invalid={!(prices ? validPrice(value) : validLimit(value))}
        value={value} onChange={e => { set(e.target.value); setError('') }} />
    </label>
  )
  return <EditorConfirmDialog title={discard ? '¿Descartar los cambios?' : prices ? 'Tarifas de referencia' : bot ? 'Límite de este bot' : 'Límites de la cuenta'}
    onCancel={cancel} actions={<>
      <button type="button" className={secondary} disabled={!!busy} onClick={cancel}>{discard ? 'Volver' : 'Cancelar'}</button>
      {discard ? <button type="button" className={primary} onClick={close}>Descartar</button> :
        obsolete ? <button type="button" className={primary} onClick={reload}>Recargar consumo</button> :
          <button type="button" className={primary} disabled={!!busy || !valid || !dirty} onClick={() => void save()}>
            {busy ? spin : <Check size={16} aria-hidden />} {prices ? 'Guardar tarifas' : 'Guardar límites'}
          </button>}
    </>}>
    {discard ? <p>Se perderán los cambios que aún no guardaste.</p> : <fieldset disabled={!!busy || obsolete} className="min-w-0 space-y-3">
      {prices ? <>
        <p>USD por millón de tokens de {usage.model}. Se aplican a los consumos futuros de toda la cuenta. Al cambiar el modelo se restablecen las tarifas de referencia.</p>
        {entry('Entrada (USD)', input, setInput)}
        {entry('Salida (USD)', output, setOutput)}
      </> : bot ? <>
        <p className="[overflow-wrap:anywhere]">{bot.name}</p>
        <label className="flex min-h-11 items-center gap-2">
          <input type="checkbox" className="h-4 w-4 shrink-0 accent-emerald-700" checked={defaults} onChange={e => setDefaults(e.target.checked)} />
          Usar el límite predeterminado ({fmt.format(usage.monthly_bot_token_limit)})
        </label>
        {!defaults && entry('Tokens al mes', override, setOverride)}
        <p>También se aplican los límites de la cuenta y del contacto.</p>
      </> : <>
        <p>Estos límites se aplican al guardar. El límite de contacto se comparte entre todos los bots de esta cuenta.</p>
        {entry('Tokens al mes para toda la cuenta', account, setAccount)}
        {entry('Tokens al mes por bot sin límite personalizado', perBot, setPerBot)}
        {entry('Tokens al día por contacto', daily, setDaily)}
      </>}
      {!valid && <p role="alert" className="text-rose-700">{prices ? 'Usa tarifas entre 0 y 10 000 con hasta seis decimales.' : 'Indica un número entero entre 10 000 y 100 000 000.'}</p>}
      {suspension && <p role="alert" className="text-amber-800">Ya se alcanzó uno de estos límites. Los bots afectados dejarán de responder.</p>}
      {error && <p role="alert" className="text-rose-700">{error}</p>}
    </fieldset>}
  </EditorConfirmDialog>
}
