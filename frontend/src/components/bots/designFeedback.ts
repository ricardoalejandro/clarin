import type { Profile, Section } from './botStudio'
import type { DesignResponse } from './designRun'

export type ReviewTarget = { section: Section; label: string; field?: string; row?: string; answer?: boolean }

const fields: Record<string, [Section, string, number]> = {
  instructions: ['instructions', 'Instrucciones', 1000],
  dialogues: ['examples', 'Ejemplos', 8000],
  question: ['examples', 'Pregunta', 600],
  answer: ['examples', 'Respuesta', 1200],
  knowledge_entries: ['knowledge', 'Conocimiento', 8000],
  title: ['knowledge', 'Título', 100],
  knowledge: ['knowledge', 'Información verificada', 8000],
  personality: ['profile', 'Personalidad', 1000],
  topics: ['profile', 'Temas', 1500],
  name: ['profile', 'Nombre', 64],
  boundaries: ['profile', 'Límites', 1500],
  handoff_prompt: ['handoff', 'Pregunta de pase', 500],
  handoff_notice: ['handoff', 'Aviso al derivar', 500],
}
const messages: Record<string, string> = {
  paused: 'La propuesta cambiaría una fila en pausa. Elige una fila activa.',
  duplicate: 'La propuesta repite contenido. Indica qué fila quieres actualizar.',
  row: 'No pudimos identificar la fila. Indica cuál quieres editar.',
  protected: 'La propuesta intenta modificar un ajuste protegido. Tu borrador sigue intacto.',
  credential: 'Descartamos la respuesta por seguridad para proteger una credencial.',
  policy: 'Revisa juntos los datos solicitados y las instrucciones que los autorizan.',
  refusal: 'El modelo no pudo atender esta petición. Puedes reformularla.',
  unreadable: 'No pudimos interpretar la respuesta. Tu borrador sigue intacto.',
  model_mismatch: 'OpenAI respondió con otro modelo. No aplicamos cambios.',
}

// Resolve positions against the submitted snapshot only. Never trust a
// server-provided label, selector, identifier or navigation destination.
export function designFeedback(view: DesignResponse, input: Profile): { message: string; target?: ReviewTarget } {
  const issue = view.issue
  const reference = view.operation_id && /^[a-f0-9-]{36}$/.test(view.operation_id)
    ? ' Referencia ' + view.operation_id.slice(0, 8) : ''
  const fallback = { message: 'No pudimos validar la propuesta. Tu borrador sigue intacto.' + reference }
  if (view.status === 'complete' || view.status === 'partial') {
    return { message: 'La respuesta llegó, pero el editor no pudo validar la propuesta. Tu borrador sigue intacto.' + reference }
  }
  if (!issue || typeof issue.code !== 'string') return fallback
  const { code, field, number = 0, actual = 0, limit = 0 } = issue
  if (code === 'policy') return { message: messages.policy, target: { section: 'instructions', label: 'Revisar instrucciones' } }
  if (!field) return Object.hasOwn(messages, code) ? { message: messages[code] } : fallback
  if (typeof field !== 'string' || !Object.hasOwn(fields, field) ||
      !Number.isInteger(number) || number < 0 || number > 20) return fallback
  const [section, label, max] = fields[field]
  const rows = section === 'examples' ? input.dialogues : section === 'instructions' ? input.instructions
    : section === 'knowledge' ? input.knowledge_entries : undefined
  const row = rows?.[number - 1]?.id
  const noun = section === 'examples' ? 'ejemplo' : section === 'instructions' ? 'instrucción' : 'entrada'
  const target: ReviewTarget = { section, field, row, answer: field === 'answer',
    label: row ? 'Revisar ' + noun + ' ' + number : 'Revisar ' + fields[field][1].toLowerCase() }
  if (Object.hasOwn(messages, code)) return { message: messages[code], target }
  if (!Number.isInteger(actual) || actual <= limit || actual > 2097152) return fallback
  const group = field === 'instructions' || field === 'dialogues' || field === 'knowledge_entries'
  if (code === 'list_full' && group && limit === 20) {
    const message = rows?.length === 20 ? 'Ya tienes 20 ' + label.toLowerCase() + '. Elige una fila para actualizarla.'
      : 'La propuesta supera las 20 filas. Pide editar una de las que ya tienes.'
    return { message, target: { section, label: 'Ver ' + label.toLowerCase() } }
  }
  if ((code === 'field_limit' && limit === max) || (code === 'total_limit' && group && limit === 8000)) {
    const subject = code === 'total_limit' ? label + ' sumarían'
      : field === 'instructions' && number ? 'La instrucción ' + number + ' tendría'
      : label + (number ? ' del ' + noun + ' ' + number : '') + ' tendría'
    return { message: subject + ' ' + actual.toLocaleString('es-PE') + ' caracteres con el cambio. El máximo es ' +
      limit.toLocaleString('es-PE') + '. Tu borrador sigue intacto.', target }
  }
  return fallback
}
