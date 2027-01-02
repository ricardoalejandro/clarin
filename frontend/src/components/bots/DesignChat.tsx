'use client'

import { useEffect, useRef, useState } from 'react'
import { ArrowUp, Check, ChevronDown, KeyRound, Pencil, RotateCcw, Sparkles, Undo2 } from 'lucide-react'
import { button, card, primary, quiet } from './BotFields'
import {
  botModelName,
  hasKnowledge,
  privateRemaining,
  profileDiffers,
  trialFailure,
  designHistory,
  type Profile,
  type Snapshot,
  type TrialTurn,
} from './botStudio'
import { designInputIssue, type DraftChange, dialogueError, draftChanges, selectedProfile, validProposal } from './designProposal'
import { instructionError, newInstructionId } from './instructions'
import type { Result } from './useBotWorkspace'
import {
  defaultDesignEngine,
  effortName,
  type Decision,
  type DesignAttempt,
  type DesignEngine,
  type DesignResponse,
  type Progress,
} from './designRun'
import { DesignComposer, useDesignScreens } from './DesignComposer'
import { EditChange, editableChange, EnginePanel, ProgressPanel, ReviewReport } from './DesignReview'
import { knowledgeError, requestSelectionError } from './designProfile'
import { designFeedback, type ReviewTarget } from './designFeedback'
import { configureRequests } from './RequestGuide'
import layout from './DesignComposer.module.css'

// New rows may get another UUID on the next proposal. Match those by
// content within the same list. Existing fields retain their stable ID.
function exclusionKey(change: DraftChange) {
  if (change.before !== undefined) return change.id
  const list = change.rule ? 'rule' : change.id.startsWith('entry-') ? 'entry' : 'example'
  return list + ':' + change.after.trim().replace(/\s+/gu, ' ').toLowerCase()
}

type Suggestion = { base: Profile; next: Profile; applied: boolean; partial?: boolean }
type Turn = TrialTurn & { engine?: string; captures?: number; scope?: string }
type Props = {
  profile: Profile
  snapshot: Snapshot
  visible: boolean
  busy: boolean
  stale: boolean
  sending: boolean
  revision?: number
  recoveredRevision?: number
  prompt?: { text: string }
  onReview?: (target: ReviewTarget) => void
  onKey: () => void
  onAsk: (
    profile: Profile,
    question: string,
    history: ReturnType<typeof designHistory>,
    design: DesignAttempt
  ) => Promise<Result | undefined>
  onApply: (profile: Profile) => void
  onPending: (value: boolean) => void
}

export function DesignChat({
  profile,
  snapshot,
  visible,
  busy,
  stale,
  sending,
  revision = 0,
  recoveredRevision,
  prompt,
  onKey,
  onReview,
  onAsk,
  onApply,
  onPending,
}: Props) {
  const [question, setQuestion] = useState('')
  const [turns, setTurns] = useState<Turn[]>([])
  const [decisions, setDecisions] = useState<Decision[]>([])
  const [lastDraft, setLastDraft] = useState<Profile>()
  const [lastRevision, setLastRevision] = useState(revision)
  const [suggestion, setSuggestion] = useState<Suggestion>()
  const [rejected, setRejected] = useState<Set<string>>(() => new Set())
  const [editing, setEditing] = useState<string>()
  const [review, setReview] = useState<{target: ReviewTarget; draft: Profile; revision: number}>()
  const [failure, setFailure] = useState('')
  const [chooseEngine, setChooseEngine] = useState(false)
  const [notice, setNotice] = useState('')
  const [showModels, setShowModels] = useState(false)
  const [engine, setEngine] = useState<DesignEngine>(defaultDesignEngine)
  useEffect(() => { setEngine(defaultDesignEngine) }, [revision])
  const [progress, setProgress] = useState<Progress>()
  const [report, setReport] = useState<DesignResponse>()
  const composer = useRef<HTMLTextAreaElement>(null)
  const task = useRef<AbortController | null>(null)
  const previousPrompt = useRef<Props['prompt']>(undefined)
  const refocus = useRef(false)
  const log = useRef<HTMLDivElement>(null)
  const modelPicker = useRef<HTMLButtonElement>(null)
  const screens = useDesignScreens()
  const { state } = snapshot
  // After saving the very same content, an applied change is still undoable.
  // Pending proposals and clarifications are bound to their original revision.
  // A recovered local copy has no write target. Preserve an unchanged text
  // proposal on that copy only, never a catalogue binding from a deleted bot.
  const sameLocalCopy = revision === 0 && recoveredRevision === lastRevision &&
    !!suggestion && !suggestion.base.voice && !suggestion.next.voice
  const outdated = !!lastDraft && (profileDiffers(lastDraft, profile) ||
    (revision !== lastRevision && !sameLocalCopy && !suggestion?.applied))
  const pending = !!suggestion && !suggestion.applied
  const changes = suggestion ? draftChanges(suggestion.base, suggestion.next) : []
  const ruleCount = changes.filter((change) => change.rule).length
  const excluded = new Set(changes.filter(change => rejected.has(exclusionKey(change))).map(change => change.id))
  const selected = suggestion ? selectedProfile(suggestion.base, suggestion.next, excluded) : profile
  const invalid =
    pending && !outdated && excluded.size && suggestion
      ? instructionError(selected.instructions || []) ||
        knowledgeError(selected) ||
        dialogueError(selected) ||
        requestSelectionError(suggestion.base, suggestion.next, excluded) ||
        (!validProposal({message:'Revisión', profile:selected}, suggestion.base) ? 'Revisa la combinación de cambios seleccionados.' : '')
      : ''
  const reason = !snapshot.encryption_ready
    ? 'El servidor necesita cifrado para usar OpenAI.'
    : !state.configured
      ? 'Conecta la clave de la cuenta para configurar por chat.'
      : !privateRemaining(snapshot)
        ? 'Se agotó el cupo diario de consultas privadas.'
        : designInputIssue(profile)?.message
  const ready =
    !busy &&
    !progress &&
    !stale &&
    !reason &&
    !invalid &&
    !screens.invalid &&
    !editing &&
    Array.from(question).length <= 2000
  const unsaved = pending || !!question.trim() || !!screens.items.length || !!progress
  const engineName = botModelName(engine.model) + ' · ' + effortName[engine.effort]
  const waiting = !!progress || sending

  useEffect(
    () => () => {
      task.current?.abort()
      task.current = null
    },
    []
  )
  useEffect(() => {
    onPending(unsaved)
  }, [onPending, unsaved])
  useEffect(() => {
    if (visible && log.current)
      log.current.scrollTop = showModels
        ? 0
        : sending || turns.length || progress?.status
          ? log.current.scrollHeight
          : 0
  }, [turns, visible, sending, showModels, progress?.status])
  useEffect(() => {
    if (outdated) setEditing(undefined)
  }, [outdated])
  useEffect(() => {
    if (!refocus.current || busy) return
    refocus.current = false
    if (visible) composer.current?.focus({ preventScroll: true })
  }, [turns, busy, visible])
  useEffect(() => {
    if (!prompt || previousPrompt.current === prompt || busy) return
    previousPrompt.current = prompt
    setQuestion((current) =>
      !current.trim() ? prompt.text : current.includes(prompt.text) ? current : current + '\n' + prompt.text
    )
    composer.current?.focus()
  }, [prompt, busy])

  useEffect(() => {
    if (review && (revision !== review.revision || profileDiffers(review.draft, profile))) {
      setReview(undefined)
      setFailure('')
    }
  }, [profile, revision, review])

  function edit(value: string) {
    setFailure('')
    setReview(undefined)
    setChooseEngine(false)
    setNotice('')
    setQuestion(value)
  }

  function clear() {
    setTurns([])
    setDecisions([])
    setLastDraft(undefined)
    setSuggestion(undefined)
    setReport(undefined)
    setEditing(undefined)
    setShowModels(false)
    setRejected(new Set())
    screens.clear()
    edit('')
    composer.current?.focus()
  }

  async function submit(deep = false) {
    if (!ready || task.current || (deep && privateRemaining(snapshot) < 3) || (!question.trim() && !deep)) return
    setFailure('')
    setReview(undefined)
    setChooseEngine(false)
    setNotice('')
    setShowModels(false)
    const input = pending && !outdated ? selected : profile
    const resetHistory = outdated || revision !== lastRevision || excluded.size || suggestion?.partial
    const recent = resetHistory ? [] : turns
    const choices = resetHistory ? [] : decisions
    const ask =
      question.trim() ||
      'Revisa el borrador completo. Contrasta mis instrucciones, el conocimiento y las condiciones de atención. Propón solo mejoras justificadas.'
    const controller = new AbortController()
    task.current = controller
    const files = screens.items.map((row) => row.file)
    setProgress({ status: deep ? 'reviewing' : 'designing' })
    try {
      const result = await onAsk(input, ask, designHistory(recent), {
        engine,
        deep,
        decisions: choices,
        files,
        signal: controller.signal,
        progress: setProgress,
        fileError: (file, message) => screens.mark(file, message, true),
      })
      if (task.current !== controller || !result) return
      const view = result.result
      if (view.status === 'discarded') {
        setNotice('La consulta ya había terminado. Descartamos el resultado. Puede consumir saldo.')
        return
      }
      if (view.status === 'cancelled') {
        setNotice('Consulta cancelada. Conservamos tus indicaciones.' + (view.submitted ? ' Las consultas ya iniciadas pueden consumir saldo.' : ''))
        return
      }
      const proposal = view.proposal
      if (controller.signal.aborted || view.status === 'failed' || !validProposal(proposal, input)) {
        const feedback = designFeedback(view, input)
        const filtered = trialFailure(view.detail ? { success: false, error: view.detail } : undefined)
        setReview(feedback.target ? { target: feedback.target, draft: profile, revision } : undefined)
        const detail =
          result.trialError || (view.status === 'failed' && !view.issue && filtered !== trialFailure() ? filtered : feedback.message)
        const failed =
          deep && view.status === 'failed'
            ? [
                view.rules === 'failed' && 'reglas y excepciones',
                view.scenarios === 'failed' && 'conversaciones de prueba',
              ].filter(Boolean)
            : []
        setFailure(view.failed_phase === 'synthesizing' ? 'No se completó la síntesis. ' + detail :
          failed.length ? 'Revisión incompleta · ' + failed.join(' y ') + '. ' + detail : detail)
        setChooseEngine(!!view.choose_engine)
        return
      }
      if (input !== profile && !validProposal(proposal, profile)) {
        setFailure('No pudimos verificar los cambios frente al borrador original. Conservamos la propuesta anterior.')
        return
      }
      const resolved = choices.map((choice) =>
        choice.scope === proposal.resolved_scope && !choice.answer ? { ...choice, answer: ask } : choice
      )
      if (proposal.clarification_scope) {
        const scope = proposal.clarification_scope
        const open = resolved.findIndex((choice) => choice.scope === scope && !choice.answer)
        const next = { id: newInstructionId(), revision, scope, question: proposal.message, answer: '' }
        if (open >= 0) resolved[open] = next
        else resolved.push(next)
      }
      if (resolved.length > 12)
        setNotice('El chat conserva las 12 aclaraciones más recientes. Aplica las decisiones importantes al borrador.')
      setDecisions(resolved.slice(-12))
      setLastDraft(profile)
      setLastRevision(revision)
      if (outdated || revision !== lastRevision) setRejected(new Set())
      setSuggestion(
        profileDiffers(proposal.profile, profile)
          ? { base: profile, next: proposal.profile, applied: false }
          : undefined
      )
      setReport(
        deep ? { status: view.status, detail: view.detail ? trialFailure({success:false, error:view.detail}) : undefined, findings: view.findings, missing: view.missing } : undefined
      )
      refocus.current = true
      setTurns([
        ...recent.slice(-19),
        {
          question: ask,
          answer: proposal.message,
          handoff: false,
          engine: engineName,
          captures: files.length,
          scope: proposal.clarification_scope,
        },
      ])
      screens.clear()
      setQuestion('')
    } catch {
      if (task.current === controller) setFailure(trialFailure())
    } finally {
      if (task.current === controller) {
        task.current = null
        setProgress(undefined)
      }
    }
  }

  const sample = profile.topics
    ? 'Quiero que explique paso a paso las respuestas complejas y use un tono cálido. Conserva los datos y los límites actuales.'
    : 'Quiero un asistente para mi negocio. Su nombre será '
  const organize =
    'Revisa todas las instrucciones y el perfil. Organiza las pautas de respuesta en reglas individuales, corrige las que se repiten y conserva los datos y los límites de atención.'
  return (
    <section className={visible ? card + ' ' + layout.panel : 'hidden'} aria-label="Configuración por chat">
      <header
        className={'flex shrink-0 items-center gap-1.5 border-b border-slate-100 px-3 py-2 ' + layout.panelHeader}
      >
        <span
          aria-hidden
          className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700"
        >
          <Sparkles size={18} />
        </span>
        <button
          type="button"
          ref={modelPicker}
          aria-expanded={showModels}
          aria-label={'Modelo de diseño · ' + engineName}
          disabled={waiting}
          title={botModelName(engine.model) + ' · ' + engine.effort}
          className="min-h-11 min-w-0 flex-1 rounded-lg px-1 text-left hover:bg-slate-50 focus-visible:outline-emerald-700"
          onClick={() => setShowModels(!showModels)}
        >
          <span className="flex items-center gap-1 text-[13px] font-semibold leading-4 text-slate-900">
            {engineName}
            <ChevronDown className="shrink-0" aria-hidden size={14} />
          </span>
          <span className="mt-1 block text-[11px] leading-4 text-slate-600">
            Responde con {botModelName(profile.model || snapshot.model)}
          </span>
        </button>
        <button
          type="button"
          className={quiet + ' !px-2'}
          aria-label="Reiniciar configuración por chat"
          title="Reiniciar chat sin tocar el borrador"
          disabled={busy || waiting || (!turns.length && !question && !screens.items.length)}
          onClick={clear}
        >
          <RotateCcw size={16} aria-hidden />
        </button>
      </header>
      <div
        ref={log}
        role="group"
        aria-label="Conversación de diseño"
        tabIndex={0}
        className="min-h-0 flex-1 overflow-y-auto overscroll-contain bg-slate-50 px-3 py-3 focus-visible:-outline-offset-2 focus-visible:outline-emerald-700"
      >
        {showModels && (
          <div className="-mx-3 -mt-3 mb-3">
            <EnginePanel
              engine={engine}
              onChange={(next) => {
                setEngine(next)
                if (chooseEngine) {
                  setChooseEngine(false)
                  setFailure('')
                  setNotice('Modelo de diseño cambiado. Envía la consulta cuando quieras.')
                }
              }}
              onClose={() => {
                setShowModels(false)
                modelPicker.current?.focus({ preventScroll: true })
              }}
            />
          </div>
        )}
        {!turns.length && !waiting && !showModels && (
          <div className="mx-auto flex min-h-full max-w-sm flex-col justify-center px-1 py-2">
            <h3 className="text-base font-semibold tracking-tight text-slate-900">
              {profile.topics ? '¿Qué quieres mejorar?' : '¿Cómo quieres que atienda?'}
            </h3>
            <p className="mt-1.5 text-[13px] leading-5 text-slate-600">
              {profile.topics || profile.instructions?.length
                ? 'Revisaré el perfil y las instrucciones. Elige qué cambios aplicar al borrador.'
                : 'Cuéntame qué haces y cómo quieres atender. Podrás revisar cada cambio antes de aplicarlo.'}
            </p>
            <div className="mt-4 grid gap-2">
              {[
                ...(profile.personality || profile.topics || profile.instructions?.length
                  ? [{ title: 'Organizar mis instrucciones', text: organize }]
                  : []),
                { title: 'Recibir solicitudes por chat', text: configureRequests },
                { title: profile.topics ? 'Mejorar el tono y dar más detalle' : 'Ayúdame a empezar', text: sample },
              ].map((item) => (
                <button
                  key={item.title}
                  type="button"
                  className={
                    button +
                    ' !shrink !justify-start border border-slate-200 bg-white !py-2 text-left text-xs text-emerald-800 shadow-sm hover:border-emerald-400'
                  }
                  onClick={() => {
                    edit(item.text)
                    composer.current?.focus()
                  }}
                >
                  {item.title}
                  <ArrowUp aria-hidden size={15} className="ml-auto shrink-0 rotate-45" />
                </button>
              ))}
            </div>
          </div>
        )}
        <div
          role="log"
          aria-label="Mensajes de configuración"
          className="space-y-4 text-[13px] leading-5 text-slate-800 [overflow-wrap:anywhere]"
        >
          {turns.map((turn, index) => (
            <div key={index} className="space-y-2.5">
              <p className="ml-auto w-fit max-w-[92%] whitespace-pre-wrap rounded-2xl rounded-br-sm bg-emerald-100 px-3 py-2.5 text-emerald-950">
                {turn.question}
                {!!turn.captures && (
                  <span className="mt-1 block text-[11px] text-emerald-800">
                    {turn.captures} {turn.captures === 1 ? 'captura analizada' : 'capturas analizadas'}
                  </span>
                )}
              </p>
              <div className="flex items-start gap-2">
                <Sparkles aria-hidden size={15} className="mt-0.5 shrink-0 text-emerald-700" />
                <div className="min-w-0 flex-1">
                  <p className="mb-1 text-[11px] font-semibold text-emerald-800">
                    {turn.engine}
                    {turn.scope && ' · ' + turn.scope}
                  </p>
                  <p className="whitespace-pre-wrap">{turn.answer}</p>
                </div>
              </div>
            </div>
          ))}
          {waiting && progress && <ProgressPanel state={progress} />}
        </div>
        {report && !waiting && <ReviewReport result={report} />}
        {suggestion && !waiting && (
          <div className="mt-4 rounded-xl border border-slate-200 bg-white p-3 shadow-sm">
            {pending && (
              <>
                <details
                  key={turns.length}
                  className="group peer text-xs"
                  onToggle={(event) => {
                    if (!event.currentTarget.open) setEditing(undefined)
                    if (event.currentTarget.open)
                      event.currentTarget.querySelector('summary')?.scrollIntoView?.({ block: 'start' })
                  }}
                >
                  <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 font-semibold text-slate-800">
                    Revisar {changes.length} {changes.length === 1 ? 'cambio' : 'cambios'}
                    <ChevronDown className="shrink-0 group-open:rotate-180" size={15} aria-hidden />
                  </summary>
                  <dl className="mb-3 divide-y divide-slate-100 border-y border-slate-100">
                    {changes.map((change) => {
                      const { id, label, rule, before, after, paused } = change
                      return (
                        <div key={id} className="pb-3">
                          <dt>
                            <label className="flex min-h-11 cursor-pointer flex-wrap items-center gap-2 font-semibold text-slate-800">
                              <input
                                type="checkbox"
                                aria-label={'Incluir ' + label.toLowerCase()}
                                checked={!excluded.has(id)}
                                disabled={busy || stale || !!outdated || !!editing}
                                className="h-4 w-4 shrink-0 accent-emerald-700"
                                onChange={() =>
                                  setRejected((previous) => {
                                    const updated = new Set(previous)
                                    const key = exclusionKey(change)
                                    if (!updated.delete(key)) updated.add(key)
                                    return updated
                                  })
                                }
                              />
                              {label}
                              {rule && (
                                <span className="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-800">
                                  {rule}
                                </span>
                              )}
                              {paused && <span className="text-[11px] font-normal text-slate-500">En pausa</span>}
                            </label>
                          </dt>
                          <dd className="space-y-1.5 whitespace-pre-wrap leading-5 [overflow-wrap:anywhere]">
                            {before && (
                              <p className="text-slate-500">
                                <span className="mr-1.5 font-semibold">Antes</span>
                                {before}
                              </p>
                            )}
                            {editing === id && !outdated ? (
                              <EditChange
                                change={change}
                                base={suggestion.base}
                                proposed={suggestion.next}
                                close={() => setEditing(undefined)}
                                onChange={(next) => {
                                  setEditing(undefined)
                                  setSuggestion(
                                    profileDiffers(suggestion.base, next) ? { ...suggestion, next } : undefined
                                  )
                                }}
                              />
                            ) : (
                              <>
                                <p className={excluded.has(id) ? 'text-slate-500' : 'text-slate-800'}>
                                  <span className="mr-1.5 font-semibold text-emerald-800">Propuesta</span>
                                  {after}
                                </p>
                                {editableChange(change) && !excluded.has(id) && !outdated && (
                                  <button
                                    type="button"
                                    className={quiet + ' !px-1 !text-xs'}
                                    disabled={busy || stale || !!editing}
                                    aria-label={'Editar propuesta de ' + label.toLowerCase()}
                                    onClick={() => setEditing(id)}
                                  >
                                    <Pencil size={13} aria-hidden />
                                    Editar
                                  </button>
                                )}
                              </>
                            )}
                          </dd>
                        </div>
                      )
                    })}
                  </dl>
                </details>
                {outdated ? (
                  <p className="mb-3 text-xs leading-5 text-amber-800">
                    El borrador cambió. Escribe de nuevo para usar la última versión.
                  </p>
                ) : (
                  <p className="mb-3 text-xs leading-5 text-slate-600 peer-open:hidden">
                    {[
                      ...(ruleCount ? [ruleCount === 1 ? '1 instrucción' : ruleCount + ' instrucciones'] : []),
                      ...changes.filter((change) => !change.rule).map((change) => change.label),
                    ].join(' · ')}
                  </p>
                )}
                {!!excluded.size && (
                  <p className="mb-2 text-xs text-slate-600">
                    {changes.length - excluded.size} de {changes.length} seleccionados
                  </p>
                )}
                {invalid && (
                  <p role="alert" className="mb-2 text-xs leading-5 text-amber-800">
                    {invalid}
                  </p>
                )}
                <div className="flex flex-wrap items-center gap-1">
                  <button
                    type="button"
                    className={primary + ' flex-1 !shrink !px-2 !text-xs'}
                    disabled={busy || stale || !!outdated || !!invalid || !!editing || excluded.size === changes.length}
                    onClick={() => {
                      onApply(selected)
                      setLastDraft(selected)
                      setRejected(new Set())
                      setSuggestion({ ...suggestion, next: selected, applied: true, partial: !!excluded.size })
                    }}
                  >
                    Aplicar al borrador
                  </button>
                  <button type="button" disabled={busy} onClick={clear} className={quiet + ' !px-2 !text-xs'}>
                    Descartar
                  </button>
                </div>
              </>
            )}
            {suggestion.applied && (
              <div className="flex flex-wrap items-center gap-1 text-xs">
                <Check size={15} className="text-emerald-700" />
                <span className="min-w-24 flex-1 font-medium text-emerald-800">Cambios aplicados</span>
                {!outdated && (
                  <button
                    type="button"
                    className={quiet + ' !px-2 !text-xs'}
                    disabled={busy || stale}
                    onClick={() => {
                      onApply(suggestion.base)
                      clear()
                    }}
                  >
                    <Undo2 size={13} />
                    Deshacer
                  </button>
                )}
              </div>
            )}
            {suggestion.applied && !outdated && !hasKnowledge(profile) && (
              <p className="mt-1 text-xs leading-5 text-slate-600">
                Falta información verificada. Puedes dármela aquí o añadirla en Conocimiento.
              </p>
            )}
          </div>
        )}
      </div>
      <div
        className={
          'max-h-[72%] shrink-0 space-y-1.5 overflow-y-auto overscroll-contain border-t border-slate-200 bg-white px-3 pb-1.5 pt-2.5 ' +
          layout.controls
        }
      >
        {failure && !stale && (
          <div role="alert" className="rounded-xl bg-rose-50 px-3 py-2 text-xs leading-5 text-rose-800">
            <p>{failure}</p>
            {review && onReview && <button type="button" className="min-h-11 font-semibold underline underline-offset-4"
              onClick={() => onReview(review.target)}>{review.target.label}</button>}
            {chooseEngine && (
              <button
                className={quiet + ' !px-0 !text-xs !text-rose-800 underline'}
                type="button"
                onClick={() => {
                  setShowModels(true)
                  modelPicker.current?.focus({ preventScroll: true })
                }}
              >
                Cambiar el modelo de diseño
              </button>
            )}
          </div>
        )}
        {notice && (
          <p role="status" className="rounded-xl bg-slate-50 px-3 py-2 text-xs leading-5 text-slate-700">
            {notice}
          </p>
        )}
        {reason && (
          <div className="flex flex-wrap items-center gap-2">
            <p className="min-w-24 flex-1 text-xs leading-5 text-slate-600">{reason}</p>
            {!state.configured && snapshot.encryption_ready && (
              <button className={primary} type="button" onClick={onKey} disabled={busy || stale}>
                <KeyRound size={15} />
                Conectar
              </button>
            )}
          </div>
        )}
        <DesignComposer
          composer={composer}
          question={question}
          edit={edit}
          screens={screens}
          disabled={busy || waiting}
          ready={ready && !!question.trim()}
          deepReady={ready}
          remaining={privateRemaining(snapshot)}
          sending={waiting}
          pending={!!turns.length}
          onSubmit={(deep) => void submit(deep)}
          cancel={() => task.current?.abort()}
        />
        {!screens.items.length && (
          <p className="pb-1 text-center text-[11px] leading-4 text-slate-500">
            OpenAI recibe el borrador y tus indicaciones. Consume saldo. Evita claves y datos privados.
          </p>
        )}
      </div>
    </section>
  )
}
