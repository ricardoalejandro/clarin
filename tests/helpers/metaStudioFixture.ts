import type { Page } from '@playwright/test'
import { cloudTestAccount, cloudTestUser, studioSession } from './officialMetaFixture'
import type { Connection, Fields, Operation, OperationData, Provider, SaveRequest, Tool } from '../../frontend/src/components/meta/model'

export const metaTestTools: Tool[] = [
  { name: 'ads_get_ad_accounts', mode: 'read', description: 'Administra las cuentas disponibles.', inputSchema: { type: 'object' } },
  { name: 'ads_get_ad_entities', mode: 'read', description: 'Rendimiento por campaña.', inputSchema: {
    type: 'object', required: ['account_id'], properties: { account_id: { type: 'string' }, level: { type: 'string', enum: ['CAMPAIGN', 'ADSET'] } },
  } },
  { name: 'ads_create_campaign', mode: 'create', description: 'Crea una campaña en pausa.', inputSchema: {
    type: 'object', required: ['account_id', 'name', 'objective'],
    properties: { name: { type: 'string' }, account_id: { type: 'string' }, objective: { type: 'string', enum: ['OUTCOME_TRAFFIC', 'OUTCOME_LEADS'] },
      status: { type: 'string', enum: ['PAUSED','ACTIVE'] }, daily_budget: { type: 'integer', minimum: 1 }, fields: { type: 'array', items: { type: 'string' } },
      special_ad_categories: { type: 'array', items: { type: 'string', enum: ['NONE', 'EMPLOYMENT', 'CREDIT', 'HOUSING'] } } },
  } },
  { name: 'ads_create_ad_set', mode: 'create', description: '', inputSchema: {
    type: 'object', required: ['account_id', 'campaign_id'], properties: { account_id: { type: 'string' }, campaign_id: { type: 'string' }, status: { type: 'string' }, targeting: { type: 'object' } },
  } },
  { name: 'clarin_change_ads_rule', mode: 'spend', title: 'Configurar una regla de Ads MCP', description: '', inputSchema: { type: 'object',
    required: ['asset_type', 'business_id', 'asset_id', 'action', 'trigger_type', 'status'], properties: {
      asset_type: { type: 'string', enum: ['ad_account','catalog'] }, business_id: { type: 'string' }, asset_id: { type: 'string' },
      action: { type: 'string', enum: ['all', 'edit_budget', 'edit_catalog_products'] }, trigger_type: { type: 'string' },
      threshold: { type: 'integer' }, status: { type: 'string', enum: ['active', 'paused'] }, budget_dimension: { type: 'string', enum: ['daily', 'both'] },
    },
  } },
  { name: 'ads_create_creative', mode: 'create', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_create_ad', mode: 'create', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_activate_entity', mode: 'spend', description: 'Activa un anuncio.', inputSchema: { type: 'object', required: ['id'], properties: { id: { type: 'string' } } } },
  { name: 'ads_get_ad_account_custom_audiences', mode: 'read', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_boost_ig_post', mode: 'spend', description: 'Promociona una publicación de Instagram.', inputSchema: {
    type: 'object', required: ['ig_media_id', 'account_id'], properties: {
      ig_media_id: { type: 'string' }, account_id: { type: 'string' }, budget: { type: 'number' },
    },
  } },
  { name: 'ads_insights_performance_trend', mode: 'read', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_library_search', mode: 'read', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_catalog_list_products', mode: 'read', description: '', inputSchema: { type: 'object' } },
  { name: 'ads_create_upload_url', mode: 'create', description: '', inputSchema: {
    type: 'object', required: ['file_name', 'mime_type', 'file_size'], properties: {
      file_name: { type: 'string' }, mime_type: { type: 'string' }, file_size: { type: 'integer' },
    },
  } },
  { name: 'another_tool', mode: 'spend', description: '', inputSchema: { type: 'object' } },
]

export async function mockMeta(page: Page, base: string, options: { connected?: boolean; manager?: boolean; ready?: boolean } = {}) {
  await studioSession(page, base)
  const manager = options.manager !== false
  const now = new Date().toISOString()
  const pair = (provider: Provider): Connection => ({
    provider, generation: provider === 'ads' ? '10000000-1000-4444-9999-000000000001' : '10000000-1000-4444-9999-000000000002',
    can_write: manager, connection_type: 'oauth', connected_at: now, updated_at: now,
  })
  let connections = options.connected === false ? [] : [pair('social'), pair('ads')]
  const library = await page.evaluate(() => {
    const titles = ['Forma', 'Enfoque', 'Ritmo', 'Color', 'Taller', 'Círculo', 'Luz', 'Editar', 'Museo', 'Trama', 'Memoria', 'Rutas', 'Edición']
    return titles.map((title, i) => {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = 224
      const ctx = canvas.getContext('2d')!
      ctx.fillStyle = ['#fc684c','#b9caed','#f1da70','#b2dfbb'][i%4]
      ctx.fillRect(0,0,224,224)
      ctx.fillStyle = ['#9e2036','#495dba','#353224','#096752'][i%4]
      ctx.beginPath()
      ctx.arc(112, 154, 59, 0, Math.PI * 2)
      ctx.fill()
      ctx.fillStyle = '#161623'
      ctx.font = 'bold 39px sans-serif'
      ctx.fillText(title, 12, 47)
      ctx.font = '14px sans-serif'
      ctx.fillText('NUBE    /    TEMPORADA ' + (i+1), 14, 73)
      const id = '20000000-1000-4444-9999-' + String(20 + i).padStart(12, '0')
      return { id, url: 'asset:' + id + '.jpg', name: title + '.jpg', kind: 'image', size: (i+3)*81000,
        created_at: new Date().toISOString(), thumbnail: canvas.toDataURL('image/jpeg').split(',')[1] }
    })
  })
  const requests: {path: string; body?: any}[] = []
  const docs = new Map<string, OperationData>()
  const broken: string[] = []
  page.on('pageerror', err => broken.push(err.message))
  const snapshot = () => ({ account_id: cloudTestAccount, user_id: cloudTestUser, connections,
    ready: options.ready !== false, oauth: { ads: true, social: true }, social_ready: true, media_ready: true,
    can_publish: manager, operations: [...docs.values()].map(item => item.operation), has_more: false, callback: 'https://example.org/api/meta/oauth/callback' })
  await page.route('**/api/meta**', async route => {
    const request = route.request()
    const url = new URL(request.url())
    const path = url.pathname.slice('/api/meta'.length)
    const body = request.postData() && request.headers()['content-type']?.startsWith('application/json') ? request.postDataJSON() : undefined
    if (request.headers()['x-requested-with'] !== 'Clarin-Meta-' + cloudTestAccount + '-' + cloudTestUser) broken.push('owner header')
    requests.push({ path, body })
    const ok = (values: object) => route.fulfill({ json: { success: true, ...values } })
    if (!path) return ok(snapshot())
    if (path === '/catalog' || path === '/refresh') {
      const key = url.searchParams.get('provider') || body?.provider
      return ok({ connection: connections.find(p => p.provider === key), catalog: key === 'ads' ? { tools: metaTestTools } : { pages: [
        { id: '101', name: 'Estudio Nube', instagram_id: '301', instagram_username: 'estudionube', tasks: ['CREATE_CONTENT'] },
        { id: '102', name: 'Taller Abierto', instagram_id: '', tasks: ['ANALYZE'] },
      ] } })
    }
    if (path === '/agenda') {
      const time = (value: string | null) => Date.parse(value || '')
      const start = time(url.searchParams.get('from'))
      const end = time(url.searchParams.get('until'))
      return ok({ has_more: false, operations: snapshot().operations.filter(op =>
        op.state === 'scheduled' && time(op.scheduled_at || null) >= start && time(op.scheduled_at || null) < end) })
    }
    if (path === '/operations' && !body) return ok(snapshot())
    if (path === '/recent') return ok({ posts: [{ id: 'test', text: 'Nuevos talleres de fotografía', created_at: now, likes: 12, comments: 4, permalink: 'https://example.invalid' }] })
    if (path === '/query') {
      const data: Fields[] = body.action === 'ads_get_ad_accounts' ? [{ id: 'act_103', account_id: '103', name: 'Estudio Nube', currency: 'PEN' }] : [
        { name: 'Taller de fotografía', spend: 360, clicks: 724, impressions: 17890 },
        { name: 'Cursos de verano', spend: 220, clicks: 628, impressions: 9300 },
        { name: 'Clase abierta', spend: 145, clicks: 308, impressions: 8132 },
      ]
      return ok({ output: { data } })
    }
    if (path === '/assets/list') {
      const rows = library.filter(item => body.extensions.includes('.jpg') && item.name.toLowerCase().includes(body.query.toLowerCase()))
      const start = body.id ? rows.findIndex(a => a.id === body.id) + 1 : 0
      return ok({ assets: rows.slice(start, start+12), has_more: rows.length > start+12 })
    }
    const file = library.find(item => path === '/assets/' + item.id)
    if (file) return route.fulfill({ body: Buffer.from(file.thumbnail,'base64'), contentType: 'image/jpeg' })
    if (path === '/assets') return ok({ asset: { id: '10000000-1000-4444-9999-000000000010', name: 'prueba.jpg', kind: 'image', url: 'asset:10000000-1000-4444-9999-000000000010.jpg' } })
    if (path.startsWith('/assets/')) return route.fulfill({ body: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M/wHwAF/gL+XpgZYQAAAABJRU5ErkJggg==','base64'), contentType: 'image/png' })
    if (path === '/operations') {
      const input = body as SaveRequest
      const op: Operation = { id: input.id, action: input.action, title: input.title, provider: input.provider,
        revision: input.revision + 1, updated_at: now, created_at: now, review_until: new Date(Date.now() + 600000).toISOString(),
        mode: input.provider === 'social' ? 'publish' : metaTestTools.find(t => t.name === input.action)!.mode, scheduled_at: input.scheduled_at, state: input.review ? 'review' : 'draft' }
      docs.set(op.id, { operation: op, generation: input.generation, content: { arguments: input.arguments, post: input.post, destination: 'Estudio Nube' } })
      return ok(docs.get(op.id)!)
    }
    if (path.startsWith('/operations/')) {
      const [, ,id, decision] = path.split('/')
      const result = docs.get(id)!
      if (decision) result.operation = { ...result.operation, revision: result.operation.revision + 1, state: decision === 'cancel' ? 'cancelled' : result.operation.scheduled_at ? 'scheduled' : 'queued' }
      return ok(result)
    }
    if (path === '/connect' || path === '/disconnect') {
      connections = connections.filter(conn => conn.provider !== body.provider)
      if (path === '/connect') connections.push({ ...pair(body.provider), can_write: body.write, connection_type: 'token' })
      return ok(snapshot())
    }
    if (path === '/oauth/finish') return ok(snapshot())
    broken.push(path)
    return route.fulfill({ status: 404 })
  })
  return { requests, broken, docs }
}
