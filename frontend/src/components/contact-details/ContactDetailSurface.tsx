'use client'

import { ObservationEditor } from '@/components/observations/ObservationEditor'
import { ExpandableObservationText } from '@/components/observations/ExpandableObservationText'
import { ObservationText } from '@/components/observations/ObservationText'
import { ContactReference } from '@/components/contact-review/ContactReference'
import type { ComponentType, ForwardedRef, ReactElement, ReactNode } from 'react'
import { cloneElement, forwardRef, isValidElement, useCallback, useEffect, useImperativeHandle, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  AlertCircle,
  Briefcase,
  Building2,
  Cake,
  ChevronDown,
  ChevronUp,
  CircleUserRound,
  Cloud,
  CloudOff,
  Clock3,
  CreditCard,
  Edit2,
  FileText,
  Info,
  Loader2,
  ListTodo,
  Mail, Maximize2, Minimize2,
  Map,
  MapPin,
  MessageCircle,
  MessageSquarePlus,
  Phone,
  Pin,
  Plus,
  RefreshCw,
  Save,
  SlidersHorizontal,
  Smartphone,
  Tag,
  Trash2,
  User,
  X,
} from 'lucide-react'
import ContactAvatarControl from '@/components/ContactAvatarControl'
import { validateWhatsAppUsername, whatsappUsername } from '@/lib/whatsappUsername'
import ContactUsernameMessage from '@/components/chat/ContactUsernameMessage'
import ContactMemberships from './ContactMemberships'
import RelatedTasksPanel from '@/components/task-work/RelatedTasksPanel'
import ContactTagEditor from './ContactTagEditor'
import type { Observation } from '@/types/contact'
import type {
  ContactProfileContact,
  ContactProfileContext,
  ContactProfileAvailableTag,
  ContactProfileCustomFieldPatch,
  ContactProfileEditableField,
  ContactProfileExtraPhonePatch,
  ContactProfilePatch,
} from '@/types/contact-profile'
import { useContactProfile } from './useContactProfile'
import { useGoogleContactSync } from './useGoogleContactSync'
import CrmDetailAccordion, { defaultCrmDetailAccordionState, type CrmDetailSectionKey } from '@/components/crm-detail/CrmDetailAccordion'
import { activityAuthorLabel } from '@/components/crm-detail/ScopedActivityPanel'
import { beginQuickTagMutation, reconcileQuickTagMutation, rollbackQuickTagMutation } from './quickTagMutation'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields'
import { useContainerWidth } from '@/components/responsive/useContainerWidth'
import { clearSubmittedNote, contactFieldColumns, contactTagForeground, hasContactNoteDraft } from './contactExperience'
import { useDialogTabTrap } from '@/components/programs/useDialogTabTrap'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'

interface ContactDetailSurfaceProps {
  contactId: string
  context: ContactProfileContext
  initialContact?: Partial<ContactProfileContact> | null
  title?: string
  subtitle?: string
  onClose: () => void
  onContactChange?: (contact: ContactProfileContact) => void
  onObservationChange?: () => void
  /** Opens a module-owned composer while Contact identity remains read-only. */
  onAddContextObservation?: () => void
  onSendMessage?: (phone: string) => void
  sendingMessage?: boolean
  messageError?: string
  messageNotice?: string
  messageDisabled?: boolean
  checkingMessage?: boolean
  messageLabel?: string
  onPrepareMessage?: (phone: string) => void
  canStartUsername?: boolean
  onUsernameLinked?: (chatId: string, deviceId: string, contactId: string) => Promise<void>
  onRetryMessage?: () => void
  onDeleteContact?: (contact: ContactProfileContact) => void
  /** Context-specific content follows the shared CRM accordion stack in every module. */
  contextContent?: ReactNode
  /** Additional information owned by the surrounding module. */
  contextSummary?: ReactNode
  /** Module-owned fields shown after canonical Contact data. */
  contextDetails?: ReactNode
  expanded?: boolean
  onExpand?: () => void
  lineInfo?: ReactNode
  /** Canonical Clarin Work tasks related to the CRM entity. */
  relatedTasks?: ReactNode
  /** Visible context actions such as Observation and Task. */
  quickActions?: ReactNode
  hideHeader?: boolean
  parentOwnsScroll?: boolean
  readOnly?: boolean
  /** Disables module-context mutations while keeping canonical Contact editing independent. */
  contextActionsDisabled?: boolean
  className?: string
}

export interface ContactDetailSurfaceHandle {
  /** Checks draft protection without closing or changing navigation history. */
  canClose: () => boolean
  /** Runs the same dirty-draft protection used by the surface close controls. */
  requestClose: () => boolean
}

interface ProfileField {
  key: Exclude<ContactProfileEditableField, 'name' | 'custom_name' | 'notes'>
  label: string
  placeholder: string
  icon: ComponentType<{ className?: string }>
  inputType?: 'text' | 'email' | 'tel' | 'number' | 'date'
  format?: (value: string | number) => string
}

const profileFields: ProfileField[] = [
  { key: 'phone', label: 'Teléfono principal', placeholder: 'Agregar teléfono', icon: Phone, inputType: 'tel' },
  { key: 'email', label: 'Correo', placeholder: 'Agregar correo', icon: Mail, inputType: 'email' },
  { key: 'last_name', label: 'Apellidos', placeholder: 'Agregar apellidos', icon: User },
  { key: 'short_name', label: 'Nombre corto', placeholder: 'Agregar nombre corto', icon: CircleUserRound },
  { key: 'dni', label: 'DNI', placeholder: 'Agregar DNI', icon: CreditCard },
  { key: 'birth_date', label: 'Fecha de nacimiento', placeholder: 'Agregar fecha de nacimiento', icon: Cake, inputType: 'date', format: value => formatDate(String(value)) },
  { key: 'age', label: 'Edad', placeholder: 'Agregar edad', icon: Clock3, inputType: 'number', format: value => `${value} años` },
  { key: 'company', label: 'Organización', placeholder: 'Agregar organización', icon: Building2 },
  { key: 'ocupacion', label: 'Ocupación', placeholder: 'Agregar ocupación', icon: Briefcase },
  { key: 'address', label: 'Dirección', placeholder: 'Agregar dirección', icon: MapPin },
  { key: 'distrito', label: 'Distrito', placeholder: 'Agregar distrito', icon: Map },
]

type ContactEditDraft = Record<ContactProfileEditableField, string>

type EmbeddablePanelProps = {
  embedded?: boolean
  onCountChange?: (count: number) => void
}

function embedOperationalPanel(node: ReactNode, onCountChange: (count: number) => void) {
  if (!isValidElement<EmbeddablePanelProps>(node)) return node
  const element = node as ReactElement<EmbeddablePanelProps>
  const originalCountChange = element.props.onCountChange
  return cloneElement(element, {
    embedded: true,
    onCountChange: (count: number) => {
      onCountChange(count)
      originalCountChange?.(count)
    },
  })
}

function contactEditDraft(contact: ContactProfileContact): ContactEditDraft {
  return {
    name: fieldDraft(contact, 'name'),
    custom_name: fieldDraft(contact, 'custom_name'),
    last_name: fieldDraft(contact, 'last_name'),
    short_name: fieldDraft(contact, 'short_name'),
    phone: fieldDraft(contact, 'phone'),
    whatsapp_username: fieldDraft(contact, 'whatsapp_username'),
    email: fieldDraft(contact, 'email'),
    company: fieldDraft(contact, 'company'),
    age: fieldDraft(contact, 'age'),
    dni: fieldDraft(contact, 'dni'),
    birth_date: fieldDraft(contact, 'birth_date'),
    address: fieldDraft(contact, 'address'),
    distrito: fieldDraft(contact, 'distrito'),
    ocupacion: fieldDraft(contact, 'ocupacion'),
    notes: fieldDraft(contact, 'notes'),
  }
}

function cleanText(value: unknown) {
  return typeof value === 'string' ? value.trim() : ''
}

function displayName(contact: ContactProfileContact) {
  return cleanText(contact.custom_name)
    || cleanText(contact.name)
    || cleanText(contact.push_name)
    || cleanText(contact.short_name)
    || whatsappUsername(contact)
    || cleanText(contact.phone)
    || 'Contacto sin nombre'
}

function ContactUsernames({ contact }: { contact: ContactProfileContact }) {
  const declared = cleanText(contact.whatsapp_username)
  const observed = cleanText(contact.observed_whatsapp_username)
  const title = displayName(contact)
  const same = declared.toLowerCase() === observed.toLowerCase()
  const row = (name: string, source: string) => (
    <span className="mt-0.5 block break-all text-xs text-slate-600">
      {title !== `@${name}` && <span className="mr-1.5 font-semibold text-emerald-800">@{name}</span>}
      <span className="text-slate-500">{source}</span>
    </span>
  )
  return <>
    {observed && row(observed, same ? 'En WhatsApp y en la ficha' : 'Informado por WhatsApp')}
    {declared && !same && row(declared, 'Registrado en la ficha')}
  </>
}

function formatDate(value: string) {
  if (!value) return ''
  const normalized = value.slice(0, 10)
  const [year, month, day] = normalized.split('-')
  return year && month && day ? `${day}/${month}/${year}` : value
}

function fieldValue(contact: ContactProfileContact, field: ProfileField) {
  const value = contact[field.key]
  if (value === null || value === undefined || value === '') return ''
  return field.format ? field.format(value) : String(value)
}

function fieldDraft(contact: ContactProfileContact, field: ContactProfileEditableField) {
  const value = contact[field]
  if (value === null || value === undefined) return ''
  if (field === 'birth_date') return String(value).slice(0, 10)
  return String(value)
}

function formatCustomFieldValue(value: ContactProfileContact['custom_field_values'][number]) {
  if (value.value_bool !== null && value.value_bool !== undefined) return value.value_bool ? 'Sí' : 'No'
  if (value.value_number !== null && value.value_number !== undefined) return String(value.value_number)
  if (value.value_date) return formatDate(value.value_date)
  if (Array.isArray(value.value_json) && value.value_json.length > 0) return value.value_json.join(', ')
  return cleanText(value.value_text)
}

function customFieldPatch(value: ContactProfileContact['custom_field_values'][number]): ContactProfileCustomFieldPatch {
  return {
    field_id: value.field_id,
    value_text: value.value_text ?? null,
    value_number: value.value_number ?? null,
    value_date: value.value_date ? String(value.value_date).slice(0, 10) : null,
    value_bool: value.value_bool ?? null,
    value_json: Array.isArray(value.value_json) ? value.value_json : null,
  }
}

function customFieldDraft(value: ContactProfileContact['custom_field_values'][number]) {
  if (value.field_type === 'checkbox') return value.value_bool ? 'true' : 'false'
  if (value.field_type === 'multi_select') return JSON.stringify(Array.isArray(value.value_json) ? value.value_json : [])
  if (value.field_type === 'number' || value.field_type === 'currency') return value.value_number === null || value.value_number === undefined ? '' : String(value.value_number)
  if (value.field_type === 'date') return value.value_date ? String(value.value_date).slice(0, 10) : ''
  return value.value_text || ''
}

function parseMultiDraft(value: string | undefined) {
  try {
    const parsed = JSON.parse(value || '[]')
    return Array.isArray(parsed) ? parsed.filter(item => typeof item === 'string') as string[] : []
  } catch {
    return []
  }
}

function observationTypeLabel(type: string) {
  switch (type) {
    case 'attendance': return 'Asistencia'
    case 'call': return 'Llamada'
    case 'meeting': return 'Reunión'
    case 'email': return 'Correo'
    case 'whatsapp': return 'WhatsApp'
    default: return 'Nota'
  }
}

function observationTypeClass(type: string) {
  if (type === 'attendance') return 'border-emerald-200 bg-emerald-50 text-emerald-700'
  if (type === 'call') return 'border-blue-200 bg-blue-50 text-blue-700'
  if (type === 'meeting') return 'border-violet-200 bg-violet-50 text-violet-700'
  return 'border-slate-200 bg-slate-50 text-slate-600'
}

function observationDate(value: string) {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return date.toLocaleString('es-PE', { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' })
}

function ContactDetailSurfaceImpl({
  contactId,
  context,
  initialContact,
  title = 'Detalles',
  subtitle = 'Perfil del contacto',
  onClose,
  onContactChange,
  onObservationChange,
  onAddContextObservation,
  onSendMessage,
  sendingMessage = false,
  messageError,
  messageNotice: availabilityNotice,
  messageDisabled = false,
  checkingMessage = false,
  messageLabel = 'Mensaje',
  onPrepareMessage,
  canStartUsername,
  onUsernameLinked,
  onRetryMessage,
  onDeleteContact,
  contextContent,
  contextSummary,
  contextDetails,
  lineInfo, expanded, onExpand,
  relatedTasks,
  quickActions,
  hideHeader = false,
  parentOwnsScroll = false,
  readOnly = false,
  contextActionsDisabled = false,
  className = '',
}: ContactDetailSurfaceProps, forwardedRef: ForwardedRef<ContactDetailSurfaceHandle>) {
  const profile = useContactProfile({ contactId, context, initialContact, onContactChange })
  useEffect(() => {
    if (!readOnly && profile.capabilities.can_view && profile.contact?.id === contactId) onPrepareMessage?.(profile.contact.phone || '')
  }, [contactId, profile.capabilities.can_view, profile.contact?.id, profile.contact?.phone, profile.contact?.jid, profile.contact?.whatsapp_username, onPrepareMessage, readOnly])
  const usernameTarget = canStartUsername && onUsernameLinked && onSendMessage && !readOnly && !sendingMessage && !checkingMessage &&
    profile.contact?.id === contactId && !profile.contact.phone && !profile.contact.do_not_contact &&
    profile.capabilities.can_lookup_whatsapp_username && profile.contact.whatsapp_username
  // A click can take over a pending phone preflight. Opening still verifies the
  // exact device and contact on the server before any conversation is started.
  const canResolveOnClick = checkingMessage && profile.capabilities.can_view &&
    !!profile.contact?.phone && !profile.contact.do_not_contact
  const messageNotice = usernameTarget ? '' : availabilityNotice
  const surfaceSessionKey = profile.sessionKey || `${contactId}:${context.type}:${context.id}`
  const surfaceKeyRef = useRef(surfaceSessionKey)
  surfaceKeyRef.current = surfaceSessionKey
  const surfaceGenerationRef = useRef(0)
  const mountedRef = useRef(true)
  const surfaceLease = () => ({ key: surfaceSessionKey, generation: surfaceGenerationRef.current })
  const isCurrentSurface = (session: ReturnType<typeof surfaceLease>) => session.key === surfaceKeyRef.current && session.generation === surfaceGenerationRef.current
  const googleSync = useGoogleContactSync({
    contactId,
    context,
    contactSynced: Boolean(profile.contact?.google_sync),
    onSyncedChange: profile.updateGoogleSyncLocally,
  })
  const [showObservationComposer, setShowObservationComposer] = useState(false)
  const [historyOpen, setHistoryOpen] = useState(false)
  const [quickField, setQuickField] = useState<'phone'|'email'|'custom_name'|'whatsapp_username'|null>(null)
  const [quickValue, setQuickValue] = useState('')
  const [quickError, setQuickError] = useState('')
  const historyStarted = useRef('')
  const [newObservation, setNewObservation] = useState('')
  const [newFormatted, setNewFormatted] = useState(false)
  const [editFormatted, setEditFormatted] = useState(false)
  const [observationActionError, setObservationActionError] = useState('')
  const [visibleObservations, setVisibleObservations] = useState(5)
  const [editingObservation, setEditingObservation] = useState<Observation | null>(null)
  const [editingObservationDraft, setEditingObservationDraft] = useState('')
  const [editMode, setEditMode] = useState(false)
  const [editDraft, setEditDraft] = useState<ContactEditDraft | null>(null)
  const [editDirty, setEditDirty] = useState(false)
  const dates = useOperationalDateFields()
  const contactEditDirty = editDirty || dates.dirty
  const [phoneDraft, setPhoneDraft] = useState<ContactProfileExtraPhonePatch[]>([])
  const [tagCreating, setTagCreating] = useState(false)
  const [quickTagCreating, setQuickTagCreating] = useState(false)
  const [tagDraft, setTagDraft] = useState<ContactProfileAvailableTag[]>([])
  const [customFieldDraftValues, setCustomFieldDraftValues] = useState<Record<string, string>>({})
  const [collectionError, setCollectionError] = useState('')
  const [quickTagDraft, setQuickTagDraft] = useState<ContactProfileAvailableTag[]>([])
  const [quickTagsOpen, setQuickTagsOpen] = useState(false)
  const [quickTagError, setQuickTagError] = useState('')
  const [quickTagPendingId, setQuickTagPendingId] = useState<string | null>(null)
  const [quickTagRetry, setQuickTagRetry] = useState<ContactProfileAvailableTag[] | null>(null)
  const [accordionOpen, setAccordionOpen] = useState(defaultCrmDetailAccordionState)
  const [detailsShown, setContactDataExpanded] = useState(false)
  const [relatedTaskCount, setRelatedTaskCount] = useState(0)
  const { ref: surfaceRef, width: surfaceWidth } = useContainerWidth<HTMLDivElement>()
  const fieldColumns = contactFieldColumns(Math.max(0, (surfaceWidth >= 840 ? surfaceWidth * 0.43 : surfaceWidth) - 64))
  const observationComposerRef = useRef<HTMLTextAreaElement>(null)
  const newObservationRevisionRef = useRef(0)
  const editingObservationRevisionRef = useRef(0)
  const observationSavingRef = useRef(false)
  const [observationFeedback, setObservationFeedback] = useState('')
  const quickTagRequestRef = useRef(0)
  const editorFocusRef = useRef<HTMLElement | null>(null)
  const editorRef = useRef<HTMLDivElement>(null)
  const [pendingAdminAction, setPendingAdminAction] = useState<{ type: 'delete-note'; observation: Observation } | { type: 'google-desync' } | null>(null)
  const [adminActionSaving, setAdminActionSaving] = useState(false)
  const adminActionPendingRef = useRef(false)
  const adminDialogRef = useRef<HTMLDivElement>(null)
  const adminReturnFocusRef = useRef<HTMLElement | null>(null)

  useEffect(() => {
    mountedRef.current = true
    surfaceGenerationRef.current += 1
    setShowObservationComposer(false)
    newObservationRevisionRef.current += 1
    editingObservationRevisionRef.current += 1
    observationSavingRef.current = false
    setObservationFeedback('')
    setHistoryOpen(false)
    setQuickField(null); setQuickValue(''); setQuickError('')
    setNewObservation('')
    setNewFormatted(false)
    setEditFormatted(false)
    setObservationActionError('')
    setVisibleObservations(5)
    setEditingObservation(null)
    setEditingObservationDraft('')
    setEditMode(false)
    setEditDraft(null)
    setEditDirty(false)
    dates.reset()
    setPhoneDraft([])
    setTagDraft([])
    setCustomFieldDraftValues({})
    setCollectionError('')
    setQuickTagsOpen(false)
    setQuickTagError('')
    setQuickTagPendingId(null)
    setQuickTagRetry(null)
    quickTagRequestRef.current += 1
    setAccordionOpen(defaultCrmDetailAccordionState())
    setContactDataExpanded(false)
    setRelatedTaskCount(0)
    setPendingAdminAction(null)
    setAdminActionSaving(false)
    adminActionPendingRef.current = false
    return () => { mountedRef.current = false; surfaceGenerationRef.current += 1 }
  }, [surfaceSessionKey])

  useEffect(() => {
    setQuickTagDraft(profile.contact?.structured_tags || [])
  }, [contactId, profile.contact?.structured_tags])

  const missingFields = useMemo(
    () => profile.contact ? profileFields.filter(field => !fieldValue(profile.contact!, field)) : [],
    [profile.contact],
  )
  const visibleFields = useMemo(() => {
    if (!profile.contact) return []
    return profileFields.filter(field => Boolean(fieldValue(profile.contact!, field)))
  }, [profile.contact])
  const customFields = useMemo(
    () => (profile.contact?.custom_field_values || []).map(value => ({ value, display: formatCustomFieldValue(value) })),
    [profile.contact?.custom_field_values],
  )
  const canEdit = profile.capabilities.can_edit && !readOnly
  const canManageAvatar = profile.capabilities.can_manage_avatar && !readOnly
  const canManageObservations = profile.capabilities.can_manage_observations && !readOnly
  const mutationPolicyRef = useRef({ canEdit, canManageObservations, readOnly, contextActionsDisabled, onAddContextObservation })
  mutationPolicyRef.current = { canEdit, canManageObservations, readOnly, contextActionsDisabled, onAddContextObservation }
  const isCurrentIdentity = () => mountedRef.current && surfaceSessionKey === surfaceKeyRef.current
  const canWriteContact = () => isCurrentIdentity() && mutationPolicyRef.current.canEdit
  const canWriteObservation = () => isCurrentIdentity() && mutationPolicyRef.current.canManageObservations
  const canMessage = () => isCurrentIdentity() && !mutationPolicyRef.current.readOnly
  const adminConfirmationVisible = Boolean(pendingAdminAction) && !readOnly && (pendingAdminAction?.type === 'google-desync' ? canEdit : canManageObservations)
  useDialogTabTrap(adminConfirmationVisible, adminDialogRef)
  useOperationalOverlayRegistration(adminConfirmationVisible, `contact-admin-confirmation:${surfaceSessionKey}`)
  useEffect(() => {
    if (!adminConfirmationVisible) return
    const frame = requestAnimationFrame(() => adminDialogRef.current?.focus())
    const escape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault(); event.stopImmediatePropagation()
      if (!adminActionPendingRef.current) setPendingAdminAction(null)
    }
    document.addEventListener('keydown', escape, true)
    return () => {
      cancelAnimationFrame(frame)
      document.removeEventListener('keydown', escape, true)
      if (!mutationPolicyRef.current.readOnly) requestAnimationFrame(() => {
        const target = adminReturnFocusRef.current
        if (target?.isConnected && !target.closest('[hidden], [inert]')) target.focus()
      })
    }
  }, [adminConfirmationVisible])
  const wide = surfaceWidth >= 840
  const contactDataExpanded = detailsShown || wide
  const quickDirty = Boolean(quickField && profile.contact && quickValue !== fieldDraft(profile.contact, quickField))
  const defaultTasks = useMemo(() => <RelatedTasksPanel scope={{ contactId }} readOnly={readOnly} />, [contactId, readOnly])
  useEffect(() => {
    if (!profile.capabilities.can_view || !profile.observationCount || profile.observationsLoaded || profile.observationsLoading ||
        historyStarted.current === surfaceSessionKey) return
    historyStarted.current = surfaceSessionKey
    void profile.refreshObservations(true)
  }, [surfaceSessionKey, profile.observationCount, profile.capabilities.can_view, profile.observationsLoaded, profile.observationsLoading, profile.refreshObservations])
  const startQuickEdit = (field: NonNullable<typeof quickField>) => {
    if (!profile.contact || !canWriteContact() || profile.saving) return
    if (quickDirty && !window.confirm('¿Descartar el cambio pendiente?')) return
    setQuickField(field); setQuickValue(fieldDraft(profile.contact, field)); setQuickError('')
  }
  const saveQuick = async () => {
    if (!quickField || !canWriteContact() || profile.saving) return
    const session = surfaceLease()
    const value = quickValue.trim()
    if (quickField === 'whatsapp_username') {
      const error = validateWhatsAppUsername(value)
      if (error) { setQuickError(error); return }
    }
    const result = await profile.updateContact({ [quickField]: (quickField === 'whatsapp_username' ? value.replace(/^@/, '') : value) || null })
    if (!isCurrentSurface(session)) return
    if (result.success) setQuickField(null)
    else setQuickError(result.error || 'No se pudo guardar el cambio.')
  }
  const embeddedRelatedTasks = useMemo(() => embedOperationalPanel(relatedTasks || defaultTasks, setRelatedTaskCount), [relatedTasks, defaultTasks])

  const setSectionOpen = (section: CrmDetailSectionKey, open = true) => {
    setAccordionOpen(current => ({ ...current, [section]: open }))
  }

  const toggleHistory = () => {
    const next = !historyOpen
    setHistoryOpen(next)
    setObservationActionError('')
    if (next && profile.observationsLoaded && profile.observationsHasMore && profile.observations.length <= 2) void profile.loadMoreObservations()
    if (next && !profile.observationsLoaded && !profile.observationsLoading) void profile.refreshObservations()
  }

  const enterEditMode = () => {
    if (!profile.contact || !canWriteContact() || profile.saving) return
    if (quickDirty && !window.confirm('¿Descartar el cambio pendiente?')) return
    setQuickField(null)
    dates.reset()
    setEditDraft(contactEditDraft(profile.contact))
    setPhoneDraft(profile.contact.extra_phones.map(phone => ({ id: phone.id, phone: phone.phone, label: phone.label || '' })))
    setTagDraft(profile.contact.structured_tags)
    const valuesByField = new globalThis.Map(profile.contact.custom_field_values.map(value => [value.field_id, value]))
    const drafts = Object.fromEntries(profile.customFieldDefinitions.map(definition => {
      const value = valuesByField.get(definition.id)
      return [definition.id, value ? customFieldDraft(value) : definition.field_type === 'multi_select' ? '[]' : '']
    }))
    profile.contact.custom_field_values.forEach(value => { if (!(value.field_id in drafts)) drafts[value.field_id] = customFieldDraft(value) })
    setCustomFieldDraftValues(drafts)
    setEditDirty(false)
    setCollectionError('')
    setEditMode(true)
    requestAnimationFrame(() => editorRef.current?.scrollIntoView?.({ block: 'start' }))
  }

  const abandonEdit = () => {
    if (!canWriteContact()) return
    if (contactEditDirty && !window.confirm('Hay cambios del contacto sin guardar. ¿Deseas descartarlos?')) return
    dates.reset()
    setEditMode(false)
    setEditDraft(null)
    setEditDirty(false)
    setCollectionError('')
  }

  const changedNoteFormat = Boolean(editingObservation && editFormatted !== !!editingObservation.formatted)
  const canClose = useCallback(() => {
    if (quickDirty && !window.confirm('¿Descartar el cambio pendiente?')) return false
    if (editMode && contactEditDirty && !window.confirm('Hay cambios del contacto sin guardar. ¿Deseas cerrar y descartarlos?')) return false
    if ((changedNoteFormat || hasContactNoteDraft(newObservation, editingObservationDraft, editingObservation ? editingObservation.notes || '' : undefined))
      && !window.confirm('Hay una nota sin guardar. ¿Deseas cerrar y descartarla?')) return false
    return true
  }, [quickDirty, contactEditDirty, editMode, newObservation, editingObservationDraft, editingObservation, changedNoteFormat])

  const requestClose = useCallback(() => {
    if (!canClose()) return false
    onClose()
    return true
  }, [canClose, onClose])

  useImperativeHandle(forwardedRef, () => ({ canClose, requestClose }), [canClose, requestClose])

  const updateEditDraft = (field: ContactProfileEditableField, value: string) => {
    if (!canWriteContact()) return
    setEditDraft(current => current ? { ...current, [field]: value } : current)
    setEditDirty(true)
    setCollectionError('')
  }

  const saveCompleteContact = async () => {
    if (!canWriteContact() || !editDraft || !profile.contact || profile.saving || tagCreating) return
    if (!dates.validate()) return
    const usernameError = validateWhatsAppUsername(editDraft.whatsapp_username)
    if (usernameError) { setCollectionError(usernameError); return }
    const session = surfaceLease()
    const ageText = editDraft.age.trim()
    const age = ageText ? Number(ageText) : null
    if (age !== null && (!Number.isInteger(age) || age < 1 || age > 150)) {
      setCollectionError('La edad debe estar entre 1 y 150 años.')
      return
    }
    const cleaned = phoneDraft.map(phone => ({ id: phone.id, phone: phone.phone.trim(), label: phone.label?.trim() || null }))
    if (cleaned.some(phone => !phone.phone)) {
      setCollectionError('Completa el teléfono o elimina esa fila antes de guardar.')
      return
    }
    const normalized = cleaned.map(phone => phone.phone.replace(/\D/g, '') || phone.phone.toLowerCase())
    const primaryPhone = editDraft.phone.replace(/\D/g, '')
    if (new Set(normalized).size !== normalized.length || (primaryPhone && normalized.includes(primaryPhone))) {
      setCollectionError('No se puede registrar el mismo teléfono más de una vez.')
      return
    }
    let result
    try {
      const customFieldValues = profile.customFieldDefinitions.map(definition => {
        const draft = customFieldDraftValues[definition.id] || ''
        const edited: ContactProfileCustomFieldPatch = { field_id: definition.id }
        if (definition.field_type === 'number' || definition.field_type === 'currency') {
          const numberValue = draft.trim() === '' ? null : Number(draft)
          if (numberValue !== null && !Number.isFinite(numberValue)) throw new Error(`El campo ${definition.name} debe ser numérico.`)
          edited.value_number = numberValue
        } else if (definition.field_type === 'date') edited.value_date = dates.value(`custom:${definition.id}`, draft) || null
        else if (definition.field_type === 'checkbox') edited.value_bool = draft === '' ? null : draft === 'true'
        else if (definition.field_type === 'multi_select') {
          const selected = JSON.parse(draft || '[]') as string[]
          edited.value_json = selected.length > 0 ? selected : null
        } else edited.value_text = draft.trim() || null
        const hasValue = edited.value_text !== null && edited.value_text !== undefined
          || edited.value_number !== null && edited.value_number !== undefined
          || edited.value_date !== null && edited.value_date !== undefined
          || edited.value_bool !== null && edited.value_bool !== undefined
          || Array.isArray(edited.value_json) && edited.value_json.length > 0
        if (definition.is_required && !hasValue) throw new Error(`Completa el campo obligatorio ${definition.name}.`)
        return edited
      })
      const definitionIDs = new Set(profile.customFieldDefinitions.map(definition => definition.id))
      profile.contact.custom_field_values.forEach(value => {
        if (!definitionIDs.has(value.field_id)) customFieldValues.push(customFieldPatch(value))
      })
      result = await profile.updateContact({
        name: editDraft.name.trim() || null,
        custom_name: editDraft.custom_name.trim() || null,
        last_name: editDraft.last_name.trim() || null,
        short_name: editDraft.short_name.trim() || null,
        phone: editDraft.phone.trim() || null,
        whatsapp_username: editDraft.whatsapp_username.trim().replace(/^@/, '') || null,
        email: editDraft.email.trim() || null,
        company: editDraft.company.trim() || null,
        age,
        dni: editDraft.dni.trim() || null,
        birth_date: dates.value('birth_date', editDraft.birth_date) || null,
        address: editDraft.address.trim() || null,
        distrito: editDraft.distrito.trim() || null,
        ocupacion: editDraft.ocupacion.trim() || null,
        tag_ids: tagDraft.map(tag => tag.id),
        extra_phones: cleaned,
        custom_field_values: customFieldValues,
      })
    } catch (error) {
      if (!isCurrentSurface(session)) return
      setCollectionError(error instanceof Error ? error.message : 'Revisa los campos personalizados.')
      return
    }
    if (!isCurrentSurface(session)) return
    if (!result.success) {
      setCollectionError(result.error || 'No se pudo guardar el contacto.')
      return
    }
    setCollectionError('')
    setEditMode(false)
    setEditDraft(null)
    setEditDirty(false)
    dates.reset()
  }

  useEffect(() => {
    if (!editMode) return
    const handleBeforeUnload = (event: BeforeUnloadEvent) => {
      if (!contactEditDirty) return
      event.preventDefault()
      event.returnValue = ''
    }
    const handleEscape = (event: KeyboardEvent) => {
      if (mutationPolicyRef.current.readOnly) return
      if (event.key !== 'Escape') return
      if (document.querySelector('[data-operational-date-picker], [data-contact-tag-menu]')) return
      event.preventDefault()
      event.stopImmediatePropagation()
      abandonEdit()
    }
    window.addEventListener('beforeunload', handleBeforeUnload)
    window.addEventListener('keydown', handleEscape, true)
    return () => {
      window.removeEventListener('beforeunload', handleBeforeUnload)
      window.removeEventListener('keydown', handleEscape, true)
    }
  }, [contactEditDirty, editMode])

  useLayoutEffect(() => {
    if (readOnly) {
      const active = document.activeElement
      if (active instanceof HTMLElement && surfaceRef.current?.contains(active)) {
        editorFocusRef.current = active
        active.blur()
      }
      return
    }
    const previous = editorFocusRef.current
    if (!previous) return
    const frame = requestAnimationFrame(() => {
      if (previous.isConnected && !previous.closest('[hidden], [inert]')) previous.focus({ preventScroll: true })
      editorFocusRef.current = null
    })
    return () => cancelAnimationFrame(frame)
  }, [readOnly, surfaceRef])

  useEffect(() => {
    if (!quickDirty && !changedNoteFormat && !hasContactNoteDraft(newObservation, editingObservationDraft, editingObservation ? editingObservation.notes || '' : undefined)) return
    const protectNote = (event: BeforeUnloadEvent) => { event.preventDefault(); event.returnValue = '' }
    window.addEventListener('beforeunload', protectNote)
    return () => window.removeEventListener('beforeunload', protectNote)
  }, [quickDirty, newObservation, editingObservationDraft, editingObservation, changedNoteFormat])

  const focusObservationComposer = () => {
    if (!canWriteObservation()) return
    setShowObservationComposer(true)
    setObservationActionError('')
    requestAnimationFrame(() => {
      if (!canWriteObservation()) return
      observationComposerRef.current?.focus({ preventScroll: true })
      observationComposerRef.current?.scrollIntoView?.({ block: 'nearest', behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    })
  }

  const addObservation = async () => {
    if (!canWriteObservation() || observationSavingRef.current || profile.savingObservation) return
    const session = surfaceLease()
    const revision = newObservationRevisionRef.current
    const submitted = newObservation
    observationSavingRef.current = true
    setObservationActionError('')
    setObservationFeedback('')
    const result = await profile.createObservation(submitted, newFormatted)
    if (!isCurrentSurface(session)) return
    observationSavingRef.current = false
    if (!result.success) {
      setObservationActionError(result.error || 'No se pudo añadir la observación.')
      return
    }
    if (revision === newObservationRevisionRef.current) {
      setNewObservation(current => clearSubmittedNote(current, submitted))
      setNewFormatted(false)
    }
    setObservationFeedback('Nota guardada.')
    // Keep the composer open: users often register several observations in sequence.
    setShowObservationComposer(true)
    onObservationChange?.()
  }

  const removeObservation = async (observation: Observation) => {
    if (!canWriteObservation() || observation.type !== 'note' || !observation.can_delete || profile.pendingObservationIds?.has(observation.id)) return
    adminReturnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setObservationActionError('')
    setPendingAdminAction({ type: 'delete-note', observation })
  }

  const confirmObservationRemoval = async (observation: Observation) => {
    if (!canWriteObservation() || adminActionPendingRef.current || !observation.can_delete || profile.pendingObservationIds?.has(observation.id)) return
    const session = surfaceLease()
    adminActionPendingRef.current = true
    setAdminActionSaving(true)
    setObservationActionError('')
    const result = await profile.deleteObservation(observation.id)
    if (!isCurrentSurface(session)) return
    adminActionPendingRef.current = false
    setAdminActionSaving(false)
    if (!result.success) setObservationActionError(result.error || 'No se pudo eliminar la observación.')
    else { setPendingAdminAction(null); onObservationChange?.() }
  }

  const saveObservationEdit = async () => {
    if (!canWriteObservation() || !editingObservation || !editingObservation.can_edit || profile.pendingObservationIds?.has(editingObservation.id)) return
    const session = surfaceLease()
    const revision = editingObservationRevisionRef.current
    setObservationActionError('')
    const result = await profile.updateObservation(editingObservation, editingObservationDraft, editFormatted)
    if (!isCurrentSurface(session)) return
    if (!result.success) return setObservationActionError(result.error || 'No se pudo editar la nota.')
    if (revision === editingObservationRevisionRef.current) { setEditingObservation(null); setEditingObservationDraft('') }
    setObservationFeedback('Nota guardada.')
    onObservationChange?.()
  }

  const toggleObservationPin = async (observation: Observation) => {
    if (!canWriteObservation() || !observation.can_pin || profile.pendingObservationIds?.has(observation.id)) return
    const session = surfaceLease()
    setObservationActionError('')
    const result = await profile.setObservationPinned(observation, !observation.is_pinned)
    if (!isCurrentSurface(session)) return
    if (!result.success) return setObservationActionError(result.error || 'No se pudo cambiar el fijado.')
    onObservationChange?.()
  }

  const requestGoogleDesync = () => {
    if (!canWriteContact()) return
    adminReturnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setPendingAdminAction({ type: 'google-desync' })
  }

  const confirmGoogleDesync = async () => {
    if (!canWriteContact() || adminActionPendingRef.current) return
    const session = surfaceLease()
    adminActionPendingRef.current = true
    setAdminActionSaving(true)
    await googleSync.desync()
    if (!isCurrentSurface(session)) return
    adminActionPendingRef.current = false
    setAdminActionSaving(false)
    setPendingAdminAction(null)
  }

  const updateQuickTags = async (next: ContactProfileAvailableTag[]) => {
    if (!canWriteContact() || !profile.contact || profile.saving || quickTagPendingId) return
    const session = surfaceLease()
    const previous = quickTagDraft
    const mutation = beginQuickTagMutation(previous, next)
    const request = ++quickTagRequestRef.current
    setQuickTagDraft(next)
    setQuickTagError('')
    setQuickTagRetry(null)
    setQuickTagPendingId(mutation.pendingId)
    const result = await profile.updateContact({ tag_ids: next.map(tag => tag.id) })
    if (request !== quickTagRequestRef.current || !isCurrentSurface(session)) return
    setQuickTagPendingId(null)
    if (!result.success) {
      const rollback = rollbackQuickTagMutation(mutation)
      setQuickTagDraft(rollback.tags)
      setQuickTagRetry(rollback.retry)
      setQuickTagError(result.error || 'No se pudieron actualizar las etiquetas. Restauramos la selección anterior.')
      return
    }
    setQuickTagRetry(null)
    setQuickTagDraft(reconcileQuickTagMutation(mutation, result.contact?.structured_tags))
  }


  // A list projection omits additional numbers until the canonical profile has loaded.
  const absenceVerified = profile.capabilities.can_view && !profile.refreshing && !profile.error && profile.contact?.extra_phones?.length === 0

  return (
    <div ref={surfaceRef} className={`flex min-h-0 flex-col bg-white motion-reduce:transition-none ${parentOwnsScroll ? 'h-auto' : 'h-full'} ${className}`}>
      {!hideHeader && (!editMode || readOnly) && (
        <header className="relative z-[82] flex min-h-16 shrink-0 items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 pt-[env(safe-area-inset-top)]">
          <div className="min-w-0">
            <h2 className="truncate text-base font-bold text-slate-900">{editMode && !readOnly ? 'Editar contacto' : title}</h2>
            <p className="truncate text-[11px] text-slate-500">{editMode && !readOnly ? 'Una sola ficha para todos los módulos' : subtitle}</p>
          </div>
          <div className="flex items-center gap-1">
            {profile.refreshing && <Loader2 className="h-4 w-4 animate-spin text-emerald-600" aria-label="Actualizando ficha" />}
            {onExpand && <button type="button" aria-label={expanded ? 'Restaurar ficha' : 'Ampliar ficha'} onClick={onExpand} className="hidden h-11 w-11 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 md:inline-flex">{expanded ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}</button>}
            <button type="button" onClick={requestClose} className="inline-flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label="Cerrar detalles">
              <X className="h-5 w-5" />
            </button>
          </div>
        </header>
      )}

      <div className={`${parentOwnsScroll ? '' : 'min-h-0 flex-1 overflow-y-auto overscroll-contain'}`}>
        {profile.loading && !profile.contact ? (
          <div className="space-y-4 p-4" aria-label="Cargando ficha del contacto">
            <div className="flex animate-pulse items-center gap-3 rounded-2xl border border-slate-100 p-4"><div className="h-14 w-14 rounded-full bg-slate-100" /><div className="flex-1 space-y-2"><div className="h-4 w-2/3 rounded bg-slate-100" /><div className="h-3 w-1/2 rounded bg-slate-100" /></div></div>
            <div className="h-40 animate-pulse rounded-2xl bg-slate-100" />
          </div>
        ) : !profile.contact ? (
          <div className="flex min-h-[360px] flex-col items-center justify-center px-6 text-center">
            <div className="flex h-14 w-14 items-center justify-center rounded-2xl bg-red-50 text-red-600"><AlertCircle className="h-6 w-6" /></div>
            <h3 className="mt-4 text-sm font-bold text-slate-900">No pudimos abrir la ficha</h3>
            <p className="mt-1 max-w-xs text-xs leading-relaxed text-slate-500">{profile.error || 'El contacto no está disponible en este contexto.'}</p>
            <button type="button" onClick={profile.refresh} className="mt-4 inline-flex min-h-11 items-center gap-2 rounded-xl bg-slate-900 px-4 text-sm font-semibold text-white hover:bg-slate-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-500 focus-visible:ring-offset-2"><RefreshCw className="h-4 w-4" /> Reintentar</button>
          </div>
        ) : (
          <>
            {profile.error && (
              <div className="mx-4 mt-3 flex items-start gap-2 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2.5 text-xs text-amber-800" role="status">
                <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" /><span className="min-w-0 flex-1">{profile.error}</span><button type="button" onClick={profile.refresh} className="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-lg hover:bg-amber-100" aria-label="Reintentar"><RefreshCw className="h-4 w-4" /></button>
              </div>
            )}

            {editMode && editDraft ? (
              <div ref={editorRef} hidden={readOnly} inert={readOnly} style={readOnly ? { display: 'none' } : undefined}>
              <div aria-hidden="true" className="fixed inset-0 z-[80] bg-transparent" onMouseDown={event => { event.preventDefault(); abandonEdit() }} />
              <form aria-label="Editar contacto" onSubmit={event => { event.preventDefault(); void saveCompleteContact() }} className="relative z-[81] min-h-full bg-slate-50/60 max-sm:fixed max-sm:inset-0 max-sm:z-[100] max-sm:overflow-y-auto max-sm:overscroll-contain max-sm:animate-in max-sm:fade-in max-sm:duration-200 motion-reduce:animate-none">
                <section className="border-b border-slate-200 bg-white px-4 pb-4 pt-[max(1rem,env(safe-area-inset-top))] sm:pt-4">
                  <div className="flex items-center gap-3">
                    <ContactAvatarControl contactId={profile.contact!.id} contextType={context.type} contextId={context.id} displayName={displayName(profile.contact!)} avatarUrl={profile.contact!.avatar_url} compact disabled={!canManageAvatar} onChange={profile.updateAvatarLocally} />
                    <div className="min-w-0 flex-1"><h3 className="truncate text-base font-bold text-slate-900">Editar contacto</h3><p className="mt-0.5 line-clamp-2 text-xs leading-relaxed text-slate-500">Los cambios se reflejarán en Leads, Chats, Eventos y Programas.</p></div>
                    <button type="button" onClick={requestClose} className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label="Cerrar detalles"><X className="h-5 w-5" /></button>
                  </div>
                </section>
                <div className="space-y-4 p-4">
                  <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
                    <h4 className="text-[11px] font-bold uppercase tracking-wider text-slate-500">Identidad y datos</h4>
                    <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <label className="block sm:col-span-2">
                        <span className="mb-1 block text-xs font-semibold text-slate-600">Usuario de WhatsApp</span>
                        <input aria-label="Usuario de WhatsApp" type="text" autoComplete="off" autoCapitalize="none" spellCheck={false}
                          value={editDraft.whatsapp_username} onChange={event => updateEditDraft('whatsapp_username', event.target.value)}
                          placeholder="@usuario" className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />
                        <span className="mt-1 block break-words text-xs text-slate-500">
                          {profile.contact.observed_whatsapp_username ? `WhatsApp informó @${profile.contact.observed_whatsapp_username}. Este campo solo modifica el usuario anotado en la ficha.` : 'Puedes escribirlo con o sin @. Se guardará en la ficha del contacto.'}
                        </span>
                      </label>
                      <label className="block sm:col-span-2"><span className="mb-1 block text-xs font-semibold text-slate-600">Nombre visible</span><input autoFocus type="text" value={editDraft.custom_name} onChange={event => updateEditDraft('custom_name', event.target.value)} placeholder="Nombre que verá el equipo" className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" /></label>
                      <label className="block sm:col-span-2"><span className="mb-1 block text-xs font-semibold text-slate-600">Nombre de origen</span><input type="text" value={editDraft.name} onChange={event => updateEditDraft('name', event.target.value)} placeholder="Nombre sincronizado o registrado" className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" /></label>
                      {profileFields.map(field => <div key={field.key} className={`block ${field.key === 'address' ? 'sm:col-span-2' : ''}`}><span className="mb-1 block text-xs font-semibold text-slate-600">{field.label}</span>{field.inputType === 'date' ? <OperationalDatePicker mode="date" disabled={readOnly || profile.saving} label={field.label} placeholder={field.placeholder} value={editDraft[field.key]} onDraftStateChange={dates.track(field.key)} onChange={value => updateEditDraft(field.key, value)} /> : <input aria-label={field.label} type={field.inputType || 'text'} inputMode={field.inputType === 'tel' ? 'tel' : field.inputType === 'number' ? 'numeric' : undefined} value={editDraft[field.key]} onChange={event => updateEditDraft(field.key, event.target.value)} placeholder={field.placeholder} min={field.key === 'age' ? 1 : undefined} max={field.key === 'age' ? 150 : undefined} className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />}</div>)}
                    </div>
                  </section>

                  <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
                    <div className="flex items-center gap-2"><Phone className="h-4 w-4 text-slate-400" /><h4 className="text-[11px] font-bold uppercase tracking-wider text-slate-500">Teléfonos adicionales</h4></div>
                    <div className="mt-3 space-y-2">{phoneDraft.map((phone, index) => <div key={phone.id || `phone-${index}`} className="rounded-xl border border-slate-200 bg-slate-50 p-2"><div className="flex gap-2"><input type="tel" inputMode="tel" aria-label={`Teléfono adicional ${index + 1}`} value={phone.phone} onChange={event => { setPhoneDraft(current => current.map((item, itemIndex) => itemIndex === index ? { ...item, phone: event.target.value } : item)); setEditDirty(true); setCollectionError('') }} placeholder="Teléfono adicional" className="h-11 min-w-0 flex-1 rounded-xl border border-slate-300 bg-white px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" /><button type="button" onClick={() => { setPhoneDraft(current => current.filter((_, itemIndex) => itemIndex !== index)); setEditDirty(true) }} className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-400 hover:bg-red-50 hover:text-red-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-500" aria-label={`Eliminar teléfono adicional ${index + 1}`}><Trash2 className="h-4 w-4" /></button></div><input type="text" aria-label={`Etiqueta del teléfono ${index + 1}`} value={phone.label || ''} onChange={event => { setPhoneDraft(current => current.map((item, itemIndex) => itemIndex === index ? { ...item, label: event.target.value } : item)); setEditDirty(true) }} placeholder="Etiqueta opcional, por ejemplo Trabajo" className="mt-2 h-11 w-full rounded-xl border border-slate-300 bg-white px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" /></div>)}</div>
                    <button type="button" onClick={() => { setPhoneDraft(current => [...current, { phone: '', label: '' }]); setEditDirty(true) }} className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-xl border border-dashed border-slate-300 px-3 text-sm font-bold text-emerald-700 hover:border-emerald-300 hover:bg-emerald-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Plus className="h-4 w-4" /> Añadir teléfono</button>
                  </section>

                  <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm">
                    <div className="flex items-center gap-2"><Tag className="h-4 w-4 text-slate-400" /><h4 className="text-[11px] font-bold uppercase tracking-wider text-slate-500">Etiquetas</h4></div>
                    {!readOnly && <ContactTagEditor contactId={profile.contact.id} context={context} selected={tagDraft} onCreatingChange={setTagCreating} canCreate={profile.capabilities.can_create_tags} disabled={profile.saving} onChange={tags => { if (!canWriteContact()) return; setTagDraft(tags); setEditDirty(true); setCollectionError('') }} />}
                  </section>

                  {profile.customFieldDefinitions.length > 0 && <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm"><div className="flex items-center gap-2"><SlidersHorizontal className="h-4 w-4 text-slate-400" /><h4 className="text-[11px] font-bold uppercase tracking-wider text-slate-500">Campos personalizados</h4></div><div className="mt-3 space-y-3">{profile.customFieldDefinitions.map(definition => {
                    const draft = customFieldDraftValues[definition.id] || ''
                    const options = definition.options || definition.config?.options || []
                    const update = (next: string) => { setCustomFieldDraftValues(current => ({ ...current, [definition.id]: next })); setEditDirty(true); setCollectionError('') }
                    return <div key={definition.id}>
                      <label htmlFor={definition.field_type === 'date' ? undefined : `profile-definition-${definition.id}`} className="mb-1 block text-xs font-semibold text-slate-600">{definition.name}{definition.is_required && <span className="text-red-500"> *</span>}</label>
                      {definition.field_type === 'checkbox' ? <select id={`profile-definition-${definition.id}`} value={draft} onChange={event => update(event.target.value)} className="h-11 w-full rounded-xl border border-slate-300 bg-white px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm"><option value="">Sin valor</option><option value="true">Sí</option><option value="false">No</option></select>
                        : definition.field_type === 'select' && options.length > 0 ? <select id={`profile-definition-${definition.id}`} value={draft} onChange={event => update(event.target.value)} className="h-11 w-full rounded-xl border border-slate-300 bg-white px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm"><option value="">Sin valor</option>{options.map(option => <option key={option.value} value={option.value}>{option.label}</option>)}</select>
                          : definition.field_type === 'multi_select' ? options.length > 0 ? <div id={`profile-definition-${definition.id}`} className="grid grid-cols-1 gap-2 sm:grid-cols-2">{options.map(option => { const selected = parseMultiDraft(draft).includes(option.value); return <button key={option.value} type="button" aria-pressed={selected} onClick={() => { const current = parseMultiDraft(draft); update(JSON.stringify(selected ? current.filter(item => item !== option.value) : [...current, option.value])) }} className={`min-h-11 rounded-xl border px-3 text-left text-sm font-semibold ${selected ? 'border-emerald-300 bg-emerald-50 text-emerald-800' : 'border-slate-200 text-slate-600'}`}>{option.label}</button>})}</div> : <input id={`profile-definition-${definition.id}`} type="text" value={parseMultiDraft(draft).join(', ')} onChange={event => update(JSON.stringify(event.target.value.split(',').map(item => item.trim()).filter(Boolean)))} placeholder="Valores separados por coma" className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />
                            : definition.field_type === 'date' ? <OperationalDatePicker mode="date" disabled={readOnly || profile.saving} label={definition.name} required={definition.is_required} value={draft} onDraftStateChange={dates.track(`custom:${definition.id}`)} onChange={update} />
                              : definition.field_type === 'text' && (definition.config?.text_variant === 'textarea' || definition.config?.text_variant === 'rich') ? <textarea id={`profile-definition-${definition.id}`} rows={4} value={draft} onChange={event => update(event.target.value)} className="w-full resize-y rounded-xl border border-slate-300 px-3 py-2.5 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />
                                : <input id={`profile-definition-${definition.id}`} type={definition.field_type === 'number' || definition.field_type === 'currency' ? 'number' : definition.field_type === 'email' ? 'email' : definition.field_type === 'phone' ? 'tel' : 'text'} value={draft} onChange={event => update(event.target.value)} min={definition.config?.min} max={definition.config?.max} maxLength={definition.config?.max_length} className="h-11 w-full rounded-xl border border-slate-300 px-3 text-base text-slate-900 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100 sm:text-sm" />}
                    </div>
                  })}</div></section>}
                </div>
                <footer className="sticky bottom-0 z-20 border-t border-slate-200 bg-white/95 px-4 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))] shadow-[0_-8px_24px_rgba(15,23,42,0.08)] backdrop-blur">
                  {collectionError && <p className="mb-2 rounded-xl bg-red-50 px-3 py-2 text-xs font-medium text-red-700" role="alert">{collectionError}</p>}
                  <div className="mb-2 flex items-center gap-2 text-xs"><span className={`h-2 w-2 rounded-full ${contactEditDirty ? 'bg-amber-500' : 'bg-slate-300'}`} /><span className={contactEditDirty ? 'font-semibold text-amber-700' : 'text-slate-500'}>{contactEditDirty ? 'Cambios sin guardar' : 'Sin cambios pendientes'}</span></div>
                  <div className="grid grid-cols-2 gap-2"><button type="button" onClick={abandonEdit} disabled={profile.saving} className="min-h-11 rounded-xl border border-slate-200 px-4 text-sm font-semibold text-slate-700 hover:bg-slate-50 disabled:opacity-50">Cancelar</button><button type="submit" disabled={profile.saving || tagCreating || !contactEditDirty || !dates.valid} className="inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-600 px-4 text-sm font-bold text-white hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-45">{profile.saving ? <Loader2 className="h-4 w-4 animate-spin" /> : <Save className="h-4 w-4" />}{profile.saving ? 'Guardando…' : 'Guardar contacto'}</button></div>
                </footer>
              </form>
              </div>
            ) : null}
            {(!editMode || readOnly) && (
              <>
                <div data-crm-detail-accordion-view className="mx-auto w-full max-w-[1280px] bg-white pb-4 text-slate-800">
                  <div className={wide ? 'grid grid-cols-[minmax(0,43fr)_minmax(0,57fr)] divide-x divide-slate-200' : ''}>
                  <div className="min-w-0">
                  <section className="px-4 pb-3 pt-4" aria-labelledby="canonical-contact-name-primary">
                    <div className="flex items-center gap-3">
                      <ContactAvatarControl contactId={profile.contact.id} contextType={context.type} contextId={context.id} displayName={displayName(profile.contact)} avatarUrl={profile.contact.avatar_url} compact disabled={!canManageAvatar} onChange={profile.updateAvatarLocally} />
                      <div className="min-w-0 flex-1">
                        <h3 id="canonical-contact-name-primary" className="break-words text-[17px] font-semibold leading-snug tracking-tight text-slate-900">
                          <button type="button" disabled={!canEdit} onClick={() => startQuickEdit('custom_name')} className="block w-full text-left enabled:hover:text-emerald-700">{displayName(profile.contact)}</button>
                        </h3>
                        <button type="button" disabled={!canEdit} onClick={() => startQuickEdit('phone')} className="mt-0.5 block max-w-full truncate text-left text-[14px] tabular-nums text-slate-600 enabled:hover:text-emerald-700">
                          {profile.contact.phone ? (profile.contact.phone.startsWith('+') ? profile.contact.phone : '+' + profile.contact.phone) : absenceVerified ? 'Sin teléfono registrado' : 'Sin teléfono principal'}
                        </button>
                        <button type="button" disabled={!canEdit} onClick={() => startQuickEdit('whatsapp_username')} className="block max-w-full text-left text-[13px] text-emerald-700 enabled:hover:underline">
                          {profile.contact.whatsapp_username || profile.contact.observed_whatsapp_username ? <ContactUsernames contact={profile.contact} /> : canEdit ? '+ Usuario de WhatsApp' : null}
                        </button>
                        {profile.contact.email && <button type="button" disabled={!canEdit} onClick={() => startQuickEdit('email')} className="block max-w-full truncate text-left text-[13px] text-slate-600 enabled:hover:text-emerald-700">{profile.contact.email}</button>}
                      </div>
                      {profile.refreshing && <Loader2 className="h-4 w-4 shrink-0 animate-spin text-emerald-600" aria-label="Actualizando ficha" />}
                    </div>
                    {context.type === 'contact' && <div className="mt-1">
                      <ContactReference key={profile.contact.id} id={profile.contact.id} full />
                    </div>}
                    {profile.contact.do_not_contact && <div className="mt-2 rounded-xl border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700"><span className="font-bold">No contactar.</span>{profile.contact.do_not_contact_reason ? ` ${profile.contact.do_not_contact_reason}` : ''}</div>}
                    {quickField && canEdit && <form className="mt-3" onSubmit={event => {event.preventDefault(); void saveQuick()}}>
                      <label className="text-xs font-medium text-slate-600">{{phone:'Teléfono principal', email:'Correo', custom_name:'Nombre visible',whatsapp_username:'Usuario de WhatsApp'}[quickField]}
                        <input key={quickField} autoFocus value={quickValue} disabled={profile.saving} autoComplete="off"
                          type={quickField === 'email' ? 'email' : quickField === 'phone' ? 'tel' : 'text'}
                          onChange={event => {setQuickValue(event.target.value); setQuickError('')}}
                          onKeyDown={event => { if (event.key === 'Escape') {event.preventDefault(); event.stopPropagation(); setQuickField(null)} }}
                          className="mt-1 h-11 w-full rounded-lg border border-slate-300 px-3 text-base text-slate-900 outline-emerald-600" />
                      </label>
                      {quickError && <p role="alert" className="mt-1 text-sm text-rose-700">{quickError}</p>}
                      <div className="flex justify-end gap-2 text-sm font-medium">
                        <button type="button" className="min-h-11 px-3" disabled={profile.saving} onClick={() => setQuickField(null)}>Cancelar</button>
                        <button type="submit" disabled={profile.saving || !quickDirty} className="min-h-11 px-3 text-emerald-700 disabled:opacity-50">{profile.saving ? 'Guardando…' : 'Guardar'}</button>
                      </div>
                    </form>}
                    {(!readOnly || onAddContextObservation) && <div className={`mt-3 grid gap-2 ${readOnly ? 'grid-cols-1' : 'grid-cols-3'}`} aria-label="Acciones prioritarias">
                      <button type="button" disabled={onAddContextObservation ? contextActionsDisabled : !canManageObservations} onClick={() => { if (onAddContextObservation) onAddContextObservation(); else focusObservationComposer() }} className="inline-flex min-h-11 items-center justify-center gap-1 rounded-xl border border-slate-200 px-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"><MessageSquarePlus className="h-4 w-4 max-sm:hidden" />Observación</button>
                      {usernameTarget && onUsernameLinked ? (
                        <ContactUsernameMessage key={surfaceSessionKey + ':' + usernameTarget}
                          contactId={contactId} username={usernameTarget} name={displayName(profile.contact)}
                          onOpen={(id, line) => {
                            if (!canMessage() || profile.contact?.id !== contactId) return
                            void onUsernameLinked(id, line, contactId)
                            void profile.refresh()
                          }}
                        />
                      ) : !readOnly && <button data-crm-message-action type="button" onClick={() => { if (canMessage() && profile.contact?.id === contactId) onSendMessage?.(profile.contact.phone || '') }} disabled={!onSendMessage || profile.contact.id !== contactId || sendingMessage || (!canResolveOnClick && (checkingMessage || messageDisabled))} aria-label={`${messageLabel === 'Ver conversación' ? 'Ver conversación de' : 'Enviar mensaje a'} ${displayName(profile.contact)}`} aria-busy={sendingMessage || checkingMessage} className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl bg-emerald-600 px-2 text-xs font-semibold text-white shadow-sm transition hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-45">{sendingMessage || checkingMessage ? <Loader2 className="h-4 w-4 animate-spin" /> : <MessageCircle className="h-4 w-4" />}{checkingMessage ? 'Mensaje' : sendingMessage ? 'Abriendo…' : messageLabel}</button>}
                      {!readOnly && <button type="button" onClick={enterEditMode} disabled={!canEdit} className="inline-flex min-h-11 items-center justify-center gap-1.5 rounded-xl border border-slate-200 bg-white px-2 text-xs font-semibold text-slate-700 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-45"><Edit2 className="h-4 w-4" />Editar</button>}
                    </div>}
                    {!readOnly && (messageError || messageNotice) && <div role={messageError ? 'alert' : 'status'} className="mt-2 flex flex-wrap items-center gap-2 rounded-xl border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-600"><Info className="h-4 w-4 shrink-0 text-sky-600" /><span className="min-w-0 flex-1">{messageError || messageNotice}</span>{onRetryMessage && <button type="button" disabled={checkingMessage} onClick={() => { if (canMessage()) onRetryMessage?.() }} className="min-h-11 shrink-0 rounded-lg px-2 font-semibold text-slate-700 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-50">{messageError ? 'Reintentar' : 'Actualizar disponibilidad'}</button>}</div>}
                    {!readOnly && quickActions && <div className="mt-2">{quickActions}</div>}
                  </section>
                  <div className="mx-4 divide-y divide-slate-100 border-t border-slate-100">
                    {lineInfo}
                    <section className="pb-3" aria-label="Etiquetas">
                      <div className="flex min-h-11 items-center justify-between"><h4 className="text-sm font-semibold">Etiquetas</h4>
                        {canEdit && <button type="button" onClick={() => { setQuickTagsOpen(value => !value); setQuickTagError(''); setQuickTagRetry(null) }} aria-expanded={quickTagsOpen} className="inline-flex min-h-11 items-center gap-1 rounded-lg px-1 text-[13px] font-medium text-emerald-700 hover:underline"><Plus className="h-4 w-4" />Etiqueta</button>}
                      </div>
                      {quickTagDraft.length > 0 ? (
                        <div className="flex flex-wrap gap-2">
                          {quickTagDraft.map(tag => {
                            const pending = quickTagPendingId === tag.id || quickTagPendingId === '__all__'
                            return <span key={tag.id} className="inline-flex max-w-full items-center gap-1 rounded-full py-0.5 pl-3 pr-0.5 text-[13px] font-medium" style={{ backgroundColor: tag.color || '#64748b', color: contactTagForeground(tag.color) }}><span className="truncate">{tag.name}</span>{canEdit && <button type="button" disabled={profile.saving || quickTagCreating || Boolean(quickTagPendingId)} onClick={() => { void updateQuickTags(quickTagDraft.filter(candidate => candidate.id !== tag.id)) }} aria-label={pending ? `Actualizando etiqueta ${tag.name}` : `Quitar etiqueta ${tag.name}`} className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-full hover:bg-black/15 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-current disabled:opacity-70 touch-manipulation">{pending ? <Loader2 className="h-3 w-3 animate-spin" /> : <X className="h-3 w-3" />}</button>}</span>
                          })}
                        </div>
                      ) : <p className="text-xs italic text-slate-400">Sin etiquetas asignadas.</p>}
                      {quickTagPendingId && <p role="status" className="mt-2 inline-flex items-center gap-1.5 text-[11px] font-semibold text-cyan-700"><Loader2 className="h-3.5 w-3.5 animate-spin" />Actualizando etiquetas…</p>}
                      {quickTagsOpen && !readOnly && <div className="mt-3 border-t border-cyan-100 pt-3"><ContactTagEditor contactId={profile.contact.id} context={context} selected={quickTagDraft} onCreatingChange={setQuickTagCreating} canCreate={profile.capabilities.can_create_tags} disabled={profile.saving || Boolean(quickTagPendingId)} showSelected={false} onChange={tags => { void updateQuickTags(tags) }} /></div>}
                      {quickTagError && <div role="alert" className="mt-2 flex items-center gap-2 rounded-xl border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700"><AlertCircle className="h-3.5 w-3.5 shrink-0" /><span className="min-w-0 flex-1">{quickTagError}</span>{quickTagRetry && !readOnly && <button type="button" onClick={() => void updateQuickTags(quickTagRetry)} className="inline-flex min-h-9 shrink-0 items-center gap-1 rounded-lg px-2 font-bold hover:bg-red-100"><RefreshCw className="h-3.5 w-3.5" />Reintentar</button>}</div>}
                    </section>
                    {!readOnly && !googleSync.permissionDenied && <section className="py-1.5" role="region" aria-label="Google Contacts">
                      {googleSync.statusLoading ? (<p role="status" aria-label="Consultando Google Contacts" className="flex min-h-11 items-center gap-2 text-sm">Google Contacts <Loader2 className="h-4 w-4 animate-spin" /></p>
                      ) : googleSync.statusError && !googleSync.permissionDenied ? (
                        <div role="alert" className="flex items-center gap-2 rounded-xl border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800"><AlertCircle className="h-4 w-4" /><span className="flex-1">{googleSync.statusError}</span><button type="button" aria-label="Reintentar Google Contacts" onClick={() => { if (canWriteContact()) void googleSync.retryStatus() }} className="min-h-10 px-2 font-bold">Reintentar</button></div>
                      ) : googleSync.connected ? (
                        <>
                          <div className="flex min-h-11 items-center gap-2 text-[13px]">
                            <Cloud className="h-4 w-4 shrink-0 text-emerald-600" />
                            <div className="min-w-0 flex-1"><p className="text-sm font-medium">Google Contacts</p>
                              {googleSync.synced && <p className="text-xs text-emerald-700">{profile.contact.google_sync_error ? 'Revisar sincronización' : profile.contact.google_synced_at ? 'Sincronizado' : 'Sincronización solicitada'}</p>}
                            </div>
                            <button type="button" className="min-h-11 font-medium text-emerald-700 hover:underline" aria-label={googleSync.synced ? 'Actualizar contacto en Google Contacts' : 'Sincronizar contacto con Google Contacts'} disabled={!canEdit || !!googleSync.mutation} onClick={() => { if (canWriteContact()) void googleSync.sync() }}>{googleSync.mutation === 'sync' ? 'Sincronizando…' : googleSync.synced ? 'Actualizar' : 'Sincronizar'}</button>
                            {googleSync.synced && <button type="button" className="min-h-11 px-1 text-slate-500 hover:text-rose-600" aria-label="Quitar contacto de Google Contacts" disabled={!canEdit || !!googleSync.mutation} onClick={requestGoogleDesync}>{googleSync.mutation === 'desync' ? 'Quitando…' : 'Quitar'}</button>}
                          </div>
                          {(googleSync.actionError || profile.contact.google_sync_error) && <p className="text-xs text-rose-700" role="alert">{googleSync.actionError || profile.contact.google_sync_error}</p>}
                          {googleSync.feedback && <p className="text-xs text-emerald-700" role="status">{googleSync.feedback}</p>}
                        </>
                      ) : <p className="flex min-h-11 items-center justify-between gap-2 text-sm"><span>Google Contacts</span><span className="text-xs text-slate-500">Sin conexión</span></p>}
                    </section>}
                    {!wide && <button type="button" className="flex min-h-11 w-full items-center justify-between text-[13px] font-medium text-emerald-700 hover:underline" aria-expanded={detailsShown} onClick={() => setContactDataExpanded(!detailsShown)}>
                      {detailsShown ? 'Ocultar datos adicionales' : 'Ver todos los datos'}{detailsShown ? <ChevronUp className="h-4 w-4"/> : <ChevronDown className="h-4 w-4"/>}
                    </button>}
                    {contactDataExpanded && <section aria-label="Información del contacto" className="py-3">
                      <div data-contact-field-columns={fieldColumns} className="grid gap-2" style={{ gridTemplateColumns: fieldColumns === 2 ? 'repeat(2, minmax(0, 1fr))' : 'minmax(0, 1fr)' }}>
                        {visibleFields.filter(field => field.key !== 'phone' && field.key !== 'email').map(field => { const Icon = field.icon; return <div key={field.key} className="flex min-h-12 items-center gap-3 rounded-xl border border-slate-100 bg-slate-50/70 px-3 py-2" style={{ gridColumn: field.key === 'address' || field.key === 'email' ? '1 / -1' : undefined }}><Icon className="h-4 w-4 shrink-0 text-emerald-600" /><div className="min-w-0 flex-1"><p className="text-[9px] font-bold uppercase tracking-wider text-slate-400">{field.label}</p><p className="select-text break-words text-sm font-semibold text-slate-800">{fieldValue(profile.contact!, field)}</p></div></div>})}
                        {visibleFields.length === 0 && <p className="rounded-xl border border-dashed border-slate-200 px-3 py-5 text-center text-xs text-slate-400 sm:col-span-2">Aún no hay datos adicionales.</p>}
                      </div>
                      {contactDataExpanded && <div className="mt-3 space-y-3">
                        {profile.contact.extra_phones.length > 0 && <div className="rounded-xl bg-slate-50 px-3 py-2.5"><p className="text-[10px] font-bold uppercase tracking-wider text-slate-400">Otros teléfonos</p>{profile.contact.extra_phones.map(phone => <p key={phone.id || phone.phone} className="flex min-h-10 items-center justify-between gap-3 border-t border-slate-100 text-xs text-slate-700 first:border-0"><span className="font-medium">{phone.phone}</span>{phone.label && <span className="text-slate-400">{phone.label}</span>}</p>)}</div>}
                        {customFields.length > 0 && <div className="rounded-xl bg-slate-50 px-3 py-2.5"><p className="text-[10px] font-bold uppercase tracking-wider text-slate-400">Campos personalizados</p>{customFields.map(({ value, display }) => <div key={value.id || value.field_id} className="flex min-h-10 items-center justify-between gap-3 border-t border-slate-100 text-xs first:border-0"><span className="truncate text-slate-500">{value.field_name || value.field_slug || 'Campo personalizado'}</span><span className="max-w-[55%] break-words text-right font-semibold text-slate-700">{display || 'Sin valor'}</span></div>)}</div>}
                        {cleanText(profile.contact.notes) && <div className="rounded-xl border border-slate-100 bg-slate-50/70 px-3 py-2.5"><p className="text-[10px] font-bold uppercase tracking-wider text-slate-400">Notas generales del contacto</p><p className={`mt-1 whitespace-pre-wrap text-sm leading-6 ${cleanText(profile.contact.notes) ? 'text-slate-700' : 'italic text-slate-400'}`}>{cleanText(profile.contact.notes) || 'Sin notas registradas.'}</p></div>}
                      </div>}
                      {missingFields.length > 0 && canEdit && <button type="button" onClick={enterEditMode} className="mt-2 inline-flex min-h-10 w-full items-center justify-center gap-2 rounded-xl text-xs font-bold text-emerald-700 hover:bg-emerald-50"><Plus className="h-4 w-4" />Añadir datos</button>}
                    </section>}
                  </div>
                  </div>
                  <div className="min-w-0 px-4">
                    <section aria-label="Observaciones del contacto" className="border-y border-slate-100 py-2">
                      <div className="flex items-center justify-between gap-2">
                        <h4 className="text-sm font-semibold">Observaciones <span className="font-normal text-slate-500">{profile.observationCount}</span></h4>
                        {canManageObservations && <button type="button" aria-label="Añadir nota general" className="flex h-10 w-10 items-center justify-center rounded-full text-emerald-700 hover:bg-emerald-50" aria-expanded={showObservationComposer} onClick={() => {if (showObservationComposer && !newObservation) setShowObservationComposer(false); else focusObservationComposer()}}>{showObservationComposer && !newObservation ? <X className="h-4 w-4"/> : <Plus className="h-4 w-4"/>}</button>}
                      </div>
                    {showObservationComposer && <div hidden={readOnly} inert={readOnly} style={readOnly ? { display: 'none' } : undefined} className="mt-3 rounded-2xl border border-slate-200 bg-slate-50 p-3"><ObservationEditor formatted={newFormatted} onFormatChange={value => { newObservationRevisionRef.current++; setNewFormatted(value) }} ref={observationComposerRef} autoFocus aria-label="Nota general del contacto" rows={3} maxLength={4000} value={newObservation} onTextChange={text => { newObservationRevisionRef.current += 1; setNewObservation(text); setObservationActionError(''); setObservationFeedback('') }} onKeyDown={event => { if (event.key === 'Enter' && (event.ctrlKey || event.metaKey) && !event.nativeEvent.isComposing && newObservation.trim()) { event.preventDefault(); void addObservation() } }} placeholder="Escribe una observación…" className="w-full resize-y rounded-xl border border-slate-300 bg-white px-3 py-2.5 text-sm outline-none focus:border-slate-500 focus:ring-2 focus:ring-slate-100" /><div className="mt-2 flex justify-end"><button type="button" onClick={() => void addObservation()} disabled={!newObservation.trim() || profile.savingObservation} className="inline-flex min-h-11 items-center gap-2 rounded-xl bg-slate-900 px-4 text-sm font-bold text-white disabled:opacity-45">{profile.savingObservation ? <Loader2 className="h-4 w-4 animate-spin" /> : <Plus className="h-4 w-4" />}Guardar nota</button></div></div>}
                      {observationActionError && <div className="mt-3 flex items-start gap-2 rounded-xl border border-red-200 bg-red-50 px-3 py-2.5 text-xs text-red-700" role="alert"><AlertCircle className="mt-0.5 h-4 w-4 shrink-0" /><span className="min-w-0 flex-1">{observationActionError}</span></div>}
                    {observationFeedback && <p role="status" className="text-xs font-semibold text-emerald-700">{observationFeedback}</p>}
                      {profile.observationsError && <div className="mt-3 flex items-start gap-2 rounded-xl border border-red-200 bg-red-50 px-3 py-2.5 text-xs text-red-700" role="alert"><AlertCircle className="mt-0.5 h-4 w-4 shrink-0" /><span className="min-w-0 flex-1">{profile.observationsError}</span><button type="button" disabled={profile.observationsLoading || profile.observationsLoadingMore} onClick={() => void profile.refreshObservations()} className="min-h-10 shrink-0 rounded-lg border border-red-200 bg-white px-2 font-semibold">Reintentar historial</button></div>}
                      {profile.observationsLoading ? <div className="flex min-h-24 items-center justify-center"><Loader2 className="h-5 w-5 animate-spin text-slate-500" /></div> : profile.observations.length === 0 ? <p className="mt-3 rounded-xl border border-dashed border-slate-200 px-3 py-6 text-center text-xs text-slate-400">Sin observaciones.</p> : <div className="mt-3 space-y-2">{profile.observations.slice(0, historyOpen ? visibleObservations : 2).map(observation => <article key={observation.id} className={`group border-l-2 bg-white py-1.5 pl-3 ${observation.is_pinned ? 'border-amber-200' : 'border-slate-200'}`}>{editingObservation?.id === observation.id && !readOnly ? <><ObservationEditor formatted={editFormatted} onFormatChange={value => { editingObservationRevisionRef.current++; setEditFormatted(value) }} autoFocus maxLength={4000} aria-label="Editar nota general" rows={3} value={editingObservationDraft} onTextChange={text => { editingObservationRevisionRef.current += 1; setEditingObservationDraft(text); setObservationFeedback('') }} className="w-full rounded-xl border border-slate-300 px-3 py-2 text-sm" /><div className="mt-2 flex justify-end gap-2"><button type="button" onClick={() => { if ((changedNoteFormat || editingObservationDraft !== (editingObservation?.notes || '')) && !window.confirm('¿Descartar los cambios de esta nota?')) return; editingObservationRevisionRef.current += 1; setEditingObservation(null) }} className="min-h-10 px-3 text-xs font-bold text-slate-600">Cancelar</button><button type="button" disabled={readOnly || profile.pendingObservationIds?.has(observation.id)} onClick={() => void saveObservationEdit()} className="min-h-10 rounded-lg bg-slate-900 px-3 text-xs font-bold text-white">Guardar</button></div></> : <div className="flex items-start justify-between gap-3"><div className="min-w-0 flex-1"><div className="flex flex-wrap items-center gap-2"><span className={`rounded-full border px-2 py-0.5 text-[10px] font-bold ${observationTypeClass(observation.type)}`}>{observationTypeLabel(observation.type)}</span><time className="text-[10px] text-slate-400">{observationDate(observation.created_at)}</time></div>{historyOpen ? <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-5"><ObservationText formatted={observation.formatted} text={cleanText(observation.notes) || '(sin contenido)'} /></p> : <ExpandableObservationText formatted={observation.formatted} text={cleanText(observation.notes) || '(sin contenido)'} lines={3} className="mt-1 text-sm leading-5" />}<p className="mt-2 text-[11px] font-semibold text-slate-500">{activityAuthorLabel(observation)}{observation.source_label && <span className="ml-1 font-normal">· {observation.source_label}</span>}</p></div>{observation.type === 'note' && !readOnly && <div className="flex shrink-0 flex-wrap justify-end">{observation.can_pin && <button type="button" disabled={profile.pendingObservationIds?.has(observation.id)} aria-busy={profile.pendingObservationIds?.has(observation.id)} onClick={() => void toggleObservationPin(observation)} className="h-9 w-8 text-slate-400" aria-label={observation.is_pinned ? 'Desfijar nota' : 'Fijar nota'}><Pin className="mx-auto h-4 w-4" /></button>}{observation.can_edit && <button type="button" disabled={profile.pendingObservationIds?.has(observation.id)} onClick={() => { editingObservationRevisionRef.current += 1; setEditingObservation(observation); setEditFormatted(!!observation.formatted); setEditingObservationDraft(observation.notes || ''); setObservationFeedback('') }} className="h-9 w-8 text-slate-400" aria-label="Editar nota"><Edit2 className="mx-auto h-4 w-4" /></button>}{observation.can_delete && <button type="button" disabled={profile.pendingObservationIds?.has(observation.id)} onClick={() => void removeObservation(observation)} className="h-9 w-8 text-slate-400 hover:text-red-600" aria-label="Eliminar nota"><Trash2 className="mx-auto h-4 w-4" /></button>}</div>}</div>}</article>)}</div>}
                      {(profile.observationCount > 0 || profile.observations.length > 0 || profile.observationsError) && <button type="button" className="min-h-10 text-[13px] font-medium text-emerald-700 hover:underline" aria-label="Historial general del contacto" aria-expanded={historyOpen} onClick={toggleHistory}>{historyOpen ? 'Ver menos' : 'Ver historial completo'}</button>}
                      {historyOpen && (profile.observations.length > visibleObservations || profile.observationsHasMore) && <button type="button" disabled={profile.observationsLoadingMore} onClick={async () => { const session = surfaceLease(); const target = visibleObservations + 10; if (target > profile.observations.length && profile.observationsHasMore) await profile.loadMoreObservations(); if (isCurrentSurface(session)) setVisibleObservations(target) }} className="mt-2 min-h-10 w-full text-xs font-bold text-slate-600 disabled:opacity-50">{profile.observationsLoadingMore ? 'Cargando…' : 'Mostrar más'}</button>}
                    </section>
                    {contextSummary}
                    {contextDetails && <CrmDetailAccordion id="crm-context" title="Datos de la oportunidad" icon={Briefcase} tone="slate" open={accordionOpen.context} onToggle={() => setSectionOpen('context', !accordionOpen.context)}>{contextDetails}</CrmDetailAccordion>}
                    {contextContent}
                    {profile.capabilities.can_view && <ContactMemberships key={surfaceSessionKey} contactId={contactId} tagKey={profile.contact.structured_tags.map(tag => tag.id).join(',')} readOnly={readOnly} omitParticipant={context.type === 'event_participant' ? context.id : undefined} />}
                    {(relatedTasks || !readOnly) && <CrmDetailAccordion id="crm-related-tasks" title="Tareas relacionadas" summary={relatedTaskCount ? relatedTaskCount + ' abiertas' : undefined} icon={ListTodo} tone="slate" open={accordionOpen.tasks} onToggle={() => setSectionOpen('tasks', !accordionOpen.tasks)}>{embeddedRelatedTasks}</CrmDetailAccordion>}
                    {contactDataExpanded && <>
                    {!readOnly && onDeleteContact && <button type="button" onClick={() => { if (canWriteContact()) onDeleteContact(profile.contact!) }} className="inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-xl border border-red-200 bg-white px-4 text-sm font-semibold text-red-600 hover:bg-red-50"><Trash2 className="h-4 w-4" />Eliminar contacto</button>}
                    </>}
                  </div>
                  </div>
                </div>

              </>
            )}
          </>
        )}
      </div>
      {adminConfirmationVisible && pendingAdminAction && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 flex items-center justify-center bg-slate-950/50 p-4" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.confirmation }} onClick={event => event.stopPropagation()}>
          <div ref={adminDialogRef} tabIndex={-1} role="alertdialog" aria-modal="true" aria-label={pendingAdminAction.type === 'google-desync' ? 'Quitar de Google Contacts' : 'Eliminar nota general'} className="w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl outline-none">
            <h3 className="text-base font-bold text-slate-900">{pendingAdminAction.type === 'google-desync' ? 'Quitar de Google Contacts' : 'Eliminar nota general'}</h3>
            <p className="mt-2 text-sm text-slate-600">{pendingAdminAction.type === 'google-desync' ? 'El contacto dejará de recibir actualizaciones automáticas desde Clarin en Google Contacts.' : 'Esta nota general se eliminará del historial del contacto. Esta acción no se puede deshacer.'}</p>
            {pendingAdminAction.type === 'delete-note' && observationActionError && <p role="alert" className="mt-3 text-sm text-red-700">{observationActionError}</p>}
            <div className="mt-4 flex justify-end gap-2"><button type="button" disabled={adminActionSaving} onClick={() => setPendingAdminAction(null)} className="min-h-11 rounded-xl px-3 text-sm font-semibold text-slate-600 disabled:opacity-50">Cancelar</button><button type="button" disabled={adminActionSaving} onClick={() => { if (pendingAdminAction.type === 'google-desync') void confirmGoogleDesync(); else void confirmObservationRemoval(pendingAdminAction.observation) }} className="min-h-11 rounded-xl bg-red-600 px-4 text-sm font-semibold text-white disabled:opacity-50">{adminActionSaving ? 'Procesando…' : 'Confirmar'}</button></div>
          </div>
        </div>, document.body,
      )}
    </div>
  )
}

const ContactDetailSurface = forwardRef<ContactDetailSurfaceHandle, ContactDetailSurfaceProps>(ContactDetailSurfaceImpl)
ContactDetailSurface.displayName = 'ContactDetailSurface'

export default ContactDetailSurface

export type { ContactDetailSurfaceProps }
