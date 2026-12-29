import type { DynamicField, DynamicFieldCategory } from '@/components/DynamicFieldsPicker'
import type { FieldFormat } from '@/lib/dynamicFieldFormat'
import { documentMarkers, FIELD_MAP } from './fieldSyntax'

export function documentFieldCategories(base: DynamicFieldCategory[], custom: { name: string; slug: string }[]) {
  if (!custom.length) return base
  const reserved = new Set([...Object.keys(FIELD_MAP), ...base.flatMap(group => group.fields.map(field => field.key))])
  const fields = custom.map(({ name, slug }) => {
    const ambiguous = reserved.has(slug.toLowerCase())
    const key = ambiguous ? 'personalizado:' + slug : slug
    return { key, label: ambiguous ? name + ' (personalizado)' : name, template: '{{' + key + '}}' }
  })
  return [...base, { label: 'Personalizados', fields }]
}

export interface DocumentTextBinding {
  text: string
  isDynamic: boolean
  fieldName: string
  elementName: string
  fieldFormat?: FieldFormat
}

export function findDocumentField(categories: DynamicFieldCategory[], key: string) {
  for (const category of categories) {
    const field = category.fields.find(item => item.key === key)
    if (field) return field
  }
}

// A linked text box is a single value. Phrases use the generator's existing
// inline markers. Never leave a stale fieldName that could replace the phrase.
export function rebindDocumentText(
  source: DocumentTextBinding,
  target: DynamicField | string,
  categories: DynamicFieldCategory[],
) {
  const old = findDocumentField(categories, source.fieldName)
  const text = typeof target === 'string' ? target : target.template
  const marker = documentMarkers().exec(text)
  const field = typeof target !== 'string' ? target : marker?.[0] === text ? findDocumentField(categories, marker[1]) : undefined
  const renamed = source.elementName && source.elementName !== 'Texto' && source.elementName !== old?.label && source.elementName !== source.fieldName
  return {
    text,
    isDynamic: Boolean(field),
    fieldName: field?.key ?? '',
    fieldFormat: field && field.key === source.fieldName ? source.fieldFormat : undefined,
    elementName: renamed ? source.elementName : field?.label || 'Texto',
  }
}

export function fieldContextHint(key: string) {
  if (key === 'qr_code') return 'Este campo muestra un valor de texto. No genera una imagen QR.'
  if (['evento_nombre', 'programa_nombre', 'fecha_sesion'].includes(key)) {
    return 'La ficha del contacto no incluye este dato automáticamente. Comprueba que tenga un campo personalizado con esa clave.'
  }
  return null
}
