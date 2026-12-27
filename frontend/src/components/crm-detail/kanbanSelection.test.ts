import { describe, expect, it } from 'vitest'
import { edgeVelocity, kanbanScrollPair } from './CrmPipelineViewport'
import { CRM_PIPELINE_UNASSIGNED_STAGE_ID } from './crmPipelineDrag'
import { kanbanScope, requiresStageReview, toggleKanbanSelection } from './kanbanSelection'

const columns = [
  { id: 'a', name: 'Primera', total: 150, cards: [{ id: 'one', stage_id: 'a', status: 'open' }] },
  { id: CRM_PIPELINE_UNASSIGNED_STAGE_ID, name: 'Sin etapa', total: 2, cards: [{ id: 'two', stage_id: null, status: 'open' }] },
]
describe('CRM Kanban board', () => {
  it('ignores delayed echoes without cancelling a newer pan in either direction', () => {
    const board = document.createElement('div'), bar = document.createElement('div')
    const { syncBar, syncBody } = kanbanScrollPair(board, bar)
    board.scrollLeft = 50
    syncBar()
    board.scrollLeft = 60
    syncBody()
    expect(board.scrollLeft).toBe(60)
    syncBar()
    expect(bar.scrollLeft).toBe(60)
    bar.scrollLeft = 120
    syncBody()
    bar.scrollLeft = 180
    syncBar()
    expect(bar.scrollLeft).toBe(180)
    syncBody()
    expect(board.scrollLeft).toBe(180)
  })

  it('limits edge scrolling to the actual viewport and a narrow band, even on a wide board', () => {
    expect(edgeVelocity(99, 100, 1400)).toBe(0)
    expect(edgeVelocity(100, 100, 1400)).toBe(-720)
    expect(edgeVelocity(125, 100, 1400)).toBeLessThan(0)
    expect(edgeVelocity(155, 100, 1400)).toBe(0)
    expect(edgeVelocity(1299, 100, 1400)).toBe(0)
    expect(edgeVelocity(1398, 100, 1400)).toBeGreaterThan(0)
    expect(edgeVelocity(1401, 100, 1400)).toBe(0)
    expect(edgeVelocity(11, 0, 60)).toBe(0)
  })

  it('ranges follow the visible loaded order in either direction and preserve other selections', () => {
    const order = ['one', 'two', 'three', 'four']
    const before = new Set(['one', 'four'])
    const next = toggleKanbanSelection(before, 'two', order, 'four', true)
    expect([...next]).toEqual(['one', 'four', 'two', 'three'])
    expect(toggleKanbanSelection(next, 'three', order).has('three')).toBe(false)
    expect(toggleKanbanSelection(before, 'unloaded', order)).toBe(before)
    expect([...before]).toEqual(['one', 'four'])
  })

  it('distinguishes the loaded subset, a whole nullable column and the full filtered board', () => {
    const selected = new Set(['two', 'one'])
    const batch = kanbanScope('selection', columns, selected)!
    expect(batch.body).toEqual({ scope: 'selection', items: [{ id: 'one', stage_id: 'a' }, { id: 'two', stage_id: null }] })
    expect(batch.total).toBe(2)
    expect(kanbanScope('column', columns, selected, CRM_PIPELINE_UNASSIGNED_STAGE_ID)?.body).toEqual({ scope: 'column', columns: [null] })
    expect(kanbanScope('filtered', columns, selected)).toMatchObject({ total: 152, body: { scope: 'filtered', columns: ['a', null] } })
    expect(kanbanScope('selection', columns, new Set(['one', 'gone']))).toBeNull()
    expect(kanbanScope('column', columns, selected, 'gone')).toBeNull()
    expect(kanbanScope('filtered', [], selected)).toBeNull()
  })

  it('requires review for closed opportunities and whole columns, never applies lead statuses to event participation', () => {
    const selected = new Set(['one'])
    const batch = kanbanScope('selection', columns, selected)!
    const target = { id: 'b', name: 'B', color: '#777777' }
    expect(requiresStageReview(batch, target, true)).toBe(false)
    expect(requiresStageReview(batch, { ...target, stage_type: 'lost' }, true)).toBe(true)
    const closed = { ...batch, cards: [{ ...batch.cards[0], status: 'won' }] }
    expect(requiresStageReview(closed, target, true)).toBe(true)
    expect(requiresStageReview(closed, target, false)).toBe(false)
    expect(requiresStageReview(kanbanScope('filtered', columns, selected)!, target, false)).toBe(true)
  })
})
