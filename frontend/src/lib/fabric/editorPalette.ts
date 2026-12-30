import { DESIGN_PALETTES, type DesignPalette } from '@/lib/documents/designs'
import { isDocumentObject, isObjectLocked } from './editorModel'
import { Group, type FabricObject } from './runtime'

const roles = ['ink', 'accent', 'soft', 'paper'] as const
const solid = (value: unknown) => typeof value === 'string' ? value.toUpperCase() : ''

function visit(objects: FabricObject[], action: (layer: FabricObject) => void) {
  for (const layer of objects) {
    if (!isDocumentObject(layer) || !layer.visible || isObjectLocked(layer)) continue
    if (layer instanceof Group) visit(layer.getObjects(), action)
    else if (layer.type.toLowerCase() !== 'image') action(layer)
  }
}

/** Only offer a palette when paper and artwork still match a built-in design. */
export function detectDesignPalette(objects: FabricObject[], paper: string) {
  const palette = (Object.keys(DESIGN_PALETTES) as DesignPalette[]).find(key => DESIGN_PALETTES[key].paper === solid(paper))
  if (!palette) return
  const { ink, accent } = DESIGN_PALETTES[palette]
  let matched = false
  visit(objects, layer => {
    const color = solid(layer.fill)
    if (color === ink || color === accent) matched = true
  })
  return matched ? palette : undefined
}

/** The caller changes the paper and records one history entry for the operation. */
export function applyDesignPalette(objects: FabricObject[], source: DesignPalette, next: DesignPalette) {
  if (source === next) return false
  const map = new Map(roles.map(role => [DESIGN_PALETTES[source][role], DESIGN_PALETTES[next][role]]))
  let changed = false
  visit(objects, layer => {
    for (const key of ['fill', 'stroke'] as const) {
      const replacement = map.get(solid(layer[key]))
      if (!replacement) continue
      layer.set(key, replacement)
      changed = true
    }
  })
  return changed
}
