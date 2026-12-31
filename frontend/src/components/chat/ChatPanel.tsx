'use client'

import { contactChange } from '@/components/contact-review/contactReview'
import { whatsappUsername } from '@/lib/whatsappUsername'
import { useContext, useState, useEffect, useLayoutEffect, useRef, useCallback, useMemo, useSyncExternalStore } from 'react'
import { createPortal } from 'react-dom'
import {
  Send, Paperclip, Pin, PinOff, MoreVertical, Search, Phone, Video,
  ArrowLeft, Smile, Image as ImageIcon, FileText, X,
  Mic, Trash2, Reply, Check, CheckCheck, Download,
  CornerUpRight, Play, Pause, AlertCircle, User, RefreshCw,
  ChevronDown, PanelRight, Camera, Copy, Info, Keyboard, Zap, Plus,
} from 'lucide-react'
import { differenceInCalendarDays, format, startOfTomorrow } from 'date-fns'
import { es } from 'date-fns/locale'
import { Chat, ChatState, Device, Message, ChatMention } from '@/types/chat'
import { clearTyping, updateTyping, useChatTyping } from './chatTyping'
import { clearChatMedia } from './useChatMedia'
import { subscribeWebSocket } from '@/lib/api'
import { bindingRevision, chatDeletionIssue, continuityChatIds, parseChatContinuityEvent, verifiedChatContinuity } from './chatContinuity'
import { messageBelongsToChat } from './chatEventScope'
import { chatSenderPhone, validatePinnedChatSender, type ChatSenderSession } from './chatSenderSession'
import { mergeMessageForwarding, forwardActionIssue } from './messageForwarding'
import { hasSameMessageIdentity, mergeCanonicalMessage, mergeCanonicalMessageProjection, mergeMessageLinkPreview, orderChatMessages, reconcileOptimisticMessage } from './messageState'
import { updateEditedMessageProjection, updateLinkPreviewProjection, updateRevokedMessageProjection, type LinkPreviewUpdate } from './linkPreviewState'
import { ConversationWindow, type ConversationWindowHandle } from './ConversationWindow'
import { cacheConversation, canLoadHistoryPage, compactHistory, HISTORY_PAGE_SIZE, mergeRecentHistory, type CachedChatMessages } from './conversationHistory'
import { chatReadError } from './chatReadError'
import { historyChanged, useHistoryRecovery } from './useHistoryRecovery'
import { ChatSendQueue, sameSendTarget, type SendTarget } from './chatSendQueue'
import { useChatSendActor, sendActorIsCurrent } from './useChatSendActor'
import { applyDeviceDeletionResult, isDeviceDeleting } from '@/components/settings/deviceLifecycle'
import type { DeviceDeletionResult } from '@/types/chat'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { getChatDisplayName, getReplyAuthor } from '@/utils/chat'
import WhatsAppTextInput, { WhatsAppTextInputHandle } from '../WhatsAppTextInput'
import ImageViewer from './ImageViewer'
import { useChatHistoryLayer } from './useChatHistoryLayer'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import ChatDocumentViewer from './ChatDocumentViewer'
import MessageBubble from './MessageBubble'
import VoiceRecorder from './VoiceRecorder'
import { pauseVoiceNote } from './VoiceNotePlayer'
import { groupChatMessages } from './messageGrouping'
import { chatViewerOwnsEscape, latestReadBoundary, observedIncomingBoundary, mergeChatSnapshot, isConversationAtLatest, followConversationLatest, sendOnEnter, captureConversationAnchor, restoreConversationAnchor, representsMessage, type ConversationAnchor } from './chatExperience'
import ConversationSearchBar from './ConversationSearchBar'
import { mergeSearchWindow, rememberSearchPage, SEARCH_PAGE_SIZE, type ConversationSearchPage } from './conversationSearch'
import EmojiPicker from './EmojiPicker'
import ContactPanel, { type ContactPanelHandle } from './ContactPanel'
import ConversationMenu from './ConversationMenu'
import type { SenderShortcut } from './ChatSender'
import GroupDetailsPanel, { type GroupDetailsPanelHandle } from './GroupDetailsPanel'
import GroupMentionInput from './GroupMentionInput'
import ChatAvatar from './ChatAvatar'
import { AgentChatNotice } from './AgentChatNotice'
import { isGroupChat, groupWriteRestriction, groupReactionsUnavailable } from '@/utils/chatGroups'
import { hydrateMentions, serializeMentions, type MentionRange } from '@/utils/chatMentions'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { ChatInboxSession, matchesInboxAccount } from './chatInboxSession'
import { usePersonalChatPins } from './usePersonalChatPins'
import { applyChatPin } from '@/utils/chatPins'
import ForwardMessageModal from './ForwardMessageModal'
import ShareStatusDialog, { statusDraftCurrent, type StatusDraft } from './ShareStatusDialog'
import MessageInfoDialog from './MessageInfoDialog'
import { QuickReactionButtons } from './MessageReactions'
import QuickReplySequenceEditor from './QuickReplySequenceEditor'
import { freezeQuickReplySequence } from '@/utils/quickReplySend'
import QuickReplyPicker from './QuickReplyPicker'
import MobileComposerAccessory, { MobileComposerAccessoryTab } from './MobileComposerAccessory'
import { useChatMobileChrome } from './ChatMobileChromeContext'
import ContactSelector, { SelectedPerson } from '../ContactSelector'
import { AttachmentPreview } from './AttachmentPreview'
import { PhotoPreparation, appendAttachments, changeSelected, releaseAttachment, type AttachmentDraft, type Attachment, type PreparedPhoto } from './chatAttachmentsDraft'
import {
  applyReactionMutation,
  applyReactionToPendingBaseline,
  enqueueReactionIntent,
  hasOwnReaction,
  markReactionRealtimeConfirmation,
  mergeCanonicalReactionSnapshot,
  normalizeAuthoritativeMessageReactions,
  reactionsForMessage,
  reconcilePendingReactionBaseline,
  settleReactionIntent,
  shouldApplyReactionEvent,
  updateMessageReactionProjection,
  type PendingReactionOperation,
  type ReactionIntentQueue,
  type ReactionMutation,
} from '@/utils/chatReactions'
import { getMessageReactionAvailability } from '@/utils/chatCapabilities'
import { transferredFiles, type ChatMediaType } from '@/utils/chatAttachments'
import { chatMediaIdentity } from '@/utils/chatMediaUrl'
import { isChatDocumentCurrent, type ChatDocumentDescriptor } from '@/utils/chatDocuments'
import type { PendingQuickReplyAttachment, QuickReply, QuickReplyComposerDraft, QuickReplyPage, QuickReplyRealtimePayload } from '@/types/quick-reply'
import {
  buildQuickReplyComposerSelection,
  getQuickReplyItems,
  getQuickReplyAttachments,
  createQuickReplyComposerDraft,
  extractQuickReplyCommand,
  markQuickReplyAttachmentFailed,
  markQuickReplyAttachmentSent,
  mergeQuickReplyPages,
  QUICK_REPLY_PAGE_SIZE,
  reconcileQuickReplyRealtime,
  removeQuickReplyComposerAttachment,
  replaceQuickReplyCommand,
} from '@/utils/quickReplies'
import { useContainerWidth } from '../responsive/useContainerWidth'
import { OPERATIONAL_OVERLAY_LAYERS, useOperationalOverlayPortal, useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import styles from './ChatPanel.module.css'

export function chatDayLabel(day: Date, today: Date): string {
  const distance = differenceInCalendarDays(today, day)
  if (distance === 0) return 'Hoy'
  if (distance === 1) return 'Ayer'
  if (distance > 1 && distance < 7) {
    const name = format(day, 'EEEE', { locale: es })
    return name.charAt(0).toUpperCase() + name.slice(1)
  }
  return format(day, 'dd/MM/yyyy')
}

type OutgoingMediaType = ChatMediaType | 'sticker'

type RetryableMedia = {
  voiceNote?: boolean
  mentions?: ChatMention[]
  photo?: PreparedPhoto
  albumId?: string
  albumIndex?: number
  file: File
  type: OutgoingMediaType
  caption: string
  previewUrl: string
  uploadedMediaUrl?: string
  uncertain?: boolean
  operationId: string
  attentionBoundary?: string
  quotedMessageId?: string
  quotedBody?: string
  quotedSenderName?: string
  quotedSender?: string
  quotedIsFromMe?: boolean
}

const MEDIA_SEND_UNCERTAIN_MESSAGE = 'El resultado del adjunto está sin confirmar. Conservamos el archivo. No se enviará otra copia automáticamente.'

const CONTINUITY_ACCEPTED_MESSAGE = 'El historial continúa con el mismo número verificado. Las operaciones anteriores no se enviarán automáticamente.'

type ComposerFeedback = {
  sendId?: string
  kind: 'error' | 'info'
  message: string
}

type QuickReplyPickerPage = {
  replies: QuickReply[]
  total: number
  hasMore: boolean
  nextCursor: string
}

type StickerListResponse = {
  success?: boolean
  stickers?: unknown
  error?: string
}

function normalizeStickerUrls(value: unknown): string[] {
  if (!Array.isArray(value)) return []
  return Array.from(new Set(
    value
      .filter((item): item is string => typeof item === 'string' && item.trim() !== '')
      .map(chatMediaIdentity),
  ))
}

function reactionQueueKey(chatId: string, messageId: string): string {
  return `${chatId}:${messageId}`
}

function useStableCallback<T extends (...args: any[]) => any>(callback: T): T {
  const callbackRef = useRef(callback)
  callbackRef.current = callback
  return useCallback(((...args: Parameters<T>) => callbackRef.current(...args)) as T, [])
}

interface ChatPanelProps {
  messageTarget?: { id: string; chat_id: string; query: string } | null
  chatId: string | null
  deviceId?: string
  device?: Device
  initialChat?: Chat
  /** CRM panels must remain bound to the selected Contact. */
  expectedContactId?: string
  onClose?: () => void
  className?: string
  readOnly?: boolean
  readOnlyReason?: string
  onContactInfoToggle?: (show: boolean, sender?: SenderShortcut) => void
  contactInfoOpen?: boolean
  onTogglePin?: () => void
  pinPending?: boolean
  onRequestDelete?: () => void
  isActive?: boolean
  /** Keeps this mounted conversation and its drafts inert while another responsive surface is active. */
  suspended?: boolean
  onRead?: (chatId: string, unreadCount: number, state?: ChatState) => void
  onNext?: () => string | void | Promise<string | void>
  focusRequest?: number
  attentionMode?: boolean
  /** Changes only after this user explicitly confirms a new sender. */
  explicitSenderSession?: number
  /** A group member opens a private conversation without replacing the source group. */
  participantChat?: Chat | null
  onParticipantChatChange?: (chat: Chat | null) => void
  onParticipantCloseGuardChange?: (guard: (() => boolean) | null) => void
}

type ChatDetailsHandle = { canClose: () => boolean; hasDetails: () => boolean }

type DeviceValidationState = 'validating' | 'ready' | 'error' | 'changed'

export default function ChatPanel(props: ChatPanelProps) {
  const owner = useContext(ChatInboxSession)
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const [localPrivate, setLocalPrivate] = useState<{ source: string; sourceDevice?: string; scope: string; chat: Chat } | null>(null)
  const invoker = useRef<HTMLElement | null>(null)
  const privateDetails = useRef<ChatDetailsHandle | null>(null)
  const privateBackApproved = useRef(false)
  const bindPrivateDetails = useCallback((handle: ChatDetailsHandle | null) => { privateDetails.current = handle }, [])
  const sourceDevice = props.initialChat?.device_id || props.deviceId
  const privateChat = props.onParticipantChatChange ? props.participantChat : localPrivate?.source === props.chatId && localPrivate.sourceDevice === sourceDevice && localPrivate.scope === scope ? localPrivate.chat : null
  useEffect(() => { setLocalPrivate(null) }, [props.chatId, sourceDevice, scope])
  const privateOpen = Boolean(privateChat && props.chatId && !props.suspended && !isAuthIdentityChanging(scope))
  const openPrivate = useCallback((chat: Chat) => {
    if (!props.chatId || props.suspended || getAuthScope() !== scope || isAuthIdentityChanging(scope)) return
    invoker.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    if (props.onParticipantChatChange) props.onParticipantChatChange(chat)
    else setLocalPrivate({ source: props.chatId, sourceDevice, scope, chat })
  }, [props.chatId, sourceDevice, props.suspended, props.onParticipantChatChange, scope])
  const closePrivate = useCallback(() => {
    const alreadyApproved = privateBackApproved.current
    privateBackApproved.current = false
    if (!alreadyApproved && privateDetails.current?.canClose() === false) return
    if (props.onParticipantChatChange) props.onParticipantChatChange(null)
    else setLocalPrivate(null)
    requestAnimationFrame(() => { if (invoker.current?.isConnected) invoker.current.focus({ preventScroll: true }) })
  }, [props.onParticipantChatChange])
  useEffect(() => {
    if (!privateOpen) return
    const guard = () => privateDetails.current?.canClose() ?? true
    props.onParticipantCloseGuardChange?.(guard)
    return () => { props.onParticipantCloseGuardChange?.(null); privateBackApproved.current = false }
  }, [privateOpen, props.onParticipantCloseGuardChange])
  useEffect(() => {
    if (!privateOpen) return
    const protectBack = (event: PopStateEvent) => {
      if (event.state?.__clarinGroupMemberChat) return
      if (privateDetails.current?.canClose() === false) {
        event.stopImmediatePropagation()
        window.history.pushState({ ...(event.state || {}), __clarinGroupMemberChat: true }, '')
        return
      }
      privateBackApproved.current = true
    }
    window.addEventListener('popstate', protectBack, true)
    return () => window.removeEventListener('popstate', protectBack, true)
  }, [privateOpen])
  useChatHistoryLayer(privateOpen, '__clarinGroupMemberChat', closePrivate)
  useEffect(() => {
    if (!privateOpen) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || privateDetails.current?.hasDetails()) return
      const childOverlay = Array.from(document.querySelectorAll('[data-chat-overlay]:not([data-group-private-chat]), [data-operational-picker-backdrop], [data-operational-confirmation]')).some(element => !element.closest('[hidden], [inert]'))
      if (childOverlay) return
      queueMicrotask(() => { if (!event.defaultPrevented) closePrivate() })
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [privateOpen, closePrivate])
  // Embedded panels (Leads, Contacts, etc.) also own session-local caches.
  if (isAuthIdentityChanging(scope) || (owner?.scope && scope !== owner.scope)) return null
  if (owner && !matchesInboxAccount(owner.account_id, props.initialChat, props.device, privateChat)) return null
  return <div key={JSON.stringify([scope, owner?.account_id, owner?.id])} className={'relative flex h-full min-h-0 min-w-0 flex-1 flex-col ' + (props.className || '')}>
    <ChatPanelSession {...props} className="" suspended={Boolean(props.suspended || privateOpen)} participantChatActive={privateOpen} onOpenGroupParticipantChat={openPrivate} />
    {privateOpen && privateChat && <section data-chat-overlay data-group-private-chat className="absolute inset-0 z-20 flex min-h-0 flex-col bg-white" aria-label="Conversación privada del integrante">
      <div className="shrink-0 border-b border-slate-200 bg-white px-3 py-1"><button type="button" onClick={closePrivate} className="inline-flex min-h-11 items-center gap-2 rounded-xl px-3 text-xs font-semibold text-slate-700 hover:bg-slate-100 focus-visible:ring-2 focus-visible:ring-emerald-500"><ArrowLeft className="h-4 w-4" />Volver al integrante</button></div>
      <ChatPanelSession chatId={privateChat.id} initialChat={privateChat} deviceId={privateChat.device_id || props.deviceId} device={props.device} onRead={props.onRead} isActive={props.isActive} onDetailsHandleChange={bindPrivateDetails} />
    </section>}
  </div>
}

function ChatPanelSession({ chatId, expectedContactId, messageTarget, deviceId: initialDeviceId, device, initialChat, onClose, className = '', readOnly = false, readOnlyReason: explicitReadOnlyReason, onContactInfoToggle, contactInfoOpen, onRequestDelete, onTogglePin, pinPending, isActive: requestedActive = true, suspended = false, onRead, onNext, attentionMode, focusRequest, explicitSenderSession = 0, participantChatActive = false, onOpenGroupParticipantChat, onDetailsHandleChange }: ChatPanelProps & { participantChatActive?: boolean; onOpenGroupParticipantChat?: (chat: Chat) => void; onDetailsHandleChange?: (handle: ChatDetailsHandle | null) => void }) {
  const suspendedRef = useRef(suspended)
  suspendedRef.current = suspended
  const isActive = requestedActive && !suspended
  const suspendedFocusRef = useRef<HTMLElement | null>(null)
  const [chat, setChat] = useState<Chat | null>(initialChat || null)
  const senderEpochRef = useRef(0)
  const continuityFocusRef = useRef(false)
  const senderDeviceRef = useRef(initialDeviceId || device?.id)
  const mutationLeases = useRef(new Set<AbortController>())
  const sendQueueRef = useRef<ChatSendQueue | null>(null)
  const cancelPreparedSends = useCallback(() => {
    senderEpochRef.current++
    sendQueueRef.current?.cancel(target => target.chatId === activeChatIdRef.current)
    for (const lease of mutationLeases.current) lease.abort()
    mutationLeases.current.clear()
  }, [])
  useEffect(() => () => cancelPreparedSends(), [cancelPreparedSends])
  const chatRequest = useCallback((input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const method = (init?.method || 'GET').toUpperCase()
    if (suspendedRef.current && !['GET', 'HEAD', 'OPTIONS'].includes(method)) {
      return Promise.reject(new Error('La conversación está pausada. Continúa desde la vista de escritorio.'))
    }
    if (['GET', 'HEAD', 'OPTIONS'].includes(method)) return fetch(input, init)
    if (typeof init?.body === 'string') {
      try {
        const payload = JSON.parse(init.body)
        if (payload.device_id && senderDeviceRef.current && payload.device_id !== senderDeviceRef.current) return Promise.reject(new Error('El canal cambió. La operación anterior no se enviará desde otro dispositivo.'))
      } catch { /* Non-JSON request bodies keep their existing transport contract. */ }
    }
    const lease = new AbortController(), epoch = senderEpochRef.current
    const abort = () => lease.abort()
    if (init?.signal?.aborted) lease.abort()
    init?.signal?.addEventListener('abort', abort, { once: true })
    mutationLeases.current.add(lease)
    const headers = new Headers(init?.headers)
    if (chat?.binding_state === 'verified_continuity' && chat.canonical_chat_id === chat.id && bindingRevision(chat) > 0) {
      headers.set('X-Chat-ID', chat.id); headers.set('X-Chat-Binding-Revision', String(bindingRevision(chat)))
    }
    return fetch(input, { ...init, headers, signal: lease.signal }).then(response => {
      if (lease.signal.aborted || senderEpochRef.current !== epoch) throw new DOMException('El canal cambió durante la operación. Comprueba su resultado antes de reintentar.', 'AbortError')
      return response
    }).finally(() => { mutationLeases.current.delete(lease); init?.signal?.removeEventListener('abort', abort) })
  }, [chat?.id, chat?.canonical_chat_id, chat?.binding_revision, chat?.binding_state])
  const { ref: panelRef, width: panelWidth } = useContainerWidth<HTMLDivElement>()
  const { setComposerAccessoryOpen } = useChatMobileChrome()
  useLayoutEffect(() => {
    if (suspended) {
      const active = document.activeElement
      if (active instanceof HTMLElement && panelRef.current?.contains(active)) {
        suspendedFocusRef.current = active
        active.blur()
      }
      return
    }
    const previous = suspendedFocusRef.current
    if (!previous) return
    const frame = requestAnimationFrame(() => {
      if (suspendedRef.current) return
      if (previous.isConnected && !previous.closest('[hidden], [inert]')) previous.focus({ preventScroll: true })
      else inputRef.current?.focus()
      suspendedFocusRef.current = null
    })
    return () => cancelAnimationFrame(frame)
  }, [suspended, panelRef])
  const compactActions = panelWidth > 0 && panelWidth < 640
  const viewportSize = panelWidth >= 600 ? 'wide' : panelWidth >= 390 ? 'compact' : 'narrow'
  const [today, setToday] = useState(() => new Date())
  useEffect(() => {
    const timer = window.setTimeout(() => setToday(new Date()), startOfTomorrow().getTime() - Date.now())
    return () => window.clearTimeout(timer)
  }, [today])
  const [touchKeyboard, setTouchKeyboard] = useState(false)
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return
    const media = window.matchMedia('(pointer: coarse)')
    const update = () => setTouchKeyboard(media.matches)
    update(); media.addEventListener?.('change', update)
    return () => media.removeEventListener?.('change', update)
  }, [])
  const operationalPortal = useOperationalOverlayPortal()
  const [canonicalDevice, setCanonicalDevice] = useState<Device | null>(device || null)
  const pinnedSenderRef = useRef<ChatSenderSession>({ chatId: chatId || null, deviceId: initialDeviceId || device?.id || null, phone: chatSenderPhone(device), bindingRevision: bindingRevision(initialChat), accountId: initialChat?.account_id, jid: initialChat?.jid })
  const pinnedSenderSessionRef = useRef(explicitSenderSession)
  const continuitySourceRef = useRef<string | null>(null)
  const renderedChatRef = useRef(chatId)
  if (renderedChatRef.current !== chatId) {
    if (verifiedChatContinuity(initialChat, { id: renderedChatRef.current || '', jid: pinnedSenderRef.current.jid || initialChat?.jid || '', account_id: pinnedSenderRef.current.accountId, binding_revision: pinnedSenderRef.current.bindingRevision })) continuitySourceRef.current = renderedChatRef.current || null
    else continuitySourceRef.current = null
    renderedChatRef.current = chatId
  }
  if ((!continuitySourceRef.current && pinnedSenderRef.current.chatId !== (chatId || null)) || pinnedSenderSessionRef.current !== explicitSenderSession) {
    pinnedSenderRef.current = { chatId: chatId || null, deviceId: initialDeviceId || device?.id || null, phone: chatSenderPhone(device), bindingRevision: bindingRevision(initialChat), accountId: initialChat?.account_id, jid: initialChat?.jid }
    pinnedSenderSessionRef.current = explicitSenderSession
  }
  const [deviceValidationState, setDeviceValidationState] = useState<DeviceValidationState>(chatId ? 'validating' : 'ready')
  const [validatedDeviceChatId, setValidatedDeviceChatId] = useState<string | null>(null)
  const [validatedSenderSession, setValidatedSenderSession] = useState<number | null>(null)
  const activeDeviceValidationState: DeviceValidationState = chatId && (validatedDeviceChatId !== chatId || validatedSenderSession !== explicitSenderSession)
    ? 'validating'
    : deviceValidationState
  const deviceId = activeDeviceValidationState === 'ready' ? canonicalDevice?.id : undefined
  const deviceProvider = canonicalDevice?.provider || 'whatsapp_web'
  const activeBindingSnapshot = bindingRevision(initialChat) > bindingRevision(chat) ? initialChat : chat
  const continuityRestriction = activeBindingSnapshot?.binding_state === 'pending' ? 'Comprobando la identidad propia de este historial…' : activeBindingSnapshot?.binding_state === 'conflict' ? 'No se pudo confirmar que este historial pertenezca al número conectado.' : null
  const groupRestriction = continuityRestriction || groupWriteRestriction(chat) || (isGroupChat(chat) && activeDeviceValidationState === 'ready' && canonicalDevice?.runtime_capabilities?.can_send_group_messages !== true ? 'Este dispositivo no admite enviar mensajes a grupos.' : null)
  const personalPins = usePersonalChatPins((state, rollback) => setChat(current => current?.id === state.chat_id ? rollback ? { ...current, is_pinned: state.is_pinned, pinned_at: state.pinned_at, pin_version: state.pin_version } : applyChatPin(current, state) : current))
  const ComposerInput = isGroupChat(chat) ? GroupMentionInput : WhatsAppTextInput
  const deviceUnavailable = Boolean(canonicalDevice && (isDeviceDeleting(canonicalDevice) || canonicalDevice.status !== 'connected' || deviceProvider !== 'whatsapp_web'))
  const effectiveReadOnly = Boolean(groupRestriction) || suspended || readOnly || activeDeviceValidationState !== 'ready' || !deviceId || deviceUnavailable
  // The list can lend the editor a draft surface. Only confirmed server
  // details can enable a send, presence, uploads or any other remote action.
  const draftWhileValidating = Boolean(focusRequest && isActive && !readOnly && !groupRestriction
    && activeDeviceValidationState === 'validating' && chatId && chat?.id === chatId && chat.device_id
    && (!device || (device.id === chat.device_id && !isDeviceDeleting(device) && device.status === 'connected'
      && device.provider !== 'whatsapp_cloud_api')))
  const canSendStickers = !effectiveReadOnly && (
    canonicalDevice?.runtime_capabilities?.can_send_sticker === true
  )
  const readOnlyReason = groupRestriction || (readOnly
    ? explicitReadOnlyReason || 'Historial guardado sin línea de envío.'
    : activeDeviceValidationState === 'validating'
      ? 'Validando canal de WhatsApp…'
      : activeDeviceValidationState === 'error'
        ? 'No se pudo verificar la conexión.'
        : activeDeviceValidationState === 'changed'
          ? 'El canal de esta conversación cambió. Vuelve a elegir desde qué número enviar. Tu borrador se conserva.'
        : !deviceId
          ? 'Esta conversación no tiene un dispositivo asociado.'
          : isDeviceDeleting(canonicalDevice)
            ? 'Este dispositivo se está eliminando. Puedes consultar el historial en solo lectura.'
          : deviceProvider === 'whatsapp_cloud_api'
            ? 'Este chat usa Cloud API y no admite acciones manuales desde esta vista.'
            : canonicalDevice && canonicalDevice.status !== 'connected'
              ? canonicalDevice.status === 'connecting' ? 'Reconectando WhatsApp…' : 'El dispositivo de WhatsApp no está conectado.'
              : 'El dispositivo no está disponible para enviar mensajes.')
  const [messages, setMessages] = useState<Message[]>([])
  const messagesCacheRef = useRef<Map<string, CachedChatMessages>>(new Map())
  const isNearBottomRef = useRef(true)
  const [isFollowingLatest, setIsFollowingLatest] = useState(true)
  const [pendingLatestMessages, setPendingLatestMessages] = useState(0)
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [historyError, setHistoryError] = useState('')
  const [historyRetryMode, setHistoryRetryMode] = useState<'initial' | 'older'>('initial')
  const olderRequest = useRef<AbortController | null>(null)
  const loadingMoreRef = useRef(false)
  const [hasMoreMessages, setHasMoreMessages] = useState(true)
  const [messageText, setMessageText] = useState('')
  const [messageMentions, setMessageMentions] = useState<MentionRange[]>([])
  const [sendingMessage, setSendingMessage] = useState(false)
  const [voiceTarget, setVoiceTarget] = useState<SendTarget | null>(null)
  const messageSendSequenceRef = useRef(0)
  const activeMessageSendRef = useRef<number | null>(null)
  const [replyingTo, setReplyingTo] = useState<Message | null>(null)

  // Attachments
  const [showAttachments, setShowAttachments] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const docFileInputRef = useRef<HTMLInputElement>(null)
  const cameraInputRef = useRef<HTMLInputElement>(null)
  const [showContactPicker, setShowContactPicker] = useState(false)

  // Media preview with caption
  const [attachmentDraft, setAttachmentDraft] = useState<AttachmentDraft | null>(null)
  const [preparation] = useState(() => new PhotoPreparation())
  const [stagedPhotos, setStagedPhotos] = useState<Message[]>([])
  const [dropActive, setDropActive] = useState(false)
  const attachmentOverlay = useRef<HTMLDivElement>(null)
  const selectedAttachment = attachmentDraft?.items[attachmentDraft.index]
  const [composerFeedback, setComposerFeedback] = useState<ComposerFeedback | null>(null)
  useEffect(() => {
    if (activeBindingSnapshot?.binding_state === 'pending' || activeBindingSnapshot?.binding_state === 'conflict') {
      setComposerFeedback(current => current?.message === CONTINUITY_ACCEPTED_MESSAGE ? null : current)
    }
  }, [activeBindingSnapshot?.binding_state])

  // Sticker favorites are account-scoped and come exclusively from the API.
  const [savedStickers, setSavedStickers] = useState<string[]>([])
  const [savedStickersLoading, setSavedStickersLoading] = useState(false)
  const [savedStickersError, setSavedStickersError] = useState<string | null>(null)
  const [savingStickerUrls, setSavingStickerUrls] = useState<Set<string>>(() => new Set())

  // Modals & Viewers
  const [viewImageId, setViewImageId] = useState<string>()
  const [viewImage, setViewImage] = useState<string | null>(null)
  const [viewDocument, setViewDocument] = useState<ChatDocumentDescriptor | null>(null)
  const [activePopup, setActivePopup] = useState<'emoji' | 'sticker' | null>(null)
  const [mobileAccessoryReady, setMobileAccessoryReady] = useState(false)
  const [mobileAccessoryHeight, setMobileAccessoryHeight] = useState(280)
  const accessoryHistoryActiveRef = useRef(false)
  const closedAccessoryHistoryActiveRef = useRef(false)
  const restoreKeyboardAfterCloseRef = useRef(false)

  // Panels
  const groupDetailsRef = useRef<GroupDetailsPanelHandle>(null)
  const contactDetailsRef = useRef<ContactPanelHandle>(null)
  useEffect(() => {
    onDetailsHandleChange?.({
      canClose: () => (groupDetailsRef.current || contactDetailsRef.current)?.canClose() ?? true,
      hasDetails: () => Boolean(groupDetailsRef.current || contactDetailsRef.current),
    })
    return () => onDetailsHandleChange?.(null)
  }, [onDetailsHandleChange])
  const [showContactInfoLocal, setShowContactInfoLocal] = useState(false)
  const showContactInfo = contactInfoOpen !== undefined ? contactInfoOpen : showContactInfoLocal
  const [localSender, setLocalSender] = useState<SenderShortcut>()
  useEffect(() => { if (!showContactInfoLocal) setLocalSender(undefined) }, [showContactInfoLocal])
  const openSender = useStableCallback((sender: SenderShortcut) => {
    if (!isActive || !chat || chat.id !== sender.chatId || chat.device_id !== sender.deviceId || chat.account_id !== sender.accountId) return
    if (onContactInfoToggle) onContactInfoToggle(true, sender)
    else if (groupDetailsRef.current?.canClose() !== false) {
      setLocalSender(sender)
      setShowContactInfoLocal(true)
    }
  })
  const setShowContactInfo = (show: boolean) => {
    if (onContactInfoToggle) onContactInfoToggle(show)
    else if (!show && groupDetailsRef.current) groupDetailsRef.current.requestClose(() => setShowContactInfoLocal(false))
    else if (show || contactDetailsRef.current?.canClose() !== false) setShowContactInfoLocal(show)
  }
  const [showSearch, setShowSearch] = useState(false)
  const [searchQuery, setSearchQuery] = useState('')
  const [searchResult, setSearchResult] = useState<Message | null>(null)
  const [searchResultIndex, setSearchResultIndex] = useState(0)
  const [searchTotal, setSearchTotal] = useState(0)
  const [searchLoading, setSearchLoading] = useState(false)
  const [searchError, setSearchError] = useState('')
  const [activeSearchMessageId, setActiveSearchMessageId] = useState('')
  const [searchWindowMessages, setSearchWindowMessages] = useState<Message[] | null>(null)
  const [quotedContextActive, setQuotedContextActive] = useState(false)
  const [inboxMatchQuery, setInboxMatchQuery] = useState('')
  const [inboxJumpFailed, setInboxJumpFailed] = useState(false)
  const lastInboxTarget = useRef<ChatPanelProps['messageTarget']>(null)
  const [quoteNavigationLoading, setQuoteNavigationLoading] = useState(false)
  const [showHeaderMenu, setShowHeaderMenu] = useState(false)
  const headerMenuTriggerRef = useRef<HTMLButtonElement>(null)
  useOperationalOverlayRegistration(showHeaderMenu && !suspended, 'chat-header-menu')

  // Compact message selection
  const [selectedMessage, setSelectedMessage] = useState<Message | null>(null)
  const selectedMessageRef = useRef<Message | null>(null)
  const selectionHistoryActiveRef = useRef(false)
  const [showSelectionMenu, setShowSelectionMenu] = useState(false)
  const selectionMenuTriggerRef = useRef<HTMLButtonElement>(null)
  const selectionSheetRef = useRef<HTMLDivElement>(null)
  useOperationalOverlayRegistration(showSelectionMenu && !suspended, 'chat-selection-menu')
  const [messageActionPending, setMessageActionPending] = useState<'delete' | null>(null)
  const [infoMessage, setInfoMessage] = useState<Message | null>(null)

  // Forwarding
  const [statusDraft, setStatusDraft] = useState<(StatusDraft & { actor: SendTarget }) | null>(null)
  const [forwardingMsg, setForwardingMsg] = useState<Message | null>(null)
  const [forwardSearch, setForwardSearch] = useState('')

  // Editing
  const [editingMsg, setEditingMsg] = useState<Message | null>(null)

  // Quick Reply
  const [showQuickReply, setShowQuickReply] = useState(false)
  const [agentModeTarget, setAgentModeTarget] = useState<HTMLSpanElement | null>(null)
  const [suggestionTarget, setSuggestionTarget] = useState<HTMLDivElement | null>(null)
  const [quickReplyFilter, setQuickReplyFilter] = useState('')
  const [quickReplyPage, setQuickReplyPage] = useState<QuickReplyPickerPage>({ replies: [], total: 0, hasMore: false, nextCursor: '' })
  const [quickReplyLoading, setQuickReplyLoading] = useState(true)
  const [quickReplyLoadingMore, setQuickReplyLoadingMore] = useState(false)
  const [quickReplyError, setQuickReplyError] = useState('')
  const [quickReplyReviewOpen, setQuickReplyReviewOpen] = useState(false)
  const quickReplyReviewRef = useRef<HTMLDivElement>(null)
  useAccessibleDialog(quickReplyReviewOpen && !suspended, quickReplyReviewRef, () => setQuickReplyReviewOpen(false))
  useChatHistoryLayer(quickReplyReviewOpen && !suspended, '__clarinQuickReplyReview', () => setQuickReplyReviewOpen(false))
  const documentVisible = !!viewDocument && isChatDocumentCurrent(viewDocument, searchWindowMessages || messages)
  useChatHistoryLayer(documentVisible && !suspended, '__clarinDocumentViewer', () => setViewDocument(null))
  useEffect(() => {
    if (viewDocument && !documentVisible) setViewDocument(null)
  }, [viewDocument, documentVisible])
  const [quickReplyDraft, setQuickReplyDraft] = useState<QuickReplyComposerDraft | null>(null)
  const draftCacheRef = useRef(new Map<string, { text: string; mentions: MentionRange[]; quick: QuickReplyComposerDraft | null; quote: Message | null; attachment: AttachmentDraft | null }>())
  const draftOwnerRef = useRef(chatId)
  const [otherContinuityDrafts, setOtherContinuityDrafts] = useState<Array<{ id: string; draft: { text: string; mentions: MentionRange[]; quick: QuickReplyComposerDraft | null; quote: Message | null; attachment: AttachmentDraft | null } }>>([])
  const continuityAnchorRef = useRef<ConversationAnchor | null>(null)
  const continuityAlternativesRef = useRef(new Map<string, typeof otherContinuityDrafts>())
  const alternativesRef = useRef(otherContinuityDrafts); alternativesRef.current = otherContinuityDrafts
  useLayoutEffect(() => {
    const snapshot = { text: messageText, mentions: messageMentions, quick: quickReplyDraft, quote: replyingTo, attachment: attachmentDraft }
    if (draftOwnerRef.current !== chatId) {
      if (draftOwnerRef.current) { draftCacheRef.current.set(draftOwnerRef.current, snapshot); continuityAlternativesRef.current.set(draftOwnerRef.current, alternativesRef.current) }
      const restored = chatId ? draftCacheRef.current.get(chatId) : undefined
      if (chatId && continuitySourceRef.current === draftOwnerRef.current && verifiedChatContinuity(initialChat, { id: draftOwnerRef.current || '', jid: initialChat?.jid || '' })) {
        if (restored && (restored.text || restored.quote || restored.quick || restored.attachment)) setOtherContinuityDrafts(rows => [...rows, { id: chatId + ':' + rows.length, draft: restored }])
        draftCacheRef.current.set(chatId, snapshot)
        // The active draft moved with this verified transport. Do not offer
        // its former owner as another copy of the same draft.
        if (draftOwnerRef.current) {
          draftCacheRef.current.delete(draftOwnerRef.current)
          continuityAlternativesRef.current.delete(draftOwnerRef.current)
        }
        const cached = messagesCacheRef.current.get(draftOwnerRef.current || '')
        if (cached) messagesCacheRef.current.set(chatId, { ...cached, messages: cached.messages.map(message => ({ ...message, chat_id: chatId })) })
        continuityAnchorRef.current = { ...captureConversationAnchor(messagesContainerRef.current, chatId), chatId }
        draftOwnerRef.current = chatId
        return
      }
      continuityAnchorRef.current = null
      setOtherContinuityDrafts(chatId ? continuityAlternativesRef.current.get(chatId) || [] : [])
      draftOwnerRef.current = chatId
      setMessageText(restored?.text || '')
      setMessageMentions(restored?.mentions || [])
      setQuickReplyDraft(restored?.quick || null)
      setReplyingTo(restored?.quote || null)
      setAttachmentDraft(restored?.attachment || null)
      return
    }
    if (chatId) draftCacheRef.current.set(chatId, snapshot)
  }, [chatId, messageText, messageMentions, quickReplyDraft, replyingTo, attachmentDraft])
  // When the active chat remains the root, a different physical chat may
  // still own a draft. Offer it separately only after authenticated proof.
  useLayoutEffect(() => {
    if (!chatId || chat?.id !== chatId || !verifiedChatContinuity(chat, chat)) return
    const alternatives: typeof otherContinuityDrafts = []
    for (const id of chat.alias_chat_ids || []) {
      if (id === chatId) continue
      const draft = draftCacheRef.current.get(id)
      if (draft && (draft.text || draft.quote || draft.quick || draft.attachment)) alternatives.push({ id, draft })
      alternatives.push(...(continuityAlternativesRef.current.get(id) || []))
      draftCacheRef.current.delete(id)
      continuityAlternativesRef.current.delete(id)
    }
    if (alternatives.length) setOtherContinuityDrafts(current => [...current, ...alternatives])
  }, [chatId, chat?.id, chat?.binding_revision, chat?.binding_state, chat?.alias_chat_ids])
  useOperationalOverlayRegistration(showQuickReply && !suspended, 'chat-quick-replies')

  // Typing indicator
  const contactTyping = useChatTyping(chat?.id === chatId && !deviceUnavailable ? chat : null)
  const lastTypingSentRef = useRef<number>(0)
  const typingPauseTimeoutRef = useRef<NodeJS.Timeout | null>(null)

  const { syncingHistory, historySyncFeedback, recoverHistory, dismissHistory } = useHistoryRecovery(
    `${chatId}:${deviceId}:${explicitSenderSession}:${suspended}`
  )
  const historyDisabled = effectiveReadOnly ? readOnlyReason : canonicalDevice?.receive_messages === false
    ? 'Activa la recepción de mensajes del dispositivo para recuperar el historial.' : undefined

  const cacheMessages = useCallback((targetChatId: string | null | undefined, nextMessages: Message[], nextHasMore = hasMoreMessages) => {
    if (!targetChatId) return
    cacheConversation(messagesCacheRef.current, targetChatId, {
      messages: nextMessages,
      hasMore: nextHasMore
    })
  }, [hasMoreMessages])

  const updateMessages = useCallback((updater: Message[] | ((prev: Message[]) => Message[]), targetChatId = chatId) => {
    setMessages(prev => {
      if (targetChatId !== activeChatIdRef.current) return prev
      const nextMessages = orderChatMessages(typeof updater === 'function' ? updater(prev) : updater)
      cacheMessages(targetChatId, nextMessages)
      return nextMessages
    })
  }, [cacheMessages, chatId])

  const messagesContainerRef = useRef<HTMLDivElement>(null)
  const messagesContentRef = useRef<HTMLDivElement>(null)
  const searchRequestRef = useRef<AbortController | null>(null)
  const quoteContextRequestRef = useRef<AbortController | null>(null)
  const chatDetailsRequestRef = useRef<AbortController | null>(null)
  const chatDetailsRequestSequenceRef = useRef(0)
  const deviceRefreshRequestRef = useRef<AbortController | null>(null)
  const deviceRefreshRequestSequenceRef = useRef(0)
  const searchSessionRef = useRef(0)
  const searchRequestSequenceRef = useRef(0)
  const searchOpenRef = useRef(false)
  const searchBottomHeightRef = useRef(0)
  const searchPagesRef = useRef<ConversationSearchPage[]>([])
  const searchWindowRef = useRef<Message[] | null>(null)
  useLayoutEffect(() => { searchWindowRef.current = searchWindowMessages }, [searchWindowMessages])
  const inputRef = useRef<WhatsAppTextInputHandle>(null)
  const captionInputRef = useRef<WhatsAppTextInputHandle>(null)
  const captionSelection = useRef<{ chatId: string; itemId: string; text: string } | null>(null)
  const captionAnchorRef = useRef<HTMLDivElement>(null)
  const quickReplyAnchorRef = useRef<HTMLDivElement>(null)
  const attachmentTriggerRef = useRef<HTMLButtonElement>(null)
  const quickReplyRequestRef = useRef<AbortController | null>(null)
  const quickReplyDefaultReadyRef = useRef(false)
  const quickReplyRequestGenerationRef = useRef(0)
  const quickReplySettledQueryRef = useRef('')
  const quickReplyDefaultPageRef = useRef<QuickReplyPickerPage>({ replies: [], total: 0, hasMore: false, nextCursor: '' })
  const optimisticIdRef = useRef(0)
  const previousChatIdRef = useRef<string | null>(chatId)
  const activeChatIdRef = useRef<string | null>(chatId)
  useLayoutEffect(() => {
    const previous = activeChatIdRef.current
    if (previous && previous !== chatId) compactHistory(messagesCacheRef.current, previous)
    activeChatIdRef.current = chatId
  }, [chatId])
  const attachmentDraftRef = useRef<AttachmentDraft | null>(attachmentDraft)
  const preparingDraft = useRef<{ draft: AttachmentDraft } | null>(null)
  const mediaRetryRef = useRef<Map<string, RetryableMedia>>(new Map())
  const mediaMountedRef = useRef(true)
  const reactionOperationSequenceRef = useRef(0)
  const reactionQueuesRef = useRef<Map<string, ReactionIntentQueue>>(new Map())
  const reactionEventTimestampsRef = useRef<Map<string, string>>(new Map())
  const savedStickersRef = useRef<string[]>([])
  const savedStickersRequestRef = useRef<AbortController | null>(null)
  const savingStickerUrlsRef = useRef<Set<string>>(new Set())
  const isActiveRef = useRef(isActive)
  const onReadRef = useRef(onRead)
  const readThroughRef = useRef(new Map<string, string>())
  const pendingParentPinRef = useRef({ pinPending, initialChat }); pendingParentPinRef.current = { pinPending, initialChat }
  const chatSnapshotRef = useRef(chat)
  chatSnapshotRef.current = chat
  const reconcileChatSnapshot = useCallback((snapshot: Chat, state?: ChatState) => {
    let projected = personalPins.project(snapshot)
    const parentPin = pendingParentPinRef.current
    if (parentPin.pinPending && parentPin.initialChat?.id === snapshot.id) projected = { ...projected, is_pinned: parentPin.initialChat.is_pinned, pinned_at: parentPin.initialChat.pinned_at, pin_version: parentPin.initialChat.pin_version }
    const canonical = mergeChatSnapshot(chatSnapshotRef.current, projected, state)
    chatSnapshotRef.current = canonical
    setChat(current => mergeChatSnapshot(current, canonical))
    return canonical
  }, [personalPins.project])
  const historyContextRef = useRef(false)
  // Suppress follow-to-bottom and read receipts before either the cached
  // history or the asynchronous context can paint on a cross-chat jump.
  const pendingInboxTarget = messageTarget && messageTarget.chat_id === chatId && lastInboxTarget.current !== messageTarget
  historyContextRef.current = Boolean(searchWindowMessages || quotedContextActive || showSearch || pendingInboxTarget)
  const historyWindow = useRef<ConversationWindowHandle>(null)
  useLayoutEffect(() => {
    if (contactTyping && isNearBottomRef.current && !historyContextRef.current) {
      followConversationLatest(messagesContainerRef.current, true, isActiveRef.current, false)
    }
  }, [contactTyping])
  const pendingPrepend = useRef<ConversationAnchor | null>(null)
  const navigationEpoch = useRef(0)
  const restoringHistory = useRef<{ epoch: number; prepend?: ConversationAnchor; stable: number } | null>(null)
  const releaseHistoryPosition = () => {
    if (restoringHistory.current?.epoch === navigationEpoch.current) {
      navigationEpoch.current++
      restoringHistory.current = null
    }
  }
  const alignMeasuredPrepend = useCallback(() => {
    const current = restoringHistory.current
    if (!current?.prepend || current.epoch !== navigationEpoch.current) return
    const result = restoreConversationAnchor(messagesContainerRef.current, current.prepend, activeChatIdRef.current, true)
    if (result !== 'aligned') current.stable = 0
  }, [])
  const restoreHistoryPosition = useCallback((anchor: ConversationAnchor | null, prepend = false) => {
    if (!anchor || anchor.chatId !== activeChatIdRef.current) return
    const container = messagesContainerRef.current
    const epoch = ++navigationEpoch.current
    if (!container || !anchor.id || !historyWindow.current) {
      restoreConversationAnchor(container, anchor, activeChatIdRef.current)
      return
    }
    // Measured rows can displace a restored bubble on the next layout.
    // Settle against its actual position and yield immediately to user input.
    const restoration = { epoch, prepend: prepend ? anchor : undefined, stable: 0 }
    restoringHistory.current = restoration
    const align = (attempt: number) => {
      if (epoch !== navigationEpoch.current || container !== messagesContainerRef.current) return
      const result = restoreConversationAnchor(container, anchor, activeChatIdRef.current, attempt < 6)
      restoration.stable = result === 'aligned' ? restoration.stable + 1 : 0
      if (!result || restoration.stable >= 2 || attempt >= 6) {
        restoringHistory.current = null
        return
      }
      if (result === 'missing') historyWindow.current?.reveal(anchor.id!, false)
      requestAnimationFrame(() => align(attempt + 1))
    }
    align(0)
  }, [])
  useLayoutEffect(() => {
    const anchor = pendingPrepend.current
    if (!anchor) return
    pendingPrepend.current = null
    restoreHistoryPosition(anchor, true)
  }, [messages, restoreHistoryPosition])
  const returnAnchorRef = useRef<ConversationAnchor | null>(null)
  const { actor, revalidate: revalidateSendActor } = useChatSendActor(personalPins.scope)
  const completedQuickOperations = useRef(new Set<string>())
  const sendingChatsRef = useRef(new Set<string>())
  const [attentionPending, setAttentionPending] = useState(false)
  const attentionPendingRef = useRef(false)
  const [nextPending, setNextPending] = useState(false)
  const nextPendingRef = useRef(false)
  const focusIntent = useRef<{ request: number; id: string; origin: Element | null; done: boolean } | null>(null)
  useLayoutEffect(() => {
    if (!focusRequest || !chatId || !isActive) return
    if (focusIntent.current?.request !== focusRequest) {
      focusIntent.current = { request: focusRequest, id: chatId, origin: document.activeElement, done: false }
    }
    const intent = focusIntent.current
    if (intent.done || intent.id !== chatId || !inputRef.current || chat?.id !== chatId) return
    intent.done = true
    // A deliberate click in the search box while loading wins over autofocus.
    if (document.activeElement !== intent.origin && document.activeElement !== document.body) return
    if (window.matchMedia?.('(pointer: coarse)').matches) return
    inputRef.current.focus()
  }, [focusRequest, chatId, chat?.id, isActive, effectiveReadOnly, draftWhileValidating])
  const readInFlightRef = useRef(new Map<string, string>())
  // A local read can succeed while WhatsApp is temporarily unreachable. Keep
  // one retry for the same visible conversation and the same sender binding.
  const failedReadReceipts = useMemo(() => new Set<string>(), [
    chatId, chat?.account_id, chat?.device_id, chat?.jid, chat?.binding_revision, explicitSenderSession,
  ])
  isActiveRef.current = isActive
  onReadRef.current = onRead

  // A list snapshot can outlive the line. Wait for the canonical device before
  // deciding whether this local read also belongs on WhatsApp.
  const validatingReceiptLine = activeDeviceValidationState === 'validating'
  const receiptDeviceId = !deviceUnavailable && !continuityRestriction && !suspended ? deviceId : undefined
  const markDisplayedIncomingRead = useCallback(async (targetChatId: string, displayedMessages: Message[]) => {
    if (validatingReceiptLine || !isActiveRef.current || !isNearBottomRef.current || activeChatIdRef.current !== targetChatId || document.visibilityState === 'hidden') return
    if (historyContextRef.current || !isConversationAtLatest(messagesContainerRef.current)) return
    const latest = latestReadBoundary(displayedMessages)
    const unreadCount = chatSnapshotRef.current?.id === targetChatId ? chatSnapshotRef.current.unread_count : 0
    if (!latest) return
    const through = latest.id || latest.message_id
    if (!through || readInFlightRef.current.has(targetChatId)) return
    // A second layout/visibility callback can still see the previous React
    // render after the server has acknowledged this exact boundary.
    const needsLocalRead = unreadCount > 0 || (readThroughRef.current.get(targetChatId) !== through &&
      displayedMessages.some(message => !message.is_from_me && !message.is_read && !message.is_revoked))
    if (!needsLocalRead && !failedReadReceipts.size) return
    // Fetch and realtime callbacks can run before React commits the displayed boundary.
    const rendered = Array.from(messagesContainerRef.current?.querySelectorAll<HTMLElement>('[data-chat-message-id]') || [])
      .some(row => representsMessage(row, latest.id))
    if (!rendered) return
    readInFlightRef.current.set(targetChatId, through)
    try {
      const token = localStorage.getItem('token')
      const snapshot = chatSnapshotRef.current
      if (receiptDeviceId && snapshot?.id === targetChatId && snapshot.device_id === receiptDeviceId && snapshot.jid) {
        const receiptIds = displayedMessages.filter(message =>
          !message.is_from_me && !message.is_revoked && !message.id.startsWith('optimistic-') &&
          message.message_id && ((needsLocalRead && !message.is_read) || failedReadReceipts.has(message.message_id))
        ).map(message => message.message_id)
        // The provider adapter limits a group receipt to 500 messages.
        for (let offset = 0; offset < receiptIds.length; offset += 500) {
          const ids = receiptIds.slice(offset, offset + 500)
          const firstAttempt = ids.filter(id => !failedReadReceipts.delete(id))
          const retry = () => firstAttempt.forEach(id => failedReadReceipts.add(id))
          void chatRequest('/api/messages/read-receipt', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
            body: JSON.stringify({ device_id: snapshot.device_id, chat_jid: snapshot.jid, message_ids: ids }),
          }).then(response => {
            if (response.status >= 500 || response.status === 408) retry()
          }).catch(error => {
            if (error?.name !== 'AbortError') retry()
          })
        }
      }
      if (!needsLocalRead) return
      const response = await chatRequest(`/api/chats/${targetChatId}/read`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ through_message_id: through }),
      })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success || activeChatIdRef.current !== targetChatId) return
      readThroughRef.current.set(targetChatId, through)
      const unreadCount = typeof data.unread_count === 'number' ? data.unread_count : 0
      if (chatSnapshotRef.current?.id === targetChatId) reconcileChatSnapshot(
        data.chat_state ? chatSnapshotRef.current : { ...chatSnapshotRef.current, unread_count: unreadCount }, data.chat_state,
      )
      updateMessages(current => current.map(message => {
        if (message.is_from_me || message.is_revoked) return message
        const isBeforeWatermark = new Date(message.timestamp).getTime() < new Date(latest.timestamp).getTime()
          || (message.timestamp === latest.timestamp && message.id <= latest.id)
        return isBeforeWatermark ? { ...message, is_read: true } : message
      }), targetChatId)
      onReadRef.current?.(targetChatId, unreadCount, data.chat_state)
    } catch {
      // Retried on visibility, scroll or the bounded active-chat reconciliation timer.
    } finally {
      if (readInFlightRef.current.get(targetChatId) === through) readInFlightRef.current.delete(targetChatId)
    }
  }, [chatRequest, failedReadReceipts, receiptDeviceId, reconcileChatSnapshot, updateMessages, validatingReceiptLine])

  useLayoutEffect(() => {
    const container = messagesContainerRef.current
    const content = messagesContentRef.current
    if (!chatId || loading || !container || !content) return
    let frame: number | null = null
    const followLatest = () => {
      frame = null
      if (activeChatIdRef.current !== chatId) return
      if (followConversationLatest(container, isNearBottomRef.current, isActiveRef.current, historyContextRef.current)) {
        void markDisplayedIncomingRead(chatId, messagesCacheRef.current.get(chatId)?.messages || [])
      }
    }
    const schedule = () => {
      if (frame !== null) cancelAnimationFrame(frame)
      frame = requestAnimationFrame(followLatest)
    }
    followLatest()
    schedule()
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule)
    observer?.observe(container)
    observer?.observe(content)
    return () => {
      if (frame !== null) cancelAnimationFrame(frame)
      observer?.disconnect()
    }
  }, [chatId, loading, isActive, messages.length, showSearch, quotedContextActive, searchWindowMessages, markDisplayedIncomingRead])

  useEffect(() => {
    const container = messagesContainerRef.current
    if (!isActive) {
      container?.querySelectorAll<HTMLMediaElement>('audio, video').forEach(media => media.pause())
    } else {
      // GIFs are silent looping videos; ordinary audio/video must remain user-controlled.
      container?.querySelectorAll<HTMLVideoElement>('video[autoplay][loop]').forEach(media => {
        if (media.muted && !media.controls) void media.play().catch(() => {})
      })
    }
  }, [isActive])

  useEffect(() => {
    if (!chatId || !isActive) return
    const timer = window.setInterval(() => { void markDisplayedIncomingRead(chatId, messagesCacheRef.current.get(chatId)?.messages || []) }, 5000)
    return () => window.clearInterval(timer)
  }, [chatId, isActive, markDisplayedIncomingRead])

  const reconcileReactionSnapshotBaseline = useCallback((
    targetChatId: string,
    targetMessageId: string,
    canonicalReactions: Message['reactions'],
  ) => {
    const queueKey = reactionQueueKey(targetChatId, targetMessageId)
    const current = reactionQueuesRef.current.get(queueKey)
    if (!current?.inFlight || canonicalReactions === undefined) return
    reactionQueuesRef.current.set(
      queueKey,
      reconcilePendingReactionBaseline(current, canonicalReactions),
    )
  }, [])

  const reconcileAuthoritativeMessages = useCallback((
    targetChatId: string,
    incoming: Message[],
    localProjection: Message[] = [],
  ): Message[] => {
    const cached = messagesCacheRef.current.get(targetChatId)?.messages || []
    return incoming.map(normalizeAuthoritativeMessageReactions).map(canonical => {
      reconcileReactionSnapshotBaseline(targetChatId, canonical.message_id, canonical.reactions)
      const queue = reactionQueuesRef.current.get(reactionQueueKey(targetChatId, canonical.message_id))
      const local = localProjection.find(message => hasSameMessageIdentity(message, canonical))
        || cached.find(message => hasSameMessageIdentity(message, canonical))
      if (!local) return canonical
      const withPreview = { ...canonical, ...mergeMessageLinkPreview(local, canonical, canonical.is_revoked || local.is_revoked), ...mergeMessageForwarding(local, canonical) }
      if (!queue?.inFlight) return withPreview
      return {
        ...withPreview,
        reactions: mergeCanonicalReactionSnapshot(local.reactions, canonical.reactions, true),
      }
    })
  }, [reconcileReactionSnapshotBaseline])

  const removeAccessoryHistoryMarker = useCallback((consumeHistory: boolean) => {
    if (typeof window === 'undefined' || !accessoryHistoryActiveRef.current) return
    accessoryHistoryActiveRef.current = false
    const state = window.history.state
    if (!state?.__clarinComposerAccessory) return
    if (consumeHistory) {
      window.history.back()
      return
    }
    const { __clarinComposerAccessory: _accessoryMarker, ...rest } = state
    window.history.replaceState({ ...rest, __clarinComposerAccessoryClosed: true }, '')
    closedAccessoryHistoryActiveRef.current = true
  }, [])

  const focusMessageComposer = useCallback(() => {
    if (suspendedRef.current) return
    const editor = panelRef.current?.querySelector<HTMLElement>('[data-chat-keyboard-target="true"]')
    editor?.focus({ preventScroll: true })
    inputRef.current?.focus()
  }, [panelRef])

  const closeMobileAccessory = useCallback((options?: { restoreKeyboard?: boolean; consumeHistory?: boolean }) => {
    const restoreKeyboard = options?.restoreKeyboard === true
    restoreKeyboardAfterCloseRef.current = restoreKeyboard
    setActivePopup(null)
    setMobileAccessoryReady(false)
    removeAccessoryHistoryMarker(options?.consumeHistory !== false)
    if (restoreKeyboard) {
      focusMessageComposer()
      requestAnimationFrame(focusMessageComposer)
    }
  }, [focusMessageComposer, removeAccessoryHistoryMarker])

  const openMobileAccessory = useCallback((tab: MobileComposerAccessoryTab) => {
    if (!compactActions) {
      setActivePopup(tab)
      return
    }

    const viewport = window.visualViewport
    const fullHeight = window.innerHeight
    const keyboardInset = Math.max(0, fullHeight - (viewport?.height || fullHeight) - (viewport?.offsetTop || 0))
    const minimum = Math.min(260, fullHeight * 0.42)
    const maximum = Math.min(360, fullHeight * 0.56)
    const preferred = keyboardInset > 120 ? keyboardInset : fullHeight * 0.38
    setMobileAccessoryHeight(Math.round(Math.max(minimum, Math.min(preferred, maximum))))
    if (activePopup === null) setMobileAccessoryReady(false)

    inputRef.current?.blur()
    setShowAttachments(false)
    setShowQuickReply(false)
    setQuickReplyFilter('')

    const currentState = typeof window.history.state === 'object' && window.history.state ? window.history.state : {}
    if (closedAccessoryHistoryActiveRef.current || currentState.__clarinComposerAccessoryClosed) {
      const { __clarinComposerAccessoryClosed: _closedAccessoryMarker, ...rest } = currentState
      window.history.replaceState({ ...rest, __clarinComposerAccessory: true }, '')
      closedAccessoryHistoryActiveRef.current = false
      accessoryHistoryActiveRef.current = true
    } else if (!accessoryHistoryActiveRef.current) {
      window.history.pushState({ ...currentState, __clarinComposerAccessory: true }, '')
      accessoryHistoryActiveRef.current = true
    }
    setActivePopup(tab)
  }, [activePopup, compactActions])

  useEffect(() => {
    const accessoryOpen = compactActions && activePopup !== null
    setComposerAccessoryOpen(accessoryOpen)
    if (!accessoryOpen && accessoryHistoryActiveRef.current) {
      if (!compactActions) {
        setActivePopup(null)
        setMobileAccessoryReady(false)
      }
      removeAccessoryHistoryMarker(false)
    }
  }, [activePopup, compactActions, removeAccessoryHistoryMarker, setComposerAccessoryOpen])

  useEffect(() => {
    if (!compactActions || !activePopup || suspended) return
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing || chatViewerOwnsEscape()) return
      event.preventDefault()
      event.stopPropagation()
      closeMobileAccessory({ consumeHistory: false })
    }
    window.addEventListener('keydown', handleEscape, true)
    return () => window.removeEventListener('keydown', handleEscape, true)
  }, [activePopup, closeMobileAccessory, compactActions, suspended])

  useEffect(() => {
    if (activePopup !== null || !restoreKeyboardAfterCloseRef.current) return
    restoreKeyboardAfterCloseRef.current = false
    focusMessageComposer()
    requestAnimationFrame(focusMessageComposer)
    const shortTimer = window.setTimeout(focusMessageComposer, 80)
    const settledTimer = window.setTimeout(focusMessageComposer, 240)
    return () => {
      window.clearTimeout(shortTimer)
      window.clearTimeout(settledTimer)
    }
  }, [activePopup, focusMessageComposer])

  useEffect(() => () => {
    setComposerAccessoryOpen(false)
    removeAccessoryHistoryMarker(false)
  }, [removeAccessoryHistoryMarker, setComposerAccessoryOpen])

  useEffect(() => {
    closedAccessoryHistoryActiveRef.current = Boolean(window.history.state?.__clarinComposerAccessoryClosed)
  }, [])

  useEffect(() => {
    if (!compactActions || activePopup === null) {
      setMobileAccessoryReady(false)
      return
    }

    const viewport = window.visualViewport
    let frame = 0
    const markReadyWhenKeyboardCloses = () => {
      if (frame) window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(() => {
        const visibleHeight = viewport?.height || window.innerHeight
        const keyboardInset = Math.max(0, window.innerHeight - visibleHeight - (viewport?.offsetTop || 0))
        if (keyboardInset < 96) setMobileAccessoryReady(true)
      })
    }
    const fallback = window.setTimeout(() => setMobileAccessoryReady(true), 350)
    viewport?.addEventListener('resize', markReadyWhenKeyboardCloses, { passive: true })
    viewport?.addEventListener('scroll', markReadyWhenKeyboardCloses, { passive: true })
    markReadyWhenKeyboardCloses()
    return () => {
      if (frame) window.cancelAnimationFrame(frame)
      window.clearTimeout(fallback)
      viewport?.removeEventListener('resize', markReadyWhenKeyboardCloses)
      viewport?.removeEventListener('scroll', markReadyWhenKeyboardCloses)
    }
  }, [activePopup, compactActions])

  const returnToConversation = useCallback(() => {
    setInboxMatchQuery('')
    setSearchWindowMessages(null)
    setQuotedContextActive(false)
    setActiveSearchMessageId('')
    const anchor = returnAnchorRef.current
    returnAnchorRef.current = null
    requestAnimationFrame(() => restoreHistoryPosition(anchor))
  }, [])

  const closeSearch = useCallback(() => {
    setInboxMatchQuery('')
    quoteContextRequestRef.current?.abort()
    quoteContextRequestRef.current = null
    setQuoteNavigationLoading(false)
    searchPagesRef.current = []
    searchSessionRef.current += 1
    searchOpenRef.current = false
    searchRequestRef.current?.abort()
    searchRequestRef.current = null
    setShowSearch(false)
    setSearchQuery('')
    setSearchResult(null)
    setSearchResultIndex(0)
    setSearchTotal(0)
    setSearchLoading(false)
    setSearchError('')
    setActiveSearchMessageId('')
    setSearchWindowMessages(null)
    setQuotedContextActive(false)
    const anchor = returnAnchorRef.current
    returnAnchorRef.current = null
    requestAnimationFrame(() => restoreHistoryPosition(anchor))
  }, [])

  const openSearch = useCallback(() => {
    if (searchOpenRef.current) {
      setShowSearch(true)
      return
    }
    const viewport = messagesContainerRef.current
    searchBottomHeightRef.current = !returnAnchorRef.current && viewport && isConversationAtLatest(viewport) ? viewport.clientHeight : 0
    if (chatId && !returnAnchorRef.current) returnAnchorRef.current = captureConversationAnchor(viewport, chatId)
    searchSessionRef.current += 1
    searchOpenRef.current = true
    setShowSearch(true)
  }, [chatId])

  const toggleSearch = useCallback(() => {
    if (searchOpenRef.current) closeSearch()
    else openSearch()
  }, [closeSearch, openSearch])

  const clearMessageSelection = useCallback((consumeHistory = true) => {
    selectedMessageRef.current = null
    setSelectedMessage(null)
    setShowSelectionMenu(false)
    if (typeof window === 'undefined' || !selectionHistoryActiveRef.current) return
    selectionHistoryActiveRef.current = false
    const state = window.history.state
    if (!state?.__clarinMessageSelection) return
    if (consumeHistory) {
      window.history.back()
      return
    }
    const { __clarinMessageSelection: _selectionMarker, ...rest } = state
    window.history.replaceState(rest, '')
  }, [])

  const selectMessage = useCallback((message: Message) => {
    if (!touchKeyboard || message.is_revoked || message.id.startsWith('optimistic-')) return
    if (!selectionHistoryActiveRef.current && typeof window !== 'undefined') {
      const currentState = typeof window.history.state === 'object' && window.history.state ? window.history.state : {}
      window.history.pushState({ ...currentState, __clarinMessageSelection: true }, '')
      selectionHistoryActiveRef.current = true
    }
    selectedMessageRef.current = message
    setSelectedMessage(message)
    setShowSelectionMenu(true)
    setShowHeaderMenu(false)
    setShowAttachments(false)
    setActivePopup(null)
  }, [touchKeyboard])

  useAccessibleDialog(showSelectionMenu && !suspended, selectionSheetRef, () => clearMessageSelection())

  useEffect(() => {
    const handlePopState = (event: PopStateEvent) => {
      if (accessoryHistoryActiveRef.current && !event.state?.__clarinComposerAccessory) {
        accessoryHistoryActiveRef.current = false
        closedAccessoryHistoryActiveRef.current = false
        setActivePopup(null)
        setMobileAccessoryReady(false)
        return
      }
      if (closedAccessoryHistoryActiveRef.current && !event.state?.__clarinComposerAccessoryClosed) {
        closedAccessoryHistoryActiveRef.current = false
        window.setTimeout(() => window.history.back(), 0)
        return
      }
      if (!selectionHistoryActiveRef.current || event.state?.__clarinMessageSelection) return
      selectionHistoryActiveRef.current = false
      selectedMessageRef.current = null
      setSelectedMessage(null)
      setShowSelectionMenu(false)
    }
    window.addEventListener('popstate', handlePopState)
    return () => window.removeEventListener('popstate', handlePopState)
  }, [])

  useEffect(() => {
    if (touchKeyboard) return
    clearMessageSelection(false)
  }, [clearMessageSelection, touchKeyboard])

  useEffect(() => {
    const current = selectedMessageRef.current
    if (!current) return
    const latest = (searchWindowMessages || messages).find(message => hasSameMessageIdentity(message, current))
    if (!latest) return
    if (latest.is_revoked) {
      clearMessageSelection()
      return
    }
    if (latest !== current) {
      selectedMessageRef.current = latest
      setSelectedMessage(latest)
    }
  }, [clearMessageSelection, messages, searchWindowMessages])

  useEffect(() => {
    clearMessageSelection(false)
    setInfoMessage(null)
    setViewDocument(null)
    setQuickReplyReviewOpen(false)
  }, [chatId, clearMessageSelection])

  useEffect(() => {
    if (isActive) return
    closeSearch()
    setShowHeaderMenu(false)
    setShowAttachments(false)
    setActivePopup(null)
    setShowQuickReply(false)
    setQuickReplyFilter('')
    if (!suspendedRef.current) setShowContactPicker(false)
    setViewImage(null)
    setViewDocument(null)
    if (!suspendedRef.current) setForwardingMsg(null)
    clearMessageSelection(false)
    setInfoMessage(null)
  }, [clearMessageSelection, closeSearch, isActive])

  useEffect(() => {
    const reconcileVisibleConversation = () => {
      const targetChatId = activeChatIdRef.current
      if (!targetChatId || document.visibilityState === 'hidden') return
      void markDisplayedIncomingRead(targetChatId, messagesCacheRef.current.get(targetChatId)?.messages || [])
    }
    document.addEventListener('visibilitychange', reconcileVisibleConversation)
    if (isActive) reconcileVisibleConversation()
    return () => document.removeEventListener('visibilitychange', reconcileVisibleConversation)
  }, [isActive, markDisplayedIncomingRead])

  const scrollMessageIntoView = useCallback((messageIdentity: string) => {
    const epoch = ++navigationEpoch.current
    const target = activeChatIdRef.current
    const current = () => epoch === navigationEpoch.current && target === activeChatIdRef.current
    requestAnimationFrame(() => {
      if (!current()) return
      historyWindow.current?.reveal(messageIdentity, true)
      requestAnimationFrame(() => {
        if (!current()) return
        const rows = messagesContainerRef.current?.querySelectorAll<HTMLElement>('[data-chat-message-id]')
        const element = rows && Array.from(rows).find(item =>
          representsMessage(item, messageIdentity) || item.dataset.whatsappMessageId === messageIdentity)
        const detail = element?.querySelector<HTMLElement>('[data-album-detail]')
        ;(detail ?? element)?.scrollIntoView?.({ behavior: 'auto', block: 'center' })
      })
    })
  }, [])

  const [searchRestoreSequence, setSearchRestoreSequence] = useState(0)
  const restoreSearchConversation = useCallback(() => {
    setSearchWindowMessages(null)
    setQuotedContextActive(false)
    setActiveSearchMessageId('')
    setSearchRestoreSequence(searchRequestSequenceRef.current)
  }, [])
  useLayoutEffect(() => {
    // A frame scheduled from the fetch can run before React replaces the
    // search context. Measure the actual conversation after that commit.
    if (!searchOpenRef.current || searchRequestSequenceRef.current !== searchRestoreSequence) return
    const anchor = returnAnchorRef.current
    const viewport = messagesContainerRef.current
    const originalHeight = searchBottomHeightRef.current
    restoreHistoryPosition(anchor && originalHeight && viewport
      ? { ...anchor, offset: anchor.offset + viewport.clientHeight - originalHeight }
      : anchor)
  }, [searchRestoreSequence, restoreHistoryPosition])

  const revealSearchMessage = useCallback(async (
    targetChatId: string, message: Message, historyOffset: number, cached: boolean,
    signal: AbortSignal, isCurrent: () => boolean,
  ) => {
    const inWindow = searchWindowRef.current?.find(item => hasSameMessageIdentity(item, message))
    const inConversation = !inWindow && messagesCacheRef.current.get(targetChatId)?.messages
      .find(item => hasSameMessageIdentity(item, message))
    let match = message
    if (inWindow) {
      // The mounted projection already includes realtime changes and pending reactions.
      match = inWindow
    } else if (inConversation) {
      if (cached) match = inConversation
      else updateMessages(previous => {
        const [reconciled] = reconcileAuthoritativeMessages(targetChatId, [message], previous)
        return previous.map(item => hasSameMessageIdentity(item, message) ? reconciled : item)
      }, targetChatId)
      setSearchWindowMessages(null)
    } else {
      // Batched searches do not have a history offset per row. Anchor those
      // contexts by stable message ID, independent of new messages arriving.
      const base = `/api/chats/${targetChatId}/messages`
      const byId = `${base}/${encodeURIComponent(message.id)}/context?limit=50`
      const load = async (url: string): Promise<Message[]> => {
        const response = await chatRequest(url, {
          headers: { Authorization: `Bearer ${localStorage.getItem('token')}` }, signal,
        })
        const data = await response.json().catch(() => ({}))
        if (!response.ok || !data.success || !Array.isArray(data.messages)) throw new Error('No se pudo abrir el mensaje encontrado.')
        return data.messages
      }
      const useOffset = Number.isInteger(historyOffset) && historyOffset >= 0
      let context = await load(useOffset ? `${base}?limit=50&offset=${Math.max(0, historyOffset - 25)}` : byId)
      if (!isCurrent()) return
      if (useOffset && !context.some(item => hasSameMessageIdentity(item, message))) {
        context = await load(byId)
        if (!isCurrent()) return
      }
      const target = context.find(item => hasSameMessageIdentity(item, message))
      if (!target) throw new Error('El mensaje encontrado ya no está disponible.')
      match = target
      setSearchWindowMessages(previous => mergeSearchWindow(
        previous, reconcileAuthoritativeMessages(targetChatId, context, previous || []), target,
      ))
    }
    setActiveSearchMessageId(match.id)
    setSearchResult(previous => reconcileAuthoritativeMessages(targetChatId, [match], previous ? [previous] : [])[0])
    requestAnimationFrame(() => {
      if (isCurrent()) scrollMessageIntoView(match.id)
    })
  }, [chatRequest, reconcileAuthoritativeMessages, scrollMessageIntoView, updateMessages])

  const revealQuotedMessage = useCallback(async (quotedMessageId: string, inboxQuery = '') => {
    if (!chatId || !quotedMessageId) return
    const scope = getAuthScope()
    setInboxMatchQuery(inboxQuery)
    setInboxJumpFailed(false)
    if (inboxQuery) setQuotedContextActive(true)
    quoteContextRequestRef.current?.abort()
    const controller = new AbortController()
    quoteContextRequestRef.current = controller
    const targetChatId = chatId
    if (!returnAnchorRef.current) returnAnchorRef.current = captureConversationAnchor(messagesContainerRef.current, targetChatId)
    setQuoteNavigationLoading(true)
    setComposerFeedback(null)

    const canonicalMessages = messagesCacheRef.current.get(targetChatId)?.messages || []
    const loadedMessage = canonicalMessages.find(item => item.id === quotedMessageId || item.message_id === quotedMessageId)
    if (loadedMessage && !inboxQuery) {
      quoteContextRequestRef.current = null
      setSearchWindowMessages(null)
      setQuotedContextActive(true)
      setActiveSearchMessageId(loadedMessage.id)
      setQuoteNavigationLoading(false)
      scrollMessageIntoView(loadedMessage.id)
      window.setTimeout(() => setActiveSearchMessageId(current => current === loadedMessage.id ? '' : current), 2200)
      return
    }

    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest(`/api/chats/${targetChatId}/messages/${encodeURIComponent(quotedMessageId)}/context?limit=50`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await response.json().catch(() => ({}))
      if (controller.signal.aborted || activeChatIdRef.current !== targetChatId || scope !== getAuthScope() || isAuthIdentityChanging(scope)) return
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo abrir el mensaje.')
      const rawContextMessages = Array.isArray(data.messages)
        ? data.messages as Message[]
        : Array.isArray(data.context?.messages)
          ? data.context.messages as Message[]
          : data.message
            ? [data.message as Message]
            : []
      const targetMessage = rawContextMessages.find(item => item.id === (data.target?.id || quotedMessageId))
        || (!inboxQuery ? rawContextMessages.find(item => item.message_id === quotedMessageId) : undefined)
      if (!targetMessage || (inboxQuery && (targetMessage.is_revoked || targetMessage.is_view_once)) ||
          rawContextMessages.some(item => item.chat_id && item.chat_id !== targetChatId) ||
          !matchesInboxAccount(chatSnapshotRef.current?.account_id || actor?.accountId, ...rawContextMessages)) {
        throw new Error('El mensaje ya no está disponible en esta conversación.')
      }
      setSearchWindowMessages(previous => reconcileAuthoritativeMessages(targetChatId, rawContextMessages, previous || []))
      setQuotedContextActive(true)
      setActiveSearchMessageId(targetMessage.id)
      scrollMessageIntoView(targetMessage.id)
    } catch (error) {
      if (!controller.signal.aborted && (error as Error).name !== 'AbortError' && activeChatIdRef.current === targetChatId && scope === getAuthScope()) {
        if (inboxQuery) setInboxJumpFailed(true)
        setComposerFeedback({ kind: 'error', message: error instanceof Error ? error.message : 'No se pudo abrir el mensaje respondido.' })
      }
    } finally {
      if (quoteContextRequestRef.current === controller) quoteContextRequestRef.current = null
      if (!controller.signal.aborted && activeChatIdRef.current === targetChatId) setQuoteNavigationLoading(false)
    }
  }, [chatId, actor?.accountId, reconcileAuthoritativeMessages, scrollMessageIntoView])
  const jumpToInboxResult = useStableCallback(revealQuotedMessage)

  const fetchSearchResult = useCallback(async (query: string, index: number) => {
    if (!chatId || Array.from(query).length < 2 || !searchOpenRef.current || suspendedRef.current) return
    searchRequestRef.current?.abort()
    quoteContextRequestRef.current?.abort()
    setQuoteNavigationLoading(false)
    setQuotedContextActive(false)
    const controller = new AbortController()
    const session = searchSessionRef.current
    const requestSequence = ++searchRequestSequenceRef.current
    const scope = getAuthScope()
    searchRequestRef.current = controller
    const isCurrent = () => (
      searchOpenRef.current && activeChatIdRef.current === chatId && !suspendedRef.current
      && searchSessionRef.current === session && searchRequestSequenceRef.current === requestSequence
      && getAuthScope() === scope && !isAuthIdentityChanging(scope) && !controller.signal.aborted
    )
    setSearchLoading(true)
    setSearchError('')
    try {
      let page = searchPagesRef.current.find(row => index >= row.offset && index < row.offset + row.messages.length)
      const cached = Boolean(page)
      if (!page) {
        const offset = Math.floor(index / SEARCH_PAGE_SIZE) * SEARCH_PAGE_SIZE
        const params = new URLSearchParams({ q: query, limit: String(SEARCH_PAGE_SIZE), offset: String(offset) })
        const response = await chatRequest(`/api/chats/${chatId}/messages/search?${params}`, {
          headers: { Authorization: `Bearer ${localStorage.getItem('token')}` },
          signal: controller.signal,
        })
        const data = await response.json().catch(() => ({}))
        if (!isCurrent()) return
        if (!response.ok || !data.success || !Array.isArray(data.messages)) throw new Error('No se pudo buscar en la conversación.')
        page = { offset, total: Number(data.total) || 0, messages: data.messages, historyOffset: Number(data.history_offset) }
        searchPagesRef.current = rememberSearchPage(searchPagesRef.current, page)
      }
      const result = page.messages[index - page.offset]
      if (!result || !page.total) {
        setSearchTotal(0)
        setSearchResult(null)
        setSearchResultIndex(0)
        restoreSearchConversation()
        if (page.total > 0) {
          searchPagesRef.current = []
          setSearchError('Los resultados cambiaron. Vuelve a buscar.')
        }
        return
      }
      setSearchTotal(page.total)
      setSearchResultIndex(index)
      await revealSearchMessage(chatId, result, page.historyOffset, cached, controller.signal, isCurrent)
    } catch (error) {
      if ((error as Error).name !== 'AbortError' && isCurrent()) {
        setSearchError(error instanceof TypeError ? 'No se pudo conectar. Revisa tu conexión.' : (error as Error).message)
        setSearchResult(null)
        setSearchTotal(0)
        setSearchResultIndex(index)
        searchPagesRef.current = []
        restoreSearchConversation()
      }
    } finally {
      if (searchRequestRef.current === controller) {
        searchRequestRef.current = null
        if (isCurrent()) setSearchLoading(false)
      }
    }
  }, [chatId, chatRequest, restoreSearchConversation, revealSearchMessage])

  useEffect(() => {
    if (!showSearch || suspended) return
    searchRequestSequenceRef.current += 1
    searchRequestRef.current?.abort()
    searchRequestRef.current = null
    searchPagesRef.current = []
    setSearchError('')
    const query = searchQuery.trim()
    if (Array.from(query).length < 2 || Array.from(query).length > 100) {
      setSearchLoading(false)
      setSearchResult(null)
      setSearchTotal(0)
      setSearchResultIndex(0)
      restoreSearchConversation()
      return
    }
    setSearchLoading(true)
    const timer = window.setTimeout(() => void fetchSearchResult(query, 0), SEARCH_DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [fetchSearchResult, restoreSearchConversation, searchQuery, showSearch, suspended])

  useEffect(() => {
    quoteContextRequestRef.current?.abort()
    quoteContextRequestRef.current = null
    setQuoteNavigationLoading(false)
    closeSearch()
    setShowHeaderMenu(false)
    lastInboxTarget.current = messageTarget
    if (messageTarget && messageTarget.chat_id === chatId) {
      void jumpToInboxResult(messageTarget.id, messageTarget.query)
    }
  }, [chatId, closeSearch, messageTarget, jumpToInboxResult])

  useEffect(() => {
    if (!showSearch || suspended || activePopup || showHeaderMenu || showQuickReply || showSelectionMenu) return
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || event.isComposing || chatViewerOwnsEscape()) return
      event.preventDefault()
      event.stopPropagation()
      closeSearch()
    }
    window.addEventListener('keydown', handleEscape, true)
    return () => window.removeEventListener('keydown', handleEscape, true)
  }, [activePopup, closeSearch, showHeaderMenu, showQuickReply, showSearch, showSelectionMenu, suspended])

  useEffect(() => () => {
    searchRequestRef.current?.abort()
    quoteContextRequestRef.current?.abort()
    chatDetailsRequestRef.current?.abort()
    deviceRefreshRequestRef.current?.abort()
  }, [])

  useEffect(() => {
    if (suspended || (!showHeaderMenu && !showSelectionMenu)) return
    const closeHeaderMenu = () => setShowHeaderMenu(false)
    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      const ownOverlays = showSelectionMenu
        ? new Set(['selection-backdrop', 'selection-menu'])
        : new Set(['conversation-menu'])
      const nestedOverlayOpen = Array.from(document.querySelectorAll<HTMLElement>('[data-chat-overlay]:not([data-group-private-chat])'))
        .some(element => !element.closest('[hidden], [inert]') && !ownOverlays.has(element.dataset.chatOverlay || ''))
      if (nestedOverlayOpen) return
      event.preventDefault()
      event.stopPropagation()
      event.stopImmediatePropagation()
      if (showSelectionMenu) {
        clearMessageSelection()
        requestAnimationFrame(() => { if (!suspendedRef.current) selectionMenuTriggerRef.current?.focus() })
        return
      }
      closeHeaderMenu()
      requestAnimationFrame(() => { if (!suspendedRef.current) headerMenuTriggerRef.current?.focus() })
    }
    if (showHeaderMenu) document.addEventListener('pointerdown', closeHeaderMenu)
    document.addEventListener('keydown', handleKeyDown, true)
    return () => {
      if (showHeaderMenu) document.removeEventListener('pointerdown', closeHeaderMenu)
      document.removeEventListener('keydown', handleKeyDown, true)
    }
  }, [showHeaderMenu, showSelectionMenu, suspended])

  const releaseRetryableMedia = useCallback((tempId: string, canonicalMediaUrl?: string) => {
    const media = mediaRetryRef.current.get(tempId)
    const nextUrl = canonicalMediaUrl || media?.uploadedMediaUrl
    if (media?.previewUrl) {
      // An image opened while uploading keeps the same viewer session after send.
      setViewImage(current => current === media.previewUrl ? nextUrl || null : current)
      URL.revokeObjectURL(media.previewUrl)
    }
    mediaRetryRef.current.delete(tempId)
    if (media?.uncertain) setComposerFeedback(current => current?.message === MEDIA_SEND_UNCERTAIN_MESSAGE ? null : current)
  }, [])

  const updateMessagesForChat = useCallback((targetChatId: string, updater: (prev: Message[]) => Message[]) => {
    if (activeChatIdRef.current === targetChatId) {
      updateMessages(updater, targetChatId)
      return
    }

    const cached = messagesCacheRef.current.get(targetChatId)
    if (!cached) return
    messagesCacheRef.current.set(targetChatId, {
      ...cached,
      messages: orderChatMessages(updater(cached.messages)),
    })
  }, [updateMessages])

  const onSendChange = useStableCallback<ConstructorParameters<typeof ChatSendQueue>[0]>((item, state, canonical, detail) => {
    const { target, tempId } = item
    if (!sendActorIsCurrent(target)) return
    const media = mediaRetryRef.current.get(tempId)
    if (media && state === 'queued') return // Inserted in one ordered batch.
    if (state === 'confirmed' && canonical) {
      if (item.quick) completedQuickOperations.current.add(item.operationId)
      updateMessagesForChat(target.chatId, rows => reconcileOptimisticMessage(rows, tempId, canonical))
      if (media && activeChatIdRef.current === target.chatId) setViewImageId(current => current === tempId ? canonical.id : current)
      releaseRetryableMedia(tempId, canonical.media_url)
    } else if (state === 'discarded' || (state === 'cancelled' && media)) {
      media?.photo?.cancel()
      updateMessagesForChat(target.chatId, rows => rows.filter(row => row.id !== tempId))
      releaseRetryableMedia(tempId)
    } else {
      const failed = state === 'failed' || state === 'cancelled'
      const phase = state === 'queued' || state === 'uploading' || state === 'uncertain' || state === 'sending' ? state : undefined
      if (media && phase === 'uncertain') media.uncertain = true
      updateMessagesForChat(target.chatId, rows => rows.map(row => row.id === tempId ? {
        ...row, status: failed ? 'failed' : 'sending', send_phase: phase,
      } : row))
    }
    if (activeChatIdRef.current !== target.chatId) return
    if (detail) setComposerFeedback({
      kind: state === 'uncertain' ? 'info' : 'error',
      message: state === 'uncertain' && media ? MEDIA_SEND_UNCERTAIN_MESSAGE : detail,
      sendId: tempId,
    })
    else setComposerFeedback(previous => previous?.sendId === tempId ? null : previous)
  })
  if (!sendQueueRef.current) sendQueueRef.current = new ChatSendQueue(onSendChange)
  const sendQueue = sendQueueRef.current
  useLayoutEffect(() => {
    const invalidate = () => sendQueue.cancel(target => !sendActorIsCurrent(target), true)
    const unsubscribe = subscribeAuthScope(invalidate)
    const warn = (event: BeforeUnloadEvent) => {
      if (!sendQueue.pending && !preparingDraft.current) return
      event.preventDefault()
      event.returnValue = true
    }
    window.addEventListener('beforeunload', warn)
    return () => {
      window.removeEventListener('beforeunload', warn)
      unsubscribe()
      sendQueue.cancel(() => true, true)
    }
  }, [sendQueue])
  useLayoutEffect(() => {
    if (!chatId) return
    sendQueue.cancel(target => target.chatId === chatId && (
      target.senderSession !== explicitSenderSession || Boolean(deviceId && target.deviceId !== deviceId)
      || Boolean(canonicalDevice && deviceId && target.phone !== chatSenderPhone(canonicalDevice))
      || Boolean(chat?.id === chatId && (chat.jid !== target.jid || (chat.account_id && target.accountId !== chat.account_id)
        || chat.binding_state === 'conflict' || chat.binding_state === 'pending' || bindingRevision(chat) > target.revision))
    ))
  }, [sendQueue, chatId, explicitSenderSession, deviceId, canonicalDevice, chat])

  const liveTarget: SendTarget | null = actor && chat && chatId && chat.id === chatId && deviceId && !effectiveReadOnly
    && (!chat.account_id || actor.accountId === chat.account_id) && (!chat.device_id || chat.device_id === deviceId)
    ? { ...actor, chatId, deviceId, jid: chat.jid, phone: chatSenderPhone(canonicalDevice), senderSession: explicitSenderSession, revision: bindingRevision(chat) }
    : null
  const currentShare = statusDraft && (messages.find(m => m.id === statusDraft.message.id)
    || searchWindowMessages?.find(m => m.id === statusDraft.message.id))
  const showStatusDraft = Boolean(statusDraft && currentShare && liveTarget && canonicalDevice && chat && isActive
    && sameSendTarget(statusDraft.actor, liveTarget) && sendActorIsCurrent(statusDraft.actor)
    && statusDraftCurrent(statusDraft, canonicalDevice, chat, currentShare))
  useLayoutEffect(() => {
    if (statusDraft && !showStatusDraft) setStatusDraft(null)
  }, [statusDraft, showStatusDraft])

  // An unfinished recording belongs to one opening of this exact conversation.
  // Never restore it after navigating away, switching sessions or losing access.
  const recording = Boolean(voiceTarget && liveTarget && isActive && !participantChatActive &&
    sameSendTarget(voiceTarget, liveTarget) && sendActorIsCurrent(voiceTarget))
  useLayoutEffect(() => {
    if (voiceTarget && !recording) setVoiceTarget(null)
  }, [recording, voiceTarget])

  const captureSendTarget = (count = 1): SendTarget | null => {
    if (preparingDraft.current && count > 0) {
      setComposerFeedback({ kind: 'info', message: 'Aún estamos preparando las fotos. Tu texto se conserva.' })
      return null
    }
    if (!chat || !chatId || activeChatIdRef.current !== chatId || chat.id !== chatId || !deviceId || effectiveReadOnly || suspendedRef.current) return null
    if (!liveTarget || !sendActorIsCurrent(liveTarget)) {
      setComposerFeedback({ kind: 'error', message: 'No pudimos validar tu sesión para enviar. Conservamos tu borrador. Vuelve a intentarlo.' })
      revalidateSendActor()
      return null
    }
    if (!sendQueue.canEnqueue(liveTarget, count)) {
      setComposerFeedback({ kind: 'error', message: 'Revisa los envíos pendientes de este chat antes de continuar. Conservamos tu borrador.' })
      return null
    }
    return liveTarget
  }

  const applyMessageProjectionToChat = useCallback((targetChatId: string, patch: (projection: Message[]) => Message[], requestScope: string) => {
    const scopeIsCurrent = () => getAuthScope() === requestScope && !isAuthIdentityChanging(requestScope)
    if (!scopeIsCurrent()) return
    if (activeChatIdRef.current !== targetChatId) {
      const cached = messagesCacheRef.current.get(targetChatId)
      if (cached) {
        const next = patch(cached.messages)
        if (next !== cached.messages) messagesCacheRef.current.set(targetChatId, { ...cached, messages: orderChatMessages(next) })
      }
      return
    }
    const projectionIsCurrent = () => scopeIsCurrent() && activeChatIdRef.current === targetChatId
    setMessages(previous => {
      if (!projectionIsCurrent()) return previous
      const patched = patch(previous)
      if (patched === previous) return previous
      const next = orderChatMessages(patched)
      cacheMessages(targetChatId, next)
      return next
    })
    setSearchWindowMessages(previous => projectionIsCurrent() && previous ? patch(previous) : previous)
    setSearchResult(previous => projectionIsCurrent() && previous ? patch([previous])[0] : previous)
  }, [cacheMessages])

  const applyCanonicalMessageToChat = useCallback((targetChatId: string, canonical: Message, requestScope: string) => {
    if (getAuthScope() !== requestScope || isAuthIdentityChanging(requestScope)) return
    reconcileReactionSnapshotBaseline(targetChatId, canonical.message_id, canonical.reactions)
    applyMessageProjectionToChat(targetChatId, projection => mergeCanonicalMessageProjection(
      projection,
      canonical,
      Boolean(reactionQueuesRef.current.get(reactionQueueKey(targetChatId, canonical.message_id))?.inFlight),
    ), requestScope)
  }, [applyMessageProjectionToChat, reconcileReactionSnapshotBaseline])

  const updateReactionProjectionsForChat = useCallback((
    targetChatId: string,
    targetMessageId: string,
    updater: NonNullable<Message['reactions']> | ((reactions: Message['reactions']) => NonNullable<Message['reactions']>),
  ) => {
    const updateProjection = (projection: Message[]) => updateMessageReactionProjection(
      projection,
      targetMessageId,
      updater,
    )
    updateMessagesForChat(targetChatId, updateProjection)
    if (activeChatIdRef.current !== targetChatId) return
    setSearchWindowMessages(previous => previous ? updateProjection(previous) : previous)
    setSearchResult(previous => previous
      ? updateProjection([previous])[0]
      : previous)
  }, [updateMessagesForChat])

  const loadSavedStickers = useCallback(async () => {
    if (savingStickerUrlsRef.current.size > 0) return

    savedStickersRequestRef.current?.abort()
    const controller = new AbortController()
    savedStickersRequestRef.current = controller
    setSavedStickersLoading(true)
    setSavedStickersError(null)

    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest('/api/stickers/saved', {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await response.json().catch(() => ({})) as StickerListResponse
      if (!response.ok || !data.success) {
        throw new Error(data.error || 'No se pudieron cargar los stickers favoritos.')
      }
      const nextStickers = normalizeStickerUrls(data.stickers)
      savedStickersRef.current = nextStickers
      setSavedStickers(nextStickers)
    } catch (error) {
      if (controller.signal.aborted) return
      setSavedStickersError(error instanceof Error ? error.message : 'No se pudieron cargar los stickers favoritos.')
    } finally {
      if (savedStickersRequestRef.current === controller) {
        savedStickersRequestRef.current = null
        setSavedStickersLoading(false)
      }
    }
  }, [])

  const handleToggleSavedSticker = useCallback(async (url: string) => {
    if (suspendedRef.current) return
    if (!url) return
    const identity = chatMediaIdentity(url)
    if (savingStickerUrlsRef.current.has(identity)) return

    const wasSaved = savedStickersRef.current.includes(identity)
    const nextStickers = wasSaved
      ? savedStickersRef.current.filter(item => item !== identity)
      : [identity, ...savedStickersRef.current]

    savedStickersRef.current = nextStickers
    setSavedStickers(nextStickers)
    savingStickerUrlsRef.current = new Set(savingStickerUrlsRef.current).add(identity)
    setSavingStickerUrls(new Set(savingStickerUrlsRef.current))
    setSavedStickersError(null)

    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest('/api/stickers/saved', {
        method: wasSaved ? 'DELETE' : 'POST',
        headers: { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ media_url: url }),
      })
      const data = await response.json().catch(() => ({})) as { success?: boolean; error?: string; media_url?: string }
      if (!response.ok || !data.success) {
        throw new Error(data.error || (wasSaved ? 'No se pudo quitar el sticker.' : 'No se pudo guardar el sticker.'))
      }
      setComposerFeedback({
        kind: 'info',
        message: wasSaved ? 'Sticker quitado de favoritos.' : 'Sticker guardado en favoritos.',
      })
    } catch (error) {
      const rolledBack = wasSaved
        ? [identity, ...savedStickersRef.current.filter(item => item !== identity)]
        : savedStickersRef.current.filter(item => item !== identity)
      savedStickersRef.current = rolledBack
      setSavedStickers(rolledBack)
      setComposerFeedback({
        kind: 'error',
        message: error instanceof Error ? error.message : 'No se pudo actualizar el sticker favorito.',
      })
    } finally {
      const nextPending = new Set(savingStickerUrlsRef.current)
      nextPending.delete(identity)
      savingStickerUrlsRef.current = nextPending
      setSavingStickerUrls(new Set(nextPending))
    }
  }, [])

  useLayoutEffect(() => {
    attachmentDraftRef.current = attachmentDraft
  }, [attachmentDraft])

  // The editor synchronizes its content in its own layout effect. Restore the
  // selection in that same commit, before the user can type another character.
  useLayoutEffect(() => {
    const pending = captionSelection.current
    if (!pending) return
    captionSelection.current = null
    if (suspended || effectiveReadOnly || pending.chatId !== chatId ||
      pending.itemId !== selectedAttachment?.id || pending.text !== selectedAttachment.caption) return
    const end = pending.text.length
    captionInputRef.current?.setSelection?.({ start: end, end })
  }, [chatId, effectiveReadOnly, selectedAttachment, showQuickReply, suspended])

  useLayoutEffect(() => {
    setDropActive(false)
    setStagedPhotos([])
    preparingDraft.current = null
  }, [chatId, explicitSenderSession, suspended])

  useEffect(() => {
    if (!effectiveReadOnly) return
    setActivePopup(null)
    setShowAttachments(false)
    if (!suspendedRef.current) setShowContactPicker(false)
    // A temporary channel validation disables sending; it must not discard drafts.
  }, [effectiveReadOnly])

  useEffect(() => {
    void loadSavedStickers()
  }, [loadSavedStickers])

  useEffect(() => {
    if (!composerFeedback) return
    const timer = window.setTimeout(() => setComposerFeedback(null), 6000)
    return () => window.clearTimeout(timer)
  }, [composerFeedback])

  useEffect(() => {
    mediaMountedRef.current = true
    return () => {
      mediaMountedRef.current = false
      savedStickersRequestRef.current?.abort()
      const drafts = [...draftCacheRef.current.values(), ...[...continuityAlternativesRef.current.values(), alternativesRef.current].flat().map(row => row.draft)]
      const items = new Set([...drafts.flatMap(draft => draft.attachment?.items || []), ...(attachmentDraftRef.current?.items || [])])
      items.forEach(releaseAttachment)
      mediaRetryRef.current.forEach(media => {
        media.photo?.cancel()
        if (media.previewUrl) URL.revokeObjectURL(media.previewUrl)
      })
      mediaRetryRef.current.clear()
    }
  }, [])

  // Helper: send typing/composing presence to recipient
  const sendPresence = useCallback((composing: boolean, media: string = '') => {
    if (suspendedRef.current) return
    if (!chat || !deviceId) return
    const token = localStorage.getItem('token')
    chatRequest('/api/messages/typing', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ device_id: deviceId, to: chat.jid, composing, media })
    }).catch(() => {})
  }, [chat, deviceId])

  useEffect(() => {
    if (previousChatIdRef.current === chatId) return
    previousChatIdRef.current = chatId

    if (typingPauseTimeoutRef.current) clearTimeout(typingPauseTimeoutRef.current)

    sendPresence(false)
    lastTypingSentRef.current = 0
    setEditingMsg(null)
    setShowQuickReply(false)
    setQuickReplyFilter('')
    setActivePopup(null)
    setShowAttachments(false)
    setSendingMessage(Boolean(chatId && sendingChatsRef.current.has(chatId)))
    setComposerFeedback(null)
    messageSendSequenceRef.current += 1
    activeMessageSendRef.current = null
    // The restored values own the editors. Imperative clearing can run after
    // the child's value effect and erase an otherwise preserved draft.
  }, [chatId, sendPresence])

  const handleRequestHistorySync = () => {
    if (suspendedRef.current || !chatId || !deviceId || historyDisabled) return
    return recoverHistory({ chatId: chat?.id || chatId, deviceId, accountId: chat?.account_id }, chatRequest)
  }

  const loadQuickReplies = useCallback(async ({ query, cursor = '', append = false }: { query: string; cursor?: string; append?: boolean }) => {
    quickReplyRequestRef.current?.abort()
    const controller = new AbortController()
    quickReplyRequestRef.current = controller
    const generation = ++quickReplyRequestGenerationRef.current
    if (append) setQuickReplyLoadingMore(true)
    else setQuickReplyLoading(true)
    setQuickReplyError('')
    try {
      const params = new URLSearchParams({ limit: String(QUICK_REPLY_PAGE_SIZE), kind: 'all' })
      if (query) params.set('query', query)
      if (cursor) params.set('cursor', cursor)
      const token = localStorage.getItem('token')
      const response = await chatRequest(`/api/quick-replies?${params.toString()}`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await response.json().catch(() => ({})) as Partial<QuickReplyPage>
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudieron cargar las respuestas rápidas.')
      if (controller.signal.aborted || generation !== quickReplyRequestGenerationRef.current) return
      const incoming = Array.isArray(data.quick_replies) ? data.quick_replies : []
      if (!query) quickReplyDefaultReadyRef.current = true
      setQuickReplyPage(previous => {
        const next = {
          replies: append ? mergeQuickReplyPages(previous.replies, incoming) : mergeQuickReplyPages([], incoming),
          total: typeof data.total === 'number' ? data.total : incoming.length,
          hasMore: Boolean(data.has_more),
          nextCursor: data.next_cursor || '',
        }
        if (!query) quickReplyDefaultPageRef.current = next
        return next
      })
    } catch (error) {
      if (controller.signal.aborted) return
      setQuickReplyError(error instanceof Error ? error.message : 'No se pudieron cargar las respuestas rápidas.')
    } finally {
      if (quickReplyRequestRef.current === controller) quickReplyRequestRef.current = null
      if (generation === quickReplyRequestGenerationRef.current) {
        setQuickReplyLoading(false)
        setQuickReplyLoadingMore(false)
      }
    }
  }, [])

  useEffect(() => {
    quickReplySettledQueryRef.current = ''
    void loadQuickReplies({ query: '' })
    return () => quickReplyRequestRef.current?.abort()
  }, [loadQuickReplies])

  useEffect(() => {
    if (!showQuickReply) return
    if (!quickReplyFilter) {
      // The toolbar can be opened before the initial catalogue arrives.
      if (!quickReplySettledQueryRef.current && quickReplyRequestRef.current && !quickReplyRequestRef.current.signal.aborted) return
      quickReplySettledQueryRef.current = ''
      if (!quickReplyDefaultReadyRef.current) {
        void loadQuickReplies({ query: '' })
        return
      }
      quickReplyRequestRef.current?.abort()
      setQuickReplyPage(quickReplyDefaultPageRef.current)
      setQuickReplyLoading(false)
      setQuickReplyLoadingMore(false)
      setQuickReplyError('')
      return
    }
    quickReplyRequestRef.current?.abort()
    setQuickReplyLoading(true)
    setQuickReplyError('')
    const timer = window.setTimeout(() => {
      quickReplySettledQueryRef.current = quickReplyFilter
      void loadQuickReplies({ query: quickReplyFilter })
    }, SEARCH_DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [loadQuickReplies, quickReplyFilter, showQuickReply])

  useLayoutEffect(() => {
    // Inbox badges and previews update independently. Never replay history
    // or reset pagination when only the selected row metadata changed.
    if (initialChat?.id === chatId && initialChat) reconcileChatSnapshot(initialChat)
  }, [initialChat, chatId, reconcileChatSnapshot])

  useLayoutEffect(() => {
    activeChatIdRef.current = chatId
    navigationEpoch.current++
    pendingPrepend.current = null
    setHistoryError('')
    chatDetailsRequestRef.current?.abort()
    chatDetailsRequestSequenceRef.current += 1
    deviceRefreshRequestRef.current?.abort()
    deviceRefreshRequestSequenceRef.current += 1
    setCanonicalDevice(device && (!initialDeviceId || device.id === initialDeviceId) ? device : null)
    setValidatedDeviceChatId(null)
    setValidatedSenderSession(explicitSenderSession)
    setDeviceValidationState(chatId ? 'validating' : 'ready')
    if (!continuitySourceRef.current) { isNearBottomRef.current = true; setIsFollowingLatest(true); setPendingLatestMessages(0) }
    loadingMoreRef.current = false
    setLoadingMore(false)
    if (chatId) {
      const cached = messagesCacheRef.current.get(chatId)
      if (cached) {
        if (!initialChat || initialChat.id !== chatId) setChat(null)
        setMessages(cached.messages)
        setHasMoreMessages(cached.hasMore)
        if (continuityAnchorRef.current) { const anchor = continuityAnchorRef.current; continuityAnchorRef.current = null; requestAnimationFrame(() => restoreHistoryPosition(anchor)) }
        else scrollToBottom()
      } else {
        setChat(initialChat && initialChat.id === chatId ? initialChat : null)
        setMessages([])
        setHasMoreMessages(true)
      }
      fetchChatDetails(chatId)
    } else {
      setChat(null)
      setMessages([])
      setHasMoreMessages(true)
    }
    return () => {
      chatDetailsRequestRef.current?.abort()
      olderRequest.current?.abort()
      deviceRefreshRequestRef.current?.abort()
    }
    // Read counters, previews and shared sender changes are not a new session.
    // A new chat or deliberate sender confirmation may replace its pinned sender.
    // Draft ownership remains chat-scoped and survives this revalidation.
  }, [chatId, explicitSenderSession])

  useEffect(() => {
    if (!chatId || !initialChat || !verifiedChatContinuity(initialChat, { id: pinnedSenderRef.current.chatId || chatId, account_id: pinnedSenderRef.current.accountId, jid: pinnedSenderRef.current.jid || initialChat.jid, binding_revision: pinnedSenderRef.current.bindingRevision })
      || bindingRevision(initialChat) <= (pinnedSenderRef.current.bindingRevision || 0)) return
    const focused = document.activeElement
    continuityFocusRef.current = Boolean(focused instanceof HTMLElement && panelRef.current?.contains(focused) && focused.closest('textarea,input,[contenteditable="true"]'))
    cancelPreparedSends(); setDeviceValidationState('validating'); void refreshCanonicalDevice(chatId)
  }, [chatId, initialChat?.device_id, initialChat?.binding_revision, initialChat?.binding_state])

  function acceptCanonicalSender(next: Device | null, snapshot: Chat = chatSnapshotRef.current!) {
    if (bindingRevision(snapshot) < (pinnedSenderRef.current.bindingRevision || 0)) return
    setValidatedSenderSession(explicitSenderSession)
    const validation = validatePinnedChatSender(pinnedSenderRef.current, next, snapshot)
    if (validation === 'changed') {
      cancelPreparedSends()
      setDeviceValidationState('changed')
      return
    }
    const continuityChanged = snapshot?.binding_state === 'verified_continuity' && (pinnedSenderRef.current.chatId !== snapshot.id || pinnedSenderRef.current.deviceId !== next?.id || bindingRevision(snapshot) > (pinnedSenderRef.current.bindingRevision || 0))
    if (continuityChanged) {
      cancelPreparedSends()
      setForwardingMsg(null)
      setComposerFeedback({ kind: 'info', message: CONTINUITY_ACCEPTED_MESSAGE })
    }
    if (next?.id) pinnedSenderRef.current.deviceId = next.id
    if (snapshot) { pinnedSenderRef.current.chatId = snapshot.id; pinnedSenderRef.current.bindingRevision = bindingRevision(snapshot); pinnedSenderRef.current.accountId = snapshot.account_id; pinnedSenderRef.current.jid = snapshot.jid }
    senderDeviceRef.current = next?.id
    if (continuityChanged) personalPins.remapContinuity(snapshot)
    if (!pinnedSenderRef.current.phone && next?.phone) pinnedSenderRef.current.phone = chatSenderPhone(next)
    setCanonicalDevice(next)
    setDeviceValidationState('ready')
    if (continuityFocusRef.current) { continuityFocusRef.current = false; requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() }) }
  }

  // A list refresh can discover a reconnection missed while the socket was down.
  // Recheck once per transition. The list itself never authorizes a send.
  const previousLine = useRef({chatId, id:device?.id, status:device?.status})
  useEffect(() => {
    const previous = previousLine.current
    previousLine.current = {chatId,id:device?.id,status:device?.status}
    if (!chatId || previous.chatId !== chatId || device?.status !== 'connected' ||
      device.id !== pinnedSenderRef.current.deviceId || (previous.id === device.id && previous.status === 'connected') ||
      deviceRefreshRequestRef.current || (canonicalDevice?.status === 'connected' && activeDeviceValidationState === 'ready')) return
    void refreshCanonicalDevice(chatId)
  },[chatId,device?.id,device?.status])

  async function refreshCanonicalDevice(targetChatId: string) {
    deviceRefreshRequestRef.current?.abort()
    const controller = new AbortController()
    deviceRefreshRequestRef.current = controller
    const requestSequence = ++deviceRefreshRequestSequenceRef.current
    const scope = getAuthScope()
    const obsolete = () => controller.signal.aborted || requestSequence !== deviceRefreshRequestSequenceRef.current ||
      activeChatIdRef.current !== targetChatId || scope !== getAuthScope() || isAuthIdentityChanging(scope)
    setDeviceValidationState('validating')
    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest(`/api/chats/${targetChatId}`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await response.json().catch(() => ({}))
      if (obsolete()) return
      if (!response.ok || !data.success || !data.chat ||
        (expectedContactId && data.chat.contact_id !== expectedContactId) ||
        (actor && !matchesInboxAccount(actor.accountId, data.chat, data.device)) ||
        (data.chat.account_id && pinnedSenderRef.current.accountId && data.chat.account_id !== pinnedSenderRef.current.accountId) ||
        (data.chat.id !== targetChatId && !verifiedChatContinuity(data.chat, chatSnapshotRef.current))) {
        throw new Error('No se pudo validar el canal')
      }
      reconcileChatSnapshot(data.chat, data.chat_state)
      acceptCanonicalSender(data.device || null, data.chat)
      setValidatedDeviceChatId(targetChatId)
    } catch (error) {
      if (obsolete()) return
      console.error('Failed to refresh chat device', error)
      setCanonicalDevice(null)
      setValidatedDeviceChatId(targetChatId)
      setDeviceValidationState('error')
    } finally {
      if (deviceRefreshRequestRef.current === controller) deviceRefreshRequestRef.current = null
    }
  }

  useEffect(() => {
    if (!chatId) return

    const eventScope = getAuthScope()
    let wasDisconnected = false
    const unsubscribe = subscribeWebSocket(
      (data: unknown) => {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const msg = data as any
        const eventType = msg.type || msg.event
        const payload = msg.data || msg.message
        if (getAuthScope() !== eventScope || isAuthIdentityChanging(eventScope)) return
        const owner = actor?.accountId || chatSnapshotRef.current?.account_id
        if (owner && [msg.account_id, payload?.account_id, payload?.message?.account_id]
          .some(account => account && account !== owner)) return
        updateTyping(eventScope,owner,eventType,payload)
        if (eventType === 'message_revoked' && payload?.message_id) clearChatMedia(payload.message_id)
        if (eventType === 'chat_deleted' || eventType === 'device_deletion') clearChatMedia()
        if (payload && sendQueue.pending) {
          if (eventType === 'message_send_ack') sendQueue.acknowledge(payload)
          else if (eventType === 'new_message' || eventType === 'message_sent') sendQueue.echo(payload.message || payload)
          else if (eventType === 'message_status') sendQueue.receipt(payload.chat_id, payload.device_id, payload.message_ids, payload.status, payload.timestamp)
          else if (eventType === 'chat_deleted') sendQueue.cancel(target => payload.all === true || payload.chat_ids?.includes(target.chatId))
          else if (eventType === 'chat_sender_changed') sendQueue.cancel(target => payload.chat_id === target.chatId && payload.device_id !== target.deviceId)
          else if (eventType === 'device_deletion' || (eventType === 'device_status' && payload.status && payload.status !== 'connected')) {
            sendQueue.cancel(target => payload.device_id === target.deviceId)
          } else if (eventType === 'chat_continuity_reconciled') {
            const continuity = parseChatContinuityEvent(payload)
            if (continuity) sendQueue.cancel(target => continuity.binding_revision > target.revision
              && (target.chatId === continuity.canonical_chat_id || continuity.alias_chat_ids.includes(target.chatId)))
          }
        }

        if (eventType === 'chat_deleted' && (payload?.all === true || Array.isArray(payload?.chat_ids) && payload.chat_ids.includes(chatId))) {
          activeChatIdRef.current = null
          chatDetailsRequestRef.current?.abort()
          deviceRefreshRequestRef.current?.abort()
          messagesCacheRef.current.delete(chatId)
          draftCacheRef.current.delete(chatId)
          setMessages([])
          setChat(null)
          setLoading(false)
          onClose?.()
        } else if (eventType === 'quick_reply_update' && payload) {
          const quickReplyPayload = payload as QuickReplyRealtimePayload
          const defaultReconciled = reconcileQuickReplyRealtime(
            quickReplyDefaultPageRef.current.replies,
            quickReplyDefaultPageRef.current.total,
            quickReplyPayload,
            '',
            'all',
          )
          quickReplyDefaultPageRef.current = {
            ...quickReplyDefaultPageRef.current,
            replies: defaultReconciled.replies,
            total: defaultReconciled.total,
          }
          setQuickReplyPage(previous => {
            const reconciled = reconcileQuickReplyRealtime(
              previous.replies,
              previous.total,
              quickReplyPayload,
              quickReplySettledQueryRef.current,
              'all',
            )
            return { ...previous, replies: reconciled.replies, total: reconciled.total }
          })
        } else if (eventType === 'chat_continuity_reconciled') {
          const continuity = parseChatContinuityEvent(payload)
          if (continuity && (continuity.canonical_chat_id === chatId || continuity.alias_chat_ids.includes(chatId)) && continuity.binding_revision > bindingRevision(chat)) {
            const focused = document.activeElement
            continuityFocusRef.current = Boolean(focused instanceof HTMLElement && panelRef.current?.contains(focused) && focused.closest('textarea,input,[contenteditable="true"]'))
            cancelPreparedSends(); setDeviceValidationState('validating'); void refreshCanonicalDevice(chatId)
          }
        } else if (eventType === 'contact_update') {
          const change = contactChange(data)
          const parent = chatSnapshotRef.current?.contact_id
          if (change?.action === 'merged' && parent && (change.contactId === parent || change.removed.includes(parent))) {
            cancelPreparedSends()
            setDeviceValidationState('validating')
            void fetchChatDetails(chatId)
          }
        } else if (eventType === 'chat_sender_changed' && payload?.chat_id === chatId) {
          // A different session may reopen the shared chat through another channel.
          // Revalidate against this session's pinned sender; never adopt the event.
          setDeviceValidationState('validating')
          void refreshCanonicalDevice(chatId)
        } else if (eventType === 'device_deletion' && payload?.device_id === canonicalDevice?.id) {
          const deletion = payload as DeviceDeletionResult
          setCanonicalDevice(previous => previous ? applyDeviceDeletionResult([previous], deletion)[0] || null : null)
          void fetchChatDetails()
        } else if (eventType === 'device_status' && payload?.device_id === pinnedSenderRef.current.deviceId) {
          const nextStatus = typeof payload.status === 'string' ? payload.status : ''
          if (nextStatus && nextStatus !== 'connected') {
            deviceRefreshRequestRef.current?.abort()
            deviceRefreshRequestSequenceRef.current++
            setCanonicalDevice(previous => previous ? {
              ...previous,
              status: nextStatus,
              runtime_capabilities: previous.runtime_capabilities ? {
                ...previous.runtime_capabilities,
                can_start_chat: false,
                can_check_whatsapp: false,
                can_send_reaction: false,
                can_send_sticker: false,
                can_send_animated_sticker: false,
                can_publish_status: false,
                can_publish_status_link: false,
                can_sync_own_status: false,
              } : previous.runtime_capabilities,
            } : previous)
            setValidatedDeviceChatId(chatId)
            setDeviceValidationState('ready')
          } else {
            setDeviceValidationState('validating')
            void refreshCanonicalDevice(chatId)
          }
        } else if ((eventType === 'new_message' || eventType === 'message_sent') && payload) {
          // The actual message object is nested inside payload.message
          const actualMsg = payload.message || payload
          if (messageBelongsToChat({ chatId, jid: chat?.jid, deviceId, provider: canonicalDevice?.provider }, payload, actualMsg)) {
            const actualMessage = actualMsg as Message
            reconcileReactionSnapshotBaseline(chatId, actualMessage.message_id, actualMessage.reactions)
            const shouldFollowMessage = isNearBottomRef.current
            const alreadyKnown = (messagesCacheRef.current.get(chatId)?.messages || []).some(message => hasSameMessageIdentity(message, actualMessage))
            updateMessages(prev => {
              const realAlreadyExists = prev.some(message => hasSameMessageIdentity(message, actualMessage))

              if (realAlreadyExists) {
                return prev.map(message => {
                  if (!hasSameMessageIdentity(message, actualMessage)) return message
                  const pending = Boolean(reactionQueuesRef.current.get(reactionQueueKey(chatId, message.message_id))?.inFlight)
                  return mergeCanonicalMessage(message, actualMessage, pending)
                })
              }
              // Incoming message → always add
              return [...prev, actualMessage]
            })
            if (!actualMessage.is_from_me) void markDisplayedIncomingRead(chatId, [actualMessage])
            if (shouldFollowMessage) scrollToBottom()
            else if (!alreadyKnown) setPendingLatestMessages(current => current + 1)
          }
        } else if ((eventType === 'message_update' || eventType === 'message_updated' || eventType === 'message_media_updated') && payload) {
          const actualMsg = payload.message || payload
          const canonicalMessage = actualMsg as Message
          if (!messageBelongsToChat({ chatId, jid: chat?.jid, deviceId, provider: canonicalDevice?.provider }, payload, canonicalMessage)) return
          applyCanonicalMessageToChat(chatId, canonicalMessage, eventScope)
        } else if (eventType === 'message_status' && payload) {
          // Update message delivery/read status (only upgrade, never downgrade)
          const msgIds: string[] = payload.message_ids || []
          const newStatus: string = payload.status
          const receiptTimestamp = typeof payload.timestamp === 'string' ? payload.timestamp : undefined
          const statusOrder: Record<string, number> = { sending: 0, sent: 1, delivered: 2, read: 3 }
          const newLevel = statusOrder[newStatus] ?? -1
          if (chatId && payload.chat_id === chatId && chat?.device_id && payload.device_id === chat.device_id && msgIds.length > 0 && newLevel >= 0) {
            updateMessages(prev => prev.map(m => {
              if (!m.is_from_me || !msgIds.includes(m.message_id)) return m
              const currentLevel = statusOrder[m.status] ?? -1
              const next: Message = newLevel > currentLevel ? { ...m, status: newStatus } : { ...m }
              if (newStatus === 'delivered' && receiptTimestamp && !next.delivered_at) next.delivered_at = receiptTimestamp
              if (newStatus === 'read' && receiptTimestamp && !next.read_at) next.read_at = receiptTimestamp
              return next
            }))
          }
        } else if (eventType === 'message_link_preview_updated' && payload) {
          const update = payload as LinkPreviewUpdate
          if (messageBelongsToChat({ chatId, jid: chat?.jid, deviceId, provider: canonicalDevice?.provider }, update, {})
            && typeof update.body_snapshot === 'string' && typeof update.is_edited_snapshot === 'boolean') {
            applyMessageProjectionToChat(chatId, projection => {
              const source = projection.find(message => message.id === update.message_id)
              if (!source || (update.device_id !== chat?.device_id && (update.device_id ?? null) !== (source.device_id ?? null))) return projection
              return updateLinkPreviewProjection(projection, update)
            }, eventScope)
          }
        } else if (eventType === 'message_revoked' && payload) {
          // Mark message as revoked
          if (chat && payload.chat_jid === chat.jid && (!payload.chat_id || payload.chat_id === chatId) && (!payload.device_id || payload.device_id === deviceId)) {
            applyMessageProjectionToChat(chatId, projection => updateRevokedMessageProjection(projection, payload), eventScope)
          }
        } else if (eventType === 'message_edited' && payload) {
          if (chat && payload.chat_jid === chat.jid && (!payload.chat_id || payload.chat_id === chatId) && (!payload.device_id || payload.device_id === deviceId)) {
            applyMessageProjectionToChat(chatId, projection => updateEditedMessageProjection(projection, payload), eventScope)
          }
        } else if (eventType === 'chat_group_updated' && payload?.chat_id === chatId) {
          void fetchChatDetails()
        } else if (eventType === 'history_sync_complete' && payload) {
          if (eventScope === getAuthScope() && historyChanged(payload, chat?.id || chatId, deviceId || chat?.device_id, chat?.account_id)) {
            void fetchChatDetails()
          }
        } else if (eventType === 'message_reaction' && payload) {
          // Incoming reaction from contact or self echo
          if (chat && payload.chat_id === chat.id && (!payload.device_id || payload.device_id === (deviceId || chat.device_id))) {
            const targetMsgId: string = payload.target_message_id
            const emoji: string = payload.emoji
            const senderJid: string = payload.sender_jid || ''
            const senderName: string = payload.sender_name || ''
            const isFromMe: boolean = !!payload.is_from_me
            const removed: boolean = !!payload.removed
            const timestamp = typeof payload.timestamp === 'string' ? payload.timestamp : undefined
            const operationId = typeof payload.operation_id === 'string' ? payload.operation_id : undefined
            const provider = payload.provider === 'whatsapp_cloud_api' ? 'whatsapp_cloud_api' : 'whatsapp_web'
            const queueKey = reactionQueueKey(chat.id, targetMsgId)
            const actorKey = `${queueKey}:${isFromMe ? 'self' : senderJid || senderName || 'unknown'}`
            const lastTimestamp = reactionEventTimestampsRef.current.get(actorKey)
            if (!shouldApplyReactionEvent(lastTimestamp, timestamp)) return
            if (timestamp) reactionEventTimestampsRef.current.set(actorKey, timestamp)

            const mutation: ReactionMutation = {
              targetMessageId: targetMsgId,
              senderJid,
              senderName,
              emoji,
              isFromMe,
              removed,
              timestamp,
              operationId,
              provider,
            }
            let queue = reactionQueuesRef.current.get(queueKey)
            queue = applyReactionToPendingBaseline(queue, mutation)
            if (isFromMe) queue = markReactionRealtimeConfirmation(queue, operationId)
            if (queue.inFlight || queue.queued) reactionQueuesRef.current.set(queueKey, queue)
            else reactionQueuesRef.current.delete(queueKey)

            updateReactionProjectionsForChat(chat.id, targetMsgId, reactions => {
              // A self echo may acknowledge an older in-flight intent while a
              // newer queued choice is already visible. Never paint it over
              // the user's latest intent; settlement will reconcile its base.
              if (isFromMe && Boolean(queue.inFlight)) return reactions || []
              return applyReactionMutation(reactions, mutation)
            })
          }
        }
      },
      (send) => {
        if (wasDisconnected && eventScope === getAuthScope() && !isAuthIdentityChanging(eventScope)) {
          sendQueue.recheck()
          void refreshCanonicalDevice(chatId)
        }
        wasDisconnected = false
        send(JSON.stringify({
          event: 'subscribe_chat',
          data: { chat_id: chatId, device_id: deviceId }
        }))
      },
      () => { wasDisconnected = true; clearTyping() },
    )

    return () => {
      unsubscribe()
    }
  }, [chatId, deviceId, chat, actor?.accountId, canonicalDevice?.provider, markDisplayedIncomingRead, reconcileReactionSnapshotBaseline, updateReactionProjectionsForChat, applyCanonicalMessageToChat, applyMessageProjectionToChat])

  const fetchChatDetails = async (targetChatId: string | null = chatId) => {
    if (!targetChatId) return
	chatDetailsRequestRef.current?.abort()
	const controller = new AbortController()
	chatDetailsRequestRef.current = controller
	const requestSequence = ++chatDetailsRequestSequenceRef.current
    deviceRefreshRequestRef.current?.abort()
    const deviceSequence = ++deviceRefreshRequestSequenceRef.current
    const baseline = messagesCacheRef.current.get(targetChatId)?.messages
    const scope = getAuthScope()
    const isCurrent = () => !controller.signal.aborted && requestSequence === chatDetailsRequestSequenceRef.current
      && activeChatIdRef.current === targetChatId && getAuthScope() === scope && !isAuthIdentityChanging(scope)
    setLoading(!baseline)
    setHistoryError('')
    setHistoryRetryMode('initial')
    const token = localStorage.getItem('token')
    const options = { headers: { Authorization: `Bearer ${token}` }, signal: controller.signal }
    let deviceWasValidated = false
    try {
      // Both resources have their own authenticated endpoint. Start together
      // and settle rejection immediately, even if the other request is slow.
      const details = chatRequest(`/api/chats/${targetChatId}`, options)
      const recent = chatRequest(`/api/chats/${targetChatId}/messages?limit=${HISTORY_PAGE_SIZE}`, options)
        .then(async res => ({ res, data: await res.json().catch(() => null) }))
        .catch(() => null)
      const res = await details
      const data = await res.json().catch(() => null)
      if (!isCurrent()) return
      const expected = pinnedSenderRef.current
      if (!res.ok || !data?.success || !data.chat
        || (expectedContactId && data.chat.contact_id !== expectedContactId)
        || (actor && !matchesInboxAccount(actor.accountId, data.chat, data.device))
        || (expected.accountId && data.chat.account_id && expected.accountId !== data.chat.account_id)
        || (data.chat.id !== targetChatId && !verifiedChatContinuity(data.chat, {
          id: targetChatId, jid: expected.jid || data.chat.jid || '', account_id: expected.accountId,
        }))) {
        if ([401, 403, 404].includes(res.status) || res.ok) {
          messagesCacheRef.current.delete(targetChatId)
          setMessages([])
          setChat(null)
        }
        throw new Error(chatReadError(data?.error, 'No se pudo validar la conversación.', res.status))
      }
      if (deviceSequence === deviceRefreshRequestSequenceRef.current) {
        reconcileChatSnapshot(data.chat, data.chat_state)
        acceptCanonicalSender(data.device || null, data.chat)
        setValidatedDeviceChatId(targetChatId)
        deviceWasValidated = true
      }
      const result = await recent
      if (!isCurrent()) return
      if (!result?.res.ok || !result.data?.success || !Array.isArray(result.data.messages)) {
        if (result && [401, 403, 404].includes(result.res.status)) {
          messagesCacheRef.current.delete(targetChatId)
          setMessages([])
          setDeviceValidationState('error')
        }
        throw new Error(chatReadError(result?.data?.error, 'No se pudo cargar el historial de mensajes.', result?.res.status))
      }
      const incoming = result.data.messages as Message[]
      const allowedChats = continuityChatIds(data.chat)
      const account = actor?.accountId || expected.accountId || data.chat.account_id
      if (incoming.some(row => (row.account_id && account && row.account_id !== account)
        || (row.chat_id && !allowedChats.has(row.chat_id)))) {
        throw new Error('No se pudo verificar la cuenta del historial.')
      }
      const authoritative = reconcileAuthoritativeMessages(targetChatId, incoming)
      const nextHasMore = authoritative.length >= HISTORY_PAGE_SIZE
      setMessages(previous => {
        if (!isCurrent()) return previous
        const merged = mergeRecentHistory(previous, authoritative, baseline || [],
          messageId => Boolean(reactionQueuesRef.current.get(reactionQueueKey(targetChatId, messageId))?.inFlight))
        cacheMessages(targetChatId, merged, nextHasMore)
        return merged
      })
      setHasMoreMessages(nextHasMore)
      if (isNearBottomRef.current) scrollToBottom()
    } catch (error) {
      if (!isCurrent()) return
      setHistoryError(chatReadError(error, 'No se pudo cargar el historial de mensajes. Reintenta.'))
      if (!deviceWasValidated && deviceSequence === deviceRefreshRequestSequenceRef.current) {
        setCanonicalDevice(null)
        setValidatedDeviceChatId(targetChatId)
        setDeviceValidationState('error')
      }
    } finally {
      if (chatDetailsRequestRef.current === controller) chatDetailsRequestRef.current = null
      if (isCurrent()) setLoading(false)
    }
  }

  const scrollToBottom = () => {
    if (!historyContextRef.current) navigationEpoch.current++
    const targetChatId = activeChatIdRef.current
    isNearBottomRef.current = true
    setIsFollowingLatest(true)
    setPendingLatestMessages(0)
    requestAnimationFrame(() => {
      if (activeChatIdRef.current === targetChatId && followConversationLatest(messagesContainerRef.current, isNearBottomRef.current, isActiveRef.current, historyContextRef.current)) {
        if (targetChatId) void markDisplayedIncomingRead(targetChatId, messagesCacheRef.current.get(targetChatId)?.messages || [])
      }
    })
  }

  const loadOlderMessages = async () => {
    if (loadingMoreRef.current || loadingMore || !hasMoreMessages || !chatId) return
    const targetChatId = chatId
    const targetMessages = messagesCacheRef.current.get(targetChatId)?.messages || messages
    const offset = targetMessages.filter(message => !message.id.startsWith('optimistic-')).length
    if (!canLoadHistoryPage(offset, Boolean(chatDetailsRequestRef.current), hasMoreMessages, historyContextRef.current)) return
    const controller = new AbortController()
    olderRequest.current?.abort()
    olderRequest.current = controller
    const scope = getAuthScope()
    const current = () => activeChatIdRef.current === targetChatId && !controller.signal.aborted && getAuthScope() === scope
    loadingMoreRef.current = true
    setLoadingMore(true)
    setHistoryError('')
    setHistoryRetryMode('older')
    const token = localStorage.getItem('token')
    try {
      const res = await chatRequest(`/api/chats/${targetChatId}/messages?limit=${HISTORY_PAGE_SIZE}&offset=${offset}`, {
        signal: controller.signal,
        headers: { Authorization: `Bearer ${token}` }
      })
      const data = await res.json().catch(() => null)
      if (!current()) return
      if (!res.ok || !data?.success || !Array.isArray(data.messages)) throw new Error(chatReadError(data?.error, 'No se pudieron cargar los mensajes anteriores.', res.status))
      if (data.success && data.messages) {
        const snapshot = chatSnapshotRef.current
        if (!snapshot) return
        const allowedChats = continuityChatIds(snapshot)
        if (data.messages.some((row: Message) => (row.account_id && snapshot.account_id && row.account_id !== snapshot.account_id)
          || (row.chat_id && !allowedChats.has(row.chat_id)))) throw new Error('No se pudo verificar el historial anterior.')
        const authoritativeMessages = reconcileAuthoritativeMessages(targetChatId, data.messages as Message[])
        if (authoritativeMessages.length === 0) {
          cacheMessages(targetChatId, messagesCacheRef.current.get(targetChatId)?.messages || targetMessages, false)
          setHasMoreMessages(false)
        } else {
          if (!isNearBottomRef.current && !historyContextRef.current) {
            pendingPrepend.current = captureConversationAnchor(messagesContainerRef.current, targetChatId)
          }
          const nextHasMore = authoritativeMessages.length >= HISTORY_PAGE_SIZE
          setMessages(prev => {
            if (!current()) return prev
            const existingKeys = new Set(prev.flatMap(message => [message.id, message.message_id].filter(Boolean)))
            const olderMessages = authoritativeMessages.filter(message =>
              !existingKeys.has(message.id) && !existingKeys.has(message.message_id)
            )
            const nextMessages = [...orderChatMessages(olderMessages), ...prev]
            cacheMessages(targetChatId, nextMessages, nextHasMore)
            return nextMessages
          })
          setHasMoreMessages(nextHasMore)
        }
      }
    } catch (err) {
      if (current()) setHistoryError(chatReadError(err, 'No se pudieron cargar los mensajes anteriores. Reintenta.'))
    } finally {
      if (current()) {
        loadingMoreRef.current = false
        setLoadingMore(false)
      }
    }
  }

  const handleMessagesScroll = () => {
    const container = messagesContainerRef.current
    if (!container) return
    const distanceFromBottom = container.scrollHeight - container.scrollTop - container.clientHeight
    const nearBottom = distanceFromBottom <= 120
    const reachedBottom = nearBottom && !isNearBottomRef.current
    isNearBottomRef.current = nearBottom
    if (reachedBottom && chatId) void markDisplayedIncomingRead(chatId, messagesCacheRef.current.get(chatId)?.messages || messages)
    setIsFollowingLatest(current => current === nearBottom ? current : nearBottom)
    if (nearBottom) setPendingLatestMessages(0)
    if (restoringHistory.current?.epoch !== navigationEpoch.current && container.scrollTop < 80 && hasMoreMessages && !historyError && !loadingMore && !loadingMoreRef.current) {
      loadOlderMessages()
    }
  }

  const handleSendMessage = async () => {
    if (suspendedRef.current) return
    if (quickReplyDraft) {
      await handleSendQuickReplyDraft()
      return
    }
    if (effectiveReadOnly || (!messageText.trim() && !forwardingMsg) || !chat || !deviceId || !chatId) return

    const serialized = serializeMentions(messageText, messageMentions)
    const text = serialized.body.trim()
    if (editingMsg && !text) return
    if (activeMessageSendRef.current !== null || (chatId && sendingChatsRef.current.has(chatId))) return

    const targetChatId = chatId
    const target = captureSendTarget()
    if (!target) return
    // Edits keep their exclusive editor. Ordinary sends never lock the composer.
    if (editingMsg) {
      const requestSequence = ++messageSendSequenceRef.current
      activeMessageSendRef.current = requestSequence
      sendingChatsRef.current.add(targetChatId)
      setSendingMessage(true)
      const editScope = getAuthScope()
      const token = localStorage.getItem('token')
      let editSucceeded = false
      try {
        const res = await chatRequest('/api/messages/edit', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
          body: JSON.stringify({
            device_id: deviceId,
            chat_jid: chat.jid,
            message_id: editingMsg.message_id,
            new_body: text,
            mentions: serialized.mentions
          })
        })
        const data = await res.json()
        if (res.ok && data.success) {
          if (targetChatId) applyMessageProjectionToChat(targetChatId, projection => updateEditedMessageProjection(projection, {
            message_id: editingMsg.message_id, new_body: text, mentions: serialized.mentions,
            link_preview: null, link_preview_version: data.link_preview_version,
          }), editScope)
          editSucceeded = true
          if (data.warning) setComposerFeedback({ kind: 'info', message: data.warning })
        } else {
          setComposerFeedback({ kind: 'error', message: data.error || 'No se pudo editar el mensaje.' })
        }
      } catch (err) {
        console.error('Failed to edit message', err)
        setComposerFeedback({ kind: 'error', message: 'No se pudo conectar con WhatsApp para editar el mensaje.' })
      } finally {
        sendingChatsRef.current.delete(targetChatId)
        if (activeMessageSendRef.current === requestSequence) activeMessageSendRef.current = null
        if (activeChatIdRef.current === targetChatId) setSendingMessage(false)
      }
      if (!editSucceeded) return
      if (activeChatIdRef.current !== targetChatId) return
      setEditingMsg(null)
      setMessageText(''); setMessageMentions([])
      inputRef.current?.clear()
      requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
      return
    }

    // Stop typing indicator on send
    if (typingPauseTimeoutRef.current) clearTimeout(typingPauseTimeoutRef.current)
    sendPresence(false)
    lastTypingSentRef.current = 0

    setMessageText(''); setMessageMentions([])
    setReplyingTo(null)
    setShowQuickReply(false)
    setQuickReplyFilter('')

    if (inputRef.current) {
        inputRef.current.clear()
        // Use rAF to ensure focus happens after React re-render
        requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
    }

    // Optimistic UI
    const tempId = `optimistic-${++optimisticIdRef.current}`
    const optimisticMsg: Message = {
      id: tempId,
      message_id: tempId,
      from_jid: '',
      from_name: 'Me',
      body: text,
      mentions: serialized.mentions,
      message_type: 'text',
      is_from_me: true,
      is_read: false,
      status: 'sending',
      timestamp: new Date().toISOString(),
      quoted_message_id: replyingTo?.message_id || replyingTo?.id,
      quoted_body: replyingTo?.body || replyingTo?.media_filename || (replyingTo ? 'Mensaje citado' : undefined),
      quoted_sender: replyingTo?.is_from_me ? 'Me' : (replyingTo?.from_jid || replyingTo?.from_name),
      quoted_sender_name: replyingTo?.from_name,
      quoted_is_from_me: replyingTo?.is_from_me,
    }

    updateMessages(prev => [...prev, optimisticMsg])
    scrollToBottom()

    const attentionBoundary = observedIncomingBoundary(messagesCacheRef.current.get(targetChatId!)?.messages || messages, chat)
    const operationId = crypto.randomUUID()
    const frozenPayload = JSON.stringify({
                client_operation_id: operationId,
                attention_through_message_id: attentionBoundary,
                defer_attention: !attentionBoundary,
                device_id: deviceId,
                chat_id: targetChatId,
                to: chat.jid,
                body: text,
                mentions: serialized.mentions,
                quoted_message_id: replyingTo?.message_id || replyingTo?.id,
                quoted_body: replyingTo?.body || replyingTo?.media_filename || '',
                quoted_sender: replyingTo?.is_from_me ? 'Me' : (replyingTo?.from_jid || replyingTo?.from_name || ''),
                quoted_sender_name: replyingTo?.from_name,
                quoted_is_from_me: Boolean(replyingTo?.is_from_me),
            })
    void sendQueue.enqueue({ target, tempId, operationId, type: 'text', body: frozenPayload })
  }

  const prepareMedia = async (media: RetryableMedia, target: SendTarget, signal: AbortSignal, headers: Headers) => {
    if (!media.uploadedMediaUrl) {
      if (media.photo) {
        media.photo.prioritize()
        media.file = await media.photo.ready
        media.photo = undefined
      }
      if (signal.aborted || !sendActorIsCurrent(target)) throw new Error('La sesión de envío cambió.')
      const formData = new FormData()
      formData.append('file', media.file)
      formData.append('folder', 'uploads')
      if (media.voiceNote) formData.append('audio_ptt', 'true')
      const response = await fetch('/api/media/upload', { method: 'POST', headers, body: formData, signal })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success) throw new Error(data.error || 'Error al subir archivo')
      media.uploadedMediaUrl = data.proxy_url || data.public_url
      if (!media.uploadedMediaUrl) throw new Error('La subida no devolvió una URL válida')
    }
    return JSON.stringify({
      client_operation_id: media.operationId, attention_through_message_id: media.attentionBoundary,
      defer_attention: !media.attentionBoundary, device_id: target.deviceId, chat_id: target.chatId, to: target.jid,
      body: media.caption, mentions: media.mentions, media_url: media.uploadedMediaUrl,
      media_type: media.type, media_filename: media.voiceNote ? 'nota-de-voz.ogg' : media.file.name,
      audio_ptt: media.voiceNote,
      album_id: media.albumId, album_index: media.albumIndex,
      quoted_message_id: media.quotedMessageId, quoted_body: media.quotedBody, quoted_sender: media.quotedSender,
      quoted_sender_name: media.quotedSenderName, quoted_is_from_me: media.quotedIsFromMe,
    })
  }

  const handleRetrySend = (message: Message) => {
    const target = captureSendTarget(0)
    if (!target) return
    if (quickReplyDraft?.items?.some(item => item.sendTempId === message.id)) {
      void handleSendQuickReplyDraft()
      return
    }
    if (!sendQueue.retry(target, message.id)) setComposerFeedback({ kind: 'info', message: 'No podemos volver a enviar este mensaje desde la línea actual. Comprueba el historial.' })
  }

  const handleDiscardSend = (message: Message) => {
    const target = captureSendTarget(0)
    if (target) sendQueue.discard(target, message.id)
  }

  const currentSendTarget = useStableCallback(captureSendTarget)
  const enqueueAttachments = async (items: (Omit<Attachment, 'type'> & { type: OutgoingMediaType; voiceNote?: true })[], draft?: AttachmentDraft) => {
    if (preparingDraft.current || !chat || !chatId || sendingChatsRef.current.has(chatId) || activeMessageSendRef.current !== null) return
    const target = captureSendTarget(items.length)
    if (!target) return
    const epoch = senderEpochRef.current
    const boundary = observedIncomingBoundary(messagesCacheRef.current.get(chatId)?.messages || messages, chat)
    const album = items.length > 1 ? 'local:' + crypto.randomUUID() : undefined
    const entries = items.map((item, index) => {
      const quote = index === 0 ? replyingTo : undefined
      const tempId = `optimistic-${++optimisticIdRef.current}`
      const audio = item.type === 'audio'
      const { body, mentions } = serializeMentions(audio ? '' : item.caption, audio ? [] : item.mentions)
      const media: RetryableMedia = {
        operationId: crypto.randomUUID(),
        attentionBoundary: boundary,
        file: item.file, photo: item.photo,
        voiceNote: item.voiceNote,
        albumId: album, albumIndex: album ? index : undefined,
        type: audio && item.audioAsDocument ? 'document' : item.type,
        caption: body, mentions, previewUrl: item.previewUrl,
        quotedMessageId: quote?.message_id || quote?.id,
        quotedBody: quote?.body || quote?.media_filename || (quote ? 'Mensaje citado' : undefined),
        quotedSenderName: quote?.from_name,
        quotedSender: quote?.is_from_me ? 'Me' : (quote?.from_jid || quote?.from_name),
        quotedIsFromMe: quote?.is_from_me,
      }
      const optimistic: Message = {
        id: tempId, message_id: tempId, account_id: target.accountId, chat_id: target.chatId,
        device_id: target.deviceId, from_jid: '', from_name: 'Me',
        sender: { origin: 'manual', user_id: target.userId },
        album_id: album, album_index: album ? index : undefined,
        body, mentions, message_type: media.type,
        audio_ptt: audio ? !!media.voiceNote : undefined,
        media_url: album ? undefined : media.previewUrl,
        media_filename: item.file.name, media_mimetype: item.file.type, media_size: item.file.size,
        is_from_me: true, is_read: false, status: 'sending', send_phase: 'queued', timestamp: new Date().toISOString(),
        quoted_message_id: media.quotedMessageId, quoted_body: media.quotedBody,
        quoted_sender: media.quotedSender, quoted_sender_name: media.quotedSenderName,
        quoted_is_from_me: media.quotedIsFromMe,
      }
      return { media, optimistic, tempId }
    })

    // Show pending rows while the first conversion settles. A navigation
    // (even A → B → A) restores the draft until the batch is actually queued.
    const first = items[0].photo
    if (draft && first && !first.result) {
      const attempt = { draft }
      preparingDraft.current = attempt
      setStagedPhotos(entries.map(entry => ({ ...entry.optimistic })))
      scrollToBottom()
      first.prioritize()
      await first.ready
      if (preparingDraft.current !== attempt || !mediaMountedRef.current) return
      preparingDraft.current = null
      setStagedPhotos([])
    }
    if (suspendedRef.current || !mediaMountedRef.current || epoch !== senderEpochRef.current ||
      activeChatIdRef.current !== target.chatId || (draft && attachmentDraftRef.current !== draft)) return
    const current = currentSendTarget(items.length)
    if (!current || !sameSendTarget(target, current)) return

    for (const { media, tempId, optimistic } of entries) {
      const file = media.photo?.result || media.file
      // A large batch must not ask the browser to decode every camera
      // original at once. Pending rows get a preview as each photo is ready.
      media.previewUrl = album && !media.photo?.result ? '' : URL.createObjectURL(file)
      media.file = file
      if (media.photo?.result) media.photo = undefined
      optimistic.media_url = media.previewUrl || undefined
      optimistic.media_filename = file.name
      optimistic.media_mimetype = file.type
      optimistic.media_size = file.size
      mediaRetryRef.current.set(tempId, media)
    }
    updateMessages(prev => [...prev, ...entries.map(entry => entry.optimistic)])
    const accepted = sendQueue.enqueueBatch(entries.map(({ media, tempId }) => ({
      target, tempId, type: media.type, operationId: media.operationId,
      prepare: (signal, headers) => prepareMedia(media, target, signal, headers),
    })))
    if (!accepted) {
      const ids = new Set(entries.map(entry => entry.tempId))
      updateMessages(prev => prev.filter(message => !ids.has(message.id)))
      for (const id of ids) releaseRetryableMedia(id)
      setComposerFeedback({ kind: 'error', message: 'El envío no pudo comenzar. Conservamos tu borrador.' })
      return
    }
    if (draft) {
      for (const [i, item] of draft.items.entries()) {
        if (item.previewUrl) {
          const next = entries[i].media.previewUrl
          if (!album) setViewImage(current => current === item.previewUrl ? next : current)
          URL.revokeObjectURL(item.previewUrl)
        }
        const { tempId, media } = entries[i]
        if (item.photo && !item.photo.result) {
          // Release the original even if an earlier message is waiting for retry.
          void item.photo.ready.then(file => {
            if (media.previewUrl || !sendActorIsCurrent(target) || mediaRetryRef.current.get(tempId) !== media) return
            const next = URL.createObjectURL(file)
            media.file = file
            media.photo = undefined
            media.previewUrl = next
            updateMessagesForChat(target.chatId, rows => rows.map(row => row.id !== tempId ? row : {
              ...row, media_url: next, media_size: file.size, media_mimetype: file.type, media_filename: file.name,
            }))
          })
        }
      }
      attachmentDraftRef.current = null
      setAttachmentDraft(null)
    }
    if (replyingTo) setReplyingTo(null)
    setActivePopup(null)
    scrollToBottom()
    return true
  }

  const beginVoiceNote = () => {
    if (!isActive || participantChatActive || attachmentDraftRef.current || voiceTarget || sendingMessage) return
    const target = captureSendTarget()
    if (!target) return
    pauseVoiceNote()
    inputRef.current?.blur()
    setShowAttachments(false)
    setShowQuickReply(false)
    setActivePopup(null)
    setVoiceTarget(target)
  }

  const sendVoiceNote = useStableCallback(async (start: SendTarget, file: File) => {
    if (!recording || start !== voiceTarget || !isActiveRef.current) return false
    const current = captureSendTarget()
    if (!current || !sameSendTarget(start, current)) return false
    const accepted = await enqueueAttachments([{
      id: crypto.randomUUID(), type: 'audio', file, voiceNote: true, previewUrl: '', caption: '', mentions: [],
    }])
    if (accepted) setVoiceTarget(previous => previous === start ? null : previous)
    return !!accepted
  })

  const acknowledgeAttention = async (targetChatId: string, through: string) => {
    if (!through) return
    const response = await chatRequest(`/api/chats/${targetChatId}/attention`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${localStorage.getItem('token')}` },
      body: JSON.stringify({ through_message_id: through }),
    })
    const data = await response.json().catch(() => ({}))
    if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo actualizar la atención. Reintenta sin reenviar los mensajes.')
    if (activeChatIdRef.current === targetChatId && chatSnapshotRef.current?.id === targetChatId) { const canonical = reconcileChatSnapshot(chatSnapshotRef.current, data.chat_state); setComposerFeedback({ kind: 'info', message: canonical.needs_reply ? 'Hay un mensaje nuevo que aún requiere atención.' : 'Conversación atendida. Puedes pasar a la siguiente.' }) }
    onReadRef.current?.(targetChatId, data.chat_state.unread_count, data.chat_state)
  }

  const handleSendQuickReplyDraft = async () => {
    if (suspendedRef.current) return
    if (!quickReplyDraft || effectiveReadOnly || !chat || !deviceId || !chatId || activeMessageSendRef.current !== null || sendingChatsRef.current.has(chatId)) return
    if (!quickReplyDraft.items?.some(item => item.type === 'media' || item.text?.trim()) && !messageText.trim()) { setComposerFeedback({ kind: 'info', message: 'Añade un mensaje antes de enviar la respuesta rápida.' }); return }
    const targetChatId = chatId
    const target = captureSendTarget()
    if (!target) return
    const sequence = ++messageSendSequenceRef.current
    activeMessageSendRef.current = sequence
    sendingChatsRef.current.add(targetChatId)
    setSendingMessage(true)
    const incomingBoundary = observedIncomingBoundary(messagesCacheRef.current.get(chatId)?.messages || messages, chat)
    let progress = freezeQuickReplySequence(quickReplyDraft, {
      chatId, jid: chat.jid, deviceId, through: incomingBoundary || '', quote: replyingTo, trailingText: serializeMentions(messageText, messageMentions).body, trailingMentions: serializeMentions(messageText, messageMentions).mentions,
    })
    const publish = (next: QuickReplyComposerDraft | null) => {
      const cached = draftCacheRef.current.get(targetChatId)
      draftCacheRef.current.set(targetChatId, { text: '', mentions: [], quick: next, quote: null, attachment: cached?.attachment || null })
      if (activeChatIdRef.current === targetChatId) { setQuickReplyDraft(next); setMessageText(''); setMessageMentions([]); setReplyingTo(null) }
    }
    publish(progress)
    sendPresence(false)
    try {
      for (let index = 0; index < (progress.items?.length || 0); index++) {
        const item = progress.items![index]
        if (item.sent) continue
        if (activeChatIdRef.current !== targetChatId) return
        const currentTarget = currentSendTarget(0)
        if (!currentTarget || !sameSendTarget(target, currentTarget)) throw new Error('Cambió la sesión de envío. Comprueba el historial antes de continuar.')
        const payload = item.payload!
        if (payload.chat_id !== target.chatId || payload.device_id !== target.deviceId || payload.to !== target.jid || !sendActorIsCurrent(target)) {
          throw new Error('Cambió la línea o el chat de esta respuesta. No se enviarán los bloques pendientes.')
        }
        const tempId = item.sendTempId || `optimistic-${item.operationId}`
        progress = { ...progress, items: progress.items!.map(row => row.id === item.id ? { ...row, sendTempId: tempId } : row), error: undefined }
        publish(progress)
        const optimistic: Message = { id: tempId, message_id: tempId, is_from_me: true, is_read: false, status: 'sending', timestamp: new Date().toISOString(), body: String(payload.body || ''), mentions: payload.mentions as ChatMention[], message_type: String(payload.media_type || 'text'), media_url: payload.media_url as string, media_filename: payload.media_filename as string, quoted_message_id: payload.quoted_message_id as string, quoted_body: payload.quoted_body as string, quoted_sender: payload.quoted_sender as string, quoted_is_from_me: payload.quoted_is_from_me as boolean }
        let confirmed = completedQuickOperations.current.has(item.operationId)
        if (!confirmed && item.sendTempId) {
          confirmed = Boolean(await sendQueue.retry(target, tempId))
        } else if (!confirmed) {
          updateMessagesForChat(targetChatId, current => [...current, optimistic])
          confirmed = await sendQueue.enqueue({ target, tempId, operationId: item.operationId, type: optimistic.message_type!, body: JSON.stringify(payload), quick: true })
        }
        if (!confirmed) throw new Error('El envío se detuvo. Comprueba el mensaje pendiente antes de continuar.')
        completedQuickOperations.current.delete(item.operationId)
        progress = { ...progress, items: progress.items!.map(row => row.id === item.id ? { ...row, sent: true } : row) }
        publish(progress)
      }
      if (!sendActorIsCurrent(target) || activeChatIdRef.current !== targetChatId) return
      await acknowledgeAttention(targetChatId, progress.throughMessageId || '')
      publish(null)
      if (activeChatIdRef.current === targetChatId) { scrollToBottom(); requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() }) }
    } catch (error) {
      progress = { ...progress, error: error instanceof Error ? error.message : 'No pudimos confirmar el envío. Reintenta para verificarlo.' }
      publish(progress)
    } finally {
      sendingChatsRef.current.delete(targetChatId)
      if (activeMessageSendRef.current === sequence) activeMessageSendRef.current = null
      if (activeChatIdRef.current === targetChatId) setSendingMessage(false)
    }
  }

  const handleSendSticker = async (stickerUrl: string, file?: File) => {
    if (suspendedRef.current) return
      if (!canSendStickers || !chat || !deviceId || !chatId) return

      if (file) {
          await enqueueAttachments([{ id: crypto.randomUUID(), file, type: 'sticker', previewUrl: '', caption: '', mentions: [] }])
          return
      }

      const targetChatId = chatId
      const target = captureSendTarget()
      if (!target) return
      const quote = replyingTo

      const tempId = `optimistic-${++optimisticIdRef.current}`
      const optimisticMsg: Message = {
          id: tempId,
          message_id: tempId,
          from_jid: '',
          from_name: 'Me',
          body: '',
          message_type: 'sticker',
          media_url: stickerUrl,
          is_from_me: true,
          is_read: false,
          status: 'sending',
          timestamp: new Date().toISOString(),
          quoted_message_id: quote?.message_id || quote?.id,
          quoted_body: quote?.body || quote?.media_filename || (quote ? 'Mensaje citado' : undefined),
          quoted_sender: quote?.is_from_me ? 'Me' : (quote?.from_jid || quote?.from_name),
          quoted_is_from_me: quote?.is_from_me,
      }
      updateMessagesForChat(targetChatId, prev => [...prev, optimisticMsg])
      if (quote) setReplyingTo(null)
      if (activeChatIdRef.current === targetChatId) scrollToBottom()

      const operationId = crypto.randomUUID()
      void sendQueue.enqueue({ target, tempId, operationId, type: 'sticker', body: JSON.stringify({
        client_operation_id: operationId, device_id: target.deviceId, chat_id: targetChatId, to: target.jid,
        media_url: stickerUrl, media_type: 'sticker', quoted_message_id: quote?.message_id || quote?.id,
        quoted_body: quote?.body || quote?.media_filename,
        quoted_sender: quote?.is_from_me ? 'Me' : (quote?.from_jid || quote?.from_name),
        quoted_is_from_me: quote?.is_from_me,
      }) })
  }

  const updateDraft = (draft: AttachmentDraft | null) => {
    const current = attachmentDraftRef.current
    if (current?.items[current.index]?.id !== draft?.items[draft.index]?.id) {
      setShowQuickReply(false)
      setQuickReplyFilter('')
    }
    attachmentDraftRef.current = draft
    setAttachmentDraft(draft)
  }

  const updateSelected = (patch: Parameters<typeof changeSelected>[1]) => {
    const draft = attachmentDraftRef.current
    if (draft && !preparingDraft.current && selectedAttachment?.id === draft.items[draft.index]?.id) {
      updateDraft(changeSelected(draft, patch))
    }
  }

  const beginAttachmentDraft = (files: File[], forceDocument = false) => {
    if (recording || suspendedRef.current || effectiveReadOnly || !files.length || preparingDraft.current || !chatId || activeChatIdRef.current !== chatId) return
    if (editingMsg || quickReplyDraft) {
      setComposerFeedback({ kind: 'info', message: 'Termina la edición o respuesta rápida antes de adjuntar archivos.' })
      return
    }
    const previous = attachmentDraftRef.current
    const result = appendAttachments(previous, files, forceDocument, preparation, messageText, messageMentions)
    if ('error' in result) {
      setComposerFeedback({ kind: 'error', message: result.error })
      return
    }
    setComposerFeedback(null)
    updateDraft(result.draft)
    if (!previous && result.draft.items[0].type !== 'audio') {
      setMessageText('')
      setMessageMentions([])
      inputRef.current?.clear()
    }
    setShowAttachments(false)
    setActivePopup(null)
    if (typingPauseTimeoutRef.current) clearTimeout(typingPauseTimeoutRef.current)
    sendPresence(false)
    lastTypingSentRef.current = 0
    requestAnimationFrame(() => {
      if (!suspendedRef.current && activeChatIdRef.current === chatId && attachmentDraftRef.current === result.draft) captionInputRef.current?.focus()
    })
  }

  const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>, pickerType: 'media' | 'document') => {
    beginAttachmentDraft(Array.from(e.target.files || []), pickerType === 'document')
    // Reset input so same file can be selected again
    e.target.value = ''
  }

  const handleSendContact = async (contacts: SelectedPerson[]) => {
    if (suspendedRef.current) return
    if (effectiveReadOnly || !chat || !deviceId || !chatId) return
    const targetChatId = chatId
    const target = captureSendTarget(contacts.length)
    if (!target) return
    setShowContactPicker(false)
    setShowAttachments(false)
    for (const contact of contacts) {
      const tempId = `optimistic-${++optimisticIdRef.current}`
      const displayName = contact.name || contact.phone || 'Contacto'
      const optimisticMsg: Message = {
        id: tempId,
        message_id: tempId,
        from_jid: '',
        from_name: 'Me',
        body: displayName,
        message_type: 'contact',
        is_from_me: true,
        is_read: false,
        status: 'sending',
        timestamp: new Date().toISOString(),
        contact_name: displayName,
        contact_phone: contact.phone,
      }
      updateMessagesForChat(targetChatId, prev => [...prev, optimisticMsg])
      if (activeChatIdRef.current === targetChatId) scrollToBottom()
      const operationId = crypto.randomUUID()
      void sendQueue.enqueue({ target, tempId, operationId, type: 'contact', body: JSON.stringify({
        client_operation_id: operationId, device_id: target.deviceId, chat_id: target.chatId, to: target.jid,
        contact_name: displayName, contact_phone: contact.phone,
      }) })
    }
  }

  const handleSendPendingMedia = () => {
    const draft = attachmentDraftRef.current
    if (draft && !preparingDraft.current) void enqueueAttachments(draft.items, draft)
  }

  const handleCancelPendingMedia = () => {
    const draft = attachmentDraftRef.current
    if (!draft || preparingDraft.current) return
    draft.items.forEach(releaseAttachment)
    updateDraft(null)
    if (draft.items[0].type !== 'audio') {
      setMessageText(draft.composer.text)
      setMessageMentions(draft.composer.mentions)
    }
    requestAnimationFrame(() => { if (!suspendedRef.current && activeChatIdRef.current === chatId) inputRef.current?.focus() })
  }

  const removeSelectedPhoto = () => {
    const draft = attachmentDraftRef.current
    if (!draft || preparingDraft.current || draft.items.length < 2) return
    releaseAttachment(draft.items[draft.index])
    const items = draft.items.filter((_, i) => i !== draft.index)
    updateDraft({ ...draft, items, index: Math.min(draft.index, items.length - 1) })
  }

  const previewOpen = Boolean(attachmentDraft && !effectiveReadOnly && !suspended && !stagedPhotos.length)
  useAccessibleDialog(previewOpen, attachmentOverlay, handleCancelPendingMedia)

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (sendOnEnter({ key: e.key, shiftKey: e.shiftKey, isComposing: e.nativeEvent.isComposing, keyCode: e.nativeEvent.keyCode }, touchKeyboard)) {
       e.preventDefault()
       if (draftWhileValidating) {
         setComposerFeedback({ kind: 'info', message: 'Validando la línea. Tu borrador se conserva. Pulsa Enter al terminar la validación.' })
         return
       }
       handleSendMessage()
    }
  }

  const updateQuickReplyCommand = (text: string) => {
     const command = extractQuickReplyCommand(text)
     if (command) {
       if (activePopup) closeMobileAccessory({ consumeHistory: false })
       setShowAttachments(false)
       setQuickReplyFilter(command.query)
       setShowQuickReply(true)
     } else if (showQuickReply) {
       setShowQuickReply(false)
       setQuickReplyFilter('')
     }
  }

  const handleMessageChange = (text: string) => {
     setMessageText(text)
     updateQuickReplyCommand(text)

     // Send typing indicator (debounced - max once every 3 seconds)
     if (chat && deviceId && text.length > 0) {
       const now = Date.now()
       if (now - lastTypingSentRef.current > 3000) {
         lastTypingSentRef.current = now
         sendPresence(true)
       }
       // Auto-send paused after 5s of no typing
       if (typingPauseTimeoutRef.current) clearTimeout(typingPauseTimeoutRef.current)
       typingPauseTimeoutRef.current = setTimeout(() => {
         sendPresence(false)
         lastTypingSentRef.current = 0
       }, 5000)
     } else if (text.length === 0) {
       // Cleared input — stop composing immediately
       if (typingPauseTimeoutRef.current) clearTimeout(typingPauseTimeoutRef.current)
       sendPresence(false)
       lastTypingSentRef.current = 0
     }
  }

  const handleQuickReplySelect = (reply: QuickReply) => {
     if (quickReplyDraft) { setComposerFeedback({ kind: 'info', message: 'Envía o quita la respuesta preparada antes de seleccionar otra.' }); setShowQuickReply(false); return }
     const normalized = { ...reply, items: getQuickReplyItems(reply), attachments: getQuickReplyAttachments(reply) }
     const prepared = createQuickReplyComposerDraft(normalized)
     const prefix = replaceQuickReplyCommand(messageText, '').trim()
     if (prepared && prefix) prepared.items!.unshift({ id: crypto.randomUUID(), operationId: crypto.randomUUID(), type: 'text', text: prefix })
     setMessageText(''); setMessageMentions([])
     setQuickReplyDraft(prepared)
     setShowQuickReply(false)
     setQuickReplyFilter('')
     setQuickReplyError('')
     requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
  }

  const insertCaptionReply = (reply: QuickReply) => {
    const draft = attachmentDraftRef.current
    const item = draft?.items[draft.index]
    if (!chatId || !item || item.id !== selectedAttachment?.id || !reply.body || preparingDraft.current ||
      suspendedRef.current || activeChatIdRef.current !== chatId ||
      extractQuickReplyCommand(item.caption)?.query !== quickReplyFilter) return
    const caption = replaceQuickReplyCommand(item.caption, reply.body)
    captionSelection.current = { chatId, itemId: item.id, text: caption }
    updateSelected({ caption })
    setShowQuickReply(false)
    setQuickReplyFilter('')
  }

  // Both editors share one catalogue, request generation and keyboard listener.
  const renderQuickReplies = (caption: boolean) => {
    if (!showQuickReply || suspended || caption !== !!attachmentDraft) return null
    const pending = quickReplyLoading || quickReplyFilter !== quickReplySettledQueryRef.current
    return <QuickReplyPicker
      replies={quickReplyPage.replies} isOpen captionOnly={caption}
      filter={quickReplyFilter} loading={pending} error={quickReplyError}
      hasMore={quickReplyPage.hasMore} loadingMore={quickReplyLoadingMore}
      anchorRef={caption ? captionAnchorRef : quickReplyAnchorRef}
      portalTarget={caption ? attachmentOverlay.current : operationalPortal}
      onSelect={caption ? insertCaptionReply : handleQuickReplySelect}
      onClose={() => {
        setShowQuickReply(false)
        setQuickReplyFilter('')
        requestAnimationFrame(() => {
          if (!suspendedRef.current && activeChatIdRef.current === chatId) (caption ? captionInputRef : inputRef).current?.focus()
        })
      }}
      onLoadMore={() => void loadQuickReplies({ query: quickReplySettledQueryRef.current, cursor: quickReplyPage.nextCursor, append: true })}
      onRetry={() => void loadQuickReplies({ query: quickReplySettledQueryRef.current })}
    />
  }

  const removeQuickReplyDraftAttachment = (index: number) => {
    if (sendingMessage) return
    setQuickReplyDraft(previous => {
      if (!previous) return previous
      const next = removeQuickReplyComposerAttachment(previous, index)
      return next || (messageText.trim() ? { ...previous, attachments: [], totalAttachments: previous.sentAttachments, error: undefined } : null)
    })
  }

  const cancelQuickReplyDraft = () => {
    if (sendingMessage) return
    setQuickReplyDraft(null)
    setComposerFeedback(null)
    requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
  }

  const belongsToVerifiedHistory = (message: Message) => Boolean(chat?.binding_state === 'verified_continuity' && chat.canonical_chat_id === chat.id && chat.device_id === deviceId && message.chat_id && continuityChatIds(chat).has(message.chat_id))
  const isCanonicalMessage = (message: Message) => Boolean(message.message_id) && !message.id.startsWith('optimistic-') && !message.is_revoked

  const canEditMessage = (message: Message) => {
    if (effectiveReadOnly || !deviceId || !isCanonicalMessage(message) || !message.is_from_me) return false
    if ((message.message_type || 'text') !== 'text' || message.device_id !== deviceId && !belongsToVerifiedHistory(message)) return false
    const sentAt = new Date(message.timestamp).getTime()
    return Number.isFinite(sentAt) && Date.now() - sentAt <= 15 * 60 * 1000
  }

  const canDeleteMessage = (message: Message) => (
    !effectiveReadOnly
    && Boolean(deviceId)
    && isCanonicalMessage(message)
    && message.is_from_me
    && (message.device_id === deviceId || belongsToVerifiedHistory(message))
  )

  const handleCopyMessage = async (message: Message) => {
    const text = message.body?.trim() || message.media_filename || ''
    if (!text) {
      setComposerFeedback({ kind: 'info', message: 'Este mensaje no contiene texto para copiar.' })
      return
    }
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text)
      } else {
        const textarea = document.createElement('textarea')
        textarea.value = text
        textarea.style.position = 'fixed'
        textarea.style.opacity = '0'
        document.body.appendChild(textarea)
        textarea.select()
        document.execCommand('copy')
        textarea.remove()
      }
      setComposerFeedback({ kind: 'info', message: 'Mensaje copiado.' })
      clearMessageSelection()
    } catch {
      setComposerFeedback({ kind: 'error', message: 'No se pudo copiar el mensaje.' })
    }
  }

  const handleOpenMessageInfo = (message: Message) => {
    if (!message.is_from_me || !isCanonicalMessage(message)) return
    clearMessageSelection()
    setInfoMessage(message)
  }

  const handleBeginReply = (message: Message) => {
    if (suspendedRef.current) return
    clearMessageSelection()
    setReplyingTo(message)
    requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
  }

  const handleBeginForward = (message: Message) => {
    if (suspendedRef.current) return
    const issue = forwardActionIssue(message, deviceId, chat)
    if (issue) { setComposerFeedback({ kind: 'error', message: issue }); return }
    clearMessageSelection()
    setForwardingMsg(message)
  }

  const handleBeginEdit = (message: Message) => {
    if (suspendedRef.current) return
    if (recording) {
      setComposerFeedback({ kind: 'info', message: 'Envía o descarta la nota de voz antes de editar.' })
      return
    }
    if (!canEditMessage(message)) return
    clearMessageSelection()
    setEditingMsg(message)
    const draft = hydrateMentions(message.body || '', message.mentions)
    setMessageText(draft.text); setMessageMentions(draft.mentions)
    requestAnimationFrame(() => { if (!suspendedRef.current) inputRef.current?.focus() })
  }

  const handleDeleteChatMessage = async (message: Message) => {
    if (suspendedRef.current) return
    if (!deviceId || !chat || !canDeleteMessage(message) || messageActionPending) return
    if (!window.confirm('¿Eliminar este mensaje para todos? WhatsApp puede rechazar la solicitud si el plazo ya venció.')) return
    const targetChatId = chat.id
    setMessageActionPending('delete')
    setShowSelectionMenu(false)
    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest('/api/messages/delete', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({
          device_id: deviceId,
          chat_jid: chat.jid,
          sender_jid: message.from_jid || '',
          message_id: message.message_id,
          is_from_me: true,
        }),
      })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo eliminar el mensaje para todos.')
      updateMessagesForChat(targetChatId, previous => previous.map(item => (
        item.message_id === message.message_id ? { ...item, is_revoked: true, body: undefined } : item
      )))
      clearMessageSelection()
      setComposerFeedback({ kind: data.warning ? 'info' : 'info', message: data.warning || 'Mensaje eliminado para todos.' })
    } catch (error) {
      setComposerFeedback({ kind: 'error', message: error instanceof Error ? error.message : 'No se pudo eliminar el mensaje para todos.' })
    } finally {
      setMessageActionPending(null)
    }
  }

  const transmitReactionOperation = async (
    targetChatId: string,
    operation: PendingReactionOperation,
  ): Promise<void> => {
    const queueKey = reactionQueueKey(targetChatId, operation.targetMessageId)
    let succeeded = false
    let errorMessage = 'No se pudo actualizar la reacción.'
    let canonicalMutation: ReactionMutation | undefined
    let preservePendingBaseline = false
    let providerAppliedLocalPending = false

    try {
      const token = localStorage.getItem('token')
      const response = await chatRequest('/api/messages/react', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({
          chat_id: targetChatId,
          target_message_id: operation.targetMessageId,
          emoji: operation.desiredEmoji,
          operation_id: operation.operationId,
        }),
      })
      const data = await response.json().catch(() => ({}))
      succeeded = response.ok && data.success === true
      providerAppliedLocalPending = succeeded && (
        data.state === 'provider_applied_local_pending'
        || (response.status === 202 && Boolean(data.reaction))
      )
      errorMessage = typeof data.error === 'string' && data.error.trim()
        ? data.error
        : errorMessage
      if (succeeded) {
        const canonicalReaction = data.reaction && typeof data.reaction === 'object' ? data.reaction : {}
        canonicalMutation = {
          targetMessageId: operation.targetMessageId,
          senderJid: canonicalReaction.sender_jid || '__clarin_self__',
          senderName: canonicalReaction.sender_name || 'Tú',
          emoji: data.removed ? '' : (canonicalReaction.emoji ?? operation.desiredEmoji),
          isFromMe: true,
          removed: Boolean(data.removed),
          id: canonicalReaction.id || '',
          timestamp: typeof data.timestamp === 'string' ? data.timestamp : canonicalReaction.timestamp,
          operationId: typeof data.operation_id === 'string' ? data.operation_id : operation.operationId,
          provider: data.provider === 'whatsapp_cloud_api' ? 'whatsapp_cloud_api' : 'whatsapp_web',
        }
        if (canonicalMutation.timestamp) {
          const actorKey = `${queueKey}:self`
          const lastTimestamp = reactionEventTimestampsRef.current.get(actorKey)
          preservePendingBaseline = !shouldApplyReactionEvent(lastTimestamp, canonicalMutation.timestamp)
          if (!preservePendingBaseline) {
            reactionEventTimestampsRef.current.set(actorKey, canonicalMutation.timestamp)
          }
        }
      }
    } catch {
      // Settlement below performs an exact rollback, unless the matching
      // realtime echo already proved that WhatsApp applied the operation.
    }

    const settled = settleReactionIntent(
      reactionQueuesRef.current.get(queueKey),
      operation.operationId,
      succeeded,
      canonicalMutation,
      preservePendingBaseline,
    )
    if (settled.ignored) return

    if (settled.queue.inFlight || settled.queue.queued) reactionQueuesRef.current.set(queueKey, settled.queue)
    else reactionQueuesRef.current.delete(queueKey)

    if (settled.reactions) {
      updateReactionProjectionsForChat(targetChatId, operation.targetMessageId, settled.reactions)
    }

    if (settled.rolledBack && !settled.nextRequest && activeChatIdRef.current === targetChatId) {
      setComposerFeedback({ kind: 'error', message: errorMessage })
    } else if (providerAppliedLocalPending && activeChatIdRef.current === targetChatId) {
      setComposerFeedback({
        kind: 'info',
        message: 'WhatsApp aplicó la reacción; Clarin aún está conciliando el historial.',
      })
    }
    if (settled.nextRequest) {
      void transmitReactionOperation(targetChatId, settled.nextRequest)
    }
  }

  const handleReactMessage = (message: Message, emoji: string) => {
    if (suspendedRef.current) return
    if (!chat) return
    const targetChatId = chat.id
    const latestMessage = (messagesCacheRef.current.get(targetChatId)?.messages || messages)
      .find(item => item.message_id === message.message_id) || message
    const availability = getMessageReactionAvailability({
      message: latestMessage,
      device: canonicalDevice,
      deviceValidated: activeDeviceValidationState === 'ready',
      chatReadOnly: readOnly || suspended || groupReactionsUnavailable(chat),
    })
    if (!availability.allowed) {
      if (availability.reason) setComposerFeedback({ kind: 'info', message: availability.reason })
      return
    }

    const queueKey = reactionQueueKey(targetChatId, latestMessage.message_id)
    const previousQueue = reactionQueuesRef.current.get(queueKey)
    const reactions = reactionsForMessage(latestMessage)
    const visibleOwnEmoji = previousQueue?.queued?.desiredEmoji
      ?? previousQueue?.inFlight?.desiredEmoji
      ?? (hasOwnReaction(reactions, emoji) ? emoji : '')
    const desiredEmoji = visibleOwnEmoji === emoji ? '' : emoji
    const sequence = ++reactionOperationSequenceRef.current
    const operationId = typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `reaction-${Date.now()}-${sequence}`
    const input = {
      operationId,
      sequence,
      desiredEmoji,
      targetMessageId: latestMessage.message_id,
      startedAt: new Date().toISOString(),
    }
    const enqueued = enqueueReactionIntent(reactions, previousQueue, input)
    reactionQueuesRef.current.set(queueKey, enqueued.queue)
    updateReactionProjectionsForChat(targetChatId, latestMessage.message_id, reactions => (
      enqueueReactionIntent(reactions, previousQueue, input).reactions
    ))
    clearMessageSelection()
    if (enqueued.request) void transmitReactionOperation(targetChatId, enqueued.request)
  }

  const mediaRecoveryRequests = useRef(new Map<string, AbortController>())
  useEffect(() => () => { for (const controller of mediaRecoveryRequests.current.values()) controller.abort(); mediaRecoveryRequests.current.clear() }, [chatId])
  const recoverMessageMedia = useStableCallback(async (message: Message) => {
    if (!chatId || !isGroupChat(chat) || !message.media_recoverable || mediaRecoveryRequests.current.has(message.id)) return
    const targetChatId = chatId, requestScope = getAuthScope()
    if (isAuthIdentityChanging(requestScope)) return
    const controller = new AbortController(); mediaRecoveryRequests.current.set(message.id, controller)
    const unsubscribe = subscribeAuthScope(() => { if (getAuthScope() !== requestScope) controller.abort() })
    try {
      const response = await chatRequest('/api/chats/' + encodeURIComponent(targetChatId) + '/messages/' + encodeURIComponent(message.id) + '/media/recover', { method: 'POST', credentials: 'include', signal: controller.signal })
      const data = await response.json()
      if (controller.signal.aborted || getAuthScope() !== requestScope) throw new DOMException('Solicitud cancelada', 'AbortError')
      const canonicalMessage: Message | undefined = data.message?.id === message.id && data.message?.chat_id === targetChatId ? data.message : undefined
      if (canonicalMessage) {
        applyCanonicalMessageToChat(targetChatId, normalizeAuthoritativeMessageReactions(canonicalMessage), requestScope)
      }
      if (!response.ok || !data.success || !canonicalMessage) throw new Error(data.error || 'No se pudo recuperar el archivo. Reintenta.')
    } finally { unsubscribe(); if (mediaRecoveryRequests.current.get(message.id) === controller) mediaRecoveryRequests.current.delete(message.id) }
  })

  const savedStickerUrls = useMemo(() => new Set(savedStickers), [savedStickers])
  const openMessageMedia = useCallback((url: string, _type: string, id?: string) => {
    setViewImageId(id)
    setViewImage(url)
  }, [])
  const openMessageDocument = useCallback((document: ChatDocumentDescriptor) => setViewDocument(document), [])
  const closeMessageDocument = useCallback(() => setViewDocument(null), [])
  const retryMessage = useStableCallback(handleRetrySend)
  const discardSend = useStableCallback(handleDiscardSend)
  const revealQuotedMessageStable = useStableCallback(revealQuotedMessage)
  const beginReplyStable = useStableCallback(handleBeginReply)
  const beginForwardStable = useStableCallback(handleBeginForward)
  const deleteMessageStable = useStableCallback(handleDeleteChatMessage)
  const editMessageStable = useStableCallback(handleBeginEdit)
  const openMessageInfoStable = useStableCallback(handleOpenMessageInfo)
  const copyMessageStable = useStableCallback(handleCopyMessage)
  const toggleSavedStickerStable = useStableCallback(handleToggleSavedSticker)
  const reactToMessageStable = useStableCallback(handleReactMessage)
  const sendStickerStable = useStableCallback(handleSendSticker)
  const insertComposerEmoji = useCallback((emoji: string) => {
    inputRef.current?.insertAtCaret(emoji, { restoreFocus: !compactActions })
  }, [compactActions])
  const closeComposerAccessory = useCallback(() => {
    if (compactActions) closeMobileAccessory({ consumeHistory: false })
    else setActivePopup(null)
  }, [closeMobileAccessory, compactActions])
  const composerAccessory = !effectiveReadOnly && activePopup && (
    <MobileComposerAccessory
      activeTab={canSendStickers ? activePopup : 'emoji'}
      ready={!compactActions || mobileAccessoryReady}
      height={compactActions ? mobileAccessoryHeight : undefined}
      autoFocusEmojiSearch={!(compactActions && touchKeyboard)}
      canSendStickers={canSendStickers}
      onTabChange={openMobileAccessory}
      onClose={closeComposerAccessory}
      onEmojiSelect={insertComposerEmoji}
      onStickerSelect={sendStickerStable}
      savedStickers={savedStickers}
      savedStickerUrls={savedStickerUrls}
      savingStickerUrls={savingStickerUrls}
      savedLoading={savedStickersLoading}
      savedError={savedStickersError}
      onToggleSavedSticker={toggleSavedStickerStable}
      onRefreshSavedStickers={loadSavedStickers}
    />
  )

  if (!chat && loading) {
       return (
        <div ref={panelRef} hidden={suspended} inert={suspended} style={suspended ? { display: 'none' } : undefined} className={`clarin-messaging flex items-center justify-center bg-slate-50 h-full ${className}`}>
           <div className="animate-spin rounded-full h-8 w-8 border-2 border-emerald-200 border-t-emerald-600" />
        </div>
       )
  }

  if (!chat) {
      return (
          <div ref={panelRef} hidden={suspended} inert={suspended} style={suspended ? { display: 'none' } : undefined} className={`clarin-messaging flex flex-col items-center justify-center gap-3 bg-slate-50 h-full ${className}`}>
             <p className="text-slate-500" role={historyError ? 'alert' : undefined}>{historyError || 'Chat no encontrado'}</p>
             {historyError && <button type="button" onClick={() => void fetchChatDetails()} className="min-h-11 rounded-xl px-4 text-sm font-semibold text-emerald-700 hover:bg-emerald-50">Reintentar historial</button>}
          </div>
      )
  }

  // The keyed window must never mount the outgoing history under the next
  // conversation. Its own cached rows arrive in the same pre-paint update.
  const visibleMessages = activeChatIdRef.current === chatId
    ? searchWindowMessages || (stagedPhotos.length && stagedPhotos[0].chat_id === chatId ? [...messages, ...stagedPhotos] : messages)
    : []
  const imageMessage = viewImage && viewImageId ? visibleMessages.find(row => row.id === viewImageId) : undefined
  const selectedReactionAvailability = selectedMessage
    ? getMessageReactionAvailability({
        message: selectedMessage,
        device: canonicalDevice,
        deviceValidated: activeDeviceValidationState === 'ready',
        chatReadOnly: readOnly || suspended || groupReactionsUnavailable(chat),
      })
    : null

  return (
    <div ref={panelRef} onFocusCapture={event => { if (!suspendedRef.current && event.target instanceof HTMLElement) suspendedFocusRef.current = event.target }}
      onDragOver={event => {
        if (event.defaultPrevented || !event.currentTarget.contains(event.target as Node) || !event.dataTransfer.types?.includes('Files')) return
        event.preventDefault()
        const allowed = !recording && !effectiveReadOnly && !suspended && !editingMsg && !quickReplyDraft && !preparingDraft.current
        event.dataTransfer.dropEffect = allowed ? 'copy' : 'none'
        setDropActive(allowed)
      }}
      onDragLeave={event => { if (!(event.relatedTarget instanceof Node && event.currentTarget.contains(event.relatedTarget))) setDropActive(false) }}
      onDrop={event => {
        if (event.defaultPrevented || !event.currentTarget.contains(event.target as Node)) return
        const files = transferredFiles(event.dataTransfer)
        if (!files.length && !event.dataTransfer.types?.includes('Files')) return
        event.preventDefault()
        setDropActive(false)
        beginAttachmentDraft(files)
      }}
      hidden={suspended} inert={suspended} style={suspended ? { display: 'none' } : undefined} className={`clarin-messaging ${styles.panel} relative flex-1 flex flex-col min-h-0 overflow-hidden h-full ${className}`}>
         {dropActive && <div role="status" className="pointer-events-none absolute inset-2 z-50 flex items-center justify-center rounded-2xl border-2 border-dashed border-emerald-500 bg-emerald-50/95 p-4 text-center font-semibold text-emerald-800">Suelta los archivos para adjuntarlos</div>}
         {/* Chat header */}
         <div data-chat-header data-compact={compactActions || undefined} className={styles.header}>
              <div className="flex min-w-0 items-center gap-1">
                {onClose && (
                  <button
                    type="button"
                    onClick={onClose}
                    className={styles.headerAction}
                    aria-label="Volver a la lista de chats"
                  >
                    <ArrowLeft className="w-5 h-5" />
                  </button>
                )}
                <button
                  type="button"
                  className="flex min-h-11 min-w-0 items-center gap-3 rounded-xl text-left hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                  onClick={() => setShowContactInfo(!showContactInfo)}
                  aria-label="Ver detalles de la conversación"
                  aria-expanded={showContactInfo}
                >
                    <ChatAvatar chat={chat} name={getChatDisplayName(chat)} compact />
                    <div className="min-w-0 text-[13px] leading-[18px] text-[#696763]">
                        <h3 className="truncate text-base font-normal leading-[22px] text-[#181a19]">
                            {getChatDisplayName(chat)}
                        </h3>
                        {whatsappUsername(chat) ? (
                          <p className="truncate">{whatsappUsername(chat) === getChatDisplayName(chat) ? 'WhatsApp' : whatsappUsername(chat)}</p>
                        ) : chat.identity_pending ? (
                          <p className="truncate text-xs font-medium text-amber-700" title="WhatsApp aún no informó el número; puedes responder en esta conversación.">Identidad pendiente · puedes responder</p>
                        ) : (
                          <p className="truncate">{isGroupChat(chat) ? (chat.group?.participant_count != null ? chat.group.participant_count + (chat.group.participant_count === 1 ? ' participante' : ' participantes') : 'Grupo de WhatsApp') : 'Ver detalles'}</p>
                        )}
                    </div>
                </button>
              </div>

	              <div className="flex shrink-0 items-center gap-0.5 sm:gap-1">
	                   <button type="button" onClick={() => { toggleSearch(); setShowHeaderMenu(false) }} className={styles.headerAction} aria-label="Buscar en la conversación" aria-pressed={showSearch} title="Buscar mensajes">
	                       <Search className="w-5 h-5" />
	                   </button>
                   <div className="relative">
                     <button ref={headerMenuTriggerRef} type="button" onPointerDown={event => event.stopPropagation()} onClick={() => setShowHeaderMenu(value => !value)} className={styles.headerAction} aria-label="Acciones de la conversación" aria-haspopup="menu" aria-expanded={showHeaderMenu}>
                         <MoreVertical className="w-5 h-5" />
                     </button>
	                     {showHeaderMenu && (
	                       <ConversationMenu anchor={headerMenuTriggerRef}>
                         <button type="button" role="menuitem" disabled={pinPending || personalPins.pending.has(chat.id)} onClick={() => { setShowHeaderMenu(false); if (onTogglePin) onTogglePin(); else void personalPins.toggle(chat); requestAnimationFrame(() => headerMenuTriggerRef.current?.focus()) }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-40">{chat.is_pinned ? <PinOff className="h-4 w-4 text-slate-400" /> : <Pin className="h-4 w-4 text-slate-400" />}{chat.is_pinned ? 'Desfijar para mí' : 'Fijar para mí'}</button>
	                         <button type="button" role="menuitem" onClick={() => { setShowContactInfo(true); setShowHeaderMenu(false) }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><PanelRight className="h-4 w-4 text-slate-400" /> Ver detalles</button>
	                         <button type="button" role="menuitem" onClick={() => { void handleRequestHistorySync(); setShowHeaderMenu(false) }} disabled={syncingHistory || !!historyDisabled} title={historyDisabled} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:cursor-not-allowed disabled:opacity-45"><RefreshCw className={`h-4 w-4 text-slate-400 ${syncingHistory ? 'motion-safe:animate-spin' : ''}`} /> {syncingHistory ? 'Recuperando historial…' : 'Recuperar mensajes anteriores'}</button>
	                         {onRequestDelete && <><div className="my-1 border-t border-slate-100" /><button type="button" role="menuitem" disabled={Boolean(chatDeletionIssue(chat))} title={chatDeletionIssue(chat) || undefined} onClick={() => { setShowHeaderMenu(false); if (!chatDeletionIssue(chat)) onRequestDelete() }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-red-700 hover:bg-red-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-500"><Trash2 className="h-4 w-4" /> <span className="min-w-0"><span className="block">Eliminar del CRM</span>{chatDeletionIssue(chat) && <span className="block text-[10px] font-normal leading-4">{chatDeletionIssue(chat)}</span>}</span></button></>}
                       </ConversationMenu>
                     )}
                   </div>
              </div>
         </div>

         {isActive && liveTarget && actor && !participantChatActive && !isGroupChat(chat) &&
           <AgentChatNotice actor={actor} chat={chat} last={messages.at(-1)}
             modeTarget={agentModeTarget} suggestionTarget={suggestionTarget} compact={compactActions}
             onOpenMode={() => {
               if (compactActions && activePopup) closeMobileAccessory({ consumeHistory: false })
               else setActivePopup(null)
               setShowAttachments(false)
               setShowQuickReply(false)
             }} />}
         {!suspended && showSelectionMenu && selectedMessage && touchKeyboard && typeof document !== 'undefined' && createPortal(
           <>
             <button type="button" data-chat-overlay="selection-backdrop" className="app-viewport pointer-events-auto fixed inset-0 bg-slate-950/20" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.sheet }} onClick={() => clearMessageSelection()} aria-label="Cerrar acciones del mensaje" />
             <div ref={selectionSheetRef} tabIndex={-1} data-chat-overlay="selection-menu" role="menu" aria-label="Acciones del mensaje seleccionado" className="pointer-events-auto fixed inset-x-3 bottom-[calc(0.75rem+env(safe-area-inset-bottom))] max-h-[min(72dvh,28rem)] overflow-y-auto rounded-2xl border border-slate-200 bg-white p-2 shadow-2xl" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }}>
               {selectedReactionAvailability && <>
                 <p className="px-3 pb-2 pt-1 text-[11px] font-bold uppercase tracking-wide text-slate-400">Reaccionar</p>
                 <div className="grid grid-cols-6 gap-y-1 pb-2" role="group" aria-label="Reacciones rápidas">
                   <QuickReactionButtons
                     mobile
                     message={selectedMessage}
                     disabledReason={selectedReactionAvailability.allowed ? undefined : selectedReactionAvailability.reason || 'Esta conversación es de solo lectura.'}
                     onChoose={emoji => {
                       if (!selectedReactionAvailability.allowed) return
                       setShowSelectionMenu(false)
                       handleReactMessage(selectedMessage, emoji)
                     }}
                   />
                 </div>
                 {!selectedReactionAvailability.allowed && selectedReactionAvailability.reason && (
                   <p className="mx-1 mb-2 rounded-lg bg-amber-50 px-3 py-2 text-xs font-medium text-amber-800" role="status">
                     {selectedReactionAvailability.reason}
                   </p>
                 )}
               </>}
               <div className="border-t border-slate-100 pt-1">
                 {!effectiveReadOnly && <button type="button" role="menuitem" onClick={() => handleBeginReply(selectedMessage)} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50"><Reply className="h-4 w-4" /> Responder</button>}
                 {!effectiveReadOnly && <button type="button" role="menuitem" disabled={Boolean(forwardActionIssue(selectedMessage, deviceId, chat))} title={forwardActionIssue(selectedMessage, deviceId, chat) || undefined} onClick={() => handleBeginForward(selectedMessage)} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50"><CornerUpRight className="h-4 w-4" /> Reenviar</button>}
                 {canDeleteMessage(selectedMessage) && <button type="button" role="menuitem" disabled={messageActionPending === 'delete'} onClick={() => void handleDeleteChatMessage(selectedMessage)} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-red-600 hover:bg-red-50 disabled:opacity-50"><Trash2 className="h-4 w-4" /> Eliminar para todos</button>}

                 {(selectedMessage.body || selectedMessage.media_filename) && <button type="button" role="menuitem" onClick={() => { setShowSelectionMenu(false); void handleCopyMessage(selectedMessage) }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Copy className="h-4 w-4 text-slate-400" /> Copiar</button>}
                 {selectedMessage.is_from_me && isCanonicalMessage(selectedMessage) && <button type="button" role="menuitem" onClick={() => { setShowSelectionMenu(false); handleOpenMessageInfo(selectedMessage) }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Info className="h-4 w-4 text-slate-400" /> Información del mensaje</button>}
                 {canEditMessage(selectedMessage) && <button type="button" role="menuitem" onClick={() => { setShowSelectionMenu(false); handleBeginEdit(selectedMessage) }} className="flex min-h-11 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><FileText className="h-4 w-4 text-slate-400" /> Editar mensaje</button>}
               </div>
             </div>
           </>,
           operationalPortal || document.body,
         )}

         {showSearch && (
           <ConversationSearchBar
             query={searchQuery} result={searchResult} index={searchResultIndex} total={searchTotal}
             loading={searchLoading} error={searchError} onQuery={setSearchQuery} onClose={closeSearch}
             onNavigate={index => void fetchSearchResult(searchQuery.trim(), index)}
           />
         )}

         {historyError && (
           <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-slate-200 bg-slate-50 pl-3 pr-1 text-xs text-slate-600">
             <AlertCircle className="h-4 w-4 shrink-0 text-amber-600" />
             <span className="min-w-0 flex-1">{historyError}</span>
             <button type="button" disabled={loading || loadingMore} onClick={() => void (historyRetryMode === 'older' ? loadOlderMessages() : fetchChatDetails())} className="min-h-11 shrink-0 rounded-lg px-3 font-semibold hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-50">Reintentar historial</button>
           </div>
         )}

         {historySyncFeedback && (
	           <div role={historySyncFeedback.kind === 'error' ? 'alert' : 'status'} className={`flex shrink-0 items-center gap-2 border-b px-3 py-2 text-xs ${historySyncFeedback.kind === 'error' ? 'border-red-200 bg-red-50 text-red-700' : 'border-blue-200 bg-blue-50 text-blue-700'}`}>
	             {syncingHistory ? <RefreshCw className="h-3.5 w-3.5 shrink-0 animate-spin" /> : historySyncFeedback.kind === 'error' ? <AlertCircle className="h-3.5 w-3.5 shrink-0" /> : <Check className="h-3.5 w-3.5 shrink-0" />}
	             <span className="min-w-0 flex-1">{historySyncFeedback.message}</span>
	             <button type="button" onClick={dismissHistory} className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-lg hover:bg-black/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current" aria-label="Cerrar aviso"><X className="h-3.5 w-3.5" /></button>
	           </div>
	         )}

         {composerFeedback && !previewOpen && !(continuityRestriction && composerFeedback.message === CONTINUITY_ACCEPTED_MESSAGE) && (
           <div
             role={composerFeedback.kind === 'error' ? 'alert' : 'status'}
             className={`absolute left-1/2 top-16 z-[70] flex w-[calc(100%_-_1.5rem)] max-w-lg -translate-x-1/2 items-center justify-between gap-3 rounded-lg border px-3 py-2 text-xs shadow-lg ${
               composerFeedback.kind === 'error'
                 ? 'border-red-200 bg-red-50 text-red-700'
                 : 'border-blue-200 bg-blue-50 text-blue-700'
             }`}
           >
             <span>{composerFeedback.message}</span>
             <button type="button" onClick={() => setComposerFeedback(null)} className="shrink-0 rounded p-0.5 hover:bg-black/5" aria-label="Cerrar aviso">
               <X className="h-3.5 w-3.5" />
             </button>
           </div>
         )}

         {/* Content Area */}
         <div className="flex-1 flex min-h-0 relative">
             {/* Messages */}
             <div
                ref={messagesContainerRef}
                data-chat-messages-viewport
                data-width={viewportSize}
                onScroll={searchWindowMessages ? undefined : handleMessagesScroll}
                onWheelCapture={releaseHistoryPosition}
                onPointerDownCapture={releaseHistoryPosition}
                onTouchMoveCapture={releaseHistoryPosition}
                onKeyDownCapture={releaseHistoryPosition}
                className={`${styles.viewport} relative min-w-0 flex-1 overflow-y-auto overscroll-contain`}
	             >
                  <div ref={messagesContentRef} className="flow-root min-w-0" data-chat-messages-content>
	                  {quoteNavigationLoading && (
	                    <div className="sticky top-0 z-20 mx-auto flex w-fit items-center gap-2 rounded-full border border-slate-200 bg-white/95 px-3 py-1.5 text-xs font-semibold text-slate-600 shadow-sm backdrop-blur" role="status">
	                      <span className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-emerald-200 border-t-emerald-600" /> Buscando mensaje original…
	                    </div>
	                  )}
	                  {quotedContextActive && !quoteNavigationLoading && (
	                    <div className="sticky top-0 z-20 mx-auto flex w-fit max-w-full items-center gap-2 rounded-full border border-emerald-200 bg-white/95 px-3 py-1.5 text-xs text-slate-600 shadow-sm backdrop-blur" role="status">
	                      <Reply className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
	                      <span className="truncate">{inboxMatchQuery ? (inboxJumpFailed ? 'No se pudo abrir el mensaje' : 'Mensaje encontrado') : 'Mostrando el mensaje respondido'}</span>
	                      <button type="button" onClick={returnToConversation} className="shrink-0 rounded-lg px-2 py-1 font-bold text-emerald-700 hover:bg-emerald-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500">{inboxMatchQuery ? 'Volver al chat' : 'Volver a donde estaba'}</button>
	                    </div>
	                  )}
	                  {!searchWindowMessages && loadingMore && (
                    <div className="sticky top-0 z-10 flex h-0 justify-center">
                      <div className="animate-spin rounded-full h-5 w-5 border-2 border-emerald-200 border-t-emerald-600" />
                    </div>
                  )}
                  {!searchWindowMessages && !hasMoreMessages && messages.length > 0 && (
                    <div className="flex justify-center py-2">
                      <span className="text-xs text-slate-400 bg-white/80 px-3 py-1 rounded-full">Inicio de la conversación</span>
                    </div>
                  )}
                  {!loading && !historyError && !searchWindowMessages && messages.length === 0 && isGroupChat(chat) && (
                    <div role="status" className="mx-auto my-6 w-fit max-w-sm rounded-xl bg-white/85 px-4 py-3 text-center text-xs leading-5 text-slate-600">
                      <p className="font-semibold text-slate-700">Aún no hay mensajes en Clarin</p>
                      <p>Los mensajes nuevos de este grupo aparecerán aquí.</p>
                    </div>
                  )}
                  <ConversationWindow ref={historyWindow} anchor={pendingPrepend} onVirtualLayout={alignMeasuredPrepend} key={chatId} rows={visibleMessages} chat={chat} viewport={messagesContainerRef}
                    active={isActive} onOpenSender={isGroupChat(chat) && !selectedMessage ? openSender : undefined} target={activeSearchMessageId} author={isGroupChat(chat) ? undefined : getChatDisplayName(chat)}
                    loadEarlier={!searchWindowMessages && !loading && !loadingMore && !historyError && hasMoreMessages ? loadOlderMessages : undefined}>
                    {(msg, idx, album) => {
                      const msgDate = new Date(msg.timestamp)
                      const previous = visibleMessages[idx - 1]
                      const showDateSep = Boolean(msg.timestamp) && Number.isFinite(msgDate.getTime())
                        && (!previous || new Date(previous.timestamp).toDateString() !== msgDate.toDateString())

	                      const contactName = chat ? getChatDisplayName(chat) : undefined
                        const reactionAvailability = getMessageReactionAvailability({
                          message: msg,
                          device: canonicalDevice,
                          deviceValidated: activeDeviceValidationState === 'ready',
                          chatReadOnly: readOnly || suspended || groupReactionsUnavailable(chat),
                        })

                      return (
	                          <div key={msg.id} data-chat-message-id={msg.id} data-chat-album-ids={album?.ids} data-whatsapp-message-id={msg.message_id} className={`${!previous ? '' : groupChatMessages(previous, msg) ? 'mt-0.5' : 'mt-3'} rounded-xl transition-[background-color,box-shadow] duration-[160ms] motion-reduce:transition-none ${activeSearchMessageId === msg.id || activeSearchMessageId === msg.message_id ? 'bg-amber-100/80 shadow-[0_0_0_4px_rgba(251,191,36,0.18)]' : ''}`}>
                              {showDateSep && (
                                <time data-chat-day className={styles.day} dateTime={format(msgDate, 'yyyy-MM-dd')} title={format(msgDate, "d 'de' MMMM 'de' yyyy", { locale: es })}>
                                  {chatDayLabel(msgDate, today)}
                                </time>
                              )}
                              {album?.grid}
                              {(!album || album.detail) && <div data-album-detail={album ? true : undefined} className={album ? 'mt-1' : 'contents'}>
                              <MessageBubble
                                message={msg}
                                highlightQuery={activeSearchMessageId === msg.id ? inboxMatchQuery || (showSearch && !searchLoading ? searchQuery.trim() : '') : ''}
                                groupedWithPrevious={Boolean(album && isGroupChat(chat)) || groupChatMessages(visibleMessages[idx - 1], msg)}
                                contactName={isGroupChat(chat) ? undefined : contactName}
                                isGroup={isGroupChat(chat)}
                                onRecoverMedia={isGroupChat(chat) ? recoverMessageMedia : undefined}
	                                onMediaClick={openMessageMedia}
	                                onDocumentClick={openMessageDocument}
	                                onRetry={effectiveReadOnly || !sendQueue.canResolve(msg.id) ? undefined : retryMessage}
                                    onDiscardSend={effectiveReadOnly || !sendQueue.canResolve(msg.id) || quickReplyDraft?.items?.some(item => item.sendTempId === msg.id) ? undefined : discardSend}
	                                onReply={effectiveReadOnly ? undefined : beginReplyStable}
	                                onQuotedMessageClick={revealQuotedMessageStable}
	                                onForward={effectiveReadOnly ? undefined : beginForwardStable}
	                                onDelete={canDeleteMessage(msg) ? deleteMessageStable : undefined}
	                                onEdit={canEditMessage(msg) ? editMessageStable : undefined}
	                                onInfo={msg.is_from_me && isCanonicalMessage(msg) ? openMessageInfoStable : undefined}
	                                onCopy={(msg.body || msg.media_filename) ? copyMessageStable : undefined}
                                compactSelection={touchKeyboard}
                                selected={Boolean(selectedMessage && hasSameMessageIdentity(msg, selectedMessage))}
                                onSelect={selectMessage}
	                                onToggleStickerFavorite={toggleSavedStickerStable}
                                savedStickerUrls={savedStickerUrls}
                                savingStickerUrls={savingStickerUrls}
	                                onReact={reactionAvailability.allowed ? reactToMessageStable : undefined}
                                  reactionUnavailableReason={reactionAvailability.allowed ? undefined : reactionAvailability.reason}
                              />
                              </div>}
                          </div>
                      )
                    }}
                  </ConversationWindow>
                  {contactTyping && isFollowingLatest && !showSearch && !quotedContextActive && (
                    <div role="status" aria-label={contactTyping === 'recording' ? 'Grabando audio' : 'Escribiendo'} className="mt-1 inline-flex h-8 items-center gap-1 rounded-2xl rounded-bl-sm bg-white px-3 text-emerald-700 shadow-sm">
                      {contactTyping === 'recording' && <Mic aria-hidden className="mr-1 h-4 w-4" />}
                      {[0,1,2].map(n => <span aria-hidden key={n} className="h-1.5 w-1.5 rounded-full bg-current motion-safe:animate-bounce" style={{animationDelay:n*135+'ms',animationDuration:'850ms'}} />)}
                    </div>
                  )}
                  </div>
             </div>

             {(showSearch || quotedContextActive || !isFollowingLatest) && (
               <button
                 type="button"
                 onClick={() => {
                   if (showSearch || quotedContextActive) {
                     returnAnchorRef.current = null
                     closeSearch()
                   }
                   scrollToBottom()
                 }}
                 data-chat-jump-latest
                 className={styles.jump}
                 title={showSearch || quotedContextActive ? 'Salir e ir al final' : 'Ir al final de la conversación'}
                 aria-label={showSearch || quotedContextActive ? 'Salir e ir al final' : pendingLatestMessages > 0 ? `Ir al final, ${pendingLatestMessages} mensaje${pendingLatestMessages === 1 ? '' : 's'} nuevo${pendingLatestMessages === 1 ? '' : 's'}` : 'Ir al final de la conversación'}
               >
                 <ChevronDown className="h-6 w-6" aria-hidden />
                 {pendingLatestMessages > 0 && <span aria-hidden className={styles.count}>{pendingLatestMessages > 99 ? '99+' : pendingLatestMessages}</span>}
               </button>
             )}

             {/* Right Panel (Contact/Search) - Overlay/Sidebar — only when NOT parent-controlled */}
             {(!suspended || participantChatActive) && showContactInfo && !onContactInfoToggle && (
                <div
                   className="absolute inset-y-0 right-0 z-20 w-full border-l border-slate-200 bg-white shadow-xl md:w-[380px] md:max-w-[45%]"
                >
                     {isGroupChat(chat) ? <GroupDetailsPanel ref={groupDetailsRef} sender={localSender} chat={chat} suspended={suspended} onOpenChat={onOpenGroupParticipantChat} onClose={() => setShowContactInfoLocal(false)} /> : <ContactPanel
                        ref={contactDetailsRef}
                        chatId={chat.id}
                        isOpen={true}
                        onClose={() => setShowContactInfoLocal(false)}
                        deviceName={deviceId ? 'Dispositivo actual' : undefined}
                     />}
                </div>
             )}
         </div>

         {/* Media Preview Overlay */}
         {previewOpen && attachmentDraft && selectedAttachment && (
           <div ref={attachmentOverlay} role="dialog" aria-label="Preparar adjuntos" data-chat-overlay="attachments"
             className="absolute inset-0 z-40 flex min-w-0 flex-col bg-white"
             onPaste={event => {
               if (event.defaultPrevented) return
               const files = transferredFiles(event.clipboardData)
               if (files.length) {
                 event.preventDefault()
                 beginAttachmentDraft(files)
               }
             }}>
             <AttachmentPreview
               draft={attachmentDraft} onChange={updateDraft} onClose={handleCancelPendingMedia}
               onAdd={() => fileInputRef.current?.click()} onRemove={removeSelectedPhoto}
             />
             {composerFeedback && <p className="shrink-0 break-words bg-amber-50 px-3 py-1.5 text-xs text-amber-900" role="alert">{composerFeedback.message}</p>}
             <div className="flex shrink-0 items-center gap-2 border-t border-slate-200 bg-white px-2 py-2">
               {selectedAttachment.type === 'audio' ? <div className="min-w-0 flex-1">
                 <label className="flex min-h-11 cursor-pointer items-center gap-3 text-sm text-slate-700">
                   <input type="checkbox" checked={selectedAttachment.audioAsDocument === true} onChange={event => updateSelected({ audioAsDocument: event.target.checked })} className="h-5 w-5 shrink-0 accent-emerald-600" />
                   <span>Enviar como archivo adjunto</span>
                 </label>
                 <p className="text-xs leading-5 text-slate-500">{messageText.trim() ? 'El audio se enviará solo. Tu texto quedará como borrador para enviarlo después.' : 'El audio se enviará sin texto adjunto.'}</p>
               </div> : <>
               <EmojiPicker
                 onEmojiSelect={emoji => captionInputRef.current?.insertAtCaret(emoji)}
                 buttonClassName="p-2 text-slate-500 hover:text-emerald-600 transition"
               />
               <div className="min-w-0 flex-1" ref={captionAnchorRef}>
                 {renderQuickReplies(true)}
                 <ComposerInput
                   key={selectedAttachment.id}
                   chatId={chat.id}
                   mentions={selectedAttachment.mentions}
                   onMentionsChange={mentions => updateSelected({ mentions })}
                   ref={captionInputRef}
                   value={selectedAttachment.caption}
                   onChange={caption => { updateSelected({ caption }); updateQuickReplyCommand(caption) }}
                   onPasteFiles={files => beginAttachmentDraft(files)}
                   placeholder={selectedAttachment.type === 'document' ? 'Agregar descripción...' : 'Agregar pie de foto...'}
                   onKeyDown={e => {
                     if (sendOnEnter({ key: e.key, shiftKey: e.shiftKey, isComposing: e.nativeEvent.isComposing, keyCode: e.nativeEvent.keyCode }, touchKeyboard)) {
                       e.preventDefault()
                       if (!showQuickReply && !e.repeat) handleSendPendingMedia()
                     }
                   }}
                   formatToolbarPlacement="outside"
                   singleLine
                 />
               </div>
               </>}
               <button
                 type="button" onClick={handleSendPendingMedia} disabled={sendingMessage}
                 className="inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-1 rounded-full bg-emerald-700 px-3 text-sm font-semibold text-white shadow-sm hover:bg-emerald-800 focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-50"
                 aria-label={attachmentDraft.items.length > 1 ? `Enviar ${attachmentDraft.items.length} fotos` : 'Enviar adjunto'}
               >
                 {attachmentDraft.items.length > 1 && attachmentDraft.items.length}
                 <Send className="h-5 w-5" />
               </button>
             </div>
           </div>
         )}
              {attentionMode && <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-white px-3 py-2">
                <button type="button" disabled={sendingMessage || loading || attentionPending} onClick={async () => {
                  if (!chatId || attentionPendingRef.current) return
                  const target = chatId
                  const through = observedIncomingBoundary(messagesCacheRef.current.get(chatId)?.messages || messages, chat)
                  if (!through) { setComposerFeedback({ kind: 'info', message: 'Actualiza el historial para obtener la última recepción antes de cerrar la atención.' }); return }
                  attentionPendingRef.current = true; setAttentionPending(true)
                  try { await acknowledgeAttention(target, through) }
                  catch (error) { if (activeChatIdRef.current === target) setComposerFeedback({ kind: 'error', message: error instanceof Error ? error.message : 'No se pudo actualizar la atención.' }) }
                  finally { attentionPendingRef.current = false; setAttentionPending(false) }
                }} className="min-h-11 rounded-xl px-3 text-xs font-semibold text-slate-600 hover:bg-slate-100 disabled:opacity-40">{attentionPending ? 'Actualizando…' : 'No requiere respuesta'}</button>
                <button type="button" disabled={sendingMessage || loading || nextPending} onClick={async () => {
                  if (nextPendingRef.current) return
                  const target = chatId
                  nextPendingRef.current = true; setNextPending(true)
                  try { const notice = await onNext?.(); if (notice && activeChatIdRef.current === target && isActiveRef.current) setComposerFeedback({ kind: 'info', message: notice }) }
                  catch { if (activeChatIdRef.current === target && isActiveRef.current) setComposerFeedback({ kind: 'error', message: 'No se pudo obtener el siguiente pendiente. Reintenta.' }) }
                  finally { nextPendingRef.current = false; setNextPending(false) }
                }} className="min-h-11 rounded-xl bg-emerald-50 px-4 text-xs font-semibold text-emerald-700 hover:bg-emerald-100 disabled:opacity-40">{nextPending ? 'Buscando…' : 'Siguiente pendiente →'}</button>
              </div>}

         {!suspended && quickReplyReviewOpen && quickReplyDraft && typeof document !== 'undefined' && createPortal(
           <div ref={quickReplyReviewRef} role="dialog" aria-modal="true" aria-label="Revisar respuesta rápida" tabIndex={-1} className="app-viewport pointer-events-auto fixed inset-0 flex flex-col bg-white" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }}>
             <div className="flex min-h-14 shrink-0 items-center justify-between border-b border-slate-200 px-4"><h2 className="text-sm font-bold text-slate-900">/{quickReplyDraft.shortcut} · Revisar mensajes</h2><button type="button" onClick={() => setQuickReplyReviewOpen(false)} className="flex h-11 w-11 items-center justify-center rounded-xl hover:bg-slate-100" aria-label="Cerrar revisión"><X className="h-5 w-5" /></button></div>
             <div className="min-h-0 flex-1 overflow-y-auto p-3">
                      <QuickReplySequenceEditor compact items={quickReplyDraft.items || []} attachments={quickReplyDraft.allAttachments || []}
                        disabled={sendingMessage || Boolean(quickReplyDraft.started)}
                        onChange={(items, attachments) => setQuickReplyDraft(current => current ? { ...current, allAttachments: attachments, items: items.map(item => ({ ...item, operationId: current.items?.find(row => row.id === item.id)?.operationId || crypto.randomUUID() })) } : current)}
                        onRemoveAttachment={id => setQuickReplyDraft(current => current ? { ...current, items: current.items?.filter(item => item.attachment_id !== id), allAttachments: current.allAttachments?.filter(item => item.id !== id) } : current)} />

             </div>
             <div className="shrink-0 border-t border-slate-200 p-3" style={{ paddingBottom: 'max(0.75rem, env(safe-area-inset-bottom))' }}><button type="button" onClick={() => setQuickReplyReviewOpen(false)} className="min-h-11 w-full rounded-xl bg-emerald-600 px-4 text-sm font-semibold text-white">Listo · volver al chat</button></div>
           </div>, operationalPortal || document.body,
         )}

         {otherContinuityDrafts.length > 0 && <div role="status" className="flex shrink-0 items-center gap-2 border-t border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-600"><span className="flex-1">Conservamos otro borrador de esta conversación.</span><button type="button" disabled={effectiveReadOnly || sendingMessage} className="min-h-11 rounded-lg px-3 font-semibold text-emerald-700 disabled:opacity-50" onClick={() => {
           const alternative = otherContinuityDrafts[0]
           const current = { text: messageText, mentions: messageMentions, quick: quickReplyDraft, quote: replyingTo, attachment: attachmentDraft }
           setMessageText(alternative.draft.text); setMessageMentions(alternative.draft.mentions); setQuickReplyDraft(alternative.draft.quick); setReplyingTo(alternative.draft.quote); setAttachmentDraft(alternative.draft.attachment)
           setOtherContinuityDrafts(rows => [...rows.slice(1), { id: alternative.id, draft: current }])
         }}>Cambiar de borrador</button></div>}
         {/* Footer / Input */}
         {!effectiveReadOnly && !editingMsg && !forwardingMsg && !quickReplyDraft && !replyingTo && !recording &&
           <div ref={setSuggestionTarget} className="min-w-0 shrink-0" />}
         {personalPins.error && <p role="alert" className="bg-rose-50 px-4 py-2 text-xs text-rose-700">{personalPins.error}</p>}
         {effectiveReadOnly && !draftWhileValidating ? (
           <div className="flex shrink-0 items-center justify-center gap-2 min-h-11 border-t border-slate-200 bg-slate-50 px-3 py-1 text-center" role="status">
             {activeDeviceValidationState === 'validating'
               ? <RefreshCw className="h-4 w-4 motion-safe:animate-spin text-slate-500" aria-hidden />
               : <Info className="h-4 w-4 shrink-0 text-slate-500" aria-hidden />}
             <span className="text-xs font-medium text-slate-600">{readOnlyReason}</span>
             {chatId && !readOnly && !groupRestriction && !suspended &&
               (activeDeviceValidationState === 'error' || (activeDeviceValidationState === 'ready' && canonicalDevice?.status === 'disconnected')) &&
               <button className="min-h-11 px-2 text-xs font-semibold text-emerald-700 hover:underline" onClick={() => void refreshCanonicalDevice(chatId)}>Reintentar</button>}
           </div>
         ) : (
         <div className={`${styles.composer} z-30`}
           data-chat-composer={recording ? 'voice' : compactActions ? 'compact' : 'desktop'}
           data-compact={compactActions || undefined}
           ref={compactActions ? undefined : quickReplyAnchorRef}>
              {(editingMsg || replyingTo || quickReplyDraft) && (
                <div className="absolute bottom-full left-0 right-0 mb-1 flex max-h-[min(55dvh,32rem)] flex-col overflow-y-auto rounded-2xl bg-white shadow-md">
                  {editingMsg && (
                    <div className="flex items-center justify-between gap-3 border-b border-blue-100 bg-blue-50 px-3 py-2">
                      <div className="min-w-0 flex-1 border-l-4 border-blue-500 pl-2 text-xs">
                        <p className="font-bold text-blue-700">Editando mensaje</p>
                        <p className="line-clamp-1 text-slate-600">{editingMsg.body}</p>
                      </div>
                      <button type="button" onClick={() => { setEditingMsg(null); setMessageText(''); setMessageMentions([]); inputRef.current?.clear() }} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-white" aria-label="Cancelar edición"><X className="h-4 w-4" /></button>
                    </div>
                  )}
                  {replyingTo && (
                    <div className="flex items-center justify-between gap-3 border-b border-emerald-100 px-3 py-2">
                      <div className="min-w-0 flex-1 border-l-4 border-emerald-500 pl-2.5 text-xs">
                        <p className="truncate font-bold text-emerald-700">Respondiendo a {getReplyAuthor(chat, replyingTo)}</p>
                        <p className="line-clamp-1 text-slate-600">{replyingTo.body || replyingTo.media_filename || (replyingTo.message_type === 'image' ? 'Foto' : replyingTo.message_type === 'video' ? 'Video' : replyingTo.message_type === 'gif' ? 'GIF' : replyingTo.message_type === 'audio' ? 'Audio' : 'Mensaje multimedia')}</p>
                      </div>
                      <button type="button" disabled={sendingMessage} onClick={() => setReplyingTo(null)} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 disabled:opacity-40" aria-label="Cancelar respuesta"><X className="h-4 w-4" /></button>
                    </div>
                  )}
                  {quickReplyDraft && (
                    <div className="border-b border-emerald-100 bg-emerald-50/70 px-3 py-2.5" aria-live="polite">
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0 flex-1">
                          <p className="flex flex-wrap items-center gap-2 text-xs font-black text-emerald-800">
                            <Zap className="h-3.5 w-3.5" />
                            /{quickReplyDraft.shortcut}
                            <span className="font-semibold text-emerald-600">Preparada · pulsa Enviar para confirmar</span>
                          </p>
                          <p className="mt-1 text-[10px] font-semibold text-slate-500">
                            {quickReplyDraft.items?.filter(item => item.sent).length || 0} de {quickReplyDraft.items?.length || 0} mensajes enviados
                          </p>
                        </div>
                        <button type="button" disabled={sendingMessage} onClick={cancelQuickReplyDraft} className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-white hover:text-slate-800 disabled:opacity-40" aria-label="Quitar respuesta rápida preparada"><X className="h-4 w-4" /></button>
                      </div>
                      {compactActions ? <button type="button" onClick={() => { inputRef.current?.blur(); setQuickReplyReviewOpen(true) }} className="mt-1 flex min-h-11 w-full items-center justify-between rounded-xl bg-white px-3 text-xs font-semibold text-emerald-800"><span>{quickReplyDraft.items?.length || 0} mensajes preparados</span><span>Revisar →</span></button> : <>
                      <QuickReplySequenceEditor compact items={quickReplyDraft.items || []} attachments={quickReplyDraft.allAttachments || []}
                        disabled={sendingMessage || Boolean(quickReplyDraft.started)}
                        onChange={(items, attachments) => setQuickReplyDraft(current => current ? { ...current, allAttachments: attachments, items: items.map(item => ({ ...item, operationId: current.items?.find(row => row.id === item.id)?.operationId || crypto.randomUUID() })) } : current)}
                        onRemoveAttachment={id => setQuickReplyDraft(current => current ? { ...current, items: current.items?.filter(item => item.attachment_id !== id), allAttachments: current.allAttachments?.filter(item => item.id !== id) } : current)} />
                      </>}
                      {quickReplyDraft.error && <p role="alert" className="mt-2 flex items-start gap-1.5 rounded-xl border border-rose-200 bg-rose-50 px-2.5 py-2 text-[10px] font-bold leading-4 text-rose-700"><AlertCircle className="mt-0.5 h-3 w-3 shrink-0" />{quickReplyDraft.error}</p>}
                    </div>
                  )}
                </div>
              )}

              {recording && voiceTarget ? (
                <VoiceRecorder onCancel={() => setVoiceTarget(null)} onSend={file => sendVoiceNote(voiceTarget, file)} />
              ) : <>
              {/* Attachments Menu */}
              {showAttachments && (
                <ConversationMenu anchor={attachmentTriggerRef} label="Opciones de adjuntos" onClose={() => setShowAttachments(false)}>
                  <div className="flex flex-col gap-1">
                      <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 transition cursor-pointer hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" onClick={() => { fileInputRef.current?.click(); setShowAttachments(false) }}>
                          <ImageIcon className="w-5 h-5 text-purple-500" /> Fotos, videos y audio
                      </button>
                      {compactActions && panelWidth < 390 && (
                        <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 cursor-pointer hover:bg-slate-100" onClick={() => { cameraInputRef.current?.click(); setShowAttachments(false) }}>
                          <Camera className="h-5 w-5 text-emerald-600" /> Tomar una foto
                        </button>
                      )}
                      <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 transition cursor-pointer hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" onClick={() => { docFileInputRef.current?.click(); setShowAttachments(false) }}>
                          <FileText className="w-5 h-5 text-blue-500" /> Documento
                      </button>
                      <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 transition cursor-pointer hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" onClick={() => { setShowContactPicker(true); setShowAttachments(false) }}>
                          <User className="w-5 h-5 text-emerald-500" /> Contacto
                      </button>
                      {compactActions && <>
                      <div className="my-1 border-t border-slate-100" />
                      <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 transition cursor-pointer hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" onClick={() => openMobileAccessory('emoji')}>
                        <Smile className="h-5 w-5 text-amber-500" /> Emoji
                      </button>
                      {canSendStickers && (
                        <button type="button" role="menuitem" className="flex min-h-11 items-center gap-3 rounded-xl px-3 text-sm text-slate-700 transition cursor-pointer hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" onClick={() => openMobileAccessory('sticker')}>
                          <Smile className="h-5 w-5 text-emerald-500" /> Sticker
                        </button>
                      )}
                      </>}
                  </div>
                </ConversationMenu>
              )}
              <input key={`media-${chat.id}`} type="file" multiple ref={fileInputRef} className="hidden" accept="image/*,video/*,audio/*" onChange={e => handleFileSelect(e, 'media')} />
              <input key={`document-${chat.id}`} type="file" ref={docFileInputRef} className="hidden" accept="image/*,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.txt,.csv,.zip,.rar" onChange={e => handleFileSelect(e, 'document')} />
              <input key={`camera-${chat.id}`} type="file" ref={cameraInputRef} className="hidden" accept="image/*" capture="environment" onChange={e => handleFileSelect(e, 'media')} />

              {compactActions && (
                  <button
                    type="button"
                    onClick={() => activePopup
                      ? closeMobileAccessory({ restoreKeyboard: true, consumeHistory: false })
                      : openMobileAccessory('emoji')}
                    className={styles.action}
                    aria-label={activePopup ? 'Mostrar teclado' : 'Abrir selector de emojis'}
                    aria-expanded={activePopup !== null}
                    aria-controls={activePopup ? 'mobile-composer-accessory' : undefined}
                  >
                    {activePopup ? <Keyboard className="h-5 w-5" /> : <Smile className="h-5 w-5" />}
                  </button>
              )}

              <div ref={compactActions ? quickReplyAnchorRef : undefined} className={styles.editor}>
                    {renderQuickReplies(false)}
                    <ComposerInput
                      chatId={chat.id}
                      mentions={messageMentions}
                      onMentionsChange={setMessageMentions}
                      ref={inputRef}
                      value={messageText}
                      onChange={handleMessageChange}
                      placeholder={draftWhileValidating ? readOnlyReason : "Escribe un mensaje…"}
                      onKeyDown={handleKeyDown}
                      onPasteFiles={files => beginAttachmentDraft(files)}
                      disabled={Boolean(quickReplyDraft?.started) || Boolean(editingMsg && sendingMessage)}
                      keyboardChromeTarget
                      composerLayout={compactActions ? 'compact' : 'desktop'}
                      formatToolbarPlacement="outside"
                      singleLine
                    />
              </div>

              <div className="flex shrink-0 items-center">
                <button ref={attachmentTriggerRef} type="button" className={styles.action}
                  aria-label="Adjuntar archivo" aria-haspopup="menu" aria-expanded={showAttachments}
                  onClick={() => {
                    if (compactActions) {
                      if (activePopup) closeMobileAccessory({ consumeHistory: false })
                      inputRef.current?.blur()
                    } else setActivePopup(null)
                    setShowQuickReply(false)
                    setShowAttachments(value => !value)
                  }}>
                  {compactActions ? <Paperclip className="h-5 w-5" /> : <Plus className="h-6 w-6" />}
                </button>
                {!compactActions && <>
                  <EmojiPicker
                    label="emojis y stickers"
                    onEmojiSelect={insertComposerEmoji}
                    isOpen={activePopup !== null}
                    onToggle={() => {
                      setShowAttachments(false)
                      setShowQuickReply(false)
                      setActivePopup(activePopup ? null : 'emoji')
                    }}
                    buttonClassName={styles.action}
                  >
                    {composerAccessory}
                  </EmojiPicker>
                  {!effectiveReadOnly && !editingMsg && !forwardingMsg && !quickReplyDraft && !messageMentions.length && (
                    <button type="button" className={`${styles.action} ${styles.quickReplies}`}
                      aria-haspopup="dialog" aria-expanded={showQuickReply}
                      onClick={() => {
                        setShowAttachments(false)
                        setActivePopup(null)
                        setQuickReplyFilter(extractQuickReplyCommand(messageText)?.query || '')
                        setShowQuickReply(open => !open)
                      }}>
                      Respuestas rápidas <ChevronDown aria-hidden className="h-4 w-4" strokeWidth={2.4} />
                    </button>
                  )}
                </>}
                {!participantChatActive && !isGroupChat(chat) && !editingMsg && !forwardingMsg && !quickReplyDraft &&
                  <span ref={setAgentModeTarget} className="contents" />}
              </div>

              {compactActions && panelWidth >= 390 && !messageText.trim() && !forwardingMsg && !editingMsg && !quickReplyDraft && (
                <button
                  type="button"
                  onClick={() => {
                    if (activePopup) closeMobileAccessory({ consumeHistory: false })
                    inputRef.current?.blur()
                    setShowAttachments(false)
                    cameraInputRef.current?.click()
                  }}
                  className={styles.action}
                  aria-label="Tomar una foto"
                >
                  <Camera className="h-5 w-5" />
                </button>
              )}

              {!messageText.trim() && !forwardingMsg && !editingMsg && !quickReplyDraft && !effectiveReadOnly && (
                <button type="button" onClick={beginVoiceNote} aria-label="Grabar audio" title="Grabar audio"
                  disabled={sendingMessage || !!attachmentDraft || !isActive}
                  className={`${styles.action} ${compactActions ? styles.primary : ''}`}>
                  <Mic className="h-[22px] w-[22px]" aria-hidden />
                </button>
              )}
              {(messageText.trim() || forwardingMsg || quickReplyDraft) && (
                  <button
                    type="button"
                    onClick={handleSendMessage}
                    disabled={effectiveReadOnly || sendingMessage || stagedPhotos.length > 0}
                    className={`${styles.action} ${styles.primary}`}
                    aria-label={sendingMessage ? 'Enviando mensaje' : quickReplyDraft ? 'Enviar respuesta rápida preparada' : 'Enviar mensaje'}
                  >
                      {sendingMessage ? <RefreshCw className="h-5 w-5 animate-spin" /> : <Send className="w-5 h-5" />}
                  </button>
              )}
              </>}
         </div>
         )}

         {compactActions && composerAccessory}

         {/* Image Viewer */}
         {!suspended && viewImage && (!viewImageId || (imageMessage?.media_url && !imageMessage.is_revoked && !imageMessage.is_view_once && !imageMessage.media_deleted)) && (
             <ImageViewer src={viewImage} messageId={viewImageId} providerId={imageMessage?.message_id} mediaSize={imageMessage?.media_size} isOpen={!!viewImage} onClose={() => setViewImage(null)} />
         )}

         {!suspended && documentVisible && viewDocument && (
           <ChatDocumentViewer key={viewDocument.sessionId} document={viewDocument} onClose={closeMessageDocument} />
         )}

         {!suspended && infoMessage && (
           <MessageInfoDialog chatId={chat.id} isGroup={isGroupChat(chat)} message={messages.find(message => message.id === infoMessage.id || message.message_id === infoMessage.message_id) || infoMessage} onClose={() => setInfoMessage(null)} />
         )}

         {showStatusDraft && statusDraft && canonicalDevice && chat && (
           <ShareStatusDialog draft={statusDraft} chat={chat} device={canonicalDevice} request={chatRequest} onClose={() => setStatusDraft(null)} />
         )}

         {/* Forward Modal */}
         {forwardingMsg && chat && (suspended || (!effectiveReadOnly && deviceId)) && (
             <ForwardMessageModal
               message={forwardingMsg}
               onShareStatus={liveTarget?.sessionScope && canonicalDevice?.runtime_capabilities?.can_publish_status ? () => {
                 const draft = { actor: liveTarget, message: forwardingMsg, revision: bindingRevision(chat), phone: canonicalDevice.phone || '' }
                 if (!sendActorIsCurrent(liveTarget) || !statusDraftCurrent(draft, canonicalDevice, chat, forwardingMsg)) return
                 setForwardingMsg(null)
                 setStatusDraft(draft)
               } : undefined}
               sourceChat={chat}
               deviceName={canonicalDevice?.id === deviceId ? canonicalDevice?.name : undefined}
               nativeForwardEnabled={canonicalDevice?.runtime_capabilities?.can_forward_native === true && deviceValidationState === 'ready' && canonicalDevice?.id === deviceId}
               copyEnabled={!deviceUnavailable && deviceValidationState === 'ready' && canonicalDevice?.id === deviceId}
               deviceId={deviceId || initialDeviceId || device?.id || ''}
               suspended={suspended}
               chatId={chat.id}
               onClose={() => setForwardingMsg(null)}
               onSuccess={() => { setForwardingMsg(null); void fetchChatDetails(chat.id) }}
             />
         )}

         {/* Contact Picker for sending contact vCard */}
         <ContactSelector
           open={(suspended || !effectiveReadOnly) && showContactPicker}
           suspended={suspended}
           onClose={() => setShowContactPicker(false)}
           onConfirm={handleSendContact}
           title="Enviar Contacto"
           subtitle="Selecciona los contactos que deseas enviar"
           confirmLabel="Enviar"
         />
    </div>
  )
}
