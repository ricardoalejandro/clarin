import { createElement } from 'react'
import { cleanup, fireEvent, render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { blankArguments, category, creationArguments, creationNotice, dataURLCSV, fieldType, firstMissing, metaPreviewURL, resolveSchema, resultBlocks, resultData, resultRows, sortTools, toolFields } from './ads'
import { AdResultView } from './AdResultView'
import { accountFromRow, confirmedCreativeOrigin, nextAdStep } from './adSteps'
import type { CatalogResult, Connection, Fields, Operation, OperationData, Schema, Tool } from './model'

const tool = (name: string, ids: string[], schema: Schema = {}): Tool => ({
  name, mode: 'create', description: name,
  inputSchema: { type: 'object', properties: Object.fromEntries(ids.map(key => [key, { type: 'string' }])), required: ids, ...schema },
})
const account = '103'
const active = 'generation'
const create = tool('ads_create_campaign', ['account_id','name','status'])
const set = tool('ads_create_ad_set', ['account_id','campaign_id','initial_status'])
const creative = tool('ads_create_creative', ['ad_account_id'])
const ad = tool('ads_create_ad', ['ad_account_id','creative_id','adset_id','configured_status'])
const catalog: CatalogResult = {
  connection: { generation: active, can_write: true, provider: 'ads' } as Connection,
  catalog: { tools: [ad, create, set, creative] },
}
const operation = (tool: Tool, data: unknown, extra: Fields = {}): OperationData => ({
  generation: active, operation: { id: 'current', action: tool.name, state: 'completed', provider: 'ads' } as Operation,
  content: { arguments: { account_id: account, ...extra } }, result: { data },
})

describe('Formularios creados desde el catálogo de la cuenta', () => {
  it('respeta referencias locales y sale de referencias recursivas o externas', () => {
    const spec: Schema = { $defs: { 'a/b': { type: 'integer', minimum: 100 }, next: { $ref: '#/$defs/next' } } }
    expect(resolveSchema({ $ref: '#/$defs/a~1b', title: 'Importe' }, spec)).toEqual({ type: 'integer', minimum: 100, title: 'Importe' })
    expect(resolveSchema({ $ref: '#/$defs/next' }, spec)).toEqual({})
    expect(resolveSchema({ $ref: '#/__proto__' }, spec)).toEqual({})
    expect(fieldType(resolveSchema({ $ref: 'https://example.org/ref' }, spec))).toEqual('json')
    expect(fieldType(resolveSchema({ oneOf: [{ type: 'array' }, { type: 'null' }] }, spec))).toEqual('array')
  })
  it('ordena sin alterar el catálogo y agrupa herramientas nuevas', () => {
    const raw = [ad, tool('ads_get_ad_accounts', []), create]
    expect(sortTools(raw).map(x => x.name)).toEqual(['ads_get_ad_accounts', 'ads_create_campaign', 'ads_create_ad'])
    expect(raw[0]).toBe(ad)
    expect(category(tool('ads_catalog_list_products', []))).toBe('Catálogos')
    expect(category(tool('ads_undocumented', []))).toBe('Más herramientas')
  })
  it('no traslada campos ocultos, estados activos ni presupuestos entre campañas', () => {
    const context = { account_id: account, name: 'Copia', status: 'ACTIVE', daily_budget: 1000 }
    expect(blankArguments(create, context)).toEqual({ account_id: account, status: 'PAUSED' })
    expect(firstMissing(create, { ...context, name: '  ' })).toBe('name')
    expect(firstMissing(create, context)).toBeUndefined()
    expect(blankArguments(set, context)).toMatchObject({ initial_status: 'PAUSED' })
    expect(blankArguments(ad, context)).toMatchObject({ configured_status: 'PAUSED' })
  })
  it('restaura el estado opcional omitido del JSON sin ocultar estados incompatibles', () => {
    const input = { account_id: account, name: 'Taller' }
    for (const [action, key] of [['ads_create_campaign', 'status'], ['ads_create_ad_set', 'initial_status'], ['ads_create_ad', 'configured_status']]) {
      const spec = tool(action, ['account_id', 'name', key], { required: ['account_id', 'name'] })
      const restored = creationArguments(spec, input)
      expect(restored).toEqual({ ...input, [key]: 'PAUSED' })
      expect(creationNotice(restored).problem).toBe(false)
      expect(creationArguments(spec, restored)).toBe(restored)
      for (const value of ['ACTIVE', '', null, true]) {
        const conflict = { ...input, [key]: value }
        expect(creationArguments(spec, conflict)).toBe(conflict)
        expect(creationNotice(conflict).problem).toBe(true)
      }
    }
    expect(input).toEqual({ account_id: account, name: 'Taller' })
  })
  it('respeta la pausa nativa y no modifica las herramientas de activación o reglas', () => {
    const original = { account_id: account }
    expect(creationArguments(tool('ads_create_campaign', ['account_id']), original)).toBe(original)
    expect(creationNotice(original).text).toContain('predeterminada')
    for (const action of ['ads_activate_entity', 'ads_create_creative', 'clarin_change_ads_rule']) {
      expect(creationArguments(tool(action, ['status']), original)).toBe(original)
    }
  })
  it('conserva la pausa y los campos obligatorios de las partes del esquema de creación', () => {
    const name = { properties: { name: { type: 'string' } }, required: ['name'] }
    const state = { properties: { initial_status: { type: 'string' } } }
    const schemas: Schema[] = [
      { allOf: [name, state] },
      { ...name, $defs: { state }, $ref: '#/$defs/state' },
      { ...state, definitions: { name }, $ref: '#/definitions/name' },
      { allOf: [{ $ref: '#/$defs/base' }, name], $defs: { base: { ...state, $ref: '#/$defs/base' } } },
    ]
    for (const schema of schemas) {
      const spec = tool('ads_create_campaign', [], schema)
      expect(firstMissing(spec, {})).toBe('name')
      expect(blankArguments(spec)).toEqual({ initial_status: 'PAUSED' })
      expect(creationArguments(spec, { name: 'Mayo' })).toEqual({ name: 'Mayo', initial_status: 'PAUSED' })
      expect(creationArguments(spec, { initial_status: 'ACTIVE' })).toEqual({ initial_status: 'ACTIVE' })
    }
  })
  it('no deduce el estado a partir de un campo anidado o una alternativa ambigua', () => {
    const state = { properties: { status: { type: 'string' } } }
    for (const schema of [{ properties: { targeting: state } }, { oneOf: [state, {}] }, { anyOf: [{}, state] }]) {
      expect(blankArguments(tool('ads_create_ad', [], schema))).toEqual({})
    }
  })
  it('adapta los límites y disparadores de reglas a la acción elegida', () => {
    const rule = tool('clarin_change_ads_rule', [], { properties: {
      action: { type: 'string', enum: ['all', 'edit_budget', 'edit_catalog_products'] },
      threshold: { type: 'number' }, trigger_type: { type: 'string' },
    } })
    const fields = toolFields(rule, { asset_type: 'ad_account', action: 'edit_budget' })
    expect(fields[0]).toMatchObject({ key: 'threshold', required: true })
    expect(fields.find(f => f.key === 'action')?.schema.enum).toEqual(['all','edit_budget'])
    expect(fields.find(f => f.key === 'trigger_type')?.schema.enum).toContain('absolute_max')
    expect(toolFields(rule, { asset_type: 'catalog' })[0].schema.enum).toEqual(['all','edit_catalog_products'])
  })
})

describe('Flujo de campaña', () => {
  it('acepta ambos nombres de contenido y descarta identificadores contradictorios', () => {
    const alternate = tool('ads_create_ad', ['ad_account_id', 'ad_creative_id'])
    for (const [next, key] of [[ad, 'creative_id'], [alternate, 'ad_creative_id']] as const) {
      const tools = { ...catalog, catalog: { tools: [next] } }
      for (const result of [{ ad_creative_id: '29' }, { creative_id: '29' }, { creative_id: 29, ad_creative_id: '29' }]) {
        const step = nextAdStep(operation(creative, result), tools)!
        expect(blankArguments(step.tool, step.context)).toMatchObject({ [key]: '29' })
      }
      expect(nextAdStep(operation(creative, { creative_id: '29', ad_creative_id: '30' }), tools)).toBeUndefined()
    }
  })
  it('usa la fila seleccionada sólo si los identificadores coinciden y no están redondeados', () => {
    expect(accountFromRow({ id: 'act_103', account_id: account })).toEqual({ account_id: account, ad_account_id: account })
    expect(accountFromRow({ id: 'act_104', account_id: account })).toBeUndefined()
    expect(accountFromRow({ id: 1e24 })).toBeUndefined()
  })
  it('conserva cuenta y conjunto en la misma sesión sin proponer la activación', () => {
    const first = nextAdStep(operation(create, { data: [{ id: '10000000000000003' }] }), catalog)!
    expect(first.tool).toBe(set)
    expect(blankArguments(first.tool, first.context)).toEqual({ account_id: account, campaign_id: '10000000000000003', initial_status: 'PAUSED' })
    const second = nextAdStep(operation(set, { ad_set_id: '27' }), catalog)!
    expect(second.tool).toBe(creative)
    const result = operation(creative, { creative_id: '29' })
    const queued: Operation = { ...result.operation, state: 'queued' }
    const context = { ...second.context, generation: active, draft: 'current' }
    const origin = confirmedCreativeOrigin(queued, active, context)!
    expect(origin).toEqual({ draft: 'current', generation: active, account, adSet: '27' })
    const third = nextAdStep(result, catalog, origin)!
    expect(third.tool).toBe(ad)
    expect(blankArguments(third.tool, third.context)).toEqual({ ad_account_id: account, creative_id: '29', adset_id: '27', configured_status: 'PAUSED' })
    expect(nextAdStep(operation(ad, { id: '30' }), catalog, origin)).toBeUndefined()
    expect(nextAdStep(result, catalog)?.context.adset_id).toBeUndefined()
    for (const change of [{ draft: 'other' }, { generation: 'other' }, { account: '123' }]) {
      expect(nextAdStep(result, catalog, { ...origin, ...change })?.context.adset_id).toBeUndefined()
    }
    expect(confirmedCreativeOrigin(undefined, active, context)).toBeUndefined()
    expect(confirmedCreativeOrigin({ ...queued, state: 'cancelled' }, active, context)).toBeUndefined()
    expect(confirmedCreativeOrigin({ ...queued, id: 'other' }, active, context)).toBeUndefined()
    expect(confirmedCreativeOrigin(queued, 'other', context)).toBeUndefined()
    expect(confirmedCreativeOrigin(queued, active, { ...context, ad_set_id: '54' })).toBeUndefined()
    expect(confirmedCreativeOrigin(queued, active, { ...context, ad_account_id: '54' })).toBeUndefined()
  })
  it('sólo interpreta un resultado inequívoco con la misma autorización', () => {
    const op = operation(create, { id: '1' })
    expect(nextAdStep({ ...op, generation: 'other' }, catalog)).toBeUndefined()
    expect(nextAdStep({ ...op, operation: { ...op.operation, state: 'unknown' } }, catalog)).toBeUndefined()
    expect(nextAdStep(op, undefined)).toBeUndefined()
    expect(nextAdStep({ ...op, result: { text: ['{"id":"12"}', '{"id":"13"}'] } }, catalog)).toBeUndefined()
    expect(nextAdStep({ ...op, result: { text: ['{"id":"12"}', 'Aviso'] } }, catalog)).toBeUndefined()
    for (const data of [{ id: '1', account_id: '59' }, { id: '1', campaign_id: '2' }, [{id: 1}, {id: 2}], 'Campaign ID 12',
      { id: true }, { id: 1e22 }, { result: { id: '1', isError: true } }, { data: { id: 1 }, success: false }, { data: { id: 1 }, id: 2 }, null, {}]) {
      expect(nextAdStep(operation(create, data), catalog)).toBeUndefined()
    }
  })
})

describe('Resultados', () => {
  it('solo enlaza vistas previas directas de Meta y mantiene inerte el HTML recibido', () => {
    const href = 'https://www.facebook.com/ads/api/preview_iframe.php?d=fixture'
    const html = '<iframe src="' + href + '"></iframe>'
    expect(metaPreviewURL(href)).toBe(href)
    for (const value of [html, 'http://www.facebook.com/ads/preview', 'https://facebook.com.example.org/ads/preview',
      'https://example.org@www.facebook.com/ads/preview', 'https://www.facebook.com/l.php?u=other',
      href + '&access_token=secret', href + '&next=x', href + '#token', href + '&d=%5Boculto%5D']) {
      expect(metaPreviewURL(value)).toBeUndefined()
    }
    const output = { data: { preview_url: href, body: html } }
    const view = render(createElement(AdResultView, { action: 'ads_get_ad_preview', output }))
    try {
      expect(view.container.querySelector('iframe')).toBeNull()
      expect(view.getByText(html)).toBeTruthy()
      const link = view.getByRole('link', { name: 'Abrir vista previa en Meta' })
      expect(link.getAttribute('href')).toBe(href)
      expect(link.getAttribute('rel')).toBe('noopener noreferrer')
      view.rerender(createElement(AdResultView, { action: 'ads_get_ad_entities', output }))
      expect(view.queryByRole('link')).toBeNull()
    } finally { cleanup() }
  })
  it('oculta instrucciones de carga hasta solicitarlas, sin enlaces ni exportación en bloque', () => {
    const output = { data: { upload_url: 'https://example.org/temporary', headers: { destination: 'sample' } } }
    const view = render(createElement(AdResultView, { action: 'ads_create_upload_url', output }))
    try {
      expect(view.container.textContent).not.toContain(output.data.upload_url)
      fireEvent.click(view.getByRole('button', { name: 'Mostrar instrucciones de Meta' }))
      expect(view.container.textContent).toContain(output.data.upload_url)
      expect(view.queryByRole('link')).toBeNull()
      expect(view.getAllByRole('button')).toHaveLength(1)
      fireEvent.click(view.getByRole('button', { name: 'Ocultar instrucciones' }))
      expect(view.container.textContent).not.toContain(output.data.upload_url)
    } finally { cleanup() }
  })
  it('reúne bloques MCP y conserva notas, cuentas e identificadores sin perder dígitos', () => {
    const id = '987654321012345678'
    const first = { id: 'act_' + id, account_id: id, name: 'Agencia' }
    const second = { id: 'act_42', name: 'Taller' }
    const result = resultBlocks({ text: [
      'Resultados de Meta', JSON.stringify({ result: { ad_accounts: [first] } }),
      JSON.stringify({ data: [second] }), '[Información adicional]',
    ] })
    expect(result.message).toBe('Resultados de Meta\n\n[Información adicional]')
    const rows = resultRows(result.data)
    expect(rows).toEqual([first, second])
    expect(accountFromRow(rows[0])).toEqual({ account_id: id, ad_account_id: id })
    expect(dataURLCSV(rows)).toContain('"' + "'" + id + '"')
    expect(JSON.stringify(rows)).toContain('"' + id + '"')
    expect(nextAdStep(operation(create, { result: { id } }), catalog)?.context.campaign_id).toBe(id)
  })
  it('prioriza el resultado estructurado sobre su copia textual y mantiene la entidad principal', () => {
    const entity = { id: '42', insights: [{ id: '499', spend: 1 }] }
    const data = { result: { data: [entity] } }
    const parsed = resultBlocks({ data, text: [JSON.stringify(data), 'Nota del informe'] })
    expect(resultRows(parsed.data)).toEqual([entity])
    expect(parsed.message).toBe('Nota del informe')
    expect(resultRows(entity)).toEqual([entity])
    expect(resultRows({ result: { result: { data: { result: { data: [entity] } } } } })).toEqual([])
  })
  it('acota listados y extrae el texto JSON cuando no hay datos estructurados', () => {
    expect(resultRows(resultData({ text: ['{"data":{"entities":[{"name":"Arte"}]}}'] }))).toEqual([{ name: 'Arte' }])
    expect(resultRows(resultData({ text: ['No hay datos'] }))).toEqual([])
    expect(resultRows(Array.from({ length: 300 }, i => ({ i })))).toHaveLength(250)
    const blocks = Array.from({ length: 300 }, (_, id) => JSON.stringify({ id }))
    const rows = resultRows(resultBlocks({ text: blocks }).data)
    expect(rows).toHaveLength(250)
    expect(rows[249]).toEqual({ id: 249 })
    expect(dataURLCSV([...rows, { id: 250 }])).not.toContain('"250"')
  })
  it('protege encabezados, fórmulas, identificadores largos, comillas y saltos en el CSV', () => {
    const csv = dataURLCSV([{ '=1+1': '+fórmula', count: '1234567890123456', text: 'A "B"\nC', other: '   @test' }])
    for (const s of ["'=1+1","'+fórmula","'1234567890123456",'A ""B""\nC',"'   @test"]) expect(csv).toContain(s)
    for (const payload of ['\t=1', '\r+1', '-3', '＝SUM(A1:A3)', '  \u200b@sum(A1:A2)']) {
      expect(dataURLCSV([{ [payload]: payload }])).toBe('\ufeff"' + "'" + payload + '"\r\n"' + "'" + payload + '"')
    }
  })
})
