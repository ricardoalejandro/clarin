'use client'

import { useSyncExternalStore } from 'react'
import { ArrowUpRight } from 'lucide-react'
import type { Message } from '@/types/chat'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { visibleLinkPreview } from './linkPreviewState'
import ChatInlineImage from './ChatInlineImage'

export default function MessageLinkPreview({ message }: { message: Message }) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const preview = visibleLinkPreview(message)
  if (!preview || isAuthIdentityChanging(scope)) return null
  const details = <>
    {preview.label && <span className="mb-0.5 block text-xs font-semibold text-emerald-800">{preview.label}</span>}
    {preview.title && <span dir="auto" className="line-clamp-2 text-sm font-semibold leading-5 text-slate-800">{preview.title}</span>}
    {preview.description && <span dir="auto" className="mt-0.5 line-clamp-2 text-xs leading-4 text-slate-600">{preview.description}</span>}
    {preview.domain && <span className="mt-1 flex items-center gap-1 text-[11px] leading-4 text-slate-500">
      <span className="truncate">{preview.domain}</span>
      {preview.label && <ArrowUpRight className="h-3.5 w-3.5 shrink-0" aria-hidden />}
    </span>}
  </>
  return <div data-whatsapp-ignore="true" data-link-preview="true"
    className={`relative mb-2 flex max-w-full items-start gap-3 rounded-xl border border-slate-900/10 bg-white/55 p-2 text-left focus-within:ring-2 focus-within:ring-emerald-500 ${preview.href ? 'min-h-11 hover:bg-white/80' : ''} ${message.link_preview?.origin === 'source' ? 'w-fit' : 'w-[330px]'}`}>
    {preview.thumbnail && <ChatInlineImage key={`${scope}:${message.id}:${message.link_preview_version}:${preview.thumbnail}`}
      src={preview.thumbnail} variant="link_preview" messageId={message.id} providerId={message.message_id} revision={message.link_preview_version} />}
    {preview.href ? <a href={preview.href} target="_blank" rel="noopener noreferrer" title="Abrir enlace en una pestaña nueva"
      className="min-w-0 flex-1 [overflow-wrap:anywhere] after:absolute after:inset-0 focus-visible:outline-none">
      {details}
    </a> : <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">{details}</div>}
  </div>
}
