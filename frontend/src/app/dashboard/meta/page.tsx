'use client'

import { useContext } from 'react'
import { ChatInboxSession } from '@/components/chat/chatInboxSession'
import { MetaStudio } from '@/components/meta/MetaStudio'

export default function MetaPage() {
  const owner = useContext(ChatInboxSession)
  if (!owner) return null
  return <MetaStudio key={[owner.account_id, owner.id, owner.sessionScope].join('/')} account={owner.account_id} user={owner.id} />
}
