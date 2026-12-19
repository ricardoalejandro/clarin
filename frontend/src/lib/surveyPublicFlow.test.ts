import { expect, it } from 'vitest'
import { surveyRoute, validatePublicAnswer } from './surveyPublicFlow'

const first = { id: 'one', type: 'multiple_choice', required: true, config: { options: ['A', 'AA'] }, logic_rules: [] }
function route(operator: string, value: string, answer: string, type = first.type) {
  return surveyRoute([{ ...first, type, logic_rules: [{ operator, value, jump_to: 'three' }] },
    { ...first, id: 'two' }, { ...first, id: 'three' }], () => answer)
}

it('compares choice labels individually and keeps the same route as the API', () => {
  expect(route('eq', 'A', '["A"]')).toEqual([0, 2])
  expect(route('eq', 'A', '["A","AA"]')).toEqual([0, 1, 2])
  expect(route('neq', 'A', '["A","AA"]')).toEqual([0, 2])
  expect(route('contains', 'A', '["AA"]')).toEqual([0, 1, 2])
  expect(route('contains', 'A', '["AA"," A "]')).toEqual([0, 2])
  expect(route('eq', 'Sí', 'Sí ', 'single_choice')).toEqual([0, 2])
  expect(route('gt', '9', '10abc', 'short_text')).toEqual([0, 1, 2])
  expect(route('gt', '9', '10', 'short_text')).toEqual([0, 2])
})
it('checks required selections, email, text length and file identity before advancing', () => {
  expect(validatePublicAnswer(first, '[]')).toMatch(/obligatoria/)
  expect(validatePublicAnswer({ ...first, required: false }, '')).toBe('')
  expect(validatePublicAnswer(first, '["A"]')).toBe('')
  expect(validatePublicAnswer(first, '["B"]')).toMatch(/opciones/)
  expect(validatePublicAnswer({ ...first, type: 'email' }, 'incorrecto')).toMatch(/correo/)
  expect(validatePublicAnswer({ ...first, type: 'short_text' }, '   ')).toMatch(/obligatoria/)
  expect(validatePublicAnswer({ ...first, type: 'long_text' }, 'á'.repeat(10001))).toMatch(/larga/)
  expect(validatePublicAnswer({ ...first, type: 'file_upload' }, 'foto.jpg')).toMatch(/obligatoria/)
})
