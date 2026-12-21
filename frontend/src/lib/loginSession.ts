import type { AccountOptionsPage, AccountSwitcherOption } from '@/components/AccountSwitcher'

export interface LoginSelection {
  ticket: string
  scope: string
  expiresAt: number
  initial: AccountOptionsPage
  selected: AccountSwitcherOption
}

function validAccountPage(value: unknown): value is AccountOptionsPage {
  const page = value as Partial<AccountOptionsPage> | null
  return page?.success === true && Array.isArray(page.accounts)
    && page.accounts.every(item => item && typeof item.account_id === 'string' && item.account_id
      && typeof item.account_name === 'string' && item.account_name && typeof item.role === 'string')
    && typeof page.total === 'number' && Number.isSafeInteger(page.total) && page.total >= page.accounts.length
    && (!page.has_more || (typeof page.next_cursor === 'string' && page.next_cursor.length > 0))
}

/** The challenge lives only in the login document. It is never a session. */
export function loginSelection(value: unknown, scope: string): LoginSelection | null {
  if (!validAccountPage(value)) return null
  const { login_ticket, expires_in, preferred_account_id } = value as AccountOptionsPage & {
    login_ticket?: unknown; expires_in?: unknown; preferred_account_id?: unknown
  }
  if (typeof login_ticket !== 'string' || !login_ticket || typeof expires_in !== 'number'
    || !Number.isSafeInteger(expires_in) || expires_in <= 0 || expires_in > 180) return null
  const selected = value.accounts.find(item => item.account_id === preferred_account_id) || value.accounts[0]
  if (!selected) return null
  const { accounts, total, has_more, next_cursor } = value
  return {
    ticket: login_ticket, scope, expiresAt: Date.now() + expires_in * 1000, selected,
    initial: { accounts, total, has_more, next_cursor, success: true },
  }
}

export async function loginAccountPage(ticket: string, query: string, cursor: string, signal: AbortSignal) {
  const response = await fetch('/api/auth/login/accounts', {
    method: 'POST',
    credentials: 'include',
    cache: 'no-store',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ login_ticket: ticket, query: query.trim(), cursor, limit: 50 }),
    signal: AbortSignal.any([signal, AbortSignal.timeout(10_000)]),
  })
  if (response.headers.get('X-Clarin-Response') !== '1' || !response.headers.get('content-type')?.includes('application/json')) return null
  const data = await response.json()
  if (response.status === 401 && data?.code === 'login_ticket_expired') return 'expired'
  return response.ok && validAccountPage(data) ? data : null
}

// Remember the last opt-in only for the matching sign-in name. Never store
// the name, account, challenge or cookies. Storage cannot authorize a session.
const preferenceKey = 'clarin:remember_login_v1'
async function preferenceFor(name: string) {
  const input = new TextEncoder().encode('clarin:remember:' + name.trim().toLowerCase())
  const bytes = await crypto.subtle.digest('SHA-256', input)
  return Array.from(new Uint8Array(bytes), byte => byte.toString(16).padStart(2, '0')).join('')
}

export async function rememberLogin(name: string, enabled: boolean) {
  try {
    if (enabled && name.trim()) localStorage.setItem(preferenceKey, await preferenceFor(name))
    else localStorage.removeItem(preferenceKey)
  } catch { /* An optional preference must never prevent sign-in. */ }
}

export async function rememberedLogin(name: string) {
  try {
    const saved = localStorage.getItem(preferenceKey)
    return Boolean(saved && name.trim() && saved === await preferenceFor(name))
  } catch { return false }
}

export function shouldResumeLogin(location: Pick<Location, 'pathname' | 'search'>, marker: string | null) {
  // Offline transitions, recovery links, OAuth and library callbacks each
  // have their own destination and must never be replaced by the dashboard.
  return (location.pathname === '/' || location.pathname === '/login') && !location.search && marker === 'cookie-session'
}
