'use client'

import { useState } from 'react'
import {
  BookOpen,
  CircleHelp,
  Headphones,
  MessageSquareText,
  MessagesSquare,
  Pause,
  Play,
  Plus,
  Trash2,
} from 'lucide-react'
import { newInstructionId } from './instructions'
import { input, Note, primary, quiet, secondary, TextField } from './BotFields'
import type { Profile, Dialogue } from './botStudio'

export type ProfilePanel = { profile: Profile; onChange: (patch: Partial<Profile>) => void }

export function HandoffPanel({ profile, onChange }: ProfilePanel) {
  const direct = profile.handoff_mode === 'direct'
  return (
    <>
      <div>
        <h3 className="font-semibold text-slate-900">Atención humana</h3>
        <p className="mt-1 text-xs leading-5 text-slate-600">
          Cuando alguien pide hablar con una persona, elige cómo avisarle antes de pausar al agente.
        </p>
      </div>
      <div role="group" aria-label="Cómo pasar al equipo" className="grid grid-cols-2 gap-2">
        {(['confirm', 'direct'] as const).map((mode) => {
          const current = profile.handoff_mode === mode
          const Icon = mode === 'direct' ? Headphones : MessagesSquare
          return (
            <button
              type="button"
              key={mode}
              aria-pressed={current}
              onClick={() => onChange({ handoff_mode: mode })}
              className={
                'rounded-xl border p-3 text-left text-xs transition-colors focus-visible:outline-emerald-700 ' +
                (current
                  ? 'border-emerald-600 bg-emerald-50 text-emerald-900'
                  : 'border-slate-200 text-slate-700 hover:bg-slate-50')
              }
            >
              <Icon size={18} className="mb-2" />
              <strong className="block font-semibold">
                {mode === 'direct' ? 'Avisar y derivar' : 'Pedir confirmación'}
              </strong>
              <span className="mt-1 block leading-4">
                {mode === 'direct' ? 'Sin otra pregunta.' : 'Esperar a que acepte.'}
              </span>
            </button>
          )
        })}
      </div>
      {!profile.handoff_mode && (
        <Note icon={CircleHelp} warn>
          Esta versión anterior puede pasar al equipo en silencio.{' '}
          <button
            type="button"
            className="font-semibold underline"
            onClick={() => onChange({ handoff_mode: 'confirm' })}
          >
            Usar confirmación en el borrador
          </button>
        </Note>
      )}
      {!direct && (
        <TextField
          label="Antes de derivar"
          max={500}
          rows={3}
          value={profile.handoff_prompt || ''}
          hint="Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?"
          onChange={(handoff_prompt) => onChange({ handoff_prompt, handoff_mode: 'confirm' })}
        />
      )}
      <TextField
        label={direct ? 'Mensaje al derivar' : 'Cuando acepta'}
        max={500}
        rows={3}
        hint="Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos."
        value={profile.handoff_notice || ''}
        onChange={(handoff_notice) => onChange({ handoff_notice, handoff_mode: direct ? 'direct' : 'confirm' })}
      />
      <Note icon={Headphones}>
        Los campos vacíos usan el texto sugerido. Al derivar, el chat queda pendiente y el agente se pausa durante 24 h.
        La confirmación vence a los 10 minutos. Las bajas y las pausas de seguridad tienen prioridad.
      </Note>
    </>
  )
}

export function RowActions({
  disabled,
  label,
  toggle,
  remove,
}: {
  disabled?: boolean
  label: string
  toggle: () => void
  remove: () => void
}) {
  const [confirm, setConfirm] = useState(false)
  return confirm ? (
    <div className="flex flex-wrap items-center gap-1 text-xs">
      <span>¿Eliminar del borrador?</span>
      <button type="button" className={quiet + ' !px-2 !text-xs'} onClick={() => setConfirm(false)}>
        Cancelar
      </button>
      <button type="button" className={quiet + ' !px-2 !text-xs !text-rose-700'} onClick={remove}>
        Eliminar
      </button>
    </div>
  ) : (
    <div className="flex items-center">
      <button
        type="button"
        title={disabled ? 'Activar' : 'Pausar'}
        aria-label={(disabled ? 'Activar ' : 'Pausar ') + label}
        onClick={toggle}
        className={quiet + ' !px-2 !text-xs'}
      >
        {disabled ? (
          <>
            <Play size={14} />
            En pausa
          </>
        ) : (
          <Pause size={15} />
        )}
      </button>
      <button
        type="button"
        title="Eliminar"
        aria-label={'Eliminar ' + label}
        className={quiet + ' !px-2 hover:!text-rose-700'}
        onClick={() => setConfirm(true)}
      >
        <Trash2 size={15} />
      </button>
    </div>
  )
}

export function ExamplesPanel({ profile, onChange, onTry }: ProfilePanel & { onTry: (question: string) => void }) {
  const rows = profile.dialogues || []
  const patch = (id: string, fields: Partial<Dialogue>) =>
    onChange({ dialogues: rows.map((row) => (row.id === id ? { ...row, ...fields } : row)) })
  function add() {
    const id = newInstructionId()
    onChange({ dialogues: [...rows, { id, question: '', answer: '' }] })
    requestAnimationFrame(() => document.getElementById('question-' + id)?.focus())
  }
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-semibold text-slate-900">
          Ejemplos de conversación <span className="ml-1 text-xs font-normal text-slate-500">{rows.length}/20</span>
        </h3>
        <button type="button" className={rows.length ? secondary : primary} disabled={rows.length >= 20} onClick={add}>
          <Plus size={16} />
          Añadir ejemplo
        </button>
      </div>
      <Note icon={BookOpen}>
        Enséñale cómo responder. Las fechas, precios y condiciones reales se toman de Conocimiento y Agenda.
      </Note>
      {!!profile.examples && (
        <TextField
          label="Ejemplos anteriores"
          hint=""
          rows={3}
          max={2000}
          value={profile.examples}
          onChange={(examples) => onChange({ examples })}
        />
      )}
      <ol className="divide-y divide-slate-200">
        {rows.map((row, i) => (
          <li key={row.id} className="pb-4 pt-1">
            <div className="flex flex-wrap items-center justify-between gap-1">
              <span className="text-xs font-semibold text-slate-500">Ejemplo {i + 1}</span>
              <div className="flex flex-wrap items-center">
                <button
                  type="button"
                  className={quiet + ' !px-2 !text-xs !text-emerald-800'}
                  disabled={!row.question.trim() || !!row.disabled}
                  title="Preparar en la prueba privada"
                  onClick={() => onTry(row.question)}
                >
                  <MessageSquareText size={14} />
                  Probar
                </button>
                <RowActions
                  label={'ejemplo ' + (i + 1)}
                  disabled={row.disabled}
                  toggle={() => patch(row.id, { disabled: !row.disabled })}
                  remove={() => onChange({ dialogues: rows.filter((d) => d.id !== row.id) })}
                />
              </div>
            </div>
            <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,205px),1fr))] gap-2 text-xs font-medium text-slate-700">
              <label>
                Cliente
                <textarea
                  id={'question-' + row.id}
                  className={input + ' mt-1 resize-y font-normal'}
                  rows={3}
                  maxLength={600}
                  value={row.question}
                  placeholder="¿Puedo ir con un amigo?"
                  onChange={(e) => patch(row.id, { question: e.target.value })}
                />
              </label>
              <label>
                Agente
                <textarea
                  className={input + ' mt-1 resize-y bg-emerald-50/40 font-normal'}
                  rows={3}
                  maxLength={1200}
                  value={row.answer}
                  placeholder="Escribe la respuesta ideal…"
                  onChange={(e) => patch(row.id, { answer: e.target.value })}
                />
              </label>
            </div>
          </li>
        ))}
      </ol>
      {!!rows.length && (
        <p className="text-right text-xs text-slate-500">
          {rows.reduce((n, e) => n + Array.from(e.question + e.answer).length, 0)}/8000 caracteres
        </p>
      )}
    </>
  )
}
