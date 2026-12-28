import { describe, expect, it } from 'vitest'
import { confirmation, contactChange, contactHint, initialDraft, invalidatesPreview, missingChoice, readPreview, reviewChanged, reviewTarget, updateSelection, type Preview, type Selection } from './contactReview'

const target = reviewTarget(['a', 'b', 'c'])!
const preview = readPreview(target, {
  ...target, contacts: [{ id: 'a' }, { id: 'b' }, { id: 'c' }], token: 'test-plan',
  fields: [{ field: 'custom_name', label: 'Nombre visible', final_value: 'Demo' }, { field: 'notes', label: 'Notas', final_value: 'Una nota' }],
  google_ids: ['a', 'c'], events: [{ event_id: 'e', stages: [{ id: '__unassigned__', name: 'Sin etapa' }] }],
  tags: [{ id: 'tag', name: 'A' }], phones: ['1234'],
} as unknown as Preview)!

describe('contact review scope', () => {
  it('distinguishes individual marks from selecting all, including after pruning', () => {
    const empty: Selection = { ids: new Set(), bulk: false }
    const bulk = updateSelection(empty, { type: 'all', ids: ['a', 'b', 'c'] })
    const pruned = updateSelection(bulk, { type: 'toggle', id: 'c' })
    expect(pruned.bulk).toBe(true)
    const first = updateSelection(updateSelection(pruned, { type: 'clear' }), { type: 'toggle', id: 'b' })
    const explicit = updateSelection(first, { type: 'toggle', id: 'a' })
    expect(explicit.ids).toEqual(pruned.ids)
    expect(explicit.bulk).toBe(false)
    expect(updateSelection(explicit, { type: 'remove', ids: ['b'] }).ids).toEqual(new Set(['a']))
    expect(reviewTarget(['a', 'a'])).toBeNull()
    expect(reviewTarget(['a', 'b', 'b'], 'contacts', 'b')).toEqual({ kind: 'contacts', keep_id: 'b', merge_ids: ['a'] })
    expect(reviewTarget(['a', 'b'], 'chats')).toBeNull()
  })

  it('rejects incomplete, mismatched and conflicting plans', () => {
    expect(readPreview(target, { ...preview, token: '' })).toBeNull()
    expect(readPreview(target, { ...preview, merge_ids: ['b', 'b'] })).toBeNull()
    expect(readPreview(target, { ...preview, contacts: [{ id: 'a' }, { id: 'c' }] })).toBeNull()
    expect(readPreview(target, { ...preview, contacts: preview.contacts.map(c => ({ ...c, is_group: true })) })).toBeNull()
    expect(confirmation(target, { ...preview, conflict: 'Conflicto' }, initialDraft(preview))).toBeNull()
    expect(contactHint({ id: 'a', whatsapp_username: 'demo' })).toBe('Sin teléfono principal')
    expect(contactHint({ id: 'a', has_extra_phone: true })).toBe('Con teléfono adicional')
    expect(contactHint({ id: 'a', has_extra_phone: false })).toBe('Sin teléfono registrado')
    expect(contactHint({ id: 'b', phone: '+0000001234' })).toBe('…1234')
  })

  it('requires real choices, preserves deliberate clears and excludes unchecked edits', () => {
    const draft = initialDraft(preview)
    expect(missingChoice(preview, draft)).toContain('Google')
    draft.google_id = 'c'
    expect(missingChoice(preview, draft)).toContain('etapa')
    draft.event_stages.e = '__unassigned__'
    expect(missingChoice(preview, draft)).toBe('')
    draft.tag_ids = []
    draft.edits = { notes: '', custom_name: 'Demo', whatsapp_username: 'ignore' }
    expect(confirmation(target, preview, draft)).toEqual({
      ...target, token: preview.token, tag_ids: [], edits: { notes: '' }, google_id: 'c', event_stages: { e: '__unassigned__' },
    })
    draft.edits.phone = 'invalid'
    expect(confirmation(target, preview, draft)).toBeNull()
  })

  it('sends a chat-only operation without contact or Google changes', () => {
    const chat = reviewTarget(['a'], 'chats')!
    const history = { ...preview, ...chat, contacts: [{ id: 'a' }] }
    expect(confirmation(chat, history, initialDraft(history))).toEqual({ ...chat, token: 'test-plan' })
  })

  it('invalidates member or route changes without reacting to messages or unrelated contacts', () => {
    expect(invalidatesPreview({ event: 'contact_update', data: { contact: { id: 'a' } } }, target)).toBe(true)
    expect(invalidatesPreview({ event: 'contact_update', data: { contact_id: 'unrelated' } }, target)).toBe(false)
    const raw = { event: 'contact_update', action: 'merged', contact_id: 'other', merge_ids: ['b'] }
    expect(contactChange(raw)?.removed).toEqual(['b'])
    expect(invalidatesPreview(raw, target)).toBe(true)
    expect(reviewChanged(raw)).toBe(true)
    expect(reviewChanged({ event: 'contact_update', data: { action: 'review_changed' } })).toBe(true)
    expect(invalidatesPreview({ event: 'chat_continuity_reconciled' }, target)).toBe(true)
    expect(invalidatesPreview({ event: 'new_message' }, target)).toBe(false)
  })
})
