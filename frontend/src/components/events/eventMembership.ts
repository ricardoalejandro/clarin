export function membershipHistoryLabel(action: string, source: string, origin: unknown) {
  if (action === 'created_or_reactivated') return 'Alta manual'
  if (action === 'reactivated') return 'Reactivación'
  if (action === 'deactivated') return 'Salida del listado activo'
  if (action !== 'created') return action
  if (origin === 'manual' || source === 'manual_add') return 'Alta manual'
  if (origin === 'rule' || ['contact_tag_change', 'worker', 'rule_change', 'event_activated', 'account_recovery', 'manual_reconcile'].includes(source)) return 'Alta por regla'
  return 'Alta'
}

// Coalesce rule, contact and participant echoes without postponing a refresh indefinitely.
export function membershipRefreshQueue(refresh: () => void) {
  let timer: ReturnType<typeof setTimeout> | undefined
  return {
    schedule() {
      if (timer !== undefined) return
      timer = setTimeout(() => { timer = undefined; refresh() }, 150)
    },
    cancel() { clearTimeout(timer); timer = undefined },
  }
}

// Rebuild only the loaded window. Old tails might contain people who left the event.
export async function restoreParticipantWindow<T extends { id: string }>(
  first: T[], total: number, loaded: number, next: (offset: number, limit: number) => Promise<T[]>,
) {
  const rows = new Map(first.map(item => [item.id, item]))
  let offset = first.length
  const end = Math.min(total, loaded)
  while (offset < end) {
    const page = await next(offset, Math.min(200, end - offset))
    if (!page.length) break
    page.forEach(item => rows.set(item.id, item))
    offset += page.length
  }
  return Array.from(rows.values())
}
