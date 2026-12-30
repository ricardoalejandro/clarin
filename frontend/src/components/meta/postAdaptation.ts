import {
  approvedPage, cleanPost, count, emptyPost, expired, formats, hasFiles, mediaId, publicURL, textLimit, video,
  type CatalogResult, type OperationData, type Overview, type Platform, type Post, type Revision, type SocialDraft,
} from './model'

export type Adaptation = {
  from: Platform; to: Platform; generation: string
  notes: string[]; alternatives: { position: number; url: string }[]
}
export type SocialEditorDraft = SocialDraft & { adaptation?: Adaptation; reviewGeneration?: string }

export function localCopy<T extends Revision>(draft: T): T {
  return { ...draft, id: crypto.randomUUID(), revision: 0, dirty: true }
}

// A grant replacement closes pending reviews, even when the affected row
// is older than the activity window. Expiry or a missing catalog alone do not.
export function closedReview(draft: SocialEditorDraft, info: Overview) {
  if (!draft.reviewGeneration || draft.revision < 1) return false
  const row = info.operations.find(item => item.id === draft.id)
  if (row && (row.provider !== 'social' || row.awaiting_confirmation)) return false
  if (row && row.revision > draft.revision) return row.state === 'cancelled'
  const connection = info.connections.find(item => item.provider === 'social')
  return !connection || (!!connection.generation && connection.generation !== draft.reviewGeneration)
}

export function recoverReview(draft: SocialEditorDraft): SocialEditorDraft {
  return { ...localCopy(draft), reviewGeneration: undefined, scheduled: false, schedule: '',
    post: { ...draft.post, page_id: '', instagram_id: '' } }
}

// An unreviewed draft has no generation on the server. Once reviewed,
// the source must still belong to the current publishing connection.
export function copyGeneration(data: OperationData, target: Platform, info?: Overview, catalog?: CatalogResult) {
  const op = data.operation
  const post = data.content.post
  const conn = info?.connections.find(item => item.provider === 'social')
  if (!info?.can_publish || !info.ready || !info.social_ready || !conn?.generation || !conn.can_write || expired(conn) ||
    !catalog || catalog.connection.provider !== 'social' || catalog.connection.generation !== conn.generation ||
    !catalog.connection.can_write || expired(catalog.connection) ||
    !catalog.catalog.pages?.some(page => approvedPage(page) && (target === 'facebook' || page.instagram_id)) ||
    op.provider !== 'social' || op.action !== 'publish' || op.mode !== 'publish' || !post ||
    !formats[post.platform]?.includes(post.format) || op.awaiting_confirmation ||
    !['draft', 'review', 'scheduled', 'completed', 'failed', 'cancelled'].includes(op.state) ||
    (data.generation ? data.generation !== conn.generation : op.state !== 'draft') ||
    info.operations.some(item => item.id === op.id && (item.revision !== op.revision || item.state !== op.state || item.awaiting_confirmation))) return
  return conn.generation
}

function reusableURL(raw: string) {
  if (!publicURL(raw)) return false
  const url = new URL(raw)
  return !decodeURIComponent(url.pathname).startsWith('/api/meta/media/') &&
    !Array.from(url.searchParams.keys()).some(key => /^(access[_-]?token|app[_-]?secret(_proof)?|authorization|bearer|client[_-]?secret|password|refresh[_-]?token|api[_-]?key|cookie)$/i.test(key))
}

function reusableMedia(raw: string, privateReady: boolean) {
  const id = mediaId(raw)
  // The library persists canonical, opaque references. Never import a
  // temporary delivery URL or attempt to fetch a remote file here.
  return id ? privateReady && id !== '00000000-0000-0000-0000-000000000000' &&
    raw === raw.toLowerCase() && !raw.endsWith('.jpeg') : reusableURL(raw)
}

export function captionWarning(post: Post) {
  if (post.format === 'story') return ''
  const limit = textLimit(post.platform)
  if (count(post.text.trim()) > limit) return 'Acorta el texto a ' + limit + ' caracteres antes de revisar.'
  if (post.platform !== 'instagram') return ''
  let tags = 0, mentions = 0
  for (const match of post.text.matchAll(/(?:^|[^\p{L}\p{N}_])([#@])[\p{L}\p{N}_]/gu)) {
    if (match[1] === '#') tags++
    else mentions++
  }
  return tags > 30 || mentions > 20 ? 'Instagram admite hasta 30 hashtags y 20 menciones en el texto.' : ''
}

// Start from an empty editor. The original operation, destination, schedule,
// result, rights and approval never become part of this copy.
export function adaptPost(source: Post, to: Platform, generation: string, privateReady: boolean): SocialEditorDraft {
  const original = cleanPost(source)
  const post = emptyPost(to)
  const adaptation: Adaptation = { from: original.platform, to, generation, notes: [], alternatives: [] }
  const { notes } = adaptation
  post.text = original.text
  if (formats[to].includes(original.format)) post.format = original.format
  if (original.format === 'link' && original.link) {
    if (!reusableURL(original.link)) notes.push('Se omitió un enlace que no es público o contiene credenciales.')
    else if (to === 'facebook') post.link = original.link
    else {
      if (!post.text.includes(original.link)) post.text = [post.text, original.link].filter(Boolean).join('\n\n')
      notes.push('El enlace queda como texto en Instagram y no se podrá pulsar.')
    }
  }
  if (hasFiles(original.format)) {
    const files = original.media.flatMap((url, index) => {
      const path = url.split('?', 1)[0]
      if (!reusableMedia(url, privateReady) || (video(url) ? original.format === 'photo' :
        original.format === 'reel' || !(/\.jpe?g$/i.test(path) || (to === 'facebook' && /\.png$/i.test(path))))) return []
      return [{ position: index + 1, url }]
    })
    if (files.length !== original.media.length || (source.media?.length || 0) > original.media.length) {
      notes.push(to === 'instagram' && original.media.some(url => /\.png$/i.test(url.split('?', 1)[0])) ?
        'Instagram requiere JPEG. Se omitió el archivo PNG.' :
        'Se omitieron archivos incompatibles o sin acceso. Revisa los archivos antes de publicar.')
    }
    if (to === 'facebook' && (original.format === 'carousel' || original.format === 'story')) {
      post.format = files[0] && video(files[0].url) ? 'reel' : 'photo'
      if (original.format === 'carousel') {
        notes.push('Para Facebook se usa un solo archivo del carrusel.')
        if (files.length > 1) adaptation.alternatives = files
      } else notes.push('La historia se adaptó a una publicación de Facebook.')
    }
    post.media = files.slice(0, post.format === 'carousel' ? 20 : 1).map(file => file.url)
    if (post.format === 'photo' && original.format === 'photo') post.alt_text = original.alt_text
  }
  return { id: crypto.randomUUID(), title: '', revision: 0, dirty: true, post, adaptation, files: {}, scheduled: false, schedule: '' }
}
