import type { FabricObject, FabricText, Group, StaticCanvas } from 'fabric'

export interface FieldNotice {
  layer: string
  objectId?: string
  wrappedLines: number
  outsidePage: boolean
}

type Field = FabricText & {
  isDynamic?: boolean
  fieldName?: string
  elementName?: string
  objectId?: string
}

// A wide, left-aligned text box may extend far beyond the paper even when its
// contents fit. Test each laid-out line in page coordinates, including groups.
function outsidePage(field: FabricText, width: number, height: number): boolean {
  const [a, b, c, d, e, f] = field.calcTransformMatrix()
  const tolerance = 0.5 // quarter millimetre in document coordinates
  let top = -field.height / 2
  for (let i = 0; i < field.textLines.length; i++) {
    const advance = field.getHeightOfLine(i)
    const halfHeight = advance / field.lineHeight / 2
    const y = top + halfHeight
    top += advance
    if (!field.textLines[i].trim()) continue
    const justified = field.textAlign.startsWith('justify') && !field.isEndOfWrapping(i)
    const halfWidth = (justified ? field.width : field.getLineWidth(i)) / 2
    const offset = field.width / 2 - halfWidth
    const x = field.textAlign.endsWith('center') ? 0 : field.textAlign.endsWith('right') ? offset : -offset
    // Project the line's half extents through the same affine transform as its
    // centre. This handles rotation, skew, reflection and non-uniform scale.
    const cx = a * x + c * y + e, cy = b * x + d * y + f
    const rx = Math.abs(a) * halfWidth + Math.abs(c) * halfHeight
    const ry = Math.abs(b) * halfWidth + Math.abs(d) * halfHeight
    if (cx - rx < -tolerance || cx + rx > width + tolerance ||
        cy - ry < -tolerance || cy + ry > height + tolerance) return true
  }
  return false
}

/** Inspect only the detached preview. Never return substituted values or live Fabric objects. */
export function reviewFields(canvas: Pick<StaticCanvas, 'width' | 'height' | 'getObjects'>, inlineLayers?: ReadonlySet<string>): FieldNotice[] {
  const notices: FieldNotice[] = []
  function visit(object: FabricObject) {
    if (!object.visible || object.opacity <= 0 || object.clipPath) return
    if (object.type === 'group') {
      const group = object as Group
      group.getObjects().forEach(visit)
      return
    }
    const field = object as Field
    const binding = field.isDynamic === true && typeof field.fieldName === 'string' ? field.fieldName.trim() : ''
    if (!binding && !(field.objectId && inlineLayers?.has(field.objectId))) return
    if (typeof field.text !== 'string' || !field.text.trim() || !field.textLines?.length || field.path) return
    if (!field.hasFill() && !field.hasStroke() && field.isEmptyStyles()) return
    // Intentional line breaks are part of the design. Only warn on soft wraps
    // between two lines that both contain text.
    const wrapped = field.textLines.some((line, i, lines) =>
      line.trim() && lines[i + 1]?.trim() && !field.isEndOfWrapping(i))
    const outside = outsidePage(field, canvas.width, canvas.height)
    if (!wrapped && !outside) return
    const name = typeof field.elementName === 'string' ? field.elementName.trim() : ''
    notices.push({
      layer: name || binding.replace(/_/g, ' ') || 'Frase con campos',
      objectId: typeof field.objectId === 'string' && field.objectId.trim() ? field.objectId : undefined,
      wrappedLines: wrapped ? field.textLines.length : 0,
      outsidePage: outside,
    })
  }
  canvas.getObjects().forEach(visit)
  return notices
}
