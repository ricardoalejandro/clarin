import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { apiGet, apiPost, apiPut } from '@/lib/api'
import { completeAuthIdentityChange } from '@/lib/authScope'
import type { Task } from '@/types/task'
import TaskWorkspace from './TaskWorkspace'

const harness = vi.hoisted(() => ({ page: { tasks: [] as Task[] | null, total: 0, next_cursor: '' }, listener: (_: unknown) => {} }))
vi.mock('@/lib/api', () => ({
  apiGet: vi.fn(), apiPost: vi.fn(), apiPut: vi.fn(), apiDelete: vi.fn(),
  subscribeWebSocket: vi.fn((listener: (event: unknown) => void) => { harness.listener = listener; return () => {} }),
}))
vi.mock('next/dynamic', () => ({ default: () => () => null }))
vi.mock('@/components/offline-v5/ClarinRuntimeProvider', () => ({ useClarinRuntime: () => ({ isOffline: false, requireOnline: () => true }) }))
vi.mock('@/lib/taskLocationViewsApi', () => ({ collectTaskLocationViews: vi.fn(async () => ({ success: true, data: { views: [], feature_enabled: false } })) }))
vi.mock('./TaskHierarchyTree', () => ({ default: ({ onSelect }: { onSelect: (scope: { type: 'list'; id: string }) => void }) => <>
  <button onClick={() => onSelect({ type: 'list', id: 'mauritius' })}>Seleccionar Mauritius</button>
  <button onClick={() => onSelect({ type: 'list', id: 'zambia' })}>Seleccionar Zambia</button>
</> }))
vi.mock('./TaskListView', async () => {
  const { default: TaskInlineDates } = await import('./TaskInlineDates')
  type List = React.ComponentProps<typeof import('./TaskListView').default>
  return { default: ({ tasks, onRefresh, inlineCreate, onDates, onPriority }: List) =>
    <div>
      <button onClick={() => void onRefresh()}>Actualizar tareas</button>
      {tasks.length ? tasks.map(task => <div key={task.id}>
        <span>{task.title}</span>
        {task.permissions?.can_edit && onDates && <>
          <button onClick={() => onPriority?.(task, 'high')}>Cambiar prioridad</button>
          <button onClick={() => onPriority?.(task, 'urgent')}>Marcar urgente</button>
          <TaskInlineDates task={task} compact onSave={onDates} />
        </>}
      </div>) : <div>Lista vacía</div>}
      {inlineCreate}
    </div> }
})
vi.mock('./TaskBoard', () => ({ default: () => null }))
vi.mock('./TaskDetailDrawer', () => ({ default: () => null }))
vi.mock('./TaskEditorModal', () => ({ default: () => null }))
vi.mock('./TaskGanttView', () => ({ default: () => null }))
vi.mock('./TaskCalendarView', () => ({ default: () => null }))
vi.mock('./TaskSummaryView', () => ({ default: () => null }))
vi.mock('./TaskStructureModal', () => ({ default: () => null }))
vi.mock('./TaskEnvironmentSwitcher', () => ({ default: () => null }))
vi.mock('./TaskEnvironmentWindow', () => ({ default: () => null }))
vi.mock('./TaskLocationViewBar', () => ({ default: () => null }))
vi.mock('./TaskViewCustomization', () => ({ default: () => null }))
vi.mock('./TaskFilters', async importOriginal => ({ ...await importOriginal<typeof import('./TaskFilters')>(), default: () => null, TaskFilterChips: () => null }))

const permissions = { can_view: true, can_edit: true, can_manage_access: true }
const environment = { id: 'env', name: 'QA Work', permissions, task_count: 1, open_task_count: 1 }
const list = { id: 'mauritius', name: 'Mauritius', environment_id: 'env', workflow_id: 'flow', permissions }
const task = { id: 'task', title: 'Tarea de otra lista', environment_id: 'env', list_id: 'zambia', status: 'pending', status_detail: { category: 'not_started' }, version: 1 } as Task

beforeEach(() => {
  localStorage.clear()
  window.history.replaceState({}, '', '/dashboard/tasks')
  harness.page = { tasks: [task], total: 1, next_cursor: '' }
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} })
  vi.mocked(apiGet).mockReset()
  vi.mocked(apiPost).mockReset()
  vi.mocked(apiPut).mockReset()
  vi.mocked(apiGet).mockImplementation(async url => {
    const path = String(url)
    if (path.startsWith('/api/tasks/environments/env/lists')) return { success: true, data: { lists: [list, { ...list, id: 'zambia', name: 'Zambia' }] } }
    if (path.startsWith('/api/tasks/environments/env/folders')) return { success: true, data: { folders: [] } }
    if (path.startsWith('/api/tasks/environments')) return { success: true, data: { environments: [environment] } }
    if (path === '/api/me') return { success: true, data: { user: { id: 'actor', account_id: 'account' } } }
    if (path === '/api/account/users') return { success: true, data: { users: [] } }
    if (path.startsWith('/api/tasks/folders')) return { success: true, data: { folders: [] } }
    if (path.startsWith('/api/tasks/lists')) return { success: true, data: { lists: [list] } }
    if (path.startsWith('/api/tasks/workflows')) return { success: true, data: { workflows: [
      { id: 'flow', is_default: true, statuses: [{ id: 'todo', workflow_id: 'flow', category: 'not_started', is_default: true }] },
    ] } }
    if (path.startsWith('/api/tasks?')) return { success: true, data: harness.page }
    return { success: true, data: {} }
  })
})
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

describe('Work canonical empty pages', () => {
  it('clears the previous list when a legacy server returns tasks:null for Mauritius', async () => {
    render(<TaskWorkspace />)
    expect(await screen.findByText(task.title)).toBeVisible()
    harness.page = { tasks: null, total: 0, next_cursor: '' }
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Mauritius' }))
    await waitFor(() => expect(vi.mocked(apiGet).mock.calls.some(([url]) => String(url).includes('list_id=mauritius'))).toBe(true))
    await waitFor(() => expect(screen.queryByText(task.title)).not.toBeInTheDocument())
    expect(screen.getByText('Lista vacía')).toBeVisible()
    expect(screen.queryByText(/not iterable/)).not.toBeInTheDocument()
  })

  it('removes the last visible task on a complete empty refresh without preserving old rows', async () => {
    render(<TaskWorkspace />)
    expect(await screen.findByText(task.title)).toBeVisible()
    harness.page = { tasks: null, total: 0, next_cursor: '' }
    fireEvent.click(screen.getByRole('button', { name: 'Actualizar tareas' }))
    await waitFor(() => expect(screen.queryByText(task.title)).not.toBeInTheDocument())
    expect(screen.getByText('Lista vacía')).toBeVisible()
    expect(screen.queryByText(/not iterable/)).not.toBeInTheDocument()
  })

  it('does not replace an empty selected list with a late response for the previous scope', async () => {
    render(<TaskWorkspace />)
    expect(await screen.findByText(task.title)).toBeVisible()
    let finish!: (value: { success: boolean; data: typeof harness.page }) => void
    vi.mocked(apiGet).mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    fireEvent.click(screen.getByRole('button', { name: 'Actualizar tareas' }))
    harness.page = { tasks: null, total: 0, next_cursor: '' }
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Mauritius' }))
    await waitFor(() => expect(screen.queryByText(task.title)).not.toBeInTheDocument())
    await act(async () => finish({ success: true, data: { tasks: [task], total: 1, next_cursor: '' } }))
    expect(screen.queryByText(task.title)).not.toBeInTheDocument()
    expect(screen.getByText('Lista vacía')).toBeVisible()
  })

  it.each(['pending', 'complete', 'queued update'])('does not cancel or populate another list when a create settles and its GET is %s', async phase => {
    let finishCreate!: (result: { success: boolean; data: { task: Task } }) => void
    vi.mocked(apiPost).mockImplementationOnce(() => new Promise(resolve => { finishCreate = resolve }))
    render(<TaskWorkspace />)
    await screen.findByText(task.title)
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Zambia' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Agregar tarea' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Nombre de la tarea' }), { target: { value: 'Creada en Zambia' } })
    fireEvent.click(screen.getByRole('button', { name: 'Crear' }))
    expect(apiPost).toHaveBeenCalledWith('/api/tasks', expect.objectContaining({ list_id: 'zambia' }))

    harness.page = { tasks: [], total: 0, next_cursor: '' }
    let finishRead!: () => void
    const wait = new Promise<void>(resolve => { finishRead = resolve })
    const read = vi.mocked(apiGet).getMockImplementation()!
    const requests: AbortSignal[] = []
    vi.mocked(apiGet).mockImplementation(async (url, options) => {
      if (url.includes('list_id=mauritius')) {
        requests.push(options!.signal!)
        await wait
      }
      return read(url, options)
    })
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Mauritius' }))
    await waitFor(() => expect(requests).toHaveLength(1))
    const finishNewList = async () => {
      await act(async () => finishRead())
      await screen.findByText('Lista vacía')
    }
    if (phase !== 'pending') await finishNewList()
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    fireEvent.change(screen.getByRole('textbox', { name: 'Nombre de la tarea' }), { target: { value: 'Borrador de Mauritius' } })
    if (phase === 'queued update') {
      await act(async () => harness.listener({ event: 'task_update', data: { action: 'updated', task_id: 'remote' } }))
    }
    const saved = { ...task, id: 'created', title: 'Creada en Zambia', account_id: 'account' }
    await act(async () => finishCreate({ success: true, data: { task: saved } }))
    if (phase === 'queued update') {
      await waitFor(() => expect(requests).toHaveLength(2))
      const taskReads = vi.mocked(apiGet).mock.calls.filter(([url]) => url.startsWith('/api/tasks?'))
      expect(taskReads.at(-1)![0]).toContain('list_id=mauritius')
    } else expect(requests[0].aborted).toBe(false)
    expect(screen.queryByText(saved.title)).toBeNull()
    expect(screen.getByDisplayValue('Borrador de Mauritius')).toBeEnabled()
    if (phase === 'pending') await finishNewList()
    expect(screen.queryByText(saved.title)).toBeNull()
    expect(screen.queryByText('Tarea creada y lista para trabajar.')).toBeNull()
    expect(apiPost).toHaveBeenCalledTimes(1)
  })

  it('drops all private quick drafts when a new browser session replaces the actor', async () => {
    render(<TaskWorkspace />)
    await screen.findByText(task.title)
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    const composer = await screen.findByRole('textbox', { name: 'Nombre de la tarea' })
    fireEvent.change(composer, { target: { value: 'Solo mi sesión' } })
    expect(composer).toHaveValue('Solo mi sesión')
    act(() => { completeAuthIdentityChange() })
    expect(screen.queryByDisplayValue('Solo mi sesión')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Agregar tarea' }))
    expect(screen.getByRole('textbox', { name: 'Nombre de la tarea' })).toHaveValue('')
    expect(apiPost).not.toHaveBeenCalled()
  })

  it.each(['success', 'failure', 'network', 'conflict', 'queued'])('keeps a late priority edit out of the newly selected list (%s)', async outcome => {
    const editable = { ...task, permissions, priority: 'medium' } as Task
    const saved = { ...editable, version: 2, priority: 'high' } as Task
    harness.page = { tasks: [editable], total: 1, next_cursor: '' }
    let settle!: () => void
    vi.mocked(apiPut).mockImplementationOnce(() => new Promise((resolve, reject) => {
      settle = () => {
        if (outcome === 'network') reject(new Error('Sin conexión'))
        else if (outcome === 'failure' || outcome === 'conflict') resolve({ success: false, status: outcome === 'failure' ? 500 : 409 })
        else resolve({ success: true, data: { task: saved } })
      }
    })).mockResolvedValueOnce({ success: true, data: { task: { ...saved, priority: 'urgent', version: 3 } } })
    const read = vi.mocked(apiGet).getMockImplementation()!
    vi.mocked(apiGet).mockImplementation(async (url, options) => url === '/api/tasks/task'
      ? { success: true, data: { task: saved } } : read(url, options))
    render(<TaskWorkspace />)
    await screen.findByText(task.title)
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Zambia' }))
    const priority = await screen.findByRole('button', { name: 'Cambiar prioridad' })
    fireEvent.click(priority)
    if (outcome === 'queued') fireEvent.click(screen.getByRole('button', { name: 'Marcar urgente' }))
    expect(apiPut).toHaveBeenCalledTimes(1)
    harness.page = { tasks: [], total: 0, next_cursor: '' }
    fireEvent.click(screen.getByRole('button', { name: 'Seleccionar Mauritius' }))
    await screen.findByText('Lista vacía')
    const readsBefore = vi.mocked(apiGet).mock.calls.filter(([url]) => url.startsWith('/api/tasks?')).length
    await act(async () => settle())
    expect(apiPut).toHaveBeenCalledTimes(outcome === 'queued' ? 2 : 1)
    if (outcome === 'queued') expect(apiPut).toHaveBeenLastCalledWith('/api/tasks/task', expect.objectContaining({ priority: 'urgent', version: 2 }))
    if (outcome === 'conflict') expect(apiGet).toHaveBeenCalledWith('/api/tasks/task')
    expect(vi.mocked(apiGet).mock.calls.filter(([url]) => url.startsWith('/api/tasks?'))).toHaveLength(readsBefore)
    expect(screen.getByText('Lista vacía')).toBeVisible()
  })

  it('never sends a queued edit or applies a late response after the browser session changes', async () => {
    const editable = { ...task, permissions, priority: 'medium' } as Task
    harness.page = { tasks: [editable], total: 1, next_cursor: '' }
    let settle!: () => void
    vi.mocked(apiPut).mockImplementationOnce(() => new Promise(resolve => {
      settle = () => resolve({ success: true, data: { task: { ...editable, version: 2, title: 'Respuesta de la sesión anterior' } } })
    })).mockResolvedValueOnce({ success: false, status: 404 })
    render(<TaskWorkspace />)
    const priority = await screen.findByRole('button', { name: 'Cambiar prioridad' })
    fireEvent.click(priority)
    fireEvent.click(screen.getByRole('button', { name: 'Marcar urgente' }))
    expect(apiPut).toHaveBeenCalledTimes(1)
    act(() => { completeAuthIdentityChange() })
    await act(async () => settle())
    expect(apiPut).toHaveBeenCalledTimes(1)
    expect(screen.queryByText('Respuesta de la sesión anterior')).toBeNull()
  })

  it.each([true, false])('rechecks a queued date range after a priority conflict (remote start changed: %s)', async changed => {
    const scheduled = {
      ...task, permissions, priority: 'medium', is_all_day: false,
      start_at: new Date(2030, 0, 12, 9).toISOString(), due_at: new Date(2030, 0, 13, 10).toISOString(),
    } as Task
    harness.page = { tasks: [scheduled], total: 1, next_cursor: '' }
    const refreshed = { ...scheduled, version: 2, start_at: changed ? new Date(2030, 0, 11, 9).toISOString() : scheduled.start_at }
    const read = vi.mocked(apiGet).getMockImplementation()!
    vi.mocked(apiGet).mockImplementation(async (url, options) => url === '/api/tasks/task'
      ? { success: true, data: { task: refreshed } } : read(url, options))
    const due = new Date(2030, 0, 20, 10).toISOString()
    let conflict!: () => void
    vi.mocked(apiPut).mockImplementationOnce(() => new Promise(resolve => { conflict = () => resolve({ success: false, status: 409 }) }))
      .mockResolvedValueOnce({ success: true, data: { task: { ...refreshed, due_at: due, version: 3 } } })
    render(<TaskWorkspace />)
    fireEvent.click(await screen.findByRole('button', { name: 'Cambiar prioridad' }))
    fireEvent.click(screen.getByRole('button', { name: /Fechas de Tarea de otra lista/ }))
    const end = screen.getByRole('textbox', { name: 'Fecha de entrega' })
    fireEvent.change(end, { target: { value: '20/01/2030' } })
    fireEvent.blur(end)
    fireEvent.click(screen.getByRole('button', { name: 'Aplicar' }))
    expect(apiPut).toHaveBeenCalledTimes(1)
    expect(apiPut).toHaveBeenCalledWith('/api/tasks/task', expect.objectContaining({ version: 1, priority: 'high' }))
    await act(async () => conflict())
    expect(apiGet).toHaveBeenCalledWith('/api/tasks/task')
    if (changed) {
      expect(apiPut).toHaveBeenCalledTimes(1)
      expect(screen.getByText('Las fechas cambiaron. Cierra el panel y ábrelo de nuevo para revisarlas.')).toBeVisible()
      expect(screen.getByRole('button', { name: 'Aplicar' })).toBeDisabled()
    } else {
      expect(apiPut).toHaveBeenCalledTimes(2)
      expect(apiPut).toHaveBeenLastCalledWith('/api/tasks/task', expect.objectContaining({ version: 2, start_at: scheduled.start_at, due_at: due }))
      expect(screen.queryByRole('dialog', { name: /Fechas de/ })).toBeNull()
    }
  })
})
