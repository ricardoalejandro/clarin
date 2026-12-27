import { CRM_PIPELINE_UNASSIGNED_STAGE_ID } from './crmPipelineDrag'

export type KanbanCard = { id: string; stage_id?: string | null; status: string }
export type KanbanColumn = { id: string; name: string; total: number; cards: KanbanCard[] }
export type KanbanDestination = { id: string; name: string; color: string; stage_type?: string }
export type KanbanScope = 'selection' | 'column' | 'filtered'

export function stageID(id: string) {
  return id === CRM_PIPELINE_UNASSIGNED_STAGE_ID ? null : id
}

export function toggleKanbanSelection(current: Set<string>, id: string, order: string[], anchor?: string, shift = false) {
  const next = new Set(current)
  const from = anchor ? order.indexOf(anchor) : -1
  const to = order.indexOf(id)
  if (to === -1) return current
  if (shift && from !== -1) {
    for (const key of order.slice(Math.min(from, to), Math.max(from, to) + 1)) next.add(key)
  } else if (next.has(id)) next.delete(id)
  else next.add(id)
  return next
}

// A whole-column operation never expands the current page into an ID list.
// Null is an explicit bucket, whereas an empty column list is never "all".
export function kanbanScope(scope: KanbanScope, columns: KanbanColumn[], selected: Set<string>, columnId?: string) {
  const sources = scope === 'column' ? columns.filter(c => c.id === columnId) : columns
  if (!sources.length) return null
  const cards = sources.flatMap(column => column.cards).filter(card => scope !== 'selection' || selected.has(card.id))
  const total = scope === 'selection' ? selected.size : sources.reduce((sum, column) => sum + column.total, 0)
  if (!total || (scope === 'selection' && (cards.length !== total || new Set(cards.map(card => card.id)).size !== total))) return null
  const body = scope === 'selection'
    ? { scope, items: cards.map(card => ({ id: card.id, stage_id: card.stage_id ?? null })) }
    : { scope, columns: sources.map(column => stageID(column.id)) }
  return { body, cards, total, title: scope === 'selection' ? 'Selección actual' : scope === 'column' ? sources[0].name : 'Todas las columnas visibles' }
}

export type KanbanBatch = NonNullable<ReturnType<typeof kanbanScope>>
export function requiresStageReview(batch: KanbanBatch, target: KanbanDestination, leads: boolean) {
  return batch.body.scope !== 'selection' || leads && (
    target.stage_type === 'won' || target.stage_type === 'lost' ||
    batch.cards.some(card => card.status === 'won' || card.status === 'lost')
  )
}
