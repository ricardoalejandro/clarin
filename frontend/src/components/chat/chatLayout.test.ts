import { describe, expect, it } from 'vitest'
import { CHAT_PANEL_MIN, LEFT_PANEL_MAX, RIGHT_PANEL_DEFAULT, chatWorkspace } from './chatLayout'

describe('inbox panel geometry', () => {
  it('uses the actual workspace, switching to one surface before the chat becomes too narrow', () => {
    expect(chatWorkspace(807, null, 380).mode).toBe('compact')
    expect(chatWorkspace(808, null, 380)).toEqual({ listWidth: 320, mode: 'medium' })
    expect(chatWorkspace(1024, null, 380).listWidth).toBe(410)
    expect(chatWorkspace(1616, null, 380)).toEqual({ listWidth: 485, mode: 'wide' })
    expect(chatWorkspace(3000, null, 380).listWidth).toBe(LEFT_PANEL_MAX)
  })

  it('keeps room for the chat, including the separators, on every resize', () => {
    for (let width = 808; width <= 2200; width++) {
      const { listWidth, mode } = chatWorkspace(width, null, RIGHT_PANEL_DEFAULT)
      const remaining = width - listWidth - (mode === 'wide' ? RIGHT_PANEL_DEFAULT + 16 : 8)
      expect(remaining).toBeGreaterThanOrEqual(CHAT_PANEL_MIN)
      expect(listWidth - chatWorkspace(width - 1, null, RIGHT_PANEL_DEFAULT).listWidth).toBeLessThanOrEqual(1)
    }
  })

  it('respects a manual preference and restores it after temporary constraints disappear', () => {
    expect(chatWorkspace(920, 540, 380).listWidth).toBe(432)
    expect(chatWorkspace(1500, 540, 380)).toEqual({ listWidth: 540, mode: 'wide' })
    expect(chatWorkspace(1500, null, 380).listWidth).toBe(450)
  })
})
