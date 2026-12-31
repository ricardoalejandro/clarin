'use client'

import { useEffect, useRef, useState } from 'react'
import { AlertCircle, ArrowUp, BookmarkPlus, BookMarked, BotMessageSquare, CircleCheck, FlaskConical, KeyRound, Loader2, LockKeyhole, RotateCcw, UserRoundCheck } from 'lucide-react'
import {useAgentImages} from './agentImages'
import {ImageThumb} from './AgentImageLibrary'
import { Avatar, button, card, primary, quiet } from './BotFields'
import { QualityCasesDialog } from './QualityCasesDialog'
import { isExpectation, isOutcome, outcomeLabel, type CaseSeed, type Outcome } from './trialQuality'
import type { CaseScope } from './useQualityCases'
import type { Result } from './useBotWorkspace'
import { nextTrialExample, TrialIdentity, TrialParticipants, type TrialParticipant, type TrialPhone } from './TrialParticipants'
import { effectiveRequestPolicy, botModelName, hasAvailableLine, privateRemaining, profileComplete, trialFailure, trialHistory, trialQuestions, type Assistant, type Profile, type Snapshot, type TrialTurn } from './botStudio'

const confirmationWindow = 10 * 60 * 1000

type Props = {
  account?:string
  user?:string
  bot?: Assistant
  profile: Profile
  snapshot: Snapshot
  dirty: boolean
  busy: boolean
  sending: boolean
  visible: boolean
  stale: boolean
  onKey: () => void
  onAccessFailure?: CaseScope['onAccessFailure']
  onCasePending?: (pending: boolean) => void
  suspendDialog?: boolean
  example?: { question: string }
  onExampleUsed?: () => void
  onAsk: (question: string, history: ReturnType<typeof trialHistory>, context?: {conversation_token?:string; phone_state?:TrialPhone; quality_case?:boolean; awaiting_confirmation?:boolean; confirmation_token?:string; knowledge_version?:string}) => Promise<Result | undefined>
  onChannel?: () => void
}

export function TrialChat({ account='', user='', bot, profile, snapshot, dirty, busy, sending: testing, visible, stale, onKey, onAccessFailure, onCasePending, suspendDialog, onAsk, onChannel, example, onExampleUsed }: Props) {
  const [question, setQuestion] = useState('')
  const [failure, setFailure] = useState('')
  const [phone, setPhone] = useState<TrialPhone>('present')
  const requestPolicy = effectiveRequestPolicy(profile)
  const collects = !!requestPolicy
  const [turns, setTurns] = useState<(TrialTurn & { token?: string; participants?: TrialParticipant[]; local: boolean; at: number; outcome?: Outcome })[]>([])
  const [cases, setCases] = useState<{ seed?: CaseSeed }>()
  const hasCases = !!bot && !!account && !!user && !!onAccessFailure
  // A standalone check never adds a turn or changes the current draft, scroll or pending consent.
  const sending = testing && !cases
  useEffect(() => { if (!hasCases) setCases(undefined) }, [hasCases])
  const library=useAgentImages({account,user},!!account&&!!user&&turns.some(turn=>!!turn.image_id))
  const composer = useRef<HTMLTextAreaElement>(null)
  const refocus = useRef(false)
  const transcript = useRef<HTMLDivElement>(null)
  const { state } = snapshot
  const samples = collects ? ['¿Cómo puedo participar?', 'Quiero registrarme', 'Quiero hablar con un asesor'] : trialQuestions(profile.topics)
  const lastTurn = turns[turns.length - 1]
  const exampleStep = lastTurn?.participants && lastTurn.exclude_from_history && !lastTurn.handoff &&
    !lastTurn.awaiting_confirmation && !lastTurn.handoff_reason && Date.now() - lastTurn.at < 30 * 60 * 1000
    ? nextTrialExample(lastTurn.participants, requestPolicy) : undefined
  useEffect(() => {
    if (!lastTurn?.awaiting_confirmation || !lastTurn.confirmation_token) return
    const timer = window.setTimeout(() => {
      setTurns(current => current.map(turn => turn === lastTurn ? { ...turn, confirmation_token: undefined } : turn))
    }, Math.max(0, lastTurn.at + confirmationWindow - Date.now()))
    return () => window.clearTimeout(timer)
  }, [lastTurn])
  const remaining = privateRemaining(snapshot)
  const reason = !snapshot.encryption_ready ? 'Falta habilitar el cifrado de credenciales en el servidor.' :
    !state.configured ? 'Conecta OpenAI para probar tus respuestas.' :
    !profileComplete(profile) ? 'Completa el perfil y los conocimientos.' :
    !bot || dirty ? 'Guarda el borrador antes de probarlo.' :
    !remaining ? 'Se agotó el cupo diario de pruebas.' : ''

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

  useEffect(() => {
    if (!example || !visible) return
    if (!question.trim() || question === example.question) editQuestion(example.question)
    else setFailure('Conservamos tu pregunta sin enviar. Deja el campo vacío para preparar otro ejemplo.')
    onExampleUsed?.()
  }, [example, visible, question, onExampleUsed])

  function chooseSample(sample: string) {
    editQuestion(sample)
    composer.current?.focus()
  }

  async function submit() {
    if (busy || stale || reason || !question.trim() || cases) return
    setFailure('')
    // Never reintroduce turns from an older agenda after the server has
    // invalidated the first request following a date or event change.
    const different = turns.map(turn => (turn.knowledge_version || '') !== (lastTurn?.knowledge_version || '')).lastIndexOf(true)
    const recent = turns.slice(different+1).filter(turn => Date.now()-turn.at < 30*60*1000)
    const pending = lastTurn?.awaiting_confirmation && lastTurn.confirmation_token && Date.now()-lastTurn.at < confirmationWindow
    const context = { ...(collects ? { phone_state: phone } : {}), ...(lastTurn?.token && Date.now() - lastTurn.at < 30 * 60 * 1000 ? { conversation_token: lastTurn.token } : {}), ...(pending ? { awaiting_confirmation:true, confirmation_token:lastTurn.confirmation_token } : {}), ...(lastTurn?.knowledge_version ? {knowledge_version:lastTurn.knowledge_version} : {}) }
    const result = Object.keys(context).length ?
      await onAsk(question.trim(), trialHistory(recent),context) : await onAsk(question.trim(), trialHistory(recent))
    if (!result) return // The workspace owns session, refresh and conflict errors.
    const reply = result.result.reply
    if (!reply || typeof reply.handoff !== 'boolean' || typeof reply.text !== 'string' || (!reply.handoff && !reply.text.trim())) {
      setFailure(result.trialError || trialFailure())
      return
    }
    refocus.current = true
    setTurns(current => [...current.slice(-29).map(turn => ({...turn, token: undefined, participants: undefined})), { exclude_from_history: result.result.exclude_from_history, token: result.result.conversation_token, participants: result.result.simulated_requests, question: question.trim(), answer: reply.text, handoff: reply.handoff, image_id: reply.image_id,
      outcome: isOutcome(result.result.outcome) ? result.result.outcome : undefined,
      at: Date.now(), awaiting_confirmation: reply.awaiting_confirmation, confirmation_token:result.result.confirmation_token, handoff_reason: reply.handoff_reason, knowledge_version:result.result.knowledge_version ?? (result.result.local ? lastTurn?.knowledge_version : undefined), local: result.result.local === true }])
    setQuestion('')
  }

  return <section aria-label="Prueba privada" className={visible ? card + ' [container-type:inline-size]' : 'hidden'}>
    <header className="flex shrink-0 items-center gap-1 border-b border-slate-100 px-3 py-2.5">
      <span aria-hidden className="mr-1.5 hidden h-9 w-9 shrink-0 place-items-center rounded-xl bg-violet-50 text-violet-700 [@container(min-width:344px)]:grid"><FlaskConical size={18} /></span>
      <div className="min-w-0 flex-1">
        <h2 className="text-sm font-semibold text-slate-900">Prueba privada</h2>
        <p className="truncate text-xs text-slate-500">OpenAI · {botModelName(profile.model || snapshot.model)}</p>
      </div>
      {hasCases && <button type="button" className={button + ' !gap-1.5 bg-emerald-50 !px-2.5 !text-xs text-emerald-800 hover:bg-emerald-100'}
        aria-label="Casos de prueba" title="Casos de prueba" disabled={busy || stale} onClick={() => setCases({})}>
        <BookMarked size={15} aria-hidden />Casos
      </button>}
      <button type="button" title="Reiniciar prueba" aria-label="Reiniciar prueba" className={quiet + ' !px-2'} disabled={busy || (!turns.length && !question)}
        onClick={() => { editQuestion(''); setTurns([]); composer.current?.focus() }}><RotateCcw size={16} /></button>
    </header>
    <div ref={transcript} tabIndex={0} role="log" aria-label="Mensajes de prueba" aria-live="polite" className="wa-chat-bg flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-contain px-3 py-4 focus-visible:-outline-offset-2 focus-visible:outline-emerald-700">
      <span className="mx-auto inline-flex shrink-0 items-center gap-1.5 rounded-lg bg-white/90 px-2.5 py-1.5 text-[11px] font-medium text-slate-600 shadow-sm">
        <LockKeyhole size={12} aria-hidden /> Sin enviar a WhatsApp
      </span>
      {!turns.length && !sending && <div className={'my-auto flex shrink-0 flex-col items-center text-center ' + (collects ? 'gap-2.5 py-3' : 'gap-3 py-6')}>
        {!collects && <div className="grid h-14 w-14 place-items-center rounded-2xl bg-white text-emerald-700 shadow-sm"><BotMessageSquare size={28} strokeWidth={1.7} /></div>}
        <div className="max-w-[18rem] px-2">
          <h3 className="text-[15px] font-semibold text-slate-900">Ensaya una conversación</h3>
          {!collects && <p className="mt-1 text-[13px] leading-5 text-slate-600">Escribe como lo haría un cliente o elige una pregunta de ejemplo.</p>}
        </div>
        {collects && <TrialIdentity value={phone} busy={busy} onChange={setPhone} />}
        <div className={'mt-1 flex items-center justify-center gap-2 ' + (collects ? 'flex-wrap' : 'flex-col')}>
          {samples.map(sample =>
            <button key={sample} type="button" className={button + ' !min-h-11 rounded-2xl border border-white bg-white/90 text-xs text-slate-700 shadow-sm hover:border-emerald-400 hover:text-emerald-800'}
              onClick={() => chooseSample(sample)}>{sample}</button>)}
        </div>
      </div>}
      {turns.map((turn, i) => <div className="mt-4 flex shrink-0 flex-col gap-2" key={i}>
        <Bubble question>{turn.question}</Bubble>
        {turn.answer && <div className="flex items-end gap-1.5">
          <Avatar name={profile.name} avatar={profile.avatar} small />
          <Bubble>{turn.image_id && (() => {
             const image=library.images.find(row=>row.id===turn.image_id)
             return image ? <ImageThumb account={account} user={user} image={image} large latest={visible && i === turns.length - 1} /> :
               <span className="mb-1 block text-xs text-slate-500">{library.error || 'Imagen adjunta'}</span>
          })()}{turn.answer}</Bubble>
        </div>}
        {!!turn.participants?.length && i === turns.length - 1 && <TrialParticipants rows={turn.participants} />}
        {i === turns.length - 1 && exampleStep && !busy && !stale && !reason && !question && (
          exampleStep.text ? <button type="button" className={button + ' mx-auto min-h-11 rounded-full border border-emerald-100 bg-white !text-xs text-emerald-800 shadow-sm hover:bg-emerald-50'}
            onClick={() => chooseSample(exampleStep.text!)}><FlaskConical size={15} aria-hidden />{exampleStep.label}</button> :
            <p className="mx-auto max-w-sm rounded-xl bg-white/90 px-3 py-2 text-xs leading-5 text-slate-700">{exampleStep.note}</p>
        )}
        {turn.outcome && hasCases && <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-xs leading-4 text-slate-700 [@container(min-width:344px)]:ml-10">
          <span className="rounded-lg bg-white/85 px-2 py-1">{outcomeLabel[turn.outcome]}</span>
          {isExpectation(turn.outcome) && <button type="button" title="Guardar esta pregunta como caso de prueba"
            className={button + ' !min-w-0 !gap-1.5 !px-2 !text-xs text-emerald-900 hover:bg-white/80'}
            disabled={busy || stale} onClick={() => {
              if (isExpectation(turn.outcome)) setCases({ seed: { question: turn.question, observed: turn.outcome } })
            }}>
            <BookmarkPlus size={15} aria-hidden />Guardar caso
          </button>}
        </div>}
        {turn.awaiting_confirmation && i === turns.length - 1 && !busy && !turn.confirmation_token &&
          <p className="self-center rounded-xl bg-white/90 px-3 py-2 text-xs text-slate-700">El pase ya no está pendiente. Puedes volver a pedirlo.</p>}
        {turn.awaiting_confirmation && turn.confirmation_token && i === turns.length - 1 && !busy && !question && !reason && !stale && <div className="flex justify-end gap-2">
          {['Sí, por favor','No, gracias'].map(text=><button type="button" key={text} className={button+' bg-white text-xs text-emerald-800 shadow-sm'} onClick={()=>chooseSample(text)}>{text}</button>)}
        </div>}
        {turn.handoff && turn.outcome !== 'opt_out' &&
          <div className="self-center rounded-xl bg-white/90 px-3 py-2 text-center text-xs leading-5 text-slate-600 shadow-sm">
            <p className="flex items-center justify-center gap-1.5 font-medium text-slate-800">
              <UserRoundCheck className="shrink-0" size={15} aria-hidden />Derivación simulada al equipo
            </p>
            {turn.local && <p>Sin consumo de OpenAI.</p>}
            {i === turns.length - 1 && !sending && <p>Puedes seguir probando.</p>}
            {turn.handoff_reason && <p>{turn.handoff_reason==='policy'?'Por los límites de atención':turn.handoff_reason==='accepted'?'El cliente aceptó el pase.':turn.handoff_reason==='requested'?'Pedido de atención humana':'Pausa de protección'}</p>}
          </div>}
      </div>)}
      {lastTurn?.handoff && !busy && !stale && !reason && !question.trim() && lastTurn.question !== samples[0] &&
        <button type="button" className={button + ' mt-3 self-center bg-white text-xs text-emerald-800 hover:bg-emerald-50'}
          onClick={() => chooseSample(samples[0])}>{samples[0]}</button>}
      {sending && <div className="mt-4 flex shrink-0 flex-col items-start gap-2">
        <Bubble question>{question}</Bubble><span role="status" aria-label="Escribiendo" className="inline-flex h-8 items-center gap-1 rounded-2xl rounded-bl-sm bg-white px-3 text-emerald-700 shadow-sm">
          {[0,1,2].map(n=><span aria-hidden key={n} className="h-1.5 w-1.5 rounded-full bg-current motion-safe:animate-bounce" style={{animationDelay:n*135+'ms',animationDuration:'850ms'}} />)}
        </span>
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
      </div> : onChannel && !stale && !failure && lastTurn?.handoff === false && !lastTurn.awaiting_confirmation && !lastTurn.handoff_reason && bot?.tested && !bot.publication?.active &&
        <button type="button" className={button + ' w-full bg-emerald-50 text-xs text-emerald-800 hover:bg-emerald-100'} disabled={busy} onClick={onChannel}><CircleCheck size={15} />{hasAvailableLine(state.lines, bot.id) ? 'Prueba completada · Elegir línea' : 'Cómo vincular WhatsApp por QR'}</button>}
      <div className="flex min-w-0 items-end gap-1.5 rounded-2xl border border-slate-200 bg-slate-50 p-1.5 focus-within:border-emerald-600 focus-within:ring-2 focus-within:ring-emerald-600/10">
        <textarea ref={composer} className="min-h-11 min-w-0 flex-1 resize-none bg-transparent px-2 py-1.5 text-sm text-slate-900 outline-none placeholder:text-slate-500" aria-label="Pregunta de prueba" placeholder="Escribe una pregunta…" rows={2}
          disabled={busy} value={question} maxLength={2000} onChange={e => editQuestion(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) { e.preventDefault(); void submit() } }} />
        <button type="button" className={primary + ' !px-2'} aria-label="Enviar prueba a OpenAI" title={reason || 'Enviar prueba a OpenAI'} disabled={busy || stale || !!reason || !question.trim()} onClick={() => void submit()}>
          {sending ? <Loader2 size={18} className="motion-safe:animate-spin" /> : <ArrowUp size={20} />}
        </button>
      </div>
      <div className="text-center text-[11px] leading-4 text-slate-500">
        {state.configured && remaining > 0 && <p className="font-medium tabular-nums text-slate-700" title={'Pruebas, configuración por chat y lectura de imágenes. Máximo ' + (snapshot.limits?.private_minute ?? 5) + ' por minuto.'}>
          {remaining === 1 ? 'Queda 1 consulta privada hoy' : `Quedan ${remaining} consultas privadas hoy`} · Cupo compartido
        </p>}
        <p>Las consultas consumen saldo de OpenAI. Usa datos ficticios.</p>
      </div>
    </div>
    {cases && hasCases && <QualityCasesDialog suspended={stale} account={account} user={user} bot={bot.id}
      onPending={onCasePending} suspendDialog={suspendDialog}
      seed={cases.seed} agentName={bot.profile.name} runBlocked={reason} onAccessFailure={onAccessFailure}
      onClose={() => setCases(undefined)} onRun={question => onAsk(question, [], { quality_case: true })} />}
  </section>
}

function Bubble({ children, question = false }: { children: React.ReactNode; question?: boolean }) {
  return <div className={'min-w-0 max-w-[88%] whitespace-pre-wrap rounded-xl px-3 py-2.5 text-sm leading-[1.45] text-slate-900 shadow-sm [overflow-wrap:anywhere] ' +
    (question ? 'self-end rounded-tr-sm bg-[#d9fdd3]' : 'rounded-bl-sm bg-white')}>{children}</div>
}
