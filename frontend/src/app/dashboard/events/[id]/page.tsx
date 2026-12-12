'use client'

import type { ContactDetailSurfaceHandle } from '@/components/contact-details/ContactDetailSurface'

import { useEffect, useState, useCallback, useMemo, useRef, memo } from 'react'
import { useParams, useRouter, useSearchParams } from 'next/navigation'
import OperationalDatePicker from '@/components/operational-date/OperationalDatePicker'
import {
  ArrowLeft, Bot, Users, UserPlus, Search, Phone, MessageSquare, Mail,
  CheckCircle2, Clock, GripVertical, List, LayoutGrid, X, Plus, Trash2,
  Filter, Send, Maximize2, CalendarDays, Download,
  FileSpreadsheet, FileText, FileDown, Loader2, StickyNote,
  Tag, CheckSquare, XCircle, Code, AlertCircle, AlertTriangle, BookOpen, Camera, Edit3,
  ChevronRight, PenLine, Settings, Lock, ShieldBan,
  MoreHorizontal, ChevronDown, RefreshCw, Copy, ArrowUp, ArrowDown
} from 'lucide-react'
import { format, formatDistanceToNow } from 'date-fns'
import { es } from 'date-fns/locale'
import { useVirtualizer } from '@tanstack/react-virtual'
import CreateCampaignModal, { CampaignFormResult } from '@/components/CreateCampaignModal'
import type { SelectedPerson } from '@/components/ContactSelector'
import { eventResourceFailure, isEventResourceAbort, loadEventResource, type EventResourceError } from '@/components/events/eventResource'
import { reconcileEventStageFilters, reconcileEventStageIdentity } from '@/components/events/eventStageReconciliation'
import type { EventConfigurationSection } from '@/components/events/eventConfiguration'
import type { EventBotInterest } from '@/components/events/eventBotProfile'
import { interestCardId, interestLanes, laneColors, laneName, useEventInterestBoard, virtualLaneId, type EventInterestBoard } from '@/components/events/useEventInterestBoard'
import EventInterestCard, { InterestLink } from '@/components/events/EventInterestCard'
import EventInterestDetail from '@/components/events/EventInterestDetail'
import EventConfigurationWindow from '@/components/events/EventConfigurationWindow'
import EventContactPicker from '@/components/events/EventContactPicker'
import EventLogbooksWorkspace from '@/components/events/EventLogbooksWorkspace'
import ChatPanel from '@/components/chat/ChatPanel'
import WhatsAppDevicePicker from '@/components/WhatsAppDevicePicker'
import ContactDetailSurface from '@/components/contact-details/ContactDetailSurface'
import OperationalWindowShell from '@/components/operational-window/OperationalWindowShell'
import CrmDetailWorkspace from '@/components/crm-detail/CrmDetailWorkspace'
import EventParticipantContextPanel from '@/components/crm-detail/EventParticipantContextPanel'
import DetachedEventParticipantDetail, { type DetachedParticipantPatch } from '@/components/crm-detail/DetachedEventParticipantDetail'
import ScopedActivityPanel from '@/components/crm-detail/ScopedActivityPanel'
import RelatedTasksPanel from '@/components/task-work/RelatedTasksPanel'
import useCrmPipelineCardDrag from '@/components/crm-detail/useCrmPipelineCardDrag'
import CrmPipelineDndContext, { useCrmPipelineStageDrop } from '@/components/crm-detail/CrmPipelineDndContext'
import { CRM_PIPELINE_UNASSIGNED_STAGE_ID, moveCrmPipelineItems, reconcileCrmPipelineCanonicalItem } from '@/components/crm-detail/crmPipelineDrag'
import useCrmWindowStorageScope from '@/components/crm-detail/useCrmWindowStorageScope'
import { crmMessageTemporaryMode } from '@/components/crm-detail/crmMessageWorkflow'
import useWhatsAppChatLauncher from '@/hooks/useWhatsAppChatLauncher'
import { useAccessibleDialog } from '@/components/pipelines/useAccessibleDialog'
import ObservationHistoryModal from '@/components/ObservationHistoryModal'
import FormulaEditor from '@/components/FormulaEditor'
import type { ContactProfileContact } from '@/types/contact-profile'
import { exportToExcel, exportToCSV } from '@/utils/eventExport'
import { generateWordReport, type ReportStyle, type DetailLevel } from '@/utils/eventWordReport'
import { subscribeWebSocket } from '@/lib/api'
import { useKanbanPan } from '@/lib/useKanbanPan'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { useContainerWidth } from '@/components/responsive/useContainerWidth'
import { isEventContextReadOnly } from '../eventForm'

const getToken = () => typeof window !== 'undefined' ? localStorage.getItem('token') || '' : ''

// ─── Date Filter Presets (Event Participants) ────────────────────────────────
const PARTICIPANT_DATE_PRESETS = [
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

const PARTICIPANT_DATE_FIELDS = [
  { key: 'created_at', label: 'Creación' },
  { key: 'updated_at', label: 'Modificación' },
  { key: 'invited_at', label: 'Invitación' },
  { key: 'confirmed_at', label: 'Confirmación' },
  { key: 'attended_at', label: 'Asistencia' },
] as const

const STAGE_COLOR_OPTIONS = ['#3b82f6', '#10b981', '#f59e0b', '#ef4444', '#8b5cf6', '#6366f1', '#14b8a6', '#64748b']

function resolveParticipantDatePreset(preset: string, customFrom?: string, customTo?: string): { from: string; to: string } | null {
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
// ─── Interfaces ──────────────────────────────────────────────────────────────
interface Event {
  id: string; name: string; description?: string; event_date?: string; event_end?: string
  location?: string; status: string; color: string; total_participants: number
  participant_counts?: Record<string, number>
  pipeline_id?: string; pipeline_name?: string
  tag_formula?: string; tag_formula_type?: string; tag_formula_mode?: string
  has_membership_rules?: boolean
}

interface TagItem {
  id: string; account_id: string; name: string; color: string; created_at: string
}

interface Participant {
  id: string; event_id: string; contact_id?: string; name: string
  last_name?: string; short_name?: string; phone?: string; email?: string
  age?: number; status: string; notes?: string; dni?: string; birth_date?: string
  company?: string; address?: string; distrito?: string; ocupacion?: string
  stage_id?: string | null; stage_name?: string | null; stage_color?: string | null
  next_action?: string; next_action_date?: string; invited_at?: string
  confirmed_at?: string; attended_at?: string; last_interaction?: string
  tags?: TagItem[]
  duplicate_contact?: boolean
  is_archived?: boolean
  is_blocked?: boolean
  auto_tag_sync?: boolean
  membership_state?: string
  membership_source?: string
  membership_reason?: string
  membership_changed_at?: string
  active_lead_count?: number
  related_leads?: RelatedLeadSummary[]
}

interface RelatedLeadSummary {
  id: string
  title: string
  status: string
  pipeline_id?: string
  pipeline_name?: string
  stage_id?: string
  stage_name?: string
  stage_color?: string
  is_archived: boolean
  updated_at: string
}

interface PipelineStage {
  id: string; pipeline_id: string; name: string; color: string; position: number
  participant_count?: number
}

interface DraftStage {
  id: string
  pipeline_id: string
  name: string
  color: string
  position: number
  total_count: number
  isNew?: boolean
  clientId?: string
  isDeleted?: boolean
}

interface DraftStageDeletion {
  stageId: string
  stageName: string
  totalCount: number
  moveToStageId: string
}

interface Observation {
  id: string; contact_id: string | null; lead_id: string | null; type: string
  direction: string | null; outcome: string | null; notes: string | null
  created_by_name: string | null; created_at: string
}

interface MembershipHistoryEntry {
  id: string
  action: string
  participant_id?: string
  contact_id?: string
  actor_type: string
  actor_user_id?: string
  source: string
  rule_revision: number
  before_state: Record<string, unknown>
  after_state: Record<string, unknown>
  metadata: Record<string, unknown>
  created_at: string
}

interface StageData {
  id: string; pipeline_id: string; name: string; color: string; position: number
  total_count: number; participants: Participant[]; has_more: boolean
}

interface TagInfo { name: string; color: string; count: number }

interface Device {
  id: string; name: string; phone?: string | null; phone_number?: string; jid?: string | null; status: string
}

// ─── Helpers ─────────────────────────────────────────────────────────────────
function hexToRgb(hex: string) {
  const r = parseInt(hex.slice(1, 3), 16), g = parseInt(hex.slice(3, 5), 16), b = parseInt(hex.slice(5, 7), 16)
  return { r, g, b }
}
function hexBgLight(hex: string) { const { r, g, b } = hexToRgb(hex); return `rgba(${r},${g},${b},0.08)` }

function mergeContactProfileIntoParticipant(participant: Participant, contact: ContactProfileContact): Participant {
  if (participant.contact_id !== contact.id) return participant
  return {
    ...participant,
    name: contact.custom_name || contact.name || contact.push_name || contact.short_name || contact.phone || 'Sin nombre',
    last_name: contact.last_name || undefined,
    short_name: contact.short_name || undefined,
    phone: contact.phone || undefined,
    email: contact.email || undefined,
    age: contact.age || undefined,
    dni: contact.dni || undefined,
    birth_date: contact.birth_date || undefined,
    company: contact.company || undefined,
    address: contact.address || undefined,
    distrito: contact.distrito || undefined,
    ocupacion: contact.ocupacion || undefined,
    tags: contact.structured_tags.map(tag => ({ ...tag, created_at: '' })),
  }
}

// ─── Memoized ParticipantCard ────────────────────────────────────────────────
interface ParticipantCardProps {
  participant: Participant
  interest?: EventBotInterest
  openInterest: (row: EventBotInterest) => void
  isSelected: boolean
  isDetailActive: boolean
  isDragged: boolean
  selectionMode: boolean
  canDrag?: boolean
  canDelete?: boolean
  onToggleSelection: (id: string) => void
  onOpenDetail: (p: Participant) => void
  onDelete: (id: string) => void
  onAccessibleDrop: (id: string, stageId: string, operationId?: string) => void
  selectedCount: number
  stageOptions: Array<{ id: string; name: string }>
  onStageChange: (id: string, stageId: string) => void
  compactLayout: boolean
}

const ParticipantCard = memo(function ParticipantCard({
  participant: p, interest, openInterest, isSelected, isDetailActive, isDragged, selectionMode,
  canDrag = true,
  canDelete = true,
  onToggleSelection, onOpenDetail, onDelete, onAccessibleDrop, selectedCount,
  stageOptions, onStageChange, compactLayout,
}: ParticipantCardProps) {
  const accessibleDrag = useCrmPipelineCardDrag({
    entityId: p.id,
    label: p.name || 'Participante',
    count: isSelected && selectedCount > 1 ? selectedCount : 1,
    currentStageId: p.stage_id || CRM_PIPELINE_UNASSIGNED_STAGE_ID,
    stages: stageOptions,
    disabled: !canDrag || (selectionMode && !isSelected),
    singular: 'participante',
    plural: 'participantes',
    onCommit: (stageId, operationId) => onAccessibleDrop(p.id, stageId, operationId),
  })
  return (
    <div
      ref={accessibleDrag.setNodeRef}
      data-crm-pipeline-card={p.id}
      data-crm-pipeline-label={p.name || 'Participante'}
      data-crm-selected={isSelected ? 'true' : 'false'}
      className={`w-full min-w-0 max-w-full bg-white p-3 rounded-xl shadow-sm border hover:shadow-md transition cursor-pointer ${
        isSelected ? 'border-emerald-500 ring-2 ring-emerald-100'
        : isDetailActive ? 'border-emerald-400 ring-2 ring-emerald-200 bg-emerald-50/50'
        : 'border-slate-100'
      } ${isDragged || accessibleDrag.isDragging ? 'opacity-[0.22]' : ''}`}
      onClick={() => { selectionMode ? onToggleSelection(p.id) : onOpenDetail(p) }}
    >
      <span id={`participant-drag-help-${p.id}`} className="sr-only" aria-live="polite">{accessibleDrag.instructions}</span>
      {accessibleDrag.overlay}
      <div className="group flex min-w-0 items-start justify-between gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          {canDrag && (!selectionMode || isSelected) && <button ref={accessibleDrag.setActivatorNodeRef} {...accessibleDrag.listeners} {...accessibleDrag.attributes} type="button" data-no-crm-drag onClick={event => event.stopPropagation()} aria-label={`Mover ${p.name || 'participante'}`} className="inline-flex h-8 w-7 shrink-0 touch-none items-center justify-center rounded-lg text-slate-300 transition hover:bg-emerald-50 hover:text-emerald-600 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 active:cursor-grabbing"><GripVertical className="h-4 w-4" /></button>}
          {selectionMode ? (
            <button onClick={(e) => { e.stopPropagation(); onToggleSelection(p.id) }} className={`p-0.5 ${compactLayout ? 'min-h-11 min-w-11 flex items-center justify-center' : ''}`} aria-label={isSelected ? 'Quitar participante de la selección' : 'Seleccionar participante'}>
              {isSelected ? <CheckCircle2 className="w-4 h-4 text-emerald-600" /> : <div className="w-4 h-4 rounded border-2 border-slate-300" />}
            </button>
          ) : (
            <div className="w-7 h-7 bg-emerald-50 rounded-full flex items-center justify-center">
              <span className="text-emerald-700 text-xs font-semibold">{(p.name || '?').charAt(0).toUpperCase()}</span>
            </div>
          )}
          <p className="min-w-0 max-w-full flex-1 truncate text-[13px] font-medium text-slate-900">
            {p.name || 'Sin nombre'} {p.last_name || ''}
          </p>
          {p.duplicate_contact && (
            <span title="Este contacto aparece más de una vez en el evento" className="ml-1 text-amber-500">
              <AlertTriangle className="w-3.5 h-3.5" />
            </span>
          )}
        </div>
        {!selectionMode && canDelete && (
          <button
            onClick={(e) => { e.stopPropagation(); onDelete(p.id) }}
            className={`p-1 text-slate-300 hover:text-red-500 transition-opacity ${compactLayout ? 'opacity-100 min-h-11 min-w-11 flex items-center justify-center' : 'opacity-0 group-hover:opacity-100'}`}
            aria-label="Sacar participante del evento"
          >
            <Trash2 className="w-3.5 h-3.5" />
          </button>
        )}
      </div>
      {p.short_name && <p className="text-[11px] text-slate-400 italic mt-0.5 ml-9">{p.short_name}</p>}
      {p.phone && (
        <div className="mt-1.5 flex min-w-0 items-center gap-1.5 text-xs text-slate-500"><Phone className="h-3 w-3 shrink-0" /><span className="truncate">{p.phone}</span></div>
      )}
      {p.email && (
        <div className="flex items-center gap-1.5 mt-1 text-xs text-slate-500"><Mail className="w-3 h-3" /><span className="truncate max-w-[180px]">{p.email}</span></div>
      )}
      {p.tags && p.tags.length > 0 && (
        <div className="flex flex-wrap gap-1 mt-2">
          {p.tags.slice(0, 3).map(tag => (
            <span key={tag.id} className="px-1.5 py-0.5 text-[10px] rounded-full text-white font-medium" style={{ backgroundColor: tag.color || '#6b7280' }}>{tag.name}</span>
          ))}
          {p.tags.length > 3 && <span className="px-1.5 py-0.5 text-slate-400 text-[10px]">+{p.tags.length - 3}</span>}
        </div>
      )}
      {interest && !selectionMode && <InterestLink row={interest} open={openInterest} />}
      {p.next_action && (
        <div className="flex items-center gap-1 mt-2 text-[11px] text-amber-600">
          <Clock className="w-3 h-3" /><span className="truncate">{p.next_action}</span>
        </div>
      )}
      {compactLayout && !selectionMode && canDrag && stageOptions.length > 0 && (
        <label
          className="mt-3 block text-[11px] font-medium text-slate-500"
          onClick={(event) => event.stopPropagation()}
        >
          Mover a etapa
          <select
            value={p.stage_id || CRM_PIPELINE_UNASSIGNED_STAGE_ID}
            onChange={(event) => {
              event.stopPropagation()
              if (event.target.value && event.target.value !== p.stage_id) onStageChange(p.id, event.target.value)
            }}
            onClick={(event) => event.stopPropagation()}
            className="mt-1 min-h-11 w-full rounded-lg border border-slate-200 bg-white px-3 text-base text-slate-700 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500/30"
            aria-label={`Mover a etapa a ${p.name || 'participante'}`}
          >
            <option value={CRM_PIPELINE_UNASSIGNED_STAGE_ID}>Sin etapa</option>
            {stageOptions.map(stage => <option key={stage.id} value={stage.id}>{stage.name}</option>)}
          </select>
        </label>
      )}
    </div>
  )
})

// ─── Virtualized Kanban Column ───────────────────────────────────────────────
interface VirtualColumnProps {
  board: EventInterestBoard
  openInterest: (row: EventBotInterest) => void
  canManageInterest: boolean
  acceptsInterestDrop?: boolean
  column: { id: string; name: string; color: string; participants: Participant[] }
  totalCount: number; hasMore: boolean; loadingMore: boolean
  onLoadMore: () => void
  selectedIds: Set<string>; detailParticipantId: string | null
  draggedId: string | null; dragOverColumn: string | null; selectionMode: boolean
  onToggleSelection: (id: string) => void; onOpenDetail: (p: Participant) => void
  onDelete: (id: string) => void
  onAccessibleDrop: (id: string, stageId: string, operationId?: string) => void
  onRenameStage?: (stageId: string, newName: string) => void
  onColorStage?: (stageId: string, color: string) => void
  onDeleteStage?: (stageId: string, stageName: string, totalCount: number) => void
  canManageStage?: boolean
  canDragParticipants?: boolean
  stageEditMode?: boolean
  onStageDragStart?: (stageId: string) => void
  onStageDrop?: (stageId: string) => void
  isStageDragging?: boolean
  stageOptions: Array<{ id: string; name: string }>
  onParticipantStageChange: (id: string, stageId: string) => void
  compactLayout: boolean
}

const VirtualKanbanColumn = memo(function VirtualKanbanColumn({
  board, openInterest, canManageInterest, acceptsInterestDrop,
  column, totalCount, hasMore, loadingMore, onLoadMore,
  selectedIds, detailParticipantId, draggedId, dragOverColumn, selectionMode,
  onToggleSelection, onOpenDetail, onDelete, onAccessibleDrop,
  onRenameStage, onColorStage, onDeleteStage, canManageStage = false, canDragParticipants = true,
  stageEditMode = false, onStageDragStart, onStageDrop, isStageDragging = false,
  stageOptions, onParticipantStageChange, compactLayout,
}: VirtualColumnProps) {
  const parentRef = useRef<HTMLDivElement | null>(null)
  const lane = board.columns.get(column.id)
  const virtualLane = column.id.startsWith('interest:')
  const acceptsDrop = virtualLane ? Boolean(acceptsInterestDrop) : canDragParticipants
  const stageDrop = useCrmPipelineStageDrop(column.id, !acceptsDrop || stageEditMode)
  const interestCount = lane?.total || 0
  const interests = lane?.rows || []
  const loadButton = interests.length < interestCount
  const firstParticipant = interests.length + Number(loadButton)
  const [editingName, setEditingName] = useState(false)
  const [editName, setEditName] = useState(column.name)
  const editInputRef = useRef<HTMLInputElement>(null)
  const virtualizer = useVirtualizer({
    count: firstParticipant + column.participants.length,
    getScrollElement: () => parentRef.current,
    estimateSize: () => 140,
    overscan: 5,
    measureElement: (el) => el?.getBoundingClientRect().height || 140,
    getItemKey: index => index < interests.length ? interestCardId(interests[index])
      : index < firstParticipant ? 'more-interests' : column.participants[index - firstParticipant].id,
  })

  useEffect(() => {
    const el = parentRef.current
    if (!el || !hasMore || loadingMore) return
    const handleScroll = () => {
      const { scrollTop, scrollHeight, clientHeight } = el
      if (scrollHeight - scrollTop - clientHeight < 300) onLoadMore()
    }
    el.addEventListener('scroll', handleScroll, { passive: true })
    return () => el.removeEventListener('scroll', handleScroll)
  }, [hasMore, loadingMore, onLoadMore])

  useEffect(() => {
    setEditName(column.name)
  }, [column.name])

  return (
    <div
      className={`w-[272px] flex-shrink-0 flex flex-col transition ${isStageDragging ? 'opacity-60' : ''}`}
      style={{ maxHeight: '100%' }}
      draggable={stageEditMode && Boolean(onStageDragStart)}
      onDragStart={(e) => {
        if (!stageEditMode || !onStageDragStart) return
        e.dataTransfer.effectAllowed = 'move'
        e.dataTransfer.setData('application/x-event-stage', column.id)
        onStageDragStart(column.id)
      }}
      onDragOver={(e) => {
        if (!stageEditMode || !onStageDrop) return
        e.preventDefault()
        e.dataTransfer.dropEffect = 'move'
      }}
      onDrop={(e) => {
        if (!stageEditMode || !onStageDrop) return
        e.preventDefault()
        onStageDrop(column.id)
      }}
    >
      <div
        className="px-3 py-2.5 rounded-t-xl sticky top-0 z-10 shrink-0"
        style={{ background: `linear-gradient(135deg, ${column.color}30, ${column.color}18)`, borderBottom: `3px solid ${column.color}`, boxShadow: `0 2px 8px ${column.color}20` }}
      >
        <div className="flex items-center justify-between gap-2">
          {editingName ? (
            <input
              ref={editInputRef}
              value={editName}
              onChange={e => setEditName(e.target.value)}
              onBlur={() => { if (editName.trim() && editName.trim() !== column.name && onRenameStage) { onRenameStage(column.id, editName.trim()) } setEditingName(false) }}
              onKeyDown={e => { if (e.key === 'Enter') { e.currentTarget.blur() } else if (e.key === 'Escape') { setEditName(column.name); setEditingName(false) } }}
              className="text-sm font-bold tracking-wide uppercase text-slate-800 bg-white/60 border border-slate-300 rounded px-1.5 py-0.5 w-full focus:ring-2 focus:ring-emerald-500 focus:border-transparent outline-none"
              autoFocus
            />
          ) : (
            <div className="flex items-center gap-1.5 min-w-0">
              {stageEditMode && <GripVertical className="w-3.5 h-3.5 text-slate-400 shrink-0 cursor-grab" />}
              <span
                className={`text-sm font-bold tracking-wide uppercase text-slate-800 truncate ${canManageStage ? 'cursor-pointer hover:text-emerald-700 transition-colors' : ''}`}
                onDoubleClick={() => { if (canManageStage) { setEditName(column.name); setEditingName(true); setTimeout(() => editInputRef.current?.select(), 50) } }}
                title={canManageStage ? 'Doble clic para editar' : undefined}
              >{column.name}</span>
            </div>
          )}
          <div className="flex items-center gap-1.5 shrink-0">
            {column.participants.length + interests.length < totalCount + interestCount && (
              <span className="text-[10px] text-slate-500 font-medium tabular-nums">{column.participants.length + interests.length}/</span>
            )}
            <span className="text-xs px-2 py-0.5 rounded-full font-bold text-white tabular-nums" style={{ backgroundColor: column.color }}>{totalCount + interestCount}</span>
            {canManageStage && onDeleteStage && (
              <button
                onClick={() => onDeleteStage(column.id, column.name, totalCount)}
                className="p-1 rounded-md text-slate-400 hover:text-red-600 hover:bg-white/70 transition-colors"
                title="Eliminar etapa"
              >
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            )}
          </div>
        </div>
        {(totalCount + interestCount) > 0 && board.columns.size > 0 && <p className="mt-1 text-[11px] font-medium text-slate-700">
          {totalCount > 0 && totalCount + (totalCount === 1 ? ' participante' : ' participantes')}
          {totalCount > 0 && interestCount > 0 && ' · '}
          {interestCount > 0 && interestCount + (interestCount === 1 ? ' consulta sin reserva' : ' consultas sin reserva')}
        </p>}
      </div>
      {stageEditMode && canManageStage && (
        <div className="px-3 py-2 bg-white border-x border-slate-100 flex items-center gap-1.5">
          {STAGE_COLOR_OPTIONS.map(color => (
            <button
              key={color}
              type="button"
              onClick={() => onColorStage?.(column.id, color)}
              className={`w-5 h-5 rounded-full border transition ${column.color === color ? 'border-slate-900 scale-110' : 'border-white hover:scale-105'}`}
              style={{ backgroundColor: color }}
              title={color}
            />
          ))}
        </div>
      )}
      <div
        ref={node => { parentRef.current = node; stageDrop.setNodeRef(node) }}
        data-crm-pipeline-stage={column.id}
        className={`relative bg-slate-50/80 p-2 flex-1 overflow-y-auto kanban-col-scroll transition-colors ${
          acceptsDrop && (stageDrop.isOver || dragOverColumn === column.id) ? 'ring-2 ring-inset' : ''
        }`}
        style={{ minHeight: 200, backgroundColor: stageDrop.isOver ? `${column.color}12` : undefined, '--tw-ring-color': `${column.color}99` } as React.CSSProperties}
      >
        <div style={{ height: virtualizer.getTotalSize(), position: 'relative', width: '100%' }}>
          {virtualizer.getVirtualItems().map((vi) => {
            const itemStyle = { position: 'absolute' as const, top: 0, left: 0, width: '100%', transform: 'translateY(' + vi.start + 'px)' }
            if (vi.index < firstParticipant) {
              const row = interests[vi.index]
              return <div key={vi.key} ref={virtualizer.measureElement} data-index={vi.index} className="pb-2" style={itemStyle}>
                {row ? <EventInterestCard row={row} selected={detailParticipantId === interestCardId(row)} open={openInterest} stages={stageOptions}
                  canDrag={canManageInterest && !board.changing} change={board.change} />
                  : <button type="button" disabled={Boolean(board.more) || board.loading} className="min-h-11 w-full rounded-xl border border-slate-200 bg-white text-xs font-semibold text-emerald-800 hover:bg-emerald-50 disabled:opacity-50" onClick={() => { void board.loadMore(column.id) }}>
                    {board.more === column.id ? 'Cargando…' : 'Ver más consultas (' + (interestCount - interests.length) + ')'}
                  </button>}
              </div>
            }
            const p = column.participants[vi.index - firstParticipant]
            return (
              <div key={p.id} ref={virtualizer.measureElement} data-index={vi.index} style={itemStyle}>
                <div className="pb-2">
                  <ParticipantCard
                    participant={p}
                    interest={board.forParticipant(p)}
                    openInterest={openInterest}
                    isSelected={selectedIds.has(p.id)}
                    isDetailActive={detailParticipantId === p.id}
                    isDragged={draggedId === p.id}
                    selectionMode={selectionMode}
                    onToggleSelection={onToggleSelection}
                    onOpenDetail={onOpenDetail}
                    onDelete={onDelete}
                    onAccessibleDrop={onAccessibleDrop}
                    selectedCount={selectedIds.size}
                    canDrag={canDragParticipants}
                    canDelete={canDragParticipants}
                    stageOptions={stageOptions}
                    onStageChange={onParticipantStageChange}
                    compactLayout={compactLayout}
                  />
                </div>
              </div>
            )
          })}
        </div>
        {loadingMore && (
          <div className="flex items-center justify-center py-3">
            <div className="animate-spin rounded-full h-5 w-5 border-2 border-slate-200 border-t-emerald-500" />
          </div>
        )}
        {!hasMore && column.participants.length > 0 && column.participants.length >= totalCount && totalCount > 50 && (
          <p className="text-center text-[10px] text-slate-400 py-2">Todos cargados</p>
        )}
      </div>
    </div>
  )
})

// ─── Main Page ───────────────────────────────────────────────────────────────
export default function EventDetailPage() {
  const params = useParams()
  const router = useRouter()
  const searchParams = useSearchParams()
  const { ref: pageRef, width: pageWidth } = useContainerWidth<HTMLDivElement>()
  const eventId = params.id as string
  const crmWindowStorageScope = useCrmWindowStorageScope('events')
  const folderParam = searchParams.get('folder')

  // Core data
  const [event, setEvent] = useState<Event | null>(null)
  const [stageData, setStageData] = useState<StageData[]>([])
  const [unassignedData, setUnassignedData] = useState<{ total_count: number; participants: Participant[]; has_more: boolean }>({ total_count: 0, participants: [], has_more: false })
  const [allTags, setAllTags] = useState<TagInfo[]>([])
  const [pipelineStages, setPipelineStages] = useState<PipelineStage[]>([])
  const [loading, setLoading] = useState(true)
  const [loadingMoreStages, setLoadingMoreStages] = useState<Set<string>>(new Set())
  const participantRequestRef = useRef(0)
  const participantAbortRef = useRef<AbortController | null>(null)
  const participantGenerationRef = useRef(0)
  const stageAbortRefs = useRef<Map<string, AbortController>>(new Map())

  // UI state
  const [viewMode, setViewMode] = useState<'kanban' | 'list' | 'logbook'>(searchParams.get('view') === 'logbook' ? 'logbook' : 'kanban')
  const [searchQuery, setSearchQuery] = useState('')
  const [debouncedSearch, setDebouncedSearch] = useDebouncedValue(searchQuery)
  const [showFilterDropdown, setShowFilterDropdown] = useState(false)
  const [filterStageIds, setFilterStageIds] = useState<Set<string>>(new Set())
  const [filterTagNames, setFilterTagNames] = useState<Set<string>>(new Set())
  const [excludeFilterTagNames, setExcludeFilterTagNames] = useState<Set<string>>(new Set())
  const [tagFilterMode, setTagFilterMode] = useState<'OR' | 'AND'>('OR')
  const [filterHasPhone, setFilterHasPhone] = useState(false)
  // Formula filter
  const [tagSearchQuery, setTagSearchQuery] = useState('')
  const [debouncedTagSearchQuery, setDebouncedTagSearchQuery] = useDebouncedValue(tagSearchQuery)
  const [pFormulaType, setPFormulaType] = useState<'simple' | 'advanced'>('simple')
  const [pFormulaText, setPFormulaText] = useState('')
  const [pFormulaIsValid, setPFormulaIsValid] = useState(true)
  const [appliedFormulaType, setAppliedFormulaType] = useState<'simple' | 'advanced'>('simple')
  const [appliedFormulaText, setAppliedFormulaText] = useState('')
  // Date filter
  const [filterDateField, setFilterDateField] = useState<string>('created_at')
  const [filterDatePreset, setFilterDatePreset] = useState('')
  const [filterDateFrom, setFilterDateFrom] = useState('')
  const [filterDateTo, setFilterDateTo] = useState('')

  // Selection & drag
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set())
  const [selectionMode, setSelectionMode] = useState(false)
  const [bulkMoving, setBulkMoving] = useState(false)
  const [draggedId, setDraggedId] = useState<string | null>(null)
  const [dragOverColumn, setDragOverColumn] = useState<string | null>(null)

  // Detail panel
  const [showDetailPanel, setShowDetailPanel] = useState(false)
  const contactDetailRef = useRef<ContactDetailSurfaceHandle>(null)
  const detachedDirtyRef = useRef(false)
  const reportDetachedDirty = useCallback((dirty: boolean) => { detachedDirtyRef.current = dirty }, [])
  const canLeaveDetail = useCallback(() => {
    if (contactDetailRef.current && !contactDetailRef.current.canClose()) return false
    return !detachedDirtyRef.current || window.confirm('Hay cambios del contacto sin guardar. ¿Deseas cerrar y descartarlos?')
  }, [])
  const [detailInterest, setDetailInterest] = useState<EventBotInterest | null>(null)
  const [detailParticipant, setDetailParticipant] = useState<Participant | null>(null)
  const [detailParticipantLoading, setDetailParticipantLoading] = useState(false)
  const [detailParticipantError, setDetailParticipantError] = useState('')
  const detailParticipantRequestRef = useRef(0)
  const [showMembershipHistory, setShowMembershipHistory] = useState(false)
  const [membershipHistory, setMembershipHistory] = useState<MembershipHistoryEntry[]>([])
  const [membershipHistoryLoading, setMembershipHistoryLoading] = useState(false)

  // Track own stage changes to avoid WebSocket refetch race condition
  const ownStageChangeRef = useRef(false)
  const ownStageTimerRef = useRef<NodeJS.Timeout | null>(null)
  const ownStageOperationIdsRef = useRef(new Set<string>())

  // WhatsApp inline chat
  const [devices, setDevices] = useState<Device[]>([])
  const whatsappChat = useWhatsAppChatLauncher({
    sessionKey: detailInterest ? interestCardId(detailInterest) : detailParticipant?.id || null,
    contactId: detailInterest?.contact_id || detailParticipant?.contact_id || null,
  })
  const showInlineChat = whatsappChat.chatOpen
  const showDeviceSelector = whatsappChat.showDeviceSelector
  const inlineChatId = whatsappChat.chat?.id || ''
  const inlineChatDeviceId = whatsappChat.device?.id || whatsappChat.chat?.device_id || ''
  const resetInlineChatState = whatsappChat.reset
  const closeInlineChatAndRestoreFocus = whatsappChat.close

  // Add participant
  const [showAddModal, setShowAddModal] = useState(false)
  const [inspectingPickedParticipant,setInspectingPickedParticipant] = useState(false)
  const [addTab, setAddTab] = useState<'search' | 'manual'>('search')
  const [manualForm, setManualForm] = useState({ name: '', last_name: '', short_name: '', phone: '', email: '', age: '' })
  const [addingParticipant, setAddingParticipant] = useState(false)
  const [addParticipantError, setAddParticipantError] = useState('')
  const [participantCandidatesRevision, setParticipantCandidatesRevision] = useState(0)
  const manualContactDialogRef = useRef<HTMLDivElement>(null)
  const manualContactNameRef = useRef<HTMLInputElement>(null)
  const doNotContactDialogRef = useRef<HTMLDivElement>(null)
  const doNotContactFirstChoiceRef = useRef<HTMLButtonElement>(null)

  // Export
  const [showExportModal, setShowExportModal] = useState(false)
  const [exportFormat, setExportFormat] = useState<'excel' | 'csv' | 'word'>('excel')
  const [exportScope, setExportScope] = useState<'all' | 'filtered'>('all')
  const [exportStyle, setExportStyle] = useState<ReportStyle>('gerencia')
  const [exportDetail, setExportDetail] = useState<DetailLevel>('detallado')
  const [exporting, setExporting] = useState(false)

  // Campaign
  const [showCampaignModal, setShowCampaignModal] = useState(false)
  const [creatingCampaign, setCreatingCampaign] = useState(false)
  const [campaignInitialName, setCampaignInitialName] = useState('')

  // More menu
  const [showMoreMenu, setShowMoreMenu] = useState(false)
  const moreMenuRef = useRef<HTMLDivElement>(null)

  // Shared event configuration preserves each section's draft.
  const initialBotSection = searchParams.get('section')
  const [showEventConfiguration, setShowEventConfiguration] = useState(initialBotSection === 'bot' || initialBotSection === 'interests')
  const configurationOpenRef = useRef(showEventConfiguration)
  configurationOpenRef.current = showEventConfiguration
  const [configurationSection, setConfigurationSection] = useState<EventConfigurationSection>(initialBotSection === 'bot' || initialBotSection === 'interests' ? initialBotSection : 'data')
  const beginStageEditMode = () => { setConfigurationSection('stages'); setShowEventConfiguration(true); setShowMoreMenu(false) }
  const [duplicatingEvent, setDuplicatingEvent] = useState(false)

  // Google Sync
  const [showGoogleSyncModal, setShowGoogleSyncModal] = useState(false)
  const [googleSyncStatus, setGoogleSyncStatus] = useState<{ total: number; synced: number; pending: number; no_contact: number } | null>(null)
  const [googleSyncLoading, setGoogleSyncLoading] = useState(false)
  const [googleSyncing, setGoogleSyncing] = useState(false)
  const [googleConnected, setGoogleConnected] = useState(false)

  // List view
  const [listParticipants, setListParticipants] = useState<Participant[]>([])
  const [listTotal, setListTotal] = useState(0)
  const [listHasMore, setListHasMore] = useState(false)
  const [listLoading, setListLoading] = useState(false)
  const listOffsetRef = useRef(0)
  const listRequestRef = useRef(0)
  const listAbortRef = useRef<AbortController | null>(null)
  const listScrollRef = useRef<HTMLDivElement>(null)
  const [listObservations, setListObservations] = useState<Map<string, Observation[]>>(new Map())
  const [loadingListObs, setLoadingListObs] = useState<Set<string>>(new Set())
  const [listHistoryParticipant, setListHistoryParticipant] = useState<Participant | null>(null)

  const updateParticipantSearch = useCallback((value: string) => {
    participantAbortRef.current?.abort()
    participantAbortRef.current = null
    listAbortRef.current?.abort()
    listAbortRef.current = null
    stageAbortRefs.current.forEach(controller => controller.abort())
    stageAbortRefs.current.clear()
    participantRequestRef.current += 1
    listRequestRef.current += 1
    participantGenerationRef.current += 1
    setLoading(false)
    setLoadingMoreStages(new Set())
    setListLoading(false)
    setSearchQuery(value)
    if (!value) setDebouncedSearch('')
  }, [setDebouncedSearch])



  const kanbanRef = useRef<HTMLDivElement>(null)
  const topScrollRef = useRef<HTMLDivElement>(null)
  const syncingScroll = useRef(false)

  // Ctrl+drag kanban panning
  useKanbanPan(kanbanRef, topScrollRef)

  // ─── Fetch Functions ─────────────────────────────────────────────────────────
  const [eventLoadError, setEventLoadError] = useState<EventResourceError | null>(null)
  const eventRequestRef = useRef(0)
  const eventAbortRef = useRef<AbortController|null>(null)
  const stageRevisionRef = useRef(0)
  const fetchEvent = useCallback(async () => {
    eventAbortRef.current?.abort()
    const controller=new AbortController();eventAbortRef.current=controller
    const requestId=++eventRequestRef.current
    setEventLoadError(null)
    try {
      const loadedEvent = await loadEventResource<Event>(eventId, getToken(), controller.signal)
      if (requestId !== eventRequestRef.current || controller.signal.aborted) return
      setEvent(loadedEvent)
      if (loadedEvent.pipeline_id) {
        try {
          const pRes = await fetch(`/api/events/pipelines/${loadedEvent.pipeline_id}`, { headers: { Authorization: `Bearer ${getToken()}` }, signal:controller.signal })
          const pData = await pRes.json()
          if (requestId === eventRequestRef.current && !controller.signal.aborted && pData.success && pData.pipeline?.stages) {
            setPipelineStages(pData.pipeline.stages.sort((a: PipelineStage, b: PipelineStage) => a.position - b.position))
          }
        } catch (e) { if(!controller.signal.aborted) console.error('[Pipeline]', e) }
      }
    } catch (error) {
      if (requestId !== eventRequestRef.current || controller.signal.aborted || isEventResourceAbort(error)) return
      setEventLoadError(eventResourceFailure(error))
      setLoading(false)
    }
  }, [eventId])

  const openMembershipHistory = useCallback(async () => {
    setShowMembershipHistory(true)
    setMembershipHistoryLoading(true)
    try {
      const res = await fetch(`/api/events/${eventId}/membership-history?limit=100`, { headers: { Authorization: `Bearer ${getToken()}` } })
      const data = await res.json()
      if (!res.ok || !data.success) throw new Error(data.error || 'No se pudo cargar el historial')
      setMembershipHistory(data.entries || [])
    } catch (e) {
      console.error('[Membership history]', e)
      setMembershipHistory([])
    } finally {
      setMembershipHistoryLoading(false)
    }
  }, [eventId])

  const fetchParticipantsPaginated = useCallback(async () => {
    if (searchQuery !== debouncedSearch) return
    participantAbortRef.current?.abort()
    stageAbortRefs.current.forEach(controller => controller.abort())
    stageAbortRefs.current.clear()
    setLoadingMoreStages(new Set())
    const abortController = new AbortController()
    participantAbortRef.current = abortController
    const requestId = ++participantRequestRef.current
    participantGenerationRef.current += 1
    try {
      const params = new URLSearchParams()
      params.set('per_stage', '50')
      if (debouncedSearch) params.set('search', debouncedSearch)
      if (appliedFormulaType === 'advanced' && appliedFormulaText) {
        params.set('tag_formula', appliedFormulaText)
      } else {
        if (filterTagNames.size > 0) params.set('tag_names', Array.from(filterTagNames).join(','))
        if (filterTagNames.size > 0 || excludeFilterTagNames.size > 0) params.set('tag_mode', tagFilterMode)
        if (excludeFilterTagNames.size > 0) params.set('exclude_tag_names', Array.from(excludeFilterTagNames).join(','))
      }
      if (filterStageIds.size > 0) params.set('stage_ids', Array.from(filterStageIds).join(','))
      if (filterHasPhone) params.set('has_phone', 'true')
      const dateRange = resolveParticipantDatePreset(filterDatePreset, filterDateFrom, filterDateTo)
      if (dateRange) {
        params.set('date_field', filterDateField)
        if (dateRange.from) params.set('date_from', dateRange.from)
        if (dateRange.to) params.set('date_to', dateRange.to)
      }
      const res = await fetch(`/api/events/${eventId}/participants/paginated?${params}`, {
        headers: { Authorization: `Bearer ${getToken()}` },
        signal: abortController.signal,
      })
      const data = await res.json()
      if (requestId === participantRequestRef.current && data.success) {
        setStageData((data.stages || []).map((s: StageData) => ({ ...s, participants: s.participants || [] })))
        const ua = data.unassigned || { total_count: 0, participants: [], has_more: false }
        setUnassignedData({ ...ua, participants: ua.participants || [] })
        setAllTags(data.all_tags || [])
      }
    } catch (err) {
      if (abortController.signal.aborted) return
      console.error('Failed to fetch participants:', err)
    } finally {
      if (requestId === participantRequestRef.current) {
        if (participantAbortRef.current === abortController) participantAbortRef.current = null
        setLoading(false)
      }
    }
  }, [eventId, searchQuery, debouncedSearch, filterTagNames, excludeFilterTagNames, tagFilterMode, filterStageIds, filterHasPhone, appliedFormulaType, appliedFormulaText, filterDateField, filterDatePreset, filterDateFrom, filterDateTo])

  const loadMoreForStage = useCallback(async (stageId: string) => {
    if (searchQuery !== debouncedSearch) return
    if (stageAbortRefs.current.has(stageId)) return
    const abortController = new AbortController()
    stageAbortRefs.current.set(stageId, abortController)
    const generation = participantGenerationRef.current
    setLoadingMoreStages(prev => new Set(prev).add(stageId))
    try {
      const isUnassigned = stageId === CRM_PIPELINE_UNASSIGNED_STAGE_ID
      const currentParticipants = isUnassigned
        ? unassignedData.participants
        : stageData.find(s => s.id === stageId)?.participants || []
      const params = new URLSearchParams()
      params.set('offset', String(currentParticipants.length))
      params.set('limit', '50')
      if (debouncedSearch) params.set('search', debouncedSearch)
      if (appliedFormulaType === 'advanced' && appliedFormulaText) {
        params.set('tag_formula', appliedFormulaText)
      } else {
        if (filterTagNames.size > 0) params.set('tag_names', Array.from(filterTagNames).join(','))
        if (filterTagNames.size > 0 || excludeFilterTagNames.size > 0) params.set('tag_mode', tagFilterMode)
        if (excludeFilterTagNames.size > 0) params.set('exclude_tag_names', Array.from(excludeFilterTagNames).join(','))
      }
      if (filterHasPhone) params.set('has_phone', 'true')
      const dateRange = resolveParticipantDatePreset(filterDatePreset, filterDateFrom, filterDateTo)
      if (dateRange) {
        params.set('date_field', filterDateField)
        if (dateRange.from) params.set('date_from', dateRange.from)
        if (dateRange.to) params.set('date_to', dateRange.to)
      }
      const endpoint = isUnassigned ? 'unassigned' : stageId
      const res = await fetch(`/api/events/${eventId}/participants/by-stage/${endpoint}?${params}`, {
        headers: { Authorization: `Bearer ${getToken()}` },
        signal: abortController.signal,
      })
      const data = await res.json()
      if (generation === participantGenerationRef.current && stageAbortRefs.current.get(stageId) === abortController && data.success) {
        const newP = data.participants || []
        if (isUnassigned) {
          setUnassignedData(prev => {
            const byID = new Map(prev.participants.map(participant => [participant.id, participant]))
            newP.forEach((participant: Participant) => byID.set(participant.id, participant))
            return { ...prev, participants: Array.from(byID.values()), has_more: data.has_more }
          })
        } else {
          setStageData(prev => prev.map(s => {
            if (s.id !== stageId) return s
            const byID = new Map(s.participants.map(participant => [participant.id, participant]))
            newP.forEach((participant: Participant) => byID.set(participant.id, participant))
            return { ...s, participants: Array.from(byID.values()), has_more: data.has_more }
          }))
        }
      }
    } catch (err) {
      if (abortController.signal.aborted) return
      console.error('Failed to load more:', err)
    } finally {
      if (stageAbortRefs.current.get(stageId) === abortController) {
        stageAbortRefs.current.delete(stageId)
        setLoadingMoreStages(prev => { const next = new Set(prev); next.delete(stageId); return next })
      }
    }
  }, [stageData, unassignedData, eventId, searchQuery, debouncedSearch, filterTagNames, excludeFilterTagNames, tagFilterMode, filterHasPhone, appliedFormulaType, appliedFormulaText, filterDateField, filterDatePreset, filterDateFrom, filterDateTo])

  const fetchListParticipants = useCallback(async (reset: boolean = false) => {
    if (searchQuery !== debouncedSearch) return
    if (!reset && listAbortRef.current) return
    listAbortRef.current?.abort()
    const abortController = new AbortController()
    listAbortRef.current = abortController
    const requestId = ++listRequestRef.current
    setListLoading(true)
    const offset = reset ? 0 : listOffsetRef.current
    try {
      const params = new URLSearchParams()
      params.set('offset', String(offset))
      params.set('limit', '100')
      if (debouncedSearch) params.set('search', debouncedSearch)
      if (filterStageIds.size > 0) params.set('stage_ids', Array.from(filterStageIds).join(','))
      if (appliedFormulaType === 'advanced' && appliedFormulaText) {
        params.set('tag_formula', appliedFormulaText)
      } else {
        if (filterTagNames.size > 0) params.set('tag_names', Array.from(filterTagNames).join(','))
        if (filterTagNames.size > 0 || excludeFilterTagNames.size > 0) params.set('tag_mode', tagFilterMode)
        if (excludeFilterTagNames.size > 0) params.set('exclude_tag_names', Array.from(excludeFilterTagNames).join(','))
      }
      if (filterHasPhone) params.set('has_phone', 'true')
      const dateRange = resolveParticipantDatePreset(filterDatePreset, filterDateFrom, filterDateTo)
      if (dateRange) {
        params.set('date_field', filterDateField)
        if (dateRange.from) params.set('date_from', dateRange.from)
        if (dateRange.to) params.set('date_to', dateRange.to)
      }
      const res = await fetch(`/api/events/${eventId}/participants?${params}`, {
        headers: { Authorization: `Bearer ${getToken()}` },
        signal: abortController.signal,
      })
      const data = await res.json()
      if (requestId === listRequestRef.current && data.success) {
        const participants = data.participants || []
        if (reset) {
          setListParticipants(participants)
          listOffsetRef.current = participants.length
        } else {
          setListParticipants(prev => {
            const byID = new Map(prev.map(participant => [participant.id, participant]))
            participants.forEach((participant: Participant) => byID.set(participant.id, participant))
            return Array.from(byID.values())
          })
          listOffsetRef.current = offset + participants.length
        }
        setListTotal(data.total || participants.length)
        setListHasMore(participants.length >= 100)
      }
    } catch (err) {
      if (abortController.signal.aborted) return
      console.error('Failed to fetch list participants:', err)
    } finally {
      if (requestId === listRequestRef.current) {
        if (listAbortRef.current === abortController) listAbortRef.current = null
        setListLoading(false)
      }
    }
  }, [eventId, searchQuery, debouncedSearch, filterStageIds, filterTagNames, excludeFilterTagNames, tagFilterMode, filterHasPhone, appliedFormulaType, appliedFormulaText, filterDateField, filterDatePreset, filterDateFrom, filterDateTo])

  const fetchBatchObservations = useCallback(async (participantIds: string[]) => {
    const uncached = participantIds.filter(id => !listObservations.has(id) && !loadingListObs.has(id))
    if (uncached.length === 0) return
    setLoadingListObs(prev => { const next = new Set(prev); uncached.forEach(id => next.add(id)); return next })
    try {
      const res = await fetch(`/api/events/${eventId}/participants/observations/batch`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${getToken()}` },
        body: JSON.stringify({ participant_ids: uncached, limit: 5 }),
      })
      const data = await res.json()
      if (data.success && data.observations) {
        setListObservations(prev => {
          const next = new Map(prev)
          for (const [pid, obs] of Object.entries(data.observations)) {
            next.set(pid, obs as Observation[])
          }
          uncached.forEach(id => { if (!next.has(id)) next.set(id, []) })
          return next
        })
      }
    } catch (err) {
      console.error('Failed to batch fetch observations:', err)
    } finally {
      setLoadingListObs(prev => { const next = new Set(prev); uncached.forEach(id => next.delete(id)); return next })
    }
  }, [eventId, listObservations, loadingListObs])

  const fetchDevices = useCallback(async () => {
    try {
      const res = await fetch('/api/devices', { headers: { Authorization: `Bearer ${getToken()}` } })
      const data = await res.json()
      if (data.success) setDevices((data.devices || []).filter((d: Device) => d.status === 'connected'))
    } catch (e) { console.error(e) }
  }, [])

  // ─── State Helpers ─────────────────────────────────────────────────────────
  const updateParticipantInStages = useCallback((pid: string, updater: (p: Participant) => Participant) => {
    setStageData(prev => prev.map(stage => ({
      ...stage,
      participants: stage.participants.map(p => p.id === pid ? updater(p) : p)
    })))
    setUnassignedData(prev => ({
      ...prev,
      participants: prev.participants.map(p => p.id === pid ? updater(p) : p)
    }))
    setListParticipants(prev => prev.map(p => p.id === pid ? updater(p) : p))
  }, [])

  const removeParticipantFromStages = useCallback((pid: string) => {
    setStageData(prev => prev.map(stage => ({
      ...stage,
      participants: stage.participants.filter(p => p.id !== pid),
      total_count: stage.participants.some(p => p.id === pid) ? stage.total_count - 1 : stage.total_count
    })))
    setUnassignedData(prev => ({
      ...prev,
      participants: prev.participants.filter(p => p.id !== pid),
      total_count: prev.participants.some(p => p.id === pid) ? prev.total_count - 1 : prev.total_count
    }))
    setListParticipants(prev => prev.filter(p => p.id !== pid))
  }, [])

  const findParticipantById = useCallback((pid: string): Participant | undefined => {
    for (const stage of stageData) {
      const found = stage.participants.find(p => p.id === pid)
      if (found) return found
    }
    return unassignedData.participants.find(p => p.id === pid)
  }, [stageData, unassignedData])

  const allLoadedParticipants = useMemo(() => {
    const all: Participant[] = []
    stageData.forEach(s => all.push(...(s.participants || [])))
    all.push(...(unassignedData.participants || []))
    return all
  }, [stageData, unassignedData])

  const totalParticipantCount = useMemo(() =>
    stageData.reduce((sum, s) => sum + s.total_count, 0) + unassignedData.total_count,
    [stageData, unassignedData]
  )
  const eventHasMembershipRules = event?.has_membership_rules ?? Boolean(event?.tag_formula?.trim())
  const eventIsReadOnly = isEventContextReadOnly(event?.status)
  const isCompactLayout = pageWidth > 0 && pageWidth < 768

  const allFilteredParticipants = useMemo(() => {
    if (viewMode === 'list') return listParticipants
    return allLoadedParticipants
  }, [viewMode, listParticipants, allLoadedParticipants])

  const participantFilters = filterTagNames.size > 0 || excludeFilterTagNames.size > 0 || Boolean(appliedFormulaType === 'advanced' && appliedFormulaText) || Boolean(filterDatePreset) || filterHasPhone
  const board = useEventInterestBoard({
    eventId, enabled: event?.id === eventId && viewMode === 'kanban' && !participantFilters && !selectionMode,
    search: debouncedSearch, stageFilter: filterStageIds, participants: allFilteredParticipants,
    detailContact: showDetailPanel ? detailInterest?.contact_id || detailParticipant?.contact_id : undefined,
    onParticipationChange: () => { void fetchParticipantsPaginated(); void fetchEvent(); if (viewMode === 'list') void fetchListParticipants(true) },
  })
  const activeInterest = detailInterest && (board.forContact(detailInterest.contact_id) || detailInterest)
  const interestFocus = activeInterest && showDetailPanel ? interestCardId(activeInterest) : detailParticipant?.id || null
  const draggedInterest = draggedId?.startsWith('contact:') ? Array.from(board.columns.values()).flatMap(lane => lane.rows).find(row => interestCardId(row) === draggedId) : undefined
  const interestTotal = Array.from(board.columns.values()).reduce((sum, lane) => sum + lane.total, 0)
  const automaticLanes = interestLanes.filter(lane => board.columns.get(virtualLaneId(lane))?.total).map(lane => ({
    id: virtualLaneId(lane), name: laneName(lane), color: laneColors[lane],
    total_count: 0, participants: [], has_more: false,
  }))
  const renderedStageData = [...automaticLanes, ...stageData]
  const kanbanColumnCount = renderedStageData.length + (unassignedData.total_count > 0 ? 1 : 0)
  const openInterest = (row: EventBotInterest) => {
    if (showDetailPanel && !canLeaveDetail()) return
    resetInlineChatState()
    detailParticipantRequestRef.current++
    board.clearActionError()
    setDetailParticipant(null)
    setDetailInterest(row)
    setShowDetailPanel(true)
  }
  const participantsWithPhone = useMemo(() => allFilteredParticipants.filter(p => p.phone), [allFilteredParticipants])

  // ─── Drag & Drop ────────────────────────────────────────────────────────────
  const handleStageChange = useCallback(async (pid: string, targetStageId: string, operationId?: string) => {
    const stageSnapshot = stageData
    const unassignedSnapshot = unassignedData
    const listSnapshot = listParticipants
    const detailSnapshot = detailParticipant
    const clearingStage = targetStageId === CRM_PIPELINE_UNASSIGNED_STAGE_ID
    const stage = clearingStage ? undefined : pipelineStages.find(s => s.id === targetStageId) || stageData.find(s => s.id === targetStageId)
    const updatedProps = {
      stage_id: clearingStage ? null : targetStageId,
      stage_name: stage?.name || null,
      stage_color: stage?.color || null,
    }
    const optimistic = moveCrmPipelineItems({
      columns: stageSnapshot.map(column => ({ id: column.id, totalCount: column.total_count, items: column.participants })),
      unassigned: { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, totalCount: unassignedSnapshot.total_count, items: unassignedSnapshot.participants },
    }, [pid], targetStageId, participant => participant.id, participant => ({ ...participant, ...updatedProps }))
    setStageData(stageSnapshot.map((column, index) => ({ ...column, participants: optimistic.snapshot.columns[index].items, total_count: optimistic.snapshot.columns[index].totalCount })))
    setUnassignedData({ ...unassignedSnapshot, participants: optimistic.snapshot.unassigned.items, total_count: optimistic.snapshot.unassigned.totalCount })
    setListParticipants(prev => prev.map(p => p.id === pid ? { ...p, ...updatedProps } : p))
    if (detailParticipant?.id === pid) {
      setDetailParticipant(prev => prev ? { ...prev, ...updatedProps } : null)
    }
    try {
      // Mark that we initiated this stage change (prevents WebSocket refetch from reverting)
      ownStageChangeRef.current = true
      if (operationId) {
        ownStageOperationIdsRef.current.add(operationId)
        window.setTimeout(() => ownStageOperationIdsRef.current.delete(operationId), 5000)
      }
      if (ownStageTimerRef.current) clearTimeout(ownStageTimerRef.current)
      ownStageTimerRef.current = setTimeout(() => { ownStageChangeRef.current = false }, 3000)
      const res = await fetch(`/api/events/${eventId}/participants/${pid}/stage`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ stage_id: clearingStage ? null : targetStageId, operation_id: operationId }),
      })
      const data = await res.json()
      if (!res.ok || !data.success) {
        ownStageChangeRef.current = false
        setStageData(stageSnapshot)
        setUnassignedData(unassignedSnapshot)
        setListParticipants(listSnapshot)
        setDetailParticipant(current => detailSnapshot?.id === pid && current?.id === pid ? detailSnapshot : current)
        alert(data.error || 'No se pudo mover al participante. Restauramos exactamente la etapa anterior.')
        return false
      }
      if (data.participant) {
        const canonical = data.participant as Participant
        updateParticipantInStages(pid, () => canonical)
        setListParticipants(current => current.map(participant => participant.id === pid ? canonical : participant))
        setDetailParticipant(current => current?.id === pid ? canonical : current)
      }
      return true
    } catch {
      ownStageChangeRef.current = false
      setStageData(stageSnapshot)
      setUnassignedData(unassignedSnapshot)
      setListParticipants(listSnapshot)
      setDetailParticipant(current => detailSnapshot?.id === pid && current?.id === pid ? detailSnapshot : current)
      alert('No se pudo conectar para mover al participante. Restauramos exactamente la etapa anterior.')
      return false
    }
  }, [eventId, pipelineStages, stageData, unassignedData, listParticipants, detailParticipant])

  const handleBulkMove = useCallback(async (targetStageId: string, operationId?: string) => {
    if (selectedIds.size === 0) return
    setBulkMoving(true)
    const ids = Array.from(selectedIds)
    const clearingStage = targetStageId === CRM_PIPELINE_UNASSIGNED_STAGE_ID
    const stage = clearingStage ? undefined : pipelineStages.find(s => s.id === targetStageId) || stageData.find(s => s.id === targetStageId)
    const stageSnapshot = stageData
    const unassignedSnapshot = unassignedData
    const listSnapshot = listParticipants
    const selectionSnapshot = new Set(selectedIds)
    const optimistic = moveCrmPipelineItems({
      columns: stageSnapshot.map(column => ({ id: column.id, totalCount: column.total_count, items: column.participants })),
      unassigned: { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, totalCount: unassignedSnapshot.total_count, items: unassignedSnapshot.participants },
    }, ids, targetStageId, participant => participant.id, participant => ({ ...participant, stage_id: clearingStage ? null : targetStageId, stage_name: stage?.name || null, stage_color: stage?.color || null }))
    setStageData(stageSnapshot.map((column, index) => ({ ...column, participants: optimistic.snapshot.columns[index].items, total_count: optimistic.snapshot.columns[index].totalCount })))
    setUnassignedData({ ...unassignedSnapshot, participants: optimistic.snapshot.unassigned.items, total_count: optimistic.snapshot.unassigned.totalCount })
    setListParticipants(listSnapshot.map(participant => selectedIds.has(participant.id) ? { ...participant, stage_id: clearingStage ? null : targetStageId, stage_name: stage?.name || null, stage_color: stage?.color || null } : participant))
    setSelectedIds(new Set())
    setSelectionMode(false)
    try {
      ownStageChangeRef.current = true
      if (operationId) {
        ownStageOperationIdsRef.current.add(operationId)
        window.setTimeout(() => ownStageOperationIdsRef.current.delete(operationId), 5000)
      }
      if (ownStageTimerRef.current) clearTimeout(ownStageTimerRef.current)
      ownStageTimerRef.current = setTimeout(() => { ownStageChangeRef.current = false }, 3000)
      const response = await fetch(`/api/events/${eventId}/participants/bulk-stage`, {
        method: 'PATCH',
        headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({ participant_ids: ids, stage_id: clearingStage ? null : targetStageId, operation_id: operationId }),
      })
      const data = await response.json().catch(() => ({}))
      if (!response.ok || !data.success) {
        ownStageChangeRef.current = false
        setStageData(stageSnapshot)
        setUnassignedData(unassignedSnapshot)
        setListParticipants(listSnapshot)
        setSelectedIds(selectionSnapshot)
        setSelectionMode(true)
        alert(data.error || 'No se pudieron mover los participantes. Restauramos tarjetas, selección y contadores.')
        return false
      }
      if (Array.isArray(data.participants)) {
        const canonicalById = new Map((data.participants as Array<Partial<Participant> & { id: string }>).map(participant => [participant.id, participant]))
        setStageData(current => current.map(column => ({ ...column, participants: column.participants.map(participant => canonicalById.has(participant.id) ? { ...participant, ...canonicalById.get(participant.id) } : participant) })))
        setListParticipants(current => current.map(participant => canonicalById.has(participant.id) ? { ...participant, ...canonicalById.get(participant.id) } : participant))
        setDetailParticipant(current => current && canonicalById.has(current.id) ? { ...current, ...canonicalById.get(current.id) } : current)
      }
      return true
    } catch {
      ownStageChangeRef.current = false
      setStageData(stageSnapshot)
      setUnassignedData(unassignedSnapshot)
      setListParticipants(listSnapshot)
      setSelectedIds(selectionSnapshot)
      setSelectionMode(true)
      alert('No se pudo conectar para mover los participantes. Restauramos tarjetas, selección y contadores.')
      return false
    }
    finally { setBulkMoving(false) }
  }, [selectedIds, eventId, pipelineStages, stageData, unassignedData, listParticipants])

  const handleAccessibleDragSession = useCallback((participantId: string | null, stageId: string | null) => {
    setDraggedId(participantId)
    setDragOverColumn(stageId)
  }, [])

  const handleAccessibleParticipantDrop = useCallback((participantId: string, targetStageId: string, operationId?: string) => {
    if (selectedIds.has(participantId) && selectedIds.size > 1) {
      void handleBulkMove(targetStageId, operationId)
      return
    }
    const participant = findParticipantById(participantId)
    if (participant && participant.stage_id !== targetStageId) void handleStageChange(participantId, targetStageId, operationId)
  }, [findParticipantById, handleBulkMove, handleStageChange, selectedIds])

  const applyStageManagementResponse = useCallback((data: any) => {
    if (typeof data.revision === 'number' && data.revision < stageRevisionRef.current) return
    stageRevisionRef.current = data.revision ?? stageRevisionRef.current
    const mapping: Record<string,string> = data.stage_id_map || {}
    if (Array.isArray(data.stages)) {
      const canonical: PipelineStage[] = data.stages.map((stage: PipelineStage) => ({...stage,pipeline_id:data.pipeline_id || stage.pipeline_id})).sort((a:PipelineStage,b:PipelineStage)=>a.position-b.position)
      setFilterStageIds(current=>reconcileEventStageFilters(current,canonical,mapping))
      setPipelineStages(canonical)
      setListParticipants(current=>current.map(item=>reconcileEventStageIdentity(item,canonical,mapping)))
      setDetailParticipant(current=>current?reconcileEventStageIdentity(current,canonical,mapping):current)
    }
    if (data.pipeline_id) setEvent(prev=>prev?{...prev,pipeline_id:data.pipeline_id}:prev)
    void fetchEvent()
    void fetchParticipantsPaginated()
    if (viewMode==='list') void fetchListParticipants(true)
  }, [fetchEvent, fetchParticipantsPaginated, fetchListParticipants, viewMode])

  const handleDuplicateEvent = useCallback(async () => {
    if (duplicatingEvent || configurationOpenRef.current) return
    setDuplicatingEvent(true)
    setShowMoreMenu(false)
    try {
      const res = await fetch(`/api/events/${eventId}/duplicate`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${getToken()}` },
      })
      const data = await res.json()
      if (!data.success || !data.event?.id) {
        alert(data.error || 'No se pudo duplicar el evento.')
        return
      }
      if (!configurationOpenRef.current) router.push(`/dashboard/events/${data.event.id}`)
    } catch (e) {
      console.error('[DuplicateEvent]', e)
      alert('No se pudo duplicar el evento.')
    } finally {
      setDuplicatingEvent(false)
    }
  }, [duplicatingEvent, eventId, router])

  // ─── Add Participants ────────────────────────────────────────────────────────
  const handleAddManual = async () => {
    if (!manualForm.name.trim() || addingParticipant) return
    if (eventHasMembershipRules) {
      setAddParticipantError('Este evento tiene reglas. Crea o actualiza primero el contacto y sus etiquetas; después podrás seleccionarlo cuando cumpla la configuración.')
      return
    }
    if (eventIsReadOnly) {
      setAddParticipantError('Este evento está cerrado y ya no permite registrar participantes.')
      return
    }
    const body: Record<string, unknown> = {
      name: manualForm.name, last_name: manualForm.last_name,
      short_name: manualForm.short_name || undefined,
      phone: manualForm.phone || undefined, email: manualForm.email || undefined,
    }
    if (manualForm.age) body.age = parseInt(manualForm.age)
    setAddingParticipant(true)
    setAddParticipantError('')
    try {
      const res = await fetch(`/api/events/${eventId}/participants`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
      })
      const data = await res.json()
      if (!res.ok || !data.success) {
        setAddParticipantError(data.error || 'No se pudo registrar y agregar el contacto.')
        return
      }
      setShowAddModal(false)
      setAddParticipantError('')
      setManualForm({ name: '', last_name: '', short_name: '', phone: '', email: '', age: '' })
      fetchParticipantsPaginated()
      fetchEvent()
    } catch (error) {
      console.error('[CreateEventContact]', error)
      setAddParticipantError('No pudimos conectar con el servidor. Revisa tu conexión e inténtalo nuevamente.')
    } finally {
      setAddingParticipant(false)
    }
  }
  // ─── Delete ─────────────────────────────────────────────────────────────────
  const handleDeleteParticipant = useCallback(async (pid: string) => {
    if (!confirm('¿Sacar este participante del listado activo? Su historial se conservará.')) return
    try {
      const res = await fetch(`/api/events/${eventId}/participants/${pid}`, {
        method: 'DELETE', headers: { Authorization: `Bearer ${getToken()}` },
      })
      const data = await res.json()
      if (!res.ok || !data.success) { alert(data.error || 'No se pudo sacar al participante'); return }
      removeParticipantFromStages(pid)
      if (detailParticipant?.id === pid) { setShowDetailPanel(false); resetInlineChatState() }
      fetchEvent()
    } catch (e) { console.error(e) }
  }, [eventId, detailParticipant, removeParticipantFromStages, fetchEvent, resetInlineChatState])

  // ─── Detail Panel ──────────────────────────────────────────────────────────
  const openDetailPanel = useCallback((p: Participant) => {
    if (showDetailPanel && detailParticipant?.id !== p.id && !canLeaveDetail()) return
    resetInlineChatState()
    setDetailInterest(null)
    setDetailParticipant(p)
    setShowDetailPanel(true)
    setDetailParticipantLoading(true)
    setDetailParticipantError('')
    const requestID = ++detailParticipantRequestRef.current
    void (async () => {
      try {
        const response = await fetch(`/api/events/${eventId}/participants/${p.id}`, {
          headers: { Authorization: `Bearer ${getToken()}` },
        })
        const data = await response.json().catch(() => ({}))
        if (requestID !== detailParticipantRequestRef.current) return
        if (!response.ok || !data.success || !data.participant) {
          if (response.status === 404) {
            setDetailParticipantError('Este participante ya no pertenece a este evento o dejó de estar disponible. Actualiza el listado e inténtalo nuevamente.')
            fetchParticipantsPaginated()
          } else {
            setDetailParticipantError(data.error || 'No pudimos cargar la ficha completa ni sus oportunidades. Inténtalo nuevamente.')
          }
          return
        }
        setDetailParticipant(data.participant as Participant)
      } catch (error) {
        if (requestID === detailParticipantRequestRef.current) {
          console.error('[EventParticipantDetail]', error)
          setDetailParticipantError('No pudimos conectar con el servidor para cargar la ficha completa. Revisa tu conexión e inténtalo nuevamente.')
        }
      } finally {
        if (requestID === detailParticipantRequestRef.current) setDetailParticipantLoading(false)
      }
    })()
  }, [eventId, fetchParticipantsPaginated, resetInlineChatState, showDetailPanel, detailParticipant?.id, canLeaveDetail])

  const handleViewExistingParticipant = useCallback((person: SelectedPerson) => {
    if (!person.participant_id) return
    setShowAddModal(false)
    setAddParticipantError('')
    openDetailPanel({
      id: person.participant_id,
      event_id: eventId,
      contact_id: person.id,
      name: person.name,
      phone: person.phone,
      email: person.email,
      status: 'invited',
      stage_id: person.stage_id,
      stage_name: person.stage_name,
      stage_color: person.stage_color,
      membership_source: person.membership_source,
      membership_reason: person.membership_reason,
      tags: person.tags?.map(tag => ({ ...tag, account_id: '', created_at: '' })),
    })
  }, [eventId, openDetailPanel])

  const toggleSelection = useCallback((id: string) => {
    setSelectedIds(prev => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id); else next.add(id)
      return next
    })
  }, [])

  // ─── WhatsApp ──────────────────────────────────────────────────────────────
  const handleSendWhatsApp = (phone: string) => { void whatsappChat.open(phone) }

  // ─── Archive / Block ───────────────────────────────────────────────────────
  const [showBlockModal, setShowBlockModal] = useState(false)
  const [blockReason, setBlockReason] = useState('')
  const [blockTargetId, setBlockTargetId] = useState<string | null>(null)
  const [blockError, setBlockError] = useState('')
  const [savingBlock, setSavingBlock] = useState(false)

  useAccessibleDialog(
    showAddModal && addTab === 'manual',
    manualContactDialogRef,
    () => { if (!addingParticipant) setShowAddModal(false) },
    manualContactNameRef,
  )
  useAccessibleDialog(
    showBlockModal,
    doNotContactDialogRef,
    () => { if (!savingBlock) setShowBlockModal(false) },
    doNotContactFirstChoiceRef,
  )
  const openBlockModal = (contactId: string) => {
    setBlockTargetId(contactId)
    setBlockReason('')
    setBlockError('')
    setShowBlockModal(true)
  }

  const confirmBlock = async () => {
    if (!blockReason || !blockTargetId || savingBlock) return
    setSavingBlock(true)
    setBlockError('')
    try {
      const response = await fetch(`/api/contacts/${blockTargetId}/do-not-contact`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${getToken()}` },
        body: JSON.stringify({ blocked: true, reason: blockReason }),
      })
      const data = await response.json()
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo actualizar el contacto')
      setShowBlockModal(false)
      setShowDetailPanel(false)
      resetInlineChatState()
      fetchEvent()
    } catch (err) {
      console.error('Failed to block:', err)
      setBlockError(err instanceof Error ? err.message : 'No se pudo actualizar el contacto')
    } finally {
      setSavingBlock(false)
    }
  }

  const handleUnblock = async (contactId: string) => {
    try {
      const response = await fetch(`/api/contacts/${contactId}/do-not-contact`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${getToken()}` },
        body: JSON.stringify({ blocked: false }),
      })
      const data = await response.json()
      if (!response.ok || !data.success) throw new Error(data.error || 'No se pudo actualizar el contacto')
      setShowDetailPanel(false)
      resetInlineChatState()
      fetchEvent()
    } catch (err) { console.error('Failed to unblock:', err) }
  }

  // ─── Campaign ──────────────────────────────────────────────────────────────
  const handleCreateCampaign = async (formResult: CampaignFormResult) => {
    setCreatingCampaign(true)
    let createdCampaignId: string | null = null
    try {
      const res = await fetch(`/api/events/${eventId}/campaign`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          name: formResult.name, device_id: formResult.device_id,
          message_template: formResult.message_template, attachments: formResult.attachments,
          settings: formResult.settings,
          stage_ids: filterStageIds.size > 0 ? Array.from(filterStageIds).join(',') : undefined,
          tag_names: filterTagNames.size > 0 ? Array.from(filterTagNames) : undefined,
          tag_mode: tagFilterMode || 'OR',
          exclude_tag_names: excludeFilterTagNames.size > 0 ? Array.from(excludeFilterTagNames) : undefined,
          tag_formula: (appliedFormulaType === 'advanced' && appliedFormulaText) ? appliedFormulaText : undefined,
          has_phone: true,
        }),
      })
      const data = await res.json().catch(() => null) as {
        success?: boolean
        campaign?: { id?: string }
        error?: string
      } | null
      if (!res.ok || !data?.success || !data.campaign?.id) {
        throw new Error(data?.error || 'No se pudo crear la campaña')
      }

      createdCampaignId = data.campaign.id

      // Persistir primero los teléfonos pegados evita que una campaña
      // programada comience sin este lote de destinatarios.
      if (formResult.recipients && formResult.recipients.length > 0) {
        const sheetRecipients = formResult.recipients.map(r => ({
          jid: r.phone + '@s.whatsapp.net',
          name: r.name || '',
          phone: r.phone,
          metadata: r.metadata || {},
        }))
        const recipientsResponse = await fetch(`/api/campaigns/${createdCampaignId}/recipients`, {
          method: 'POST',
          headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
          body: JSON.stringify({ recipients: sheetRecipients, save_as_contacts: true }),
        })
        const recipientsData = await recipientsResponse.json().catch(() => null) as {
          success?: boolean
          count?: number
          error?: string
        } | null
        if (!recipientsResponse.ok || !recipientsData?.success || typeof recipientsData.count !== 'number') {
          throw new Error(recipientsData?.error || 'No se pudieron confirmar los destinatarios pegados')
        }
      }

      if (formResult.scheduled_at) {
        const scheduleResponse = await fetch(`/api/campaigns/${createdCampaignId}`, {
          method: 'PUT',
          headers: { Authorization: `Bearer ${getToken()}`, 'Content-Type': 'application/json' },
          body: JSON.stringify({ status: 'scheduled', scheduled_at: formResult.scheduled_at }),
        })
        const scheduleData = await scheduleResponse.json().catch(() => null) as {
          success?: boolean
          error?: string
        } | null
        if (!scheduleResponse.ok || !scheduleData?.success) {
          throw new Error(scheduleData?.error || 'Los destinatarios se guardaron, pero no se pudo programar la campaña')
        }
      }

      // El alta devuelve el tamaño solicitado, no el total insertado tras
      // deduplicar. Solo anunciamos el total canónico de la campaña.
      let canonicalRecipientCount: number | null = null
      try {
        const campaignResponse = await fetch(`/api/campaigns/${createdCampaignId}`, {
          headers: { Authorization: `Bearer ${getToken()}` },
        })
        const campaignData = await campaignResponse.json().catch(() => null) as {
          success?: boolean
          campaign?: { total_recipients?: number }
        } | null
        const reportedTotal = campaignData?.campaign?.total_recipients
        if (campaignResponse.ok && campaignData?.success && typeof reportedTotal === 'number' && Number.isFinite(reportedTotal)) {
          canonicalRecipientCount = reportedTotal
        }
      } catch (error) {
        console.warn('No se pudo confirmar el total de destinatarios de la campaña', error)
      }

      alert(canonicalRecipientCount === null
        ? 'Campaña creada correctamente. Puedes verla en Envíos Masivos.'
        : `Campaña creada con ${canonicalRecipientCount} destinatarios. Puedes verla en Envíos Masivos.`)
      setShowCampaignModal(false)
    } catch (e) {
      console.error(e)
      const message = e instanceof Error ? e.message : 'Error de conexión'
      if (createdCampaignId) {
        alert(`La campaña quedó creada, pero no se pudo completar: ${message}. Revísala en Envíos Masivos antes de iniciarla.`)
        setShowCampaignModal(false)
      } else {
        alert(message)
      }
    } finally {
      setCreatingCampaign(false)
    }
  }

  // ─── Export ────────────────────────────────────────────────────────────────
  const buildFilterParams = useCallback(() => {
    const params = new URLSearchParams()
    if (debouncedSearch) params.set('search', debouncedSearch)
    if (appliedFormulaType === 'advanced' && appliedFormulaText) {
      params.set('tag_formula', appliedFormulaText)
    } else {
      if (filterTagNames.size > 0) params.set('tag_names', Array.from(filterTagNames).join(','))
      if (filterTagNames.size > 0 || excludeFilterTagNames.size > 0) params.set('tag_mode', tagFilterMode)
      if (excludeFilterTagNames.size > 0) params.set('exclude_tag_names', Array.from(excludeFilterTagNames).join(','))
    }
    if (filterStageIds.size > 0) params.set('stage_ids', Array.from(filterStageIds).join(','))
    if (filterHasPhone) params.set('has_phone', 'true')
    const dateRange = resolveParticipantDatePreset(filterDatePreset, filterDateFrom, filterDateTo)
    if (dateRange) {
      params.set('date_field', filterDateField)
      if (dateRange.from) params.set('date_from', dateRange.from)
      if (dateRange.to) params.set('date_to', dateRange.to)
    }
    return params
  }, [debouncedSearch, appliedFormulaType, appliedFormulaText, filterTagNames, excludeFilterTagNames, tagFilterMode, filterStageIds, filterHasPhone, filterDatePreset, filterDateFrom, filterDateTo, filterDateField])

  const handleExport = async () => {
    if (!event) return
    setExporting(true)
    try {
      // Build URL with or without filters
      const useFilters = exportFormat === 'excel' && exportScope === 'filtered' && activeFilterCount > 0
      const params = useFilters ? buildFilterParams() : new URLSearchParams()
      const qs = params.toString()
      const url = `/api/events/${eventId}/participants${qs ? '?' + qs : ''}`
      const res = await fetch(url, { headers: { Authorization: `Bearer ${getToken()}` } })
      const data = await res.json()
      const allP = data.success ? (data.participants || []) : []
      if (exportFormat === 'excel') { exportToExcel(event, allP) }
      else if (exportFormat === 'csv') { exportToCSV(event, allP) }
      else if (exportFormat === 'word') {
        let interactionsMap: Record<string, any[]> | undefined
        if (exportDetail === 'completo') {
          interactionsMap = {}
          const batchSize = 10
          for (let i = 0; i < allP.length; i += batchSize) {
            const batch = allP.slice(i, i + batchSize)
            const results = await Promise.all(
              batch.map(async (p: Participant) => {
                try {
                  const r = await fetch(`/api/interactions?participant_id=${p.id}`, { headers: { Authorization: `Bearer ${getToken()}` } })
                  const d = await r.json()
                  return { id: p.id, interactions: d.success ? d.interactions || [] : [] }
                } catch { return { id: p.id, interactions: [] } }
              })
            )
            for (const r of results) { interactionsMap![r.id] = r.interactions }
          }
        }
        await generateWordReport({ style: exportStyle, detail: exportDetail, event, participants: allP, interactions: interactionsMap })
      }
      setShowExportModal(false)
    } catch (e) { console.error('Export error:', e); alert('Error al exportar.') }
    finally { setExporting(false) }
  }

  const getSnapshotFilterBody = () => {
    if (activeFilterCount === 0) return {}
    const body: Record<string, unknown> = {}
    if (debouncedSearch) body.text_search = debouncedSearch
    if (filterStageIds.size > 0) body.stage_ids = Array.from(filterStageIds).join(',')
    if (appliedFormulaType === 'advanced' && appliedFormulaText) {
      body.tag_formula = appliedFormulaText
    } else {
      if (filterTagNames.size > 0) body.tag_names = Array.from(filterTagNames)
      if (filterTagNames.size > 0 || excludeFilterTagNames.size > 0) body.tag_mode = tagFilterMode
      if (excludeFilterTagNames.size > 0) body.exclude_tag_names = Array.from(excludeFilterTagNames)
    }
    if (filterHasPhone) body.has_phone = true
    const dateRange = resolveParticipantDatePreset(filterDatePreset, filterDateFrom, filterDateTo)
    if (dateRange) {
      body.date_field = filterDateField
      if (dateRange.from) body.date_from = dateRange.from
      if (dateRange.to) body.date_to = dateRange.to
    }
    return body
  }


  useEffect(() => {
    Promise.all([fetchEvent(), fetchDevices()]).then(() => {})
  }, [fetchEvent, fetchDevices])

  useEffect(() => () => {
    eventAbortRef.current?.abort()
    participantAbortRef.current?.abort()
    listAbortRef.current?.abort()
    stageAbortRefs.current.forEach(controller => controller.abort())
    stageAbortRefs.current.clear()
  }, [])

  useEffect(() => {
    if (event) fetchParticipantsPaginated()
  }, [event, fetchParticipantsPaginated])

  useEffect(() => {
    if (viewMode === 'list' && event) fetchListParticipants(true)
  }, [viewMode, fetchListParticipants, event])

  // WebSocket — debounce reconciliation events to avoid refresh storms from background sync
  const participantDebounceRef = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => {
    const unsubscribe = subscribeWebSocket((data: unknown) => {
	  type ParticipantSocketPayload = {
		action?: string
		event_id?: string
		participant?: Participant
		participants?: Array<Partial<Participant> & { id: string }>
		operation_id?: string
	  }
	  const msg = data as ParticipantSocketPayload & { event?: string; data?: ParticipantSocketPayload }
	  const payload: ParticipantSocketPayload = msg.data ?? msg
      if (msg.event === 'event_update' && payload.event_id === eventId) { void fetchEvent(); return }
      if (msg.event === 'event_participant_update' && payload.event_id === eventId && payload.action === 'stages_layout_changed') { applyStageManagementResponse(payload); return }
	  if (msg.event === 'contact_update') {
		fetchParticipantsPaginated()
		if (viewMode === 'list') fetchListParticipants(true)
		return
	  }
	  if (msg.event === 'event_participant_update' && payload.event_id === eventId) {
        if (payload.action === 'stage_changed' || payload.action === 'bulk_stage_changed') {
          const canonical = payload.participant ? [payload.participant] : payload.participants || []
          if (canonical.length > 0) {
            let snapshot = {
              columns: stageData.map(column => ({ id: column.id, totalCount: column.total_count, items: column.participants })),
              unassigned: { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, totalCount: unassignedData.total_count, items: unassignedData.participants },
            }
            const loadedIds = new Set([...stageData.flatMap(column => column.participants), ...unassignedData.participants].map(participant => participant.id))
            canonical.forEach(participant => {
              if (!Object.prototype.hasOwnProperty.call(participant, 'stage_id')) return
              snapshot = reconcileCrmPipelineCanonicalItem(
                snapshot,
                participant as Participant,
                participant.stage_id || CRM_PIPELINE_UNASSIGNED_STAGE_ID,
                item => item.id,
                (current, server) => ({ ...current, ...server }),
              )
            })
            setStageData(current => current.map((column, index) => ({ ...column, participants: snapshot.columns[index]?.items || column.participants, total_count: snapshot.columns[index]?.totalCount ?? column.total_count })))
            setUnassignedData(current => ({ ...current, participants: snapshot.unassigned.items, total_count: snapshot.unassigned.totalCount }))
            setListParticipants(current => current.map(item => {
              const server = canonical.find(participant => participant.id === item.id)
              return server ? { ...item, ...server } : item
            }))
            setDetailParticipant(current => {
              const server = current && canonical.find(participant => participant.id === current.id)
              return current && server ? { ...current, ...server } : current
            })
            if (canonical.every(participant => loadedIds.has(participant.id))) return
          }
          // Older or unloaded canonical entities need one silent collection reconciliation.
          if (!payload.operation_id && ownStageChangeRef.current) return
          fetchParticipantsPaginated()
          if (viewMode === 'list') fetchListParticipants(true)
          return
        }
		if (payload.action === 'tag_sync_reconcile' || payload.action === 'rule_reconciled' || payload.action === 'membership_reconciled') {
          // Background sync reconciliation — debounce to avoid refresh storms
          if (participantDebounceRef.current) clearTimeout(participantDebounceRef.current)
          participantDebounceRef.current = setTimeout(() => {
            fetchParticipantsPaginated()
            fetchEvent()
            if (viewMode === 'list') fetchListParticipants(true)
            participantDebounceRef.current = null
          }, 3000)
          return
        }
        // Direct user actions — refetch immediately
        fetchParticipantsPaginated()
        fetchEvent()
        if (viewMode === 'list') fetchListParticipants(true)
      }
      // Handle interaction updates — invalidate and refetch observations in list view
      if (msg.event === 'interaction_update' && viewMode === 'list') {
        // Invalidate all cached observations and refetch visible ones
        const visibleIds = Array.from(listObservations.keys())
        if (visibleIds.length > 0) {
          setListObservations(new Map())
          setLoadingListObs(new Set())
          fetchBatchObservations(visibleIds)
        }
      }
      // Handle lead updates — only react to actual user-initiated changes, not background sync
      if (msg.event === 'lead_update' && msg.action !== 'synced') {
        fetchParticipantsPaginated()
        if (viewMode === 'list') fetchListParticipants(true)
      }
    })
    return () => {
      unsubscribe()
      if (participantDebounceRef.current) clearTimeout(participantDebounceRef.current)
    }
	  }, [eventId, fetchParticipantsPaginated, fetchEvent, applyStageManagementResponse, viewMode, fetchListParticipants, listObservations, fetchBatchObservations, stageData, unassignedData])

  // Escape key
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      if (document.querySelector('[data-task-editor-modal], [data-task-detail-window], [data-operational-picker-backdrop], [data-operational-confirmation]')) return

      // These dialogs own their Escape handling (focus trap + topmost popover).
      // Returning here prevents the page from navigating while they are open.
      if (showAddModal || showBlockModal || listHistoryParticipant || showEventConfiguration || viewMode === 'logbook') return

      const closeLayer = (close: () => void) => {
        e.preventDefault()
        e.stopImmediatePropagation()
        close()
      }

      // Close exactly one visible layer. In particular, an open filter is a
      // popover, not a request to leave the event.
      if (showMembershipHistory) { closeLayer(() => setShowMembershipHistory(false)); return }
      if (showGoogleSyncModal) { closeLayer(() => { if (!googleSyncing) setShowGoogleSyncModal(false) }); return }
      if (showExportModal) { closeLayer(() => { if (!exporting) setShowExportModal(false) }); return }
      if (showDeviceSelector) { closeLayer(closeInlineChatAndRestoreFocus); return }
      if (showCampaignModal) { closeLayer(() => { if (!creatingCampaign) setShowCampaignModal(false) }); return }
      if (showInlineChat) { closeLayer(closeInlineChatAndRestoreFocus); return }
      if (showMoreMenu) { closeLayer(() => setShowMoreMenu(false)); return }
      if (showFilterDropdown) { closeLayer(() => setShowFilterDropdown(false)); return }
      if (showDetailPanel) { closeLayer(() => { if (!canLeaveDetail()) return; setShowDetailPanel(false); resetInlineChatState() }); return }
      if (selectionMode) { closeLayer(() => { setSelectionMode(false); setSelectedIds(new Set()) }); return }
      // If in logbook mode, return to kanban view instead of leaving the event
      // No modals open — go back to events list (preserves folder state)
      closeLayer(() => router.push('/dashboard/events' + (folderParam ? `?folder=${folderParam}` : '')))
    }
    document.addEventListener('keydown', h)
    return () => document.removeEventListener('keydown', h)
  }, [
    showAddModal, showBlockModal, listHistoryParticipant, showEventConfiguration,
    showMembershipHistory, showGoogleSyncModal, googleSyncing, showExportModal,
    exporting, showDeviceSelector, showCampaignModal, creatingCampaign,
    showInlineChat, showMoreMenu, showFilterDropdown,
    showDetailPanel, selectionMode, viewMode, router, folderParam,
    closeInlineChatAndRestoreFocus, resetInlineChatState,
  ])

  // Close more menu on outside click
  useEffect(() => {
    const handler = (e: MouseEvent) => {
      if (moreMenuRef.current && !moreMenuRef.current.contains(e.target as Node)) {
        setShowMoreMenu(false)
      }
    }
    document.addEventListener('mousedown', handler)
    return () => document.removeEventListener('mousedown', handler)
  }, [])

  // Check if Google is connected
  useEffect(() => {
    fetch('/api/google/status', { headers: { Authorization: `Bearer ${getToken()}` } })
      .then(r => r.json())
      .then(d => { if (d.connected) setGoogleConnected(true) })
      .catch(() => {})
  }, [])

  const fetchGoogleSyncStatus = useCallback(async () => {
    setGoogleSyncLoading(true)
    try {
      const res = await fetch(`/api/events/${eventId}/google-sync-status`, { headers: { Authorization: `Bearer ${getToken()}` } })
      const data = await res.json()
      if (data.success) setGoogleSyncStatus(data)
    } catch { /* ignore */ }
    finally { setGoogleSyncLoading(false) }
  }, [eventId])

  const handleGoogleSync = async () => {
    setGoogleSyncing(true)
    try {
      const res = await fetch(`/api/events/${eventId}/google-sync`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${getToken()}` },
      })
      const data = await res.json()
      if (data.success) {
        setShowGoogleSyncModal(false)
        setGoogleSyncStatus(null)
      } else {
        alert(data.error || 'Error al sincronizar')
      }
    } catch { alert('Error de conexión') }
    finally { setGoogleSyncing(false) }
  }

  // Scroll sync for kanban
  const handleTopScroll = () => {
    if (syncingScroll.current) return
    syncingScroll.current = true
    if (kanbanRef.current && topScrollRef.current) kanbanRef.current.scrollLeft = topScrollRef.current.scrollLeft
    syncingScroll.current = false
  }
  const handleKanbanScroll = () => {
    if (syncingScroll.current) return
    syncingScroll.current = true
    if (kanbanRef.current && topScrollRef.current) topScrollRef.current.scrollLeft = kanbanRef.current.scrollLeft
    syncingScroll.current = false
  }

  // List virtualizer
  const listVirtualizer = useVirtualizer({
    count: listParticipants.length,
    getScrollElement: () => listScrollRef.current,
    estimateSize: () => 80,
    overscan: 10,
  })

  // Batch-fetch observations for visible list rows
  useEffect(() => {
    if (viewMode !== 'list' || listParticipants.length === 0) return
    const items = listVirtualizer.getVirtualItems()
    if (items.length === 0) return
    const visibleIds = items.map(item => listParticipants[item.index]?.id).filter(Boolean)
    if (visibleIds.length > 0) fetchBatchObservations(visibleIds)
  }, [viewMode, listVirtualizer.getVirtualItems(), listParticipants, fetchBatchObservations])

  // Infinite scroll for list
  useEffect(() => {
    if (viewMode !== 'list' || !listHasMore || listLoading) return
    const el = listScrollRef.current
    if (!el) return
    const handleScroll = () => {
      const { scrollTop, scrollHeight, clientHeight } = el
      if (scrollHeight - scrollTop - clientHeight < 300) fetchListParticipants(false)
    }
    el.addEventListener('scroll', handleScroll, { passive: true })
    return () => el.removeEventListener('scroll', handleScroll)
  }, [viewMode, listHasMore, listLoading, fetchListParticipants])

  const activeFilterCount = filterStageIds.size + filterTagNames.size + excludeFilterTagNames.size + (appliedFormulaType === 'advanced' && appliedFormulaText ? 1 : 0) + (filterDatePreset ? 1 : 0) + (filterHasPhone ? 1 : 0) + (debouncedSearch ? 1 : 0)
  const searchPending = searchQuery !== debouncedSearch
  const tagSearchPending = tagSearchQuery !== debouncedTagSearchQuery
  const displayStages = pipelineStages.length > 0 ? pipelineStages : stageData.map(s => ({ id: s.id, pipeline_id: s.pipeline_id, name: s.name, color: s.color, position: s.position }))
  const allUniqueTags = allTags

  if (!event && eventLoadError) {
    return <div ref={pageRef} className="flex h-full min-h-0 items-center justify-center p-6">
      <div role="alert" className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-6 text-center">
        <h1 className="text-lg font-semibold text-slate-900">No se pudo abrir el evento</h1>
        <p className="mt-2 text-sm leading-6 text-slate-600">{eventLoadError.message}</p>
        <div className="mt-5 flex flex-wrap justify-center gap-2">
          <button className="min-h-11 rounded-xl border border-slate-200 px-4 text-sm font-medium text-slate-700" onClick={() => router.push('/dashboard/events')}>Volver a eventos</button>
          {eventLoadError.retryable && <button className="min-h-11 rounded-xl bg-emerald-600 px-4 text-sm font-semibold text-white hover:bg-emerald-700" onClick={() => { void fetchEvent() }}>Reintentar</button>}
        </div>
      </div>
    </div>
  }

  // ─── Loading ───────────────────────────────────────────────────────────────
  if (loading || !event) {
    return (
      <div ref={pageRef} className="flex flex-col h-full min-h-0 animate-pulse p-3 sm:p-6">
        <div className="flex items-center gap-3 mb-6">
          <div className="h-8 w-8 bg-slate-200 rounded-lg" />
          <div>
            <div className="h-5 w-48 bg-slate-200 rounded" />
            <div className="h-3 w-32 bg-slate-100 rounded mt-1.5" />
          </div>
        </div>
        <div className="h-10 bg-slate-100 rounded-xl mb-4" />
        <div className="flex-1 flex gap-3 overflow-hidden">
          {[1, 2, 3, 4, 5].map(i => (
            <div key={i} className="w-[272px] flex-shrink-0">
              <div className="h-10 rounded-t-xl bg-slate-200 mb-2" />
              <div className="space-y-2 p-2">
                {[1, 2, 3].map(j => (
                  <div key={j} className="bg-white p-3 rounded-xl border border-slate-100">
                    <div className="flex items-center gap-2 mb-2">
                      <div className="w-7 h-7 bg-slate-200 rounded-full" />
                      <div className="h-4 w-24 bg-slate-200 rounded" />
                    </div>
                    <div className="h-3 w-32 bg-slate-100 rounded mt-1.5" />
                  </div>
                ))}
              </div>
            </div>
          ))}
        </div>
      </div>
    )
  }

  // ─── Render ────────────────────────────────────────────────────────────────
  return (
    <div ref={pageRef} className="flex flex-col h-full min-h-0 min-w-0 pb-[env(safe-area-inset-bottom)]">
      {eventLoadError && <div role="alert" className="mb-2 flex flex-wrap items-center gap-2 rounded-xl border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900"><span className="min-w-0 flex-1">{eventLoadError.message}</span>{eventLoadError.retryable && <button className="min-h-11 rounded-lg px-3 font-semibold underline" onClick={() => { void fetchEvent() }}>Reintentar actualización</button>}</div>}
      {/* Event Header — single compact row */}
      <div className={viewMode === 'logbook' ? 'hidden' : 'flex flex-wrap items-center gap-2 sm:gap-3 py-2 shrink-0'}>
        {viewMode !== 'logbook' && <button disabled={showEventConfiguration} title={showEventConfiguration ? 'Cierra la configuración antes de volver a eventos' : undefined} onClick={() => { if (!configurationOpenRef.current) router.push('/dashboard/events' + (folderParam ? `?folder=${folderParam}` : '')) }} className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-100 hover:text-slate-700 disabled:cursor-not-allowed disabled:opacity-40" aria-label="Volver a eventos"><ArrowLeft className="h-5 w-5"/></button>}
        <div className={`${isCompactLayout ? 'flex-1 min-w-[10rem]' : 'min-w-0'} flex items-center gap-2 group/name`}>
          <div className="w-3 h-3 rounded-full flex-shrink-0" style={{ backgroundColor: event.color }} />
          <h1 className="min-w-0 truncate text-lg font-bold text-slate-900 max-sm:text-base" title={event.name}>{event.name}</h1>
          <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium tabular-nums text-slate-600" title="Participantes"><Users aria-hidden className="h-3 w-3" />{totalParticipantCount}<span className="sr-only"> participantes</span></span>
          {interestTotal > 0 && <span className="inline-flex shrink-0 items-center gap-1 rounded-full bg-sky-50 px-2 py-0.5 text-xs font-medium tabular-nums text-sky-800" title="Consultas sin reserva"><MessageSquare aria-hidden className="h-3 w-3" />{interestTotal}<span className="sr-only"> consultas sin reserva</span></span>}
        </div>

        <button onClick={()=>{setConfigurationSection('data');setShowEventConfiguration(true)}} disabled={eventIsReadOnly || showEventConfiguration} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-600 hover:border-emerald-300 hover:text-emerald-700 disabled:opacity-40"><Settings className="h-3.5 w-3.5"/>Configurar</button>
        {viewMode !== 'logbook' && <button onClick={()=>{setViewMode('logbook');setSelectionMode(false);setSelectedIds(new Set())}} className="inline-flex min-h-10 items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-600 hover:border-emerald-300 hover:text-emerald-700"><BookOpen className="h-3.5 w-3.5"/>Bitácoras</button>}

		<button onClick={openMembershipHistory} className="flex items-center gap-1.5 px-2.5 py-1.5 text-xs font-medium text-slate-600 bg-white border border-slate-200 rounded-lg hover:border-emerald-300 hover:text-emerald-700 transition max-sm:min-h-11" title="Ver altas, salidas y reactivaciones">
		  <BookOpen className="w-3.5 h-3.5" />
		  Historial
		</button>

        {viewMode !== 'logbook' && (
          <>
            {/* Search + Filter dropdown container */}
            <div className={`${isCompactLayout ? 'order-last basis-full max-w-none' : 'flex-1 max-w-sm'} relative min-w-[14rem]`}>
              {searchPending
                ? <Loader2 className="absolute left-2.5 top-1/2 z-10 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-emerald-500" aria-hidden="true" />
                : <Search className="absolute left-2.5 top-1/2 z-10 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" aria-hidden="true" />}
              <input
                value={searchQuery}
                onChange={e => updateParticipantSearch(e.target.value)}
                placeholder={viewMode === 'kanban' ? 'Buscar contacto…' : 'Buscar participante…'}
                aria-label={viewMode === 'kanban' ? 'Buscar contacto en el tablero' : 'Buscar participante'}
                aria-busy={searchPending}
                className={`w-full rounded-lg border bg-white py-1.5 pl-8 pr-24 text-slate-800 placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500 ${isCompactLayout ? 'min-h-11 text-base' : 'text-sm'} ${activeFilterCount > 0 ? 'border-emerald-400 ring-1 ring-emerald-200' : 'border-slate-200'}`}
              />
              {searchQuery && (
                <button
                  type="button"
                  onClick={() => updateParticipantSearch('')}
                  className={`absolute top-1/2 inline-flex -translate-y-1/2 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 ${isCompactLayout ? 'right-11 h-11 w-11' : 'right-9 h-8 w-8'}`}
                  aria-label="Limpiar búsqueda de participantes"
                >
                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              )}
              {searchPending && <span className="sr-only" role="status">Buscando participantes…</span>}
              <button
                onClick={() => setShowFilterDropdown(!showFilterDropdown)}
                className={`absolute top-1/2 -translate-y-1/2 flex items-center justify-center rounded-md transition ${isCompactLayout ? 'right-0 min-h-11 min-w-11' : 'right-2 p-1'} ${activeFilterCount > 0 ? 'bg-green-100 text-green-700' : 'text-slate-400 hover:text-slate-600 hover:bg-slate-100'}`}
                aria-label="Abrir filtros"
              >
                <Filter className="w-3.5 h-3.5" />
                {activeFilterCount > 0 && (
                  <span className="absolute -top-1 -right-1 w-4 h-4 bg-emerald-600 text-white text-[10px] rounded-full flex items-center justify-center">{activeFilterCount}</span>
                )}
              </button>

              {/* ─── Two-Column Filter Dropdown ─── */}
              {showFilterDropdown && (
                <div className={`${isCompactLayout ? 'fixed inset-0 h-[var(--app-height)] w-full max-h-none rounded-none [&_button]:min-h-11 [&_input]:text-base [&_select]:text-base [&_textarea]:text-base' : 'absolute left-0 top-full mt-1 w-[min(620px,90vw)] max-h-[70vh] rounded-2xl'} bg-white border border-slate-200/80 shadow-2xl shadow-slate-200/50 z-[70] flex flex-col`} onClick={e => e.stopPropagation()}>
                  {/* Header */}
                  <div className="px-4 pt-[max(.75rem,env(safe-area-inset-top))] pb-3 border-b border-slate-100 flex items-center justify-between shrink-0">
                    <div className="flex items-center gap-2.5">
                      <div className="w-1.5 h-4 bg-emerald-500 rounded-full" />
                      <span className="text-sm font-semibold text-slate-800">Filtros</span>
                      {activeFilterCount > 0 && (
                        <span className="text-[10px] font-medium bg-emerald-50 text-emerald-600 px-2 py-0.5 rounded-full">{activeFilterCount} activo{activeFilterCount > 1 ? 's' : ''}</span>
                      )}
                    </div>
                    <div className="flex items-center gap-2">
                      {activeFilterCount > 0 && (
                        <button
                          onClick={() => { setFilterStageIds(new Set()); setFilterTagNames(new Set()); setExcludeFilterTagNames(new Set()); setTagFilterMode('OR'); setFilterHasPhone(false); setPFormulaType('simple'); setPFormulaText(''); setPFormulaIsValid(true); setAppliedFormulaType('simple'); setAppliedFormulaText(''); setFilterDateField('created_at'); setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo(''); setTagSearchQuery(''); setDebouncedTagSearchQuery('') }}
                          className="text-[11px] text-red-400 hover:text-red-600 font-medium transition-colors"
                        >
                          Limpiar todo
                        </button>
                      )}
                      <button onClick={() => setShowFilterDropdown(false)} className="p-1 hover:bg-slate-100 rounded-lg transition-colors min-h-11 min-w-11 flex items-center justify-center" aria-label="Cerrar filtros">
                        <X className="w-4 h-4 text-slate-400" />
                      </button>
                    </div>
                  </div>

                {/* Two-Column Body */}
                <div className={`${isCompactLayout ? 'block overflow-y-auto overscroll-contain' : 'flex overflow-hidden'} flex-1 min-h-0`}>

                  {/* ══ Left Column — Selections ══ */}
                  <div className={`${isCompactLayout ? 'w-full border-b' : 'w-[240px] border-r overflow-y-auto'} shrink-0 border-slate-100 p-3 space-y-4 bg-slate-50/30`}>

                    {/* Stage pills */}
                    {displayStages.length > 0 && (
                      <div>
                        <div className="flex items-center gap-2 mb-2.5">
                          <div className="w-1 h-3.5 bg-slate-300 rounded-full" />
                          <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Etapas</p>
                        </div>
                        <div className="flex flex-wrap gap-1.5">
                          {displayStages.map(stage => {
                            const isActive = filterStageIds.has(stage.id)
                            return (
                              <button
                                key={stage.id}
                                onClick={() => {
                                  const next = new Set(filterStageIds)
                                  if (isActive) next.delete(stage.id); else next.add(stage.id)
                                  setFilterStageIds(next)
                                }}
                                className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium transition-all border ${
                                  isActive ? 'border-transparent text-white shadow-sm' : 'border-slate-200 text-slate-600 hover:bg-white hover:shadow-sm'
                                }`}
                                style={isActive ? { backgroundColor: stage.color } : {}}
                              >
                                <div className="w-2 h-2 rounded-full" style={{ backgroundColor: stage.color }} />
                                {stage.name}
                              </button>
                            )
                          })}
                        </div>
                      </div>
                    )}

                    {/* Date filter */}
                    <div>
                      <div className="flex items-center gap-2 mb-2.5">
                        <div className="w-1 h-3.5 bg-blue-400 rounded-full" />
                        <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Fecha</p>
                      </div>
                      <div className="flex flex-wrap gap-1 mb-2">
                        {PARTICIPANT_DATE_FIELDS.map(f => (
                          <button
                            key={f.key}
                            onClick={() => setFilterDateField(f.key)}
                            className={`px-2 py-1 rounded-lg text-[9px] font-semibold transition-all border ${filterDateField === f.key ? 'bg-blue-500 text-white border-blue-500' : 'border-slate-200 text-slate-500 hover:bg-white'}`}
                          >
                            {f.label}
                          </button>
                        ))}
                      </div>
                      <div className="grid grid-cols-2 gap-1">
                        {PARTICIPANT_DATE_PRESETS.map(p => (
                          <button
                            key={p.key}
                            onClick={() => {
                              if (filterDatePreset === p.key) { setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo('') }
                              else { setFilterDatePreset(p.key); if (p.key !== 'custom') { setFilterDateFrom(''); setFilterDateTo('') } }
                            }}
                            className={`px-2 py-1.5 rounded-lg text-[10px] font-medium transition-all border ${
                              filterDatePreset === p.key ? 'bg-blue-500 text-white border-blue-500 shadow-sm' : 'border-slate-200 text-slate-600 hover:bg-white hover:shadow-sm'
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
                            <OperationalDatePicker mode="date" label="Desde" value={filterDateFrom} onChange={setFilterDateFrom} showQuickValues={false} compact />
                          </div>
                          <div>
                            <label className="text-[9px] font-semibold text-slate-400 uppercase">Hasta</label>
                            <OperationalDatePicker mode="date" label="Hasta" value={filterDateTo} onChange={setFilterDateTo} showQuickValues={false} compact />
                          </div>
                        </div>
                      )}
                      {filterDatePreset && filterDatePreset !== 'custom' && (
                        <div className="mt-2 flex items-center gap-1">
                          <Clock className="w-3 h-3 text-blue-500" />
                          <span className="text-[10px] font-medium text-blue-600">{PARTICIPANT_DATE_PRESETS.find(p => p.key === filterDatePreset)?.label}</span>
                          <button onClick={() => { setFilterDatePreset(''); setFilterDateFrom(''); setFilterDateTo('') }} className="ml-auto p-0.5 hover:bg-slate-100 rounded">
                            <X className="w-2.5 h-2.5 text-slate-400" />
                          </button>
                        </div>
                      )}
                    </div>

                    {/* Has phone toggle */}
                    <div>
                      <button onClick={() => setFilterHasPhone(!filterHasPhone)}
                        className={`flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-[11px] font-medium border transition-colors w-full ${filterHasPhone ? 'bg-emerald-50 border-emerald-300 text-emerald-700' : 'bg-white border-slate-200 text-slate-600 hover:bg-slate-50'}`}
                      >
                        <Phone className="w-3.5 h-3.5" />Solo con teléfono
                      </button>
                    </div>

                    {/* Active tag selections */}
                    {allUniqueTags.length > 0 && (
                      <div>
                        <div className="flex items-center gap-2 mb-2.5">
                          <div className="w-1 h-3.5 bg-emerald-400 rounded-full" />
                          <p className="text-[10px] font-bold text-slate-500 uppercase tracking-widest">Selección</p>
                        </div>
                        {filterTagNames.size === 0 && excludeFilterTagNames.size === 0 ? (
                          <div className="border-2 border-dashed border-slate-200 rounded-xl p-4 text-center">
                            <Tag className="w-5 h-5 text-slate-300 mx-auto mb-1.5" />
                            <p className="text-[11px] text-slate-400">Haz click en las etiquetas para filtrar</p>
                          </div>
                        ) : (
                          <div className="space-y-3">
                            {filterTagNames.size > 0 && (
                              <div>
                                <div className="flex items-center gap-1.5 mb-1.5">
                                  <CheckCircle2 className="w-3 h-3 text-emerald-500" />
                                  <span className="text-[10px] font-semibold text-emerald-600 uppercase tracking-wide">Incluir</span>
                                </div>
                                <div className="flex flex-wrap gap-1">
                                  {Array.from(filterTagNames).map(name => {
                                    const tag = allUniqueTags.find(t => t.name === name)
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
                                <div className="flex items-center gap-1.5 mb-1.5">
                                  <XCircle className="w-3 h-3 text-red-400" />
                                  <span className="text-[10px] font-semibold text-red-500 uppercase tracking-wide">Excluir</span>
                                </div>
                                <div className="flex flex-wrap gap-1">
                                  {Array.from(excludeFilterTagNames).map(name => {
                                    const tag = allUniqueTags.find(t => t.name === name)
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
                        )}
                        <div className="mt-3 pt-3 border-t border-slate-100 space-y-1">
                          <div className="flex items-center gap-2 text-[10px] text-slate-400">
                            <div className="w-3 h-3 rounded-full bg-emerald-500 flex items-center justify-center shrink-0"><CheckSquare className="w-2 h-2 text-white" /></div>
                            <span>Click = incluir</span>
                          </div>
                          <div className="flex items-center gap-2 text-[10px] text-slate-400">
                            <div className="w-3 h-3 rounded-full bg-red-500 flex items-center justify-center shrink-0"><X className="w-2 h-2 text-white" /></div>
                            <span>2do click = excluir</span>
                          </div>
                          <div className="flex items-center gap-2 text-[10px] text-slate-400">
                            <div className="w-3 h-3 rounded-full bg-slate-200 shrink-0" />
                            <span>3ro = quitar</span>
                          </div>
                        </div>
                      </div>
                    )}
                  </div>

                  {/* ══ Right Column — Tag Browser ══ */}
                  <div className={`${isCompactLayout ? 'min-h-fit' : 'min-h-0'} flex-1 flex flex-col min-w-0`}>
                    {allUniqueTags.length > 0 && (
                      <>
                        {/* Top controls */}
                        <div className="p-3 pb-0 shrink-0 space-y-2.5">
                          {/* Simple / Advanced tabs */}
                          <div className="flex rounded-xl border border-slate-200 bg-slate-50/50 overflow-hidden">
                            <button type="button" onClick={() => setPFormulaType('simple')}
                              className={`flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-[11px] font-semibold transition-all ${pFormulaType === 'simple' ? 'bg-emerald-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white hover:text-slate-700'}`}>
                              <FileText className="w-3.5 h-3.5" />Simple
                            </button>
                            <button type="button" onClick={() => setPFormulaType('advanced')}
                              className={`flex-1 flex items-center justify-center gap-1.5 px-3 py-2 text-[11px] font-semibold transition-all ${pFormulaType === 'advanced' ? 'bg-violet-500 text-white shadow-sm' : 'text-slate-500 hover:bg-white hover:text-slate-700'}`}>
                              <Code className="w-3.5 h-3.5" />Avanzado
                            </button>
                          </div>

                          {/* AND/OR toggle in simple mode */}
                          {pFormulaType === 'simple' && (
                            <div className="flex items-center gap-2">
                              <span className="text-[10px] font-semibold text-slate-500 uppercase tracking-wide">Modo:</span>
                              <div className="flex rounded-lg border border-slate-200 overflow-hidden">
                                <button type="button" onClick={() => setTagFilterMode('OR')}
                                  className={`px-3 py-1 text-[10px] font-bold transition-all ${tagFilterMode === 'OR' ? 'bg-emerald-500 text-white' : 'text-slate-500 hover:bg-slate-50'}`}>
                                  OR
                                </button>
                                <button type="button" onClick={() => setTagFilterMode('AND')}
                                  className={`px-3 py-1 text-[10px] font-bold transition-all ${tagFilterMode === 'AND' ? 'bg-amber-500 text-white' : 'text-slate-500 hover:bg-slate-50'}`}>
                                  AND
                                </button>
                              </div>
                              <span className="text-[10px] text-slate-400">{tagFilterMode === 'OR' ? 'Cualquiera' : 'Todas'}</span>
                            </div>
                          )}
                        </div>

                        {/* Simple mode — tag search + grid */}
                        {pFormulaType === 'simple' ? (
                          <div className={`${isCompactLayout ? 'overflow-visible' : 'flex-1 overflow-y-auto'} p-3 space-y-2`}>
                            <div className="relative">
                              {tagSearchPending
                                ? <Loader2 className="absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 animate-spin text-emerald-500" aria-hidden="true" />
                                : <Search className="absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" aria-hidden="true" />}
                              <input
                                type="text"
                                placeholder="Buscar etiqueta..."
                                value={tagSearchQuery}
                                onChange={(e) => setTagSearchQuery(e.target.value)}
                                aria-busy={tagSearchPending}
                                className="w-full rounded-lg border border-slate-200 bg-white py-1.5 pl-8 pr-9 text-xs outline-none transition placeholder:text-slate-400 focus:border-transparent focus:ring-2 focus:ring-emerald-500"
                              />
                              {tagSearchQuery && (
                                <button
                                  type="button"
                                  onClick={() => { setTagSearchQuery(''); setDebouncedTagSearchQuery('') }}
                                  className="absolute right-1 top-1/2 inline-flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                                  aria-label="Limpiar búsqueda de etiquetas"
                                >
                                  <X className="h-3.5 w-3.5" aria-hidden="true" />
                                </button>
                              )}
                              {tagSearchPending && <span className="sr-only" role="status">Actualizando etiquetas…</span>}
                            </div>
                            <div className="flex flex-wrap gap-1.5">
                              {allUniqueTags.filter(t => t.name.toLowerCase().includes(debouncedTagSearchQuery.toLowerCase())).map(tag => {
                                const isInclude = filterTagNames.has(tag.name)
                                const isExclude = excludeFilterTagNames.has(tag.name)
                                return (
                                  <button
                                    key={tag.name}
                                    onClick={() => {
                                      if (!isInclude && !isExclude) {
                                        setFilterTagNames(prev => new Set(prev).add(tag.name))
                                      } else if (isInclude) {
                                        const ni = new Set(filterTagNames); ni.delete(tag.name); setFilterTagNames(ni)
                                        setExcludeFilterTagNames(prev => new Set(prev).add(tag.name))
                                      } else {
                                        const ne = new Set(excludeFilterTagNames); ne.delete(tag.name); setExcludeFilterTagNames(ne)
                                      }
                                    }}
                                    className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium transition-all border ${
                                      isInclude ? 'text-white border-transparent shadow-sm ring-2 ring-offset-1 ring-emerald-300'
                                      : isExclude ? 'text-white/90 border-transparent shadow-sm line-through ring-2 ring-offset-1 ring-red-300'
                                      : 'border-slate-200 text-slate-600 hover:bg-white hover:shadow-sm'
                                    }`}
                                    style={isInclude || isExclude ? { backgroundColor: tag.color || '#6b7280' } : {}}
                                  >
                                    {!isInclude && !isExclude && <div className="w-2 h-2 rounded-full" style={{ backgroundColor: tag.color || '#6b7280' }} />}
                                    {isInclude && <CheckCircle2 className="w-3 h-3" />}
                                    {isExclude && <XCircle className="w-3 h-3" />}
                                    {tag.name}
                                    <span className="text-[9px] opacity-70">({tag.count})</span>
                                  </button>
                                )
                              })}
                            </div>
                          </div>
                        ) : (
                          /* Advanced mode — formula editor */
                          <div className={`${isCompactLayout ? 'overflow-visible' : 'flex-1 overflow-y-auto'} p-3`}>
                            <FormulaEditor
                              value={pFormulaText}
                              onChange={setPFormulaText}
                              onValidChange={setPFormulaIsValid}
                              tags={allUniqueTags.map(t => ({ name: t.name, color: t.color }))}
                              placeholder={'Ej: "kommo" and not in ("iquitos" or "conf_03-jun")'}
                            />
                            {pFormulaText && !pFormulaIsValid && (
                              <div className="mt-2 flex items-center gap-1.5 text-red-500 text-[11px]">
                                <AlertCircle className="w-3.5 h-3.5" />Fórmula no válida
                              </div>
                            )}
                          </div>
                        )}
                      </>
                    )}
                    {allUniqueTags.length === 0 && (
                      <div className="flex-1 flex items-center justify-center p-6">
                        <div className="text-center">
                          <Tag className="w-6 h-6 text-slate-300 mx-auto mb-2" />
                          <p className="text-xs text-slate-400">No hay etiquetas disponibles</p>
                        </div>
                      </div>
                    )}
                  </div>
                </div>

                {/* Footer — Aplicar */}
                <div className="px-4 pt-3 pb-[max(.75rem,env(safe-area-inset-bottom))] border-t border-slate-100 shrink-0 bg-white sm:rounded-b-2xl">
                  <button
                    onClick={() => {
                      setAppliedFormulaType(pFormulaType)
                      setAppliedFormulaText(pFormulaType === 'advanced' ? pFormulaText : '')
                      setShowFilterDropdown(false)
                    }}
                    disabled={pFormulaType === 'advanced' && !pFormulaIsValid}
                    className="w-full px-4 py-2.5 bg-emerald-600 text-white rounded-xl hover:bg-emerald-700 active:bg-emerald-800 disabled:opacity-50 disabled:cursor-not-allowed transition-all text-sm font-semibold shadow-sm shadow-emerald-200 hover:shadow-md hover:shadow-emerald-200"
                  >
                    Aplicar
                  </button>
                </div>
              </div>
            )}
          </div>
          </>
        )}

        {/* View toggle */}
        {viewMode !== 'logbook' && <div className="inline-flex items-center border border-slate-200 rounded-lg overflow-hidden flex-shrink-0">
          <button onClick={() => { setViewMode('kanban'); setSelectionMode(false); setSelectedIds(new Set()) }} aria-label="Vista Kanban" className={`inline-flex min-h-11 min-w-11 items-center justify-center gap-1 px-2 py-1.5 text-xs font-medium transition sm:min-h-0 sm:min-w-0 ${viewMode === 'kanban' ? 'bg-emerald-50 text-emerald-700' : 'text-slate-500 hover:bg-slate-50'}`}>
            <LayoutGrid className="w-3.5 h-3.5" />
          </button>
          <button onClick={() => { setViewMode('list'); setSelectionMode(false); setSelectedIds(new Set()) }} aria-label="Vista de lista" className={`inline-flex min-h-11 min-w-11 items-center justify-center gap-1 px-2 py-1.5 text-xs font-medium transition sm:min-h-0 sm:min-w-0 ${viewMode === 'list' ? 'bg-emerald-50 text-emerald-700' : 'text-slate-500 hover:bg-slate-50'}`}>
            <List className="w-3.5 h-3.5" />
          </button>
        </div>}

        {viewMode === 'kanban' && (
          <button
            onClick={beginStageEditMode}
            disabled={eventIsReadOnly}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 border border-slate-300 rounded-lg text-sm text-slate-600 hover:bg-slate-50 transition-colors flex-shrink-0 disabled:cursor-not-allowed disabled:bg-slate-100 disabled:text-slate-400 max-sm:min-h-11"
            title={eventIsReadOnly ? 'El evento está cerrado' : 'Editar etapas'}
          >
            <PenLine className="w-4 h-4" />
            <span className="hidden sm:inline">Editar etapas</span>
          </button>
        )}

        {/* ─── "Más" dropdown menu ─── */}
        {viewMode !== 'logbook' && <div ref={moreMenuRef} className="relative flex-shrink-0">
          <button
            onClick={() => setShowMoreMenu(v => !v)}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 border rounded-lg text-sm transition-colors max-sm:min-h-11 ${
              showMoreMenu ? 'border-slate-400 bg-slate-100 text-slate-700'
                : 'border-slate-300 hover:bg-slate-50 text-slate-600'
            }`}
            title="Más acciones"
          >
            <MoreHorizontal className="w-4 h-4" />
            <span className="hidden sm:inline">Más</span>
            <ChevronDown className={`w-3.5 h-3.5 transition-transform ${showMoreMenu ? 'rotate-180' : ''}`} />
          </button>

          {showMoreMenu && (
            <div className={`${isCompactLayout ? 'fixed inset-x-3 bottom-[max(.75rem,env(safe-area-inset-bottom))] max-h-[calc(var(--app-height)-5rem)] overflow-y-auto rounded-2xl' : 'absolute right-0 top-full mt-1.5 w-56 rounded-xl overflow-hidden'} bg-white border border-slate-200 shadow-xl z-[70] py-1`}>
              {/* 1. Agregar contacto */}
              <button
                onClick={() => { setAddParticipantError(''); setAddTab('search'); setShowAddModal(true); setShowMoreMenu(false) }}
                disabled={eventIsReadOnly}
                title={eventIsReadOnly ? 'El evento está cerrado' : 'Buscar contactos para agregar'}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-emerald-700 font-medium hover:bg-emerald-50 transition-colors disabled:cursor-not-allowed disabled:text-slate-400 disabled:hover:bg-white"
              >
                <UserPlus className="w-4 h-4 text-emerald-500" />
                Agregar contacto
              </button>

              {/* 2. Envío masivo */}
              <button
                onClick={async () => {
                  setShowMoreMenu(false)
                  fetchDevices()
                  try {
                    const res = await fetch('/api/campaigns', { headers: { Authorization: `Bearer ${getToken()}` } })
                    const data = await res.json()
                    const prefix = `Envío - ${event?.name || ''}`
                    const count = (data.campaigns || []).filter((c: any) => c.name.startsWith(prefix)).length
                    setCampaignInitialName(`${prefix} #${(count + 1).toString().padStart(3, '0')}`)
                  } catch { setCampaignInitialName(`Envío - ${event?.name || ''}`) }
                  setShowCampaignModal(true)
                }}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
              >
                <Send className="w-4 h-4 text-slate-400" />
                Envío masivo
              </button>

              {/* 3. Sincronizar Google */}
              {googleConnected && (
                <button
                  onClick={() => { setShowGoogleSyncModal(true); fetchGoogleSyncStatus(); setShowMoreMenu(false) }}
                  className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
                >
                  <RefreshCw className="w-4 h-4 text-slate-400" />
                  Sincronizar Google
                </button>
              )}

              {/* 4. Registrar contacto */}
              <button
                onClick={() => { setAddParticipantError(''); setAddTab('manual'); setShowAddModal(true); setShowMoreMenu(false) }}
                disabled={eventHasMembershipRules || eventIsReadOnly}
                title={eventIsReadOnly ? 'El evento está cerrado' : eventHasMembershipRules ? 'Disponible solo para eventos sin reglas' : 'Crear y agregar un contacto'}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-left text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:cursor-not-allowed disabled:text-slate-400 disabled:hover:bg-white"
              >
                <Plus className="w-4 h-4 text-slate-400" />
                <span>
                  <span className="block">Registrar contacto</span>
                  {eventHasMembershipRules && <span className="block text-[10px] font-normal text-amber-600">Requiere un evento sin reglas</span>}
                </span>
              </button>

              <button
                type="button"
                disabled={showEventConfiguration}
                onClick={() => { setConfigurationSection('interests'); setShowEventConfiguration(true); setShowMoreMenu(false) }}
                className="flex min-h-11 w-full items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 disabled:opacity-40"
              >
                <Bot className="h-4 w-4 text-slate-400" />Consultas del bot
              </button>
              {/* 5. Editar etapas */}
              <button
                onClick={beginStageEditMode}
                disabled={eventIsReadOnly || showEventConfiguration}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:cursor-not-allowed disabled:text-slate-400 disabled:hover:bg-white"
              >
                <PenLine className="w-4 h-4 text-slate-400" />
                Editar etapas
              </button>

              <button
                onClick={() => { setViewMode('kanban'); setSelectedIds(new Set()); setSelectionMode(true); setShowMoreMenu(false) }}
                disabled={eventIsReadOnly || displayStages.length === 0}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:cursor-not-allowed disabled:text-slate-400 disabled:hover:bg-white"
              >
                <CheckSquare className="w-4 h-4 text-slate-400" />
                Seleccionar participantes
              </button>

              <button
                onClick={handleDuplicateEvent}
                disabled={duplicatingEvent || showEventConfiguration}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors disabled:opacity-50"
              >
                {duplicatingEvent ? <Loader2 className="w-4 h-4 text-slate-400 animate-spin" /> : <Copy className="w-4 h-4 text-slate-400" />}
                Duplicar evento
              </button>

              <div className="my-1 border-t border-slate-100" />

              {/* 6. Exportar */}
              <button
                onClick={() => { setExportScope(activeFilterCount > 0 ? 'filtered' : 'all'); setShowExportModal(true); setShowMoreMenu(false) }}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
              >
                <Download className="w-4 h-4 text-slate-400" />
                Exportar
              </button>

              {/* 7. Bitácora */}
              <button
                onClick={() => { setViewMode('logbook'); setSelectionMode(false); setSelectedIds(new Set()); setShowMoreMenu(false) }}
                className="w-full min-h-11 flex items-center gap-3 px-4 py-2.5 text-sm text-slate-700 hover:bg-slate-50 transition-colors"
              >
                <BookOpen className="w-4 h-4 text-slate-400" />
                Bitácora
              </button>
            </div>
          )}
        </div>}
      </div>

      {eventIsReadOnly && (
        <div className="mb-2 flex shrink-0 items-start gap-2.5 rounded-xl border border-slate-200 bg-slate-50 px-4 py-3 text-sm text-slate-700">
          <Lock className="mt-0.5 h-4 w-4 shrink-0 text-slate-500" />
          <div>
            <p className="font-semibold">Evento de solo lectura</p>
            <p className="mt-0.5 text-xs text-slate-500">Puedes consultar participantes, historial y oportunidades relacionadas, pero no agregar, mover ni retirar personas.</p>
          </div>
        </div>
      )}

      {viewMode === 'kanban' && (participantFilters || selectionMode) && <p className="mb-2 text-xs font-medium text-slate-600">La selección y los filtros de participantes ocultan las consultas sin inscripción.</p>}
      {viewMode !== 'logbook' && (board.error || (board.actionError && (!activeInterest || !showDetailPanel))) && <div role="alert" className="mb-2 flex flex-wrap items-center gap-2 rounded-xl bg-amber-50 px-3 text-sm text-amber-900">
        <span className="min-w-0 flex-1">{board.actionError || board.error}</span>
        <button type="button" className="min-h-11 font-semibold underline" onClick={() => { board.clearActionError(); board.reload() }}>Actualizar</button>
      </div>}

      {/* ═══ Kanban View ═══ */}
      {viewMode === 'kanban' && (
        <CrmPipelineDndContext stages={[...automaticLanes, ...displayStages.map(stage => ({ id: stage.id, name: stage.name, color: stage.color })), { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, name: 'Sin etapa', color: '#64748b' }]} onSessionChange={handleAccessibleDragSession} disabled={eventIsReadOnly}>
        <div className="flex-1 min-h-0 flex flex-col animate-view-enter">
          <div ref={topScrollRef} onScroll={handleTopScroll} className="overflow-x-auto kanban-scroll-top flex-shrink-0" style={{ height: 12 }}>
            <div style={{ width: `${kanbanColumnCount * 288}px`, height: 1 }} />
          </div>
          <div ref={kanbanRef} onScroll={handleKanbanScroll} className="overflow-x-auto flex-1 min-h-0 kanban-scroll">
            <div className="flex gap-3 h-full" style={{ minWidth: `${kanbanColumnCount * 288}px` }}>
              {renderedStageData.map((stageItem) => (
                <VirtualKanbanColumn
                  key={stageItem.id}
                  board={board}
                  openInterest={openInterest}
                  canManageInterest={event.status === 'active'}
                  acceptsInterestDrop={Boolean(draggedInterest && !draggedInterest.stage_id && !draggedInterest.needs_review && (stageItem.id !== 'interest:review' || draggedInterest.can_manage))}
                  column={stageItem}
                  totalCount={stageItem.total_count}
                  hasMore={stageItem.has_more}
                  loadingMore={loadingMoreStages.has(stageItem.id)}
                  onLoadMore={() => loadMoreForStage(stageItem.id)}
                  selectedIds={selectedIds}
                  detailParticipantId={interestFocus}
                  draggedId={draggedId}
                  dragOverColumn={dragOverColumn}
                  selectionMode={selectionMode}
                  onToggleSelection={toggleSelection}
                  onOpenDetail={openDetailPanel}
                  onDelete={handleDeleteParticipant}
                  onAccessibleDrop={handleAccessibleParticipantDrop}
                  canDragParticipants={!eventIsReadOnly}
                  stageOptions={displayStages}
                  onParticipantStageChange={handleStageChange}
                  compactLayout={isCompactLayout}
                />
              ))}
              {unassignedData.total_count > 0 && (
                <VirtualKanbanColumn
                  key={CRM_PIPELINE_UNASSIGNED_STAGE_ID}
                  board={board}
                  openInterest={openInterest}
                  canManageInterest={event.status === 'active'}
                  column={{ id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, name: 'Sin etapa', color: '#64748b', participants: unassignedData.participants }}
                  totalCount={unassignedData.total_count}
                  hasMore={unassignedData.has_more}
                  loadingMore={loadingMoreStages.has(CRM_PIPELINE_UNASSIGNED_STAGE_ID)}
                  onLoadMore={() => loadMoreForStage(CRM_PIPELINE_UNASSIGNED_STAGE_ID)}
                  selectedIds={selectedIds}
                  detailParticipantId={interestFocus}
                  draggedId={draggedId}
                  dragOverColumn={dragOverColumn}
                  selectionMode={selectionMode}
                  onToggleSelection={toggleSelection}
                  onOpenDetail={openDetailPanel}
                  onDelete={handleDeleteParticipant}
                  onAccessibleDrop={handleAccessibleParticipantDrop}
                  canManageStage={false}
                  canDragParticipants={!eventIsReadOnly}
                  stageOptions={displayStages}
                  onParticipantStageChange={handleStageChange}
                  compactLayout={isCompactLayout}
                />
              )}
            </div>
          </div>
        </div>
        </CrmPipelineDndContext>
      )}

      {/* ═══ List View — Virtualized ═══ */}
      {viewMode === 'list' && (
        <div className="flex-1 min-h-0 flex flex-col animate-view-enter">
          <div className={`${isCompactLayout ? 'hidden' : 'bg-slate-50 border-b-2 border-slate-200 flex-shrink-0'}`}>
            <div className="flex">
              <div className="px-3 py-2.5 text-[11px] font-semibold text-slate-500 uppercase tracking-wider w-[220px]">Participante</div>
              <div className="px-3 py-2.5 text-[11px] font-semibold text-slate-500 uppercase tracking-wider w-[110px]">Etapa</div>
              <div className="px-3 py-2.5 text-[11px] font-semibold text-slate-500 uppercase tracking-wider w-[180px]">Etiquetas</div>
              <div className="px-3 py-2.5 text-[11px] font-semibold text-slate-500 uppercase tracking-wider flex-1">Observaciones</div>
              <div className="px-3 py-2.5 w-[40px]"></div>
            </div>
          </div>
          <div ref={listScrollRef} className="flex-1 min-h-0 overflow-auto">
            {listParticipants.length > 0 ? (
              <div style={{ height: listVirtualizer.getTotalSize(), position: 'relative', width: '100%' }}>
                {listVirtualizer.getVirtualItems().map((vr) => {
                  const p = listParticipants[vr.index]
                  const obs = listObservations.get(p.id)
                  return (
                    <div key={p.id} ref={listVirtualizer.measureElement} data-index={vr.index}
                      className={isCompactLayout ? 'px-2 pb-2' : undefined}
                      style={{ position: 'absolute', top: 0, left: 0, width: '100%', transform: `translateY(${vr.start}px)` }}
                    >
                      <div
                        className={`${isCompactLayout ? 'flex flex-col rounded-xl border border-slate-200 bg-white p-3 shadow-sm' : 'flex items-start group border-b border-slate-200/80'} hover:bg-emerald-50/40 hover:shadow-sm transition-all duration-150 cursor-pointer ${
                          detailParticipant?.id === p.id ? 'bg-emerald-100 border-l-[3px] border-l-emerald-500 shadow-sm ring-1 ring-emerald-200/60' : 'border-l-[3px] border-l-transparent'
                        }`}
                        onClick={() => openDetailPanel(p)}
                      >
                        <div className={isCompactLayout ? 'w-full' : 'px-3 py-2.5 w-[220px]'}>
                          <div className="flex items-center gap-2.5">
                            <div className="w-8 h-8 bg-emerald-50 rounded-full flex items-center justify-center shrink-0">
                              <span className="text-emerald-700 text-xs font-semibold">{(p.name || '?').charAt(0).toUpperCase()}</span>
                            </div>
                            <div className="min-w-0">
                              <p className="text-[13px] font-medium text-slate-900 truncate">{p.name || 'Sin nombre'} {p.last_name || ''}</p>
                              {p.phone && <p className="text-[11px] text-slate-500 mt-0.5">{p.phone}</p>}
                            </div>
                          </div>
                        </div>
                        <div className={isCompactLayout ? 'mt-3 w-full' : 'px-3 py-2.5 w-[110px]'} onClick={isCompactLayout ? event => event.stopPropagation() : undefined}>
                          {isCompactLayout && !eventIsReadOnly ? (
                            <label className="block text-[11px] font-medium text-slate-500">
                              Mover a etapa
                              <select
                                value={p.stage_id || ''}
                                onChange={event => {
                                  if (event.target.value && event.target.value !== p.stage_id) handleStageChange(p.id, event.target.value)
                                }}
                                className="mt-1 min-h-11 w-full rounded-lg border border-slate-200 bg-white px-3 text-base text-slate-700 focus:border-emerald-500 focus:outline-none focus:ring-2 focus:ring-emerald-500/30"
                                aria-label={`Mover a etapa a ${p.name || 'participante'}`}
                              >
                                {!p.stage_id && <option value="">Sin etapa</option>}
                                {displayStages.map(stage => <option key={stage.id} value={stage.id}>{stage.name}</option>)}
                              </select>
                            </label>
                          ) : p.stage_name ? (
                            <span className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-full text-[10px] font-semibold text-white" style={{ backgroundColor: p.stage_color || '#94a3b8' }}>
                              {p.stage_name}
                            </span>
                          ) : <span className="text-[10px] text-slate-400 italic">Sin etapa</span>}
                        </div>
                        <div className={isCompactLayout ? 'mt-3 w-full' : 'px-3 py-2.5 w-[180px]'}>
                          {p.tags && p.tags.length > 0 ? (
                            <div className="flex flex-wrap gap-1">
                              {p.tags.slice(0, 3).map(tag => (
                                <span key={tag.id} className="px-1.5 py-0.5 text-[10px] rounded-full text-white font-medium" style={{ backgroundColor: tag.color || '#6b7280' }}>{tag.name}</span>
                              ))}
                              {p.tags.length > 3 && <span className="text-[10px] text-slate-400">+{p.tags.length - 3}</span>}
                            </div>
                          ) : <span className="text-[10px] text-slate-300">—</span>}
                        </div>
                        <div className={`${isCompactLayout ? 'mt-3 w-full border-t border-slate-100 pt-3' : 'px-3 py-2.5 flex-1'} cursor-pointer hover:bg-slate-50 rounded-lg transition-colors`}
                          onClick={(e) => { e.stopPropagation(); if (obs && obs.length > 0) { setListHistoryParticipant(p) } }}
                        >
                          {loadingListObs.has(p.id) ? (
                            <div className="flex items-center gap-2">
                              <div className="animate-spin rounded-full h-3 w-3 border border-slate-200 border-t-emerald-500" />
                              <span className="text-[10px] text-slate-400">Cargando...</span>
                            </div>
                          ) : obs && obs.length > 0 ? (
                            <div className="space-y-1">
                              {obs.slice(0, 2).map(o => (
                                <div key={o.id} className="flex items-start gap-1.5">
                                  <span className="shrink-0 mt-0.5 text-[10px]">{o.type === 'call' ? '📞' : o.type === 'note' ? '📝' : '↕'}</span>
                                  <p className="text-[11px] text-slate-600 leading-tight">{(o.notes || '').replace(/^\(sinc\)\s*/i, '')}</p>
                                  <span className="shrink-0 text-[9px] text-slate-400 mt-0.5 whitespace-nowrap">{formatDistanceToNow(new Date(o.created_at), { locale: es, addSuffix: false })}</span>
                                </div>
                              ))}
                              {obs.length > 2 && (
                                <span className="text-[10px] text-emerald-600 font-medium inline-flex items-center gap-0.5">
                                  <Maximize2 className="w-3 h-3" /> Ver {obs.length} observaciones
                                </span>
                              )}
                            </div>
                          ) : <span className="text-[10px] text-slate-300 italic">Sin observaciones</span>}
                        </div>
                        <div className={isCompactLayout ? 'mt-2 flex w-full justify-end' : 'px-3 py-2.5 w-[40px]'}>
                          {!eventIsReadOnly && (
                            <button onClick={(e) => { e.stopPropagation(); handleDeleteParticipant(p.id) }} className={`p-1 text-slate-300 hover:text-red-500 transition-opacity ${isCompactLayout ? 'opacity-100 min-h-11 min-w-11 flex items-center justify-center' : 'opacity-0 group-hover:opacity-100'}`} title="Sacar del evento" aria-label="Sacar participante del evento">
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          )}
                        </div>
                      </div>
                    </div>
                  )
                })}
              </div>
            ) : (
              <div className="flex flex-col items-center justify-center py-16 text-slate-400">
                <Users className="w-10 h-10 mb-2 text-slate-300" />
                <p className="text-sm">No se encontraron participantes</p>
              </div>
            )}
            {listLoading && (
              <div className="flex items-center justify-center py-3">
                <div className="animate-spin rounded-full h-5 w-5 border-2 border-slate-200 border-t-emerald-500" />
              </div>
            )}
          </div>
        </div>
      )}

      {/* ═══ Logbook (Bitácora) View ═══ */}
      {viewMode === 'logbook' && <EventLogbooksWorkspace key={eventId} eventId={eventId} eventName={event.name} eventDate={event.event_date} eventEnd={event.event_end} readOnly={eventIsReadOnly} currentFilter={getSnapshotFilterBody()} onBack={()=>setViewMode('kanban')}/>}
      <EventConfigurationWindow open={showEventConfiguration} eventId={eventId} initialSection={configurationSection} onClose={()=>setShowEventConfiguration(false)} onSaved={async (_id, section, result) => {
        if (section === 'bot') return
        if (section === 'stages') applyStageManagementResponse(result)
        else { await fetchEvent(); await fetchParticipantsPaginated(); if (viewMode === 'list') await fetchListParticipants(true) }
      }}/>

      {/* ═══ List History Modal ═══ */}
      {listHistoryParticipant && (
        <ObservationHistoryModal
          isOpen={true}
          onClose={() => setListHistoryParticipant(null)}
          participantId={listHistoryParticipant.id}
          eventId={eventId}
          contactId={listHistoryParticipant.contact_id}
          name={listHistoryParticipant.name || 'Sin nombre'}
          observations={listObservations.get(listHistoryParticipant.id) || []}
          onObservationChange={() => {
            fetchBatchObservations([listHistoryParticipant.id])
          }}
        />
      )}

      {/* ═══ Operational participant detail with an honest Event context ═══ */}
      {(detailParticipant || activeInterest) && (
        <OperationalWindowShell
          open={showDetailPanel || showInlineChat}
          storageKey="clarin:crm-event-participant-window"
          storageScope={crmWindowStorageScope}
          title={event?.name || 'Evento'}
          eyebrow={activeInterest ? 'Atención del evento' : 'Participación en evento'}
          description={activeInterest ? activeInterest.name : (event.name + ' · ' + (detailParticipant?.stage_name || 'Sin etapa'))}
          icon={Users}
          defaultMode="docked"
          defaultWidth={1120}
          defaultHeight={820}
          minWidth={560}
          minHeight={520}
          dockedWidth={760}
          temporaryMode={crmMessageTemporaryMode(whatsappChat.crmPhase)}
          motionProfile="smooth"
          align="right"
          overlayZIndex={110}
          temporaryOverlaySelector="[data-task-editor-modal], [data-task-detail-window], [data-task-picker-backdrop], [data-task-destructive-dialog], [data-operational-picker-backdrop], [data-operational-confirmation]"
          onRequestClose={() => { if (!canLeaveDetail()) return; setShowDetailPanel(false); resetInlineChatState() }}
          contentClassName="min-h-0 flex-1 overflow-hidden"
        >
          <CrmDetailWorkspace
            chatOpen={showInlineChat && Boolean(inlineChatId)}
            onBackToDetail={closeInlineChatAndRestoreFocus}
            chat={showInlineChat && inlineChatId ? (
              <ChatPanel
                chatId={inlineChatId}
                deviceId={inlineChatDeviceId}
                device={whatsappChat.device || undefined}
                initialChat={whatsappChat.chat || undefined}
                readOnly={whatsappChat.readOnly}
                readOnlyReason={whatsappChat.readOnlyReason}
                onClose={closeInlineChatAndRestoreFocus}
                className="h-full"
              />
            ) : undefined}
            detail={activeInterest ? (
              <div className="h-full min-h-0 overflow-y-auto overscroll-contain" key={activeInterest.contact_id}>
                <EventInterestDetail event={event} board={board} row={activeInterest} stages={displayStages} readOnly={event.status !== 'active'}
                  onParticipant={id => openDetailPanel({ id, event_id: eventId, contact_id: activeInterest.contact_id, name: activeInterest.name, phone: activeInterest.phone, status: activeInterest.status })} />
                <ContactDetailSurface
                  ref={contactDetailRef}
                  contactId={activeInterest.contact_id}
                  context={{ type: 'contact', id: activeInterest.contact_id }}
                  initialContact={{ id: activeInterest.contact_id, name: activeInterest.name, phone: activeInterest.phone, extra_phones: [], structured_tags: [], custom_field_values: [] }}
                  hideHeader parentOwnsScroll
                  onClose={() => { setShowDetailPanel(false); resetInlineChatState() }}
                  onSendMessage={handleSendWhatsApp}
                  sendingMessage={whatsappChat.pending}
                  messageError={whatsappChat.error}
                  messageNotice={whatsappChat.notice}
                  messageDisabled={whatsappChat.messageDisabled}
                  checkingMessage={whatsappChat.checkingAvailability}
                  messageLabel={whatsappChat.messageLabel}
                  onPrepareMessage={whatsappChat.prepare}
                  onRetryMessage={whatsappChat.canRetry ? whatsappChat.retry : undefined}
                  onContactChange={() => board.reload()}
                />
              </div>
            ) : !detailParticipant ? null : detailParticipant.contact_id ? (
              <ContactDetailSurface
                ref={contactDetailRef}
                contactId={detailParticipant.contact_id}
                context={{ type: 'event_participant', id: detailParticipant.id }}
                initialContact={{
                  id: detailParticipant.contact_id,
                  name: detailParticipant.name,
                  last_name: detailParticipant.last_name,
                  short_name: detailParticipant.short_name,
                  phone: detailParticipant.phone,
                  email: detailParticipant.email,
                  age: detailParticipant.age,
                  dni: detailParticipant.dni,
                  birth_date: detailParticipant.birth_date,
                  company: detailParticipant.company,
                  address: detailParticipant.address,
                  distrito: detailParticipant.distrito,
                  ocupacion: detailParticipant.ocupacion,
                  structured_tags: detailParticipant.tags || [],
                  extra_phones: [],
                  custom_field_values: [],
                }}
                quickActions={board.forParticipant(detailParticipant) && <button type="button" className="inline-flex min-h-11 items-center gap-2 rounded-xl bg-emerald-50 px-3 text-xs font-semibold text-emerald-800 hover:bg-emerald-100" onClick={() => openInterest(board.forParticipant(detailParticipant)!)}><Bot className="h-4 w-4" />Ver atención del bot<ChevronRight className="h-4 w-4" /></button>}
                title="Detalles"
                subtitle="Contacto y participación en el evento"
                contextActionsDisabled={eventIsReadOnly || detailParticipant.membership_state === 'inactive'}
                hideHeader
                onClose={() => { setShowDetailPanel(false); resetInlineChatState() }}
                onSendMessage={(phone: string) => handleSendWhatsApp(phone)}
                sendingMessage={whatsappChat.pending}
                messageError={whatsappChat.error}
                messageNotice={whatsappChat.notice}
                messageDisabled={whatsappChat.messageDisabled}
                checkingMessage={whatsappChat.checkingAvailability}
                messageLabel={whatsappChat.messageLabel}
                onPrepareMessage={whatsappChat.prepare}
                onRetryMessage={whatsappChat.canRetry ? whatsappChat.retry : undefined}
                onContactChange={(contact) => {
                  updateParticipantInStages(detailParticipant.id, participant => mergeContactProfileIntoParticipant(participant, contact))
                  setDetailParticipant(current => current ? mergeContactProfileIntoParticipant(current, contact) : current)
                }}
                onObservationChange={() => {
                  if (viewMode === 'list') {
                    setListObservations(new Map())
                    setLoadingListObs(new Set())
                  }
                }}
                contextSummary={(
                  <EventParticipantContextPanel
                    embedded
                    participant={detailParticipant}
                    eventName={event?.name || 'Evento'}
                    stages={displayStages.map(stage => ({ id: stage.id, name: stage.name, color: stage.color }))}
                    relatedLeads={detailParticipant.related_leads || []}
                    relatedLeadsLoading={detailParticipantLoading}
                    relatedLeadsError={detailParticipantError}
                    readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'}
                    readOnlyReason={eventIsReadOnly ? 'event' : detailParticipant.membership_state === 'inactive' ? 'participant' : undefined}
                    onStageChange={(stageId) => handleStageChange(detailParticipant.id, stageId)}
                    onRetryRelatedLeads={() => openDetailPanel(detailParticipant)}
                  />
                )}
                contextActivity={<ScopedActivityPanel scope={{ kind: 'event_participant', eventId, participantId: detailParticipant.id, contactId: detailParticipant.contact_id }} description="Solo registros ligados directamente a esta participación." readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'} onChange={() => { if (viewMode === 'list') { setListObservations(new Map()); setLoadingListObs(new Set()) } }} />}
                relatedTasks={<RelatedTasksPanel scope={{ contactId: detailParticipant.contact_id, eventId }} readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'} />}
              />
            ) : (
              <DetachedEventParticipantDetail
                onDirtyChange={reportDetachedDirty}
                participant={detailParticipant}
                eventName={event?.name || 'Evento'}
                readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'}
                context={(
                  <EventParticipantContextPanel
                    embedded
                    participant={detailParticipant}
                    eventName={event?.name || 'Evento'}
                    stages={displayStages.map(stage => ({ id: stage.id, name: stage.name, color: stage.color }))}
                    relatedLeads={detailParticipant.related_leads || []}
                    relatedLeadsLoading={detailParticipantLoading}
                    relatedLeadsError={detailParticipantError}
                    readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'}
                    readOnlyReason={eventIsReadOnly ? 'event' : detailParticipant.membership_state === 'inactive' ? 'participant' : undefined}
                    onStageChange={(stageId) => handleStageChange(detailParticipant.id, stageId)}
                    onRetryRelatedLeads={() => openDetailPanel(detailParticipant)}
                  />
                )}
                activity={<ScopedActivityPanel embedded scope={{ kind: 'event_participant', eventId, participantId: detailParticipant.id }} description="Solo registros ligados directamente a esta participación." readOnly={eventIsReadOnly || detailParticipant.membership_state === 'inactive'} onChange={() => { if (viewMode === 'list') { setListObservations(new Map()); setLoadingListObs(new Set()) } }} />}
                onMessage={(phone) => handleSendWhatsApp(phone)}
                onRemove={() => { void handleDeleteParticipant(detailParticipant.id) }}
                onSave={async (patch: DetachedParticipantPatch) => {
                  try {
                    const response = await fetch(`/api/events/${eventId}/participants/${detailParticipant.id}`, {
                      method: 'PUT',
                      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${getToken()}` },
                      body: JSON.stringify(patch),
                    })
                    const data = await response.json()
                    if (!response.ok || !data.success || !data.participant) return { success: false, error: data.error || 'No se pudieron guardar los datos.' }
                    const canonical = data.participant as Participant
                    updateParticipantInStages(detailParticipant.id, current => ({ ...current, ...canonical }))
                    setDetailParticipant(current => current?.id === detailParticipant.id ? { ...current, ...canonical } : current)
                    return { success: true }
                  } catch {
                    return { success: false, error: 'No pudimos conectar con el servidor. Revisa tu conexión e inténtalo nuevamente.' }
                  }
                }}
              />
            )}
          />
        </OperationalWindowShell>
      )}
      {/* ═══ Contact communication preference ═══ */}
      {showBlockModal && (
        <div className={`app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-slate-950/50 backdrop-blur-sm ${isCompactLayout ? 'p-0' : 'p-4'}`}>
          <div ref={doNotContactDialogRef} role="dialog" aria-modal="true" aria-labelledby="do-not-contact-title" tabIndex={-1} className={`w-full overflow-hidden border border-slate-200 bg-white shadow-2xl flex flex-col ${isCompactLayout ? 'h-[var(--app-height)] max-w-none rounded-none border-0' : 'max-w-md rounded-3xl'}`}>
            <div className="px-4 sm:px-6 pt-[max(1rem,env(safe-area-inset-top))] pb-4 border-b border-slate-200">
              <h3 id="do-not-contact-title" className="text-lg font-semibold text-slate-900 flex items-center gap-2">
                <ShieldBan className="w-5 h-5 text-red-500" />
                Marcar como no contactable
              </h3>
              <p className="text-sm text-slate-500 mt-1">Esta preferencia pertenece al contacto y evita mensajes desde campañas, eventos y automatizaciones.</p>
            </div>
            <div className="flex-1 overflow-y-auto px-4 sm:px-6 py-4 space-y-2">
              {['Solicita no ser contactado', 'Agresivo o abusivo', 'Número equivocado', 'Spam o fraude'].map((reason, index) => (
                <button ref={index === 0 ? doNotContactFirstChoiceRef : undefined} key={reason} onClick={() => setBlockReason(reason)} className={`min-h-11 w-full text-left px-4 py-2.5 rounded-xl text-sm transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-red-500 ${blockReason === reason ? 'bg-red-50 text-red-700 ring-1 ring-red-200 font-medium' : 'text-slate-700 hover:bg-slate-50'}`}>
                  {reason}
                </button>
              ))}
              <div className="pt-2">
                <input type="text" placeholder="Otro motivo..." value={!['Solicita no ser contactado', 'Agresivo o abusivo', 'Número equivocado', 'Spam o fraude'].includes(blockReason) ? blockReason : ''} onChange={(e) => setBlockReason(e.target.value)} onFocus={() => { if (['Solicita no ser contactado', 'Agresivo o abusivo', 'Número equivocado', 'Spam o fraude'].includes(blockReason)) setBlockReason('') }} className="h-11 w-full px-4 border border-slate-200 rounded-xl text-base sm:text-sm focus:ring-2 focus:ring-red-500 focus:border-red-500" />
              </div>
              {blockError && <p className="flex items-center gap-2 rounded-xl bg-red-50 px-3 py-2 text-xs font-medium text-red-700" role="alert"><AlertCircle className="h-4 w-4 shrink-0" />{blockError}</p>}
            </div>
            <div className="px-4 sm:px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] border-t border-slate-200 flex justify-end gap-3">
              <button onClick={() => setShowBlockModal(false)} disabled={savingBlock} className="h-11 px-4 text-sm text-slate-600 hover:bg-slate-100 rounded-xl transition disabled:opacity-50">Cancelar</button>
              <button onClick={confirmBlock} disabled={!blockReason || savingBlock} className="inline-flex h-11 items-center gap-2 px-4 bg-red-600 text-white text-sm font-medium rounded-xl hover:bg-red-700 disabled:opacity-50 transition">{savingBlock && <Loader2 className="h-4 w-4 animate-spin motion-reduce:animate-none" />}{savingBlock ? 'Guardando…' : 'Confirmar'}</button>
            </div>
          </div>
        </div>
      )}

      {/* ═══ Add Participant — ContactSelector ═══ */}
      <EventContactPicker readOnly={eventIsReadOnly} open={showAddModal && addTab === 'search'} eventId={eventId} eventName={event.name} suspended={showDetailPanel && inspectingPickedParticipant} onClose={()=>{setShowAddModal(false);setInspectingPickedParticipant(false)}}
        onAdded={()=>{void fetchEvent();void fetchParticipantsPaginated();if(viewMode==='list')void fetchListParticipants(true)}}
        onInspectParticipant={(participantId,contactId)=>{setInspectingPickedParticipant(true);openDetailPanel({id:participantId,event_id:eventId,contact_id:contactId,name:'',status:'invited'})}}/>

      {/* ═══ Add Participant — Manual contact ═══ */}
      {showAddModal && addTab === 'manual' && (
        <div className={`app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-slate-950/50 backdrop-blur-sm ${isCompactLayout ? 'p-0' : 'p-4'}`}>
          <div
            ref={manualContactDialogRef}
            role="dialog"
            aria-modal="true"
            aria-labelledby="new-event-contact-title"
            className={`flex w-full flex-col overflow-hidden border border-slate-200 bg-white shadow-2xl ${isCompactLayout ? 'h-[var(--app-height)] max-h-none max-w-none rounded-none border-0' : 'max-h-[92vh] max-w-xl rounded-3xl'}`}
          >
            <div className="flex items-start justify-between gap-4 border-b border-slate-100 px-4 sm:px-6 pt-[max(1.25rem,env(safe-area-inset-top))] pb-5">
              <div>
                <h2 id="new-event-contact-title" className="text-lg font-semibold text-slate-950">Registrar contacto</h2>
                <p className="mt-1 text-sm text-slate-500">
                  Se creará o reutilizará el contacto y se añadirá como participante. Esto no crea una oportunidad comercial.
                </p>
              </div>
              <button
                type="button"
                onClick={() => {
                  if (addingParticipant) return
                  setShowAddModal(false)
                  setAddParticipantError('')
                }}
                disabled={addingParticipant}
                className="flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
                aria-label="Cerrar registro de contacto"
              >
                <X className="h-5 w-5" />
              </button>
            </div>

            <div className="flex-1 overflow-y-auto px-4 sm:px-6 py-5">
              <div className="rounded-2xl border border-emerald-100 bg-emerald-50/60 px-4 py-3 text-sm text-emerald-800">
                Este evento no tiene reglas automáticas. El contacto se creará —o se reutilizará si ya existe— y se añadirá directamente como participante.
              </div>

              {addParticipantError && (
                <p className="mt-4 flex items-start gap-2 rounded-2xl border border-red-200 bg-red-50 px-4 py-3 text-sm font-medium text-red-700" role="alert">
                  <AlertCircle className="mt-0.5 h-4 w-4 shrink-0" />
                  {addParticipantError}
                </p>
              )}

              <div className="mt-5 grid grid-cols-1 gap-4 sm:grid-cols-2">
                <label className="sm:col-span-2">
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Nombre <span className="text-red-500">*</span></span>
                  <input
                    value={manualForm.name}
                    onChange={event => setManualForm(form => ({ ...form, name: event.target.value }))}
                    ref={manualContactNameRef}
                    autoComplete="name"
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="Nombre del contacto"
                  />
                </label>
                <label>
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Apellido</span>
                  <input
                    value={manualForm.last_name}
                    onChange={event => setManualForm(form => ({ ...form, last_name: event.target.value }))}
                    autoComplete="family-name"
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="Apellido"
                  />
                </label>
                <label>
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Nombre corto</span>
                  <input
                    value={manualForm.short_name}
                    onChange={event => setManualForm(form => ({ ...form, short_name: event.target.value }))}
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="Cómo prefieres identificarlo"
                  />
                </label>
                <label>
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Teléfono</span>
                  <input
                    type="tel"
                    inputMode="tel"
                    value={manualForm.phone}
                    onChange={event => setManualForm(form => ({ ...form, phone: event.target.value }))}
                    autoComplete="tel"
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="944 903 497"
                  />
                </label>
                <label>
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Correo</span>
                  <input
                    type="email"
                    value={manualForm.email}
                    onChange={event => setManualForm(form => ({ ...form, email: event.target.value }))}
                    autoComplete="email"
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="correo@ejemplo.com"
                  />
                </label>
                <label>
                  <span className="mb-1.5 block text-sm font-medium text-slate-700">Edad</span>
                  <input
                    type="number"
                    min="0"
                    max="130"
                    value={manualForm.age}
                    onChange={event => setManualForm(form => ({ ...form, age: event.target.value }))}
                    className="h-11 w-full rounded-xl border border-slate-200 px-3.5 text-base sm:text-sm text-slate-900 outline-none transition placeholder:text-slate-400 focus:border-emerald-500 focus:ring-2 focus:ring-emerald-500/20"
                    placeholder="Edad"
                  />
                </label>
              </div>

              <button
                type="button"
                onClick={() => setAddTab('search')}
                className="mt-5 inline-flex h-11 items-center gap-2 rounded-xl px-3 text-sm font-medium text-emerald-700 transition hover:bg-emerald-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500"
              >
                <Search className="h-4 w-4" />
                Buscar un contacto existente
              </button>
            </div>

            <div className="flex flex-col-reverse gap-3 border-t border-slate-100 bg-slate-50/70 px-4 sm:px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] sm:flex-row sm:justify-end">
              <button
                type="button"
                onClick={() => {
                  setShowAddModal(false)
                  setAddParticipantError('')
                  setManualForm({ name: '', last_name: '', short_name: '', phone: '', email: '', age: '' })
                }}
                disabled={addingParticipant}
                className="h-11 rounded-xl border border-slate-200 bg-white px-5 text-sm font-medium text-slate-700 transition hover:bg-slate-50 disabled:opacity-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-400"
              >
                Cancelar
              </button>
              <button
                type="button"
                onClick={handleAddManual}
                disabled={!manualForm.name.trim() || addingParticipant || eventHasMembershipRules || eventIsReadOnly}
                className="inline-flex h-11 items-center justify-center gap-2 rounded-xl bg-emerald-600 px-5 text-sm font-semibold text-white shadow-sm transition hover:bg-emerald-700 disabled:cursor-not-allowed disabled:opacity-50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 focus-visible:ring-offset-2"
              >
                {addingParticipant ? <Loader2 className="h-4 w-4 animate-spin" /> : <UserPlus className="h-4 w-4" />}
                {addingParticipant ? 'Registrando…' : 'Registrar y agregar'}
              </button>
            </div>
          </div>
        </div>
      )}
      <WhatsAppDevicePicker
        open={showDeviceSelector}
        idPrefix="event-participant"
        phone={whatsappChat.phone}
        devices={whatsappChat.devices}
        existingChat={whatsappChat.chat}
        historicalPhone={whatsappChat.historicalPhone}
        busy={whatsappChat.pending}
        onSelect={whatsappChat.selectDevice}
        onOpenHistorical={whatsappChat.chat ? whatsappChat.openHistorical : undefined}
        onCancel={closeInlineChatAndRestoreFocus}
      />

      {/* ═══ Campaign Modal ═══ */}
      <CreateCampaignModal
        open={showCampaignModal}
        onClose={() => setShowCampaignModal(false)}
        onSubmit={handleCreateCampaign}
        devices={devices}
        title="Envío Masivo desde Evento"
        subtitle="Crea una campaña con los participantes que tengan teléfono"
        accentColor="purple"
        submitLabel={creatingCampaign ? 'Creando...' : `Crear campaña (${participantsWithPhone.length})`}
        submitting={creatingCampaign || participantsWithPhone.length === 0}
        initialName={campaignInitialName || `Envío - ${event?.name || ''}`}
        infoPanel={
          <div className="bg-purple-50 border border-purple-200 rounded-lg p-4">
            <div className="flex items-center gap-2 mb-2">
              <Users className="w-4 h-4 text-purple-600" />
              <span className="text-sm font-semibold text-purple-800">{participantsWithPhone.length} destinatarios con teléfono</span>
            </div>
            <p className="text-xs text-purple-500 mt-2">Puedes ajustar los filtros arriba antes de crear la campaña</p>
          </div>
        }
      />

      {/* ═══ Export Modal ═══ */}
      {showExportModal && (
        <div className={`app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-black/50 ${isCompactLayout ? 'p-0' : 'p-4'}`} onClick={() => !exporting && setShowExportModal(false)}>
          <div className={`bg-white shadow-2xl w-full overflow-hidden flex flex-col ${isCompactLayout ? 'h-[var(--app-height)] max-w-none rounded-none' : 'max-w-lg max-h-[92vh] rounded-2xl'}`} onClick={e => e.stopPropagation()}>
            <div className="px-4 sm:px-6 pt-[max(1.25rem,env(safe-area-inset-top))] pb-5 border-b border-slate-100 bg-gradient-to-r from-slate-50 to-slate-50/50">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-3">
                  <div className="w-10 h-10 rounded-xl bg-slate-600 flex items-center justify-center"><FileDown className="w-5 h-5 text-white" /></div>
                  <div>
                    <h2 className="text-lg font-bold text-slate-900">Exportar Evento</h2>
                    <p className="text-sm text-slate-500">{totalParticipantCount} participantes</p>
                  </div>
                </div>
                <button onClick={() => !exporting && setShowExportModal(false)} className="p-1.5 text-slate-400 hover:text-slate-600 rounded-lg hover:bg-slate-100 min-h-11 min-w-11 flex items-center justify-center" aria-label="Cerrar"><X className="w-5 h-5" /></button>
              </div>
            </div>
            <div className="flex-1 overflow-y-auto p-4 sm:p-6 space-y-6">
              <div>
                <label className="text-xs font-semibold text-slate-500 uppercase tracking-wider mb-3 block">Formato</label>
                <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                  {[
                    { key: 'excel' as const, label: 'Excel', desc: 'Hoja de cálculo', icon: FileSpreadsheet, color: 'emerald' },
                    { key: 'csv' as const, label: 'CSV', desc: 'Texto plano', icon: FileText, color: 'blue' },
                    { key: 'word' as const, label: 'Word', desc: 'Informe detallado', icon: FileDown, color: 'indigo' },
                  ].map(f => (
                    <button key={f.key} onClick={() => setExportFormat(f.key)}
                      className={`relative flex flex-col items-center gap-2 p-4 rounded-xl border-2 transition-all ${
                        exportFormat === f.key
                          ? `border-${f.color}-500 bg-${f.color}-50 ring-2 ring-${f.color}-200`
                          : 'border-slate-200 hover:border-slate-300 hover:bg-slate-50'
                      }`}
                    >
                      <f.icon className={`w-8 h-8 ${exportFormat === f.key ? `text-${f.color}-600` : 'text-slate-400'}`} />
                      <span className={`text-sm font-semibold ${exportFormat === f.key ? 'text-slate-900' : 'text-slate-600'}`}>{f.label}</span>
                      <span className="text-[11px] text-slate-400">{f.desc}</span>
                      {exportFormat === f.key && (
                        <div className={`absolute top-2 right-2 w-5 h-5 rounded-full flex items-center justify-center bg-${f.color}-500`}>
                          <CheckCircle2 className="w-3.5 h-3.5 text-white" />
                        </div>
                      )}
                    </button>
                  ))}
                </div>
              </div>
              {exportFormat === 'excel' && activeFilterCount > 0 && (
                <div>
                  <label className="text-xs font-semibold text-slate-500 uppercase tracking-wider mb-3 block">Alcance</label>
                  <div className="grid grid-cols-2 gap-3">
                    <button onClick={() => setExportScope('all')}
                      className={`flex items-center gap-3 p-3.5 rounded-xl border-2 text-left transition-all ${
                        exportScope === 'all' ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:border-slate-300 hover:bg-slate-50'
                      }`}
                    >
                      <Users className={`w-5 h-5 flex-shrink-0 ${exportScope === 'all' ? 'text-emerald-600' : 'text-slate-400'}`} />
                      <div>
                        <span className={`text-sm font-semibold ${exportScope === 'all' ? 'text-slate-900' : 'text-slate-600'}`}>Todos</span>
                        <p className="text-[11px] text-slate-400">Todos los participantes</p>
                      </div>
                    </button>
                    <button onClick={() => setExportScope('filtered')}
                      className={`flex items-center gap-3 p-3.5 rounded-xl border-2 text-left transition-all ${
                        exportScope === 'filtered' ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:border-slate-300 hover:bg-slate-50'
                      }`}
                    >
                      <Filter className={`w-5 h-5 flex-shrink-0 ${exportScope === 'filtered' ? 'text-emerald-600' : 'text-slate-400'}`} />
                      <div>
                        <span className={`text-sm font-semibold ${exportScope === 'filtered' ? 'text-slate-900' : 'text-slate-600'}`}>Filtrados</span>
                        <p className="text-[11px] text-slate-400">{totalParticipantCount} participantes</p>
                      </div>
                    </button>
                  </div>
                </div>
              )}
              {exportFormat === 'word' && (
                <div className="space-y-5">
                  <div>
                    <label className="text-xs font-semibold text-slate-500 uppercase tracking-wider mb-3 block">Estilo del Informe</label>
                    <div className="space-y-2">
                      {[
                        { key: 'gerencia' as ReportStyle, label: 'Ejecutivo', desc: 'Formal, profesional.', emoji: '📊' },
                        { key: 'informal' as ReportStyle, label: 'Informal', desc: 'Amigable, relajado.', emoji: '😊' },
                        { key: 'divertido' as ReportStyle, label: 'Divertido', desc: 'Colorido, con emojis.', emoji: '🎉' },
                      ].map(s => (
                        <button key={s.key} onClick={() => setExportStyle(s.key)}
                          className={`w-full flex items-center gap-4 p-3.5 rounded-xl border-2 text-left transition-all ${exportStyle === s.key ? 'border-emerald-500 bg-emerald-50' : 'border-slate-200 hover:border-slate-300'}`}
                        >
                          <span className="text-2xl">{s.emoji}</span>
                          <div><span className="text-sm font-semibold text-slate-800">{s.label}</span><p className="text-xs text-slate-500 mt-0.5">{s.desc}</p></div>
                        </button>
                      ))}
                    </div>
                  </div>
                  <div>
                    <label className="text-xs font-semibold text-slate-500 uppercase tracking-wider mb-3 block">Nivel de Detalle</label>
                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-2">
                      {[
                        { key: 'basico' as DetailLevel, label: 'Básico', desc: 'Resumen y lista' },
                        { key: 'detallado' as DetailLevel, label: 'Detallado', desc: 'Datos completos' },
                        { key: 'completo' as DetailLevel, label: 'Completo', desc: 'Con interacciones' },
                      ].map(d => (
                        <button key={d.key} onClick={() => setExportDetail(d.key)}
                          className={`flex flex-col items-center gap-1 p-3 rounded-xl border-2 transition-all ${exportDetail === d.key ? 'border-slate-500 bg-slate-50' : 'border-slate-200 hover:border-slate-300'}`}
                        >
                          <span className={`text-sm font-semibold ${exportDetail === d.key ? 'text-slate-900' : 'text-slate-600'}`}>{d.label}</span>
                          <span className="text-[11px] text-slate-400 text-center">{d.desc}</span>
                        </button>
                      ))}
                    </div>
                    {exportDetail === 'completo' && (
                      <p className="text-xs text-amber-600 mt-2 flex items-center gap-1"><Clock className="w-3 h-3" />Cargará interacciones de cada participante.</p>
                    )}
                  </div>
                </div>
              )}
            </div>
            <div className="px-4 sm:px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] border-t border-slate-100 bg-slate-50 flex flex-wrap items-center justify-between gap-2">
              <button onClick={() => !exporting && setShowExportModal(false)} disabled={exporting} className="min-h-11 px-4 py-2 text-sm font-medium text-slate-600 hover:text-slate-800 rounded-lg hover:bg-slate-100 disabled:opacity-50">Cancelar</button>
              <button onClick={handleExport} disabled={exporting}
                className={`flex min-h-11 items-center gap-2 px-5 py-2.5 rounded-xl text-sm font-semibold text-white shadow-sm transition-all ${
                  exportFormat === 'excel' ? 'bg-emerald-600 hover:bg-emerald-700' : exportFormat === 'csv' ? 'bg-blue-600 hover:bg-blue-700' : 'bg-indigo-600 hover:bg-indigo-700'
                } disabled:opacity-50`}
              >
                {exporting ? <><Loader2 className="w-4 h-4 animate-spin" />Generando...</> : <><Download className="w-4 h-4" />{exportFormat === 'excel' ? 'Descargar Excel' : exportFormat === 'csv' ? 'Descargar CSV' : 'Generar Informe'}</>}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ═══ Google Sync Modal ═══ */}
      {showMembershipHistory && (
        <div className={`app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-black/50 ${isCompactLayout ? 'p-0' : 'p-4'}`} onClick={() => setShowMembershipHistory(false)}>
          <div className={`bg-white shadow-2xl w-full flex flex-col overflow-hidden ${isCompactLayout ? 'h-[var(--app-height)] max-w-none max-h-none rounded-none' : 'max-w-3xl max-h-[80vh] rounded-2xl'}`} onClick={e => e.stopPropagation()}>
            <div className="px-4 sm:px-5 pt-[max(1rem,env(safe-area-inset-top))] pb-4 border-b border-slate-100 flex items-center justify-between gap-3">
              <div>
                <h2 className="text-base font-bold text-slate-900">Historial de membresía</h2>
                <p className="text-xs text-slate-500 mt-0.5">Altas, salidas y reactivaciones sin perder bitácoras ni interacciones.</p>
              </div>
              <button onClick={() => setShowMembershipHistory(false)} className="p-1.5 text-slate-400 hover:bg-slate-100 rounded-lg min-h-11 min-w-11 flex items-center justify-center" aria-label="Cerrar historial"><X className="w-4 h-4" /></button>
            </div>
            <div className="overflow-y-auto p-4">
              {membershipHistoryLoading ? (
                <div className="py-12 flex justify-center"><Loader2 className="w-5 h-5 animate-spin text-emerald-600" /></div>
              ) : membershipHistory.length === 0 ? (
                <div className="py-12 text-center text-sm text-slate-400">Aún no hay cambios de membresía registrados.</div>
              ) : (
                <div className="space-y-2">
                  {membershipHistory.map(entry => {
                    const labels: Record<string, string> = { created: 'Alta automática', reactivated: 'Reactivado', deactivated: 'Salida del listado activo', created_or_reactivated: 'Alta manual' }
                    const state = entry.after_state || {}
                    const reason = typeof state.reason === 'string' ? state.reason : ''
                    return (
                    <div key={entry.id} className="rounded-xl border border-slate-200 px-4 py-3 flex flex-wrap items-start gap-3">
                        <div className={`mt-1 w-2.5 h-2.5 rounded-full flex-shrink-0 ${entry.action === 'deactivated' ? 'bg-amber-500' : 'bg-emerald-500'}`} />
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-sm font-semibold text-slate-800">{labels[entry.action] || entry.action}</span>
                            {reason && <span className="text-[10px] bg-slate-100 text-slate-600 px-2 py-0.5 rounded-full">{reason}</span>}
                            {entry.rule_revision > 0 && <span className="text-[10px] text-violet-600">regla v{entry.rule_revision}</span>}
                          </div>
                          <p className="text-xs text-slate-500 mt-1 break-all">Contacto: {entry.contact_id || 'histórico'} · {entry.actor_type === 'user' ? 'usuario' : 'sistema'} · {entry.source || 'sin origen'}</p>
                        </div>
                        <time className={`${isCompactLayout ? 'w-full pl-5' : ''} text-[11px] text-slate-400 whitespace-nowrap`}>{new Date(entry.created_at).toLocaleString('es-PE')}</time>
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      {showGoogleSyncModal && (
        <div
          className={`app-viewport fixed inset-0 z-[70] flex items-center justify-center bg-black/50 ${isCompactLayout ? 'p-0' : 'p-4'}`}
          onClick={() => !googleSyncing && setShowGoogleSyncModal(false)}
          onKeyDown={e => { if (e.key === 'Escape') { e.stopPropagation(); if (!googleSyncing) setShowGoogleSyncModal(false) } }}
        >
          <div className={`bg-white shadow-2xl w-full overflow-hidden flex flex-col ${isCompactLayout ? 'h-[var(--app-height)] max-w-none rounded-none' : 'max-w-md rounded-2xl'}`} onClick={e => e.stopPropagation()}>
            {/* Header */}
            <div className="px-4 sm:px-6 pt-[max(1.25rem,env(safe-area-inset-top))] pb-5 border-b border-slate-100 bg-gradient-to-r from-blue-50 to-indigo-50/50">
              <div className="flex items-center justify-between">
                <div className="flex items-center gap-3">
                  <div className="w-10 h-10 rounded-xl bg-gradient-to-br from-blue-500 to-indigo-600 flex items-center justify-center shadow-lg shadow-blue-500/20">
                    <RefreshCw className="w-5 h-5 text-white" />
                  </div>
                  <div>
                    <h2 className="text-lg font-bold text-slate-900">Sincronizar con Google</h2>
                    <p className="text-xs text-slate-500 mt-0.5">Contactos de Google del evento</p>
                  </div>
                </div>
                <button onClick={() => !googleSyncing && setShowGoogleSyncModal(false)} className="p-1.5 text-slate-400 hover:text-slate-600 hover:bg-slate-100 rounded-lg transition-colors min-h-11 min-w-11 flex items-center justify-center" aria-label="Cerrar">
                  <X className="w-5 h-5" />
                </button>
              </div>
            </div>

            {/* Body */}
            <div className="flex-1 overflow-y-auto p-4 sm:p-6">
              {googleSyncLoading ? (
                <div className="flex items-center justify-center py-8">
                  <Loader2 className="w-6 h-6 animate-spin text-blue-500" />
                </div>
              ) : googleSyncStatus ? (
                <div className="space-y-4">
                  {/* Stats grid */}
                  <div className="grid grid-cols-2 gap-3">
                    <div className="bg-slate-50 rounded-xl p-4 text-center">
                      <p className="text-2xl font-bold text-slate-900 tabular-nums">{googleSyncStatus.total}</p>
                      <p className="text-xs text-slate-500 mt-1">Total participantes</p>
                    </div>
                    <div className="bg-emerald-50 rounded-xl p-4 text-center">
                      <p className="text-2xl font-bold text-emerald-600 tabular-nums">{googleSyncStatus.synced}</p>
                      <p className="text-xs text-emerald-600/70 mt-1">Ya sincronizados</p>
                    </div>
                    <div className="bg-amber-50 rounded-xl p-4 text-center">
                      <p className="text-2xl font-bold text-amber-600 tabular-nums">{googleSyncStatus.pending}</p>
                      <p className="text-xs text-amber-600/70 mt-1">Pendientes</p>
                    </div>
                    <div className="bg-slate-50 rounded-xl p-4 text-center">
                      <p className="text-2xl font-bold text-slate-400 tabular-nums">{googleSyncStatus.no_contact}</p>
                      <p className="text-xs text-slate-400 mt-1">Sin contacto</p>
                    </div>
                  </div>

                  {googleSyncStatus.pending > 0 && (
                    <p className="text-xs text-slate-500 text-center">
                      Se sincronizarán {googleSyncStatus.pending} contacto{googleSyncStatus.pending !== 1 ? 's' : ''} en segundo plano.
                    </p>
                  )}
                  {googleSyncStatus.pending === 0 && (
                    <p className="text-xs text-emerald-600 text-center font-medium">
                      Todos los contactos ya están sincronizados con Google.
                    </p>
                  )}
                </div>
              ) : (
                <p className="text-sm text-slate-500 text-center py-8">No se pudo obtener el estado de sincronización.</p>
              )}
            </div>

            {/* Footer */}
            <div className="px-4 sm:px-6 pt-4 pb-[max(1rem,env(safe-area-inset-bottom))] border-t border-slate-100 bg-slate-50 flex flex-wrap items-center justify-between gap-2">
              <button
                onClick={() => !googleSyncing && setShowGoogleSyncModal(false)}
                disabled={googleSyncing}
                className="min-h-11 px-4 py-2 text-sm font-medium text-slate-600 hover:text-slate-800 rounded-lg hover:bg-slate-100 disabled:opacity-50 transition-colors"
              >
                Cerrar
              </button>
              <button
                onClick={handleGoogleSync}
                disabled={googleSyncing || !googleSyncStatus || googleSyncStatus.pending === 0}
                className="flex min-h-11 items-center gap-2 px-5 py-2.5 rounded-xl text-sm font-semibold text-white bg-gradient-to-r from-blue-500 to-indigo-600 hover:from-blue-600 hover:to-indigo-700 shadow-lg shadow-blue-500/20 disabled:opacity-50 disabled:cursor-not-allowed transition-all"
              >
                {googleSyncing ? (
                  <><Loader2 className="w-4 h-4 animate-spin" />Sincronizando...</>
                ) : (
                  <><RefreshCw className="w-4 h-4" />Sincronizar todos</>
                )}
              </button>
            </div>
          </div>
        </div>
      )}

      {/* ═══ Floating Bulk Action Bar ═══ */}
      {selectionMode && (
        <div className={`${isCompactLayout ? 'inset-x-3 bottom-[max(.75rem,env(safe-area-inset-bottom))] w-auto translate-x-0' : 'bottom-6 left-1/2 -translate-x-1/2 max-w-[95vw]'} fixed z-50 flex items-center gap-2 bg-white border border-slate-200 px-4 py-2.5 rounded-2xl shadow-2xl shadow-slate-300/40 flex-wrap`}>
          <span className="text-sm font-semibold text-slate-800 tabular-nums whitespace-nowrap">
            {selectedIds.size > 0 ? `${selectedIds.size} seleccionado${selectedIds.size !== 1 ? 's' : ''}` : 'Toca participantes para seleccionarlos'}
          </span>
          {selectedIds.size > 0 && (
            <>
              <div className="w-px h-5 bg-slate-200 mx-1" />
              <span className="text-xs text-slate-400 whitespace-nowrap">Mover a:</span>
              {isCompactLayout ? (
                <select
                  defaultValue=""
                  onChange={event => { if (event.target.value) handleBulkMove(event.target.value) }}
                  disabled={bulkMoving}
                  className="min-h-11 min-w-0 flex-1 rounded-lg border border-slate-200 bg-white px-3 text-base text-slate-700 disabled:opacity-50"
                  aria-label="Mover participantes seleccionados a una etapa"
                >
                  <option value="" disabled>Elegir etapa</option>
                  {displayStages.map(stage => <option key={stage.id} value={stage.id}>{stage.name}</option>)}
                </select>
              ) : displayStages.map(s => (
                <button key={s.id} onClick={() => handleBulkMove(s.id)} disabled={bulkMoving}
                  className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-xs font-medium transition-all disabled:opacity-50 hover:opacity-80"
                  style={{ backgroundColor: hexBgLight(s.color), color: s.color }}
                >
                  <span className="w-2 h-2 rounded-full flex-shrink-0" style={{ backgroundColor: s.color }} />
                  {s.name}
                  {bulkMoving && <Loader2 className="w-3 h-3 animate-spin ml-1" />}
                </button>
              ))}
              <div className="w-px h-5 bg-slate-200 mx-1" />
            </>
          )}
          <button onClick={() => { setSelectedIds(new Set()); setSelectionMode(false) }} className="p-1.5 text-slate-400 hover:text-slate-700 hover:bg-slate-100 rounded-lg transition-colors max-sm:min-h-11 max-sm:min-w-11 max-sm:flex max-sm:items-center max-sm:justify-center" title="Salir de selección" aria-label="Salir de selección">
            <X className="w-4 h-4" />
          </button>
        </div>
      )}
    </div>
  )
}
