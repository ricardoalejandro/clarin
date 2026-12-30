'use client'

import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  AlertCircle, BookMarked, Check, CircleCheck, CircleHelp, Loader2, Play, Plus, RefreshCw,
  ShieldCheck, Trash2,
} from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { button, input, primary, quiet, secondary } from './BotFields'
import {
  compareCase, expectations, invalidCase, outcomeLabel,
  type CaseResult, type CaseSeed, type Expectation, type QualityCase,
} from './trialQuality'
import { useQualityCases, type CaseScope } from './useQualityCases'
import type { Result } from './useBotWorkspace'

type Props = CaseScope & {
  agentName: string
  seed?: CaseSeed
  runBlocked: string
  suspendDialog?: boolean
  onPending?: (pending: boolean) => void
  onRun: (question: string) => Promise<Result | undefined>
  onClose: () => void
}
type View = 'list' | 'create' | 'discard' | 'delete'
const titles = {
  list: 'Casos de prueba', create: 'Nuevo caso', discard: '¿Descartar el caso?', delete: '¿Eliminar este caso?',
}

export function QualityCasesDialog(props: Props) {
  return <CaseDialog key={[props.account, props.user, props.bot].join(':')} {...props} />
}

function CaseDialog(props: Props) {
  const { seed, agentName, runBlocked, onRun, onClose, suspended, suspendDialog, onPending } = props
  const { list, pending, failure, request, clearFailure } = useQualityCases(props)
  const [view, setView] = useState<View>(seed ? 'create' : 'list')
  const [origin, setOrigin] = useState(seed)
  const [question, setQuestion] = useState(seed?.question || '')
  const [expected, setExpected] = useState<Expectation>()
  const [removing, setRemoving] = useState<QualityCase>()
  const [running, setRunning] = useState('')
  const [result, setResult] = useState<{ id: string; data?: CaseResult; error?: string }>()
  const [notice, setNotice] = useState('')
  const field = useRef<HTMLTextAreaElement>(null)
  const previousView = useRef(view)
  const cancel = useRef<HTMLButtonElement>(null)
  const previous = useRef('')
  const returnTarget = useRef<HTMLButtonElement>(null)
  const reload = useRef<HTMLButtonElement>(null)
  const add = useRef<HTMLButtonElement>(null)
  const feedback = useRef<HTMLDivElement>(null)
  const checker = useRef<symbol | null>(null)
  const text = question.trim().normalize('NFC')
  const count = Array.from(text).length
  const problem = invalidCase(text, list)
  const busy = pending === 'write' || !!running
  const blocked = !!pending || !!running || !list
  const full = !!list && list.cases.length >= list.limit
  const edited = (view === 'create' || view === 'discard') && (question !== (origin?.question ?? '') || !!expected)

  useLayoutEffect(() => {
    if (!edited || !onPending) return
    onPending(true)
    return () => onPending(false)
  }, [edited, onPending])

  useEffect(() => {
    if (suspended) {
      setRunning('')
      setResult(undefined)
      setNotice('')
    }
    return () => { checker.current = null }
  }, [suspended])

  useLayoutEffect(() => {
    // On open AdminFormDialog records the trigger before moving focus.
    // Only manage changes of view inside the already open dialog.
    if (suspended || previousView.current === view) return
    previousView.current = view
    if (view === 'create') field.current?.focus()
    else if (view === 'list') (returnTarget.current || (add.current?.disabled ? reload.current : add.current))?.focus()
    else cancel.current?.focus()
  }, [view, suspended])

  useEffect(() => {
    if (result) feedback.current?.scrollIntoView?.({ block: 'nearest' })
  }, [result])

  function back() {
    if (busy) return
    if (list) clearFailure()
    setRemoving(undefined)
    setView('list')
  }

  function close() {
    if (view === 'delete') back()
    else if (view === 'discard') setView('create')
    else if (view === 'create' && edited) setView('discard')
    else onClose()
  }

  async function save() {
    if (blocked || !text || problem || !expected) return
    const next = await request({ add: { question: text, expected } })
    if (!next) return
    setView('list')
    setNotice('Caso guardado.')
    previous.current = ''
    setOrigin(undefined)
  }

  async function remove() {
    if (blocked || !removing) return
    const next = await request({ remove: removing.id })
    if (!next) return
    if (result?.id === removing.id) setResult(undefined)
    setRemoving(undefined)
    setNotice('Caso eliminado.')
    setView('list')
  }

  async function run(row: QualityCase) {
    if (checker.current || blocked || runBlocked) return
    const attempt = Symbol()
    checker.current = attempt
    setRunning(row.id)
    setNotice('')
    clearFailure()
    setResult(undefined)
    try {
      const response = await onRun(row.question)
      if (checker.current !== attempt) return
      const data = response && compareCase(row.expected, response.result)
      setResult(data ? { id: row.id, data } : {
        id: row.id, error: response?.trialError || 'No se pudo comparar la respuesta. Revisa el agente antes de repetir la prueba.',
      })
    } catch {
      if (checker.current === attempt) setResult({ id: row.id, error: 'La prueba quedó sin confirmar. No se repetirá automáticamente.' })
    } finally {
      if (checker.current === attempt) {
        setRunning('')
        checker.current = null
      }
    }
  }

  function newCase() {
    setOrigin(undefined)
    previous.current = ''
    setQuestion('')
    setExpected(undefined)
    clearFailure()
    setNotice('')
    setView('create')
  }

  const footer = view === 'list' ? <>
    <div className="mr-auto flex items-center gap-1.5 text-xs text-slate-600">
      <button ref={reload} type="button" aria-label="Actualizar casos" title="Actualizar casos" className={quiet + ' !px-2'}
        disabled={!!pending || busy} onClick={() => { setNotice(''); setResult(undefined); void request() }}>
        <RefreshCw aria-hidden size={15} className={pending === 'read' ? 'motion-safe:animate-spin' : ''} />
      </button>
      {list && <span className="tabular-nums">{list.cases.length} de {list.limit}</span>}
    </div>
    <button ref={add} type="button" className={primary} disabled={blocked || full} onClick={newCase}>
      <Plus size={15} aria-hidden />Nuevo caso
    </button>
  </> : view === 'create' ? <>
    <button type="button" className={quiet} disabled={busy} onClick={() => edited ? setView('discard') : back()}>Cancelar</button>
    <button type="button" className={primary} disabled={blocked || !text || !!problem || !expected} onClick={() => void save()}>
      {busy ? <Loader2 className="motion-safe:animate-spin" size={15} aria-hidden /> : <Check size={15} aria-hidden />}Guardar caso
    </button>
  </> : <>
    <button type="button" ref={cancel} className={quiet} disabled={busy} onClick={close}>
      {view === 'discard' ? 'Seguir editando' : 'Cancelar'}
    </button>
    <button type="button" className={button + ' bg-rose-700 text-white hover:bg-rose-800'}
      disabled={view === 'delete' && (blocked || !list?.cases.some(row => row.id === removing?.id))}
      onClick={() => view === 'discard' ? back() : void remove()}>
      {busy && <Loader2 className="motion-safe:animate-spin" size={15} aria-hidden />}
      {view === 'discard' ? 'Descartar' : 'Eliminar caso'}
    </button>
  </>

  return <AdminFormDialog open={!suspended && !suspendDialog} size="account" icon={view === 'delete' ? Trash2 : BookMarked}
    title={titles[view]} description={<span className="block truncate">{agentName}</span>}
    onClose={close} busy={busy} initialFocusRef={field} bodyClassName="!py-4"
    footer={<div className="flex w-full flex-wrap items-center justify-end gap-2">{footer}</div>}>
    <div className="space-y-3 text-[13px] leading-5 text-slate-700">
      {pending === 'read' && <p role="status" className="flex items-center gap-2 text-slate-500">
        <Loader2 className="motion-safe:animate-spin" size={15} aria-hidden />Cargando casos…
      </p>}
      {failure && view !== 'discard' && <div role="alert" className="flex flex-wrap items-center gap-2 rounded-xl bg-amber-50 px-3 py-2 text-amber-900">
        <p className="min-w-[120px] flex-1">{failure}</p>
        {!list && <button type="button" className={secondary} onClick={() => void request()}>Actualizar lista</button>}
      </div>}
      {view === 'discard' && <p>Perderás la pregunta y la respuesta esperada que editaste. La conversación de prueba se conserva.</p>}
      {view === 'delete' && removing && <>
        <p className="rounded-xl bg-slate-50 px-3 py-2 font-medium [overflow-wrap:anywhere]">{removing.question}</p>
        <p>Se eliminará este caso para todos los administradores de la cuenta. El agente y sus respuestas no cambiarán.</p>
      </>}
      {view === 'create' && <>
        <p className="text-xs leading-4 sm:text-[13px] sm:leading-5">Usa una pregunta ficticia e independiente. Omite nombres, teléfonos, correos y claves.</p>
        <label className="block">
          <span className="mb-1.5 flex justify-between gap-2 font-semibold text-slate-800">
            Pregunta del cliente <span aria-hidden className="text-xs font-normal tabular-nums text-slate-500">{count}/600</span>
          </span>
          <textarea ref={field} rows={3} value={question} className={input + ' min-h-20 resize-y sm:min-h-24'}
            placeholder="¿Necesito un asesor para inscribirme?" disabled={busy} aria-invalid={!!problem}
            onChange={e => { setQuestion(e.target.value); if (list) clearFailure() }} />
        </label>
        {problem && <p role="alert" className="text-xs text-amber-800">{problem}</p>}
        <fieldset disabled={busy}>
          <legend className="font-semibold text-slate-800">¿Qué esperas del agente?</legend>
          {origin && <p className="mt-1 text-xs text-slate-600">En la prueba anterior · {outcomeLabel[origin.observed]}</p>}
          <div className="mt-2 grid grid-cols-2 gap-2">
            {expectations.map(kind => <label key={kind} className={'flex min-h-11 cursor-pointer items-center gap-2 rounded-xl border px-2.5 py-2 text-xs font-medium leading-4 focus-within:ring-2 focus-within:ring-emerald-600 ' +
              (expected === kind ? 'border-emerald-600 bg-emerald-50 text-emerald-900' : 'border-slate-200 hover:bg-slate-50')}>
              <input type="radio" className="h-4 w-4 shrink-0 accent-emerald-700" name="quality-expectation" value={kind}
                checked={expected === kind} onChange={() => setExpected(kind)} />
              {outcomeLabel[kind]}
            </label>)}
          </div>
        </fieldset>
        <p className="flex items-start gap-2 text-xs leading-4 text-slate-600 sm:leading-5">
          <ShieldCheck className="mt-0.5 shrink-0" size={15} aria-hidden />Solo los administradores verán la pregunta y el tipo esperado. Guardar no consume saldo ni entrena al agente.
        </p>
      </>}
      {view === 'list' && list && <>
        {notice && <p role="status" className="flex items-center gap-1.5 text-xs font-medium text-emerald-800"><CircleCheck size={15} aria-hidden />{notice}</p>}
        {!list.cases.length ? <div className="mx-auto max-w-sm py-4 text-center">
          <BookMarked size={28} aria-hidden className="mx-auto text-emerald-700" />
          <h3 className="mt-3 text-sm font-semibold text-slate-900">Guarda una pregunta para volver a probarla</h3>
          <p className="mt-1">Crea un caso o guárdalo desde la conversación de prueba. Podrás comprobar cómo responde el agente después de cada ajuste.</p>
        </div> : <>
          <p>Cada prueba usa una sola pregunta sin historial ni envío a WhatsApp. Compara el tipo de respuesta y puede consumir saldo de OpenAI.</p>
          {runBlocked && <p className="text-xs text-amber-800">{runBlocked}</p>}
          {full && <p className="text-xs text-amber-800">Para añadir otro caso, elimina uno de la lista.</p>}
          <ol className="divide-y divide-slate-100">
            {list.cases.map((row, i) => <li key={row.id} className="py-3">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <div className="min-w-[160px] flex-1">
                  <p className="font-medium text-slate-900 [overflow-wrap:anywhere]">{row.question}</p>
                  <p className="mt-1 text-xs text-slate-600">Esperado · {outcomeLabel[row.expected]}</p>
                </div>
                <div className="ml-auto flex gap-1">
                  <button type="button" className={secondary + ' !px-2.5 !text-xs'} aria-label={'Probar caso ' + (i + 1)}
                    disabled={blocked || !!runBlocked} onClick={() => void run(row)}>
                    {running === row.id ? <Loader2 size={14} aria-hidden className="motion-safe:animate-spin" /> : <Play size={14} aria-hidden />}
                    {running === row.id ? 'Probando…' : 'Probar'}
                  </button>
                  <button type="button" ref={previous.current === row.id ? returnTarget : undefined} aria-label={'Eliminar caso ' + (i + 1)} title="Eliminar caso"
                    className={quiet + ' !px-2 hover:!bg-rose-50 hover:!text-rose-800'} disabled={blocked}
                    onClick={() => { previous.current = row.id; setRemoving(row); setView('delete'); clearFailure(); setNotice('') }}>
                    <Trash2 size={15} aria-hidden />
                  </button>
                </div>
              </div>
              {result?.id === row.id && <div ref={feedback} className="mt-2 scroll-m-3">
                {result.error ? <p role="alert" className="flex items-start gap-2 rounded-xl bg-rose-50 p-3 text-xs leading-5 text-rose-800">
                  <AlertCircle aria-hidden className="mt-0.5 shrink-0" size={15} />{result.error}
                </p> : result.data && <CaseFeedback result={result.data} />}
              </div>}
            </li>)}
          </ol>
        </>}
      </>}
    </div>
  </AdminFormDialog>
}

function CaseFeedback({ result }: { result: CaseResult }) {
  const Icon = result.matches ? CircleCheck : CircleHelp
  return <div role="status" className={'rounded-xl px-3 py-2.5 ' + (result.matches ? 'bg-emerald-50 text-emerald-900' : 'bg-amber-50 text-amber-950')}>
    <p className="flex items-start gap-1.5 text-xs font-semibold leading-5">
      <Icon aria-hidden size={15} className="mt-0.5 shrink-0" />
      {result.matches ? 'Coincide el tipo de respuesta' : 'Resultado distinto'} · {outcomeLabel[result.kind]}
    </p>
    {result.text && <p className="mt-1 whitespace-pre-wrap text-slate-800 [overflow-wrap:anywhere]">{result.text}</p>}
  </div>
}
