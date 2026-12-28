'use client'

import { useEffect, useRef, useState } from 'react'
import { Check, Copy } from 'lucide-react'

export const shortReference = (id: string, length = 8) => id.replaceAll('-', '').slice(0, length)

// Only sorted neighbors can share the longest prefix. Compute once per visible set.
export function contactPrefixLengths(ids: string[]) {
  const entries = Array.from(new Set(ids), id => ({ id, hex: shortReference(id, 32).toLowerCase() }))
    .sort((a, b) => a.hex < b.hex ? -1 : a.hex > b.hex ? 1 : 0)
  const lengths = new Map<string, number>()
  let previous = 8
  entries.forEach(({ id, hex }, i) => {
    const next = entries[i + 1]?.hex
    let length = 8
    if (next && next.slice(0, 8) === hex.slice(0, 8)) {
      while (length < hex.length && hex[length] === next[length]) length++
      length++
    }
    lengths.set(id, Math.max(previous, length))
    previous = length
  })
  return lengths
}

export function contactPrefixLength(id: string, ids: string[]) {
  return contactPrefixLengths([...ids, id]).get(id) ?? 8
}

type Props = { id: string; label?: string; prefixLength?: number; compact?: boolean; full?: boolean }

export function ContactReference({ id, label, prefixLength, compact, full }: Props) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'blocked'>('idle')
  const fallback = useRef<HTMLInputElement>(null)
  const reference = shortReference(id, prefixLength)
  const subject = label || 'la ficha ' + reference
  const action = 'Copiar ID de ' + subject + (label ? ' · ' + reference : '')

  useEffect(() => {
    if (status === 'blocked') {
      fallback.current?.select()
    } else if (status === 'copied') {
      const timer = window.setTimeout(() => setStatus('idle'), 2500)
      return () => window.clearTimeout(timer)
    }
  }, [status])

  async function copy() {
    try {
      await navigator.clipboard.writeText(id)
      setStatus('copied')
    } catch {
      setStatus('blocked')
      fallback.current?.select()
    }
  }

  return <span className="inline-flex min-w-0 max-w-full flex-wrap items-center gap-x-1.5 text-xs font-medium text-slate-600"
    onClick={e => e.stopPropagation()} onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') e.stopPropagation() }}>
    <span className="select-text font-mono [overflow-wrap:anywhere]" title={id}>ID {full ? id : reference}</span>
    <button type="button" className="inline-flex min-h-8 min-w-8 items-center justify-center gap-1 rounded-lg px-1.5 text-emerald-800 hover:bg-emerald-100 focus-visible:outline-2 focus-visible:outline-emerald-600 [@media(pointer:coarse)]:min-h-11 [@media(pointer:coarse)]:min-w-11"
      aria-label={action} title={action} onClick={copy}>
      {status === 'copied' ? <Check aria-hidden className="h-4 w-4" /> : <Copy aria-hidden className="h-3.5 w-3.5" />}
      {!compact && (status === 'copied' ? 'Copiado' : 'Copiar ID')}
    </button>
    <span aria-live="polite" aria-atomic="true" role={status === 'idle' ? undefined : 'status'} className={status === 'blocked' ? 'basis-full font-normal text-amber-900' : 'sr-only'}>
      {status === 'copied' && 'ID de ' + subject + ' copiado'}
      {status === 'blocked' && 'Copia bloqueada. Selecciona el ID y usa Ctrl+C o la opción Copiar.'}
    </span>
    {status === 'blocked' && <input readOnly ref={fallback} value={id} onFocus={e => e.currentTarget.select()}
      aria-label={'ID completo de ' + subject} className="min-h-9 min-w-0 basis-full rounded-lg border border-slate-300 bg-white px-2 font-mono text-slate-900" />}
  </span>
}
