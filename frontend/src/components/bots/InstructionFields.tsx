'use client'

import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { BadgeDollarSign, MessageSquareText, Pause, PencilLine, Play, Plus, Smile, Sparkles, Trash2, Undo2 } from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { button, input, primary, quiet, secondary } from './BotFields'
import { instructionError, maxInstructionLength, maxInstructions, maxInstructionTotal, newInstructionId, type Instruction } from './instructions'

type Props = {
  instructions: Instruction[]
  onChange: (rows: Instruction[]) => void
  onDesign: () => void
  disabled: boolean
  onPending?: (pending: boolean) => void
  suspendDialog?: boolean
}
type Action = { mode: 'add' | 'edit' | 'delete'; row: Instruction }

const examples = [
  { label: 'Emojis', icon: Smile, text: 'Usa como máximo un emoji por respuesta.' },
  { label: 'Precios', icon: BadgeDollarSign, text: 'Comparte solo precios confirmados. Si falta un precio, deriva la consulta al equipo.' },
  { label: 'Mensajes', icon: MessageSquareText, text: 'Escribe mensajes breves y haz una sola pregunta a la vez.' },
]

function lengthOf(text: string) {
  return Array.from(text.trim()).length
}

function InstructionDialog({ action, instructions, disabled, onChange, onClose, onPending, suspendDialog }: Omit<Props, 'onDesign'> & {
  action: Action; onClose: () => void
}) {
  const { mode, row } = action
  const [text, setText] = useState(row.text)
  const [previous, setPrevious] = useState<string>()
  const field = useRef<HTMLTextAreaElement>(null)
  const cancel = useRef<HTMLButtonElement>(null)
  const id = useId()
  const current = instructions.find(item => item.id === row.id)
  const conflict = mode !== 'add' && (!current || current.text !== row.text || !!current.disabled !== !!row.disabled)
  const updated = { ...row, text: text.trim() }
  const next = mode === 'delete' ? instructions.filter(item => item.id !== row.id) :
    mode === 'add' ? [...instructions, updated] : instructions.map(item => item.id === row.id ? updated : item)
  const error = conflict ? 'La instrucción cambió. Cierra y vuelve a abrirla para revisarla.' : instructionError(next)
  const invalid = !!error && (mode !== 'add' || !!text)
  const allowed = !disabled && !error && (mode !== 'edit' || updated.text !== row.text)
  const pending = mode !== 'delete' && (text !== row.text || (previous !== undefined && previous !== row.text))

  useLayoutEffect(() => {
    if (!pending || !onPending) return
    onPending(true)
    return () => onPending(false)
  }, [pending, onPending])

  function apply() {
    if (allowed) onChange(next)
  }

  const cancelButton = <button ref={cancel} type="button" className={quiet} onClick={onClose}>Cancelar</button>
  if (mode === 'delete') return <AdminFormDialog open={!suspendDialog} size="password" title="¿Eliminar la instrucción?" icon={Trash2}
    description="Se quitará del borrador. La versión activa no cambiará." initialFocusRef={cancel} onClose={onClose}
    footer={<>
      {cancelButton}
      <button type="button" className={button + ' bg-rose-700 text-white hover:bg-rose-800'} disabled={!allowed} onClick={apply}>Eliminar</button>
    </>}>
    <p className="whitespace-pre-wrap text-sm leading-6 text-slate-800 [overflow-wrap:anywhere]">{row.text}</p>
    {error && <p role="alert" className="mt-3 text-xs text-rose-700">{error}</p>}
  </AdminFormDialog>

  const count = lengthOf(text)
  const total = next.reduce((sum, item) => sum + lengthOf(item.text), 0)
  // La confirmación de salida usa su propio foco y Escape. La fila se conserva en memoria.
  return <AdminFormDialog open={!suspendDialog} size="role" title={mode === 'add' ? 'Añadir instrucción' : 'Editar instrucción'} icon={PencilLine}
    description={row.disabled ? 'La instrucción seguirá en pausa en el borrador.' : 'Solo se modifica el borrador. El asistente no se activa.'}
    initialFocusRef={field} onClose={onClose} bodyClassName="space-y-4"
    onSubmit={event => { event.preventDefault(); apply() }}
    footer={<>
      {cancelButton}
      <button type="submit" className={primary} disabled={!allowed}>Guardar</button>
    </>}>
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <label htmlFor={id} className="text-[13px] font-semibold text-slate-800">Instrucción</label>
        <span id={id + '-count'} className={'text-xs tabular-nums ' + (count > maxInstructionLength ? 'text-rose-700' : 'text-slate-500')}>
          {count}/{maxInstructionLength}<span className="sr-only"> caracteres</span>
        </span>
      </div>
      <textarea ref={field} id={id} rows={4} className={input + ' min-h-24 resize-y'} value={text} disabled={disabled}
        placeholder="Ej. Saluda por el nombre solo al inicio de la conversación."
        aria-invalid={invalid} aria-describedby={id + '-count' + (invalid ? ' ' + id + '-error' : '')}
        onChange={event => setText(event.target.value)}
        onKeyDown={event => {
          if (event.key === 'Enter' && (event.ctrlKey || event.metaKey) && !event.nativeEvent.isComposing) {
            event.preventDefault()
            apply()
          }
        }} />
      {total - count > maxInstructionTotal - maxInstructionLength &&
        <p className="text-xs tabular-nums text-slate-600">Total del borrador · {total}/{maxInstructionTotal} caracteres</p>}
      {invalid && <p role="alert" id={id + '-error'} className="text-xs leading-5 text-rose-700">{error}</p>}
    </div>
    <fieldset className="min-w-0">
      <legend className="mb-2 text-xs font-medium text-slate-600">Probar un ejemplo</legend>
      <div className="flex flex-wrap gap-1.5">
        {examples.map(({ label, text: sample, icon: Icon }) => <button key={label} type="button" disabled={disabled}
          className={secondary + ' !gap-1.5 !rounded-full !px-3 !text-xs aria-pressed:!border-emerald-600 aria-pressed:!bg-emerald-50 aria-pressed:!text-emerald-800'}
          aria-pressed={text === sample} onClick={() => {
            if (text && text !== sample && (mode === 'edit' || !examples.some(item => item.text === text))) {
              setPrevious(previous ?? text)
            }
            setText(sample)
            field.current?.focus()
          }}>
          <Icon aria-hidden size={15} />{label}
        </button>)}
        {previous !== undefined && <button type="button" className={quiet + ' !px-2 !text-xs'} disabled={disabled}
          onClick={() => { setText(previous); setPrevious(undefined); field.current?.focus() }}>
          <Undo2 aria-hidden size={14} />Recuperar mi texto
        </button>}
      </div>
    </fieldset>
  </AdminFormDialog>
}

export function InstructionFields({ instructions, onChange, onDesign, disabled, onPending, suspendDialog }: Props) {
  const [action, setAction] = useState<Action>()
  const add = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLUListElement>(null)
  const focusIndex = useRef<number | null>(null)
  const id = useId()
  const paused = instructions.filter(row => row.disabled).length
  const total = instructions.reduce((sum, row) => sum + lengthOf(row.text), 0)
  const limit = instructions.length >= maxInstructions ? `Alcanzaste el máximo de ${maxInstructions} instrucciones.` :
    total >= maxInstructionTotal ? `Alcanzaste los ${maxInstructionTotal} caracteres. Acorta una instrucción para añadir otra.` : ''

  // A confirmed deletion or the first example can remove the dialog's original trigger.
  useEffect(() => {
    if (focusIndex.current === null) return
    const item = list.current?.children[focusIndex.current]?.querySelector('button') || add.current
    focusIndex.current = null
    item?.focus()
  }, [instructions])

  function create(text = '') {
    setAction({ mode: 'add', row: { id: newInstructionId(), text } })
  }

  return <>
    <div className="space-y-1">
      <div className="flex flex-wrap items-center justify-between gap-1">
        <h3 className="text-sm font-semibold text-slate-900">Cómo debe responder</h3>
        <span role="status" className="text-xs tabular-nums text-slate-500">
          {instructions.length}/{maxInstructions}<span className="sr-only"> instrucciones, {paused} en pausa</span>
        </span>
      </div>
      <p className="text-xs leading-5 text-slate-600">Solo editas el borrador. Los cambios se aplican en WhatsApp cuando activas esa versión.</p>
    </div>
    <div className="flex flex-wrap gap-2">
      <button type="button" ref={add} className={primary + ' flex-auto'} disabled={disabled || !!limit} onClick={() => create()}>
        <Plus aria-hidden size={16} />Añadir instrucción
      </button>
      <button type="button" className={secondary + ' flex-auto'} disabled={disabled} onClick={onDesign}>
        <Sparkles aria-hidden size={16} className="text-emerald-700" />Configurar por chat
      </button>
    </div>
    {limit && <p role="status" className="text-xs leading-5 text-amber-800">{limit}</p>}
    {!instructions.length ? <div className="space-y-2">
      <h4 className="font-semibold text-slate-800">Empieza con un ejemplo</h4>
      <div className="divide-y divide-slate-100 rounded-2xl border border-slate-200">
        {examples.map(({ label, text, icon: Icon }) => <button key={label} type="button" disabled={disabled} onClick={() => create(text)}
          className="flex min-h-11 w-full items-center gap-3 rounded-xl p-3 text-left leading-5 text-slate-700 transition-colors hover:bg-slate-50 focus-visible:outline-emerald-700 disabled:opacity-50 motion-reduce:transition-none">
          <Icon aria-hidden size={17} className="shrink-0 text-slate-500" />
          <span className="min-w-0 flex-1">{text}</span>
          <Plus aria-hidden size={16} className="shrink-0 text-emerald-700" />
        </button>)}
      </div>
    </div> : <ul aria-label="Instrucciones del borrador" ref={list} className="divide-y divide-slate-100 rounded-2xl border border-slate-200">
      {instructions.map((row, index) => {
        const description = id + '-' + row.id
        const toggle = row.disabled ? 'Reanudar instrucción' : 'Pausar instrucción'
        const Toggle = row.disabled ? Play : Pause
        return <li key={row.id} className="flex min-w-0 items-center p-1">
          <button type="button" disabled={disabled} aria-label={'Editar instrucción ' + (index + 1)} title="Editar instrucción"
            aria-describedby={description} onClick={() => setAction({ mode: 'edit', row })}
            className="flex min-h-11 min-w-0 flex-1 items-start gap-2.5 rounded-xl p-2 text-left transition-colors hover:bg-slate-50 focus-visible:outline-emerald-700 disabled:opacity-50 motion-reduce:transition-none">
            <PencilLine aria-hidden size={15} className="mt-0.5 shrink-0 text-slate-500" />
            <span id={description} className="min-w-0 flex-1">
              <span className={'line-clamp-3 whitespace-pre-line leading-5 [overflow-wrap:anywhere] ' + (row.disabled ? 'text-slate-500' : 'text-slate-800')}>{row.text}</span>
              <span className={'mt-1 flex items-center gap-1.5 text-[11px] font-medium ' + (row.disabled ? 'text-amber-800' : 'text-emerald-700')}>
                <span aria-hidden className="tabular-nums text-slate-500">Regla {index + 1}</span>
                <span className="h-1.5 w-1.5 rounded-full bg-current" />{row.disabled ? 'Pausada' : 'Activa'}
              </span>
            </span>
          </button>
          <button type="button" disabled={disabled} aria-label={toggle + ' ' + (index + 1)} title={toggle} aria-describedby={description}
            className={quiet + ' !px-2 hover:!text-emerald-800'} onClick={() => onChange(instructions.map(item =>
              item.id === row.id ? { ...item, disabled: !item.disabled } : item))}>
            <Toggle aria-hidden size={16} />
          </button>
          <button type="button" disabled={disabled} aria-label={'Eliminar instrucción ' + (index + 1)} title="Eliminar instrucción" aria-describedby={description}
            className={quiet + ' !px-2 hover:!bg-rose-50 hover:!text-rose-700'} onClick={() => setAction({ mode: 'delete', row })}>
            <Trash2 aria-hidden size={16} />
          </button>
        </li>
      })}
    </ul>}
    {paused > 0 && <p className="text-xs leading-5 text-slate-600">Puedes revisar las instrucciones pausadas con IA. El asistente no las usa al responder.</p>}
    {action && <InstructionDialog action={action} instructions={instructions} disabled={disabled} onClose={() => setAction(undefined)}
      onPending={onPending} suspendDialog={suspendDialog}
      onChange={next => {
        if (action.mode === 'delete') focusIndex.current = Math.min(instructions.findIndex(row => row.id === action.row.id), next.length - 1)
        if (action.mode === 'add') focusIndex.current = next.length - 1
        setAction(undefined)
        onChange(next)
      }} />}
  </>
}
