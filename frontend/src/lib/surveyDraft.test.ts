import { afterEach, expect, it, vi } from 'vitest'
import { clearSurveyDraft, DRAFT_LIFETIME, loadSurveyDraft, saveSurveyDraft, surveyDraftKey } from './surveyDraft'

const draft = { survey: 'survey', token: 'respondent', started: new Date().toISOString(), current: 'one',
  answers: { one: 'texto' }, uploads: {}, remember: false }
afterEach(() => { sessionStorage.clear(); localStorage.clear(); vi.restoreAllMocks() })

it('keeps progress within the tab by default and persists only with consent', async () => {
  const key = await surveyDraftKey('example', '')
  expect(saveSurveyDraft(key, draft)).toBe(true)
  expect(loadSurveyDraft(key)).toEqual(draft)
  expect(localStorage.length).toBe(0)
  expect(saveSurveyDraft(key, { ...draft, remember: true })).toBe(true)
  sessionStorage.clear()
  expect(loadSurveyDraft(key)?.answers).toEqual(draft.answers)
  saveSurveyDraft(key, draft)
  expect(localStorage.length).toBe(0)
  clearSurveyDraft(key, 'other')
  expect(loadSurveyDraft(key)).toEqual(draft)
  clearSurveyDraft(key, draft.token)
  expect(loadSurveyDraft(key)).toBeNull()
})

it('discards corrupt or expired drafts and does not require storage', async () => {
  const key = await surveyDraftKey('example', '')
  sessionStorage.setItem(key, '{')
  expect(loadSurveyDraft(key)).toBeNull()
  saveSurveyDraft(key, { ...draft, remember: true })
  vi.spyOn(Date, 'now').mockReturnValue(Date.parse(draft.started) + DRAFT_LIFETIME)
  expect(loadSurveyDraft(key)).toBeNull()
  expect(localStorage.length + sessionStorage.length).toBe(0)
  vi.restoreAllMocks()
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
  expect(saveSurveyDraft(key, draft)).toBe(false)
})

it('never includes a recipient credential in persistent storage keys', async () => {
  const key = await surveyDraftKey('example', 'private-token')
  expect(key).not.toContain('private-token')
  expect(key).not.toBe(await surveyDraftKey('example', ''))
})
