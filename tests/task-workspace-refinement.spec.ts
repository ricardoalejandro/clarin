import { expect, test, type Locator, type Page, type Route } from '@playwright/test'
import type { Task, WorkEventOccurrence } from '../frontend/src/types/task'

type FixtureTask = ReturnType<typeof makeTask> & Pick<Task, 'folder_id' | 'folder_name' | 'is_all_day'>

const baseURL = process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:3011'
const now = '2026-07-30T12:00:00.000Z'

function firstCalendarDay(page: Page) {
  return page.locator('[data-calendar-month-grid]').getByRole('button', { name: /^Crear el / }).first()
}

function quickTaskLists(page: Page) {
  return {
    source: page.getByRole('button', { name: /^Trabajo principal \d+ tareas abiertas$/ }),
    inbox: page.getByRole('button', { name: /^Bandeja general \d+ tareas abiertas$/ }),
  }
}

const todoStatus = { id: 'status-todo', account_id: 'account-work', workflow_id: 'workflow-main', name: 'Por hacer', color: '#64748b', category: 'not_started', sort_order: 0, is_default: true, created_at: now, updated_at: now }
const activeStatus = { id: 'status-active', account_id: 'account-work', workflow_id: 'workflow-main', name: 'En curso', color: '#3b82f6', category: 'active', sort_order: 1, is_default: false, created_at: now, updated_at: now }
const doneStatus = { id: 'status-done', account_id: 'account-work', workflow_id: 'workflow-main', name: 'Completada', color: '#10b981', category: 'done', sort_order: 2, is_default: false, created_at: now, updated_at: now }
const statuses = [todoStatus, activeStatus, doneStatus]
const fullPermissions = { level: 'full' as const, can_view: true, can_comment: true, can_edit: true, can_delete: true, can_archive: true, can_trash: true, can_restore: true, can_manage_access: true, inherited_from: 'account_admin' as const }
const containerFullPermissions = { ...fullPermissions, can_delete: false, can_archive: true, can_trash: false }
const viewPermissions = { level: 'view' as const, can_view: true, can_comment: false, can_edit: false, can_delete: false, can_archive: false, can_trash: false, can_restore: false, can_manage_access: false, inherited_from: 'task_grant' as const }

function list(id: string, name: string, folderId = '', order = 1024, taskCount = 0, isDefault = false) {
  return { id, account_id: 'account-work', environment_id: 'env-work', folder_id: folderId || undefined, workflow_id: 'workflow-main', workflow_inherited: Boolean(folderId), is_default: isDefault, name, description: '', color: isDefault ? '#10b981' : '#3b82f6', icon: isDefault ? 'inbox' : 'list', sort_order: order, created_by: 'user-owner', created_at: now, updated_at: now, task_count: taskCount, open_task_count: taskCount, completed_task_count: 0, cancelled_task_count: 0, permissions: { ...containerFullPermissions, can_delete: !isDefault && taskCount === 0, can_trash: !isDefault && taskCount === 0 } }
}

function makeTask() {
  return {
    id: 'task-refinement', account_id: 'account-work', created_by: 'user-owner', assigned_to: 'user-owner', assigned_to_name: 'Ricardo Rojas',
    title: 'Preparar propuesta profesional', description: '', type: 'reminder', priority: 'medium', status: 'pending', status_id: todoStatus.id,
    status_detail: todoStatus, list_id: 'list-work', list_name: 'Trabajo principal', sort_order: 1024, progress: 0,
    progress_mode: 'manual', manual_progress: 0, progress_source: 'manual', subtask_done: 0, subtask_count: 0,
    start_at: '2026-07-30T09:00:00.000Z', due_at: '2026-08-01T09:00:00.000Z', version: 1,
    recurrence_rule: '', reminder_minutes: 0, notes: '', created_at: now, updated_at: now,
    environment_id: 'env-work', environment_name: 'General', access_mode: 'inherit' as const, effective_access_level: 'full' as const, permissions: fullPermissions,
    collaborators: [{ user_id: 'user-admin', display_name: 'Administrador', username: 'admin', created_at: now }],
  }
}

async function json(route: Route, body: unknown, status = 200) {
  await route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) })
}

async function installWorkspaceMock(page: Page, options: { subtasks?: boolean; calendarItems?: boolean; summaryTotal?: number } = {}) {
  let task: FixtureTask = {
    ...makeTask(),
    ...(options.subtasks ? { subtask_count: 2, subtask_done: 1, progress_mode: 'automatic' as const, progress: 50 } : {}),
    ...(options.calendarItems ? { start_at: '2026-08-22T13:00:00.000Z', due_at: '2026-08-22T14:00:00.000Z', is_all_day: false } : {}),
  }
  let childTasks = options.subtasks ? [{
    ...makeTask(), id: 'subtask-open', parent_task_id: task.id, title: 'Preparar materiales', sort_order: 1024,
    subtask_count: 0, subtask_done: 0, collaborators: [],
  }, {
    ...makeTask(), id: 'subtask-done', parent_task_id: task.id, title: 'Confirmar responsables', sort_order: 2048,
    status: 'completed', status_id: doneStatus.id, status_detail: doneStatus, progress: 100, subtask_count: 0, subtask_done: 0, collaborators: [],
  }] : []
  const subtaskReads: string[] = []
  const subtaskWrites: Array<Record<string, unknown>> = []
  let createdTasks: FixtureTask[] = []
  let workspaceSocket: { send(message: string): void } | undefined
  let trashTasks = [{ ...makeTask(), id: 'task-trash', title: 'Tarea eliminada explícitamente', deleted_at: '2026-06-20T12:00:00.000Z', version: 4 }]
  let trashRetentionDays: number | null = 30
  let trashContainers = [{ id: 'list-trash', type: 'list' as const, name: 'Lista archivada', color: '#3b82f6', icon: 'list', deleted_at: '2026-06-20T12:00:00.000Z', archived_at: '2026-06-19T12:00:00.000Z', lifecycle: 'trash' as const, original_folder_name: 'Cliente Alfa', list_count: 0, task_count: 0, next_eligible_at: '2026-07-20T12:00:00.000Z', can_purge: true, can_restore: true, restore_blocked: false }]
  let hierarchy = {
    folders: [{
      id: 'folder-client', account_id: 'account-work', workflow_id: 'workflow-main', name: 'Cliente Alfa', description: '', color: '#8b5cf6', sort_order: 1024,
      environment_id: 'env-work', icon: 'folder', created_by: 'user-owner', created_at: now, updated_at: now, task_count: 0, open_task_count: 0, completed_task_count: 0, cancelled_task_count: 0, permissions: containerFullPermissions, lists: [list('list-folder', 'Lista de carpeta', 'folder-client', 1024)],
    }, {
      id: 'folder-beta', account_id: 'account-work', workflow_id: 'workflow-main', name: 'Cliente Beta', description: '', color: '#f59e0b', sort_order: 2048,
      environment_id: 'env-work', icon: 'folder', created_by: 'user-owner', created_at: now, updated_at: now, task_count: 0, open_task_count: 0, completed_task_count: 0, cancelled_task_count: 0, permissions: containerFullPermissions, lists: [],
    }],
    root_lists: [list('list-default', 'Bandeja general', '', 0, 0, true), list('list-work', 'Trabajo principal', '', 2048, 1)],
  }
  let archivedLists: Array<ReturnType<typeof list> & { archived_at: string; lifecycle: 'archived' }> = []
  const privateEnvironment = {
    id: 'env-private', account_id: 'account-work', name: 'Privado remoto', description: 'Entorno fuera de la primera página', color: '#7c3aed', icon: 'lock', sort_order: 2048,
    visibility: 'restricted' as const, default_access_level: 'none' as const, is_default: false, version: 2, access_revision: 4, created_at: now, updated_at: now,
    folder_count: 1, list_count: 2, task_count: 1, permissions: containerFullPermissions,
  }
  const privateFolder = {
    id: 'folder-private', account_id: 'account-work', environment_id: privateEnvironment.id, workflow_id: 'workflow-main', name: 'Carpeta reservada', description: '', color: '#7c3aed', sort_order: 1024,
    icon: 'folder', created_by: 'user-owner', created_at: now, updated_at: now, task_count: 1, open_task_count: 1, completed_task_count: 0, cancelled_task_count: 0, lists: [],
  }
  const privateDefaultList = { ...list('list-private-default', 'Bandeja privada', '', 0, 0, true), environment_id: privateEnvironment.id, permissions: containerFullPermissions }
  const privateRemoteList = { ...list('list-private-remote', 'Lista remota especial', privateFolder.id, 1024, 1), environment_id: privateEnvironment.id, permissions: containerFullPermissions }
  const sharedTask = {
    ...makeTask(), id: 'task-shared-private', title: 'Tarea privada compartida', list_id: 'list-secret', list_name: 'Lista secreta', folder_id: 'folder-secret', folder_name: 'Carpeta secreta',
    environment_id: 'env-work', environment_name: 'General', breadcrumbs_visible: false, access_mode: 'private' as const, effective_access_level: 'view' as const,
    permissions: viewPermissions, collaborators: [],
  }
  let calendarEvent: WorkEventOccurrence = {
    event: {
      id: 'event-calendar', account_id: 'account-work', list_id: 'list-work', environment_id: 'env-work', organizer_id: 'user-owner', organizer_name: 'Ricardo Rojas',
      title: 'Revisión del calendario', description: 'Resumen operativo antes de editar el evento.', location: 'Sala Norte', resolved_color: '#8b5cf6', color_source: 'item',
      availability: 'busy', is_all_day: false, start_at: '2026-08-22T15:00:00.000Z', end_at: '2026-08-22T16:00:00.000Z', timezone: 'America/Lima',
      status: 'scheduled', version: 1, created_by: 'user-owner', created_at: now, updated_at: now, list_name: 'Trabajo principal', list_visible: true, attendees: [],
      capabilities: { can_view: true, can_edit: true, can_invite: true, can_cancel: true, can_trash: true, can_restore: false, can_purge: false, can_respond: false, can_set_reminder: true },
    },
    series_id: 'event-calendar', occurrence_key: '2026-08-22T15:00:00.000Z', start_at: '2026-08-22T15:00:00.000Z', end_at: '2026-08-22T16:00:00.000Z', is_exception: false,
  }
  const calendarSpanTask = {
    ...task,
    id: 'calendar-span',
    title: 'Campaña de lanzamiento',
    description: 'Rango continuo de trabajo.',
    start_at: '2026-08-18T00:00:00.000Z',
    due_at: '2026-08-20T23:59:00.000Z',
    is_all_day: true,
    version: 1,
  }
  let sharedResources = [{ id: sharedTask.id, type: 'task', name: sharedTask.title, color: '#7c3aed', icon: 'task', effective_access_level: 'view' }]
  const sharedResourceReads: string[] = []
  const structureWrites: Array<Record<string, unknown>> = []
  const folderStructureWrites: Array<{ folderId: string; body: Record<string, unknown> }> = []
  const appearanceWrites: Array<{ path: string; body: Record<string, unknown> }> = []
  const collaboratorWrites: Array<Record<string, unknown>> = []
  const taskWrites: Array<Record<string, unknown>> = []
  const createWrites: Array<Record<string, unknown>> = []
  const folderCreateWrites: Array<Record<string, unknown>> = []
  const bulkMoves: Array<Record<string, unknown>> = []
  const bulkUpdates: Array<Record<string, unknown>> = []
  const taskQueries: Array<{ search: string; at: number; sharedWithMe: boolean; environmentId: string }> = []
  const agendaQueries: URLSearchParams[] = []
  const summaryQueries: URLSearchParams[] = []
  const revokedTaskIDs = new Set<string>()
  let nextTaskReadGate: { requested: () => void; wait: Promise<void> } | null = null
  const environmentWrites: Array<Record<string, unknown>> = []
  let generalEnvironmentName = 'General'
  let structureRefreshDelayMs = 0
  const structureRefreshCompletions: string[] = []
  const structureReads: string[] = []
  const environmentDetailReads: string[] = []
  const remoteListQueries: Array<{ search: string; cursor: string; at: number }> = []
  const remoteFolderQueries: Array<{ limit: string; at: number }> = []
  const attachmentUploads: Array<{ taskId: string; filename: string }> = []
  const trashWrites: Array<{ path: string; method: string; body: Record<string, unknown> }> = []
  const containerLifecycleWrites: Array<{ path: string; method: string; body: Record<string, unknown> }> = []
  const attachmentCommentWrites: Array<Record<string, unknown>> = []
  const attachmentCommentMutations: Array<{ method: string; body: Record<string, unknown> }> = []
  const eventWrites: Array<Record<string, unknown>> = []
  const historicalReads: string[] = []
  const textAttachment = {
    id: 'attachment-text', account_id: 'account-work', task_id: 'task-refinement', media_asset_id: 'asset-text',
    filename: 'notas-operativas.txt', content_type: 'text/plain', media_type: 'document', size_bytes: 76,
    url: '/api/media/file/account-work/notas-operativas.txt', uploaded_by: 'user-owner', created_at: now,
  }
  let attachmentComments: Array<Record<string, unknown>> = []
  let failNextDescriptionWrite = false
  let failNextAttachmentUpload = false
  let failNextCreateStatus = 0
  let requireNextBulkParticipantGrant = false
  let nextCreateWait: Promise<void> | undefined

  if (process.env.PLAYWRIGHT_LOCAL_SERVER === '1') {
    await page.route(`${baseURL}/dashboard/tasks**`, async route => {
      if (route.request().resourceType() !== 'document') {
        await route.continue()
        return
      }
      // The local Next dev server may reset one document stream during HMR.
      // This retries ECONNRESET only; HTTP/application failures remain visible.
      const response = await route.fetch({ maxRetries: 1 })
      const headers = response.headers()
      const csp = headers['content-security-policy']
      if (csp) headers['content-security-policy'] = csp.replace("script-src 'self' 'unsafe-inline'", "script-src 'self' 'unsafe-inline' 'unsafe-eval'")
      await route.fulfill({ response, headers })
    })
  }
  await page.routeWebSocket('**/ws**', socket => { workspaceSocket = socket; socket.onMessage(() => undefined) })
  await page.route('**/api/**', async route => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname
    let body: Record<string, unknown> = {}
    try { body = request.postDataJSON() } catch { body = {} }
    if (url.searchParams.get('lifecycle') === 'archive' && path.startsWith(`/api/tasks/${task.id}`)) {
      historicalReads.push(`${path}?${url.searchParams.toString()}`)
    }

    if (path === '/api/me') {
      await json(route, { success: true, user: { id: 'user-owner', username: 'ricardo', display_name: 'Ricardo Rojas', role: 'admin', is_admin: true, account_id: 'account-work', permissions: ['tasks'] }, accounts: [] })
      return
    }
    if (path === '/api/tasks/environments') {
      const general = { id: 'env-work', account_id: 'account-work', name: generalEnvironmentName, description: '', color: '#10b981', icon: 'layers', sort_order: 0, visibility: 'account', default_access_level: 'edit', is_default: true, version: 1, access_revision: 1, created_at: now, updated_at: now, folder_count: hierarchy.folders.length, list_count: hierarchy.root_lists.length + hierarchy.folders.flatMap(folder => folder.lists).length, task_count: 1, permissions: containerFullPermissions }
      const search = (url.searchParams.get('search') || '').toLocaleLowerCase()
      const environments = search ? [general, privateEnvironment].filter(environment => environment.name.toLocaleLowerCase().includes(search)) : [general]
      await json(route, { success: true, environments, next_cursor: search ? null : 'environment-page-2', can_create: true })
      return
    }
    if (path === '/api/tasks/environments/env-work' && request.method() === 'PATCH') {
      environmentWrites.push(body)
      generalEnvironmentName = String(body.name || generalEnvironmentName)
      await json(route, { success: true, environment: { id: 'env-work', account_id: 'account-work', name: generalEnvironmentName, description: String(body.description || ''), color: String(body.color || '#10b981'), icon: String(body.icon || 'layers'), sort_order: 0, visibility: 'account', default_access_level: 'edit', is_default: true, version: 2, access_revision: 1, created_at: now, updated_at: now, folder_count: hierarchy.folders.length, list_count: hierarchy.root_lists.length + hierarchy.folders.flatMap(folder => folder.lists).length, task_count: 1, permissions: containerFullPermissions } })
      return
    }
    if (path === `/api/tasks/environments/${privateEnvironment.id}`) {
      environmentDetailReads.push(privateEnvironment.id)
      await json(route, { success: true, environment: privateEnvironment })
      return
    }
    if (path === '/api/tasks/environments/env-work/folders') {
      structureReads.push('folders')
      if (structureRefreshDelayMs) {
        await new Promise(resolve => setTimeout(resolve, structureRefreshDelayMs))
        structureRefreshCompletions.push('folders')
      }
      await json(route, { success: true, folders: hierarchy.folders.map(folder => ({ ...folder, environment_id: 'env-work', lists: [] })), next_cursor: null })
      return
    }
    if (path === '/api/tasks/environments/env-work/lists') {
      if (structureRefreshDelayMs) {
        await new Promise(resolve => setTimeout(resolve, structureRefreshDelayMs))
        structureRefreshCompletions.push('lists')
      }
      const folderID = url.searchParams.get('folder_id')
      structureReads.push(folderID ? `lists:${folderID}` : 'lists:root')
      const scope = url.searchParams.get('scope')
      const source = scope === 'all'
        ? [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)]
        : folderID
          ? hierarchy.folders.find(folder => folder.id === folderID)?.lists || []
          : hierarchy.root_lists
      const search = (url.searchParams.get('search') || '').toLocaleLowerCase()
      await json(route, { success: true, lists: source.filter(item => !search || item.name.toLocaleLowerCase().includes(search)).map(item => ({ ...item, environment_id: 'env-work', permissions: item.permissions || containerFullPermissions })), next_cursor: null })
      return
    }
    if (path === '/api/tasks/folders' && request.method() === 'POST') {
      folderCreateWrites.push(body)
      const folder = { id: `folder-created-${hierarchy.folders.length}`, account_id: 'account-work', environment_id: 'env-work', workflow_id: 'workflow-main', name: String(body.name), description: '', color: String(body.color || '#64748b'), icon: String(body.icon || 'folder'), sort_order: (hierarchy.folders.length + 1) * 1024, created_by: 'user-owner', created_at: now, updated_at: now, task_count: 0, open_task_count: 0, completed_task_count: 0, cancelled_task_count: 0, access_mode: 'inherit', access_revision: 1, permissions: containerFullPermissions, lists: [] }
      hierarchy = { ...hierarchy, folders: [...hierarchy.folders, folder] }
      structureRefreshDelayMs = 2_500
      await json(route, { success: true, folder }, 201)
      return
    }
    if (path === '/api/tasks/lists' && request.method() === 'POST') {
      const createdList = { ...list(`list-created-${hierarchy.root_lists.length}`, String(body.name), String(body.folder_id || ''), 4096), access_mode: 'inherit' as const, access_revision: 1 }
      hierarchy = body.folder_id
        ? { ...hierarchy, folders: hierarchy.folders.map(folder => folder.id === body.folder_id ? { ...folder, lists: [...folder.lists, createdList] } : folder) }
        : { ...hierarchy, root_lists: [...hierarchy.root_lists, createdList] }
      structureRefreshDelayMs = 2_500
      await json(route, { success: true, list: createdList }, 201)
      return
    }
    if (path === '/api/tasks/environments/env-work/shared-resources') {
      sharedResourceReads.push('env-work')
      await json(route, { success: true, items: sharedResources, next_cursor: null })
      return
    }
    if (path === `/api/tasks/environments/${privateEnvironment.id}/folders`) {
      remoteFolderQueries.push({ limit: url.searchParams.get('limit') || '', at: Date.now() })
      await json(route, { success: true, folders: [privateFolder], next_cursor: null })
      return
    }
    if (path === `/api/tasks/environments/${privateEnvironment.id}/lists`) {
      const search = (url.searchParams.get('search') || '').toLocaleLowerCase()
      const cursor = url.searchParams.get('cursor') || ''
      remoteListQueries.push({ search, cursor, at: Date.now() })
      if (url.searchParams.get('scope') === 'all' && search === 'especial' && !cursor) {
        await json(route, { success: true, lists: [], next_cursor: 'remote-list-page-2' })
        return
      }
      const lists = cursor === 'remote-list-page-2'
        ? [privateRemoteList]
        : url.searchParams.get('folder_id') === privateFolder.id
          ? [privateRemoteList]
          : [privateDefaultList]
      await json(route, { success: true, lists, next_cursor: null })
      return
    }
    if (path === '/api/tasks/hierarchy') { await json(route, hierarchy); return }
    if (path === '/api/tasks/agenda' && request.method() === 'GET') {
      agendaQueries.push(new URLSearchParams(url.searchParams))
      const agendaItems = options.calendarItems ? [
        { kind: 'task', key: `task:${task.id}`, task: { ...task, description: 'Descripción breve de la tarea.', breadcrumbs_visible: true } },
        { kind: 'task', key: 'task:calendar-span', task: calendarSpanTask },
        ...createdTasks.map(item => ({ kind: 'task', key: `task:${item.id}`, task: item })),
        { kind: 'event', key: 'event:event-calendar:2026-08-22T15:00:00.000Z', event: calendarEvent },
      ] : []
      const search = (url.searchParams.get('search') || '').toLocaleLowerCase()
      const priorities = url.searchParams.get('priorities')?.split(',') || []
      const filtered = agendaItems.filter(item => item.kind === 'event' || ('task' in item && (!search || item.task!.title.toLocaleLowerCase().includes(search)) && (!priorities.length || priorities.includes(item.task!.priority))))
      await json(route, { success: true, items: filtered, next_cursor: null }); return
    }
    if (path === '/api/tasks/events/event-calendar' && request.method() === 'PUT') {
      eventWrites.push(body)
      const nextVersion = calendarEvent.event.version + 1
      const timing = {
        start_at: !body.is_all_day && typeof body.start_at === 'string' ? body.start_at : undefined,
        end_at: !body.is_all_day && typeof body.end_at === 'string' ? body.end_at : undefined,
        start_date: body.is_all_day && typeof body.start_date === 'string' ? body.start_date : undefined,
        end_date_exclusive: body.is_all_day && typeof body.end_date_exclusive === 'string' ? body.end_date_exclusive : undefined,
      }
      const nextEvent = {
        ...calendarEvent.event,
        ...body,
        version: nextVersion,
        ...timing,
      }
      calendarEvent = {
        ...calendarEvent,
        ...timing,
        is_exception: body.scope === 'occurrence' || calendarEvent.is_exception,
        event: nextEvent,
      }
      await json(route, { success: true, event: nextEvent })
      return
    }
    if (path === '/api/tasks/events' && request.method() === 'POST') {
      eventWrites.push(body)
      await json(route, {
        success: true,
        event: {
          id: `event-created-${eventWrites.length}`, account_id: 'account-work', list_id: body.list_id,
          organizer_id: 'user-owner', organizer_name: 'Ricardo Rojas', title: body.title,
          description: '', availability: body.availability, is_all_day: body.is_all_day,
          start_at: body.start_at, end_at: body.end_at, start_date: body.start_date,
          end_date_exclusive: body.end_date_exclusive, timezone: body.timezone, recurrence_rule: '',
          color: null, resolved_color: '#10B981', color_source: 'list', version: 1,
          operation_id: body.operation_id, lifecycle: 'active', attendees: [],
          capabilities: { can_view: true, can_edit: true, can_invite: true, can_cancel: true, can_trash: true, can_restore: false, can_purge: false, can_rsvp: false, can_set_reminder: true },
          created_at: now, updated_at: now,
        },
      }, 201)
      return
    }
    if (path === '/api/tasks/environments/env-work/hierarchy' && url.searchParams.get('lifecycle') === 'archive') {
      historicalReads.push(`${path}?${url.searchParams.toString()}`)
      const historical = archivedLists.length
        ? archivedLists
        : [{ ...hierarchy.root_lists[1], archived_at: now, lifecycle: 'archived' as const, task_count: 1, open_task_count: 0, completed_task_count: 1 }]
      await json(route, { success: true, lifecycle: 'archived', folders: [], root_lists: historical.map(item => ({ ...item, permissions: { ...viewPermissions, inherited_from: 'historical_read_only' } })) })
      return
    }
    if (path === '/api/tasks/trash-policy' && request.method() === 'GET') { await json(route, { success: true, retention_days: trashRetentionDays, can_manage: true }); return }
    if (path === '/api/tasks/trash-policy' && request.method() === 'PUT') { trashWrites.push({ path, method: request.method(), body }); trashRetentionDays = body.retention_days === null ? null : Number(body.retention_days); await json(route, { success: true, retention_days: trashRetentionDays, can_manage: true }); return }
    if (path === '/api/tasks/trash/containers') { await json(route, { success: true, containers: trashContainers }); return }
    if (path === '/api/tasks/trash/environments') { await json(route, { success: true, environments: [] }); return }
    if (path === '/api/tasks/workflows') { structureReads.push('workflows'); await json(route, { workflows: [{ id: 'workflow-main', account_id: 'account-work', name: 'Flujo principal', is_default: true, created_by: 'user-owner', created_at: now, updated_at: now, statuses }] }); return }
    if (path === '/api/account/users') {
      await json(route, { users: [
        { id: 'user-owner', username: 'ricardo', display_name: 'Ricardo Rojas', role: 'Administrador' },
        { id: 'user-admin', username: 'admin', display_name: 'Administrador', role: 'Administrador' },
        { id: 'user-analyst', username: 'analista', display_name: 'Ana Analista', role: 'Analista' },
      ] })
      return
    }
    if (path === '/api/tasks/saved-views') { await json(route, { views: [] }); return }
    if (path === '/api/tasks/stats') { await json(route, { pending: 1, completed: 0, overdue: 0, cancelled: 0, today: 0 }); return }
    if (path === '/api/tasks/summary') {
      summaryQueries.push(new URLSearchParams(url.searchParams))
      const total = options.summaryTotal ?? 1
      await json(route, { success: true, summary: { total, done: 0, active: total, overdue: 20, owners: 1, progress: 35, by_status: [{ id: activeStatus.id, name: activeStatus.name, color: activeStatus.color, count: total }], by_owner: [{ id: 'user-owner', name: 'Ricardo Rojas', count: total, overdue: 20 }] } }); return
    }
    if (path === '/api/tasks' && request.method() === 'GET') {
      const search = (url.searchParams.get('search') || '').toLocaleLowerCase()
      const sharedWithMe = url.searchParams.get('shared_with_me') === 'true'
      const environmentId = url.searchParams.get('environment_id') || ''
      taskQueries.push({ search, at: Date.now(), sharedWithMe, environmentId })
      const requestedListID = url.searchParams.get('list_id') || ''
      const requestedFolderID = url.searchParams.get('folder_id') || ''
      const activeItems = [task, ...createdTasks].filter(item => {
        if (revokedTaskIDs.has(item.id)) return false
        if (search && !`${item.title} ${item.description}`.toLocaleLowerCase().includes(search)) return false
        if (requestedListID && item.list_id !== requestedListID) return false
        if (requestedFolderID && item.folder_id !== requestedFolderID) return false
        return true
      })
      const items = url.searchParams.get('lifecycle') === 'archive'
        ? [{ ...task, status: 'completed', status_id: doneStatus.id, status_detail: doneStatus, permissions: { ...viewPermissions, inherited_from: 'historical_read_only' } }]
        : url.searchParams.get('deleted') === 'true'
        ? trashTasks
        : sharedWithMe
          ? [sharedTask]
          : environmentId === privateEnvironment.id
            ? []
            : activeItems
      const gate = nextTaskReadGate
      nextTaskReadGate = null
      if (gate) { gate.requested(); await gate.wait }
      await json(route, { tasks: items, total: items.length, next_cursor: null, has_more: false }).catch(() => undefined); return
    }
    if (path === '/api/tasks/gantt' && request.method() === 'GET') {
      await json(route, { tasks: [task, ...createdTasks], dependencies: [], critical_task_ids: [], slack_minutes: {}, unscheduled_count: 0 }); return
    }

    if (path === `/api/tasks/${task.id}` && request.method() === 'DELETE') { trashWrites.push({ path, method: request.method(), body }); await json(route, { success: true, task: { ...task, deleted_at: now, version: task.version + 1 }, version: task.version + 1 }); return }
    if (path === '/api/tasks/task-trash/restore' && request.method() === 'POST') { trashWrites.push({ path, method: request.method(), body }); trashTasks = []; await json(route, { success: true, task: { ...makeTask(), id: 'task-trash' } }); return }
    if (path === '/api/tasks/task-trash/purge' && request.method() === 'DELETE') { trashWrites.push({ path, method: request.method(), body }); trashTasks = []; await json(route, { success: true, purged: { tasks: 1, lists: 0, folders: 0 } }); return }
    if (path === '/api/tasks/lists/list-trash/restore' && request.method() === 'POST') { trashWrites.push({ path, method: request.method(), body }); trashContainers = []; await json(route, { success: true }); return }
    if (path === '/api/tasks/lists/list-trash/purge' && request.method() === 'DELETE') { trashWrites.push({ path, method: request.method(), body }); trashContainers = []; await json(route, { success: true, purged: { tasks: 0, lists: 1, folders: 0 } }); return }

    const listArchiveMatch = path.match(/^\/api\/tasks\/lists\/([^/]+)\/archive$/)
    if (listArchiveMatch && request.method() === 'POST') {
      const listID = listArchiveMatch[1]
      const target = [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)].find(item => item.id === listID)
      containerLifecycleWrites.push({ path, method: request.method(), body })
      if (!target) { await json(route, { success: false, error: 'Lista no encontrada.' }, 404); return }
      archivedLists = [...archivedLists.filter(item => item.id !== listID), { ...target, archived_at: now, lifecycle: 'archived' }]
      hierarchy = {
        root_lists: hierarchy.root_lists.filter(item => item.id !== listID),
        folders: hierarchy.folders.map(folder => ({ ...folder, lists: folder.lists.filter(item => item.id !== listID) })),
      }
      await json(route, { success: true, operation_id: body.operation_id })
      setTimeout(() => workspaceSocket?.send(JSON.stringify({ event: 'task_update', data: { action: 'list_archived', list_id: listID, operation_id: body.operation_id } })), 20)
      return
    }

    if (request.method() === 'DELETE' && /^\/api\/tasks\/lists\/[^/]+$/.test(path)) {
      containerLifecycleWrites.push({ path, method: request.method(), body })
      await json(route, { success: false, error: 'Se requiere una vista previa.' }, 409)
      return
    }
    const removalPreview = path.match(/^\/api\/tasks\/lists\/([^/]+)\/removal-preview$/)
    if (removalPreview && request.method() === 'POST') {
      const target = [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)].find(item => item.id === removalPreview[1])
      if (!target) { await json(route, { success: false, error: 'Lista no encontrada.' }, 404); return }
      await json(route, { success: true, preview: {
        type: 'list', id: target.id, name: target.name, environment_id: target.environment_id,
        lifecycle: 'active', mode: body.mode, preview_token: 'preview-' + target.id, requires_name: true,
        can_execute: target.permissions.can_trash, blockers: [], requires_destination: false,
        counts: {
          lists: 0, tasks: target.task_count, subtasks: 0, events: 0, whiteboards: 0,
          open_tasks: target.open_task_count, completed_tasks: target.completed_task_count, cancelled_tasks: target.cancelled_task_count,
        },
      } })
      return
    }
    const listTrashMatch = path.match(/^\/api\/tasks\/lists\/([^/]+)\/remove$/)
    if (listTrashMatch && request.method() === 'POST') {
      const listID = listTrashMatch[1]
      containerLifecycleWrites.push({ path, method: request.method(), body })
      hierarchy = {
        root_lists: hierarchy.root_lists.filter(item => item.id !== listID),
        folders: hierarchy.folders.map(folder => ({ ...folder, lists: folder.lists.filter(item => item.id !== listID) })),
      }
      await json(route, { success: true, operation_id: body.operation_id })
      setTimeout(() => workspaceSocket?.send(JSON.stringify({ event: 'task_update', data: { action: 'list_trashed', list_id: listID, operation_id: body.operation_id } })), 20)
      return
    }

    const structureMatch = path.match(/^\/api\/tasks\/lists\/([^/]+)\/structure$/)
    if (structureMatch && request.method() === 'PUT') {
      if (!Object.prototype.hasOwnProperty.call(body, 'folder_id') && !Object.prototype.hasOwnProperty.call(body, 'before_list_id')) {
        appearanceWrites.push({ path, body })
        const update = (item: ReturnType<typeof list>) => item.id === structureMatch[1] ? { ...item, ...body } : item
        hierarchy = { folders: hierarchy.folders.map(folder => ({ ...folder, lists: folder.lists.map(update) })), root_lists: hierarchy.root_lists.map(update) }
        await json(route, { success: true, hierarchy })
        return
      }
      structureWrites.push(body)
      const moving = [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)].find(item => item.id === structureMatch[1])!
      const targetFolderID = typeof body.folder_id === 'string' ? body.folder_id : ''
      hierarchy = {
        folders: hierarchy.folders.map(folder => ({ ...folder, lists: [...folder.lists.filter(item => item.id !== moving.id), ...(folder.id === targetFolderID ? [{ ...moving, folder_id: folder.id, workflow_inherited: true, sort_order: 2048 }] : [])] })),
        root_lists: [...hierarchy.root_lists.filter(item => item.id !== moving.id), ...(!targetFolderID ? [{ ...moving, folder_id: undefined, workflow_inherited: true, sort_order: 2048 }] : [])],
      }
      await json(route, { success: true, hierarchy, operation_id: body.operation_id })
      return
    }

    const folderStructureMatch = path.match(/^\/api\/tasks\/folders\/([^/]+)\/structure$/)
    if (folderStructureMatch && request.method() === 'PUT') {
      folderStructureWrites.push({ folderId: folderStructureMatch[1], body })
      const moving = hierarchy.folders.find(folder => folder.id === folderStructureMatch[1])!
      const rest = hierarchy.folders.filter(folder => folder.id !== moving.id)
      const anchor = typeof body.before_folder_id === 'string' ? rest.findIndex(folder => folder.id === body.before_folder_id) : -1
      const index = anchor >= 0 ? anchor : rest.length
      hierarchy = { ...hierarchy, folders: [...rest.slice(0, index), moving, ...rest.slice(index)].map((folder, position) => ({ ...folder, sort_order: (position + 1) * 1024 })) }
      await json(route, { success: true, hierarchy, operation_id: body.operation_id })
      return
    }

    const folderUpdateMatch = path.match(/^\/api\/tasks\/folders\/([^/]+)$/)
    if (folderUpdateMatch && request.method() === 'PUT') {
      appearanceWrites.push({ path, body })
      hierarchy = { ...hierarchy, folders: hierarchy.folders.map(folder => folder.id === folderUpdateMatch[1] ? { ...folder, ...body } : folder) }
      await json(route, { success: true })
      return
    }

    if (path === `/api/tasks/${task.id}/collaborators` && request.method() === 'PUT') {
      collaboratorWrites.push(body)
      const userIds = body.user_ids as string[]
      task = {
        ...task,
        version: task.version + 1,
        collaborators: userIds.map(id => id === 'user-admin'
          ? { user_id: id, display_name: 'Administrador', username: 'admin', created_at: now }
          : { user_id: id, display_name: 'Ana Analista', username: 'analista', created_at: now }),
      }
      const { collaborators: _omitted, ...taskWithoutCollaborators } = task
      await json(route, { task: taskWithoutCollaborators, collaborators: task.collaborators, version: task.version })
      return
    }
    if (path === `/api/tasks/${task.id}/description` && request.method() === 'PATCH') {
      taskWrites.push(body)
      if (failNextDescriptionWrite) {
        failNextDescriptionWrite = false
        await json(route, { success: false, error: 'No pudimos guardar la descripción.' }, 500)
        return
      }
      const description = String(body.description ?? '')
      if (description !== task.description && Number(body.version) !== task.version) {
        await json(route, {
          success: false,
          code: 'version_conflict',
          error: 'La descripción cambió en otra sesión',
          current: { description: task.description, version: task.version, updated_at: task.updated_at },
        }, 409)
        return
      }
      if (description !== task.description) {
        task = { ...task, description, version: task.version + 1, updated_at: new Date().toISOString() }
      }
      await json(route, {
        success: true,
        current: { description: task.description, version: task.version, updated_at: task.updated_at },
        operation_id: body.operation_id,
      })
      return
    }
    if (path === `/api/tasks/${task.id}` && request.method() === 'PUT') {
      taskWrites.push(body)
      if (failNextDescriptionWrite && Object.prototype.hasOwnProperty.call(body, 'description')) {
        failNextDescriptionWrite = false
        await json(route, { error: 'No pudimos guardar la descripción.' }, 500)
        return
      }
      const status = statuses.find(item => item.id === body.status_id)
      task = { ...task, ...body, version: task.version + 1, ...(status ? { status_id: status.id, status_detail: status } : {}) }
      await json(route, { task })
      return
    }
    if (path === '/api/tasks' && request.method() === 'POST') {
      createWrites.push(body)
      if (failNextCreateStatus) {
        const status = failNextCreateStatus
        failNextCreateStatus = 0
        await json(route, { error: status === 409 ? 'La tarea cambió mientras se estaba creando.' : 'No se pudo crear la tarea.' }, status)
        return
      }
      const created = { ...makeTask(), ...body, id: `task-created-${createdTasks.length + 1}`, title: String(body.title || ''), version: 1, collaborators: [] }
      createdTasks = [created, ...createdTasks]
      const wait = nextCreateWait
      nextCreateWait = undefined
      if (wait) await wait
      await json(route, { task: created, operation_id: body.operation_id }, 201)
      setTimeout(() => workspaceSocket?.send(JSON.stringify({ event: 'task_update', data: { action: 'created', task: created, operation_id: body.operation_id } })), 20)
      return
    }
    const attachmentUploadMatch = path.match(/^\/api\/tasks\/([^/]+)\/attachments\/upload$/)
    if (attachmentUploadMatch && request.method() === 'POST') {
      const multipart = request.postData() || ''
      const filename = multipart.match(/filename="([^"]+)"/)?.[1] || 'archivo-sin-nombre'
      attachmentUploads.push({ taskId: attachmentUploadMatch[1], filename })
      if (failNextAttachmentUpload) {
        failNextAttachmentUpload = false
        await json(route, { error: 'Fallo temporal de almacenamiento.' }, 503)
        return
      }
      await json(route, {
        success: true,
        attachment: {
          id: `attachment-upload-${attachmentUploads.length}`, account_id: 'account-work', task_id: attachmentUploadMatch[1], media_asset_id: `asset-upload-${attachmentUploads.length}`,
          filename, content_type: 'image/png', media_type: 'image', size_bytes: 68, url: `/api/media/file/account-work/${filename}`, uploaded_by: 'user-owner', created_at: now,
        },
      }, 201)
      return
    }
    if (path === '/api/tasks/bulk-move' && request.method() === 'POST') {
      bulkMoves.push(body)
      const sourceListID = task.list_id
      const destinationListID = String(body.destination_list_id || task.list_id)
      const destination = [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)].find(item => item.id === destinationListID)
      const destinationFolder = hierarchy.folders.find(folder => folder.lists.some(item => item.id === destinationListID))
      task = { ...task, list_id: destinationListID, list_name: destination?.name || task.list_name, folder_id: destinationFolder?.id, folder_name: destinationFolder?.name, version: task.version + 1 }
      const updateListCounts = (item: ReturnType<typeof list>) => item.id === sourceListID
        ? { ...item, task_count: Math.max(0, item.task_count - 1), open_task_count: Math.max(0, item.open_task_count - 1) }
        : item.id === destinationListID
          ? { ...item, task_count: item.task_count + 1, open_task_count: item.open_task_count + 1 }
          : item
      hierarchy = {
        root_lists: hierarchy.root_lists.map(updateListCounts),
        folders: hierarchy.folders.map(folder => {
          const nextLists = folder.lists.map(updateListCounts)
          const taskCount = nextLists.reduce((sum, item) => sum + item.task_count, 0)
          const openTaskCount = nextLists.reduce((sum, item) => sum + item.open_task_count, 0)
          return { ...folder, lists: nextLists, task_count: taskCount, open_task_count: openTaskCount }
        }),
      }
      const allLists = [...hierarchy.root_lists, ...hierarchy.folders.flatMap(folder => folder.lists)]
      await json(route, {
        success: true,
        operation_id: body.operation_id,
        tasks: [task],
        orders: { [destinationListID]: [task.id] },
        hierarchy_counts: {
          revision: task.version,
          captured_at: new Date().toISOString(),
          task_count: allLists.reduce((sum, item) => sum + item.task_count, 0),
          open_task_count: allLists.reduce((sum, item) => sum + item.open_task_count, 0),
          completed_task_count: 0,
          cancelled_task_count: 0,
          lists: allLists.map(item => ({ id: item.id, task_count: item.task_count, open_task_count: item.open_task_count, completed_task_count: item.completed_task_count, cancelled_task_count: item.cancelled_task_count })),
          folders: hierarchy.folders.map(folder => ({ id: folder.id, task_count: folder.task_count, open_task_count: folder.open_task_count, completed_task_count: folder.completed_task_count, cancelled_task_count: folder.cancelled_task_count })),
        },
      })
      return
    }
    if (path === '/api/tasks/bulk-update' && request.method() === 'POST') {
      bulkUpdates.push(body)
      if (requireNextBulkParticipantGrant && body.property === 'assigned_to' && body.confirm_grants !== true) {
        requireNextBulkParticipantGrant = false
        await json(route, { success: false, code: 'access_change_confirmation_required', affected_user_ids: [String(body.value)] }, 409)
        return
      }
      const itemIDs = new Set(((body.items as Array<{ id: string }> | undefined) || []).map(item => item.id))
      const assignedTo = body.property === 'assigned_to' ? String(body.value) : ''
      const applyBulk = (item: ReturnType<typeof makeTask>) => itemIDs.has(item.id)
        ? {
            ...item,
            ...(body.property === 'assigned_to' ? {
              assigned_to: assignedTo,
              assigned_to_name: assignedTo === 'user-analyst' ? 'Ana Analista' : item.assigned_to_name,
            } : {}),
            version: item.version + 1,
          }
        : item
      task = applyBulk(task)
      createdTasks = createdTasks.map(applyBulk)
      await json(route, { success: true, operation_id: body.operation_id, tasks: [task, ...createdTasks].filter(item => itemIDs.has(item.id)) })
      return
    }
    const childTaskIndex = childTasks.findIndex(item => path === `/api/tasks/${item.id}`)
    const childResource = childTasks.find(item => path.startsWith(`/api/tasks/${item.id}/`))
    if (childTaskIndex >= 0 && request.method() === 'GET') { await json(route, { task: childTasks[childTaskIndex] }); return }
    if (childResource && request.method() === 'GET') {
      if (path.endsWith('/children')) { await json(route, { tasks: [] }); return }
      if (path.endsWith('/comments')) { await json(route, { comments: [], total: 0, limit: 100, offset: 0 }); return }
      if (path.endsWith('/activity')) { await json(route, { activity: [] }); return }
      if (path.endsWith('/attachments')) { await json(route, { attachments: [] }); return }
      if (path.endsWith('/dependencies')) { await json(route, { dependencies: [] }); return }
    }
    if (childTaskIndex >= 0 && request.method() === 'PUT') {
      subtaskWrites.push(body)
      const status = statuses.find(item => item.id === body.status_id)
      childTasks = childTasks.map((item, index) => index === childTaskIndex
        ? { ...item, ...body, version: item.version + 1, ...(status ? { status: status.category === 'done' ? 'completed' : 'pending', status_id: status.id, status_detail: status } : {}) }
        : item)
      const completed = childTasks.filter(item => item.status_detail?.category === 'done').length
      task = { ...task, subtask_done: completed, progress: Math.round(completed / childTasks.length * 100), version: task.version + 1 }
      await json(route, { task: childTasks[childTaskIndex], operation_id: body.operation_id }); return
    }
    const createdTaskIndex = createdTasks.findIndex(item => path === `/api/tasks/${item.id}`)
    const createdTaskResource = createdTasks.find(item => path.startsWith(`/api/tasks/${item.id}/`))
    if (createdTaskIndex >= 0 && request.method() === 'GET') { await json(route, { task: createdTasks[createdTaskIndex] }); return }
    if (createdTaskResource && request.method() === 'GET') {
      if (path.endsWith('/children')) { await json(route, { tasks: [] }); return }
      if (path.endsWith('/comments')) { await json(route, { comments: [], total: 0, limit: 100, offset: 0, has_more: false }); return }
      if (path.endsWith('/activity')) { await json(route, { activity: [] }); return }
      if (path.endsWith('/attachments')) { await json(route, { attachments: [] }); return }
      if (path.endsWith('/dependencies')) { await json(route, { dependencies: [] }); return }
    }
    if (createdTaskIndex >= 0 && request.method() === 'PUT') {
      taskWrites.push(body)
      const status = statuses.find(item => item.id === body.status_id)
      const updated = { ...createdTasks[createdTaskIndex], ...body, version: createdTasks[createdTaskIndex].version + 1, ...(status ? { status_id: status.id, status_detail: status } : {}) }
      createdTasks = createdTasks.map((item, index) => index === createdTaskIndex ? updated : item)
      await json(route, { task: updated, operation_id: body.operation_id }); return
    }
    if (path === `/api/tasks/${calendarSpanTask.id}` && request.method() === 'GET') { await json(route, { task: calendarSpanTask }); return }
    if (path.startsWith(`/api/tasks/${calendarSpanTask.id}/`) && request.method() === 'GET') {
      if (path.endsWith('/children')) { await json(route, { tasks: [] }); return }
      if (path.endsWith('/comments')) { await json(route, { comments: [], total: 0, limit: 100, offset: 0, has_more: false }); return }
      if (path.endsWith('/activity')) { await json(route, { activity: [] }); return }
      if (path.endsWith('/attachments')) { await json(route, { attachments: [] }); return }
      if (path.endsWith('/dependencies')) { await json(route, { dependencies: [] }); return }
    }
    if (path === `/api/tasks/${task.id}`) { await json(route, { task: url.searchParams.get('lifecycle') === 'archive' ? { ...task, status: 'completed', status_id: doneStatus.id, status_detail: doneStatus, permissions: { ...viewPermissions, inherited_from: 'historical_read_only' } } : task }); return }
    if (path === `/api/tasks/${task.id}/children`) { subtaskReads.push(path); await json(route, { tasks: childTasks }); return }
    if (path === `/api/tasks/${task.id}/comments`) { await json(route, { comments: [], total: 0, limit: 100, offset: 0 }); return }
    if (path === `/api/tasks/${task.id}/activity`) { await json(route, { activity: [] }); return }
    if (path === `/api/tasks/${task.id}/attachments`) { await json(route, { attachments: [textAttachment] }); return }
    if (path === `/api/tasks/${task.id}/attachments/${textAttachment.id}/preview`) {
      await json(route, { preview: { id: 'preview-text', account_id: 'account-work', task_id: task.id, attachment_id: textAttachment.id, kind: 'text', status: 'ready', url: '/api/media/file/account-work/notas-operativas.txt', page_count: 0, version: 1, created_at: now, updated_at: now } }); return
    }
    if (path === `/api/tasks/${task.id}/attachments/${textAttachment.id}/comments` && request.method() === 'GET') {
      await json(route, { comments: attachmentComments }); return
    }
    if (path === `/api/tasks/${task.id}/attachments/${textAttachment.id}/comments` && request.method() === 'POST') {
      attachmentCommentWrites.push(body)
      const comment = { id: `attachment-comment-${attachmentComments.length + 1}`, account_id: 'account-work', task_id: task.id, attachment_id: textAttachment.id, author_id: 'user-owner', author_name: 'Ricardo Rojas', body: body.body, anchor: body.anchor, version: 1, created_at: now, updated_at: now, can_resolve: true, mentions: [] }
      attachmentComments = [...attachmentComments, comment]
      await json(route, { comment }, 201); return
    }
    const attachmentCommentResolveMatch = path.match(new RegExp(`^/api/tasks/${task.id}/attachments/${textAttachment.id}/comments/([^/]+)/resolve$`))
    if (attachmentCommentResolveMatch && request.method() === 'PUT') {
      attachmentCommentMutations.push({ method: request.method(), body })
      const commentID = attachmentCommentResolveMatch[1]
      attachmentComments = attachmentComments.map(comment => comment.id === commentID
        ? { ...comment, version: Number(comment.version) + 1, resolved_at: body.resolved ? now : undefined, resolved_by_name: body.resolved ? 'Ricardo Rojas' : undefined, can_edit: !body.resolved, can_delete: !body.resolved, can_resolve: true }
        : comment)
      await json(route, { comment: attachmentComments.find(comment => comment.id === commentID), operation_id: body.operation_id }); return
    }
    if (path === '/api/media/file/account-work/notas-operativas.txt') {
      await route.fulfill({ status: 200, contentType: 'text/plain; charset=utf-8', body: 'Primera línea de contexto.\nSegunda línea para comentarios anclados.\n' }); return
    }
    if (path === `/api/tasks/${task.id}/dependencies`) { await json(route, { dependencies: [] }); return }
    if (path === `/api/tasks/${sharedTask.id}`) { await json(route, { task: sharedTask }); return }
    if (path === `/api/tasks/${sharedTask.id}/children`) { await json(route, { tasks: [] }); return }
    if (path === `/api/tasks/${sharedTask.id}/comments`) { await json(route, { comments: [], total: 0, limit: 100, offset: 0, has_more: false }); return }
    if (path === `/api/tasks/${sharedTask.id}/activity`) { await json(route, { activity: [] }); return }
    if (path === `/api/tasks/${sharedTask.id}/attachments`) { await json(route, { attachments: [] }); return }
    if (path === `/api/tasks/${sharedTask.id}/dependencies`) { await json(route, { dependencies: [] }); return }
    if (path.startsWith('/api/notifications')) { await json(route, { notifications: [], unread_count: 0, total: 0 }); return }
    await json(route, { success: true })
  })

  await page.context().addCookies([{ name: 'auth-token', value: 'task-refinement-session', url: baseURL, httpOnly: true, sameSite: 'Lax' }])
  await page.addInitScript(() => {
    localStorage.setItem('token', 'task-refinement-session')
    localStorage.setItem('clarin:last_activity_at', String(Date.now()))
    localStorage.setItem('clarin:auth_refreshed_at', String(Date.now()))
    localStorage.setItem('tasks:view', 'list')
  })

  return {
    structureWrites, folderStructureWrites, appearanceWrites, collaboratorWrites, taskWrites, createWrites, eventWrites, folderCreateWrites, bulkMoves, bulkUpdates, trashWrites, containerLifecycleWrites, taskQueries, agendaQueries, summaryQueries, environmentWrites, subtaskReads, subtaskWrites,
    holdNextTaskRead: () => {
      let requested!: () => void, release!: () => void
      const started = new Promise<void>(resolve => { requested = resolve })
      const wait = new Promise<void>(resolve => { release = resolve })
      nextTaskReadGate = { requested, wait }
      return { started, release }
    },
    environmentDetailReads, remoteListQueries, remoteFolderQueries, sharedResourceReads, structureRefreshCompletions, structureReads, attachmentUploads, attachmentCommentWrites, attachmentCommentMutations, historicalReads,
    failNextDescriptionWrite: () => { failNextDescriptionWrite = true },
    failNextAttachmentUpload: () => { failNextAttachmentUpload = true },
    failNextCreateConflict: () => { failNextCreateStatus = 409 },
    requireNextBulkParticipantGrant: () => { requireNextBulkParticipantGrant = true },
    addAnalystTask: () => {
      createdTasks = [{
        ...makeTask(), id: 'task-analyst', title: 'Tarea de Ana', assigned_to: 'user-analyst', assigned_to_name: 'Ana Analista', sort_order: 2048,
        start_at: '2026-08-23T10:00:00.000Z', due_at: '2026-08-23T11:00:00.000Z', is_all_day: false,
      }, ...createdTasks]
    },
    holdNextCreate: () => {
      let release!: () => void
      nextCreateWait = new Promise(resolve => { release = resolve })
      return release
    },
    addClosedHistoryList: () => {
      hierarchy = {
        ...hierarchy,
        root_lists: [...hierarchy.root_lists, {
          ...list('list-ernesto', 'Ernesto', '', 3072, 31),
          open_task_count: 0,
          completed_task_count: 31,
          permissions: { ...containerFullPermissions, can_delete: false, can_archive: true, can_trash: false },
        }],
      }
    },
    emitTaskEvent: (data: Record<string, unknown>) => {
      if (!workspaceSocket) return false
      if (data.action === 'access_revoked' && data.target_type === 'task' && data.target_id === sharedTask.id) sharedResources = []
      if (data.action === 'access_revoked' && data.target_type === 'task') revokedTaskIDs.add(String(data.target_id))
      workspaceSocket.send(JSON.stringify({ event: 'task_update', data }))
      return true
    },
  }
}

async function drag(page: Page, source: Locator, target: Locator) {
  const sourceBox = await source.boundingBox()
  const targetBox = await target.boundingBox()
  expect(sourceBox).not.toBeNull()
  expect(targetBox).not.toBeNull()
  await page.mouse.move(sourceBox!.x + sourceBox!.width / 2, sourceBox!.y + sourceBox!.height / 2)
  await page.mouse.down()
  await page.mouse.move(sourceBox!.x + sourceBox!.width / 2 + 10, sourceBox!.y + sourceBox!.height / 2 + 4, { steps: 3 })
  await expect(page.locator('[data-task-hierarchy-overlay]')).toBeVisible()
  await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + targetBox!.height / 2, { steps: 12 })
  await page.mouse.move(targetBox!.x + targetBox!.width / 2 + 2, targetBox!.y + targetBox!.height / 2 + 1, { steps: 2 })
  await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + targetBox!.height / 2, { steps: 2 })
  await page.waitForTimeout(250)
  await expect(page.locator('[data-task-hierarchy-container="container:folder-client"] [data-task-hierarchy-placeholder]')).toBeVisible()
  await page.mouse.up()
}

async function customizeWorkspaceView(page: Page, choice: string) {
  await page.getByRole('button', { name: 'Personalizar vista', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Personalizar vista' })
  await dialog.getByRole('button', { name: choice, exact: true }).click()
  await dialog.getByRole('button', { name: 'Aplicar', exact: true }).click()
}

async function selectAdvancedWorkspaceView(page: Page, name: 'Gantt' | 'Resumen') {
  await page.getByRole('button', { name: 'Más vistas', exact: true }).click()
  await page.getByRole('menuitemradio', { name, exact: true }).click()
}

async function dragSortable(page: Page, source: Locator, target: Locator) {
  const sourceBox = await source.boundingBox()
  const targetBox = await target.boundingBox()
  expect(sourceBox).not.toBeNull()
  expect(targetBox).not.toBeNull()
  await page.mouse.move(sourceBox!.x + sourceBox!.width / 2, sourceBox!.y + sourceBox!.height / 2)
  await page.mouse.down()
  await page.mouse.move(sourceBox!.x + 12, sourceBox!.y + 6, { steps: 3 })
  await expect(page.locator('[data-task-hierarchy-overlay]')).toBeVisible()
  await page.mouse.move(targetBox!.x + targetBox!.width / 2, targetBox!.y + 3, { steps: 12 })
  await page.waitForTimeout(180)
  await page.mouse.up()
}

async function dragTaskToNavigation(page: Page, source: Locator, target: Locator) {
  const handle = source.locator('button[aria-label^="Arrastrar "]').first()
  const sourceBox = await handle.boundingBox()
  expect(sourceBox).not.toBeNull()
  const start = { x: sourceBox!.x + sourceBox!.width / 2, y: sourceBox!.y + sourceBox!.height / 2 }
  await page.mouse.move(start.x, start.y)
  await page.mouse.down()
  await page.mouse.move(start.x + 10, start.y + 7, { steps: 4 })
  await page.waitForTimeout(60)
  const targetBox = await target.boundingBox()
  expect(targetBox).not.toBeNull()
  const end = { x: targetBox!.x + targetBox!.width / 2, y: targetBox!.y + targetBox!.height / 2 }
  await page.mouse.move(end.x, end.y, { steps: 18 })
  await page.mouse.move(end.x + 2, end.y + 1, { steps: 2 })
  await page.mouse.move(end.x, end.y, { steps: 2 })
  await page.waitForTimeout(240)
}

async function pasteImageFiles(target: Locator, filenames: string[]) {
  return target.evaluate((element, names) => {
    const clipboard = new DataTransfer()
    for (const name of names) {
      clipboard.items.add(new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], name, { type: 'image/png' }))
    }
    const event = new Event('paste', { bubbles: true, cancelable: true }) as ClipboardEvent
    Object.defineProperty(event, 'clipboardData', { value: clipboard })
    element.dispatchEvent(event)
    return event.defaultPrevented
  }, filenames)
}

async function dispatchTextPaste(target: Locator, value: string) {
  return target.evaluate((element, text) => {
    const clipboard = new DataTransfer()
    clipboard.setData('text/plain', text)
    const event = new Event('paste', { bubbles: true, cancelable: true }) as ClipboardEvent
    Object.defineProperty(event, 'clipboardData', { value: clipboard })
    element.dispatchEvent(event)
    return event.defaultPrevented
  }, value)
}

test.describe('Clarin Work workspace refinement', () => {
  test.describe.configure({ timeout: 60_000 })

  test('integrity keeps full summary totals and sends task filters to agenda without filtering events', async ({ page }) => {
    const mock = await installWorkspaceMock(page, { calendarItems: true, summaryTotal: 150 })
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.locator('[data-task-list-row="task-refinement"]')).toBeVisible({ timeout: 30_000 })
    await selectAdvancedWorkspaceView(page, 'Resumen')
    const total = page.getByText('Total', { exact: true }).locator('..')
    await expect(page.getByRole('heading', { name: 'Distribución por estado' })).toBeVisible()
    await expect(total).toContainText('150')
    await expect(page.getByRole('heading', { name: 'Carga del equipo' }).locator('..')).toContainText('150 · 20 vencidas')
    expect(mock.taskQueries.length).toBeGreaterThan(0)
    expect(mock.summaryQueries.length).toBeGreaterThan(0)

    await page.getByRole('button', { name: 'Calendario', exact: true }).click()
    await expect(page.locator('[data-task-calendar]').getByTitle('Revisión del calendario')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Filtros de tareas', exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Filtros de tareas', exact: true }).click()
    const filter = page.getByRole('dialog', { name: 'Filtrar tareas' })
    const requests = mock.agendaQueries.length
    await filter.getByRole('checkbox', { name: 'Alta', exact: true }).click()
    expect(mock.agendaQueries.length).toBe(requests)
    await filter.getByRole('button', { name: /^Aplicar filtros/ }).click()
    await expect.poll(() => mock.agendaQueries.at(-1)?.get('priorities')).toBe('high')
    await page.getByRole('button', { name: 'Buscar tareas', exact: true }).click()
    await page.locator('#task-search').fill('inexistente')
    await expect.poll(() => mock.agendaQueries.at(-1)?.get('search')).toBe('inexistente')
    await expect(page.locator('[data-task-calendar]').getByTitle('Revisión del calendario')).toBeVisible()
    await expect(page.locator('[data-task-calendar]').getByTitle('Preparar propuesta profesional')).toHaveCount(0)
    expect(mock.agendaQueries.at(-1)?.get('sources')).toBe('tasks,events')
    expect(mock.agendaQueries.at(-1)?.get('from')).toBeTruthy()
    expect(mock.agendaQueries.at(-1)?.get('to')).toBeTruthy()
    // The task filter stays visible and independently reaches Summary too.
    await selectAdvancedWorkspaceView(page, 'Resumen')
    await expect.poll(() => mock.summaryQueries.at(-1)?.get('priorities')).toBe('high')
    await expect.poll(() => mock.summaryQueries.at(-1)?.get('search')).toBe('inexistente')
    await expect(page.getByRole('heading', { name: 'Carga del equipo' }).locator('..')).toContainText('150 · 20 vencidas')
  })

  test('integrity rejects a task page that completes after access revocation', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    const row = page.locator('[data-task-list-row="task-refinement"]')
    await expect(row).toBeVisible({ timeout: 30_000 })
    const gate = mock.holdNextTaskRead()
    await page.keyboard.press('/')
    await page.locator('#task-search').fill('Preparar')
    await gate.started
    expect(mock.emitTaskEvent({ action: 'access_revoked', target_type: 'task', target_id: 'task-refinement', operation_id: 'qa-revocation-pending' })).toBe(true)
    await expect(row).toHaveCount(0)
    gate.release()
    await page.waitForTimeout(600)
    await expect(row).toHaveCount(0)
    await expect(page.getByText('Preparar propuesta profesional', { exact: true })).toHaveCount(0)
  })

  test('visual reference capture', async ({ page }, testInfo) => {
    test.skip(process.env.CLARIN_VISUAL_REFERENCE !== '1', 'Explicit before/after visual comparison only')
    await installWorkspaceMock(page)
    for (const width of [375, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(`${baseURL}/dashboard/tasks`)
      await expect(page.locator('[data-task-workspace-canvas]')).toBeVisible({ timeout: 30_000 })
      await expect(page.locator('[data-task-list-row="task-refinement"]')).toBeVisible()
      await page.screenshot({ path: testInfo.outputPath(`tasks-reference-${width}.png`), fullPage: true })
    }
  })

  test('integrity keeps the calm toolbar and staged customization inside 375 768 1024 and 1440 viewports', async ({ page }, testInfo) => {
    await installWorkspaceMock(page)
    for (const width of [375, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(`${baseURL}/dashboard/tasks`)
      await expect(page.locator('[data-task-workspace-canvas]')).toBeVisible({ timeout: 30_000 })
      await expect(page.getByRole('button', { name: 'Nueva tarea', exact: true })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Más vistas', exact: true })).toBeVisible()
      await expect(page.getByRole('button', { name: 'Gantt', exact: true })).toHaveCount(0)
      await expect(page.getByRole('button', { name: 'Resumen', exact: true })).toHaveCount(0)
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(overflow, `global overflow at ${width}`).toBeLessThanOrEqual(1)
      await page.screenshot({ path: testInfo.outputPath(`tasks-toolbar-${width}.png`), fullPage: true })
      await page.getByRole('button', { name: 'Personalizar vista', exact: true }).click()
      const dialog = page.getByRole('dialog', { name: 'Personalizar vista' })
      const box = await dialog.boundingBox()
      expect(box).not.toBeNull()
      expect(box!.x).toBeGreaterThanOrEqual(0)
      expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1)
      expect(box!.y + box!.height).toBeLessThanOrEqual(901)
      await dialog.getByRole('button', { name: 'Prioridad', exact: true }).click()
      await expect(page.locator('[data-task-list-group="medium"]')).toHaveCount(0)
      await dialog.getByRole('button', { name: 'Cancelar', exact: true }).click()
      await expect(page.getByRole('button', { name: 'Personalizar vista', exact: true })).toContainText('Estado')
    }
  })

  test('integrity keeps task controls usable with docked Eros reduced motion and an emulated 125 percent viewport scale', async ({ page, browser }, testInfo) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const workspace = page.locator('[data-task-workspace-canvas]')
    await expect(workspace).toBeVisible({ timeout: 30_000 })
    const initial = await workspace.boundingBox()
    await page.getByRole('button', { name: 'Abrir Eros', exact: true }).filter({ visible: true }).first().click()
    const eros = page.getByLabel('Asistente Eros')
    await expect(eros).toBeVisible()
    const dock = eros.getByTitle('Acoplar a la derecha')
    if (await dock.isVisible()) await dock.click()
    await expect(eros.getByRole('separator', { name: 'Ajustar ancho del panel Eros' })).toBeVisible()
    await expect.poll(async () => (await workspace.boundingBox())?.width || 0).toBeLessThan(initial!.width)
    await expect(page.getByRole('button', { name: 'Nueva tarea', exact: true })).toBeVisible()
    await page.screenshot({ path: testInfo.outputPath('tasks-eros-reduced-motion.png'), fullPage: true })
    await eros.getByTitle('Cerrar', { exact: true }).click()
    // Emulate the CSS viewport and pixel ratio of a 1440x1000 surface scaled
    // to 125%. This checks layout under scaling, not the browser's Ctrl+ UI.
    const scaledContext = await browser.newContext({ viewport: { width: 1152, height: 800 }, deviceScaleFactor: 1.25, reducedMotion: 'reduce' })
    try {
      const scaledPage = await scaledContext.newPage()
      await installWorkspaceMock(scaledPage)
      await scaledPage.goto(`${baseURL}/dashboard/tasks`)
      await expect(scaledPage.locator('[data-task-workspace-canvas]')).toBeVisible({ timeout: 30_000 })
      for (const name of ['Nueva tarea', 'Personalizar vista', 'Vistas guardadas']) {
        const button = scaledPage.getByRole('button', { name, exact: true })
        await expect(button).toBeVisible()
        const box = await button.boundingBox()
        expect(box).not.toBeNull()
        expect(box!.x).toBeGreaterThanOrEqual(0)
        expect(box!.x + box!.width).toBeLessThanOrEqual(1153)
      }
      await scaledPage.getByRole('button', { name: 'Personalizar vista', exact: true }).click()
      const dialog = scaledPage.getByRole('dialog', { name: 'Personalizar vista' })
      await expect(dialog).toBeVisible()
      await dialog.getByRole('button', { name: 'Cancelar', exact: true }).click()
      await expect.poll(() => scaledPage.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
      await scaledPage.screenshot({ path: testInfo.outputPath('tasks-emulated-scale-125.png'), fullPage: true })
    } finally {
      await scaledContext.close()
    }
  })

  test('opens the global overdue inbox with the dashboard predicate and then the real task', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1024, height: 768 })
    const overdueRequest = page.waitForRequest(request => {
      const url = new URL(request.url())
      return url.pathname === '/api/tasks' && url.searchParams.get('due') === 'overdue'
    })

    await page.goto(`${baseURL}/dashboard/tasks?attention=overdue`)

    const requestURL = new URL((await overdueRequest).url())
    expect(requestURL.searchParams.get('environment_id')).toBeNull()
    expect(requestURL.searchParams.get('assigned_to')).toBe('user-owner')
    expect(requestURL.searchParams.get('include_closed')).toBe('false')
    expect(requestURL.searchParams.get('include_subtasks')).toBe('false')
    await expect(page.getByRole('heading', { name: 'Mis tareas vencidas' })).toBeVisible()
    await expect(page.getByText('Tareas que requieren atención', { exact: true })).toBeVisible()
    await expect(page.getByText('General', { exact: true }).last()).toBeVisible()

    await page.getByRole('button', { name: /Preparar propuesta profesional/ }).click()
    await expect(page).toHaveURL(/attention=overdue&task=task-refinement/)
    await expect(page.locator('[data-task-detail-window]').getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
  })

  test('moves a list into a folder once and keeps the default list locked', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 720 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.getByText('Trabajo principal', { exact: true }).first()).toBeVisible()
    await expect(page.getByTitle('La Bandeja general permanece fija en la raíz')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Mover Bandeja general' })).toHaveCount(0)

    await drag(page, page.getByRole('button', { name: 'Mover Trabajo principal' }), page.getByRole('button', { name: 'Cliente Alfa 0 tareas abiertas' }))
    await expect.poll(() => mock.structureWrites.length).toBe(1)
    expect(mock.structureWrites[0]).toMatchObject({ folder_id: 'folder-client', before_list_id: null, workflow_inherited: true })
    await expect(page.locator('[data-task-hierarchy-container="container:folder-client"] [data-task-hierarchy-list="list-work"]')).toBeVisible()
  })

  test('creates directly from a calendar day and preserves a concrete list destination', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    await expect(page.locator('[data-task-calendar]')).toBeVisible()
    await firstCalendarDay(page).click()
    const composer = page.getByRole('dialog', { name: 'Crear en este horario' })
    await expect(composer).toBeVisible()
    await composer.getByRole('button', { name: 'Tarea', exact: true }).click()
    const pickerTriggers = composer.locator('button[aria-haspopup="listbox"]')
    await pickerTriggers.nth(0).click()
    const listPortal = page.getByRole('listbox', { name: 'Seleccionar lista' })
    await expect(listPortal).toBeVisible()
    expect(await listPortal.evaluate(element => Number(getComputedStyle(element).zIndex))).toBeGreaterThan(145)
    await listPortal.getByPlaceholder('Buscar listas…').fill('carpeta')
    await listPortal.getByRole('option', { name: /Lista de carpeta/ }).click()
    await pickerTriggers.nth(1).click()
    const ownerPortal = page.locator('[data-task-user-combobox-portal]')
    await expect(ownerPortal).toBeVisible()
    expect(await ownerPortal.evaluate(element => Number(getComputedStyle(element).zIndex))).toBeGreaterThan(145)
    await page.getByRole('option', { name: /Ana Analista/ }).click()
    await page.getByPlaceholder('¿Qué hay que lograr?').fill('Tarea creada desde calendario')
    await composer.getByRole('button', { name: 'Crear', exact: true }).click()
    await expect.poll(() => mock.createWrites.length).toBe(1)
    expect(mock.createWrites[0].list_id).toBeTruthy()
    expect(mock.createWrites[0].is_all_day).toBe(true)
    expect(mock.createWrites[0].operation_id).toBeTruthy()
    expect(mock.createWrites[0]).toMatchObject({ list_id: 'list-folder', assigned_to: 'user-analyst' })
  })

  test('creates a Work event by default and preserves its draft across Evento/Tarea', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    await firstCalendarDay(page).click()
    const composer = page.getByRole('dialog', { name: 'Crear en este horario' })
    const eventTitle = composer.getByPlaceholder('Nombre del evento')
    await eventTitle.fill('Revisión de campaña')
    await composer.getByRole('button', { name: 'Tarea', exact: true }).click()
    await expect(composer.getByPlaceholder('¿Qué hay que lograr?')).toHaveValue('Revisión de campaña')
    await composer.getByRole('button', { name: 'Evento', exact: true }).click()
    await expect(eventTitle).toHaveValue('Revisión de campaña')
    await composer.getByRole('button', { name: 'Crear', exact: true }).click()
    await expect.poll(() => mock.eventWrites.length).toBe(1)
    expect(mock.eventWrites[0]).toMatchObject({
      title: 'Revisión de campaña', availability: 'busy', is_all_day: true,
      recurrence_rule: '', attendees: [], color: null,
    })
    expect(mock.eventWrites[0].list_id).toBeTruthy()
    expect(mock.eventWrites[0].operation_id).toBeTruthy()
  })

  test('closes the calendar composer with Escape after changing type, while a picker consumes the first Escape', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    const origin = firstCalendarDay(page)
    await origin.press('Enter')
    const composer = page.getByRole('dialog', { name: 'Crear en este horario' })
    await composer.getByRole('button', { name: 'Tarea', exact: true }).click()
    await composer.getByRole('button', { name: 'Evento', exact: true }).click()
    await composer.locator('button[aria-haspopup="listbox"]').first().click()
    await expect(page.getByRole('listbox', { name: 'Seleccionar lista' })).toBeVisible()

    await page.keyboard.press('Escape')
    await expect(page.getByRole('listbox', { name: 'Seleccionar lista' })).toHaveCount(0)
    await expect(composer).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(composer).toHaveCount(0)
    await expect(origin).toBeFocused()
  })

  test('opens the complete Calendar task form with its draft and schedule intact', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    await page.getByRole('button', { name: 'Crear el 27 de julio de 2026', exact: true }).click()
    const composer = page.getByRole('dialog', { name: 'Crear en este horario' })
    await composer.getByRole('button', { name: 'Tarea', exact: true }).click()
    await composer.getByPlaceholder('¿Qué hay que lograr?').fill('Borrador completo desde Calendario')
    await composer.getByRole('button', { name: 'Abrir formulario completo' }).click()

    const editor = page.getByRole('dialog', { name: 'Crear una tarea' })
    await expect(editor).toBeVisible()
    await expect(editor.getByPlaceholder('¿Qué hay que lograr?')).toHaveValue('Borrador completo desde Calendario')
    const dateRange = editor.locator('[data-task-date-range-field]')
    await expect(dateRange.getByRole('textbox', { name: 'Inicio opcional', exact: true })).toHaveValue('27/07/2026')
    await expect(dateRange.getByRole('textbox', { name: 'Fecha de entrega', exact: true })).toHaveValue('27/07/2026')
    await expect(dateRange.getByRole('button', { name: 'Añadir hora' })).toBeVisible()
  })

  test('keeps Calendario usable at the six supported responsive widths', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    const calendar = page.locator('[data-task-calendar]')
    for (const width of [320, 375, 768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: width < 768 ? 740 : 820 })
      await expect(calendar).toBeVisible()
      let modeTrigger = calendar.getByRole('button', { name: 'Mes', exact: true })
      await expect(modeTrigger).toHaveAttribute('aria-haspopup', 'listbox')
      await modeTrigger.click()
      const modeList = page.getByRole('listbox', { name: 'Vista del calendario' })
      await expect(modeList.getByRole('option', { name: 'Mes' })).toHaveAttribute('aria-selected', 'true')
      await expect(modeList.getByRole('option', { name: 'Semana' })).toBeVisible()
      await expect(modeList.getByRole('option', { name: 'Día' })).toBeVisible()
      await modeList.getByRole('option', { name: 'Semana' }).click()
      const measuredCalendarWidth = await calendar.evaluate(element => element.clientWidth)
      await expect(calendar.locator('[data-task-calendar-mobile-week]')).toHaveCount(measuredCalendarWidth < 700 ? 1 : 0)
      const globalOverflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
      expect(globalOverflow, `desbordamiento global a ${width}px`).toBeLessThanOrEqual(1)
      modeTrigger = calendar.getByRole('button', { name: 'Semana', exact: true })
      await modeTrigger.click()
      await page.getByRole('option', { name: 'Mes' }).click()
    }
  })

  test('opens an anchored calendar summary before task or event editors and keeps it inside the viewport', async ({ page }, testInfo) => {
    await installWorkspaceMock(page, { calendarItems: true })
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.setViewportSize({ width: 375, height: 740 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    const calendar = page.locator('[data-task-calendar]')
    const modeTrigger = calendar.getByRole('button', { name: 'Mes', exact: true })
    await modeTrigger.focus()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('listbox', { name: 'Vista del calendario' })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(modeTrigger).toBeFocused()

    const day = calendar.getByRole('button', { name: /^Ver 2 elementos del 22/ })
    await expect(day).toBeVisible()
    const agenda = page.getByRole('dialog', { name: /Agenda del 22/ })
    const taskBlock = agenda.getByTitle('Preparar propuesta profesional')
    const monthScreenshot = testInfo.outputPath('calendario-mes-375.png')
    await page.screenshot({ path: monthScreenshot, fullPage: false, animations: 'disabled' })
    await testInfo.attach('QA visual: calendario mes 375 px', { path: monthScreenshot, contentType: 'image/png' })
    await day.click()
    await taskBlock.click()
    let summary = page.getByRole('dialog', { name: 'Resumen de tarea: Preparar propuesta profesional' })
    await expect(summary).toBeVisible()
    await expect(page.locator('[data-task-detail-window]')).toHaveCount(0)
    await expect(page.getByRole('dialog', { name: 'Editar tarea' })).toHaveCount(0)
    await expect(summary).toContainText('Trabajo principal')
    await expect(summary).toContainText('Prioridad Media')
    const taskSummaryBox = await summary.boundingBox()
    expect(taskSummaryBox).not.toBeNull()
    expect(taskSummaryBox!.x).toBeGreaterThanOrEqual(0)
    expect(taskSummaryBox!.x + taskSummaryBox!.width).toBeLessThanOrEqual(375)

    await summary.getByRole('button', { name: 'Abrir tarea' }).click()
    await expect(page.locator('[data-task-detail-window]')).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(page.locator('[data-task-detail-window]')).toHaveCount(0)

    await day.click()
    await taskBlock.click()
    summary = page.getByRole('dialog', { name: 'Resumen de tarea: Preparar propuesta profesional' })
    await summary.getByRole('button', { name: 'Editar', exact: true }).click()
    await expect(page.getByRole('dialog', { name: 'Editar tarea' })).toBeVisible()
    await page.getByRole('dialog', { name: 'Editar tarea' }).getByRole('button', { name: 'Cancelar', exact: true }).click()

    await day.click()
    const eventBlock = agenda.getByTitle('Revisión del calendario')
    await eventBlock.click()
    const eventSummary = page.getByRole('dialog', { name: 'Resumen de evento: Revisión del calendario' })
    await expect(eventSummary).toContainText('Sala Norte')
    await expect(eventSummary.getByRole('button', { name: 'Editar evento' })).toBeVisible()
    await expect(page.getByRole('dialog', { name: /Editar evento/ })).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(eventSummary).toHaveCount(0)
    await expect(day).toBeFocused()

    const firstMonthCell = calendar.locator('[data-calendar-month-day]').first()
    await expect(firstMonthCell).toHaveCSS('border-right-color', 'rgb(226, 232, 240)')
  })

  test('moves and resizes calendar blocks with one write per gesture and canonical Undo', async ({ page }, testInfo) => {
    const mock = await installWorkspaceMock(page, { calendarItems: true })
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.setViewportSize({ width: 1280, height: 820 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario' }).click()
    const calendar = page.locator('[data-task-calendar]')
    const monthScreenshot = testInfo.outputPath('calendario-mes-rangos.png')
    await page.screenshot({ path: monthScreenshot, fullPage: false, animations: 'disabled' })
    await testInfo.attach('QA visual: rangos en calendario mensual', { path: monthScreenshot, contentType: 'image/png' })
    await calendar.getByRole('button', { name: 'Mes', exact: true }).click()
    await page.getByRole('option', { name: 'Semana' }).click()

    const taskBlock = calendar.locator('[data-calendar-agenda-block="task:task-refinement"]')
    await taskBlock.scrollIntoViewIfNeeded()
    const [taskBox, timeColumnBox] = await Promise.all([
      taskBlock.boundingBox(),
      calendar.locator('[data-calendar-time-column]').first().boundingBox(),
    ])
    expect(taskBox).not.toBeNull()
    expect(timeColumnBox).not.toBeNull()
    await page.mouse.move(taskBox!.x + taskBox!.width / 2, taskBox!.y + taskBox!.height / 2)
    await page.mouse.down()
    await page.mouse.move(taskBox!.x + taskBox!.width / 2 + timeColumnBox!.width, taskBox!.y + taskBox!.height / 2 + 30, { steps: 8 })
    await expect(page.locator('[data-calendar-drag-preview]')).toBeVisible()
    const previewScreenshot = testInfo.outputPath('calendario-arrastre-semana.png')
    await page.screenshot({ path: previewScreenshot, fullPage: false, animations: 'disabled' })
    await testInfo.attach('QA visual: calendario durante arrastre', { path: previewScreenshot, contentType: 'image/png' })
    await page.mouse.up()

    await expect.poll(() => mock.taskWrites.filter(write => Object.prototype.hasOwnProperty.call(write, 'start_at')).length).toBe(1)
    const moveWrite = mock.taskWrites.find(write => Object.prototype.hasOwnProperty.call(write, 'start_at'))!
    expect(moveWrite).toMatchObject({
      start_at: '2026-08-23T13:30:00.000Z',
      due_at: '2026-08-23T14:30:00.000Z',
      due_end_at: '',
      is_all_day: false,
      version: 1,
    })
    await page.getByRole('button', { name: 'Deshacer' }).click()
    await expect.poll(() => mock.taskWrites.filter(write => Object.prototype.hasOwnProperty.call(write, 'start_at')).length).toBe(2)
    expect(mock.taskWrites.filter(write => Object.prototype.hasOwnProperty.call(write, 'start_at'))[1]).toMatchObject({
      start_at: '2026-08-22T13:00:00.000Z',
      due_at: '2026-08-22T14:00:00.000Z',
      version: 2,
    })

    const eventBlock = calendar.locator('[data-calendar-agenda-block^="event:event-calendar"]')
    await eventBlock.scrollIntoViewIfNeeded()
    const resizeHandle = eventBlock.locator('[data-calendar-resize-end]')
    const resizeBox = await resizeHandle.boundingBox()
    expect(resizeBox).not.toBeNull()
    await page.mouse.move(resizeBox!.x + resizeBox!.width / 2, resizeBox!.y + resizeBox!.height / 2)
    await page.mouse.down()
    await page.mouse.move(resizeBox!.x + resizeBox!.width / 2, resizeBox!.y + resizeBox!.height / 2 + 30, { steps: 6 })
    await page.mouse.up()

    await expect.poll(() => mock.eventWrites.filter(write => Object.prototype.hasOwnProperty.call(write, 'end_at')).length).toBe(1)
    expect(mock.eventWrites.find(write => Object.prototype.hasOwnProperty.call(write, 'end_at'))).toMatchObject({
      start_at: '2026-08-22T15:00:00.000Z',
      end_at: '2026-08-22T16:30:00.000Z',
      scope: 'series',
      version: 1,
    })
  })

  test('supports keyboard pickup and exact Escape cancellation for a list', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 504 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const handle = page.getByRole('button', { name: 'Mover Trabajo principal' })
    await handle.focus()
    await page.keyboard.press('Space')
    await expect(page.locator('[data-task-hierarchy-overlay]')).toBeVisible()
    await page.keyboard.press('ArrowUp')
    await page.keyboard.press('Escape')
    await expect(page.locator('[data-task-hierarchy-overlay]')).toHaveCount(0)
    expect(mock.structureWrites).toHaveLength(0)
    await expect(page.locator('[data-task-hierarchy-container="root"] [data-task-hierarchy-list="list-work"]')).toBeVisible()
  })

  test('keeps the root hierarchy understandable and reorders folders with one write', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const defaultRow = page.locator('[data-task-default-list]')
    const independent = page.getByText('Listas independientes', { exact: true })
    const folders = page.getByText('Carpetas', { exact: true })
    await expect(defaultRow).toContainText('Bandeja general')
    await expect(independent).toHaveAttribute('title', 'Listas que no pertenecen a una carpeta')
    const positions = await Promise.all([defaultRow, independent, folders].map(async locator => (await locator.boundingBox())!.y))
    expect(positions[0]).toBeLessThan(positions[1])
    expect(positions[1]).toBeLessThan(positions[2])

    await dragSortable(page, page.getByRole('button', { name: 'Mover carpeta Cliente Beta' }), page.getByRole('button', { name: 'Mover carpeta Cliente Alfa' }))
    await expect.poll(() => mock.folderStructureWrites.length).toBe(1)
    expect(mock.folderStructureWrites[0]).toMatchObject({ folderId: 'folder-beta', body: { before_folder_id: 'folder-client' } })
  })

  test('personalizes a list from the controlled icon and color catalog', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const row = page.locator('[data-task-hierarchy-list="list-work"]')
    await row.hover()
    await page.getByRole('button', { name: 'Opciones de la lista Trabajo principal' }).click()
    const dialog = page.getByRole('dialog', { name: 'Personalizar lista' })
    await dialog.getByRole('textbox', { name: 'Nombre' }).fill('Seguimiento comercial')
    await dialog.getByRole('button', { name: 'Color de lista: #3B82F6' }).click()
    const colorPicker = page.getByRole('dialog', { name: 'Color de lista' })
    await colorPicker.getByRole('button', { name: 'Color #f97316' }).click()
    await colorPicker.getByRole('button', { name: 'Usar este color' }).click()
    await dialog.getByRole('button', { name: 'Icono de lista: Lista' }).click()
    await page.getByRole('dialog', { name: 'Icono de lista' }).getByRole('button', { name: 'Objetivo' }).click()
    await dialog.getByRole('button', { name: 'Guardar cambios' }).click()
    await expect.poll(() => mock.appearanceWrites.length).toBe(1)
    expect(mock.appearanceWrites[0].body).toMatchObject({ name: 'Seguimiento comercial', color: '#F97316', icon: 'target' })
    await expect(page.getByText('Seguimiento comercial', { exact: true })).toBeVisible()
  })

  test('keeps folder icons fixed while list icons remain configurable', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const folderRow = page.getByRole('button', { name: 'Cliente Alfa 0 tareas abiertas', exact: true })
    await folderRow.hover()
    await page.getByRole('button', { name: 'Personalizar Cliente Alfa' }).click()
    const dialog = page.getByRole('dialog', { name: 'Personalizar carpeta' })

    await expect(dialog.getByLabel('Icono fijo de carpeta')).toBeVisible()
    await expect(dialog.getByRole('button', { name: /Icono de carpeta/i })).toHaveCount(0)
    await dialog.getByRole('textbox', { name: 'Nombre' }).fill('Cliente Alfa actualizado')
    await dialog.getByRole('button', { name: 'Guardar cambios' }).click()

    await expect.poll(() => mock.appearanceWrites.length).toBe(1)
    expect(mock.appearanceWrites[0].body).not.toHaveProperty('icon')
    await expect(page.getByRole('button', { name: 'Personalizar Cliente Alfa actualizado' })).toBeAttached()
  })

  test('expands search without changing the header height and preserves its query on Escape', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 504 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const header = page.locator('main header').first()
    await expect(page.getByRole('button', { name: 'Filtros' })).toBeVisible()
    await page.evaluate(async () => { await document.fonts.ready })
    const before = await header.boundingBox()
    await expect(page.getByRole('button', { name: 'Tablero' })).toBeVisible()
    await page.keyboard.press('/')
    const search = page.locator('#task-search')
    await expect(search).toBeFocused()
    await search.fill('propuesta')
    await page.keyboard.press('Escape')
    await expect(search).toHaveValue('propuesta')
    const after = await header.boundingBox()
    expect(Math.abs((after?.height || 0) - (before?.height || 0))).toBeLessThanOrEqual(1)
    await page.getByRole('button', { name: 'Limpiar búsqueda' }).click()
    await expect(search).toHaveValue('')
  })

  test('waits 500 ms, cancels intermediate searches and performs one final query', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 620 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.getByText('Preparar propuesta profesional', { exact: true })).toBeVisible()
    mock.taskQueries.length = 0
    await page.keyboard.press('/')
    const search = page.locator('#task-search')
    await search.fill('f')
    await search.fill('fi')
    await search.fill('finaz')
    const finalInputCompletedAt = Date.now()
    await expect(page.locator('[data-task-search-pending]')).toBeVisible()
    // Keep this assertion comfortably below the exact 500 ms boundary. The
    // pending-state expectation above is asynchronous and must not consume
    // part of the debounce window that this check is intended to observe.
    await page.waitForTimeout(300)
    expect(mock.taskQueries.filter(query => query.search).length).toBe(0)
    await expect.poll(() => mock.taskQueries.filter(query => query.search === 'finaz').length).toBe(1)
    const finalQueries = mock.taskQueries.filter(query => query.search)
    expect(finalQueries.filter(query => query.search !== 'finaz')).toHaveLength(0)
    expect(finalQueries[0].at - finalInputCompletedAt).toBeGreaterThanOrEqual(400)
  })

  test('keeps an inline-created task visible by clearing active query state and deduplicating its WebSocket echo', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 700 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Tablero' }).click()
    await page.keyboard.press('/')
    await page.locator('#task-search').fill('finaz')
    await expect.poll(() => mock.taskQueries.filter(query => query.search === 'finaz').length).toBe(1)
    await expect(page.locator('[data-task-id]')).toHaveCount(0)

    const todo = page.locator('section[data-task-column-id="status-todo"]')
    await todo.getByRole('button', { name: 'Agregar tarea' }).click()
    await todo.getByPlaceholder('Nombre de la tarea…').fill('Nueva tarea que debe permanecer')
    await todo.getByRole('button', { name: 'Crear', exact: true }).click()

    await expect.poll(() => mock.createWrites.length).toBe(1)
    expect(mock.createWrites[0].operation_id).toMatch(/^[0-9a-f-]{36}$/)
    await expect(page.getByRole('status').filter({ hasText: 'Limpiamos la búsqueda y los filtros para mostrar la tarea creada.' })).toBeVisible()
    await expect(page.locator('#task-search')).toHaveValue('')
    await expect(page.getByText('Nueva tarea que debe permanecer', { exact: true })).toHaveCount(1)
    await page.waitForTimeout(250)
    await expect(page.locator('[data-task-id^="task-created-"]')).toHaveCount(1)

    await page.reload()
    await page.getByRole('button', { name: 'Tablero' }).click()
    await expect(page.getByText('Nueva tarea que debe permanecer', { exact: true })).toHaveCount(1)
  })

  test('opens the complete Board form with the inline draft intact', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Tablero' }).click()
    const todo = page.locator('section[data-task-column-id="status-todo"]')
    await todo.getByRole('button', { name: 'Agregar tarea' }).click()
    await todo.getByPlaceholder('Nombre de la tarea…').fill('Borrador completo desde Tablero')
    await todo.getByRole('button', { name: 'Abrir formulario completo' }).click()

    const editor = page.getByRole('dialog', { name: 'Crear una tarea' })
    await expect(editor).toBeVisible()
    await expect(editor.getByPlaceholder('¿Qué hay que lograr?')).toHaveValue('Borrador completo desde Tablero')
    await expect(page.getByText('Más opciones', { exact: true })).toHaveCount(0)
  })

  test('supports multiple persisted folder accordions and independent keyboard toggles', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 620 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const alpha = page.getByRole('button', { name: 'Contraer Cliente Alfa' })
    const beta = page.getByRole('button', { name: 'Contraer Cliente Beta' })
    await expect(alpha).toBeVisible()
    await expect(beta).toBeVisible()
    await alpha.focus()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('button', { name: 'Expandir Cliente Alfa' })).toHaveAttribute('aria-expanded', 'false')
    await expect(page.locator('[data-task-hierarchy-list="list-folder"]')).not.toBeVisible()
    await expect(beta).toHaveAttribute('aria-expanded', 'true')
    await page.reload()
    await expect(page.getByRole('button', { name: 'Expandir Cliente Alfa' })).toHaveAttribute('aria-expanded', 'false')
    await page.getByRole('button', { name: 'Expandir Cliente Alfa' }).click()
    await expect(page.locator('[data-task-hierarchy-list="list-folder"]')).toBeVisible()
  })

  test('lets the active folder stay collapsed when its main row is clicked', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 620 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const row = page.getByRole('button', { name: 'Cliente Alfa 0 tareas abiertas', exact: true })
    await row.click()
    await expect(page.getByRole('button', { name: 'Expandir Cliente Alfa' })).toHaveAttribute('aria-expanded', 'false')
    await expect(page.locator('[data-task-hierarchy-list="list-folder"]')).not.toBeVisible()
    await row.click()
    await expect(page.getByRole('button', { name: 'Contraer Cliente Alfa' })).toHaveAttribute('aria-expanded', 'true')
    await expect(page.locator('[data-task-hierarchy-list="list-folder"]')).toBeVisible()
  })

  test('keeps active folder and list selection without reloading the active hierarchy', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 620 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const childList = page.locator('[data-task-hierarchy-list="list-folder"]')
    await expect(childList).toBeVisible()
    await page.waitForTimeout(200)
    mock.structureReads.length = 0

    await page.locator('[data-task-hierarchy-list="list-work"]').click()
    await expect(page.getByRole('heading', { name: 'Trabajo principal' })).toBeVisible()
    await expect(childList).toBeVisible()
    await page.waitForTimeout(200)
    expect(mock.structureReads).toEqual([])

    await childList.click()
    await expect(page.getByRole('heading', { name: 'Lista de carpeta' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Contraer Cliente Alfa' })).toHaveAttribute('aria-expanded', 'true')
    await page.waitForTimeout(200)
    expect(mock.structureReads).toEqual([])

    await expect(page.getByRole('button', { name: 'Opciones de la lista Lista de carpeta' })).toHaveCount(1)
  })

  test('moves a task to a navigation list and opens the folder chooser above the board', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 720 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Tablero' }).click()
    const taskCard = page.locator('[data-task-id="task-refinement"]')
    const listTarget = page.locator('[data-task-drop-list="list-default"]').first()
    await dragTaskToNavigation(page, taskCard, listTarget)
    await expect(listTarget).toHaveAttribute('data-task-drop-highlight', 'true')
    await expect(page.getByText('Soltar en Bandeja general', { exact: true })).toBeVisible()
    await page.mouse.up()
    await expect.poll(() => mock.bulkMoves.length).toBe(1)
    expect(mock.bulkMoves[0]).toMatchObject({ destination_list_id: 'list-default' })
    await expect(page.getByText('1 tarea movida correctamente', { exact: true })).toBeVisible()
    await expect(taskCard).toContainText('Bandeja general')
    await expect(page.locator('[data-operational-drag-overlay]')).toBeHidden()

    const folderTarget = page.getByRole('button', { name: 'Cliente Alfa 0 tareas abiertas', exact: true })
    const folderDropTarget = page.locator('[data-task-drop-folder="folder-client"]')
    await dragTaskToNavigation(page, taskCard, folderTarget)
    await expect(folderDropTarget.locator('[data-task-drop-highlight]')).toHaveCount(1)
    await expect(page.getByText('Suelta para elegir una lista', { exact: true })).toBeVisible()
    await page.mouse.up()
    const chooser = page.getByRole('dialog', { name: 'Cliente Alfa' })
    await expect(chooser).toBeVisible()
    const chooserBox = await chooser.boundingBox()
    expect(chooserBox).not.toBeNull()
    await chooser.getByRole('button', { name: /Lista de carpeta/ }).click()
    await expect.poll(() => mock.bulkMoves.length).toBe(2)
    expect(mock.bulkMoves[1]).toMatchObject({ destination_list_id: 'list-folder' })
  })

  test('highlights a real navigation list while dragging from Lista and writes the destination once', async ({ page }, testInfo) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const taskRow = page.locator('[data-task-list-row="task-refinement"]')
    await expect(taskRow).toBeVisible()
    const listTarget = page.locator('[data-task-drop-list="list-default"]').first()
    await expect(listTarget).toBeVisible()

    await dragTaskToNavigation(page, taskRow, listTarget)
    await expect(listTarget).toHaveAttribute('data-task-drop-highlight', 'true')
    await expect(page.getByText('Soltar en Bandeja general', { exact: true })).toBeVisible()
    const acceptanceScreenshot = testInfo.outputPath('lista-destino-resaltado.png')
    await page.screenshot({ path: acceptanceScreenshot, fullPage: false })
    await testInfo.attach('Aceptación visual: destino lateral desde Lista', { path: acceptanceScreenshot, contentType: 'image/png' })
    await page.mouse.up()
    await expect.poll(() => mock.bulkMoves.length).toBe(1)
    expect(mock.bulkMoves[0]).toMatchObject({ destination_list_id: 'list-default' })
  })

  test('reconciles a list-to-list move immediately without leaving the source row or stale counts', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1420, height: 674 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    const sourceList = page.locator('[data-task-hierarchy-list="list-work"]')
    const destinationList = page.locator('[data-task-hierarchy-list="list-folder"]')
    await sourceList.click()
    await expect(page.getByRole('heading', { name: 'Trabajo principal' })).toBeVisible()
    const taskRow = page.locator('[data-task-list-row="task-refinement"]')
    await expect(taskRow).toBeVisible()

    await dragTaskToNavigation(page, taskRow, destinationList)
    await page.mouse.up()

    await expect.poll(() => mock.bulkMoves.length).toBe(1)
    expect(mock.bulkMoves[0]).toMatchObject({ destination_list_id: 'list-folder' })
    await expect(taskRow).toHaveCount(0)
    await expect(page.getByText('No hay tareas para esta vista.')).toBeVisible()
    await expect(sourceList).toContainText('0')
    await expect(destinationList).toContainText('1')

    await destinationList.click()
    await expect(page.getByRole('heading', { name: 'Lista de carpeta' })).toBeVisible()
    await expect(page.locator('[data-task-list-row="task-refinement"]')).toBeVisible()
  })

  test('highlights a navigation folder from Lista and requires an explicit child-list choice', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const taskRow = page.locator('[data-task-list-row="task-refinement"]')
    await expect(taskRow).toBeVisible()
    const folderTarget = page.locator('[data-task-drop-folder="folder-client"]')
    const folderRow = page.getByRole('button', { name: 'Cliente Alfa 0 tareas abiertas', exact: true })
    await dragTaskToNavigation(page, taskRow, folderRow)
    await expect(folderTarget.locator('[data-task-drop-highlight]')).toHaveCount(1)
    await expect(page.getByText('Suelta para elegir una lista', { exact: true })).toBeVisible()
    await page.mouse.up()
    await expect.poll(() => mock.bulkMoves.length).toBe(0)
    const chooser = page.getByRole('dialog', { name: 'Cliente Alfa' })
    await expect(chooser).toBeVisible()
    await chooser.getByRole('button', { name: /Lista de carpeta/ }).click()
    await expect.poll(() => mock.bulkMoves.length).toBe(1)
    expect(mock.bulkMoves[0]).toMatchObject({ destination_list_id: 'list-folder' })
  })

  test('confirms an explicit Edit grant when an assignee-group drop would expose a task', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    mock.addAnalystTask()
    mock.requireNextBulkParticipantGrant()
    await page.setViewportSize({ width: 1280, height: 820 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await customizeWorkspaceView(page, 'Responsable')
    const source = page.locator('[data-task-list-row="task-refinement"]')
    const analystGroup = page.locator('section[data-task-list-group="user-analyst"]')
    await expect(source).toBeVisible()
    await expect(analystGroup).toContainText('Ana Analista')

    const dragHandle = source.getByRole('button', { name: 'Arrastrar Preparar propuesta profesional' })
    await dragHandle.focus()
    await expect(dragHandle).toBeFocused()
    await page.keyboard.press('Space')
    await page.waitForTimeout(180)
    await page.keyboard.press('ArrowDown')
    await page.waitForTimeout(120)
    await page.keyboard.press('ArrowDown')
    await page.waitForTimeout(120)
    await page.keyboard.press('Space')
    const confirmation = page.getByRole('alertdialog', { name: 'Confirmar acceso para participantes' })
    await expect(confirmation).toBeVisible()
    await expect(confirmation).toContainText('Ana Analista')
    expect(mock.bulkUpdates).toHaveLength(1)
    expect(mock.bulkUpdates[0]).toMatchObject({ property: 'assigned_to', value: 'user-analyst', confirm_grants: false })

    await confirmation.getByRole('button', { name: 'Conceder Editar y guardar' }).click()
    await expect.poll(() => mock.bulkUpdates.length).toBe(2)
    expect(mock.bulkUpdates[1]).toMatchObject({ property: 'assigned_to', value: 'user-analyst', confirm_grants: true })
    await expect(confirmation).toHaveCount(0)
    await expect(analystGroup.locator('[data-task-list-row="task-refinement"]')).toBeVisible()
  })

  test('keeps the workspace full-bleed and contained across responsive widths', async ({ page }) => {
    await installWorkspaceMock(page)
    for (const width of [320, 375, 768, 1024, 1280, 1440]) {
      await page.emulateMedia({ reducedMotion: width <= 375 ? 'reduce' : 'no-preference' })
      await page.setViewportSize({ width, height: width <= 375 ? 720 : 620 })
      await page.goto(`${baseURL}/dashboard/tasks`)
      await expect(page.locator('[data-task-view-tabs]')).toBeVisible()
      await expect(page.getByRole('button', { name: 'Lista', exact: true })).toBeVisible()
      await expect(page.locator('[data-task-workspace-canvas]')).toBeVisible()
      const documentWidth = await page.evaluate(() => document.documentElement.scrollWidth)
      expect(documentWidth).toBeLessThanOrEqual(width)
    }
    await page.emulateMedia({ reducedMotion: 'no-preference' })
  })

  test('restores a preferred private Entorno outside page one and finds a remote collapsed-folder list after the 500 ms cursor search', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.addInitScript(() => {
      localStorage.setItem('clarin:tasks:account-work:user-owner:active-environment:v1', 'env-private')
      localStorage.setItem('clarin:tasks:expanded-folders', '[]')
    })
    await page.setViewportSize({ width: 1280, height: 820 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await expect(page.locator('[data-task-view-tabs]')).toBeVisible({ timeout: 15_000 })
    const environmentTrigger = page.getByTitle('Entorno: Privado remoto')
    await expect(environmentTrigger).toBeVisible({ timeout: 15_000 })
    await expect(environmentTrigger.getByLabel('Entorno privado')).toBeVisible()
    expect(mock.environmentDetailReads.length).toBeGreaterThan(0)
    expect(new Set(mock.environmentDetailReads)).toEqual(new Set(['env-private']))
    await expect(page.getByRole('button', { name: 'Expandir Carpeta reservada' })).toHaveAttribute('aria-expanded', 'false')
    await expect(page.locator('[data-task-hierarchy-list="list-private-remote"]')).toHaveCount(0)

    await environmentTrigger.click()
    const environmentDialog = page.getByRole('dialog', { name: 'Seleccionar Entorno' })
    await expect(environmentDialog).toBeVisible()
    const panelBox = await environmentDialog.boundingBox()
    expect(panelBox).not.toBeNull()
    expect(panelBox!.x).toBeGreaterThanOrEqual(12)
    expect(panelBox!.x + panelBox!.width).toBeLessThanOrEqual(1268)
    const privateRow = environmentDialog.locator('button').filter({ hasText: 'Privado remoto' })
    await expect(privateRow).toContainText('Privado')
    await expect(privateRow).toContainText('Administrar')
    const generalRow = environmentDialog.locator('button').filter({ hasText: 'General' }).first()
    await expect(generalRow).toContainText('Cuenta')
    await page.keyboard.press('Escape')
    await expect(environmentDialog).toHaveCount(0)
    await expect(environmentTrigger).toBeFocused()

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    const editor = page.getByRole('dialog', { name: 'Crear una tarea' })
    await editor.getByRole('button', { name: /Bandeja privada/ }).click()
    const listbox = page.getByRole('listbox', { name: 'Seleccionar lista' })
    const search = listbox.getByPlaceholder('Buscar listas…')
    const startedAt = Date.now()
    await search.fill('especial')
    await page.waitForTimeout(350)
    expect(mock.remoteListQueries.filter(query => query.search === 'especial')).toHaveLength(0)
    await expect.poll(() => mock.remoteListQueries.filter(query => query.search === 'especial').length).toBe(1)
    const firstSearch = mock.remoteListQueries.find(query => query.search === 'especial')!
    expect(firstSearch.at - startedAt).toBeGreaterThanOrEqual(450)
    await expect(listbox.getByRole('button', { name: 'Cargar más listas' })).toBeVisible()
    await listbox.getByRole('button', { name: 'Cargar más listas' }).click()
    await expect.poll(() => mock.remoteListQueries.some(query => query.cursor === 'remote-list-page-2')).toBe(true)
    const remoteOption = listbox.getByRole('option', { name: /Lista remota especial/ })
    await expect(remoteOption).toContainText('Carpeta reservada / Lista remota especial')
    await remoteOption.click()
    await expect(editor.getByRole('button', { name: /Lista remota especial/ })).toBeVisible()
    expect(mock.remoteFolderQueries.some(query => query.limit === '200')).toBe(true)
    await expect(page.getByRole('button', { name: 'Expandir Carpeta reservada' })).toHaveAttribute('aria-expanded', 'false')
  })

  test('shows canonical ACL for Compartidas conmigo and purges a revoked private task without leaking its hierarchy', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 820 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.locator('[data-task-view-tabs]')).toBeVisible({ timeout: 15_000 })
    await page.getByRole('button', { name: 'Compartidas conmigo' }).click()
    await expect(page.getByRole('heading', { name: 'Compartidas contigo' })).toBeVisible()
    await expect.poll(() => mock.sharedResourceReads).toEqual(['env-work'])

    const sharedCard = page.getByRole('button', { name: /Tarea privada compartida/ })
    await expect(sharedCard).toBeVisible()
    await expect(page.getByText('Lista secreta')).toHaveCount(0)
    await sharedCard.click()

    const detail = page.locator('[data-task-detail-window]')
    await expect(detail).toBeVisible()
    await expect(detail.locator('header')).toContainText('Compartida contigo')
    await expect(detail.locator('header')).not.toContainText('Lista secreta')
    await expect(detail.getByRole('status')).toContainText('Acceso Ver')
    const access = detail.getByRole('button').filter({ hasText: 'Privacidad y acceso' })
    await access.scrollIntoViewIfNeeded()
    await expect(access).toContainText('Privada · Ver')
    await expect(access).toContainText('Solo lectura')
    await access.click()
    await expect(detail.getByText(/Tu acceso efectivo es/)).toContainText('Ver')

    await expect.poll(() => mock.emitTaskEvent({
      action: 'access_revoked', target_type: 'task', target_id: 'task-shared-private', operation_id: 'qa-revocation-1',
    })).toBe(true)
    await expect(detail).toHaveCount(0)
    await expect(sharedCard).toHaveCount(0)
    await expect.poll(() => mock.sharedResourceReads.length).toBe(2)
  })

  test('renames the active Entorno and reconciles newly created structure without reopening the window', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1367, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.locator('[data-task-view-tabs]')).toBeVisible({ timeout: 15_000 })

    await page.getByRole('button', { name: 'Entorno General', exact: true }).click()
    await page.getByRole('dialog', { name: 'Seleccionar Entorno' }).getByRole('button', { name: 'Administrar', exact: true }).click()
    const environmentWindow = page.locator('[data-window-kind="task-environment-window"]')
    await expect(environmentWindow).toBeVisible()
    await environmentWindow.getByLabel('Nombre').fill('General QA')
    await environmentWindow.getByRole('button', { name: 'Guardar', exact: true }).click()
    await expect(environmentWindow.getByText('Cambios guardados.')).toBeVisible()
    expect(mock.environmentWrites).toHaveLength(1)
    expect(mock.environmentWrites[0].name).toBe('General QA')
    await expect(page.locator('aside').getByText('General QA', { exact: true })).toBeVisible()
    await environmentWindow.getByRole('button', { name: 'Cerrar', exact: true }).click()

    await page.getByRole('button', { name: 'Organizar carpetas y listas' }).click()
    const structureWindow = page.locator('[data-window-kind="task-structure-window"]')
    await expect(structureWindow).toBeVisible()
    await structureWindow.getByRole('button', { name: 'Carpeta', exact: true }).click()
    const folderForm = structureWindow.locator('section').filter({ hasText: 'Nueva carpeta' })
    await expect(folderForm.getByLabel('Icono fijo de carpeta')).toBeVisible()
    await expect(folderForm.getByRole('button', { name: /Icono de carpeta/i })).toHaveCount(0)
    await folderForm.getByLabel('Nombre').fill('Operaciones QA')
    await folderForm.getByRole('button', { name: 'Crear carpeta' }).click()
    await expect(structureWindow.getByText('Operaciones QA', { exact: true })).toBeVisible({ timeout: 1_500 })
    expect(mock.folderCreateWrites[0]).not.toHaveProperty('icon')
    expect(mock.structureRefreshCompletions).toHaveLength(0)

    await expect.poll(() => mock.structureRefreshCompletions.length).toBe(2)
    await structureWindow.getByRole('button', { name: 'Lista', exact: true }).click()
    const listForm = structureWindow.locator('section').filter({ hasText: 'Nueva lista' })
    await expect(listForm.getByRole('button', { name: /Icono de lista/i })).toBeVisible()
    await listForm.getByLabel('Nombre').fill('Seguimiento QA')
    await listForm.getByRole('button', { name: 'Crear lista' }).click()
    await expect(structureWindow.getByText('Seguimiento QA', { exact: true })).toBeVisible({ timeout: 1_500 })
    // The folder creation refreshes folders plus root lists; the list creation
    // refreshes the aggregate and root list scopes. Whether the second pair
    // has already completed when the optimistic row appears depends on network
    // and CPU latency, so assert the completed contract rather than racing the
    // background requests.
    await expect.poll(() => mock.structureRefreshCompletions.length).toBe(4)
    expect(mock.structureRefreshCompletions.slice(2)).toEqual(['lists', 'lists'])
  })

  test('uses accessible property pickers and represents zero collaborators canonically', async ({ page }) => {
    const now = Date.now()
    await page.clock.install({ time: now })
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    await expect(detail).toBeVisible()

    const statusPicker = detail.locator('[data-task-status-picker]')
    await statusPicker.click()
    await expect(page.getByRole('listbox', { name: 'Seleccionar estado' })).toBeVisible()
    await expect(page.getByRole('option', { name: 'En curso Activo' })).toBeVisible()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('Enter')
    await expect.poll(() => mock.taskWrites.some(body => body.status_id === activeStatus.id)).toBeTruthy()

    const priorityPicker = detail.locator('[data-task-priority-picker]')
    await priorityPicker.click()
    await expect(page.getByRole('listbox', { name: 'Seleccionar prioridad' })).toBeVisible()
    await expect(page.getByRole('option', { name: /Urgente/ })).toBeVisible()
    await page.keyboard.press('Escape')

    await detail.getByRole('button', { name: 'Quitar a Administrador' }).click()
    await expect.poll(() => mock.collaboratorWrites.length).toBe(1)
    expect(mock.collaboratorWrites[0].user_ids).toEqual([])
    await expect(detail.getByRole('button', { name: 'Quitar a Administrador' })).toHaveCount(0)
    await detail.getByRole('button', { name: 'Añadir colaborador' }).click()
    const search = page.getByRole('combobox', { name: 'Buscar por nombre, usuario o rol' })
    await expect(search).toBeFocused()
    await page.clock.pauseAt(now + 120_000)
    await search.fill('Ana Analista')
    await page.clock.runFor(499)
    await search.press('Enter')
    expect(mock.collaboratorWrites).toHaveLength(1)
    await expect(search).toBeVisible()
    await page.clock.runFor(1)
    await expect(page.getByRole('option', { name: /Administrador/ })).toHaveCount(0)
    await expect(page.getByRole('option', { name: /Ana Analista/ })).toBeVisible()
    await page.clock.resume()
    await search.press('Enter')
    await expect(detail.getByRole('button', { name: 'Quitar a Ana Analista' })).toBeVisible()
    expect(mock.collaboratorWrites).toHaveLength(2)
    expect(mock.collaboratorWrites[1].user_ids).toEqual(['user-analyst'])
  })

  test('opens one-level subtasks as cached accessible accordions and persists only the global mode', async ({ page }, testInfo) => {
    const mock = await installWorkspaceMock(page, { subtasks: true })
    mock.addAnalystTask()
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    const parentTitle = page.locator('[data-task-list-row="task-refinement"] [data-task-title-button]')
    const peerTitle = page.locator('[data-task-list-row="task-analyst"] [data-task-title-button]')
    const [parentTitleBox, peerTitleBox] = await Promise.all([parentTitle.boundingBox(), peerTitle.boundingBox()])
    expect(parentTitleBox).not.toBeNull()
    expect(peerTitleBox).not.toBeNull()
    expect(Math.abs(parentTitleBox!.x - peerTitleBox!.x)).toBeLessThanOrEqual(1)

    const accordion = page.getByRole('button', { name: 'Expandir subtareas de Preparar propuesta profesional' })
    const region = page.getByRole('region', { name: 'Subtareas de Preparar propuesta profesional', includeHidden: true })
    await expect(accordion).toHaveAttribute('aria-expanded', 'false')
    await expect(region).toHaveAttribute('aria-hidden', 'true')
    await expect(region).toHaveAttribute('inert')
    expect(mock.subtaskReads).toHaveLength(0)

    await accordion.click()
    await expect(page.locator('[data-task-subtask-row="subtask-open"]')).toBeVisible()
    await expect(page.locator('[data-task-subtask-row="subtask-done"]')).toBeVisible()
    const childTitleBox = await page.locator('[data-task-subtask-row="subtask-open"] [data-task-subtask-title]').boundingBox()
    const parentStatusBox = await page.locator('[data-task-list-row="task-refinement"] [data-task-status-picker]').boundingBox()
    const childStatusBox = await page.locator('[data-task-subtask-row="subtask-open"] [data-task-status-picker]').boundingBox()
    expect(childTitleBox).not.toBeNull()
    expect(childTitleBox!.x).toBeGreaterThan(parentTitleBox!.x)
    expect(childTitleBox!.x - parentTitleBox!.x).toBeLessThanOrEqual(32)
    expect(parentStatusBox).not.toBeNull()
    expect(childStatusBox).not.toBeNull()
    expect(Math.abs(parentStatusBox!.x - childStatusBox!.x)).toBeLessThanOrEqual(1)
    expect(mock.subtaskReads).toHaveLength(1)
    await expect(page.getByRole('button', { name: 'Arrastrar Preparar materiales' })).toHaveCount(0)

    await page.reload()
    await expect(page.getByRole('button', { name: 'Expandir subtareas de Preparar propuesta profesional' })).toHaveAttribute('aria-expanded', 'false')
    expect(mock.subtaskReads).toHaveLength(1)

    await customizeWorkspaceView(page, 'Expandidas')
    await expect(page.locator('[data-task-subtask-row="subtask-open"]')).toBeVisible()
    expect(mock.subtaskReads).toHaveLength(2)
    await expect.poll(() => page.evaluate(() => Object.entries(localStorage).find(([key]) => key.endsWith(':list-subtasks:v1'))?.[1])).toBe('expanded')

    await page.reload()
    await expect(page.getByRole('button', { name: 'Contraer subtareas de Preparar propuesta profesional' })).toHaveAttribute('aria-expanded', 'true')
    await expect(page.locator('[data-task-subtask-row="subtask-open"]')).toBeVisible()
    expect(mock.subtaskReads).toHaveLength(3)

    const parentRow = page.locator('[data-task-list-row="task-refinement"]')
    const parentGrip = parentRow.locator('[data-task-row-grip]')
    const parentCompletion = parentRow.locator('[data-task-completion-control]')
    await expect(parentGrip).toHaveCSS('opacity', '0')
    await expect(parentCompletion).toHaveCSS('opacity', '1')
    await parentRow.hover()
    await expect(parentGrip).toHaveCSS('opacity', '1')
    await expect(parentCompletion).toHaveCSS('opacity', '1')

    const openChildRow = page.locator('[data-task-subtask-row="subtask-open"]')
    await openChildRow.hover()
    await openChildRow.getByRole('button', { name: 'Marcar como finalizada' }).click()
    await expect.poll(() => mock.subtaskWrites.length).toBe(1)
    await expect(openChildRow.getByRole('button', { name: 'Reabrir tarea' })).toBeVisible()
    await expect(page.locator('[data-task-list-row="task-refinement"]')).toContainText('2/2 subtareas')

    const screenshot = testInfo.outputPath('lista-subtareas-acordeon.png')
    await page.screenshot({ path: screenshot, fullPage: false, animations: 'disabled' })
    await testInfo.attach('QA visual: subtareas tipo acordeón', { path: screenshot, contentType: 'image/png' })
  })

  test('uses layered Escape navigation from a subtask back to its parent before closing', async ({ page }) => {
    await installWorkspaceMock(page, { subtasks: true })
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    const scrollOwner = detail.locator('main').first()
    const childLink = detail.locator('[data-task-child-link="subtask-open"]')
    await childLink.evaluate(element => element.scrollIntoView({ block: 'center' }))
    const parentScrollTop = await scrollOwner.evaluate(element => element.scrollTop)
    expect(parentScrollTop).toBeGreaterThan(0)
    await childLink.click()
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar materiales')

    await page.keyboard.press('Escape')
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
    await expect(detail.locator('[data-task-child-link="subtask-open"]')).toBeFocused()
    await expect.poll(() => scrollOwner.evaluate(element => element.scrollTop)).toBe(parentScrollTop)

    await page.keyboard.press('Escape')
    await expect(detail).toHaveCount(0)
  })

  test('keeps the pencil as the single complete editor entry in task detail', async ({ page }, testInfo) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    await expect(detail).toBeVisible()
    await expect(detail.getByText('Propiedades', { exact: true })).toBeVisible()
    await expect(detail.getByText('Más opciones', { exact: true })).toHaveCount(0)
    await expect(detail.getByRole('button', { name: 'Crear con detalles' })).toBeVisible()
    const pencil = detail.getByRole('button', { name: 'Editar todas las propiedades' })
    await expect(pencil).toHaveCount(1)
    await expect(pencil).toHaveAttribute('title', 'Editar todas las propiedades')

    const screenshot = testInfo.outputPath('detalle-sin-mas-opciones.png')
    await page.screenshot({ path: screenshot, fullPage: false, animations: 'disabled' })
    await testInfo.attach('QA visual: detalle simplificado', { path: screenshot, contentType: 'image/png' })

    await pencil.click()
    await expect(page.getByRole('dialog', { name: 'Editar tarea' })).toHaveCount(1)
  })

  test('persists professional list grouping and preserves manual progress across automatic mode', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    const groupingTrigger = page.getByRole('button', { name: 'Personalizar vista', exact: true })
    await expect(groupingTrigger).toContainText('Estado')
    await customizeWorkspaceView(page, 'Prioridad')
    await expect(page.locator('[data-task-list-group="medium"]')).toContainText('Media')
    await expect.poll(() => page.evaluate(() => localStorage.getItem('tasks:list-group-by'))).toBe('priority')

    await page.reload()
    await expect(page.getByRole('button', { name: 'Personalizar vista', exact: true })).toContainText('Prioridad')
    await expect(page.locator('[data-task-list-group="medium"]')).toBeVisible()

    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    const manualProgress = detail.getByRole('spinbutton', { name: 'Porcentaje manual' })
    await expect(detail.locator('input[type="range"]')).toHaveCount(0)
    await expect(detail.getByRole('button', { name: '75%' })).toHaveCount(0)
    await manualProgress.fill('75')
    await manualProgress.press('Enter')
    await expect.poll(() => mock.taskWrites.filter(write => write.progress_mode === 'manual' && write.manual_progress === 75).length).toBe(1)
    await manualProgress.fill('10.5')
    await manualProgress.blur()
    await expect(detail.getByRole('alert')).toContainText('entero')
    expect(mock.taskWrites.filter(write => Object.prototype.hasOwnProperty.call(write, 'manual_progress'))).toHaveLength(1)
    await manualProgress.focus()
    await manualProgress.fill('88')
    await manualProgress.press('Escape')
    await expect(manualProgress).toHaveValue('75')
    await detail.getByRole('button', { name: 'Automático' }).click()
    await expect.poll(() => mock.taskWrites.some(write => write.progress_mode === 'automatic' && write.manual_progress === 75)).toBeTruthy()
    await expect(detail.getByText('0% calculado')).toBeVisible()
    await detail.getByRole('button', { name: 'Manual' }).click()
    await expect(detail.getByRole('spinbutton', { name: 'Porcentaje manual' })).toHaveValue('75')
  })

  test('supports every Gantt scale, the full flexible zoom range and dependency mode', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await selectAdvancedWorkspaceView(page, 'Gantt')
    await expect(page.getByText('Cronograma del proyecto')).toBeVisible()

    let currentScale = 'Flexible'
    for (const nextScale of ['Día', 'Semana', 'Mes', 'Trimestre', 'Año', 'Flexible']) {
      await page.getByRole('button', { name: new RegExp(currentScale) }).click()
      await page.getByRole('option', { name: nextScale, exact: true }).click()
      currentScale = nextScale
    }

    const zoomOut = page.getByRole('button', { name: 'Alejar Gantt' })
    const zoomIn = page.getByRole('button', { name: 'Acercar Gantt' })
    for (let index = 0; index < 12; index += 1) await zoomIn.click()
    await expect(page.getByText('120px', { exact: true })).toBeVisible()
    for (let index = 0; index < 15; index += 1) await zoomOut.click()
    await expect(page.getByText('8px', { exact: true })).toBeVisible()
    await page.getByRole('checkbox', { name: 'Respetar dependencias al mover' }).check()
    await expect(page.getByRole('checkbox', { name: 'Respetar dependencias al mover' })).toBeChecked()
    await expect(page.getByRole('button', { name: 'Cambiar inicio' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Cambiar entrega' })).toBeVisible()
  })

  test('previews text attachments and publishes a task-scoped anchored comment', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    await detail.getByText('notas-operativas.txt', { exact: true }).click()
    const viewer = page.getByRole('dialog', { name: 'Vista previa de notas-operativas.txt' })
    await expect(viewer).toBeVisible()
    const documentText = viewer.locator('pre')
    await expect(documentText).toContainText('Segunda línea para comentarios anclados.')
    await documentText.evaluate(element => {
      const node = element.firstChild
      if (!node) return
      const range = document.createRange()
      range.setStart(node, 0)
      range.setEnd(node, Math.min(14, node.textContent?.length || 0))
      const selection = window.getSelection()
      selection?.removeAllRanges()
      selection?.addRange(range)
      element.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }))
    })
    const composer = viewer.getByPlaceholder('Comenta sobre este punto…')
    await composer.fill('Este fragmento necesita validación.')
    await composer.locator('..').locator('button').last().click()
    await expect.poll(() => mock.attachmentCommentWrites.length).toBe(1)
    expect(mock.attachmentCommentWrites[0]).toMatchObject({ body: 'Este fragmento necesita validación.', anchor: { kind: 'text', offset: 0 } })
    await expect(viewer.getByText('Este fragmento necesita validación.')).toBeVisible()
  })

  test('resolves and reopens an anchored thread without closing or reloading the attachment viewer', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    await detail.getByText('notas-operativas.txt', { exact: true }).click()
    const viewer = page.getByRole('dialog', { name: 'Vista previa de notas-operativas.txt' })
    const documentText = viewer.locator('pre')
    await expect(documentText).toBeVisible()
    await documentText.evaluate(element => {
      const node = element.firstChild
      if (!node) return
      const range = document.createRange()
      range.setStart(node, 0)
      range.setEnd(node, Math.min(12, node.textContent?.length || 0))
      const selection = window.getSelection()
      selection?.removeAllRanges()
      selection?.addRange(range)
      element.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }))
    })
    await viewer.getByPlaceholder('Comenta sobre este punto…').fill('Hilo verificable')
    await viewer.getByRole('button', { name: 'Publicar comentario' }).click()
    await expect(viewer.getByText('Hilo verificable')).toBeVisible()

    await viewer.getByRole('button', { name: 'Resolver comentario' }).click()
    await expect.poll(() => mock.attachmentCommentMutations.length).toBe(1)
    await expect(viewer.getByRole('button', { name: /Resueltos\s+1/ })).toBeVisible()
    await viewer.getByRole('button', { name: /Resueltos\s+1/ }).click()
    await expect(viewer.getByText('Hilo verificable')).toBeVisible()
    await expect(viewer.getByRole('button', { name: 'Responder' })).toHaveCount(0)
    await viewer.getByRole('button', { name: 'Reabrir comentario' }).click()
    await expect.poll(() => mock.attachmentCommentMutations.length).toBe(2)
    await expect(viewer.getByRole('button', { name: 'Resolver comentario' })).toBeVisible()
    await expect(viewer.locator('pre')).toContainText('Primera línea de contexto.')
  })

  test('separates the task detail visually and provides an accessible expanded description editor', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1600, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    const backdrop = page.locator('[data-task-detail-overlay]')
    await detail.getByTitle('Ventana flotante').click()
    await expect(backdrop).toHaveAttribute('data-backdrop-mode', 'floating')
    await expect(backdrop).toHaveCSS('background-color', 'rgba(2, 6, 23, 0.18)')
    await expect(backdrop).toHaveCSS('backdrop-filter', 'blur(2px)')
    await expect(detail).not.toHaveCSS('box-shadow', 'none')

    await page.getByText('Bandeja general', { exact: true }).click({ position: { x: 18, y: 12 } })
    await expect(detail).toBeVisible()
    await detail.getByTitle('Acoplar a la derecha').click()
    await expect(backdrop).toHaveCount(0)
    await expect(detail).toHaveAttribute('data-backdrop-mode', 'docked')
    await expect(detail).toHaveAttribute('role', 'complementary')
    await detail.getByTitle('Ventana flotante').click()
    await expect(backdrop).toHaveCSS('background-color', 'rgba(2, 6, 23, 0.18)')

    const description = detail.locator('[data-task-description]')
    const grip = detail.getByRole('slider', { name: 'Ajustar altura de la descripción' })
    const beforeHeight = (await description.boundingBox())!.height
    await grip.focus()
    await page.keyboard.press('ArrowDown')
    await expect.poll(async () => (await description.boundingBox())!.height).toBeGreaterThan(beforeHeight)
    await expect(grip).toHaveAttribute('aria-valuenow', String(beforeHeight + 24))
    const gripBox = await grip.boundingBox()
    const keyboardHeight = (await description.boundingBox())!.height
    await page.mouse.move(gripBox!.x + gripBox!.width / 2, gripBox!.y + gripBox!.height / 2)
    await page.mouse.down()
    await page.mouse.move(gripBox!.x + gripBox!.width / 2, gripBox!.y + gripBox!.height / 2 + 48, { steps: 6 })
    await page.mouse.up()
    await expect.poll(async () => (await description.boundingBox())!.height).toBeGreaterThan(keyboardHeight + 30)

    await detail.getByRole('button', { name: 'Expandir descripción' }).click()
    const expanded = detail.locator('[data-task-description-expanded]')
    const expandedInput = expanded.getByRole('textbox')
    await expect(expanded).toBeVisible()
    await expandedInput.fill('Una descripción extensa que debe conservarse en ambos modos.')
    await expanded.getByRole('button', { name: 'Listo' }).click()
    await expect.poll(() => mock.taskWrites.filter(write => write.description === 'Una descripción extensa que debe conservarse en ambos modos.').length).toBe(1)
    await expect(expanded).toHaveCount(0)
    await expect(description).toHaveValue('Una descripción extensa que debe conservarse en ambos modos.')

    await detail.getByRole('button', { name: 'Expandir descripción' }).click()
    mock.failNextDescriptionWrite()
    await expanded.getByRole('textbox').fill('Borrador que sobrevive a un error temporal.')
    await expanded.getByRole('button', { name: 'Listo' }).click()
    await expect(expanded).toBeVisible()
    await expect(expanded.getByRole('alert')).toContainText('No pudimos guardar la descripción.')
    await expanded.getByRole('button', { name: 'Reintentar', exact: true }).click()
    await expect.poll(() => mock.taskWrites.filter(write => write.description === 'Borrador que sobrevive a un error temporal.').length).toBe(2)
    await expect(expanded.getByRole('alert')).toHaveCount(0)
    await expect(description).toHaveValue('Borrador que sobrevive a un error temporal.')
    await expanded.getByRole('button', { name: 'Listo' }).click()
    await expect(expanded).toHaveCount(0)

    await detail.getByTitle('Maximizar').click()
    await expect(backdrop).toHaveAttribute('data-backdrop-mode', 'modal')
    await expect(backdrop).toHaveCSS('background-color', 'rgba(2, 6, 23, 0.45)')
    await expect(detail).toHaveAttribute('aria-modal', 'true')
    await page.setViewportSize({ width: 375, height: 720 })
    await expect(backdrop).toHaveCSS('backdrop-filter', 'blur(3px)')
    const mobileBox = await detail.boundingBox()
    expect(mobileBox!.width).toBeLessThanOrEqual(375)
  })

  test('autosaves multiline descriptions and keeps scoped list rows compact without hover shift', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1600, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.locator('[data-task-hierarchy-list="list-work"] button').first().click()
    const row = page.locator('[data-task-list-row="task-refinement"]')
    await expect(row).toBeVisible()
    await expect(row.locator('[data-task-title-metadata]')).toHaveCount(0)
    await expect.poll(async () => Math.round((await row.boundingBox())?.height || 0)).toBe(44)

    const actions = row.locator('[data-task-row-actions]')
    const priority = row.locator('[data-task-priority]')
    const priorityBefore = await priority.boundingBox()
    await row.hover()
    const actionMode = await actions.getAttribute('data-task-row-action-mode')
    if (actionMode === 'direct') {
      await expect(row.getByRole('button', { name: 'Agregar subtarea a Preparar propuesta profesional' })).toBeVisible()
      await expect(row.getByRole('button', { name: 'Cambiar nombre de Preparar propuesta profesional' })).toBeVisible()
    } else {
      const actionTrigger = row.getByRole('button', { name: 'Acciones de Preparar propuesta profesional' })
      await expect(actionTrigger).toBeVisible()
      await actionTrigger.click()
      const actionMenu = page.getByRole('menu', { name: 'Acciones de Preparar propuesta profesional' })
      await expect(actionMenu.getByRole('menuitem', { name: 'Agregar subtarea' })).toBeVisible()
      await expect(actionMenu.getByRole('menuitem', { name: 'Cambiar nombre' })).toBeVisible()
      await page.keyboard.press('Escape')
      await expect(actionMenu).toHaveCount(0)
    }
    const actionsBox = await actions.boundingBox()
    const priorityAfter = await priority.boundingBox()
    expect(actionsBox!.x + actionsBox!.width).toBeLessThanOrEqual(priorityAfter!.x + 1)
    expect(Math.round(priorityAfter!.x)).toBe(Math.round(priorityBefore!.x))

    await row.getByText('Preparar propuesta profesional', { exact: true }).click()
    const detail = page.locator('[data-task-detail-window]')
    const description = detail.locator('[data-task-description]')
    await description.fill('Primera línea')
    await description.press('Enter')
    await description.type('Segunda línea')
    await expect(description).toHaveValue('Primera línea\nSegunda línea')
    await expect(detail.locator('[data-task-save-status="dirty"], [data-task-save-status="saving"]')).toBeVisible()
    await expect.poll(() => mock.taskWrites.filter(write => write.description === 'Primera línea\nSegunda línea').length).toBe(1)
    await expect(detail.locator('[data-task-save-status="saved"]')).toContainText('Guardado')
  })

  test('keeps one in-flow inspector mounted while navigating tasks and restores each draft', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    mock.addAnalystTask()
    await page.setViewportSize({ width: 1600, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    const firstRow = page.locator('[data-task-list-row="task-refinement"]')
    const secondRow = page.locator('[data-task-list-row="task-analyst"]')
    await firstRow.locator('[data-task-title-button]').click()
    const detail = page.locator('[data-task-detail-window]')
    await expect(detail).toHaveAttribute('role', 'complementary')
    await expect(page.locator('[data-task-detail-overlay]')).toHaveCount(0)
    await expect(firstRow).toHaveAttribute('aria-current', 'true')
    await detail.evaluate(element => { element.setAttribute('data-qa-mounted-inspector', 'yes') })

    await detail.getByRole('button', { name: /^Actividad/ }).click()
    const comment = detail.getByPlaceholder('Escribe un comentario…')
    await comment.fill('Borrador exclusivo de la primera tarea')
    await secondRow.locator('[data-task-title-button]').click()

    await expect(detail).toHaveAttribute('data-qa-mounted-inspector', 'yes')
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Tarea de Ana')
    await expect(detail.getByPlaceholder('Escribe un comentario…')).toHaveValue('')
    await expect(secondRow).toHaveAttribute('aria-current', 'true')
    await expect(firstRow).not.toHaveAttribute('aria-current', 'true')

    await firstRow.locator('[data-task-title-button]').click()
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
    await expect(detail.getByPlaceholder('Escribe un comentario…')).toHaveValue('Borrador exclusivo de la primera tarea')
    await expect(detail).toHaveAttribute('data-qa-mounted-inspector', 'yes')
  })

  test('navigates Board, Calendar and Gantt behind the same open inspector without writes', async ({ page }) => {
    const mock = await installWorkspaceMock(page, { calendarItems: true })
    mock.addAnalystTask()
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.setViewportSize({ width: 1600, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.locator('[data-task-list-row="task-refinement"] [data-task-title-button]').click()
    const detail = page.locator('[data-task-detail-window]')
    await expect(detail).toHaveAttribute('role', 'complementary')
    await detail.evaluate(element => { element.setAttribute('data-qa-cross-view-inspector', 'yes') })
    await detail.getByRole('button', { name: /^Actividad/ }).click()
    const initialWidth = (await detail.boundingBox())!.width

    await page.getByRole('button', { name: 'Tablero', exact: true }).click()
    const analystBoardCard = page.locator('[data-task-board-card="task-analyst"]')
    await analystBoardCard.hover()
    await analystBoardCard.getByRole('checkbox', { name: 'Seleccionar Tarea de Ana' }).click()
    expect(mock.taskWrites).toHaveLength(0)
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
    await analystBoardCard.getByRole('checkbox', { name: 'Quitar Tarea de Ana' }).click()
    await analystBoardCard.getByRole('button', { name: 'Abrir tarea Tarea de Ana' }).click({ position: { x: 8, y: 8 } })
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Tarea de Ana')
    await expect(analystBoardCard).toHaveAttribute('aria-current', 'true')

    const primaryBoardCard = page.locator('[data-task-board-card="task-refinement"]')
    await primaryBoardCard.locator('[data-task-board-title]').click({ position: { x: 8, y: 8 } })
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
    await expect(primaryBoardCard).toHaveAttribute('aria-current', 'true')
    await expect(detail).toHaveAttribute('data-qa-cross-view-inspector', 'yes')

    await page.getByRole('button', { name: 'Calendario', exact: true }).click()
    // Docking the inspector leaves the calendar in its narrow month layout.
    const analystDay = page.getByRole('button', { name: /^Ver 1 elemento del 23/ })
    await analystDay.click()
    const analystCalendarBlock = page.locator('[data-calendar-agenda-block="task:task-analyst"]')
    await analystCalendarBlock.locator('button').first().click()
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Tarea de Ana')
    await expect(page.locator('[data-task-calendar-summary]')).toHaveCount(0)
    await analystDay.click()
    await expect(analystCalendarBlock.locator('button').first()).toHaveAttribute('aria-current', 'true')
    await page.getByRole('button', { name: 'Cerrar agenda del día' }).click()
    await expect(detail).toHaveAttribute('data-qa-cross-view-inspector', 'yes')
    await expect(detail.getByPlaceholder('Escribe un comentario…')).toBeVisible()

    await selectAdvancedWorkspaceView(page, 'Gantt')
    const primaryGanttRow = page.locator('[data-task-gantt-row="task-refinement"]')
    await primaryGanttRow.locator('[data-task-gantt-open="task-refinement"]').click()
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Preparar propuesta profesional')
    await expect(primaryGanttRow).toHaveAttribute('aria-current', 'true')

    const analystGanttRow = page.locator('[data-task-gantt-row="task-analyst"]')
    await analystGanttRow.locator('[data-task-gantt-open="task-analyst"]').click()
    await expect(detail.getByRole('textbox', { name: 'Título de la tarea' })).toHaveValue('Tarea de Ana')
    await expect(analystGanttRow).toHaveAttribute('aria-current', 'true')
    await expect(primaryGanttRow).not.toHaveAttribute('aria-current', 'true')
    await expect(detail).toHaveAttribute('data-qa-cross-view-inspector', 'yes')
    await expect.poll(async () => (await detail.boundingBox())!.width).toBe(initialWidth)
    expect(mock.taskWrites).toHaveLength(0)
  })

  test('portals the column menu above cards and restores focus with Escape', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1155, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Tablero' }).click()
    const trigger = page.locator('section[data-task-column-id="status-todo"]').getByTitle('Opciones de columna')
    await trigger.click()
    const menu = page.locator('[data-task-column-menu]')
    await expect(menu).toBeVisible()
    const box = await menu.boundingBox()
    expect(box).not.toBeNull()
    expect(box!.x).toBeGreaterThanOrEqual(8)
    expect(box!.y).toBeGreaterThanOrEqual(8)
    expect(box!.x + box!.width).toBeLessThanOrEqual(1147)
    expect(box!.y + box!.height).toBeLessThanOrEqual(810)
    expect(await menu.evaluate(element => Number(getComputedStyle(element).zIndex))).toBeGreaterThan(50)
    expect(await page.evaluate(({ x, y }) => Boolean(document.elementFromPoint(x, y)?.closest('[data-task-column-menu]')), { x: box!.x + box!.width / 2, y: box!.y + box!.height / 2 })).toBe(true)
    await page.keyboard.press('Escape')
    await expect(menu).toHaveCount(0)
    await expect(trigger).toBeFocused()
  })

  test('animates list groups accessibly and simplifies the collapsed dashboard header', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1395, height: 818 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const sectionButton = page.getByRole('button', { name: /Por hacer 1/i })
    const region = page.locator('[role="region"][aria-label="Tareas en Por hacer"]')
    await expect(sectionButton).toHaveAttribute('aria-expanded', 'true')
    await sectionButton.click()
    await expect(sectionButton).toHaveAttribute('aria-expanded', 'false')
    await expect(region).toHaveAttribute('aria-hidden', 'true')
    await expect(region).toHaveAttribute('inert', '')
    await expect(region).toHaveCSS('transition-duration', '0.2s')
    await page.waitForTimeout(240)
    await expect(region).not.toBeVisible()
    await sectionButton.click()
    await expect(region).toBeVisible()
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await sectionButton.click()
    await expect(region).toHaveCSS('transition-property', 'none')
    await sectionButton.click()
    await page.emulateMedia({ reducedMotion: 'no-preference' })

    await page.getByRole('button', { name: 'Colapsar menú' }).click()
    const sidebarHeader = page.locator('[data-dashboard-sidebar-header]')
    await expect(sidebarHeader).toHaveAttribute('data-collapsed', 'true')
    await expect(page.locator('[data-dashboard-brand-mark]')).toHaveCount(0)
    const expand = page.getByRole('button', { name: 'Expandir menú' })
    await expand.hover()
    await expect(page.getByRole('tooltip', { name: 'Expandir menú' })).toBeVisible()
    await expand.click()
    await expect(page.locator('[data-dashboard-brand-mark]')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Colapsar menú' })).toBeVisible()
  })

  test('creates exactly once with Ctrl/Cmd+Enter and ignores invalid or overlaid submissions', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    let dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    const firstTitle = dialog.getByPlaceholder('¿Qué hay que lograr?')
    await firstTitle.press('Control+Enter')
    expect(mock.createWrites).toHaveLength(0)

    await firstTitle.fill('Creación única con Control')
    await dialog.getByRole('button', { name: /Bandeja general/ }).click()
    const listbox = page.getByRole('listbox', { name: 'Seleccionar lista' })
    await expect(listbox).toBeVisible()
    const listSearch = listbox.getByPlaceholder('Buscar listas…')
    await listSearch.press('Control+Enter')
    await expect(listbox).toBeVisible()
    await listSearch.press('Escape')
    await expect(listbox).toHaveCount(0)
    await expect(dialog).toBeVisible()
    expect(mock.createWrites).toHaveLength(0)

    const release = mock.holdNextCreate()
    try {
      await firstTitle.focus()
      await page.keyboard.press('Control+Enter')
      await page.keyboard.press('Control+Enter')
      await expect.poll(() => mock.createWrites.length).toBe(1)
      await expect(dialog).toHaveAttribute('aria-busy', 'true')
      await page.keyboard.press('Control+Enter')
    } finally {
      release()
    }
    await expect(dialog).toHaveCount(0)
    const created = page.locator('[data-task-list-row^="task-created-"]')
    await expect(created).toHaveCount(1)
    await expect(created).toContainText('Creación única con Control')
    expect(mock.createWrites).toHaveLength(1)

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    const secondTitle = dialog.getByPlaceholder('¿Qué hay que lograr?')
    await secondTitle.fill('Creación con Command')
    await secondTitle.press('Meta+Enter')
    await page.keyboard.press('Meta+Enter')
    await expect(dialog).toHaveCount(0)
    await expect(created).toHaveCount(2)
    expect(mock.createWrites.map(write => write.title)).toEqual(['Creación única con Control', 'Creación con Command'])
    expect(mock.createWrites[1].operation_id).not.toBe(mock.createWrites[0].operation_id)
  })

  test('keeps the expanded creation draft and focus after a Ctrl+Enter conflict, then closes only after retry succeeds', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    const dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    await dialog.getByPlaceholder('¿Qué hay que lograr?').fill('Creación que conserva el conflicto')
    await dialog.getByRole('button', { name: 'Expandir descripción' }).click()
    const expanded = dialog.getByRole('dialog', { name: 'Editor ampliado de descripción' })
    const description = expanded.getByRole('textbox')
    await description.fill('Borrador ampliado que no puede perderse.')

    mock.failNextCreateConflict()
    await description.press('Control+Enter')
    await expect.poll(() => mock.createWrites.length).toBe(1)
    await expect(expanded).toBeVisible()
    await expect(expanded.getByRole('alert')).toContainText('La tarea cambió mientras se estaba creando.')
    await expect(description).toHaveValue('Borrador ampliado que no puede perderse.')
    await expect(description).toBeFocused()

    await description.press('Control+Enter')
    await expect.poll(() => mock.createWrites.length).toBe(2)
    await expect(dialog).toHaveCount(0)
    expect(mock.createWrites.map(write => write.description)).toEqual([
      'Borrador ampliado que no puede perderse.',
      'Borrador ampliado que no puede perderse.',
    ])
  })

  test('preserves native text paste, queues pasted images and retries only failed uploads without recreating', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1280, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    const dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    const title = dialog.getByPlaceholder('¿Qué hay que lograr?')

    await title.fill('Texto: ')
    await title.focus()
    expect(await dispatchTextPaste(title, 'pegado sin convertirse en archivo')).toBe(false)
    // Synthetic clipboard events intentionally do not perform the browser's
    // native insertion. The assertion above proves Work did not cancel text;
    // mirror the default insertion so the rest of the flow can continue on
    // Chromium, Firefox and WebKit without privileged clipboard permissions.
    await title.fill('Texto: pegado sin convertirse en archivo')
    await expect(title).toHaveValue('Texto: pegado sin convertirse en archivo')
    await expect(dialog.getByRole('button', { name: 'Adjuntar', exact: true })).toBeEnabled()
    await expect(dialog.getByText(/^Adjuntos \d+\/\d+$/)).toHaveCount(0)
    expect(mock.attachmentUploads).toHaveLength(0)

    expect(await pasteImageFiles(dialog, ['captura-uno.png', 'captura-dos.png'])).toBe(true)
    await expect(dialog.getByText('captura-uno.png')).toBeVisible()
    await expect(dialog.getByText('captura-dos.png')).toBeVisible()
    mock.failNextAttachmentUpload()
    await title.press('Control+Enter')

    await expect.poll(() => mock.createWrites.length).toBe(1)
    await expect.poll(() => mock.attachmentUploads.length).toBe(2)
    await expect(dialog.getByText(/La tarea quedó creada correctamente/).first()).toBeVisible()
    await expect(dialog.getByRole('button', { name: 'Reintentar 1 adjunto' })).toBeVisible()
    await dialog.getByRole('button', { name: 'Reintentar 1 adjunto' }).click()

    await expect.poll(() => mock.attachmentUploads.length).toBe(3)
    expect(mock.createWrites).toHaveLength(1)
    expect(mock.attachmentUploads.map(upload => upload.filename)).toEqual(['captura-uno.png', 'captura-dos.png', 'captura-uno.png'])
    await expect(dialog).toHaveCount(0)
  })

  test('keeps preferred floating geometry through small viewports and restores the professional default on demand', async ({ page }) => {
    await installWorkspaceMock(page)
    const storageKey = 'clarin:tasks:editor-window:v3:account-work%3Auser-owner'
    await page.addInitScript(({ key }) => {
      localStorage.setItem(key, JSON.stringify({
        version: 3,
        mode: 'floating',
        restoreMode: 'floating',
        preferredGeometry: { x: 300, y: 44, width: 760, height: 620 },
      }))
    }, { key: storageKey })
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    const dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    await expect(dialog).toHaveAttribute('data-window-mode', 'floating')
    let box = await dialog.boundingBox()
    expect(box?.width).toBeCloseTo(760, 0)
    expect(box?.height).toBeCloseTo(620, 0)

    for (const width of [375, 320]) {
      await page.setViewportSize({ width, height: 720 })
      await expect(dialog).toHaveAttribute('data-window-mode', 'maximized')
      box = await dialog.boundingBox()
      expect(box?.width).toBeCloseTo(width, 0)
      const stored = await page.evaluate(key => JSON.parse(localStorage.getItem(key) || '{}'), storageKey)
      expect(stored.preferredGeometry).toEqual({ x: 300, y: 44, width: 760, height: 620 })
    }

    await page.setViewportSize({ width: 1440, height: 900 })
    await expect(dialog).toHaveAttribute('data-window-mode', 'floating')
    box = await dialog.boundingBox()
    expect(box?.width).toBeCloseTo(760, 0)
    expect(box?.height).toBeCloseTo(620, 0)
    await dialog.getByRole('button', { name: 'Restablecer tamaño' }).click()
    await expect.poll(async () => (await dialog.boundingBox())?.width || 0).toBeCloseTo(980, 0)
    await expect.poll(async () => (await dialog.boundingBox())?.height || 0).toBeCloseTo(820, 0)
    await expect.poll(async () => page.evaluate(key => JSON.parse(localStorage.getItem(key) || '{}').preferredGeometry, storageKey)).toEqual({ x: 230, y: 48, width: 980, height: 820 })
  })

  test('creates in a movable, resizable and dockable window and protects its draft', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    let dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    await expect(dialog).toHaveAttribute('data-window-mode', 'floating')
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)

    await page.getByRole('button', { name: 'Nueva tarea' }).click()
    dialog = page.getByRole('dialog', { name: 'Crear una tarea' })
    const beforeMove = await dialog.boundingBox()
    const header = dialog.getByRole('heading', { name: 'Crear una tarea' }).locator('..').locator('..')
    const headerBox = await header.boundingBox()
    await page.mouse.move(headerBox!.x + 350, headerBox!.y + 28)
    await page.mouse.down()
    await page.mouse.move(headerBox!.x + 410, headerBox!.y + 62, { steps: 8 })
    await page.mouse.up()
    const afterMove = await dialog.boundingBox()
    expect(afterMove!.x).toBeGreaterThan(beforeMove!.x + 30)

    const resize = dialog.locator('[data-task-window-resize="se"]')
    const resizeBox = await resize.boundingBox()
    const beforeResize = await dialog.boundingBox()
    await page.mouse.move(resizeBox!.x + 2, resizeBox!.y + 2)
    await page.mouse.down()
    await page.mouse.move(resizeBox!.x + 42, resizeBox!.y + 32, { steps: 6 })
    await page.mouse.up()
    const afterResize = await dialog.boundingBox()
    expect(afterResize!.width).toBeGreaterThan(beforeResize!.width + 20)

    await dialog.getByRole('button', { name: 'Maximizar' }).click()
    await expect(dialog).toHaveAttribute('data-window-mode', 'maximized')
    await dialog.getByRole('button', { name: 'Restaurar' }).click()
    await expect(dialog).toHaveAttribute('data-window-mode', 'floating')
    await dialog.getByRole('button', { name: 'Acoplar a la derecha' }).click()
    await expect(dialog).toHaveAttribute('data-window-mode', 'docked')
    await dialog.getByRole('button', { name: 'Ventana flotante' }).click()

    await dialog.getByRole('button', { name: /Bandeja general/ }).click()
    const listSearch = page.getByRole('listbox', { name: 'Seleccionar lista' }).getByPlaceholder('Buscar listas…')
    await listSearch.fill('carpeta')
    await page.getByRole('option', { name: /Lista de carpeta/ }).click()
    await expect(dialog.getByRole('button', { name: /Lista de carpeta/ })).toBeVisible()

    const title = dialog.getByPlaceholder('¿Qué hay que lograr?')
    await title.fill('Tarea creada desde ventana profesional')
    await page.keyboard.press('Escape')
    const confirm = page.getByRole('alertdialog')
    await expect(confirm).toContainText('¿Descartar el borrador?')
    await confirm.getByRole('button', { name: 'Continuar editando' }).click()
    await expect(title).toHaveValue('Tarea creada desde ventana profesional')
    await dialog.getByRole('button', { name: 'Crear tarea' }).click()
    await expect.poll(() => mock.createWrites.length).toBe(1)
    expect(mock.createWrites[0]).toMatchObject({ title: 'Tarea creada desde ventana profesional', list_id: 'list-folder' })
  })

  test('removes the shared browser product without hiding web push settings', async ({ page }) => {
    await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await expect(page.getByRole('link', { name: 'Navegador', exact: true })).toHaveCount(0)
    await expect(page.locator('a[href="/dashboard/browser"]')).toHaveCount(0)
  })

  test('uses a professional archive confirmation and starts retention only from explicit deletion', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()
    await page.locator('[data-task-detail-window]').getByTitle('Mover a Papelera', { exact: true }).click()
    const dialog = page.getByRole('alertdialog', { name: 'Mover tarea a Papelera' })
    await expect(dialog).toContainText('Completar una tarea nunca la envía aquí')
    await dialog.getByRole('button', { name: 'Mover a Papelera' }).click()
    await expect.poll(() => mock.trashWrites.filter(write => write.path === '/api/tasks/task-refinement').length).toBe(1)
    expect(mock.trashWrites.find(write => write.path === '/api/tasks/task-refinement')?.body).toMatchObject({ version: 1 })
    expect(mock.trashWrites.find(write => write.path === '/api/tasks/task-refinement')?.body).not.toHaveProperty('completed_at')
  })

  test('recommends Archive for Ernesto, sends no DELETE and reconciles the local plus WebSocket result', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    mock.addClosedHistoryList()
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    const ernesto = page.locator('[data-task-hierarchy-list="list-ernesto"]')
    await expect(ernesto).toBeVisible()
    await ernesto.click()
    await expect(page.getByRole('heading', { name: 'Ernesto', exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Opciones de la lista Ernesto' }).click()
    await expect(page.getByRole('button', { name: 'Archivar como histórico' })).toBeVisible()

    await page.getByRole('button', { name: 'Eliminar…', exact: true }).click()
    let dialog = page.getByRole('alertdialog', { name: 'Eliminar lista' })
    await expect(dialog.getByRole('region', { name: 'Contenido afectado' })).toContainText('0 abiertas · 31 completadas · 0 canceladas')
    await dialog.getByRole('textbox', { name: 'Nombre para confirmar' }).fill('Ernesto')
    await expect(dialog.getByRole('button', { name: 'Mover todo a Papelera' })).toBeDisabled()
    await dialog.getByRole('button', { name: 'Cancelar' }).click()
    expect(mock.containerLifecycleWrites).toHaveLength(0)

    await page.getByRole('button', { name: 'Archivar como histórico' }).click()
    dialog = page.getByRole('alertdialog', { name: 'Archivar lista' })
    await dialog.getByRole('button', { name: 'Archivar como histórico' }).click()

    await expect.poll(() => mock.containerLifecycleWrites.filter(write => write.path === '/api/tasks/lists/list-ernesto/archive').length).toBe(1)
    expect(mock.containerLifecycleWrites.filter(write => write.method === 'DELETE' || write.path.endsWith('/remove'))).toHaveLength(0)
    await expect(ernesto).toHaveCount(0)
    await expect(page.getByRole('heading', { name: 'Todo en General' })).toBeVisible()

    expect(mock.emitTaskEvent({ action: 'list_archived', list_id: 'list-ernesto', operation_id: 'remote-replay' })).toBe(true)
    await page.waitForTimeout(350)
    await expect(ernesto).toHaveCount(0)

    await page.getByRole('button', { name: 'Archivo', exact: true }).click()
    await expect(page.getByText('Ernesto', { exact: true })).toBeVisible()
    await expect(page.getByText('31 completadas', { exact: false })).toBeVisible()
  })

  test('trashes an empty nested list once and falls back to the Entorno at 375 px', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 375, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)

    await page.getByRole('button', { name: 'Abrir navegación de Clarin Work' }).click()
    const nested = page.locator('[data-task-hierarchy-list="list-folder"]')
    await expect(nested).toBeVisible()
    await nested.click()
    await expect(page.getByRole('heading', { name: 'Lista de carpeta' })).toBeVisible()
    await page.getByRole('button', { name: 'Abrir navegación de Clarin Work' }).click()
    await page.getByRole('button', { name: 'Opciones de la lista Lista de carpeta' }).click()
    await page.getByRole('button', { name: 'Eliminar…', exact: true }).click()

    const dialog = page.getByRole('alertdialog', { name: 'Eliminar lista' })
    const confirm = dialog.getByRole('button', { name: 'Mover todo a Papelera' })
    await expect(confirm).toBeDisabled()
    await dialog.getByRole('textbox', { name: 'Nombre para confirmar' }).fill('Lista de carpeta')
    await confirm.click()

    await expect.poll(() => mock.containerLifecycleWrites.length).toBe(1)
    expect(mock.containerLifecycleWrites[0]).toMatchObject({
      path: '/api/tasks/lists/list-folder/remove', method: 'POST',
      body: { mode: 'trash_all', confirmation_name: 'Lista de carpeta', preview_token: 'preview-list-folder' },
    })
    await expect(nested).toHaveCount(0)
    await page.getByRole('button', { name: 'Cerrar navegación de Clarin Work' }).click()
    await expect(page.getByRole('heading', { name: 'Todo en General' })).toBeVisible()
  })

  test('opens historical Archive in read-only mode and requests every task surface explicitly', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Archivo', exact: true }).click()

    await expect(page.getByText('Histórico · solo lectura', { exact: true }).first()).toBeVisible()
    await expect(page.getByRole('button', { name: /Nueva tarea/i })).toHaveCount(0)
    await page.getByText('Preparar propuesta profesional', { exact: true }).click()

    await expect.poll(() => new Set(mock.historicalReads.map(read => read.split('?')[0]))).toEqual(new Set([
      '/api/tasks/environments/env-work/hierarchy',
      '/api/tasks/task-refinement',
      '/api/tasks/task-refinement/children',
      '/api/tasks/task-refinement/comments',
      '/api/tasks/task-refinement/activity',
      '/api/tasks/task-refinement/attachments',
      '/api/tasks/task-refinement/dependencies',
    ]))
    await expect(page.getByRole('button', { name: /Enviar comentario/i })).toHaveCount(0)
  })

  test('manages safe retention, restoration and exact-name permanent deletion', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1398, height: 760 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByTitle('Papelera').click()
    await expect(page.getByText('Solo una acción explícita de “Mover a Papelera” inicia la retención.')).toBeVisible()
    await expect(page.getByText('30 días de retención')).toBeVisible()
    await page.getByRole('button', { name: 'Nunca' }).click()
    await expect.poll(() => mock.trashWrites.some(write => write.path === '/api/tasks/trash-policy' && write.body.retention_days === null)).toBeTruthy()
    await page.getByRole('button', { name: '30 días' }).click()

    await page.getByRole('button', { name: /Estructuras/ }).click()
    await expect(page.getByText('Lista archivada', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: 'Eliminar permanentemente' }).click()
    const dialog = page.getByRole('alertdialog', { name: 'Eliminar lista permanentemente' })
    const input = dialog.getByRole('textbox')
    await input.fill('Lista equivocada')
    await expect(dialog.getByRole('button', { name: 'Eliminar permanentemente' })).toBeDisabled()
    await input.fill('Lista archivada')
    await dialog.getByRole('button', { name: 'Eliminar permanentemente' }).click()
    await expect.poll(() => mock.trashWrites.some(write => write.path === '/api/tasks/lists/list-trash/purge' && write.body.confirmation_name === 'Lista archivada')).toBeTruthy()
  })

  test('quick task actions keep ownership grants explicit and save dates from the same row', async ({ page }) => {
    const mock = await installWorkspaceMock(page, { calendarItems: true })
    mock.requireNextBulkParticipantGrant()
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.goto(`${baseURL}/dashboard/tasks`)
    const row = page.locator('[data-task-list-row="task-refinement"]')
    await expect(row).toBeVisible({ timeout: 30_000 })
    await row.getByRole('button', { name: 'Prioridad: Media' }).click()
    await page.getByRole('option', { name: /Urgente/ }).click()
    await expect(row.getByRole('button', { name: 'Prioridad: Urgente' })).toBeVisible()
    await expect.poll(() => mock.taskWrites.length).toBe(1)
    expect(mock.taskWrites[0]).toMatchObject({ priority: 'urgent', version: 1 })

    await row.getByRole('button', { name: /^Responsable de/ }).click()
    await page.getByRole('option', { name: /Ana Analista/ }).click()
    const confirm = page.getByRole('button', { name: 'Conceder Editar y guardar' })
    await expect(confirm).toBeVisible()
    expect(mock.bulkUpdates).toHaveLength(1)
    expect(mock.bulkUpdates[0]).toMatchObject({ property: 'assigned_to', value: 'user-analyst', confirm_grants: false })
    await confirm.click()
    await expect(row.getByRole('button', { name: /^Responsable de .*Ana Analista/ })).toBeVisible()
    expect(mock.bulkUpdates).toHaveLength(2)
    expect(mock.bulkUpdates[1]).toMatchObject({ confirm_grants: true })

    await row.getByRole('button', { name: /^Fechas de/ }).click()
    const panel = page.locator('[data-task-inline-dates]')
    await panel.getByRole('textbox', { name: 'Fecha de entrega', exact: true }).fill('24/08/2026')
    expect(mock.taskWrites).toHaveLength(1)
    await panel.getByRole('button', { name: 'Aplicar' }).click()
    await expect(panel).toHaveCount(0)
    expect(mock.taskWrites).toHaveLength(2)
    expect(mock.taskWrites[1]).toMatchObject({ start_at: '2026-08-22T13:00:00.000Z', due_at: '2026-08-24T14:00:00.000Z', is_all_day: false, version: 3 })
    await expect(page.locator('[data-task-detail-window]')).toHaveCount(0)
  })

  test('quick task creation chooses a real list and reveals the new task without duplicate writes', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    const add = page.getByRole('button', { name: 'Agregar tarea', exact: true })
    await expect(add).toBeVisible({ timeout: 30_000 })
    await page.keyboard.press('/')
    await page.locator('#task-search').fill('acta')
    await expect(page.getByText('No hay tareas para esta vista.')).toBeVisible()
    await add.click()
    const composer = page.locator('[data-task-inline-create]')
    const title = composer.getByRole('textbox', { name: 'Nombre de la tarea' })
    await title.fill('Revisar acta semanal')
    await title.press('Enter')
    await expect(composer.getByRole('button', { name: 'Crear', exact: true })).toBeDisabled()
    expect(mock.createWrites).toHaveLength(0)
    await composer.getByRole('button', { name: /Selecciona una lista/ }).click()
    await page.getByRole('option', { name: /Trabajo principal/ }).click()
    const release = mock.holdNextCreate()
    try {
      await title.press('Enter')
      await expect.poll(() => mock.createWrites.length).toBe(1)
      await expect(title).toBeDisabled()
      await expect(composer.getByRole('button', { name: 'Crear', exact: true })).toBeDisabled()
      await page.keyboard.press('Enter')
    } finally {
      release()
    }
    const created = page.locator('[data-task-list-row^="task-created-"]')
    await expect(created).toHaveCount(1)
    await expect(page.locator('#task-search')).toHaveValue('acta')
    await expect(created).toContainText('Revisar acta semanal')
    await expect(created).toHaveAttribute('data-task-recent', 'true')
    expect(mock.createWrites).toHaveLength(1)
    expect(mock.createWrites[0]).toMatchObject({ title: 'Revisar acta semanal', list_id: 'list-work', status_id: 'status-todo', assigned_to: 'user-owner' })
    await expect(page.locator('[data-task-editor-modal]')).toHaveCount(0)
    await expect(composer).toHaveCount(0)
  })

  test('quick task responses never populate another list or erase its draft', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const { source, inbox } = quickTaskLists(page)
    const add = page.getByRole('button', { name: 'Agregar tarea', exact: true })
    const title = page.locator('[data-task-inline-create]').getByRole('textbox', { name: 'Nombre de la tarea' })
    const created = page.locator('[data-task-list-row^="task-created-"]')
    await source.click()
    await expect(page.getByRole('heading', { name: 'Trabajo principal' })).toBeVisible()
    await expect(page.locator('[data-task-list-row="task-refinement"]')).toBeVisible()
    const release = mock.holdNextCreate()
    await add.click()
    await title.fill('Solo para Trabajo principal')
    await title.press('Enter')
    await expect.poll(() => mock.createWrites.length).toBe(1)
    await inbox.click()
    await expect(page.getByRole('heading', { name: 'Bandeja general' })).toBeVisible()
    await expect(page.locator('[data-task-list-row="task-refinement"]')).toHaveCount(0)
    await add.click()
    await title.fill('Borrador de bandeja')
    const response = page.waitForResponse(result =>
      new URL(result.url()).pathname === '/api/tasks' && result.request().method() === 'POST')
    release()
    await (await response).finished()
    await expect(title).toHaveValue('Borrador de bandeja')
    await expect(created).toHaveCount(0)
    await page.getByRole('button', { name: 'Nueva tarea', exact: true }).click()
    const editor = page.getByRole('dialog', { name: 'Crear una tarea' })
    await expect(editor).toBeVisible()
    await editor.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await expect(title).toHaveValue('Borrador de bandeja')
    await expect(created).toHaveCount(0)
    await source.click()
    await expect(created).toHaveCount(1)
    await expect(created).toContainText('Solo para Trabajo principal')
    await expect(title).toHaveCount(0)
    await inbox.click()
    await expect(title).toHaveValue('Borrador de bandeja')
    await expect(created).toHaveCount(0)
    expect(mock.createWrites).toHaveLength(1)
    expect(mock.createWrites[0].list_id).toBe('list-work')
  })

  test('quick task drafts in the same board column stay bound to their own lists', async ({ page }, testInfo) => {
    const mock = await installWorkspaceMock(page)
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const { source, inbox } = quickTaskLists(page)
    await source.click()
    await page.getByRole('button', { name: 'Tablero' }).click()
    const column = page.locator('section[data-task-column-id="status-todo"]')
    const add = column.getByRole('button', { name: 'Agregar tarea' })
    const title = column.getByPlaceholder('Nombre de la tarea…')
    await add.click()
    await title.fill('Primera lista')
    await page.getByRole('button', { name: 'Nueva tarea', exact: true }).click()
    const editor = page.getByRole('dialog', { name: 'Crear una tarea' })
    await editor.getByRole('button', { name: 'Acoplar a la derecha' }).click()
    await expect(editor).toHaveAttribute('data-window-mode', 'docked')
    const fullTitle = editor.getByPlaceholder('¿Qué hay que lograr?')
    await fullTitle.fill('Borrador de ventana acoplada')
    await expect(column.getByRole('button', { name: 'Abrir formulario completo' })).toHaveCount(0)
    await expect(column.getByTitle('Crear tarea con todos los campos')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await page.getByRole('alertdialog').getByRole('button', { name: 'Continuar editando' }).click()
    await expect(fullTitle).toHaveValue('Borrador de ventana acoplada')
    await page.screenshot({ path: testInfo.outputPath('tablero-borrador-acoplado.png'), animations: 'disabled' })
    await editor.getByRole('button', { name: 'Cancelar', exact: true }).click()
    await page.getByRole('alertdialog').getByRole('button', { name: 'Descartar', exact: true }).click()
    await expect(title).toHaveValue('Primera lista')
    expect(mock.createWrites).toHaveLength(0)
    await inbox.click()
    await expect(title).toHaveCount(0)
    await add.click()
    await expect(title).toHaveValue('')
    await title.fill('Segunda lista')
    await source.click()
    await expect(title).toHaveValue('Primera lista')
    await title.press('Enter')
    await expect.poll(() => mock.createWrites.length).toBe(1)
    await expect(column.getByText('Primera lista', { exact: true })).toHaveCount(1)
    await inbox.click()
    await expect(title).toHaveValue('Segunda lista')
    expect(mock.createWrites[0]).toMatchObject({ title: 'Primera lista', list_id: 'list-work', status_id: 'status-todo' })
  })

  test('quick task calendar and summary keep seven touchable days and compact metrics at 320px', async ({ page }, testInfo) => {
    const mock = await installWorkspaceMock(page, { calendarItems: true, summaryTotal: 150 })
    await page.clock.setFixedTime(new Date('2026-08-22T12:00:00.000Z'))
    await page.setViewportSize({ width: 320, height: 700 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Calendario', exact: true }).click()
    const calendar = page.locator('[data-task-calendar]')
    const day = calendar.getByRole('button', { name: /^Ver 2 elementos del 22 de/ })
    await expect(day).toHaveAttribute('data-calendar-month-day', '2026-08-22')
    await expect.poll(() => calendar.locator('[data-calendar-scroll]').evaluate(scroll => {
      const days = Array.from(scroll.querySelectorAll('[data-calendar-month-day]'))
      return scroll.scrollWidth <= scroll.clientWidth + 1 && days.length === 42 && days.every(cell => {
        const rect = cell.getBoundingClientRect()
        return rect.left >= 0 && rect.right <= innerWidth + 0.5 && rect.width >= 44 && rect.height >= 44
      })
    })).toBe(true)
    const monthScreenshot = testInfo.outputPath('calendario-mensual-320.png')
    await page.screenshot({ path: monthScreenshot, animations: 'disabled' })
    await testInfo.attach('Calendario mensual a 320 px', { path: monthScreenshot, contentType: 'image/png' })
    await day.press('End')
    await expect(calendar.locator('[data-calendar-month-day="2026-08-23"]')).toBeFocused()
    await page.keyboard.press('ArrowLeft')
    await expect(day).toBeFocused()
    await page.keyboard.press('Enter')
    const agenda = page.getByRole('dialog', { name: /Agenda del 22 de/ })
    await expect(agenda).toBeFocused()
    await page.keyboard.press('Shift+Tab')
    await expect(agenda.getByRole('button', { name: 'Crear en este día' })).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('dialog', { name: 'Crear en este horario' })).toContainText('22 de agosto')
    await page.keyboard.press('Escape')
    await expect(day).toBeFocused()
    expect(mock.createWrites).toHaveLength(0)
    expect(mock.eventWrites).toHaveLength(0)

    await selectAdvancedWorkspaceView(page, 'Resumen')
    const summary = page.getByRole('region', { name: 'Resumen de tareas' })
    const metrics = summary.getByLabel('Indicadores de tareas')
    await expect(metrics).toContainText('150')
    await expect(metrics).toContainText('35%')
    await expect(summary.getByRole('heading', { name: 'Distribución por estado' })).toBeInViewport()
    expect(await metrics.evaluate(el => {
      const rects = Array.from(el.children, item => item.getBoundingClientRect())
      return rects.length === 5 && rects[0].top === rects[1].top && rects[2].top === rects[3].top
        && rects[4].width > rects[0].width && el.clientHeight < 250
    })).toBe(true)
    expect(await summary.evaluate(el => el.scrollWidth <= el.clientWidth + 1)).toBe(true)
    const summaryScreenshot = testInfo.outputPath('resumen-de-tareas-320.png')
    await page.screenshot({ path: summaryScreenshot, animations: 'disabled' })
    await testInfo.attach('Resumen de tareas a 320 px', { path: summaryScreenshot, contentType: 'image/png' })
    await summary.press('End')
    await expect(summary.getByRole('heading', { name: 'Tareas completadas' })).toBeInViewport()
  })

  test('quick task shortcuts keep search and advanced fields independent at mobile widths', async ({ page }) => {
    const mock = await installWorkspaceMock(page, { subtasks: true })
    await page.setViewportSize({ width: 320, height: 720 })
    await page.goto(`${baseURL}/dashboard/tasks`)
    const row = page.locator('[data-task-list-row="task-refinement"]')
    await expect(row).toBeVisible({ timeout: 30_000 })
    await expect(row.getByRole('button', { name: 'Prioridad: Media' })).toBeVisible()
    await expect(row.getByRole('button', { name: /^Responsable de/ })).toBeVisible()
    await expect(row.getByRole('button', { name: /^Fechas de/ })).toBeVisible()
    const viewButtons = page.getByRole('group', { name: 'Vistas de tareas' }).getByRole('button')
    await expect(viewButtons).toHaveCount(4)
    await expect.poll(() => viewButtons.evaluateAll(nodes => Math.min(...nodes.map(node => node.getBoundingClientRect().width)))).toBeGreaterThanOrEqual(44)
    await page.keyboard.press('/')
    const search = page.locator('#task-search')
    await expect(search).toBeFocused()
    await search.press('n')
    await expect(search).toHaveValue('n')
    await expect(page.locator('[data-task-editor-modal]')).toHaveCount(0)
    await page.getByRole('button', { name: 'Limpiar búsqueda' }).click()
    await page.keyboard.press('n')
    const editor = page.locator('[data-task-editor-modal]')
    await expect(editor).toBeVisible()
    await expect(editor.locator('[data-task-advanced]')).not.toHaveAttribute('open', '')
    await editor.getByText('Opciones avanzadas', { exact: true }).click()
    await expect(editor.getByRole('spinbutton', { name: 'Porcentaje manual' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(1)
    expect(mock.createWrites).toHaveLength(0)
  })

  test('quick task board priority changes keep the card in place and do not open a second window', async ({ page }) => {
    const mock = await installWorkspaceMock(page)
    await page.goto(`${baseURL}/dashboard/tasks`)
    await page.getByRole('button', { name: 'Tablero', exact: true }).click()
    const card = page.locator('[data-task-board-card="task-refinement"]')
    await card.getByRole('button', { name: 'Prioridad: Media' }).click()
    await page.getByRole('option', { name: /Urgente/ }).click()
    await expect(card.getByRole('button', { name: 'Prioridad: Urgente' })).toBeVisible()
    await expect.poll(() => mock.taskWrites.length).toBe(1)
    expect(mock.taskWrites[0]).toMatchObject({ priority: 'urgent', version: 1 })
    await expect(page.locator('[data-task-detail-window]')).toHaveCount(0)
    await expect(page.locator('[data-task-bulk-actions]')).toHaveCount(0)
  })
})
