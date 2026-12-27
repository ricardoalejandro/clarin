'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { AtSign, Loader2, MessageCircle } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { validateWhatsAppUsername } from '@/lib/whatsappUsername'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'

export interface UsernameLine {
  id: string
  name: string
  phone?: string | null
  provider?: string | null
  status: string
  deletion?: unknown
  runtime_capabilities?: { can_start_chat?: boolean; can_check_whatsapp?: boolean }
}

interface Props {
  query: string
  devices: UsernameLine[]
  onOpeningChange?: (opening: boolean) => void
  contactId?: string
  onOpen: (chatId: string, deviceId: string) => void
}

type Result = { proof: string; expires: number }
const action = 'inline-flex min-h-11 items-center justify-center gap-1.5 rounded-lg px-2 text-xs font-semibold text-emerald-800 hover:bg-emerald-50 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-60'

function headers() {
  return { Authorization: 'Bearer ' + localStorage.getItem('token'), 'Content-Type': 'application/json' }
}

// This subtree owns its timer and request. It never shares a pending flag,
// abort signal or results collection with inbox/contacts/message search.
export function WhatsAppUsernameSearch(props: Props) {
  const query = props.query.trim()
  if (!query.startsWith('@')) return null
  if (validateWhatsAppUsername(query)) return <p className="px-3 py-2 text-xs text-slate-600">Escribe el @usuario completo para buscar en WhatsApp.</p>
  const lines = props.devices.filter(d => !d.deletion && (d.provider || 'whatsapp_web') === 'whatsapp_web' && d.status === 'connected'
    && d.runtime_capabilities?.can_start_chat && d.runtime_capabilities.can_check_whatsapp)
  if (!lines.length) return <p className="px-3 py-2 text-xs text-slate-600">Conecta una línea de WhatsApp Web para buscar por usuario.</p>
  return <ChooseLine key={[query, props.contactId, ...lines.map(d => d.id)].join(':')} {...props} devices={lines} query={query} />
}

function ChooseLine({ devices, ...props }: Props) {
  const [chosen, choose] = useState(devices.length === 1 ? devices[0].id : '')
  const [opening, setOpening] = useState(false)
  const describe = (line: UsernameLine) => [line.name, line.phone].filter(Boolean).join(' · ') || 'Línea de WhatsApp'
  return <section aria-label="Buscar usuario en WhatsApp" className="border-b border-slate-100 bg-white px-3 py-2">
    <div className="flex items-center gap-2 break-words text-xs font-semibold text-slate-600"><AtSign className="h-4 w-4 shrink-0" /><span className="min-w-0">{devices.length === 1 ? describe(devices[0]) : 'Usuarios de WhatsApp'}</span></div>
    {devices.length > 1 && <div className="mt-1 flex flex-wrap gap-1" role="group" aria-label="Línea para buscar">
      {devices.map(line => <button type="button" key={line.id} disabled={opening} className={action + ' max-w-full border aria-pressed:border-emerald-600 aria-pressed:bg-emerald-50'} aria-pressed={chosen === line.id} onClick={() => choose(line.id)}><span className="break-words">{describe(line)}</span></button>)}
    </div>}
    {chosen ? <Lookup key={chosen} {...props} device={chosen} onOpeningChange={busy => { setOpening(busy); props.onOpeningChange?.(busy) }} /> : <p className="mt-1 text-xs text-slate-500">Elige la línea para consultar este usuario.</p>}
  </section>
}

function Lookup({ query, device, contactId, onOpen, onOpeningChange }: Omit<Props, 'devices'> & { device: string }) {
  const [result, setResult] = useState<Result>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [needsKey, setNeedsKey] = useState(false)
  const keyHint = useId()
  const keyInput = useRef<HTMLInputElement>(null)
  const request = useRef<AbortController | null>(null)
  const [scope] = useState(getAuthScope)
  async function run(match?: Result) {
    if (request.current || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return
    const key = keyInput.current?.value.trim().toUpperCase()
    if (needsKey && (!key || !/^(?:[0-9]{4}|[A-Z0-9]{6})$/.test(key))) {
      setError('Revisa el formato de la clave de contacto.')
      keyInput.current?.focus()
      return
    }
    const controller = new AbortController()
    request.current = controller
    const current = () => !controller.signal.aborted && scope === getAuthScope()
    if (match) onOpeningChange?.(true)
    const timeout = window.setTimeout(() => {
      if (!current()) return
      controller.abort()
      request.current = null
      setBusy(false)
      setResult(undefined)
      if (match) onOpeningChange?.(false)
      setError(match ? 'No pudimos confirmar la apertura. Comprueba si ya se vinculó la conversación.' : 'WhatsApp tardó demasiado. Vuelve a intentarlo.')
    }, 15000)
    setBusy(true)
    setError('')
    try {
      const response = await fetch('/api/chats/username/' + (match ? 'open' : 'resolve'), {
        method: 'POST', headers: headers(), signal: controller.signal, cache: 'no-store',
        body: JSON.stringify({ username: query, device_id: device, contact_id: contactId, key, ...match }),
      })
      const data = await response.json().catch(() => ({}))
      if (!current()) return
      if (!response.ok || !data.success) {
        if (data.code === 'username_key') {
          setNeedsKey(true)
          if (keyInput.current) keyInput.current.value = ''
        } else if (data.code !== 'invalid_request') setNeedsKey(false)
        throw new Error(response.status === 429 ? 'Demasiadas consultas. Intenta más tarde.' : data.error || 'No pudimos consultar WhatsApp.')
      }
      if (match && data.chat_id) {
        if (keyInput.current) keyInput.current.value = ''
        onOpen(data.chat_id, device)
      } else if (!match && data.proof && data.expires) {
        setResult({ proof: data.proof, expires: data.expires })
      } else throw new Error('WhatsApp no confirmó la identidad.')
    } catch (cause) {
      if (current()) {
        setResult(undefined)
        setError(cause instanceof Error && !(cause instanceof TypeError) ? cause.message : 'No pudimos conectar con WhatsApp.')
      }
    } finally {
      window.clearTimeout(timeout)
      if (current()) {
        setBusy(false)
        if (match) onOpeningChange?.(false)
      }
      if (request.current === controller) request.current = null
    }
  }
  useEffect(() => {
    const timer = window.setTimeout(() => void run(), contactId ? 0 : SEARCH_DEBOUNCE_MS)
    return () => { window.clearTimeout(timer); request.current?.abort() }
  }, [query, device, contactId])
  return <>
    {needsKey && <><p className="mt-2 text-xs leading-5 text-slate-600" id={keyHint}>Pide al contacto su clave de 4 dígitos o 6 letras y números. Clarín no la guarda. Nunca uses un código de verificación de tu cuenta.</p>
      <input type="password" aria-describedby={keyHint} ref={keyInput} maxLength={6} autoComplete="off" aria-label="Clave de contacto" placeholder="Clave de contacto" disabled={busy || !!result}
      onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); void run() } }}
      className="mt-2 min-h-11 w-full rounded-lg border border-slate-300 px-3 text-base text-slate-900" /></>}
    <div className="flex min-h-11 items-center gap-2 text-xs text-slate-600" aria-live="polite">
      {busy ? <><Loader2 className="h-4 w-4 animate-spin" />{result ? 'Confirmando la conversación…' : 'Consultando WhatsApp…'}</>
        : error ? <><span className="flex-1">{error}</span><button type="button" className={action} onClick={() => void run()}>{needsKey ? 'Validar' : 'Reintentar'}</button></>
        : result ? <button type="button" className={action + ' w-full flex-wrap !justify-between'} onClick={() => void run(result)}>
          <span className="min-w-0 break-all text-sm text-slate-900">{query}</span><span className="flex shrink-0 items-center gap-1"><MessageCircle className="h-4 w-4" />{contactId ? 'Vincular y abrir' : 'Abrir chat'}</span>
        </button> : <span className="truncate">{query}</span>}
    </div>
    {result && !busy && <p className="pb-1 text-xs text-slate-500">Al escribir, WhatsApp puede mostrar el número de tu línea.</p>}
  </>
}
