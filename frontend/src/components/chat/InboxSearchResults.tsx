'use client'

import { whatsappUsername } from '@/lib/whatsappUsername'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Loader2, MessageSquare, UserRound } from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { formatTime } from '@/utils/format'
import { chatSearchKey, SearchHighlight } from './chatSearchText'
import { matchesInboxAccount } from './chatInboxSession'
import type { ChatSearchContact } from './NewChatModal'

export interface InboxMessageHit {
  id: string
  chat_id: string
  device_id?: string
  device_name?: string
  name: string
  timestamp: string
  snippet: string
}

interface Props {
  account: { current?: string }
  query: string
  parameters: () => URLSearchParams
  showContacts: boolean
  contactIds: Set<string>
  removed: Set<string>
  onMessage: (hit: InboxMessageHit) => void
  onContact: (contact: ChatSearchContact) => void
  onDenied: (status: number, data: { code?: string; error?: string }) => void
}

type Section = 'messages' | 'contacts'
const sectionName = { messages: 'Mensajes', contacts: 'Contactos' }
const rowClass = 'flex w-full min-h-11 items-center gap-3 border-b border-slate-100 px-3 py-2 text-left hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-emerald-500'

// The parent keys this subtree by actor, settled query and the full filter
// snapshot. Pages and in-flight requests are private to that one search.
function SearchSection({ kind, ...props }: Props & { kind: Section }) {
  const [contacts, setContacts] = useState<ChatSearchContact[]>([])
  const [messages, setMessages] = useState<InboxMessageHit[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState(false)
  const [next, setNext] = useState('')
  const controller = useRef<AbortController | null>(null)
  const snapshot = useRef(props)
  const load = useCallback(async (cursor = '') => {
    controller.current?.abort()
    const request = new AbortController()
    controller.current = request
    const scope = getAuthScope()
    const current = () => !request.signal.aborted && scope === getAuthScope() && !isAuthIdentityChanging(scope)
    const { query, parameters, onDenied } = snapshot.current
    const params = kind === 'messages' ? parameters() : new URLSearchParams({ search: query })
    params.set('limit', kind === 'contacts' ? '5' : '20')
    if (cursor) params.set(kind === 'messages' ? 'cursor' : 'offset', cursor)
    setLoading(true)
    setError(false)
    const timeout = window.setTimeout(() => request.abort('timeout'), 10_000)
    try {
      const token = localStorage.getItem('token')
      const res = await fetch(`/api/chats/${kind}/search?${params}`, {
        signal: request.signal, credentials: 'include', headers: token ? { Authorization: `Bearer ${token}` } : {},
      })
      const data = await res.json().catch(() => ({}))
      if (!current()) return
      if (!res.ok || !data?.success || !Array.isArray(data[kind])) {
        onDenied(res.status, data)
        throw new Error()
      }
      if (!matchesInboxAccount(snapshot.current.account.current, data, ...data[kind])) throw new Error()
      if (kind === 'messages') {
        setMessages(rows => [...new Map([...rows, ...data.messages as InboxMessageHit[]].map(hit => [hit.id, hit])).values()])
        setNext(data.next_cursor || '')
      } else {
        setContacts(rows => [...new Map([...rows, ...data.contacts as ChatSearchContact[]].map(contact => [contact.id, contact])).values()])
        setNext(data.has_more ? String(Number(cursor) + data.contacts.length) : '')
      }
    } catch {
      if (current() || controller.current === request && request.signal.reason === 'timeout') setError(true)
    } finally {
      window.clearTimeout(timeout)
      if (controller.current === request) setLoading(false)
    }
  }, [kind])

  useEffect(() => {
    void load()
    return () => { controller.current?.abort(); controller.current = null }
  }, [load])

  const visibleContacts = contacts.filter(contact => (contact.phone || whatsappUsername(contact)) && !props.contactIds.has(contact.id))
  const visibleMessages = messages.filter(hit => !props.removed.has(hit.chat_id))
  if (!loading && !error && !next && !visibleContacts.length && kind === 'contacts') return null
  return <section aria-label={sectionName[kind]} className="border-t border-slate-200">
    <h3 className="flex items-center gap-2 bg-slate-50 px-3 py-2 text-xs font-semibold text-slate-600">
      {sectionName[kind]}{loading && <Loader2 aria-label="Buscando" className="h-3.5 w-3.5 animate-spin" />}
    </h3>
    {visibleContacts.map(contact => {
      const name = [contact.custom_name || contact.name || contact.push_name || contact.company, contact.last_name].filter(Boolean).join(' ')
      return <button type="button" className={rowClass} key={contact.id} onClick={() => props.onContact(contact)}>
        <UserRound aria-hidden className="ml-2 h-4 w-4 shrink-0 text-slate-500" />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-medium text-slate-800"><SearchHighlight text={name || 'Contacto'} query={props.query} /></span>
          <span className="block truncate text-xs text-slate-600"><SearchHighlight text={contact.phone || whatsappUsername(contact)} query={props.query} /></span>
        </span>
        <span className="text-xs font-medium text-emerald-700">Nuevo chat</span>
      </button>
    })}
    {visibleMessages.map(hit => <button type="button" className={rowClass} key={hit.id} onClick={() => props.onMessage(hit)}>
      <MessageSquare aria-hidden className="ml-2 h-4 w-4 shrink-0 text-emerald-600" />
      <span className="min-w-0 flex-1">
        <span className="flex items-baseline justify-between gap-2">
          <span className="truncate text-sm font-semibold text-slate-800">{hit.name}</span>
          <time dateTime={hit.timestamp} className="shrink-0 text-[11px] text-slate-500">{formatTime(hit.timestamp)}</time>
        </span>
        <span className="line-clamp-3 break-words text-xs leading-5 text-slate-700"><SearchHighlight text={hit.snippet} query={props.query} phrase /></span>
        <span className="block truncate text-[11px] text-slate-500">{hit.device_name || (hit.device_id ? 'WhatsApp' : 'Historial sin línea')}</span>
      </span>
    </button>)}
    {!loading && !error && !visibleMessages.length && kind === 'messages' && <p className="p-3 text-xs text-slate-600">Sin mensajes coincidentes.</p>}
    {error && <p role="alert" className="px-3 pt-2 text-xs text-rose-700">No se pudieron cargar los resultados.</p>}
    {!loading && (next || error) && <button type="button" onClick={() => void load(next)} className="min-h-11 w-full px-3 text-left text-xs font-semibold text-emerald-700 hover:bg-emerald-50">
      {error ? 'Reintentar' : `Ver más ${sectionName[kind].toLowerCase()}`}
    </button>}
  </section>
}

export default function InboxSearchResults(props: Props) {
  return <>
    {props.showContacts && <SearchSection {...props} kind="contacts" />}
    {Array.from(chatSearchKey(props.query)).length >= 3
      ? <SearchSection {...props} kind="messages" />
      : <p className="border-t border-slate-100 p-3 text-xs text-slate-600">Usa al menos tres letras o números para buscar en los mensajes.</p>}
  </>
}
