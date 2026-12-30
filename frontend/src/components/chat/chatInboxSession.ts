import { createContext } from 'react'

export const ChatMediaActive = createContext(true)

// The dashboard already obtained the authenticated owner from /me. Never
// infer an account from the first chat returned or from a socket message.
export const ChatInboxSession = createContext<{
  id: string
  account_id: string
  scope?: string
  sessionScope?: string
  canManageAIAgents?: boolean
} | null>(null)

export function matchesInboxAccount(account: string | undefined, ...records: unknown[]) {
  return records.every(record => {
    if (!record || typeof record !== 'object' || !('account_id' in record)) return true
    const id = record.account_id
    return id == null || id === '' || id === account
  })
}

export function matchesInboxEvent(account: string | undefined, event: unknown) {
  const envelope = event as { data?: { message?: unknown; canonical_chat?: unknown }; message?: unknown } | null
  return matchesInboxAccount(account, envelope, envelope?.message, envelope?.data, envelope?.data?.message, envelope?.data?.canonical_chat)
}
