import { expect, it } from 'vitest'
import { followIssue, initialFollow, sameFollow } from './followUp'
import { profileDiffers, blankProfile } from './botStudio'
import { validConversationPage } from './agentConversations'

it('conserva agentes anteriores sin seguimientos y detecta una configuración nueva', () => {
  expect(initialFollow.enabled).toBe(false)
  expect(followIssue()).toBe('')
  expect(followIssue(initialFollow)).toBe('')
  const policy = { ...initialFollow, enabled: true }
  expect(sameFollow(policy, { ...policy })).toBe(true)
  expect(sameFollow(policy, { ...policy, days: 31 })).toBe(false)
  expect(profileDiffers(blankProfile, { ...blankProfile, follow_up: policy })).toBe(true)
})

it('rechaza revisiones superpuestas o posteriores al séptimo día', () => {
  for (const patch of [
    { days: 0 },
    { days: 128 },
    { start: 20 },
    { second: 2 },
    { third: 168 },
    { third: 2 },
    { third: 4, second: 0 },
    { end: 25 },
    { first: 0 },
    { first: 1.5 },
  ]) {
    expect(followIssue({ ...initialFollow, ...patch })).not.toBe('')
  }
  expect(followIssue({ ...initialFollow, first: 1, second: 0 })).toBe('')
})

it('rechaza estados de seguimiento desconocidos y sugerencias fuera de contrato', () => {
  const result = (patch: object) =>
    validConversationPage(
      {
        publication_id: 'p',
        account_id: 'a',
        conversations: [
          {
            id: 'qa',
            phone: '51900000001',
            version: 'c'.repeat(64),
            state: 'automatic',
            name: 'Ana',
            ...patch,
          },
        ],
      },
      'a',
      'p'
    )
  expect(result({})).toBe(true)
  expect(result({ suggestions: 'true' })).toBe(false)
  expect(result({ follows: [{ id: 'abc', version: 'def', title: 'Taller', status: 'extra' }] })).toBe(false)
})
