import { effectiveRequestPolicy, type AIKnowledgeEntry, type AIRequestPolicy, type Profile } from './botStudio'
import type { Instruction } from './instructions'

export const purposes: Record<string, string> = {
  event_interest: 'Participación en actividades',
  reservation: 'Solicitud de reserva',
  quote: 'Solicitud de cotización',
  inquiry: 'Consulta',
}
const labels: Record<string, string> = {
  full_name: 'nombre completo',
  email: 'correo',
  participation_date: 'fecha de participación',
  age: 'edad',
  mobile: 'celular si falta el de WhatsApp',
  city: 'ciudad',
  service: 'servicio',
  quantity: 'cantidad',
}
export const fieldList = (keys: string[]) => keys.map((key) => labels[key]).join(' · ')
export const emptyPolicy = (): AIRequestPolicy => ({
  enabled: false,
  purpose: '',
  required: [],
  optional: [],
  instruction_ids: [],
  allow_companions: false,
  shared_when_explicit: [],
})
export const policyRows = (r?: AIRequestPolicy): string[] =>
  r?.enabled
    ? [
        ...new Set(
          [...r.instruction_ids, r.optional_instruction_id, r.companion_instruction_id].filter(
            (id): id is string => !!id
          )
        ),
      ]
    : []

export function policySummary(profile: Profile) {
  const r = effectiveRequestPolicy(profile)
  if (!r) return 'Sin recogida de solicitudes'
  return [
    purposes[r.purpose],
    'Necesarios · ' + fieldList(r.required),
    'Opcionales · ' + (fieldList(r.optional) || 'Ninguno'),
    'Acompañantes · ' + (r.allow_companions ? 'Una solicitud por persona' : 'No'),
    ...(r.allow_companions
      ? ['Compartir solo con permiso · ' + (fieldList(r.shared_when_explicit) || 'Ningún dato')]
      : []),
    'Instrucciones · ' +
      policyRows(r)
        .flatMap((id) => {
          const index = (profile.instructions || []).findIndex((row) => row.id === id && !row.disabled)
          return index < 0 ? [] : [index + 1]
        })
        .join(', '),
  ].join('\n')
}

export function policySignature(r?: AIRequestPolicy): string {
  return r?.enabled
    ? JSON.stringify([
        r.purpose,
        r.required,
        r.optional,
        r.allow_companions,
        r.shared_when_explicit,
        r.instruction_ids,
        r.optional_instruction_id || '',
        r.companion_instruction_id || '',
      ])
    : ''
}

export function activePolicyRevision(p: Profile) {
  const r = effectiveRequestPolicy(p)
  if (!r) return ''
  const ids = new Set(policyRows(r))
  return JSON.stringify([
    policySignature(r),
    p.instructions?.filter((row) => !row.disabled && ids.has(row.id)).map((row) => [row.id, row.text]),
  ])
}

// A pause preserves the link for an explicit resume. Deleting a source is
// irreversible in this draft, so an unrelated future row cannot restore it.
export function afterRuleEdit(p: Profile, instructions: Instruction[]): Profile {
  const r = p.request_policy
  const next = { ...p, instructions }
  if (!r?.enabled) return next
  const ids = new Set(instructions.map((row) => row.id))
  if (r.instruction_ids.some((id) => !ids.has(id))) return { ...next, request_policy: emptyPolicy() }
  const rules = { ...r }
  if (r.optional_instruction_id && !ids.has(r.optional_instruction_id)) {
    rules.optional = []
    rules.shared_when_explicit = rules.shared_when_explicit.filter((key) => rules.required.includes(key))
    delete rules.optional_instruction_id
  }
  if (r.companion_instruction_id && !ids.has(r.companion_instruction_id)) {
    rules.allow_companions = false
    rules.shared_when_explicit = []
    delete rules.companion_instruction_id
  }
  return { ...next, request_policy: rules }
}

export function validRequestProposal(before: Profile, next: Profile) {
  const r = next.request_policy
  if (r === undefined) return before.request_policy === undefined
  if (
    !r ||
    typeof r.enabled !== 'boolean' ||
    typeof r.purpose !== 'string' ||
    typeof r.allow_companions !== 'boolean' ||
    [r.optional_instruction_id, r.companion_instruction_id].some((id) => id !== undefined && typeof id !== 'string') ||
    [r.required, r.optional, r.shared_when_explicit, r.instruction_ids].some(
      (list) => !Array.isArray(list) || list.some((v) => typeof v !== 'string') || new Set(list).size !== list.length
    ) ||
    Object.keys(r).some(
      (key) =>
        ![
          'enabled',
          'purpose',
          'required',
          'optional',
          'instruction_ids',
          'allow_companions',
          'optional_instruction_id',
          'companion_instruction_id',
          'shared_when_explicit',
        ].includes(key)
    )
  )
    return false
  if (!r.enabled)
    return (
      !r.required.length &&
      !r.optional.length &&
      !r.instruction_ids.length &&
      !r.allow_companions &&
      !r.shared_when_explicit.length &&
      !r.optional_instruction_id &&
      !r.companion_instruction_id
    )
  const all = [...r.required, ...r.optional]
  if (
    !Object.hasOwn(purposes, r.purpose) ||
    !r.required.length ||
    !r.instruction_ids.length ||
    new Set(all).size !== all.length ||
    all.some(
      (key) =>
        !Object.hasOwn(labels, key) || (r.purpose === 'event_interest' && ['service', 'city', 'quantity'].includes(key))
    ) ||
    r.required.some((key) => ['age', 'mobile'].includes(key)) ||
    r.shared_when_explicit.some(
      (key) => !r.allow_companions || !['email', 'participation_date'].includes(key) || !all.includes(key)
    )
  )
    return false
  return (
    policySignature(r) === policySignature(before.request_policy) ||
    policyRows(r).every((id) => next.instructions?.some((row) => row.id === id && !row.disabled))
  )
}

export function requestSelectionError(base: Profile, next: Profile, excluded: ReadonlySet<string>) {
  if (policySignature(base.request_policy) === policySignature(next.request_policy)) return ''
  const changes = new Set([...policyRows(base.request_policy), ...policyRows(next.request_policy)])
  const linked = next.instructions?.filter(
    (row) =>
      changes.has(row.id) &&
      !base.instructions?.some((original) => original.id === row.id && original.text === row.text)
  )
  return linked?.some((row) => excluded.has(row.id) !== excluded.has('request_policy'))
    ? 'Selecciona o excluye juntos los datos de la solicitud y sus instrucciones vinculadas.'
    : ''
}

export function knowledgeError(profile: Profile): string {
  const entries = profile.knowledge_entries ?? []
  if (typeof profile.knowledge !== 'string' || Array.from(profile.knowledge.trim()).length > 8000)
    return 'La información verificada admite hasta 8000 caracteres.'
  if (!Array.isArray(entries) || entries.length > 20 || (entries.length && !!profile.knowledge))
    return 'Comprueba las entradas de información verificada.'
  const ids = new Set<string>()
  let size = 0
  for (const entry of entries) {
    if (
      !entry ||
      typeof entry.id !== 'string' ||
      ids.has(entry.id) ||
      !/[1-9a-f]/.test(entry.id) ||
      !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(entry.id) ||
      (entry.disabled !== undefined && typeof entry.disabled !== 'boolean') ||
      Object.keys(entry).some((k) => !['id', 'title', 'text', 'disabled'].includes(k))
    )
      return 'Comprueba la identidad y el estado de cada entrada.'
    ids.add(entry.id)
    if (
      typeof entry.title !== 'string' ||
      !entry.title.trim() ||
      /[\n\r\t]/.test(entry.title) ||
      Array.from(entry.title.trim()).length > 100 ||
      typeof entry.text !== 'string' ||
      !entry.text.trim()
    )
      return 'Completa el título y el contenido de cada entrada.'
    size += Array.from(entry.text.trim()).length
  }
  return size > 8000 ? 'El contenido de las entradas supera los 8000 caracteres.' : ''
}

export function validEntryProposal(base: Profile, next: Profile) {
  if (knowledgeError(next)) return false
  const from = base.knowledge_entries ?? []
  const to = next.knowledge_entries ?? []
  const paused = new Set(from.filter((row) => row.disabled).map((row) => normalize(row.text)))
  return (
    to.length >= from.length &&
    to.every((row, i) => {
      if (!row.disabled && paused.has(normalize(row.text)) && normalize(from[i]?.text || '') !== normalize(row.text))
        return false
      return from[i] ? from[i].id === row.id && !!from[i].disabled === !!row.disabled : !row.disabled
    })
  )
}

const normalize = (text: string) => text.trim().toLowerCase().replace(/\s+/gu, ' ')

export function knowledgeConflicts(entries: AIKnowledgeEntry[]) {
  const groups = new Map<string, AIKnowledgeEntry[]>()
  for (const row of entries) {
    if (row.disabled || !row.title.trim() || !row.text.trim()) continue
    const key = normalize(row.title)
    groups.set(key, [...(groups.get(key) || []), row])
  }
  return Array.from(groups.values()).filter((rows) => new Set(rows.map((row) => row.text.trim())).size > 1)
}
