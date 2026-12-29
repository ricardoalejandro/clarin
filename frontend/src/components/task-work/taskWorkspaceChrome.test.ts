import { describe, expect, it } from 'vitest'
import { taskToolbarLayout, taskWorkspaceShortcut, showIndependentListsHeading, taskGroupingTriggerText, taskWorkspaceChromeDensity } from './taskWorkspaceChrome'

describe('taskWorkspaceChrome', () => {
  it('derives chrome density from the measured workspace width', () => {
    expect(taskWorkspaceChromeDensity(0)).toBe('comfortable')
    expect(taskWorkspaceChromeDensity(759)).toBe('narrow')
    expect(taskWorkspaceChromeDensity(760)).toBe('compact')
    expect(taskWorkspaceChromeDensity(1099)).toBe('compact')
    expect(taskWorkspaceChromeDensity(1100)).toBe('comfortable')
  })

  it('keeps the grouping trigger informative without crowding narrow workspaces', () => {
    expect(taskGroupingTriggerText('none', 'comfortable')).toBe('Agrupar: Sin agrupación')
    expect(taskGroupingTriggerText('assignee', 'compact')).toBe('Responsable')
    expect(taskGroupingTriggerText('status', 'narrow')).toBe('')
  })

  it('hides an empty independent-list heading until it communicates state or a drop target', () => {
    expect(showIndependentListsHeading(0, 'ready', false)).toBe(false)
    expect(showIndependentListsHeading(1, 'ready', false)).toBe(true)
    expect(showIndependentListsHeading(0, 'loading', false)).toBe(true)
    expect(showIndependentListsHeading(0, 'error', false)).toBe(true)
    expect(showIndependentListsHeading(0, 'ready', true)).toBe(true)
  })
})

describe('Work toolbar layout and keyboard ownership', () => {
  it('uses the remaining canvas after docking and leaves room for search and creation', () => {
    expect(taskToolbarLayout(320)).toMatchObject({ compactCreate: true, stacked: true, searchOverTitle: true })
    expect(taskToolbarLayout(320, true).stacked).toBe(true)
    expect(taskToolbarLayout(375, true).stacked).toBe(false)
    expect(taskToolbarLayout(480)).toMatchObject({ compactTools: true, stacked: true, searchLabel: false })
    expect(taskToolbarLayout(650)).toMatchObject({ compactTools: true, stacked: false, searchOverTitle: false })
    expect(taskToolbarLayout(1020)).toMatchObject({ compactTools: false, stacked: false, searchLabel: true })
  })

  it('does not intercept shortcuts owned by forms, composition, menus, browser or repeated presses', () => {
    const key = (key: string, init?: KeyboardEventInit) => new KeyboardEvent('keydown', { key, ...init })
    expect(taskWorkspaceShortcut(key('n'))).toBe('create')
    expect(taskWorkspaceShortcut(key('/'))).toBe('search')
    for (const init of [{ metaKey: true }, { ctrlKey: true }, { altKey: true }, { repeat: true }, { isComposing: true }]) {
      expect(taskWorkspaceShortcut(key('n', init))).toBeUndefined()
    }
    for (const selector of ['textarea', 'input', 'select', 'div']) {
      const target = document.createElement(selector)
      target.setAttribute('contenteditable', 'true')
      const event = key('/')
      target.dispatchEvent(event)
      expect(taskWorkspaceShortcut(event)).toBeUndefined()
    }
    const dialog = document.createElement('div')
    dialog.setAttribute('role', 'dialog')
    const button = dialog.appendChild(document.createElement('button'))
    const event = key('n')
    button.dispatchEvent(event)
    expect(taskWorkspaceShortcut(event)).toBeUndefined()
  })
})
