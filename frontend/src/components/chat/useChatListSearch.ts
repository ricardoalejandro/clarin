import { useEffect, useRef, useState } from 'react'
import type { Chat } from '@/types/chat'
import { formatPhone } from '@/utils/chat'
import { isGroupChat } from '@/utils/chatGroups'

import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { chatSearchKey, chatSearchTerms } from './chatSearchText'

export function remoteChatQuery(value: string) {
  const query = value.trim()
  return Array.from(query).length >= 2 ? query : ''
}

export function matchLoadedChats(rows: Chat[], query: string) {
  if (!query.trim()) return rows
  const terms = chatSearchTerms(query)
  if (!terms.length) return []
  return rows.filter(chat => {
    const names = [chat.group?.subject, chat.name, chat.contact_name, chat.contact_custom_name]
    if (query.trimStart().startsWith('@')) names.push(chat.whatsapp_username, chat.observed_whatsapp_username)
    if (!isGroupChat(chat)) names.push(formatPhone(chat.jid, chat.contact_phone))
    const keys = names.map(name => chatSearchKey(name || ''))
    return terms.every(term => keys.some(key => key.includes(term)))
  })
}

export function useChatListSearch(cancelSearch: () => void) {
  const [term, setTerm] = useState('')
  const [preview, setPreview] = useState('')
  const [remote, setRemote] = useState({ query: '', revision: 0 })
  const input = useRef('')
  const remoteTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const cancelTimers = () => {
    if (remoteTimer.current !== null) clearTimeout(remoteTimer.current)
    remoteTimer.current = null
  }
  useEffect(() => cancelTimers, [])

  const commit = (query: string) => {
    cancelTimers()
    setPreview(query)
    const next = remoteChatQuery(query)
    // A → AB → A must restart the cancelled request even if the query key is unchanged.
    setRemote(current => !next && !current.query ? current : { query: next, revision: current.revision + 1 })
  }
  const change = (value: string) => {
    setTerm(value)
    const query = value.trim()
    if (query === input.current) return
    input.current = query
    cancelTimers()
    // Keep an initial unfiltered load alive. Clearing before the first search
    // must never strand the inbox without either a snapshot or a request.
    if (remote.query) cancelSearch()
    if (!query) { commit(''); return }
    remoteTimer.current = setTimeout(() => commit(query), SEARCH_DEBOUNCE_MS)
  }
  const submit = () => {
    if (remoteTimer.current !== null) commit(input.current)
  }
  const pending = term.trim() !== preview || remoteChatQuery(preview) !== remote.query
  return { term, preview, remote, input, change, submit, pending }
}
