'use client'

import Link from 'next/link'
import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import {
  AlertCircle, ArrowLeft, ChevronDown, Clock3, FileText, History, Inbox, Loader2,
  MessageCircle, Plus, RefreshCw, Search, SendHorizontal, Settings, ShieldCheck, X,
} from 'lucide-react'
import { differenceInCalendarDays, format } from 'date-fns'
import { es } from 'date-fns/locale'
import { api, apiGet, subscribeWebSocket } from '@/lib/api'
import { useChatRequests } from '@/components/chat/useChatRequests'
import { ChatRequestsDialog, RequestBadge, RequestButton, RequestFilter } from '@/components/chat/ChatRequests'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { SEARCH_DEBOUNCE_MS } from '@/lib/useDebouncedValue'
import { SearchRequestLifecycle } from '@/lib/searchRequestLifecycle'
import type { Chat, Message } from '@/types/chat'
import { cleanName, formatPhone, getChatDisplayName } from '@/utils/chat'
import { formatTime } from '@/utils/format'
import { chatPreview } from '@/utils/chatGroups'
import ChatAvatar from '@/components/chat/ChatAvatar'
import { AgentChatNotice } from '@/components/chat/AgentChatNotice'
import MessageBubble from '@/components/chat/MessageBubble'
import EmojiPicker from '@/components/chat/EmojiPicker'
import { groupChatMessages } from '@/components/chat/messageGrouping'
import { matchesInboxAccount, matchesInboxEvent } from '@/components/chat/chatInboxSession'
import { sendActorIsCurrent, useChatSendActor, type ChatSendActor } from '@/components/chat/useChatSendActor'
import { useChatMobileChrome } from '@/components/chat/ChatMobileChromeContext'
import { clearChatMedia } from '@/components/chat/useChatMedia'
import { SearchHighlight } from '@/components/chat/chatSearchText'
import { insertTextAtSelection } from '@/lib/whatsappEditor'
import { applyReactionMutation, hasOwnReaction, matchesReactionTarget, reactionsForMessage, SELF_REACTION_ACTOR } from '@/utils/chatReactions'
import { previewTemplate } from '@/lib/cloudCoexistence'
import {
  CloudPageCorrections, cloudCorrection, cloudPageSize, correctCloudTimeline, directCloudChat,
  mergeCloudTimeline, olderCloudOffset, reloadCloudHistory, type CloudDetail,
} from '@/lib/cloudTimeline'
import { canReactToCloudMessage } from '@/lib/cloudChatCapabilities'
import {
  cloudAttachmentForm, cloudAttachmentKey, cloudOutcomeUncertain, createCloudAttachments,
  type CloudAttachmentDraft, type CloudAttachmentInput,
} from '@/lib/cloudAttachments'
import CloudAttachment from './CloudAttachment'
import panel from '@/components/chat/ChatPanel.module.css'
import inbox from '../chats/Inbox.module.css'

// Match the server's rune counts. HTML maxlength counts UTF-16 code units
// and silently truncates pasted messages containing supplementary characters.
const characterCount = (value: string) => Array.from(value.trim()).length
const messageLimit = 4096
const noteLimit = 500
const settingsURL = '/dashboard/settings?tab=whatsapp-api'
const filters = [['all', 'Todos'], ['unread_only', 'No leídos'], ['pending_only', 'Pendientes']] as const
type View = typeof filters[number][0] | 'requests_only'

interface CloudChat extends Chat {
  cloud_address_retired_at?: string
  customer_service_window_expires_at?: string
  last_inbound_at?: string
  last_outbound_at?: string
}

interface CloudChannel {
  id: string
  name?: string
  phone?: string
  status?: string
  api_display_phone?: string
  api_sending_enabled: boolean
  api_templates_enabled: boolean
}

interface MetaTemplateComponent {
  type?: string
  format?: string
  text?: string
  buttons?: Array<{ type?: string; text?: string; url?: string }>
}

interface MetaTemplate {
  id: string
  device_id?: string
  name: string
  language: string
  category: string
  status: string
  components?: MetaTemplateComponent[]
}

interface TemplateVariable {
  key: string
  component: 'header' | 'body'
  position: number
  label: string
}

interface ChatsResponse { chats: CloudChat[]; total: number }
interface ChannelsResponse { channels: CloudChannel[] }
interface TemplatesResponse { templates: MetaTemplate[] }
interface MessagesResponse { messages: Message[] }
interface SendResponse {
  success?: boolean
  operation_id?: string
  code?: string
  message?: Message
  chat?: CloudChat
  warning?: string
  provider_message_id?: string
}

type SendInput = CloudAttachmentInput | { type: 'text'; chat_id: string; body: string } | ({
  type: 'template'
  template_id: string
  template_components: ReturnType<typeof buildTemplateComponents>
} & ({ chat_id: string; opt_in_confirmed?: boolean; opt_in_source?: string; opt_in_note?: string } | {
  device_id: string
  to: string
  opt_in_confirmed: boolean
  opt_in_source: string
  opt_in_note: string
}))

function actorHeaders(actor: ChatSendActor) {
  const headers = new Headers({ 'X-Chat-Account-ID': actor.accountId, 'X-Chat-User-ID': actor.userId })
  if (actor.sessionScope) headers.set('X-Chat-Session-Scope', actor.sessionScope)
  return headers
}

async function fetchCloudChat(actor: ChatSendActor, id: string, line: string | undefined, signal: AbortSignal) {
  if (!sendActorIsCurrent(actor) || !/^[a-z0-9-]{1,80}$/i.test(id)) return
  const response = await api<CloudDetail>('/api/chat-api/chats/' + encodeURIComponent(id), {
    method: 'GET', signal, cache: 'no-store', headers: actorHeaders(actor),
  })
  if (!signal.aborted && response.success && sendActorIsCurrent(actor)) {
    return directCloudChat(response.data, actor.accountId, id, line)
  }
}

const changedSession = 'Cambió la sesión. Revisa la cuenta antes de enviar.'

// Keep the UUID across retries, chat changes and dialog closures, within this
// session only. Files have their own draft with the exact File and caption.
function useCloudSend(actor: ChatSendActor) {
  const attempts = useRef(new Map<string, string>())
  return useCallback(async (input: SendInput, deviceID: string) => {
    const stale = { success: false, error: changedSession, status: 409, data: { code: 'session_scope_changed' } }
    if (!sendActorIsCurrent(actor)) return stale
    const file = input.type === 'attachment'
    const key = file ? '' : JSON.stringify({ ...input, device_id: deviceID })
    const id = file ? input.client_operation_id : attempts.current.get(key) || crypto.randomUUID()
    if (!file) attempts.current.set(key, id)
    const response = await api<SendResponse>(file ? '/api/chat-api/messages/attachment' : '/api/chat-api/messages/send', {
      method: 'POST',
      headers: actorHeaders(actor),
      body: file ? cloudAttachmentForm(input, deviceID) : JSON.stringify({ ...input, device_id: deviceID, client_operation_id: id }),
      signal: AbortSignal.timeout(file ? 90_000 : 30_000),
    })
    if (!sendActorIsCurrent(actor)) return stale
    const { data, status } = response
    if (!response.success) {
      if (!file && !cloudOutcomeUncertain(status, data?.code)) attempts.current.delete(key)
      return response
    }

    // A 202 with a provider receipt can also be replayed as 200. An empty
    // 2xx or a receipt for another chat must never clear the operator's draft.
    const chatID = 'chat_id' in input ? input.chat_id : data?.chat?.id
    const message = data?.message
    const confirmed = data?.success === true && (!data.operation_id || data.operation_id === id)
      && matchesInboxAccount(actor.accountId, message, data.chat)
      && (!message?.sender?.user_id || message.sender.user_id === actor.userId)
      && (!data.chat?.device_id || data.chat.device_id === deviceID)
      && (!data.chat || data.chat.id === chatID)
      && (message
        ? message.is_from_me && !!message.id && !!message.message_id && !!message.chat_id
          && (!chatID || message.chat_id === chatID) && (!message.device_id || message.device_id === deviceID)
        : !!data.provider_message_id && !!data.warning)
    if (!confirmed) return { ...response, success: false, data: undefined, status: undefined }
    if (!file) attempts.current.delete(key)
    return response
  }, [actor])
}

function isWindowOpen(chat: CloudChat | null) {
  if (!chat?.customer_service_window_expires_at || chat.cloud_address_retired_at) return false
  return new Date(chat.customer_service_window_expires_at).getTime() > Date.now()
}

function templateVariables(template?: MetaTemplate): TemplateVariable[] {
  if (!template?.components) return []
  const variables: TemplateVariable[] = []
  for (const component of template.components) {
    const type = component.type?.toLowerCase()
    if (type !== 'header' && type !== 'body') continue
    const matches = Array.from((component.text || '').matchAll(/\{\{(\d+)\}\}/g))
    const positions = Array.from(new Set(matches.map(match => Number(match[1])))).sort((a, b) => a - b)
    for (const position of positions) {
      variables.push({
        key: `${type}-${position}`,
        component: type,
        position,
        label: `${type === 'header' ? 'Encabezado' : 'Mensaje'} · variable ${position}`,
      })
    }
  }
  return variables
}

function templateForPeer(template: MetaTemplate, privatePeer: boolean) {
  return !privatePeer || template.category?.toUpperCase() === 'UTILITY'
}

function templateIsSupportedInInbox(template?: MetaTemplate) {
  if (!template?.components) return true
  for (const component of template.components) {
    const type = component.type?.toUpperCase()
    if (type === 'HEADER' && component.format && component.format.toUpperCase() !== 'TEXT') return false
    if (type === 'BUTTONS' && component.buttons?.some(button => button.url?.includes('{{'))) return false
    const placeholders = Array.from((component.text || '').matchAll(/\{\{([^}]+)\}\}/g))
    if (!placeholders.length) continue
    if (type !== 'HEADER' && type !== 'BODY') return false
    if (placeholders.some(match => !/^[1-9]\d?$/.test(match[1]))) return false
    const indices = new Set(placeholders.map(match => Number(match[1])))
    if (Array.from(indices).some(index => index > indices.size)) return false
  }
  return true
}

function buildTemplateComponents(variables: TemplateVariable[], values: Record<string, string>) {
  const result: Array<{ type: string; parameters: Array<{ type: 'text'; text: string }> }> = []
  for (const component of ['header', 'body'] as const) {
    const entries = variables.filter(variable => variable.component === component).sort((a, b) => a.position - b.position)
    if (entries.length === 0) continue
    result.push({
      type: component,
      parameters: entries.map(entry => ({ type: 'text', text: values[entry.key]?.trim() || '' })),
    })
  }
  return result
}

function displayName(chat: CloudChat) {
  if (!chat.jid.endsWith('@bsuid')) return getChatDisplayName(chat)
  const safeName = [chat.contact_custom_name, chat.contact_name, chat.name]
    .map(cleanName).find(value => value && !value.includes('@bsuid') && value !== chat.jid.split('@')[0])
  return safeName || 'Usuario de WhatsApp'
}

function lineName(line?: CloudChannel) {
  return line?.name || line?.api_display_phone || line?.phone || 'WhatsApp Business'
}

function allowsText(line?: CloudChannel) {
  return line?.status === 'connected' && line.api_sending_enabled === true
}

function allowsTemplates(line?: CloudChannel) {
  return allowsText(line) && line?.api_templates_enabled === true
}

function dayLabel(date: Date, now: Date) {
  if (!Number.isFinite(date.getTime())) return ''
  const distance = differenceInCalendarDays(now, date)
  if (distance === 0) return 'Hoy'
  if (distance === 1) return 'Ayer'
  if (distance === -1) return 'Mañana'
  if (distance > 1 && distance < 7) {
    const day = format(date, 'EEEE', { locale: es })
    return day[0].toUpperCase() + day.slice(1)
  }
  return format(date, 'dd/MM/yyyy')
}

function serviceLabel(chat: CloudChat, now: Date) {
  if (chat.cloud_address_retired_at) return 'Contacto actualizado'
  if (!isWindowOpen(chat)) return 'Ventana cerrada'
  const end = new Date(chat.customer_service_window_expires_at!)
  return `Hasta ${dayLabel(end, now).toLowerCase()} · ${format(end, 'HH:mm')}`
}

function sendError(error?: string, code?: string, status?: number) {
  if (code === 'cloud_attachment_invalid') return 'El archivo no cumple los requisitos de WhatsApp. Revisa el formato y el nombre.'
  if (code === 'cloud_attachment_too_large' || status === 413) return 'El archivo supera el tamaño permitido. Elige un archivo más pequeño.'
  if (code === 'cloud_attachment_upload_failed') return 'No se pudo subir el archivo a Meta. Puedes volver a intentarlo.'
  if (code === 'cloud_media_busy') return 'La línea está procesando otros archivos. Inténtalo en unos momentos.'
  if (code === 'session_scope_changed') return changedSession
  if (code === 'chat_binding_changed') return 'Cambió la línea de esta conversación. Actualiza la bandeja y comprueba el destinatario.'
  if (code === 'cloud_recipient_unverified') return 'No se pudo verificar a esta persona en la línea seleccionada.'
  if (code === 'private_template_unsupported') return 'Este chat privado solo admite plantillas de utilidad.'
  if (code === 'send_outcome_pending') return 'El envío sigue sin confirmarse. Revisa la conversación en unos momentos.'
  if (code === 'send_operation_conflict') return 'Los datos del envío no coinciden. Revisa la conversación antes de preparar otro mensaje.'
  if (!status || status === 408 || status >= 500 || code === 'meta_send_state_unknown') {
    return 'No se pudo confirmar el envío. Revisa la conversación antes de volver a intentarlo.'
  }
  if (code === 'whatsapp_marketing_opt_in_required') return 'Se necesita autorización expresa para enviar promociones por WhatsApp.'
  if (code === 'whatsapp_utility_opt_in_required') return 'Confirma el permiso para enviar mensajes de servicio por WhatsApp.'
  if (code === 'whatsapp_opt_in_required') return 'Se necesita autorización vigente para enviar plantillas a este número.'
  if (code === 'outside_customer_service_window') return 'Terminó el plazo de 24 horas para responder.'
  if (code === 'cloud_credential_unavailable') return 'Hay que volver a conectar esta línea desde Configuración.'
  if (code === 'meta_send_rejected') return 'Meta rechazó el mensaje. Revisa el destino y el contenido antes de volver a intentarlo.'
  return error || 'No se pudo enviar el mensaje.'
}

function Notice({ text, retry, dismiss }: { text: string; retry?: () => void; dismiss?: () => void }) {
  return <div role="alert" className="mx-3 mb-2 flex shrink-0 items-center gap-2 rounded-xl border border-amber-200 bg-amber-50 px-3 py-1 text-[13px] leading-5 text-amber-950">
    <AlertCircle aria-hidden className="size-4 shrink-0" />
    <span className="min-w-0 flex-1 break-words py-1">{text}</span>
    {retry && <button type="button" onClick={retry} className="min-h-11 font-semibold underline underline-offset-2">Reintentar</button>}
    {dismiss && <button type="button" aria-label="Cerrar aviso" className="grid size-11 shrink-0 place-items-center rounded-full hover:bg-amber-100" onClick={dismiss}><X size={17} /></button>}
  </div>
}

function useWorkspaceWidth() {
  const root = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(0)
  useLayoutEffect(() => {
    const box = root.current!
    const update = () => setWidth(box.clientWidth)
    update()
    const observer = new ResizeObserver(update)
    observer.observe(box)
    return () => observer.disconnect()
  }, [])
  const listWidth = Math.min(430, Math.max(308, Math.round(width * 0.34)))
  const single = width - listWidth < 430
  const pane = single ? width : width - listWidth
  return { root, single, listWidth, pane }
}

// A background tab may wake after the 24-hour window has expired.
function useServiceClock(chats: CloudChat[], selected: CloudChat | null) {
  const [clock, setClock] = useState(() => Date.now())
  useEffect(() => {
    const now = Date.now()
    let delay = 60_000
    for (const chat of selected ? [...chats, selected] : chats) {
      const remaining = Date.parse(chat.customer_service_window_expires_at || '') - now
      if (remaining > 0) delay = Math.min(delay, remaining + 5)
    }
    const update = () => setClock(Date.now())
    const timer = window.setTimeout(update, delay)
    document.addEventListener('visibilitychange', update)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', update)
    }
  }, [clock, chats, selected])
  return useMemo(() => new Date(clock), [clock])
}

function TemplatePreview({ template, variables, values }: {
  template: MetaTemplate
  variables: TemplateVariable[]
  values: Record<string, string>
}) {
  const text = (part: 'header' | 'body' | 'footer') => {
    const raw = template.components?.find(component => component.type?.toLowerCase() === part)?.text
    const params = variables.filter(item => item.component === part).map(item => values[item.key])
    return raw && previewTemplate(raw, params)
  }
  const header = text('header')
  const footer = text('footer')
  const actions = template.components?.find(part => part.type?.toUpperCase() === 'BUTTONS')?.buttons || []
  return <div className={`${panel.panel} rounded-xl p-3`} aria-label="Vista previa de la plantilla">
    <div className="ml-auto w-fit min-w-40 max-w-[95%] rounded-xl rounded-tr-sm bg-[#dcf8c6] px-3 py-2 text-sm leading-5 text-neutral-900 shadow-sm">
      {header && <p className="mb-1 break-words font-semibold">{header}</p>}
      <p className="whitespace-pre-wrap break-words">{text('body') || template.name}</p>
      {footer && <p className="mt-1 break-words text-xs text-neutral-600">{footer}</p>}
      {actions.map((action, index) => <p key={index} className="mt-2 border-t border-black/10 pt-2 text-center font-medium text-emerald-800">{action.text}</p>)}
    </div>
  </div>
}

const inputStyle = 'mt-1.5 h-11 w-full min-w-0 rounded-xl border border-neutral-300 bg-white px-3 text-[15px] font-normal text-neutral-900 outline-none focus:border-emerald-700 focus:ring-2 focus:ring-emerald-600/15'
const fieldStyle = 'block min-w-0 text-[13px] font-medium text-neutral-800'
const primary = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-full bg-[#008764] px-4 text-sm font-semibold text-white hover:bg-[#007857] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700 disabled:cursor-not-allowed disabled:bg-neutral-200 disabled:text-neutral-600'

type ConsentPurpose = 'utility' | 'marketing'

function TemplateDialog({ recipient, channels, templates, initialLine, sendMessage, onClose, onSent, onWindowClosed, addressCheck,
  consentRequired, onConsentRequired }: {
  recipient?: CloudChat
  addressCheck: 'loading' | 'failed' | null
  channels: CloudChannel[]
  templates: MetaTemplate[]
  initialLine: string
  sendMessage: ReturnType<typeof useCloudSend>
  onClose: () => void
  onSent: (response: SendResponse) => void
  onWindowClosed: (chatID: string) => void
  consentRequired: (purpose: ConsentPurpose) => boolean
  onConsentRequired: (purpose: ConsentPurpose, required: boolean) => void
}) {
  const element = useRef<HTMLDialogElement>(null)
  const inFlight = useRef(false)
  const lines = channels.filter(allowsTemplates)
  const [lineID, setLineID] = useState(recipient?.device_id || initialLine)
  const [templateID, setTemplateID] = useState('')
  const [values, setValues] = useState<Record<string, string>>({})
  const [phone, setPhone] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [restriction, setRestriction] = useState<'all' | 'marketing' | null>(null)
  const sourceElement = useRef<HTMLSelectElement>(null)
  const focusConsent = useRef(false)
  const [permissions, setPermissions] = useState<Partial<Record<ConsentPurpose, { source: string; note: string }>>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const line = lines.find(item => item.id === lineID)
  const privatePeer = !!recipient?.jid.endsWith('@bsuid')
  const privateClosed = privatePeer && !isWindowOpen(recipient || null)
  const choices = templates.filter(item => item.device_id === lineID && templateForPeer(item, privatePeer))
  const template = choices.find(item => item.id === templateID)
  const variables = useMemo(() => templateVariables(template), [template])
  const entered = phone.replace(/[+()\s-]/g, '')
  // Mirror Clarín's local mobile normalization before requesting permission.
  const digits = /^9\d{8}$/.test(entered) ? '51' + entered : entered
  const phoneValid = /^[1-9]\d{6,14}$/.test(digits) && /^\+?[\d()\s-]+$/.test(phone.trim())
  const marketing = template?.category?.toUpperCase() === 'MARKETING'
  const utility = template?.category?.toUpperCase() === 'UTILITY'
  const purpose = marketing ? 'marketing' : 'utility'
  const { source = '', note = '' } = permissions[purpose] || {}
  const noteLength = characterCount(note)
  const blocked = restriction === 'all' || (restriction === 'marketing' && marketing)
  const collectEvidence = !recipient || (!privatePeer && (marketing || utility) && consentRequired(purpose))
  const consentPhone = recipient ? (!privatePeer && formatPhone(recipient.jid)) : (phoneValid && '+' + digits)
  const canSend = Boolean(!addressCheck && !blocked && line && template && templateIsSupportedInInbox(template)
    && (recipient ? recipient.device_id === lineID && (!privatePeer || (confirmed && !privateClosed)) : phoneValid)
    && (!collectEvidence || (confirmed && source && noteLength <= noteLimit))
    && variables.every(variable => values[variable.key]?.trim()))

  useLayoutEffect(() => {
    const dialog = element.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  useLayoutEffect(() => {
    if (!busy && focusConsent.current && sourceElement.current) {
      focusConsent.current = false
      sourceElement.current.focus({ preventScroll: true })
      sourceElement.current.scrollIntoView({ block: 'center' })
    }
  }, [busy, collectEvidence])

  const resetConsent = () => {
    setRestriction(null)
    setConfirmed(false)
    setPermissions({})
    setError('')
  }

  async function send() {
    if (!canSend || inFlight.current || !template || (privatePeer && !isWindowOpen(recipient || null))) return
    const components = buildTemplateComponents(variables, values)
    if (new TextEncoder().encode(JSON.stringify(components)).byteLength > 32 * 1024) {
      setError('Acorta los valores de la plantilla antes de enviar.')
      return
    }
    inFlight.current = true
    setBusy(true)
    setError('')
    const evidence = { opt_in_confirmed: confirmed, opt_in_source: source, opt_in_note: note.trim() }
    const result = await sendMessage({
      type: 'template',
      template_id: template.id,
      template_components: components,
      ...(recipient ? {
        chat_id: recipient.id,
        ...(privatePeer ? { opt_in_confirmed: confirmed } : collectEvidence ? evidence : {}),
      } : { device_id: lineID, to: digits, ...evidence }),
    }, lineID)
    inFlight.current = false
    if (!element.current?.open) return
    setBusy(false)
    if (!result.success) {
      if (privatePeer) setConfirmed(false)
      if (result.status === 422) {
        if (result.data?.code === 'whatsapp_opt_in_required' || result.data?.code === 'whatsapp_marketing_stopped') {
          setRestriction(result.data.code === 'whatsapp_marketing_stopped' ? 'marketing' : 'all')
          setConfirmed(false)
          setPermissions({})
          return
        }
        if (recipient && !privatePeer && (marketing || utility) && result.data?.code === `whatsapp_${purpose}_opt_in_required`) {
          focusConsent.current = true
          setConfirmed(false)
          onConsentRequired(purpose, true)
          if (collectEvidence) setError('Revisa el origen del permiso antes de confirmar.')
          return
        }
      }
      if (recipient && result.data?.code === 'outside_customer_service_window') onWindowClosed(recipient.id)
      setError(sendError(result.error, result.data?.code, result.status))
      return
    }
    if (recipient && collectEvidence) onConsentRequired(purpose, false)
    onSent(result.data || {})
  }

  return <dialog ref={element} aria-labelledby="cloud-template-title" onCancel={event => {
    event.preventDefault()
    if (!inFlight.current) onClose()
  }} onClick={event => {
    if (event.target === element.current && !inFlight.current) onClose()
  }} className="m-auto w-[calc(100%-1rem)] max-w-xl overflow-hidden rounded-2xl bg-white text-left text-neutral-900 shadow-2xl backdrop:bg-slate-950/35">
    <section className="flex max-h-[min(90dvh,var(--app-height,90dvh))] flex-col">
      <header className="flex shrink-0 items-center gap-3 border-b border-neutral-200 px-4 py-3 sm:px-5">
        {recipient ? <ChatAvatar chat={recipient} name={displayName(recipient)} compact /> :
          <span className="grid size-10 shrink-0 place-items-center rounded-full bg-emerald-50 text-emerald-800"><MessageCircle size={21} /></span>}
        <div className="min-w-0 flex-1">
          <h2 id="cloud-template-title" className="text-base font-semibold">{recipient ? 'Enviar plantilla' : 'Nueva conversación'}</h2>
          <p className="truncate text-[13px] text-neutral-600">{recipient ? `${displayName(recipient)} · ${lineName(line)}` : 'WhatsApp Business'}</p>
        </div>
        <button type="button" disabled={busy} onClick={onClose} className={panel.headerAction} aria-label="Cerrar"><X size={20} /></button>
      </header>
      <div data-template-fields className="min-h-0 overflow-y-auto overscroll-contain px-4 py-4 sm:px-5">
        {addressCheck && <p role="status" className="pb-3 text-sm text-neutral-700">
          {addressCheck === 'loading' ? 'Verificando la dirección…' : 'Cierra la plantilla para volver a verificar la dirección.'}
        </p>}
        <fieldset disabled={busy} className="min-w-0 space-y-4">
          {!recipient && <div className="grid gap-3 sm:grid-cols-2">
            <label className={fieldStyle}>Línea de WhatsApp
              <select className={inputStyle} value={line?.id || ''} onChange={event => {
                setLineID(event.target.value)
                setTemplateID('')
                setValues({})
                resetConsent()
              }}>
                {!line && <option value="">Selecciona una línea</option>}
                {lines.map(item => <option key={item.id} value={item.id}>{lineName(item)}{item.name && item.api_display_phone ? ` · ${item.api_display_phone}` : ''}</option>)}
              </select>
            </label>
            <label className={fieldStyle}>Número con código de país
              <input className={inputStyle} type="tel" inputMode="tel" placeholder="+51 999 000 000" value={phone} maxLength={32}
                aria-invalid={Boolean(phone && !phoneValid)} onChange={event => {
                  setPhone(event.target.value)
                  resetConsent()
                }} />
              {phone && !phoneValid && <span className="mt-1 block text-xs font-normal text-amber-800">
                {entered.startsWith('0') ? 'Empieza por el código de país, sin ceros iniciales.' : 'Usa entre 7 y 15 dígitos.'}
              </span>}
              {phoneValid && entered !== digits && <span role="status" className="mt-1 block text-xs font-normal text-neutral-600">Perú · +{digits}</span>}
            </label>
          </div>}
          <label className={fieldStyle}>Plantilla aprobada
            <select className={inputStyle} value={template?.id || ''} disabled={!line || !choices.length} onChange={event => {
              setTemplateID(event.target.value)
              setConfirmed(false)
              setValues({})
              setError('')
            }}>
              <option value="">Selecciona una plantilla</option>
              {choices.map(item => <option key={item.id} value={item.id} disabled={!templateIsSupportedInInbox(item)}>
                {item.name} · {item.language}{templateIsSupportedInInbox(item) ? '' : ' · formato no compatible'}
              </option>)}
            </select>
          </label>
          {!line ? <p role="status" className="text-sm text-amber-800">La línea ya no está disponible.</p>
            : !choices.some(templateIsSupportedInInbox) && <p role="status" className="text-sm text-amber-800">Esta línea no tiene plantillas aprobadas compatibles.</p>}
          {variables.length > 0 && <div className="grid gap-3 sm:grid-cols-2">
            {variables.map(variable => <label key={variable.key} className={fieldStyle}>{variable.label}
              <input value={values[variable.key] || ''} className={inputStyle} maxLength={32 * 1024} onChange={event => {
                const value = event.target.value
                if (privatePeer || marketing || (recipient && collectEvidence)) setConfirmed(false)
                setValues(previous => ({ ...previous, [variable.key]: value }))
              }} />
            </label>)}
          </div>}
          {template && <TemplatePreview template={template} variables={variables} values={values} />}
          {privatePeer && <div className="space-y-3 border-t border-neutral-200 pt-4">
            <h3 className="flex items-center gap-2 text-sm font-semibold"><ShieldCheck aria-hidden size={18} className="text-emerald-700" />Número privado</h3>
            <p className="text-[13px] leading-5 text-neutral-600">Solo se admiten plantillas de utilidad durante las 24 horas posteriores al último mensaje de esta persona.</p>
            {privateClosed ? (!error && <p role="status" className="text-sm text-amber-800">Terminó el plazo de 24 horas para responder.</p>)
              : template && !blocked && <label className="flex min-h-11 cursor-pointer items-start gap-2 text-[13px] leading-5 text-neutral-800">
                <input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} className="mt-0.5 size-4 shrink-0 accent-emerald-700" />
                Confirmo que esta persona autorizó el envío de esta plantilla por WhatsApp.
              </label>}
          </div>}
          {collectEvidence && !blocked && <div className="space-y-3 border-t border-neutral-200 pt-4">
            <h3 className="flex items-center gap-2 text-sm font-semibold"><ShieldCheck aria-hidden size={18} className="text-emerald-700" />
              {marketing ? 'Permiso comercial' : recipient ? 'Permiso para mensajes de servicio' : 'Permiso de contacto'}
            </h3>
            {marketing && <p role="status" id="cloud-marketing-permission" className="text-[13px] leading-5 text-neutral-600">
              Para enviar promociones necesitas autorización expresa. Una consulta por WhatsApp no la acredita.
            </p>}
            {recipient && utility && <p role="status" id="cloud-service-permission" className="text-[13px] leading-5 text-neutral-600">
              Importar el historial no concede permiso de contacto. Registra cómo autorizó esta persona los mensajes de servicio.
            </p>}
            <label className={fieldStyle}>Origen del consentimiento
              <select ref={sourceElement} aria-describedby={marketing ? 'cloud-marketing-permission' : recipient ? 'cloud-service-permission' : undefined} value={source} className={inputStyle} onChange={event => {
                setPermissions({ ...permissions, [purpose]: { source: event.target.value, note } })
                setConfirmed(false)
              }}>
                <option value="">Selecciona cómo dio permiso</option>
                <option value="website_form">Formulario web</option>
                <option value="in_person">Autorización presencial</option>
                <option value="phone_call">Llamada telefónica</option>
                <option value="contract">Contrato o matrícula</option>
                <option value="imported_evidence">Evidencia importada</option>
              </select>
            </label>
            <label className={fieldStyle}>Referencia opcional
              <textarea className={`${inputStyle} !h-16 resize-none py-2`} value={note} onChange={event => setPermissions({ ...permissions, [purpose]: { source, note: event.target.value } })}
                aria-invalid={noteLength > noteLimit} rows={2} placeholder="Fecha, formulario o referencia" />
              {noteLength > noteLimit && <span role="status" className="mt-1 block text-xs font-normal text-red-800">Acorta la referencia a {noteLimit} caracteres.</span>}
            </label>
            <label className="flex min-h-11 cursor-pointer items-start gap-2 text-[13px] leading-5 text-neutral-800">
              <input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} className="mt-0.5 size-4 shrink-0 accent-emerald-700" />
              <span>Confirmo que esta persona autorizó {marketing ? 'recibir promociones' : recipient ? 'recibir mensajes de servicio' : 'el contacto'} por WhatsApp en {consentPhone
                ? <bdi className="whitespace-nowrap font-medium">{consentPhone}</bdi> : 'este número'}.</span>
            </label>
          </div>}
        </fieldset>
      </div>
      {blocked ? <Notice text={restriction === 'marketing'
        ? 'Esta persona desactivó las promociones en WhatsApp. Solo ella puede volver a activarlas.'
        : 'Falta una autorización vigente para esta persona. El envío está bloqueado.'} />
        : error && <Notice text={error} dismiss={() => setError('')} />}
      <footer className="flex shrink-0 items-center justify-end gap-2 border-t border-neutral-200 p-3 sm:px-5">
        <button type="button" onClick={onClose} disabled={busy} className="min-h-11 rounded-full px-3 text-sm font-semibold text-neutral-600 hover:bg-neutral-100">Cancelar</button>
        <button type="button" onClick={() => void send()} disabled={busy || !canSend} className={primary}>
          {busy ? <Loader2 size={17} className="animate-spin" /> : <SendHorizontal size={17} />} Enviar plantilla
        </button>
      </footer>
    </section>
  </dialog>
}

const Timeline = memo(function Timeline({ messages, chat, canReact, compact, today, react, copy }: {
  messages: Message[]
  chat: CloudChat
  canReact: boolean
  compact: boolean
  today: Date
  react: (message: Message, emoji: string) => void
  copy: (message: Message) => void
}) {
  const title = displayName(chat)
  return messages.map((message, index) => {
    const previous = messages[index - 1]
    const date = new Date(message.timestamp)
    const showDate = !previous || new Date(previous.timestamp).toDateString() !== date.toDateString()
    const grouped = groupChatMessages(previous, message)
    return <div key={message.message_id} data-chat-message-id={message.id} className={!previous ? '' : grouped ? 'mt-0.5' : 'mt-3'}>
      {showDate && Number.isFinite(date.getTime()) && <time data-chat-day className={panel.day}
        dateTime={format(date, 'yyyy-MM-dd')} title={format(date, "d 'de' MMMM 'de' yyyy", { locale: es })}>{dayLabel(date, today)}</time>}
      <MessageBubble message={message} contactName={title} groupedWithPrevious={grouped} compactSelection={compact}
        onReact={canReactToCloudMessage(message, canReact) ? react : undefined}
        onCopy={message.body || message.media_filename ? copy : undefined} />
    </div>
  })
})

type ReadingPosition = { top: number; anchor?: string; offset?: number }
interface StoredView {
  device?: string
  messages: Message[]
  position: ReadingPosition
  hasOlder: boolean
  stale?: boolean
  imported?: boolean
  boundary?: string
}

function readingPosition(box: HTMLElement): ReadingPosition {
  const top = box.getBoundingClientRect().top
  for (const row of box.querySelectorAll<HTMLElement>('[data-chat-message-id]')) {
    const rect = row.getBoundingClientRect()
    if (rect.bottom > top) return { top: box.scrollTop, anchor: row.dataset.chatMessageId, offset: rect.top - top }
  }
  return { top: box.scrollTop }
}

// Only the open composer subscribes to edits. The list reads inactive drafts
// when selection or delivery changes, without rendering every row per key.
function createDrafts() {
  const values = new Map<string, string>()
  const listeners = new Set<() => void>()
  return {
    get: (id: string) => values.get(id) || '',
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
    write(id: string, text: string, expected?: string) {
      if (expected !== undefined && values.get(id) !== expected) return
      if (text) values.set(id, text)
      else values.delete(id)
      for (const listener of listeners) listener()
    },
  }
}

function TextComposer({ chat, drafts, sending, compact, onSend, onTemplate, attachment, agentModeRef }: {
  chat: CloudChat
  attachment: React.ReactNode
  agentModeRef: (element: HTMLSpanElement | null) => void
  drafts: ReturnType<typeof createDrafts>
  sending: boolean
  compact: boolean
  onSend: (text: string) => void
  onTemplate?: () => void
}) {
  const draft = useSyncExternalStore(drafts.subscribe, () => drafts.get(chat.id), () => '')
  const length = characterCount(draft)
  const overLimit = length > messageLimit
  const canSend = !sending && length > 0 && !overLimit
  const input = useRef<HTMLTextAreaElement>(null)
  const [emojiOpen, setEmojiOpen] = useState(false)
  const autoHeight = useCallback(() => {
    const box = input.current
    if (!box) return
    box.style.height = 'auto'
    box.style.height = `${box.scrollHeight}px`
  }, [])

  useLayoutEffect(autoHeight, [autoHeight, draft])
  useLayoutEffect(() => {
    const box = input.current
    if (!box) return
    let width = box.clientWidth
    const observer = new ResizeObserver(() => {
      if (box.clientWidth === width) return
      width = box.clientWidth
      autoHeight()
    })
    observer.observe(box)
    return () => observer.disconnect()
  }, [autoHeight])
  useLayoutEffect(() => {
    const box = input.current
    if (!box) return
    const end = box.value.length
    box.setSelectionRange(end, end)
    if (window.matchMedia('(pointer: fine)').matches) box.focus({ preventScroll: true })
  }, [])

  const addEmoji = (emoji: string) => {
    const textarea = input.current
    if (!textarea) return
    const edit = insertTextAtSelection(draft, { start: textarea.selectionStart, end: textarea.selectionEnd }, emoji)
    drafts.write(chat.id, edit.value)
    setEmojiOpen(false)
    requestAnimationFrame(() => {
      textarea.focus({ preventScroll: true })
      textarea.setSelectionRange(edit.selection.start, edit.selection.end)
    })
  }
  const submit = () => {
    if (!canSend || !isWindowOpen(chat)) return
    setEmojiOpen(false)
    input.current?.focus({ preventScroll: true })
    onSend(draft)
  }

  return <footer className={`${panel.composer} focus-within:ring-1 focus-within:ring-emerald-700/30`} data-compact={compact || undefined}>
    {onTemplate && <button type="button" className={panel.action} aria-label="Plantilla" title="Usar plantilla aprobada"
      onClick={onTemplate} disabled={sending}><FileText size={21} strokeWidth={1.8} /></button>}
    {attachment}
    <EmojiPicker onEmojiSelect={addEmoji} isOpen={emojiOpen} onToggle={() => setEmojiOpen(open => !open)} buttonClassName={panel.action} />
    <span ref={agentModeRef} className="contents" />
    <div className={panel.editor}>
      <textarea ref={input} value={draft} aria-label="Escribe un mensaje" placeholder="Escribe un mensaje"
        rows={1} aria-invalid={overLimit} aria-describedby={overLimit ? 'cloud-message-count' : undefined}
        onChange={event => drafts.write(chat.id, event.target.value)} onKeyDown={event => {
          if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing) return
          event.preventDefault()
          if (!event.repeat) submit()
        }} className="block max-h-[min(9rem,30dvh)] min-h-11 w-full resize-none border-0 bg-transparent px-2 py-2.5 text-[16px] leading-6 text-neutral-900 outline-none placeholder:text-neutral-500 focus:ring-0" />
      {length > messageLimit - 200 && <p id="cloud-message-count" role="status"
        className={`pb-1 pr-2 text-right text-xs tabular-nums ${overLimit ? 'font-semibold text-red-800' : 'text-neutral-600'}`}>
        {overLimit && 'Acorta el mensaje · '}{length} / {messageLimit}
      </p>}
    </div>
    <button type="button" onClick={submit} disabled={!canSend} aria-label="Enviar mensaje"
      className={`${panel.action} ${panel.primary}`}>
      {sending ? <Loader2 className="size-5 animate-spin" /> : <SendHorizontal className="size-5" strokeWidth={2} />}
    </button>
  </footer>
}

export default function ChatAPIPage() {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const { actor } = useChatSendActor(scope)
  if (isAuthIdentityChanging(scope)) return <p role="status" className="p-4 text-sm text-neutral-600">Actualizando la sesión…</p>
  if (!actor || !sendActorIsCurrent(actor)) {
    return <div className="p-4 text-sm text-neutral-700">
      <p role="status">Cambió la sesión. Actualiza la bandeja para verificar tu cuenta.</p>
      <button type="button" className={`mt-3 ${primary}`} onClick={() => window.location.reload()}>Actualizar bandeja</button>
    </div>
  }
  return <CloudInbox key={JSON.stringify([scope, actor.accountId, actor.userId, actor.sessionScope])} actor={actor} />
}

function CloudInbox({ actor: initialActor }: { actor: ChatSendActor }) {
  // A change to any actor field remounts this entire workspace.
  const [actor] = useState(initialActor)
  const account = actor.accountId
  const sendMessage = useCloudSend(actor)
  const { root, single, listWidth, pane } = useWorkspaceWidth()
  const { setConversationActive } = useChatMobileChrome()
  const [chats, setChats] = useState<CloudChat[]>([])
  const [channels, setChannels] = useState<CloudChannel[]>([])
  const [templates, setTemplates] = useState<MetaTemplate[]>([])
  const [messages, setMessages] = useState<Message[]>([])
  const [selectedChat, setSelectedChat] = useState<CloudChat | null>(null)
  const [agentModeTarget, setAgentModeTarget] = useState<HTMLSpanElement | null>(null)
  const [search, setSearch] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [filter, setFilter] = useState<View>('all')
  const [lineFilter, setLineFilter] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadingChannels, setLoadingChannels] = useState(true)
  const [loadingMessages, setLoadingMessages] = useState(false)
  const [opening, setOpening] = useState(false)
  const [addressCheck, setAddressCheck] = useState<'loading' | 'failed' | null>(null)
  const [channelError, setChannelError] = useState('')
  const [listError, setListError] = useState('')
  const [historyError, setHistoryError] = useState('')
  const [olderError, setOlderError] = useState('')
  const [notices, setNotices] = useState<Record<string, string>>({})
  const [dialog, setDialog] = useState<'new' | 'reply' | null>(null)
  // Remember only the challenge for this chat, line and purpose. Reopening a dialog
  // must not bypass it or silently reuse the operator's confirmation.
  const [consentChecks, setConsentChecks] = useState<ReadonlySet<string>>(() => new Set())
  const recipientKey = dialog === 'reply' && selectedChat ? JSON.stringify([selectedChat.id, selectedChat.device_id]) : ''
  const [drafts] = useState(createDrafts)
  const [attachments] = useState(createCloudAttachments)
  const [sending, setSending] = useState<Record<string, boolean>>({})
  const [jump, setJump] = useState(false)
  const [hasOlder, setHasOlder] = useState(false)
  const [olderBusy, setOlderBusy] = useState(false)
  const [totalChats, setTotalChats] = useState(0)
  const [moreChatsBusy, setMoreChatsBusy] = useState(false)
  const today = useServiceClock(chats, selectedChat)
  const list = useRef<HTMLDivElement>(null)
  const viewport = useRef<HTMLDivElement>(null)
  const searchField = useRef<HTMLInputElement>(null)
  const pendingScroll = useRef<ReadingPosition | 'end' | null>(null)
  const reading = useRef(new Map<string, StoredView>())
  const offline = useRef(false)
  const latestHistory = useRef(messages)
  const knownLines = useRef(channels)
  const reloadWindow = useRef<Message[] | undefined>(undefined)
  const importWindow = useRef<Message[] | undefined>(undefined)
  const olderBoundary = useRef<string | undefined>(undefined)
  const [pendingImport, setPendingImport] = useState<string | null>(null)
  const messageLease = useRef(new SearchRequestLifecycle())
  const initialHistory = useRef(false)
  const historyLease = useRef(new SearchRequestLifecycle())
  const chatPageLease = useRef(new SearchRequestLifecycle())
  const channelsLease = useRef(new SearchRequestLifecycle())
  const chatSearch = useRef(new SearchRequestLifecycle())
  const searchRef = useRef('')
  const loadingRef = useRef(false)
  const previousQuery = useRef('')
  const displayedChatCount = useRef(0)
  useLayoutEffect(() => { displayedChatCount.current = chats.length }, [chats.length])
  const pendingWindow = useRef<string | null>(null)
  const nearEnd = useRef(true)
  const selectedChatRef = useRef<CloudChat | null>(null)
  const acknowledged = useRef(new Map<string, string>())
  const activeReads = useRef(new Set<string>())
  const recheckRead = useRef<() => void>(() => {})
  const directTarget = useRef<URLSearchParams | null>(null)
  const autoOpenedRef = useRef(false)
  const directLease = useRef(new SearchRequestLifecycle())
  const addressLease = useRef(new SearchRequestLifecycle())
  const changedLines = useRef(new Set<string>())
  const corrections = useRef(new CloudPageCorrections())
  const inFlight = useRef(new Set<string>())
  const activeReactions = useRef(new Map<string, { id: string; confirmed: boolean }>())
  const mounted = useRef(true)

  useLayoutEffect(() => {
    selectedChatRef.current = selectedChat
    latestHistory.current = messages
    knownLines.current = channels
  }, [selectedChat, messages, channels])
  const activeCompact = single && !!selectedChat
  useEffect(() => {
    setConversationActive(activeCompact)
    return () => setConversationActive(false)
  }, [activeCompact, setConversationActive])

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedSearch(search.trim()), SEARCH_DEBOUNCE_MS)
    return () => window.clearTimeout(timer)
  }, [search])

  useEffect(() => {
    mounted.current = true
    const url = new URL(window.location.href)
    if (url.searchParams.has('open')) {
      directTarget.current = new URLSearchParams(url.search)
      url.searchParams.delete('open')
      url.searchParams.delete('device')
      window.history.replaceState(window.history.state, '', url.pathname + url.search + url.hash)
    }
    return () => {
      mounted.current = false
      chatSearch.current.invalidate()
      messageLease.current.invalidate()
      historyLease.current.invalidate()
      chatPageLease.current.invalidate()
      channelsLease.current.invalidate()
      directLease.current.invalidate()
      addressLease.current.invalidate()
    }
  }, [])

  const searchPending = search.trim() !== debouncedSearch
  const showNotice = useCallback((id: string, text: string) => {
    setNotices(previous => ({ ...previous, [id]: text }))
  }, [])

  const cancelDirect = useCallback(() => {
    autoOpenedRef.current = true
    directLease.current.invalidate()
    setOpening(false)
  }, [])

  const newConversation = () => {
    cancelDirect()
    setDialog('new')
  }

  const verifyAddress = useCallback(async (chat: CloudChat) => {
    const lease = addressLease.current.begin()
    setAddressCheck('loading')
    const fresh = await fetchCloudChat(actor, chat.id, chat.device_id, lease.signal)
    if (!addressLease.current.finish(lease) || !mounted.current || !sendActorIsCurrent(actor) ||
        selectedChatRef.current?.id !== chat.id || selectedChatRef.current.device_id !== chat.device_id) return
    if (!fresh) { setAddressCheck('failed'); return }
    setAddressCheck(null)
    const update = (item: CloudChat) => item.id === chat.id && item.device_id === chat.device_id &&
      !item.cloud_address_retired_at ? { ...item, ...fresh } : item
    setSelectedChat(current => current && update(current))
    setChats(current => current.map(update))
    if (fresh.cloud_address_retired_at) setDialog(previous => previous === 'reply' ? null : previous)
  }, [actor])

  const loadChannels = useCallback(async () => {
    const lease = channelsLease.current.begin()
    const [lines, approved] = await Promise.all([
      apiGet<ChannelsResponse>('/api/chat-api/channels', { signal: lease.signal }),
      apiGet<TemplatesResponse>('/api/chat-api/templates', { signal: lease.signal }),
    ])
    if (!channelsLease.current.finish(lease)) return
    setLoadingChannels(false)
    setChannelError(!lines.success ? 'No se pudieron verificar las líneas.' : !approved.success ? 'No se pudieron cargar las plantillas.' : '')
    const next = lines.success ? (lines.data?.channels || []).filter(line => matchesInboxAccount(account, line)) : []
    setChannels(next)
    if (lines.success) setLineFilter(current => next.some(item => item.id === current) ? current : '')
    setTemplates(approved.success ? (approved.data?.templates || []).filter(item =>
      matchesInboxAccount(account, item) && item.status?.toLowerCase() === 'approved' && !!item.device_id) : [])
  }, [account])

  const query = useMemo(() => {
    const params = new URLSearchParams({ limit: '100' })
    if (debouncedSearch) params.set('search', debouncedSearch)
    if (filter !== 'all') params.set(filter, 'true')
    if (lineFilter) params.set('device_ids', lineFilter)
    return params.toString()
  }, [debouncedSearch, filter, lineFilter])

  const loadChats = useCallback(async (silent = false) => {
    if (!mounted.current || searchRef.current !== debouncedSearch || (silent && loadingRef.current)) return
    if (!silent) {
      loadingRef.current = true
      setLoading(true)
      setListError('')
      chatPageLease.current.invalidate()
      setMoreChatsBusy(false)
    }
    const lease = chatSearch.current.begin()
    let response = await apiGet<ChatsResponse>(`/api/chat-api/chats?${query}`, { signal: lease.signal })
    if (!chatSearch.current.isCurrent(lease)) return
    // A review can remove the last request from a chat in a later page.
    // Recheck the loaded window without dropping the operator back to page 1
    // or retaining stale participants. Ordinary chat filters keep their path.
    if (filter === 'requests_only' && previousQuery.current === query && response.success && response.data) {
      const capacity = Math.min(displayedChatCount.current, response.data.total)
      const refreshed = new Map(response.data.chats.map(row => [row.id, row]))
      let offset = response.data.chats.length
      while (offset > 0 && offset < capacity) {
        const more = await apiGet<ChatsResponse>(`/api/chat-api/chats?${query}&offset=${offset}`, { signal: lease.signal })
        if (!chatSearch.current.isCurrent(lease)) return
        if (!more.success || !more.data) { response = more; break }
        if (!more.data.chats.length) break
        for (const row of more.data.chats) refreshed.set(row.id, row)
        offset += more.data.chats.length
      }
      if (response.success && response.data) response = { ...response, data: { ...response.data, chats: [...refreshed.values()] } }
    }
    let verified: CloudChat | undefined
    const active = selectedChatRef.current
    if (response.success && active?.device_id && pendingWindow.current === active.id) {
      // An inbound event can reopen a filtered-out chat. Only server data
      // can renew a window, since history imports may also emit a message.
      if (!response.data?.chats?.some(item => item.id === active.id)) {
        verified = await fetchCloudChat(actor, active.id, active.device_id, lease.signal)
        if (!chatSearch.current.isCurrent(lease)) return
      }
      pendingWindow.current = null
    }
    if (!chatSearch.current.finish(lease)) return
    if (response.success) {
      const next = (response.data?.chats || []).filter(item => matchesInboxAccount(account, item))
      const sameQuery = previousQuery.current === query
      previousQuery.current = query
      if (!sameQuery && list.current) list.current.scrollTop = 0
      setListError('')
      setTotalChats(response.data?.total ?? next.length)
      setChats(current => {
        if (!sameQuery || filter === 'requests_only' || current.length <= 100 || next.length < 100) return next
        const top = new Set(next.map(chat => chat.id))
        return [...next, ...current.filter(chat => !top.has(chat.id))].slice(0, response.data?.total ?? current.length)
      })
      setSelectedChat(current => {
        if (!current || current.cloud_address_retired_at) return current
        return next.find(item => item.id === current.id && item.device_id === current.device_id)
          || (verified?.id === current.id && verified.device_id === current.device_id ? verified : current)
      })
    } else {
      if (filter === 'requests_only' || previousQuery.current !== query) {
        setChats([])
        setTotalChats(0)
      }
      setListError('No se pudieron actualizar las conversaciones.')
    }
    if (!silent) {
      loadingRef.current = false
      setLoading(false)
    }
  }, [query, debouncedSearch, account, actor, filter])

  const requests = useChatRequests(actor, 'whatsapp_cloud_api', lineFilter ? [lineFilter] : [],
    chats.map(row => row.id), () => { if (filter === 'requests_only') void loadChats(true) })

  useEffect(() => { void loadChannels() }, [loadChannels])
  useEffect(() => { void loadChats() }, [loadChats])

  const updateSearch = (value: string) => {
    cancelDirect()
    searchRef.current = value.trim()
    if (value.trim() !== debouncedSearch) {
      chatPageLease.current.invalidate()
      chatSearch.current.invalidate()
      loadingRef.current = false
      setMoreChatsBusy(false)
      setLoading(false)
    }
    setSearch(value)
    if (!value.trim()) setDebouncedSearch('')
    // Clearing an edit can return to the same debounced query after its first
    // request was cancelled. React will not rerun the effect in that case.
    if (value.trim() === debouncedSearch && !loadingRef.current && previousQuery.current !== query) void loadChats()
  }

  const loadMoreChats = async () => {
    if (moreChatsBusy || searchPending || loading || chats.length >= totalChats) return
    const lease = chatPageLease.current.begin()
    setMoreChatsBusy(true)
    const response = await apiGet<ChatsResponse>(`/api/chat-api/chats?${query}&offset=${chats.length}`, { signal: lease.signal })
    if (!chatPageLease.current.finish(lease)) return
    setMoreChatsBusy(false)
    if (!response.success || !response.data) { setListError('No se pudieron cargar más conversaciones.'); return }
    const next = (response.data.chats || []).filter(item => matchesInboxAccount(account, item))
    setTotalChats(next.length ? response.data.total : chats.length)
    setChats(current => {
      const seen = new Set(current.map(item => item.id))
      return [...current, ...next.filter(item => !seen.has(item.id))]
    })
  }

  const loadMessages = useCallback(async (chatID: string, silent = false) => {
    if (!mounted.current || selectedChatRef.current?.id !== chatID) return
    const lease = messageLease.current.begin()
    if (!silent) {
      initialHistory.current = true
      setLoadingMessages(true)
    }
    corrections.current.begin(lease.signal)
    const reconnect = reloadWindow.current
    const previous = reconnect || importWindow.current
    if (previous) setOlderBusy(true)
    const response = await reloadCloudHistory(previous, async (limit, offset) => {
      const path = `/api/chat-api/chats/${chatID}/messages?limit=${limit}` + (offset ? '&offset=' + offset : '')
      const result = await api<MessagesResponse>(path, {
        method: 'GET', signal: lease.signal, headers: actorHeaders(actor), cache: 'no-store',
      })
      if (result.success && !lease.signal.aborted && sendActorIsCurrent(actor)) return result.data?.messages || []
    }, !reconnect && previous ? 'import' : 'reconnect')
    const page = corrections.current.finish(lease.signal, response?.messages || [])
    const active = selectedChatRef.current
    if (!messageLease.current.finish(lease) || active?.id !== chatID || !sendActorIsCurrent(actor)) return
    setLoadingMessages(false)
    if (previous) setOlderBusy(false)
    if (!response) {
      setHistoryError('No se pudieron actualizar los mensajes.')
      return
    }
    reloadWindow.current = undefined
    importWindow.current = undefined
    setHistoryError('')
    const next = page.filter(message => message.chat_id === chatID &&
      matchesInboxAccount(account, message) && (!message.device_id || message.device_id === active.device_id))
    if (nearEnd.current) pendingScroll.current = 'end'
    else if (previous && viewport.current && !pendingScroll.current) pendingScroll.current = readingPosition(viewport.current)
    if (previous) {
      for (const item of next) if (item.is_revoked) clearChatMedia(item.message_id)
    }
    // A partial import can add messages between already visible rows.
    // Only reconnects invalidate previously cached rows.
    setMessages(current => mergeCloudTimeline(current, next, chatID, false, reconnect))
    if (previous || initialHistory.current || next.length < cloudPageSize) {
      olderBoundary.current = response.boundary
      setHasOlder(response.more)
    }
    initialHistory.current = false
  }, [account, actor])

  // Coalesce batches from one line and wait for pagination to finish before
  // taking the snapshot. One further refresh can queue during a slow request.
  useEffect(() => {
    if (!pendingImport || pendingImport !== selectedChat?.id || loadingMessages || olderBusy) return
    const timer = window.setTimeout(() => {
      if (selectedChatRef.current?.id !== pendingImport || !sendActorIsCurrent(actor)) return
      setPendingImport(null)
      importWindow.current = latestHistory.current
      void loadMessages(pendingImport, true)
    }, 850)
    return () => window.clearTimeout(timer)
  }, [actor, loadMessages, loadingMessages, olderBusy, pendingImport, selectedChat?.id])

  const loadOlder = async () => {
    const chat = selectedChatRef.current
    if (!chat || olderBusy || !hasOlder) return
    const lease = historyLease.current.begin()
    setOlderBusy(true)
    corrections.current.begin(lease.signal)
    const boundary = olderBoundary.current
    const offset = olderCloudOffset(messages, boundary)
    const response = await api<MessagesResponse>(`/api/chat-api/chats/${chat.id}/messages?limit=${cloudPageSize}&offset=${offset}`, {
      method: 'GET', signal: lease.signal, headers: actorHeaders(actor), cache: 'no-store',
    })
    const page = corrections.current.finish(lease.signal, response.data?.messages || [])
    if (!historyLease.current.finish(lease) || selectedChatRef.current?.id !== chat.id || !sendActorIsCurrent(actor)) return
    setOlderBusy(false)
    if (!response.success) { setOlderError('No se pudo cargar el historial.'); return }
    setOlderError('')
    const next = page.filter(message => message.chat_id === chat.id &&
      matchesInboxAccount(account, message) && (!message.device_id || message.device_id === chat.device_id))
    const box = viewport.current
    if (box) pendingScroll.current = readingPosition(box)
    olderBoundary.current = boundary && next.length === cloudPageSize ? next[0].id : undefined
    setMessages(current => mergeCloudTimeline(current, next, chat.id, !boundary))
    setHasOlder(next.length === cloudPageSize)
  }

  // Keep only recent reading positions in this account's mounted workspace.
  const rememberReading = useCallback(() => {
    const id = selectedChatRef.current?.id
    const box = viewport.current
    const saved = reading.current
    if (!id || !box) return
    saved.delete(id)
    if (nearEnd.current || !messages.length || messages.length > cloudPageSize * 5) return
    if (saved.size === 5) saved.delete(saved.keys().next().value!)
    saved.set(id, {
      messages, position: readingPosition(box), hasOlder, device: selectedChatRef.current?.device_id,
      stale: !!reloadWindow.current, imported: pendingImport === id || !!importWindow.current, boundary: olderBoundary.current,
    })
  }, [messages, hasOlder, pendingImport])

  const openChat = useCallback((chat: CloudChat) => {
    if (!chat.device_id || chat.canonical_chat_id || !matchesInboxAccount(account, chat) || !sendActorIsCurrent(actor)) return
    cancelDirect()
    if (selectedChatRef.current?.id === chat.id) {
      root.current?.querySelector('textarea')?.focus({ preventScroll: true })
      return
    }
    rememberReading()
    addressLease.current.invalidate()
    setAddressCheck(null)
    historyLease.current.invalidate()
    pendingWindow.current = null
    const entry = reading.current.get(chat.id)
    const saved = entry?.device === chat.device_id ? entry : undefined
    setPendingImport(null)
    pendingScroll.current = saved?.position || 'end'
    reloadWindow.current = saved?.stale ? saved.messages : undefined
    importWindow.current = saved?.imported && !saved.stale ? saved.messages : undefined
    olderBoundary.current = saved?.boundary
    nearEnd.current = !saved
    setJump(!!saved)
    setOlderBusy(false)
    setHasOlder(saved?.hasOlder || false)
    initialHistory.current = !saved
    setHistoryError('')
    setOlderError('')
    selectedChatRef.current = chat
    setSelectedChat(chat)
    if (!chat.cloud_address_retired_at && changedLines.current.has(chat.device_id)) void verifyAddress(chat)
    setMessages(saved && !saved.stale ? saved.messages : [])
    setLoadingMessages(!saved || !!saved.stale)
    void loadMessages(chat.id, !!saved && !saved.stale)
  }, [account, actor, root, rememberReading, loadMessages, cancelDirect, verifyAddress])

  const closeChat = () => {
    cancelDirect()
    addressLease.current.invalidate()
    setAddressCheck(null)
    const index = chats.findIndex(item => item.id === selectedChatRef.current?.id)
    rememberReading()
    historyLease.current.invalidate()
    messageLease.current.invalidate()
    selectedChatRef.current = null
    setSelectedChat(null)
    setMessages([])
    requestAnimationFrame(() => {
      const row = list.current?.querySelectorAll<HTMLButtonElement>('[data-cloud-row]')[index]
      ;(row || searchField.current)?.focus({ preventScroll: true })
    })
  }

  useEffect(() => {
    if (loading || loadingChannels || autoOpenedRef.current || !directTarget.current ||
        selectedChatRef.current || dialog || !sendActorIsCurrent(actor)) return
    autoOpenedRef.current = true
    const ids = directTarget.current.getAll('open')
    const lines = directTarget.current.getAll('device')
    directTarget.current = null
    const fail = () => showNotice('list', 'No se pudo abrir la conversación de este enlace. Comprueba la cuenta y la línea.')
    if (ids.length !== 1 || lines.length > 1 || (lines.length && !channels.some(line => line.id === lines[0]))) {
      fail()
      return
    }
    // Resolve the exact ID even when initial filters or pagination hide it.
    // A manual selection or search cancels a pending link permanently.
    const lease = directLease.current.begin()
    setOpening(true)
    void fetchCloudChat(actor, ids[0], lines[0], lease.signal).then(target => {
      if (!directLease.current.finish(lease) || !mounted.current || selectedChatRef.current || !sendActorIsCurrent(actor)) return
      setOpening(false)
      if (target && channels.some(line => line.id === target.device_id)) openChat(target)
      else fail()
    })
  }, [loading, loadingChannels, actor, channels, dialog, openChat, showNotice])

  useEffect(() => {
    let refresh: number | undefined
    let needsMessages = false
    const schedule = (messages: boolean) => {
      needsMessages ||= messages
      if (refresh !== undefined) return
      refresh = window.setTimeout(() => {
        refresh = undefined
        void loadChats(true)
        if (needsMessages && selectedChatRef.current) void loadMessages(selectedChatRef.current.id, true)
        needsMessages = false
      }, 180)
    }
    const unsubscribe = subscribeWebSocket(event => {
      if (!matchesInboxEvent(account, event) || !sendActorIsCurrent(actor)) return
      const payload = event as { event?: string; account_id?: string; data?: {
        account_id?: string; device_id?: string; chat_id?: string; message?: Message & { provider?: string }
        target_message_id?: string; sender_jid?: string; sender_name?: string; emoji?: string; is_from_me?: boolean; removed?: boolean
        operation_id?: string; provider?: string; cloud_address_retired?: boolean; cloud_sync?: boolean; status?: string
      } }
      const data = payload.data
      const active = selectedChatRef.current
      const chatID = data?.chat_id
      if (chatID && chatID === active?.id && data?.device_id && data.device_id !== active.device_id) return
      const correction = cloudCorrection(payload.event || '', data, account)
      if (correction) {
        const saved = reading.current.get(correction.chat_id)
        if (saved) saved.messages = correctCloudTimeline(saved.messages, correction)
        if (active?.id === correction.chat_id && active.device_id === correction.device_id) {
          corrections.current.record(correction)
          setMessages(current => correctCloudTimeline(current, correction))
        }
        if (correction.new_body === undefined) clearChatMedia(correction.message_id)
        schedule(false)
        return
      }
      if (payload.event === 'new_message' && chatID && data?.message) {
        const message = data.message
        if (message.provider && message.provider !== 'whatsapp_cloud_api') return
        if (chatID === active?.id && message.provider === 'whatsapp_cloud_api' && (!message.device_id || message.device_id === active.device_id)) {
          if (!message.is_from_me && message.chat_id === chatID) pendingWindow.current = chatID
          setMessages(current => mergeCloudTimeline(current, [message], chatID))
        }
        schedule(!message.provider && chatID === active?.id)
      } else if (payload.event === 'message_reaction' && chatID && chatID === active?.id && data?.target_message_id) {
        if (data.provider && data.provider !== 'whatsapp_cloud_api') return
        const target = { ...data, target_message_id: data.target_message_id, account_id: data.account_id || payload.account_id }
        const pending = activeReactions.current.get(chatID + ':' + target.target_message_id)
        if (data.is_from_me && pending && pending.id === data.operation_id) pending.confirmed = true
        setMessages(current => current.map(message => !matchesReactionTarget(message, target) ? message : ({
          ...message,
          reactions: applyReactionMutation(reactionsForMessage(message), {
            targetMessageId: target.target_message_id, senderJid: data.sender_jid, senderName: data.sender_name,
            emoji: data.emoji || '', isFromMe: !!data.is_from_me, removed: !!data.removed, operationId: data.operation_id,
          }),
        })))
      } else if (payload.event === 'chat_update' || payload.event === 'message_status' || payload.event === 'device_status') {
        if (data?.provider && data.provider !== 'whatsapp_cloud_api') return
        if (data?.device_id && data.provider === 'whatsapp_cloud_api') {
          if (payload.event === 'chat_update' && data.cloud_sync === true) {
            // Media IDs can arrive long after the original history batch.
            // Leave inactive threads alone until the operator returns.
            for (const saved of reading.current.values()) {
              if (saved.device === data.device_id) saved.imported = true
            }
            if (active?.device_id === data.device_id) setPendingImport(active.id)
            schedule(false)
            return
          }
          if (payload.event === 'chat_update' && data.cloud_address_retired) {
            changedLines.current.add(data.device_id)
            if (active?.device_id === data.device_id && !active.cloud_address_retired_at) void verifyAddress(active)
          }
          if (payload.event === 'device_status' && data.status === 'disconnected') {
            setChannels(current => current.map(item => item.id === data.device_id ? { ...item, status: 'disconnected' } : item))
          }
        }
        schedule(!chatID || chatID === active?.id)
        if (payload.event === 'device_status') void loadChannels()
      }
    }, () => {
      if (!offline.current || !mounted.current || !sendActorIsCurrent(actor)) return
      offline.current = false
      // The socket does not replay changes made while disconnected. Check
      // line and address first. Revisit inactive histories only on demand.
      for (const line of knownLines.current) changedLines.current.add(line.id)
      for (const saved of reading.current.values()) saved.stale = true
      setLoadingChannels(true)
      void loadChannels()
      const active = selectedChatRef.current
      if (active) {
        if (!active.cloud_address_retired_at) void verifyAddress(active)
        historyLease.current.invalidate()
        reloadWindow.current = latestHistory.current
        void loadMessages(active.id, true)
      }
      void loadChats(true)
    }, () => {
      offline.current = true
    })
    return () => { unsubscribe(); window.clearTimeout(refresh) }
  }, [account, actor, loadChats, loadMessages, loadChannels, verifyAddress])

  const scrollToEnd = () => {
    const box = viewport.current
    if (box) box.scrollTop = box.scrollHeight
    nearEnd.current = true
    setJump(false)
  }

  useLayoutEffect(() => {
    const box = viewport.current
    if (!box || loadingMessages) return
    const position = pendingScroll.current
    if (position && position !== 'end') {
      const anchor = position.anchor && Array.from(box.querySelectorAll<HTMLElement>('[data-chat-message-id]'))
        .find(row => row.dataset.chatMessageId === position.anchor)
      box.scrollTop = anchor
        ? box.scrollTop + anchor.getBoundingClientRect().top - box.getBoundingClientRect().top - (position.offset || 0)
        : position.top
    } else if (position === 'end' || nearEnd.current) scrollToEnd()
    pendingScroll.current = null
  }, [messages, loadingMessages])

  useLayoutEffect(() => {
    const box = viewport.current
    if (!box) return
    const observer = new ResizeObserver(() => {
      if (nearEnd.current) box.scrollTop = box.scrollHeight
    })
    observer.observe(box)
    return () => observer.disconnect()
  }, [selectedChat?.id])

  // GET pages and socket events can both precede a rendered message. Wait
  // for layout, then acknowledge only the visible end of this exact thread.
  useEffect(() => {
    const box = viewport.current
    const chat = selectedChatRef.current
    if (!box || !chat?.device_id || loadingMessages || olderBusy || historyError || dialog || requests.target || addressCheck) return
    const chatID = chat.id
    const latest = messages.findLast(item => item.chat_id === chatID && item.device_id === chat.device_id &&
      !item.is_from_me && !item.is_revoked && item.sender?.origin !== 'history' && matchesInboxAccount(account, item))
    if (!latest?.id || !latest.message_id || latest.is_read !== false || acknowledged.current.get(chatID) === latest.id) return
    let frame = 0
    const mark = async () => {
      frame = 0
      if (!mounted.current || !sendActorIsCurrent(actor) || selectedChatRef.current?.id !== chatID ||
          selectedChatRef.current.device_id !== chat.device_id || messages !== latestHistory.current ||
          document.visibilityState !== 'visible' || !document.hasFocus() || document.querySelector('dialog[open]') ||
          !box.clientHeight || !nearEnd.current || box.scrollHeight - box.scrollTop - box.clientHeight > 4 ||
          activeReads.current.has(chatID) || acknowledged.current.get(chatID) === latest.id) return
      const row = box.querySelector<HTMLElement>(`[data-chat-message-id="${CSS.escape(latest.id)}"]`)
      const rect = row?.getBoundingClientRect()
      const bounds = box.getBoundingClientRect()
      if (!rect?.height || rect.bottom <= bounds.top || rect.top >= bounds.bottom) return
      activeReads.current.add(chatID)
      const read = await api<{ unread_count?: number; warning?: string; read_through?: string }>(`/api/chat-api/chats/${chatID}/read`, {
        method: 'POST', headers: actorHeaders(actor), body: JSON.stringify({ through_message_id: latest.id }),
      })
      activeReads.current.delete(chatID)
      if (!mounted.current || !sendActorIsCurrent(actor)) return
      if (!read.success || (read.data?.read_through && read.data.read_through !== latest.message_id)) {
        showNotice(chatID, 'No se pudo marcar la conversación como leída.')
      } else {
        acknowledged.current.set(chatID, latest.id)
        if (read.data?.warning) showNotice(chatID, read.data.warning)
        setChats(current => current.map(item => item.id === chatID && item.device_id === chat.device_id && item.last_message_at === chat.last_message_at
          ? { ...item, unread_count: read.data?.unread_count ?? 0 } : item))
      }
      // A second live arrival may have rendered while this receipt was in flight.
      if (latestHistory.current !== messages && selectedChatRef.current?.id === chatID) recheckRead.current()
    }
    const schedule = () => { if (!frame) frame = window.requestAnimationFrame(() => void mark()) }
    recheckRead.current = schedule
    schedule()
    box.addEventListener('scroll', schedule, { passive: true })
    window.addEventListener('focus', schedule)
    document.addEventListener('visibilitychange', schedule)
    document.addEventListener('close', schedule, true)
    return () => {
      recheckRead.current = () => {}
      window.cancelAnimationFrame(frame)
      box.removeEventListener('scroll', schedule)
      window.removeEventListener('focus', schedule)
      document.removeEventListener('visibilitychange', schedule)
      document.removeEventListener('close', schedule, true)
    }
  }, [account, actor, addressCheck, dialog, requests.target, historyError, loadingMessages, messages, olderBusy, selectedChat?.id, selectedChat?.device_id, showNotice])

  const selectedChannel = channels.find(channel => channel.id === selectedChat?.device_id)
  const windowOpen = isWindowOpen(selectedChat)
  const privatePeer = !!selectedChat?.jid.endsWith('@bsuid')
  const connected = !loadingChannels && !addressCheck && allowsText(selectedChannel)
  const newLine = channels.find(item => (!lineFilter || item.id === lineFilter) && allowsTemplates(item)
    && templates.some(template => template.device_id === item.id && templateIsSupportedInInbox(template)))
  const templateReady = !loadingChannels && !addressCheck && !selectedChat?.cloud_address_retired_at && (!privatePeer || windowOpen) && allowsTemplates(selectedChannel)
    && templates.some(item => item.device_id === selectedChannel?.id && templateForPeer(item, privatePeer) && templateIsSupportedInInbox(item))
  const canReact = connected && windowOpen
  const sendingHere = !!(selectedChat && sending[selectedChat.id])
  const currentNotice = selectedChat && notices[selectedChat.id]

  // A slow reply for A must never clear a new draft or scroll conversation B.
  const latestChats = useRef(loadChats)
  useLayoutEffect(() => { latestChats.current = loadChats }, [loadChats])

  const confirmSend = (id: string, response: SendResponse) => {
    const message = response.message
    const active = selectedChatRef.current
    if (message && active?.id === id && message.chat_id === id && matchesInboxAccount(account, message)
        && (!message.device_id || message.device_id === active.device_id)) {
      pendingScroll.current = 'end'
      setMessages(current => mergeCloudTimeline(current, [message], id))
    }
    if (response.warning) showNotice(id, response.warning)
    void latestChats.current(true)
  }

  const closeWindow = useCallback((chatID: string) => {
    setSelectedChat(current => current?.id === chatID ? { ...current, customer_service_window_expires_at: undefined } : current)
    setChats(current => current.map(item => item.id === chatID ? { ...item, customer_service_window_expires_at: undefined } : item))
  }, [])

  const sendReply = async (value: string | CloudAttachmentDraft) => {
    const chat = selectedChatRef.current
    if (!chat?.device_id || chat.id !== selectedChat?.id || chat.device_id !== selectedChat.device_id ||
        !connected || !isWindowOpen(chat) || inFlight.current.has(chat.id) || !sendActorIsCurrent(actor)) return
    const attempt = typeof value === 'string' ? undefined : attachments.begin(cloudAttachmentKey(chat), value)
    if (typeof value === 'string' ? !value.trim() || characterCount(value) > messageLimit : !attempt) return
    inFlight.current.add(chat.id)
    setSending(current => ({ ...current, [chat.id]: true }))
    showNotice(chat.id, '')
    const response = await sendMessage(typeof value === 'string'
      ? { chat_id: chat.id, type: 'text', body: value.trim() }
      : { chat_id: chat.id, type: 'attachment', file: value.file, body: value.body.trim(), client_operation_id: attempt!.operationID },
    chat.device_id)
    if (!mounted.current) return
    inFlight.current.delete(chat.id)
    setSending(current => ({ ...current, [chat.id]: false }))
    if (!response.success) {
      const code = response.data?.code
      const reason = sendError(response.error, code, response.status)
      if (attempt) attempt.finish(reason, cloudOutcomeUncertain(response.status, code))
      if (!attempt || code === 'outside_customer_service_window' || code === 'cloud_channel_not_ready') showNotice(chat.id, reason)
      if (code === 'outside_customer_service_window') closeWindow(chat.id)
      if (code === 'cloud_channel_not_ready') void loadChannels()
      return
    }
    if (typeof value === 'string') drafts.write(chat.id, '', value)
    else attempt?.finish()
    confirmSend(chat.id, response.data || {})
  }

  const templateSent = (result: SendResponse) => {
    setDialog(null)
    if (dialog === 'new') {
      if (result.chat && matchesInboxAccount(account, result.chat)) {
        openChat(result.chat)
        confirmSend(result.chat.id, result)
      } else {
        showNotice('list', result.warning || 'Plantilla enviada. Actualiza la lista para ver la conversación.')
        void loadChats(true)
      }
    } else if (selectedChat) {
      confirmSend(selectedChat.id, result)
    }
  }

  const reactToCloudMessage = useCallback(async (message: Message, emoji: string) => {
    const chat = selectedChatRef.current
    if (!chat?.device_id || !canReact || !canReactToCloudMessage(message, isWindowOpen(chat))) return
    if (!sendActorIsCurrent(actor)) { showNotice(chat.id, changedSession); return }
    const target = { chat_id: chat.id, account_id: chat.account_id, device_id: chat.device_id, target_message_id: message.message_id }
    const matches = (item: Message) => item.id === message.id && matchesReactionTarget(item, target)
    if (!matches(message)) return
    const previousReactions = reactionsForMessage(message)
    const requestedEmoji = hasOwnReaction(previousReactions, emoji) ? '' : emoji
    const key = chat.id + ':' + message.message_id
    // Reactions use a separate endpoint. Its operation_id correlates the
    // response and socket echo, but is not an idempotent send receipt.
    if (activeReactions.current.has(key)) return
    const operationID = crypto.randomUUID()
    const pending = { id: operationID, confirmed: false }
    activeReactions.current.set(key, pending)
    setMessages(current => current.map(item => !matches(item) ? item : ({
      ...item,
      reactions: applyReactionMutation(reactionsForMessage(item), {
        targetMessageId: message.message_id, senderJid: SELF_REACTION_ACTOR, senderName: 'Tú',
        emoji: requestedEmoji, isFromMe: true, removed: requestedEmoji === '', operationId: operationID,
      }),
    })))
    const response = await api<{ state?: string; operation_id?: string; code?: string }>(
      `/api/chat-api/chats/${chat.id}/messages/${encodeURIComponent(message.message_id)}/reaction`,
      {
        method: 'PUT', headers: actorHeaders(actor), signal: AbortSignal.timeout(30_000),
        body: JSON.stringify({ device_id: chat.device_id, emoji: requestedEmoji, operation_id: operationID }),
      },
    )
    if (!mounted.current || activeReactions.current.get(key) !== pending) return
    activeReactions.current.delete(key)
    const matched = response.data?.operation_id === operationID
    if (matched && response.data?.state === 'provider_applied_local_pending') {
      showNotice(chat.id, 'Meta aplicó la reacción. Falta guardarla en Clarín.')
      return
    }
    if (pending.confirmed || (matched && response.success && response.data?.state === 'applied')) return
    const uncertain = response.success || !response.status || response.status === 408 || response.status >= 500
    if (selectedChatRef.current?.id === chat.id) {
      setMessages(current => current.map(item => {
        if (!matches(item)) return item
        const reactions = reactionsForMessage(item)
        const own = reactions.find(reaction => reaction.is_from_me)
        if (own && own.operation_id !== operationID) return item
        return { ...item, reactions: [...reactions.filter(reaction => !reaction.is_from_me), ...previousReactions.filter(reaction => reaction.is_from_me)] }
      }))
    }
    const code = response.data?.code
    if (code === 'outside_customer_service_window') closeWindow(chat.id)
    showNotice(chat.id, uncertain ? 'Meta no confirmó la reacción. Revisa la conversación antes de repetirla.'
      : code === 'meta_send_rejected' ? 'Meta rechazó la reacción.'
      : sendError('No se pudo actualizar la reacción.', code, response.status))
  }, [actor, canReact, closeWindow, showNotice])

  const copyCloudMessage = useCallback(async (message: Message) => {
    const text = message.body || message.media_filename || ''
    if (!text) return
    try {
      await navigator.clipboard.writeText(text)
    } catch {
      if (message.chat_id) showNotice(message.chat_id, 'No se pudo copiar el mensaje.')
    }
  }, [showNotice])

  const focusRow = (index: number) => {
    if (index < 0) { searchField.current?.focus(); return }
    list.current?.querySelectorAll<HTMLButtonElement>('[data-cloud-row]')[index]?.focus()
  }
  const resetFilters = () => {
    setFilter('all')
    setLineFilter('')
    updateSearch('')
    searchField.current?.focus()
  }
  const hasFilters = !!debouncedSearch || !!lineFilter || filter !== 'all'
  const narrow = pane < 560
  const listCompact = (single ? pane : listWidth) < 360
  const serviceTime = selectedChat ? serviceLabel(selectedChat, today) : undefined
  const idle = !chats.length && !hasFilters
  const initial = loading && !chats.length
  const channelMissing = !loadingChannels && !channelError && !channels.length
  const canStart = !loadingChannels && !!newLine
  const startHint = canStart ? 'Nueva conversación con plantilla' : 'Necesitas una línea conectada y una plantilla aprobada.'

  return <div ref={root} data-cloud-inbox data-layout={single ? 'compact' : 'split'}
    className="clarin-messaging relative flex h-full min-h-0 min-w-0 flex-1 overflow-hidden bg-white">
    <aside aria-label="Conversaciones de WhatsApp Business" style={{ width: single ? '100%' : listWidth }}
      className={`${inbox.inbox} ${activeCompact ? 'hidden' : 'flex'} min-h-0 shrink-0 flex-col overflow-hidden bg-white ${single ? '' : 'border-r border-neutral-200'}`}>
      <div className={inbox.header}>
        <div className={inbox.toolbar}>
          <h1 className="mr-1 shrink-0 text-[22px] font-bold tracking-[-.5px]">Chat API</h1>
          {channels.length > 1 ? (
            <label className="relative flex min-w-0 flex-1 items-center">
              <select aria-label="Filtrar por línea" value={lineFilter} onChange={event => { cancelDirect(); setLineFilter(event.target.value) }}
                className="h-10 min-w-0 flex-1 appearance-none truncate rounded-full border border-neutral-200 bg-white pl-3 pr-7 text-[13px] font-medium hover:bg-neutral-50 focus-visible:outline-emerald-700">
                <option value="">{listCompact ? 'Líneas' : 'Todas las líneas'}</option>
                {channels.map(item => <option key={item.id} value={item.id}>{lineName(item)}</option>)}
              </select>
              <ChevronDown aria-hidden size={15} className="pointer-events-none absolute right-2" />
            </label>
          ) : <div className="flex min-w-0 flex-1 items-center pl-1">
            {channels[0] && <span title={lineName(channels[0])} className="inline-flex min-w-0 items-center gap-1.5 rounded-full bg-[#f6f5f4] px-2.5 py-1.5 text-xs font-medium text-neutral-700">
              <span className={`size-2 shrink-0 rounded-full ${allowsText(channels[0]) ? 'bg-emerald-600' : 'bg-amber-600'}`} />
              <span className="truncate">{lineName(channels[0])}</span>
              <span className="sr-only">{allowsText(channels[0]) ? 'Conectada' : 'Sin envío'}</span>
            </span>}
          </div>}
          <RequestButton workspace={requests} />
          <Link href={settingsURL} className={panel.headerAction} aria-label="Configurar WhatsApp Business" title="Configurar WhatsApp Business"><Settings size={20} strokeWidth={1.8} /></Link>
          <button type="button" onClick={newConversation} disabled={!canStart} aria-label="Nueva conversación con plantilla"
            title={startHint} aria-describedby={!canStart ? 'cloud-start-help' : undefined}
            className={`${inbox.add} grid size-11 shrink-0 place-items-center focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700 disabled:cursor-not-allowed disabled:opacity-40`}>
            <Plus size={22} />
          </button>
          {!canStart && <span className="sr-only" id="cloud-start-help">{startHint}</span>}
        </div>
        <div className={inbox.search}>
          <Search aria-hidden className="size-[18px] shrink-0" />
          <input ref={searchField} type="text" maxLength={100} placeholder="Buscar conversación" aria-label="Buscar conversación"
            value={search} onChange={event => updateSearch(event.target.value)} aria-busy={searchPending || loading}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing) return
              if (event.key === 'Escape' && search) { event.preventDefault(); updateSearch('') }
              if (event.key === 'Enter') {
                event.preventDefault()
                if (searchPending) setDebouncedSearch(search.trim())
                else if (!loading && chats.length) openChat(chats[0])
              }
              if (event.key === 'ArrowDown' && !searchPending && !loading) { event.preventDefault(); focusRow(0) }
            }} className="h-full min-w-0 flex-1 border-0 bg-transparent text-[15px] text-neutral-900 outline-none focus:ring-0" />
          {(searchPending || (loading && !!chats.length)) && <Loader2 aria-label="Buscando conversaciones" className="size-4 shrink-0 animate-spin" />}
          {search && <button type="button" onClick={() => { updateSearch(''); searchField.current?.focus() }}
            className="grid size-10 shrink-0 place-items-center rounded-full hover:bg-neutral-200" aria-label="Limpiar búsqueda de conversaciones"><X size={16} /></button>}
        </div>
        <div className={inbox.filters}>
          <div role="group" aria-label="Filtrar conversaciones">
            {filters.map(([key, label]) => <button key={key} type="button" aria-pressed={filter === key}
              onClick={() => { cancelDirect(); setFilter(key) }}>{label}</button>)}
            <RequestFilter workspace={requests} selected={filter === 'requests_only'} onClick={() => { cancelDirect(); setFilter('requests_only') }} />
          </div>
        </div>
      </div>

      <div ref={list} aria-busy={loading} className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-2 pb-2 [scrollbar-width:thin]">
        {channelError && <Notice text={channelError} retry={() => void loadChannels()} />}
        {listError && <Notice text={listError} retry={() => void loadChats()} />}
        {notices.list && <Notice text={notices.list} dismiss={() => showNotice('list', '')} />}
        {opening && <p role="status" className="flex items-center gap-2 p-3 text-sm text-neutral-700">
          <Loader2 className="size-4 animate-spin text-emerald-700" />Abriendo conversación…
        </p>}
        {initial ? <div className="grid h-40 place-items-center"><Loader2 role="status" aria-label="Cargando conversaciones" className="size-5 animate-spin text-emerald-700" /></div>
          : !chats.length && !listError && !channelError && <div className="mx-auto flex max-w-xs flex-col items-center px-4 py-12 text-center">
            <span className="mb-3 grid size-12 place-items-center rounded-full bg-neutral-100 text-neutral-600">
              {channelMissing ? <ShieldCheck /> : hasFilters ? <Search /> : <Inbox />}
            </span>
            <h2 className="text-base font-semibold">{channelMissing ? 'Conecta tu número' : hasFilters ? 'Sin coincidencias' : 'Aún no hay conversaciones'}</h2>
            <p className="mt-1 text-sm leading-5 text-neutral-600">{channelMissing ? 'Configura WhatsApp Business para recibir mensajes en Clarín.'
              : hasFilters ? 'Prueba con otro nombre o cambia los filtros.' : 'Los mensajes que recibas en esta línea aparecerán aquí.'}</p>
            {channelMissing ? <Link className={`mt-4 ${primary}`} href={settingsURL}>Ir a configuración</Link>
              : hasFilters ? <button type="button" className="mt-1 min-h-11 text-sm font-semibold text-emerald-800" onClick={resetFilters}>Ver todas</button>
              : single && canStart && <button type="button" className={`mt-4 ${primary}`} onClick={newConversation}>Iniciar conversación</button>}
          </div>}
        {chats.map((chat, index) => {
          const name = displayName(chat)
          const active = selectedChat?.id === chat.id
          const unread = chat.unread_count > 0
          const draft = active ? '' : drafts.get(chat.id)
          const showLine = channels.length > 1 && !lineFilter && chat.device_name
          const closed = !isWindowOpen(chat)
          return <button key={chat.id} type="button" data-cloud-row aria-current={active ? 'true' : undefined}
            onClick={() => openChat(chat)}
            onKeyDown={event => {
              if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault()
                focusRow(index + (event.key === 'ArrowDown' ? 1 : -1))
              }
              if (event.key === 'Escape') searchField.current?.focus()
            }}
            className={`${inbox.row} relative min-h-[72px] w-full text-left`}>
            {active && <span aria-hidden className="absolute left-0 h-8 w-[3px] rounded-full bg-emerald-700" />}
            <ChatAvatar chat={chat} name={name} />
            <span className="min-w-0 flex-1">
              <span className="flex items-baseline gap-2">
                <span dir="auto" title={name} className={`min-w-0 truncate text-base leading-6 text-neutral-950 ${unread ? 'font-semibold' : 'font-normal'}`}>
                  <SearchHighlight text={name} query={debouncedSearch} />
                </span>
                {showLine && <span title={chat.device_name} className="max-w-[38%] shrink-0 truncate rounded-md bg-black/[.045] px-1.5 text-[11px] leading-4 text-neutral-600">{chat.device_name}</span>}
                <time dateTime={chat.last_message_at} className={`ml-auto shrink-0 text-xs tabular-nums ${unread ? 'font-semibold text-emerald-700' : 'text-[#666563]'}`}>
                  {formatTime(chat.last_message_at)}
                </time>
              </span>
              <span className="flex min-w-0 items-center gap-1.5">
                <span dir="auto" className={`min-w-0 flex-1 truncate text-sm leading-5 ${unread ? 'font-medium text-neutral-800' : 'text-[#636260]'}`}>
                  {sending[chat.id] ? <span className="font-medium text-emerald-800">Enviando…</span> : draft
                    ? <><span className="font-medium text-emerald-800">Borrador · </span>{draft}</> : chatPreview(chat)}
                </span>
                <RequestBadge count={requests.markers.counts[chat.id]} />
                {notices[chat.id] && <AlertCircle aria-label="Aviso pendiente" className="size-4 shrink-0 text-amber-700" />}
                {closed && <Clock3 aria-label="Ventana cerrada" className="size-4 shrink-0 text-neutral-500" />}
                {unread && <span className="grid h-5 min-w-5 shrink-0 place-items-center rounded-full bg-emerald-700 px-1.5 text-xs font-semibold text-white">{chat.unread_count}</span>}
              </span>
            </span>
          </button>
        })}
        {chats.length < totalChats && <button type="button" disabled={moreChatsBusy || searchPending} onClick={() => void loadMoreChats()}
          className="min-h-11 w-full text-sm font-medium text-emerald-800 hover:bg-neutral-50">{moreChatsBusy ? 'Cargando…' : 'Ver más conversaciones'}</button>}
      </div>
    </aside>

    <section aria-label="Conversación" data-cloud-thread
      onDragOver={event => { if (event.dataTransfer.types.includes('Files')) event.preventDefault() }}
      onDrop={event => { if (event.dataTransfer.types.includes('Files')) event.preventDefault() }}
      className={`${selectedChat ? panel.panel : 'bg-[#f7f6f4]'} ${single && !selectedChat ? 'hidden' : 'flex'} relative h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden`}>
      {!selectedChat ? (
        <div className="flex flex-1 flex-col items-center justify-center px-7 text-center">
          <div className="relative mb-5 grid size-20 place-items-center rounded-[26px] bg-white text-[#128467] shadow-[0_3px_14px_#201f1e0c]">
            <MessageCircle size={44} strokeWidth={1.5} />
            <span aria-hidden className="absolute flex gap-1">{[1, 2, 3].map(key => <span key={key} className="size-1 rounded-full bg-current" />)}</span>
          </div>
          <h2 className="text-2xl font-medium tracking-tight text-neutral-900">WhatsApp Business</h2>
          <p className="mt-2 max-w-xs text-[15px] leading-6 text-neutral-600">{channelMissing
            ? 'Conecta una línea oficial para comenzar.' : idle
              ? 'Recibe mensajes en Clarín o inicia una conversación con una plantilla aprobada.'
              : 'Selecciona una conversación para ver los mensajes de tu línea oficial.'}</p>
          {canStart && <button type="button" onClick={newConversation} className={`mt-5 ${primary}`}><Plus size={18} />Nueva conversación</button>}
        </div>
      ) : <>
        <header className={panel.header} data-compact={narrow || undefined}>
          <div className="flex min-w-0 flex-1 items-center gap-1">
            {single && <button type="button" aria-label="Volver a conversaciones" onClick={closeChat} className={panel.headerAction}><ArrowLeft size={21} /></button>}
            <div className="flex min-w-0 items-center gap-2 sm:gap-3">
              <ChatAvatar chat={selectedChat} name={displayName(selectedChat)} compact />
              <div className="min-w-0">
                <h2 className="truncate text-base font-normal leading-[22px] text-[#181a19]">{displayName(selectedChat)}</h2>
                <p className={`truncate text-[#696763] ${pane < 384 ? 'text-xs leading-4' : 'text-[13px] leading-[18px]'}`}>
                  {privatePeer ? 'Número privado' : formatPhone(selectedChat.jid, selectedChat.contact_phone)}
                  {pane < 355 ? <br /> : ' · '}{selectedChat.device_name || lineName(selectedChannel)}
                </p>
              </div>
            </div>
          </div>
          <RequestButton workspace={requests} chat={{ id: selectedChat.id, name: displayName(selectedChat) }} />
          <span title={serviceTime} className={`flex shrink-0 items-center gap-1.5 rounded-full text-xs font-medium ${narrow ? 'mr-1 p-2' : 'px-3 py-2'} ${windowOpen ? 'bg-emerald-50 text-emerald-800' : 'bg-amber-50 text-amber-900'}`}>
            <Clock3 aria-hidden size={15} />
            {narrow ? <>
              <span className="sr-only">{serviceTime}</span>
              <span aria-hidden>{windowOpen ? format(new Date(selectedChat.customer_service_window_expires_at!), 'HH:mm') : selectedChat.cloud_address_retired_at ? 'Cambió' : 'Cerrada'}</span>
            </> : serviceTime}
          </span>
        </header>

        {connected && !privatePeer && !selectedChat.cloud_address_retired_at &&
          <AgentChatNotice actor={actor} chat={selectedChat} last={messages.at(-1)}
            modeTarget={agentModeTarget ?? undefined} compact={narrow} />}
        <div className="relative flex min-h-0 flex-1 flex-col">
          <div ref={viewport} data-chat-messages-viewport data-width={pane >= 672 ? 'wide' : narrow ? 'mobile' : 'compact'}
            aria-label="Historial de mensajes" role="region" tabIndex={0} onScroll={event => {
              const box = event.currentTarget
              nearEnd.current = box.scrollHeight - box.scrollTop - box.clientHeight < 90
              setJump(!nearEnd.current)
            }} className={`${panel.viewport} relative min-h-0 min-w-0 flex-1 overflow-y-auto overscroll-contain focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-emerald-700`}>
            {loadingMessages ? <div className="grid h-full place-items-center"><Loader2 role="status" aria-label="Cargando mensajes" className="size-6 animate-spin text-emerald-700" /></div>
              : !messages.length ? <div className="grid h-full place-items-center">
                {!historyError && <span className="rounded-full bg-white px-4 py-2 text-sm text-neutral-600 shadow-sm">Sin mensajes guardados</span>}
              </div>
              : <div className="flow-root min-w-0">
                {hasOlder && <button type="button" disabled={olderBusy} onClick={() => void loadOlder()}
                  className="mx-auto mb-3 flex min-h-11 items-center gap-2 rounded-full bg-white px-4 text-[13px] font-medium text-emerald-800 shadow-sm hover:bg-neutral-50">
                  {olderBusy ? <Loader2 className="size-4 animate-spin" /> : <History size={16} />} Ver mensajes anteriores
                </button>}
                <Timeline messages={messages} chat={selectedChat} canReact={canReact} compact={narrow}
                  today={today} react={reactToCloudMessage} copy={copyCloudMessage} />
              </div>}
          </div>
          {jump && <button type="button" onClick={scrollToEnd} className={panel.jump} aria-label="Ir al último mensaje"><ChevronDown size={23} /></button>}
        </div>

        {olderError && <Notice text={olderError} retry={() => void loadOlder()} dismiss={() => setOlderError('')} />}
        {historyError && <Notice text={historyError} retry={() => void loadMessages(selectedChat.id, !!messages.length)} />}
        {currentNotice && <Notice text={currentNotice} dismiss={() => showNotice(selectedChat.id, '')} />}
        {loadingChannels ? <div role="status" className={panel.composer}><span className="p-3 text-sm text-neutral-600">Verificando la línea…</span></div>
          : selectedChat.cloud_address_retired_at ? (
            <footer role="status" className="mx-2 mb-[max(.5rem,env(safe-area-inset-bottom))] flex shrink-0 items-start gap-3 rounded-2xl bg-white p-4 text-sm leading-5 shadow-sm sm:m-3">
              <div>
                <p className="font-medium text-neutral-900">Esta dirección de WhatsApp cambió</p>
                <p className="mt-0.5 text-[13px] text-neutral-600">Puedes consultar el historial. Para seguir conversando, espera un mensaje desde la nueva dirección.</p>
              </div>
            </footer>
          ) : addressCheck ? (
            addressCheck === 'loading'
              ? <div role="status" className={panel.composer}><span className="p-3 text-sm text-neutral-600">Verificando la dirección…</span></div>
              : <Notice text="No se pudo verificar la dirección." retry={() => void verifyAddress(selectedChat)} />
          ) : connected && windowOpen ? (
            <TextComposer key={selectedChat.id} chat={selectedChat} compact={narrow} agentModeRef={setAgentModeTarget}
              drafts={drafts} sending={sendingHere}
              attachment={<CloudAttachment files={attachments} chat={selectedChat} disabled={sendingHere}
                name={displayName(selectedChat)} line={selectedChat.device_name || lineName(selectedChannel)} onSend={file => void sendReply(file)} />}
              onSend={text => void sendReply(text)} onTemplate={templateReady ? () => setDialog('reply') : undefined} />
          ) : (
            <footer className="mx-2 mb-[max(.5rem,env(safe-area-inset-bottom))] flex shrink-0 flex-wrap items-center justify-center gap-2 rounded-2xl bg-white p-3 shadow-sm sm:m-3">
              <div className="min-w-[min(100%,210px)] flex-1 text-sm leading-5 text-neutral-700">
                <p className="font-medium text-neutral-900">{!connected ? 'Envío no disponible' : 'Terminó el plazo de 24 horas'}</p>
                <p className="mt-0.5 text-[13px] text-neutral-600">{!connected ? channelError || 'Vuelve a conectar esta línea para responder.'
                  : privatePeer ? 'Espera un mensaje de esta persona para responder.'
                    : templateReady ? 'Puedes enviar una plantilla aprobada.' : channelError || 'Esta línea necesita una plantilla aprobada compatible.'}</p>
              </div>
              {channelError ? <button className={primary} type="button" onClick={() => void loadChannels()}><RefreshCw size={16} />Reintentar</button>
                : templateReady ? <button className={primary} type="button" disabled={sendingHere} onClick={() => setDialog('reply')}><FileText size={17} />Usar plantilla</button>
                  : (!connected || !privatePeer) && <Link className="inline-flex min-h-11 items-center rounded-full bg-neutral-100 px-3 text-sm font-semibold" href={settingsURL}>Configuración</Link>}
            </footer>
          )}
      </>}
    </section>

    <ChatRequestsDialog workspace={requests} visit={async (row, signal) => {
      const target = await fetchCloudChat(actor, row.chat_id, row.device_id, signal)
      if (!target || signal.aborted || !channels.some(line => line.id === target.device_id)) return false
      if (lineFilter && lineFilter !== row.device_id) setLineFilter(row.device_id)
      openChat(target)
      return true
    }} />
    {dialog && (dialog === 'new' || (selectedChat && !selectedChat.cloud_address_retired_at)) && <TemplateDialog key={recipientKey || 'new'}
      addressCheck={loadingChannels ? 'loading' : dialog === 'reply' ? addressCheck : null}
      consentRequired={purpose => consentChecks.has(purpose + recipientKey)} onConsentRequired={(purpose, required) => {
        if (recipientKey) setConsentChecks(previous => {
          const next = new Set(previous)
          if (required) next.add(purpose + recipientKey)
          else next.delete(purpose + recipientKey)
          return next
        })
      }}
      sendMessage={sendMessage} onWindowClosed={closeWindow} channels={channels} templates={templates} initialLine={newLine?.id || ''}
      recipient={dialog === 'reply' ? selectedChat || undefined : undefined} onClose={() => setDialog(null)} onSent={templateSent} />}
  </div>
}
