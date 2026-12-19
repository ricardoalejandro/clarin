import { afterEach, describe, expect, it, vi } from 'vitest'
import { compressImageStandard } from '@/utils/imageCompression'

describe('standard photo preparation', () => {
  afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals() })
  function canvas() {
    const NativeURL = URL
    vi.stubGlobal('URL', class extends NativeURL {
      static createObjectURL = vi.fn(() => 'blob:original')
      static revokeObjectURL = vi.fn()
    })
    const image = document.createElement('img')
    image.width = 3200
    image.height = 2400
    vi.stubGlobal('Image', class { constructor() { return image } })
    const drawImage = vi.fn()
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(() => ({ drawImage }) as unknown as CanvasRenderingContext2D)
    const toBlob = vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((callback, type) => callback(new Blob(['result'], { type })))
    return { image, drawImage, toBlob }
  }
  const photo = new File([new Uint8Array(300 * 1024)], 'foto.png', { type: 'image/png' })
  it('prepares a standard 1600px JPEG and thumbnail from one decode, releasing the source and canvases', async () => {
    const { image, drawImage, toBlob } = canvas()
    const thumb = vi.fn()
    const result = compressImageStandard(photo, undefined, thumb)
    image.dispatchEvent(new Event('load'))
    expect(await result).toMatchObject({ name: 'foto.jpg', type: 'image/jpeg', size: 6 })
    expect(drawImage).toHaveBeenCalledWith(image, 0, 0, 1600, 1200)
    expect(toBlob).toHaveBeenLastCalledWith(expect.any(Function), 'image/jpeg', 0.7)
    expect(thumb).toHaveBeenCalledOnce()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:original')
    expect(image.hasAttribute('src')).toBe(false)
  })
  it('cancels in-flight decoding when the draft disappears, even if load arrives late', async () => {
    const { image, drawImage } = canvas()
    const abort = new AbortController()
    const result = compressImageStandard(photo, abort.signal)
    abort.abort()
    image.dispatchEvent(new Event('load'))
    expect(await result).toBe(photo)
    expect(drawImage).not.toHaveBeenCalled()
    expect(URL.revokeObjectURL).toHaveBeenCalledOnce()
  })
  it('leaves tiny pictures and GIFs intact', async () => {
    canvas()
    const small = new File(['tiny'], 'small.webp', { type: 'image/webp' })
    const gif = new File([photo], 'motion.gif', { type: 'image/gif' })
    expect(await compressImageStandard(small)).toBe(small)
    expect(await compressImageStandard(gif)).toBe(gif)
    expect(URL.createObjectURL).not.toHaveBeenCalled()
  })
})
