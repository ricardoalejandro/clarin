import { describe, expect, it } from 'vitest'
import { instagramPromotion } from './instagramPromotion'
import type { Connection, Report, Schema, Tool } from './model'

const account: Connection = { provider: 'ads', can_write: true, generation: 'a', connected_at: '', updated_at: '', connection_type: 'oauth' }
const post: Report = { id: '19123456789876543210', text: 'Anuncio', likes: 23, comments: 9, created_at: '', media_type: 'REELS', permalink: '' }
const tool: Tool = { name: 'ads_boost_ig_post', mode: 'spend', description: '', inputSchema: {
  properties: { budget: { type: 'number', default: 123 }, ig_media_id: { type: 'string' }, status: { type: 'string', default: 'ACTIVE' } },
} }
const catalog = { connection: account, catalog: { tools: [tool] } }
describe('Prepare an organic post for advertising', () => {
  it('keeps long media IDs intact and does not submit, choose an account or set a budget', () => {
    expect(instagramPromotion(post, account, catalog, true)).toEqual({ tool, generation: 'a', input: { ig_media_id: post.id } })
  })
  it('never offers promotion across generations, expired credentials, missing write or missing publish rights', () => {
    for (const grant of [undefined, { ...account, generation: 'b' }, { ...account, can_write: false }, { ...account, expires_at: '2000-01-01' }]) {
      expect(instagramPromotion(post, grant, catalog, true)).toBeUndefined()
    }
    expect(instagramPromotion(post, account, catalog, false)).toBeUndefined()
    expect(instagramPromotion(post, account, undefined, true)).toBeUndefined()
  })
  it('does not infer a field from ambiguous or incompatible MCP schemas', () => {
    const fields: Record<string, Schema>[] = [
      { post_id: { type: 'string' } }, { ig_media_id: { type: 'number' } },
      { media_id: { type: 'string' }, ig_post_id: { type: 'string' } },
      { media_id: { type: 'string', const: '987' } }, { instagram_media_id: { type: 'string', maxLength: 4 } },
    ]
    for (const properties of fields) {
      const mirror = { ...catalog, catalog: { tools: [{ ...tool, inputSchema: { properties } }] } }
      expect(instagramPromotion(post, account, mirror, true)).toBeUndefined()
    }
    expect(instagramPromotion({ ...post, media_type: 'AD' }, account, catalog, true)).toBeUndefined()
    expect(instagramPromotion({ ...post, id: '123_99' }, account, catalog, true)).toBeUndefined()
  })
})
