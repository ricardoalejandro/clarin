import { expect, it } from 'vitest'
import { documentFieldCategories, fieldContextHint, findDocumentField, rebindDocumentText, type DocumentTextBinding } from './fieldBinding'

const name = { key: 'nombre_completo', template: '{{nombre_completo}}', label: 'Nombre completo' }
const code = { key: 'cod-cliente', template: '{{cod-cliente}}', label: 'Código personal' }
const categories = [{ label: 'Datos personales', fields: [name] }, { label: 'Personalizados', fields: [code] }]
const binding: DocumentTextBinding = {
  isDynamic: true, text: name.template, fieldName: name.key, elementName: name.label,
  fieldFormat: { type: 'text', transform: 'uppercase' },
}

it('conserva el formato solo al mantener el campo y respeta el título elegido para la capa', () => {
  expect(rebindDocumentText(binding, name.template, categories)).toEqual(binding)
  expect(rebindDocumentText(binding, code, categories)).toEqual({
    text: code.template, fieldName: code.key, fieldFormat: undefined, elementName: code.label, isDynamic: true,
  })
  expect(rebindDocumentText({ ...binding, elementName: 'Titular' }, code.template, categories)).toEqual({
    text: code.template, fieldName: code.key, fieldFormat: undefined, elementName: 'Titular', isDynamic: true,
  })
  expect(binding.fieldFormat?.transform).toBe('uppercase')
})

it.each(['Se otorga a {{nombre_completo}}', '{{nombre_completo}}\n{{cod-cliente}}', 'Texto sin variable', '{{sin-vinculo}}', ''])(
  'una edición literal no queda vinculada al valor antiguo para %j', text => {
    expect(rebindDocumentText(binding, text, categories)).toEqual({
      text, isDynamic: false, fieldName: '', elementName: 'Texto', fieldFormat: undefined,
    })
  },
)

it('no interpreta propiedades de prototipo como datos del contacto', () => {
  expect(findDocumentField(categories, '__proto__')).toBeUndefined()
  expect(findDocumentField(categories, 'constructor')).toBeUndefined()
  expect(findDocumentField(categories, 'cod-cliente')).toBe(code)
  expect(fieldContextHint(code.key)).toBeNull()
  expect(fieldContextHint('qr_code')).toMatch(/No genera una imagen QR/)
  expect(fieldContextHint('evento_nombre')).toMatch(/campo personalizado/)
})

it('separa un campo personalizado aunque el dato de sistema no figure en el selector', () => {
  const list = documentFieldCategories(categories, [
    { name: 'Notas', slug: 'notas' }, { name: 'Estado', slug: 'estado' }, { name: 'Sede', slug: 'sede' },
  ])
  expect(list.at(-1)?.fields.map(field => field.template)).toEqual(['{{personalizado:notas}}', '{{personalizado:estado}}', '{{sede}}'])
  expect(rebindDocumentText(binding, '{{personalizado:notas}}', list)).toMatchObject({
    fieldName: 'personalizado:notas', elementName: 'Notas (personalizado)', isDynamic: true,
  })
  expect(rebindDocumentText(binding, 'A {{personalizado:notas}}', list).fieldName).toBe('')
})
