'use client'

import { useEffect, useRef, useState } from 'react'
import { AlertCircle, ArrowUp, BotMessageSquare, CircleCheck, FlaskConical, KeyRound, Loader2, LockKeyhole, RotateCcw, UserRoundCheck } from 'lucide-react'
import { Avatar, button, card, primary, quiet } from './BotFields'
import type { Result } from './useBotWorkspace'
import { botModelName, hasAvailableLine, profileComplete, trialFailure, trialHistory, trialQuestions, type Assistant, type Profile, type Snapshot, type TrialTurn } from './botStudio'

type Props = {
  bot?: Assistant
  profile: Profile
  snapshot: Snapshot
  dirty: boolean
  busy: boolean
  sending: boolean
  visible: boolean
  stale: boolean
  onKey: () => void
  onAsk: (question: string, history: ReturnType<typeof trialHistory>) => Promise<Result | undefined>
  onChannel?: () => void
}

export function TrialChat({ bot, profile, snapshot, dirty, busy, sending, visible, stale, onKey, onAsk, onChannel }: Props) {
  const [question, setQuestion] = useState('')
  const [failure, setFailure] = useState('')
  const [turns, setTurns] = useState<(TrialTurn & { local: boolean })[]>([])
  const composer = useRef<HTMLTextAreaElement>(null)
  const refocus = useRef(false)
  const transcript = useRef<HTMLDivElement>(null)
  const { state } = snapshot
  const samples = trialQuestions(profile.topics)
  const lastTurn = turns[turns.length - 1]
  const reason = !snapshot.encryption_ready ? 'Falta habilitar el cifrado de credenciales en el servidor.' :
    !state.configured ? 'Conecta OpenAI para probar tus respuestas.' :
    !profileComplete(profile) ? 'Completa el perfil y los conocimientos.' :
    !bot || dirty ? 'Guarda el borrador antes de probarlo.' :
    state.trials >= snapshot.trial_limit || state.requests >= snapshot.account_limit ? 'Se agotó el cupo diario de pruebas.' : ''

  useEffect(() => {
    if (visible && transcript.current) transcript.current.scrollTop = turns.length || sending ? transcript.current.scrollHeight : 0
  }, [turns, sending, visible])

  useEffect(() => {
    if (!refocus.current || busy) return
    refocus.current = false
    if (visible) composer.current?.focus({ preventScroll: true })
  }, [turns, busy, visible])

  function editQuestion(value: string) {
    setFailure('')
    setQuestion(value)
  }

  function chooseSample(sample: string) {
    editQuestion(sample)
    composer.current?.focus()
  }

  async function submit() {
    if (busy || stale || reason || !question.trim()) return
    setFailure('')
    const result = await onAsk(question.trim(), trialHistory(turns))
    if (!result) return // The workspace owns session, refresh and conflict errors.
    const reply = result.result.reply
    if (!reply || typeof reply.handoff !== 'boolean' || typeof reply.text !== 'string' || (!reply.handoff && !reply.text.trim())) {
      setFailure(result.trialError || trialFailure())
      return
    }
    refocus.current = true
    setTurns(current => [...current.slice(-29), { question: question.trim(), answer: reply.text, handoff: reply.handoff, local: result.result.local === true }])
    setQuestion('')
  }

  return <section aria-label="Prueba privada" className={visible ? card : 'hidden'}>
    <header className="flex shrink-0 items-center gap-2.5 border-b border-slate-100 px-4 py-3">
      <span aria-hidden className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-violet-50 text-violet-700"><FlaskConical size={18} /></span>
      <div className="min-w-0 flex-1">
        <h2 className="text-sm font-semibold text-slate-900">Prueba privada</h2>
        <p className="truncate text-xs text-slate-500">OpenAI · {botModelName(profile.model || snapshot.model)}</p>
      </div>
      <button type="button" title="Reiniciar prueba" aria-label="Reiniciar prueba" className={quiet + ' !px-2'} disabled={busy || (!turns.length && !question)}
        onClick={() => { editQuestion(''); setTurns([]); composer.current?.focus() }}><RotateCcw size={16} /></button>
    </header>
    <div ref={transcript} tabIndex={0} role="log" aria-label="Mensajes de prueba" aria-live="polite" className="wa-chat-bg flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain px-3 py-4 focus-visible:-outline-offset-2 focus-visible:outline-emerald-700">
      <span className="mx-auto inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-white/90 px-2.5 py-1.5 text-[11px] font-medium text-slate-600 shadow-sm">
        <LockKeyhole size={12} aria-hidden /> Sin enviar a WhatsApp
      </span>
      {!turns.length && !sending && <div className="my-auto flex shrink-0 flex-col items-center gap-3 py-6 text-center">
        <div className="grid h-14 w-14 place-items-center rounded-2xl bg-white text-emerald-700 shadow-sm"><BotMessageSquare size={28} strokeWidth={1.7} /></div>
        <div className="max-w-[18rem] px-2">
          <h3 className="text-[15px] font-semibold text-slate-900">Ensaya una conversación</h3>
          <p className="mt-1 text-[13px] leading-5 text-slate-600">Escribe como lo haría un cliente o elige una pregunta de ejemplo.</p>
        </div>
        <div className="mt-1 flex flex-col items-center gap-2">
          {samples.map(sample =>
            <button key={sample} type="button" className={button + ' !min-h-11 rounded-2xl border border-white bg-white/90 text-xs text-slate-700 shadow-sm hover:border-emerald-400 hover:text-emerald-800'}
              onClick={() => chooseSample(sample)}>{sample}</button>)}
        </div>
      </div>}
      {turns.map((turn, i) => <div className="mt-4 flex shrink-0 flex-col gap-2" key={i}>
        <Bubble question>{turn.question}</Bubble>
        {turn.handoff ?
          <div className="self-center rounded-xl bg-white/90 px-3 py-2 text-center text-xs leading-5 text-slate-600 shadow-sm">
            <p className="flex items-center justify-center gap-1.5 font-medium text-slate-800">
              <UserRoundCheck className="shrink-0" size={15} aria-hidden />Derivación simulada al equipo
            </p>
            {turn.local && <p>Sin consumo de OpenAI.</p>}
            {i === turns.length - 1 && !sending && <p>Puedes seguir probando.</p>}
          </div> :
          <div className="flex items-end gap-1.5">
            <Avatar name={bot?.profile.name || ''} small />
            <Bubble>{turn.answer}</Bubble>
          </div>}
      </div>)}
      {lastTurn?.handoff && !busy && !stale && !reason && !question.trim() && lastTurn.question !== samples[0] &&
        <button type="button" className={button + ' mt-3 self-center bg-white text-xs text-emerald-800 hover:bg-emerald-50'}
          onClick={() => chooseSample(samples[0])}>{samples[0]}</button>}
      {sending && <div className="mt-4 flex shrink-0 flex-col items-start gap-2">
        <Bubble question>{question}</Bubble><span className="inline-flex items-center gap-2 rounded-xl bg-white px-3 py-2 text-xs text-slate-600"><Loader2 size={14} className="motion-safe:animate-spin" />Procesando prueba…</span>
      </div>}
    </div>
    <div className="shrink-0 space-y-2.5 border-t border-slate-200 bg-white p-3">
      {failure && !stale && <div role="alert" className="flex items-start gap-2 rounded-xl bg-rose-50 px-3 py-2.5 text-xs leading-5 text-rose-800">
        <AlertCircle size={15} className="mt-0.5 shrink-0" aria-hidden />
        <span className="min-w-0 [overflow-wrap:anywhere]">{failure}</span>
      </div>}
      {reason ? <div className="flex flex-wrap items-center gap-2">
        <p className="min-w-[120px] flex-1 text-xs leading-5 text-slate-600">{reason}</p>
        {!state.configured && snapshot.encryption_ready && <button type="button" className={primary} disabled={busy || stale} onClick={onKey}><KeyRound size={14} />Conectar</button>}
      </div> : onChannel && !stale && !failure && lastTurn?.handoff === false && bot?.tested && !bot.publication?.active &&
        <button type="button" className={button + ' w-full bg-emerald-50 text-xs text-emerald-800 hover:bg-emerald-100'} disabled={busy} onClick={onChannel}><CircleCheck size={15} />{hasAvailableLine(state.lines, bot.id) ? 'Versión probada · Elegir línea' : 'Cómo vincular WhatsApp por QR'}</button>}
      <div className="flex min-w-0 items-end gap-1.5 rounded-2xl border border-slate-200 bg-slate-50 p-1.5 focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-600/10">
        <textarea ref={composer} className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-2 py-1.5 text-sm text-slate-900 outline-none placeholder:text-slate-500" aria-label="Pregunta de prueba" placeholder="Escribe una pregunta…" rows={2}
          disabled={busy} value={question} maxLength={2000} onChange={e => editQuestion(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void submit() } }} />
        <button type="button" className={primary + ' !px-2'} aria-label="Enviar prueba a OpenAI" title={reason || 'Enviar prueba a OpenAI'} disabled={busy || stale || !!reason || !question.trim()} onClick={() => void submit()}>
          {sending ? <Loader2 size={18} className="motion-safe:animate-spin" /> : <ArrowUp size={20} />}
        </button>
      </div>
      <p className="text-center text-[11px] leading-4 text-slate-500">Las consultas consumen saldo de OpenAI. Usa datos ficticios.</p>
    </div>
  </section>
}

function Bubble({ children, question = false }: { children: string; question?: boolean }) {
  return <div className={'min-w-0 max-w-[88%] whitespace-pre-wrap rounded-xl px-3 py-2.5 text-sm leading-[1.45] text-slate-900 shadow-sm [overflow-wrap:anywhere] ' +
    (question ? 'self-end rounded-tr-sm bg-[#d9fdd3]' : 'rounded-bl-sm bg-white')}>{children}</div>
}
