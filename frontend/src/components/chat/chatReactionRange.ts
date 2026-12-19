export type ReactionRange = 'any' | '1d' | '7d' | '30d' | 'custom'

export function chatReactionRange(range: ReactionRange, startedAt: number, from: string, to: string) {
  const now = new Date(startedAt)
  if (range === '1d') {
    now.setHours(0, 0, 0, 0)
    return { since: now }
  }
  if (range === '7d' || range === '30d') {
    return { since: new Date(startedAt - (range === '7d' ? 7 : 30) * 86_400_000) }
  }
  if (range === 'custom') {
    // Date-only strings otherwise parse at UTC midnight, not local midnight.
    return {
      since: from ? new Date(from + 'T00:00:00') : undefined,
      until: to ? new Date(to + 'T23:59:59.999') : undefined,
    }
  }
  return {}
}
