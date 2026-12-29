import { describe, expect, it } from 'vitest'
import { type Campaign, maxSelection, nextCampaignPage, planOptions, planRequest, planSummary, readCampaignPage, withSelection } from './campaigns'
import type { Operation } from './model'

const op: Operation = {
  id: 'p1', provider: 'social', title: 'Verano en el río', revision: 4, action: 'publish', mode: 'publish', state: 'scheduled',
  created_at: '2026-12-01T11:20:00Z', updated_at: '2026-12-03T12:00:00Z',
}
const plan: Campaign = {
  id: 'a', revision: 1, name: 'Verano', goal: 'Reservas', social: 1, total: 3, completed: 1, scheduled: 1, attention: 0,
  pending: 0, drafts: 1, cancelled: 0, created_at: op.created_at, updated_at: op.updated_at,
}

describe('Campañas privadas de Clarín', () => {
  it('filtra por título sin acentos y excluye asignaciones existentes', () => {
    const existing = { ...op, id: 'b', plan_id: 'otra' }
    expect(planOptions([op, existing], '  RIO  ')).toEqual([op])
    expect(planOptions([op], 'luna')).toEqual([])
    expect(planOptions([], '')).toEqual([])
  })
  it('no arrastra contenidos, identificadores de Meta ni permisos de publicación al agrupar', () => {
    const selection = withSelection([], op)
    expect(selection).toEqual([{ id: op.id, revision: 4, title: op.title }])
    expect(planRequest('create', plan.id, undefined, selection, '  Verano ', ' Aforo ')).toEqual({
      id: plan.id, revision: 0, action: 'create', name: 'Verano', goal: 'Aforo', items: [{ id: op.id, revision: 4 }],
    })
    expect(planRequest('add', plan.id, plan, selection, 'no enviar', 'no enviar')).toEqual({
      id: plan.id, revision: 1, action: 'add', items: [{ id: op.id, revision: 4 }],
    })
    expect(planRequest('delete', plan.id, plan, selection, 'no enviar', 'no enviar')).toEqual({ id: plan.id, revision: 1, action: 'delete' })
  })
  it('respeta el tope por operación y permite retirar una selección completa', () => {
    const full = Array.from({ length: maxSelection }, (_, i) => ({ ...op, id: String(i) }))
    expect(withSelection(full, op)).toBe(full)
    expect(withSelection(full, full[0])).toHaveLength(maxSelection - 1)
    expect(withSelection(withSelection([], op), { ...op, revision: 5 })).toEqual([])
  })
  it('separa el cursor de creación del orden de edición de las actividades', () => {
    const query = (s: string) => new URLSearchParams(s).get('before')
    expect(query(nextCampaignPage({ has_more: true, plans: [plan] }))).toBe(plan.created_at)
    expect(query(nextCampaignPage({ has_more: true, operations: [op] }))).toBe(op.updated_at)
    expect(nextCampaignPage({ has_more: false, operations: [op] })).toBe('')
  })
  it('descarta páginas ajenas o desactualizadas y evita retroceder de versión', () => {
    const row = { ...op, plan_id: plan.id }
    const previous = { plan, has_more: true, operations: [row] }
    expect(() => readCampaignPage('/plans/a', { ...previous, operations: [op] })).toThrow()
    expect(() => readCampaignPage('/plans/b', previous)).toThrow()
    expect(() => readCampaignPage('/plans/a', { ...previous, plan: { ...plan, revision: 2 } }, previous)).toThrow()
    expect(readCampaignPage('/plans/a', { plan, has_more: false, operations: [{ ...row, revision: 2 }, { ...row, id: 'p2' }] }, previous).operations)
      .toEqual([row, { ...row, id: 'p2' }])
  })
  it('distingue acciones publicitarias de publicaciones, incluidas campañas vacías', () => {
    expect(planSummary(plan)).toBe('1 publicación · 2 acciones de publicidad')
    expect(planSummary({ ...plan, social: 0, total: 1 })).toBe('1 acción de publicidad')
    expect(planSummary({ ...plan, social: 0, total: 0 })).toBe('Sin actividad asociada')
  })
})
