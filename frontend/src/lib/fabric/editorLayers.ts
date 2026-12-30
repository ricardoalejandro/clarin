import { ActiveSelection, Group, type Canvas, type FabricObject } from './runtime'
import { applyObjectLock, editorSelection, isDocumentObject, isObjectLocked } from './editorModel'

export type LayerDirection = 'up' | 'down' | 'front' | 'back'

/** Fabric stores layers from bottom to top. Never invert the selected stack. */
export function orderLayers<T>(layers: T[], chosen: T[], operation: LayerDirection | { target: T }): T[] {
  const selected = new Set(chosen)
  const moving = layers.filter(layer => selected.has(layer))
  if (!moving.length || moving.length !== selected.size) return layers
  if (operation === 'front' || operation === 'back' || typeof operation === 'object') {
    const rest = layers.filter(layer => !selected.has(layer))
    let index = operation === 'back' ? 0 : rest.length
    if (typeof operation === 'object') {
      const targetIndex = rest.indexOf(operation.target)
      if (targetIndex < 0) return layers
      index = targetIndex + Number(layers.indexOf(moving[0]) < layers.indexOf(operation.target))
    }
    rest.splice(index, 0, ...moving)
    return rest
  }
  const next = [...layers], step = operation === 'up' ? 1 : -1
  for (let i = step > 0 ? next.length - 2 : 1; i >= 0 && i < next.length; i -= step) {
    const j = i + step
    if (selected.has(next[i]) && !selected.has(next[j])) [next[i], next[j]] = [next[j], next[i]]
  }
  return next
}

export function selectLayerRange<T>(siblings: T[], previous: T[], target: T, anchor: T | undefined, mode: 'single' | 'toggle' | 'range') {
  const start = anchor === undefined ? -1 : siblings.indexOf(anchor), end = siblings.indexOf(target)
  if (end < 0) return previous
  if (mode === 'range' && start >= 0) return siblings.slice(Math.min(start, end), Math.max(start, end) + 1)
  if (mode === 'toggle') {
    const selected = new Set(previous)
    if (selected.has(target)) selected.delete(target)
    else selected.add(target)
    return siblings.filter(layer => selected.has(layer))
  }
  return [target]
}

/** Resolve before opening groups. Fabric keeps a group's lock on the group
 * itself, so selecting a child directly would expose its transform handles. */
export function resolveEditorLayerTarget(layer: FabricObject): FabricObject | null {
  if (!layer.visible) return null
  let target = layer
  for (let parent = layer.parent; parent; parent = parent.parent) {
    if (!parent.visible) return null
    if (isObjectLocked(parent)) target = parent
  }
  return target
}

export function selectEditorLayers(canvas: Canvas, layers: FabricObject[]) {
  canvas.discardActiveObject()
  if (layers.length) canvas.setActiveObject(layers.length === 1 ? layers[0] : new ActiveSelection(layers, { canvas }))
  canvas.requestRenderAll()
}

/** Refuse stale/locked objects and unrelated groups before touching Fabric. */
export function moveEditorLayers(canvas: Canvas, chosen: FabricObject[], operation: LayerDirection | { target: FabricObject }) {
  if (!chosen.length || chosen.some(layer => !isDocumentObject(layer) || isObjectLocked(layer))) return false
  const parent = chosen[0].parent
  if (chosen.some(layer => layer.parent !== parent)) return false
  const collection = parent || canvas
  const before = collection.getObjects(), layers = before.filter(isDocumentObject)
  const after = orderLayers(layers, chosen, operation)
  if (layers.every((layer, i) => layer === after[i])) return false
  const selected = editorSelection(canvas)
  const multi = canvas.getActiveObject() instanceof ActiveSelection
  if (multi) canvas.discardActiveObject()
  const current = [...before]
  let offset = 0
  before.forEach((layer, index) => {
    if (!isDocumentObject(layer)) return
    const destination = after[offset++]
    if (current[index] !== destination) {
      collection.moveObjectTo(destination, index)
      current.splice(current.indexOf(destination), 1)
      current.splice(index, 0, destination)
    }
  })
  if (multi) selectEditorLayers(canvas, selected)
  if (parent) parent.dirty = true
  canvas.requestRenderAll()
  return true
}

export function setEditorLayerLocks(canvas: Canvas, layers: FabricObject[], locked: boolean) {
  if (layers.some(layer => layer.parent && isObjectLocked(layer.parent))) return
  layers.forEach(layer => applyObjectLock(layer, locked))
  const active = canvas.getActiveObject()
  if (active instanceof ActiveSelection) applyObjectLock(active, active.getObjects().some(isObjectLocked))
  canvas.requestRenderAll()
}

const typeNames: Record<string, string> = {
  rect: 'Rectángulo', triangle: 'Triángulo', ellipse: 'Elipse', circle: 'Círculo', line: 'Línea',
  polygon: 'Polígono', path: 'Trazo', group: 'Grupo', image: 'Imagen',
}

export function layerLabel(layer: FabricObject) {
  const value = layer as FabricObject & { elementName?: unknown; text?: unknown }
  if (typeof value.elementName === 'string' && value.elementName && value.elementName !== 'Texto') return value.elementName
  if (typeof value.text === 'string' && value.text.trim()) return value.text.trim().slice(0, 120)
  return typeNames[layer.type.toLowerCase()] || 'Texto'
}

export function layerMatches(layer: FabricObject, query: string): boolean {
  const normalized = query.trim().toLocaleLowerCase('es')
  return !normalized || layerLabel(layer).toLocaleLowerCase('es').includes(normalized)
    || (layer instanceof Group && layer.getObjects().some(child => layerMatches(child, normalized)))
}
