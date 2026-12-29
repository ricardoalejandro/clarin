import { defaultBotModel, type Profile } from './botStudio'
import { instructionChanges, validInstructionProposal } from './instructions'
import type { Proposal } from './useBotWorkspace'

const labels = {
  name: 'Nombre', tone: 'Tono de voz', personality: 'Personalidad', topics: 'Qué puede responder',
  boundaries: 'Cuándo derivar al equipo', knowledge: 'Información verificada', examples: 'Ejemplos',
}
const tones = { friendly: 'Cercano', professional: 'Profesional', concise: 'Directo' }
const fields = Object.keys(labels) as Array<keyof typeof labels>

export function validProposal(proposal: Proposal | undefined, input: Profile): proposal is Proposal {
  const next = proposal?.profile
  return !!next && typeof proposal?.message === 'string' && !!proposal.message.trim() &&
    (input.model || defaultBotModel) === (next.model || defaultBotModel) &&
    Object.hasOwn(tones, next.tone) && Object.keys(next).every(field => field === 'model' || field === 'instructions' || Object.hasOwn(labels, field)) &&
    fields.every(field => typeof next[field] === 'string' && (!input[field].trim() || !!next[field].trim())) &&
    validInstructionProposal(input.instructions, next.instructions)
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
  const changes = instructionChanges(base.instructions, next.instructions).map<DraftChange>(({ row, before, number }) => ({
    id: row.id, label: 'Instrucción ' + number, before, after: row.text, rule: before ? 'Editada' : 'Nueva', paused: row.disabled,
  }))
  for (const field of fields) {
    if (next[field] === base[field]) continue
    changes.push({
      id: field, label: labels[field],
      before: field === 'tone' ? tones[base.tone] : base[field],
      after: field === 'tone' ? tones[next.tone] : next[field],
    })
  }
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
  if (next.instructions) {
    const originals = new Map(base.instructions?.map(row => [row.id, row]))
    selected.instructions = next.instructions.flatMap(row => excluded.has(row.id) ? originals.get(row.id) ?? [] : row)
  }
  return selected
}
