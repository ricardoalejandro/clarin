export { v4 as newInstructionId } from 'uuid'

export type Instruction = { id: string; text: string; disabled?: boolean }
export const maxInstructions = 20
export const maxInstructionLength = 1000
export const maxInstructionTotal = 8000

const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/
const malformed = 'No se pudieron verificar las instrucciones.'
const normalizedText = (text: string) => text.trim().replace(/\s+/gu, ' ').toLowerCase()

export function instructionError(rows: Instruction[]) {
  if (!Array.isArray(rows)) return malformed
  if (rows.length > maxInstructions) return `Puedes tener hasta ${maxInstructions} instrucciones.`
  const ids = new Set<string>()
  const texts = new Set<string>()
  let total = 0
  for (const row of rows) {
    if (!row || typeof row.id !== 'string' || !uuid.test(row.id) || !/[1-9a-f]/.test(row.id) || ids.has(row.id) ||
      typeof row.text !== 'string' || (row.disabled !== undefined && typeof row.disabled !== 'boolean') ||
      Object.keys(row).some(key => !['id', 'text', 'disabled'].includes(key))) return malformed
    const value = row.text.trim()
    if (!value) return 'Escribe una instrucción.'
    const size = Array.from(value).length
    if (size > maxInstructionLength) return `Usa hasta ${maxInstructionLength} caracteres por instrucción.`
    total += size
    if (total > maxInstructionTotal) return `Las instrucciones suman más de ${maxInstructionTotal} caracteres. Acorta alguna para continuar.`
    const normalized = normalizedText(value)
    if (texts.has(normalized)) return 'Esta instrucción ya existe. Puedes editarla en la lista.'
    texts.add(normalized)
    ids.add(row.id)
  }
  return ''
}

export function instructionsDiffer(a: Instruction[] = [], b: Instruction[] = []) {
  return a !== b && (a.length !== b.length || a.some((row, i) =>
    row.id !== b[i].id || row.text !== b[i].text || !!row.disabled !== !!b[i].disabled))
}

// Only administrators can remove, pause or resume instructions. Each refinement
// is checked against the actual draft sent, including any pending additions.
export function validInstructionProposal(previous: Instruction[] = [], next: Instruction[] = []) {
  const owners = new Map(previous.map(row => [normalizedText(row.text), row.id]))
  return !instructionError(next) && next.length >= previous.length && next.every((row, index) => {
    const owner = owners.get(normalizedText(row.text))
    if (owner && owner !== row.id) return false
    const original = previous[index]
    return original ? row.id === original.id && !!row.disabled === !!original.disabled && (!original.disabled || original.text === row.text) : !row.disabled
  })
}

export function instructionChanges(previous: Instruction[] = [], next: Instruction[] = []) {
  return next.flatMap((row, index) => {
    const before = previous[index]?.text
    return before === row.text ? [] : [{ row, before, number: index + 1 }]
  })
}
