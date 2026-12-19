export function chatSidebarPreferenceKey(account?: string, user?: string) {
  return account && user ? `clarin:chats:sidebar:${account}:${user}` : null
}

export function readChatSidebarCollapsed(key: string | null) {
  try {
    // Only an explicit expansion overrides the compact default in Chats.
    return !key || localStorage.getItem(key) !== 'false'
  } catch { return true }
}

export function dashboardSidebarHeaderState(collapsed: boolean, mobileOpen: boolean) {
  const compact = collapsed && !mobileOpen
  return {
    compact,
    showBrand: !compact,
    showExpandControl: compact,
    showCollapseControl: !compact,
  }
}
