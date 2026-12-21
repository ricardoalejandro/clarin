'use client'

import { useState, useRef, useEffect, useCallback, useId, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { Smile } from 'lucide-react'
import dynamic from 'next/dynamic'
import { chatViewerOwnsEscape } from './chatExperience'
import { OPERATIONAL_OVERLAY_LAYERS, useOperationalOverlayRegistration, useOperationalOverlayTarget } from '@/components/operational-window/OperationalOverlayContext'

const Picker = dynamic(() => import('./LocalizedEmojiPicker'), {
  ssr: false,
  loading: () => (
    <div className="flex h-full w-full items-center justify-center rounded-xl border border-gray-200 bg-white shadow-xl">
      <div className="animate-pulse text-gray-400 text-sm">Cargando emojis...</div>
    </div>
  ),
})

interface EmojiPickerProps {
  onEmojiSelect: (emoji: string) => void
  children?: ReactNode
  label?: string
  buttonClassName?: string
  isOpen?: boolean
  onToggle?: () => void
  portalTarget?: HTMLElement | null
}

interface EmojiPickerContentProps {
  onEmojiSelect: (emoji: string) => void
  width: number | string
  height: number | string
  searchPlaceholder?: string
  autoFocusSearch?: boolean
  preferNative?: boolean
}

export function EmojiPickerContent({
  onEmojiSelect,
  width,
  height,
  searchPlaceholder = 'Buscar emoji...',
  autoFocusSearch = true,
  preferNative,
}: EmojiPickerContentProps) {
  return (
    <Picker
      onEmojiClick={(emojiData: { emoji: string }) => onEmojiSelect(emojiData.emoji)}
      searchPlaceHolder={searchPlaceholder}
      autoFocusSearch={autoFocusSearch}
      preferNative={preferNative}
      width={width}
      height={height}
      previewConfig={{ showPreview: false }}
      lazyLoadEmojis
    />
  )
}

export default function EmojiPicker({ onEmojiSelect, buttonClassName, isOpen: controlledOpen, onToggle, portalTarget, children, label = 'emojis' }: EmojiPickerProps) {
  const [internalOpen, setInternalOpen] = useState(false)
  const overlayId = useId()
  const containerRef = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const popupRef = useRef<HTMLDivElement>(null)
  const wasOpenRef = useRef(false)
  const [position, setPosition] = useState({ top: 8, left: 8, width: 350, height: 400 })

  const isOpen = controlledOpen !== undefined ? controlledOpen : internalOpen
  const resolvedPortalTarget = useOperationalOverlayTarget(portalTarget)
  useOperationalOverlayRegistration(isOpen, `chat-emoji-picker:${overlayId}`)
  const toggle = useCallback(() => {
    if (onToggle) onToggle()
    else setInternalOpen(value => !value)
  }, [onToggle])
  const close = useCallback(() => {
    if (onToggle) onToggle()
    else setInternalOpen(false)
  }, [onToggle])

  const updatePosition = useCallback(() => {
    const visualViewport = window.visualViewport
    const viewportLeft = visualViewport?.offsetLeft || 0
    const viewportTop = visualViewport?.offsetTop || 0
    const viewportWidth = visualViewport?.width || window.innerWidth
    const viewportHeight = visualViewport?.height || window.innerHeight
    const margin = 8
    const width = Math.min(350, Math.max(1, viewportWidth - margin * 2))
    const height = Math.min(400, Math.max(1, viewportHeight - margin * 2))
    const rect = triggerRef.current?.getBoundingClientRect()

    let left = rect && rect.width > 0 ? rect.left : viewportLeft + margin
    let top = rect && rect.height > 0 ? rect.top - height - margin : viewportTop + viewportHeight - height - margin
    if (rect && rect.height > 0 && top < viewportTop + margin) top = rect.bottom + margin
    left = Math.max(viewportLeft + margin, Math.min(left, viewportLeft + viewportWidth - width - margin))
    top = Math.max(viewportTop + margin, Math.min(top, viewportTop + viewportHeight - height - margin))
    setPosition({ top, left, width, height })
  }, [])

  useEffect(() => {
    const handleClickOutside = (event: MouseEvent) => {
      if (containerRef.current && !containerRef.current.contains(event.target as Node) && !popupRef.current?.contains(event.target as Node)) {
        if (isOpen) {
          // Keep focus on what the user clicked (e.g. the composer or search).
          wasOpenRef.current = false
          close()
        }
      }
    }
    const handleKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || !isOpen || e.isComposing || e.defaultPrevented || chatViewerOwnsEscape()) return
      e.preventDefault()
      e.stopPropagation()
      close()
    }
    document.addEventListener('mousedown', handleClickOutside)
    document.addEventListener('keydown', handleKey, true)
    return () => {
      document.removeEventListener('mousedown', handleClickOutside)
      document.removeEventListener('keydown', handleKey, true)
    }
  }, [close, isOpen])

  useEffect(() => {
    if (!isOpen) {
      if (wasOpenRef.current) {
        wasOpenRef.current = false
        requestAnimationFrame(() => triggerRef.current?.focus())
      }
      return
    }
    wasOpenRef.current = true
    updatePosition()
    popupRef.current?.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')?.focus({ preventScroll: true })
    const visualViewport = window.visualViewport
    window.addEventListener('resize', updatePosition)
    window.addEventListener('scroll', updatePosition, true)
    visualViewport?.addEventListener('resize', updatePosition)
    visualViewport?.addEventListener('scroll', updatePosition)
    return () => {
      window.removeEventListener('resize', updatePosition)
      window.removeEventListener('scroll', updatePosition, true)
      visualViewport?.removeEventListener('resize', updatePosition)
      visualViewport?.removeEventListener('scroll', updatePosition)
    }
  }, [isOpen, updatePosition])

  return (
    <div ref={containerRef} className="relative">
      <button
        ref={triggerRef}
        type="button"
        onClick={toggle}
        className={buttonClassName || "p-2 hover:bg-gray-100 rounded-lg transition-colors"}
        title={label.charAt(0).toUpperCase() + label.slice(1)}
        aria-label={`Abrir selector de ${label}`}
        aria-haspopup="dialog"
        aria-expanded={isOpen}
      >
        <Smile className="w-5 h-5 text-gray-700" />
      </button>

      {isOpen && typeof document !== 'undefined' && createPortal(
        <div data-chat-overlay="emoji-picker" ref={popupRef} role="dialog" aria-label={`Selector de ${label}`} className="pointer-events-auto fixed overflow-hidden rounded-xl shadow-2xl" style={{ top: position.top, left: position.left, width: position.width, height: position.height, zIndex: OPERATIONAL_OVERLAY_LAYERS.picker }}>
          {children ?? <EmojiPickerContent
            onEmojiSelect={onEmojiSelect}
            width={position.width}
            height={position.height}
          />}
        </div>,
        resolvedPortalTarget || document.body,
      )}
    </div>
  )
}
