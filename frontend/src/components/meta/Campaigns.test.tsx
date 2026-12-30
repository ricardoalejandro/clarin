import type { PropsWithChildren } from 'react'
import { act, cleanup, fireEvent, render, renderHook } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { api } from '@/lib/api'
import { CampaignDialog } from './CampaignDialog'
import { Campaigns } from './Campaigns'
import type { Campaign, CampaignPage } from './campaigns'
import type { Operation } from './model'
import { useCampaignPage } from './useCampaignPage'
import type { Studio } from './useStudio'

vi.mock('@/lib/api', () => ({ api: vi.fn() }))
vi.mock('./StudioDialog', async importActual => ({
  ...await importActual<typeof import('./StudioDialog')>(),
  StudioDialog: ({ children }: PropsWithChildren) => <div>{children}</div>,
}))

const get = vi.mocked(api<CampaignPage>)
const owner = { account: 'a', user: 'u' }
const studio = { busy: new Set(), checkAccess: () => true } as unknown as Studio
const now = '2026-01-10T12:00:00Z'
const plan: Campaign = {
  id: 'p', name: 'Verano', revision: 2, social: 31, total: 31, scheduled: 0, attention: 0, cancelled: 0,
  drafts: 30, pending: 1, completed: 0, created_at: now, updated_at: now,
}
const rows: Operation[] = Array.from({ length: 31 }, (_, i) => ({
  id: String(i), plan_id: plan.id, provider: 'social', action: 'publish', mode: 'publish', title: 'Publicación ' + i,
  state: i === 30 ? 'queued' : 'draft', revision: 1, created_at: now, updated_at: new Date(Date.parse(now) - i * 1000).toISOString(),
}))
const ok = (data: CampaignPage) => ({ success: true, data })
const tick = async (ms = 0) => { await act(async () => { await vi.advanceTimersByTimeAsync(ms) }) }
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  get.mockReset()
})

it('actualiza dos páginas en segundo plano y tras una decisión, aunque la fila cambie de página', async () => {
  vi.useFakeTimers()
  get.mockResolvedValueOnce(ok({ plans: [plan], has_more: false }))
  const pages = (summary: Campaign, items: Operation[]) => {
    get.mockResolvedValueOnce(ok({ plan: summary, operations: items.slice(0, 30), has_more: true }))
      .mockResolvedValueOnce(ok({ plan: summary, operations: items.slice(30), has_more: false }))
  }
  pages(plan, rows)
  const renderCampaign = (refresh: number) => <Campaigns owner={owner} studio={studio} refresh={refresh}
    item={op => <span>{op.title + ' · ' + op.state}</span>} />
  const view = render(renderCampaign(0))
  await tick()
  fireEvent.click(view.getByRole('button', { name: /Verano/ }))
  await tick()
  fireEvent.click(view.getByRole('button', { name: 'Cargar actividad anterior' }))
  await tick()
  expect(view.getByText('Publicación 30 · queued')).toBeInTheDocument()
  const updated = { ...plan, completed: 1, pending: 0 }
  const moved: Operation = { ...rows[30], revision: 2, state: 'completed', updated_at: now }
  pages(updated, [moved, ...rows.slice(0, 30)])
  await tick(4999)
  expect(get).toHaveBeenCalledTimes(3)
  await tick(1)
  expect(get).toHaveBeenCalledTimes(5)
  expect(get.mock.calls[3][0]).toBe('/api/meta/plans/p')
  expect(get.mock.calls[4][0]).toContain('?id=28&')
  expect(get.mock.calls.slice(3).every(([, options]) => options?.authMode === 'passive')).toBe(true)
  expect(view.getByText('Publicación 30 · completed')).toBeInTheDocument()
  expect(view.getByText('Publicación 29 · draft')).toBeInTheDocument()
  const cancelled: Operation = { ...rows[29], revision: 2, state: 'cancelled', updated_at: now }
  pages({ ...updated, drafts: 29, cancelled: 1 }, [cancelled, moved, ...rows.slice(0, 29)])
  view.rerender(renderCampaign(1))
  await tick()
  expect(get).toHaveBeenCalledTimes(7)
  expect(view.getByText('Publicación 29 · cancelled')).toBeInTheDocument()
  expect(view.getByText('Canceladas')).toHaveTextContent('1')
  expect(view.queryByText('Publicación 29 · draft')).toBeNull()
  expect(view.getAllByText(/^Publicación \d+ ·/)).toHaveLength(31)
  await tick(5000)
  expect(get).toHaveBeenCalledTimes(7)
})

it('omite lecturas tardías de otra cuenta y cierra el cursor anterior', async () => {
  vi.useFakeTimers()
  let resolve!: (result: ReturnType<typeof ok>) => void
  get.mockResolvedValueOnce(ok({ plans: [plan], has_more: true }))
    .mockImplementationOnce(() => new Promise(done => { resolve = done }))
    .mockResolvedValueOnce(ok({ plans: [], has_more: false }))
  const view = renderHook(actor => useCampaignPage(actor, studio.checkAccess, '/plans'), { initialProps: owner })
  await tick()
  act(() => view.result.current.more())
  expect(get.mock.calls[1][0]).toContain('?id=p&')
  view.rerender({ ...owner, account: 'b' })
  expect(view.result.current.data).toBeUndefined()
  expect(get.mock.calls[1][1]?.signal?.aborted).toBe(true)
  expect(get.mock.calls[2][0]).toBe('/api/meta/plans')
  expect(get.mock.calls[2][1]?.headers).toEqual({ 'X-Requested-With': 'Clarin-Meta-b-u' })
  resolve(ok({ plans: [{ ...plan, id: 'late' }], has_more: false }))
  await tick()
  expect(view.result.current.data?.plans).toEqual([])
})

it('filtra a los 500 ms de la última tecla, limpia inmediatamente y conserva la selección sin pedir otra página', async () => {
  vi.useFakeTimers()
  get.mockResolvedValueOnce(ok({ operations: rows.slice(0, 2).map(op => ({ ...op, plan_id: undefined })), has_more: false }))
  const view = render(<CampaignDialog owner={owner} studio={studio} state={{ action: 'create' }} close={vi.fn()} saved={vi.fn()} />)
  await tick()
  const field = view.getByLabelText('Filtrar actividad por título')
  fireEvent.click(view.getByLabelText('Publicación 0'))
  fireEvent.change(field, { target: { value: '0' } })
  await tick(350)
  fireEvent.change(field, { target: { value: '1' } })
  await tick(499)
  expect(view.getAllByRole('checkbox')).toHaveLength(2)
  await tick(1)
  expect(view.getAllByRole('checkbox')).toHaveLength(1)
  expect(view.getByLabelText('Publicación 1')).not.toBeChecked()
  fireEvent.change(field, { target: { value: '' } })
  expect(view.getByLabelText('Publicación 0')).toBeChecked()
  expect(get).toHaveBeenCalledTimes(1)
})
