'use client'

import { useEffect, useRef, useState } from 'react'
import { ArrowUp, Check, ChevronDown, KeyRound, Loader2, RotateCcw, Sparkles, Undo2 } from 'lucide-react'
import { button, card, primary, quiet } from './BotFields'
import { botModelName, defaultBotModel, profileDiffers, trialFailure, trialHistory, type Profile, type Snapshot, type TrialTurn } from './botStudio'
import type { Proposal, Result } from './useBotWorkspace'

const labels = {
  name: 'Nombre', tone: 'Tono de voz', personality: 'Personalidad', topics: 'Qué puede responder',
  boundaries: 'Cuándo derivar al equipo', knowledge: 'Información verificada', examples: 'Ejemplos',
}
const tones = { friendly: 'Cercano', professional: 'Profesional', concise: 'Directo' }
const fields = Object.keys(labels) as Array<keyof typeof labels>
type Suggestion = { base: Profile; next: Profile; applied: boolean }
type Props = {
  profile: Profile
  snapshot: Snapshot
  visible: boolean
  busy: boolean
  stale: boolean
  sending: boolean
  onKey: () => void
  onAsk: (profile: Profile, question: string, history: ReturnType<typeof trialHistory>) => Promise<Result | undefined>
  onApply: (profile: Profile) => void
  onPending: (value: boolean) => void
}

function validProposal(proposal: Proposal | undefined, base: Profile): proposal is Proposal {
  const next = proposal?.profile
  return !!next && typeof proposal?.message === 'string' && !!proposal.message.trim() &&
    (base.model || defaultBotModel) === (next.model || defaultBotModel) &&
    Object.hasOwn(tones, next.tone) && Object.keys(next).every(field => field === 'model' || Object.hasOwn(labels, field)) &&
    fields.every(field => typeof next[field] === 'string' && (!base[field].trim() || !!next[field].trim()))
}

export function DesignChat({ profile, snapshot, visible, busy, stale, sending, onKey, onAsk, onApply, onPending }: Props) {
  const [question, setQuestion] = useState('')
  const [turns, setTurns] = useState<TrialTurn[]>([])
  const [suggestion, setSuggestion] = useState<Suggestion>()
  const [failure, setFailure] = useState('')
  const composer = useRef<HTMLTextAreaElement>(null)
  const log = useRef<HTMLDivElement>(null)
  const { state } = snapshot
  const outdated = suggestion && profileDiffers(suggestion.applied ? suggestion.next : suggestion.base, profile)
  const pending = suggestion && !suggestion.applied
  const changed = suggestion ? fields.filter(field => suggestion.base[field] !== suggestion.next[field]) : []
  const reason = !snapshot.encryption_ready ? 'El servidor necesita cifrado para usar OpenAI.' :
    !state.configured ? 'Conecta la clave de la cuenta para configurar por chat.' :
    state.trials >= snapshot.trial_limit || state.requests >= snapshot.account_limit ? 'Se agotó el cupo diario de consultas privadas.' : ''
  const canSend = !busy && !stale && !reason && !!question.trim()
  const unsaved = !!pending || !!question.trim()
  useEffect(() => { onPending(unsaved) }, [onPending, unsaved])
  useEffect(() => {
    if (visible && log.current) log.current.scrollTop = sending || turns.length ? log.current.scrollHeight : 0
  }, [turns, visible, sending, suggestion])

  function edit(value: string) {
    setFailure('')
    setQuestion(value)
  }

  function clear() {
    setTurns([])
    setSuggestion(undefined)
    edit('')
    composer.current?.focus()
  }

  async function submit() {
    if (!canSend) return
    setFailure('')
    // A refinement includes the full pending proposal. If the operator edited
    // the draft, that draft takes precedence over all unaccepted changes.
    const input = pending && !outdated ? suggestion.next : profile
    const recent = outdated ? [] : turns
    const result = await onAsk(input, question.trim(), trialHistory(recent))
    if (!result) return
    const proposal = result.result.proposal
    if (!validProposal(proposal, profile)) {
      setFailure(result.trialError || trialFailure())
      return
    }
    setSuggestion(profileDiffers(proposal.profile, profile) ? { base: profile, next: proposal.profile, applied: false } : undefined)
    setTurns([...recent.slice(-19), { question: question.trim(), answer: proposal.message, handoff: false }])
    setQuestion('')
    requestAnimationFrame(() => { if (composer.current?.offsetWidth) composer.current.focus() })
  }

  const sample = profile.topics
    ? 'Quiero que explique paso a paso las respuestas complejas y use un tono cálido. Conserva los datos y los límites actuales.'
    : 'Quiero un asistente para mi negocio. Su nombre será '
  return <section className={visible ? card : 'hidden'} aria-label="Configuración por chat">
    <header className="flex shrink-0 items-center gap-2.5 border-b border-slate-100 px-4 py-3">
      <span aria-hidden className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-emerald-50 text-emerald-700"><Sparkles size={18} /></span>
      <div className="min-w-0 flex-1">
        <h2 className="text-sm font-semibold text-slate-900">Diseña tu asistente</h2>
        <p className="truncate text-xs text-slate-500">{botModelName(profile.model || snapshot.model)} · Solo borrador</p>
      </div>
      <button type="button" className={quiet + ' !px-2'} aria-label="Reiniciar configuración por chat" title="Reiniciar chat sin tocar el borrador"
        disabled={busy || (!turns.length && !question)} onClick={clear}><RotateCcw size={16} /></button>
    </header>
    <div ref={log} className="min-h-0 flex-1 overflow-y-auto overscroll-contain bg-slate-50 px-3 py-4">
      {!turns.length && !sending && <div className="mx-auto flex min-h-full max-w-sm flex-col justify-center px-1 py-3">
        <div className="mb-4 grid h-12 w-12 place-items-center rounded-2xl border border-emerald-100 bg-white text-emerald-700 shadow-sm"><Sparkles size={23} /></div>
        <h3 className="text-base font-semibold tracking-tight text-slate-900">{profile.topics ? '¿Qué quieres mejorar?' : '¿Cómo quieres que atienda?'}</h3>
        <p className="mt-1.5 text-[13px] leading-5 text-slate-600">Cuéntame qué haces, cómo debe hablar y cuándo prefieres atender tú. Te propondré cambios para que los revises.</p>
        <button type="button" className={button + ' mt-5 !shrink !justify-start border border-slate-200 bg-white !py-3 text-left text-xs text-emerald-800 shadow-sm hover:border-emerald-400'} onClick={() => { edit(sample); composer.current?.focus() }}>
          {profile.topics ? 'Mejorar el tono y dar más detalle' : 'Ayúdame a empezar'}<ArrowUp size={15} className="ml-auto shrink-0 rotate-45" />
        </button>
      </div>}
      <div role="log" aria-label="Mensajes de configuración" className="space-y-4 text-[13px] leading-5 text-slate-800 [overflow-wrap:anywhere]">
        {turns.map((turn, index) => <div key={index} className="space-y-3">
          <p className="ml-auto w-fit max-w-[92%] whitespace-pre-wrap rounded-2xl rounded-br-sm bg-emerald-100 px-3 py-2.5 text-emerald-950">{turn.question}</p>
          <p className="flex items-start gap-2 whitespace-pre-wrap"><Sparkles aria-hidden size={15} className="mt-0.5 shrink-0 text-emerald-700" />{turn.answer}</p>
        </div>)}
        {sending && <div className="space-y-3">
          <p className="ml-auto w-fit max-w-[92%] whitespace-pre-wrap rounded-2xl rounded-br-sm bg-emerald-100 px-3 py-2.5 text-emerald-950">{question}</p>
          <div role="status" className="flex items-center gap-2 text-xs text-emerald-800"><Loader2 className="motion-safe:animate-spin" size={16} />Preparando la propuesta…</div>
        </div>}
      </div>
      {suggestion && !sending && <div className="mt-4 rounded-xl border border-slate-200 bg-white p-3 shadow-sm">
        {pending && <>
          <details key={turns.length} className="group peer text-xs">
            <summary className="flex min-h-11 cursor-pointer list-none items-center justify-between gap-2 font-semibold text-slate-800">
              Revisar {changed.length} {changed.length === 1 ? 'cambio' : 'cambios'}<ChevronDown className="shrink-0 group-open:rotate-180" size={15} aria-hidden />
            </summary>
            <dl className="space-y-3 border-t border-slate-100 py-3">
              {changed.map(key => <div key={key}>
                <dt className="mb-1 font-semibold text-emerald-800">{labels[key]}</dt>
                <dd className="whitespace-pre-wrap leading-5 text-slate-700 [overflow-wrap:anywhere]">{key === 'tone' ? tones[suggestion.next.tone] : suggestion.next[key]}</dd>
              </div>)}
            </dl>
          </details>
          {outdated ? <p className="mb-3 text-xs leading-5 text-amber-800">El borrador cambió. Escribe de nuevo para usar la última versión.</p> :
            <p className="mb-3 text-xs leading-5 text-slate-600 peer-open:hidden max-[460px]:hidden">{changed.map(key => labels[key]).join(' · ')}</p>}
          <div className="flex flex-wrap items-center gap-1">
            <button type="button" className={primary + ' flex-1 !shrink !px-2 !text-xs'} disabled={busy || stale || !!outdated}
              onClick={() => { onApply(suggestion.next); setSuggestion({ ...suggestion, applied: true }) }}>Aplicar al borrador</button>
            <button type="button" disabled={busy} onClick={clear} className={quiet + ' !px-2 !text-xs'}>Descartar</button>
          </div>
        </>}
        {suggestion.applied && <div className="flex flex-wrap items-center gap-1 text-xs">
          <Check size={15} className="text-emerald-700" /><span className="min-w-24 flex-1 font-medium text-emerald-800">Cambios aplicados</span>
          {!outdated && <button type="button" className={quiet + ' !px-2 !text-xs'} disabled={busy || stale} onClick={() => { onApply(suggestion.base); clear() }}><Undo2 size={13} />Deshacer</button>}
        </div>}
        {suggestion.applied && !outdated && !profile.knowledge.trim() &&
          <p className="mt-1 text-xs leading-5 text-slate-600">Falta información verificada. Puedes dármela aquí o añadirla en Conocimiento.</p>}
      </div>}
    </div>
    <div className="shrink-0 space-y-2.5 border-t border-slate-200 bg-white p-3">
      {failure && !stale && <p role="alert" className="rounded-xl bg-rose-50 px-3 py-2 text-xs leading-5 text-rose-800">{failure}</p>}
      {reason && <div className="flex flex-wrap items-center gap-2">
        <p className="min-w-24 flex-1 text-xs leading-5 text-slate-600">{reason}</p>
        {!state.configured && snapshot.encryption_ready && <button className={primary} type="button" onClick={onKey} disabled={busy || stale}><KeyRound size={15} />Conectar</button>}
      </div>}
      <div className="flex min-w-0 items-end gap-1.5 rounded-2xl border border-slate-200 bg-slate-50 p-1.5 focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-600/10">
        <textarea ref={composer} className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-2 py-1.5 text-sm text-slate-900 outline-none placeholder:text-slate-500" rows={2} aria-label="Instrucciones para configurar el asistente"
          placeholder={turns.length ? 'Aclara o ajusta la propuesta…' : 'Describe tu asistente…'} maxLength={2000} value={question} disabled={busy}
          onChange={e => edit(e.target.value)} onKeyDown={e => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void submit() } }} />
        <button className={primary + ' !px-2'} type="button" aria-label="Enviar instrucciones a OpenAI" disabled={!canSend} onClick={() => void submit()}>
          {sending ? <Loader2 size={18} className="motion-safe:animate-spin" /> : <ArrowUp size={20} />}
        </button>
      </div>
      <p className="text-center text-[11px] leading-4 text-slate-500">OpenAI recibe el borrador y tus indicaciones. Consume saldo. Evita claves y datos privados.</p>
    </div>
  </section>
}
