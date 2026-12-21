'use client'

import { useState } from 'react'
import { ImageOff, RefreshCw } from 'lucide-react'
import { useChatMedia } from './useChatMedia'
import { useMediaActivation } from './ChatMessageMedia'
import { LINK_PREVIEW_THUMBNAIL_SIZE } from './linkPreviewState'

interface Props {
  src: string
  variant: 'sticker' | 'link_preview'
  messageId?: string
  providerId?: string
  revision?: number
}

export default function ChatInlineImage({ src, variant, messageId, providerId, revision }: Props) {
  const sticker = variant === 'sticker'
  const [container, visible] = useMediaActivation(false, false)
  const [decodeFailed, setDecodeFailed] = useState(false)
  const media = useChatMedia(src, variant, visible && !decodeFailed, messageId, undefined, providerId, { revision })
  const size = sticker ? 160 : LINK_PREVIEW_THUMBNAIL_SIZE
  const name = sticker ? 'Sticker' : 'Miniatura'
  const unavailable = media.issue === 'unavailable' || !src
  const issue = unavailable || media.issue || decodeFailed
  return <div ref={container} className={sticker
    ? 'flex h-40 w-40 flex-col items-center justify-center gap-1 rounded-xl text-slate-600'
    : 'flex h-[72px] w-[72px] shrink-0 items-center justify-center overflow-hidden rounded-lg bg-slate-100 text-slate-500'}>
    {issue ? unavailable ? (
      <span role="status" className="flex flex-col items-center gap-2 rounded-xl bg-slate-100 p-3">
        <ImageOff className="h-5 w-5" aria-hidden />
        <span className={sticker ? 'text-xs font-medium' : 'sr-only'}>{name} no disponible</span>
      </span>
    ) : (
      <button type="button" className="relative z-10 inline-flex min-h-11 min-w-11 flex-col items-center justify-center gap-1 rounded-lg bg-white/95 p-2 text-xs font-medium text-emerald-800 hover:bg-emerald-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
        onClick={event => { event.stopPropagation(); setDecodeFailed(false); media.retry() }}
        aria-label={`Reintentar cargar ${name.toLowerCase()}`} title="No se pudo cargar. Reintentar">
        <RefreshCw className="h-4 w-4" aria-hidden />
        {sticker && 'Reintentar'}
      </button>
    ) : media.src && (
      <img src={media.src} width={size} height={size} alt={sticker ? name : ''} loading="lazy" decoding="async"
        onError={() => setDecodeFailed(true)} className={sticker ? 'h-40 w-40 object-contain' : 'h-full w-full object-cover'} />
    )}
  </div>
}
