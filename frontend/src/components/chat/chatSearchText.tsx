import { Fragment, cloneElement, isValidElement, type ReactNode } from 'react'

// Keep in sync with clarin_chat_key. Use normalized keys only for matching,
// never as the visible contact name, phone, or message fragment.
export function chatSearchKey(value: string) {
  return value.normalize('NFC').toLowerCase()
    .replace(/[áéíóúüñ]/g, letter => 'aeiouun'['áéíóúüñ'.indexOf(letter)])
    .replace(/[^\p{L}\p{Nd}]/gu, '')
}

export function chatSearchTerms(value: string) {
  const parts = value.trim().split(/\s+/).map(chatSearchKey).filter(Boolean)
  const phone = parts.filter(term => /^\d+$/.test(term)).join('')
  return [...parts.filter(term => !/^\d+$/.test(term)), ...(phone ? [phone] : [])]
}

export function SearchHighlight({ text, query, phrase = false }: { text: string; query?: string; phrase?: boolean }) {
  if (!query) return <>{text}</>
  const terms = phrase ? [chatSearchKey(query)] : chatSearchTerms(query)
  let key = ''
  const offsets: { start: number; end: number }[] = []
  // Index UTF-16 boundaries, including surrogate pairs and combining accents.
  for (const part of text.matchAll(/\P{M}\p{M}*/gu)) {
    const folded = chatSearchKey(part[0])
    if (!folded) continue
    const range = { start: part.index!, end: part.index! + part[0].length }
    for (let i = 0; i < folded.length; i++) offsets.push(range)
    key += folded
  }
  const matches: { start: number; end: number }[] = []
  for (const term of terms) {
    if (!term) continue
    let at = key.indexOf(term)
    while (at >= 0) {
      matches.push({ start: offsets[at].start, end: offsets[at + term.length - 1].end })
      at = key.indexOf(term, at + term.length)
    }
  }
  if (!matches.length) return <>{text}</>
  const merged: typeof matches = []
  for (const match of matches.sort((a, b) => a.start - b.start)) {
    const last = merged.at(-1)
    if (last && last.end >= match.start) last.end = Math.max(last.end, match.end)
    else merged.push(match)
  }
  return <>{merged.map(({ start, end }, index) => <Fragment key={start}>
    {text.slice(index ? merged[index - 1].end : 0, start)}
    <mark className="rounded-sm bg-amber-100 font-semibold text-slate-950">{text.slice(start, end)}</mark>
  </Fragment>)}{text.slice(merged[merged.length - 1].end)}</>
}

// Wrap only text nodes. Preserve WhatsApp formatting, URL destinations,
// mention markup, and event handlers without reinterpreting message HTML.
export function highlightFormattedText(node: ReactNode, query?: string): ReactNode {
  if (!query) return node
  if (typeof node === 'string') return <SearchHighlight text={node} query={query} phrase />
  if (Array.isArray(node)) return node.map((child, i) => <Fragment key={i}>{highlightFormattedText(child, query)}</Fragment>)
  if (isValidElement<{ children?: ReactNode }>(node) && node.props.children != null) {
    return cloneElement(node, {}, highlightFormattedText(node.props.children, query))
  }
  return node
}
