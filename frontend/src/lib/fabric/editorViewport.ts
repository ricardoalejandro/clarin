import { MM_TO_PX, ZOOM_MIN, ZOOM_MAX } from './constants'

interface Bounds { left: number; top: number; width: number; height: number }

/** A page can be smaller than a business card or as large as a poster. */
export function fitEditorBounds(width: number, height: number, bounds: Bounds, padding?: number) {
  const inset = padding ?? Math.min(36, Math.round(Math.min(width, height) * .055))
  const zoom = Math.max(ZOOM_MIN, Math.min(
    Math.max(1, width - 2 * inset) / Math.max(1, bounds.width),
    Math.max(1, height - 2 * inset) / Math.max(1, bounds.height),
    ZOOM_MAX,
  ))
  return {
    zoom,
    x: (width - bounds.width * zoom) / 2 - bounds.left * zoom,
    y: (height - bounds.height * zoom) / 2 - bounds.top * zoom,
  }
}

/** Keep numbers apart at low zoom, and avoid mounting empty ticks for large pages. */
export function rulerSteps(lengthMm: number, zoom: number, origin = 0, available = Infinity) {
  const interval = [1, 2, 5, 10, 20, 50, 100, 200, 500].find(step => step * MM_TO_PX * zoom >= 34) || 500
  const half = interval / 2
  const pixels = half * MM_TO_PX * zoom
  const first = Math.max(0, Math.floor(-origin / pixels))
  const last = Math.min(Math.floor(lengthMm / half), Math.ceil((available - origin) / pixels))
  return Array.from({ length: Math.max(0, last - first + 1) }, (_, offset) => ({
    mm: (first + offset) * half, major: (first + offset) % 2 === 0,
  }))
}

export const EDITOR_PANEL_WIDTH = 304
export const supportsDockedPanel = (surfaceWidth: number) => surfaceWidth >= EDITOR_PANEL_WIDTH + 560
