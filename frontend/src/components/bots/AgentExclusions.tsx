'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { CheckCircle2, Loader2, RefreshCw, Search, ShieldMinus, X } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { api } from '@/lib/api'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { input, primary, quiet, secondary } from './BotFields'
import { parsePilot } from './botStudio'
import { botOptions, type AccessInterruption } from './useBotWorkspace'

type Scope = {
  account: string
  user: string
  bot: string
  name?: string
  onAccessFailure: (
    response: { status?: number; accessInterrupted?: boolean; error?: string },
    attempt: AccessInterruption
  ) => boolean
}
type Props = Scope & { phone?: string; onClose: () => void }
type List = { account_id: string; bot_id: string; version: string; phones: string[]; limit: number }
type Edit = { action: 'add' | 'remove'; phones: string[]; version: string; confirmed: true }
const updated = 'clarin:agent-exclusions-updated'
const valid = /^[1-9]\d{6,14}$/

function usable(list: List | undefined, account: string, bot: string): list is List {
  return (
    list?.account_id === account &&
    list.bot_id === bot &&
    /^[a-f0-9]{64}$/.test(list.version) &&
    Number.isInteger(list.limit) &&
    list.limit > 0 &&
    list.limit <= 500 &&
    Array.isArray(list.phones) &&
    list.phones.length <= list.limit &&
    new Set(list.phones).size === list.phones.length &&
    list.phones.every((p) => typeof p === 'string' && valid.test(p))
  )
}

// Match server formatting. Splitting on newlines first prevents two numbers
// pasted from a spreadsheet from being concatenated into a third number.
export function exclusionDraft(text: string, current: string[], limit: number) {
  const entries = text
    .split(/[,;\r\n]/)
    .map((n) => n.trim().replace(/\u00a0/g, ' '))
    .filter(Boolean)
  const phones: string[] = []
  let error = ''
  for (const number of entries) {
    const phone = number.replace(/[ ().-]/g, '').replace(/^\+|^00/, '')
    if (
      number.length > 48 ||
      !/^[+]?(?:[0-9]|\([0-9]+\))(?:[-. ]*(?:[0-9]|\([0-9]+\)))*$/.test(number) ||
      !valid.test(phone)
    ) {
      error = 'Revisa el número ' + (phones.length + 1) + '. Incluye el código de país y de 7 a 15 dígitos.'
    } else if (phones.includes(phone)) error = 'Has repetido +' + phone + '.'
    else if (current.includes(phone)) error = '+' + phone + ' ya está en las excepciones.'
    else if (current.length + phones.length >= limit) error = 'El máximo es de ' + limit + ' números por agente.'
    if (error) break
    phones.push(phone)
  }
  return { phones, error }
}

function useExclusions({ account, user, bot, onAccessFailure }: Scope) {
  const [data, setData] = useState<List>()
  const [busy, setBusy] = useState<'view' | 'save'>()
  const [error, setError] = useState('')
  const active = useRef<AbortController | null>(null)

  const request = useCallback(
    async (change?: Edit, refreshSummary = false) => {
      if (!bot || (active.current && !refreshSummary)) return
      // A summary read started before a successful edit must not win.
      if (refreshSummary) active.current?.abort()
      const controller = new AbortController()
      active.current = controller
      const timer = window.setTimeout(() => controller.abort(), 15000)
      const send = (body: Edit | { action: 'view' }) =>
        api<List>('/api/ai-bots/' + bot + '/exclusions', {
          method: 'POST',
          signal: controller.signal,
          ...botOptions(account, user),
          body: JSON.stringify(body),
        })
      setBusy(change ? 'save' : 'view')
      setError('')
      const current = () => active.current === controller && !controller.signal.aborted
      const interrupted = (response: Parameters<typeof onAccessFailure>[0]) => {
        if (!onAccessFailure(response, { action: 'conversations' })) return false
        setData(undefined)
        return true
      }
      try {
        let response = await send(change || { action: 'view' })
        if (!current() || interrupted(response)) return
        const conflict = !!change && response.status === 409
        if (conflict) {
          // A stale write is never replayed with a newer version.
          response = await send({ action: 'view' })
          if (!current() || interrupted(response)) return
        }
        const list = response.data
        if (
          !response.success ||
          !usable(list, account, bot) ||
          (change &&
            !conflict &&
            (list.version === change.version ||
              change.phones.some((phone) => list.phones.includes(phone) !== (change.action === 'add'))))
        ) {
          setData(undefined)
          setError(response.error || 'No se pudo comprobar la lista de excepciones.')
          return
        }
        setData(list)
        if (change) window.dispatchEvent(new Event(updated))
        if (conflict) {
          setError('Las excepciones cambiaron. Revisa la lista actualizada antes de continuar.')
          return
        }
        return list
      } catch {
        if (current()) {
          setData(undefined)
          setError('No se pudo comprobar la lista. Actualízala antes de continuar.')
        }
      } finally {
        window.clearTimeout(timer)
        if (active.current === controller) {
          if (controller.signal.aborted) {
            setData(undefined)
            setError('Se agotó el tiempo de espera. Actualiza la lista para comprobar el resultado.')
          }
          active.current = null
          setBusy(undefined)
        }
      }
    },
    [account, user, bot, onAccessFailure]
  )

  useEffect(() => {
    void request()
    return () => {
      active.current?.abort()
      active.current = null
    }
  }, [request])
  return { data: usable(data, account, bot) ? data : undefined, busy, error, request }
}

export function AgentExclusionSection({ pilot, ...scope }: Scope & { pilot: string }) {
  const { data, error, request } = useExclusions(scope)
  const [open, setOpen] = useState(false)
  useEffect(() => {
    // The Conversations shortcut manages this same list. The event carries
    // no personal details and every read must re-authorize its own scope.
    const refresh = () => {
      void request(undefined, true)
    }
    window.addEventListener(updated, refresh)
    window.addEventListener('focus', refresh)
    return () => {
      window.removeEventListener(updated, refresh)
      window.removeEventListener('focus', refresh)
    }
  }, [request])
  const overlap = parsePilot(pilot, '').phones.filter((phone) => data?.phones.includes(phone))
  return (
    <section className="rounded-xl border border-slate-200 bg-slate-50/60 p-3" aria-label="Excepciones de WhatsApp">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 font-semibold text-slate-800">
          <ShieldMinus size={17} className="text-slate-500" aria-hidden />
          Excepciones
          {data && (
            <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs tabular-nums">{data.phones.length}</span>
          )}
        </h3>
        {scope.bot && (
          <button type="button" className={secondary} onClick={() => setOpen(true)}>
            Gestionar excepciones
          </button>
        )}
      </div>
      <p className="mt-1 text-xs leading-5 text-slate-600">
        {scope.bot
          ? 'Este agente nunca responderá a los números excluidos, ni siquiera en pruebas. El equipo podrá seguir escribiéndoles.'
          : 'Guarda el agente para excluir números. Puedes hacerlo antes de conectar una línea.'}
      </p>
      {error && (
        <p role="alert" className="mt-1 text-xs text-amber-800">
          Abre la lista para comprobar las excepciones.
        </p>
      )}
      {!!overlap.length && (
        <p role="status" className="mt-2 text-xs leading-5 text-amber-900">
          {overlap.length === 1 ? 'El número de prueba está excluido' : 'Estos números de prueba están excluidos'} ·{' '}
          {overlap.map((n) => '+' + n).join(', ')}
        </p>
      )}
      {open && <AgentExclusions {...scope} onClose={() => setOpen(false)} />}
    </section>
  )
}

export function AgentExclusions(props: Props) {
  return <ExclusionDialog key={[props.account, props.user, props.bot, props.phone].join(':')} {...props} />
}

function ExclusionDialog(props: Props) {
  const { data, busy, request, error } = useExclusions(props)
  const [text, setText] = useState('')
  const [notice, setNotice] = useState('')
  const [remove, setRemove] = useState('')
  const [discard, setDiscard] = useState(false)
  const [search, setSearch] = useState('')
  const [query, setQuery] = useDebouncedValue(search)
  const [shown, setShown] = useState(12)
  const [shortcut, setShortcut] = useState(props.phone)
  const confirm = useRef<HTMLButtonElement>(null)
  const field = useRef<HTMLTextAreaElement>(null)
  const previous = useRef<HTMLButtonElement>(null)
  const [returnTo, setReturnTo] = useState('')
  const selected = shortcut && data && data.phones.includes(shortcut) ? shortcut : remove
  const source = shortcut && !selected ? '+' + shortcut : text
  const draft = exclusionDraft(source, data?.phones || [], data?.limit || 500)
  const filtered = data?.phones.filter((phone) => !query || phone.includes(query)) || []
  const saving = busy === 'save'

  useEffect(() => {
    if (selected || discard) confirm.current?.focus()
    else if (previous.current) previous.current.focus()
    else field.current?.focus({ preventScroll: true })
  }, [selected, discard, !!data])

  function close() {
    if (saving) return
    if (selected || discard) {
      setShortcut(undefined)
      setRemove('')
      setDiscard(false)
    } else if (text.trim()) {
      setReturnTo('')
      setDiscard(true)
    } else props.onClose()
  }

  async function save() {
    if (!data || busy || (!selected && (draft.error || !draft.phones.length))) return
    const phones = selected ? [selected] : draft.phones
    const result = await request({
      action: selected ? 'remove' : 'add',
      phones,
      version: data.version,
      confirmed: true,
    })
    setShortcut(undefined)
    setRemove('')
    setReturnTo('')
    setNotice('')
    if (!result) {
      if (!selected) setText(source)
      return
    }
    if (!selected) setText('')
    setSearch('')
    setQuery('')
    setShown(12)
    setNotice(
      selected
        ? 'Se quitó +' + selected + '. Se mantienen las pausas y solo se evaluarán mensajes nuevos.'
        : phones.length === 1
          ? '+' + phones[0] + ' quedó excluido.'
          : phones.length + ' números quedaron excluidos.'
    )
    requestAnimationFrame(() => field.current?.focus())
  }

  return (
    <AdminFormDialog
      open
      size="account"
      icon={ShieldMinus}
      title="Excepciones de WhatsApp"
      description={
        <span className="block truncate">
          {props.name || 'Este agente'}
          {data && ' · ' + data.phones.length + ' de ' + data.limit + ' números'}
        </span>
      }
      onClose={close}
      busy={saving}
      initialFocusRef={field}
      footer={
        discard ? (
          <>
            <button ref={confirm} type="button" className={secondary} onClick={close}>
              Seguir editando
            </button>
            <button type="button" className={quiet + ' !text-rose-700'} onClick={props.onClose}>
              Descartar y cerrar
            </button>
          </>
        ) : selected ? (
          <>
            <button ref={confirm} type="button" disabled={saving} className={secondary} onClick={close}>
              Cancelar
            </button>
            <button type="button" disabled={!!busy} className={primary} onClick={() => void save()}>
              {saving ? 'Guardando…' : 'Quitar excepción'}
            </button>
          </>
        ) : (
          <>
            <button type="button" className={secondary} disabled={saving} onClick={close}>
              Cerrar
            </button>
            {data && (
              <button
                type="button"
                className={primary}
                disabled={!!busy || !draft.phones.length || !!draft.error}
                onClick={() => void save()}
              >
                <ShieldMinus size={16} aria-hidden />
                {saving
                  ? 'Guardando…'
                  : draft.phones.length > 1 && !draft.error
                    ? 'Excluir ' + draft.phones.length + ' números'
                    : 'Excluir número'}
              </button>
            )}
          </>
        )
      }
    >
      {discard ? (
        <p className="text-sm text-slate-700">Hay números sin guardar. ¿Quieres descartar esos cambios?</p>
      ) : selected ? (
        <div>
          <h3 className="text-base font-semibold text-slate-900">¿Quitar +{selected} de las excepciones?</h3>
          <p className="mt-2 text-sm leading-6 text-slate-600">
            El agente podrá responder a mensajes nuevos si la configuración lo permite. Las pausas actuales se
            mantendrán.
          </p>
        </div>
      ) : (
        <div className="space-y-4">
          {error && (
            <p role="alert" className="rounded-xl bg-amber-50 p-3 text-sm text-amber-900">
              {error}
            </p>
          )}
          {busy === 'view' && (
            <p role="status" className="flex items-center justify-center gap-2 py-4 text-sm text-slate-600">
              <Loader2 className="motion-safe:animate-spin" size={16} />
              Consultando excepciones…
            </p>
          )}
          {!data && !busy && (
            <button type="button" className={secondary} onClick={() => void request()}>
              <RefreshCw size={15} />
              Actualizar lista
            </button>
          )}
          {data && (
            <>
              <p className="text-sm leading-5 text-slate-600">
                Las excepciones se aplican al guardar, sin reactivar el agente. No bloquean a nadie en WhatsApp. Un
                envío ya iniciado podría llegar.
              </p>
              <label className="block text-sm font-semibold text-slate-800">
                Números con código de país
                <textarea
                  ref={field}
                  inputMode="tel"
                  value={source}
                  rows={2}
                  maxLength={24500}
                  disabled={saving}
                  placeholder="+51 900 000 001, +51 900 000 002"
                  className={input + ' mt-1.5 resize-y font-normal'}
                  onChange={(event) => {
                    setShortcut(undefined)
                    setText(event.target.value)
                    setNotice('')
                  }}
                />
              </label>
              <p
                className={'!mt-1.5 text-xs leading-5 ' + (draft.error ? 'text-rose-700' : 'text-slate-500')}
                role={draft.error ? 'alert' : undefined}
              >
                {draft.error || 'Separa los números con comas o saltos de línea.'}
              </p>
              {notice && (
                <p
                  role="status"
                  className="flex items-start gap-2 rounded-xl bg-emerald-50 p-3 text-sm text-emerald-900"
                >
                  <CheckCircle2 className="shrink-0" size={16} />
                  {notice}
                </p>
              )}
              <div className="flex items-center justify-between gap-3 border-t border-slate-100 pt-2">
                <h3 className="text-sm font-semibold text-slate-900">Números excluidos · {data.phones.length}</h3>
                <button
                  type="button"
                  className={quiet + ' !px-2'}
                  aria-label="Actualizar lista"
                  disabled={!!busy}
                  onClick={() => {
                    setNotice('')
                    void request()
                  }}
                >
                  <RefreshCw size={16} aria-hidden />
                </button>
              </div>
              {(data.phones.length > 8 || search) && (
                <div className="relative !mt-1">
                  <Search size={15} aria-hidden className="absolute left-3 top-3.5 text-slate-500" />
                  <input
                    type="tel"
                    aria-label="Filtrar números excluidos"
                    placeholder="Buscar número"
                    className={input + ' !px-10'}
                    value={search}
                    onChange={(event) => {
                      const digits = event.target.value.replace(/\D/g, '').slice(0, 15)
                      setSearch(digits)
                      if (!digits) setQuery('')
                      setShown(12)
                    }}
                  />
                  {search && (
                    <button
                      type="button"
                      className={quiet + ' absolute inset-y-0 right-0 !px-2'}
                      aria-label="Limpiar búsqueda"
                      onClick={() => {
                        setSearch('')
                        setQuery('')
                      }}
                    >
                      <X size={15} />
                    </button>
                  )}
                </div>
              )}
              {search !== query && (
                <p role="status" className="text-xs text-slate-500">
                  Filtrando…
                </p>
              )}
              {!filtered.length ? (
                <p className="!mt-1 text-sm text-slate-500">
                  {data.phones.length ? 'No hay coincidencias.' : 'Aún no hay números excluidos.'}
                </p>
              ) : (
                <ul className="!mt-1 divide-y divide-slate-100">
                  {filtered.slice(0, shown).map((phone) => (
                    <li key={phone} className="flex flex-wrap items-center justify-between gap-1 py-0.5">
                      <span className="text-sm tabular-nums text-slate-800">+{phone}</span>
                      <button
                        type="button"
                        disabled={!!busy || search !== query}
                        className={quiet}
                        aria-label={'Quitar +' + phone}
                        ref={returnTo === phone ? previous : undefined}
                        onClick={() => {
                          setReturnTo(phone)
                          setRemove(phone)
                        }}
                      >
                        Quitar
                      </button>
                    </li>
                  ))}
                </ul>
              )}
              {filtered.length > shown && (
                <button type="button" className={secondary + ' w-full'} onClick={() => setShown(shown + 24)}>
                  Ver más números
                </button>
              )}
            </>
          )}
        </div>
      )}
    </AdminFormDialog>
  )
}
