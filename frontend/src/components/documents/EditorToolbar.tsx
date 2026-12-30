'use client'
import { useRef, useState } from 'react'
import { AlignCenterVertical, ArrowUpDown, ChevronDown, Keyboard, PanelRightClose, PanelRightOpen, Scan, ZoomIn, ZoomOut } from 'lucide-react'
import { StorageDialog as DocumentDialog } from '@/components/storage/StorageDialog'
import { editorMenuItems, resolveEditorCommand, type EditorCommandId, type EditorCommandState } from '@/lib/fabric/editorCommands'
import EditorCommandIcon from './EditorCommandIcon'
import EditorPopover from './EditorPopover'

type Actions = { state: EditorCommandState; run: (id: EditorCommandId) => unknown }
type Views = Record<'grid' | 'rulers' | 'margins', boolean>
const iconButton = 'flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 hover:text-slate-900 disabled:opacity-40'
export const hasContextBar = (width: number) => width >= 740

export function EditorViewTools({ state, run, views, compact }: Actions & { views: Views; compact?: boolean }) {
  return (['grid', 'rulers', 'margins'] as const).map(id => {
    const action = resolveEditorCommand(id, state)
    return <button key={id} type="button" onClick={() => run(id)} disabled={action.disabled} aria-pressed={views[id]}
      title={action.label} aria-label={action.label}
      className={`flex h-11 min-w-11 items-center justify-center gap-1.5 rounded-xl px-2 text-xs disabled:opacity-40 ${views[id] ? 'bg-emerald-50 font-medium text-emerald-800' : 'text-slate-600 hover:bg-slate-100'}`}>
      <EditorCommandIcon name={action.icon} />{!compact && action.label}
    </button>
  })
}

function SelectionMenu({ section, state, run, compact }: Actions & { section: 'align' | 'arrange'; compact: boolean }) {
  const [open, setOpen] = useState(false)
  const anchor = useRef<HTMLButtonElement>(null)
  const label = section === 'align' ? 'Alinear y distribuir' : 'Ordenar capas'
  const Icon = section === 'align' ? AlignCenterVertical : ArrowUpDown
  return <>
    <button ref={anchor} onClick={() => setOpen(value => !value)} disabled={state.locked || state.busy}
      title={label} aria-label={label} aria-expanded={open} aria-haspopup="menu"
      className={compact ? iconButton : 'flex min-h-11 items-center gap-2 rounded-xl px-2.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-40'}>
      <Icon className="h-4 w-4" />{!compact && <>{section === 'align' ? 'Alinear' : 'Ordenar'}<ChevronDown className="h-3 w-3" /></>}
    </button>
    {open && <EditorPopover anchor={anchor.current} menu label={label} onClose={() => setOpen(false)}>
      {section === 'align' && <p className="px-2 py-1 text-xs font-semibold text-slate-500">
        {state.count === 1 || state.alignToPage ? 'Referencia · Página' : 'Referencia · Selección'}
      </p>}
      {editorMenuItems(state, section).map((entry, index) => {
        if (entry.kind !== 'command') return <hr key={index} className="my-1 border-slate-100" />
        const action = resolveEditorCommand(entry.id, state)
        return <button key={entry.id} role="menuitem" disabled={action.disabled} aria-label={action.label}
          onClick={() => { run(entry.id); if (entry.id !== 'alignTarget') setOpen(false) }}
          className={`flex min-h-11 w-full items-center gap-3 rounded-lg px-2 text-left text-sm hover:bg-slate-100 focus-visible:bg-emerald-50 disabled:opacity-40 ${entry.id === 'alignTarget' ? 'text-emerald-700' : ''}`}>
          <EditorCommandIcon name={action.icon} />{action.label}
          {action.shortcut && <span className="ml-auto text-[11px] text-slate-500">{action.shortcut}</span>}
        </button>
      })}
    </EditorPopover>}
  </>
}

export function EditorSelectionTools({ state, run, compact = false }: Actions & { compact?: boolean }) {
  const ids: EditorCommandId[] = ['fitSelection']
  if (state.count > 1) ids.push('group')
  else if (state.group) ids.push('ungroup')
  ids.push('lock', 'duplicate', 'delete')
  return <>
    <SelectionMenu section="align" state={state} run={run} compact={compact} />
    <SelectionMenu section="arrange" state={state} run={run} compact={compact} />
    {ids.map(id => {
      const action = resolveEditorCommand(id, state)
      return <button key={id} type="button" aria-label={action.label} disabled={action.disabled} onClick={() => run(id)}
        title={action.label + (action.shortcut ? ' (' + action.shortcut + ')' : '')}
        className={iconButton + (id === 'delete' ? ' hover:bg-rose-50 hover:text-rose-700' : '')}>
        <EditorCommandIcon name={action.icon} />
      </button>
    })}
  </>
}

export default function EditorToolbar({ state, run, views, width, zoom, panelOpen, togglePanel, editingGroup, hint }: Actions & {
  views: Views; width: number; zoom: number; panelOpen: boolean; togglePanel: () => void; editingGroup: boolean; hint: string
}) {
  const label = panelOpen ? 'Ocultar panel' : 'Mostrar panel'
  const wide = hasContextBar(width)
  return <div role="toolbar" aria-label="Vista del documento" data-document-toolbar className="flex shrink-0 items-center gap-1 border-b border-slate-200 bg-white px-2 py-1">
    <div className="flex shrink-0 items-center rounded-xl bg-slate-100">
      <button title="Alejar" aria-label="Alejar" disabled={resolveEditorCommand('zoomOut', state).disabled} onClick={() => run('zoomOut')} className={iconButton}><ZoomOut className="h-4 w-4" /></button>
      <button title="Restablecer zoom al 100%" disabled={resolveEditorCommand('zoom100', state).disabled} onClick={() => run('zoom100')} className="min-h-11 min-w-12 rounded-lg text-xs font-semibold tabular-nums hover:bg-slate-200">{zoom}%</button>
      <button title="Acercar" aria-label="Acercar" disabled={resolveEditorCommand('zoomIn', state).disabled} onClick={() => run('zoomIn')} className={iconButton}><ZoomIn className="h-4 w-4" /></button>
    </div>
    <button aria-label="Ajustar página" title="Ajustar página (Mayús+1)" disabled={resolveEditorCommand('fit', state).disabled} onClick={() => run('fit')}
      className="flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-1.5 rounded-xl px-2 text-xs font-medium text-slate-700 hover:bg-slate-100">
      <Scan className="h-4 w-4" />{width >= 380 && 'Ajustar'}
    </button>
    {wide && <div aria-hidden className="mx-1 h-5 w-px bg-slate-200" />}
    {editingGroup && <button onClick={() => run('cancel')} className="min-h-11 text-xs font-medium text-emerald-700">{wide ? '← Salir del grupo' : 'Salir'}</button>}
    {wide && (state.count
      ? <EditorSelectionTools state={state} run={run} compact={width < 870 || editingGroup} />
      : <EditorViewTools state={state} run={run} views={views} />)}
    <div className="ml-auto min-w-0">
      {width >= 1040 && !editingGroup && <p data-editor-context-hint className="pr-3 text-xs text-slate-500">{hint}</p>}
    </div>
    {!editingGroup && width >= 300 && <button title="Atajos de teclado (?)" aria-label="Atajos de teclado" onClick={() => run('shortcuts')} disabled={resolveEditorCommand('shortcuts', state).disabled} className={iconButton}>
      <Keyboard className="h-4 w-4" />
    </button>}
    <button data-panel-toggle title={label} aria-label={label} aria-expanded={panelOpen} onClick={togglePanel} className={iconButton}>
      {panelOpen ? <PanelRightClose className="h-5 w-5" /> : <PanelRightOpen className="h-5 w-5" />}
    </button>
  </div>
}

const shortcuts: { heading: string; ids: EditorCommandId[] }[] = [
  { heading: 'Página', ids: ['save', 'undo', 'redo', 'preview', 'fit', 'fitSelection', 'hand'] },
  { heading: 'Herramientas', ids: ['select', 'text', 'rect', 'circle', 'line', 'pencil', 'cancel'] },
  { heading: 'Selección', ids: ['selectAll', 'copy', 'paste', 'duplicate', 'group', 'ungroup', 'delete'] },
  { heading: 'Orden de las capas', ids: ['front', 'forward', 'backward', 'back'] },
]
export function EditorShortcutsDialog({ state, onClose }: { state: EditorCommandState; onClose: () => void }) {
  return <DocumentDialog title="Atajos de teclado" description="En Mac, usa ⌘ en lugar de Ctrl." onClose={onClose} wide>
    <div className="grid gap-6 md:grid-cols-2">
      {shortcuts.map(({ heading, ids }) => <section key={heading}>
        <h3 className="mb-2 text-sm font-semibold text-emerald-800">{heading}</h3>
        <dl className="divide-y divide-slate-100 text-[13px] text-slate-700">
          {ids.map(id => {
            const action = resolveEditorCommand(id, state)
            return <div key={id} className="flex items-center justify-between gap-2 py-1.5">
              <dt>{id === 'paste' ? 'Pegar' : action.label}</dt>
              <dd><kbd className="whitespace-nowrap rounded-md border border-slate-200 bg-slate-50 px-1.5 py-0.5 text-xs">{id === 'cancel' ? 'Esc' : action.shortcut}</kbd></dd>
            </div>
          })}
        </dl>
        {heading === 'Orden de las capas' && <p className="mt-3 text-xs leading-relaxed text-slate-500">Usa las flechas para mover la selección. Mayús multiplica el paso por diez. En Capas, usa Ctrl para añadir elementos y Mayús para seleccionar un intervalo.</p>}
      </section>)}
    </div>
  </DocumentDialog>
}
