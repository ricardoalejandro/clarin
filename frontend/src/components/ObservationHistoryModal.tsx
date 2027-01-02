'use client'

import { ObservationEditor } from '@/components/observations/ObservationEditor'
import { ObservationText } from '@/components/observations/ObservationText'
import { useState, useEffect, useCallback, useLayoutEffect, useRef } from 'react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { createPortal } from 'react-dom'
import { X, Clock, FileText, Phone, Trash2, Plus, XCircle, ChevronDown, Filter, SlidersHorizontal, CalendarCheck2 } from 'lucide-react'
import { format } from 'date-fns'
import { es } from 'date-fns/locale'
import { restoreDialogFocus, useDialogTabTrap } from '@/components/programs/useDialogTabTrap'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { useOperationalOverlayRegistration } from '@/components/operational-window/OperationalOverlayContext'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'

export interface HistoryObservation {
  id: string
  contact_id: string | null
  lead_id: string | null
  type: string
  direction: string | null
  outcome: string | null
  formatted?: boolean
  notes: string | null
  created_by_name: string | null
  created_at: string
  program_id?: string | null
  program_session_id?: string | null
  program_participant_id?: string | null
  source_label?: string | null
  event_id?: string | null
  event_name?: string | null
}

interface ObservationHistoryModalProps {
  isOpen: boolean
  onClose: () => void
  /** Lead ID for CRM lead history. Not used by event participants. */
  leadId?: string | null
  /** Event participant ID — when present, history is resolved through participant/contact. */
  participantId?: string | null
  /** Event ID used when creating participant observations */
  eventId?: string | null
  /** Contact ID — if provided, API calls use /api/contacts/:id/interactions */
  contactId?: string | null
  programId?: string | null
  programParticipantId?: string | null
  attendanceContext?: { programId: string; sessionId: string; participantId: string } | null
  defaultNewType?: 'note' | 'call'
  /** Display name for header */
  name: string
  /** Initial observations (caller already has them). Component refreshes internally after add/delete. */
  observations: HistoryObservation[]
  /** Called after an observation is added or deleted so caller can refresh its own list */
  onObservationChange?: () => void
  /** Controls whether existing observations can be removed and whether new ones can be appended. */
  mutationMode?: 'manage' | 'append-only' | 'read-only'
  allowedNewTypes?: Array<'note' | 'call'>
  initialComposerOpen?: boolean
  loading?: boolean
  errorMessage?: string
  onRetry?: () => void
  /** Attendance callers retain unsent contextual notes before leaving the surface. */
  protectDraftOnClose?: boolean
}

const PAGE_SIZE = 20

export default function ObservationHistoryModal({
  isOpen: requestedOpen,
  onClose,
  leadId,
  participantId,
  eventId,
  contactId,
  programId,
  programParticipantId,
  attendanceContext,
  defaultNewType = 'call',
  name,
  observations: initialObservations,
  onObservationChange,
  mutationMode = 'manage',
  allowedNewTypes = ['note', 'call'],
  initialComposerOpen = false,
  loading = false,
  errorMessage = '',
  onRetry,
  protectDraftOnClose = false,
}: ObservationHistoryModalProps) {
  const [scopeChanged, setScopeChanged] = useState(false)
  const isOpen = requestedOpen && !scopeChanged
  useEffect(() => {
    if (!requestedOpen) setScopeChanged(false)
  }, [requestedOpen])
  const kommoEnabled = typeof window !== 'undefined' && localStorage.getItem('kommo_enabled') === 'true'
  const [observations, setObservations] = useState<HistoryObservation[]>(initialObservations)
  const [filterType, setFilterType] = useState('')
  const [filterFrom, setFilterFrom] = useState('')
  const [filterTo, setFilterTo] = useState('')

  // Filters and composer are independent: opening a filter must not expose the
  // write controls, and adding one observation must not collapse the composer.
  const [filtersOpen, setFiltersOpen] = useState(false)
  const [composerOpen, setComposerOpen] = useState(isOpen && initialComposerOpen)

  // Add observation form
  const [newType, setNewType] = useState<'note' | 'call'>(defaultNewType)
  // Keep each type's draft independent. A desktop call draft is paused while a
  // note-only mobile view is active, rather than silently becoming a note.
  const [formats, setFormats] = useState({ note: false, call: false })
  const [textDrafts, setTextDrafts] = useState({ note: '', call: '' })
  const effectiveNewType = attendanceContext || !allowedNewTypes.includes(newType) ? allowedNewTypes[0] || 'note' : newType
  const newText = textDrafts[effectiveNewType]
  const draftRevisions = useRef({ note: 0, call: 0 })
  const setNewText = (text: string) => {
    draftRevisions.current[effectiveNewType]++
    setTextDrafts(current => ({ ...current, [effectiveNewType]: text }))
  }
  const setDraftFormat = (value: boolean) => {
    draftRevisions.current[effectiveNewType]++
    setFormats(current => ({ ...current, [effectiveNewType]: value }))
  }
  const [saving, setSaving] = useState(false)
  const [actionError, setActionError] = useState('')
  const [pendingDeleteId, setPendingDeleteId] = useState<string | null>(null)
  const [discardRequested, setDiscardRequested] = useState(false)
  const discardDialogRef = useRef<HTMLDivElement>(null)
  const deleteDialogRef = useRef<HTMLDivElement>(null)
  const deleteReturnFocusRef = useRef<HTMLElement | null>(null)

  // Infinite scroll
  const [visibleCount, setVisibleCount] = useState(PAGE_SIZE)
  const [loadingMore, setLoadingMore] = useState(false)
  const sentinelRef = useRef<HTMLDivElement>(null)
  const scrollRef = useRef<HTMLDivElement>(null)
  const readingPosition = useRef(0)
  const modalRef = useRef<HTMLDivElement>(null)
  const composerTextareaRef = useRef<HTMLTextAreaElement>(null)
  const isOpenRef = useRef(isOpen)
  const viewIdentityRef = useRef('')
  const viewGenerationRef = useRef(0)
  const mutationRef = useRef<{ generation: number } | null>(null)

  useEffect(() => {
    if (!isOpen) return
    const scope = getAuthScope()
    const invalidate = () => {
      if (!isOpenRef.current || (getAuthScope() === scope && !isAuthIdentityChanging(scope))) return
      isOpenRef.current = false
      viewGenerationRef.current++
      setScopeChanged(true)
      onClose()
    }
    invalidate()
    return subscribeAuthScope(invalidate)
  }, [isOpen, onClose])

  const viewIdentity = !isOpen
    ? 'closed'
    : attendanceContext
    ? `attendance:${attendanceContext.programId}:${attendanceContext.sessionId}:${attendanceContext.participantId}`
    : participantId
    ? `participant:${participantId}`
    : programId && programParticipantId
    ? `program:${programId}:${programParticipantId}:${contactId || ''}`
    : contactId
    ? `contact:${contactId}`
    : leadId
    ? `lead:${leadId}`
    : 'open:none'
  isOpenRef.current = isOpen
  if (viewIdentityRef.current !== viewIdentity) {
    viewIdentityRef.current = viewIdentity
    viewGenerationRef.current += 1
  }
  const policyRef = useRef({ identity: viewIdentity, mutationMode, allowedNewTypes })
  policyRef.current = { identity: viewIdentity, mutationMode, allowedNewTypes }
  const canMutate = (manage = false, type?: 'note' | 'call') => isOpenRef.current
    && policyRef.current.identity === viewIdentity
    && policyRef.current.mutationMode !== 'read-only'
    && (!manage || policyRef.current.mutationMode === 'manage')
    && (!type || Boolean(attendanceContext) || policyRef.current.allowedNewTypes.includes(type))
  const deleteConfirmationVisible = Boolean(pendingDeleteId) && isOpen && mutationMode === 'manage'
  // Mobile uses append-only for two separate entries. “Ver historial”
  // opens the list, “Nueva” goes straight to an isolated composer.
  const addingOnly = mutationMode === 'append-only' && composerOpen
  const discardVisible = isOpen && discardRequested
  useDialogTabTrap(isOpen && !deleteConfirmationVisible && !discardVisible, modalRef)
  useDialogTabTrap(deleteConfirmationVisible, deleteDialogRef)
  useDialogTabTrap(discardVisible, discardDialogRef)
  useOperationalOverlayRegistration(isOpen, `observation-history:${viewIdentity}`)
  useOperationalOverlayRegistration(deleteConfirmationVisible, `observation-history-delete:${viewIdentity}`)
  useOperationalOverlayRegistration(discardVisible, `observation-history-discard:${viewIdentity}`)
  const requestClose = () => {
    if (protectDraftOnClose && mutationRef.current?.generation === viewGenerationRef.current) return
    if (protectDraftOnClose && Object.values(textDrafts).some(text => text.trim())) { setDiscardRequested(true); return }
    onClose()
  }
  useEffect(() => {
    isOpenRef.current = isOpen
    return () => {
      isOpenRef.current = false
      viewGenerationRef.current += 1
    }
    // The current open state is also written during every render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Sync observations when prop changes
  useLayoutEffect(() => { setObservations(initialObservations) }, [initialObservations])

  useLayoutEffect(() => {
    setTextDrafts({ note: '', call: '' }); setFormats({ note: false, call: false })
    setNewType(defaultNewType)
    setSaving(false)
    setActionError('')
    setPendingDeleteId(null)
    setDiscardRequested(false)
    setFilterType(''); setFilterFrom(''); setFilterTo('')
    setFiltersOpen(false)
    readingPosition.current = 0
    setVisibleCount(PAGE_SIZE)
    setComposerOpen(isOpen && initialComposerOpen)
    // Capability/viewport changes deliberately do not change this identity.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [viewIdentity])

  useLayoutEffect(() => {
    if (scrollRef.current && !loading && !errorMessage) scrollRef.current.scrollTop = readingPosition.current
  }, [viewIdentity, addingOnly, loading, errorMessage])

  useEffect(() => {
    if (!composerOpen || mutationMode === 'read-only') return
    const frame = window.requestAnimationFrame(() => composerTextareaRef.current?.focus())
    return () => window.cancelAnimationFrame(frame)
  }, [composerOpen, mutationMode])

  useEffect(() => {
    if (!isOpen) return
    const origin = document.activeElement instanceof HTMLElement ? document.activeElement : null
    // A refreshed virtual row can disappear before the dialog closes.
    const list = origin?.closest<HTMLElement>('[role="list"], [role="grid"], .overflow-y-auto, .overflow-auto, table, main')
    const frame = requestAnimationFrame(() => {
      if (!modalRef.current?.contains(document.activeElement)) modalRef.current?.focus({ preventScroll: true })
    })
    return () => {
      cancelAnimationFrame(frame)
      if (restoreDialogFocus([origin]) || !list?.isConnected) return
      const hadTabIndex = list.hasAttribute('tabindex')
      if (!hadTabIndex) list.tabIndex = -1
      restoreDialogFocus([list])
      if (!hadTabIndex) list.removeAttribute('tabindex')
    }
  }, [isOpen])

  // Escape key — capture phase to prevent parent handlers from firing
  useEffect(() => {
    if (!isOpen) return
    const h = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopImmediatePropagation(); e.preventDefault()
        if (discardVisible) setDiscardRequested(false)
        else if (deleteConfirmationVisible) { if (!mutationRef.current) setPendingDeleteId(null) }
        else requestClose()
      }
    }
    document.addEventListener('keydown', h, true)
    return () => document.removeEventListener('keydown', h, true)
  }, [deleteConfirmationVisible, discardVisible, isOpen, onClose, protectDraftOnClose, textDrafts])

  useEffect(() => {
    if (!discardVisible) return
    const frame = requestAnimationFrame(() => discardDialogRef.current?.focus())
    return () => { cancelAnimationFrame(frame); requestAnimationFrame(() => composerTextareaRef.current?.focus()) }
  }, [discardVisible])

  useEffect(() => {
    if (!deleteConfirmationVisible) return
    const frame = requestAnimationFrame(() => deleteDialogRef.current?.focus())
    return () => {
      cancelAnimationFrame(frame)
      if (policyRef.current.mutationMode === 'manage') requestAnimationFrame(() => {
        const target = deleteReturnFocusRef.current
        if (target?.isConnected && !target.closest('[hidden], [inert]')) target.focus()
      })
    }
  }, [deleteConfirmationVisible])

  const fetchObservations = useCallback(async () => {
    const generation = viewGenerationRef.current
    const token = localStorage.getItem('token')
    try {
      const url = attendanceContext
        ? `/api/programs/${attendanceContext.programId}/sessions/${attendanceContext.sessionId}/participants/${attendanceContext.participantId}/attendance-observations`
        : participantId
        ? `/api/interactions?participant_id=${participantId}&limit=200`
        : contactId
        ? `/api/contacts/${contactId}/interactions?limit=200`
        : leadId
        ? `/api/leads/${leadId}/interactions?limit=200`
        : null
      if (!url) return
      const res = await fetch(url, { headers: { Authorization: `Bearer ${token}` } })
      const data = await res.json()
      if (data.success && isOpenRef.current && generation === viewGenerationRef.current) {
        const next = attendanceContext
          ? (data.observations || []).map((observation: any) => ({ ...observation, contact_id: null, lead_id: null, type: 'attendance', direction: null, outcome: null }))
          : (data.interactions || [])
        setObservations(next)
        setVisibleCount(PAGE_SIZE)
      }
    } catch (err) {
      console.error('Failed to fetch observations:', err)
    }
  }, [attendanceContext, leadId, participantId, contactId])

  // Infinite scroll with IntersectionObserver
  useEffect(() => {
    if (!isOpen) return
    const sentinel = sentinelRef.current
    if (!sentinel) return

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0].isIntersecting) {
          setVisibleCount(prev => prev + PAGE_SIZE)
        }
      },
      { root: scrollRef.current, rootMargin: '100px' }
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [isOpen, observations.length, filterType, filterFrom, filterTo, loading, errorMessage, addingOnly])

  const handleAdd = async () => {
    if (!canMutate(false, effectiveNewType) || mutationRef.current?.generation === viewGenerationRef.current
      || !newText.trim() || (!attendanceContext && !participantId && !contactId && !leadId)) return
    const operationGeneration = viewGenerationRef.current
    const operation = { generation: operationGeneration }
    mutationRef.current = operation
    const submittedText = newText
    const submittedType = effectiveNewType
    const submittedRevision = draftRevisions.current[submittedType]
    setSaving(true)
    setActionError('')
    const token = localStorage.getItem('token')
    try {
      const body = attendanceContext
        ? { notes: newText.trim() }
        : participantId
        ? { event_id: eventId || undefined, participant_id: participantId, contact_id: contactId || undefined, type: submittedType, notes: submittedText.trim() }
        : contactId
        ? { contact_id: contactId, program_id: programId || undefined, program_participant_id: programParticipantId || undefined, type: submittedType, notes: submittedText.trim() }
        : { lead_id: leadId, type: submittedType, notes: submittedText.trim() }
      const url = attendanceContext
        ? `/api/programs/${attendanceContext.programId}/sessions/${attendanceContext.sessionId}/participants/${attendanceContext.participantId}/attendance-observations`
        : '/api/interactions'
      const res = await fetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
        body: JSON.stringify({ ...body, formatted: formats[submittedType] || undefined }),
      })
      const data = await res.json()
      if (!res.ok || !data.success) throw new Error(data.error || 'No se pudo guardar la observación.')
      if (!isOpenRef.current || operationGeneration !== viewGenerationRef.current) return
      if (draftRevisions.current[submittedType] === submittedRevision) {
        setFormats(current => ({ ...current, [submittedType]: false }))
        setTextDrafts(current => ({ ...current, [submittedType]: '' }))
      }
      window.requestAnimationFrame(() => { if (policyRef.current.mutationMode !== 'read-only') composerTextareaRef.current?.focus() })
      if (onObservationChange) onObservationChange()
      else await fetchObservations()
    } catch (err) {
      console.error('Failed to add observation:', err)
      if (isOpenRef.current && operationGeneration === viewGenerationRef.current) {
        setActionError(err instanceof Error ? err.message : 'No se pudo guardar la observación.')
      }
    } finally {
      if (mutationRef.current === operation) mutationRef.current = null
      if (operationGeneration === viewGenerationRef.current) setSaving(false)
    }
  }

  const requestDelete = (obsId: string) => {
    if (!canMutate(true) || mutationRef.current?.generation === viewGenerationRef.current) return
    deleteReturnFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setActionError('')
    setPendingDeleteId(obsId)
  }

  const handleDelete = async (obsId: string) => {
    if (!canMutate(true) || mutationRef.current?.generation === viewGenerationRef.current) return
    const operationGeneration = viewGenerationRef.current
    const operation = { generation: operationGeneration }
    mutationRef.current = operation
    setSaving(true)
    const token = localStorage.getItem('token')
    try {
      const url = attendanceContext
        ? `/api/programs/${attendanceContext.programId}/sessions/${attendanceContext.sessionId}/participants/${attendanceContext.participantId}/attendance-observations/${obsId}`
        : `/api/interactions/${obsId}`
      const res = await fetch(url, {
        method: 'DELETE',
        headers: { Authorization: `Bearer ${token}` },
      })
      const data = await res.json()
      if (!res.ok || !data.success) throw new Error(data.error || 'No se pudo eliminar la observación.')
      if (!isOpenRef.current || operationGeneration !== viewGenerationRef.current) return
      setPendingDeleteId(null)
      if (onObservationChange) onObservationChange()
      else await fetchObservations()
    } catch (err) {
      console.error('Failed to delete observation:', err)
      if (isOpenRef.current && operationGeneration === viewGenerationRef.current) {
        setActionError(err instanceof Error ? err.message : 'No se pudo eliminar la observación.')
      }
    } finally {
      if (mutationRef.current === operation) mutationRef.current = null
      if (operationGeneration === viewGenerationRef.current) setSaving(false)
    }
  }

  if (!isOpen || typeof document === 'undefined') return null

  const hasFilters = mutationMode !== 'append-only' && !!(filterType || filterFrom || filterTo)

  const filtered = !hasFilters ? observations : observations.filter(obs => {
    if (filterType && obs.type !== filterType) return false
    if (filterFrom && new Date(obs.created_at) < new Date(filterFrom)) return false
    if (filterTo) {
      const to = new Date(filterTo)
      to.setDate(to.getDate() + 1)
      if (new Date(obs.created_at) >= to) return false
    }
    return true
  })

  const visible = filtered.slice(0, visibleCount)
  const hasMore = visibleCount < filtered.length

  const typeLabel = (t: string) =>
    t === 'note' ? 'Nota' : t === 'call' ? 'Llamada' : t === 'attendance' ? 'Asistencia' : t === 'whatsapp' ? 'WhatsApp' : t === 'email' ? 'Email' : t === 'meeting' ? 'Reunión' : t

  const typeStyle = (t: string) =>
    t === 'note' ? 'bg-amber-50 text-amber-700 border-amber-200/60'
    : t === 'call' ? 'bg-blue-50 text-blue-700 border-blue-200/60'
    : t === 'attendance' ? 'bg-emerald-50 text-emerald-700 border-emerald-200/60'
    : t === 'whatsapp' ? 'bg-green-50 text-green-700 border-green-200/60'
    : t === 'email' ? 'bg-purple-50 text-purple-700 border-purple-200/60'
    : 'bg-orange-50 text-orange-700 border-orange-200/60'

  return createPortal(
    <div className="app-viewport fixed inset-0 flex overflow-hidden overscroll-none bg-white [container-type:size]" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.dialog }} onClick={requestClose}>
      <div ref={modalRef} tabIndex={-1} role="dialog" aria-modal="true" aria-labelledby="observation-history-modal-title" className="flex h-full w-full min-w-0 flex-col overflow-hidden bg-white outline-none" onClick={(e) => e.stopPropagation()}>
        {/* Header */}
        <div className="flex items-center justify-between px-3 py-2 sm:px-5 sm:py-3 [@container(max-height:540px)]:py-1 border-b border-slate-100 bg-gradient-to-r from-slate-50 to-white shrink-0">
          <div className="flex min-w-0 flex-1 items-center gap-3">
            <div className="hidden h-8 w-8 shrink-0 rounded-lg bg-emerald-100 sm:flex items-center justify-center">
              <Clock className="w-4 h-4 text-emerald-600" />
            </div>
            <div className="min-w-0">
              <h2 id="observation-history-modal-title" className="text-sm font-semibold text-slate-900">{attendanceContext ? 'Observaciones de asistencia' : 'Historial de Observaciones'}</h2>
              <p className="truncate text-[11px] text-slate-500">{name || 'Sin nombre'}{!addingOnly && ` · ${observations.length} registro${observations.length === 1 ? '' : 's'}`}</p>
              {programId && !attendanceContext && <p className="mt-1 text-[11px] text-slate-500 [@container(max-height:540px)]:sr-only">Historial del contacto por origen. Las nuevas notas pertenecen a este programa.</p>}
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            {mutationMode !== 'read-only' && !addingOnly && <button
              type="button"
              onClick={() => { setComposerOpen(value => !value); setActionError('') }}
              aria-expanded={composerOpen}
              title={composerOpen ? 'Ocultar formulario' : 'Nueva observación'}
              className={`inline-flex h-11 w-11 items-center justify-center gap-2 rounded-xl text-sm font-semibold transition focus-visible:ring-2 focus-visible:ring-emerald-500 sm:w-auto sm:px-3 ${composerOpen ? 'border border-slate-200 bg-slate-50 text-slate-600' : 'bg-emerald-600 text-white hover:bg-emerald-700'}`}
            >
              {composerOpen ? <ChevronDown className="h-4 w-4 rotate-180" /> : <Plus className="h-4 w-4" />}
              <span className="sr-only sm:not-sr-only">{composerOpen ? 'Ocultar formulario' : 'Nueva observación'}</span>
            </button>}
            {mutationMode !== 'append-only' && <button
              type="button"
              onClick={() => setFiltersOpen(value => !value)}
              className={`inline-flex h-11 w-11 items-center justify-center rounded-xl transition-all sm:h-9 sm:w-9 ${filtersOpen || hasFilters ? 'text-emerald-600 bg-emerald-50 hover:bg-emerald-100' : 'text-slate-400 hover:text-slate-600 hover:bg-slate-100'}`}
              title="Filtrar observaciones"
              aria-label="Filtrar observaciones"
              aria-expanded={filtersOpen}
            >
              <SlidersHorizontal className="w-4 h-4" />
            </button>}
            <button type="button" onClick={requestClose} disabled={protectDraftOnClose && saving} className="inline-flex h-11 w-11 items-center justify-center rounded-xl text-slate-400 transition-all hover:bg-slate-100 hover:text-slate-600 disabled:opacity-40 sm:h-9 sm:w-9" title="Cerrar (Esc)" aria-label="Cerrar observaciones">
              <X className="w-4.5 h-4.5" />
            </button>
          </div>
        </div>

        {/* Filters are independent from the observation composer. */}
        {filtersOpen && mutationMode !== 'append-only' && (
          <div className="min-h-0 max-h-[min(25cqh,10rem)] overflow-y-auto overscroll-contain border-b border-slate-100 bg-slate-50/50 animate-in slide-in-from-top-2 duration-150">
            <div className="px-5 py-2.5 flex items-end gap-3 flex-wrap">
              {!attendanceContext && <div>
                <label className="text-[10px] text-slate-500 uppercase tracking-wider mb-0.5 block font-semibold">Tipo</label>
                <select value={filterType} onChange={(e) => setFilterType(e.target.value)} className="px-2.5 py-1 border border-slate-200 rounded-lg text-xs text-slate-700 focus:ring-2 focus:ring-emerald-500 focus:border-emerald-300 bg-white transition">
                  <option value="">Todos</option>
                  <option value="note">Nota</option>
                  <option value="call">Llamada</option>
                  <option value="attendance">Asistencia</option>
                  <option value="whatsapp">WhatsApp</option>
                  <option value="email">Email</option>
                  <option value="meeting">Reunión</option>
                </select>
              </div>}
              <div>
                <label className="text-[10px] text-slate-500 uppercase tracking-wider mb-0.5 block font-semibold">Desde</label>
                <OperationalDatePicker mode="date" label="Desde" value={filterFrom} onChange={setFilterFrom} showQuickValues={false} compact />
              </div>
              <div>
                <label className="text-[10px] text-slate-500 uppercase tracking-wider mb-0.5 block font-semibold">Hasta</label>
                <OperationalDatePicker mode="date" label="Hasta" value={filterTo} onChange={setFilterTo} showQuickValues={false} compact />
              </div>
              {hasFilters && (
                <button onClick={() => { setFilterType(''); setFilterFrom(''); setFilterTo('') }} className="px-2 py-1 text-[11px] text-slate-500 hover:text-red-600 hover:bg-red-50 flex items-center gap-1 transition rounded-lg">
                  <XCircle className="w-3 h-3" /> Limpiar
                </button>
              )}
            </div>
          </div>
        )}

        {composerOpen && mutationMode !== 'read-only' && (
          <div className="min-h-0 max-h-[65cqh] overflow-y-auto overscroll-contain animate-in border-b border-slate-100 bg-slate-50/50 slide-in-from-top-2 duration-150">
            <div className="px-5 py-2.5">
              <div className="flex items-center gap-1.5 mb-1.5">
                {!attendanceContext && allowedNewTypes.includes('note') && <button
                  type="button"
                  onClick={() => setNewType('note')}
                  className={`flex items-center gap-1 px-2 py-0.5 text-[11px] rounded-md transition font-medium ${
                    effectiveNewType === 'note' ? 'bg-yellow-100 text-yellow-700 ring-1 ring-yellow-300' : 'bg-slate-100 text-slate-500 hover:bg-slate-200'
                  }`}
                >
                  <FileText className="w-3 h-3" /> Nota
                </button>}
                {!attendanceContext && allowedNewTypes.includes('call') && <button
                  type="button"
                  onClick={() => setNewType('call')}
                  className={`flex items-center gap-1 px-2 py-0.5 text-[11px] rounded-md transition font-medium ${
                    effectiveNewType === 'call' ? 'bg-blue-100 text-blue-700 ring-1 ring-blue-300' : 'bg-slate-100 text-slate-500 hover:bg-slate-200'
                  }`}
                >
                  <Phone className="w-3 h-3" /> Llamada
                </button>}
              </div>
              <div className="flex gap-2">
                <ObservationEditor
                  formatted={formats[effectiveNewType]}
                  onFormatChange={setDraftFormat}
                  ref={composerTextareaRef}
                  value={newText}
                  onTextChange={setNewText}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && newText.trim() && !saving) {
                      e.preventDefault()
                      handleAdd()
                    }
                  }}
                  placeholder={attendanceContext ? 'Escribir observación de asistencia... (Ctrl+Enter)' : effectiveNewType === 'call' ? 'Resultado de llamada... (Ctrl+Enter)' : 'Escribir observación... (Ctrl+Enter)'}
                  rows={2}
                  className="min-w-0 w-full flex-1 px-3 py-1.5 border border-slate-200 rounded-lg focus:ring-2 focus:ring-emerald-500 text-sm text-slate-900 placeholder:text-slate-400 resize-none"
                />
                <button
                  type="button"
                  onClick={handleAdd}
                  disabled={!newText.trim() || saving}
                  className="sticky bottom-0 flex h-11 min-w-11 shrink-0 items-center justify-center gap-1.5 self-end rounded-lg bg-emerald-600 px-3 py-1.5 text-xs text-white transition hover:bg-emerald-700 disabled:opacity-50"
                >
                  {saving ? <div className="animate-spin rounded-full h-3 w-3 border-b-2 border-white" /> : <Plus className="hidden h-3 w-3 min-[390px]:block" />}
                  Agregar
                </button>
              </div>
              {actionError && <div role="alert" className="mt-2 flex items-start gap-2 rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700"><XCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" /><span>{actionError}</span></div>}
            </div>
          </div>
        )}

        {/* Active filters indicator (when filters are closed) */}
        {!filtersOpen && hasFilters && (
          <div className="px-5 py-1.5 border-b border-slate-100 bg-emerald-50/50 shrink-0 flex items-center gap-2">
            <Filter className="w-3 h-3 text-emerald-600" />
            <span className="text-[11px] text-emerald-700 font-medium">
              Filtros activos — {filtered.length} de {observations.length} registros
            </span>
            <button onClick={() => { setFilterType(''); setFilterFrom(''); setFilterTo('') }} className="ml-auto text-[11px] text-emerald-600 hover:text-red-600 transition">
              Limpiar
            </button>
          </div>
        )}

        {/* Content — observations list */}
        {!addingOnly && <div ref={scrollRef} onScroll={event => {
          if (!loading && !errorMessage) readingPosition.current = event.currentTarget.scrollTop
        }} className="min-h-[min(20cqh,5rem)] flex-1 overflow-y-auto overscroll-contain px-5 py-3">
          {loading ? (
            <div className="space-y-2 py-2" aria-label="Cargando observaciones">
              <div className="h-16 animate-pulse rounded-xl bg-slate-100" />
              <div className="h-16 animate-pulse rounded-xl bg-slate-100" />
              <div className="h-16 animate-pulse rounded-xl bg-slate-100" />
            </div>
          ) : errorMessage ? (
            <div className="flex min-h-48 items-center justify-center py-8 text-center">
              <div><XCircle className="mx-auto h-9 w-9 text-red-300" /><p className="mt-3 text-sm font-semibold text-slate-700">No se pudo cargar el historial</p><p className="mt-1 text-xs text-slate-500">{errorMessage}</p>{onRetry && <button type="button" onClick={onRetry} className="mt-4 min-h-11 rounded-xl border border-red-200 bg-white px-4 text-sm font-semibold text-red-700 hover:bg-red-50">Reintentar</button>}</div>
            </div>
          ) : filtered.length === 0 ? (
            <div className="text-center py-16">
              <FileText className="w-10 h-10 text-slate-200 mx-auto mb-3" />
              <p className="text-sm text-slate-400">No hay registros{hasFilters ? ' con los filtros seleccionados' : ''}</p>
              {!composerOpen && mutationMode !== 'read-only' && (
                <button type="button" onClick={() => setComposerOpen(true)} className="mt-3 min-h-11 rounded-xl px-3 text-xs font-medium text-emerald-600 hover:bg-emerald-50 hover:text-emerald-700">
                  + Agregar observación
                </button>
              )}
            </div>
          ) : (
            <div className="space-y-1.5">
              {visible.map((obs) => (
                <div key={obs.id} className="px-3.5 py-2.5 bg-white rounded-xl group relative border border-slate-100 hover:border-slate-200 hover:shadow-sm transition-all">
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex-1 min-w-0">
                      <div className="mb-1 flex flex-wrap items-center gap-x-2 gap-y-1">
                        <span className={`px-2 py-px text-[10px] rounded font-semibold tracking-wide border ${typeStyle(obs.type)}`}>
                          {typeLabel(obs.type)}
                        </span>
                        <span className="text-[11px] text-slate-400">{format(new Date(obs.created_at), "d MMM yyyy, HH:mm", { locale: es })}</span>
                        <span data-testid="observation-author" className="text-[10px] text-slate-500">
                          <span className="sm:hidden">Registrado por </span>
                          <span className="hidden sm:inline">· </span>
                          {obs.created_by_name || 'Autor no registrado'}
                        </span>
                        {kommoEnabled && obs.notes?.startsWith('(sinc)') && <span className="px-1.5 py-px bg-emerald-50 text-emerald-600 text-[9px] rounded-full font-medium border border-emerald-100">Kommo</span>}
                      </div>
                      <p className="text-sm text-slate-700 whitespace-pre-wrap break-words leading-relaxed"><ObservationText formatted={obs.formatted} text={obs.notes?.startsWith('(sinc) ') ? obs.notes.slice(7) : (obs.notes || '(sin contenido)')} /></p>
                      {(obs.source_label || programId) && <p className={`mt-1.5 flex items-center gap-1.5 text-[11px] font-medium ${obs.type === 'attendance' ? 'text-emerald-700' : 'text-slate-500'}`}><CalendarCheck2 className="h-3 w-3" />{obs.source_label || (obs.program_id ? obs.program_id === programId ? 'Este programa' : 'Otro programa' : obs.event_id ? obs.event_name ? `Evento: ${obs.event_name}` : 'Evento' : obs.lead_id ? 'Oportunidad' : 'Contacto · observación general')}</p>}
                    </div>
                    {mutationMode === 'manage' && (obs.type !== 'attendance' || attendanceContext) && <button disabled={saving} onClick={() => requestDelete(obs.id)} className="inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-300 transition-all hover:bg-red-50 hover:text-red-500 sm:h-7 sm:w-7 sm:opacity-0 sm:group-hover:opacity-100" title="Eliminar"><Trash2 className="w-3 h-3" /></button>}
                  </div>
                </div>
              ))}
              {/* Infinite scroll sentinel */}
              <div ref={sentinelRef} className="h-1" />
              {hasMore && (
                <div className="text-center py-2">
                  <div className="inline-flex items-center gap-2 text-[11px] text-slate-400">
                    <div className="animate-spin rounded-full h-3 w-3 border-b-2 border-slate-400" />
                    Cargando más...
                  </div>
                </div>
              )}
            </div>
          )}
        </div>}
      </div>
      {discardVisible && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 flex items-center justify-center bg-slate-950/50 p-4" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.confirmation }} onClick={event => event.stopPropagation()}>
          <div ref={discardDialogRef} tabIndex={-1} role="alertdialog" aria-modal="true" aria-label="Descartar observación pendiente" className="w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl outline-none">
            <h3 className="text-base font-bold text-slate-900">Observación sin guardar</h3>
            <p className="mt-2 text-sm text-slate-600">El texto todavía no se ha guardado. Puedes seguir escribiendo o descartarlo.</p>
            <div className="mt-4 flex flex-wrap justify-end gap-2"><button type="button" onClick={() => setDiscardRequested(false)} className="min-h-11 rounded-xl px-3 text-sm font-semibold text-slate-600">Seguir escribiendo</button><button type="button" onClick={() => { if (mutationRef.current?.generation === viewGenerationRef.current) return; setDiscardRequested(false); onClose() }} className="min-h-11 rounded-xl bg-red-600 px-4 text-sm font-semibold text-white">Descartar y cerrar</button></div>
          </div>
        </div>, document.body,
      )}
      {deleteConfirmationVisible && pendingDeleteId && typeof document !== 'undefined' && createPortal(
        <div className="fixed inset-0 flex items-center justify-center bg-slate-950/50 p-4" style={{ zIndex: OPERATIONAL_OVERLAY_LAYERS.confirmation }} onClick={event => event.stopPropagation()}>
          <div ref={deleteDialogRef} tabIndex={-1} role="alertdialog" aria-modal="true" aria-label="Eliminar observación" className="w-full max-w-sm rounded-2xl border border-slate-200 bg-white p-5 shadow-2xl outline-none">
            <h3 className="text-base font-bold text-slate-900">Eliminar observación</h3>
            <p className="mt-2 text-sm text-slate-600">Esta observación se eliminará de su historial. Esta acción no se puede deshacer.</p>
            {actionError && <p role="alert" className="mt-3 text-sm text-red-700">{actionError}</p>}
            <div className="mt-4 flex justify-end gap-2"><button type="button" disabled={saving} onClick={() => setPendingDeleteId(null)} className="min-h-11 rounded-xl px-3 text-sm font-semibold text-slate-600 disabled:opacity-50">Cancelar</button><button type="button" disabled={saving} onClick={() => void handleDelete(pendingDeleteId)} className="min-h-11 rounded-xl bg-red-600 px-4 text-sm font-semibold text-white disabled:opacity-50">{saving ? 'Eliminando…' : 'Eliminar observación'}</button></div>
          </div>
        </div>, document.body,
      )}
    </div>, document.body,
  )
}
