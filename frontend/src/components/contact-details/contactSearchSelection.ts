import { updateSelection } from '@/components/contact-review/contactReview'

export const emptyContactSelection = () => ({ ids: new Set<string>(), bulk: false, compareOnly: new Set<string>() })
type Selection = ReturnType<typeof emptyContactSelection>
type Action = Parameters<typeof updateSelection>[1] | { type: 'related'; id: string } | { type: 'clearRelated' }

/** Only ids may be used for batch actions. Related records can enter the review by individual intent only. */
export function contactSearchSelection(state: Selection, action: Action): Selection {
  if (action.type === 'clearRelated') return { ...state, compareOnly: new Set() }
  if (action.type === 'clear') return emptyContactSelection()
  if (action.type === 'all') {
    if (state.compareOnly.size) return state
    return { ...state, ...updateSelection(state, action) }
  }
  if (action.type === 'related' && state.bulk) return state
  if ('ids' in action) {
    const compareOnly = new Set(state.compareOnly)
    action.ids.forEach(id => compareOnly.delete(id))
    return { ...updateSelection(state, action), compareOnly }
  }
  if (state.compareOnly.has(action.id) || action.type === 'related' && !state.ids.has(action.id)) {
    const compareOnly = new Set(state.compareOnly)
    if (!compareOnly.delete(action.id)) compareOnly.add(action.id)
    return { ...state, compareOnly }
  }
  return { ...state, ...updateSelection(state, { type: 'toggle', id: action.id }) }
}
