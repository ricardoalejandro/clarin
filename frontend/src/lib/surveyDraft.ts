export const DRAFT_LIFETIME = 24 * 60 * 60 * 1000
const prefix = 'clarin:survey-draft:v1:'

export interface SurveyDraft {
  survey: string
  token: string
  started: string
  current: string
  answers: Record<string, string>
  uploads: Record<string, string>
  remember: boolean
}

// Recipient links are bearer credentials. Never put the link or token in localStorage.
export async function surveyDraftKey(slug: string, recipient: string) {
  if (!recipient) return prefix + slug + ':public'
  try {
    const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(recipient))
    return prefix + slug + ':' + Array.from(new Uint8Array(hash), n => n.toString(16).padStart(2, '0')).join('')
  } catch { return '' }
}

function strings(value: unknown) {
  return value && typeof value === 'object' && !Array.isArray(value) &&
    Object.values(value).every(entry => typeof entry === 'string')
}

function read(storage: Storage, key: string): SurveyDraft | null {
  const raw = storage.getItem(key)
  if (!raw) return null
  try {
    const d = JSON.parse(raw)
    const age = Date.now() - Date.parse(d.started)
    if (age >= 0 && age < DRAFT_LIFETIME && typeof d.token === 'string' && d.token &&
      typeof d.survey === 'string' && typeof d.current === 'string' && typeof d.remember === 'boolean' &&
      strings(d.answers) && strings(d.uploads)) return d
  } catch { /* remove corrupt drafts */ }
  storage.removeItem(key)
  return null
}

export function loadSurveyDraft(key: string): SurveyDraft | null {
  if (!key) return null
  let current: SurveyDraft | null = null
  try { current = read(sessionStorage, key) } catch { /* session storage disabled */ }
  try {
    // Remove abandoned drafts on the next visit, including other surveys.
    for (let i = localStorage.length - 1; i >= 0; --i) {
      const other = localStorage.key(i)
      if (other?.startsWith(prefix) && other !== key) read(localStorage, other)
    }
    const saved = read(localStorage, key)
    return current || (saved?.remember ? saved : null)
  } catch { return current }
}

export function clearSurveyDraft(key: string, token: string) {
  if (!key) return
  for (const kind of ['sessionStorage', 'localStorage'] as const) {
    try {
      const storage = window[kind]
      if (read(storage, key)?.token === token) storage.removeItem(key)
    } catch { /* Storage is optional. */ }
  }
}

export function saveSurveyDraft(key: string, draft: SurveyDraft): boolean {
  if (!key || Date.now() - Date.parse(draft.started) >= DRAFT_LIFETIME) {
    clearSurveyDraft(key, draft.token)
    return false
  }
  const data = JSON.stringify(draft)
  let saved = false
  try {
    sessionStorage.setItem(key, data)
    saved = true
  } catch { /* A private browser may disallow storage. */ }
  try {
    if (draft.remember) {
      localStorage.setItem(key, data)
      return true
    }
    if (read(localStorage, key)?.token === draft.token) localStorage.removeItem(key)
  } catch { if (draft.remember) return false }
  return saved
}
