'use client'

import { useRef, useState } from 'react'
import { BookOpen, ChevronDown, CircleAlert, CalendarDays, FilePlus2, Pause, Play, Plus, Trash2 } from 'lucide-react'
import { Note, input, primary, quiet, secondary } from './BotFields'
import type { AIKnowledgeEntry, Profile } from './botStudio'
import { knowledgeConflicts, knowledgeError } from './designProfile'
import { newInstructionId } from './instructions'

type Props = { profile: Profile; onChange: (fields: Partial<Profile>) => void; onAgenda?: () => void }
type Undo = { before: Pick<Profile, 'knowledge' | 'knowledge_entries'>; after: AIKnowledgeEntry[] }
const count = (text: string) => Array.from(text).length

export function KnowledgeFields({ profile, onChange, onAgenda }: Props) {
  const [open, setOpen] = useState<string>()
  const [confirm, setConfirm] = useState<string>()
  const [undo, setUndo] = useState<Undo>()
  const [seed] = useState(() => newInstructionId())
  const [editingLegacy, setEditingLegacy] = useState(false)
  const target = useRef<HTMLInputElement>(null)
  const entries = profile.knowledge_entries ?? []
  // A blank profile starts on the same entry editor as an existing one. The
  // empty placeholder never counts against the budget or leaves this view.
  const empty = !entries.length && !profile.knowledge && !editingLegacy
  const rows: AIKnowledgeEntry[] = empty ? [{ id: seed, title: 'Información general', text: '' }] : entries
  const total = entries.reduce((sum, row) => sum + count(row.text), count(profile.knowledge))
  const error = knowledgeError(profile)
  const conflicts = knowledgeConflicts(entries)
  const canAdd = total < 8000 && entries.length < 20 && !error
  const agenda = profile.sessions?.length || profile.articles?.length || profile.event_ids?.length
  const update = (rows: AIKnowledgeEntry[]) => {
    onChange({ knowledge: '', knowledge_entries: rows })
    setConfirm(undefined)
    setUndo(undefined)
  }
  const change = (id: string, fields: Partial<AIKnowledgeEntry>) => {
    if (empty) setOpen(id)
    update(rows.map((row) => (row.id === id ? { ...row, ...fields } : row)))
  }
  const replace = (next: AIKnowledgeEntry[]) => {
    update(next)
    setUndo({ before: { knowledge: profile.knowledge, knowledge_entries: profile.knowledge_entries }, after: next })
    setEditingLegacy(false)
  }
  const add = (title = '') => {
    const id = newInstructionId()
    const next = [...entries, { id, title, text: profile.knowledge }]
    if (profile.knowledge) replace(next)
    else update(next)
    setOpen(id)
    requestAnimationFrame(() => {
      target.current?.focus()
      target.current?.select()
    })
  }
  return (
    <section aria-label="Entradas de conocimiento" className="min-w-0 space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="flex items-center gap-2 font-semibold text-slate-900">
            <BookOpen aria-hidden size={16} className="text-emerald-700" /> Información verificada
          </h3>
          <p className="mt-1 text-xs leading-5 text-slate-500">
            {entries.length > 0 && (
              <>
                {entries.filter((row) => !row.disabled).length} de {entries.length} activas ·{' '}
              </>
            )}
            <span className={total > 8000 ? 'text-rose-700' : 'tabular-nums'}>{total}/8000 caracteres</span>
          </p>
        </div>
        {profile.knowledge ? (
          <button type="button" className={secondary + ' !text-xs'} onClick={() => add('Información anterior')}>
            <FilePlus2 aria-hidden size={15} />
            Convertir en entrada
          </button>
        ) : (
          <button type="button" className={secondary + ' !text-xs'} onClick={() => add()} disabled={!canAdd}>
            <Plus aria-hidden size={15} />
            Añadir entrada
          </button>
        )}
      </div>
      {!entries.length && !empty && (
        <>
          <p className="text-xs leading-5 text-slate-600">
            <strong>Información anterior</strong> · Puedes conservar este texto o convertirlo en una entrada para añadir
            otras sin perder su contenido.
          </p>
          <textarea
            data-design-field="knowledge"
            aria-label="Información verificada"
            className={input + ' min-h-24 resize-y'}
            rows={5}
            placeholder="Escribe información confirmada."
            value={profile.knowledge}
            onChange={(event) => {
              setEditingLegacy(true)
              setUndo(undefined)
              onChange({ knowledge: event.target.value })
            }}
          />
        </>
      )}
      {empty && (
        <div className="flex flex-wrap gap-1.5">
          {['Ubicación', 'Horarios', 'Precios'].map((title) => (
            <button
              type="button"
              key={title}
              className={quiet + ' !rounded-full !bg-slate-50 !text-xs hover:!bg-emerald-50 hover:!text-emerald-800'}
              onClick={() => add(title)}
            >
              <Plus size={13} aria-hidden />
              {title}
            </button>
          ))}
        </div>
      )}
      {rows.length > 0 && (
        <div
          className="divide-y divide-slate-100 rounded-xl border border-slate-200"
          role="list"
          aria-label="Información por tema"
        >
          {rows.map((row, i) => {
            const expanded = open === row.id || (!open && (!row.title.trim() || !row.text.trim()))
            const heading = row.title.trim() || 'Nueva entrada'
            return (
              <div key={row.id} data-design-row={row.id} role="listitem" className="min-w-0 p-2">
                <div className={empty ? 'hidden' : 'flex items-center gap-1'}>
                  <button
                    type="button"
                    className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg px-1 text-left hover:bg-slate-50 focus-visible:outline-emerald-600"
                    aria-expanded={expanded}
                    aria-label={'Editar entrada ' + (i + 1) + ' · ' + heading}
                    onClick={() => {
                      setOpen(expanded ? undefined : row.id)
                      setConfirm(undefined)
                    }}
                  >
                    <ChevronDown
                      className={
                        'shrink-0 text-slate-500 motion-safe:transition-transform ' + (expanded ? '' : '-rotate-90')
                      }
                      size={15}
                      aria-hidden
                    />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-semibold text-slate-900">
                        {i + 1}. {heading}
                      </span>
                      <span className="block truncate text-xs text-slate-500">
                        {row.disabled && 'En pausa · '}
                        {expanded ? count(row.text) + ' caracteres' : row.text || 'Completa el contenido'}
                      </span>
                    </span>
                  </button>
                  <button
                    className={quiet + ' !px-1'}
                    type="button"
                    aria-label={(row.disabled ? 'Reanudar ' : 'Pausar ') + heading}
                    title={row.disabled ? 'Reanudar esta entrada' : 'Pausar esta entrada'}
                    onClick={() => change(row.id, { disabled: !row.disabled })}
                  >
                    {row.disabled ? (
                      <Play aria-hidden size={16} className="text-emerald-700" />
                    ) : (
                      <Pause aria-hidden size={16} />
                    )}
                  </button>
                </div>
                {expanded && (
                  <div className="space-y-2.5 px-1 pb-1 pt-2">
                    <label className="block space-y-1 text-xs font-semibold text-slate-700">
                      <span>Título</span>
                      <input
                        ref={open === row.id ? target : undefined}
                        className={input + ' min-h-11 font-normal'}
                        value={row.title}
                        placeholder="Ej. Horarios de atención"
                        onChange={(event) => change(row.id, { title: event.target.value })}
                      />
                    </label>
                    <label className="block space-y-1 text-xs font-semibold text-slate-700">
                      <span>Contenido</span>
                      <textarea
                        rows={5}
                        value={row.text}
                        aria-label={row.id === seed ? 'Información verificada' : undefined}
                        className={input + ' min-h-24 resize-y font-normal'}
                        onChange={(event) => change(row.id, { text: event.target.value })}
                        placeholder="Ej. Abrimos de lunes a viernes de 9 a 18 h."
                      />
                    </label>
                    {confirm === row.id ? (
                      <div
                        role="group"
                        aria-label="Confirmar eliminación"
                        className="rounded-lg bg-rose-50 px-3 py-2 text-xs text-rose-900"
                      >
                        <p>
                          {entries.length === 1
                            ? 'Es la última entrada. Si la eliminas, el borrador quedará sin información verificada.'
                            : 'Se quitará esta entrada del borrador.'}
                        </p>
                        <div className="mt-1 flex flex-wrap justify-end gap-1">
                          <button className={quiet + ' !text-xs'} type="button" onClick={() => setConfirm(undefined)}>
                            Cancelar
                          </button>
                          <button
                            type="button"
                            className={primary + ' !bg-rose-700 !text-xs'}
                            onClick={() => {
                              replace(entries.filter((e) => e.id !== row.id))
                              setOpen(undefined)
                            }}
                          >
                            Confirmar eliminación
                          </button>
                        </div>
                      </div>
                    ) : (
                      !empty && (
                        <div className="flex items-center justify-between">
                          <button
                            className={quiet + ' !px-2 !text-xs hover:!text-rose-700'}
                            type="button"
                            onClick={() => setConfirm(row.id)}
                          >
                            <Trash2 aria-hidden size={14} />
                            Eliminar
                          </button>
                          <button
                            className={quiet + ' !text-xs !text-emerald-800'}
                            type="button"
                            disabled={!row.title.trim() || !row.text.trim()}
                            onClick={() => setOpen(undefined)}
                          >
                            Listo
                          </button>
                        </div>
                      )
                    )}
                  </div>
                )}
              </div>
            )
          })}
        </div>
      )}
      {undo && undo.after === entries && (
        <button
          className={quiet + ' !text-xs !text-emerald-800'}
          type="button"
          onClick={() => {
            onChange(undo.before)
            setUndo(undefined)
            setOpen(undefined)
          }}
        >
          Deshacer {undo.before.knowledge ? 'conversión' : 'eliminación'}
        </button>
      )}
      {error && (
        <p role="alert" className="text-xs leading-5 text-rose-700">
          {error}
        </p>
      )}
      {conflicts.map((rows) => (
        <Note key={rows[0].id} icon={CircleAlert} warn>
          Hay contenido distinto para «{rows[0].title}» en las entradas{' '}
          {rows.map((row) => entries.indexOf(row) + 1).join(' y ')}. Comprueba cuál está vigente o pausa una.
        </Note>
      ))}
      {profile.voice && !agenda && (
        <Note icon={CalendarDays}>
          <strong>Añade los eventos de tu filial</strong>
          <p>
            En Agenda puedes indicar la actividad, sus fechas, horarios, sede y condiciones para que el agente consulte
            la información vigente.
          </p>
          {onAgenda && (
            <button type="button" className={quiet + ' !px-0 !text-xs !text-emerald-800'} onClick={onAgenda}>
              Abrir Agenda
            </button>
          )}
        </Note>
      )}
      <p className="text-xs leading-5 text-slate-500">
        OpenAI recibe la información activa al responder. Evita claves y datos privados. Usa Agenda para fechas y
        actividades.
      </p>
    </section>
  )
}
