type Rule = { value: string; operator?: string; jump_to: string }
type Question = {
  id: string
  type: string
  required: boolean
  config: { options?: string[]; max_rating?: number; likert_scale?: number }
  logic_rules: Rule[]
}

export function surveyChoices(value: string): string[] {
  if (!value) return []
  try {
    const options: unknown = JSON.parse(value)
    if (Array.isArray(options) && options.every(item => typeof item === 'string')) return options
  } catch { /* A malformed draft must never prevent reopening the form. */ }
  return []
}

export function validatePublicAnswer(question: Question, value: string, upload?: string): string {
  const { type, config } = question
  const options = type === 'multiple_choice' ? surveyChoices(value) : []
  const empty = type === 'file_upload' ? !upload : type === 'multiple_choice' ? !options.length : !value.trim()
  if (empty) return question.required ? 'Esta pregunta es obligatoria' : ''
  if (new TextEncoder().encode(value).length > 20000) return 'La respuesta es demasiado larga. Acórtala para continuar.'
  if (type === 'email' && !/^[^\s@<>]+@[^\s@<>]+\.[^\s@<>]+$/.test(value.trim())) return 'Escribe un correo válido, por ejemplo nombre@ejemplo.com.'
  if (type === 'single_choice' && !config.options?.includes(value)) return 'Elige una de las opciones disponibles.'
  if (type === 'multiple_choice' && (new Set(options).size !== options.length || options.some(item => !config.options?.includes(item)))) return 'Revisa las opciones seleccionadas.'
  if (type === 'rating' || type === 'likert') {
    const max = (type === 'rating' ? config.max_rating : config.likert_scale) || 5
    if (!Number.isInteger(Number(value)) || Number(value) < 1 || Number(value) > max) return 'Elige un valor de la escala.'
  }
  return ''
}

const decimal = /^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$/

// Keep these comparisons in sync with domain.SurveyLogicRule.Matches.
function matches(type: string, answer: string, rule: Rule) {
  const multiple = type === 'multiple_choice'
  const choice = multiple || type === 'single_choice'
  const values = multiple ? surveyChoices(answer).map(item => item.trim()) : [choice ? answer.trim() : answer]
  const expected = choice ? rule.value.trim() : rule.value
  const actual = values[0] ?? ''
  const equal = values.length === 1 && actual === expected
  switch (rule.operator || 'eq') {
    case 'eq': return equal
    case 'neq': return !equal
    case 'contains': return multiple ? values.includes(expected) : actual.includes(expected)
    case 'gt':
    case 'lt':
      if (values.length !== 1 || ![actual, expected].every(v => decimal.test(v.trim()) && Number.isFinite(Number(v)))) return false
      return rule.operator === 'gt' ? Number(actual) > Number(expected) : Number(actual) < Number(expected)
    default: return false
  }
}

export function surveyRoute<T extends Question>(questions: T[], value: (q: T) => string): number[] {
  const positions = new Map(questions.map((question, index) => [question.id, index]))
  const route: number[] = []
  for (let i = 0; i < questions.length;) {
    route.push(i)
    const question = questions[i]
    const answer = value(question)
    const rule = question.logic_rules?.find(rule => matches(question.type, answer.trim() ? answer : '', rule))
    const jump = rule && positions.get(rule.jump_to)
    i = jump !== undefined && jump > i ? jump : i + 1
  }
  return route
}
