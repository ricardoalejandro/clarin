import { describe, expect, it, vi } from 'vitest'
import { webcrypto } from 'node:crypto'
import { loginSelection, rememberedLogin, rememberLogin, shouldResumeLogin } from './loginSession'
import { navigateAfterOnlineLogin } from './onlineLoginNavigation'
import { WHITEBOARD_PUBLIC_LIBRARY_CALLBACK_PATH } from './whiteboardPublicLibraries'

describe('online login document boundary', () => {
  it.each([null, '', '/dashboard/chats', '//example.invalid', 'https://example.invalid', 'javascript:alert(1)', '/dashboard/mcp/approvals/00000000-0000-4000-a000-000000000001'])(
    'opens a fresh dashboard document for non-allowlisted next=%s', next => {
      const target = { assign: vi.fn() }
      navigateAfterOnlineLogin(next, target)
      expect(target.assign).toHaveBeenCalledExactlyOnceWith('/dashboard')
    },
  )

  it.each([
    WHITEBOARD_PUBLIC_LIBRARY_CALLBACK_PATH,
    '/oauth/authorize?client_id=qa&state=fixture',
    'https://clarin.naperu.cloud/oauth/authorize?client_id=qa&state=fixture',
  ])('preserves the existing allowlisted return destination %s in a new document', next => {
    const target = { assign: vi.fn() }
    navigateAfterOnlineLogin(next, target)
    expect(target.assign).toHaveBeenCalledExactlyOnceWith(next)
  })
})


describe('login resume and preference safety', () => {
  it.each(['/', '/login'])('resumes %s only through the dashboard verification shell', pathname => {
    expect(shouldResumeLogin({ pathname, search: '' }, 'cookie-session')).toBe(true)
    expect(shouldResumeLogin({ pathname, search: '' }, null)).toBe(false)
    for (const search of ['?offline_reauth=1', '?offline_fresh_login=1', '?reason=idle', '?next=/oauth/authorize', '?reauth=1']) {
      expect(shouldResumeLogin({ pathname, search }, 'cookie-session')).toBe(false)
    }
  })

  it('remembers only the last personal-device choice without persisting an account or credential', async () => {
    vi.stubGlobal('crypto', webcrypto)
    try {
      localStorage.clear()
      await rememberLogin('QA-user', true)
      expect(await rememberedLogin('qa-user')).toBe(true)
      expect(await rememberedLogin('another')).toBe(false)
      expect(localStorage.getItem('token')).toBeNull()
      expect(JSON.stringify(localStorage)).not.toContain('QA-user')
      await rememberLogin('qa-user', false)
      expect(await rememberedLogin('qa-user')).toBe(false)
    } finally { vi.unstubAllGlobals() }
  })

  it('rejects malformed challenges, empty accounts, and unusable pagination', () => {
    const page = { success: true, total: 1, login_ticket: 'synthetic', expires_in: 180, has_more: false,
      accounts: [{ account_id: 'a', account_name: 'A', role: 'admin' }] }
    expect(loginSelection(page, 'active')?.selected.account_id).toBe('a')
    expect(loginSelection({ ...page, accounts: [] }, 'active')).toBeNull()
    expect(loginSelection({ ...page, accounts: [{}] }, 'active')).toBeNull()
    expect(loginSelection({ ...page, has_more: true }, 'active')).toBeNull()
    expect(loginSelection({ ...page, expires_in: 0 }, 'active')).toBeNull()
    expect(loginSelection({ ...page, login_ticket: null }, 'active')).toBeNull()
  })
})
