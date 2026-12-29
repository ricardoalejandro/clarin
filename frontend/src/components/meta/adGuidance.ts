import { fieldTitle, fieldType, resolveSchema, toolFields } from './ads'
import type { Fields, Schema, Tool } from './model'

export type GuideEntry = { path: string[]; schema: Schema; required: boolean }
export type Guide = { entries: GuideEntry[]; advanced: number }
const reserved = new Set(['__proto__', 'prototype', 'constructor'])
const object = (v: unknown): v is Fields => !!v && typeof v === 'object' && !Array.isArray(v)
const primitive = (v: unknown) => typeof v === 'string' || typeof v === 'boolean' || (typeof v === 'number' && Number.isFinite(v))
const countryList = (name: string) => name === 'countries' || name === 'special_ad_category_country'

// Ads MCP can expose a completely open targeting object. In that particular
// case these are optional controls for standard Marketing API fields. Never
// add a field to a narrower schema or a tool with another contract.
const targeting: Schema = { type: 'object', properties: {
  geo_locations: { type: 'object', properties: { countries: { type: 'array', items: { type: 'string' } } } },
  age_min: { type: 'integer', minimum: 13, maximum: 65 }, age_max: { type: 'integer', minimum: 13, maximum: 65 },
  publisher_platforms: { type: 'array', items: { type: 'string', enum: ['facebook', 'instagram', 'threads', 'messenger', 'audience_network'] } },
  device_platforms: { type: 'array', items: { type: 'string', enum: ['mobile', 'desktop'] } },
} }

export function getLeaf(container: unknown, path: string[]) {
  for (const key of path) {
    if (reserved.has(key) || !object(container) || !Object.hasOwn(container, key)) return undefined
    container = container[key]
  }
  return container
}

// A guided edit must never replace other, potentially advanced, criteria.
export function setLeaf(container: unknown, path: string[], next: unknown): unknown {
  if (!path.length) return next
  const [key, ...tail] = path
  if (reserved.has(key) || container !== undefined && !object(container)) return container
  const copy = { ...(container ?? {}) } as Fields
  const child = setLeaf(Object.hasOwn(copy, key) ? copy[key] : undefined, tail, next)
  if (child === undefined) delete copy[key]
  else copy[key] = child
  return Object.keys(copy).length ? copy : undefined
}

function isLeaf(schema: Schema, value: unknown) {
  const kind = fieldType(schema)
  if (schema.const !== undefined) return false
  if (schema.enum?.length) return schema.enum.every(primitive) && (value === undefined || schema.enum.includes(value))
  if (kind === 'array' && schema.items) {
    if (value !== undefined && !Array.isArray(value)) return false
    const choices = schema.items.enum
    if (choices?.length) return choices.length <= 250 && choices.every(primitive) &&
      (value === undefined || (value as unknown[]).every(item => choices.includes(item)))
    return fieldType(schema.items) === 'string' &&
      (value === undefined || (value as unknown[]).every(item => typeof item === 'string' && !/[\r\n]/.test(item)))
  }
  return ['string', 'boolean', 'integer', 'number'].includes(kind) &&
    (value === undefined || typeof value === (kind === 'integer' ? 'number' : kind))
}

export function adGuide(name: string, schema: Schema, root: Schema, action: string, value: unknown): Guide | undefined {
  const generic = name === 'targeting' && action === 'ads_create_ad_set' && fieldType(schema) === 'object' &&
    !Object.keys(schema.properties ?? {}).length && (schema.additionalProperties === undefined || schema.additionalProperties === true) &&
    !schema.oneOf && !schema.anyOf && !schema.allOf && !schema.enum && !schema.$ref
  const guide: Guide = { entries: [], advanced: 0 }
  let visited = 0
  function walk(current: Schema, path: string[], required: boolean) {
    // Cyclic refs or unusually large schemas keep their JSON editor.
    if (++visited > 96 || guide.entries.length > 20) return
    const existing = getLeaf(value, path)
    if (path.length <= 3 && fieldType(current) === 'object' && current.properties && (existing === undefined || object(existing))) {
      const before = guide.entries.length
      const fields = Object.entries(current.properties).filter(([key]) => !reserved.has(key))
      if (fields.length <= 32) {
        if (object(existing)) guide.advanced += Object.keys(existing).filter(key => !Object.hasOwn(current.properties!, key)).length
        for (const [key, spec] of fields) walk(resolveSchema(spec, root), [...path, key], !!current.required?.includes(key))
        if (guide.entries.length !== before) return
      }
    } else if (path.length || fieldType(current) === 'array') {
      const spec = current.items ? { ...current, items: resolveSchema(current.items, root) } : current
      if (isLeaf(spec, existing)) { guide.entries.push({ path, schema: spec, required }); return }
    }
    if (existing !== undefined) guide.advanced++
  }
  walk(generic ? targeting : schema, [], false)
  return visited <= 96 && guide.entries.length && guide.entries.length <= 20 ? guide : undefined
}

export function splitValues(name: string, text: string) {
  return countryList(name) ? text.toUpperCase().split(/[\s,;]+/).filter(Boolean) :
    text.split(/\r?\n/).map(s => s.trim()).filter(Boolean)
}
export function listProblem(name: string, schema: Schema, values: unknown[]) {
  const label = fieldTitle(name)
  if (countryList(name) && values.some(v => typeof v !== 'string' || !/^[A-Z]{2}$/.test(v))) return 'Revisa los códigos de país. Usa dos letras por país.'
  if (schema.minItems != null && values.length < schema.minItems) return 'Selecciona al menos ' + schema.minItems + ' en «' + label + '».'
  if (schema.maxItems != null && values.length > schema.maxItems) return 'El máximo en «' + label + '» es ' + schema.maxItems + '.'
  if (name === 'special_ad_categories' && values.includes('NONE') && values.length > 1) return 'Quita «Ninguna» antes de incluir una categoría especial.'
}

export function guideProblem(name: string, guide: Guide, value: unknown) {
  if (value === undefined) return
  for (const item of guide.entries) {
    const input = getLeaf(value, item.path)
    const key = item.path[item.path.length - 1] || name
    if (item.required && getLeaf(value, item.path.slice(0, -1)) !== undefined && (input === null || input === undefined || input === '')) return 'Completa «' + fieldTitle(key) + '».'
    if (Array.isArray(input)) {
      const error = listProblem(key, item.schema, input)
      if (error) return error
    }
    if (typeof input === 'number' && (item.schema.minimum != null && input < item.schema.minimum ||
      item.schema.maximum != null && input > item.schema.maximum || fieldType(item.schema) === 'integer' && !Number.isInteger(input))) {
      return 'Revisa el valor de «' + fieldTitle(key) + '».'
    }
  }
  if (name === 'targeting' && object(value) && typeof value.age_min === 'number' && typeof value.age_max === 'number' && value.age_min > value.age_max) {
    return 'La edad máxima debe ser igual o superior a la mínima.'
  }
}

export function firstGuidedProblem(tool: Tool, args: Fields) {
  for (const field of toolFields(tool, args)) {
    if (args[field.key] === undefined || !['object', 'array'].includes(fieldType(field.schema))) continue
    const guide = adGuide(field.key, field.schema, tool.inputSchema, tool.name, args[field.key])
    if (!guide) continue
    const problem = guideProblem(field.key, guide, args[field.key])
    if (problem) return problem
  }
}
