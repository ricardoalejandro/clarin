'use client'

import { useEffect, useId, useRef, useState } from 'react'
import { Bot, Check, ChevronDown, Loader2, Sparkles, UserRound } from 'lucide-react'
import { canResumeConversation, type Conversation } from '@/components/bots/agentConversations'
import { useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import ConversationMenu from './ConversationMenu'
import styles from './ChatAgentMode.module.css'

export type ChatAgentAction = 'takeover' | 'resume' | 'suggest'
type Props = {
  version: string
  state: Conversation['state']
  name: string
  detail: string
  suggestions?: boolean
  compact?: boolean
  busy: boolean
  onOpen?: () => void
  onChange: (action: ChatAgentAction) => void
}

export function ChatAgentMode({ version, state, name, detail, suggestions, compact, busy, onOpen, onChange }: Props) {
  const anchor = useRef<HTMLButtonElement>(null)
  const previousEditor = useRef<HTMLElement | null>(null)
  // Invalidate options when the server state changes, without replacing
  // the button a keyboard user returns to after making a choice.
  const [openedVersion, setOpenedVersion] = useState<string | null>(null)
  const open = openedVersion === version
  const id = useId()
  const automatic = state === 'automatic'
  const temporary = state === 'human' || state === 'handoff'
  const locked = !automatic && !canResumeConversation(state)
  const suggesting = automatic && !!suggestions
  const label = suggesting ? 'Sugerencia' : automatic ? 'Agente IA' : 'Mi respuesta'
  const Icon = busy ? Loader2 : suggesting ? Sparkles : automatic ? Bot : UserRound
  useOperationalOverlayRegistration(open, 'agent-mode-' + id)

  useEffect(() => {
    if (!open) return
    // A parent chat can also handle Escape at the document level.
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.isComposing) return
      event.preventDefault()
      event.stopPropagation()
      setOpenedVersion(null)
      anchor.current?.focus({ preventScroll: true })
    }
    window.addEventListener('keydown', escape, true)
    return () => window.removeEventListener('keydown', escape, true)
  }, [open])

  function show() {
    if (busy) return
    onOpen?.()
    setOpenedVersion(version)
  }

  function select(action: ChatAgentAction) {
    if (busy || locked) return
    setOpenedVersion(null)
    const editor = previousEditor.current
    previousEditor.current = null
    const target = editor?.isConnected && !editor.closest('[inert], [hidden]') ? editor : anchor.current
    target?.focus({ preventScroll: true })
    if (action === 'resume' ? (!automatic || suggesting) : action === 'suggest' ? !suggesting : state !== 'paused') onChange(action)
  }

  const options = [
    {
      action: 'takeover', label: 'Mi respuesta', icon: UserRound, checked: !automatic,
      description: locked ? detail : temporary ? 'Mantener la pausa hasta que actives el agente.' :
        automatic ? 'Pausar el agente en este chat hasta que lo actives.' : 'El agente seguirá en pausa hasta que lo actives.',
    },
    {
      action: 'resume', label: 'Agente IA', icon: Bot, checked: automatic && !suggesting,
      description: locked ? 'La atención automática no está disponible.' :
        'Responderá a los próximos mensajes de este chat por WhatsApp.',
    },
    {
      action: 'suggest', label: 'Sugerencia', icon: Sparkles, checked: suggesting,
      description: locked ? 'Las sugerencias no están disponibles.' :
        'Revisa o edita cada respuesta antes de enviarla. Los seguimientos aceptados siguen activos.',
    },
  ] as const

  return <>
    <button ref={anchor} type="button" className={styles.trigger} data-compact={compact || undefined}
      data-automatic={automatic || undefined} data-suggesting={suggesting || undefined} aria-label={'Modo de respuesta: ' + label}
      title={label + (detail ? ' · ' + detail : '')} aria-haspopup="menu" aria-expanded={open}
      aria-disabled={busy || undefined} aria-busy={busy || undefined}
      onPointerDown={() => {
        const editor = document.activeElement
        previousEditor.current = editor instanceof HTMLElement && !open &&
          editor.matches('textarea, [role="textbox"], [contenteditable="true"]') &&
          !!anchor.current?.closest('[data-chat-composer]')?.contains(editor) ? editor : null
      }}
      onKeyDown={event => {
        previousEditor.current = null
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); show() }
      }}
      onClick={() => open ? setOpenedVersion(null) : show()}>
      <Icon className={busy ? 'motion-safe:animate-spin' : ''} size={compact ? 19 : 17} aria-hidden />
      {!compact && label}
      {!busy && <ChevronDown size={compact ? 12 : 16} aria-hidden />}
    </button>
    {open && <ConversationMenu anchor={anchor} label="Modo de respuesta" onClose={() => setOpenedVersion(null)}>
      <div className="truncate px-3 py-2 text-xs font-medium text-slate-500" title={name}>
        {name || 'Agente de WhatsApp'}
      </div>
      {options.map(option => <button key={option.action} type="button" role="menuitemradio"
        aria-label={option.label} aria-describedby={id + option.action}
        aria-checked={option.checked} aria-disabled={locked || (option.checked && !temporary) || undefined}
        className={styles.option} onClick={() => select(option.action)}>
        <option.icon size={17} aria-hidden />
        <span className="min-w-0 flex-1">
          <span className="flex items-center justify-between gap-2 font-medium">
            {option.label}
            {option.checked && <Check className="text-emerald-700" size={16} aria-hidden />}
          </span>
          <span id={id + option.action} className="mt-0.5 block text-xs leading-4 text-slate-600">{option.description}</span>
        </span>
      </button>)}
    </ConversationMenu>}
  </>
}
