export type MediaVariant = 'thumb' | 'full' | 'video' | 'sticker' | 'link_preview' | 'audio' | 'document'
const uuid = /^[a-f\d]{8}-(?:[a-f\d]{4}-){3}[a-f\d]{12}$/i

/** The URL is a legacy local hint only. The server resolves the actual object.
 * An optimistic upload or a favorite without a persisted message has no slot. */
export function mediaRequest(url: string, variant: MediaVariant, id?: string, size?: number | null) {
  if (!id || !uuid.test(id) || !url.startsWith('/api/media/')) return null
  const owner = /^\/api\/media\/file\/([^/]+)\//.exec(url)?.[1]
  const account = owner && uuid.test(owner) ? owner : undefined
  const slot = variant === 'sticker' || variant === 'link_preview' || variant === 'audio' || variant === 'document'
  const path = '/api/chats/media/' + id + (slot ? '?slot=' : '?view=') + variant
  // Never fetch long clips just for a poster. Keep voice messages on demand.
  const stream = variant === 'audio' || variant === 'document'
    || (variant === 'video' && !(size && size > 0 && size <= 4 * 1024 * 1024))
    || ((variant === 'thumb' || variant === 'full') && !!size && size > (variant === 'thumb' ? 12 : 16) * 1024 * 1024)
  return { account, path, stream }
}
