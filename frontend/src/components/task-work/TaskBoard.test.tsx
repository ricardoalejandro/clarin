import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { apiPost } from '@/lib/api'
import type { Task, TaskList, TaskPriority, TaskWorkflowStatus } from '@/types/task'
import TaskBoard from './TaskBoard'
import TaskInlineCreate, { resolvedCreateStatus } from './TaskInlineCreate'
import { createTaskInlineDrafts, TaskInlineDraftContext } from './taskInlineDrafts'

vi.mock('@/lib/api', () => ({ apiPost: vi.fn() }))

const status = {
  id: 'status-open',
  account_id: 'account-1',
  workflow_id: 'workflow-1',
  name: 'Por hacer',
  color: '#64748B',
  category: 'not_started',
  sort_order: 0,
  is_default: true,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
} as TaskWorkflowStatus

const list = {
  id: 'list-1',
  account_id: 'account-1',
  workflow_id: status.workflow_id,
  name: 'Bandeja general',
  color: '#10B981',
  icon: 'inbox',
  sort_order: 0,
  created_by: 'user-1',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  task_count: 4,
  open_task_count: 4,
  completed_task_count: 0,
  cancelled_task_count: 0,
  permissions: { level: 'edit', can_view: true, can_comment: true, can_edit: true, can_delete: true, can_manage_access: false },
} as TaskList

function task(priority: TaskPriority, index: number): Task {
  return {
    id: `task-${priority}`,
    account_id: 'account-1',
    created_by: 'user-1',
    assigned_to: 'user-1',
    assigned_to_name: 'Ricardo Rojas',
    title: `Tarea ${index}`,
    description: '',
    type: 'reminder',
    priority,
    status: 'pending',
    status_id: status.id,
    status_detail: status,
    list_id: list.id,
    list_name: list.name,
    sort_order: (index + 1) * 1024,
    version: 1,
    recurrence_rule: '',
    notes: '',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
    permissions: { level: 'edit', can_view: true, can_comment: true, can_edit: true, can_delete: true, can_manage_access: false },
  }
}

const tasks = (['low', 'medium', 'high', 'urgent'] as TaskPriority[]).map(task)

const props = {
  tasks,
  statuses: [status],
  allStatuses: [status],
  lists: [list],
  users: [{ id: 'user-1', display_name: 'Ricardo Rojas', username: 'ricardo' }],
  currentUserId: 'user-1',
  defaultListId: list.id,
  collapsedStatusIds: [],
  onCollapsedStatusIdsChange: vi.fn(),
  onTasksChange: vi.fn(),
  onCanonicalTask: vi.fn(() => true),
  onCanonicalTasks: vi.fn((value: Task[]) => value),
  onOperation: vi.fn(),
  onTaskCreated: vi.fn(),
  onDragStateChange: vi.fn(),
  onOpen: vi.fn(),
  onEdit: vi.fn(),
  onCreateSubtask: vi.fn(),
  onCreateFull: vi.fn(),
  onConfigureStatuses: vi.fn(),
  onStar: vi.fn(),
  onQuickUpdate: vi.fn(async () => undefined),
  onRefresh: vi.fn(),
  onError: vi.fn(),
  canCreate: false,
  canManageStructure: false,
}

describe('TaskBoard semantic visibility', () => {
  beforeAll(() => {
    class ResizeObserverMock {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
    vi.stubGlobal('ResizeObserver', ResizeObserverMock)
  })

  afterEach(() => {
    cleanup()
    vi.clearAllMocks()
  })

  it('updates a card priority without opening a task or exposing an edit action to readers', () => {
    const { container, rerender } = render(<TaskBoard {...props} tasks={[tasks[0]]} />)
    fireEvent.click(container.querySelector('[data-task-priority-picker]')!)
    fireEvent.click(screen.getByRole('option', { name: /Urgente/ }))
    expect(props.onQuickUpdate).toHaveBeenCalledExactlyOnceWith(tasks[0], { priority: 'urgent' })
    expect(props.onOpen).not.toHaveBeenCalled()
    const readOnly = { ...tasks[0], permissions: { ...tasks[0].permissions!, level: 'view' as const, can_edit: false } }
    rerender(<TaskBoard {...props} tasks={[readOnly]} />)
    expect(container.querySelector('[data-task-priority-picker]')).toBeNull()
    expect(screen.getByText('Baja')).toBeVisible()
  })

  it('sorts each column while preserving the original manual order', () => {
    const ids = () => Array.from(document.querySelectorAll<HTMLElement>('[data-task-id]'), item => item.dataset.taskId)
    const { rerender } = render(<TaskBoard {...props} sort={{ sort_by: 'priority', sort_direction: 'desc' }} />)
    expect(ids()).toEqual(['task-urgent', 'task-high', 'task-medium', 'task-low'])
    rerender(<TaskBoard {...props} />)
    expect(ids()).toEqual(tasks.map(task => task.id))
    expect(apiPost).not.toHaveBeenCalled()
  })

  it('shows all priorities and marks the inspector task without selecting it', () => {
    render(<TaskBoard {...props} activeTaskId="task-medium" />)

    expect(screen.getByLabelText('Prioridad: Baja')).toBeInTheDocument()
    expect(screen.getByLabelText('Prioridad: Media')).toBeInTheDocument()
    expect(screen.getByLabelText('Prioridad: Alta')).toBeInTheDocument()
    expect(screen.getByLabelText('Prioridad: Urgente')).toBeInTheDocument()

    const activeCard = document.querySelector('[data-task-id="task-medium"]')
    expect(activeCard).toHaveAttribute('aria-current', 'true')
    expect(activeCard).toHaveAttribute('data-task-active', 'true')
    expect(activeCard?.querySelector('[data-task-active-indicator]')).toBeInTheDocument()
    expect(screen.getByRole('checkbox', { name: 'Seleccionar Tarea 1' })).toHaveAttribute('aria-checked', 'false')
    fireEvent.click(screen.getByRole('button', { name: 'Abrir tarea Tarea 1' }))
    expect(props.onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: 'task-medium' }), expect.any(HTMLElement))

    fireEvent.click(screen.getByRole('checkbox', { name: 'Seleccionar Tarea 1' }))
    expect(screen.getByRole('checkbox', { name: 'Quitar Tarea 1' })).toHaveAttribute('aria-checked', 'true')
    expect(activeCard).toHaveAttribute('aria-current', 'true')
  })

  it('creates a quick task with an all-day due date and no implicit start or 17:00 time', async () => {
    const tomorrow = new Date()
    tomorrow.setDate(tomorrow.getDate() + 1)
    const dueAt = new Date(tomorrow.getFullYear(), tomorrow.getMonth(), tomorrow.getDate(), 23, 59, 0, 0).toISOString()
    vi.mocked(apiPost).mockResolvedValue({
      success: true,
      data: { task: { ...task('medium', 5), id: 'task-new', title: 'Entrega rápida', due_at: dueAt, is_all_day: true } },
    })
    render(<TaskBoard {...props} canCreate />)

    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    fireEvent.change(screen.getByPlaceholderText('Nombre de la tarea…'), { target: { value: 'Entrega rápida' } })
    fireEvent.change(screen.getByRole('textbox', { name: 'Fecha de entrega' }), { target: { value: `${tomorrow.getFullYear()}-${String(tomorrow.getMonth() + 1).padStart(2, '0')}-${String(tomorrow.getDate()).padStart(2, '0')}` } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear' }))

    await waitFor(() => expect(apiPost).toHaveBeenCalledTimes(1))
    expect(apiPost).toHaveBeenCalledWith('/api/tasks', expect.objectContaining({
      start_at: '',
      due_at: dueAt,
      is_all_day: true,
    }))
    expect((vi.mocked(apiPost).mock.calls[0]?.[1] as { due_at: string }).due_at).not.toContain('T17:00')
  })

  it('replays one exact quick-create operation after a lost response, including close and reopen', async () => {
    vi.mocked(apiPost)
      .mockResolvedValueOnce({ success: false, status: 503, error: 'Respuesta perdida' })
      .mockResolvedValueOnce({ success: true, data: { task: { ...task('medium', 5), id: 'created-once' } } })
    render(<TaskBoard {...props} canCreate />)
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const title = screen.getByPlaceholderText('Nombre de la tarea…')
    fireEvent.change(title, { target: { value: 'Una sola tarea' } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear' }))
    await screen.findByRole('button', { name: 'Reintentar creación' })
    const firstPayload = vi.mocked(apiPost).mock.calls[0][1]
    expect(title).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Abrir formulario completo' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    expect(screen.getByPlaceholderText('Nombre de la tarea…')).toHaveValue('Una sola tarea')
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar creación' }))
    await waitFor(() => expect(props.onTaskCreated).toHaveBeenCalledTimes(1))
    expect(apiPost).toHaveBeenNthCalledWith(2, '/api/tasks', firstPayload)
  })

  it('resolves a genuine initial or equivalent status in the destination list only', () => {
    const other = { ...status, id: 'elsewhere', workflow_id: 'other' }
    const category = { ...status, id: 'category:not_started', workflow_id: '' }
    const secondary = { ...status, id: 'secondary', is_default: false }
    expect(resolvedCreateStatus(undefined, list, [other, secondary, status])).toBe(status)
    expect(resolvedCreateStatus(category, list, [other, secondary, status])).toBe(status)
    expect(resolvedCreateStatus(other, list, [other, status])).toBeUndefined()
    expect(resolvedCreateStatus(category, list, [other])).toBeUndefined()
  })

  it('keeps independent drafts across lists sharing the same board column and other accounts', () => {
    const drafts = createTaskInlineDrafts()
    const other = { ...list, id: 'other', name: 'Operaciones' }
    const board = (target: TaskList, actor = 'account-1:user-1') =>
      <TaskInlineDraftContext.Provider value={{ drafts, scope: actor + ':env:list:' + target.id }}>
        <TaskBoard {...props} lists={[target]} defaultListId={target.id} canCreate />
      </TaskInlineDraftContext.Provider>
    const { rerender } = render(board(list))
    const open = () => fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const name = () => screen.getByRole('textbox', { name: 'Nombre de la tarea' })
    open()
    expect(name()).toHaveFocus()
    fireEvent.change(name(), { target: { value: 'Solo en la bandeja' } })
    const date = screen.getByRole('textbox', { name: 'Fecha de entrega' })
    fireEvent.change(date, { target: { value: '16/03/2030' } })
    fireEvent.blur(date)
    rerender(board(other))
    expect(screen.queryByDisplayValue('Solo en la bandeja')).toBeNull()
    open()
    expect(name()).toHaveValue('')
    fireEvent.change(name(), { target: { value: 'Solo en operaciones' } })
    rerender(board(list))
    expect(name()).toHaveValue('Solo en la bandeja')
    expect(screen.getByRole('textbox', { name: 'Fecha de entrega' })).toHaveValue('16/03/2030')
    rerender(board(list, 'another:user-1'))
    expect(screen.queryByDisplayValue('Solo en la bandeja')).toBeNull()
    rerender(board(other))
    expect(name()).toHaveValue('Solo en operaciones')
    fireEvent.click(screen.getByRole('button', { name: 'Cancelar' }))
    rerender(board(list))
    expect(name()).toHaveValue('Solo en la bandeja')
    rerender(board(other))
    open()
    expect(name()).toHaveValue('')
    expect(apiPost).not.toHaveBeenCalled()
  })

  it('does not redirect a draft when its chosen list stops accepting edits', () => {
    const other = { ...list, id: 'other', name: 'Operaciones' }
    const composer = (lists: TaskList[]) => <TaskInlineCreate {...props} lists={lists} onCreated={vi.fn()} onMore={vi.fn()} />
    const { rerender } = render(composer([list, other]))
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const title = screen.getByRole('textbox', { name: 'Nombre de la tarea' })
    fireEvent.change(title, { target: { value: 'Revisar permisos' } })
    rerender(composer([other]))
    expect(screen.getByRole('button', { name: /Selecciona una lista/ })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Crear' })).toBeDisabled()
    fireEvent.keyDown(title, { key: 'Enter' })
    expect(apiPost).not.toHaveBeenCalled()
  })

  it('restores a board draft after the full editor releases creation controls', () => {
    const drafts = createTaskInlineDrafts()
    const scene = (editing: boolean) => <TaskInlineDraftContext.Provider value={{ drafts, scope: 'one:actor:env:list:1' }}>
      <TaskBoard {...props} canCreate={!editing} />
    </TaskInlineDraftContext.Provider>
    const { rerender } = render(scene(false))
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Nombre de la tarea' }), { target: { value: 'Para más tarde' } })
    rerender(scene(true))
    expect(screen.queryByRole('button', { name: 'Abrir formulario completo' })).toBeNull()
    expect(screen.queryByTitle('Crear tarea con todos los campos')).toBeNull()
    rerender(scene(false))
    expect(screen.getByDisplayValue('Para más tarde')).toBeEnabled()
    expect(props.onCreateFull).not.toHaveBeenCalled()
    expect(apiPost).not.toHaveBeenCalled()
  })

  it('retains the pending operation after remount and unlocks the draft on definitive rejection', async () => {
    let finish!: (response: { success: boolean; status: number }) => void
    vi.mocked(apiPost).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
      .mockResolvedValueOnce({ success: false, status: 422, error: 'Revisa la fecha' })
    const drafts = createTaskInlineDrafts()
    const composer = <TaskInlineDraftContext.Provider value={{ drafts, scope: 'account:user:env:list:1' }}>
      <TaskInlineCreate {...props} onCreated={vi.fn()} onMore={vi.fn()} />
    </TaskInlineDraftContext.Provider>
    const { rerender } = render(composer)
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Nombre de la tarea' }), { target: { value: 'Intento único' } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear' }))
    rerender(<div />)
    rerender(composer)
    expect(screen.getByRole('button', { name: 'Crear' })).toBeDisabled()
    expect(apiPost).toHaveBeenCalledTimes(1)
    rerender(<div />)
    await act(async () => finish({ success: false, status: 504 }))
    rerender(composer)
    expect(screen.getByDisplayValue('Intento único')).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Reintentar creación' }))
    expect(await screen.findByText('Revisa la fecha')).toBeVisible()
    expect(apiPost).toHaveBeenNthCalledWith(2, '/api/tasks', vi.mocked(apiPost).mock.calls[0][1])
    expect(screen.getByDisplayValue('Intento único')).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Crear' })).toBeEnabled()
  })

  it('does not offer creation in lists without explicit edit access', () => {
    render(<TaskInlineCreate {...props} lists={[{ ...list, permissions: undefined }]} onCreated={vi.fn()} onMore={vi.fn()} />)
    expect(screen.queryByRole('button', { name: 'Agregar tarea' })).not.toBeInTheDocument()
  })

  it('requires an unambiguous destination and keeps the draft when switching to the full editor', () => {
    const onMore = vi.fn()
    render(<TaskInlineCreate {...props} defaultListId={undefined} lists={[list, { ...list, id: 'second', name: 'Operaciones' }]} onCreated={vi.fn()} onMore={onMore} />)
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const input = screen.getByRole('textbox', { name: 'Nombre de la tarea' })
    fireEvent.change(input, { target: { value: 'Acordar agenda' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.getByRole('button', { name: 'Crear' })).toBeDisabled()
    expect(apiPost).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Abrir formulario completo' }))
    expect(onMore).toHaveBeenCalledWith(undefined, expect.objectContaining({ title: 'Acordar agenda', listId: '', statusId: '' }))
  })

  it('ignores Enter while clearing a completed quick draft and accepts the next explicit creation', async () => {
    const drafts = createTaskInlineDrafts()
    const scope = 'account:user:env:list:1'
    const onCreated = vi.fn()
    vi.mocked(apiPost).mockResolvedValue({ success: true, data: { task: task('high', 2) } })
    render(<TaskInlineDraftContext.Provider value={{ drafts, scope }}>
      <TaskInlineCreate {...props} onCreated={onCreated} onMore={vi.fn()} />
    </TaskInlineDraftContext.Provider>)
    const open = () => fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const name = () => screen.getByRole('textbox', { name: 'Nombre de la tarea' })
    open()
    const title = name()
    fireEvent.change(title, { target: { value: 'Primera tarea' } })
    // Exercise an event before React unmounts the title after the store clears.
    const unsubscribe = drafts.subscribe(() => {
      if (!onCreated.mock.calls.length) return
      unsubscribe()
      fireEvent.keyDown(title, { key: 'Enter' })
    })
    fireEvent.keyDown(title, { key: 'Enter' })
    await waitFor(() => expect(screen.getByRole('button', { name: 'Agregar tarea' })).toBeVisible())
    expect(apiPost).toHaveBeenCalledTimes(1)
    expect(onCreated).toHaveBeenCalledTimes(1)
    open()
    expect(name()).toHaveValue('')
    fireEvent.change(name(), { target: { value: 'Segunda tarea' } })
    fireEvent.keyDown(name(), { key: 'Enter' })
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(2))
    const writes = vi.mocked(apiPost).mock.calls.map(call => call[1]) as Array<{ operation_id: string; title: string }>
    expect(writes.map(write => write.title)).toEqual(['Primera tarea', 'Segunda tarea'])
    expect(writes[1].operation_id).not.toBe(writes[0].operation_id)
  })

  it('waits for explicit participant access before replaying the same operation', async () => {
    const onCreated = vi.fn()
    vi.mocked(apiPost)
      .mockResolvedValueOnce({ success: false, status: 409, data: { code: 'access_change_confirmation_required', affected_user_ids: ['user-1'] } })
      .mockResolvedValueOnce({ success: true, data: { task: task('high', 2) } })
    render(<TaskInlineCreate {...props} onCreated={onCreated} onMore={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const input = screen.getByRole('textbox', { name: 'Nombre de la tarea' })
    fireEvent.change(input, { target: { value: 'Confirmar revisión' } })
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    expect(apiPost).not.toHaveBeenCalled()
    fireEvent.keyDown(input, { key: 'Enter' })
    const confirm = await screen.findByRole('button', { name: 'Conceder Editar y guardar' })
    expect(apiPost).toHaveBeenCalledTimes(1)
    expect(onCreated).not.toHaveBeenCalled()
    fireEvent.click(confirm)
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1))
    expect(apiPost).toHaveBeenCalledTimes(2)
    expect(vi.mocked(apiPost).mock.calls[1][1]).toEqual({ ...(vi.mocked(apiPost).mock.calls[0][1] as object), confirm_grants: true })
  })
})
