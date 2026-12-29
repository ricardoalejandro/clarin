import { createCanvas, type Canvas as NativeCanvas } from '@napi-rs/canvas'
import { beforeEach, expect, it, vi } from 'vitest'
import { DynamicText } from './objects'
import { Group, Rect, StaticCanvas, type FabricObject } from './runtime'
import { renderDocumentSnapshot } from './export'
import { reviewFields } from './fieldReview'
import { CUSTOM_PROPS } from './constants'

// Use real Fabric wrapping, line metrics and group matrices in jsdom.
beforeEach(() => {
  const surfaces = new WeakMap<HTMLCanvasElement, NativeCanvas>()
  function surface(el: HTMLCanvasElement) {
    let native = surfaces.get(el)
    if (!native) {
      native = createCanvas(el.width, el.height)
      surfaces.set(el, native)
    }
    return native
  }
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(function (this: HTMLCanvasElement, kind: string) {
    return kind === '2d' ? surface(this).getContext('2d') as unknown as CanvasRenderingContext2D : null
  } as typeof HTMLCanvasElement.prototype.getContext)
  vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation(function (this: HTMLCanvasElement, callback: BlobCallback) {
    callback(new Blob([new Uint8Array(surface(this).toBuffer('image/png'))], { type: 'image/png' }))
  })
})

function field(text: string, options: Record<string, unknown> = {}) {
  return new DynamicText(text, {
    isDynamic: true, elementName: 'Nombre', fieldName: 'nombre', objectId: 'name-layer',
    left: 5, top: 5, fontSize: 12, strokeWidth: 0, width: 100, objectCaching: false, ...options,
  })
}

const serialize = (object: FabricObject) => object.toObject(CUSTOM_PROPS)

it('distinguishes a soft wrap from explicit line breaks and ignores invisible or non-dynamic layers', () => {
  const wrapped = field('Alex Valentina Rivera de la Cruz', { width: 65 })
  const objects = [
    field('Alex\nRivera'), field(' ', { left: -30 }), field('Alex', { isDynamic: false, top: 350 }),
    field('Alex', { visible: false, top: 350 }), field('Alex', { opacity: 0, top: 350 }),
    field('Alex', { fill: 'transparent', top: 350 }),
    new Group([field('Alex')], { visible: false, left: -50 }),
    field('Alex', { left: -20, clipPath: new Rect({ width: 100, height: 100 }) }), wrapped,
  ]
  const before = objects.map(serialize)
  const notices = reviewFields({ width: 300, height: 300, getObjects: () => objects })
  expect(wrapped.textLines.length).toBeGreaterThan(1)
  expect(notices).toEqual([{ objectId: 'name-layer', layer: 'Nombre', wrappedLines: wrapped.textLines.length, outsidePage: false }])
  expect(objects.map(serialize)).toEqual(before)
})

it('ignores blank parts of aligned boxes but identifies text breaking each paper edge', () => {
  const objects = [
    field('A', { width: 240 }), field('A', { width: 240, left: -70, textAlign: 'center' }),
    field('A', { width: 240, left: -145, textAlign: 'right' }), field('A', { left: -0.1 }),
    field('Alex', { left: -6, objectId: 'left' }), field('Alex', { top: -8, objectId: 'top' }),
    field('Alex', { left: 90, objectId: 'right' }), field('Alex', { top: 96, objectId: 'bottom' }),
  ]
  const notices = reviewFields({ width: 100, height: 100, getObjects: () => objects })
  expect(notices.map(notice => notice.objectId)).toEqual(['left', 'top', 'right', 'bottom'])
  expect(notices.every(notice => notice.outsidePage && !notice.wrappedLines)).toBe(true)
})

it('uses the rendered position of nested rotated groups and preserves a field without an ID', () => {
  const text = field('Alex', { elementName: '', fieldName: 'nombre_completo', objectId: '' })
  const group = new Group([new Group([text])], { left: 60, top: 10, angle: 90, scaleX: 1.6, scaleY: 1.2 })
  const page = { width: 130, height: 130, getObjects: () => [group] }
  expect(reviewFields(page)).toEqual([])
  group.set('top', 125)
  expect(reviewFields(page)).toEqual([{ layer: 'nombre completo', wrappedLines: 0, outsidePage: true }])
})

it('checks a phrase with substituted markers without flagging other static paragraphs', async () => {
  const options = { width: 60, elementName: '', fieldName: '', isDynamic: false }
  const phrase = field('Para Alex Valentina Rivera de la Cruz', { ...options, objectId: 'phrase' })
  const staticText = field('Texto estático intencional en varias líneas', { ...options, objectId: 'fixed' })
  const page = { width: 250, height: 450, getObjects: () => [phrase, staticText] }
  expect(reviewFields(page)).toEqual([])
  expect(reviewFields(page, new Set(['phrase']))).toEqual([{
    objectId: 'phrase', layer: 'Frase con campos', outsidePage: false, wrappedLines: phrase.textLines.length,
  }])
})

it('inspects the existing detached render once and leaves the PNG unchanged even if a review fails', async () => {
  const object = field('Alex Valentina Rivera de la Cruz', { width: 65, top: 90 })
  const snapshot = {
    width: 120, height: 100,
    canvasJson: { version: 3, fabricJson: { objects: [{ ...serialize(object), objectCaching: false }] } },
  }
  const original = JSON.stringify(snapshot)
  const renders = vi.spyOn(StaticCanvas.prototype, 'renderAll')
  const plain = await renderDocumentSnapshot(snapshot, { format: 'png' })
  expect(plain.size).toBeGreaterThan(0)
  const baseline = renders.mock.calls.length
  expect(baseline).toBeGreaterThan(0)
  renders.mockClear()
  const review = vi.fn()
  const inspected = await renderDocumentSnapshot(snapshot, { format: 'png', onFieldReview: review })
  expect(review).toHaveBeenCalledExactlyOnceWith([{
    layer: 'Nombre', objectId: 'name-layer', wrappedLines: object.textLines.length, outsidePage: true,
  }])
  expect(renders).toHaveBeenCalledTimes(baseline)
  const fallback = await renderDocumentSnapshot(snapshot, { format: 'png', onFieldReview: () => { throw new Error('advisory') } })
  function bytes(blob: Blob) {
    return new Promise<ArrayBuffer>((resolve, reject) => {
      const reader = new FileReader()
      reader.onload = () => resolve(reader.result as ArrayBuffer)
      reader.onerror = () => reject(reader.error)
      reader.readAsArrayBuffer(blob)
    })
  }
  expect(await bytes(inspected)).toEqual(await bytes(plain))
  expect(await bytes(fallback)).toEqual(await bytes(plain))
  expect(JSON.stringify(snapshot)).toBe(original)
})
