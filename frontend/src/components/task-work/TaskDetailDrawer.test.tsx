import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import type { Task, TaskAttachment, TaskComment } from '@/types/task'
import TaskDetailDrawer from './TaskDetailDrawer'
import { TASK_DESCRIPTION_AUTOSAVE_DELAY_MS } from './taskDescriptionAutosave'

const apiMocks = vi.hoisted(() => ({
  get: vi.fn(),
  delete: vi.fn(),
  patch: vi.fn(),
  post: vi.fn(),
  put: vi.fn(),
  upload: vi.fn(),
  subscribe: vi.fn((_listener: (raw: unknown) => void) => () => {}),
}))
const accessPanelMocks = vi.hoisted(() => ({
  callbacks: new Map<string, (changed?: Task, operationID?: string) => void>(),
}))

vi.mock('@/lib/api', () => ({
  apiDelete: apiMocks.delete,
  apiGet: apiMocks.get,
  apiPatch: apiMocks.patch,
  apiPost: apiMocks.post,
  apiPut: apiMocks.put,
  apiUpload: apiMocks.upload,
  subscribeWebSocket: apiMocks.subscribe,
}))

vi.mock('./TaskAttachmentViewer', () => ({ default: ({ attachment }: { attachment: TaskAttachment }) => <div role="dialog" aria-label={`Vista ${attachment.filename}`} /> }))

vi.mock('./TaskAccessPanel', () => ({
  default: ({ task: panelTask, onChanged }: { task: Task; onChanged: (changed?: Task, operationID?: string) => void }) => {
    accessPanelMocks.callbacks.set(panelTask.id, onChanged)
    return null
  },
}))

vi.mock('./useTaskDetailWindow', () => ({
  default: () => ({
    beginDrag: vi.fn(),
    beginResize: vi.fn(),
    effectiveMode: 'docked',
    isMobile: false,
    isModal: false,
    panelStyle: { inset: '0 0 0 auto', width: '880px' },
    resetGeometry: vi.fn(),
    setMode: vi.fn(),
    toggleMaximized: vi.fn(),
  }),
}))

const task = {
  id: 'task-1',
  account_id: 'account-1',
  created_by: 'user-1',
  assigned_to: 'user-1',
  title: 'Preparar guardias',
  description: 'Coordinar el equipo.',
  priority: 'medium',
  status_id: 'status-1',
  status_detail: { id: 'status-1', workflow_id: 'workflow-1', name: 'Por hacer', category: 'not_started', color: '#64748B', sort_order: 0 },
  list_id: 'list-1',
  list_name: 'Seguridad',
  version: 1,
  subtask_count: 0,
  subtask_done: 0,
  progress_mode: 'manual',
  progress: 0,
  collaborator_ids: [],
  created_at: '2026-09-05T09:00:00.000Z',
  updated_at: '2026-09-05T10:00:00.000Z',
  permissions: { can_view: true, can_comment: true, can_edit: true, can_delete: true, can_administer: true },
} as unknown as Task

const missingEnvironmentAccess = {
  success: false,
  status: 422,
  error: 'Solicita acceso al Entorno para la persona seleccionada.',
  data: { code: 'participant_environment_access_required' },
}

function mockTaskDetailAPI(tasks: Task[], children: Record<string, Task[]> = {}, comments: Record<string, TaskComment[]> = {}) {
  apiMocks.get.mockImplementation(async (endpoint: string) => {
    const taskMatch = endpoint.match(/^\/api\/tasks\/([^/?]+)$/)
    if (taskMatch) return { success: true, data: { task: tasks.find(item => item.id === taskMatch[1]) } }
    const childrenMatch = endpoint.match(/^\/api\/tasks\/([^/]+)\/children$/)
    if (childrenMatch) return { success: true, data: { tasks: children[childrenMatch[1]] || [] } }
    const commentsMatch = endpoint.match(/^\/api\/tasks\/([^/]+)\/comments\?/)
    if (commentsMatch) {
      const items = comments[commentsMatch[1]] || []
      return { success: true, data: { comments: items, has_more: false, next_offset: items.length } }
    }
    if (endpoint.endsWith('/activity')) return { success: true, data: { activity: [] } }
    if (endpoint.endsWith('/attachments')) return { success: true, data: { attachments: [] } }
    if (endpoint.endsWith('/dependencies')) return { success: true, data: { dependencies: [] } }
    return { success: false, error: `Unexpected endpoint ${endpoint}` }
  })
  apiMocks.put.mockImplementation(async (_endpoint: string, body: Record<string, unknown>) => ({
    success: true,
    data: {
      task: {
        ...tasks[0],
        ...body,
        version: Number(tasks[0]?.version || 0) + 1,
        progress: body.progress_mode === 'automatic' ? 0 : body.manual_progress ?? tasks[0]?.progress,
      },
      operation_id: 'operation-1',
    },
  }))
}

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(complete => { resolve = complete })
  return { promise, resolve }
}

function attachment(id: string, taskID: string, filename: string): TaskAttachment {
  return {
    id,
    account_id: 'account-1',
    task_id: taskID,
    media_asset_id: `asset-${id}`,
    filename,
    content_type: 'image/png',
    media_type: 'image',
    size_bytes: 128,
    url: `/api/media/${id}`,
    created_at: '2026-08-24T00:00:00.000Z',
  }
}

function canonicalComment(body: string, overrides: Partial<TaskComment> = {}): TaskComment {
  const now = new Date().toISOString()
  return {
    id: 'comment-1',
    account_id: 'account-1',
    task_id: task.id,
    author_id: 'user-1',
    author_name: 'Usuario',
    body,
    created_at: now,
    updated_at: now,
    mentions: [],
    attachments: [],
    can_edit: true,
    can_delete: true,
    ...overrides,
  }
}

describe('TaskDetailDrawer simplified full-editor access', () => {
  it('autosaves one complete pair after a typed delivery and does not write partial years', async () => {
    mockTaskDetailAPI([task])
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    const date = screen.getByRole('textbox', { name: 'Fecha de entrega' })
    fireEvent.change(date, { target: { value: '29/02/202' } }); fireEvent.keyDown(date, { key: 'Enter' })
    expect(apiMocks.put).not.toHaveBeenCalled()
    fireEvent.change(date, { target: { value: '29/02/2028' } }); fireEvent.keyDown(date, { key: 'Enter' }); fireEvent.blur(date)
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledTimes(1))
    expect(apiMocks.put).toHaveBeenCalledWith('/api/tasks/task-1', expect.objectContaining({ start_at: '', due_at: new Date('2028-02-29T23:59').toISOString(), is_all_day: true }))
  })

  it('preserves a partially written date when a newer task snapshot arrives', async () => {
    mockTaskDetailAPI([task])
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    const date = screen.getByRole('textbox', { name: 'Fecha de entrega' })
    fireEvent.change(date, { target: { value: '29/02/202' } })
    const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
    await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, version: 2, due_at: '2030-06-30T18:00:00.000Z' } } }))
    expect(date).toHaveValue('29/02/202')
    expect(apiMocks.put).not.toHaveBeenCalled()
  })

  it('can discard an invalid date and close after edit permission is revoked without saving', async () => {
    mockTaskDetailAPI([task])
    const onClose = vi.fn(), confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const props = { taskId: task.id, allTasks: [task], users: [], lists: [], folders: [], workflows: [], onClose, onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    render(<TaskDetailDrawer {...props} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.change(screen.getByRole('textbox', { name: 'Fecha de entrega' }), { target: { value: '31/04/2028' } })
    const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
    await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, version: 2, permissions: { ...task.permissions!, can_edit: false, can_administer: false } } } }))
    expect(screen.getByRole('textbox', { name: 'Fecha de entrega' })).toBeDisabled()
    fireEvent.click(screen.getByTitle('Cerrar'))
    expect(confirm).toHaveBeenCalledTimes(1); expect(onClose).not.toHaveBeenCalled()
    confirm.mockReturnValue(true)
    fireEvent.click(screen.getByTitle('Cerrar'))
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
    expect(apiMocks.put).not.toHaveBeenCalled()
    confirm.mockRestore()
  })

  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
    HTMLElement.prototype.scrollTo = vi.fn()
    HTMLElement.prototype.scrollIntoView = vi.fn()
  })

  afterEach(() => {
    cleanup()
    vi.clearAllMocks()
    accessPanelMocks.callbacks.clear()
    apiMocks.subscribe.mockImplementation((_listener: (raw: unknown) => void) => () => {})
  })

  describe('first collaborator with an omitted empty collection', () => {
    const actor = { id: 'user-2', username: 'ana', display_name: 'Ana Torres', role: 'Usuario' }
    const collaborator = { user_id: actor.id, username: actor.username, display_name: actor.display_name, created_at: task.created_at }
    const requiresGrant = { success: false, status: 409, data: { code: 'access_change_confirmation_required', affected_user_ids: [actor.id] } }

    async function openDetail(original: Task = task) {
      mockTaskDetailAPI([original])
      const changed = vi.fn()
      render(<TaskDetailDrawer taskId={task.id} allTasks={[original]} users={[actor]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={changed} onDeleted={vi.fn(() => true)} />)
      await screen.findByDisplayValue(task.title)
      return changed
    }
    async function add() {
      fireEvent.click(screen.getByRole('button', { name: 'Añadir colaborador' }))
      fireEvent.click(await screen.findByRole('option', { name: /Ana Torres/ }))
    }

    it('removes the collaborator preview and keeps the server guidance without a grant or retry', async () => {
      const changed = await openDetail()
      apiMocks.put.mockResolvedValueOnce(missingEnvironmentAccess)
      await add()
      expect(await screen.findByRole('alert')).toHaveTextContent(missingEnvironmentAccess.error)
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: /Reintentar/i })).not.toBeInTheDocument()
      expect(screen.queryByText(/Guardado automáticamente/)).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Quitar a Ana Torres' })).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Añadir colaborador' })).toBeEnabled()
      expect(apiMocks.put).toHaveBeenCalledTimes(1)
      expect(changed).not.toHaveBeenCalled()
    })

    it('asks again if another user revises the task before the owner grant is applied', async () => {
      const changed = await openDetail({ ...task, assigned_to_name: 'Responsable inicial' })
      apiMocks.put.mockResolvedValueOnce(requiresGrant).mockResolvedValueOnce(requiresGrant)
      fireEvent.click(screen.getByRole('button', { name: 'Responsable inicial' }))
      fireEvent.click(await screen.findByRole('option', { name: /Ana Torres/ }))
      await screen.findByRole('alertdialog')
      const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
      await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, version: 2 } } }))
      fireEvent.click(screen.getByRole('button', { name: 'Conceder Editar y guardar' }))
      await screen.findByRole('alertdialog')
      expect(apiMocks.put.mock.calls[1][1]).toMatchObject({ assigned_to: actor.id, version: 2, confirm_grants: false })
      expect(changed).not.toHaveBeenCalled()
    })

    it('keeps the existing owner if the participant loses environment access before confirmation', async () => {
      const changed = await openDetail({ ...task, assigned_to_name: 'Responsable inicial' })
      apiMocks.put.mockResolvedValueOnce(requiresGrant).mockResolvedValueOnce(missingEnvironmentAccess)
      fireEvent.click(screen.getByRole('button', { name: 'Responsable inicial' }))
      fireEvent.click(await screen.findByRole('option', { name: /Ana Torres/ }))
      fireEvent.click(await screen.findByRole('button', { name: 'Conceder Editar y guardar' }))
      expect(await screen.findByRole('alert')).toHaveTextContent(missingEnvironmentAccess.error)
      expect(screen.getByRole('button', { name: 'Responsable inicial' })).toBeEnabled()
      expect(screen.queryByRole('button', { name: /Reintentar/i })).not.toBeInTheDocument()
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
      expect(apiMocks.put.mock.calls.map(([, body]) => body.confirm_grants)).toEqual([false, true])
      expect(changed).not.toHaveBeenCalled()
    })

    it.each([
      { status: 422, code: 'invalid_task_access' },
      { status: 503, code: missingEnvironmentAccess.data.code },
    ])('retains the existing retry for other responses ($status, $code)', async ({ status, code }) => {
      await openDetail()
      apiMocks.put.mockResolvedValueOnce({ success: false, status, error: 'Otro error', data: { code } })
      await add()
      expect(await screen.findByRole('button', { name: 'Reintentar' })).toBeVisible()
      expect(screen.getByRole('button', { name: 'No se pudo guardar · Reintentar' })).toBeVisible()
    })

    it('restores the empty list on cancellation and resends only after an explicit grant', async () => {
      const changed = await openDetail()
      apiMocks.put.mockResolvedValueOnce(requiresGrant).mockResolvedValueOnce(requiresGrant)
      await add()
      const dialogue = await screen.findByRole('alertdialog')
      fireEvent.click(within(dialogue).getByRole('button', { name: 'Cancelar' }))
      expect(changed).not.toHaveBeenCalled()
      expect(screen.queryByRole('button', { name: 'Quitar a Ana Torres' })).not.toBeInTheDocument()
      expect(apiMocks.put).toHaveBeenCalledTimes(1)
      await add()
      await screen.findByRole('alertdialog')
      apiMocks.put.mockResolvedValueOnce({ success: true, data: { task: { ...task, version: 2 }, collaborators: [collaborator] } })
      fireEvent.click(screen.getByRole('button', { name: 'Conceder Editar y guardar' }))
      await waitFor(() => expect(changed).toHaveBeenCalledOnce())
      expect(apiMocks.put.mock.calls.map(([, body]) => body.confirm_grants)).toEqual([false, false, true])
      expect(apiMocks.put.mock.calls[2][1].user_ids).toEqual([actor.id])
      expect(screen.getByRole('button', { name: 'Quitar a Ana Torres' })).toBeVisible()
    })

    it('does not carry grant approval into a different task revision', async () => {
      const changed = await openDetail()
      apiMocks.put.mockResolvedValueOnce(requiresGrant).mockResolvedValueOnce(requiresGrant)
      await add()
      await screen.findByRole('alertdialog')
      const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
      await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, version: 2 } } }))
      fireEvent.click(screen.getByRole('button', { name: 'Conceder Editar y guardar' }))
      await screen.findByRole('alertdialog')
      expect(apiMocks.put.mock.calls[1][1]).toMatchObject({ user_ids: [actor.id], version: 2, confirm_grants: false })
      expect(changed).not.toHaveBeenCalled()
    })

    it('keeps pending feedback separate from a newer version on failure', async () => {
      const changed = await openDetail()
      const response = deferred<unknown>()
      apiMocks.put.mockImplementationOnce(() => response.promise)
      await add()
      expect(screen.getByRole('button', { name: 'Quitar a Ana Torres' })).toBeDisabled()
      const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
      await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, title: 'Revisión posterior', version: 2 } } }))
      await act(async () => response.resolve({ success: false, status: 503, error: 'Sin red' }))
      expect(screen.queryByRole('button', { name: 'Quitar a Ana Torres' })).not.toBeInTheDocument()
      expect(screen.getByDisplayValue('Revisión posterior')).toBeVisible()
      expect(changed).not.toHaveBeenCalled()
    })

    it('distinguishes a partial update from a remote removal of the last collaborator', async () => {
      await openDetail({ ...task, collaborators: [collaborator] })
      const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
      await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...task, version: 2 } } }))
      expect(screen.getByRole('button', { name: 'Quitar a Ana Torres' })).toBeVisible()
      await act(async () => listener({ event: 'task_update', data: { action: 'collaborators_updated', task: { ...task, version: 3 }, collaborators: [] } }))
      expect(screen.queryByRole('button', { name: 'Quitar a Ana Torres' })).not.toBeInTheDocument()
    })
  })

  it('removes the redundant properties action and keeps one accessible pencil entry', async () => {
    mockTaskDetailAPI([task])
    const onEdit = vi.fn()
    render(<TaskDetailDrawer
      taskId={task.id}
      inFlowDocked
      allTasks={[task]}
      users={[]}
      lists={[]}
      folders={[]}
      workflows={[]}
      onClose={vi.fn()}
      onEdit={onEdit}
      onOpenTask={vi.fn()}
      onCreateSubtask={vi.fn()}
      onChanged={vi.fn()}
      onDeleted={vi.fn(() => true)}
    />)

    await screen.findByDisplayValue(task.title)
    expect(screen.getByRole('complementary', { name: 'Detalle de tarea' })).toHaveAttribute('data-backdrop-mode', 'docked')
    expect(screen.getByText('Propiedades')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Buscar tarea predecesora' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Añadir dependencia' })).toBeDisabled()
    expect(screen.queryByText('Más opciones')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Crear con detalles' })).toBeInTheDocument()
    const fullEditorButtons = screen.getAllByRole('button', { name: 'Editar todas las propiedades' })
    expect(fullEditorButtons).toHaveLength(1)
    expect(fullEditorButtons[0]).toHaveAttribute('title', 'Editar todas las propiedades')

    fireEvent.click(fullEditorButtons[0])
    await waitFor(() => expect(onEdit).toHaveBeenCalledTimes(1))
    expect(onEdit).toHaveBeenCalledWith(expect.objectContaining({ id: task.id }))
  })

  it('shows title changes as pending and saving before the canonical response confirms them', async () => {
    mockTaskDetailAPI([task])
    const write = deferred<{ success: boolean; data: { task: Task; operation_id: string } }>()
    apiMocks.put.mockReturnValue(write.promise)
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const title = await screen.findByRole('textbox', { name: 'Título de la tarea' })
    expect(screen.getByText(/Guardado automáticamente/)).toBeInTheDocument()
    fireEvent.change(title, { target: { value: 'Guardias confirmadas' } })
    expect(screen.getByText('Cambios pendientes')).toBeInTheDocument()

    fireEvent.blur(title)
    expect(await screen.findByText('Guardando cambios…')).toBeInTheDocument()
    expect(screen.queryByText(/Guardado automáticamente/)).not.toBeInTheDocument()

    await act(async () => {
      write.resolve({
        success: true,
        data: {
          task: { ...task, title: 'Guardias confirmadas', version: 2, updated_at: new Date().toISOString() },
          operation_id: 'title-save',
        },
      })
      await write.promise
    })
    expect(await screen.findByText(/Guardado automáticamente/)).toBeInTheDocument()
  })

  it('retries only the failed title write from the global indicator', async () => {
    mockTaskDetailAPI([task])
    apiMocks.put
      .mockResolvedValueOnce({ success: false, status: 503, error: 'Servicio temporalmente no disponible' })
      .mockResolvedValueOnce({
        success: true,
        data: {
          task: { ...task, title: 'Título recuperado', version: 2, updated_at: new Date().toISOString() },
          operation_id: 'title-retry',
        },
      })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const title = await screen.findByRole('textbox', { name: 'Título de la tarea' })
    fireEvent.change(title, { target: { value: 'Título recuperado' } })
    fireEvent.blur(title)

    const retry = await screen.findByRole('button', { name: 'No se pudo guardar · Reintentar' })
    expect(apiMocks.put).toHaveBeenCalledTimes(1)
    fireEvent.click(retry)
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledTimes(2))
    expect(apiMocks.put).toHaveBeenLastCalledWith(`/api/tasks/${task.id}`, expect.objectContaining({ title: 'Título recuperado', version: 1 }))
    expect(await screen.findByText(/Guardado automáticamente/)).toBeInTheDocument()
  })

  it('uses read-only copy and repeats the indicator inside the expanded description editor', async () => {
    const readOnlyTask = {
      ...task,
      permissions: { ...task.permissions!, can_edit: false, can_delete: false, can_administer: false },
    }
    mockTaskDetailAPI([readOnlyTask])
    render(<TaskDetailDrawer taskId={readOnlyTask.id} allTasks={[readOnlyTask]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(readOnlyTask.title)
    expect(screen.getByText(/Actualizado ·/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Expandir descripción' }))
    const expanded = screen.getByRole('dialog', { name: 'Editor ampliado de descripción' })
    expect(within(expanded).getByText(/Actualizado ·/)).toBeInTheDocument()
  })

  it('shows the complete comment publish cycle and confirms the canonical comment timestamp', async () => {
    mockTaskDetailAPI([task])
    const write = deferred<{ success: boolean; data: { comment: TaskComment } }>()
    apiMocks.post.mockReturnValue(write.promise)
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    const composer = screen.getByPlaceholderText('Escribe un comentario…')
    fireEvent.change(composer, { target: { value: 'Confirmar guardia' } })
    expect(screen.getByText('Comentario sin publicar')).toBeInTheDocument()

    fireEvent.click(screen.getByTitle('Publicar comentario (Ctrl/⌘ + Enter)'))
    expect(await screen.findByText('Publicando comentario…')).toBeInTheDocument()
    expect(composer).toHaveAttribute('readonly')
    expect(screen.getByTitle('Adjuntar archivo')).toBeDisabled()
    expect(apiMocks.post).toHaveBeenCalledWith(`/api/tasks/${task.id}/comments`, {
      body: 'Confirmar guardia',
      mentioned_user_ids: [],
      attachment_ids: [],
    })

    await act(async () => {
      write.resolve({ success: true, data: { comment: canonicalComment('Confirmar guardia') } })
      await write.promise
    })
    expect(await screen.findByText('Guardado automáticamente · ahora')).toBeInTheDocument()
    expect(composer).toHaveValue('')
  })

  it('hydrates the global timestamp from the newest canonical comment', async () => {
    const recentComment = canonicalComment('Comentario ya publicado')
    mockTaskDetailAPI([task], {}, { [task.id]: [recentComment] })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(task.title)
    expect(await screen.findByText('Guardado automáticamente · ahora')).toBeInTheDocument()
  })

  it('keeps an in-flight comment status isolated to its owning task', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const write = deferred<{ success: boolean; data: { comment: TaskComment } }>()
    apiMocks.post.mockReturnValue(write.promise)
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)

    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    fireEvent.change(screen.getByPlaceholderText('Escribe un comentario…'), { target: { value: 'Publicación exclusiva de A' } })
    fireEvent.click(screen.getByTitle('Publicar comentario (Ctrl/⌘ + Enter)'))
    expect(await screen.findByText('Publicando comentario…')).toBeInTheDocument()

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    expect(screen.queryByText('Publicando comentario…')).not.toBeInTheDocument()

    view.rerender(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    expect(await screen.findByText('Publicando comentario…')).toBeInTheDocument()
    await act(async () => {
      write.resolve({ success: true, data: { comment: canonicalComment('Publicación exclusiva de A') } })
      await write.promise
    })
    expect(await screen.findByText('Guardado automáticamente · ahora')).toBeInTheDocument()
  })

  it('preserves a failed comment and retries only its exact publication', async () => {
    mockTaskDetailAPI([task])
    apiMocks.post
      .mockResolvedValueOnce({ success: false, status: 503, error: 'Servicio de comentarios no disponible' })
      .mockResolvedValueOnce({ success: false, status: 503, error: 'Servicio todavía no disponible' })
      .mockResolvedValueOnce({ success: true, data: { comment: canonicalComment('Comentario actualizado') } })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    const composer = screen.getByPlaceholderText('Escribe un comentario…')
    fireEvent.change(composer, { target: { value: 'Comentario recuperable' } })
    fireEvent.click(screen.getByTitle('Publicar comentario (Ctrl/⌘ + Enter)'))

    const retry = await screen.findByRole('button', { name: 'No se pudo publicar · Reintentar' })
    expect(composer).toHaveValue('Comentario recuperable')
    fireEvent.click(retry)
    await waitFor(() => expect(apiMocks.post).toHaveBeenCalledTimes(2))
    expect(apiMocks.post.mock.calls).toEqual([
      [`/api/tasks/${task.id}/comments`, { body: 'Comentario recuperable', mentioned_user_ids: [], attachment_ids: [] }],
      [`/api/tasks/${task.id}/comments`, { body: 'Comentario recuperable', mentioned_user_ids: [], attachment_ids: [] }],
    ])
    expect(await screen.findByRole('button', { name: 'No se pudo publicar · Reintentar' })).toBeInTheDocument()
    fireEvent.change(composer, { target: { value: 'Comentario actualizado' } })
    expect(screen.getByText('Comentario sin publicar')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'No se pudo publicar · Reintentar' })).not.toBeInTheDocument()
    fireEvent.click(screen.getByTitle('Publicar comentario (Ctrl/⌘ + Enter)'))
    await waitFor(() => expect(apiMocks.post).toHaveBeenCalledTimes(3))
    expect(apiMocks.post).toHaveBeenLastCalledWith(`/api/tasks/${task.id}/comments`, {
      body: 'Comentario actualizado',
      mentioned_user_ids: [],
      attachment_ids: [],
    })
    expect(await screen.findByText('Guardado automáticamente · ahora')).toBeInTheDocument()
    expect(composer).toHaveValue('')
  })

  it('uses Updated after a commenter-only user publishes successfully', async () => {
    const commentOnlyTask = {
      ...task,
      permissions: { ...task.permissions!, can_edit: false, can_delete: false, can_administer: false, can_comment: true },
    }
    mockTaskDetailAPI([commentOnlyTask])
    apiMocks.post.mockResolvedValue({ success: true, data: { comment: canonicalComment('Participación', { task_id: commentOnlyTask.id }) } })
    render(<TaskDetailDrawer taskId={commentOnlyTask.id} allTasks={[commentOnlyTask]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(commentOnlyTask.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    const composer = screen.getByPlaceholderText('Escribe un comentario…')
    fireEvent.change(composer, { target: { value: 'Participación' } })
    expect(screen.getByText('Comentario sin publicar')).toBeInTheDocument()
    fireEvent.keyDown(composer, { key: 'Enter', ctrlKey: true })
    expect(await screen.findByText('Actualizado · ahora')).toBeInTheDocument()
  })

  it('uses one date-range field and completes through the preferred done status', async () => {
    const doneStatus = { ...task.status_detail!, id: 'status-done', name: 'Finalizada', category: 'done' as const, sort_order: 2, is_default: true }
    mockTaskDetailAPI([task])
    render(<TaskDetailDrawer
      taskId={task.id}
      allTasks={[task]}
      users={[{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }]}
      lists={[{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never]}
      folders={[]}
      workflows={[{ id: 'workflow-1', is_default: true, statuses: [task.status_detail!, doneStatus] } as never]}
      onClose={vi.fn()}
      onEdit={vi.fn()}
      onOpenTask={vi.fn()}
      onCreateSubtask={vi.fn()}
      onChanged={vi.fn()}
      onDeleted={vi.fn(() => true)}
    />)

    await screen.findByDisplayValue(task.title)
    expect(document.querySelectorAll('[data-task-date-range-field]')).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: /Fecha de entrega:/ }))
    expect(screen.getByRole('dialog', { name: 'Elegir Fecha de entrega' })).toBeInTheDocument()
    fireEvent.keyDown(window, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Elegir Fecha de entrega' })).not.toBeInTheDocument())
    expect(screen.getByRole('dialog', { name: 'Detalle de tarea' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Marcar como finalizada' }))

    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledWith('/api/tasks/task-1', expect.objectContaining({
      status_id: 'status-done',
      version: 1,
      operation_id: expect.any(String),
    })))
  })

  it('rolls back the child completion without a retry when its owner cannot see the environment', async () => {
    const child = { ...task, id: 'child-1', title: 'Verificar guardias', parent_task_id: task.id }
    const done = { ...task.status_detail!, id: 'status-done', name: 'Finalizada', category: 'done' as const, sort_order: 2 }
    mockTaskDetailAPI([task], { [task.id]: [child] })
    apiMocks.put.mockResolvedValueOnce(missingEnvironmentAccess)
    const onChanged = vi.fn()
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]}
      workflows={[{ id: 'workflow-1', is_default: true, statuses: [task.status_detail!, done] } as never]}
      onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={onChanged} onDeleted={vi.fn(() => true)} />)
    const row = (await screen.findByRole('button', { name: /Verificar guardias/ })).parentElement!
    fireEvent.click(within(row).getByRole('button', { name: 'Marcar como finalizada' }))
    expect(await screen.findByText(missingEnvironmentAccess.error)).toBeVisible()
    expect(screen.queryByRole('button', { name: /Reintentar/i })).not.toBeInTheDocument()
    expect(within(row).getByRole('button', { name: 'Marcar como finalizada' })).toBeEnabled()
    expect(onChanged).toHaveBeenLastCalledWith(child, expect.any(String))
    expect(apiMocks.put).toHaveBeenCalledTimes(1)
  })

  it('creates a real child with the selected quick fields and canonical reconciliation envelope', async () => {
    const child = { ...task, id: 'child-1', title: 'Confirmar cobertura', parent_task_id: task.id, version: 1 }
    mockTaskDetailAPI([task])
    apiMocks.post.mockResolvedValue({ success: true, data: { task: child, operation_id: 'child-operation', hierarchy_counts: { task_count: 2 } } })
    const onChanged = vi.fn()
    render(<TaskDetailDrawer
      taskId={task.id}
      allTasks={[task]}
      users={[{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }]}
      lists={[{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never]}
      folders={[]}
      workflows={[{ id: 'workflow-1', is_default: true, statuses: [{ ...task.status_detail!, is_default: true }] } as never]}
      onClose={vi.fn()}
      onEdit={vi.fn()}
      onOpenTask={vi.fn()}
      onCreateSubtask={vi.fn()}
      onChanged={onChanged}
      onDeleted={vi.fn(() => true)}
    />)

    const title = await screen.findByRole('textbox', { name: 'Nombre de la subtarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: 'Confirmar cobertura' } })
    const tomorrow = new Date()
    tomorrow.setDate(tomorrow.getDate() + 1)
    const dueAt = new Date(tomorrow.getFullYear(), tomorrow.getMonth(), tomorrow.getDate(), 23, 59, 0, 0).toISOString()
    fireEvent.change(screen.getByRole('textbox', { name: 'Fecha de entrega de la subtarea' }), { target: { value: `${tomorrow.getFullYear()}-${String(tomorrow.getMonth() + 1).padStart(2, '0')}-${String(tomorrow.getDate()).padStart(2, '0')}` } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))

    await waitFor(() => expect(apiMocks.post).toHaveBeenCalledWith('/api/tasks/task-1/children', expect.objectContaining({
      title: 'Confirmar cobertura',
      assigned_to: 'user-1',
      status_id: 'status-1',
      priority: 'medium',
      start_at: '',
      due_at: dueAt,
      is_all_day: true,
      operation_id: expect.any(String),
      confirm_grants: false,
    })))
    expect(onChanged).toHaveBeenCalledWith(child, 'child-operation', { task_count: 2 })
    expect(title).toHaveValue('')
  })

  it('unlocks the unchanged child draft when the server rejects access after a lost response', async () => {
    mockTaskDetailAPI([task])
    apiMocks.post.mockResolvedValueOnce({ success: false, status: 503 }).mockResolvedValueOnce(missingEnvironmentAccess)
    const onChanged = vi.fn()
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }]}
      lists={[{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never]} folders={[]}
      workflows={[{ id: 'workflow-1', is_default: true, statuses: [{ ...task.status_detail!, is_default: true }] } as never]}
      onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={onChanged} onDeleted={vi.fn(() => true)} />)
    const title = await screen.findByRole('textbox', { name: 'Nombre de la subtarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: 'Borrador con responsable' } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Reintentar creación' }))
    expect(await screen.findByText(missingEnvironmentAccess.error)).toBeVisible()
    expect(screen.queryByRole('button', { name: /Reintentar/i })).not.toBeInTheDocument()
    expect(title).toBeEnabled()
    expect(title).toHaveValue('Borrador con responsable')
    expect(apiMocks.post).toHaveBeenCalledTimes(2)
    expect(apiMocks.post.mock.calls[1][1]).toEqual(apiMocks.post.mock.calls[0][1])
    expect(onChanged).not.toHaveBeenCalled()
  })

  it('retains a quick-child operation per parent across a lost response and task navigation', async () => {
    const otherTask = { ...task, id: 'task-other', title: 'Otro padre' }
    const child = { ...task, id: 'child-once', title: 'Una sola subtarea', parent_task_id: task.id }
    mockTaskDetailAPI([task, otherTask])
    apiMocks.post
      .mockResolvedValueOnce({ success: false, status: 503, error: 'Respuesta perdida' })
      .mockResolvedValueOnce({ success: true, data: { task: child } })
    const common = {
      allTasks: [task, otherTask], users: [{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }],
      lists: [{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never], folders: [],
      workflows: [{ id: 'workflow-1', is_default: true, statuses: [{ ...task.status_detail!, is_default: true }] } as never],
      onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true),
    }
    const { rerender } = render(<TaskDetailDrawer {...common} taskId={task.id} />)
    const title = await screen.findByRole('textbox', { name: 'Nombre de la subtarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: child.title } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
    await screen.findByRole('button', { name: 'Reintentar creación' })
    const firstPayload = apiMocks.post.mock.calls[0][1]
    expect(title).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Cancelar subtarea' })).toBeDisabled()

    rerender(<TaskDetailDrawer {...common} taskId={otherTask.id} />)
    await screen.findByDisplayValue(otherTask.title)
    expect(screen.getByRole('textbox', { name: 'Nombre de la subtarea' })).not.toBeDisabled()
    rerender(<TaskDetailDrawer {...common} taskId={task.id} />)
    await screen.findByDisplayValue(task.title)
    expect(screen.getByRole('textbox', { name: 'Nombre de la subtarea' })).toHaveValue(child.title)
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar creación' }))
    await waitFor(() => expect(common.onChanged).toHaveBeenCalledWith(child, firstPayload.operation_id, undefined))
    expect(apiMocks.post).toHaveBeenNthCalledWith(2, '/api/tasks/task-1/children', firstPayload)
    expect(screen.getByRole('textbox', { name: 'Nombre de la subtarea' })).toHaveValue('')
  })

  it('keeps a parent count received before the child HTTP response and reconciles canonical progress', async () => {
    const parent = { ...task, progress_mode: 'automatic' as const }
    const child = { ...task, id: 'child-once', title: 'Subtarea confirmada', parent_task_id: task.id }
    mockTaskDetailAPI([parent])
    const creation = deferred<{ success: boolean; data: { task: Task } }>()
    const parentRead = deferred<{ success: boolean; data: { task: Task } }>()
    apiMocks.post.mockReturnValue(creation.promise)
    render(<TaskDetailDrawer taskId={parent.id} allTasks={[parent]} users={[{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }]} lists={[{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never]} folders={[]} workflows={[{ id: 'workflow-1', is_default: true, statuses: [{ ...task.status_detail!, is_default: true }] } as never]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    const title = await screen.findByRole('textbox', { name: 'Nombre de la subtarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: child.title } })
    fireEvent.click(screen.getByRole('button', { name: 'Guardar' }))
    await waitFor(() => expect(apiMocks.post).toHaveBeenCalledTimes(1))
    const listener = apiMocks.subscribe.mock.calls.at(-1)![0]
    await act(async () => listener({ event: 'task_update', data: { action: 'updated', task: { ...parent, version: 2, subtask_count: 1 } } }))
    expect(screen.getByText('0/1 subtareas')).toBeInTheDocument()
    const previousGet = apiMocks.get.getMockImplementation()!
    apiMocks.get.mockImplementation((endpoint: string, ...args: unknown[]) => endpoint === `/api/tasks/${parent.id}` ? parentRead.promise : previousGet(endpoint, ...args))
    await act(async () => {
      creation.resolve({ success: true, data: { task: child } })
      await creation.promise
    })
    expect(screen.getByText('0/1 subtareas')).toBeInTheDocument()
    expect(screen.queryByText('0/2 subtareas')).not.toBeInTheDocument()
    await act(async () => {
      parentRead.resolve({ success: true, data: { task: { ...parent, version: 3, subtask_count: 2, subtask_done: 1, progress: 50 } } })
      await parentRead.promise
    })
    expect(screen.getByText('1/2 subtareas')).toBeInTheDocument()
    expect(screen.getByText('50% calculado')).toBeInTheDocument()
  })

  it('uses the task workflow as truth when its list catalog is hidden', async () => {
    const unrelatedDone = { ...task.status_detail!, id: 'other-done', workflow_id: 'other-workflow', name: 'Finalizada ajena', category: 'done' as const, sort_order: 2 }
    const sharedTask = { ...task, status_detail: { ...task.status_detail!, workflow_id: 'shared-workflow' } }
    mockTaskDetailAPI([sharedTask])
    render(<TaskDetailDrawer taskId={sharedTask.id} allTasks={[sharedTask]} users={[]} lists={[]} folders={[]} workflows={[{ id: 'other-workflow', is_default: true, statuses: [unrelatedDone] } as never]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    await screen.findByDisplayValue(sharedTask.title)
    expect(screen.getByRole('button', { name: 'Marcar como finalizada' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: /Por hacer/i }))
    expect(screen.getByRole('listbox', { name: 'Seleccionar estado' })).not.toHaveTextContent('Finalizada ajena')
  })

  it('hydrates a direct-navigation child draft and resets it after the full editor succeeds', async () => {
    mockTaskDetailAPI([task])
    const commonProps = {
      taskId: task.id,
      allTasks: [] as Task[],
      users: [{ id: 'user-1', display_name: 'Usuario', username: 'usuario' }],
      lists: [{ id: 'list-1', workflow_id: 'workflow-1', name: 'Seguridad' } as never],
      folders: [],
      workflows: [{ id: 'workflow-1', is_default: true, statuses: [{ ...task.status_detail!, is_default: true }] } as never],
      onClose: vi.fn(),
      onEdit: vi.fn(),
      onOpenTask: vi.fn(),
      onCreateSubtask: vi.fn(),
      onChanged: vi.fn(),
      onDeleted: vi.fn(() => true),
    }
    const { rerender } = render(<TaskDetailDrawer {...commonProps} subtaskDraftResetToken={0} />)

    const title = await screen.findByRole('textbox', { name: 'Nombre de la subtarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: 'Borrador para editor completo' } })
    const composer = document.querySelector<HTMLElement>('[data-task-quick-subtask-composer]')!
    expect(within(composer).getByRole('button', { name: /Por hacer/i })).toBeInTheDocument()
    expect(within(composer).getByRole('button', { name: /Usuario/i })).toBeInTheDocument()

    rerender(<TaskDetailDrawer {...commonProps} subtaskDraftResetToken={1} />)
    await waitFor(() => expect(screen.getByRole('textbox', { name: 'Nombre de la subtarea' })).toHaveValue(''))
  })

  it('uses one validated manual percentage field and writes once on Enter or blur', async () => {
    mockTaskDetailAPI([{ ...task, manual_progress: 20, progress: 20 }])
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const input = await screen.findByRole('spinbutton', { name: 'Porcentaje manual' })
    expect(document.querySelector('input[type="range"]')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: '75%' })).not.toBeInTheDocument()

    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: '75' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    fireEvent.blur(input)
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledTimes(1))
    expect(apiMocks.put).toHaveBeenLastCalledWith('/api/tasks/task-1', expect.objectContaining({ progress_mode: 'manual', manual_progress: 75 }))

    fireEvent.change(input, { target: { value: '10.5' } })
    fireEvent.blur(input)
    expect(await screen.findByRole('alert')).toHaveTextContent('entero')
    expect(apiMocks.put).toHaveBeenCalledTimes(1)

    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: '99' } })
    fireEvent.keyDown(input, { key: 'Escape' })
    expect(input).toHaveValue(75)
    expect(apiMocks.put).toHaveBeenCalledTimes(1)
  })

  it('preserves manual progress through automatic mode and renders completed tasks at 100%', async () => {
    const manualTask = { ...task, manual_progress: 37, progress: 37 }
    mockTaskDetailAPI([manualTask])
    const view = render(<TaskDetailDrawer taskId={task.id} allTasks={[manualTask]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByRole('spinbutton', { name: 'Porcentaje manual' })

    fireEvent.click(screen.getByRole('button', { name: 'Automático' }))
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledWith('/api/tasks/task-1', expect.objectContaining({ progress_mode: 'automatic', manual_progress: 37 })))
    fireEvent.click(screen.getByRole('button', { name: 'Manual' }))
    expect(await screen.findByRole('spinbutton', { name: 'Porcentaje manual' })).toHaveValue(37)

    view.unmount()
    apiMocks.put.mockClear()
    const completed: Task = { ...task, manual_progress: 37, progress: 100, status: 'completed', status_detail: { ...task.status_detail!, category: 'done' as const } }
    mockTaskDetailAPI([completed])
    render(<TaskDetailDrawer taskId={task.id} allTasks={[completed]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    expect(await screen.findByText('100% completado')).toBeInTheDocument()
    expect(screen.queryByRole('spinbutton', { name: 'Porcentaje manual' })).not.toBeInTheDocument()
  })

  it('returns from a subtask to its parent on Escape, restores focus, then closes from the parent', async () => {
    const child = { ...task, id: 'task-child', title: 'Revisar materiales', parent_task_id: task.id }
    mockTaskDetailAPI([task, child], { [task.id]: [child] })
    const onClose = vi.fn()
    function Harness() {
      const [taskID, setTaskID] = useState(task.id)
      return <TaskDetailDrawer taskId={taskID} allTasks={[task, child]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={onClose} onEdit={vi.fn()} onOpenTask={setTaskID} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />
    }
    render(<Harness />)

    const childLink = await screen.findByRole('button', { name: /Revisar materiales/ })
    fireEvent.click(childLink)
    await screen.findByDisplayValue('Revisar materiales')
    const preventedEscape = new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })
    preventedEscape.preventDefault()
    window.dispatchEvent(preventedEscape)
    expect(screen.getByDisplayValue('Revisar materiales')).toBeInTheDocument()
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.keyDown(window, { key: 'Escape' })
    await screen.findByDisplayValue(task.title)
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: /Revisar materiales/ })))
    expect(onClose).not.toHaveBeenCalled()

    fireEvent.keyDown(window, { key: 'Escape' })
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('aborts the A read session and rejects its late payload after navigating to B', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 4 }
    const firstRead = deferred<{ success: boolean; data: { task: Task } }>()
    const secondRead = deferred<{ success: boolean; data: { task: Task } }>()
    const signals = new Map<string, AbortSignal | undefined>()
    apiMocks.get.mockImplementation((endpoint: string, options?: { signal?: AbortSignal }) => {
      const taskMatch = endpoint.match(/^\/api\/tasks\/([^/?]+)$/)
      if (taskMatch) {
        signals.set(taskMatch[1], options?.signal)
        return taskMatch[1] === task.id ? firstRead.promise : secondRead.promise
      }
      if (endpoint.endsWith('/children')) return Promise.resolve({ success: true, data: { tasks: [] } })
      if (endpoint.includes('/comments?')) return Promise.resolve({ success: true, data: { comments: [], has_more: false, next_offset: 0 } })
      if (endpoint.endsWith('/activity')) return Promise.resolve({ success: true, data: { activity: [] } })
      if (endpoint.endsWith('/attachments')) return Promise.resolve({ success: true, data: { attachments: [] } })
      if (endpoint.endsWith('/dependencies')) return Promise.resolve({ success: true, data: { dependencies: [] } })
      return Promise.resolve({ success: false, error: `Unexpected endpoint ${endpoint}` })
    })
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    expect(signals.get(task.id)?.aborted).toBe(true)

    await act(async () => { secondRead.resolve({ success: true, data: { task: { ...second, title: 'Segunda canónica' } } }); await Promise.resolve() })
    expect(screen.getByDisplayValue('Segunda canónica')).toBeInTheDocument()
    await act(async () => { firstRead.resolve({ success: true, data: { task: { ...task, title: 'A atrasada' } } }); await Promise.resolve() })
    expect(screen.getByDisplayValue('Segunda canónica')).toBeInTheDocument()
    expect(screen.queryByDisplayValue('A atrasada')).not.toBeInTheDocument()
  })

  it('keeps a late write failure and its title draft scoped to A while B is visible', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const write = deferred<{ success: boolean; error: string; status: number }>()
    apiMocks.put.mockReturnValue(write.promise)
    const onChanged = vi.fn()
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged, onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    const title = await screen.findByRole('textbox', { name: 'Título de la tarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: 'Borrador A' } })
    fireEvent.blur(title)
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledTimes(1))

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    await act(async () => { write.resolve({ success: false, error: 'Fallo tardío de A', status: 503 }); await Promise.resolve() })
    expect(screen.queryByText('Fallo tardío de A')).not.toBeInTheDocument()
    expect(screen.getByDisplayValue(second.title)).toBeInTheDocument()

    view.rerender(<TaskDetailDrawer taskId={task.id} {...common} />)
    expect(await screen.findByDisplayValue('Borrador A')).toBeInTheDocument()
    expect(await screen.findByText('Fallo tardío de A')).toBeInTheDocument()
    expect(onChanged).not.toHaveBeenCalled()
  })

  it('reconciles a successful late write for A without replacing the visible task B', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const write = deferred<{ success: boolean; data: { task: Task; operation_id: string } }>()
    apiMocks.put.mockReturnValue(write.promise)
    const onChanged = vi.fn()
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged, onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    const title = await screen.findByRole('textbox', { name: 'Título de la tarea' })
    fireEvent.focus(title)
    fireEvent.change(title, { target: { value: 'A guardada' } })
    fireEvent.blur(title)
    await waitFor(() => expect(apiMocks.put).toHaveBeenCalledTimes(1))

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    await act(async () => {
      write.resolve({ success: true, data: { task: { ...task, title: 'A guardada', version: 2 }, operation_id: 'write-A' } })
      await Promise.resolve()
    })

    expect(screen.getByDisplayValue(second.title)).toBeInTheDocument()
    expect(screen.queryByDisplayValue('A guardada')).not.toBeInTheDocument()
    expect(onChanged).toHaveBeenCalledWith(expect.objectContaining({ id: task.id, title: 'A guardada', version: 2 }), 'write-A', undefined)

    view.rerender(<TaskDetailDrawer taskId={task.id} {...common} />)
    expect(await screen.findByDisplayValue('A guardada')).toBeInTheDocument()
    expect(screen.queryByText(/No se pudo guardar/)).not.toBeInTheDocument()
  })

  it('rejects an auxiliary A attachment refresh after navigating A → B → A', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    const fresh = attachment('attachment-fresh', task.id, 'vigente.png')
    const staleRefresh = deferred<{ success: boolean; data: { attachments: TaskAttachment[] } }>()
    let deferNextARefresh = false
    let initialARead = true
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation((listener: (raw: unknown) => void) => {
      socketListener = listener
      return () => {}
    })
    apiMocks.get.mockImplementation((endpoint: string) => {
      const taskMatch = endpoint.match(/^\/api\/tasks\/([^/?]+)$/)
      if (taskMatch) return Promise.resolve({ success: true, data: { task: taskMatch[1] === task.id ? task : second } })
      if (endpoint.endsWith('/children')) return Promise.resolve({ success: true, data: { tasks: [] } })
      if (endpoint.includes('/comments?')) return Promise.resolve({ success: true, data: { comments: [], has_more: false, next_offset: 0 } })
      if (endpoint.endsWith('/activity')) return Promise.resolve({ success: true, data: { activity: [] } })
      if (endpoint.endsWith('/dependencies')) return Promise.resolve({ success: true, data: { dependencies: [] } })
      if (endpoint === `/api/tasks/${task.id}/attachments`) {
        if (deferNextARefresh) {
          deferNextARefresh = false
          return staleRefresh.promise
        }
        if (initialARead) {
          initialARead = false
          return Promise.resolve({ success: true, data: { attachments: [] } })
        }
        return Promise.resolve({ success: true, data: { attachments: [fresh] } })
      }
      if (endpoint === `/api/tasks/${second.id}/attachments`) return Promise.resolve({ success: true, data: { attachments: [] } })
      return Promise.resolve({ success: false, error: `Unexpected endpoint ${endpoint}` })
    })
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)

    deferNextARefresh = true
    act(() => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id } }))
    await waitFor(() => expect(deferNextARefresh).toBe(false))

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    view.rerender(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByText('vigente.png')

    await act(async () => {
      staleRefresh.resolve({ success: true, data: { attachments: [] } })
      await Promise.resolve()
    })
    expect(screen.getByText('vigente.png')).toBeInTheDocument()
  })

  it('keeps every file in a multi-upload bound to A after B becomes active', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const firstUpload = deferred<{ success: boolean; data: { attachment: TaskAttachment } }>()
    apiMocks.upload
      .mockReturnValueOnce(firstUpload.promise)
      .mockResolvedValueOnce({ success: true, data: { attachment: attachment('attachment-2', task.id, 'dos.png') } })
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    const input = document.querySelector<HTMLInputElement>('input[type="file"][multiple]')!
    const first = new File(['one'], 'uno.png', { type: 'image/png' })
    const secondFile = new File(['two'], 'dos.png', { type: 'image/png' })
    fireEvent.change(input, { target: { files: [first, secondFile] } })
    await waitFor(() => expect(apiMocks.upload).toHaveBeenCalledTimes(1))

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    await act(async () => {
      firstUpload.resolve({ success: true, data: { attachment: attachment('attachment-1', task.id, 'uno.png') } })
      await Promise.resolve()
    })
    await waitFor(() => expect(apiMocks.upload).toHaveBeenCalledTimes(2))
    expect(apiMocks.upload.mock.calls.map(call => call[0])).toEqual([
      `/api/tasks/${task.id}/attachments/upload`,
      `/api/tasks/${task.id}/attachments/upload`,
    ])
    expect(screen.getByDisplayValue(second.title)).toBeInTheDocument()
  })

  it('restores a late comment attachment only in the A draft', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const uploadResult = deferred<{ success: boolean; data: { attachment: TaskAttachment } }>()
    apiMocks.upload.mockReturnValue(uploadResult.promise)
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    const attachButton = screen.getByTitle('Adjuntar archivo')
    const input = attachButton.parentElement?.querySelector<HTMLInputElement>('input[type="file"]')
    expect(input).toBeTruthy()
    fireEvent.change(input!, { target: { files: [new File(['draft'], 'borrador.png', { type: 'image/png' })] } })
    await waitFor(() => expect(apiMocks.upload).toHaveBeenCalledTimes(1))

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    await act(async () => {
      uploadResult.resolve({ success: true, data: { attachment: attachment('attachment-draft', task.id, 'borrador.png') } })
      await uploadResult.promise
      await Promise.resolve()
      await Promise.resolve()
    })
    expect(screen.queryByRole('button', { name: /^borrador\.png/ })).not.toBeInTheDocument()

    view.rerender(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    expect(await screen.findByRole('button', { name: /^borrador\.png/ })).toBeInTheDocument()
  })

  it('stores a late TaskAccessPanel result for A without replacing visible B', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', version: 2 }
    mockTaskDetailAPI([task, second])
    const onChanged = vi.fn()
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged, onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    await screen.findByDisplayValue(task.title)
    const lateAChange = accessPanelMocks.callbacks.get(task.id)
    expect(lateAChange).toBeTypeOf('function')

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    await screen.findByDisplayValue(second.title)
    act(() => lateAChange?.({ ...task, title: 'A acceso tardío', version: 3 }, 'access-A'))

    expect(screen.getByDisplayValue(second.title)).toBeInTheDocument()
    expect(screen.queryByDisplayValue('A acceso tardío')).not.toBeInTheDocument()
    expect(onChanged).toHaveBeenCalledWith(expect.objectContaining({ id: task.id, title: 'A acceso tardío' }), 'access-A')
  })

  it('keeps Enter multiline and saves the description immediately with Ctrl/Command+Enter', async () => {
    mockTaskDetailAPI([task])
    apiMocks.patch.mockImplementation(async (endpoint: string, body: Record<string, unknown>) => ({
      success: true,
      data: {
        current: { description: String(body.description || ''), version: 2 },
        operation_id: 'description-operation',
      },
    }))
    const onChanged = vi.fn()
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={onChanged} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    description.focus()
    fireEvent.change(description, { target: { value: 'Primera línea\nSegunda línea' } })
    expect(screen.getByText('Cambios pendientes')).toBeInTheDocument()
    fireEvent.keyDown(description, { key: 'Enter' })
    expect(apiMocks.patch).not.toHaveBeenCalled()

    fireEvent.keyDown(description, { key: 'Enter', ctrlKey: true })
    await waitFor(() => expect(apiMocks.patch).toHaveBeenCalledWith('/api/tasks/task-1/description', {
      description: 'Primera línea\nSegunda línea',
      version: 1,
      operation_id: expect.any(String),
    }))
    expect(description).toHaveFocus()
    await screen.findByText(/Guardado automáticamente/)
    expect(onChanged).toHaveBeenCalledWith(expect.objectContaining({ id: task.id, description: 'Primera línea\nSegunda línea', version: 2 }), 'description-operation')
  })

  it.each([true, false])('honors Listo when autosave starts during the click (success=%s)', async success => {
    mockTaskDetailAPI([task])
    const write = deferred<unknown>()
    apiMocks.patch.mockReturnValueOnce(write.promise)
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const inline = await screen.findByDisplayValue(task.description)
    fireEvent.click(screen.getByRole('button', { name: 'Expandir descripción' }))
    const editor = screen.getByRole('dialog', { name: 'Editor ampliado de descripción' })
    const input = within(editor).getByRole('textbox')
    const done = within(editor).getByRole('button', { name: 'Listo' })
    const description = 'Descripción en proceso de guardado'
    vi.useFakeTimers()
    try {
      fireEvent.change(input, { target: { value: description } })
      fireEvent.pointerDown(done)
      await act(async () => { await vi.advanceTimersByTimeAsync(TASK_DESCRIPTION_AUTOSAVE_DELAY_MS) })
    } finally {
      vi.useRealTimers()
    }
    expect(apiMocks.patch).toHaveBeenCalledTimes(1)
    fireEvent.pointerUp(done)
    fireEvent.click(done)
    expect(editor).toBeInTheDocument()
    await act(async () => {
      write.resolve(success
        ? { success, data: { current: { description, version: 2 }, operation_id: 'description-autosave' } }
        : { success, error: 'No pudimos guardar la descripción.' })
      await write.promise
    })
    expect(apiMocks.patch).toHaveBeenCalledTimes(1)
    expect(inline).toHaveValue(description)
    if (success) {
      expect(editor).not.toBeInTheDocument()
    } else {
      expect(within(editor).getByRole('alert')).toHaveTextContent('No pudimos guardar la descripción.')
      expect(input).toHaveValue(description)
      expect(done).toBeEnabled()
      apiMocks.patch.mockResolvedValueOnce({ success: true, data: { current: { description, version: 2 }, operation_id: 'description-retry' } })
      fireEvent.click(within(editor).getByRole('button', { name: /^Reintentar$/ }))
      await waitFor(() => expect(within(editor).queryByRole('alert')).not.toBeInTheDocument())
      fireEvent.click(done)
      await waitFor(() => expect(editor).not.toBeInTheDocument())
      expect(apiMocks.patch).toHaveBeenCalledTimes(2)
    }
  })

  it('flushes A against its own endpoint when navigation switches immediately to B', async () => {
    const second = { ...task, id: 'task-2', title: 'Segunda tarea', description: 'Descripción B', version: 4 }
    mockTaskDetailAPI([task, second])
    apiMocks.patch.mockImplementation(async (endpoint: string, body: Record<string, unknown>) => ({
      success: true,
      data: {
        current: {
          description: String(body.description || ''),
          version: endpoint.includes(task.id) ? 2 : 5,
        },
        operation_id: 'description-switch',
      },
    }))
    const common = { allTasks: [task, second], users: [], lists: [], folders: [], workflows: [], onClose: vi.fn(), onEdit: vi.fn(), onOpenTask: vi.fn(), onCreateSubtask: vi.fn(), onChanged: vi.fn(), onDeleted: vi.fn(() => true) }
    const view = render(<TaskDetailDrawer taskId={task.id} {...common} />)
    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Borrador exclusivo de A' } })

    view.rerender(<TaskDetailDrawer taskId={second.id} {...common} />)
    expect(await screen.findByDisplayValue(second.description)).toBeInTheDocument()
    await waitFor(() => expect(apiMocks.patch).toHaveBeenCalledWith(`/api/tasks/${task.id}/description`, expect.objectContaining({
      description: 'Borrador exclusivo de A',
      version: 1,
    })))
    expect(screen.getByDisplayValue(second.description)).toBeInTheDocument()
    expect(screen.queryByDisplayValue('Borrador exclusivo de A')).not.toBeInTheDocument()
  })

  it('keeps a local draft and exposes a conflict when the canonical task read arrives late', async () => {
    const taskRead = deferred<{ success: boolean; data: { task: Task } }>()
    apiMocks.get.mockImplementation((endpoint: string) => {
      if (endpoint === `/api/tasks/${task.id}`) return taskRead.promise
      if (endpoint.endsWith('/children')) return Promise.resolve({ success: true, data: { tasks: [] } })
      if (endpoint.includes('/comments?')) return Promise.resolve({ success: true, data: { comments: [], has_more: false, next_offset: 0 } })
      if (endpoint.endsWith('/activity')) return Promise.resolve({ success: true, data: { activity: [] } })
      if (endpoint.endsWith('/attachments')) return Promise.resolve({ success: true, data: { attachments: [] } })
      if (endpoint.endsWith('/dependencies')) return Promise.resolve({ success: true, data: { dependencies: [] } })
      return Promise.resolve({ success: false, error: `Unexpected endpoint ${endpoint}` })
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Borrador local antes de la lectura' } })
    await act(async () => {
      taskRead.resolve({ success: true, data: { task: { ...task, description: 'Descripción remota más nueva', version: 2 } } })
      await taskRead.promise
    })

    expect(await screen.findByText('La descripción cambió en otra sesión.')).toBeInTheDocument()
    expect(description).toHaveValue('Borrador local antes de la lectura')
    fireEvent.keyDown(description, { key: 'Enter', ctrlKey: true })
    await act(async () => { await Promise.resolve() })
    expect(apiMocks.patch).not.toHaveBeenCalled()
  })

  it('starts persisting a dirty description when the drawer unmounts before autosave', async () => {
    mockTaskDetailAPI([task])
    apiMocks.patch.mockImplementation(async (_endpoint: string, body: Record<string, unknown>) => ({
      success: true,
      data: {
        current: { description: String(body.description || ''), version: 2 },
        operation_id: 'description-unmount',
      },
    }))
    const view = render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Persistir al navegar' } })
    view.unmount()

    await waitFor(() => expect(apiMocks.patch).toHaveBeenCalledWith(`/api/tasks/${task.id}/description`, expect.objectContaining({
      description: 'Persistir al navegar',
      version: 1,
    })))
  })

  it('flushes a dirty description before closing and stays open until persistence succeeds', async () => {
    mockTaskDetailAPI([task])
    const write = deferred<{ success: boolean; data: { current: { description: string; version: number }; operation_id: string } }>()
    apiMocks.patch.mockReturnValue(write.promise)
    const onClose = vi.fn()
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={onClose} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Guardar antes de cerrar' } })
    fireEvent.click(screen.getByTitle('Cerrar'))
    await waitFor(() => expect(apiMocks.patch).toHaveBeenCalledWith(`/api/tasks/${task.id}/description`, expect.objectContaining({ description: 'Guardar antes de cerrar' })))
    expect(onClose).not.toHaveBeenCalled()

    await act(async () => {
      write.resolve({ success: true, data: { current: { description: 'Guardar antes de cerrar', version: 2 }, operation_id: 'description-close' } })
      await write.promise
    })
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1))
  })

  it('keeps the local draft on 409 and retries it with the received canonical version', async () => {
    mockTaskDetailAPI([task])
    apiMocks.patch
      .mockResolvedValueOnce({
        success: false,
        status: 409,
        error: 'La descripción cambió en otra sesión',
        data: {
          code: 'version_conflict',
          current: { description: 'Versión remota', version: 7, updated_at: '2026-08-25T12:00:00Z' },
        },
      })
      .mockImplementationOnce(async (_endpoint: string, body: Record<string, unknown>) => ({
        success: true,
        data: { current: { description: String(body.description || ''), version: 8 }, operation_id: 'description-retry' },
      }))
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Mi versión local' } })
    fireEvent.keyDown(description, { key: 'Enter', metaKey: true })

    expect(await screen.findByText('La descripción cambió en otra sesión.')).toBeInTheDocument()
    expect(description).toHaveValue('Mi versión local')
    fireEvent.click(screen.getByRole('button', { name: 'Conservar mi versión' }))
    await waitFor(() => expect(apiMocks.patch).toHaveBeenLastCalledWith(`/api/tasks/${task.id}/description`, expect.objectContaining({
      description: 'Mi versión local',
      version: 7,
    })))
    await screen.findByText(/Guardado automáticamente/)
  })

  it('applies a clean realtime description and turns a newer remote edit into a decision when local text is dirty', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => {
      socketListener = listener
      return () => {}
    })
    mockTaskDetailAPI([task])
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    act(() => socketListener?.({ event: 'task_update', data: { action: 'description_updated', task_id: task.id, description: 'Remota limpia', version: 2, updated_at: '2026-08-25T12:00:00Z' } }))
    await waitFor(() => expect(description).toHaveValue('Remota limpia'))

    fireEvent.change(description, { target: { value: 'Edición local pendiente' } })
    act(() => socketListener?.({ event: 'task_update', data: { action: 'description_updated', task_id: task.id, description: 'Remota más nueva', version: 3, updated_at: '2026-08-25T12:01:00Z' } }))
    expect(await screen.findByText('La descripción cambió en otra sesión.')).toBeInTheDocument()
    expect(description).toHaveValue('Edición local pendiente')

    fireEvent.click(screen.getByRole('button', { name: 'Usar versión recibida' }))
    await waitFor(() => expect(description).toHaveValue('Remota más nueva'))
    expect(apiMocks.patch).not.toHaveBeenCalled()
  })

  it('keeps a newer realtime conflict when an older local HTTP success finishes afterward', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => {
      socketListener = listener
      return () => {}
    })
    mockTaskDetailAPI([task])
    const write = deferred<{ success: boolean; data: { current: { description: string; version: number }; operation_id: string } }>()
    apiMocks.patch.mockReturnValue(write.promise)
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)

    const description = await screen.findByDisplayValue(task.description)
    fireEvent.change(description, { target: { value: 'Guardado local en vuelo' } })
    fireEvent.keyDown(description, { key: 'Enter', ctrlKey: true })
    await waitFor(() => expect(apiMocks.patch).toHaveBeenCalledTimes(1))

    act(() => socketListener?.({ event: 'task_update', data: { action: 'description_updated', task_id: task.id, description: 'Remota versión 3', version: 3, updated_at: '2026-08-25T12:03:00Z' } }))
    expect(await screen.findByText('La descripción cambió en otra sesión.')).toBeInTheDocument()
    expect(description).toHaveValue('Guardado local en vuelo')

    await act(async () => {
      write.resolve({ success: true, data: { current: { description: 'Guardado local en vuelo', version: 2 }, operation_id: 'older-http' } })
      await write.promise
    })
    await waitFor(() => expect(screen.getByText('La descripción cambió en otra sesión.')).toBeInTheDocument())
    expect(description).toHaveValue('Guardado local en vuelo')
    fireEvent.click(screen.getByRole('button', { name: 'Usar versión recibida' }))
    await waitFor(() => expect(description).toHaveValue('Remota versión 3'))
  })
  it('reconciles storage comment media without clearing its text or the composer', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    const restored = attachment('comment-file', task.id, 'recuperado.png')
    const comments: Record<string, TaskComment[]> = { [task.id]: [canonicalComment('Comentario conservado')] }
    mockTaskDetailAPI([task], {}, comments)
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    const composer = screen.getByPlaceholderText('Escribe un comentario…')
    fireEvent.change(composer, { target: { value: 'Mi borrador sigue aquí' } })
    comments[task.id] = [canonicalComment('Comentario conservado', { attachments: [restored] })]
    act(() => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id, attachment_id: restored.id, attachment_scope: 'comment', origin: 'storage' } }))
    expect(await screen.findByText('recuperado.png')).toBeInTheDocument()
    comments[task.id] = [canonicalComment('Comentario conservado')]
    act(() => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: restored.id, attachment_scope: 'comment', origin: 'storage' } }))
    await waitFor(() => expect(screen.queryByText('recuperado.png')).not.toBeInTheDocument())
    expect(screen.getByPlaceholderText('Escribe un comentario…')).toHaveValue('Mi borrador sigue aquí')
    expect(screen.getByText('Comentario conservado')).toBeInTheDocument()
    expect(apiMocks.post).not.toHaveBeenCalled()
  })

  it('restores media in a previously loaded older comment through bounded canonical pages', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    let oldAttachment: TaskAttachment[] = []
    apiMocks.get.mockImplementation(async endpoint => {
      if (String(endpoint).includes('/comments?')) {
        return String(endpoint).includes('offset=100')
          ? { success: true, data: { comments: [canonicalComment('Comentario antiguo', { id: 'old', created_at: '2026-01-01T00:00:00Z', attachments: oldAttachment })], has_more: false, next_offset: 101 } }
          : { success: true, data: { comments: [canonicalComment('Comentario reciente')], has_more: true, next_offset: 100 } }
      }
      return baseGet(endpoint)
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cargar comentarios anteriores' }))
    await screen.findByText('Comentario antiguo')
    oldAttachment = [attachment('old-file', task.id, 'archivo-antiguo.png')]
    act(() => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id, attachment_id: 'old-file', attachment_scope: 'comment', origin: 'storage' } }))
    expect(await screen.findByText('archivo-antiguo.png')).toBeInTheDocument()
    expect(apiMocks.get.mock.calls.filter(([path]) => String(path).includes('/comments?') && String(path).includes('offset=100'))).toHaveLength(2)
  })

  it('rejects an older restoration refresh that finishes after a newer media removal', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const restored = attachment('restored-file', task.id, 'retirada-remota.png')
    const staleOlder = deferred<{ success: boolean; data: { comments: TaskComment[]; has_more: boolean; next_offset: number } }>()
    let phase: 'initial' | 'restore' | 'remove' = 'initial'
    const olderPage = () => ({ success: true, data: { comments: [canonicalComment('Comentario antiguo', { id: 'old', created_at: '2026-01-01T00:00:00Z' })], has_more: false, next_offset: 101 } })
    apiMocks.get.mockImplementation(async endpoint => {
      if (!String(endpoint).includes('/comments?')) return baseGet(endpoint)
      if (String(endpoint).includes('offset=100')) return phase === 'restore' ? staleOlder.promise : olderPage()
      return { success: true, data: { comments: [canonicalComment('Comentario reciente', { attachments: phase === 'restore' ? [restored] : [] })], has_more: true, next_offset: 100 } }
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cargar comentarios anteriores' }))
    await screen.findByText('Comentario antiguo')
    fireEvent.change(screen.getByPlaceholderText('Escribe un comentario…'), { target: { value: 'Borrador conservado' } })

    phase = 'restore'
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id, attachment_id: restored.id, attachment_scope: 'comment', origin: 'storage' } }))
    expect(apiMocks.get.mock.calls.filter(([path]) => String(path).includes('/comments?') && String(path).includes('offset=100'))).toHaveLength(2)
    phase = 'remove'
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: restored.id, attachment_scope: 'comment', origin: 'storage' } }))
    expect(apiMocks.get.mock.calls.filter(([path]) => String(path).includes('/comments?') && String(path).includes('offset=100'))).toHaveLength(3)
    await act(async () => staleOlder.resolve(olderPage()))

    expect(screen.queryByText('retirada-remota.png')).not.toBeInTheDocument()
    expect(screen.getByText('Comentario reciente')).toBeInTheDocument()
    expect(screen.getByText('Comentario antiguo')).toBeInTheDocument()
    expect(screen.getByPlaceholderText('Escribe un comentario…')).toHaveValue('Borrador conservado')
  })

  it('rejects older pagination from before a media change and keeps that page retryable', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const removed = attachment('old-file', task.id, 'archivo-retirado.png')
    const staleOlder = deferred<{ success: boolean; data: { comments: TaskComment[]; has_more: boolean; next_offset: number } }>()
    let olderReads = 0
    const olderPage = (attachments: TaskAttachment[]) => ({ success: true, data: { comments: [canonicalComment('Comentario antiguo', { id: 'old', created_at: '2026-01-01T00:00:00Z', attachments })], has_more: false, next_offset: 101 } })
    apiMocks.get.mockImplementation(async endpoint => {
      if (!String(endpoint).includes('/comments?')) return baseGet(endpoint)
      if (String(endpoint).includes('offset=100')) return ++olderReads === 1 ? staleOlder.promise : olderPage([])
      return { success: true, data: { comments: [canonicalComment('Comentario reciente')], has_more: true, next_offset: 100 } }
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cargar comentarios anteriores' }))
    expect(olderReads).toBe(1)
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: removed.id, attachment_scope: 'comment', origin: 'storage' } }))
    await act(async () => staleOlder.resolve(olderPage([removed])))

    expect(screen.queryByText('archivo-retirado.png')).not.toBeInTheDocument()
    expect(screen.queryByText('Comentario antiguo')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Cargar comentarios anteriores' }))
    await screen.findByText('Comentario antiguo')
    expect(screen.queryByText('archivo-retirado.png')).not.toBeInTheDocument()
    expect(olderReads).toBe(2)
  })

  it('keeps a storage reconciliation newer than the initial comments response', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const removed = attachment('initial-file', task.id, 'adjunto-obsoleto.png')
    const initialComments = deferred<{ success: boolean; data: { comments: TaskComment[]; has_more: boolean; next_offset: number } }>()
    let commentReads = 0
    apiMocks.get.mockImplementation(async endpoint => {
      if (!String(endpoint).includes('/comments?')) return baseGet(endpoint)
      return ++commentReads === 1 ? initialComments.promise : { success: true, data: { comments: [canonicalComment('Comentario conservado')], has_more: false, next_offset: 1 } }
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: removed.id, attachment_scope: 'comment', origin: 'storage' } }))
    expect(commentReads).toBe(2)
    await screen.findByText('Comentario conservado')
    await act(async () => initialComments.resolve({ success: true, data: { comments: [canonicalComment('Comentario conservado', { attachments: [removed] })], has_more: false, next_offset: 1 } }))
    expect(screen.queryByText('adjunto-obsoleto.png')).not.toBeInTheDocument()
    expect(screen.getByText('Comentario conservado')).toBeInTheDocument()
  })

  it('rejects a task attachment refresh older than storage removal and still accepts restoration', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const removed = attachment('task-file', task.id, 'retirado.png')
    const retained = attachment('retained-file', task.id, 'conservado.png')
    const staleRefresh = deferred<{ success: boolean; data: { attachments: TaskAttachment[] } }>()
    let phase: 'initial' | 'stale' | 'remove' | 'restore' = 'initial'
    apiMocks.get.mockImplementation(async endpoint => {
      if (!String(endpoint).endsWith('/attachments')) return baseGet(endpoint)
      if (phase === 'stale') return staleRefresh.promise
      return { success: true, data: { attachments: phase === 'remove' ? [retained] : [removed, retained] } }
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByText('retirado.png')
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    fireEvent.change(screen.getByPlaceholderText('Escribe un comentario…'), { target: { value: 'Borrador conservado' } })
    phase = 'stale'
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id, attachment_scope: 'task', origin: 'storage' } }))
    phase = 'remove'
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: removed.id, attachment_scope: 'task', origin: 'storage' } }))
    fireEvent.click(screen.getByRole('button', { name: /^Detalles/ }))
    await waitFor(() => expect(screen.queryByText('retirado.png')).not.toBeInTheDocument())
    await act(async () => staleRefresh.resolve({ success: true, data: { attachments: [removed, retained] } }))
    expect(screen.queryByText('retirado.png')).not.toBeInTheDocument()
    expect(screen.getByText('conservado.png')).toBeInTheDocument()

    phase = 'restore'
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_added', task_id: task.id, attachment_id: removed.id, attachment_scope: 'task', origin: 'storage' } }))
    expect(await screen.findByText('retirado.png')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /^Actividad/ }))
    expect(screen.getByPlaceholderText('Escribe un comentario…')).toHaveValue('Borrador conservado')
  })

  it('rejects an initial task attachment response older than storage removal', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const removed = attachment('initial-task-file', task.id, 'inicial-obsoleto.png')
    const retained = attachment('retained-file', task.id, 'vigente.png')
    const initialAttachments = deferred<{ success: boolean; data: { attachments: TaskAttachment[] } }>()
    let attachmentReads = 0
    apiMocks.get.mockImplementation(async endpoint => {
      if (!String(endpoint).endsWith('/attachments')) return baseGet(endpoint)
      return ++attachmentReads === 1 ? initialAttachments.promise : { success: true, data: { attachments: [retained] } }
    })
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    await screen.findByDisplayValue(task.title)
    await act(async () => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: removed.id, attachment_scope: 'task', origin: 'storage' } }))
    expect(attachmentReads).toBe(2)
    await act(async () => initialAttachments.resolve({ success: true, data: { attachments: [removed, retained] } }))
    expect(screen.queryByText('inicial-obsoleto.png')).not.toBeInTheDocument()
    expect(screen.getByText('vigente.png')).toBeInTheDocument()
  })

  it('destroys a task attachment preview immediately after storage removes its use', async () => {
    let socketListener: ((raw: unknown) => void) | undefined
    apiMocks.subscribe.mockImplementation(listener => { socketListener = listener; return () => {} })
    mockTaskDetailAPI([task])
    const baseGet = apiMocks.get.getMockImplementation()!
    const attached = attachment('task-file', task.id, 'informe.png')
    let files = [attached]
    apiMocks.get.mockImplementation(async endpoint => String(endpoint).endsWith('/attachments') ? { success: true, data: { attachments: files } } : baseGet(endpoint))
    render(<TaskDetailDrawer taskId={task.id} allTasks={[task]} users={[]} lists={[]} folders={[]} workflows={[]} onClose={vi.fn()} onEdit={vi.fn()} onOpenTask={vi.fn()} onCreateSubtask={vi.fn()} onChanged={vi.fn()} onDeleted={vi.fn(() => true)} />)
    fireEvent.click(await screen.findByText('informe.png'))
    expect(screen.getByRole('dialog', { name: 'Vista informe.png' })).toBeInTheDocument()
    files = []
    act(() => socketListener?.({ event: 'task_update', data: { action: 'attachment_deleted', task_id: task.id, attachment_id: attached.id, attachment_scope: 'task', origin: 'storage' } }))
    expect(screen.queryByRole('dialog', { name: 'Vista informe.png' })).not.toBeInTheDocument()
    await waitFor(() => expect(screen.queryByText('informe.png')).not.toBeInTheDocument())
  })

})
