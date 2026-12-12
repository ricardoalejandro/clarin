'use client'

import { useEffect, useRef, useState } from 'react'
import { ArrowUp, Bot, Check, FlaskConical, Loader2, LockKeyhole, MessageCircle, RotateCcw, Sparkles } from 'lucide-react'
import { useBotPanelRequest } from './BotAIConnectionRequest'
import { base, ghost, primary, secondary } from './studio'

type Turn = { role: 'user' | 'assistant'; content: string }
type Outcome = { reply: string; detail: string; action: string }
type Props = {
  id?: string; name: string; scope: string; ready: boolean; dirty: boolean; saving: boolean
  connect: () => void; save: () => void
}
const suggestions = ['¿Qué eventos tienen?', 'Quiero inscribirme', 'Lo voy a pensar', 'Prefiero hablar con alguien']
export function BotSimulator({ id, name, scope, ready, dirty, saving, connect, save }: Props) {
  const { busy, request } = useBotPanelRequest(scope)
  const [text, setText] = useState('')
  const [history, setHistory] = useState<Turn[]>([])
  const [outcome, setOutcome] = useState<Outcome>()
  const [error, setError] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const timeline = useRef<HTMLDivElement>(null)
  const stopped = ['opt_out','handoff','review'].includes(outcome?.action || '')
  const blocked = !id || !ready || dirty || !!busy || saving || stopped
  const prompts = ['confirm', 'confirm_profile'].includes(outcome?.action || '') ? ['Sí, confirmo', 'No, gracias'] : suggestions
  useEffect(() => {
    const el = timeline.current
    if (el) el.scrollTop = el.scrollHeight
  }, [history, outcome, error, busy])
  function reset() {
    setHistory([]); setText(''); setError(''); setOutcome(undefined)
    requestAnimationFrame(() => input.current?.focus())
  }
  async function send(message: string) {
    const content = message.trim()
    if (blocked || !content) return
    const turns: Turn[] = [...history, { role: 'user', content }]
    setHistory(turns); setText(''); setError(''); setOutcome(undefined)
    const res = await request<Outcome>('simulate', base + '/' + id + '/simulate', {
      method: 'POST', body: { messages: turns.slice(-12) },
    })
    if (!res) return
    if (!res.success || !res.data?.action) {
      setHistory(history)
      setError(res.error || 'No pudimos obtener una respuesta. Inténtalo otra vez.')
      setText(content)
    } else {
      setOutcome(res.data)
      if (res.data.reply) setHistory([...turns, { role: 'assistant' as const, content: res.data.reply }].slice(-40))
    }
    requestAnimationFrame(() => input.current?.focus())
  }
  const empty = !history.length
  return <aside aria-label="Simulador de WhatsApp" className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm">
    <header className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 px-4 py-3">
      <h2 className="flex items-center gap-2 text-sm font-semibold text-slate-900"><FlaskConical size={17} className="text-emerald-700" />Conversación de prueba</h2>
      <button type="button" disabled={!!busy || (empty && !error && !text)} aria-label="Reiniciar conversación de prueba" title="Reiniciar conversación" onClick={reset} className={ghost}><RotateCcw size={16} /></button>
    </header>
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto bg-slate-50/80" ref={timeline}>
      <div className="flex flex-1 flex-col gap-4 p-4" aria-live="polite">
        {empty && <div className="my-auto flex flex-col items-center gap-3 py-3 text-center">
          <span className="relative grid h-16 w-16 place-items-center rounded-[22px] border border-emerald-100 bg-white text-emerald-700 shadow-sm">
            <Bot size={34} strokeWidth={1.7} />
            <span className="absolute -right-1 -top-1 grid h-6 w-6 place-items-center rounded-full bg-emerald-700 text-white ring-2 ring-slate-50"><Sparkles size={13} /></span>
          </span>
          <div className="min-w-0 space-y-1.5">
            <h3 className="text-lg font-semibold tracking-tight text-slate-900">Prueba como si fueras un contacto</h3>
            <p className="mx-auto max-w-[290px] text-[13px] leading-5 text-slate-600">Verás la respuesta y lo que cambiaría en Clarín. No se enviarán mensajes ni se modificarán contactos.</p>
          </div>
          {ready && id && !dirty && <div className="mt-1 flex flex-wrap justify-center gap-2">
            {prompts.map(prompt => <button type="button" key={prompt} className={secondary + ' text-[13px]'} disabled={blocked} onClick={() => send(prompt)}>
              <MessageCircle size={14} className="text-emerald-700" />{prompt}
            </button>)}
          </div>}
        </div>}
        {history.map((item, i) => <div key={i} className={item.role === 'user' ? 'ml-auto max-w-[88%]' : 'mr-auto max-w-[94%]'}>
          <p className={'mb-1 break-words text-xs font-medium ' + (item.role === 'user' ? 'text-right text-slate-500' : 'text-emerald-700')}>{item.role === 'user' ? 'Tú' : name}</p>
          <p className={'whitespace-pre-wrap break-words rounded-2xl px-3.5 py-2.5 text-sm leading-relaxed shadow-sm ' + (item.role === 'user' ? 'rounded-tr-sm bg-emerald-700 text-white' : 'rounded-tl-sm border border-slate-200 bg-white text-slate-800')}>{item.content}</p>
        </div>)}
        {busy && <span className="flex items-center gap-2 text-sm text-slate-500"><Loader2 size={16} className="motion-safe:animate-spin" />Preparando respuesta…</span>}
        {outcome?.detail && <div className="flex items-start gap-2 rounded-xl border border-emerald-100 bg-emerald-50 p-3 text-[13px] leading-5 text-emerald-900">
          <Check size={16} className="mt-0.5 shrink-0" /><p>{outcome.detail}</p>
        </div>}
        {['confirm', 'confirm_profile'].includes(outcome?.action || '') && <div className="flex flex-wrap justify-end gap-2">{prompts.map(p =>
          <button key={p} type="button" className={secondary} disabled={blocked} onClick={() => send(p)}>{p}</button>)}</div>}
        {error && <div role="alert" className="text-sm text-rose-700">{error}</div>}
      </div>
    </div>
    <div className="space-y-2 border-t border-slate-100 p-3">
      {!ready ? <button type="button" className={secondary + ' w-full'} onClick={connect}><LockKeyhole size={16} />Configurar la conexión de IA</button> :
        !id || dirty ? <button type="button" className={secondary + ' w-full'} onClick={save} disabled={saving}>Guardar para probar</button> :
        stopped ? <button type="button" className={secondary + ' w-full'} onClick={reset}>Iniciar otra prueba</button> :
        <form className="flex items-center gap-2" onSubmit={e => { e.preventDefault(); void send(text) }}>
          <input className="min-h-11 min-w-0 flex-1 rounded-xl border border-slate-200 bg-white px-3 text-sm text-slate-800 outline-none focus:border-emerald-600 focus:ring-2 focus:ring-emerald-100" ref={input} aria-label="Mensaje de prueba" value={text} onChange={e => setText(e.target.value)} maxLength={4096} disabled={blocked} placeholder="Escribe un mensaje de prueba…" />
          <button type="submit" className={primary + ' w-11 shrink-0'} disabled={blocked || !text.trim()} aria-label="Enviar al simulador"><ArrowUp size={18} /></button>
        </form>}
      <p className="text-center text-xs leading-5 text-slate-500">Solo simulación · Las pruebas consumen tokens de IA.</p>
    </div>
  </aside>
}
