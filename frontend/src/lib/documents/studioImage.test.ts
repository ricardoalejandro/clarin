import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderDocumentSnapshot } from '@/lib/fabric/export'
import { buildDocumentDesign, chooseDesign } from './designs'
import { canSaveStudioImage, fitsStudioImage, prepareStudioImage, studioImageGeometry } from './studioImage'

vi.mock('@/lib/fabric/export', async original => ({
  ...await original<typeof import('@/lib/fabric/export')>(), renderDocumentSnapshot: vi.fn(),
}))

const owner = { user: 'me', account: 'design', scope: 'tab', sessionScope: 'session' }
const user = { id: owner.user, account_id: owner.account, permissions: ['meta', 'meta.publish'] }
const session = { account_id: owner.account, scope: owner.sessionScope }
const template = {
  id: 'proof', account_id: owner.account, revision: 1, name: 'Nombre reservado', description: '', thumbnail_url: '', created_at: '', updated_at: '',
  ...buildDocumentDesign(chooseDesign('certificate')),
}
const render = vi.mocked(renderDocumentSnapshot)
const jpeg = new Blob(['image'], { type: 'image/jpeg' })
const heavy = new Blob([new Uint8Array(8 * 1024 * 1024 + 1)], { type: 'image/jpeg' })

beforeEach(() => { render.mockReset().mockResolvedValue(jpeg) })

describe('Copia privada en Estudio Meta', () => {
  it('exige cuenta, usuario, sesión y ambos permisos o una administración vigente', () => {
    expect(canSaveStudioImage(owner, { session, user })).toBe(true)
    expect(canSaveStudioImage(owner, { session, user: { ...user, permissions: [], is_admin: true } })).toBe(true)
    expect(canSaveStudioImage(owner, { session, user: { ...user, permissions: [], is_super_admin: true } })).toBe(true)
    expect(canSaveStudioImage(owner, { session, user: { ...user, permissions: ['*'] } })).toBe(true)
    for (const permissions of [[], ['meta'], ['meta.publish']]) {
      expect(canSaveStudioImage(owner, { session, user: { ...user, permissions } })).toBe(false)
    }
    expect(canSaveStudioImage(owner, { user })).toBe(false)
    expect(canSaveStudioImage(owner, { user, session: { ...session, scope: 'another' } })).toBe(false)
    expect(canSaveStudioImage(owner, { user, session: { ...session, account_id: 'foreign' } })).toBe(false)
    expect(canSaveStudioImage(owner, { session, user: { ...user, id: 'another' } })).toBe(false)
    expect(canSaveStudioImage(owner, { session, user: { ...user, account_id: 'foreign', is_admin: true } })).toBe(false)
  })

  it('limita los dos lados, el área y la resolución de impresión sin alterar la proporción', () => {
    for (const [width, height] of [[594, 420], [4000, 8000], [8192, 128], [128, 8192], [4000, 4000]]) {
      const result = studioImageGeometry(width, height)
      expect(fitsStudioImage(result.width, result.height)).toBe(true)
      expect(result.effectiveDpi).toBeLessThanOrEqual(300)
      expect(Math.abs(result.height - height * result.multiplier)).toBeLessThan(1)
      expect(Math.abs(result.width - width * result.multiplier)).toBeLessThan(1)
    }
    expect(fitsStudioImage(4000, 4000)).toBe(true)
    for (const [width, height] of [[4000, 4001], [10, 8193], [8193, 10], [0, 10], [1.1, 1], [10, NaN]]) {
      expect(fitsStudioImage(width, height)).toBe(false)
    }
  })

  it('renderiza los marcadores originales sin sustitutivos, nombres de plantilla ni mutaciones', async () => {
    const before = JSON.stringify(template)
    const result = await prepareStudioImage(template, new AbortController().signal)
    expect(render).toHaveBeenCalledOnce()
    const [snapshot, options] = render.mock.calls[0]
    expect(snapshot.canvasJson).toEqual(template.canvas_json)
    expect(JSON.stringify(snapshot)).toContain('nombre_completo')
    expect(JSON.stringify(snapshot)).not.toMatch(/Alex|example\.test|Nombre reservado/)
    expect(options).toMatchObject({ format: 'jpeg', quality: 0.95 })
    expect(result.blob).toBe(jpeg)
    expect(result.name).toMatch(/^diseno-\d{14}\.jpg$/)
    expect(JSON.stringify(template)).toBe(before)
  })

  it('permite una página estática y conserva su texto y su orientación', async () => {
    const canvas = { fabricJson: { objects: [{ type: 'Textbox', text: 'Muestra de verano' }] } }
    const result = await prepareStudioImage({
      ...template, page_width: 148, page_height: 210, page_orientation: 'portrait', fields_used: [], canvas_json: canvas,
    }, new AbortController().signal)
    expect(result.height).toBeGreaterThan(result.width)
    expect(render.mock.calls[0][0].canvasJson).toEqual(canvas)
  })

  it.each([['square', 1080], ['portrait', 1350], ['story', 1920]] as const)(
    'encaja páginas completas en %s y conserva las dimensiones al reducir la calidad', async (format, height) => {
      for (const [width, sourceHeight] of [[594, 420], [420, 594], [20, 20], [4000, 20], [20, 4000]]) {
        const page = studioImageGeometry(width, sourceHeight, format)
        expect(page.width).toBeLessThanOrEqual(1080)
        expect(page.height).toBeLessThanOrEqual(height)
        expect(page.multiplier).toBe(Math.min(1080 / width, height / sourceHeight))
      }
      const before = JSON.stringify(template)
      render.mockResolvedValueOnce(heavy)
      const result = await prepareStudioImage(template, new AbortController().signal, format)
      expect([result.width, result.height]).toEqual([1080, height])
      expect(render).toHaveBeenCalledTimes(2)
      for (const [snapshot, options] of render.mock.calls) {
        expect(snapshot.canvasJson).toEqual(template.canvas_json)
        expect(JSON.stringify(snapshot)).toContain('nombre_completo')
        expect(JSON.stringify(snapshot)).not.toMatch(/Alex|example\.test|Nombre reservado/)
        expect(options).toMatchObject({ format: 'jpeg', jpegFrame: { width: 1080, height } })
        expect(options.multiplier).toBe(Math.min(1080 / snapshot.width, height / snapshot.height))
      }
      expect(render.mock.calls[1][1].quality).toBeLessThan(render.mock.calls[0][1].quality!)
      expect(JSON.stringify(template)).toBe(before)
    },
  )

  it('ajusta el peso localmente con un máximo de tres intentos', async () => {
    render.mockResolvedValueOnce(heavy)
    const result = await prepareStudioImage(template, new AbortController().signal)
    expect(result.blob).toBe(jpeg)
    expect(render).toHaveBeenCalledTimes(2)
    expect(render.mock.calls[1][1].multiplier!).toBeLessThan(render.mock.calls[0][1].multiplier!)
    render.mockReset().mockResolvedValue(heavy)
    await expect(prepareStudioImage(template, new AbortController().signal)).rejects.toThrow('8 MiB')
    expect(render).toHaveBeenCalledTimes(3)
  })

  it('descarta un JPEG vacío, un formato incorrecto y un resultado tardío', async () => {
    for (const blob of [new Blob([], { type: 'image/jpeg' }), new Blob(['image'], { type: 'image/png' })]) {
      render.mockResolvedValueOnce(blob)
      await expect(prepareStudioImage(template, new AbortController().signal)).rejects.toThrow('generar el JPEG')
    }
    const controller = new AbortController()
    render.mockImplementationOnce(async () => { controller.abort(); return jpeg })
    await expect(prepareStudioImage(template, controller.signal)).rejects.toMatchObject({ name: 'AbortError' })
  })
})
