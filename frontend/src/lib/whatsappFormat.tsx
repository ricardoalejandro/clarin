import React from 'react'
import { splitEmojiSegments } from '@/utils/appleEmoji'
import { findWebLinks } from '@/lib/webLinks'
import { WebLink } from '@/components/WebText'

/**
 * WhatsApp text formatting:
 * *bold*       → <strong>
 * _italic_     → <em>
 * ~strike~     → <del>
 * `mono`       → <code>
 * ```block```  → <pre><code>
 */

interface FormatToken {
  type: 'text' | 'bold' | 'italic' | 'strike' | 'mono' | 'code_block' | 'url'
  content: string
  href?: string
}

// URL regex that matches http(s) URLs and common domain patterns
const URL_REGEX = /https?:\/\/[^\s<>"{}|\\^`[\]]+|(?:www\.)[^\s<>"{}|\\^`[\]]+/gi

function tokenize(text: string): FormatToken[] {
  const tokens: FormatToken[] = []
  const links = new Map(findWebLinks(text).map(link => [link.start, link]))
  let i = 0

  while (i < text.length) {
    // Code block: ```...```
    if (text.startsWith('```', i)) {
      const end = text.indexOf('```', i + 3)
      if (end !== -1) {
        tokens.push({ type: 'code_block', content: text.slice(i + 3, end) })
        i = end + 3
        continue
      }
    }

    // Inline mono: `...`
    if (text[i] === '`') {
      const end = text.indexOf('`', i + 1)
      if (end !== -1 && end > i + 1) {
        tokens.push({ type: 'mono', content: text.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    // Bold: *...*
    const link = links.get(i)
    if (link) {
      tokens.push({ type: 'url', content: link.text, href: link.href })
      i = link.end
      continue
    }

    if (text[i] === '*') {
      const end = findClosing(text, i, '*')
      if (end !== -1) {
        tokens.push({ type: 'bold', content: text.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    // Italic: _..._
    if (text[i] === '_') {
      const end = findClosing(text, i, '_')
      if (end !== -1) {
        tokens.push({ type: 'italic', content: text.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    // Strikethrough: ~...~
    if (text[i] === '~') {
      const end = findClosing(text, i, '~')
      if (end !== -1) {
        tokens.push({ type: 'strike', content: text.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    // Regular text - collect until next potential format char
    let j = i + 1
    while (j < text.length && !'*_~`'.includes(text[j]) && !links.has(j)) {
      j++
    }
    tokens.push({ type: 'text', content: text.slice(i, j) })
    i = j
  }

  return tokens
}

function findClosing(text: string, start: number, char: string): number {
  // WhatsApp requires: no whitespace right after opening marker, no whitespace right before closing marker
  if (start + 1 >= text.length || /\s/.test(text[start + 1])) return -1
  const links = new Map(findWebLinks(text.slice(start + 1)).map(link => [start + 1 + link.start, link]))
  for (let i = start + 1; i < text.length; i++) {
    const link = links.get(i)
    if (link) {
      // Markers inside a URL are path/query characters. Only its final marker
      // can close the surrounding WhatsApp format.
      const end = start + 1 + link.end
      if (link.text.endsWith(char)) return end - 1
      i = end - 1
      continue
    }
    if (text[i] === char) {
      // Character before closing marker must not be whitespace
      if (i > start + 1 && !/\s/.test(text[i - 1])) {
        return i
      }
    }
    // Don't cross newlines for single-char formats
    if (text[i] === '\n' && char !== '`') {
      return -1
    }
  }
  return -1
}

/** Match preview metadata against precisely the links the message renderer exposes. */
export function formattedWebHrefs(text: string): string[] {
  return tokenize(text).flatMap(token => {
    if (token.type === 'url') return [token.href!]
    if (token.type === 'bold' || token.type === 'italic' || token.type === 'strike') return formattedWebHrefs(token.content)
    return []
  })
}

function renderInlineFormattedText(text: string): React.ReactNode[] {
  const tokens = tokenize(text)
  return tokens.map((token, i) => {
    switch (token.type) {
      case 'bold':
        return <strong key={i}>{renderInlineFormattedText(token.content)}</strong>
      case 'italic':
        return <em key={i}>{renderInlineFormattedText(token.content)}</em>
      case 'strike':
        return <del key={i}>{renderInlineFormattedText(token.content)}</del>
      case 'mono':
        return (
          <code key={i} className="bg-gray-200/60 px-1 py-0.5 rounded text-sm font-mono">
            {token.content}
          </code>
        )
      case 'code_block':
        return (
          <pre key={i} className="bg-gray-200/60 p-2 rounded text-sm font-mono overflow-x-auto my-1">
            <code>{token.content}</code>
          </pre>
        )
      case 'url': {
        return (
          <WebLink key={i} href={token.href!}>{token.content}</WebLink>
        )
      }
      default: {
        // Keep Unicode as the source of truth so emojis render without an external CDN.
        const segments = splitEmojiSegments(token.content)
        if (segments.length === 1 && segments[0].type === 'text') {
          return <React.Fragment key={i}>{token.content}</React.Fragment>
        }
        return (
          <React.Fragment key={i}>
            {segments.map((seg, j) =>
              seg.type === 'emoji' ? (
                <span key={j} role="img" aria-label={seg.value} className="inline-block align-text-bottom text-[1.2em] leading-none">{seg.value}</span>
              ) : (
                <React.Fragment key={j}>{seg.value}</React.Fragment>
              )
            )}
          </React.Fragment>
        )
      }
    }
  })
}

function renderFormattedLines(text: string, keyPrefix: string): React.ReactNode[] {
  const lines = text.split('\n')
  return lines.flatMap((line, index) => {
    const nodes: React.ReactNode[] = []
    const bullet = line.match(/^([-*]) (.*)$/)
    const numbered = line.match(/^(\d{1,2}\. )(.+)$/)
    const quote = line.match(/^(> )(.*)$/)
    if (bullet) {
      nodes.push(
        <span key={`${keyPrefix}-line-${index}`} data-whatsapp-prefix={`${bullet[1]} `} className="inline-flex w-full gap-2 pl-1">
          <span data-whatsapp-ignore="true" aria-hidden="true">•</span>
          <span className="min-w-0">{renderInlineFormattedText(bullet[2])}</span>
        </span>,
      )
    } else if (numbered) {
      nodes.push(
        <span key={`${keyPrefix}-line-${index}`} data-whatsapp-prefix={numbered[1]} className="inline-flex w-full gap-2 pl-1">
          <span data-whatsapp-ignore="true" aria-hidden="true">{numbered[1].trim()}</span>
          <span className="min-w-0">{renderInlineFormattedText(numbered[2])}</span>
        </span>,
      )
    } else if (quote) {
      nodes.push(
        <span key={`${keyPrefix}-line-${index}`} data-whatsapp-prefix={quote[1]} className="inline-block w-full border-l-2 border-slate-400 pl-2 text-slate-700">
          {renderInlineFormattedText(quote[2])}
        </span>,
      )
    } else {
      nodes.push(<React.Fragment key={`${keyPrefix}-line-${index}`}>{renderInlineFormattedText(line)}</React.Fragment>)
    }
    if (index < lines.length - 1) nodes.push(<br key={`${keyPrefix}-br-${index}`} />)
    return nodes
  })
}

export function renderFormattedText(text: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = []
  let cursor = 0
  let blockIndex = 0
  while (cursor < text.length) {
    const open = text.indexOf('```', cursor)
    if (open === -1) {
      nodes.push(...renderFormattedLines(text.slice(cursor), `plain-${blockIndex}`))
      break
    }
    if (open > cursor) nodes.push(...renderFormattedLines(text.slice(cursor, open), `plain-${blockIndex}`))
    const close = text.indexOf('```', open + 3)
    if (close === -1) {
      nodes.push(...renderFormattedLines(text.slice(open), `plain-${blockIndex}`))
      break
    }
    nodes.push(
      <pre key={`code-${blockIndex}`} className="my-1 overflow-x-auto rounded bg-gray-200/60 p-2 font-mono text-sm">
        <code>{text.slice(open + 3, close)}</code>
      </pre>,
    )
    cursor = close + 3
    blockIndex += 1
  }
  if (text.length === 0) return []
  return nodes
}

/**
 * Convert WhatsApp formatting to HTML string (for contenteditable preview)
 */
export function formatToHtml(text: string): string {
  // Escape HTML first
  let html = text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')

  // Code blocks first (to avoid processing inside them)
  html = html.replace(/```([\s\S]*?)```/g, (_m, p1) => {
    return `<pre class="bg-gray-200/60 p-2 rounded text-sm font-mono overflow-x-auto my-1 inline-block"><code>${p1}</code></pre>`
  })

  // Inline code
  html = html.replace(/`([^`\n]+?)`/g, (_m, p1) => {
    return `<code class="bg-gray-200/60 px-1 py-0.5 rounded text-sm font-mono">${p1}</code>`
  })

  // Bold
  html = html.replace(/\*([^\s*](?:[^*]*[^\s*])?)\*/g, '<strong>$1</strong>')

  // Italic
  html = html.replace(/_((?:[^_\s]|[^_\s][^_]*[^_\s]))_/g, '<em>$1</em>')

  // Strikethrough
  html = html.replace(/~([^\s~](?:[^~]*[^\s~])?)~/g, '<del>$1</del>')

  // URLs - detect and make clickable
  html = html.replace(/(https?:\/\/[^\s<>"{}|\\^`[\]]+|(?:www\.)[^\s<>"{}|\\^`[\]]+)/gi, (url) => {
    const href = url.startsWith('http') ? url : `https://${url}`
    return `<a href="${href}" target="_blank" rel="noopener noreferrer" class="text-blue-600 underline hover:text-blue-800 break-all">${url}</a>`
  })

  // Normalize CR/CRLF to LF before converting to <br>
  html = html.replace(/\r\n?/g, '\n')

  // Newlines
  html = html.replace(/\n/g, '<br>')

  return html
}

/**
 * Live preview formatting that keeps markers visible but dimmed.
 * Used in the contenteditable input so cursor position stays consistent.
 */
export function formatToHtmlPreview(text: string): string {
  if (!text) return ''

  let html = text
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')

  // Line formats keep their literal markers so text offsets and caret mapping
  // remain identical to the plain WhatsApp payload.
  html = html.replace(/(^|\n)([-*] )/g, '$1<span class="opacity-40">$2</span>')
  html = html.replace(/(^|\n)(\d{1,2}\. )/g, '$1<span class="opacity-40">$2</span>')
  html = html.replace(/(^|\n)(&gt; )/g, '$1<span class="opacity-40">$2</span>')

  // Code blocks: ```text```
  html = html.replace(/```([\s\S]*?)```/g,
    '<span class="opacity-40">```</span><code class="bg-gray-100 rounded px-1 font-mono text-sm">$1</code><span class="opacity-40">```</span>')

  // Inline code: `text`
  html = html.replace(/`([^`\n]+?)`/g,
    '<span class="opacity-40">`</span><code class="bg-gray-100 rounded font-mono text-sm">$1</code><span class="opacity-40">`</span>')

  // Bold: *text*
  html = html.replace(/\*([^\s*](?:[^*]*[^\s*])?)\*/g,
    '<span class="opacity-40">*</span><strong>$1</strong><span class="opacity-40">*</span>')

  // Italic: _text_
  html = html.replace(/_((?:[^_\s]|[^_\s][^_]*[^_\s]))_/g,
    '<span class="opacity-40">_</span><em>$1</em><span class="opacity-40">_</span>')

  // Strikethrough: ~text~
  html = html.replace(/~([^\s~](?:[^~]*[^\s~])?)~/g,
    '<span class="opacity-40">~</span><del>$1</del><span class="opacity-40">~</span>')

  // URLs - highlight in preview
  html = html.replace(/(https?:\/\/[^\s<>"{}|\\^`[\]]+|(?:www\.)[^\s<>"{}|\\^`[\]]+)/gi,
    '<span class="text-blue-600 underline">$1</span>')

  // Normalize CR/CRLF to LF before converting to <br>
  html = html.replace(/\r\n?/g, '\n')

  // Newlines
  html = html.replace(/\n/g, '<br>')

  return html
}

/**
 * Caret helpers for contenteditable divs.
 * Count offsets in terms of text characters (including BR as newline).
 */
export function getCaretOffset(el: HTMLElement): number {
  const sel = window.getSelection()
  if (!sel || !sel.rangeCount) return 0
  const range = sel.getRangeAt(0).cloneRange()
  range.collapse(true)
  const preRange = document.createRange()
  preRange.selectNodeContents(el)
  preRange.setEnd(range.startContainer, range.startOffset)
  const frag = preRange.cloneContents()
  frag.querySelectorAll('br').forEach(br => {
    br.parentNode?.replaceChild(document.createTextNode('\n'), br)
  })
  return (frag.textContent || '').length
}

export function setCaretOffset(el: HTMLElement, offset: number) {
  const sel = window.getSelection()
  if (!sel) return

  let remaining = offset
  const walker = document.createTreeWalker(el, NodeFilter.SHOW_ALL)
  while (walker.nextNode()) {
    const node = walker.currentNode
    if (node.nodeType === Node.TEXT_NODE) {
      const len = (node as Text).length
      if (remaining <= len) {
        const range = document.createRange()
        range.setStart(node, remaining)
        range.collapse(true)
        sel.removeAllRanges()
        sel.addRange(range)
        return
      }
      remaining -= len
    } else if (node.nodeName === 'BR') {
      if (remaining === 0) {
        const parent = node.parentNode!
        const index = Array.from(parent.childNodes).indexOf(node as ChildNode)
        const range = document.createRange()
        range.setStart(parent, index + 1)
        range.collapse(true)
        sel.removeAllRanges()
        sel.addRange(range)
        return
      }
      remaining -= 1
    }
  }

  // Offset past end, set caret to end
  const range = document.createRange()
  range.selectNodeContents(el)
  range.collapse(false)
  sel.removeAllRanges()
  sel.addRange(range)
}

/** Reconstruct WhatsApp-formatted text from DOM nodes (preserves *, _, ~, ` markers on copy) */
function domToWhatsApp(node: Node): string {
  if (node.nodeType === Node.TEXT_NODE) return node.textContent || ''
  if (node.nodeType !== Node.ELEMENT_NODE) return ''
  const el = node as HTMLElement
  if (el.dataset.whatsappIgnore === 'true') return ''
  const tag = el.tagName.toLowerCase()
  const inner = Array.from(el.childNodes).map(domToWhatsApp).join('')
  if (el.dataset.whatsappPrefix !== undefined) return `${el.dataset.whatsappPrefix}${inner}`
  switch (tag) {
    case 'strong': case 'b': return `*${inner}*`
    case 'em': case 'i': return `_${inner}_`
    case 'del': case 's': return `~${inner}~`
    case 'code': return el.parentElement?.tagName.toLowerCase() === 'pre' ? inner : `\`${inner}\``
    case 'pre': return `\`\`\`${inner}\`\`\``
    case 'img': return (el as HTMLImageElement).alt || ''
    case 'br': return '\n'
    default: return inner
  }
}

// A selection starting and ending inside the same strong/em element
// loses that ancestor in cloneContents. Restore it only for complete spans.
export function copyWhatsAppSelection(event: React.ClipboardEvent<HTMLElement>) {
  const selection = window.getSelection()
  if (!selection?.rangeCount || selection.isCollapsed) return
  const range = selection.getRangeAt(0)
  if (!event.currentTarget.contains(range.commonAncestorContainer)) return
  const fragment = range.cloneContents()
  let text = Array.from(fragment.childNodes).map(domToWhatsApp).join('')
  let el = range.commonAncestorContainer instanceof HTMLElement
    ? range.commonAncestorContainer : range.commonAncestorContainer.parentElement
  while (el && el !== event.currentTarget) {
    if (el.matches('strong,b,em,i,del,s,code,pre') && range.toString() === el.textContent) {
      text = domToWhatsApp(el)
    }
    el = el.parentElement
  }
  if (!text) return
  event.preventDefault()
  event.clipboardData.setData('text/plain', text)
}
