// Widths refer to the chat workspace, excluding the dashboard and the Eros panel.
export const LIST_ROW_HEIGHT = 76
export const LEFT_PANEL_MIN = 320
export const LEFT_PANEL_MAX = 680
export const RIGHT_PANEL_DEFAULT = 380
export const RIGHT_PANEL_MIN = 340
export const RIGHT_PANEL_MAX = 440
export const CHAT_PANEL_MIN = 480
export const PANEL_SEPARATOR_WIDTH = 8
export const WIDE_PANEL_SEPARATORS_WIDTH = PANEL_SEPARATOR_WIDTH * 2
export const COMPACT_WORKSPACE_MAX = LEFT_PANEL_MIN + CHAT_PANEL_MIN + PANEL_SEPARATOR_WIDTH

// Transition smoothly between 40% on laptops and 30% on wide displays.
// Never replace a saved drag preference with a temporary responsive constraint.
export function chatWorkspace(width: number, preferredList: number | null, details: number) {
  const adaptive = Math.round(Math.max(Math.min(width * 0.4, 440), width * 0.3))
  const listWidth = Math.max(LEFT_PANEL_MIN, Math.min(
    preferredList ?? adaptive, LEFT_PANEL_MAX, Math.floor(width) - CHAT_PANEL_MIN - PANEL_SEPARATOR_WIDTH,
  ))
  const inlineDetailsWidth = listWidth + CHAT_PANEL_MIN + details + WIDE_PANEL_SEPARATORS_WIDTH
  const mode = width < COMPACT_WORKSPACE_MAX ? 'compact' : width >= inlineDetailsWidth ? 'wide' : 'medium'
  return { listWidth, mode } as const
}
