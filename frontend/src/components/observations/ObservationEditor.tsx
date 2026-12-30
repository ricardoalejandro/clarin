'use client'

import { forwardRef, useId, useImperativeHandle, useRef, useState, type ComponentPropsWithoutRef } from 'react'
import { Bold, Italic, List, ListOrdered, Quote, Strikethrough, Type } from 'lucide-react'
import { applyWhatsAppFormat, insertTextAtSelection, type TextSelection, type WhatsAppFormatCommand } from '@/lib/whatsappEditor'
import { ObservationText } from './ObservationText'

type Props = Omit<ComponentPropsWithoutRef<'textarea'>, 'onChange' | 'value'> & {
  value: string
  formatted: boolean
  onTextChange: (value: string) => void
  onFormatChange: (formatted: boolean) => void
}

const tools = [
  ['bold', 'Negrita', Bold], ['italic', 'Cursiva', Italic], ['strike', 'Tachado', Strikethrough],
  ['bullet_list', 'Viñetas', List], ['numbered_list', 'Lista numerada', ListOrdered], ['quote', 'Cita', Quote],
] as const

function formatSelection(value: string, selection: TextSelection, command: WhatsAppFormatCommand) {
  const { start, end } = selection
  if (command === 'bullet_list' || command === 'numbered_list' || command === 'quote') {
    const emptyLine = start === end && (!start || value[start - 1] === '\n') && (!value[start] || value[start] === '\n')
    if (emptyLine) {
      return insertTextAtSelection(value, selection, { bullet_list: '- ', numbered_list: '1. ', quote: '> ' }[command])
    }
  } else {
    // Inline marks are parsed independently on each line.
    const selected = value.slice(start, end)
    if (selected.includes('\n')) {
      const text = selected.split('\n').map(line => line.trim()
        ? applyWhatsAppFormat(line, { start: 0, end: line.length }, command).value
        : line).join('\n')
      return { value: value.slice(0, start) + text + value.slice(end), selection: { start, end: start + text.length } }
    }
  }
  return applyWhatsAppFormat(value, selection, command)
}

export const ObservationEditor = forwardRef<HTMLTextAreaElement, Props>(function ObservationEditor(
  { value, formatted, onTextChange, onFormatChange, onKeyDown, disabled, maxLength, ...props }, ref,
) {
  const id = useId()
  const area = useRef<HTMLTextAreaElement>(null)
  const [overflow, setOverflow] = useState(false)
  useImperativeHandle(ref, () => area.current!, [])

  function apply(command: WhatsAppFormatCommand) {
    const input = area.current
    if (!input || disabled || !formatted) return
    const edit = formatSelection(value, { start: input.selectionStart, end: input.selectionEnd }, command)
    if (maxLength && edit.value.length > maxLength) { setOverflow(true); return }
    setOverflow(false)
    onTextChange(edit.value)
    requestAnimationFrame(() => {
      if (!input.isConnected || input.value !== edit.value) return
      input.focus({ preventScroll: true })
      input.setSelectionRange(edit.selection.start, edit.selection.end)
    })
  }

  return <div className="min-w-0 flex-1">
    <div className="mb-1 flex flex-wrap items-center gap-1">
      <button type="button" disabled={disabled} aria-pressed={formatted} aria-controls={formatted ? id : undefined}
        className="inline-flex min-h-8 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-slate-600 hover:bg-slate-100 aria-pressed:bg-emerald-50 aria-pressed:text-emerald-800 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-50 [@media(pointer:coarse)]:min-h-11"
        onMouseDown={event => event.preventDefault()} onClick={() => { setOverflow(false); onFormatChange(!formatted); area.current?.focus({ preventScroll: true }) }}>
        <Type size={14} aria-hidden />Formato
      </button>
      {formatted && <div id={id} role="group" aria-label="Formato de observación" className="flex flex-wrap items-center">
        {tools.map(([command, label, Icon]) => <button key={command} type="button" title={label} aria-label={label} disabled={disabled}
          className="inline-flex h-8 w-8 items-center justify-center rounded-lg text-slate-700 hover:bg-emerald-50 hover:text-emerald-800 focus-visible:ring-2 focus-visible:ring-emerald-600 disabled:opacity-50 [@media(pointer:coarse)]:h-11 [@media(pointer:coarse)]:w-11"
          onMouseDown={event => event.preventDefault()} onClick={() => apply(command)}><Icon size={15} aria-hidden /></button>)}
      </div>}
    </div>
    <textarea {...props} className={`block w-full ${props.className ?? ''}`} ref={area} value={value} disabled={disabled} maxLength={maxLength}
      onChange={event => { setOverflow(false); onTextChange(event.target.value) }}
      onKeyDown={event => {
        if (formatted && !event.nativeEvent.isComposing && !event.altKey && (event.metaKey || event.ctrlKey)) {
          const key = event.key.toLowerCase()
          if (key === 'b' || key === 'i') { event.preventDefault(); apply(key === 'b' ? 'bold' : 'italic'); return }
        }
        onKeyDown?.(event)
      }} />
    {overflow && <p role="alert" className="text-xs text-amber-800">El formato supera los {maxLength} caracteres.</p>}
    {formatted && value.trim() && <div className="mt-1 max-h-36 overflow-y-auto rounded-lg bg-emerald-50/50 px-3 py-2 text-sm leading-5 text-slate-800">
      <div className="mb-1 text-[11px] font-medium text-emerald-800">Vista previa</div>
      <div className="whitespace-pre-wrap [overflow-wrap:anywhere]"><ObservationText formatted text={value} /></div>
    </div>}
  </div>
})
