'use client'
import { useRef, useState, type ReactNode, type MouseEvent } from 'react'
import { createPortal } from 'react-dom'
import {
  DndContext, DragOverlay, MouseSensor, TouchSensor, pointerWithin,
  useDraggable, useDroppable, useSensor, useSensors, type DragEndEvent,
} from '@dnd-kit/core'
import {
  ChevronRight, Eye, EyeOff, Lock, Unlock, GripVertical, ArrowUp, ArrowDown, Type,
  Image as ImageIcon, Layers, Square, Braces, Pencil, ListChecks, Search, X,
} from 'lucide-react'
import { OPERATIONAL_OVERLAY_LAYERS } from '@/components/operational-overlay/operationalOverlayLayers'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { Group, type Canvas, type FabricObject } from '@/lib/fabric/runtime'
import { editorSelection, isObjectLocked, normalizeEditorColor } from '@/lib/fabric/editorModel'
import {
  layerLabel, layerMatches, moveEditorLayers, selectEditorLayers, selectLayerRange, setEditorLayerLocks,
} from '@/lib/fabric/editorLayers'

type Layer = FabricObject & { objectId?: string; elementName?: string; text?: unknown; isDynamic?: boolean }
interface Props {
  objects: FabricObject[]
  selected: FabricObject[]
  canvas: Canvas | null
  onChange: () => void
  onEditGroup: (group: FabricObject | null) => void
}
interface RowProps {
  layer: Layer
  checked: boolean
  multiple: boolean
  depth: number
  open: boolean
  filter: boolean
  dragging: FabricObject[]
  expand: () => void
  select: (event: MouseEvent) => void
  rename: (name: string) => void
  toggleLock: () => void
  toggleVisible: () => void
  move: (direction: 'up' | 'down') => void
}

const accessibility = {
  screenReaderInstructions: { draggable: 'Para reordenar esta capa, usa las flechas arriba y abajo. Pulsa Escape para cancelar un arrastre.' },
  announcements: {
    onDragStart: () => 'Movimiento iniciado.',
    onDragOver: () => undefined,
    onDragEnd: () => undefined,
    onDragCancel: () => 'Movimiento cancelado.',
  },
}

const iconClass = 'flex h-9 w-8 shrink-0 items-center justify-center rounded-lg text-slate-500 hover:bg-slate-100 hover:text-slate-800 disabled:opacity-40 [@media(pointer:coarse)]:w-11'

function LayerRow({ layer, checked, multiple, depth, open, filter, dragging, expand, select, rename, toggleLock, toggleVisible, move }: RowProps) {
  const [editing, setEditing] = useState(false)
  const cancelled = useRef(false)
  const id = layer.objectId!, name = layerLabel(layer)
  const nested = layer instanceof Group
  const inheritedLock = !!layer.parent && isObjectLocked(layer.parent)
  const locked = isObjectLocked(layer), canMove = !filter && !locked
  const Icon = nested ? Layers : layer.isDynamic ? Braces : layer.text !== undefined ? Type : layer.type.toLowerCase().includes('image') ? ImageIcon : Square
  const color = layer.text === undefined && !nested ? normalizeEditorColor(layer.fill) : null
  const { attributes, listeners, setNodeRef, setActivatorNodeRef } = useDraggable({
    id, data: { layer }, disabled: !canMove,
  })
  const { setNodeRef: setTargetRef, isOver } = useDroppable({
    id, data: { layer }, disabled: filter || dragging.includes(layer) || (!!dragging.length && layer.parent !== dragging[0].parent),
  })
  const startRename = () => { if (!locked) { cancelled.current = false; setEditing(true) } }
  const orderButton = 'inline-flex min-h-9 items-center gap-1 rounded-lg px-2 text-[11px] font-medium text-slate-600 hover:bg-slate-100 disabled:opacity-40'
  return <>
    <div ref={setTargetRef}>
      <div ref={setNodeRef} data-layer-row className={`flex min-h-11 items-center rounded-xl text-xs
        ${checked ? 'bg-emerald-50 font-medium text-emerald-900' : 'text-slate-700 hover:bg-slate-50'}
        ${dragging.includes(layer) ? 'opacity-90' : ''} ${isOver ? 'bg-emerald-50 ring-2 ring-inset ring-emerald-500' : ''}`}
        style={{ paddingLeft: Math.min(depth, 3) * 8 }}>
        <button {...attributes} {...listeners} ref={setActivatorNodeRef} type="button" disabled={!canMove}
          aria-label={'Mover capa ' + name} title={filter ? 'Limpia la búsqueda para ordenar' : 'Arrastra o usa las flechas arriba y abajo'}
          onClick={select} onKeyDown={event => {
            if (event.altKey || event.ctrlKey || event.metaKey || dragging.length || (event.key !== 'ArrowUp' && event.key !== 'ArrowDown')) return
            event.preventDefault()
            event.stopPropagation()
            move(event.key === 'ArrowUp' ? 'up' : 'down')
          }} className={iconClass + ' cursor-grab active:cursor-grabbing disabled:cursor-default'}>
          <GripVertical className="h-4 w-4" />
        </button>
        {nested && <button type="button" aria-label={open ? 'Contraer grupo' : 'Expandir grupo'} aria-expanded={open}
          disabled={filter} onClick={expand} className={iconClass}>
          <ChevronRight className={open ? 'h-4 w-4 rotate-90' : 'h-4 w-4'} />
        </button>}
        {editing ? <input autoFocus aria-label="Nombre de capa" maxLength={120} defaultValue={name}
          onBlur={event => {
            if (!cancelled.current) rename(event.target.value.trim() || name)
            setEditing(false)
          }} onKeyDown={event => {
            if (event.key === 'Escape') cancelled.current = true
            if (event.key === 'Enter' || event.key === 'Escape') event.currentTarget.blur()
          }} className="mr-1 h-9 min-w-0 flex-1 rounded-lg border border-emerald-400 px-1" />
        : <button type="button" onClick={select} onDoubleClick={startRename} aria-pressed={checked} title={name}
          className={`flex min-h-11 min-w-0 flex-1 items-center gap-1.5 text-left ${layer.visible ? '' : 'text-slate-600 line-through'}`}>
          <Icon className={`h-3.5 w-3.5 shrink-0 ${layer.isDynamic ? 'text-emerald-700' : ''}`}
            style={color ? { fill: color, stroke: '#64748B' } : undefined} />
          <span className="truncate">{name}</span>
        </button>}
        <button type="button" aria-label={(layer.visible ? 'Ocultar ' : 'Mostrar ') + name} onClick={toggleVisible}
          disabled={inheritedLock} className={iconClass}>{layer.visible ? <Eye className="h-4 w-4" /> : <EyeOff className="h-4 w-4" />}</button>
        <button type="button" aria-label={(locked ? 'Desbloquear ' : 'Bloquear ') + name} onClick={toggleLock}
          disabled={inheritedLock} title={inheritedLock ? 'El grupo está bloqueado' : undefined} className={iconClass}>
          {locked ? <Lock className="h-4 w-4 text-amber-700" /> : <Unlock className="h-4 w-4" />}
        </button>
      </div>
    </div>
    {checked && !multiple && <div className="flex flex-wrap justify-end gap-1 pb-1">
      <button type="button" disabled={locked} onClick={startRename} aria-label="Renombrar capa" className={orderButton}><Pencil className="h-3 w-3" />Renombrar</button>
      <button type="button" disabled={!canMove} aria-label="Subir capa" onClick={() => move('up')} className={orderButton}><ArrowUp className="h-3 w-3" />Subir</button>
      <button type="button" disabled={!canMove} aria-label="Bajar capa" onClick={() => move('down')} className={orderButton}><ArrowDown className="h-3 w-3" />Bajar</button>
    </div>}
  </>
}

export default function EditorLayers({ objects, selected, canvas, onChange, onEditGroup }: Props) {
  const [expanded, setExpanded] = useState(new Set<string>())
  const [dragging, setDragging] = useState<FabricObject[]>([])
  const [multiple, setMultiple] = useState(false)
  const [announcement, setAnnouncement] = useState('')
  const [query, setQuery] = useState('')
  const [settled, setSettled] = useDebouncedValue(query)
  const anchor = useRef<FabricObject | undefined>(undefined)
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 520, tolerance: 6 } }),
  )
  const layers = [...objects].reverse().filter(layer => layerMatches(layer, settled))
  const selectionFor = (layer: FabricObject) => selected.includes(layer) ? selected : [layer]
  const select = (layer: FabricObject, event: MouseEvent) => {
    if (!canvas) return
    let target = layer
    for (let ancestor = layer.parent; ancestor; ancestor = ancestor.parent) {
      if (isObjectLocked(ancestor) || !ancestor.visible) target = ancestor
    }
    if (!target.visible) {
      setAnnouncement('Muestra la capa para poder seleccionarla.')
      return
    }
    const fromRoot = !target.parent
    const mode = !fromRoot ? 'single' : event.shiftKey ? 'range' : multiple || event.metaKey || event.ctrlKey ? 'toggle' : 'single'
    const available = fromRoot ? [...layers].reverse().filter(item => item.visible && item.selectable) : [target]
    const next = selectLayerRange(available, selected, target, anchor.current, mode)
    if (mode !== 'range' || !anchor.current) anchor.current = target
    let parent = target.parent
    while (parent) {
      parent.set({ interactive: true, subTargetCheck: true })
      parent = parent.parent
    }
    onEditGroup(target.parent || null)
    selectEditorLayers(canvas, next)
    setAnnouncement(next.length + (next.length === 1 ? ' capa seleccionada' : ' capas seleccionadas'))
  }
  const move = (moving: FabricObject[], operation: 'up' | 'down' | { target: FabricObject }) => {
    if (!canvas || settled) return
    if (!moveEditorLayers(canvas, moving, operation)) {
      setAnnouncement('Se conserva el orden de las capas.')
      return
    }
    onChange()
    setAnnouncement(moving.length === 1 ? 'Capa reordenada.' : moving.length + ' capas reordenadas.')
  }
  const end = (event: DragEndEvent) => {
    const target = event.over?.data.current?.layer as FabricObject | undefined
    if (target) move(dragging, { target })
    else setAnnouncement('Movimiento cancelado.')
    setDragging([])
  }
  function row(layer: Layer, depth = 0): ReactNode {
    const id = layer.objectId!, group = layer instanceof Group
    const open = group && (expanded.has(id) || !!settled)
    return <div key={id} role="treeitem" aria-selected={selected.includes(layer)} aria-expanded={group ? open : undefined}>
      <LayerRow layer={layer} depth={depth} open={open} checked={selected.includes(layer)} multiple={selected.length > 1}
        filter={!!settled} dragging={dragging}
        expand={() => setExpanded(previous => {
          const next = new Set(previous)
          if (next.has(id)) next.delete(id)
          else next.add(id)
          return next
        })}
        select={event => select(layer, event)}
        rename={name => { if (name !== layerLabel(layer) && !isObjectLocked(layer)) { layer.elementName = name; onChange() } }}
        toggleLock={() => {
          if (!canvas) return
          if (!layer.lockMovementX && editorSelection(canvas).some(item => item.isDescendantOf(layer))) {
            onEditGroup(layer.parent || null)
            selectEditorLayers(canvas, [layer])
          }
          setEditorLayerLocks(canvas, [layer], !layer.lockMovementX)
          onChange()
        }}
        toggleVisible={() => {
          if (!canvas) return
          if (layer.visible) {
            const current = editorSelection(canvas)
            const keep = current.filter(item => item !== layer && !item.isDescendantOf(layer))
            if (keep.length !== current.length) {
              onEditGroup(keep[0]?.parent || null)
              selectEditorLayers(canvas, keep)
            }
          }
          layer.set('visible', !layer.visible)
          canvas.requestRenderAll()
          onChange()
        }}
        move={direction => move(selectionFor(layer), direction)}
      />
      {open && <div role="group">{layer.getObjects().reverse().filter(child => layerMatches(child, settled)).map(child => row(child, depth + 1))}</div>}
    </div>
  }
  if (!objects.length) return <div className="px-3 py-8 text-center text-sm text-slate-500">
    <Layers className="mx-auto mb-3 h-8 w-8 text-slate-300" />Añade texto, formas o imágenes.
    <p className="mt-1 text-xs">Aquí podrás organizar cada elemento.</p>
  </div>
  return <>
    <div className="sticky -top-3 z-10 -mx-1 space-y-1 bg-white px-1 pb-1 pt-2">
      <div className="flex items-center gap-1">
        <div className="relative min-w-0 flex-1">
          <Search className="pointer-events-none absolute left-2.5 top-3.5 h-4 w-4 text-slate-400" />
          <input type="search" aria-label="Buscar capas" placeholder="Buscar capas" value={query} maxLength={120}
            onChange={event => { setQuery(event.target.value); if (!event.target.value) setSettled('') }}
            className="h-11 w-full appearance-none rounded-xl border border-slate-200 pl-8 pr-10 text-xs [&::-webkit-search-cancel-button]:hidden" />
          {query && <button onClick={() => { setQuery(''); setSettled('') }} aria-label="Limpiar búsqueda de capas" className="absolute right-0 top-0 flex h-11 w-11 items-center justify-center"><X className="h-4 w-4" /></button>}
        </div>
        <button type="button" aria-label="Seleccionar varias capas" title="Seleccionar varias capas" aria-pressed={multiple}
          className={`flex h-11 w-11 items-center justify-center rounded-xl border ${multiple ? 'border-emerald-400 bg-emerald-50 text-emerald-800' : 'border-slate-200 text-slate-600'}`}
          onClick={() => setMultiple(value => !value)}><ListChecks className="h-4 w-4" /></button>
      </div>
      <p aria-live="polite" className="py-1 text-[11px] text-slate-500">
        {query !== settled ? 'Buscando…' : multiple ? 'Toca las capas de la página para combinarlas.' : settled ? 'Limpia la búsqueda para ordenar.' : 'Arrastra por el asa para cambiar el orden.'}
      </p>
      <p className="sr-only" aria-live="polite">{announcement}</p>
    </div>
    {!layers.length && <p role="status" className="py-6 text-center text-sm text-slate-500">Ninguna capa coincide.</p>}
    <DndContext accessibility={accessibility} sensors={sensors} collisionDetection={pointerWithin} onDragStart={event => {
      const layer = event.active.data.current?.layer as FabricObject
      const moving = selectionFor(layer)
      if (moving.some(isObjectLocked)) { setAnnouncement('Desbloquea la selección para moverla.'); return }
      setDragging(moving)
      setAnnouncement('Moviendo ' + moving.length + (moving.length === 1 ? ' capa.' : ' capas.'))
    }} onDragEnd={end} onDragCancel={() => { setDragging([]); setAnnouncement('Movimiento cancelado.') }}>
      <div role="tree" data-layer-dragging={!!dragging.length} aria-label="Capas del documento" aria-multiselectable="true">{layers.map(layer => row(layer))}</div>
      {createPortal(<DragOverlay dropAnimation={null} zIndex={OPERATIONAL_OVERLAY_LAYERS.dragOverlay}>
        {!!dragging.length && <div className="flex h-11 max-w-64 items-center gap-2 rounded-xl border border-emerald-400 bg-white px-3 text-xs font-semibold text-emerald-800 shadow-lg">
          <Layers className="h-4 w-4 shrink-0" /><span className="truncate">{dragging.length > 1 ? dragging.length + ' capas' : layerLabel(dragging[0])}</span>
        </div>}
      </DragOverlay>, document.body)}
    </DndContext>
  </>
}
