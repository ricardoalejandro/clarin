import { useState } from 'react'
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AdFields } from './AdFields'
import { AdRecovery } from './AdRecovery'
import { AdsWorkspace } from './AdsWorkspace'
import { adGuide, firstGuidedProblem, getLeaf, guideProblem, listProblem, setLeaf, splitValues } from './adGuidance'
import { toolFields, thresholdTitle } from './ads'
import type { AdDraft, Schema, Tool } from './model'
import type { Studio } from './useStudio'

afterEach(cleanup)
const open: Schema = { type: 'object' }
const ad: Tool = { name: 'ads_create_ad_set', mode: 'create', description: '', inputSchema: { type: 'object', properties: { targeting: open } } }
const draft: AdDraft = { id: 'A', name: ad.name, title: 'Conjunto de prueba', raw: '{}', revision: 0, dirty: true, json: false }

describe('Segmentación y listas de Meta Ads', () => {
  it('muestra los campos publicados por el catálogo, sin completar datos implícitos', () => {
    const targeting = { geo_locations: { countries: ['PE'], cities: [{ key: '10' }] }, custom_audiences: [{ id: '16' }] }
    const guide = adGuide('targeting', open, open, ad.name, targeting)!
    expect(guide.advanced).toBe(2)
    expect(guide.entries.map(entry => entry.path.join('.'))).toEqual(['geo_locations.countries', 'age_min', 'age_max', 'publisher_platforms', 'device_platforms'])
    const updated = setLeaf(targeting, ['geo_locations','countries'], ['MX'])
    expect(updated).toEqual({ ...targeting, geo_locations: { countries: ['MX'], cities: [{ key: '10' }] } })
    expect(setLeaf(updated, ['geo_locations','countries'], undefined)).toEqual({ ...targeting, geo_locations: { cities: [{ key: '10' }] } })
    expect(targeting.geo_locations.countries).toEqual(['PE'])
    expect(setLeaf({ geo_locations: { countries: ['CO'] } }, ['geo_locations','countries'], undefined)).toBeUndefined()
    expect(getLeaf(updated, ['geo_locations','countries'])).toEqual(['MX'])
  })
  it('respeta la definición de Meta aunque las opciones sean distintas a las habituales', () => {
    const root: Schema = { $defs: { edades: { type: 'integer', minimum: 25 } } }
    const schema: Schema = { type: 'object', properties: { age_min: { $ref: '#/$defs/edades' } } }
    const guide = adGuide('targeting', schema, root, ad.name, undefined)!
    expect(guide.entries).toHaveLength(1)
    expect(guideProblem('targeting', guide, { age_min: 24 })).toContain('Edad mínima')
    expect(adGuide('targeting', open, open, 'ads_update_entity', {})).toBeUndefined()
    expect(adGuide('targeting', { type: 'object', additionalProperties: false }, open, ad.name, {})).toBeUndefined()
    expect(adGuide('fields', { type: 'array', items: { type: 'object' } }, open, ad.name, [])).toBeUndefined()
    expect(adGuide('targeting', open, open, ad.name, 'opaque')).toBeUndefined()
    expect(adGuide('targeting', { type: 'object', properties: { container: { $ref: '#/$defs/t' } } }, { $defs: { t: { $ref: '#/$defs/t' } } }, ad.name, {})).toBeUndefined()
    expect(setLeaf({}, ['__proto__','x'], true)).toEqual({})
    expect(getLeaf({}, ['constructor'])).toBeUndefined()
  })
  it('valida límites y combinaciones sin considerar el presupuesto una segmentación', () => {
    expect(splitValues('countries',' pe, co; MX\nCL ')).toEqual(['PE','CO','MX','CL'])
    expect(splitValues('fields','spent\nimpresiones,semana')).toEqual(['spent','impresiones,semana'])
    expect(listProblem('countries', {}, ['PER'])).toMatch(/país/)
    expect(listProblem('special_ad_categories', {}, ['NONE','CREDIT'])).toMatch(/Ninguna/)
    expect(listProblem('fields', { minItems: 2 }, ['a'])).toMatch(/2/)
    expect(listProblem('fields', { maxItems: 1 }, ['a','b'])).toMatch(/1/)
    expect(firstGuidedProblem(ad,{ targeting: { age_min: 35, age_max: 25 } })).toMatch(/máxima/)
    expect(firstGuidedProblem(ad,{ targeting: { age_max: 66 } })).toMatch(/Edad máxima/)
    expect(firstGuidedProblem(ad,{ targeting: { age_min: 18, age_max: 52 }, daily_budget: 150 })).toBeUndefined()
  })
  it('escribe solo la selección visible y conserva los criterios avanzados', () => {
    function Edit() {
      const [data, setData] = useState({ ...draft, raw: '{"targeting":{"interests":[{"id":"33"}]}}' })
      return <><AdFields draft={data} tool={ad} edit={patch => setData(prev => ({ ...prev, ...patch }))} />
        <output data-testid="args">{data.raw}</output></>
    }
    const ui = render(<Edit />)
    const saved = () => JSON.parse(ui.getByTestId('args').textContent || '')
    fireEvent.change(ui.getByLabelText('Ubicaciones incluidas · Países'), { target: { value: 'pe, mx' } })
    fireEvent.change(ui.getByLabelText('Edad mínima'), { target: { value: '25' } })
    fireEvent.click(ui.getByRole('button', { name: 'Instagram' }))
    expect(saved()).toEqual({ targeting: { geo_locations: { countries: ['PE','MX'] }, age_min: 25, publisher_platforms: ['instagram'], interests: [{ id: '33' }] } })
    fireEvent.click(ui.getByRole('button', { name: 'Instagram' }))
    expect(saved().targeting.publisher_platforms).toBeUndefined()
    expect(ui.getByText(/Se conservan otros ajustes/)).toBeTruthy()
    fireEvent.click(ui.getByRole('button', { name: 'Editar Segmentación como JSON' }))
    expect((ui.getByLabelText('Segmentación') as HTMLTextAreaElement).value).toContain('interests')
  })
  it('retomar la misma versión descarta también el texto avanzado del editor', () => {
    const edit = vi.fn()
    const one = { ...draft, raw: '{"targeting":{"age_min":25}}' }
    const ui = render(<AdFields tool={ad} draft={one} edit={edit} />)
    fireEvent.click(ui.getByRole('button', { name: 'Editar Segmentación como JSON' }))
    fireEvent.change(ui.getByLabelText('Segmentación'), { target: { value: '{"age_min":50}' } })
    const two = { ...one, ...edit.mock.calls.at(-1)?.[0] }
    ui.rerender(<AdFields tool={ad} draft={two} edit={edit} />)
    expect((ui.getByLabelText('Segmentación') as HTMLTextAreaElement).value).toContain('50')
    ui.rerender(<AdFields tool={ad} draft={one} edit={edit} />)
    expect((ui.getByLabelText('Segmentación') as HTMLTextAreaElement).value).toContain('25')
    expect((ui.getByLabelText('Segmentación') as HTMLTextAreaElement).value).not.toContain('50')
  })
  it('separa la unidad de la regla y omite los límites si la acción no es de presupuesto', () => {
    const rule: Tool = { ...ad, name: 'clarin_change_ads_rule', inputSchema: { properties: { threshold: { type: 'integer' },
      budget_dimension: { type: 'string' }, trigger_type: { type: 'string' } } } }
    expect(toolFields(rule,{action:'all'}).map(v=>v.key)).toEqual(['trigger_type'])
    expect(thresholdTitle('absolute_max')).toContain('centavos')
    expect(thresholdTitle('percentage_change')).toContain('%')
    const entry = toolFields(rule, { action: 'edit_budget', trigger_type: 'percentage_change' })[0]
    expect(entry.schema.title).toContain('%')
    expect(entry.required).toBe(true)
  })
})

describe('Revisión de la creación en pausa', () => {
  it('muestra un estado incompatible y restaura la pausa al enviar el JSON sin estado', () => {
    const submit = vi.fn().mockResolvedValue(undefined)
    const connection = { provider: 'ads', generation: 'current', can_write: true }
    const tool = { ...ad, inputSchema: { properties: { status: { type: 'string' } } } }
    const studio = {
      overview: { connections: [connection], ready: true, can_publish: true },
      catalogs: { ads: { connection, catalog: { tools: [tool] } } }, busy: new Set<string>(),
    } as unknown as Studio
    function Editor() {
      const [data, setData] = useState({ ...draft, raw: '{"status":"ACTIVE"}' })
      return <AdsWorkspace studio={studio} draft={data} edit={setData} choose={setData}
        context={{}} setContext={vi.fn()} submit={submit} discard={vi.fn()} connect={vi.fn()} />
    }
    const ui = render(<Editor />)
    const review = ui.getByRole('button', { name: 'Revisar' })
    expect(ui.getByLabelText('Estado')).toHaveValue('ACTIVE')
    expect(ui.getByRole('alert')).toHaveTextContent('PAUSED')
    expect(review).toBeDisabled()
    fireEvent.click(review)
    expect(submit).not.toHaveBeenCalled()
    fireEvent.click(ui.getByRole('button', { name: 'Editar JSON' }))
    const editor = ui.getByLabelText('Parámetros JSON')
    fireEvent.change(editor, { target: { value: '{"account_id":"103"}' } })
    expect(review).toBeEnabled()
    fireEvent.click(review)
    const expected = { account_id: '103', status: 'PAUSED' }
    expect(submit).toHaveBeenCalledTimes(1)
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ review: true, arguments: expected }))
    expect(JSON.parse((editor as HTMLTextAreaElement).value)).toEqual(expected)
    fireEvent.click(ui.getByRole('button', { name: 'Ver formulario' }))
    expect(ui.getByLabelText('Estado')).toHaveValue('En pausa')
  })
})

describe('Borrador sin conexión de Ads', () => {
  it('permite guardar sin aprobación y jamás vuelve a usar la generación anterior', async () => {
    const submit = vi.fn().mockResolvedValue(undefined)
    const edit = vi.fn()
    const ui = render(<AdRecovery draft={{ ...draft, needsReview: true }} ready busy={false} available={false} edit={edit} discard={vi.fn()} submit={submit} />)
    fireEvent.click(ui.getByText('Guardar sin publicar'))
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1))
    expect(submit.mock.calls[0][0]).toMatchObject({ id: 'A', action: ad.name, review: false, revision: 0, arguments: {} })
    expect(submit.mock.calls[0][0]).not.toHaveProperty('generation')
    expect(ui.queryByText('Revisar en el editor')).toBeNull()
    expect(edit).not.toHaveBeenCalled()
  })
  it('muestra la entrada incompleta y requiere una decisión explícita para regresar al editor', () => {
    const submit = vi.fn()
    const edit = vi.fn()
    const local = { ...draft, incomplete: { targeting: '[123' }, needsReview: true }
    const ui = render(<AdRecovery draft={local} ready busy={false} available edit={edit} discard={vi.fn()} submit={submit} />)
    expect(ui.queryByText('Guardar sin publicar')).toBeNull()
    expect(ui.getByText(/123/)).toBeTruthy()
    fireEvent.click(ui.getByText('Revisar en el editor'))
    expect(edit).toHaveBeenCalledWith({ ...local, needsReview: false })
    expect(submit).not.toHaveBeenCalled()
  })
})
