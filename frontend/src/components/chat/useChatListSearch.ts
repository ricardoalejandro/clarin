import { useEffect, useRef, useState } from 'react'
import type { Chat } from '@/types/chat'
import { formatPhone, getChatDisplayName } from '@/utils/chat'
import { isGroupChat } from '@/utils/chatGroups'

// The inbox can preview names already loaded while the server searches the
// entire inbox. Other searches (including message history) keep their own delay.
const LOCAL_DELAY = 300
const REMOTE_DELAY = 450
const REMOTE_INTERVAL = 750

export function remoteChatQuery(value: string) {
  const query = value.trim()
  return Array.from(query).length >= 2 ? query : ''
}

export function matchLoadedChats(rows: Chat[], query: string) {
  const needle = query.trim().toLowerCase()
  if (!needle) return rows
  return rows.filter(chat => {
    if ([getChatDisplayName(chat), chat.name, chat.contact_name, chat.contact_custom_name]
      .some(name => name?.toLowerCase().includes(needle))) return true
    // A group JID and an unresolved LID must never become phone suggestions.
    return !isGroupChat(chat) && formatPhone(chat.jid, chat.contact_phone).includes(needle)
  })
}

export function useChatListSearch(cancelSearch: () => void) {
  const [term, setTerm] = useState('')
  const [preview, setPreview] = useState('')
  const [remote, setRemote] = useState({ query: '', revision: 0 })
  const lastRequest = useRef(-Infinity)
  const input = useRef('')
  const localTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const remoteTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const cancelTimers = () => {
    if (localTimer.current !== null) clearTimeout(localTimer.current)
    if (remoteTimer.current !== null) clearTimeout(remoteTimer.current)
    localTimer.current = remoteTimer.current = null
  }
  useEffect(() => cancelTimers, [])

  const commit = (query: string) => {
    cancelTimers()
    setPreview(query)
    const next = remoteChatQuery(query)
    if (next) lastRequest.current = Date.now()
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
    if (!remoteChatQuery(query)) {
      localTimer.current = setTimeout(() => commit(query), LOCAL_DELAY)
      return
    }
    localTimer.current = setTimeout(() => setPreview(query), LOCAL_DELAY)
    const wait = Math.max(REMOTE_DELAY, lastRequest.current + REMOTE_INTERVAL - Date.now())
    remoteTimer.current = setTimeout(() => commit(query), wait)
  }
  const submit = () => {
    if (localTimer.current !== null || remoteTimer.current !== null) commit(input.current)
  }
  const pending = term.trim() !== preview || remoteChatQuery(preview) !== remote.query
  return { term, preview, remote, input, change, submit, pending }
}
