import { describe, expect, it } from 'vitest'
import {
  approvedPage, canCancel, canEdit, cleanPost, editPost, emptyPost, expired, incorporate, localDate, mediaId, parseArguments, postError,
  processing, publicURL, safeOAuthUrl, scheduleDelay, type Connection, type Operation, type Page, type Post,
} from './model'

const page: Page = { id: '42', name: 'Arte', instagram_id: '17', instagram_username: 'arte', tasks: ['CREATE_CONTENT'] }
const jpeg = 'https://cdn.example.org/arte.jpg'
const asset = 'asset:10000000-1000-4444-9999-000000000010.jpg'
const example: Post = {
  ...emptyPost('instagram'), page_id: '42', instagram_id: '17', text: '  Cartel  ', alt_text: ' Olas ', link: 'https://example.org',
  media: [jpeg, asset],
}
const error = (changes: Partial<Post>) => postError({ ...example, ...changes }, [page], '')

describe('Publicación orgánica', () => {
  it('la revisión y el envío sólo incluyen los campos visibles', () => {
    expect(cleanPost({ ...example, platform: 'facebook', format: 'text' })).toMatchObject({
      text: 'Cartel', alt_text: '', link: '', media: [], instagram_id: '',
    })
    expect(cleanPost({ ...example, format: 'story' })).toMatchObject({ text: '', media: [jpeg], alt_text: '', link: '' })
    expect(cleanPost(example)).toMatchObject({ text: 'Cartel', media: [jpeg], alt_text: 'Olas', link: '' })
    expect(cleanPost({ ...example, media: ['', asset] }).media).toEqual([])
    expect(error({ media: [' ', asset] })).toMatch(/archivo/)
    expect(cleanPost({ ...example, format: 'carousel' }).media).toEqual([jpeg, asset])
    expect(example.media).toEqual([jpeg, asset])
  })
  it('comprueba formato, permiso, destino y límites reales de caracteres', () => {
    expect(error({})).toBe('')
    expect(error({ instagram_id: '18' })).toMatch(/destino/)
    expect(error({ format: 'text' })).toMatch(/formato/)
    expect(error({ format: 'carousel', media: [jpeg] })).toMatch(/2 a 20/)
    expect(error({ format: 'carousel' })).toBe('')
    expect(error({ format: 'reel' })).toMatch(/MP4/)
    expect(error({ media: ['https://example.org/photo.png?format=.jpg'] })).toMatch(/JPEG/)
    expect(error({ format: 'reel', media: ['https://example.org/p.mp4?quality=hd'] })).toBe('')
    expect(error({ text: '🌿'.repeat(2200) })).toBe('')
    expect(error({ text: '🌿'.repeat(2201) })).toMatch(/Acorta/)
    expect(error({ alt_text: 'a'.repeat(1001) })).toMatch(/descripción/)
    expect(postError(example, [{ ...page, tasks: ['ANALYZE'] }], '')).toMatch(/permisos/)
    expect(approvedPage({ ...page, tasks: ['PROFILE_PLUS_FULL_CONTROL'] })).toBe(true)
  })
  it('detecta un archivo repetido al revisar el carrusel sin alterar el borrador ni bloquear una foto', () => {
    const media = [asset, jpeg, ' ' + asset + ' ']
    expect(error({ format: 'carousel', media })).toMatch(/repetido/)
    expect(error({ format: 'photo', media })).toBe('')
    expect(media).toEqual([asset, jpeg, ' ' + asset + ' '])
    expect(error({ format: 'carousel', media: [jpeg, jpeg] })).toMatch(/repetido/)
    expect(error({ format: 'carousel', media: [jpeg, jpeg + '?version=2'] })).toBe('')
  })
  it('propone la primera foto al iniciar un carrusel y respeta la eliminación de todos sus archivos', () => {
    const photo = cleanPost(example)
    const carousel = editPost(photo, { format: 'carousel' })
    expect(carousel.post.media).toEqual([jpeg])
    const single = editPost({ ...carousel.post, media: [] }, { format: 'photo' }, carousel.alternateMedia)
    expect(single.post.media).toEqual([jpeg])
    expect(editPost(single.post, { format: 'carousel' }, single.alternateMedia).post.media).toEqual([])
  })
  it('bloquea historias de creadores y conserva otros formatos y catálogos anteriores', () => {
    const story: Post = { ...example, format: 'story' }
    const creator = { ...page, instagram_stories: false }
    expect(postError(story, [creator], '')).toMatch(/cuenta comercial/)
    expect(postError(story, [creator], '2027-06-12T10:30', Date.UTC(2027, 0, 1))).toMatch(/cuenta comercial/)
    expect(postError(example, [creator], '')).toBe('')
    expect(postError(story, [{ ...page, instagram_stories: true }], '')).toBe('')
    expect(postError(story, [page], '')).toBe('')
  })
  it('mantiene horario local y bloquea una fecha anterior, inválida o ya muy próxima', () => {
    const scheduled = new Date(2027, 5, 12, 10, 30)
    const value = localDate(scheduled)
    expect(value).toEqual('2027-06-12T10:30')
    expect(new Date(value).getTime()).toBe(scheduled.getTime())
    expect(postError(example, [page], value, +scheduled - 31_000)).toBe('')
    for (const time of [value, 'nein', '2027-02-30T14:30']) expect(postError(example, [page], time, +scheduled - 10_000)).toMatch(/hora futura/)
  })
  it('distingue archivos privados de enlaces', () => {
    expect(mediaId(asset)).toBe('10000000-1000-4444-9999-000000000010')
    for (const value of [asset + '?key=1', 'asset:' + '-'.repeat(36) + '.jpeg', jpeg, 'asset:test']) expect(mediaId(value)).toBeUndefined()
    expect(publicURL(jpeg)).toBe(true)
    expect(publicURL('https://example.org:443/path?a=1&b=2')).toBe(true)
  })
  it.each(['file:///etc/file', 'http://example.org', 'https://user@cdn.example.org/', 'https://cdn.example.org:8443',
    'https://cdn.example.org/x#frag', 'https://localhost/', 'https://intranet.home', 'https://cdn.test.', 'https://127.0.0.1',
    'https://[::1]/', 'https://example.org/%0A', 'https://example.org/?access%5Ftoken=foo', 'https://a.example.org/?client_secret=foo',
    'javascript:alert(1)', 'https://example.org/%tt'])('rechaza %s', value => expect(publicURL(value)).toBe(false))
})

describe('Autorizaciones y edición', () => {
  it('sólo abre la ruta de OAuth oficial con un estado opaco', () => {
    const valid = 'https://www.facebook.com/v27.0/dialog/oauth?state=' + 'a'.repeat(43)
    expect(safeOAuthUrl(valid)).toBe(true)
    for (const url of [valid + 'x', valid.replace('www.', 'otro.'), valid.replace('www.', 'u@www.'), valid.replace('/dialog/', '/redir/')]) {
      expect(safeOAuthUrl(url)).toBe(false)
    }
    const then = Date.UTC(2026, 5, 1)
    const check = (expires_at?: string) => expired({ expires_at } as Connection, then)
    expect(check()).toBe(false)
    expect(check('invalid')).toBe(true)
    expect(check(new Date(then + 60_000).toISOString())).toBe(true)
    expect(check(new Date(then + 61_000).toISOString())).toBe(false)
  })
  it('no acepta números redondeados ni claves reservadas en parámetros', () => {
    expect(parseArguments('{"id":"10000000000000008","budget":500}')).toEqual({ id: '10000000000000008', budget: 500 })
    for (const value of ['[]', 'null', '{"data":[{"prototype":1}]}', '{"__proto__":null}', '{"id":10000000000000008}', '{"a":1e400}', '{']) {
      expect(parseArguments(value)).toBeUndefined()
    }
  })
  it('la agenda lejana no desborda los temporizadores del navegador', () => {
    const clock = Date.UTC(2027, 0, 10)
    expect(scheduleDelay(clock + 40 * 86400000, 5000, clock)).toBe(2_147_483_640)
    expect(scheduleDelay(clock + 13000, 5000, clock)).toBe(14000)
    expect(scheduleDelay(clock - 1000, 5000, clock)).toBe(5000)
  })
  it('una respuesta retrasada no devuelve una operación confirmada a borrador', () => {
    const op = { id: '9', revision: 2, state: 'queued', updated_at: '2026-11-10T18:40:00Z' } as Operation
    const old = { ...op, state: 'draft', revision: 1 } as Operation
    expect(incorporate([op], [old])).toEqual([op])
    expect(incorporate([old], [op])).toEqual([op])
    expect(canEdit(old)).toBe(true)
    expect(canEdit(op)).toBe(false)
    expect(canCancel(op)).toBe(true)
    expect(processing(op)).toBe(true)
    expect(canCancel({ ...op, state: 'waiting', awaiting_confirmation: true })).toBe(false)
    for (const state of ['running', 'unknown', 'completed', 'failed', 'cancelled'] as const) expect(canCancel({ ...op, state })).toBe(false)
  })
})
