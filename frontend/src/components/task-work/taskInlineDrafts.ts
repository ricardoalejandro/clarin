'use client'

import { createContext } from 'react'
import type { TaskPriority } from '@/types/task'
import type { TaskCreateOperation } from './taskCreateOperation'

export interface QuickTaskDraft {
  open: boolean
  title: string
  listId: string
  ownerId: string
  priority: TaskPriority
  dueDate: string
  saving: boolean
  operation: TaskCreateOperation | null
  error: string
}

/** One in-memory collection per mounted workspace and actor. A pending POST
 * can settle while its list is hidden or while its composer is remounting. */
export function createTaskInlineDrafts() {
  const entries = new Map<string, QuickTaskDraft>()
  const listeners = new Set<() => void>()
  return {
    read: (key: string) => entries.get(key),
    write(key: string, draft: QuickTaskDraft | null) {
      if (draft) entries.set(key, draft)
      else entries.delete(key)
      listeners.forEach(listener => listener())
    },
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
  }
}

export const TaskInlineDraftContext = createContext<{
  scope: string
  drafts: ReturnType<typeof createTaskInlineDrafts>
} | null>(null)
