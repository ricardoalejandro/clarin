'use client'

import { useEffect, useId, useState } from 'react'
import { ArrowDownToLine, Bookmark, ChevronLeft, ChevronRight, CircleAlert, Ellipsis, Globe2, Heart, ImageIcon, MessageCircle, Send, Share2, ThumbsUp } from 'lucide-react'
import { apiBlob } from '@/lib/api'
import { NetworkIcon, Spinner } from './Controls'
import { cleanPost, formatLabels, mediaId, platformLabels, publicURL, video, type Owner, type Page, type Post } from './model'
import { previewWarning, type MediaSize } from './mediaAdvice'
import { studioHeaders } from './useStudio'

function Artwork() {
  const id = useId()
  return <svg viewBox="0 0 480 246" className="absolute inset-0 h-full w-full" preserveAspectRatio="xMidYMid slice" fill="none" aria-hidden>
    <defs>
      <linearGradient id={id + 'sky'} x1=".1" y1="0" x2=".85" y2="1"><stop stopColor="#f1f3ff"/><stop offset="1" stopColor="#c9e9f2"/></linearGradient>
      <linearGradient id={id + 'front'} x1="0" y1=".2" x2=".9" y2=".9"><stop stopColor="#91d3c5"/><stop offset="1" stopColor="#499f9c"/></linearGradient>
      <linearGradient id={id + 'sun'} x1=".45" y1=".1" x2=".55" y2=".9"><stop stopColor="#fff1c8"/><stop offset="1" stopColor="#ffe3a7"/></linearGradient>
    </defs>
    <path fill={'url(#' + id + 'sky)'} d="M0 0h480v246H0z"/>
    <circle cx="354" cy="84" r="38" fill={'url(#' + id + 'sun)'} />
    <path d="M0 148C80 179 95 119 191 117s174 89 296-8v149H0Z" fill="#b3cadf"/>
    <path d="M0 181c94-1 113-54 197-37 92 19 95 75 283-21v145H0Z" fill="#9abacc"/>
    <path d="M0 155c120-33 121 44 254 44 88 0 139-63 226-47v97H0Z" fill={'url(#' + id + 'front)'}/>
    <path d="M0 205c104-54 227 73 480-15v56H0Z" fill="#387e87" opacity=".42"/>
    <g stroke="white" strokeWidth="1.7" opacity=".88">
      <path d="M65 66c8-2 12 1 16 6 5-6 10-8 15-8m11-18c6-2 9 1 13 5 3-4 7-7 12-7"/>
      <circle cx="354" cy="84" r="45" opacity=".45"/>
    </g>
  </svg>
}

function MediaPreview({ url, owner, alt, onSize }: { url: string; owner: Owner; alt: string; onSize: (size: MediaSize) => void }) {
  const asset = mediaId(url)
  const [src, setSrc] = useState('')
  const [failed, setFailed] = useState(false)
  const { account, user } = owner
  useEffect(() => {
    if (!asset) return
    const ctl = new AbortController()
    let objectURL: string | undefined
    void apiBlob('/api/meta/assets/' + asset, { signal: ctl.signal, headers: studioHeaders({ account, user }), authMode: 'passive' }).then(res => {
      if (ctl.signal.aborted) return
      if (!res.success || !res.blob) { setFailed(true); return }
      objectURL = URL.createObjectURL(res.blob)
      setSrc(objectURL)
    }).catch(() => { if (!ctl.signal.aborted) setFailed(true) })
    return () => { ctl.abort(); if (objectURL) URL.revokeObjectURL(objectURL) }
  }, [account, user, asset])
  const remote = !asset && publicURL(url)
  // No fetch while typing or opening a draft with a third-party URL.
  if (failed || !src) return <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-slate-100 px-4 text-center text-[13px] text-slate-600">
    {failed ? <><CircleAlert size={22} />No se pudo cargar la vista previa.</> : asset ? <Spinner /> :
      remote ? <>
        <button type="button" className="flex min-h-11 items-center gap-2 rounded-xl border border-slate-200 bg-white px-4 font-medium text-slate-700 hover:border-slate-300" onClick={() => setSrc(url)}>
          <ArrowDownToLine size={16} aria-hidden />Cargar vista previa</button>
        <span className="max-w-full truncate text-xs">{new URL(url).hostname}</span>
      </> : <><ImageIcon size={22} aria-hidden />Revisa el enlace del archivo.</>}
  </div>
  return video(url) ? <video className="h-full w-full object-contain" preload="metadata" playsInline controls src={src} onError={() => setFailed(true)}
      onLoadedMetadata={({ currentTarget: file }) => onSize({ width: file.videoWidth, height: file.videoHeight, duration: file.duration })} />
    : <img alt={alt || 'Vista previa del archivo'} referrerPolicy="no-referrer" className="h-full w-full object-contain" src={src} onError={() => setFailed(true)}
        onLoad={({ currentTarget: image }) => onSize({ width: image.naturalWidth, height: image.naturalHeight })} />
}

export function PostPreview({ post, page, owner, review = false }: { post: Post; page?: Page; owner: Owner; review?: boolean }) {
  const p = cleanPost(post)
  const [index, setIndex] = useState(0)
  const i = Math.min(index, Math.max(0, p.media.length - 1))
  const ig = p.platform === 'instagram'
  const name = ig ? page?.instagram_username || 'Tu cuenta' : page?.name || 'Tu página'
  const vertical = ['reel', 'story'].includes(p.format)
  const media = p.media[i]
  const [loaded, setLoaded] = useState<{ url: string; size: MediaSize }>()
  const size = media && loaded?.url === media ? loaded.size : undefined
  const warning = previewWarning(p, size)
  const sample = !p.text && !media && !p.link && !review
  const text = p.text && <p className={'whitespace-pre-wrap px-4 text-sm leading-[1.45] text-slate-800 [overflow-wrap:anywhere] ' + (ig ? 'pb-4' : 'pb-3')}>
    {ig && <strong className="mr-1">{name}</strong>}{p.text}</p>
  const step = 'absolute top-1/2 flex size-10 -translate-y-1/2 items-center justify-center rounded-full bg-white/95 text-slate-800 shadow-sm hover:bg-white'
  return <div className="mx-auto w-full max-w-[390px]">
    <div className="overflow-hidden rounded-2xl border border-slate-200/90 bg-white shadow-[0_14px_38px_-23px_rgba(15,23,42,.32)]">
      <div className="flex items-center gap-2.5 px-4 py-3">
        <NetworkIcon platform={p.platform} />
        <div className="min-w-0 flex-1">
          <p className="truncate text-sm font-semibold text-slate-900">{name}</p>
          <div className="flex items-center gap-1.5 text-[11px] text-slate-500">{formatLabels[p.format]} · {platformLabels[p.platform]} {!ig && <Globe2 size={11} aria-hidden />}</div>
        </div>
        <Ellipsis size={18} className="text-slate-400" aria-hidden />
      </div>
      {!ig && text}
      {(sample || media || p.format !== 'text' && p.format !== 'link') && <div className={'relative flex w-full items-center justify-center overflow-hidden bg-slate-50 ' +
        (vertical ? 'aspect-[4/5] max-h-[440px]' : media ? 'aspect-square' : 'aspect-[1.9]')}>
        {media ? <MediaPreview key={media} owner={owner} url={media} alt={p.alt_text} onSize={size => setLoaded({ url: media, size })} /> :
          <>
            <Artwork />
            <span className="relative rounded-full bg-white/95 px-3.5 py-2 text-[12px] font-medium text-slate-700 shadow-sm">{p.format === 'text' || p.format === 'link' ? 'Tu publicación aparecerá aquí' : 'Añade tu contenido'}</span>
          </>}
        {p.media.length > 1 && <>
          <span className="absolute right-3 top-3 rounded-full bg-slate-900/65 px-2 py-1 text-[11px] text-white">{i + 1} / {p.media.length}</span>
          {i > 0 && <button type="button" aria-label="Archivo anterior" onClick={() => setIndex(i - 1)} className={step + ' left-2'}><ChevronLeft size={18} /></button>}
          {i < p.media.length - 1 && <button type="button" aria-label="Archivo siguiente" onClick={() => setIndex(i + 1)} className={step + ' right-2'}><ChevronRight size={18} /></button>}
        </>}
      </div>}
      {p.link && publicURL(p.link) && <div className="border-y border-slate-100 bg-slate-50 px-4 py-3 text-xs text-slate-500">
        <p className="truncate font-medium text-slate-700">{new URL(p.link).hostname}</p><p className="truncate">{p.link}</p>
      </div>}
      {ig ? <>
        <div className="flex gap-3 p-3.5 text-slate-700" aria-hidden><Heart size={19}/><MessageCircle size={19}/><Send size={19}/><Bookmark size={19} className="ml-auto" /></div>{text}
      </> : <div className="mx-3.5 flex justify-around gap-2 border-t border-slate-100 py-3 text-xs text-slate-500" aria-hidden>
        {[[ThumbsUp,'Me gusta'],[MessageCircle,'Comentar'],[Share2,'Compartir']].map(([Glyph,label],i) => {
          const Icon = Glyph as typeof ThumbsUp
          return <span key={i} className="flex items-center gap-1.5"><Icon size={15}/><span className="hidden [@container(min-width:350px)]:inline">{String(label)}</span></span>
        })}
      </div>}
    </div>
    {warning && size && <div role="status" className="mt-3 flex items-start gap-2 rounded-xl border border-amber-100 bg-amber-50/70 px-3 py-2.5 text-[13px] leading-5 text-amber-950">
      <CircleAlert size={16} className="mt-0.5 shrink-0 text-amber-700" aria-hidden />
      <span><strong className="font-medium">{size.width} × {size.height} px</strong> · {warning}</span>
    </div>}
  </div>
}
