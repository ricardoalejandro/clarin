'use client'

import { useState } from 'react'
import {
  BookOpen,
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
  const completesQuestion = !!profile.handoff_prompt?.trim() && !/[?？]/.test(profile.handoff_prompt)
  return (
    <>
      <div className="flex items-start gap-3 rounded-xl border border-emerald-100 bg-emerald-50/70 p-3.5 text-emerald-950">
        <MessagesSquare size={19} aria-hidden className="mt-0.5 shrink-0 text-emerald-700" />
        <div>
          <h3 className="text-sm font-semibold">Siempre pide confirmación</h3>
          <p className="mt-1 text-xs leading-5">
            Si el cliente pide hablar con una persona o el agente necesita ayuda del equipo, primero hará esta pregunta.
            La IA interpreta la respuesta en contexto. Si hay dudas, vuelve a preguntar. Solo pasará el chat si el cliente acepta.
          </p>
        </div>
      </div>
      <div className="space-y-2">
        <TextField
          field="handoff_prompt"
          label="Antes de derivar"
          max={500}
          rows={3}
          value={profile.handoff_prompt || ''}
          hint="Claro. Podemos pasar tu consulta al equipo. La respuesta puede tardar unos minutos. ¿Quieres que te comuniquemos con una persona?"
          onChange={(handoff_prompt) => onChange({ handoff_prompt, handoff_mode: 'confirm' })}
        />
        {completesQuestion && <p className="text-xs leading-5 text-amber-800">
          Al final de tu texto se añadirá «¿Quieres que te comuniquemos con una persona?»
        </p>}
      </div>
      <TextField
        field="handoff_notice"
        label="Cuando acepta"
        max={500}
        rows={3}
        hint="Tu consulta quedó pendiente para el equipo. Una persona te responderá por aquí. Puede tardar unos minutos."
        value={profile.handoff_notice || ''}
        onChange={(handoff_notice) => onChange({ handoff_notice, handoff_mode: 'confirm' })}
      />
      <Note icon={Headphones}>
        Si dejas un campo vacío, se usará el mensaje sugerido. La pregunta vence a los 10 minutos.
        Cuando el cliente acepta, el equipo conserva el control hasta que reanudes el agente desde Chats o Conversaciones.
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
          <li key={row.id} data-design-row={row.id} className="pb-4 pt-1">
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
                  aria-invalid={Array.from(row.question.trim()).length > 600}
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
                  aria-invalid={Array.from(row.answer.trim()).length > 1200}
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
          {rows.reduce((n, e) => n + Array.from(e.question.trim()).length + Array.from(e.answer.trim()).length, 0)}/8000 caracteres
        </p>
      )}
    </>
  )
}
