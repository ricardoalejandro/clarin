'use client'

import { useCallback, useEffect, useId, useState, useSyncExternalStore } from 'react'
import {
  AlertCircle, Check, CheckCircle2, ExternalLink, KeyRound, Loader2, LockKeyhole,
  Pencil, PlugZap, Power, RefreshCw, ShieldCheck, Trash2,
} from 'lucide-react'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { button, primary, secondary, field as control } from './studio'
import { useBotPanelRequest } from './BotAIConnectionRequest'

export interface BotAIProviderStatus {
  account_id: string
  configured: boolean
  enabled: boolean
  can_manage: boolean
  encryption_ready: boolean
  credential_error: boolean
  model: string
  monthly_token_limit: number
  used_tokens: number
  revision: number
}

type ProviderResponse = { success: boolean; provider?: BotAIProviderStatus; valid?: boolean; code?: string }
type Props = { onChange?: () => void; onDirtyChange?: (dirty: boolean) => void }
type Action = 'save' | 'test' | 'pause' | 'enable' | 'remove'
type Feedback = { type: 'ok' | 'error' | 'reload'; text: string }

const endpoint = '/api/bots/ai-provider'
const models = new Map([
  ['gpt-4.1-mini', 'GPT-4.1 mini'],
  ['gpt-4.1-nano', 'GPT-4.1 nano'],
  ['gpt-4.1', 'GPT-4.1'],
  ['gpt-4o-mini', 'GPT-4o mini'],
])
const providerErrors: Record<string, string> = {
  invalid_credential: 'OpenAI rechazó la clave o el acceso al modelo. Revisa los permisos del proyecto y vuelve a probar.',
  invalid_settings: 'Revisa la clave de API, el modelo y el límite mensual.',
  encryption_unavailable: 'Falta configurar el cifrado de las claves de IA en el servidor.',
  provider_unavailable: 'OpenAI no está disponible en este momento. Vuelve a intentarlo más tarde.',
  admin_required: 'Solo un administrador de esta cuenta puede modificar la conexión.',
}
const format = new Intl.NumberFormat('es-PE')
const input = control
const spin = <Loader2 className="h-4 w-4 shrink-0 motion-safe:animate-spin" aria-hidden />

export function botAIProviderLabel(status: BotAIProviderStatus) {
  if (!status.encryption_ready) return 'Cifrado pendiente'
  if (!status.configured) return 'Sin conectar'
  if (status.credential_error) return 'Revisar clave'
  if (!status.enabled) return 'Desactivada'
  if (status.used_tokens >= status.monthly_token_limit) return 'Límite alcanzado'
  return 'Conectada'
}

function validProvider(p?: BotAIProviderStatus): p is BotAIProviderStatus {
  return !!p?.account_id && models.has(p.model) && Number.isSafeInteger(p.revision) && p.revision >= 0 &&
    Number.isSafeInteger(p.monthly_token_limit) && p.monthly_token_limit > 0 &&
    Number.isSafeInteger(p.used_tokens) && p.used_tokens >= 0 &&
    [p.can_manage, p.enabled, p.configured, p.encryption_ready, p.credential_error].every(value => typeof value === 'boolean')
}

export function BotAIConnection(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope) || scope === 'server') return null
  return <ConnectionPanel key={scope} scope={scope} {...props} />
}

function ConnectionPanel({ scope, onChange, onDirtyChange }: Props & { scope: string }) {
  const { busy, request } = useBotPanelRequest(scope)
  const [status, setStatus] = useState<BotAIProviderStatus>()
  const [editing, setEditing] = useState(false)
  const [key, setKey] = useState('')
  const [model, setModel] = useState('')
  const [budget, setBudget] = useState('')
  const [feedback, setFeedback] = useState<Feedback>()
  const [confirm, setConfirm] = useState<Action>()
  const fieldId = useId()

  const restore = useCallback((p: BotAIProviderStatus) => {
    setStatus(p)
    setEditing(!p.configured && p.can_manage && p.encryption_ready)
    setKey('')
    setModel(p.model)
    setBudget(String(p.monthly_token_limit))
    setFeedback(undefined)
  }, [])

  const load = useCallback(async () => {
    const response = await request<ProviderResponse>('load', endpoint)
    if (!response) return
    if (!response.success || !response.data?.success || !validProvider(response.data.provider)) {
      setStatus(undefined)
      setKey('')
      setFeedback({ type: 'error', text: response.status === 403
        ? 'Necesitas acceso a Bots para ver esta conexión.'
        : 'No se pudo consultar la conexión de IA. Comprueba tu conexión e inténtalo de nuevo.' })
      return
    }
    restore(response.data.provider)
  }, [request, restore])

  useEffect(() => { void load() }, [load])
  const dirty = !!status && editing && (!!key.trim() || Number(budget) !== status.monthly_token_limit || model !== status.model)
  useEffect(() => { onDirtyChange?.(dirty) }, [onDirtyChange, dirty])

  if (!status) return (
    <div className="flex flex-wrap items-center gap-2 text-sm text-slate-600">
      {busy || !feedback ? <span role="status" className="inline-flex items-center gap-2">{spin} Consultando conexión…</span> : <>
        <p role="alert">{feedback.text}</p>
        <button type="button" className={secondary} onClick={load}>Reintentar</button>
      </>}
    </div>
  )

  const p = status
  const label = botAIProviderLabel(p)
  const limit = Number(budget)
  const candidateKey = key.trim()
  const needsKey = !p.configured || p.credential_error
  const keyError = candidateKey && !/^sk-[!-~]{17,509}$/.test(candidateKey)
    ? 'Introduce una clave de OpenAI completa que empiece por sk-.' : ''
  const limitError = !/^\d+$/.test(budget) || limit < 10_000 || limit > 100_000_000
    ? 'Usa un número entero entre 10,000 y 100,000,000.' : ''
  const locked = !!busy || feedback?.type === 'reload'
  const canTest = !locked && p.encryption_ready && !keyError && (!needsKey || !!candidateKey)
  const isEnabled = p.enabled && p.configured
  const overLimit = p.used_tokens >= p.monthly_token_limit

  async function run(action: Action) {
    const testing = action === 'test'
    const saving = action === 'save'
    if (locked || !p.can_manage || ((testing || saving) && !canTest) || (saving && (!!limitError || !dirty))) return
    setFeedback(undefined)
    const body = {
      account_id: p.account_id,
      revision: p.revision,
      ...(testing || saving ? { model, ...(candidateKey ? { api_key: candidateKey } : {}) } : {}),
      ...(saving ? { monthly_token_limit: limit } : {}),
      ...(!testing ? { enabled: saving ? !p.configured || p.enabled : action === 'enable' } : {}),
      ...(action === 'remove' ? { remove_key: true } : {}),
    }
    const response = await request<ProviderResponse>(action, testing ? endpoint + '/test' : endpoint, {
      method: testing ? 'POST' : 'PUT', body,
    })
    if (!response) return
    setConfirm(undefined)
    if (response.success && response.data?.success) {
      if (testing && response.data.valid === true) {
        setFeedback({ type: 'ok', text: 'OpenAI confirmó el acceso a ' + models.get(model) + '. La prueba no guarda cambios.' })
        return
      }
      if (!testing && validProvider(response.data.provider) && response.data.provider.account_id === p.account_id) {
        restore(response.data.provider)
        setFeedback({ type: 'ok', text: action === 'remove' ? 'Clave eliminada de Clarín.' :
          action === 'pause' ? 'Conexión desactivada y bots en pausa. Conservamos la clave cifrada.' :
          action === 'enable' ? 'Conexión reactivada. Activa cada bot desde su configuración.' : 'Conexión guardada.' })
        onChange?.()
        return
      }
    }
    const code = response.data?.code
    if (response.status === 409 || response.status === 403 || (!testing && (response.success || !response.status || response.status === 408))) {
      setFeedback({ type: 'reload', text: response.status === 409
        ? 'La configuración cambió en otra sesión. Recarga para ver la versión actual y descartar este borrador.'
        : response.status === 403 ? 'Ya no tienes permiso para cambiar la conexión. Recarga para actualizar tus permisos.'
          : 'No se pudo confirmar el resultado. Recarga para comprobar el estado de la conexión.' })
    } else {
      // Never render raw provider responses, which may contain credential fragments.
      setFeedback({ type: 'error', text: (code && providerErrors[code]) || 'No se pudo completar la operación. Vuelve a intentarlo.' })
    }
  }

  return (
    <section aria-label="Conexión de IA de Bots" className="max-w-2xl space-y-5 text-sm text-slate-700">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-emerald-50 text-emerald-700">
            <PlugZap aria-hidden className="h-5 w-5" />
          </span>
          <div>
            <h2 className="text-base font-semibold text-slate-900">OpenAI para Bots</h2>
            <p className="text-xs text-slate-600">Conexión de la cuenta</p>
          </div>
        </div>
        <span className={'inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium ' +
          (label === 'Conectada' ? 'bg-emerald-50 text-emerald-800' :
            !p.encryption_ready || p.credential_error || overLimit ? 'bg-amber-50 text-amber-900' : 'bg-slate-100 text-slate-700')}>
          <span className="h-1.5 w-1.5 rounded-full bg-current" />{label}
        </span>
      </div>
      <p className="leading-relaxed text-slate-600">Los bots de esta cuenta usan la misma clave y el mismo límite mensual. Eros tiene su propia conexión.</p>

      {!p.encryption_ready ? (
        <p role="alert" className="rounded-xl bg-amber-50 p-3 text-amber-900">
          Para proteger las claves, el administrador del servidor debe configurar el cifrado de Bots.
          {p.can_manage && <> Falta <code className="break-all">BOT_AI_ENCRYPTION_KEY</code>.</>}
        </p>
      ) : p.credential_error && (
        <p role="alert" className="rounded-xl bg-amber-50 p-3 text-amber-900">La clave guardada ya no se puede leer. Un administrador debe reemplazarla.</p>
      )}

      {p.configured && (
        <div className="space-y-3 rounded-2xl border border-slate-200 p-4">
          <div className="flex flex-wrap items-center justify-between gap-1">
            <span className="inline-flex items-center gap-2 font-semibold text-slate-900">
              <ShieldCheck className="h-4 w-4 text-emerald-700" aria-hidden /> {models.get(p.model)}
            </span>
            <span className="text-xs text-slate-600">Clave cifrada</span>
          </div>
          <div>
            <div className="mb-2 flex flex-wrap justify-between gap-1 text-xs">
              <span>Consumo del mes</span>
              <span className="font-medium tabular-nums">{format.format(p.used_tokens)} de {format.format(p.monthly_token_limit)} tokens</span>
            </div>
            <div role="progressbar" aria-label="Consumo de tokens del mes" aria-valuemin={0}
              aria-valuemax={p.monthly_token_limit} aria-valuenow={Math.min(p.used_tokens, p.monthly_token_limit)}
              className="h-1.5 overflow-hidden rounded-full bg-slate-100">
              <div className={'h-full rounded-full ' + (overLimit ? 'bg-amber-600' : 'bg-emerald-600')}
                style={{ width: Math.min(100, p.used_tokens / p.monthly_token_limit * 100) + '%' }} />
            </div>
            <p className="mt-2 text-xs leading-5 text-slate-600">Incluye las consultas en curso. El contador se reinicia el primer día del mes, en horario UTC.</p>
            {overLimit && <p className="mt-2 font-medium text-amber-800">Los bots necesitan más tokens para seguir respondiendo.</p>}
          </div>
        </div>
      )}

      {!p.can_manage && <p className="flex items-start gap-2 text-slate-600"><LockKeyhole className="mt-0.5 h-4 w-4 shrink-0" aria-hidden /> Solo un administrador de la cuenta puede configurar o probar la conexión.</p>}

      {editing && (
        <fieldset disabled={locked} className="min-w-0 space-y-4">
          <div>
            <div className="mb-1 flex flex-wrap items-center justify-between gap-1">
              <label htmlFor={fieldId} className="font-medium text-slate-900">{needsKey ? 'Clave de API de OpenAI' : 'Nueva clave de API (opcional)'}</label>
              <a href="https://platform.openai.com/api-keys" target="_blank" rel="noopener noreferrer"
                className="inline-flex min-h-8 items-center gap-1 text-xs font-medium text-emerald-700 hover:underline [@media(pointer:coarse)]:min-h-11">Obtener clave <ExternalLink className="h-3.5 w-3.5" aria-hidden /></a>
            </div>
            <input id={fieldId} disabled={locked} type="password" aria-describedby={fieldId + '-help'} aria-required={needsKey}
              aria-invalid={!!keyError} autoComplete="off" autoCapitalize="none" spellCheck={false}
              className={input} placeholder={needsKey ? 'sk-…' : 'Dejar en blanco para conservar la actual'}
              value={key} onChange={e => { setKey(e.target.value); setFeedback(undefined) }} />
            <p id={fieldId + '-help'} className={'mt-1.5 text-xs leading-5 ' + (keyError ? 'text-rose-700' : 'text-slate-600')}>
              {keyError || 'Clarín cifra la clave en el servidor. Una vez guardada, no se vuelve a mostrar.'}
            </p>
          </div>
          <div className="flex flex-wrap gap-3">
            <label className="flex min-w-0 flex-[1_1_185px] flex-col gap-1.5 font-medium text-slate-900">
              Modelo
              <select className={input} value={model} onChange={e => { setModel(e.target.value); setFeedback(undefined) }}>
                {Array.from(models, ([name, text]) => <option key={name} value={name}>{text}</option>)}
              </select>
            </label>
            <label className="flex min-w-0 flex-[1_1_185px] flex-col gap-1.5 font-medium text-slate-900">
              Límite mensual de tokens
              <input className={input + ' tabular-nums'} type="text" inputMode="numeric" value={budget}
                aria-invalid={!!limitError} aria-describedby={fieldId + '-limit'}
                onChange={e => { setBudget(e.target.value); setFeedback(undefined) }} />
            </label>
          </div>
          <p id={fieldId + '-limit'} className={'text-xs leading-5 ' + (limitError ? 'text-rose-700' : 'text-slate-600')}>
            {limitError || (limit <= p.used_tokens ? 'Este límite ya se alcanzó. Al guardarlo, los bots no podrán responder.' :
              'Los tokens miden el texto que lee y genera la IA. Si el saldo no alcanza para otra respuesta, el bot deja de contestar. OpenAI factura el uso por separado.')}
          </p>
          {model !== p.model && <p role="status" className="text-xs leading-5 text-amber-800">
            Al cambiar el modelo, las estimaciones futuras usarán sus tarifas de referencia. Puedes ajustarlas en Consumo.
          </p>}
        </fieldset>
      )}

      {feedback && (
        <div role={feedback.type === 'ok' ? 'status' : 'alert'} className={'flex flex-wrap items-center gap-2 rounded-xl p-3 text-sm ' +
          (feedback.type === 'ok' ? 'bg-emerald-50 text-emerald-800' : 'bg-rose-50 text-rose-800')}>
          {feedback.type === 'ok' ? <CheckCircle2 className="h-4 w-4" aria-hidden /> : <AlertCircle className="h-4 w-4" aria-hidden />}
          <span className="min-w-0 flex-[1_1_180px]">{feedback.text}</span>
          {feedback.type === 'reload' && <button type="button" disabled={!!busy} className={secondary} onClick={load}>Recargar</button>}
        </div>
      )}

      {p.can_manage && (
        <div className="flex flex-wrap items-center gap-2">
          {editing && <>
            <button type="button" className={primary} disabled={!canTest || !!limitError || !dirty}
              onClick={() => p.configured && (candidateKey || limit <= p.used_tokens) ? setConfirm('save') : void run('save')}>
              {busy === 'save' ? spin : <Check className="h-4 w-4" aria-hidden />}
              {busy === 'save' ? 'Guardando…' : p.configured ? 'Guardar cambios' : 'Verificar y conectar'}
            </button>
            {p.configured && <button type="button" className={button} disabled={locked} onClick={() => restore(p)}>Cancelar</button>}
          </>}
          {!editing && p.configured && p.encryption_ready && (
            <button type="button" className={secondary} disabled={locked} onClick={() => { setEditing(true); setFeedback(undefined) }}>
              <Pencil className="h-4 w-4" aria-hidden /> {p.credential_error ? 'Reemplazar clave' : 'Editar conexión'}
            </button>
          )}
          {p.encryption_ready && <button type="button" className={secondary} disabled={!canTest} onClick={() => void run('test')}>
            {busy === 'test' ? spin : <PlugZap className="h-4 w-4" aria-hidden />} {busy === 'test' ? 'Probando…' : 'Probar conexión'}
          </button>}
          {!editing && p.configured && (isEnabled || p.encryption_ready && !p.credential_error) && (
            <button type="button" className={button} disabled={locked} onClick={() => setConfirm(isEnabled ? 'pause' : 'enable')}>
              <Power className="h-4 w-4" aria-hidden /> {isEnabled ? 'Desactivar' : 'Reactivar'}
            </button>
          )}
          {!editing && p.configured && !p.enabled && (
            <button type="button" className={button + ' text-rose-700 hover:bg-rose-50'} disabled={locked} onClick={() => setConfirm('remove')}>
              <Trash2 className="h-4 w-4" aria-hidden /> Eliminar clave
            </button>
          )}
          {!editing && <button type="button" className={button} disabled={!!busy || feedback?.type === 'reload'} onClick={load}>
            {busy === 'load' ? spin : <RefreshCw className="h-4 w-4" aria-hidden />} Actualizar
          </button>}
        </div>
      )}
      {confirm && (
        <EditorConfirmDialog
          title={confirm === 'remove' ? '¿Eliminar la clave de esta cuenta?' : confirm === 'pause' ? '¿Desactivar la IA de Bots?' :
            confirm === 'enable' ? '¿Reactivar la conexión?' : '¿Aplicar los cambios a todos los bots?'}
          onCancel={() => { if (!busy) setConfirm(undefined) }}
          actions={<>
            <button type="button" className={secondary} disabled={!!busy} onClick={() => setConfirm(undefined)}>Cancelar</button>
            <button type="button" disabled={!!busy} className={confirm === 'remove' ? button + ' bg-rose-700 text-white' : primary}
              onClick={() => void run(confirm)}>
              {busy ? spin : <KeyRound className="h-4 w-4" aria-hidden />}
              {confirm === 'remove' ? 'Eliminar de Clarín' : confirm === 'pause' ? 'Desactivar conexión' :
                confirm === 'enable' ? 'Verificar y reactivar' : 'Aplicar cambios'}
            </button>
          </>}
        >
          {confirm === 'remove' ? 'Clarín eliminará la clave guardada y cancelará los seguimientos y confirmaciones pendientes. Los bots conservarán sus ajustes y seguirán en pausa. Esta acción no revoca la clave en OpenAI.' :
            confirm === 'pause' ? 'Todos los bots de IA de esta cuenta quedarán en pausa. Se cancelarán los seguimientos y confirmaciones pendientes. Conservaremos los ajustes y la clave cifrada. Después tendrás que activar cada bot por separado.' :
              confirm === 'enable' ? 'Se verificará la clave guardada. Los bots seguirán en pausa hasta que los actives uno por uno.' : <>
                {candidateKey && <p>La nueva clave reemplazará la anterior para todos los bots de esta cuenta.</p>}
                {limit <= p.used_tokens && <p>El consumo actual alcanza el nuevo límite. Los bots dejarán de responder.</p>}
              </>}
        </EditorConfirmDialog>
      )}
    </section>
  )
}

export default BotAIConnection
