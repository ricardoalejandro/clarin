'use client'
import { useId, useState } from 'react'
import { Check, ChevronLeft, FilePlus2 } from 'lucide-react'
import {
  buildDocumentDesign, chooseDesign, DESIGN_PALETTES, DOCUMENT_DESIGNS, designIds,
  type DesignChoice, type DesignPalette, type DocumentDesign,
} from '@/lib/documents/designs'
import { MM_TO_PX } from '@/lib/fabric/constants'

/** These diagrams are drawn from trusted built-in shapes, never uploaded SVG. */
export function DesignThumbnail({ choice }: { choice: DesignChoice }) {
  const { page_width, page_height, canvas_json } = buildDocumentDesign(choice)
  const width = page_width * MM_TO_PX, height = page_height * MM_TO_PX
  return (
    <svg aria-hidden="true" viewBox={`0 0 ${width} ${height}`} className="h-full w-full drop-shadow-sm">
      <rect width={width} height={height} fill={canvas_json.background.color} />
      {canvas_json.fabricJson.objects.map((object, i) => {
        const { left, top, fill } = object
        if (object.type === 'Rect') return <rect key={i} x={left} y={top} width={object.width} height={object.height} fill={fill} rx={object.rx} />
        if (object.type === 'Circle') return <circle key={i} cx={left + object.radius} cy={top + object.radius} r={object.radius} fill={fill} />
        if (object.type === 'Polygon') return <polygon key={i} points={object.points.map(p => `${p.x + left},${p.y + top}`).join(' ')} fill={fill} />
        const center = object.textAlign === 'center'
        return <text key={i} x={left + (center ? object.width / 2 : 0)} y={top + object.fontSize * .9} textAnchor={center ? 'middle' : 'start'}
          fill={fill} fontFamily={object.fontFamily} fontStyle={object.fontStyle} fontSize={object.fontSize}
          fontWeight={object.fontWeight} letterSpacing={(object.charSpacing || 0) * object.fontSize / 1000}>
          {object.isDynamic ? object.elementName : object.text}
        </text>
      })}
    </svg>
  )
}

export function DesignGallery({ onSelect, onBlank, compact = false, disabled }: {
  onSelect: (id: DocumentDesign) => void; onBlank?: () => void; compact?: boolean; disabled?: boolean
}) {
  const [collapsed, setCollapsed] = useState(false)
  const galleryId = useId()
  return <section aria-label="Diseños de inicio">
    <div className="mb-3 flex items-center justify-between gap-2">
      <h2 className={compact ? 'text-sm font-semibold' : 'text-base font-semibold tracking-tight'}>Diseños de inicio</h2>
      {!compact && <button type="button" onClick={() => setCollapsed(value => !value)} aria-expanded={!collapsed}
        className="min-h-11 px-2 text-xs font-medium text-slate-600 hover:text-emerald-700">
        {collapsed ? 'Mostrar diseños' : 'Ocultar diseños'}
      </button>}
    </div>
    {!collapsed && <div className={compact ? 'grid gap-3' : 'grid grid-cols-[repeat(auto-fit,minmax(min(100%,138px),1fr))] gap-3'}>
      {onBlank && <button type="button" disabled={disabled} onClick={onBlank} aria-label="Crear en blanco"
        className="flex min-h-32 flex-col items-center justify-center gap-2 rounded-2xl border border-dashed border-slate-300 bg-white text-sm font-medium text-slate-600 hover:border-emerald-500 hover:text-emerald-700 focus-visible:outline-emerald-600 disabled:opacity-50">
        <FilePlus2 className="h-6 w-6 text-emerald-600" />En blanco
      </button>}
      {designIds.map(id => {
        const model = DOCUMENT_DESIGNS[id]
        const formatId = galleryId + '-' + id
        // The preview contains sample text. Keep it outside the button label
        // and describe the card with just the format and physical dimensions.
        return <div key={id} className={`group relative flex min-w-0 flex-col rounded-2xl border border-slate-200 bg-white text-left transition hover:border-emerald-500 hover:shadow-sm motion-reduce:transition-none ${disabled ? 'opacity-50' : ''}`}>
          <span aria-hidden="true" className="flex h-32 w-full items-center justify-center overflow-hidden rounded-t-2xl p-3" style={{ backgroundColor: DESIGN_PALETTES[model.palette].soft }}>
            <DesignThumbnail choice={chooseDesign(id)} />
          </span>
          <span className="px-3 py-2.5">
            <span aria-hidden="true" className="block text-[13px] font-semibold leading-snug text-slate-800 group-hover:text-emerald-700">{model.name}</span>
            <span id={formatId} aria-hidden="true" className="mt-1 block text-[11px] text-slate-500">{model.format} · {model.width} × {model.height} mm</span>
          </span>
          <button type="button" aria-label={'Diseñar con ' + model.name} aria-describedby={formatId} onClick={() => onSelect(id)} disabled={disabled}
            className="absolute -inset-px rounded-2xl focus-visible:outline-emerald-700" />
        </div>
      })}
    </div>}
  </section>
}

export function PagePalette({ active, onSelect }: { active: DesignPalette; onSelect: (palette: DesignPalette) => void }) {
  return <section className="space-y-2 border-t border-slate-200 pt-4">
    <div className="flex items-center justify-between gap-2">
      <h3 className="text-xs font-semibold text-slate-600">Paleta de color</h3>
      <span className="text-xs text-slate-500">{DESIGN_PALETTES[active].name}</span>
    </div>
    <div className="grid grid-cols-4 gap-2">
      {(Object.keys(DESIGN_PALETTES) as DesignPalette[]).map(key => {
        const { ink, accent, soft, name } = DESIGN_PALETTES[key]
        return <button type="button" key={key} aria-pressed={active === key} title={name} aria-label={'Aplicar paleta ' + name}
          onClick={() => onSelect(key)}
          className={'flex h-11 items-center rounded-xl border p-1.5 hover:border-emerald-500 ' +
            (active === key ? 'border-emerald-600 bg-emerald-50' : 'border-slate-200')}>
          <span aria-hidden="true" className="flex h-6 w-full overflow-hidden rounded-md">
            {[ink, accent, soft].map(color => <span key={color} className="flex-1" style={{ backgroundColor: color }} />)}
          </span>
        </button>
      })}
    </div>
    <p className="text-[11px] leading-relaxed text-slate-500">Cambia los colores originales de las capas visibles y desbloqueadas.</p>
  </section>
}

export function DesignOptions({ choice, onChange, disabled }: {
  choice: DesignChoice; onChange: (next: DesignChoice) => void; disabled?: boolean
}) {
  const model = DOCUMENT_DESIGNS[choice.id]
  return <section className="space-y-3">
    <div className="flex h-52 w-full items-center justify-center rounded-xl bg-slate-100 p-3">
      <DesignThumbnail choice={choice} />
    </div>
    <div>
      <h3 className="text-sm font-semibold">{model.name}</h3>
      <p className="mt-1 text-xs text-slate-500">{model.format} · {model.width} × {model.height} mm</p>
    </div>
    <fieldset disabled={disabled}>
      <legend className="mb-1.5 text-xs font-semibold text-slate-600">Paleta de color</legend>
      <div className="grid grid-cols-2 gap-1.5">
        {(Object.keys(DESIGN_PALETTES) as DesignPalette[]).map(key => {
          const { ink, accent, soft, name } = DESIGN_PALETTES[key]
          const active = key === choice.palette
          return <button key={key} type="button" aria-pressed={active} onClick={() => onChange({ ...choice, palette: key })}
            className={`flex min-h-11 items-center justify-start gap-1.5 rounded-xl border px-2 text-left text-xs ${active ? 'border-emerald-500 bg-emerald-50 font-semibold text-emerald-900' : 'border-slate-200 text-slate-700 hover:bg-slate-50'}`}>
            <span aria-hidden="true" className="flex h-5 shrink-0 overflow-hidden rounded-md">
              {[ink, accent, soft].map(color => <span key={color} className="w-2.5" style={{ backgroundColor: color }} />)}
            </span>
            <span>{name}</span>
            {active && <Check aria-hidden="true" className="ml-auto h-3.5 w-3.5 shrink-0 text-emerald-700" />}
          </button>
        })}
      </div>
    </fieldset>
  </section>
}

export function EditorDesignLibrary({ disabled, onApply }: { disabled: boolean; onApply: (choice: DesignChoice) => void }) {
  const [choice, setChoice] = useState<DesignChoice | null>(null)
  if (!choice) return <DesignGallery compact disabled={disabled} onSelect={id => setChoice(chooseDesign(id))} />
  return <div className="space-y-3">
    <button type="button" onClick={() => setChoice(null)} className="flex min-h-11 items-center gap-1 text-sm font-medium text-emerald-700">
      <ChevronLeft className="h-4 w-4" />Todos los diseños
    </button>
    <DesignOptions choice={choice} onChange={setChoice} disabled={disabled} />
    <p className="text-xs leading-relaxed text-slate-600">Cada texto, forma y campo quedará en una capa editable. El diseño incluye el tamaño de página y el fondo.</p>
    <button type="button" onClick={() => onApply(choice)} disabled={disabled}
      className="min-h-11 w-full rounded-xl bg-emerald-700 px-3 text-sm font-semibold text-white hover:bg-emerald-800 disabled:opacity-50">
      Usar este diseño
    </button>
  </div>
}
