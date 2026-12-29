import { blankArguments, toolFields } from './ads'
import { expired, type CatalogResult, type Connection, type Fields, type Report, type Tool } from './model'

export type Promotion = { tool: Tool; generation: string; input: Fields }

// Only copy the organic media identifier into a field unambiguously
// declared by this user's current MCP catalog. Partnership codes, budgets,
// targeting, activation and the ad account all remain deliberate inputs.
export function instagramPromotion(row: Report, connection: Connection | undefined, catalog: CatalogResult | undefined, canPublish: boolean): Promotion | undefined {
  if (!canPublish || !connection?.generation || connection.provider !== 'ads' || !connection.can_write || expired(connection) ||
    !catalog || catalog.connection.provider !== 'ads' || !catalog.connection.can_write || expired(catalog.connection) ||
    catalog.connection.generation !== connection.generation || !/^[1-9]\d{0,39}$/.test(row.id) ||
    !['IMAGE', 'VIDEO', 'CAROUSEL_ALBUM', 'REELS'].includes(row.media_type)) return
  const tool = catalog.catalog.tools?.find(t => t.name === 'ads_boost_ig_post' && t.mode === 'spend')
  if (!tool) return
  const targets = toolFields(tool).filter(({ key }) =>
    ['ig_media_id', 'instagram_media_id', 'ig_post_id', 'instagram_post_id', 'media_id'].includes(key))
  if (targets.length !== 1) return
  const { key, schema } = targets[0]
  const types = Array.isArray(schema.type) ? schema.type.filter(type => type !== 'null') : [schema.type]
  if (types.length !== 1 || types[0] !== 'string' || schema.const != null || schema.enum ||
    (schema.maxLength != null && row.id.length > schema.maxLength) ||
    (schema.minLength != null && row.id.length < schema.minLength)) return
  return { tool, generation: connection.generation, input: { ...blankArguments(tool), [key]: row.id } }
}
