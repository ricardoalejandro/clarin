import { describe, expect, it } from 'vitest'
import { adaptPost, captionWarning, closedReview, copyGeneration, localCopy, recoverReview } from './postAdaptation'
import { cleanPost, emptyPost, postError, type CatalogResult, type Connection, type OperationData, type Overview, type Post } from './model'

const jpeg = 'asset:20000000-1000-4444-9999-000000000020.jpg'
const video = 'https://cdn.example.org/visita.mp4?version=1'
const caption = 'Caminos de luz. Una tarde de fotografía 📷'
const photo: Post = { ...emptyPost(), page_id: '101', text: caption, format: 'photo', media: [jpeg], alt_text: 'Galería de fotografía' }
const source: OperationData = {
  operation: { id: 'src', revision: 3, title: 'Vernissage', action: 'publish', mode: 'publish', provider: 'social',
    state: 'completed', created_at: '', updated_at: '', approved_at: '2026-01-01', scheduled_at: '2026-01-02' },
  content: { post: photo, destination: 'Estudio Nube' }, generation: 'g', result: { id: '762', platform: 'facebook' },
}
const conn: Connection = { provider: 'social', can_write: true, generation: 'g', connected_at: '', updated_at: '', connection_type: 'oauth' }
const page = { id: '101', instagram_id: '301', instagram_username: 'estudionube', name: 'Nube', tasks: ['CREATE_CONTENT'] }
const catalog: CatalogResult = { connection: conn, catalog: { pages: [page] } }
const info: Overview = { account_id: 'a', user_id: 'u', can_publish: true, ready: true, social_ready: true, oauth: { ads: true, social: true },
  connections: [conn], operations: [source.operation], has_more: false }

describe('Recuperación de revisiones cerradas', () => {
  const draft = { id: 'src', title: 'Taller', revision: 2, reviewGeneration: 'g', dirty: true, scheduled: true, schedule: '2030-05-01T09:45',
    files: { [jpeg]: 'espacio.jpg' }, post: { ...photo, platform: 'instagram' as const, instagram_id: '301' } }
  const recent: Overview = { ...info, operations: [{ ...source.operation, state: 'review', revision: 2 }] }
  it('exige una autorización retirada o una cancelación verificada', () => {
    expect(closedReview(draft, recent)).toBe(false)
    expect(closedReview(draft, { ...recent, connections: [{ ...conn, expires_at: '2021-01-01' }] })).toBe(false)
    expect(closedReview(draft, { ...recent, connections: [{ ...conn, can_write: false }] })).toBe(false)
    expect(closedReview(draft, { ...recent, operations: [] })).toBe(false)
    expect(closedReview(draft, { ...recent, connections: [], operations: [] })).toBe(true)
    expect(closedReview(draft, { ...recent, connections: [{ ...conn, generation: 'g2' }] })).toBe(true)
    expect(closedReview(draft, { ...recent, operations: [{ ...source.operation, state: 'cancelled' }] })).toBe(true)
    expect(closedReview({ ...draft, reviewGeneration: undefined }, { ...recent, connections: [] })).toBe(false)
    for (const state of ['unknown', 'queued', 'completed', 'review', 'draft'] as const) {
      expect(closedReview(draft, { ...recent, connections: [], operations: [{ ...source.operation, state }] })).toBe(false)
    }
  })
  it('mantiene archivos, texto, título y descripción sin reutilizar destino, horario ni revisión', () => {
    const next = recoverReview(draft)
    expect(next.id).not.toBe(draft.id)
    expect(next).toEqual({ ...draft, id: next.id, revision: 0, reviewGeneration: undefined, scheduled: false, schedule: '',
      post: { ...draft.post, page_id: '', instagram_id: '' } })
    expect(draft.post.instagram_id).toBe('301')
    expect(closedReview(next, { ...recent, connections: [] })).toBe(false)
  })
})

describe('Origen de la copia en Actividad', () => {
  it('exige una conexión vigente y un destino autorizado en la red solicitada', () => {
    expect(copyGeneration(source, 'instagram', info, catalog)).toBe('g')
    for (const connection of [{ ...conn, generation: 'other' }, { ...conn, can_write: false }, { ...conn, expires_at: '2001-01-01' }]) {
      expect(copyGeneration(source, 'instagram', { ...info, connections: [connection] }, catalog)).toBeUndefined()
      expect(copyGeneration(source, 'instagram', info, { ...catalog, connection })).toBeUndefined()
    }
    const facebookOnly = { ...catalog, catalog: { pages: [{ ...page, instagram_id: '' }] } }
    expect(copyGeneration(source, 'instagram', info, facebookOnly)).toBeUndefined()
    expect(copyGeneration(source, 'facebook', info, facebookOnly)).toBe('g')
    expect(copyGeneration(source, 'facebook', info, { ...catalog, catalog: { pages: [{ ...page, tasks: ['ANALYZE'] }] } })).toBeUndefined()
    expect(copyGeneration(source, 'instagram', { ...info, can_publish: false }, catalog)).toBeUndefined()
  })

  it('solo admite ausencia de generación en borradores sin revisión', () => {
    const draft: OperationData = { ...source, generation: undefined, operation: { ...source.operation, state: 'draft' } }
    expect(copyGeneration(draft, 'instagram', { ...info, operations: [draft.operation] }, catalog)).toBe('g')
    expect(copyGeneration({ ...draft, generation: 'other' }, 'instagram', { ...info, operations: [draft.operation] }, catalog)).toBeUndefined()
    expect(copyGeneration({ ...source, generation: undefined }, 'instagram', info, catalog)).toBeUndefined()
    expect(copyGeneration({ ...source, generation: 'old' }, 'facebook', info, catalog)).toBeUndefined()
  })

  it('bloquea operaciones en curso, inciertas, publicitarias o sustituidas', () => {
    for (const patch of [{ state: 'waiting' }, { state: 'queued' }, { state: 'running' }, { state: 'unknown' },
      { awaiting_confirmation: true }, { provider: 'ads' }, { action: 'spend' }] as const) {
      const operation = { ...source.operation, ...patch }
      expect(copyGeneration({ ...source, operation }, 'instagram', { ...info, operations: [operation] }, catalog)).toBeUndefined()
    }
    expect(copyGeneration(source, 'instagram', { ...info, operations: [{ ...source.operation, revision: 4 }] }, catalog)).toBeUndefined()
  })
})

describe('Adaptación local de contenido', () => {
  it('crea una identidad nueva sin destino, fecha, permisos ni aprobación y conserva el texto alternativo', () => {
    const first = adaptPost(photo, 'instagram', 'g', true)
    const second = adaptPost(photo, 'instagram', 'g', true)
    expect(first.id).not.toEqual(second.id)
    expect(first).toMatchObject({ dirty: true, revision: 0, title: '', files: {}, scheduled: false, schedule: '' })
    expect(first.post).toEqual({ ...photo, platform: 'instagram', page_id: '', instagram_id: '' })
    expect(postError(first.post, [page], '')).toContain('destino')
    expect(postError({ ...first.post, page_id: '101', instagram_id: '301' }, [page], '')).toBe('')
    expect(Object.keys(first).sort()).toEqual(['adaptation', 'dirty', 'files', 'id', 'post', 'revision', 'schedule', 'scheduled', 'title'])
    first.post.media.pop()
    expect(photo.media).toEqual([jpeg])
  })

  it('reutiliza el mismo formato y el orden de un carrusel sin conservar valores ocultos', () => {
    const carousel: Post = { ...photo, platform: 'instagram', instagram_id: '301', format: 'carousel', media: [video, jpeg] }
    const same = adaptPost(carousel, 'instagram', 'g', true)
    expect(same.post).toEqual({ ...cleanPost(carousel), page_id: '', instagram_id: '' })
    const facebook = adaptPost(carousel, 'facebook', 'g', true)
    expect(facebook.post).toEqual({ ...emptyPost(), format: 'reel', text: caption, media: [video] })
    expect(facebook.adaptation?.alternatives).toEqual([{ position: 1, url: video }, { position: 2, url: jpeg }])
    expect(postError({ ...facebook.post, page_id: '101' }, [page], '')).toBe('')
  })

  it('convierte una historia a foto o reel sin recuperar un pie oculto', () => {
    for (const url of [video, jpeg]) {
      const copy = adaptPost({ ...photo, platform: 'instagram', format: 'story', media: [url] }, 'facebook', 'g', true)
      expect(copy.post).toEqual({ ...emptyPost(), format: url === video ? 'reel' : 'photo', media: [url] })
      expect(copy.adaptation?.notes.join()).toContain('historia')
    }
  })

  it('conserva enlaces públicos una sola vez y advierte que dejan de ser interactivos', () => {
    const link = 'https://example.org/aprende'
    const original: Post = { ...photo, format: 'link', link }
    expect(adaptPost(original, 'facebook', 'g', true).post.link).toBe(link)
    for (const text of [caption, caption + '\n\n' + link]) {
      const copy = adaptPost({ ...original, text }, 'instagram', 'g', true)
      expect(copy.post).toEqual({ ...emptyPost('instagram'), text: caption + '\n\n' + link })
      expect(copy.adaptation?.notes.join()).toContain('no se podrá pulsar')
    }
    expect(adaptPost({ ...original, link: link + '?api_key=demo' }, 'instagram', 'g', true).post.text).toBe(caption)
  })

  it('descarta archivos no válidos, autorizaciones temporales, PNG para Instagram y referencias privadas sin acceso', () => {
    for (const ref of ['asset:invalido.jpg', 'asset:00000000-0000-0000-0000-000000000000.jpg', 'https://example.org/api/meta/media/x.jpg?sig=demo',
      'https://example.org/api/meta/%6Dedia/x.jpg', 'https://example.org/image.jpg?password=demo', 'https://example.org/logo.gif',
      'http://example.org/img.jpg', video, jpeg.replace('.jpg', '.jpeg'), jpeg.replace('.jpg', '.png')]) {
      const copy = adaptPost({ ...photo, media: [ref] }, 'instagram', 'g', true)
      expect(copy.post.media).toEqual([])
      expect(copy.adaptation?.notes.length).toBeGreaterThan(0)
    }
    expect(adaptPost(photo, 'instagram', 'g', false).post.media).toEqual([])
    const png = jpeg.replace('.jpg', '.png')
    expect(adaptPost({ ...photo, media: [png] }, 'facebook', 'g', true).post.media).toEqual([png])
  })

  it('avisa sobre la extensión sin recortar texto, hashtags ni menciones', () => {
    const text = '📷'.repeat(2201)
    const copy = adaptPost({ ...photo, format: 'text', text }, 'instagram', 'g', true)
    expect(copy.post.text).toBe(text)
    expect(captionWarning(copy.post)).toContain('2200')
    expect(captionWarning({ ...copy.post, text: '📷'.repeat(2200) })).toBe('')
    for (const excess of ['#á '.repeat(31), '@ñ '.repeat(21)]) {
      expect(captionWarning({ ...copy.post, text: excess })).toContain('30 hashtags')
    }
    expect(captionWarning({ ...copy.post, text: '#á '.repeat(30) + '@ñ '.repeat(20) })).toBe('')
  })

  it('separa las ediciones locales de una revisión cancelada de publicidad', () => {
    const dirty = { id: 'original', revision: 12, dirty: true, title: 'Campaña', raw: '{"name":"Taller"}', incomplete: { targeting: '{' } }
    const copy = localCopy(dirty)
    expect(copy.id).not.toBe(dirty.id)
    expect(copy).toMatchObject({ ...dirty, id: copy.id, revision: 0, dirty: true })
    expect(dirty.revision).toBe(12)
  })
})
