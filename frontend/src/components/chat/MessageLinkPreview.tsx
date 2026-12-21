'use client'

import { useSyncExternalStore } from 'react'
import type { Message } from '@/types/chat'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { visibleLinkPreview } from './linkPreviewState'
import ChatInlineImage from './ChatInlineImage'

export default function MessageLinkPreview({ message }: { message: Message }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const preview = visibleLinkPreview(message)
  if (!preview || isAuthIdentityChanging(scope)) return null
  return <div data-whatsapp-ignore="true" data-link-preview="true"
    className="relative mb-2 flex w-[330px] max-w-full items-start gap-3 rounded-xl border border-slate-900/10 bg-white/55 p-2 text-left hover:bg-white/80 focus-within:ring-2 focus-within:ring-emerald-500">
    {preview.thumbnail && <ChatInlineImage key={`${scope}:${message.id}:${message.link_preview_version}:${preview.thumbnail}`}
      src={preview.thumbnail} variant="link_preview" messageId={message.id} providerId={message.message_id} revision={message.link_preview_version} />}
    <a href={preview.href} target="_blank" rel="noopener noreferrer" title="Abrir enlace en una pestaña nueva"
      className="min-w-0 flex-1 [overflow-wrap:anywhere] after:absolute after:inset-0 focus-visible:outline-none">
      {preview.title && <span className="line-clamp-2 text-sm font-semibold leading-5 text-slate-800">{preview.title}</span>}
      {preview.description && <span className="mt-0.5 line-clamp-2 text-xs leading-4 text-slate-600">{preview.description}</span>}
      <span className="mt-1 block truncate text-[11px] leading-4 text-slate-500">{preview.domain}</span>
    </a>
  </div>
}
