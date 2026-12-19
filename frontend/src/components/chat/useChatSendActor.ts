import { useContext, useEffect, useRef, useState } from 'react'
import { getAuthScope, isAuthIdentityChanging } from '@/lib/authScope'
import { getOnlineSessionTiming } from '@/lib/api'
import { ChatInboxSession } from './chatInboxSession'

export type ChatSendActor = {
  scope: string
  accountId: string
  userId: string
  sessionScope?: string
}

export function sendActorIsCurrent(actor: ChatSendActor) {
  if (actor.scope !== getAuthScope() || isAuthIdentityChanging(actor.scope)) return false
  const session = getOnlineSessionTiming()?.session
  return !session || (session.account_id === actor.accountId && (!actor.sessionScope || session.scope === actor.sessionScope))
}

/** The chat snapshot identifies a destination. Only /me may identify the sender. */
export function useChatSendActor(scope: string) {
  const owner = useContext(ChatInboxSession)
  const [standaloneActor, setActor] = useState<ChatSendActor | null>(null)
  const [refresh, setRefresh] = useState(0)
  const requesting = useRef(false)
  useEffect(() => {
    if (owner || isAuthIdentityChanging(scope)) return
    const controller = new AbortController()
    requesting.current = true
    const session = getOnlineSessionTiming()?.session
    const load = async () => {
      const response = await fetch('/api/me', {
        cache: 'no-store', signal: controller.signal,
        headers: { Authorization: `Bearer ${localStorage.getItem('token')}` },
      })
      if (!response.ok || controller.signal.aborted) return
      const data = await response.json()
      const user = data?.user
      if (!user?.id || !user.account_id || controller.signal.aborted || (data.session?.account_id && data.session.account_id !== user.account_id)) return
      const actor = { scope, userId: user.id, accountId: user.account_id, sessionScope: data.session?.scope || session?.scope }
      if (sendActorIsCurrent(actor)) setActor(actor)
    }
    void load().catch(() => { /* Keep the draft. A later send can revalidate the session. */ })
      .finally(() => { if (!controller.signal.aborted) requesting.current = false })
    return () => { requesting.current = false; controller.abort() }
  }, [scope, refresh, owner])
  // Never upgrade a previous dashboard owner to the current tab generation.
  const actor = owner ? owner.scope === scope && owner.id && owner.account_id ? {
    scope, userId: owner.id, accountId: owner.account_id,
    sessionScope: owner.sessionScope || getOnlineSessionTiming()?.session.scope,
  } : null : standaloneActor
  return { actor, revalidate: () => { if (!requesting.current) setRefresh(value => value + 1) } }
}
