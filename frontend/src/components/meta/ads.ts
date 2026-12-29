import type { AdResult, Fields, Schema, Tool } from './model'

const titles: Record<string, string> = {
  ads_get_ad_accounts: 'Cuentas publicitarias', ads_get_ad_account_pages: 'Páginas de la cuenta', ads_get_user_pages: 'Mis páginas',
  ads_get_pages_for_business: 'Páginas del negocio', ads_get_field_context: 'Campos de los informes',
  ads_create_campaign: 'Crear campaña', ads_create_ad_set: 'Crear conjunto de anuncios', ads_create_ad: 'Crear anuncio',
  ads_create_creative: 'Crear contenido del anuncio', ads_create_upload_url: 'Generar enlace de carga',
  ads_get_creatives: 'Contenidos publicitarios', ads_get_creative_ads: 'Anuncios que usan un contenido',
  ads_get_ad_images: 'Imágenes', ads_get_ad_videos: 'Vídeos', ads_get_ad_preview: 'Vista previa de un anuncio',
  ads_get_ad_entities: 'Campañas y rendimiento', ads_update_entity: 'Editar campaña, conjunto o anuncio',
  ads_activate_entity: 'Activar publicidad', ads_library_search: 'Biblioteca de anuncios',
  ads_get_ig_accounts: 'Cuentas de Instagram', ads_get_ig_media: 'Publicaciones para promocionar',
  ads_boost_ig_post: 'Promocionar en Instagram', ads_ig_partnership_permission_manager: 'Colaboraciones en Instagram',
  ads_fb_partner_permission_manager: 'Colaboraciones en Facebook', ads_get_ad_account_custom_audiences: 'Mis públicos',
  ads_get_custom_audience: 'Detalles de un público', ads_get_custom_audience_adsets: 'Conjuntos con este público',
  ads_create_custom_audience: 'Crear público personalizado', ads_update_custom_audience: 'Editar público',
  ads_update_custom_audience_users: 'Actualizar miembros del público', ads_delete_custom_audience: 'Eliminar público',
  ads_get_opportunity_score: 'Oportunidades de mejora', ads_insights_advertiser_context: 'Contexto del anunciante',
  ads_insights_anomaly_signal: 'Cambios inusuales', ads_insights_auction_ranking_benchmarks: 'Rendimiento en subastas',
  ads_insights_industry_benchmark: 'Comparar con el sector', ads_insights_performance_trend: 'Tendencias',
  ads_get_dataset_details: 'Ficha del conjunto de datos', ads_get_datasets: 'Conjuntos de datos', ads_get_dataset_stats: 'Estadísticas de datos',
  ads_get_dataset_quality: 'Calidad de los datos', ads_get_customconversions: 'Conversiones personalizadas',
  ads_get_errors: 'Diagnóstico de errores', ads_get_help_article: 'Buscar en la ayuda de Meta',
  ads_account_get_activity_logs: 'Historial de la cuenta', ads_experiment_check_eligibility: 'Comprobar requisitos de pruebas',
  ads_experiment_list_tests: 'Mis experimentos', ads_experiment_abtest_get_test: 'Detalles de prueba A/B',
  ads_experiment_abtest_create_test: 'Crear prueba A/B', ads_experiment_abtest_update_test: 'Editar prueba A/B',
  ads_experiment_lift_create_test: 'Crear estudio de incremento', ads_experiment_lift_get_test: 'Resultados de incremento',
  ads_pixel_event_read: 'Eventos del píxel', ads_pixel_event_create: 'Crear evento del píxel',
  ads_pixel_event_delete: 'Eliminar evento del píxel', ads_pixel_event_update: 'Editar evento del píxel',
  ads_pixel_parameter_create: 'Crear parámetro del píxel', ads_pixel_parameter_read: 'Parámetros del píxel',
  ads_pixel_parameter_delete: 'Eliminar parámetro del píxel', ads_pixel_parameter_update: 'Editar parámetro del píxel',
  ads_catalog_create: 'Crear catálogo', ads_catalog_create_feed_rule: 'Crear regla de catálogo',
  ads_catalog_create_product_feed: 'Crear fuente de productos', ads_catalog_create_product_feed_upload_session: 'Preparar carga de productos',
  ads_catalog_create_product_set: 'Crear conjunto de productos', ads_catalog_create_video_template: 'Crear plantilla de vídeo',
  ads_catalog_delete_product: 'Eliminar producto', ads_catalog_delete_video_template: 'Eliminar plantilla de vídeo',
  ads_catalog_event_source_connect: 'Conectar fuente de eventos', ads_catalog_event_source_disconnect: 'Desconectar fuente de eventos',
  ads_catalog_event_source_get: 'Fuente de eventos', ads_catalog_event_source_get_catalogs: 'Catálogos conectados',
  ads_catalog_event_source_get_health: 'Diagnóstico de la fuente', ads_catalog_event_source_get_recommendations: 'Recomendaciones de eventos',
  ads_catalog_get_data_sources: 'Fuentes de datos', ads_catalog_get_diagnostics: 'Diagnóstico de catálogo',
  ads_catalog_get_dynamic_ads_health: 'Estado de anuncios dinámicos', ads_catalog_get_feed_rules: 'Reglas de fuentes',
  ads_catalog_get_product_feed_upload_sessions: 'Cargas de productos', ads_catalog_get_suggested_filter: 'Filtros sugeridos',
  ads_catalog_list_catalogs: 'Mis catálogos', ads_catalog_list_dpa_eligible_catalogs: 'Catálogos para anuncios dinámicos',
  ads_catalog_list_guidance: 'Recomendaciones del catálogo', ads_catalog_list_product_feeds: 'Fuentes de productos',
  ads_catalog_list_product_sets: 'Conjuntos de productos', ads_catalog_list_products: 'Productos',
  ads_catalog_list_video_template_assets: 'Recursos de vídeo', ads_catalog_list_video_templates: 'Plantillas de vídeo',
  ads_catalog_product_create: 'Crear producto', ads_catalog_product_feed_delete: 'Eliminar fuente de productos',
  ads_catalog_product_feed_delete_rule: 'Eliminar regla de fuente', ads_catalog_product_set_delete: 'Eliminar conjunto de productos',
  ads_catalog_update_catalog: 'Editar catálogo', ads_catalog_update_product: 'Editar producto',
  ads_catalog_update_product_feed: 'Editar fuente de productos', ads_catalog_update_product_set: 'Editar conjunto de productos',
}

const fields: Record<string, string> = {
  file_name: 'Nombre del archivo', mime_type: 'Formato MIME', file_size: 'Tamaño en bytes',
  id: 'Identificador', name: 'Nombre', ad_account_id: 'Cuenta publicitaria', account_id: 'Cuenta publicitaria',
  campaign_id: 'ID de campaña', campaign_name: 'Nombre de campaña', adset_id: 'ID del conjunto de anuncios', ad_set_id: 'ID del conjunto de anuncios',
  ad_id: 'ID de anuncio', creative_id: 'ID de contenido', ad_creative_id: 'ID de contenido', page_id: 'Página de Facebook', instagram_actor_id: 'Cuenta de Instagram',
  business_id: 'ID del negocio', catalog_id: 'Catálogo', ig_media_id: 'Publicación de Instagram', instagram_media_id: 'Publicación de Instagram',
  ig_post_id: 'Publicación de Instagram', instagram_post_id: 'Publicación de Instagram', custom_audience_id: 'ID del público',
  level: 'Nivel del informe', entity_type: 'Tipo de activo', entity_id: 'ID de activo', fields: 'Campos', objective: 'Objetivo',
  buying_type: 'Tipo de compra', special_ad_categories: 'Categorías especiales', daily_budget: 'Presupuesto diario', lifetime_budget: 'Presupuesto total',
  budget: 'Presupuesto', bid_amount: 'Importe de puja', spend_cap: 'Límite de gasto', bid_strategy: 'Estrategia de puja', status: 'Estado',
  configured_status: 'Estado configurado', effective_status: 'Estado efectivo', start_time: 'Inicio', end_time: 'Fin',
  date_preset: 'Periodo', time_range: 'Intervalo de fechas', since: 'Desde', until: 'Hasta', date_start: 'Fecha de inicio', date_stop: 'Fecha de fin',
  optimization_goal: 'Optimización', billing_event: 'Evento de facturación', targeting: 'Segmentación', destination_type: 'Destino',
  asset_type: 'Tipo de activo', asset_id: 'ID de activo', action: 'Acción', trigger_type: 'Cuándo bloquear',
  budget_dimension: 'Presupuesto al que se aplica',
  geo_locations: 'Ubicaciones incluidas', excluded_geo_locations: 'Ubicaciones excluidas', countries: 'Países', country_groups: 'Grupos de países',
  special_ad_category_country: 'Países de las categorías especiales', age_min: 'Edad mínima', age_max: 'Edad máxima', genders: 'Géneros',
  device_platforms: 'Dispositivos', publisher_platforms: 'Plataformas', instagram_positions: 'Ubicaciones en Instagram',
  facebook_positions: 'Ubicaciones en Facebook', breakdowns: 'Desgloses', targeting_automation: 'Expansión del público',
  placements: 'Ubicaciones', audience_id: 'Público', image_hash: 'Identificador de imagen', image_url: 'Enlace de imagen', video_id: 'ID de vídeo',
  link: 'Enlace', message: 'Texto principal', headline: 'Título', body: 'Texto', description: 'Descripción', call_to_action: 'Llamada a la acción',
  search_terms: 'Términos de búsqueda', query: 'Consulta', search: 'Buscar', limit: 'Límite de resultados', after: 'Página siguiente', offset: 'Inicio',
  filter: 'Filtro', filters: 'Filtros', filtering: 'Filtros', metrics: 'Métricas', currency: 'Moneda', timezone_name: 'Zona horaria',
  account_status: 'Estado de la cuenta', impressions: 'Impresiones', spend: 'Gasto', reach: 'Alcance', clicks: 'Clics', ctr: 'CTR', cpc: 'CPC', cpm: 'CPM',
  conversions: 'Conversiones', cost_per_result: 'Coste por resultado', results: 'Resultados', frequency: 'Frecuencia',
}
const values: Record<string, string> = {
  OUTCOME_AWARENESS: 'Reconocimiento', OUTCOME_TRAFFIC: 'Tráfico', OUTCOME_ENGAGEMENT: 'Interacción', OUTCOME_LEADS: 'Clientes potenciales',
  OUTCOME_SALES: 'Ventas', OUTCOME_APP_PROMOTION: 'Promoción de aplicación', ACTIVE: 'Activo', PAUSED: 'En pausa', DELETED: 'Eliminado',
  CAMPAIGN: 'Campañas', ADSET: 'Conjuntos de anuncios', AD: 'Anuncios', ACCOUNT: 'Cuenta', AUCTION: 'Subasta',
  TODAY: 'Hoy', YESTERDAY: 'Ayer', LAST_7D: 'Últimos 7 días', LAST_14D: 'Últimos 14 días', LAST_30D: 'Últimos 30 días',
  THIS_MONTH: 'Este mes', LAST_MONTH: 'Mes anterior', MAXIMUM: 'Todo el periodo', AD_ACCOUNT: 'Cuenta publicitaria', CATALOG: 'Catálogo',
  EDIT_BUDGET: 'Editar presupuesto', CREATE_CAMPAIGN: 'Crear campañas', CREATE_AD_SET: 'Crear conjuntos', CREATE_AD: 'Crear anuncios',
  EDIT_STATUS: 'Cambiar estado', EDIT_TARGETING: 'Editar segmentación', EDIT_CREATIVE: 'Editar contenido', ALL: 'Todas las acciones',
  EDIT_CATALOG_PRODUCTS: 'Editar productos', EDIT_CATALOG_PRODUCT_SETS: 'Editar conjuntos de productos',
  ALWAYS: 'Siempre', ABSOLUTE_CHANGE: 'Aumento de importe', ABSOLUTE_MAX: 'Tope de presupuesto', PERCENTAGE_CHANGE: 'Aumento porcentual',
  NONE: 'Ninguna', EMPLOYMENT: 'Empleo', CREDIT: 'Crédito', FINANCIAL_PRODUCTS_SERVICES: 'Productos y servicios financieros',
  HOUSING: 'Vivienda', ISSUES_ELECTIONS_POLITICS: 'Temas sociales, elecciones o política', DESKTOP: 'Ordenador', MOBILE: 'Móvil',
  INSTAGRAM: 'Instagram', FACEBOOK: 'Facebook', THREADS: 'Threads', AUDIENCE_NETWORK: 'Audience Network', MESSENGER: 'Messenger',
  ACTIVE_SPEND_GATE: 'Con gasto activo', DAILY: 'Diario', LIFETIME: 'Total', BOTH: 'Ambos',
}
const humanize = (v: string) => v.replace(/^ads_/, '').replaceAll('_', ' ').replace(/^./, b => b.toUpperCase())
export const toolTitle = (name: string, tool?: Tool) => Object.hasOwn(titles, name) ? titles[name] : tool?.title || humanize(name)
export const fieldTitle = (name: string, schema?: Schema) => Object.hasOwn(fields, name) ? fields[name] : schema?.title || humanize(name)
export const valueTitle = (v: string) => values[v.toUpperCase()] || humanize(v)
export const translatedValue = (v: string) => values[v.toUpperCase()]
export function category(tool: Tool) {
  const name = tool.name
  if (name.startsWith('clarin_')) return 'Reglas de Meta'
  if (/^ads_catalog_/.test(name)) return 'Catálogos'
  if (name.includes('audience')) return 'Públicos'
  if (name.includes('experiment')) return 'Experimentos'
  if (/pixel|dataset|conversion/.test(name)) return 'Medición'
  if (/insights|opportunity|ad_entities|field_context/.test(name)) return 'Informes'
  if (/accounts|pages/.test(name)) return 'Cuentas y páginas'
  if (/media|image|video|creative|_preview|upload|library/.test(name)) return 'Contenido'
  if (/campaign|ad_set|create_ad|entity|boost|partner/.test(name)) return 'Campañas'
  return 'Más herramientas'
}
export const workflow = [
  ['ads_get_ad_accounts', 'Cuentas'], ['ads_create_campaign', 'Campaña'], ['ads_create_ad_set', 'Conjunto'],
  ['ads_create_creative', 'Contenido'], ['ads_create_ad', 'Anuncio'], ['ads_activate_entity', 'Activación'],
] as const
export const initialTools = ['ads_get_ad_accounts', 'ads_get_ad_entities', 'ads_create_campaign', 'ads_create_ad_set', 'ads_create_creative', 'ads_create_ad', 'ads_activate_entity', 'ads_boost_ig_post', 'ads_get_ad_account_custom_audiences', 'ads_library_search']
export function sortTools(tools: Tool[]) {
  const rank = (t: Tool) => { const i = initialTools.indexOf(t.name); return i < 0 ? 100 : i }
  return [...tools].sort((a, b) => rank(a) - rank(b) || toolTitle(a.name, a).localeCompare(toolTitle(b.name, b), 'es'))
}

function localReference(ref: string, root: Schema) {
  const path = ref.slice(2).split('/').map(s => s.replaceAll('~1', '/').replaceAll('~0', '~'))
  let current: unknown = root
  for (const part of path) {
    if (!current || typeof current !== 'object' || !Object.hasOwn(current, part)) return
    current = (current as Fields)[part]
  }
  if (current && typeof current === 'object') return current as Schema
}

export function resolveSchema(spec: Schema, root: Schema, depth = 0): Schema {
  if (!spec || depth > 6) return {}
  if (spec.$ref?.startsWith('#/')) {
    const current = localReference(spec.$ref, root)
    if (!current) return {}
    const { $ref: _, ...rest } = spec
    return { ...resolveSchema(current, root, depth + 1), ...rest }
  }
  const choices = (spec.oneOf || spec.anyOf)?.filter(item => item.type !== 'null')
  if (choices?.length === 1) return { ...spec, ...resolveSchema(choices[0], root, depth + 1) }
  if (spec.allOf?.length === 1) return { ...resolveSchema(spec.allOf[0], root, depth + 1), ...spec }
  return spec
}

// Keep all declared top-level fields of paused creations, including siblings
// of a reference. Never choose between distinct alternatives for the user.
function creationSchema(root: Schema): Schema {
  const properties = new Map<string, Schema>()
  const required = new Set<string>()
  const pending = new Set([root])
  for (const schema of pending) {
    for (const [name, field] of Object.entries(schema.properties ?? {})) {
      if (!properties.has(name)) properties.set(name, field)
    }
    for (const name of schema.required ?? []) required.add(name)
    if (schema.$ref?.startsWith('#/')) {
      const target = localReference(schema.$ref, root)
      if (target) pending.add(target)
    }
    for (const part of schema.allOf ?? []) pending.add(part)
    for (const alternatives of [schema.oneOf, schema.anyOf]) {
      const choices = alternatives?.filter(part => part.type !== 'null')
      if (choices?.length === 1) pending.add(choices[0])
    }
  }
  return { properties: Object.fromEntries(properties), required: [...required] }
}
export function fieldType(schema: Schema) {
  const type = Array.isArray(schema.type) ? schema.type.find(v => v !== 'null') : schema.type
  return type || (schema.properties ? 'object' : schema.items ? 'array' : 'json')
}
export function thresholdTitle(trigger: unknown) {
  if (trigger === 'percentage_change') return 'Aumento máximo (%)'
  if (trigger === 'absolute_change') return 'Aumento máximo (centavos)'
  if (trigger === 'absolute_max') return 'Tope de presupuesto (centavos)'
  return 'Umbral de presupuesto'
}
export function toolFields(tool: Tool, fields: Fields = {}) {
  const schema = pausedCreation(tool.name) ? creationSchema(tool.inputSchema) : resolveSchema(tool.inputSchema, tool.inputSchema)
  const required = schema.required || []
  const rule = tool.name === 'clarin_change_ads_rule'
  const id = ['ad_account_id', 'account_id', 'business_id', 'name', 'campaign_name']
  const priority = (k: string) => (rule ? ['asset_type', 'business_id', 'asset_id', 'action', 'trigger_type', 'status', 'threshold', 'budget_dimension'] : id).indexOf(k)
  return Object.entries(schema.properties || {}).filter(([key]) => !['__proto__', 'constructor', 'prototype'].includes(key))
    .filter(([key]) => !rule || fields.action === 'edit_budget' || !['threshold', 'budget_dimension'].includes(key))
    .map(([key, spec]) => {
      let field = resolveSchema(spec, tool.inputSchema)
      let mandatory = required.includes(key)
      if (rule && key === 'threshold' && fields.action === 'edit_budget') {
        mandatory = true
        field = { ...field, title: thresholdTitle(fields.trigger_type) }
      }
      if (rule && key === 'action' && fields.asset_type) field = { ...field, enum: field.enum?.filter(value =>
        value === 'all' || String(value).startsWith('edit_catalog_') === (fields.asset_type === 'catalog')) }
      if (rule && key === 'trigger_type' && fields.action) field = { ...field, enum: fields.action === 'edit_budget'
        ? ['percentage_change', 'absolute_change', 'absolute_max'] : [String(fields.action).startsWith('edit_catalog_') ? 'active_spend_gate' : 'always'] }
      return { key, schema: field, required: mandatory }
    }).sort((a, b) => Number(b.required) - Number(a.required) || (priority(a.key) < 0 ? 999 : priority(a.key)) - (priority(b.key) < 0 ? 999 : priority(b.key)))
}

export const pausedCreation = (action: string) => ['ads_create_campaign', 'ads_create_ad', 'ads_create_ad_set'].includes(action)
export const statusField = (key: string) => ['status', 'initial_status', 'configured_status'].includes(key.toLowerCase())

// Raw JSON and resumed drafts may omit an optional status. Add only fields
// advertised by this catalog, and never conceal an explicit conflicting value.
export function creationArguments(tool: Tool, fields: Fields) {
  if (!pausedCreation(tool.name)) return fields
  const missing = toolFields(tool).filter(({ key }) => statusField(key) && !Object.hasOwn(fields, key))
  if (!missing.length) return fields
  return { ...fields, ...Object.fromEntries(missing.map(({ key }) => [key, 'PAUSED'])) }
}

export function creationNotice(fields: Fields) {
  const keys = Object.keys(fields).filter(statusField)
  if (keys.some(key => fields[key] !== 'PAUSED')) {
    return { problem: true, text: 'Corrige el estado en el JSON. La creación solo admite PAUSED.' }
  }
  return { problem: false, text: keys.length
    ? 'Se solicitará la creación en pausa. La activación se revisa por separado.'
    : 'Meta crea en pausa de forma predeterminada. Comprueba el estado en Meta antes de activar la entrega.' }
}

export function blankArguments(tool: Tool, context: Fields = {}) {
  const input: Fields = {}
  for (const { key, schema } of toolFields(tool)) {
    if (pausedCreation(tool.name) && statusField(key)) input[key] = 'PAUSED'
    else if (schema.const != null) input[key] = schema.const
    else if (['ad_account_id', 'account_id', 'campaign_id', 'adset_id', 'ad_set_id', 'creative_id', 'ad_creative_id'].includes(key) && typeof context[key] === 'string' && fieldType(schema) === 'string') input[key] = context[key]
  }
  return input
}
export function firstMissing(tool: Tool, fields: Fields) {
  return toolFields(tool, fields).find(({ required, key }) => required && (fields[key] === undefined || fields[key] === null || (typeof fields[key] === 'string' && fields[key].trim() === '')))?.key
}

const maxRows = 250
const wrappers = ['data', 'result', 'results', 'rows', 'ad_accounts', 'accounts', 'campaigns', 'entities',
  'ads', 'items', 'rules', 'insights', 'pages', 'catalogs', 'products', 'ad_sets', 'adsets', 'creatives', 'audiences', 'datasets']

export function resultRows(data: unknown, depth = 0): Fields[] {
  if (!data || typeof data !== 'object' || depth > 4) return []
  if (Array.isArray(data)) {
    const rows: Fields[] = []
    for (const item of data) {
      if (item && typeof item === 'object' && !Array.isArray(item)) rows.push(item)
      if (rows.length === maxRows) break
    }
    return rows
  }
  const row = data as Fields
  if (Object.hasOwn(row, 'id')) return [row]
  for (const k of wrappers) {
    if (row[k] && typeof row[k] === 'object') return resultRows(row[k], depth + 1)
  }
  return Object.keys(row).length ? [row] : []
}

// MCP tools can send the same output as structuredContent and as JSON text.
// Prefer the structured response. Keep plain-language notes in either mode.
export function resultBlocks(result?: AdResult) {
  const messages: string[] = []
  const rows: Fields[] = []
  let data = result?.data ?? undefined
  let count = 0
  for (const block of result?.text ?? []) {
    const text = block.trim()
    if (!text) continue
    if (text.startsWith('{') || text.startsWith('[')) {
      try {
        const parsed = JSON.parse(text)
        if (result?.data == null) {
          if (count++ === 0) data = parsed
          if (rows.length < maxRows) rows.push(...resultRows(parsed).slice(0, maxRows - rows.length))
        }
        continue
      } catch { /* a human-readable message can also start with a bracket */ }
    }
    messages.push(text)
  }
  return { data: count > 1 ? rows : data, message: messages.join('\n\n') }
}

// Transfers between creation steps must still validate one original envelope.
export function resultData(result?: AdResult): unknown {
  return resultBlocks(result).data
}

// Only plain, direct ad preview links can become links in the results.
// Never extract URLs from provider-supplied HTML, Markdown or short links.
export function metaPreviewURL(value: unknown): string | undefined {
  if (typeof value !== 'string' || value.length > 8192 || !value.startsWith('https://') ||
    /[\s<>"'\\]/.test(value) || value.includes('[oculto]')) return
  try {
    const url = new URL(value)
    if (!['https://www.facebook.com', 'https://business.facebook.com', 'https://adsmanager.facebook.com'].includes(url.origin) ||
      url.username || url.password || url.hash ||
      !/^\/(ads|adsmanager)\/(api\/)?preview(_iframe\.php|\/[\w-]+)?\/?$/.test(url.pathname)) return
    for (const [key, item] of url.searchParams) {
      if (/token|secret|authorization|cookie|password|redirect|return|target|next|url|continue|%/i.test(key) ||
        /:\/\/|^\/\/|\[oculto\]|[\r\n]/i.test(item)) return
    }
    return url.href
  } catch { return }
}

export function dataURLCSV(rows: Fields[]) {
  rows = rows.slice(0, maxRows)
  const keys = [...new Set(rows.flatMap(item => Object.keys(item)))].slice(0, 100)
  const value = (v: unknown) => {
    const s = v == null ? '' : typeof v === 'object' ? JSON.stringify(v) : String(v)
    const forceText = /^[\s\u200b-\u200f]*[=+@\-\t\r\n＝＋＠－]/u.test(s) || /^\s*\d{15,}\s*$/.test(s)
    return '"' + (forceText ? "'" : '') + s.replaceAll('"', '""') + '"'
  }
  return '\ufeff' + [keys.map(value), ...rows.map(item => keys.map(k => value(item[k])))].map(r => r.join(',')).join('\r\n')
}
