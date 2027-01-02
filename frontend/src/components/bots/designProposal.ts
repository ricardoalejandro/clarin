import { sameFollow } from './followUp'
import { sameContext, validContext } from './conversationContext'
import { defaultBotModel, reservationIssue, sameAgenda, type Profile, type Section } from './botStudio'
import { instructionError, instructionChanges, validInstructionProposal } from './instructions'
import { knowledgeError, policySignature, policySummary, validEntryProposal, validRequestProposal } from './designProfile'
import type { Proposal } from './useBotWorkspace'

const labels = {
  name: 'Nombre',
  tone: 'Tono de voz',
  personality: 'Personalidad',
  topics: 'Qué puede responder',
  boundaries: 'Cuándo derivar al equipo',
  knowledge: 'Información verificada',
  examples: 'Ejemplos',
}
const transferLabels = {
  handoff_mode: 'Atención humana',
  handoff_prompt: 'Antes de derivar',
  handoff_notice: 'Aviso al derivar',
}
const transfers = Object.keys(transferLabels) as Array<keyof typeof transferLabels>
const explain = (value?: string) => (value === 'confirm' || value === 'direct' ? 'Pedir confirmación' : value || '')
export const tones = { friendly: 'Cercano', professional: 'Profesional', concise: 'Directo', inherit: 'Heredado' }
const fields = Object.keys(labels) as Array<keyof typeof labels>

const normalize = (text: string) => text.trim().toLowerCase().replace(/\s+/gu, ' ')

export function dialogueError(profile: Profile) {
  const examples = profile.dialogues ?? []
  if (!Array.isArray(examples) || examples.length > 20) return 'Usa hasta 20 ejemplos.'
  const ids = new Set<string>()
  const questions = new Set<string>()
  let length = 0
  for (const row of examples) {
    if (
      !row ||
      typeof row.id !== 'string' ||
      !row.id.trim() ||
      row.id.length > 64 ||
      ids.has(row.id) ||
      Object.keys(row).some((k) => !['id', 'question', 'answer', 'disabled'].includes(k)) ||
      (row.disabled !== undefined && typeof row.disabled !== 'boolean')
    )
      return 'Comprueba la identidad de los ejemplos.'
    ids.add(row.id)
    if (
      typeof row.question !== 'string' ||
      typeof row.answer !== 'string' ||
      !row.question.trim() ||
      !row.answer.trim()
    )
      return 'Completa la pregunta y la respuesta.'
    const a = Array.from(row.question.trim()).length
    const b = Array.from(row.answer.trim()).length
    if (a > 600 || b > 1200) return 'Usa hasta 600 caracteres por pregunta y 1200 por respuesta.'
    length += a + b
    if (length > 8000) return 'Los ejemplos admiten 8000 caracteres en total.'
    const key = normalize(row.question)
    if (questions.has(key)) return 'Ya tienes un ejemplo con esta pregunta.'
    questions.add(key)
  }
  return ''
}

// Count Unicode code points after trimming, as the server does. A browser
// maxlength counts UTF-16 units and would truncate otherwise valid emojis.
const textLimits = [
  ['name', 64, 'profile', 'Nombre'],
  ['personality', 1000, 'profile', 'Personalidad'],
  ['topics', 1500, 'profile', 'Qué puede responder'],
  ['boundaries', 1500, 'profile', 'Cuándo derivar'],
  ['handoff_prompt', 500, 'handoff', 'Antes de derivar'],
  ['handoff_notice', 500, 'handoff', 'Cuando acepta'],
  ['examples', 2000, 'examples', 'Ejemplos anteriores'],
] as const

export function designInputIssue(profile: Profile): { section: Section; message: string } | undefined {
  for (const [field, max, section, label] of textLimits) {
    if (Array.from((profile[field] ?? '').trim()).length > max)
      return { section, message: label + ' admite hasta ' + max + ' caracteres.' }
  }
  for (const article of profile.articles ?? []) {
    if (Array.from(article.text.trim()).length > 3000 || Array.from((article.send_when ?? '').trim()).length > 300)
      return { section: 'agenda', message: 'Usa hasta 3000 caracteres de contenido y 300 para indicar cuándo enviar la imagen.' }
  }
  const instructions = instructionError(profile.instructions ?? [])
  if (instructions) return { section: 'instructions', message: instructions }
  const examples = dialogueError(profile)
  if (examples) return { section: 'examples', message: examples }
  const knowledge = knowledgeError(profile)
  if (knowledge) return { section: 'knowledge', message: knowledge }
}

export function validProposal(proposal: Proposal | undefined, input: Profile): proposal is Proposal {
  const next = proposal?.profile
  return (
    !!next &&
    typeof proposal?.message === 'string' &&
    !!proposal.message.trim() &&
    Array.from(proposal.message).length <= 600 &&
    [proposal.clarification_scope, proposal.resolved_scope].every(
      (scope) => scope === undefined || (typeof scope === 'string' && Array.from(scope).length <= 100)
    ) &&
    (input.model || defaultBotModel) === (next.model || defaultBotModel) &&
    Object.hasOwn(tones, next.tone) &&
    (next.tone !== 'inherit' || !!input.voice) &&
    Object.keys(next).every(
      (field) =>
        [
          'model',
          'instructions',
          'dialogues',
          'memory_enabled',
          'conversation_context',
          'follow_up',
          'event_ids',
          'articles',
          'avatar',
          'sessions',
          'voice',
          'knowledge_entries',
          'request_policy',
        ].includes(field) ||
        Object.hasOwn(transferLabels, field) ||
        Object.hasOwn(labels, field)
    ) &&
    fields.every((field) => typeof next[field] === 'string' && (!input[field].trim() || !!next[field].trim())) &&
    !/[\r\n\t]/.test(next.name) &&
    textLimits.every(([field, limit]) =>
        typeof (next[field] ?? '') === 'string' && Array.from((next[field] ?? '').trim()).length <= limit) &&
    input.avatar === next.avatar &&
    input.voice === next.voice &&
    input.examples === next.examples &&
    (next.memory_enabled === undefined || typeof next.memory_enabled === 'boolean') &&
    !!input.memory_enabled === !!next.memory_enabled &&
    sameFollow(input.follow_up,next.follow_up) && validContext(next.conversation_context) && sameContext(input.conversation_context, next.conversation_context) &&
    [next.articles, next.sessions, next.event_ids, next.dialogues, next.knowledge_entries, next.instructions].every(
      (list) => list === undefined || Array.isArray(list)
    ) &&
    (next.articles ?? []).every(
      (row) =>
        !!row &&
        Object.keys(row).every((key) =>
          ['id', 'title', 'text', 'image_id', 'send_when', 'from', 'until', 'disabled'].includes(key)
        )
    ) &&
    (next.sessions ?? []).every(
      (row) =>
        !!row &&
        Object.keys(row).every((key) =>
          ['id', 'activity_id', 'title', 'starts_at', 'location', 'disabled', 'auto_reserve', 'manual_reminder'].includes(key)
        )
    ) &&
    !reservationIssue(next.sessions ?? []) && sameAgenda(input, next) &&
    !dialogueError(next) &&
    (!next.handoff_mode || next.handoff_mode === 'direct' || next.handoff_mode === 'confirm') &&
    transfers.every(
      (key) => (!input[key] || !!next[key]) && (next[key] === undefined || typeof next[key] === 'string')
    ) &&
    (next.dialogues || []).length >= (input.dialogues || []).length &&
    (next.dialogues || []).every((row, i) => {
      const original = input.dialogues?.[i]
      return (
        !input.dialogues?.some(
          (other) => other.id !== row.id && normalize(other.question) === normalize(row.question)
        ) && (original ? original.id === row.id && !!original.disabled === !!row.disabled && (!original.disabled || (row.question === original.question && row.answer === original.answer)) : !row.disabled)
      )
    }) &&
    validInstructionProposal(input.instructions, next.instructions) &&
    validEntryProposal(input, next) &&
    (input.knowledge_entries ?? []).every((row, i) => !row.disabled ||
      (next.knowledge_entries?.[i]?.text === row.text && next.knowledge_entries[i].title === row.title)) &&
    validRequestProposal(input, next)
  )
}

export type DraftChange = {
  id: string
  label: string
  before?: string
  after: string
  rule?: 'Nueva' | 'Editada'
  paused?: boolean
}

export function draftChanges(base: Profile, next: Profile): DraftChange[] {
  const changes = instructionChanges(base.instructions, next.instructions).map<DraftChange>(
    ({ row, before, number }) => ({
      id: row.id,
      label: 'Instrucción ' + number,
      before,
      after: row.text,
      rule: before ? 'Editada' : 'Nueva',
      paused: row.disabled,
    })
  )
  if (policySignature(base.request_policy) !== policySignature(next.request_policy))
    changes.unshift({
      id: 'request_policy',
      label: 'Datos de las solicitudes',
      before: policySummary(base),
      after: policySummary(next),
    })
  next.knowledge_entries?.forEach((row, i) => {
    const old = base.knowledge_entries?.[i]
    if (row.title === old?.title && row.text === old.text) return
    changes.push({
      id: 'entry-' + row.id,
      label: 'Información verificada · ' + (i + 1),
      before: old ? old.title + '\n' + old.text : undefined,
      after: row.title + '\n' + row.text,
      paused: row.disabled,
    })
  })
  for (const field of fields) {
    if (next[field] === base[field]) continue
    changes.push({
      id: field,
      label: labels[field],
      before: field === 'tone' ? tones[base.tone] : base[field],
      after: field === 'tone' ? tones[next.tone] : next[field],
    })
  }
  for (const field of transfers)
    if ((base[field] || '') !== (next[field] || '')) {
      changes.push({
        id: field,
        label: transferLabels[field],
        before: explain(base[field]),
        after: explain(next[field]),
      })
    }
  next.dialogues?.forEach((d, i) => {
    const old = base.dialogues?.[i]
    if (old?.question === d.question && old.answer === d.answer) return
    changes.push({
      id: 'example-' + d.id,
      label: 'Ejemplo ' + (i + 1),
      before: old ? old.question + ' → ' + old.answer : undefined,
      after: d.question + ' → ' + d.answer,
      paused: d.disabled,
    })
  })
  return changes
}

// Restore unchecked edits from the original draft, and omit unchecked new rows.
// Unchecking a proposed change must also affect the next turn of the chat.
export function selectedProfile(base: Profile, next: Profile, excluded: ReadonlySet<string>): Profile {
  if (!excluded.size) return next
  const selected = { ...next }
  if (excluded.has('request_policy')) selected.request_policy = base.request_policy
  if (next.knowledge_entries)
    selected.knowledge_entries = next.knowledge_entries.flatMap((entry, i) =>
      excluded.has('entry-' + entry.id) ? (base.knowledge_entries?.[i] ?? []) : entry
    )
  for (const field of fields) {
    if (excluded.has(field)) Object.assign(selected, { [field]: base[field] })
  }
  for (const field of transfers) if (excluded.has(field)) Object.assign(selected, { [field]: base[field] })
  if (next.dialogues)
    selected.dialogues = next.dialogues.flatMap((d, i) =>
      excluded.has('example-' + d.id) ? (base.dialogues?.[i] ?? []) : d
    )
  if (next.instructions) {
    const originals = new Map(base.instructions?.map((row) => [row.id, row]))
    selected.instructions = next.instructions.flatMap((row) =>
      excluded.has(row.id) ? (originals.get(row.id) ?? []) : row
    )
  }
  return selected
}
