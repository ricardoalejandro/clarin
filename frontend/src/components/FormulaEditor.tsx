'use client'

import { useState, useRef, useEffect, useMemo, useCallback, useId } from 'react'
import { api } from '@/lib/api'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { tagPickerSearchPath } from './tags/tagPickerSearch'
import { useOperationalOverlayPortal, useOperationalOverlayRegistration, OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-window/OperationalOverlayContext'
import { createPortal } from 'react-dom'
import { AlertCircle, CheckCircle2 } from 'lucide-react'

// ─── Types ────────────────────────────────────────────────────────────────────

interface TagOption {
  name: string
  color: string
}

interface FormulaEditorProps {
  value: string
  onChange: (value: string) => void
  tags: TagOption[]
  placeholder?: string
  rows?: number
  eventCatalog?: boolean
  compact?: boolean
  onValidChange?: (isValid: boolean) => void
}

type TokenType = 'string' | 'operator' | 'lparen' | 'rparen' | 'error'

interface Token {
  type: TokenType
  value: string
  start: number
  end: number
  closed?: boolean
  isLike?: boolean
}

interface AnalyzedToken extends Token {
  tagStatus: 'exists' | 'not-found' | 'pattern-match' | 'pattern-none' | 'na'
  matchCount?: number
  matchedTag?: TagOption
}

// ─── Tokenizer ─────────────────────────────────────────────────────────────────

function tokenize(input: string): Token[] {
  const tokens: Token[] = []
  let i = 0
  const boundary = (pos: number) => pos >= input.length || /[\s()"']/.test(input[pos])

  while (i < input.length) {
    // Skip whitespace
    if (/\s/.test(input[i])) { i++; continue }

    // Parentheses
    if (input[i] === '(') {
      tokens.push({ type: 'lparen', value: '(', start: i, end: i + 1 })
      i++; continue
    }
    if (input[i] === ')') {
      tokens.push({ type: 'rparen', value: ')', start: i, end: i + 1 })
      i++; continue
    }

    // Quoted string
    if (input[i] === '"') {
      const start = i
      i++ // skip opening quote
      let val = ''
      while (i < input.length && input[i] !== '"') { val += input[i]; i++ }
      const closed = i < input.length && input[i] === '"'
      if (closed) i++ // skip closing quote
      tokens.push({ type: 'string', value: val, start, end: i, closed, isLike: val.includes('%') })
      continue
    }

    // Keywords: and, or, not, in
    const rest = input.slice(i).toLowerCase()
    if (rest.startsWith('and') && boundary(i + 3)) {
      tokens.push({ type: 'operator', value: 'and', start: i, end: i + 3 }); i += 3; continue
    }
    if (rest.startsWith('or') && boundary(i + 2)) {
      tokens.push({ type: 'operator', value: 'or', start: i, end: i + 2 }); i += 2; continue
    }
    if (rest.startsWith('not') && boundary(i + 3)) {
      tokens.push({ type: 'operator', value: 'not', start: i, end: i + 3 }); i += 3; continue
    }
    if (rest.startsWith('in') && boundary(i + 2)) {
      tokens.push({ type: 'operator', value: 'in', start: i, end: i + 2 }); i += 2; continue
    }

    // Unknown token → error
    const errStart = i
    while (i < input.length && !/[\s()"']/.test(input[i])) i++
    if (i === errStart) i++
    tokens.push({ type: 'error', value: input.slice(errStart, i), start: errStart, end: i })
  }
  return tokens
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

function getCursorContext(text: string, cursorPos: number) {
  let inQuotes = false
  let quoteStart = -1
  for (let i = 0; i < cursorPos; i++) {
    if (text[i] === '"') {
      if (!inQuotes) { inQuotes = true; quoteStart = i + 1 }
      else { inQuotes = false; quoteStart = -1 }
    }
  }
  if (inQuotes && quoteStart >= 0) {
    return { inQuotes: true, partial: text.slice(quoteStart, cursorPos), quoteStart }
  }
  return { inQuotes: false, partial: '', quoteStart: -1 }
}

function matchesPattern(tagName: string, pattern: string): boolean {
  const lp = pattern.toLowerCase()
  if (!lp.includes('%')) return tagName.toLowerCase() === lp
  const parts = lp.split('%')
  const regexStr = parts.map(p => p.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('.*')
  try { return new RegExp('^' + regexStr + '$', 'i').test(tagName) }
  catch { return false }
}

// ─── Component ────────────────────────────────────────────────────────────────

export default function FormulaEditor({ value, onChange, tags, placeholder, rows = 4, compact = false, eventCatalog = false, onValidChange }: FormulaEditorProps) {
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const wrapperRef = useRef<HTMLDivElement>(null)
  const suggestionsRef = useRef<HTMLDivElement>(null)
  const suggestionRefs = useRef<(HTMLButtonElement | null)[]>([])
  const listboxId = useId()
  const [cursorPos, setCursorPos] = useState(0)
  const [showSuggestions, setShowSuggestions] = useState(false)
  const [suggestionIndex, setSuggestionIndex] = useState(0)
  const [suggestionPosition, setSuggestionPosition] = useState<{
    left: number
    top: number
    width: number
    maxHeight: number
  } | null>(null)
  const pendingCursorRef = useRef<number | null>(null)

  // ─── Tokenization & Analysis ───────────────────────────────────────────────

  const tokens = useMemo(() => tokenize(value), [value])

  const analyzed: AnalyzedToken[] = useMemo(() => {
    return tokens.map(token => {
      if (token.type !== 'string' || !token.value) return { ...token, tagStatus: 'na' as const }
      if (eventCatalog || tags.length === 0) return { ...token, tagStatus: 'na' as const }

      const lv = token.value.toLowerCase()
      if (token.isLike) {
        const matches = tags.filter(t => matchesPattern(t.name, lv))
        return {
          ...token,
          tagStatus: matches.length > 0 ? 'pattern-match' as const : 'pattern-none' as const,
          matchCount: matches.length,
          matchedTag: matches[0],
        }
      }
      const match = tags.find(t => t.name.toLowerCase() === lv)
      return { ...token, tagStatus: match ? 'exists' as const : 'not-found' as const, matchedTag: match || undefined }
    })
  }, [tokens, tags, eventCatalog])

  // ─── Syntax Errors ─────────────────────────────────────────────────────────

  const syntaxErrors = useMemo(() => {
    const errs: string[] = []
    let depth = 0
    for (const t of tokens) {
      if (t.type === 'lparen') depth++
      if (t.type === 'rparen') depth--
      if (depth < 0) { errs.push('Paréntesis ")" sin apertura'); break }
    }
    if (depth > 0) errs.push(`Falta${depth > 1 ? 'n' : ''} ${depth} paréntesis de cierre`)
    for (const t of tokens) {
      if (t.type === 'string' && !t.closed) errs.push(`Falta cerrar comillas: "${t.value}`)
    }
    for (const t of tokens) {
      if (t.type === 'error') errs.push(`"${t.value}" no es válido — usa and, or, not, in o pon entre comillas`)
    }
    return errs
  }, [tokens])

  const unknownTags = analyzed.filter(t => t.tagStatus === 'not-found')
  const noMatchPatterns = analyzed.filter(t => t.tagStatus === 'pattern-none')
  const isSyntacticallyValid = syntaxErrors.length === 0
  const isFullyValid = isSyntacticallyValid && unknownTags.length === 0 && noMatchPatterns.length === 0

  // Report validity to parent (only syntax errors block save, not unknown tags)
  useEffect(() => {
    if (onValidChange) onValidChange(!value.trim() || isSyntacticallyValid)
  }, [value, isSyntacticallyValid, onValidChange])

  // ─── Autocomplete ──────────────────────────────────────────────────────────

  const cursorCtx = useMemo(() => getCursorContext(value, cursorPos), [value, cursorPos])

  const portal = useOperationalOverlayPortal()
  const [matches, setMatches] = useState<TagOption[]>([])
  const partial = cursorCtx.inQuotes ? cursorCtx.partial.trim() : ''
  useEffect(() => {
    if (!eventCatalog) return
    setMatches([])
    if (!partial) return
    const controller = new AbortController()
    const timer = window.setTimeout(async () => {
      const result = await api<{tags: TagOption[]}>(tagPickerSearchPath({catalogContext: 'event_rules'}, partial), {signal: controller.signal})
      if (!controller.signal.aborted && result.success && Array.isArray(result.data?.tags)) setMatches(result.data.tags)
    }, SEARCH_DEBOUNCE_MS)
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [eventCatalog, partial])
  const suggestions = useMemo(() => {
    if (!cursorCtx.inQuotes) return []
    const partial = cursorCtx.partial.toLowerCase()
    return (eventCatalog ? matches.filter(tag => !tag.name.includes('"')) : tags)
      .filter(t => !partial || t.name.toLowerCase().includes(partial))
      .slice(0, 10)
  }, [cursorCtx, tags, matches, eventCatalog])
  useOperationalOverlayRegistration(showSuggestions && suggestions.length > 0, listboxId)

  useEffect(() => {
    if (cursorCtx.inQuotes && suggestions.length > 0) {
      setShowSuggestions(true)
      setSuggestionIndex(0)
    } else {
      setShowSuggestions(false)
    }
  }, [cursorCtx.inQuotes, suggestions.length, cursorCtx.partial])

  useEffect(() => {
    if (!showSuggestions) {
      setSuggestionPosition(null)
      return
    }

    const updatePosition = () => {
      const anchor = wrapperRef.current
      if (!anchor) return
      const rect = anchor.getBoundingClientRect()
      const viewport = window.visualViewport
      const viewportLeft = viewport?.offsetLeft || 0
      const viewportTop = viewport?.offsetTop || 0
      const viewportWidth = viewport?.width || window.innerWidth
      const viewportHeight = viewport?.height || window.innerHeight
      const margin = 8
      const gap = 5
      const desiredHeight = 224
      const availableBelow = viewportTop + viewportHeight - rect.bottom - gap - margin
      const availableAbove = rect.top - viewportTop - gap - margin
      const placeBelow = availableBelow >= 150 || availableBelow >= availableAbove
      const maxHeight = Math.max(112, Math.min(desiredHeight, placeBelow ? availableBelow : availableAbove))
      const width = Math.min(Math.max(rect.width, 280), viewportWidth - margin * 2)
      const left = Math.min(
        Math.max(rect.left, viewportLeft + margin),
        viewportLeft + viewportWidth - width - margin,
      )
      const top = placeBelow
        ? rect.bottom + gap
        : Math.max(viewportTop + margin, rect.top - gap - maxHeight)
      setSuggestionPosition({ left, top, width, maxHeight })
    }

    updatePosition()
    window.addEventListener('resize', updatePosition)
    window.addEventListener('scroll', updatePosition, true)
    window.visualViewport?.addEventListener('resize', updatePosition)
    window.visualViewport?.addEventListener('scroll', updatePosition)
    return () => {
      window.removeEventListener('resize', updatePosition)
      window.removeEventListener('scroll', updatePosition, true)
      window.visualViewport?.removeEventListener('resize', updatePosition)
      window.visualViewport?.removeEventListener('scroll', updatePosition)
    }
  }, [showSuggestions, suggestions.length])

  useEffect(() => {
    if (!showSuggestions) return
    suggestionRefs.current[suggestionIndex]?.scrollIntoView({ block: 'nearest' })
  }, [showSuggestions, suggestionIndex])

  // Set cursor position after inserting tag
  useEffect(() => {
    if (pendingCursorRef.current !== null && textareaRef.current) {
      const pos = pendingCursorRef.current
      textareaRef.current.selectionStart = pos
      textareaRef.current.selectionEnd = pos
      textareaRef.current.focus()
      setCursorPos(pos)
      pendingCursorRef.current = null
    }
  }, [value])

  // ─── Event Handlers ────────────────────────────────────────────────────────

  const handleSelect = useCallback(() => {
    if (textareaRef.current) setCursorPos(textareaRef.current.selectionStart)
  }, [])

  const handleChange = useCallback((e: React.ChangeEvent<HTMLTextAreaElement>) => {
    onChange(e.target.value)
    setCursorPos(e.target.selectionStart)
  }, [onChange])

  const insertTag = useCallback((tag: TagOption) => {
    if (!cursorCtx.inQuotes) return
    const openQuotePos = cursorCtx.quoteStart - 1
    // Find extent: look for closing quote after cursor
    let closePos = value.indexOf('"', cursorPos)
    const hasClose = closePos !== -1
    if (hasClose) closePos += 1; else closePos = cursorPos

    const before = value.slice(0, openQuotePos)
    const after = value.slice(hasClose ? closePos : cursorPos)
    const tagLower = tag.name.toLowerCase()
    const newValue = before + '"' + tagLower + '"' + after
    pendingCursorRef.current = openQuotePos + 1 + tagLower.length + 1
    onChange(newValue)
    setShowSuggestions(false)
  }, [cursorCtx, cursorPos, value, onChange])

  const handleKeyDown = useCallback((e: React.KeyboardEvent) => {
    if (!showSuggestions || suggestions.length === 0) return
    if (e.key === 'ArrowDown') {
      e.preventDefault()
      setSuggestionIndex(i => Math.min(i + 1, suggestions.length - 1))
    } else if (e.key === 'ArrowUp') {
      e.preventDefault()
      setSuggestionIndex(i => Math.max(i - 1, 0))
    } else if (e.key === 'Tab' || e.key === 'Enter') {
      e.preventDefault()
      insertTag(suggestions[suggestionIndex])
    } else if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      e.nativeEvent.stopImmediatePropagation()
      setShowSuggestions(false)
    }
  }, [showSuggestions, suggestions, suggestionIndex, insertTag])

  // ─── Sizing ─────────────────────────────────────────────────────────────────

  const sz = compact ? 'text-xs' : 'text-sm'
  const szSmall = compact ? 'text-[9px]' : 'text-[10px]'
  const szTiny = compact ? 'text-[8px]' : 'text-[9px]'

  // ─── Border color logic ─────────────────────────────────────────────────────

  const borderClass = !value.trim()
    ? 'border-slate-300 focus:ring-emerald-500/20'
    : isFullyValid
      ? 'border-emerald-400 focus:ring-emerald-500/20 bg-emerald-50/30'
      : syntaxErrors.length > 0
        ? 'border-red-400 focus:ring-red-500/20 bg-red-50/30'
        : 'border-amber-400 focus:ring-amber-500/20 bg-amber-50/20'

  return (
    <div className="space-y-2">
      {/* Textarea with autocomplete */}
      <div className="relative" ref={wrapperRef}>
        <textarea
          aria-label={eventCatalog ? "Fórmula de incorporación" : undefined}
          ref={textareaRef}
          value={value}
          onChange={handleChange}
          onSelect={handleSelect}
          onClick={handleSelect}
          onKeyDown={handleKeyDown}
          aria-autocomplete="list"
          aria-expanded={showSuggestions && suggestions.length > 0}
          aria-controls={showSuggestions && suggestions.length > 0 ? listboxId : undefined}
          aria-activedescendant={showSuggestions && suggestions.length > 0 ? `${listboxId}-option-${suggestionIndex}` : undefined}
          rows={rows}
          spellCheck={false}
          className={`w-full px-3 py-2.5 border rounded-lg font-mono transition-colors text-slate-900 placeholder-slate-400 focus:ring-2 focus:outline-none ${sz} ${borderClass}`}
          placeholder={placeholder || '("04-mar" or "07-mar") and "iquitos" and not "elimi%"'}
        />

        {/* Validation icon */}
        {value.trim() && (
          <div className={`absolute ${compact ? 'top-2 right-2' : 'top-2.5 right-2.5'}`}>
            {isFullyValid ? (
              <CheckCircle2 className={`${compact ? 'w-3.5 h-3.5' : 'w-4 h-4'} text-emerald-500`} />
            ) : syntaxErrors.length > 0 ? (
              <AlertCircle className={`${compact ? 'w-3.5 h-3.5' : 'w-4 h-4'} text-red-500`} />
            ) : (
              <AlertCircle className={`${compact ? 'w-3.5 h-3.5' : 'w-4 h-4'} text-amber-500`} />
            )}
          </div>
        )}

      </div>

      {showSuggestions && suggestions.length > 0 && suggestionPosition && typeof document !== 'undefined' && createPortal(
        <div
          ref={suggestionsRef}
          id={listboxId}
          role="listbox"
          aria-label="Etiquetas disponibles"
          data-formula-suggestions="true"
          className="fixed z-[120] flex flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-2xl shadow-slate-900/15"
          style={{
            zIndex: portal ? OPERATIONAL_OVERLAY_LAYERS.picker : undefined,
            left: suggestionPosition.left,
            top: suggestionPosition.top,
            width: suggestionPosition.width,
            maxHeight: suggestionPosition.maxHeight,
          }}
          onPointerDown={(event) => {
            event.stopPropagation()
            event.nativeEvent.stopImmediatePropagation()
          }}
          onMouseDown={(event) => {
            event.stopPropagation()
            event.nativeEvent.stopImmediatePropagation()
          }}
        >
          <div className={`flex shrink-0 items-center justify-between border-b border-slate-100 bg-slate-50 px-2.5 py-1.5 ${szSmall} font-medium text-slate-500`}>
            <span>Etiquetas disponibles</span>
            <span className="hidden text-slate-400 sm:inline">↑↓ navegar · Tab insertar · Esc cerrar</span>
          </div>
          <div className="min-h-0 flex-1 overflow-y-auto">
            {suggestions.map((tag, idx) => (
              <button
                ref={element => { suggestionRefs.current[idx] = element }}
                id={`${listboxId}-option-${idx}`}
                key={tag.name}
                type="button"
                role="option"
                aria-selected={idx === suggestionIndex}
                onPointerDown={(event) => {
                  event.preventDefault()
                  event.stopPropagation()
                  event.nativeEvent.stopImmediatePropagation()
                  insertTag(tag)
                }}
                className={`flex min-h-10 w-full items-center gap-2 px-2.5 py-1.5 text-left ${sz} transition-colors ${
                  idx === suggestionIndex ? 'bg-emerald-50 text-emerald-800' : 'text-slate-700 hover:bg-slate-50'
                }`}
              >
                <div className="h-2.5 w-2.5 flex-shrink-0 rounded-full" style={{ backgroundColor: tag.color }} />
                <span className="min-w-0 flex-1 truncate">{tag.name}</span>
                <span className={`${szTiny} hidden max-w-[45%] truncate font-mono text-slate-400 sm:block`}>&quot;{tag.name.toLowerCase()}&quot;</span>
              </button>
            ))}
          </div>
        </div>,
        portal || document.body,
      )}

      {/* Token analysis strip */}
      {value.trim() && analyzed.length > 0 && (
        <div className="flex flex-wrap gap-1 items-center">
          {analyzed.map((token, i) => {
            if (token.type === 'lparen' || token.type === 'rparen') {
              return <span key={i} className={`${szSmall} text-slate-400 font-mono font-bold`}>{token.value}</span>
            }
            if (token.type === 'operator') {
              return (
                <span key={i} className={`${szTiny} font-bold uppercase px-1.5 py-0.5 rounded bg-violet-100 text-violet-700`}>
                  {token.value}
                </span>
              )
            }
            if (token.type === 'error') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded bg-red-100 text-red-700 flex items-center gap-0.5`}>
                  <AlertCircle className="w-2.5 h-2.5" />
                  {token.value}
                </span>
              )
            }
            // String tokens — color by tag existence
            if (token.tagStatus === 'exists') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded-full text-white flex items-center gap-0.5`}
                  style={{ backgroundColor: token.matchedTag?.color || '#10b981' }}>
                  <CheckCircle2 className="w-2.5 h-2.5" />
                  {token.value}
                </span>
              )
            }
            if (token.tagStatus === 'not-found') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded-full bg-red-100 text-red-700 flex items-center gap-0.5`}>
                  <AlertCircle className="w-2.5 h-2.5" />
                  {token.value}
                </span>
              )
            }
            if (token.tagStatus === 'pattern-match') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded-full bg-amber-100 text-amber-700 flex items-center gap-0.5`}>
                  {token.value}
                  <span className="ml-0.5 text-amber-500">({token.matchCount})</span>
                </span>
              )
            }
            if (token.tagStatus === 'pattern-none') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded-full bg-red-100 text-red-700 flex items-center gap-0.5`}>
                  <AlertCircle className="w-2.5 h-2.5" />
                  {token.value} (0)
                </span>
              )
            }
            // Fallback: na status (tags not loaded)
            if (token.type === 'string') {
              return (
                <span key={i} className={`${szTiny} font-medium px-1.5 py-0.5 rounded-full bg-slate-100 text-slate-600`}>
                  {token.value}
                </span>
              )
            }
            return null
          })}
        </div>
      )}

      {/* Error messages */}
      {syntaxErrors.length > 0 && (
        <div className="space-y-0.5">
          {syntaxErrors.map((err, i) => (
            <p key={i} className={`${szSmall} text-red-600 flex items-center gap-1`}>
              <AlertCircle className="w-3 h-3 flex-shrink-0" />
              {err}
            </p>
          ))}
        </div>
      )}

      {/* Tag existence warnings (only when no syntax errors) */}
      {syntaxErrors.length === 0 && unknownTags.length > 0 && (
        <div className="space-y-0.5">
          {unknownTags.map((t, i) => (
            <p key={i} className={`${szSmall} text-amber-600 flex items-center gap-1`}>
              <AlertCircle className="w-3 h-3 flex-shrink-0" />
              &quot;{t.value}&quot; — etiqueta no encontrada
            </p>
          ))}
        </div>
      )}

      {/* Pattern match warnings */}
      {syntaxErrors.length === 0 && noMatchPatterns.length > 0 && (
        <div className="space-y-0.5">
          {noMatchPatterns.map((t, i) => (
            <p key={i} className={`${szSmall} text-amber-600 flex items-center gap-1`}>
              <AlertCircle className="w-3 h-3 flex-shrink-0" />
              &quot;{t.value}&quot; — ninguna etiqueta coincide con este patrón
            </p>
          ))}
        </div>
      )}
    </div>
  )
}
