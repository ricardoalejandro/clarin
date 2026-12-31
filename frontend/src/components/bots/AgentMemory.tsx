'use client'
import { useCallback, useEffect, useId, useRef, useState, type RefObject } from 'react'
import { ArrowLeft, Brain, Check, ChevronDown, MessagesSquare, RotateCcw, Trash2 } from 'lucide-react'
import { api } from '@/lib/api'
import { botOptions } from './useBotWorkspace'
import { input, Note, primary, quiet, secondary } from './BotFields'
import type { ProfilePanel } from './AgentTraining'
import type { ListedEvent } from './AgentAgenda'
import { contextBounds, contextPeriod, defaultContext, formatTokens, maxTrialTurns, sameContext } from './conversationContext'

const periods = [30, 60, 180, 360, 720, 1440, 2880, 4320, 10080]

function ContextOptions({ profile, onChange }: ProfilePanel) {
  const id = useId()
  const value = profile.conversation_context ?? defaultContext
  const choices = periods.includes(value.minutes) ? periods : [...periods, value.minutes].sort((a, b) => a - b)

  const volume = 'tokens' in value ? value : { ...defaultContext, recall: value.recall, minutes: value.minutes }
  const threshold = Math.ceil(volume.tokens * 0.75)
  const tokenChoices = Array.from(new Set([2000, 4000, 8000, 12000, 16000, 24000, volume.tokens])).sort((a, b) => a - b)

  return (
    <section aria-label="Contexto de la conversación" className="rounded-2xl border border-slate-200 px-4 pb-4 pt-2">
      <div className="flex flex-wrap items-center justify-between gap-x-2 border-b border-slate-100 pb-1.5">
        <h4 className="font-semibold text-slate-900">Contexto por chat</h4>
        <button
          type="button"
          className={quiet + ' !gap-1.5 !px-2 !text-xs'}
          disabled={sameContext(value, defaultContext)}
          onClick={() => onChange({ conversation_context: { ...defaultContext } })}
          aria-label="Restablecer contexto predeterminado"
        >
          <RotateCcw size={14} aria-hidden /> Restablecer
        </button>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,210px),1fr))] gap-x-6 gap-y-4 py-3">
        <label className="block min-w-0">
          <span className="text-[13px] font-semibold text-slate-900">Volumen de conversación</span>
          <select
            aria-label="Volumen de conversación"
            aria-describedby={id + 'volume'}
            className={input + ' my-1.5 min-h-11'}
            value={'tokens' in value ? value.tokens : ''}
            onChange={e => onChange({ conversation_context: { ...volume, tokens: Number(e.target.value) } })}
          >
            {!('tokens' in value) && <option disabled value="">Límite anterior por cantidad</option>}
            {tokenChoices.map(n => <option key={n} value={n}>{formatTokens(n)}{n === 12000 ? ' · Recomendado' : ''}</option>)}
          </select>
          <span id={id + 'volume'} className="block text-xs leading-[18px] text-slate-600">
            {'tokens' in value ? 'Los tokens son fragmentos de texto. El cálculo es aproximado.' :
              'Mantienes el ajuste anterior. Elige un volumen para activar el resumen con IA.'}
          </span>
        </label>
        <label className="block min-w-0">
          <span className="text-[13px] font-semibold text-slate-900">Periodo de conversación</span>
          <select
            className={input + ' my-1.5 min-h-11'}
            aria-label="Periodo de conversación"
            value={value.minutes}
            onChange={e => onChange({ conversation_context: { ...value, minutes: Number(e.target.value) } })}
          >
            {choices.map(n => <option key={n} value={n}>{contextPeriod(n)}</option>)}
          </select>
          <span className="block text-xs leading-[18px] text-slate-600">Se aplica a los intercambios recientes y al resumen.</span>
        </label>
      </div>
      {'tokens' in value && (
        <div className="mb-3 rounded-xl bg-emerald-50/80 p-3 text-xs leading-5 text-emerald-950">
          <div className="flex flex-wrap items-center justify-between gap-x-3">
            <span className="inline-flex items-center gap-1.5 font-semibold"><Brain size={15} aria-hidden />Resumen con IA</span>
            <span className="tabular-nums">Desde {formatTokens(threshold)} · 75 %</span>
          </div>
          <p className="mt-1">El agente selecciona las citas importantes de la parte más antigua y conserva el diálogo reciente. Lo hace al responder, sin otra consulta a OpenAI.</p>
        </div>
      )}
      <label className="block">
        <span className="flex flex-wrap items-center justify-between gap-x-2 text-[13px] font-semibold text-slate-900">
          Buscar en el historial
          <span aria-hidden className="rounded-lg bg-slate-100 px-2 py-1 text-xs tabular-nums text-slate-700">
            {value.recall ? 'Hasta ' + value.recall + (value.recall === 1 ? ' mensaje' : ' mensajes') : 'Desactivado'}
          </span>
        </span>
        <input type="range" min={0} max={contextBounds.recall[1]} step={1} value={value.recall}
          aria-label="Buscar en el historial" aria-describedby={id + 'recall'}
          aria-valuetext={value.recall ? String(value.recall) : 'Desactivado'}
          className="block h-11 w-full cursor-pointer rounded-xl accent-emerald-700 focus-visible:outline-emerald-700"
          onChange={e => onChange({ conversation_context: { ...value, recall: e.target.valueAsNumber } })} />
        <span id={id + 'recall'} className="block text-xs leading-[18px] text-slate-600">
          Permite recuperar mensajes del mismo chat de hasta 7 días atrás, incluidos acuerdos con el equipo. En cero se desactiva.
        </span>
      </label>
      <p className="mt-3 border-t border-slate-100 pt-3 text-xs leading-[18px] text-slate-600">
        Más contexto puede aumentar el coste de cada respuesta. La prueba privada termina tras 30 minutos de inactividad.
      </p>
    </section>
  )
}

export function MemorySettings({ profile, onChange, onManage }: ProfilePanel & { onManage?: () => void }) {
  return (
    <>
      <div>
        <h3 className="font-semibold text-slate-900">Memoria del agente</h3>
        <p className="mt-1 text-xs leading-5 text-slate-600">
          Elige cuánto puede recordar este agente al responder en cada chat.
        </p>
      </div>
      <ContextOptions profile={profile} onChange={onChange} />
      <div className="rounded-2xl border border-slate-200 p-4">
        <button
          type="button"
          className="flex min-h-11 w-full items-center justify-between gap-3 rounded-xl text-left font-semibold text-slate-900 focus-visible:outline-emerald-700"
          role="switch"
          aria-checked={!!profile.memory_enabled}
          onClick={() => onChange({ memory_enabled: !profile.memory_enabled })}
        >
          Recordar preferencias
          <span
            className={
              'flex h-6 w-11 shrink-0 items-center rounded-full p-1 ' +
              (profile.memory_enabled ? 'bg-emerald-700' : 'bg-slate-300')
            }
          >
            <span
              className={
                'h-4 w-4 rounded-full bg-white shadow motion-safe:transition-transform ' +
                (profile.memory_enabled ? 'translate-x-5' : '')
              }
            />
          </span>
        </button>
        <p className="text-xs leading-5 text-slate-600">
          Conserva durante 7 días el idioma, trato, nivel de detalle, día de la semana y evento de interés que el
          cliente indica expresamente. Comparte estas preferencias con OpenAI para personalizar respuestas.
        </p>
        {!profile.memory_enabled && (
          <p className="mt-2 text-xs text-slate-500">
            Publicar con esta opción desactivada elimina las preferencias del agente.
          </p>
        )}
      </div>
      {onManage ? (
        <button type="button" className={secondary} onClick={onManage}>
          <MessagesSquare size={16} />
          Ver memoria por conversación
        </button>
      ) : (
        <Note icon={Brain}>
          Al publicar el agente y conectar la línea, podrás consultar y editar su memoria por conversación.
        </Note>
      )}
      <p className="text-xs leading-5 text-slate-500">
        La prueba privada solo usa sus propios mensajes. Tras 30 minutos sin actividad pierde el contexto. Vaciar el contexto conserva el historial de Chats.
      </p>
    </>
  )
}

const fields = {
  language: ['Idioma', { es: 'Español', en: 'Inglés', pt: 'Portugués', fr: 'Francés' }],
  tone: ['Trato', { formal: 'Formal', informal: 'Informal' }],
  detail: ['Respuestas', { brief: 'Breves', detailed: 'Detalladas' }],
  day: [
    'Día preferido',
    {
      monday: 'Lunes',
      tuesday: 'Martes',
      wednesday: 'Miércoles',
      thursday: 'Jueves',
      friday: 'Viernes',
      saturday: 'Sábado',
      sunday: 'Domingo',
    },
  ],
  event_id: ['Evento de interés', {}],
} as const
type Preferences = Partial<Record<keyof typeof fields, string>>
type Exchange = { question: string; answer: string; day?: string }
type Memory = {
  version: string
  enabled: boolean
  preferences: Preferences
  events: ListedEvent[]
  turns: Exchange[]
  summary?: Exchange[]
  expires_at?: string
  source?: string
}
type Result = { account_id: string; publication_id: string; chat_id: string; memory: Memory }
type Action = 'view' | 'save' | 'forget' | 'clear_context'
type Props = {
  account: string
  user: string
  bot: string
  publication: string
  chat: string
  name: string
  back: () => void
  backRef?: RefObject<HTMLButtonElement | null>
  onLock: (v: boolean) => void
  onFailure: (response: { status?: number; accessInterrupted?: boolean; error?: string }) => boolean
}

function validExchanges(turns: Exchange[], max: number) {
  return Array.isArray(turns) && turns.length <= max &&
    turns.every(turn => turn && typeof turn.question === 'string' && typeof turn.answer === 'string' &&
      (turn.day === undefined || (typeof turn.day === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(turn.day))))
}

function Exchanges({ turns }: { turns: Exchange[] }) {
  const [count, setCount] = useState(8)
  return (
    <>
      {count < turns.length && (
        <button type="button" className={quiet + ' w-full justify-center text-xs'} onClick={() => setCount(n => n + 12)}>
          {turns.length - count === 1 ? 'Ver 1 intercambio anterior' :
            'Ver ' + Math.min(12, turns.length - count) + ' intercambios anteriores'}
        </button>
      )}
      {turns.slice(-count).map((turn, i) => (
        <div key={i} className="space-y-1 rounded-xl bg-slate-50 p-3 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]">
          {turn.day && <p className="text-xs text-slate-500">{turn.day.split('-').reverse().join('/')}</p>}
          {turn.question && <p><strong>Cliente</strong> · {turn.question}</p>}
          {turn.answer && <p><strong>Agente</strong> · {turn.answer}</p>}
        </div>
      ))}
    </>
  )
}

export function ChatMemory({ account, user, bot, publication, chat, name, back, backRef, onLock, onFailure }: Props) {
  const [memory, setMemory] = useState<Memory>()
  const [draft, setDraft] = useState<Preferences>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [confirm, setConfirm] = useState<Action | 'leave'>()
  const active = useRef<AbortController | null>(null)
  const callbacks = useRef({ onLock, onFailure })
  callbacks.current = { onLock, onFailure }
  const request = useCallback(
    async (action: Action, version?: string, preferences?: Preferences) => {
      if (active.current) return
      const controller = new AbortController()
      active.current = controller
      const timeout = window.setTimeout(() => controller.abort(), 15000)
      setBusy(true)
      setError('')
      setNotice('')
      setConfirm(undefined)
      callbacks.current.onLock(action !== 'view')
      try {
        const response = await api<Result>('/api/ai-bots/' + bot + '/conversations/' + chat + '/memory', {
          ...botOptions(account, user),
          signal: controller.signal,
          method: 'POST',
          body: JSON.stringify({
            publication_id: publication,
            action,
            ...(action !== 'view' ? { confirmed: true, version, preferences } : {}),
          }),
        })
        if (active.current !== controller || callbacks.current.onFailure(response)) return
        const data = response.data
        if (
          !response.success ||
          data?.account_id !== account ||
          data.publication_id !== publication ||
          data.chat_id !== chat ||
          !data.memory?.version ||
          !validExchanges(data.memory.turns, maxTrialTurns) ||
          (data.memory.summary !== undefined && !validExchanges(data.memory.summary, contextBounds.compact[1])) ||
          !Array.isArray(data.memory.events) ||
          !data.memory.preferences
        ) {
          setError(
            response.status === 409
              ? 'La conversación cambió. Actualiza la memoria antes de continuar.'
              : 'No se pudo verificar la memoria. Actualiza para comprobar el estado.'
          )
          return
        }
        setMemory(data.memory)
        setDraft(data.memory.preferences)
        if (action !== 'view')
          setNotice(
            action === 'save'
              ? 'Preferencias guardadas.'
              : action === 'forget'
                ? 'Preferencias y contexto eliminados.'
                : 'Contexto vaciado.'
          )
      } catch {
        if (active.current === controller) setError('No se pudo verificar la operación.')
      } finally {
        window.clearTimeout(timeout)
        if (active.current === controller) {
          active.current = null
          setBusy(false)
          callbacks.current.onLock(false)
        }
      }
    },
    [account, user, bot, chat, publication]
  )
  useEffect(() => {
    void request('view')
    return () => {
      active.current?.abort()
      active.current = null
      callbacks.current.onLock(false)
    }
  }, [request])
  const keys = Object.keys(fields) as (keyof Preferences)[]
  const dirty = memory && keys.some((k) => (draft[k] || '') !== (memory.preferences[k] || ''))
  return (
    <div className="space-y-4 p-4 sm:p-6">
      <div className="flex items-center gap-3">
        <button
          type="button"
          disabled={busy && !!memory}
          className={quiet + ' !px-2'}
          ref={backRef}
          aria-label="Volver a conversaciones"
          onClick={() => {
            if (confirm) setConfirm(undefined)
            else if (dirty) setConfirm('leave')
            else back()
          }}
        >
          <ArrowLeft size={16} />
        </button>
        <div className="min-w-0">
          <h3 className="font-semibold text-slate-900">Memoria</h3>
          <p className="truncate text-xs text-slate-500">{name}</p>
        </div>
      </div>
      {error && (
        <p role="alert" className="rounded-xl bg-rose-50 p-3 text-xs text-rose-800">
          {error}{' '}
          <button type="button" className="font-semibold underline" onClick={() => void request('view')}>
            Actualizar
          </button>
        </p>
      )}
      {busy && (
        <p role="status" className="text-xs text-slate-600">
          Comprobando memoria…
        </p>
      )}
      {notice && (
        <p role="status" className="text-xs text-emerald-700">
          {notice}
        </p>
      )}
      {confirm && (
        <div className="space-y-2 rounded-xl bg-amber-50 p-3 text-sm text-amber-950">
          <p>
            {confirm === 'forget'
              ? '¿Olvidar las preferencias y el contexto de este chat?'
              : confirm === 'clear_context'
                ? '¿Vaciar el contexto y conservar las preferencias?'
                : confirm === 'leave'
                  ? '¿Salir sin guardar las preferencias?'
                  : '¿Usar estas preferencias durante 7 días?'}
          </p>
          <p className="text-xs">{confirm === 'forget' || confirm === 'clear_context'
            ? 'El agente dejará de consultar los mensajes, el resumen y las solicitudes anteriores. El equipo conservará el historial, las solicitudes y el estado de atención.'
            : 'El historial y el estado de atención del chat se conservan.'}</p>
          <button type="button" className={quiet} onClick={() => setConfirm(undefined)}>
            Cancelar
          </button>
          <button
            type="button"
            className={primary}
            onClick={() =>
              confirm === 'leave'
                ? back()
                : void request(confirm, memory?.version, confirm === 'save' ? draft : undefined)
            }
          >
            Confirmar
          </button>
        </div>
      )}
      {memory && !confirm && (
        <fieldset disabled={busy || !!error} className="min-w-0 space-y-4">
          {memory.enabled ? (
            <>
              <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,155px),1fr))] gap-3">
                {keys.map((k) => {
                  const [label, choices] = fields[k]
                  const options: [string, string][] =
                    k === 'event_id' ? memory.events.map((e) => [e.id, e.name]) : Object.entries(choices)
                  if (!options.length) return null
                  return (
                    <label key={k} className="min-w-0 text-xs font-medium text-slate-700">
                      {label}
                      <select
                        className={input + ' mt-1'}
                        value={draft[k] || ''}
                        onChange={(e) => setDraft({ ...draft, [k]: e.target.value || undefined })}
                      >
                        <option value="">Sin preferencia</option>
                        {options.map(([v, text]) => (
                          <option key={v} value={v}>
                            {text}
                          </option>
                        ))}
                      </select>
                    </label>
                  )
                })}
              </div>
              {memory.expires_at && (
                <p className="text-xs text-slate-500">
                  {memory.source === 'team' ? 'Editada por el equipo' : 'Indicada por el cliente'} · Vence el{' '}
                  {new Date(memory.expires_at).toLocaleDateString('es-PE', { timeZone: 'America/Lima' })}
                </p>
              )}
              <div className="flex flex-wrap gap-2">
                <button
                  type="button"
                  className={primary}
                  disabled={!dirty || !Object.values(draft).some(Boolean)}
                  onClick={() => setConfirm('save')}
                >
                  <Check size={15} />
                  Guardar preferencias
                </button>
                <button
                  type="button"
                  className={quiet + ' !text-rose-700'}
                  onClick={() => setConfirm('forget')}
                >
                  <Trash2 size={15} />
                  Olvidar todo
                </button>
              </div>
            </>
          ) : (
            <Note icon={Brain}>Las preferencias están desactivadas. El agente todavía puede consultar el historial de este chat.</Note>
          )}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h4 className="font-semibold text-slate-900">Contexto reciente</h4>
            <button type="button" className={secondary} disabled={!!dirty} onClick={() => setConfirm('clear_context')}>
              Vaciar contexto
            </button>
          </div>
          {!!memory.summary?.length && (
            <details className="group rounded-xl border border-slate-200 px-3">
              <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 text-[13px] font-semibold text-emerald-800 focus-visible:outline-emerald-700">
                Resumen anterior · {memory.summary.length}
                <ChevronDown aria-hidden size={16} className="shrink-0 motion-safe:transition-transform group-open:rotate-180" />
              </summary>
              <div className="space-y-2 pb-3">
                <p className="text-xs leading-5 text-slate-600">Selección de citas de la conversación. Se vuelve a comprobar el origen antes de usarlas.</p>
                <Exchanges turns={memory.summary} />
              </div>
            </details>
          )}
          <Exchanges turns={memory.turns} />
          {!memory.turns.length && (
            <p className="text-xs text-slate-500">Sin intercambios recientes disponibles.</p>
          )}
          <p className="text-xs leading-5 text-slate-600">Según los ajustes de memoria, el agente también puede buscar acuerdos en el historial de este chat.</p>
        </fieldset>
      )}
    </div>
  )
}
