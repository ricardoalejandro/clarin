import { describe, expect, it } from 'vitest'
import { previewWarning, publicationSpecs } from './mediaAdvice'

const photo = { platform: 'instagram', format: 'photo' } as const
const story = { platform: 'instagram', format: 'story' } as const
const reel = { platform: 'facebook', format: 'reel' } as const

describe('Ayuda de publicación', () => {
  it('distingue formatos de imagen sin juzgar un enlace que todavía no se ha abierto', () => {
    expect(previewWarning(photo)).toBe('')
    expect(previewWarning(photo, { width: 1080, height: 1350 })).toBe('')
    expect(previewWarning(photo, { width: 1910, height: 1000 })).toBe('')
    expect(previewWarning(photo, { width: 1080, height: 1920 })).toMatch(/proporción/)
    expect(previewWarning(story, { width: 1080, height: 1920 })).toBe('')
    expect(previewWarning(story, { width: 1080, height: 1080 })).toMatch(/recortar/)
  })
  it('diferencia las duraciones y resolución que admite cada canal', () => {
    const size = { width: 540, height: 960 }
    expect(publicationSpecs(reel)).toMatch(/público/)
    expect(previewWarning(reel, { ...size, duration: 3 })).toBe('')
    expect(previewWarning(reel, { ...size, duration: 90 })).toBe('')
    expect(previewWarning(reel, { ...size, duration: 91 })).toMatch(/90 segundos/)
    expect(previewWarning(reel, { ...size, width: 480 })).toMatch(/540 × 960/)
    expect(previewWarning(story, { ...size, duration: 61 })).toMatch(/60 segundos/)
    expect(previewWarning({ ...reel, platform: 'instagram' }, { ...size, duration: 900 })).toBe('')
    expect(previewWarning({ ...reel, platform: 'instagram' }, { ...size, duration: 901 })).toMatch(/15 minutos/)
  })
})
