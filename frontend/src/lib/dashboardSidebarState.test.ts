import { describe, expect, it } from 'vitest'
import { chatSidebarPreferenceKey, dashboardSidebarHeaderState, readChatSidebarCollapsed } from './dashboardSidebarState'

describe('dashboard sidebar header', () => {
  it('keeps the Chats default compact and remembers an expansion only for its account and actor', () => {
    const key = chatSidebarPreferenceKey('a', 'one')!
    localStorage.setItem('sidebar_collapsed', 'false')
    expect(readChatSidebarCollapsed(key)).toBe(true)
    localStorage.setItem(key, 'false')
    expect(readChatSidebarCollapsed(key)).toBe(false)
    expect(readChatSidebarCollapsed(chatSidebarPreferenceKey('b', 'one'))).toBe(true)
    expect(readChatSidebarCollapsed(chatSidebarPreferenceKey('a', 'two'))).toBe(true)
    expect(readChatSidebarCollapsed(chatSidebarPreferenceKey(undefined, 'one'))).toBe(true)
    localStorage.setItem(key, 'invalid')
    expect(readChatSidebarCollapsed(key)).toBe(true)
    localStorage.removeItem(key)
    localStorage.removeItem('sidebar_collapsed')
  })

  it('replaces the brand with a single expand control when collapsed', () => {
    expect(dashboardSidebarHeaderState(true, false)).toEqual({ compact: true, showBrand: false, showExpandControl: true, showCollapseControl: false })
  })

  it('keeps the complete brand on expanded and mobile surfaces', () => {
    expect(dashboardSidebarHeaderState(false, false).showBrand).toBe(true)
    expect(dashboardSidebarHeaderState(true, true).showBrand).toBe(true)
  })
})
