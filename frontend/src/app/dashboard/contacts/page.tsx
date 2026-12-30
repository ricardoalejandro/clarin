'use client'

import { useReducer, useEffect, useLayoutEffect, useState, useCallback, useRef, useMemo, useSyncExternalStore } from 'react'
import { createPortal } from 'react-dom'
import WorkspaceActionsMenu from '@/components/operational-overlay/WorkspaceActionsMenu'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import { useOperationalDateFields } from '@/components/operational-date/useOperationalDateFields'
import { customFieldFilterDateKey, customFieldFilterRowKey, useCustomFieldFilterRows } from '@/components/contact-details/useCustomFieldFilterRows'
import { useRouter } from 'next/navigation'
import { useVirtualizer } from '@tanstack/react-virtual'
import {
  Search, Phone, Mail, Building2, Tag, Edit, Trash2, RefreshCw,
  ChevronDown, CheckSquare, Square, XCircle, AlertCircle, MoreVertical, MoreHorizontal,
  Users, Merge, Eye, X, Smartphone, MessageSquare, Send,
  Clock, Plus, FileText, Maximize2, CalendarDays, Upload, Calendar, User, Save, Edit2, Filter, Radio,
  UserPlus, ClipboardPaste, Hash, Code, Download, CheckCircle2, ExternalLink, ArrowUpDown, ChevronUp, Cloud, Settings, Loader2
} from 'lucide-react'
import { formatDistanceToNow, format } from 'date-fns'
import { es } from 'date-fns/locale'
import ImportCSVModal from '@/components/ImportCSVModal'
import CreateCampaignModal, { CampaignFormResult } from '@/components/CreateCampaignModal'
import CreateContactModal from '@/components/CreateContactModal'
import PasteFromExcelModal from '@/components/PasteFromExcelModal'
import ContactDetailSurface, { type ContactDetailSurfaceHandle } from '@/components/contact-details/ContactDetailSurface'
import ChatPanel from '@/components/chat/ChatPanel'
import WhatsAppDevicePicker from '@/components/WhatsAppDevicePicker'
import OperationalWindowShell from '@/components/operational-window/OperationalWindowShell'
import CrmDetailWorkspace from '@/components/crm-detail/CrmDetailWorkspace'
import useCrmWindowStorageScope from '@/components/crm-detail/useCrmWindowStorageScope'
import { crmMessageTemporaryMode } from '@/components/crm-detail/crmMessageWorkflow'
import useWhatsAppChatLauncher from '@/hooks/useWhatsAppChatLauncher'
import FormulaEditor from '@/components/FormulaEditor'
import BulkGenerateDocumentModal from '@/components/BulkGenerateDocumentModal'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import { useContainerWidth } from '@/components/responsive/useContainerWidth'
import ContactReviewWindow from '@/components/contact-review/ContactReviewWindow'
import { ReviewNotice } from '@/components/contact-review/ReviewCount'
import { ContactMatch, ContactSearchFilters, EmptyContactSearch, RelatedContactResults } from '@/components/contact-details/ContactSearchResults'
import { ContactReference, contactPrefixLengths } from '@/components/contact-review/ContactReference'
import { contactSearchSelection, emptyContactSelection } from '@/components/contact-details/contactSearchSelection'
import { contactIdFromLink, parseContactSearch, requiresIdentitySearch, validateContactSnapshot, CONTACT_LIST_CHANGED, CONTACT_SEARCH_LABEL, INVALID_CONTACT_LINK } from '@/components/contact-details/contactSearch'
import { includeRelated, useRelatedContacts, type RelatedPage } from '@/components/contact-details/useRelatedContacts'
import { contactChange } from '@/components/contact-review/contactReview'
import { subscribeWebSocket } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { contactFilterCount, contactFilterParams, emptyContactListFilters, fieldFilterIsIncomplete, newContactFieldFilter, type ContactListFilters } from '@/components/contact-details/contactListFilters'
import { fetchContactExportPages } from '@/components/contact-details/contactExportPages'
import { whatsappUsername, type WhatsAppHandle } from '@/lib/whatsappUsername'
import { csvTextRows } from '@/utils/csvExport'
import { refreshContactWindow, refreshedContactAnchor, type ContactScrollAnchor } from '@/components/contact-details/contactListRefresh'
import { SEARCH_DEBOUNCE_MS, useDebouncedValue } from '@/lib/useDebouncedValue'
import { useClarinRuntime } from '@/components/offline-v5/ClarinRuntimeProvider'
import { useLeadPolicy } from '@/components/LeadPolicyProvider'
import type { Lead } from '@/types/contact'
import type { CustomFieldDefinition, CustomFieldValue, CustomFieldFilter } from '@/types/custom-field'

interface ContactDeviceName {
  id: string
  contact_id: string
  device_id: string
  name: string | null
  push_name: string | null
  business_name: string | null
  device_name: string | null
  synced_at: string
}

interface StructuredTag {
  id: string
  account_id: string
  name: string
  color: string
}

interface Contact extends WhatsAppHandle {
  id: string
  account_id: string
  device_id: string | null
  jid: string
  phone: string | null
  name: string | null
  last_name: string | null
  short_name: string | null
  custom_name: string | null
  push_name: string | null
  avatar_url: string | null
  email: string | null
  company: string | null
  age: number | null
  dni: string | null
  birth_date: string | null
  address: string | null
  distrito: string | null
  ocupacion: string | null
  tags: string[] | null
  structured_tags: StructuredTag[] | null
  notes: string | null
  source: string | null
  is_group: boolean
  kommo_id: number | null
  created_at: string
  updated_at: string
  last_activity: string | null
  lead_count?: number
  device_names?: ContactDeviceName[]
  google_sync?: boolean
  google_synced_at?: string | null
  google_sync_error?: string | null
  has_extra_phone?: boolean
  match_reasons?: { kind: string; label: string }[]
}

interface ContactOpportunity {
  id: string
  title?: string | null
  status?: string | null
  pipeline_name?: string | null
  stage_name?: string | null
  stage_color?: string | null
  is_archived?: boolean
  is_blocked?: boolean
  deleted_at?: string | null
  close_reason?: string | null
  created_at?: string | null
}

interface Device {
  id: string
  name: string
  phone?: string | null
  jid?: string | null
  status: string
}

function getDisplayName(c: Contact): string {
  return [c.custom_name, c.name, c.last_name, c.push_name, c.short_name].find(name => name?.trim())?.trim() || 'Sin nombre'
}

function contactCoordinates(contact: Contact) {
  const handle = whatsappUsername(contact)
  const registered = contact.phone || (contact.has_extra_phone ? 'Teléfono adicional' : contact.has_extra_phone === false ? 'Sin teléfono' : 'Sin teléfono principal')
  return [registered, handle !== getDisplayName(contact) ? handle : ''].filter(Boolean).join(' · ')
}

function getInitials(c: Contact): string {
  const name = getDisplayName(c)
  if (!name || name === '?') return '?'
  // Filter to only letters/digits for initials
  const cleaned = name.replace(/[^a-zA-Z0-9\s\u00C0-\u024F]/g, '').trim()
  if (!cleaned) return name.charAt(0).toUpperCase()
  const parts = cleaned.split(/\s+/)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return cleaned.substring(0, 2).toUpperCase()
}

const DATE_PRESETS = [
  { key: 'last_15m', label: 'Últimos 15 min' },
  { key: 'last_hour', label: 'Última hora' },
  { key: 'today', label: 'Hoy' },
  { key: 'yesterday', label: 'Ayer' },
  { key: 'last_7d', label: 'Últimos 7 días' },
  { key: 'this_week', label: 'Esta semana' },
  { key: 'this_month', label: 'Este mes' },
  { key: 'last_30d', label: 'Últimos 30 días' },
  { key: 'custom', label: 'Rango personalizado' },
] as const

function resolveDatePreset(preset: string, customFrom?: string, customTo?: string): { from: string; to: string } | null {
  const now = new Date()
  switch (preset) {
    case 'last_15m': { const f = new Date(now.getTime() - 15 * 60 * 1000); return { from: f.toISOString(), to: now.toISOString() } }
    case 'last_hour': { const f = new Date(now.getTime() - 60 * 60 * 1000); return { from: f.toISOString(), to: now.toISOString() } }
    case 'today': { const s = new Date(now); s.setHours(0, 0, 0, 0); return { from: s.toISOString(), to: now.toISOString() } }
    case 'yesterday': { const s = new Date(now); s.setDate(s.getDate() - 1); s.setHours(0, 0, 0, 0); const e = new Date(s); e.setHours(23, 59, 59, 999); return { from: s.toISOString(), to: e.toISOString() } }
    case 'last_7d': { const f = new Date(now.getTime() - 7 * 24 * 60 * 60 * 1000); return { from: f.toISOString(), to: now.toISOString() } }
    case 'this_week': { const s = new Date(now); const dow = s.getDay(); s.setDate(s.getDate() - (dow === 0 ? 6 : dow - 1)); s.setHours(0, 0, 0, 0); return { from: s.toISOString(), to: now.toISOString() } }
    case 'this_month': { const s = new Date(now.getFullYear(), now.getMonth(), 1); return { from: s.toISOString(), to: now.toISOString() } }
    case 'last_30d': { const f = new Date(now.getTime() - 30 * 24 * 60 * 60 * 1000); return { from: f.toISOString(), to: now.toISOString() } }
    case 'custom': { if (!customFrom && !customTo) return null; const f = customFrom ? new Date(customFrom + 'T00:00:00').toISOString() : ''; const t = customTo ? new Date(customTo + 'T23:59:59').toISOString() : ''; return { from: f, to: t } }
    default: return null
  }
}

function opportunityLifecycle(opportunity: ContactOpportunity) {
  if (opportunity.deleted_at) return { label: 'Papelera', className: 'bg-slate-200 text-slate-700' }
  if (opportunity.is_archived) return { label: 'Archivada', className: 'bg-amber-100 text-amber-800' }
  if (opportunity.status === 'won') return { label: 'Ganada', className: 'bg-emerald-100 text-emerald-800' }
  if (opportunity.status === 'lost') return { label: 'Perdida', className: 'bg-red-100 text-red-800' }
  return { label: 'Abierta', className: 'bg-blue-100 text-blue-800' }
}

function ContactOpportunitySummary({
  contactId,
  opportunities,
  loading,
  error,
  selectedId,
  onSelect,
  onRetry,
  onOpen,
}: {
  contactId: string
  opportunities: ContactOpportunity[]
  loading: boolean
  error: string
  selectedId: string
  onSelect: (id: string) => void
  onRetry: () => void
  onOpen: (id: string) => void
}) {
  const selected = opportunities.find(opportunity => opportunity.id === selectedId) || opportunities[0]
  if (!loading && !error && !selected) return null
  const lifecycle = selected ? opportunityLifecycle(selected) : null
  const selectorId = `contact-opportunity-${contactId}`

  return (
    <section className="border-b border-slate-200 px-4 py-4" aria-labelledby={`${selectorId}-title`}>
      <div className="mb-3 flex items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <Radio className="h-4 w-4 shrink-0 text-slate-400" />
          <div className="min-w-0">
            <h4 id={`${selectorId}-title`} className="text-[11px] font-bold uppercase tracking-wider text-slate-500">Oportunidades</h4>
            {!loading && !error && <p className="text-[10px] text-slate-400">{opportunities.length} registro{opportunities.length === 1 ? '' : 's'} comercial{opportunities.length === 1 ? '' : 'es'}</p>}
          </div>
        </div>
      </div>

      {loading ? (
        <div className="flex min-h-20 items-center justify-center rounded-2xl border border-slate-200 bg-slate-50" aria-busy="true">
          <div className="h-5 w-5 animate-spin rounded-full border-2 border-slate-200 border-b-emerald-600 motion-reduce:animate-none" />
          <span className="ml-2 text-xs font-medium text-slate-500">Cargando oportunidades…</span>
        </div>
      ) : error ? (
        <div className="flex items-center gap-3 rounded-2xl border border-amber-200 bg-amber-50 px-3 py-3 text-xs text-amber-800" role="status">
          <AlertCircle className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1">{error}</span>
          <button type="button" onClick={onRetry} className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl hover:bg-amber-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-amber-500" aria-label="Reintentar oportunidades"><RefreshCw className="h-4 w-4" /></button>
        </div>
      ) : selected ? (
        <div className="space-y-3">
          {opportunities.length > 1 && (
            <div>
              <label htmlFor={selectorId} className="mb-1.5 block text-[10px] font-bold uppercase tracking-wider text-slate-400">Seleccionar oportunidad</label>
              <select id={selectorId} value={selected.id} onChange={event => onSelect(event.target.value)} className="h-11 w-full rounded-xl border border-slate-200 bg-white px-3 text-sm font-semibold text-slate-800 outline-none focus:border-emerald-500 focus:ring-2 focus:ring-emerald-100">
                {opportunities.map(opportunity => <option key={opportunity.id} value={opportunity.id}>{opportunity.title || 'Oportunidad sin título'}{opportunity.pipeline_name ? ` · ${opportunity.pipeline_name}` : ''}</option>)}
              </select>
            </div>
          )}
          <article className="rounded-2xl border border-slate-200 bg-slate-50/60 p-3">
            <div className="flex items-start gap-3">
              <span className="mt-1.5 h-3 w-3 shrink-0 rounded-full ring-2 ring-white shadow-[0_0_0_1px_rgba(15,23,42,0.15)]" style={{ backgroundColor: selected.stage_color || '#94a3b8' }} aria-hidden="true" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <h5 className="min-w-0 truncate text-sm font-bold text-slate-900">{selected.title || 'Oportunidad sin título'}</h5>
                  {lifecycle && <span className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase tracking-wide ${lifecycle.className}`}>{lifecycle.label}</span>}
                  {selected.is_blocked && <span className="rounded-full bg-red-50 px-2 py-0.5 text-[10px] font-bold uppercase tracking-wide text-red-700 ring-1 ring-red-200">No contactable</span>}
                </div>
                <p className="mt-1.5 text-xs text-slate-500">{selected.pipeline_name || 'Sin pipeline'} <span aria-hidden="true">·</span> <span className="font-medium text-slate-600">{selected.stage_name || 'Sin etapa'}</span></p>
                {selected.status === 'lost' && selected.close_reason && <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-red-700">Motivo: {selected.close_reason}</p>}
              </div>
            </div>
            <button type="button" onClick={() => onOpen(selected.id)} className="mt-3 inline-flex min-h-11 w-full items-center justify-center gap-2 rounded-xl border border-slate-200 bg-white px-3 text-xs font-bold text-slate-700 transition hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500">
              Abrir oportunidad <ExternalLink className="h-3.5 w-3.5" />
            </button>
          </article>
        </div>
      ) : null}
    </section>
  )
}

export default function ContactsPage() {
  const filterDates = useOperationalDateFields()
  const { leadsEnabled } = useLeadPolicy()
  const { requireOnline } = useClarinRuntime()
  const { ref: workspaceRef, width: workspaceWidth } = useContainerWidth<HTMLDivElement>()
  const crmWindowStorageScope = useCrmWindowStorageScope('contacts')
  const isCompactWorkspace = workspaceWidth > 0 && workspaceWidth < 1024
  const kommoEnabled = typeof window !== 'undefined' && localStorage.getItem('kommo_enabled') === 'true'
  const [contacts, setContacts] = useState<Contact[]>([])
  const [contactsInitialized, setContactsInitialized] = useState(false)
  const [devices, setDevices] = useState<Device[]>([])
  const [loading, setLoading] = useState(true)
  const [contactsError, setContactsError] = useState('')
  const [deletingContacts, setDeletingContacts] = useState(false)
  const [contactDeleteError, setContactDeleteError] = useState('')
  const [contactDeleteRetryIds, setContactDeleteRetryIds] = useState<string[]>([])
  const deletingContactsRef = useRef(false)
  const [total, setTotal] = useState(0)
  const [searchTerm, setSearchTerm] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useState('')
  const [searchEditRevision, setSearchEditRevision] = useState(0)
  const [settledSearchRevision, setSettledSearchRevision] = useState(0)
  const authScope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  const contactsScopeRef = useRef(authScope)
  const [queryScope, setQueryScope] = useState(authScope)
  const [appliedFilters, setAppliedFilters] = useState<ContactListFilters>(emptyContactListFilters)
  const [draftSortBy, setDraftSortBy] = useState('')
  const [draftSortOrder, setDraftSortOrder] = useState<'asc' | 'desc'>('asc')
  const [filterDevice, setFilterDevice] = useState('')
  const [filterLine, setFilterLine] = useState('')
  const [filterMissingName, setFilterMissingName] = useState(false)
  const [filterMissingPhone, setFilterMissingPhone] = useState(false)
  const [canSearchChats, setCanSearchChats] = useState(false)
  const [linkError, setLinkError] = useState('')
  const [badPaste, setBadPaste] = useState(false)
  const [linkRetry, setLinkRetry] = useState(0)
  const [readOnlyDetail, setReadOnlyDetail] = useState(false)
  const snapshotRef = useRef<string | undefined>(undefined)
  const loadedIds = useRef(new Set<string>())
  const [allTags, setAllTags] = useState<StructuredTag[]>([])

  // Advanced filter state
  const [showFilterDropdown, setShowFilterDropdown] = useState(false)
  const [filterTagNames, setFilterTagNames] = useState<Set<string>>(new Set())
  const [excludeFilterTagNames, setExcludeFilterTagNames] = useState<Set<string>>(new Set())
  const [tagFilterMode, setTagFilterMode] = useState<'OR' | 'AND'>('OR')
  const [tagSearchTerm, setTagSearchTerm] = useState('')
  const [debouncedTagSearchTerm, setDebouncedTagSearchTerm] = useDebouncedValue(tagSearchTerm)
  const [leadFormulaType, setLeadFormulaType] = useState<'simple' | 'advanced'>('simple')
  const [leadFormulaText, setLeadFormulaText] = useState('')
  const [leadFormulaIsValid, setLeadFormulaIsValid] = useState(true)
  const [filterDateField, setFilterDateField] = useState<'created_at' | 'updated_at'>('created_at')
  const [filterDatePreset, setFilterDatePreset] = useState('')
  const [filterDateFrom, setFilterDateFrom] = useState('')
  const [filterDateTo, setFilterDateTo] = useState('')
  const filterDropdownRef = useRef<HTMLDivElement>(null)
  // Infinite scroll state
  const CONTACTS_PAGE_SIZE = 50
  const [hasMore, setHasMore] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const offsetRef = useRef(0)
  const contactsRequestRef = useRef(0)
  const contactsAbortRef = useRef<AbortController | null>(null)
  const contactsBusyRef = useRef(false)
  const contactsRefreshQueuedRef = useRef(false)
  const latestFetchContactsRef = useRef<(reset?: boolean, silent?: boolean) => void>(() => {})
  const pendingContactAnchorRef = useRef<ContactScrollAnchor | null>(null)
  const exportAbortRef = useRef<AbortController | null>(null)
  const scrollContainerRef = useRef<HTMLDivElement>(null)

  // Selection
  const [selectionMode, setSelectionMode] = useState(false)
  const [{ ids: selectedIds, bulk: bulkSelection, compareOnly }, select] = useReducer(contactSearchSelection, undefined, emptyContactSelection)
  const reviewIds = useMemo(() => new Set([...selectedIds, ...compareOnly]), [selectedIds, compareOnly])
  const [review, setReview] = useState<'manual' | 'suggestions' | null>(null)

  // Detail / Edit
  const [selectedContact, setSelectedContact] = useState<Contact | null>(null)
  const [showDetailPanel, setShowDetailPanel] = useState(false)
  const [detailOpportunities, setDetailOpportunities] = useState<ContactOpportunity[]>([])
  const [selectedDetailOpportunityId, setSelectedDetailOpportunityId] = useState('')
  const [detailOpportunitiesLoading, setDetailOpportunitiesLoading] = useState(false)
  const [detailOpportunitiesError, setDetailOpportunitiesError] = useState('')
  const detailOpportunitiesRequestRef = useRef(0)
  const detailOpportunitiesAbortRef = useRef<AbortController | null>(null)
  const contactDetailSurfaceRef = useRef<ContactDetailSurfaceHandle>(null)

  // Sort
  const [sortBy, setSortBy] = useState('')
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>('asc')

  const [showImportModal, setShowImportModal] = useState(false)
  const [showCreateContact, setShowCreateContact] = useState(false)
  const [showPasteExcel, setShowPasteExcel] = useState(false)
  const [showBulkDocModal, setShowBulkDocModal] = useState(false)

  // Toolbar dropdown
  const [showMoreMenu, setShowMoreMenu] = useState(false)
  const [showMobileBulkMenu, setShowMobileBulkMenu] = useState(false)
  const moreMenuRef = useRef<HTMLDivElement>(null)
  const moreMenuPortalRef = useRef<HTMLDivElement>(null)

  // Close dropdown on outside click
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node) && !moreMenuPortalRef.current?.contains(e.target as Node)) {
        setShowMoreMenu(false)
      }
      if (cfColumnPickerRef.current && !cfColumnPickerRef.current.contains(e.target as Node)) {
        setShowCfColumnPicker(false)
      }
    }
    document.addEventListener('mousedown', handler)
    return () => document.removeEventListener('mousedown', handler)
  }, [])

  // Close filter dropdown on outside click
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (filterDropdownRef.current && !filterDropdownRef.current.contains(e.target as Node)) {
        setShowFilterDropdown(false)
      }
    }
    if (showFilterDropdown) {
      document.addEventListener('mousedown', handler)
      return () => document.removeEventListener('mousedown', handler)
    }
  }, [showFilterDropdown])

  // Broadcast
  const [showBroadcastModal, setShowBroadcastModal] = useState(false)
  const [submittingBroadcast, setSubmittingBroadcast] = useState(false)
  const [pendingBroadcastCampaignId, setPendingBroadcastCampaignId] = useState<string | null>(null)

  const openContactCreation = () => {
    if (requireOnline('Crear un contacto nuevo')) setShowCreateContact(true)
  }
  const openContactBroadcast = () => {
    if (campaignBlocked || !requireOnline('Crear una campaña masiva')) return
    fetchDevices()
    setShowBroadcastModal(true)
  }
  const openContactPasteImport = () => {
    if (requireOnline('Importar contactos desde Excel')) setShowPasteExcel(true)
  }
  const openContactFileImport = () => {
    if (requireOnline('Importar contactos desde Excel')) setShowImportModal(true)
  }

  // Send message / Inline chat
  const activeContactIdRef = useRef<string | null>(null)
  const contactDetailRequestRef = useRef(0)
  const contactDetailAbortRef = useRef<AbortController | null>(null)
  const whatsappChat = useWhatsAppChatLauncher({
    sessionKey: selectedContact?.id || null,
    contactId: selectedContact?.id || null,
  })
  const showSendMessage = whatsappChat.showDeviceSelector
  const showInlineChat = whatsappChat.chatOpen
  const inlineChatId = whatsappChat.chat?.id || ''
  const inlineChatDeviceId = whatsappChat.device?.id || whatsappChat.chat?.device_id || ''
  const closeWhatsAppChat = whatsappChat.close

  useEffect(() => {
    activeContactIdRef.current = selectedContact?.id || null
  }, [selectedContact?.id])

  const resetInlineChatState = whatsappChat.reset

  const closeInlineChatAndRestoreFocus = useCallback(() => {
    closeWhatsAppChat()
    requestAnimationFrame(() => {
      if (!(document.activeElement instanceof HTMLElement) || document.activeElement === document.body) {
        document.querySelector<HTMLElement>('[data-crm-message-action]')?.focus({ preventScroll: true })
      }
    })
  }, [closeWhatsAppChat])

  // Ver Leads modal
  const [showContactLeads, setShowContactLeads] = useState(false)
  const [contactLeadsTarget, setContactLeadsTarget] = useState<Contact | null>(null)
  const [contactLeads, setContactLeads] = useState<any[]>([])
  const [contactLeadsLoading, setContactLeadsLoading] = useState(false)
  const contactLeadsAbortRef = useRef<AbortController | null>(null)
  const contactOpportunitiesDialogRef = useRef<HTMLDivElement>(null)
  const closeContactOpportunities = useCallback(() => {
    contactLeadsAbortRef.current?.abort()
    setShowContactLeads(false)
    setContactLeads([])
    setContactLeadsTarget(null)
    setContactLeadsLoading(false)
  }, [])
  useAccessibleDialog(showContactLeads, contactOpportunitiesDialogRef, closeContactOpportunities)

  // Actions dropdown
  const [actionsMenuId, setActionsMenuId] = useState<string | null>(null)
  const [actionsMenuAnchor, setActionsMenuAnchor] = useState<HTMLButtonElement | null>(null)

  // Export
  const [showExportModal, setShowExportModal] = useState(false)
  const [exportFormat, setExportFormat] = useState<'excel' | 'csv'>('excel')
  const [exportScope, setExportScope] = useState<'all' | 'filtered'>('filtered')
  const [exporting, setExporting] = useState(false)
  const [exportIncludeTags, setExportIncludeTags] = useState(false)
  const router = useRouter()

  // Google Contacts sync
  const [googleConnected, setGoogleConnected] = useState(false)
  const [googleSyncing, setGoogleSyncing] = useState(false)

  // Custom field columns
  const [cfDefs, setCfDefs] = useState<CustomFieldDefinition[]>([])
  const [cfVisibleIds, setCfVisibleIds] = useState<Set<string>>(new Set())
  const [showCfColumnPicker, setShowCfColumnPicker] = useState(false)
  const cfColumnPickerRef = useRef<HTMLDivElement>(null)
  const [cfFilters, setCfFilters] = useCustomFieldFilterRows()

  const token = typeof window !== 'undefined' ? localStorage.getItem('token') : null
  const search = useMemo(() => parseContactSearch(debouncedSearch, typeof window === 'undefined' ? '' : window.location.origin), [debouncedSearch])
  const effectiveFilters = useMemo(() => search.absence ? { ...appliedFilters, [search.absence]: true } : appliedFilters, [appliedFilters, search.absence])
  const filterQuery = useMemo(() => contactFilterParams(effectiveFilters, search.query).toString(), [effectiveFilters, search.query])
  const contactQuery = useMemo(() => {
    const params = new URLSearchParams(filterQuery)
    params.set('search_mode', 'identify')
    if (cfVisibleIds.size) params.set('include_custom_fields', 'true')
    if (sortBy && (leadsEnabled || sortBy !== 'lead_count')) { params.set('sort_by', sortBy); params.set('sort_order', sortOrder) }
    return params.toString()
  }, [filterQuery, cfVisibleIds.size > 0, sortBy, sortOrder, leadsEnabled])
  const queryKey = `${authScope}:${contactQuery}:${settledSearchRevision}`
  const queryKeyRef = useRef(queryKey)
  queryKeyRef.current = queryKey
  const searchPending = authScope !== queryScope || searchTerm !== debouncedSearch || searchEditRevision !== settledSearchRevision
  const searchError = searchPending ? '' : badPaste ? INVALID_CONTACT_LINK : search.error
  const extendedSearch = badPaste || requiresIdentitySearch(effectiveFilters, debouncedSearch)
  const campaignBlocked = searchPending || extendedSearch || loading || Boolean(contactsError) || !total
  const campaignHint = extendedSearch || searchPending ? 'Para crear una campaña, quita la búsqueda y los filtros de datos faltantes, línea de chat o campos personalizados.' : ''
  const { page: relatedPage, loadingRelated, relatedError, loadRelated, resetRelated } = useRelatedContacts<Contact>(authScope, token, contactQuery)
  const related = useMemo(() => {
    const direct = new Set(contacts.map(row => row.id))
    return (relatedPage.related || []).filter(row => !direct.has(row.id))
  }, [contacts, relatedPage])
  const prefixLengths = useMemo(() => contactPrefixLengths([...contacts, ...related].map(c => c.id)), [contacts, related])
  const outsideSelection = useMemo(() => reviewIds.size - [...contacts, ...related].filter(c => reviewIds.has(c.id)).length, [reviewIds, contacts, related])
  const hasIdCollision = useMemo(() => contacts.filter(c => c.match_reasons?.some(reason => reason.kind === 'id_prefix')).length > 1, [contacts])
  const requestRelated = Boolean(search.query && !search.exactId)

  const invalidateContactQuery = () => {
    exportAbortRef.current?.abort()
    setExporting(false)
    contactsAbortRef.current?.abort()
    contactsRequestRef.current += 1
    contactsBusyRef.current = false
    contactsRefreshQueuedRef.current = false
    pendingContactAnchorRef.current = null
    setLoading(false)
    setLoadingMore(false)
  }
  const restoreFilterDraft = () => {
    setFilterDevice(appliedFilters.deviceId)
    setFilterLine(appliedFilters.chatLineId)
    setFilterMissingName(appliedFilters.missingName)
    setFilterMissingPhone(appliedFilters.missingPhone)
    setFilterTagNames(new Set(appliedFilters.tagNames))
    setExcludeFilterTagNames(new Set(appliedFilters.excludedTagNames))
    setTagFilterMode(appliedFilters.tagMode)
    setLeadFormulaType(appliedFilters.formulaType)
    setLeadFormulaText(appliedFilters.formulaText)
    setLeadFormulaIsValid(true)
    setFilterDateField(appliedFilters.dateField)
    setFilterDatePreset(appliedFilters.datePreset)
    setFilterDateFrom(appliedFilters.dateFrom)
    setFilterDateTo(appliedFilters.dateTo)
    setCfFilters(structuredClone(appliedFilters.customFields))
    setDraftSortBy(sortBy)
    setDraftSortOrder(sortOrder)
  }
  const openContactFilters = () => { filterDates.reset(); restoreFilterDraft(); setShowFilterDropdown(true) }
  const customFilterDraft = () => cfFilters.map(cf => {
    if (cfDefs.find(def => def.id === cf.field_id)?.field_type === 'date') {
      return { ...cf, value: filterDates.value(customFieldFilterDateKey(cf), String(cf.value || '')) }
    }
    return cf
  })
  const incompleteField = showFilterDropdown && customFilterDraft().some(fieldFilterIsIncomplete)
  const applyContactFilters = () => {
    if (incompleteField || !filterDates.validate()) return
    const resolved = resolveDatePreset(filterDatePreset, filterDates.value('from', filterDateFrom), filterDates.value('to', filterDateTo))
    setAppliedFilters({
      deviceId: filterDevice, chatLineId: filterLine,
      missingName: filterMissingName, missingPhone: filterMissingPhone,
      tagNames: [...filterTagNames], excludedTagNames: [...excludeFilterTagNames], tagMode: tagFilterMode,
      formulaType: leadFormulaType, formulaText: leadFormulaType === 'advanced' ? leadFormulaText : '',
      dateField: filterDateField, datePreset: filterDatePreset, dateFrom: resolved?.from || '', dateTo: resolved?.to || '',
      customFields: structuredClone(customFilterDraft()),
    })
    setSortBy(draftSortBy)
    setSortOrder(draftSortOrder)
    setShowFilterDropdown(false)
  }

  const loadDetailOpportunities = useCallback(async (contactId: string) => {
    const requestId = ++detailOpportunitiesRequestRef.current
    detailOpportunitiesAbortRef.current?.abort()
    const controller = new AbortController()
    detailOpportunitiesAbortRef.current = controller
    setDetailOpportunities([])
    setSelectedDetailOpportunityId('')
    setDetailOpportunitiesError('')
    if (!leadsEnabled) { setDetailOpportunitiesLoading(false); return }
    setDetailOpportunitiesLoading(true)

    try {
      const response = await fetch(`/api/contacts/${contactId}/leads`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await response.json().catch(() => null)
      if (!response.ok || !data?.success) {
        throw new Error(data?.error || 'No se pudieron cargar las oportunidades.')
      }
      if (requestId !== detailOpportunitiesRequestRef.current || activeContactIdRef.current !== contactId) return
      const opportunities = Array.isArray(data.leads) ? data.leads as ContactOpportunity[] : []
      setDetailOpportunities(opportunities)
      setSelectedDetailOpportunityId(opportunities[0]?.id || '')
    } catch (error) {
      if (controller.signal.aborted) return
      if (requestId !== detailOpportunitiesRequestRef.current || activeContactIdRef.current !== contactId) return
      setDetailOpportunitiesError(error instanceof Error ? error.message : 'No se pudieron cargar las oportunidades.')
    } finally {
      if (requestId === detailOpportunitiesRequestRef.current && activeContactIdRef.current === contactId) {
        setDetailOpportunitiesLoading(false)
      }
    }
  }, [token, leadsEnabled])

  useEffect(() => {
    if (leadsEnabled) return
    closeContactOpportunities()
    detailOpportunitiesRequestRef.current += 1
    detailOpportunitiesAbortRef.current?.abort()
    setDetailOpportunities([])
    setSelectedDetailOpportunityId('')
    setDetailOpportunitiesError('')
    setDetailOpportunitiesLoading(false)
    if (sortBy === 'lead_count') setSortBy('')
    if (draftSortBy === 'lead_count') setDraftSortBy('')
  }, [leadsEnabled, closeContactOpportunities, sortBy, draftSortBy])
  useEffect(() => {
    if (leadsEnabled && activeContactIdRef.current) void loadDetailOpportunities(activeContactIdRef.current)
  }, [leadsEnabled, loadDetailOpportunities])
  useEffect(() => () => contactLeadsAbortRef.current?.abort(), [])

  const closeDetailPanel = useCallback(() => {
    contactDetailRequestRef.current += 1
    contactDetailAbortRef.current?.abort()
    detailOpportunitiesRequestRef.current += 1
    detailOpportunitiesAbortRef.current?.abort()
    activeContactIdRef.current = null
    setShowDetailPanel(false)
    setDetailOpportunities([])
    setSelectedDetailOpportunityId('')
    setDetailOpportunitiesError('')
    setDetailOpportunitiesLoading(false)
    resetInlineChatState()
  }, [resetInlineChatState])

  const requestCloseDetailPanel = useCallback(() => {
    if (contactDetailSurfaceRef.current) return contactDetailSurfaceRef.current.requestClose()
    closeDetailPanel()
    return true
  }, [closeDetailPanel])

  useEffect(() => () => detailOpportunitiesAbortRef.current?.abort(), [])

  // Virtualizer for contacts table
  const contactsVirtualizer = useVirtualizer({
    count: contacts.length,
    getScrollElement: () => scrollContainerRef.current,
    estimateSize: () => 56,
    overscan: 15,
  })

  const fetchContacts = useCallback(async (reset: boolean = true, silent = false) => {
    if (!token || isAuthIdentityChanging(authScope) || searchPending || searchError) return
    const requestScope = getAuthScope()
    const requestKey = queryKey
    if (requestScope !== authScope) return
    if (silent && (contactsBusyRef.current || deletingContactsRef.current)) { contactsRefreshQueuedRef.current = true; return }
    contactsAbortRef.current?.abort()
    const controller = new AbortController()
    contactsAbortRef.current = controller
    contactsBusyRef.current = true
    const offset = reset ? 0 : offsetRef.current
    if (reset && !silent) {
      setLoading(true)
    } else if (!silent) {
      setLoadingMore(true)
    }
    const requestId = ++contactsRequestRef.current
    const current = () => requestId === contactsRequestRef.current && !controller.signal.aborted && requestKey === queryKeyRef.current && requestScope === getAuthScope()
    if (reset && !silent) setContactsError('')
    try {
      let snapshot = reset ? undefined : snapshotRef.current
      let firstPage: RelatedPage<Contact> | undefined
      const fetchPage = async (pageOffset: number, limit: number) => {
        const params = new URLSearchParams(contactQuery)
        if (requestRelated && pageOffset === 0) includeRelated(params)
        params.set('limit', String(limit)); params.set('offset', String(pageOffset)); params.set('has_phone', 'false')
        const res = await fetch(`/api/contacts?${params}`, { headers: { Authorization: `Bearer ${token}` }, signal: controller.signal })
        const data = await res.json().catch(() => ({}))
        if (!current()) throw new DOMException('Aborted', 'AbortError')
        if (!res.ok || !data.success) throw new Error(data.error || 'No se pudieron cargar los contactos')
        if (extendedSearch || snapshot || data.snapshot) snapshot = validateContactSnapshot(data.snapshot, snapshot)
        if (pageOffset === 0) firstPage = data
        if (!Array.isArray(data.contacts) || !Number.isSafeInteger(data.total) || data.total < 0 ||
          data.contacts.length !== Math.max(0, Math.min(limit, data.total - pageOffset))) throw new Error(CONTACT_LIST_CHANGED)
        return { contacts: data.contacts as Contact[], total: Number(data.total) }
      }
      const result = silent ? await refreshContactWindow(offsetRef.current, CONTACTS_PAGE_SIZE, fetchPage) : { ...await fetchPage(offset, CONTACTS_PAGE_SIZE), offset: -1 }
      if (current()) {
        const newContacts = result.contacts
        const serverTotal = result.total
        const pageIds = new Set(newContacts.map(contact => contact.id))
        if (pageIds.size !== newContacts.length || silent && result.offset !== newContacts.length ||
          !reset && newContacts.some(contact => loadedIds.current.has(contact.id))) throw new Error(CONTACT_LIST_CHANGED)
        if (reset) loadedIds.current = pageIds
        else for (const id of pageIds) loadedIds.current.add(id)
        snapshotRef.current = snapshot
        if (firstPage) {
          setCanSearchChats(Boolean(firstPage.can_search_chats))
          resetRelated(requestRelated ? firstPage : undefined)
        }
        if (silent) {
          const container = scrollContainerRef.current
          if (container) {
            const top = container.getBoundingClientRect().top
            const row = Array.from(container.querySelectorAll<HTMLElement>('[data-contact-id]')).find(item => item.getBoundingClientRect().bottom > top)
            if (row?.dataset.contactId) pendingContactAnchorRef.current = refreshedContactAnchor(newContacts, { id: row.dataset.contactId, index: Number(row.dataset.contactIndex) || 0, offset: row.getBoundingClientRect().top - top })
          }
        }
        setTotal(serverTotal)

        if (reset) {
          setContacts(newContacts)
          offsetRef.current = silent ? result.offset : newContacts.length
        } else {
          setContacts(prev => [...prev, ...newContacts])
          offsetRef.current = offset + newContacts.length
        }
        setHasMore(offsetRef.current < serverTotal)
        setContactsError('')
      }
    } catch (err) {
      if (requestId !== contactsRequestRef.current || controller.signal.aborted || requestKey !== queryKeyRef.current || requestScope !== getAuthScope()) return
      console.error('Failed to fetch contacts:', err)
      setContactsError(err instanceof Error ? err.message : 'No se pudieron cargar los contactos')
    } finally {
      if (requestId === contactsRequestRef.current) contactsBusyRef.current = false
      if (current()) {
        setLoading(false)
        setLoadingMore(false)
        setContactsInitialized(true)
        if (contactsRefreshQueuedRef.current) {
          contactsRefreshQueuedRef.current = false
          queueMicrotask(() => latestFetchContactsRef.current(true, true))
        }
      }
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, authScope, searchPending, searchError, extendedSearch, requestRelated, resetRelated, contactQuery, queryKey])
  latestFetchContactsRef.current = fetchContacts

  useLayoutEffect(() => {
    const anchor = pendingContactAnchorRef.current
    const container = scrollContainerRef.current
    if (!anchor || !container) return
    pendingContactAnchorRef.current = null
    const align = () => {
      const row = Array.from(container.querySelectorAll<HTMLElement>('[data-contact-id]')).find(item => item.dataset.contactId === anchor.id)
      if (!row) return false
      container.scrollTop += row.getBoundingClientRect().top - container.getBoundingClientRect().top - anchor.offset
      return true
    }
    if (align()) return
    if (!isCompactWorkspace) contactsVirtualizer.scrollToIndex(anchor.index, { align: 'start' })
    const frame = requestAnimationFrame(align)
    return () => cancelAnimationFrame(frame)
  }, [contacts, isCompactWorkspace, contactsVirtualizer])

  const loadMoreContacts = useCallback(() => {
    if (loading || loadingMore || !hasMore || contactsError) return
    fetchContacts(false)
  }, [loading, loadingMore, hasMore, contactsError, fetchContacts])

  const handleContactsScroll = useCallback(() => {
    const el = scrollContainerRef.current
    if (!el || !hasMore || loadingMore) return
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 300) {
      loadMoreContacts()
    }
  }, [hasMore, loadingMore, loadMoreContacts])

  const fetchDevices = useCallback(async () => {
    if (!token || isAuthIdentityChanging(authScope) || authScope !== getAuthScope()) return
    try {
      const res = await fetch('/api/devices', {
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (data.success && authScope === getAuthScope()) {
        setDevices(data.devices || [])
      }
    } catch (err) {
      console.error('Failed to fetch devices:', err)
    }
  }, [token, authScope])

  const fetchAllTags = useCallback(async () => {
    if (!token || isAuthIdentityChanging(authScope) || authScope !== getAuthScope()) return
    try {
      const res = await fetch('/api/tags', {
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (data.success && authScope === getAuthScope()) {
        setAllTags(data.tags || [])
      }
    } catch (err) {
      console.error('Failed to fetch tags:', err)
    }
  }, [token, authScope])

  useEffect(() => {
    if (isAuthIdentityChanging(authScope)) return
    const controller = new AbortController()
    fetchAllTags()
    // Fetch custom field definitions
    if (token) {
      fetch('/api/custom-fields', { headers: { Authorization: `Bearer ${token}` }, signal: controller.signal })
        .then(r => r.json())
        .then(d => {
          if (d.success && !controller.signal.aborted && authScope === getAuthScope()) {
            const defs: CustomFieldDefinition[] = d.definitions || []
            setCfDefs(defs)
            // Restore visible columns from localStorage
            try {
              const saved = localStorage.getItem('cf_columns_contacts')
              if (saved) {
                const ids: string[] = JSON.parse(saved)
                const validIds = ids.filter(id => defs.some(d => d.id === id))
                setCfVisibleIds(new Set(validIds))
              }
            } catch {}
          }
        })
        .catch(() => {})
    }
    if (token) {
      // Check Google Contacts status
      fetch('/api/google/status', { headers: { Authorization: `Bearer ${token}` }, signal: controller.signal })
        .then(r => r.json())
        .then(d => { if (d.success && !controller.signal.aborted && authScope === getAuthScope()) setGoogleConnected(d.connected || false) })
        .catch(() => {})
    }
    return () => controller.abort()
  }, [fetchAllTags, authScope, token])

  useEffect(() => {
    if (canSearchChats && queryScope === authScope) void fetchDevices()
  }, [canSearchChats, fetchDevices, authScope, queryScope])

  // Custom field column toggle
  const toggleCfColumn = useCallback((fieldId: string) => {
    setCfVisibleIds(prev => {
      const next = new Set(prev)
      if (next.has(fieldId)) next.delete(fieldId)
      else next.add(fieldId)
      localStorage.setItem('cf_columns_contacts', JSON.stringify(Array.from(next)))
      return next
    })
  }, [])

  // Format custom field value for table cell
  const formatCfCell = useCallback((def: CustomFieldDefinition, contact: Contact) => {
    const vals: CustomFieldValue[] = (contact as any).custom_field_values || []
    const val = vals.find(v => v.field_id === def.id)
    if (!val) return <span className="text-slate-300">—</span>
    switch (def.field_type) {
      case 'text': case 'email': case 'phone': case 'url':
        return <span className="truncate">{val.value_text || '—'}</span>
      case 'number':
        return <span>{val.value_number != null ? val.value_number : '—'}</span>
      case 'currency': {
        if (val.value_number == null) return <span className="text-slate-300">—</span>
        const sym = def.config?.symbol || '$'
        const dec = def.config?.decimals ?? 2
        return <span>{sym} {val.value_number.toLocaleString('es-PE', { minimumFractionDigits: dec, maximumFractionDigits: dec })}</span>
      }
      case 'date':
        if (!val.value_date) return <span className="text-slate-300">—</span>
        try { return <span>{new Date(val.value_date).toLocaleDateString('es-PE', { year: 'numeric', month: 'short', day: 'numeric' })}</span> }
        catch { return <span>{val.value_date}</span> }
      case 'checkbox':
        return <span className={val.value_bool ? 'text-emerald-600' : 'text-slate-400'}>{val.value_bool ? 'Sí' : 'No'}</span>
      case 'select': {
        const opt = def.config?.options?.find(o => o.value === val.value_text)
        return <span>{opt?.label || val.value_text || '—'}</span>
      }
      case 'multi_select': {
        if (!val.value_json || val.value_json.length === 0) return <span className="text-slate-300">—</span>
        return <div className="flex flex-wrap gap-0.5">{val.value_json.slice(0, 2).map(v => {
          const o = def.config?.options?.find(opt => opt.value === v)
          return <span key={v} className="px-1.5 py-0.5 bg-slate-100 text-slate-600 text-[10px] rounded-full">{o?.label || v}</span>
        })}{val.value_json.length > 2 && <span className="text-[10px] text-slate-400">+{val.value_json.length - 2}</span>}</div>
      }
      default: return <span className="text-slate-300">—</span>
    }
  }, [])

  // WebSocket listener for custom field definition updates
  useEffect(() => {
    const unsubscribe = subscribeWebSocket((data: unknown) => {
      if (authScope !== getAuthScope() || isAuthIdentityChanging(authScope)) return
      const msg = data as { event?: string }
      if (msg.event === 'contact_update' || msg.event === 'device_deletion') {
        const change = contactChange(data)
        if (change?.action === 'review_changed') return
        if (change?.action === 'merged' && change.contactId && change.contactId === activeContactIdRef.current) void loadDetailOpportunities(change.contactId)
        if (change?.removed.length) {
          select({ type: 'remove', ids: change.removed })
          if (change.removed.includes(activeContactIdRef.current || '')) {
            closeDetailPanel()
            setSelectedContact(null)
          }
        }
        void fetchContacts(true, true)
      } else if (msg.event === 'custom_field_def_update') {
        if (token) {
          fetch('/api/custom-fields', { headers: { Authorization: `Bearer ${token}` } })
            .then(r => r.json())
            .then(d => { if (d.success && authScope === getAuthScope()) setCfDefs(d.definitions || []) })
            .catch(() => {})
        }
      }
    })
    return () => unsubscribe()
  }, [fetchContacts, token, authScope, closeDetailPanel, loadDetailOpportunities])

  // Debounced fetch: resets scroll to top on filter/search change
  useEffect(() => {
    const timer = setTimeout(() => { setDebouncedSearch(searchTerm); setSettledSearchRevision(searchEditRevision) }, SEARCH_DEBOUNCE_MS)
    return () => clearTimeout(timer)
  }, [searchTerm, searchEditRevision])

  useEffect(() => () => contactsAbortRef.current?.abort(), [])

  const updateSearchTerm = (value: string, immediate = false, invalidLink = false) => {
    invalidateContactQuery()
    setBadPaste(invalidLink)
    const revision = searchEditRevision + 1
    setSearchEditRevision(revision)
    setSearchTerm(value)
    if (!value.trim() || immediate) { setDebouncedSearch(value); setSettledSearchRevision(revision) }
  }

  const handleSearchPaste = (event: React.ClipboardEvent<HTMLInputElement>) => {
    const value = event.clipboardData.getData('text/plain').trim()
    const pasted = parseContactSearch(value, window.location.origin)
    if (!pasted.exactId && pasted.error !== INVALID_CONTACT_LINK) return
    event.preventDefault()
    // Discard extra parameters, including session values, before updating React state.
    updateSearchTerm(pasted.query, true, Boolean(pasted.error))
  }

  useEffect(() => {
    contactsScopeRef.current = authScope
    setQueryScope(authScope)
    setSearchTerm('')
    setBadPaste(false)
    setDebouncedSearch('')
    setSearchEditRevision(0)
    setSettledSearchRevision(0)
    setLinkError('')
    setCanSearchChats(false)
    setShowBroadcastModal(false)
    setPendingBroadcastCampaignId(null)
    contactsBusyRef.current = false
    contactsRefreshQueuedRef.current = false
    pendingContactAnchorRef.current = null
    deletingContactsRef.current = false
    setDeletingContacts(false)
    setContactDeleteError('')
    setContactDeleteRetryIds([])
    contactsAbortRef.current?.abort()
    contactsRequestRef.current += 1
    contactDetailAbortRef.current?.abort()
    contactDetailRequestRef.current += 1
    detailOpportunitiesAbortRef.current?.abort()
    detailOpportunitiesRequestRef.current += 1
    activeContactIdRef.current = null
    setContacts([])
    setContactsInitialized(false)
    setDevices([])
    setAllTags([])
    setCfDefs([])
    setCfVisibleIds(new Set())
    setGoogleConnected(false)
    setTotal(0)
    setHasMore(false)
    setSelectedContact(null)
    setShowDetailPanel(false)
    setShowFilterDropdown(false)
    setShowExportModal(false)
    setShowContactLeads(false)
    setContactLeads([])
    setContactLeadsTarget(null)
    setReview(null)
    setSelectionMode(false)
    setShowMobileBulkMenu(false)
    select({ type: 'clear' })
    setAppliedFilters(emptyContactListFilters())
    resetInlineChatState()
    return () => { contactsAbortRef.current?.abort(); contactsRequestRef.current += 1 }
  }, [authScope, resetInlineChatState])

  useEffect(() => {
    exportAbortRef.current?.abort()
    setExporting(false)
    return () => exportAbortRef.current?.abort()
  }, [queryKey])

  useLayoutEffect(() => {
    snapshotRef.current = undefined
    loadedIds.current.clear()
    setContacts([])
    resetRelated()
    setTotal(0)
    setHasMore(false)
    setContactsError('')
    setActionsMenuId(null)
    if (scrollContainerRef.current) scrollContainerRef.current.scrollTop = 0
    pendingContactAnchorRef.current = null
    setLoadingMore(false)
    offsetRef.current = 0
  }, [queryKey, resetRelated])

  useEffect(() => {
    void fetchContacts(true)
  }, [fetchContacts])

  // Auto-open contact detail from URL params (e.g. ?contact_id=UUID&scroll=tasks)
  useEffect(() => {
    if (!token || isAuthIdentityChanging(authScope) || authScope !== getAuthScope()) return
    const params = new URLSearchParams(window.location.search)
    if (!params.has('contact_id')) return
    const cId = contactIdFromLink(window.location.href, window.location.origin)
    if (!cId) { setLinkError(INVALID_CONTACT_LINK); return }
    setLinkError('')
    const controller = new AbortController()
    contactDetailAbortRef.current?.abort()
    contactDetailAbortRef.current = controller
    const requestId = ++contactDetailRequestRef.current
    const current = () => !controller.signal.aborted && requestId === contactDetailRequestRef.current && activeContactIdRef.current === cId && authScope === getAuthScope()
    const fetchAndOpenContact = async () => {
      activeContactIdRef.current = cId
      resetInlineChatState()
      try {
        const res = await fetch(`/api/contacts/${cId}`, {
          headers: { Authorization: `Bearer ${token}` },
          signal: controller.signal,
        })
        const data = await res.json().catch(() => null)
        if (!current()) return
        if (res.ok && data?.success && data.contact?.id === cId) {
          setReadOnlyDetail(false)
          setSelectedContact(data.contact)
          void loadDetailOpportunities(cId)
          setShowDetailPanel(true)
          // Consume only the completed intent. Hydration and identity changes may
          // cancel an earlier request, so its URL must remain available to retry.
          const currentParams = new URLSearchParams(window.location.search)
          if (contactIdFromLink(window.location.href, window.location.origin) === cId) {
            currentParams.delete('contact_id')
            currentParams.delete('scroll')
            const remainingQuery = currentParams.toString()
            window.history.replaceState(window.history.state, '', `${window.location.pathname}${remainingQuery ? `?${remainingQuery}` : ''}${window.location.hash}`)
          }
        } else {
          activeContactIdRef.current = null
          setLinkError('No pudimos abrir esta ficha en la cuenta activa.')
        }
      } catch {
        if (current()) {
          activeContactIdRef.current = null
          setLinkError('No se pudo cargar la ficha. Revisa la conexión.')
        }
      }
    }
    void fetchAndOpenContact()
    return () => controller.abort()
  }, [authScope, token, linkRetry, loadDetailOpportunities, resetInlineChatState])

  // Close modals on Escape (topmost first)
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (showMobileBulkMenu) { setShowMobileBulkMenu(false); return }
      if (actionsMenuId) { setActionsMenuId(null); return }
      if (showMoreMenu) { setShowMoreMenu(false); return }
      if (showFilterDropdown) { setShowFilterDropdown(false); return }
    }
    document.addEventListener('keydown', h)
    return () => document.removeEventListener('keydown', h)
  }, [actionsMenuId, showFilterDropdown, showMobileBulkMenu, showMoreMenu])

  const openDetail = (contact: Contact, readOnly = false) => {
    if (showDetailPanel && selectedContact?.id !== contact.id && !requestCloseDetailPanel()) return
    resetInlineChatState()
    contactDetailRequestRef.current += 1
    contactDetailAbortRef.current?.abort()
    activeContactIdRef.current = contact.id
    setLinkError('')
    setReadOnlyDetail(readOnly)
    setSelectedContact(contact)
    setShowDetailPanel(true)
    if (!readOnly) void loadDetailOpportunities(contact.id)
  }

  const deleteContacts = async (contactIds: string[]) => {
    const ids = [...new Set(contactIds)]
    if (!ids.length || deletingContactsRef.current) return
    if (!confirm(`¿Eliminar ${ids.length === 1 ? 'este contacto' : `${ids.length} contactos`}? También se eliminarán sus leads, chats y mensajes. Esta acción no se puede deshacer.`)) return
    const requestScope = getAuthScope()
    deletingContactsRef.current = true
    setDeletingContacts(true)
    setContactDeleteError('')
    setContactDeleteRetryIds([])
    invalidateContactQuery()
    try {
      const res = await fetch(ids.length === 1 ? `/api/contacts/${ids[0]}` : '/api/contacts/batch', {
        method: 'DELETE',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        ...(ids.length > 1 ? { body: JSON.stringify({ ids }) } : {}),
      })
      const data = await res.json().catch(() => null)
      if (requestScope !== getAuthScope()) return
      if (!res.ok || !data?.success) throw new Error(data?.error || 'No se pudo eliminar el contacto. Revisa tus permisos e inténtalo de nuevo.')
      if (activeContactIdRef.current && ids.includes(activeContactIdRef.current)) {
        closeDetailPanel()
        setSelectedContact(null)
      }
      setContacts(current => current.filter(contact => !ids.includes(contact.id)))
      select({ type: 'remove', ids })
      setTotal(current => Math.max(0, current - ids.length))
      offsetRef.current = Math.max(0, offsetRef.current - ids.length)
      void fetchContacts(true, true)
    } catch (error) {
      if (requestScope !== getAuthScope()) return
      setContactDeleteError(error instanceof Error ? error.message : 'No pudimos confirmar la eliminación. Revisa la conexión e inténtalo de nuevo.')
      setContactDeleteRetryIds(ids)
    } finally {
      if (requestScope === getAuthScope()) {
        deletingContactsRef.current = false
        setDeletingContacts(false)
        if (contactsRefreshQueuedRef.current) {
          contactsRefreshQueuedRef.current = false
          void latestFetchContactsRef.current(true, true)
        }
      }
    }
  }
  const handleDeleteContact = (contactId: string) => deleteContacts([contactId])
  const handleDeleteSelected = () => { if (!compareOnly.size) void deleteContacts([...selectedIds]) }

  const toggleSelection = (id: string) => {
    if (!review) select({ type: 'toggle', id })
  }

  const handleGoogleBatchSync = async () => {
    if (!requireOnline('Sincronizar contactos con Google')) return
    if (compareOnly.size || selectedIds.size === 0 || selectedIds.size > 30) return
    setGoogleSyncing(true)
    try {
      const res = await fetch('/api/google/contacts/batch/sync', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ contact_ids: Array.from(selectedIds) }),
      })
      const data = await res.json()
      if (data.success) {
        fetchContacts()
        select({ type: 'clear' })
        setSelectionMode(false)
      } else {
        alert(data.error || 'Error al sincronizar')
      }
    } catch {
      alert('Error de conexión')
    } finally {
      setGoogleSyncing(false)
    }
  }

  const handleGoogleBatchDesync = async () => {
    if (!requireOnline('Desconectar contactos de Google')) return
    if (compareOnly.size || selectedIds.size === 0 || selectedIds.size > 30) return
    if (!confirm(`¿Dejar de sincronizar ${selectedIds.size} contacto(s) con Google?`)) return
    setGoogleSyncing(true)
    try {
      const res = await fetch('/api/google/contacts/batch/desync', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ contact_ids: Array.from(selectedIds) }),
      })
      const data = await res.json()
      if (data.success) {
        fetchContacts()
        select({ type: 'clear' })
        setSelectionMode(false)
      } else {
        alert(data.error || 'Error al desincronizar')
      }
    } catch {
      alert('Error de conexión')
    } finally {
      setGoogleSyncing(false)
    }
  }

  const handleGoogleSyncSingle = async (contactId: string) => {
    if (!requireOnline('Sincronizar el contacto con Google')) return
    setGoogleSyncing(true)
    try {
      const res = await fetch(`/api/google/contacts/${contactId}/sync`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (data.success) {
        fetchContacts()
      } else {
        alert(data.error || 'Error al sincronizar')
      }
    } catch {
      alert('Error de conexión')
    } finally {
      setGoogleSyncing(false)
    }
  }

  const openReview = (mode: 'manual' | 'suggestions') => {
    if (review || !requireOnline('Revisar contactos')) return
    if (mode === 'manual' && (bulkSelection || reviewIds.size < 2)) return
    if (showDetailPanel && !requestCloseDetailPanel()) return
    setShowMobileBulkMenu(false)
    setShowMoreMenu(false)
    setReview(mode)
  }
  const handleFindDuplicates = () => openReview('suggestions')

  const handleSendWhatsApp = (phone: string, contactOverride?: Contact) => {
    if (!requireOnline('Abrir WhatsApp')) return
    const contactId = contactOverride?.id || activeContactIdRef.current
    if (contactOverride) {
      if (showDetailPanel && selectedContact?.id !== contactOverride.id && !requestCloseDetailPanel()) return
      contactDetailRequestRef.current += 1
      activeContactIdRef.current = contactOverride.id
      setReadOnlyDetail(false)
      setSelectedContact(contactOverride)
      setShowDetailPanel(true)
      void loadDetailOpportunities(contactOverride.id)
    }
    void whatsappChat.open(phone, { contactId, sessionKey: contactId })
  }

  // Active filter count
  const activeFilterCount = contactFilterCount(effectiveFilters)
  const clearFilters = () => {
    if (search.absence) updateSearchTerm('')
    setAppliedFilters(emptyContactListFilters())
  }
  const removeSearchFilter = (key: 'chatLineId' | 'missingName' | 'missingPhone') => {
    if (search.absence === key) updateSearchTerm('')
    setAppliedFilters(current => ({ ...current, [key]: key === 'chatLineId' ? '' : false }))
  }
  const exportBlocked = Boolean(searchPending || searchError || loading || contactsError)
  const openExport = () => { setExportScope('filtered'); setShowExportModal(true) }
  const noResults = <EmptyContactSearch filtered={activeFilterCount > 0} searching={Boolean(search.query)} onClear={clearFilters} />
  const mobileFilterAdjustmentCount = activeFilterCount + (sortBy ? 1 : 0)

  const buildBroadcastContactFilters = () => new URLSearchParams(filterQuery)

  // Filtered tags for tag browser
  const filteredTags = allTags.filter(t =>
    !debouncedTagSearchTerm.trim() || t.name.toLowerCase().includes(debouncedTagSearchTerm.trim().toLowerCase())
  )
  const tagSearchPending = tagSearchTerm !== debouncedTagSearchTerm

  // Fetch leads for a contact
  const fetchContactLeads = async (contact: Contact) => {
    if (!leadsEnabled) return
    contactLeadsAbortRef.current?.abort()
    const controller = new AbortController()
    contactLeadsAbortRef.current = controller
    setContactLeadsTarget(contact)
    setShowContactLeads(true)
    setContactLeadsLoading(true)
    try {
      const res = await fetch(`/api/contacts/${contact.id}/leads`, {
        headers: { Authorization: `Bearer ${token}` },
        signal: controller.signal,
      })
      const data = await res.json()
      if (controller.signal.aborted) return
      if (data.success) {
        setContactLeads(data.leads || [])
      }
    } catch {
      console.error('Failed to fetch contact leads')
    } finally {
      if (!controller.signal.aborted) setContactLeadsLoading(false)
    }
  }

  // Export contacts
  const handleExportContacts = async () => {
    if (exporting || searchPending || searchError || loading || contactsError || isAuthIdentityChanging(authScope)) return
    exportAbortRef.current?.abort()
    const controller = new AbortController()
    exportAbortRef.current = controller
    const requestScope = getAuthScope()
    const requestKey = queryKey
    const isCurrent = () => !controller.signal.aborted && requestScope === getAuthScope() && requestKey === queryKeyRef.current
    setExporting(true)
    try {
      const allContacts = await fetchContactExportPages<Contact>(exportScope === 'filtered' ? contactQuery : 'search_mode=identify', async query => {
        const res = await fetch(`/api/contacts?${query}`, { headers: { Authorization: `Bearer ${token}` }, signal: controller.signal })
        const data = await res.json().catch(() => ({}))
        if (!res.ok || !data.success) throw new Error(data.error || 'No se pudo exportar la lista de contactos')
        return { contacts: Array.isArray(data.contacts) ? data.contacts : [], total: Number(data.total || 0), snapshot: data.snapshot }
      }, isCurrent, exportScope === 'filtered' ? snapshotRef.current : undefined)
      if (!allContacts || !isCurrent()) return
      const { utils, writeFile } = await import('xlsx')
      if (!isCurrent()) return
      const rows = allContacts.map(c => {
        const row: Record<string, string> = {
          'telefono': c.phone || '',
          'Usuario de WhatsApp': whatsappUsername(c),
          'nombre': c.custom_name || c.name || c.push_name || c.short_name || whatsappUsername(c) || c.phone || '',
          'apellido': c.last_name || '',
          'email': c.email || '',
          'empresa': c.company || '',
          'notas': c.notes || '',
          'dni': c.dni || '',
          'fecha_nacimiento': c.birth_date ? c.birth_date.split('T')[0] : '',
          'direccion': c.address || '',
        }
        if (exportIncludeTags) {
          row['tags'] = (c.structured_tags || []).map(t => t.name).join(', ') || (c.tags || []).join(', ')
        }
        return row
      })

      if (exportFormat === 'excel') {
        const wb = utils.book_new()
        const ws = utils.json_to_sheet(rows)
        utils.book_append_sheet(wb, ws, 'Contactos')
        writeFile(wb, `contactos_${format(new Date(), 'yyyy-MM-dd')}.xlsx`)
      } else {
        const ws = utils.json_to_sheet(csvTextRows(rows))
        const csv = utils.sheet_to_csv(ws)
        const blob = new Blob(['\ufeff' + csv], { type: 'text/csv;charset=utf-8' })
        const url = URL.createObjectURL(blob)
        const a = document.createElement('a')
        a.href = url
        a.download = `contactos_${format(new Date(), 'yyyy-MM-dd')}.csv`
        a.click()
        URL.revokeObjectURL(url)
      }
      setShowExportModal(false)
    } catch (err) {
      if (!isCurrent()) return
      console.error('Export failed:', err)
      alert(err instanceof Error ? err.message : 'Error al exportar contactos')
    } finally {
      if (exportAbortRef.current === controller) setExporting(false)
    }
  }

  const handleCreateBroadcastFromContacts = async (formResult: CampaignFormResult) => {
    if (campaignBlocked || !requireOnline('Crear una campaña masiva')) return
    setSubmittingBroadcast(true)
    let campaignId = pendingBroadcastCampaignId
    try {
      // Create only once. Any failed downstream step leaves this same draft
      // available for a safe retry instead of creating another campaign.
      if (!campaignId) {
        const createRes = await fetch('/api/campaigns', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
          body: JSON.stringify({
            name: formResult.name,
            device_id: formResult.device_id,
            message_template: formResult.message_template,
            attachments: formResult.attachments,
            settings: formResult.settings,
          }),
        })
        const createData = await createRes.json()
        if (!createRes.ok || !createData.success || !createData.campaign?.id) {
          throw new Error(createData.error || 'No se pudo crear la campaña')
        }
        campaignId = createData.campaign.id
        setPendingBroadcastCampaignId(campaignId)
      }

      // Spreadsheet rows become real Contacts before the filtered set is
      // resolved. The unique campaign/contact index prevents retry duplicates.
      if (formResult.recipients && formResult.recipients.length > 0) {
        const sheetRecipients = formResult.recipients.map(r => ({
          jid: r.phone + '@s.whatsapp.net',
          name: r.name || '',
          phone: r.phone,
          metadata: r.metadata || {},
        }))
        const sheetRes = await fetch(`/api/campaigns/${campaignId}/recipients`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
          body: JSON.stringify({ recipients: sheetRecipients, save_as_contacts: true }),
        })
        const sheetData = await sheetRes.json()
        if (!sheetRes.ok || !sheetData.success) {
          throw new Error(sheetData.error || 'No se pudieron agregar los teléfonos pegados')
        }
      }

      const filterParams = buildBroadcastContactFilters()
      const recipientsRes = await fetch(`/api/campaigns/${campaignId}/recipients/from-contacts?${filterParams.toString()}`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${token}` },
      })
      const recipientsData = await recipientsRes.json()
      if (!recipientsRes.ok || !recipientsData.success) {
        throw new Error(recipientsData.error || 'No se pudieron agregar los contactos filtrados')
      }

      // Scheduling is deliberately last: a campaign cannot become scheduled
      // until the backend confirms that it has persisted recipients.
      if (formResult.scheduled_at) {
        const scheduleRes = await fetch(`/api/campaigns/${campaignId}`, {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
          body: JSON.stringify({ status: 'scheduled', scheduled_at: formResult.scheduled_at }),
        })
        const scheduleData = await scheduleRes.json()
        if (!scheduleRes.ok || !scheduleData.success) {
          throw new Error(scheduleData.error || 'Los destinatarios se guardaron, pero no se pudo programar la campaña')
        }
      }

      setPendingBroadcastCampaignId(null)
      setShowBroadcastModal(false)
      const excluded = Number(recipientsData.excluded_count || 0)
      const totalRecipients = Number(recipientsData.total_recipients || 0)
      alert(
        excluded > 0
          ? `Campaña creada con ${totalRecipients} destinatarios. ${excluded} contacto(s) fueron excluidos por no tener teléfono o estar marcados como “No contactar”.`
          : `Campaña creada con ${totalRecipients} destinatarios.`,
      )
      router.push('/dashboard/broadcasts')
    } catch (error) {
      const message = error instanceof Error ? error.message : 'Error al crear campaña desde contactos'
      if (campaignId) {
        alert(`La campaña quedó guardada como borrador. ${message}`)
      } else {
        alert(message)
      }
    } finally {
      setSubmittingBroadcast(false)
    }
  }

  const canReview = !bulkSelection && reviewIds.size >= 2 && !review && !deletingContacts && !googleSyncing
  const compactSelection = isCompactWorkspace || workspaceWidth < (googleConnected ? 1350 : 1120)
  const showReviewAction = workspaceWidth >= 850
  const mobileActionContact = actionsMenuId ? contacts.find(contact => contact.id === actionsMenuId) || null : null

  if (isAuthIdentityChanging(authScope) || contactsScopeRef.current !== authScope || loading && !contactsInitialized) {
    return (
      <div ref={workspaceRef} className="flex h-full min-h-0 items-center justify-center">
        <div className="animate-spin rounded-full h-8 w-8 border-b-2 border-emerald-600" />
      </div>
    )
  }

  return (
    <div ref={workspaceRef} className="flex flex-col h-full min-h-0">
      {/* Header */}
      <div className="flex flex-wrap items-center gap-2 py-2 sm:gap-3 shrink-0">
        <div className={`order-1 flex items-center gap-2 sm:order-none ${selectionMode && workspaceWidth < 540 ? 'basis-full' : 'min-w-0 flex-1 sm:flex-none'}`}>
          <h1 className="text-lg font-bold text-slate-900 whitespace-nowrap">Contactos</h1>
          <span className="text-xs text-slate-400 font-medium tabular-nums bg-slate-100 px-2 py-0.5 rounded-full">{total.toLocaleString()}</span>
        </div>

        <div ref={filterDropdownRef} className="relative order-3 basis-full sm:order-none sm:flex-1 sm:basis-auto sm:min-w-0 sm:max-w-lg">
          <Search className="absolute left-2.5 top-1/2 -translate-y-1/2 w-3.5 h-3.5 text-slate-400 z-10" />
          <input
            type="text"
            value={searchTerm}
            onChange={(e) => updateSearchTerm(e.target.value)}
            onPaste={handleSearchPaste}
            placeholder={isCompactWorkspace ? 'Nombre, número, @usuario o ID' : CONTACT_SEARCH_LABEL}
            aria-label={CONTACT_SEARCH_LABEL}
            title={CONTACT_SEARCH_LABEL}
            autoComplete="off"
            aria-invalid={Boolean(searchError)}
            aria-describedby={searchError ? 'contact-search-error' : undefined}
            aria-busy={searchPending || loading}
            className={`h-11 w-full rounded-xl border bg-white pl-8 pr-24 text-sm text-slate-800 placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500 ${activeFilterCount > 0 ? 'border-emerald-400 ring-1 ring-emerald-200' : 'border-slate-200'}`}
          />
          {(searchPending || loading) && <Loader2 aria-label="Esperando para buscar contactos" className="absolute right-20 top-1/2 h-4 w-4 -translate-y-1/2 animate-spin text-emerald-500" />}
          {(searchTerm || badPaste) && <button type="button" onMouseDown={event => event.preventDefault()} onClick={() => updateSearchTerm('')} aria-label="Limpiar búsqueda de contactos" className="absolute right-11 top-1/2 flex h-11 w-9 -translate-y-1/2 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-100"><X className="h-4 w-4" /></button>}
          <button
            type="button"
            onMouseDown={(event) => event.preventDefault()}
            onClick={openContactFilters}
            className="absolute right-0 top-0 inline-flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
            aria-label={`Abrir filtros y orden${mobileFilterAdjustmentCount > 0 ? `, ${mobileFilterAdjustmentCount} ajustes activos` : ''}`}
            title="Filtros y orden"
            aria-expanded={showFilterDropdown}
          >
            <Filter className="h-5 w-5" />
            {mobileFilterAdjustmentCount > 0 && <span className="absolute right-1.5 top-1.5 flex h-4 min-w-4 items-center justify-center rounded-full bg-emerald-600 px-1 text-[9px] font-bold text-white">{mobileFilterAdjustmentCount}</span>}
          </button>

          {/* Filter dropdown */}
          {showFilterDropdown && (
            <div className={`${isCompactWorkspace ? 'app-viewport fixed inset-0 z-[70] h-[var(--app-height,100dvh)] w-full' : 'absolute left-0 top-full z-40 mt-1.5 h-auto max-h-[70vh] w-[min(760px,80vw)] rounded-xl border'} flex flex-col overflow-hidden border-slate-200 bg-white shadow-2xl`} onMouseDown={(e) => e.stopPropagation()}>
              {/* Dropdown header */}
              <div className="px-4 py-3 border-b border-slate-100 flex items-center justify-between shrink-0">
                <div className="flex items-center gap-2.5">
                  <Filter className="w-4 h-4 text-emerald-500" />
                  <span className="text-sm font-semibold text-slate-800">Filtros y orden</span>
                  {mobileFilterAdjustmentCount > 0 && (
                    <span className="text-[10px] font-medium bg-emerald-50 text-emerald-600 px-2 py-0.5 rounded-full">{mobileFilterAdjustmentCount} activo{mobileFilterAdjustmentCount > 1 ? 's' : ''}</span>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  {activeFilterCount > 0 && (
                    <button
                      onClick={() => { setFilterTagNames(new Set()); setExcludeFilterTagNames(new Set()); setTagFilterMode('OR'); setLeadFormulaType('simple'); setLeadFormulaText(''); setLeadFormulaIsValid(true); setFilterLine(''); setFilterMissingName(false); setFilterMissingPhone(false); setFilterDateField('created_at'); setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo(''); setFilterDevice(''); setCfFilters([]) }}
                      className="text-[11px] text-red-400 hover:text-red-600 font-medium transition-colors"
                    >
                      Limpiar todo
                    </button>
                  )}
                  <button onClick={() => setShowFilterDropdown(false)} className={`flex items-center justify-center rounded-xl transition-colors hover:bg-slate-100 ${isCompactWorkspace ? 'h-11 w-11' : 'h-8 w-8'}`} aria-label="Cerrar filtros y orden">
                    <X className="w-4 h-4 text-slate-400" />
                  </button>
                </div>
              </div>

              {/* ─── Responsive Body: 2 cols when space, 1 col when narrow ─── */}
              <div className={`flex min-h-0 flex-1 ${isCompactWorkspace ? 'flex-col overflow-y-auto' : 'flex-row overflow-hidden'}`}>

                {/* ══ Left Column — Device + Date ══ */}
                <div className={`${isCompactWorkspace ? 'w-full border-b p-4' : 'w-[220px] overflow-y-auto border-r p-3'} shrink-0 space-y-4 border-slate-100 bg-slate-50/30`}>
                <fieldset>
                  <legend className="mb-1 text-[10px] font-bold uppercase tracking-widest text-slate-500">Datos faltantes</legend>
                  <label className="flex min-h-9 cursor-pointer items-center gap-2 text-sm text-slate-700 [@media(pointer:coarse)]:min-h-11">
                    <input type="checkbox" checked={filterMissingName} onChange={event => setFilterMissingName(event.target.checked)} className="rounded border-slate-300 text-emerald-700 focus:ring-emerald-600" />
                    Sin nombre
                  </label>
                  <label className="flex min-h-9 cursor-pointer items-center gap-2 text-sm text-slate-700 [@media(pointer:coarse)]:min-h-11">
                    <input type="checkbox" checked={filterMissingPhone} onChange={event => setFilterMissingPhone(event.target.checked)} className="rounded border-slate-300 text-emerald-700 focus:ring-emerald-600" />
                    Sin teléfono
                  </label>
                  <p className="text-xs text-slate-500">Incluye principal y adicionales.</p>
                </fieldset>
                {canSearchChats && <>
                <label className="block">
                  <span className="mb-2 block text-[10px] font-bold uppercase tracking-widest text-slate-500">Línea de chat</span>
                  <select
                    value={filterLine}
                    onChange={event => setFilterLine(event.target.value)}
                    className="min-h-10 w-full rounded-lg border border-slate-200 bg-white px-2.5 text-xs text-slate-700 focus:ring-1 focus:ring-emerald-500"
                  >
                    <option value="">Todas</option>
                    {devices.map(d => <option key={d.id} value={d.id}>{d.name} · {d.phone || d.id.slice(0, 8)}</option>)}
                  </select>
                </label>
                {/* Device filter */}
                <div>
                  <div className="flex items-center gap-2 mb-2">
                    <div className="w-1 h-3.5 bg-slate-300 rounded-full" />
                    <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Dispositivo de origen</p>
                  </div>
                  <select
                    aria-label="Dispositivo de origen"
                    value={filterDevice}
                    onChange={(e) => setFilterDevice(e.target.value)}
                    className="w-full px-2.5 py-1.5 bg-white border border-slate-200 rounded-lg text-xs text-slate-700 focus:ring-1 focus:ring-emerald-500"
                  >
                    <option value="">Todos</option>
                    {devices.map(d => (
                      <option key={d.id} value={d.id}>{d.name} {d.phone ? `(${d.phone})` : ''}</option>
                    ))}
                  </select>
                </div>

                </>}
                {/* Date Filter */}
                <div>
                  <div className="flex items-center gap-2 mb-2">
                    <div className="w-1 h-3.5 bg-blue-400 rounded-full" />
                    <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Fecha</p>
                  </div>
                  <div className="flex rounded-lg border border-slate-200 bg-slate-50/50 overflow-hidden mb-2">
                    <button
                      onClick={() => setFilterDateField('created_at')}
                      className={`flex-1 px-2 py-1.5 text-[10px] font-semibold transition-all ${filterDateField === 'created_at' ? 'bg-blue-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white'}`}
                    >
                      Creación
                    </button>
                    <button
                      onClick={() => setFilterDateField('updated_at')}
                      className={`flex-1 px-2 py-1.5 text-[10px] font-semibold transition-all ${filterDateField === 'updated_at' ? 'bg-blue-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white'}`}
                    >
                      Modificación
                    </button>
                  </div>
                  <div className="grid grid-cols-2 gap-1">
                    {DATE_PRESETS.map(p => (
                      <button
                        key={p.key}
                        onClick={() => {
                          if (filterDatePreset === p.key) { setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo('') }
                          else { setFilterDatePreset(p.key); if (p.key !== 'custom') { setFilterDateFrom(''); setFilterDateTo('') } }
                        }}
                        className={`px-2 py-1.5 rounded-lg text-[10px] font-medium transition-all border ${
                          filterDatePreset === p.key
                            ? 'bg-blue-500 text-white border-blue-500 shadow-sm'
                            : 'border-slate-200 text-slate-600 hover:bg-white hover:shadow-sm'
                        }`}
                      >
                        {p.label}
                      </button>
                    ))}
                  </div>
                  {filterDatePreset === 'custom' && (
                    <div className="mt-2 space-y-1.5">
                      <div>
                        <label className="text-[9px] font-semibold text-slate-400 uppercase">Desde</label>
                        <OperationalDatePicker mode="date" label="Desde" value={filterDateFrom} onChange={setFilterDateFrom} onDraftStateChange={filterDates.track('from')} showQuickValues={false} compact />
                      </div>
                      <div>
                        <label className="text-[9px] font-semibold text-slate-400 uppercase">Hasta</label>
                        <OperationalDatePicker mode="date" label="Hasta" value={filterDateTo} onChange={setFilterDateTo} onDraftStateChange={filterDates.track('to')} showQuickValues={false} compact />
                      </div>
                    </div>
                  )}
                  {filterDatePreset && filterDatePreset !== 'custom' && (
                    <div className="mt-2 flex items-center gap-1">
                      <Clock className="w-3 h-3 text-blue-500" />
                      <span className="text-[10px] font-medium text-blue-600">{DATE_PRESETS.find(p => p.key === filterDatePreset)?.label}</span>
                      <button onClick={() => { setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo('') }} className="ml-auto p-0.5 hover:bg-slate-100 rounded">
                        <X className="w-2.5 h-2.5 text-slate-400" />
                      </button>
                    </div>
                  )}
                </div>
                </div>

                {/* ══ Center Column — Custom Fields ══ */}
                {cfDefs.length > 0 && (
                <div className={`${isCompactWorkspace ? 'w-full border-b p-4' : 'w-[220px] overflow-y-auto border-r p-3'} shrink-0 space-y-3 border-slate-100`}>
                  <div className="flex items-center justify-between">
                    <div className="flex items-center gap-2">
                      <div className="w-1 h-3.5 bg-violet-400 rounded-full" />
                      <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Campos</p>
                    </div>
                    <button
                      aria-label="Añadir filtro de campo personalizado"
                      onClick={() => setCfFilters(prev => [...prev, newContactFieldFilter(cfDefs[0])])}
                      className="p-1 hover:bg-violet-50 rounded-lg transition-colors"
                    >
                      <Plus className="w-3.5 h-3.5 text-violet-500" />
                    </button>
                  </div>
                  {cfFilters.length === 0 && (
                    <p className="text-[10px] text-slate-400 text-center py-2">Sin filtros de campos</p>
                  )}
                  {cfFilters.map((cf, idx) => {
                    const def = cfDefs.find(d => d.id === cf.field_id)
                    const fieldType = def?.field_type || 'text'
                    const ops: { value: string; label: string }[] = (() => {
                      switch (fieldType) {
                        case 'number': case 'currency':
                          return [{ value: 'eq', label: '=' }, { value: 'neq', label: '≠' }, { value: 'gt', label: '>' }, { value: 'lt', label: '<' }, { value: 'gte', label: '≥' }, { value: 'lte', label: '≤' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                        case 'date':
                          return [{ value: 'eq', label: '=' }, { value: 'gt', label: 'Después' }, { value: 'lt', label: 'Antes' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                        case 'checkbox':
                          return [{ value: 'eq', label: '=' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                        case 'select':
                          return [{ value: 'eq', label: '=' }, { value: 'neq', label: '≠' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                        case 'multi_select':
                          return [{ value: 'contains_any', label: 'Contiene' }, { value: 'contains_all', label: 'Contiene todos' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                        default:
                          return [{ value: 'eq', label: '=' }, { value: 'neq', label: '≠' }, { value: 'contains', label: 'Contiene' }, { value: 'starts_with', label: 'Empieza' }, { value: 'is_empty', label: 'Vacío' }, { value: 'is_not_empty', label: 'No vacío' }]
                      }
                    })()
                    const needsValue = cf.operator !== 'is_empty' && cf.operator !== 'is_not_empty'
                    return (
                      <div key={customFieldFilterRowKey(cf)} className="space-y-1 p-2 bg-slate-50 rounded-lg border border-slate-100">
                        <div className="flex items-center gap-1">
                          <select
                            aria-label={`Campo personalizado ${idx + 1}`}
                            value={cf.field_id}
                            onChange={(e) => {
                              const next = [...cfFilters]
                              const field = cfDefs.find(item => item.id === e.target.value)
                              if (!field) return
                              next[idx] = { ...next[idx], ...newContactFieldFilter(field) }
                              setCfFilters(next)
                            }}
                            className="flex-1 min-w-0 px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 focus:ring-1 focus:ring-violet-400"
                          >
                            {cfDefs.map(d => <option key={d.id} value={d.id}>{d.name}</option>)}
                          </select>
                          <button aria-label={`Quitar filtro de ${def?.name || 'campo'}`} onClick={() => setCfFilters(prev => prev.filter((_, i) => i !== idx))} className="p-0.5 hover:bg-red-50 rounded">
                            <X className="w-3 h-3 text-red-400" />
                          </button>
                        </div>
                        <select
                          aria-label={`Condición de ${def?.name || 'campo'}`}
                          value={cf.operator}
                          onChange={(e) => {
                            const next = [...cfFilters]
                            if (!def) return
                            next[idx] = { ...next[idx], ...newContactFieldFilter(def, e.target.value as CustomFieldFilter['operator']) }
                            setCfFilters(next)
                          }}
                          className="w-full px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 focus:ring-1 focus:ring-violet-400"
                        >
                          {ops.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                        </select>
                        {needsValue && fieldType === 'checkbox' && (
                          <select
                            aria-label={`Valor de ${def?.name || 'campo'}`}
                            value={String(cf.value)}
                            onChange={(e) => {
                              const next = [...cfFilters]
                              next[idx] = { ...next[idx], value: e.target.value === 'true' }
                              setCfFilters(next)
                            }}
                            className="w-full px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 focus:ring-1 focus:ring-violet-400"
                          >
                            <option value="true">Sí</option>
                            <option value="false">No</option>
                          </select>
                        )}
                        {needsValue && fieldType === 'multi_select' && def && (
                          <fieldset className="space-y-1">
                            <legend className="sr-only">{def.name}</legend>
                            {def.config.options?.map(option => {
                              const values = Array.isArray(cf.value) ? cf.value.map(String) : []
                              return <label key={option.value} className="flex min-h-8 cursor-pointer items-center gap-2 break-words text-xs text-slate-700 [@media(pointer:coarse)]:min-h-11">
                                <input type="checkbox" checked={values.includes(option.value)} onChange={e => {
                                  const value = e.target.checked ? [...values, option.value] : values.filter(item => item !== option.value)
                                  setCfFilters(prev => prev.map((item, i) => i === idx ? { ...item, value } : item))
                                }} className="rounded border-slate-300 text-emerald-700" />
                                {option.label}
                              </label>
                            })}
                          </fieldset>
                        )}
                        {needsValue && fieldType === 'select' && def?.config?.options && (
                          <select
                            aria-label={`Valor de ${def?.name || 'campo'}`}
                            value={String(cf.value)}
                            onChange={(e) => {
                              const next = [...cfFilters]
                              next[idx] = { ...next[idx], value: e.target.value }
                              setCfFilters(next)
                            }}
                            className="w-full px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 focus:ring-1 focus:ring-violet-400"
                          >
                            <option value="">Seleccionar...</option>
                            {def.config.options.map(o => <option key={o.value} value={o.value}>{o.label}</option>)}
                          </select>
                        )}
                        {needsValue && fieldType === 'date' && (
                          <OperationalDatePicker
                            mode="date" label={def?.name || 'Fecha del campo personalizado'} compact showQuickValues={false}
                            key={cf.field_id} onDraftStateChange={filterDates.track(customFieldFilterDateKey(cf))}
                            value={String(cf.value || '')}
                            onChange={(value) => {
                              const next = [...cfFilters]
                              next[idx] = { ...next[idx], value }
                              setCfFilters(next)
                            }}
                            className="w-full px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 focus:ring-1 focus:ring-violet-400"
                          />
                        )}
                        {needsValue && !['checkbox', 'select', 'multi_select', 'date'].includes(fieldType) && (
                          <input
                            type={fieldType === 'number' || fieldType === 'currency' ? 'number' : 'text'}
                            aria-label={`Valor de ${def?.name || 'campo'}`}
                            value={String(cf.value ?? '')}
                            onChange={(e) => {
                              const next = [...cfFilters]
                              next[idx] = { ...next[idx], value: fieldType === 'number' || fieldType === 'currency' ? (e.target.value ? Number(e.target.value) : '') : e.target.value }
                              setCfFilters(next)
                            }}
                            placeholder="Valor..."
                            className="w-full px-1.5 py-1 bg-white border border-slate-200 rounded text-[10px] text-slate-700 placeholder:text-slate-400 focus:ring-1 focus:ring-violet-400"
                          />
                        )}
                      </div>
                    )
                  })}
                </div>
                )}

                {/* ══ Right Column — Tags ══ */}
                <div className={`min-w-0 flex-1 space-y-4 ${isCompactWorkspace ? 'p-4' : 'overflow-y-auto p-3'}`}>

                {/* Simple / Advanced tabs */}
                {allTags.length > 0 && (
                  <>
                    <div className="flex rounded-xl border border-slate-200 bg-slate-50/50 overflow-hidden">
                      <button type="button" onClick={() => setLeadFormulaType('simple')}
                        className={`flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-[11px] font-semibold transition-all ${
                          leadFormulaType === 'simple' ? 'bg-emerald-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white hover:text-slate-700'
                        }`}>
                        <FileText className="w-3.5 h-3.5" />
                        Simple
                      </button>
                      <button type="button" onClick={() => setLeadFormulaType('advanced')}
                        className={`flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-[11px] font-semibold transition-all ${
                          leadFormulaType === 'advanced' ? 'bg-violet-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white hover:text-slate-700'
                        }`}>
                        <Code className="w-3.5 h-3.5" />
                        Avanzado
                      </button>
                    </div>

                    {/* SIMPLE MODE */}
                    {leadFormulaType === 'simple' && (
                      <>
                        <div className="flex items-center gap-2">
                          <div className="inline-flex rounded-lg border border-slate-200 overflow-hidden">
                            <button onClick={() => setTagFilterMode('OR')}
                              className={`px-3 py-1 text-[10px] font-bold tracking-wide transition-all ${tagFilterMode === 'OR' ? 'bg-emerald-500 text-white' : 'bg-white text-slate-400 hover:bg-slate-50'}`}>
                              OR
                            </button>
                            <button onClick={() => setTagFilterMode('AND')}
                              className={`px-3 py-1 text-[10px] font-bold tracking-wide transition-all ${tagFilterMode === 'AND' ? 'bg-blue-500 text-white' : 'bg-white text-slate-400 hover:bg-slate-50'}`}>
                              AND
                            </button>
                          </div>
                          <p className="text-[10px] text-slate-400 leading-tight">
                            {tagFilterMode === 'AND' ? 'Todas' : 'Al menos una'}
                          </p>
                        </div>
                        <div className="relative">
                          {tagSearchPending
                            ? <Loader2 className="absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-emerald-500" aria-hidden="true" />
                            : <Search className="absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" aria-hidden="true" />}
                          <input
                            type="text"
                            value={tagSearchTerm}
                            onChange={(e) => setTagSearchTerm(e.target.value)}
                            placeholder="Buscar etiquetas..."
                            aria-busy={tagSearchPending}
                            className="w-full rounded-xl border border-slate-200 bg-white py-2 pl-9 pr-9 text-xs text-slate-800 placeholder:text-slate-400 transition-all focus:border-emerald-400 focus:ring-2 focus:ring-emerald-500/30"
                          />
                          {tagSearchTerm && (
                            <button
                              type="button"
                              onClick={() => { setTagSearchTerm(''); setDebouncedTagSearchTerm('') }}
                              className="absolute right-1 top-1/2 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                              aria-label="Limpiar búsqueda de etiquetas"
                            >
                              <X className="h-3.5 w-3.5" aria-hidden="true" />
                            </button>
                          )}
                          {tagSearchPending && <span className="sr-only" role="status">Actualizando etiquetas…</span>}
                        </div>
                        <div className="space-y-0.5 max-h-48 overflow-y-auto">
                          {filteredTags.map(tag => {
                            const isIncluded = filterTagNames.has(tag.name)
                            const isExcluded = excludeFilterTagNames.has(tag.name)
                            return (
                              <div
                                key={tag.id}
                                onClick={() => {
                                  if (!isIncluded && !isExcluded) {
                                    const next = new Set(filterTagNames); next.add(tag.name); setFilterTagNames(next)
                                  } else if (isIncluded) {
                                    const incl = new Set(filterTagNames); incl.delete(tag.name); setFilterTagNames(incl)
                                    const excl = new Set(excludeFilterTagNames); excl.add(tag.name); setExcludeFilterTagNames(excl)
                                  } else {
                                    const next = new Set(excludeFilterTagNames); next.delete(tag.name); setExcludeFilterTagNames(next)
                                  }
                                }}
                                className={`flex items-center gap-2.5 px-2.5 py-1.5 rounded-xl cursor-pointer select-none transition-all ${
                                  isIncluded ? 'bg-emerald-50 ring-1 ring-emerald-200' : isExcluded ? 'bg-red-50 ring-1 ring-red-200' : 'hover:bg-white hover:shadow-sm'
                                }`}
                              >
                                {isIncluded ? (
                                  <div className="w-4 h-4 rounded-full shrink-0 bg-emerald-500 flex items-center justify-center"><CheckSquare className="w-2.5 h-2.5 text-white" /></div>
                                ) : isExcluded ? (
                                  <div className="w-4 h-4 rounded-full shrink-0 bg-red-500 flex items-center justify-center"><X className="w-2.5 h-2.5 text-white" /></div>
                                ) : (
                                  <div className="w-3 h-3 rounded-full shrink-0 ring-2 ring-white shadow-sm" style={{ backgroundColor: tag.color }} />
                                )}
                                <span className={`flex-1 text-[11px] transition-colors ${
                                  isIncluded ? 'text-emerald-700 font-semibold' : isExcluded ? 'text-red-400 line-through' : 'text-slate-700'
                                }`}>{tag.name}</span>
                              </div>
                            )
                          })}
                          {filteredTags.length === 0 && debouncedTagSearchTerm.trim() && !tagSearchPending && (
                            <div className="text-center py-4">
                              <Search className="w-4 h-4 text-slate-300 mx-auto mb-1" />
                              <p className="text-[10px] text-slate-400">Sin resultados para &quot;{debouncedTagSearchTerm}&quot;</p>
                            </div>
                          )}
                        </div>
                      </>
                    )}

                    {/* ADVANCED MODE */}
                    {leadFormulaType === 'advanced' && (
                      <div className="space-y-3">
                        <div className="p-2.5 bg-slate-50 rounded-xl border border-slate-100">
                          <div className="text-[9px] font-bold text-slate-400 uppercase tracking-widest mb-1.5">Sintaxis</div>
                          <div className="grid grid-cols-2 gap-1 text-[10px] text-slate-600">
                            <div><code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">&quot;etiqueta&quot;</code> exacta</div>
                            <div><code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">&quot;mar%&quot;</code> comodín</div>
                            <div><code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">and</code> <code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">or</code> <code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">not</code></div>
                            <div><code className="text-violet-600 bg-violet-50 px-1 py-0.5 rounded">in ( )</code> agrupar lista</div>
                          </div>
                        </div>
                        <FormulaEditor
                          value={leadFormulaText}
                          onChange={setLeadFormulaText}
                          tags={allTags}
                          compact
                          rows={5}
                          onValidChange={setLeadFormulaIsValid}
                        />
                      </div>
                    )}
                  </>
                )}

                {allTags.length === 0 && (
                  <div className="flex items-center justify-center py-6">
                    <div className="text-center">
                      <Tag className="w-5 h-5 text-slate-300 mx-auto mb-1.5" />
                      <p className="text-[10px] text-slate-400">No hay etiquetas</p>
                    </div>
                  </div>
                )}

                {/* Active tag selections */}
                {(filterTagNames.size > 0 || excludeFilterTagNames.size > 0) && (
                  <div className="border-t border-slate-100 pt-3">
                    <div className="flex items-center gap-2 mb-2">
                      <div className="w-1 h-3.5 bg-emerald-400 rounded-full" />
                      <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Selección</p>
                    </div>
                    <div className="space-y-2">
                      {filterTagNames.size > 0 && (
                        <div>
                          <div className="flex items-center gap-1 mb-1">
                            <CheckCircle2 className="w-3 h-3 text-emerald-500" />
                            <span className="text-[10px] font-semibold text-emerald-600 uppercase tracking-wide">Incluir</span>
                          </div>
                          <div className="flex flex-wrap gap-1">
                            {Array.from(filterTagNames).map(name => {
                              const tag = allTags.find(t => t.name === name)
                              return (
                                <span key={name} className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-medium text-white shadow-sm" style={{ backgroundColor: tag?.color || '#6b7280' }}>
                                  {name}
                                  <button onClick={() => { const next = new Set(filterTagNames); next.delete(name); setFilterTagNames(next) }} className="hover:opacity-75"><X className="w-2.5 h-2.5" /></button>
                                </span>
                              )
                            })}
                          </div>
                        </div>
                      )}
                      {excludeFilterTagNames.size > 0 && (
                        <div>
                          <div className="flex items-center gap-1 mb-1">
                            <XCircle className="w-3 h-3 text-red-400" />
                            <span className="text-[10px] font-semibold text-red-500 uppercase tracking-wide">Excluir</span>
                          </div>
                          <div className="flex flex-wrap gap-1">
                            {Array.from(excludeFilterTagNames).map(name => {
                              const tag = allTags.find(t => t.name === name)
                              return (
                                <span key={name} className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[10px] font-medium text-white/90 line-through shadow-sm" style={{ backgroundColor: tag?.color || '#6b7280' }}>
                                  {name}
                                  <button onClick={() => { const next = new Set(excludeFilterTagNames); next.delete(name); setExcludeFilterTagNames(next) }} className="hover:opacity-75 no-underline"><X className="w-2.5 h-2.5" /></button>
                                </span>
                              )
                            })}
                          </div>
                        </div>
                      )}
                    </div>
                  </div>
                )}
                </div>
              </div>

              {isCompactWorkspace && (
                <div className="shrink-0 border-t border-slate-100 bg-white px-4 py-3">
                  <p className="mb-2 text-[10px] font-bold uppercase tracking-widest text-slate-500">Ordenar contactos</p>
                  <div className="flex gap-2">
                    <label htmlFor="contacts-mobile-sort" className="sr-only">Criterio de orden</label>
                    <select
                      id="contacts-mobile-sort"
                      value={draftSortBy}
                      onChange={(event) => {
                        const value = event.target.value
                        setDraftSortBy(value)
                        setDraftSortOrder(value === 'name' ? 'asc' : 'desc')
                      }}
                      className="h-11 min-w-0 flex-1 rounded-xl border border-slate-200 bg-white px-3 text-sm text-slate-700 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500"
                    >
                      <option value="">Orden original</option>
                      <option value="name">Nombre</option>
                      {leadsEnabled && <option value="lead_count">Oportunidades</option>}
                      <option value="created_at">Creación</option>
                    </select>
                    <button type="button" onClick={() => setDraftSortOrder(order => order === 'asc' ? 'desc' : 'asc')} disabled={!draftSortBy} className="inline-flex h-11 min-w-11 items-center justify-center rounded-xl border border-slate-200 bg-white px-3 text-sm font-semibold text-slate-600 disabled:opacity-40" aria-label={draftSortOrder === 'asc' ? 'Orden ascendente; cambiar a descendente' : 'Orden descendente; cambiar a ascendente'}>
                      <ChevronUp className={`mr-1 h-4 w-4 transition-transform ${draftSortOrder === 'desc' ? 'rotate-180' : ''}`} />
                      {draftSortOrder === 'asc' ? 'Asc.' : 'Desc.'}
                    </button>
                  </div>
                </div>
              )}

              {/* Dropdown footer */}
              <div className="px-4 py-3 border-t border-slate-100 shrink-0">
                {incompleteField && <p className="mb-2 text-xs text-slate-600">Completa el valor de cada campo o elige una condición de vacío.</p>}
                <button
                  onClick={applyContactFilters}
                  disabled={incompleteField || leadFormulaType === 'advanced' && !leadFormulaIsValid}
                  className="w-full px-4 py-2.5 bg-emerald-600 text-white rounded-xl hover:bg-emerald-700 active:bg-emerald-800 disabled:opacity-50 disabled:cursor-not-allowed transition-all text-sm font-semibold shadow-sm shadow-emerald-200 hover:shadow-md hover:shadow-emerald-200"
                >
                  Aplicar
                </button>
              </div>
            </div>
          )}
        </div>

        <div className="order-2 flex flex-shrink-0 items-center gap-1 sm:order-none sm:gap-2">
          {selectionMode ? (
            /* Selection mode bar */
            <>
              <span className="min-w-0 px-1 py-1 text-xs text-slate-600 font-medium sm:px-2 sm:text-sm">
                {reviewIds.size} seleccionado{reviewIds.size !== 1 ? 's' : ''}
                {outsideSelection > 0 && <span className="block text-[11px] text-slate-500">{outsideSelection} fuera de la lista</span>}
              </span>
              <button
                disabled={Boolean(review) || compareOnly.size > 0 || loading || searchPending || Boolean(searchError || contactsError)}
                onClick={() => select({ type: 'all', ids: contacts.map(c => c.id) })}
                className="min-h-11 px-2 text-xs border border-slate-300 rounded-xl hover:bg-slate-50 transition-colors sm:min-h-0 sm:px-3 sm:py-2 sm:text-sm sm:rounded-lg"
              >
                Todos
              </button>
              {showReviewAction && reviewIds.size >= 2 && <button type="button" disabled={!canReview} onClick={() => openReview('manual')} className="inline-flex items-center gap-1.5 rounded-lg bg-emerald-600 px-3 py-2 text-sm font-semibold text-white hover:bg-emerald-700 disabled:opacity-45">
                <Merge className="h-4 w-4" />Unificar contactos
              </button>}
              {!compactSelection && <button
                onClick={handleDeleteSelected}
                disabled={Boolean(review) || compareOnly.size > 0 || selectedIds.size === 0 || deletingContacts}
                className="rounded-lg bg-red-600 px-3 py-2 text-sm text-white transition-colors hover:bg-red-700 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {deletingContacts ? 'Eliminando…' : `Eliminar (${selectedIds.size})`}
              </button>}
              {googleConnected && !compactSelection && (
                <>
                  <button
                    onClick={handleGoogleBatchSync}
                    disabled={Boolean(review) || compareOnly.size > 0 || selectedIds.size === 0 || selectedIds.size > 30 || googleSyncing}
                    className="inline-flex items-center gap-1.5 rounded-lg bg-blue-600 px-3 py-2 text-sm text-white transition-colors hover:bg-blue-700 disabled:cursor-not-allowed disabled:opacity-50"
                    title="Sincronizar con Google Contacts"
                  >
                    {googleSyncing ? <RefreshCw className="w-3.5 h-3.5 animate-spin" /> : <Upload className="w-3.5 h-3.5" />}
                    Google Sync
                  </button>
                  <button
                    onClick={handleGoogleBatchDesync}
                    disabled={Boolean(review) || compareOnly.size > 0 || selectedIds.size === 0 || selectedIds.size > 30 || googleSyncing}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-slate-300 px-3 py-2 text-sm text-slate-600 transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50"
                    title="Quitar de Google Contacts"
                  >
                    <XCircle className="w-3.5 h-3.5" />
                    Desync
                  </button>
                </>
              )}
              {!compactSelection && <button
                disabled={Boolean(review)} onClick={() => { setSelectionMode(false); select({ type: 'clear' }) }}
                className="flex h-9 w-9 items-center justify-center rounded-lg border border-slate-300 text-slate-500 transition-colors hover:bg-slate-50 hover:text-slate-700"
                title="Cancelar selección"
              >
                <X className="w-4 h-4" />
              </button>}
              {compactSelection && <button
                type="button"
                disabled={Boolean(review)} onClick={() => setShowMobileBulkMenu(true)}
                className="inline-flex h-11 w-11 items-center justify-center rounded-xl border border-slate-300 text-slate-600 transition hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                aria-label="Acciones para contactos seleccionados"
              >
                <MoreHorizontal className="h-5 w-5" />
              </button>}
            </>
          ) : (
            /* Normal mode */
            <>
              {/* ··· More dropdown */}
              <div ref={moreMenuRef} className="relative">
                <button
                  onClick={() => setShowMoreMenu(v => !v)}
                  className={`inline-flex min-h-11 items-center gap-1.5 rounded-xl border px-3 text-sm transition-colors sm:min-h-0 sm:rounded-lg sm:py-2 ${
                    showMoreMenu
                      ? 'border-slate-400 bg-slate-100 text-slate-700'
                      : 'border-slate-300 hover:bg-slate-50 text-slate-600'
                  }`}
                  title="Más acciones"
                >
                  <MoreHorizontal className="w-4 h-4" />
                  <span className="hidden sm:inline">Más</span>
                  <ChevronDown className={`w-3.5 h-3.5 transition-transform ${showMoreMenu ? 'rotate-180' : ''}`} />
                </button>

                {showMoreMenu && !isCompactWorkspace && (
                  <div className="absolute right-0 top-full z-30 mt-1.5 w-56 overflow-hidden rounded-xl border border-slate-200 bg-white py-1 shadow-xl">
                    <button
                      onClick={() => { openContactCreation(); setShowMoreMenu(false) }}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-emerald-700 font-medium hover:bg-emerald-50 transition-colors"
                    >
                      <UserPlus className="w-4 h-4 text-emerald-500" />
                      Nuevo contacto
                    </button>
                    <button
                      onClick={() => { openContactBroadcast(); setShowMoreMenu(false) }}
                      disabled={campaignBlocked}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
                    >
                      <Radio className="w-4 h-4 text-slate-400" />
                      Masivo
                    </button>
                    {campaignHint && <p className="px-4 pb-2 text-xs text-slate-600">{campaignHint}</p>}
                    <div className="my-1 border-t border-slate-100" />
                    <button
                      onClick={() => { openContactPasteImport(); setShowMoreMenu(false) }}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
                    >
                      <ClipboardPaste className="w-4 h-4 text-slate-400" />
                      Pegar desde Excel
                    </button>
                    <button
                      onClick={() => { openContactFileImport(); setShowMoreMenu(false) }}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
                    >
                      <Upload className="w-4 h-4 text-slate-400" />
                      Importar Excel
                    </button>
                    <div className="my-1 border-t border-slate-100" />
                    <button
                      onClick={() => { handleFindDuplicates(); setShowMoreMenu(false) }}
                      disabled={Boolean(review)}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:opacity-50"
                    >
                      <Merge className="w-4 h-4 text-slate-400" />
                      Buscar duplicados
                    </button>
                    <button
                      onClick={() => { setSelectionMode(true); setShowMoreMenu(false) }}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
                    >
                      <CheckSquare className="w-4 h-4 text-slate-400" />
                      Seleccionar contactos
                    </button>
                    <div className="my-1 border-t border-slate-100" />
                    <button
                      disabled={exportBlocked}
                      onClick={() => { openExport(); setShowMoreMenu(false) }}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
                    >
                      <Download className="w-4 h-4 text-slate-400" />
                      Exportar contactos
                    </button>
                    <button
                      onClick={() => { setShowBulkDocModal(true); setShowMoreMenu(false) }}
                      disabled={contacts.length === 0}
                      className="w-full flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:opacity-40 disabled:cursor-not-allowed"
                    >
                      <FileText className="w-4 h-4 text-slate-400" />
                      Generar Documentos
                    </button>
                  </div>
                )}
              </div>
            </>
          )}
        </div>
      </div>

      {linkError && <div className="mb-2 flex shrink-0 items-center gap-2 rounded-xl bg-amber-50 px-3 text-sm text-amber-900" role="alert">
        <p className="flex-1">{linkError}</p>
        {linkError !== INVALID_CONTACT_LINK && <button type="button" onClick={() => setLinkRetry(current => current + 1)} className="min-h-11 shrink-0 font-semibold underline">Reintentar</button>}
        <button type="button" aria-label="Cerrar aviso de enlace" onClick={() => setLinkError('')} className="grid h-11 w-11 place-items-center rounded-xl hover:bg-amber-100"><X className="h-4 w-4" /></button>
      </div>}
      <ContactSearchFilters
        filters={effectiveFilters}
        lineName={canSearchChats ? devices.find(device => device.id === effectiveFilters.chatLineId)?.name : undefined}
        onRemove={removeSearchFilter}
        onLiteral={search.absence && !searchPending ? () => updateSearchTerm('nombre:' + debouncedSearch.trim(), true) : undefined}
      />
      {searchError && <p id="contact-search-error" role="alert" className="mb-2 shrink-0 rounded-xl bg-amber-50 px-3 py-2 text-sm text-amber-900">{searchError}</p>}
      {hasIdCollision && <p role="status" className="mb-2 shrink-0 rounded-xl bg-slate-50 px-3 py-2 text-xs text-slate-700">Varias fichas comparten ese inicio de ID. Escribe más caracteres para distinguirlas.</p>}
      {compareOnly.size > 0 && <div className="mb-2 flex shrink-0 flex-wrap items-center gap-x-3 rounded-xl bg-emerald-50 px-3 text-xs text-emerald-900">
        <p className="min-w-0 flex-1 basis-40 py-2">{compareOnly.size} relacionada{compareOnly.size === 1 ? '' : 's'} solo para comparar. {reviewIds.size < 2 ? 'Selecciona otra ficha.' : 'Las acciones masivas están desactivadas.'}</p>
        {!showReviewAction && canReview && <button type="button" onClick={() => openReview('manual')} className="min-h-11 font-semibold underline">Comparar</button>}
        <button type="button" disabled={Boolean(review)} onClick={() => select({ type: 'clearRelated' })} className="min-h-11 font-semibold underline">Quitar relacionadas</button>
      </div>}
      {!selectionMode && !review && <ReviewNotice onReview={handleFindDuplicates} />}
      {selectionMode && bulkSelection && <div className="mb-2 flex shrink-0 items-center justify-between gap-2 rounded-xl bg-amber-50 px-3 text-xs text-amber-900">
        <p>Para unificar, limpia la selección y marca cada contacto por separado.</p>
        <button type="button" onClick={() => select({ type: 'clear' })} className="min-h-11 shrink-0 font-semibold underline">Limpiar</button>
      </div>}
      {contactsError && (
        <div className="mb-2 flex shrink-0 flex-col gap-3 rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800 sm:flex-row sm:items-center sm:justify-between" role="alert">
          <span>{contactsError}{contacts.length > 0 && ' Conservamos los contactos que ya estaban cargados.'}</span>
          <button type="button" onClick={() => void fetchContacts(true, contacts.length > 0)} className="min-h-11 shrink-0 rounded-lg border border-red-300 bg-white px-4 font-semibold text-red-700 hover:bg-red-100">Reintentar</button>
        </div>
      )}
      {(contactDeleteError || deletingContacts) && <div role={contactDeleteError ? 'alert' : 'status'} className={`mb-2 flex shrink-0 items-center gap-3 rounded-xl border px-4 py-3 text-sm ${contactDeleteError ? 'border-red-200 bg-red-50 text-red-800' : 'border-slate-200 bg-slate-50 text-slate-600'}`}>
        {deletingContacts && <Loader2 className="h-4 w-4 shrink-0 animate-spin" />}
        <span className="min-w-0 flex-1">{contactDeleteError || 'Eliminando contactos…'}</span>
        {contactDeleteError && contactDeleteRetryIds.length > 0 && <button type="button" disabled={deletingContacts} onClick={() => void deleteContacts(contactDeleteRetryIds)} className="min-h-11 rounded-lg border border-red-300 bg-white px-3 font-semibold">Reintentar eliminación</button>}
      </div>}

      {/* Main content */}
      <div className="flex flex-col flex-1 min-h-0">
          {/* Counter bar */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/50 px-3 py-2 shrink-0 sm:px-4">
            <p className="text-[11px] text-slate-500 sm:text-xs">
              {loading ? 'Buscando contactos…' : <>Mostrando {contacts.length} de {total.toLocaleString()} contactos</>}
              {related.length > 0 && <span className="font-medium text-emerald-800"> · {relatedPage.related_total} relacionada{relatedPage.related_total === 1 ? '' : 's'}</span>}
            </p>
            {loadingMore && (
              <div className="hidden items-center gap-1.5 text-xs text-emerald-600 sm:flex">
                <div className="animate-spin rounded-full h-3 w-3 border-b-2 border-emerald-600" />
                Cargando más...
              </div>
            )}
          </div>

          {/* Scrollable table with sticky header */}
          <div
            ref={scrollContainerRef}
            onScroll={handleContactsScroll}
            className={`min-h-0 flex-1 overflow-y-auto ${isCompactWorkspace ? 'overflow-x-hidden' : 'overflow-x-auto'}`}
          >
            {isCompactWorkspace && <div className="divide-y divide-slate-100">
              {contacts.length === 0 && !loading && !contactsError && !searchError && !searchPending ? (
                <div className="px-5 py-14 text-center text-slate-500">
                  <Users className="mx-auto mb-3 h-11 w-11 text-slate-300" />
                  {noResults}
                </div>
              ) : contacts.map((contact, contactIndex) => {
                const tags = contact.structured_tags || []
                return (
                  <article
                    key={`mobile-${contact.id}`}
                    data-contact-id={contact.id}
                    data-contact-index={contactIndex}
                    className={`group relative px-3 py-3 transition ${reviewIds.has(contact.id) ? 'bg-emerald-50' : selectedContact?.id === contact.id ? 'bg-emerald-50/70' : 'bg-white active:bg-slate-50'}`}
                    onClick={() => selectionMode ? toggleSelection(contact.id) : openDetail(contact)}
                  >
                    <div className="flex min-w-0 items-start gap-3">
                      {selectionMode && (
                        <button
                          type="button"
                          onClick={(event) => { event.stopPropagation(); toggleSelection(contact.id) }}
                          className="-ml-1 inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-400 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                          disabled={Boolean(review)}
                          aria-pressed={reviewIds.has(contact.id)}
                          aria-label={reviewIds.has(contact.id) ? `Quitar selección de ${getDisplayName(contact)}` : `Seleccionar ${getDisplayName(contact)}`}
                        >
                          {reviewIds.has(contact.id) ? <CheckSquare className="h-5 w-5 text-emerald-600" /> : <Square className="h-5 w-5" />}
                        </button>
                      )}
                      {contact.avatar_url ? (
                        <img src={contact.avatar_url} alt="" className="h-11 w-11 shrink-0 rounded-full object-cover" />
                      ) : (
                        <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-emerald-50">
                          <span className="text-sm font-semibold text-emerald-700">{getInitials(contact)}</span>
                        </div>
                      )}
                      <div className="min-w-0 flex-1 pt-0.5">
                        <div className="flex min-w-0 items-center gap-1.5 pr-10">
                          <h2 className="min-w-0 text-sm font-semibold text-slate-900"><button type="button" className="block max-w-full truncate text-left hover:underline">{getDisplayName(contact)}</button></h2>
                          {contact.google_sync && <Cloud className="h-3.5 w-3.5 shrink-0 text-blue-500" aria-label="Sincronizado con Google Contacts" />}
                        </div>
                        <p className="mt-0.5 truncate text-xs text-slate-500">
                          {contactCoordinates(contact)}
                        </p>
                        <ContactMatch reasons={contact.match_reasons} />
                        <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-1">
                          <ContactReference id={contact.id} prefixLength={prefixLengths.get(contact.id)} compact />
                          <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-600">
                            {kommoEnabled ? (contact.source || 'whatsapp') : 'whatsapp'}
                          </span>
                          {leadsEnabled && (contact.lead_count ?? 0) > 0 && (
                            <button
                              type="button"
                              onClick={(event) => { event.stopPropagation(); fetchContactLeads(contact) }}
                              className="rounded-full bg-emerald-50 px-2 py-0.5 text-[10px] font-semibold text-emerald-700"
                            >
                              {contact.lead_count} oportunidad{contact.lead_count === 1 ? '' : 'es'}
                            </button>
                          )}
                          {tags.slice(0, 2).map(tag => (
                            <span key={tag.id} className="max-w-[110px] truncate rounded-full px-2 py-0.5 text-[10px] font-medium text-white" style={{ backgroundColor: tag.color || '#6b7280' }}>{tag.name}</span>
                          ))}
                          {tags.length > 2 && <span className="text-[10px] text-slate-400">+{tags.length - 2}</span>}
                        </div>
                      </div>
                      {!selectionMode && (
                        <button
                          type="button"
                          onClick={(event) => { event.stopPropagation(); setActionsMenuAnchor(event.currentTarget); setActionsMenuId(actionsMenuId === contact.id ? null : contact.id) }}
                          className="absolute right-2 top-2 inline-flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                          aria-label={`Acciones de ${getDisplayName(contact)}`}
                          aria-haspopup="menu"
                          aria-expanded={actionsMenuId === contact.id}
                          aria-controls={actionsMenuId === contact.id ? 'contact-row-actions' : undefined}
                        >
                          <MoreVertical className="h-5 w-5" />
                        </button>
                      )}
                    </div>
                  </article>
                )
              })}
            </div>}

            {!isCompactWorkspace && <table className="w-full">
              <thead className="bg-slate-100 border-b-2 border-slate-200 sticky top-0 z-10" style={{ display: 'table', tableLayout: 'fixed', width: '100%' }}>
                <tr>
                  {selectionMode && <th className="w-10 px-4 py-3" />}
                  <th className="w-[28%] text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider cursor-pointer select-none hover:text-slate-700" onClick={() => { if (sortBy === 'name') { setSortOrder(o => o === 'asc' ? 'desc' : 'asc') } else { setSortBy('name'); setSortOrder('asc') } }}>
                    <span className="inline-flex items-center gap-1">Contacto {sortBy === 'name' ? <ChevronUp className={`w-3 h-3 transition-transform ${sortOrder === 'desc' ? 'rotate-180' : ''}`} /> : <ArrowUpDown className="w-3 h-3 opacity-40" />}</span>
                  </th>
                  <th className="w-44 text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden md:table-cell">Nombre corto e ID</th>
                  <th className="text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden lg:table-cell">Etiquetas</th>
                  <th className="text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden md:table-cell">Fuente</th>
                  {leadsEnabled && <th className="text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden md:table-cell cursor-pointer select-none hover:text-slate-700" onClick={() => { if (sortBy === 'lead_count') { setSortOrder(o => o === 'asc' ? 'desc' : 'asc') } else { setSortBy('lead_count'); setSortOrder('desc') } }}>
                    <span className="inline-flex items-center gap-1">Leads {sortBy === 'lead_count' ? <ChevronUp className={`w-3 h-3 transition-transform ${sortOrder === 'desc' ? 'rotate-180' : ''}`} /> : <ArrowUpDown className="w-3 h-3 opacity-40" />}</span>
                  </th>}
                  <th className="text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden lg:table-cell cursor-pointer select-none hover:text-slate-700" onClick={() => { if (sortBy === 'created_at') { setSortOrder(o => o === 'asc' ? 'desc' : 'asc') } else { setSortBy('created_at'); setSortOrder('desc') } }}>
                    <span className="inline-flex items-center gap-1">Creación {sortBy === 'created_at' ? <ChevronUp className={`w-3 h-3 transition-transform ${sortOrder === 'desc' ? 'rotate-180' : ''}`} /> : <ArrowUpDown className="w-3 h-3 opacity-40" />}</span>
                  </th>
                  {cfDefs.filter(d => cfVisibleIds.has(d.id)).sort((a, b) => a.sort_order - b.sort_order).map(def => (
                    <th key={def.id} className="text-left px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider hidden lg:table-cell max-w-[160px]">
                      <span className="truncate block">{def.name}</span>
                    </th>
                  ))}
                  <th className="w-16 px-4 py-3 text-xs font-semibold text-slate-500 uppercase tracking-wider relative">
                    <div ref={cfColumnPickerRef} className="inline-block">
                      {cfDefs.length > 0 && (
                        <button
                          onClick={(e) => { e.stopPropagation(); setShowCfColumnPicker(!showCfColumnPicker) }}
                          className={`p-1 rounded hover:bg-slate-200 transition ${showCfColumnPicker || cfVisibleIds.size > 0 ? 'text-emerald-600' : 'text-slate-400'}`}
                          title="Columnas personalizadas"
                        >
                          <Settings className="w-3.5 h-3.5" />
                        </button>
                      )}
                      {showCfColumnPicker && (
                        <div className="absolute right-0 top-full mt-1 w-56 bg-white border border-slate-200 rounded-xl shadow-xl z-30 py-2 max-h-64 overflow-y-auto">
                          <div className="px-3 py-1.5 text-[10px] font-semibold text-slate-400 uppercase tracking-wider">Campos personalizados</div>
                          {cfDefs.sort((a, b) => a.sort_order - b.sort_order).map(def => (
                            <label key={def.id} className="flex items-center gap-2 px-3 py-1.5 hover:bg-slate-50 cursor-pointer">
                              <input
                                type="checkbox"
                                checked={cfVisibleIds.has(def.id)}
                                onChange={() => toggleCfColumn(def.id)}
                                className="rounded border-slate-300 text-emerald-600 focus:ring-emerald-500"
                              />
                              <span className="text-sm text-slate-700 truncate">{def.name}</span>
                            </label>
                          ))}
                        </div>
                      )}
                    </div>
                  </th>
                </tr>
              </thead>
              <tbody style={{ height: contacts.length > 0 ? contactsVirtualizer.getTotalSize() : undefined, position: 'relative', display: 'block' }}>
                {contacts.length === 0 && !loading && !contactsError && !searchError && !searchPending ? (
                  <tr style={{ display: 'table-row' }}>
                    <td colSpan={(selectionMode ? 8 : 7) - (leadsEnabled ? 0 : 1) + cfDefs.filter(d => cfVisibleIds.has(d.id)).length} className="text-center py-12 text-slate-500">
                      <Users className="w-12 h-12 mx-auto mb-3 text-slate-300" />
                      {noResults}
                    </td>
                  </tr>
                ) : contactsVirtualizer.getVirtualItems().map((virtualRow) => {
                  const contact = contacts[virtualRow.index]
                  if (!contact) return null
                  return (
                  <tr
                    key={contact.id}
                    data-contact-id={contact.id}
                    data-contact-index={virtualRow.index}
                    ref={contactsVirtualizer.measureElement}
                    data-index={virtualRow.index}
                    style={{ position: 'absolute', top: 0, left: 0, width: '100%', display: 'table', tableLayout: 'fixed', transform: `translateY(${virtualRow.start}px)` }}
                    className={`hover:bg-slate-50 cursor-pointer transition border-b border-slate-100 ${
                      reviewIds.has(contact.id) ? 'bg-emerald-100' : selectedContact?.id === contact.id ? 'bg-emerald-100 border-l-[3px] border-l-emerald-500' : ''
                    }`}
                    onClick={() => selectionMode ? toggleSelection(contact.id) : openDetail(contact)}
                  >
                    {selectionMode && (
                      <td className="w-10 px-4 py-3">
                        <button type="button" disabled={Boolean(review)} aria-pressed={reviewIds.has(contact.id)} aria-label={`Seleccionar ${getDisplayName(contact)}`} onClick={(e) => { e.stopPropagation(); toggleSelection(contact.id) }}>
                          {reviewIds.has(contact.id) ? (
                            <CheckSquare className="w-5 h-5 text-emerald-600" />
                          ) : (
                            <Square className="w-5 h-5 text-slate-400" />
                          )}
                        </button>
                      </td>
                    )}
                    <td className="w-[28%] px-4 py-3">
                      <div className="flex items-center gap-3">
                        {contact.avatar_url ? (
                          <img src={contact.avatar_url} alt="" className="w-10 h-10 rounded-full object-cover" />
                        ) : (
                          <div className="w-10 h-10 bg-emerald-50 rounded-full flex items-center justify-center flex-shrink-0 overflow-hidden">
                            <span className="text-emerald-700 font-medium text-sm">{getInitials(contact)}</span>
                          </div>
                        )}
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <button type="button" className="truncate text-left text-sm font-medium text-slate-900 hover:underline">{getDisplayName(contact)}</button>
                            {contact.google_sync && (
                              <span title="Sincronizado con Google Contacts">
                                <Cloud className="w-3.5 h-3.5 text-blue-500 flex-shrink-0" />
                              </span>
                            )}
                          </div>
                          <p className="truncate text-xs text-slate-600">{contactCoordinates(contact)}</p>
                          <ContactMatch reasons={contact.match_reasons} />
                        </div>
                      </div>
                    </td>
                    <td className="hidden w-44 px-4 py-2 text-sm text-slate-600 md:table-cell">
                      {contact.short_name && <p className="truncate">{contact.short_name}</p>}
                      <ContactReference id={contact.id} prefixLength={prefixLengths.get(contact.id)} compact />
                    </td>
                    <td className="px-4 py-3 hidden lg:table-cell">
                      <div className="flex flex-wrap gap-1">
                        {(contact.structured_tags || []).slice(0, 3).map((tag) => (
                          <span key={tag.id} className="px-2 py-0.5 text-xs rounded-full font-medium text-white" style={{ backgroundColor: tag.color || '#6b7280' }}>
                            {tag.name}
                          </span>
                        ))}
                        {(contact.structured_tags || []).length > 3 && (
                          <span className="text-xs text-slate-400">+{(contact.structured_tags || []).length - 3}</span>
                        )}
                        {(!contact.structured_tags || contact.structured_tags.length === 0) && (contact.tags || []).slice(0, 3).map((tag, i) => (
                          <span key={i} className="px-2 py-0.5 bg-slate-100 text-slate-600 text-xs rounded-full">{tag}</span>
                        ))}
                      </div>
                    </td>
                    <td className="px-4 py-3 text-sm text-slate-500 hidden md:table-cell">
                      <span className={`inline-flex items-center px-2 py-0.5 rounded-full text-[10px] font-medium ${
                        kommoEnabled && contact.source === 'kommo' ? 'bg-blue-50 text-blue-600' : 'bg-emerald-50 text-emerald-600'
                      }`}>
                        {kommoEnabled ? (contact.source || 'whatsapp') : 'whatsapp'}
                      </span>
                    </td>
                    {leadsEnabled && <td className="px-4 py-3 hidden md:table-cell">
                      {(contact.lead_count ?? 0) > 0 ? (
                        <button
                          onClick={(e) => { e.stopPropagation(); fetchContactLeads(contact) }}
                          className="inline-flex min-h-8 items-center gap-1 rounded-full bg-emerald-50 px-2.5 text-xs font-semibold text-emerald-700 transition hover:bg-emerald-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                          title={`${contact.lead_count} oportunidad${contact.lead_count === 1 ? '' : 'es'}`}
                        >
                          {contact.lead_count}
                          <ExternalLink className="w-3 h-3" />
                        </button>
                      ) : (
                        <span className="text-xs text-slate-300">0</span>
                      )}
                    </td>}
                    <td className="px-4 py-3 text-sm text-slate-400 hidden lg:table-cell">
                      {contact.created_at ? (
                        <span title={format(new Date(contact.created_at), 'dd/MM/yyyy HH:mm', { locale: es })}>
                          {formatDistanceToNow(new Date(contact.created_at), { addSuffix: true, locale: es })}
                        </span>
                      ) : (
                        <span className="text-slate-300">-</span>
                      )}
                    </td>
                    {cfDefs.filter(d => cfVisibleIds.has(d.id)).sort((a, b) => a.sort_order - b.sort_order).map(def => (
                      <td key={def.id} className="px-4 py-3 text-xs text-slate-600 hidden lg:table-cell max-w-[160px]">
                        {formatCfCell(def, contact)}
                      </td>
                    ))}
                    <td className="w-16 px-4 py-3 relative">
                      <div>
                        <button
                          type="button"
                          aria-label={`Acciones de ${getDisplayName(contact)}`}
                          aria-haspopup="menu"
                          aria-expanded={actionsMenuId === contact.id}
                          aria-controls={actionsMenuId === contact.id ? 'contact-row-actions' : undefined}
                          onClick={(e) => { e.stopPropagation(); setActionsMenuAnchor(e.currentTarget); setActionsMenuId(actionsMenuId === contact.id ? null : contact.id) }}
                          className="inline-flex h-9 w-9 items-center justify-center rounded-lg text-slate-400 hover:text-slate-600 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                        >
                          <MoreVertical className="w-4 h-4" />
                        </button>
                      </div>
                    </td>
                  </tr>
                  )
                })}
              </tbody>
            </table>}

            {/* Loading sentinel at bottom */}
            {loadingMore && (
              <div className="flex items-center justify-center py-4">
                <div className="animate-spin rounded-full h-5 w-5 border-b-2 border-emerald-600" />
              </div>
            )}
            {!loading && !searchPending && !contactsError && <RelatedContactResults
              contacts={related}
              total={relatedPage.related_total || related.length}
              prefixLengths={prefixLengths}
              selected={reviewIds}
              disabled={bulkSelection || Boolean(review) || deletingContacts || googleSyncing}
              hasMore={Boolean(relatedPage.related_has_more)}
              loading={loadingRelated}
              error={relatedError}
              onMore={loadRelated}
              onReload={() => void fetchContacts(true, true)}
              title={getDisplayName}
              coordinates={contactCoordinates}
              onDetail={contact => openDetail(contact, true)}
              onCompare={id => { setSelectionMode(true); select({ type: 'related', id }) }}
            />}
            {!hasMore && contacts.length > 0 && !loading && !related.length && (
              <div className="text-center py-3 text-xs text-slate-400">
                Todos los contactos cargados
              </div>
            )}
          </div>
        </div>

      {typeof document !== 'undefined' && isCompactWorkspace && showMoreMenu && createPortal(
        <div className="app-viewport fixed inset-0 z-[90] flex flex-col bg-white">
          <div
            ref={moreMenuPortalRef}
            role="dialog"
            aria-modal="true"
            aria-label="Más acciones de contactos"
            className="flex h-full min-h-0 w-full flex-col bg-white"
          >
            <div className="safe-area-top flex min-h-16 shrink-0 items-center justify-between border-b border-slate-200 px-4">
              <div><h2 className="font-bold text-slate-900">Acciones de contactos</h2><p className="text-xs text-slate-500">Crear, importar y administrar</p></div>
              <button type="button" onClick={() => setShowMoreMenu(false)} className="inline-flex h-11 w-11 items-center justify-center rounded-xl text-slate-500 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label="Cerrar acciones"><X className="h-5 w-5" /></button>
            </div>
            <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4">
            {[
              { group: 'Crear y comunicar', label: 'Nuevo contacto', icon: UserPlus, action: openContactCreation, accent: 'text-emerald-700' },
              { group: 'Crear y comunicar', label: 'Masivo', icon: Radio, action: openContactBroadcast, disabled: campaignBlocked },
              { group: 'Importar', label: 'Pegar desde Excel', icon: ClipboardPaste, action: openContactPasteImport },
              { group: 'Importar', label: 'Importar Excel', icon: Upload, action: openContactFileImport },
              { group: 'Herramientas', label: 'Buscar duplicados', icon: Merge, action: handleFindDuplicates, disabled: Boolean(review) },
              { group: 'Herramientas', label: 'Seleccionar contactos', icon: CheckSquare, action: () => setSelectionMode(true) },
              { group: 'Herramientas', label: 'Exportar contactos', icon: Download, action: openExport, disabled: exportBlocked },
              { group: 'Herramientas', label: 'Generar documentos', icon: FileText, action: () => setShowBulkDocModal(true), disabled: contacts.length === 0 },
            ].map(({ group, label, icon: Icon, action, disabled, accent }, index, actions) => (
              <div key={label}>
                {(index === 0 || actions[index - 1].group !== group) && <p className={`${index === 0 ? '' : 'mt-5'} mb-1 px-3 text-[10px] font-bold uppercase tracking-widest text-slate-400`}>{group}</p>}
                <button
                  type="button"
                  disabled={disabled}
                  onClick={() => { setShowMoreMenu(false); action() }}
                  className={`flex min-h-12 w-full items-center gap-3 rounded-xl px-3 text-left text-sm font-medium transition hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-40 ${accent || 'text-slate-700'}`}
                >
                  <Icon className="h-5 w-5 shrink-0 text-slate-400" />
                  {label}
                </button>
                {action === openContactBroadcast && campaignHint && <p className="px-3 pb-1 text-xs text-slate-600">{campaignHint}</p>}
              </div>
            ))}
            </div>
            <div className="safe-area-bottom shrink-0 border-t border-slate-200 bg-white p-4"><button type="button" onClick={() => setShowMoreMenu(false)} className="min-h-12 w-full rounded-xl border border-slate-200 text-sm font-semibold text-slate-600">Cerrar</button></div>
          </div>
        </div>,
        document.body,
      )}

      {typeof document !== 'undefined' && compactSelection && showMobileBulkMenu && createPortal(
        <div className="app-viewport fixed inset-0 z-[90] flex items-end bg-slate-950/40" onMouseDown={() => setShowMobileBulkMenu(false)}>
          <div role="dialog" aria-modal="true" aria-label="Acciones de selección" className="max-h-[90dvh] w-full overflow-y-auto rounded-t-3xl bg-white px-3 pb-[max(1rem,env(safe-area-inset-bottom))] pt-3 shadow-2xl" onMouseDown={(event) => event.stopPropagation()}>
            <div className="mx-auto mb-3 h-1 w-10 rounded-full bg-slate-300" />
            <p className="px-2 pb-2 text-sm font-semibold text-slate-800">{reviewIds.size} contacto{reviewIds.size === 1 ? '' : 's'} seleccionado{reviewIds.size === 1 ? '' : 's'}</p>
            {!showReviewAction && reviewIds.size >= 2 && <button type="button" onClick={() => openReview('manual')} disabled={!canReview} className="flex min-h-12 w-full items-center gap-3 rounded-xl px-3 text-sm font-semibold text-emerald-700 hover:bg-emerald-50 disabled:opacity-40"><Merge className="h-5 w-5" />Unificar contactos</button>}
            {bulkSelection && <p className="px-3 text-xs text-amber-800">Para unificar, vuelve a marcar los contactos individualmente.</p>}
            <button type="button" onClick={() => { setShowMobileBulkMenu(false); handleDeleteSelected() }} disabled={compareOnly.size > 0 || selectedIds.size === 0 || deletingContacts} className="flex min-h-12 w-full items-center gap-3 rounded-xl px-3 text-sm font-medium text-red-600 transition hover:bg-red-50 disabled:opacity-40"><Trash2 className="h-5 w-5" />Eliminar seleccionados</button>
            {googleConnected && (
              <>
                <button type="button" onClick={() => { setShowMobileBulkMenu(false); handleGoogleBatchSync() }} disabled={compareOnly.size > 0 || selectedIds.size === 0 || selectedIds.size > 30 || googleSyncing} className="flex min-h-12 w-full items-center gap-3 rounded-xl px-3 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-40"><Upload className="h-5 w-5 text-blue-500" />Sincronizar con Google</button>
                <button type="button" onClick={() => { setShowMobileBulkMenu(false); handleGoogleBatchDesync() }} disabled={compareOnly.size > 0 || selectedIds.size === 0 || selectedIds.size > 30 || googleSyncing} className="flex min-h-12 w-full items-center gap-3 rounded-xl px-3 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-40"><XCircle className="h-5 w-5 text-slate-400" />Quitar de Google</button>
              </>
            )}
            <button type="button" onClick={() => { setShowMobileBulkMenu(false); setSelectionMode(false); select({ type: 'clear' }) }} className="mt-2 min-h-12 w-full rounded-xl border border-slate-200 text-sm font-semibold text-slate-600">Cancelar selección</button>
          </div>
        </div>,
        document.body,
      )}

      {mobileActionContact && <WorkspaceActionsMenu anchor={actionsMenuAnchor} id="contact-row-actions" label={`Acciones de ${getDisplayName(mobileActionContact)}`} compact={isCompactWorkspace} onClose={() => setActionsMenuId(null)}>
            <button type="button" role="menuitem" onClick={() => { setActionsMenuId(null); openDetail(mobileActionContact) }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Eye className="h-4 w-4 shrink-0 text-slate-400" />Ver detalle</button>
            <button type="button" role="menuitem" onClick={() => { setActionsMenuId(null); openDetail(mobileActionContact) }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Edit2 className="h-4 w-4 shrink-0 text-slate-400" />Editar en ficha</button>
            {leadsEnabled && <button type="button" role="menuitem" onClick={() => { setActionsMenuId(null); fetchContactLeads(mobileActionContact) }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Users className="h-4 w-4 shrink-0 text-slate-400" />{isCompactWorkspace ? 'Ver oportunidades' : 'Ver leads'} ({mobileActionContact.lead_count ?? 0})</button>}
            <button
              type="button"
              role="menuitem"
              onClick={() => {
                setActionsMenuId(null)
                handleSendWhatsApp(mobileActionContact.phone || '', mobileActionContact)
              }}
              className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
            >
              <MessageSquare className="h-4 w-4 shrink-0 text-slate-400" />Enviar mensaje
            </button>
            {googleConnected && <button type="button" role="menuitem" onClick={() => { setActionsMenuId(null); handleGoogleSyncSingle(mobileActionContact.id) }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-slate-700 hover:bg-slate-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"><Upload className="h-4 w-4 shrink-0 text-blue-500" />{mobileActionContact.google_sync ? 'Re-sincronizar Google' : 'Sincronizar con Google'}</button>}
            <div role="separator" className="my-1 border-t border-slate-100" />
            <button type="button" role="menuitem" disabled={deletingContacts} onClick={() => { setActionsMenuId(null); handleDeleteContact(mobileActionContact.id) }} className="flex min-h-11 w-full items-center gap-3 rounded-lg px-3 text-left text-sm text-red-600 hover:bg-red-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-500 disabled:opacity-50"><Trash2 className="h-4 w-4 shrink-0" />Eliminar</button>
            {isCompactWorkspace && <button type="button" role="menuitem" onClick={() => { setActionsMenuId(null); actionsMenuAnchor?.focus({ preventScroll: true }) }} className="mt-2 min-h-11 w-full rounded-xl border border-slate-200 text-sm font-semibold text-slate-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500">Cancelar</button>}
      </WorkspaceActionsMenu>}

      {/* Operational Contact detail: preserves the canonical profile while chat temporarily maximizes the window. */}
      {(showDetailPanel || showInlineChat) && selectedContact && (
        <OperationalWindowShell
          open
          storageKey="clarin:crm-contact-window"
          storageScope={crmWindowStorageScope}
          title="Ficha de contacto"
          eyebrow="Contacto"
          description="Identidad y actividad canónicas"
          icon={User}
          defaultMode="docked"
          defaultWidth={1040}
          defaultHeight={800}
          minWidth={384}
          minHeight={520}
          dockedWidth={440}
          temporaryMode={crmMessageTemporaryMode(whatsappChat.crmPhase)}
          motionProfile="smooth"
          align="right"
          overlayZIndex={110}
          temporaryOverlaySelector="[data-operational-picker-backdrop], [data-operational-confirmation]"
          onRequestClose={requestCloseDetailPanel}
          contentClassName="min-h-0 flex-1 overflow-hidden"
        >
          <CrmDetailWorkspace
            chatOpen={showInlineChat && Boolean(inlineChatId)}
            onBackToDetail={closeInlineChatAndRestoreFocus}
            chat={showInlineChat && inlineChatId ? (
                <ChatPanel
                  key={inlineChatId}
                  chatId={inlineChatId}
                  deviceId={inlineChatDeviceId}
                  device={whatsappChat.device || undefined}
                  expectedContactId={selectedContact.id || undefined}
                  initialChat={whatsappChat.chat || undefined}
                  readOnly={whatsappChat.readOnly}
                  readOnlyReason={whatsappChat.readOnlyReason}
                  onClose={closeInlineChatAndRestoreFocus}
                  className="h-full"
                />
            ) : undefined}
            detail={(
              <ContactDetailSurface
                ref={contactDetailSurfaceRef}
                readOnly={readOnlyDetail}
                contactId={selectedContact.id}
                context={{ type: 'contact', id: selectedContact.id }}
                initialContact={{
                  ...selectedContact,
                  tags: selectedContact.tags || [],
                  structured_tags: selectedContact.structured_tags || [],
                  extra_phones: [],
                  custom_field_values: (selectedContact as any).custom_field_values || [],
                }}
                title="Detalles"
                subtitle="Perfil del contacto"
                onClose={closeDetailPanel}
                onSendMessage={showInlineChat ? undefined : (phone: string) => handleSendWhatsApp(phone)}
                sendingMessage={whatsappChat.pending}
                messageError={whatsappChat.error}
                messageNotice={whatsappChat.notice}
                messageDisabled={whatsappChat.messageDisabled}
                checkingMessage={whatsappChat.checkingAvailability}
                messageLabel={whatsappChat.messageLabel}
                onPrepareMessage={whatsappChat.prepare}
                canStartUsername={whatsappChat.canStartUsername}
                onUsernameLinked={whatsappChat.openLinkedUsername}
                onRetryMessage={whatsappChat.canRetry ? whatsappChat.retry : undefined}
                onContactChange={(contact) => {
                  setSelectedContact(current => current?.id === contact.id ? { ...current, ...contact } as Contact : current)
                  setContacts(current => current.map(item => item.id === contact.id ? { ...item, ...contact } as Contact : item))
                }}
                contextContent={!readOnlyDetail && leadsEnabled && (detailOpportunitiesLoading || detailOpportunitiesError || detailOpportunities.length > 0) ? (
                  <ContactOpportunitySummary
                    contactId={selectedContact.id}
                    opportunities={detailOpportunities}
                    loading={detailOpportunitiesLoading}
                    error={detailOpportunitiesError}
                    selectedId={selectedDetailOpportunityId}
                    onSelect={setSelectedDetailOpportunityId}
                    onRetry={() => void loadDetailOpportunities(selectedContact.id)}
                    onOpen={leadId => {
                      if (!requestCloseDetailPanel()) return
                      router.push(`/dashboard/leads?lead_id=${leadId}`)
                    }}
                  />
                ) : undefined}
                onDeleteContact={() => void handleDeleteContact(selectedContact.id)}
                hideHeader
              />
            )}
          />
        </OperationalWindowShell>
      )}

      {review && <ContactReviewWindow
        key={authScope}
        storageScope={crmWindowStorageScope}
        manualIds={review === 'manual' ? reviewIds : undefined}
        onRemove={id => select({ type: 'remove', ids: [id] })}
        onClose={() => setReview(null)}
        onMerged={() => {
          select({ type: 'clear' })
          setSelectionMode(false)
          void latestFetchContactsRef.current(true, true)
        }}
      />}

      <WhatsAppDevicePicker
        open={showSendMessage && Boolean(selectedContact)}
        idPrefix="contact"
        phone={whatsappChat.phone}
        devices={whatsappChat.devices}
        existingChat={whatsappChat.chat}
        historicalPhone={whatsappChat.historicalPhone}
        busy={whatsappChat.pending}
        onSelect={whatsappChat.selectDevice}
        onOpenHistorical={whatsappChat.chat ? whatsappChat.openHistorical : undefined}
        onCancel={closeInlineChatAndRestoreFocus}
      />

      <ImportCSVModal
        open={showImportModal}
        onClose={() => setShowImportModal(false)}
        onSuccess={fetchContacts}
        defaultType="contacts"
      />

      <CreateContactModal
        open={showCreateContact}
        onClose={() => setShowCreateContact(false)}
        onSuccess={fetchContacts}
      />

      <PasteFromExcelModal
        open={showPasteExcel}
        onClose={() => setShowPasteExcel(false)}
        onSuccess={fetchContacts}
      />

      {/* Opportunity history for a contact */}
      {leadsEnabled && showContactLeads && contactLeadsTarget && (
        <div className="app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-slate-950/55 p-0 backdrop-blur-sm sm:p-4" onMouseDown={event => { if (event.target === event.currentTarget) closeContactOpportunities() }}>
          <div ref={contactOpportunitiesDialogRef} role="dialog" aria-modal="true" aria-labelledby="contact-opportunities-title" aria-describedby="contact-opportunities-description" tabIndex={-1} className="flex h-full w-full max-w-3xl flex-col overflow-hidden bg-white shadow-2xl sm:h-auto sm:max-h-[88vh] sm:rounded-3xl">
            <header className="flex items-start gap-3 border-b border-slate-200 px-5 py-5 sm:px-6">
              <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-emerald-50 text-emerald-700"><Radio className="h-5 w-5" /></div>
              <div className="min-w-0 flex-1">
                <h2 id="contact-opportunities-title" className="truncate text-lg font-bold text-slate-900">Oportunidades de {getDisplayName(contactLeadsTarget)}</h2>
                <p id="contact-opportunities-description" className="mt-1 text-sm text-slate-500">Cada oportunidad representa un interés comercial distinto; la persona y sus datos permanecen en el contacto.</p>
              </div>
              <span className="hidden rounded-full bg-slate-100 px-2.5 py-1 text-xs font-bold tabular-nums text-slate-600 sm:inline-flex">{contactLeads.length}</span>
              <button type="button" onClick={closeContactOpportunities} className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-500 transition hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label="Cerrar historial de oportunidades"><X className="h-5 w-5" /></button>
            </header>

            {contactLeads.filter((lead: any) => lead.status === 'open' && !lead.is_archived && !lead.deleted_at).length >= 2 && (
              <div className="mx-5 mt-4 flex items-start gap-3 rounded-2xl border border-blue-200 bg-blue-50 px-4 py-3 sm:mx-6">
                <Hash className="mt-0.5 h-4 w-4 shrink-0 text-blue-600" />
                <p className="text-xs leading-relaxed text-blue-800">Hay <strong>{contactLeads.filter((lead: any) => lead.status === 'open' && !lead.is_archived && !lead.deleted_at).length} oportunidades abiertas</strong>. Esto es válido; sus títulos y pipelines permiten distinguir qué proceso representa cada una.</p>
              </div>
            )}

            <div className="min-h-0 flex-1 overflow-y-auto bg-slate-50/70 p-5 sm:p-6">
              {contactLeadsLoading ? (
                <div className="flex min-h-48 items-center justify-center" aria-busy="true"><div className="h-7 w-7 animate-spin rounded-full border-2 border-slate-200 border-b-emerald-600 motion-reduce:animate-none" /><span className="ml-3 text-sm font-medium text-slate-500">Cargando oportunidades…</span></div>
              ) : contactLeads.length === 0 ? (
                <div className="flex min-h-56 flex-col items-center justify-center rounded-3xl border border-dashed border-slate-300 bg-white px-6 text-center">
                  <Users className="h-10 w-10 text-slate-300" />
                  <p className="mt-3 font-bold text-slate-700">Aún no tiene oportunidades</p>
                  <p className="mt-1 max-w-sm text-sm leading-relaxed text-slate-500">Puedes crear una desde Leads sin duplicar este contacto.</p>
                </div>
              ) : (
                <div className="space-y-3">
                  {contactLeads.map((lead: any) => {
                    const lifecycle = lead.deleted_at
                      ? { label: 'Papelera', className: 'bg-slate-200 text-slate-700' }
                      : lead.is_archived
                        ? { label: 'Archivada', className: 'bg-amber-100 text-amber-800' }
                        : lead.status === 'won'
                          ? { label: 'Ganada', className: 'bg-emerald-100 text-emerald-800' }
                          : lead.status === 'lost'
                            ? { label: 'Perdida', className: 'bg-red-100 text-red-800' }
                            : { label: 'Abierta', className: 'bg-blue-100 text-blue-800' }
                    return (
                      <article key={lead.id} className="rounded-2xl border border-slate-200 bg-white p-4 shadow-sm transition hover:border-slate-300 hover:shadow-md">
                        <div className="flex items-start gap-3">
                          <span className="mt-1 h-3 w-3 shrink-0 rounded-full ring-2 ring-white shadow-[0_0_0_1px_rgba(15,23,42,0.15)]" style={{ backgroundColor: lead.stage_color || '#94a3b8' }} aria-hidden="true" />
                          <div className="min-w-0 flex-1">
                            <div className="flex flex-wrap items-center gap-2">
                              <h3 className="min-w-0 truncate text-sm font-bold text-slate-900">{lead.title || 'Oportunidad sin título'}</h3>
                              <span className={`rounded-full px-2 py-0.5 text-[10px] font-bold uppercase tracking-wide ${lifecycle.className}`}>{lifecycle.label}</span>
                              {lead.is_blocked && <span className="rounded-full bg-red-50 px-2 py-0.5 text-[10px] font-bold uppercase tracking-wide text-red-700 ring-1 ring-red-200">No contactable</span>}
                            </div>
                            <div className="mt-1.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-slate-500">
                              <span>{lead.pipeline_name || 'Sin pipeline'}</span>
                              <span aria-hidden="true">·</span>
                              <span className="font-medium text-slate-600">{lead.stage_name || 'Sin etapa'}</span>
                              {lead.created_at && <><span aria-hidden="true">·</span><span>{format(new Date(lead.created_at), 'dd/MM/yy', { locale: es })}</span></>}
                            </div>
                            {lead.status === 'lost' && lead.close_reason && <p className="mt-2 line-clamp-2 text-xs leading-relaxed text-red-700">Motivo: {lead.close_reason}</p>}
                          </div>
                          <button type="button" onClick={() => { closeContactOpportunities(); router.push(`/dashboard/leads?lead_id=${lead.id}`) }} className="inline-flex min-h-11 shrink-0 items-center justify-center gap-1.5 rounded-xl border border-slate-200 px-3 text-xs font-bold text-slate-700 transition hover:border-emerald-200 hover:bg-emerald-50 hover:text-emerald-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500" aria-label={`Abrir ${lead.title || 'oportunidad'}`}>
                            Abrir <ExternalLink className="h-3.5 w-3.5" />
                          </button>
                        </div>
                      </article>
                    )
                  })}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {/* Export Modal */}

      {/* Bulk Document Generation Modal */}
      {showBulkDocModal && (
        <BulkGenerateDocumentModal
          leads={contacts.map((c): Lead => ({
            id: c.id,
            jid: c.jid,
            contact_id: c.id,
            name: c.custom_name || c.name || c.push_name || '',
            last_name: c.last_name || '',
            short_name: c.short_name || null,
            phone: c.phone || '',
            email: c.email || '',
            company: c.company || null,
            age: c.age,
            dni: c.dni || null,
            birth_date: c.birth_date || null,
            address: c.address || null,
            distrito: c.distrito || null,
            ocupacion: c.ocupacion || null,
            status: '',
            pipeline_id: null,
            stage_id: null,
            stage_name: null,
            stage_color: null,
            stage_position: null,
            notes: c.notes || '',
            tags: c.tags || [],
            structured_tags: c.structured_tags || null,
            kommo_id: c.kommo_id,
            is_archived: false,
            archived_at: null,
            is_blocked: false,
            blocked_at: null,
            block_reason: '',
            kommo_deleted_at: null,
            assigned_to: '',
            created_at: c.created_at,
            updated_at: c.updated_at,
          }))}
          onClose={() => setShowBulkDocModal(false)}
        />
      )}

      {showExportModal && (
        <div className="responsive-dialog-backdrop fixed inset-0 flex items-center justify-center bg-black/50">
          <div className="bg-white rounded-xl p-6 w-full max-w-sm">
            <div className="flex items-center gap-3 mb-4">
              <div className="w-10 h-10 bg-emerald-100 rounded-full flex items-center justify-center">
                <Download className="w-5 h-5 text-emerald-600" />
              </div>
              <div>
                <h3 className="text-lg font-bold text-slate-900">Exportar Contactos</h3>
                <p className="text-sm text-slate-500">{total.toLocaleString()} contactos{activeFilterCount > 0 ? ' (filtrados)' : ''}</p>
              </div>
            </div>

            <div className="space-y-4">
              <div>
                <label className="block text-sm font-medium text-slate-700 mb-2">Formato</label>
                <div className="flex rounded-lg border border-slate-200 overflow-hidden">
                  <button onClick={() => setExportFormat('excel')}
                    className={`flex-1 px-3 py-2 text-sm font-medium transition ${exportFormat === 'excel' ? 'bg-emerald-600 text-white' : 'bg-white text-slate-600 hover:bg-slate-50'}`}>
                    Excel (.xlsx)
                  </button>
                  <button onClick={() => setExportFormat('csv')}
                    className={`flex-1 px-3 py-2 text-sm font-medium transition ${exportFormat === 'csv' ? 'bg-emerald-600 text-white' : 'bg-white text-slate-600 hover:bg-slate-50'}`}>
                    CSV
                  </button>
                </div>
              </div>

              <div>
                <label className="block text-sm font-medium text-slate-700 mb-2">Alcance</label>
                <div className="space-y-2">
                  <label className="flex items-center gap-3 p-3 border border-slate-200 rounded-lg cursor-pointer hover:bg-slate-50">
                    <input type="radio" checked={exportScope === 'all'} onChange={() => setExportScope('all')} className="text-emerald-600 focus:ring-emerald-500" />
                    <div>
                      <p className="text-sm font-medium text-slate-700">Todos los contactos</p>
                    </div>
                  </label>
                  <label className={`flex items-center gap-3 p-3 border rounded-lg cursor-pointer hover:bg-slate-50 ${activeFilterCount > 0 ? 'border-emerald-300 bg-emerald-50/50' : 'border-slate-200'}`}>
                    <input type="radio" checked={exportScope === 'filtered'} onChange={() => setExportScope('filtered')} className="text-emerald-600 focus:ring-emerald-500" />
                    <div>
                      <p className="text-sm font-medium text-slate-700">Solo filtrados ({total.toLocaleString()})</p>
                      {extendedSearch && <p className="text-xs text-slate-600">Solo coincidencias directas. Se excluyen las fichas relacionadas.</p>}
                      {activeFilterCount > 0 && <p className="text-xs text-emerald-600">{activeFilterCount} filtro{activeFilterCount > 1 ? 's' : ''} activo{activeFilterCount > 1 ? 's' : ''}</p>}
                    </div>
                  </label>
                </div>
              </div>

              <label className="flex items-center gap-3 p-3 border border-slate-200 rounded-lg cursor-pointer hover:bg-slate-50">
                <input type="checkbox" checked={exportIncludeTags} onChange={e => setExportIncludeTags(e.target.checked)} className="rounded text-emerald-600 focus:ring-emerald-500" />
                <div>
                  <p className="text-sm font-medium text-slate-700">Incluir etiquetas</p>
                  <p className="text-xs text-slate-500">Agrega columna &quot;tags&quot; al archivo</p>
                </div>
              </label>
            </div>

            <div className="flex gap-3 mt-6">
              <button onClick={() => setShowExportModal(false)} className="flex-1 px-4 py-2 border border-slate-300 text-slate-700 rounded-lg hover:bg-slate-50 text-sm">
                Cancelar
              </button>
              <button onClick={handleExportContacts} disabled={exporting || exportBlocked}
                className="flex-1 px-4 py-2 bg-emerald-600 text-white rounded-lg hover:bg-emerald-700 text-sm disabled:opacity-50 flex items-center justify-center gap-2">
                {exporting ? <><div className="animate-spin rounded-full h-4 w-4 border-b-2 border-white" /> Exportando...</> : <><Download className="w-4 h-4" /> Exportar</>}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Broadcast from Contacts Modal */}
      <CreateCampaignModal
        open={showBroadcastModal}
        onClose={() => {
          if (submittingBroadcast) return
          setShowBroadcastModal(false)
          setPendingBroadcastCampaignId(null)
        }}
        onSubmit={handleCreateBroadcastFromContacts}
        devices={devices.filter(d => d.status === 'connected')}
        submitting={submittingBroadcast}
        title="Envío Masivo desde Contactos"
        subtitle={`${total.toLocaleString()} contactos coinciden con la vista actual`}
        submitLabel={submittingBroadcast ? 'Creando...' : 'Crear y agregar destinatarios'}
        initialName={`Contactos - ${new Date().toLocaleDateString('es-PE', { day: 'numeric', month: 'short' })}`}
        infoPanel={
          <div className="bg-emerald-50 border border-emerald-100 rounded-xl p-3 text-xs text-emerald-800">
            <div className="flex items-center gap-2 mb-1">
              <Radio className="w-3.5 h-3.5 text-emerald-600" />
              <span className="font-medium">Destinatarios desde Contactos</span>
            </div>
            <p className="text-emerald-600">
              El servidor resolverá los <strong>{total.toLocaleString()}</strong> contactos
              {activeFilterCount > 0 || searchTerm || filterDevice
                ? ' filtrados' : ''}, incluso los que aún no se cargaron en la tabla.
            </p>
            <p className="text-slate-500 mt-1">
              Se excluirán grupos, contactos sin teléfono y contactos marcados como “No contactar”.
            </p>
          </div>
        }
      />
    </div>
  )
}
