import { defaultBotModel, sameAgenda, type Profile } from './botStudio'
import { instructionChanges, validInstructionProposal } from './instructions'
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
const explain = (value?: string) =>
  value === 'confirm' ? 'Pedir confirmación' : value === 'direct' ? 'Avisar y derivar' : value || ''
const tones = { friendly: 'Cercano', professional: 'Profesional', concise: 'Directo' }
const fields = Object.keys(labels) as Array<keyof typeof labels>

export function validProposal(proposal: Proposal | undefined, input: Profile): proposal is Proposal {
  const next = proposal?.profile
  return (
    !!next &&
    typeof proposal?.message === 'string' &&
    !!proposal.message.trim() &&
    (input.model || defaultBotModel) === (next.model || defaultBotModel) &&
    Object.hasOwn(tones, next.tone) &&
    Object.keys(next).every(
      (field) =>
        ['model', 'instructions', 'dialogues', 'memory_enabled', 'event_ids', 'articles', 'avatar'].includes(field) ||
        Object.hasOwn(transferLabels, field) ||
        Object.hasOwn(labels, field)
    ) &&
    fields.every((field) => typeof next[field] === 'string' && (!input[field].trim() || !!next[field].trim())) &&
    input.avatar === next.avatar &&
    !!input.memory_enabled === !!next.memory_enabled &&
    Array.isArray(next.articles ?? []) &&
    Array.isArray(next.event_ids ?? []) &&
    sameAgenda(input, next) &&
    Array.isArray(next.dialogues ?? []) &&
    (!next.handoff_mode || next.handoff_mode === 'direct' || next.handoff_mode === 'confirm') &&
    transfers.every(
      (key) => (!input[key] || !!next[key]) && (next[key] === undefined || typeof next[key] === 'string')
    ) &&
    (next.dialogues || []).length >= (input.dialogues || []).length &&
    (next.dialogues || []).every((row, i) => {
      const original = input.dialogues?.[i]
      return (
        !!row.question?.trim() &&
        !!row.answer?.trim() &&
        (original ? original.id === row.id && !!original.disabled === !!row.disabled : !row.disabled)
      )
    }) &&
    validInstructionProposal(input.instructions, next.instructions)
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
