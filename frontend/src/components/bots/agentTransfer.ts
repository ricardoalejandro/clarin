import { blankProfile, type AIRequestPolicy, type Profile } from './botStudio'
import { policyRows } from './designProfile'
import { maxInstructions, maxInstructionTotal, type Instruction } from './instructions'

export const keys = ['voice', 'personality', 'instructions', 'requests', 'examples', 'knowledge', 'agenda', 'images'] as const
export type SectionKey = typeof keys[number]
export type Choice = {
  sections: SectionKey[]
  replace: SectionKey[]
  skip_rows: string[]
  accept_policy: boolean
}
export const emptyChoice = (): Choice => ({ sections: [], replace: [], skip_rows: [], accept_policy: false })
export const maxFileBytes = 55 * 1024 * 1024

export type Official = {
  template: string; version: string
  editable_instructions: { key: string; text: string; disabled: boolean }[]
  proposed_request_policy: AIRequestPolicy
}
export type SignedAgentFile = {
  format: string; schema_version: number; signature: string
  sections: {
    voice?: { version: string }
    personality?: Pick<Profile, 'tone' | 'personality'>
    instructions?: { topics: string; boundaries: string; rows: Instruction[] }
    requests?: { policy: AIRequestPolicy; rows: Instruction[] }
    examples?: { text?: string; dialogues?: Profile['dialogues'] }
    knowledge?: { text?: string; entries?: Profile['knowledge_entries'] }
    agenda?: Pick<Profile, 'articles' | 'sessions'>
  }
  assets?: { id: string; ext: '.png' | '.jpg'; data: string }[]
}
export type Picture = { label: string; src: string }
export type TransferResult = {
  success?: boolean; account_id?: string; bot_id?: string
  external_available?: boolean; external_copy?: boolean; voice_excluded?: boolean
  templates?: Official[]; token?: string; key_revision?: number
  source_rows?: Record<string, string>
  file?: SignedAgentFile; sections?: SignedAgentFile['sections']; available?: SectionKey[]
  images?: { thumbnail: string; name: string }[]
  draft?: Profile; same_draft?: boolean; warnings?: string[]
}

export function fileView(parts: SignedAgentFile['sections']): Profile {
  return {
    ...blankProfile,
    voice: parts.voice?.version,
    ...parts.personality,
    topics: parts.instructions?.topics || '',
    boundaries: parts.instructions?.boundaries || '',
    instructions: [...(parts.instructions?.rows || []), ...(parts.requests?.rows || [])],
    request_policy: parts.requests?.policy,
    examples: parts.examples?.text || '', dialogues: parts.examples?.dialogues,
    knowledge: parts.knowledge?.text || '', knowledge_entries: parts.knowledge?.entries,
    ...parts.agenda,
  }
}

export function rowsByKind(p: Profile, requests: boolean) {
  const source = new Set(policyRows(p.request_policy))
  return (p.instructions || []).filter(i => source.has(i.id) === requests)
}

export function hasContent(p: Profile, key: SectionKey) {
  switch (key) {
    case 'voice': return !!p.voice
    case 'personality': return !!p.personality || (p.tone !== 'friendly' && p.tone !== 'inherit')
    case 'instructions': return !!(rowsByKind(p, false).length || p.topics || p.boundaries)
    case 'requests': return !!p.request_policy?.enabled
    case 'examples': return !!(p.dialogues?.length || p.examples)
    case 'knowledge': return !!(p.knowledge_entries?.length || p.knowledge)
    case 'agenda': return !!(p.articles?.length || p.sessions?.length)
    case 'images': return !!p.articles?.some(a => a.image_id)
  }
}

export function sectionsFor(p: Profile) {
  return keys.filter(k => k === 'personality' || hasContent(p, k))
}

export function toggle<T>(values: T[], value: T) {
  return values.includes(value) ? values.filter(v => v !== value) : [...values, value]
}

export function changeSection(selection: Choice, key: SectionKey): Choice {
  return {
    ...selection,
    sections: toggle(selection.sections, key),
    replace: selection.replace.filter(section => section !== key),
    skip_rows: key === 'instructions' ? [] : selection.skip_rows,
    accept_policy: key === 'requests' ? false : selection.accept_policy,
  }
}

export function rowCapacity(p: Profile, incoming: Profile, choice: Choice) {
  const current = [...(!choice.replace.includes('requests') ? rowsByKind(p, true) : []),
    ...(!choice.replace.includes('instructions') ? rowsByKind(p, false) : [])]
  const selected = [...(choice.sections.includes('requests') ? rowsByKind(incoming, true) : []),
    ...(choice.sections.includes('instructions') ? rowsByKind(incoming, false).filter(i => !choice.skip_rows.includes(i.id)) : [])]
  const length = (rows: Instruction[]) => rows.reduce((sum, r) => sum + Array.from(r.text.trim()).length, 0)
  const free = maxInstructions - current.length, remaining = maxInstructionTotal - length(current)
  if (selected.length > free || length(selected) > remaining) {
    return `Caben ${free} instrucciones y ${remaining} caracteres. Elegiste ${selected.length} y ${length(selected)}. Quita filas o elige Reemplazar.`
  }
  return ''
}

export function exportFile(file: SignedAgentFile) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(file)], { type: 'application/json' }))
  try {
    const link = document.createElement('a')
    link.href = url
    link.download = 'agente.clarin-agent.json'
    link.click()
  } finally {
    window.setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
}
