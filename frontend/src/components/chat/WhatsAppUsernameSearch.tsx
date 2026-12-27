'use client'

import { useEffect, useRef, useState } from 'react'
import { AtSign, Loader2, MessageCircle, Search } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { validateWhatsAppUsername } from '@/lib/whatsappUsername'

interface Line {
  id: string
  name: string
  provider?: string | null
  status: string
  deletion?: unknown
  runtime_capabilities?: { can_start_chat?: boolean; can_check_whatsapp?: boolean }
}

interface Props {
  query: string
  devices: Line[]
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
  return <section aria-label="Buscar usuario en WhatsApp" className="border-b border-slate-100 bg-white px-3 py-2">
    <div className="flex items-center gap-2 text-xs font-semibold text-slate-600"><AtSign className="h-4 w-4" />Usuarios de WhatsApp</div>
    {devices.length > 1 && <div className="mt-1 flex flex-wrap gap-1" role="group" aria-label="Línea para buscar">
      {devices.map(line => <button type="button" key={line.id} className={action + ' max-w-full border aria-pressed:border-emerald-600 aria-pressed:bg-emerald-50'} aria-pressed={chosen === line.id} onClick={() => choose(line.id)}><span className="truncate">{line.name}</span></button>)}
    </div>}
    {chosen ? <Lookup key={chosen} {...props} device={chosen} /> : <p className="mt-1 text-xs text-slate-500">Elige la línea para consultar este usuario.</p>}
  </section>
}

function Lookup({ query, device, contactId, onOpen }: Omit<Props, 'devices'> & { device: string }) {
  const [result, setResult] = useState<Result>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [needsKey, setNeedsKey] = useState(false)
  const keyInput = useRef<HTMLInputElement>(null)
  const request = useRef<AbortController | null>(null)
  const [scope] = useState(getAuthScope)
  async function run(match?: Result) {
    if (request.current || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return
    const controller = new AbortController()
    request.current = controller
    const current = () => !controller.signal.aborted && scope === getAuthScope()
    setBusy(true)
    setError('')
    try {
      const response = await fetch('/api/chats/username/' + (match ? 'open' : 'resolve'), {
        method: 'POST', headers: headers(), signal: controller.signal, cache: 'no-store',
        body: JSON.stringify({ username: query, device_id: device, contact_id: contactId, key: keyInput.current?.value.trim().toUpperCase(), ...match }),
      })
      const data = await response.json().catch(() => ({}))
      if (!current()) return
      if (!response.ok || !data.success) {
        setNeedsKey(data.code === 'username_key')
        throw new Error(response.status === 429 ? 'Demasiadas consultas. Intenta más tarde.' : data.error || 'No pudimos consultar WhatsApp.')
      }
      if (match && data.chat_id) {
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
      if (current()) setBusy(false)
      request.current = null
    }
  }
  useEffect(() => {
    const timer = window.setTimeout(() => void run(), 550)
    return () => { window.clearTimeout(timer); request.current?.abort() }
  }, [query, device, contactId])
  return <>
    {needsKey && <input type="password" ref={keyInput} maxLength={6} autoComplete="off" aria-label="Clave de contacto" placeholder="Clave de contacto" disabled={busy || !!result}
      onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); void run() } }}
      className="mt-2 min-h-11 w-full rounded-lg border border-slate-300 px-3 text-sm text-slate-900" />}
    <div className="flex min-h-11 items-center gap-2 text-xs text-slate-600" aria-live="polite">
      {busy ? <><Loader2 className="h-4 w-4 animate-spin" />{result ? 'Confirmando la conversación…' : 'Consultando WhatsApp…'}</>
        : error ? <><span className="flex-1">{error}</span><button type="button" className={action} onClick={() => void run()}>{needsKey ? 'Validar' : 'Reintentar'}</button></>
        : result ? <button type="button" className={action + ' w-full !justify-between'} onClick={() => void run(result)}>
          <span className="truncate text-sm text-slate-900">{query}</span><span className="flex shrink-0 items-center gap-1"><MessageCircle className="h-4 w-4" />{contactId ? 'Vincular y abrir' : 'Abrir chat'}</span>
        </button> : <span className="truncate">{query}</span>}
    </div>
    {result && !busy && <p className="pb-1 text-xs text-slate-500">Al escribir, WhatsApp puede mostrar el número de tu línea.</p>}
  </>
}

export function ContactUsernameLookup({ username, contactId }: { username: string; contactId: string }) {
  const [lines, setLines] = useState<Line[]>()
  const [failed, setFailed] = useState(false)
  const [loading, setLoading] = useState(false)
  const controller = useRef<AbortController | null>(null)
  useEffect(() => () => controller.current?.abort(), [])
  async function load() {
    const scope = getAuthScope()
    if (isAuthIdentityChanging(scope)) return
    const request = new AbortController()
    controller.current = request
    setLoading(true)
    try {
      const res = await fetch('/api/devices', { headers: headers(), signal: request.signal })
      const data = await res.json()
      if (!res.ok || !data.success) throw new Error()
      if (!request.signal.aborted && scope === getAuthScope()) setLines(data.devices || [])
    } catch { if (!request.signal.aborted) setFailed(true) }
    finally { if (!request.signal.aborted) setLoading(false) }
  }
  if (!lines) return <button type="button" className={action} disabled={loading} onClick={() => void load()}><Search className="h-4 w-4" />{failed ? 'Reintentar búsqueda' : 'Buscar en WhatsApp'}</button>
  return <WhatsAppUsernameSearch devices={lines} query={'@' + username.replace(/^@/, '')} contactId={contactId}
    onOpen={id => window.location.assign('/dashboard/chats?open=' + encodeURIComponent(id))} />
}
