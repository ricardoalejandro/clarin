'use client'

import { markTaskCreateUncertain, retainTaskCreateOperation, type TaskCreateOperation } from './taskCreateOperation'

import { forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState, type ClipboardEvent as ReactClipboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { CalendarRange, Check, FileImage, Flag, Loader2, Maximize2, Minimize2, Move, PanelRight, Paperclip, Repeat2, RotateCcw, ListTodo, Settings2, ChevronRight, X } from 'lucide-react'
import { apiGet, apiPost, apiPut, apiUpload } from '@/lib/api'
import { useLeadPolicy } from '@/components/LeadPolicyProvider'
import {
  REMINDER_OPTIONS,
  TASK_TYPE_CONFIG,
  Task,
  TaskAttachment,
  TaskFolder,
  TaskList,
  TaskPriority,
  TaskType,
  TaskWorkflow,
} from '@/types/task'
import type { RelatedTaskScope } from '@/types/crm-detail'
import TaskUserCombobox from './TaskUserCombobox'
import TaskCollaboratorPicker from './TaskCollaboratorPicker'
import { TaskPriorityPicker, TaskStatusPicker } from './TaskPropertyPicker'
import { TaskListPicker, TaskSelectPicker } from './TaskSelectPicker'
import { mergeTaskCatalogPage } from './TaskRemoteHierarchyPicker'
import { environmentFolderListQuery } from './taskEnvironmentAccess'
import useTaskWindow, { type TaskWindowResizeEdge } from './useTaskWindow'
import { TASK_OVERLAY_LAYERS } from './taskOverlayLayers'
import { isTaskEditorSubmitShortcut, taskWindowVisualState } from './taskInteractionVisuals'
import TaskDateRangePicker from './TaskDateRangePicker'
import { useOperationalDateFields } from '../operational-date/useOperationalDateFields'
import type { TaskHierarchyCounts } from './taskHierarchyCounts'
import TaskDescriptionEditor from './TaskDescriptionEditor'
import TaskParticipantGrantConfirmDialog from './TaskParticipantGrantConfirmDialog'
import { TaskColorPicker } from './TaskContainerAppearance'
import { resolveTaskIdentityColor } from './taskIdentityColor'
import { validateManualProgress } from './taskProgress'
import TaskProgressControl from './TaskProgressControl'
import { TASK_PICKER_BLOCKING_LAYER_SELECTOR } from './taskDetailEscape'
import {
  enqueueTaskAttachmentFiles,
  markTaskAttachmentQueueItem,
  taskAttachmentQueueProgress,
  taskAttachmentUploadEndpoint,
  taskAttachmentUploadForm,
  taskCreationAttachmentSaveIntent,
  taskImageFilesFromClipboard,
  type QueuedTaskAttachment,
} from './taskAttachmentQueue'

export interface TaskAccountUser {
  id: string
  display_name: string
  username: string
  role?: string
}

type TaskMutationResponse = {
  task?: Task
  operation_id?: string
  hierarchy_counts?: TaskHierarchyCounts
  code?: string
  affected_user_ids?: string[]
}

interface Props {
  open: boolean
  environmentId?: string
  task?: Task | null
  defaultListId?: string
  defaultFolderId?: string
  defaultStatusId?: string
  defaultOwnerId?: string
  defaultTitle?: string
  defaultPriority?: TaskPriority
  defaultDueAt?: string
  defaultStartAt?: string
  defaultAllDay?: boolean
  initialDraftDirty?: boolean
  parentTaskId?: string
  parentTaskTitle?: string
  lists: TaskList[]
  folders: TaskFolder[]
  workflows: TaskWorkflow[]
  users: TaskAccountUser[]
  relatedScope?: RelatedTaskScope
  storageScope?: string
  onClose: () => void
  onSaved: (task: Task, operationId?: string, hierarchyCounts?: TaskHierarchyCounts) => void
  onOperation?: (operationId: string, active: boolean) => void
}

export interface TaskEditorModalHandle {
  requestClose: () => Promise<boolean>
}

const inputClass = 'w-full rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-sm text-slate-800 outline-none transition focus:border-emerald-400 focus:ring-4 focus:ring-emerald-100'

function localDateTime(value?: string) {
  if (!value) return ''
  const date = new Date(value)
  const offset = date.getTimezoneOffset() * 60_000
  return new Date(date.getTime() - offset).toISOString().slice(0, 16)
}

const TaskEditorModal = forwardRef<TaskEditorModalHandle, Props>(function TaskEditorModal({ open, environmentId, task, defaultListId, defaultFolderId, defaultStatusId, defaultOwnerId, defaultTitle, defaultPriority, defaultDueAt, defaultStartAt, defaultAllDay, initialDraftDirty = false, parentTaskId, parentTaskTitle, lists, folders, workflows, users, relatedScope, storageScope, onClose, onSaved, onOperation }, forwardedRef) {
  const { leadsEnabled, ready: leadPolicyReady } = useLeadPolicy()
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [type, setType] = useState<TaskType>('reminder')
  const [priority, setPriority] = useState<TaskPriority>('medium')
  const [listId, setListId] = useState('')
  const [statusId, setStatusId] = useState('')
  const [ownerId, setOwnerId] = useState('')
  const [collaboratorIds, setCollaboratorIds] = useState<string[]>([])
  const [startAt, setStartAt] = useState('')
  const [dueAt, setDueAt] = useState('')
  const [allDay, setAllDay] = useState(true)
  const dateFields = useOperationalDateFields()
  const [progressMode, setProgressMode] = useState<'manual' | 'automatic'>('manual')
  const [manualProgress, setManualProgress] = useState(0)
  const [progressInput, setProgressInput] = useState('0')
  const [progressError, setProgressError] = useState('')
  const [milestone, setMilestone] = useState(false)
  const [recurrence, setRecurrence] = useState('')
  const [reminder, setReminder] = useState(0)
	const [color, setColor] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [editVersion, setEditVersion] = useState(1)
  const [confirmClose, setConfirmClose] = useState(false)
  const [dirty, setDirty] = useState(false)
  const [attachmentQueue, setAttachmentQueue] = useState<QueuedTaskAttachment[]>([])
  const [createdTask, setCreatedTask] = useState<Task | null>(null)
  const [creationUncertain, setCreationUncertain] = useState(false)
  const createOperationRef = useRef<TaskCreateOperation | null>(null)
  const creationSessionRef = useRef(0)
  const [participantGrantPrompt, setParticipantGrantPrompt] = useState<string[]>([])
  const [catalogLists, setCatalogLists] = useState<TaskList[]>(lists)
  const [catalogFolders, setCatalogFolders] = useState<TaskFolder[]>(folders)
  const dialogRef = useRef<HTMLDivElement>(null)
  const confirmCloseDialogRef = useRef<HTMLDivElement>(null)
  const confirmCloseContinueRef = useRef<HTMLButtonElement>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const previousFocusRef = useRef<HTMLElement | null>(null)
  const onCloseRef = useRef(onClose)
  // The ref owns the synchronous lock. React may render before setSaving
  // commits or accept another shortcut before the parent commits open=false.
  // Release only on a recoverable error or a new editor session.
  const savingRef = useRef(false)
  const attachmentObjectURLsRef = useRef(new Map<string, string>())
  const dirtyRef = useRef(false)
  const requestCloseRef = useRef<() => Promise<boolean>>(async () => true)
  const closeDecisionRef = useRef<((allowed: boolean) => void) | null>(null)
  const closeDecisionPromiseRef = useRef<Promise<boolean> | null>(null)
  const taskWindow = useTaskWindow({ storageKey: 'clarin:tasks:editor-window', storageScope, defaultMode: 'floating', defaultWidth: 980, defaultHeight: 820, minWidth: 560, minHeight: 520, align: 'center' })
  onCloseRef.current = onClose
  dirtyRef.current = dirty || dateFields.dirty
  const markDirty = () => setDirty(true)

  const taskEditable = !task || task.permissions?.can_edit === true
  const selectedList = catalogLists.find(item => item.id === listId)
	const inheritedColor = resolveTaskIdentityColor(null, selectedList?.color).color
	const effectiveColor = resolveTaskIdentityColor(color, selectedList?.color).color
  const catalogEnvironmentID = environmentId || task?.environment_id || selectedList?.environment_id || ''
  const selectedWorkflowID = selectedList?.workflow_id || (task?.list_id === listId ? task.status_detail?.workflow_id : undefined)
  const workflow = workflows.find(item => item.id === selectedWorkflowID) || workflows.find(item => item.is_default) || workflows[0]
  const statuses = workflow?.statuses || []

  useEffect(() => {
    if (!open || taskEditable) return
    const frame = requestAnimationFrame(() => onCloseRef.current())
    return () => cancelAnimationFrame(frame)
  }, [open, taskEditable])

  useEffect(() => {
    creationSessionRef.current += 1
    savingRef.current = false
    setSaving(false)
    if (!open) return
    dateFields.reset()
    if (typeof URL.revokeObjectURL === 'function') for (const url of Array.from(attachmentObjectURLsRef.current.values())) URL.revokeObjectURL(url)
    attachmentObjectURLsRef.current.clear()
    createOperationRef.current = null
    setCreationUncertain(false)
    setTitle(task?.title || defaultTitle || '')
    setDescription(task?.description || '')
    setType(task?.type || 'reminder')
    setPriority(task?.priority || defaultPriority || 'medium')
    setListId(task?.list_id || defaultListId || lists.find(item => item.is_default)?.id || lists[0]?.id || '')
    setStatusId(task?.status_id || defaultStatusId || '')
    setOwnerId(task?.assigned_to || defaultOwnerId || '')
    setCollaboratorIds(task?.collaborators?.map(item => item.user_id) || [])
    setStartAt(localDateTime(task?.start_at || defaultStartAt))
    setDueAt(localDateTime(task?.due_at || defaultDueAt))
    const seededDates = Boolean(task?.start_at || task?.due_at || defaultStartAt || defaultDueAt)
    setAllDay(task ? Boolean(task.is_all_day) : defaultAllDay ?? !seededDates)
    const canonicalManualProgress = task?.manual_progress ?? task?.progress ?? 0
    setProgressMode(task?.progress_mode || 'manual')
    setManualProgress(canonicalManualProgress)
    setProgressInput(String(canonicalManualProgress))
    setProgressError('')
    setMilestone(Boolean(task?.is_milestone))
    setRecurrence(task?.recurrence_rule || '')
    setReminder(task?.reminder_minutes || 0)
		setColor(task?.color || null)
    setEditVersion(task?.version || 1)
    setError('')
    const seededDirty = Boolean(!task && initialDraftDirty)
    dirtyRef.current = seededDirty
    setDirty(seededDirty)
    setConfirmClose(false)
    setAttachmentQueue([])
    setCreatedTask(null)
    setParticipantGrantPrompt([])
    setCatalogLists(lists)
    setCatalogFolders(folders)
    if (fileRef.current) fileRef.current.value = ''
  // Initialize only when the dialog/task/creation parent changes. Late structure/user loads
  // are filled by the focused effects below and never wipe what was typed.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, task?.id, parentTaskId])

  useEffect(() => {
    setCatalogLists(current => mergeTaskCatalogPage(current, lists))
  }, [lists])

  useEffect(() => {
    setCatalogFolders(current => mergeTaskCatalogPage(current, folders))
  }, [folders])

  useEffect(() => () => {
    creationSessionRef.current += 1
    if (typeof URL.revokeObjectURL === 'function') for (const url of Array.from(attachmentObjectURLsRef.current.values())) URL.revokeObjectURL(url)
    attachmentObjectURLsRef.current.clear()
  }, [])

  useEffect(() => {
    if (!open || listId || !catalogLists.length) return
    setListId(defaultListId || catalogLists.find(item => item.is_default)?.id || catalogLists[0].id)
  }, [catalogLists, defaultListId, listId, open])

  useEffect(() => {
    if (!open || listId || !defaultFolderId || !catalogEnvironmentID) return
    const controller = new AbortController()
    void apiGet<{ lists: TaskList[] }>(`/api/tasks/environments/${encodeURIComponent(catalogEnvironmentID)}/lists?${environmentFolderListQuery(defaultFolderId)}`, { signal: controller.signal }).then(result => {
      if (controller.signal.aborted || !result.success) return
      const remoteLists = (result.data?.lists || []).filter(item => item.permissions?.can_edit === true)
      if (!remoteLists.length) return
      setCatalogLists(current => mergeTaskCatalogPage(current, remoteLists))
      setListId(current => current || defaultListId || remoteLists.find(item => item.is_default)?.id || remoteLists[0].id)
    })
    return () => controller.abort()
  }, [catalogEnvironmentID, defaultFolderId, defaultListId, listId, open])

  const mergeRemoteCatalog = useCallback((remoteLists: TaskList[], remoteFolders: TaskFolder[]) => {
    if (remoteFolders.length) setCatalogFolders(current => mergeTaskCatalogPage(current, remoteFolders))
    if (!remoteLists.length) return
    setCatalogLists(current => mergeTaskCatalogPage(current, remoteLists))
    const preferred = defaultFolderId ? remoteLists.find(item => item.folder_id === defaultFolderId) : undefined
    setListId(current => current || defaultListId || preferred?.id || (!defaultFolderId ? remoteLists.find(item => item.is_default)?.id || remoteLists[0]?.id : '') || '')
  }, [defaultFolderId, defaultListId])

  useEffect(() => {
    if (!open || ownerId || !users.length) return
    setOwnerId(defaultOwnerId || users[0].id)
  }, [defaultOwnerId, open, ownerId, users])

  useEffect(() => {
    if (!ownerId) return
    setCollaboratorIds(current => current.includes(ownerId) ? current.filter(id => id !== ownerId) : current)
  }, [ownerId])

  useEffect(() => {
    if (!open) return
    previousFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const handleKeyboard = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        if (event.defaultPrevented || savingRef.current || document.querySelector(TASK_PICKER_BLOCKING_LAYER_SELECTOR)) return
        event.preventDefault()
        requestCloseRef.current()
        return
      }
      if (event.key !== 'Tab' || !dialogRef.current || !taskWindow.isModal) return
      const focusable = Array.from(dialogRef.current.querySelectorAll<HTMLElement>('button:not([disabled]),summary,a[href],input:not([disabled]),textarea:not([disabled]),select:not([disabled]),[tabindex]:not([tabindex="-1"])')).filter(node => !node.closest('[inert]') && node.getClientRects().length > 0)
      if (!focusable.length) { event.preventDefault(); dialogRef.current.focus(); return }
      const first = focusable[0]
      const last = focusable[focusable.length - 1]
      if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last.focus() }
      else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first.focus() }
    }
    window.addEventListener('keydown', handleKeyboard)
    return () => {
      window.removeEventListener('keydown', handleKeyboard)
      previousFocusRef.current?.focus({ preventScroll: true })
      previousFocusRef.current = null
    }
  }, [open, taskWindow.isModal])

  useEffect(() => {
    if (!open || statusId || !statuses.length) return
    const initial = statuses.find(item => item.is_default) || statuses.find(item => item.category === 'not_started') || statuses[0]
    setStatusId(initial.id)
  }, [open, statusId, statuses])

  useEffect(() => {
    if (!statusId || statuses.some(item => item.id === statusId)) return
    const previousStatus = workflows.flatMap(item => item.statuses || []).find(item => item.id === statusId)
    const previousCategory = previousStatus?.category || task?.status_detail?.category
    const equivalent = previousCategory ? statuses.find(item => item.category === previousCategory) : undefined
    if (previousCategory && !equivalent) {
      setStatusId('')
      setError(`La lista elegida no tiene un estado equivalente a “${previousStatus?.name || task?.status_detail?.name || 'el estado anterior'}”. Elige el nuevo estado de forma explícita.`)
      return
    }
    const initial = equivalent || statuses.find(item => item.is_default) || statuses[0]
    setStatusId(initial?.id || '')
  }, [listId, statusId, statuses, task?.status_detail?.category, workflows])

  const addAttachments = (files: File[]) => {
    if (task || createdTask || saving || !files.length) return
    const next = enqueueTaskAttachmentFiles(attachmentQueue, files)
    const addedIDs = new Set(next.added.map(item => item.id))
    setAttachmentQueue(next.queue.map(item => {
      if (!addedIDs.has(item.id) || !item.file.type.toLowerCase().startsWith('image/') || typeof URL.createObjectURL !== 'function') return item
      const previewUrl = URL.createObjectURL(item.file)
      attachmentObjectURLsRef.current.set(item.id, previewUrl)
      return { ...item, previewUrl }
    }))
    if (next.added.length) markDirty()
    if (next.errors.length) setError(next.errors.join(' '))
    if (fileRef.current) fileRef.current.value = ''
  }

  const pasteTaskImages = (event: ReactClipboardEvent<HTMLElement>) => {
    if (task || createdTask || saving) return
    const files = taskImageFilesFromClipboard(event.clipboardData)
    if (!files.length) return
    event.preventDefault()
    addAttachments(files)
  }

  const uploadCreationAttachments = async (taskID: string, creationSession: number) => {
    const pendingItems = attachmentQueue.filter(item => item.status === 'pending' || item.status === 'failed')
    let failed = 0
    for (const item of pendingItems) {
      if (creationSession !== creationSessionRef.current) return failed
      setAttachmentQueue(current => markTaskAttachmentQueueItem(current, item.id, 'uploading'))
      const form = taskAttachmentUploadForm(item.file, crypto.randomUUID())
      const result = await apiUpload<{ success?: boolean; attachment: TaskAttachment; deduped?: boolean; operation_id?: string }>(taskAttachmentUploadEndpoint(taskID), form)
      if (creationSession !== creationSessionRef.current) return failed
      if (result.success && result.data?.attachment) {
        setAttachmentQueue(current => markTaskAttachmentQueueItem(current, item.id, 'uploaded'))
      } else {
        failed++
        setAttachmentQueue(current => markTaskAttachmentQueueItem(current, item.id, 'failed', result.error || 'No se pudo adjuntar el archivo.'))
      }
    }
    return failed
  }

  const taskCompleted = statuses.find(status => status.id === statusId)?.category === 'done'
  const manualProgressValidation = validateManualProgress(progressInput)
  const progressValid = taskCompleted || progressMode === 'automatic' || manualProgressValidation.valid
  const currentStart = dateFields.value('start', startAt), currentDue = dateFields.value('due', dueAt)
  const baseCanSave = Boolean(taskEditable && title.trim() && ownerId && listId && statusId && progressValid && dateFields.valid && (!currentStart || !currentDue || new Date(currentDue) >= new Date(currentStart)))
  const queueProgress = taskAttachmentQueueProgress(attachmentQueue)
  const saveIntent = taskCreationAttachmentSaveIntent(createdTask?.id, attachmentQueue, baseCanSave)
  const leadCreationBlocked = !task && !createdTask && Boolean(relatedScope?.leadId) && !leadsEnabled
  const canSave = !leadCreationBlocked && (task ? baseCanSave : saveIntent !== 'none')

  const settleCloseDecision = useCallback((allowed: boolean) => {
    const resolve = closeDecisionRef.current
    closeDecisionRef.current = null
    closeDecisionPromiseRef.current = null
    resolve?.(allowed)
  }, [])
  const requestClose = useCallback((): Promise<boolean> => {
    if (savingRef.current) return Promise.resolve(false)
    if (dirtyRef.current || (createdTask && queueProgress.pending > 0)) {
      setConfirmClose(true)
      if (!closeDecisionPromiseRef.current) {
        closeDecisionPromiseRef.current = new Promise<boolean>(resolve => {
          closeDecisionRef.current = resolve
        })
      }
      return closeDecisionPromiseRef.current
    }
    onCloseRef.current()
    return Promise.resolve(true)
  }, [createdTask, queueProgress.pending])
  requestCloseRef.current = requestClose
  useImperativeHandle(forwardedRef, () => ({ requestClose }), [requestClose])
  useEffect(() => {
    if (!confirmClose) return
    const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
    const frame = requestAnimationFrame(() => confirmCloseContinueRef.current?.focus({ preventScroll: true }))
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        event.preventDefault()
        event.stopImmediatePropagation()
        setConfirmClose(false)
        settleCloseDecision(false)
        return
      }
      if (event.key !== 'Tab') return
      const focusable = Array.from(confirmCloseDialogRef.current?.querySelectorAll<HTMLButtonElement>('button:not([disabled])') || [])
      if (!focusable.length) return
      const index = focusable.indexOf(document.activeElement as HTMLButtonElement)
      event.preventDefault()
      focusable[(index + (event.shiftKey ? -1 : 1) + focusable.length) % focusable.length]?.focus({ preventScroll: true })
      event.stopImmediatePropagation()
    }
    document.addEventListener('keydown', onKeyDown, true)
    return () => {
      cancelAnimationFrame(frame)
      document.removeEventListener('keydown', onKeyDown, true)
      if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true })
    }
  }, [confirmClose, settleCloseDecision])
  useEffect(() => {
    if (open) return
    setConfirmClose(false)
    settleCloseDecision(false)
  }, [open, settleCloseDecision])
  useEffect(() => () => settleCloseDecision(false), [settleCloseDecision])

  const save = async (confirmGrants = false) => {
    if (savingRef.current || !taskEditable || !dateFields.validate() || !canSave) return false
    const submittedStart = dateFields.value('start', startAt), submittedDue = dateFields.value('due', dueAt)
    const creationSession = creationSessionRef.current
    savingRef.current = true
    setSaving(true)
    setError('')
    if (saveIntent === 'retry-attachments' && createdTask) {
      const failed = await uploadCreationAttachments(createdTask.id, creationSession)
      if (creationSession !== creationSessionRef.current) return false
      if (failed) {
        savingRef.current = false
        setSaving(false)
        setError(`La tarea ya está creada. ${failed} ${failed === 1 ? 'archivo sigue pendiente' : 'archivos siguen pendientes'}; puedes reintentar sin duplicarla.`)
        return false
      }
      onClose()
      return true
    }
    // A keyboard save can precede blur of the percentage field.
    const submittedProgress = !taskCompleted && progressMode === 'manual' && manualProgressValidation.valid
      ? manualProgressValidation.value : manualProgress
    const draftBody = {
      title: title.trim(), description, type, priority,
      assigned_to: ownerId, collaborator_ids: collaboratorIds,
      list_id: listId, status_id: statusId,
      start_at: submittedStart ? new Date(submittedStart).toISOString() : '',
      due_at: submittedDue ? new Date(submittedDue).toISOString() : '',
      is_all_day: Boolean(submittedStart || submittedDue) && allDay,
      progress: taskCompleted ? 100 : progressMode === 'automatic' ? (task?.progress || 0) : submittedProgress,
      progress_mode: progressMode,
      manual_progress: submittedProgress,
      is_milestone: milestone,
      recurrence_rule: recurrence, reminder_minutes: reminder || 0,
			color,
      ...(parentTaskId && !task ? { parent_task_id: parentTaskId } : {}),
      ...(!task && relatedScope ? {
        ...(relatedScope.contactId ? { contact_id: relatedScope.contactId } : {}),
        ...(relatedScope.leadId ? { lead_id: relatedScope.leadId } : {}),
        ...(relatedScope.eventId ? { event_id: relatedScope.eventId } : {}),
      } : {}),
      ...(task ? { version: editVersion } : {}),
      confirm_grants: confirmGrants,
    }
    const creationOperation = !task ? retainTaskCreateOperation(createOperationRef.current, draftBody) : null
    if (creationOperation) createOperationRef.current = creationOperation
    const operationId = creationOperation?.operationID || crypto.randomUUID()
    const body = { ...(!task ? creationOperation!.payload as typeof draftBody : draftBody), operation_id: operationId, confirm_grants: confirmGrants }
    onOperation?.(operationId, true)
    const result = task
      ? await apiPut<TaskMutationResponse>(`/api/tasks/${task.id}`, body)
      : parentTaskId
        ? await apiPost<TaskMutationResponse>(`/api/tasks/${parentTaskId}/children`, {
            title: body.title,
            description: body.description,
            priority: body.priority,
            assigned_to: body.assigned_to,
            status_id: body.status_id,
            start_at: body.start_at,
            due_at: body.due_at,
            is_all_day: body.is_all_day,
            operation_id: body.operation_id,
            confirm_grants: body.confirm_grants,
          })
        : await apiPost<TaskMutationResponse>('/api/tasks', body)
    if (creationSession !== creationSessionRef.current) {
      onOperation?.(operationId, false)
      return false
    }
    if (!result.success || !result.data?.task) {
      if (result.status === 409 && result.data?.code === 'access_change_confirmation_required') {
        setParticipantGrantPrompt(result.data.affected_user_ids || [])
        setError('')
      } else if (task && result.status === 409) {
        const latest = await apiGet<{ task: Task }>(`/api/tasks/${task.id}`)
        if (creationSession !== creationSessionRef.current) {
          onOperation?.(operationId, false)
          return false
        }
        if (latest.success && latest.data?.task) setEditVersion(latest.data.task.version || editVersion)
        setError('La tarea cambió en otra sesión. Conservamos todos tus campos; revisa y vuelve a guardar sobre la versión más reciente.')
      } else if (!task && (!result.status || result.status >= 500 || result.status === 408)) {
        createOperationRef.current = markTaskCreateUncertain(creationOperation!)
        setCreationUncertain(true)
        setError('No recibimos confirmación. Conservamos este intento; reintenta para recuperar la misma tarea sin duplicarla.')
      } else {
        if (!task && result.data?.code !== 'operation_payload_conflict') {
          createOperationRef.current = null
          setCreationUncertain(false)
        }
        setError(result.error || 'No se pudo guardar la tarea')
      }
      savingRef.current = false
      setSaving(false)
      onOperation?.(operationId, false)
      return false
    }
    createOperationRef.current = null
    setCreationUncertain(false)
    onSaved(result.data.task, result.data.operation_id || operationId, result.data.hierarchy_counts)
    onOperation?.(operationId, false)
    if (!task && attachmentQueue.length) {
      setCreatedTask(result.data.task)
      setDirty(false)
      const failed = await uploadCreationAttachments(result.data.task.id, creationSession)
      if (creationSession !== creationSessionRef.current) return false
      if (failed) {
        savingRef.current = false
        setSaving(false)
        setError(`La tarea quedó creada correctamente. ${failed} ${failed === 1 ? 'archivo no pudo adjuntarse' : 'archivos no pudieron adjuntarse'}; reintenta y no crearemos otra tarea.`)
        // The task already exists and the enclosing retry controls now own
        // the remaining upload work. Closing only the expanded editor exposes
        // those controls without ever creating the task again.
        return true
      }
    }
    onClose()
    return true
  }

  if (!open || typeof document === 'undefined') return null
  const advancedPreview = [
    type !== 'reminder' && TASK_TYPE_CONFIG[type]?.label,
    collaboratorIds.length > 0 && `${collaboratorIds.length} ${collaboratorIds.length === 1 ? 'colaborador' : 'colaboradores'}`,
    milestone && 'Hito',
    recurrence && 'Recurrente',
    reminder > 0 && 'Con aviso',
    !progressValid ? 'Revisa el progreso' : progressMode === 'automatic' ? 'Progreso automático' : manualProgress > 0 && `${manualProgress}%`,
    color && 'Color propio',
  ].filter(Boolean).join(' · ')
  const recurrenceOptions = [
    { value: '', label: 'No se repite', description: 'Tarea única', leading: <Repeat2 className="h-4 w-4" /> },
    { value: 'daily', label: 'Cada día', description: 'Se repite diariamente', leading: <Repeat2 className="h-4 w-4" /> },
    { value: 'weekdays', label: 'Días laborables', description: 'De lunes a viernes', leading: <Repeat2 className="h-4 w-4" /> },
    { value: 'weekly', label: 'Cada semana', description: 'Mismo día cada semana', leading: <Repeat2 className="h-4 w-4" /> },
    { value: 'monthly', label: 'Cada mes', description: 'Misma fecha cada mes', leading: <Repeat2 className="h-4 w-4" /> },
  ]
  const reminderOptions = REMINDER_OPTIONS.map(option => ({ value: String(option.value), label: option.label, description: option.value ? 'Antes de la entrega' : 'Sin aviso previo', leading: <CalendarRange className="h-4 w-4" /> }))
  const resizeEdges: TaskWindowResizeEdge[] = ['n', 'e', 's', 'w', 'ne', 'nw', 'se', 'sw']
  const windowVisual = taskWindowVisualState(taskWindow.effectiveMode, taskWindow.isMobile)
  return createPortal(
    <div data-task-editor-modal data-window-mode={taskWindow.effectiveMode} data-backdrop-mode={windowVisual.blocksWorkspace ? 'modal' : taskWindow.effectiveMode} style={{ ...windowVisual.backdropStyle, zIndex: TASK_OVERLAY_LAYERS.window }} className={`fixed inset-0 transition-[background-color,backdrop-filter] duration-200 ${windowVisual.blocksWorkspace ? '' : 'pointer-events-none'}`} onMouseDown={event => { if (event.target === event.currentTarget && windowVisual.blocksWorkspace) void requestClose() }}>
      <div ref={dialogRef} onPaste={pasteTaskImages} onKeyDown={event => { if (!event.defaultPrevented && isTaskEditorSubmitShortcut(event.nativeEvent) && !document.querySelector(`${TASK_PICKER_BLOCKING_LAYER_SELECTOR}, [role="dialog"][aria-label^="Elegir "]`)) { event.preventDefault(); void save() } }} data-window-mode={taskWindow.effectiveMode} tabIndex={-1} role="dialog" aria-modal={taskWindow.isModal} aria-labelledby="task-editor-title" aria-busy={saving} style={taskWindow.panelStyle} className={`pointer-events-auto fixed flex flex-col overflow-hidden border border-white/80 bg-white shadow-[0_28px_80px_rgba(15,23,42,0.24)] ring-1 ring-slate-900/5 outline-none ${taskWindow.effectiveMode === 'maximized' || taskWindow.isMobile ? 'rounded-none sm:rounded-2xl' : taskWindow.effectiveMode === 'docked' ? 'rounded-l-3xl' : 'rounded-3xl'}`}>
        <div onPointerDown={taskWindow.beginDrag} onDoubleClick={event => { if (!taskWindow.isMobile && !(event.target as HTMLElement).closest('[data-no-window-drag]')) taskWindow.toggleMaximized() }} className={`flex shrink-0 select-none items-center justify-between gap-3 border-b border-slate-100 px-4 py-2 sm:px-6 ${taskWindow.effectiveMode === 'floating' ? 'cursor-move' : ''}`}>
          <div className="min-w-0">
            <h2 id="task-editor-title" className="flex items-center gap-2 text-base font-bold text-slate-900"><ListTodo className="h-5 w-5 shrink-0 text-emerald-600" />{task ? 'Editar tarea' : parentTaskId ? 'Crear subtarea' : 'Crear una tarea'}</h2>
            {parentTaskTitle && !task && <p className="mt-1 truncate text-xs text-slate-500">Dentro de {parentTaskTitle}</p>}
          </div>
          <div data-no-window-drag className="flex shrink-0 items-center gap-0.5">{!taskWindow.isMobile && <><button type="button" title="Acoplar a la derecha" aria-label="Acoplar a la derecha" onClick={() => taskWindow.setMode('docked')} className={`rounded-xl p-2.5 [@media(pointer:coarse)]:p-3 transition ${taskWindow.effectiveMode === 'docked' ? 'bg-emerald-50 text-emerald-700' : 'text-slate-400 hover:bg-slate-100'}`}><PanelRight className="h-4 w-4" /></button><button type="button" title="Ventana flotante" aria-label="Ventana flotante" onClick={() => taskWindow.setMode('floating')} className={`rounded-xl p-2.5 [@media(pointer:coarse)]:p-3 transition ${taskWindow.effectiveMode === 'floating' ? 'bg-emerald-50 text-emerald-700' : 'text-slate-400 hover:bg-slate-100'}`}><Move className="h-4 w-4" /></button>{taskWindow.effectiveMode === 'floating' && <button type="button" title="Restablecer tamaño" aria-label="Restablecer tamaño" onClick={taskWindow.resetGeometry} className="rounded-xl p-2.5 [@media(pointer:coarse)]:p-3 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700"><RotateCcw className="h-4 w-4" /></button>}<button type="button" title={taskWindow.effectiveMode === 'maximized' ? 'Restaurar' : 'Maximizar'} aria-label={taskWindow.effectiveMode === 'maximized' ? 'Restaurar' : 'Maximizar'} onClick={taskWindow.toggleMaximized} className="rounded-xl p-2.5 [@media(pointer:coarse)]:p-3 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700">{taskWindow.effectiveMode === 'maximized' ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}</button></>}<button type="button" aria-label="Cerrar formulario" disabled={saving} onClick={() => { void requestClose() }} className="rounded-xl p-2.5 [@media(pointer:coarse)]:p-3 text-slate-400 transition hover:bg-slate-100 hover:text-slate-700 disabled:opacity-40"><X className="h-5 w-5" /></button></div>
        </div>

        <div inert={Boolean(createdTask) || creationUncertain} aria-disabled={Boolean(createdTask) || creationUncertain} className={`min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4 sm:px-6 sm:py-5 ${createdTask ? 'opacity-70' : ''}`}>
          <div className="mx-auto max-w-4xl">
          <input autoFocus aria-label="Nombre de la tarea" aria-required="true" value={title} onChange={event => { setTitle(event.target.value); markDirty() }} placeholder="¿Qué hay que lograr?" className="min-h-11 w-full rounded-lg border border-transparent bg-transparent px-1 text-xl font-semibold text-slate-900 outline-none placeholder:text-slate-400 hover:border-slate-200 focus:border-emerald-300 focus:ring-2 focus:ring-emerald-50 sm:text-2xl" />
          <div className="mt-4 grid gap-3" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, max(160px, 46%)), 1fr))' }}>
            <div className="min-w-0 space-y-1.5 text-xs font-semibold text-slate-600"><span>Lista</span>
              <TaskListPicker compact disabled={Boolean(parentTaskId || task?.parent_task_id)} environmentId={catalogEnvironmentID} value={listId} lists={catalogLists} folders={catalogFolders} selectedLabel={task?.list_id === listId ? task.list_name : undefined} selectedDescription={task?.list_id === listId && task.folder_name ? `${task.folder_name} / ${task.list_name || 'Lista'}` : undefined} onItemsLoaded={mergeRemoteCatalog} onChange={(next, list) => { if (list) setCatalogLists(current => mergeTaskCatalogPage(current, [list])); setListId(next); markDirty() }} />
            </div>
            <div className="min-w-0 space-y-1.5 text-xs font-semibold text-slate-600"><span>Estado</span>
              <TaskStatusPicker compact className="!min-h-11" value={statusId} statuses={statuses} onChange={nextID => { setStatusId(nextID); if (nextID) setError(''); markDirty() }} />
            </div>
            <div className="min-w-0 space-y-1.5 text-xs font-semibold text-slate-600"><span>Responsable</span>
              <TaskUserCombobox compact users={users} value={ownerId} onChange={value => { setOwnerId(value); markDirty() }} />
            </div>
            <div className="min-w-0 space-y-1.5 text-xs font-semibold text-slate-600"><span>Prioridad</span>
              <TaskPriorityPicker value={priority} compact onChange={next => { setPriority(next); markDirty() }} />
            </div>
          </div>
          <div className="mt-4">
            <div className="mb-1.5 text-xs font-semibold text-slate-600">{startAt ? 'Fechas' : 'Fecha de entrega'}</div>
            <TaskDateRangePicker compact label="Fecha de entrega" startValue={startAt} endValue={dueAt} allDay={allDay} disabled={saving || Boolean(createdTask)} pending={saving} onStartDraftStateChange={dateFields.track('start')} onEndDraftStateChange={dateFields.track('due')} onAllDayDraftChange={value => { setAllDay(value); markDirty() }} onApply={range => { setStartAt(range.startAt); setDueAt(range.endAt); setAllDay(range.isAllDay); markDirty() }} />
          </div>
          <TaskDescriptionEditor value={description} onChange={value => { setDescription(value); markDirty() }} storageScope={storageScope} panelRef={dialogRef} disabled={saving || Boolean(createdTask)} pending={saving && !createdTask} onSubmit={save} className="mt-2" error={error && <div role="alert" className="mb-3 rounded-xl border border-rose-100 bg-rose-50 px-3 py-2.5 text-xs font-medium text-rose-700">{error}</div>} />

          {!task && <section className="mt-2">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <button type="button" disabled={saving || Boolean(createdTask)} onClick={() => fileRef.current?.click()} className="inline-flex min-h-11 shrink-0 items-center gap-1.5 rounded-xl bg-emerald-50 px-3 text-xs font-semibold text-emerald-700 transition hover:bg-emerald-100 disabled:opacity-40"><Paperclip className="h-4 w-4" />Adjuntar</button>
              <input ref={fileRef} type="file" multiple className="hidden" onChange={event => { addAttachments(Array.from(event.target.files || [])); event.target.value = '' }} />
              <span className="text-xs text-slate-500">{queueProgress.total ? `Adjuntos ${queueProgress.uploaded}/${queueProgress.total}` : 'También puedes pegar imágenes.'}</span>
            </div>
            {attachmentQueue.length > 0 && <div className="mt-2 grid gap-2" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 250px), 1fr))' }}>{attachmentQueue.map(item => <div key={item.id} className={`flex min-w-0 items-center gap-2 rounded-xl border px-3 py-2.5 ${item.status === 'failed' ? 'border-rose-200 bg-rose-50' : item.status === 'uploaded' ? 'border-emerald-200 bg-emerald-50' : 'border-slate-200 bg-slate-50'}`}><span className="flex h-9 w-9 shrink-0 items-center justify-center overflow-hidden rounded-xl bg-white text-slate-500 shadow-sm">{item.status === 'uploading' ? <Loader2 className="h-4 w-4 animate-spin text-emerald-600" /> : item.status === 'uploaded' ? <Check className="h-4 w-4 text-emerald-600" /> : item.previewUrl ? <img src={item.previewUrl} alt="" className="h-full w-full object-cover" /> : <FileImage className="h-4 w-4" />}</span><span className="min-w-0 flex-1"><span className="block truncate text-xs font-semibold text-slate-700">{item.file.name}</span><span className={`block truncate text-[10px] ${item.status === 'failed' ? 'text-rose-600' : 'text-slate-400'}`}>{item.status === 'failed' ? item.error : item.status === 'uploaded' ? 'Adjuntado' : item.status === 'uploading' ? 'Subiendo…' : `${Math.max(1, Math.round(item.file.size / 1024))} KB · pendiente`}</span></span>{item.status !== 'uploading' && item.status !== 'uploaded' && <button type="button" aria-label={`Quitar ${item.file.name}`} onClick={() => { const url = attachmentObjectURLsRef.current.get(item.id); if (url && typeof URL.revokeObjectURL === 'function') URL.revokeObjectURL(url); attachmentObjectURLsRef.current.delete(item.id); setAttachmentQueue(current => current.filter(candidate => candidate.id !== item.id)) }} className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-white hover:text-rose-600"><X className="h-3.5 w-3.5" /></button>}</div>)}</div>}
          </section>}

          {!parentTaskId && <details key={task?.id || 'new'} open={Boolean(task)} data-task-advanced className="group/advanced mt-4 rounded-xl [container-type:inline-size] border border-slate-200">
            <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 rounded-xl px-3 py-2 text-sm font-semibold text-slate-700 hover:bg-slate-50 focus-visible:ring-2 focus-visible:ring-emerald-400">
              <Settings2 className="h-4 w-4 shrink-0 text-slate-500" /><span className="shrink-0">Opciones avanzadas</span>
              <span className={`ml-auto min-w-0 truncate text-xs font-normal ${progressValid ? 'text-slate-500' : 'text-rose-700'}`}>{advancedPreview || <span className="hidden [@container(min-width:440px)]:inline">Tipo, colaboradores, progreso y avisos</span>}</span>
              <ChevronRight className="h-4 w-4 shrink-0 text-slate-400 transition-transform group-open/advanced:rotate-90 motion-reduce:transition-none" />
            </summary>
            <div className="space-y-4 border-t border-slate-100 p-4">
              {!parentTaskId && <div>
                <div className="mb-2 text-xs font-semibold text-slate-500">Tipo</div>
                <div className="grid gap-1.5" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 120px), 1fr))' }}>{(Object.keys(TASK_TYPE_CONFIG) as TaskType[]).map(key => <button key={key} onClick={() => { setType(key); markDirty() }} className={`rounded-xl border px-2 py-2 text-xs transition ${type === key ? 'border-emerald-300 bg-emerald-50 text-emerald-700' : 'border-slate-200 text-slate-500 hover:bg-slate-50'}`}><span className="mr-1">{TASK_TYPE_CONFIG[key].icon}</span>{TASK_TYPE_CONFIG[key].label}</button>)}</div>
              </div>}
							{!parentTaskId && <div><div className="mb-2 text-xs font-semibold text-slate-500">Color de identidad</div><button type="button" aria-label="Heredar color de la lista" onClick={() => { setColor(null); markDirty() }} className={`mb-2 flex min-h-11 w-full items-center gap-3 rounded-xl border px-3 text-left ${color === null ? 'border-emerald-300 bg-emerald-50' : 'border-slate-200'}`}><span className="h-7 w-7 rounded-lg border-2 border-white shadow" style={{ backgroundColor: inheritedColor }} /><span className="min-w-0 flex-1"><span className="block text-xs font-bold text-slate-700">Heredar de la lista</span><span className="block truncate text-[10px] text-slate-400">{selectedList?.name || 'Color predeterminado'} · {inheritedColor}</span></span>{color === null && <Check className="h-4 w-4 text-emerald-600" />}</button><TaskColorPicker value={effectiveColor} label="Personalizar color de la tarea" onChange={value => { setColor(value); markDirty() }} /></div>}
              {!parentTaskId && <div><div className="mb-1 text-xs font-semibold text-slate-500">Colaboradores</div><p className="mb-2 text-[10px] leading-4 text-slate-400">Participantes adicionales; el responsable continúa siendo el propietario.</p><TaskCollaboratorPicker users={users} value={collaboratorIds} ownerID={ownerId} onChange={value => { setCollaboratorIds(value); markDirty() }} emptyLabel={ownerId ? 'Sin colaboradores adicionales.' : 'Selecciona primero un responsable.'} /></div>}
              {!parentTaskId && <div className="flex flex-wrap gap-2"><button onClick={() => { setMilestone(value => !value); markDirty() }} className={`flex items-center gap-1.5 rounded-xl border px-3 py-2 text-xs font-medium ${milestone ? 'border-violet-300 bg-violet-50 text-violet-700' : 'border-slate-200 text-slate-600'}`}><Flag className="h-3.5 w-3.5" /> Hito</button></div>}
              {!parentTaskId && <TaskProgressControl id={`task-editor-progress-${task?.id || 'new'}`} mode={progressMode} inputValue={progressInput} canonicalManualValue={manualProgress} effectiveProgress={task?.progress || 0} completed={taskCompleted} disabled={saving || Boolean(createdTask)} error={progressError} subtaskDone={task?.subtask_done || 0} subtaskCount={task?.subtask_count || 0} onModeChange={nextMode => { if (nextMode === progressMode) return; setProgressMode(nextMode); setProgressError(''); setProgressInput(String(manualProgress)); markDirty() }} onInputChange={value => { setProgressInput(value); setProgressError(''); markDirty() }} onCommit={() => { const validation = validateManualProgress(progressInput); if (!validation.valid) { setProgressError(validation.error); return }; setProgressError(''); setManualProgress(validation.value); setProgressInput(String(validation.value)); if (validation.value !== manualProgress) markDirty() }} onReset={() => { setProgressInput(String(manualProgress)); setProgressError('') }} />}
              {!parentTaskId && <div className="grid gap-3" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(min(100%, 210px), 1fr))' }}><div className="min-w-0 text-xs font-semibold text-slate-500"><Repeat2 className="mr-1 inline h-3.5 w-3.5" />Recurrencia<div className="mt-1.5"><TaskSelectPicker value={recurrence} options={recurrenceOptions} onChange={value => { setRecurrence(value); markDirty() }} label="Seleccionar recurrencia" /></div></div><div className="text-xs font-semibold text-slate-500">Recordatorio<div className="mt-1.5"><TaskSelectPicker value={String(reminder)} options={reminderOptions} onChange={value => { setReminder(Number(value)); markDirty() }} label="Seleccionar recordatorio" /></div></div></div>}
          </div></details>}
          {leadCreationBlocked && <div role="status" className="mt-4 rounded-xl border border-slate-200 bg-slate-50 px-4 py-3 text-sm text-slate-600">{leadPolicyReady ? 'Leads está desactivado.' : 'Estamos comprobando la disponibilidad de Leads.'} Conservamos este borrador; no se pueden crear nuevas tareas vinculadas a una oportunidad.</div>}
          </div>
        </div>

        <footer className="shrink-0 border-t border-slate-100 bg-white px-3 py-2.5 sm:px-6">
          {error && <div role="alert" className="mb-2 max-h-24 overflow-y-auto rounded-xl bg-rose-50 px-3 py-2 text-xs font-medium text-rose-700">{error}</div>}
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className={`hidden text-xs sm:block ${createdTask ? 'font-semibold text-amber-700' : 'text-slate-500'}`}>{createdTask ? 'La tarea ya existe. Quedan adjuntos pendientes.' : <><kbd className="rounded border border-slate-200 bg-slate-50 px-1.5 py-1 text-[11px]">Ctrl/⌘ + Enter</kbd> para guardar</>}</span>
          <div className="ml-auto flex max-w-full gap-2"><button disabled={saving} onClick={() => { void requestClose() }} className="min-h-11 rounded-xl px-3 py-2 text-sm font-semibold text-slate-600 hover:bg-slate-200 disabled:cursor-not-allowed disabled:opacity-40">{createdTask ? 'Cerrar' : 'Cancelar'}</button><button disabled={!canSave || saving} onClick={() => { void save() }} className="min-h-11 rounded-xl bg-emerald-600 px-4 py-2 text-sm font-semibold text-white shadow-sm transition hover:bg-emerald-700 disabled:cursor-not-allowed disabled:bg-slate-200 disabled:text-slate-500">{saving ? createdTask ? 'Reintentando…' : attachmentQueue.length && !task ? 'Creando y adjuntando…' : parentTaskId && !task ? 'Creando subtarea…' : 'Guardando…' : createdTask ? `Reintentar ${queueProgress.pending} ${queueProgress.pending === 1 ? 'adjunto' : 'adjuntos'}` : creationUncertain ? 'Reintentar creación' : task ? 'Guardar cambios' : parentTaskId ? 'Crear subtarea' : 'Crear tarea'}</button></div>
        </div>
        </footer>
        {taskWindow.effectiveMode === 'floating' && resizeEdges.map(edge => <span key={edge} data-task-window-resize={edge} aria-hidden="true" onPointerDown={event => taskWindow.beginResize(edge, event)} className={`absolute z-10 ${edge === 'n' ? '-top-1 left-4 right-4 h-2 cursor-n-resize' : edge === 's' ? '-bottom-1 left-4 right-4 h-2 cursor-s-resize' : edge === 'e' ? '-right-1 bottom-4 top-4 w-2 cursor-e-resize' : edge === 'w' ? '-left-1 bottom-4 top-4 w-2 cursor-w-resize' : edge === 'ne' ? '-right-1 -top-1 h-4 w-4 cursor-ne-resize' : edge === 'nw' ? '-left-1 -top-1 h-4 w-4 cursor-nw-resize' : edge === 'se' ? '-bottom-1 -right-1 h-4 w-4 cursor-se-resize' : '-bottom-1 -left-1 h-4 w-4 cursor-sw-resize'}`} />)}
      </div>
      {confirmClose && <div className="pointer-events-auto fixed inset-0 z-[160] flex items-center justify-center bg-slate-950/45 p-4 backdrop-blur-sm"><div ref={confirmCloseDialogRef} role="alertdialog" aria-modal="true" aria-labelledby="task-editor-close-title" aria-describedby="task-editor-close-description" className="w-full max-w-md rounded-3xl bg-white p-6 shadow-2xl"><h3 id="task-editor-close-title" className="text-lg font-black text-slate-900">{createdTask ? '¿Cerrar con adjuntos pendientes?' : '¿Descartar el borrador?'}</h3><p id="task-editor-close-description" className="mt-2 text-sm leading-6 text-slate-500">{createdTask ? 'La tarea ya fue creada y no se duplicará. Si cierras ahora, los archivos fallidos saldrán de esta cola.' : 'Hay cambios sin guardar. Puedes continuar editando o cerrar y descartarlos.'}</p><div className="mt-6 flex justify-end gap-2"><button ref={confirmCloseContinueRef} type="button" onClick={() => { setConfirmClose(false); settleCloseDecision(false) }} className="rounded-xl px-4 py-2.5 text-sm font-semibold text-slate-600 hover:bg-slate-100">Continuar editando</button><button type="button" onClick={() => { setConfirmClose(false); setDirty(false); onCloseRef.current(); settleCloseDecision(true) }} className="rounded-xl bg-rose-600 px-4 py-2.5 text-sm font-semibold text-white">{createdTask ? 'Cerrar' : 'Descartar'}</button></div></div></div>}
      <TaskParticipantGrantConfirmDialog
        open={participantGrantPrompt.length > 0}
        affectedUserIDs={participantGrantPrompt}
        users={users}
        busy={saving}
        onClose={() => setParticipantGrantPrompt([])}
        onConfirm={() => { setParticipantGrantPrompt([]); void save(true) }}
      />
    </div>,
    document.body,
  )
})

export default TaskEditorModal
