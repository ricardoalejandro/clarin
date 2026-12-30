import { type Operation, type OpList } from './model'

export interface Campaign {
  id: string
  revision: number
  name: string
  goal?: string
  created_at: string
  updated_at: string
  total: number
  social: number
  completed: number
  attention: number
  drafts: number
  pending: number
  cancelled: number
  scheduled: number
  next?: string
}
export interface CampaignPage extends Partial<OpList> {
  plan?: Campaign
  plans?: Campaign[]
  has_more: boolean
}
export type PlanAction = 'create' | 'edit' | 'add' | 'remove' | 'delete'
export type SelectedItem = Pick<Operation, 'id' | 'revision' | 'title'>
export const maxSelection = 100
export function withSelection(rows: SelectedItem[], op: Operation) {
  if (rows.some(row => row.id === op.id)) return rows.filter(row => row.id !== op.id)
  if (rows.length >= maxSelection) return rows
  return [...rows, { id: op.id, revision: op.revision, title: op.title }]
}

export function planRequest(action: PlanAction, id: string, plan: Campaign | undefined, rows: SelectedItem[], name: string, goal: string) {
  return {
    action, id, revision: plan?.revision ?? 0,
    ...((action === 'create' || action === 'edit') ? { name: name.trim(), goal: goal.trim() } : {}),
    ...((action === 'add' || action === 'remove' || action === 'create')
      ? { items: rows.map(({ id, revision }) => ({ id, revision })) } : {}),
  }
}

export function nextCampaignPage(page?: CampaignPage): string {
  if (!page?.has_more) return ''
  const last = page.plans?.at(-1) ?? page.operations?.at(-1)
  return last ? '?' + new URLSearchParams({ id: last.id, before: page.plans ? last.created_at : last.updated_at }) : ''
}

function joinPages<T extends { id: string; revision: number }>(old: T[], rows: T[]) {
  const list = new Map(old.map(row => [row.id, row]))
  for (const row of rows) if ((list.get(row.id)?.revision ?? -1) <= row.revision) list.set(row.id, row)
  return [...list.values()]
}

export function readCampaignPage(path: string, page?: CampaignPage, previous?: CampaignPage): CampaignPage {
  if (!page || typeof page.has_more !== 'boolean') throw new Error('No se pudo consultar tu actividad.')
  if (path === '/plans' && Array.isArray(page.plans)) {
    return { ...page, plans: joinPages(previous?.plans ?? [], page.plans) }
  }
  const id = path.startsWith('/plans/') ? path.slice(7) : ''
  if (!Array.isArray(page.operations) || (path !== '/operations' && (!id || page.plan?.id !== id || page.operations.some(o => o.plan_id !== id)))) {
    throw new Error('No se pudo comprobar la campaña.')
  }
  if (id && previous?.plan && previous.plan.revision !== page.plan?.revision) {
    throw new Error('La campaña cambió. Actualiza para ver la última selección.')
  }
  return { ...page, operations: joinPages(previous?.operations ?? [], page.operations) }
}

export function planSummary(plan: Campaign) {
  const notes = plan.social === 1 ? '1 publicación' : plan.social + ' publicaciones'
  const ads = plan.total - plan.social
  const count = ads === 1 ? '1 acción de publicidad' : ads + ' acciones de publicidad'
  return !plan.total ? 'Sin actividad asociada' : plan.social && ads ? notes + ' · ' + count : plan.social ? notes : count
}

export function planOptions(ops: Operation[] | undefined, term: string) {
  const normalized = (s: string) => s.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase()
  const search = normalized(term.trim())
  return ops?.filter(op => !op.plan_id && (!search || normalized(op.title).includes(search))) ?? []
}
