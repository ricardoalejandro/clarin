import { useEffect, useRef, useState } from 'react'
import { Check, Loader2, RefreshCw, Send, Smile } from 'lucide-react'
import type { Chat } from '@/types/chat'
import { bindingRevision } from './chatContinuity'
import { ChatSendQueue, type ManualSend } from './chatSendQueue'
import { liveStatus, type ContactStatus, type StatusOwner } from './contactStatuses'

type Props = { item: ContactStatus; owner: StatusOwner; chat: Chat; onCompose: () => void }
const emoji = ['👏', '😍', '😂', '😮', '🙏', '🎉']
const button = 'inline-flex size-11 shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-white disabled:opacity-40'

// One private composer per slide. The server resolves the opaque handle, so
// the browser never needs the original stanza ID or a copy of its contents.
export function ContactStatusReply({ item, owner, chat, onCompose }: Props) {
  const [text, setText] = useState('')
  const [picker, setPicker] = useState(false)
  const [phase, setPhase] = useState<'idle' | 'sending' | 'failed' | 'uncertain' | 'confirmed'>('idle')
  const [error, setError] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const pending = useRef<ManualSend | null>(null)
  const [queue] = useState(() => new ChatSendQueue((job, state, _message, detail) => {
    if (state === 'sending') setPhase('sending')
    if (state === 'confirmed') {
      pending.current = null
      setText('')
      setPhase('confirmed')
      setError('')
    } else if (state === 'failed' || state === 'uncertain') {
      pending.current = job
      setPhase(state)
      setError(detail || 'No se pudo confirmar la respuesta.')
    } else if (state === 'cancelled') {
      pending.current = null
      setPhase('failed')
      setError('Cambió la sesión. Vuelve a abrir el estado.')
    }
  }))
  useEffect(() => () => queue.cancel(() => true, true), [queue])

  const busy = phase === 'sending'
  const checking = phase === 'uncertain'
  const edit = (value: string) => {
    if (busy || checking) return
    if (pending.current) queue.discard(pending.current.target, pending.current.tempId)
    pending.current = null
    setPhase('idle')
    setError('')
    setText(value)
  }
  const send = () => {
    const body = text.trim()
    if (!body || busy) return
    onCompose()
    setPicker(false)
    if (pending.current) {
      const job = pending.current
      const result = queue.retry(job.target, job.tempId)
      if (result) setPhase('sending')
      return
    }
    if (queue.pending) return
    if (!owner.scope || !owner.sessionScope || !liveStatus(item, Date.now()) || item.chat_id !== chat.id || item.device_id !== chat.device_id) {
      setError('Vuelve a abrir el estado antes de responder.')
      return
    }
    const operationId = crypto.randomUUID()
    const target = {
      scope: owner.scope, accountId: owner.account_id, userId: owner.id, sessionScope: owner.sessionScope,
      chatId: chat.id, deviceId: item.device_id, jid: chat.jid, revision: bindingRevision(chat),
      phone: chat.device_phone || '', senderSession: 0,
    }
    const accepted = queue.enqueueBatch([{
      target, operationId, tempId: 'optimistic-' + operationId, type: 'text', statusReplyId: item.id,
      body: JSON.stringify({ chat_id: target.chatId, device_id: target.deviceId, to: target.jid, client_operation_id: operationId, body }),
    }])
    setError(accepted ? '' : 'Cambió la sesión. Vuelve a abrir el estado.')
  }
  return (
    <form onFocus={onCompose} onSubmit={event => { event.preventDefault(); send() }} className="shrink-0 space-y-1 px-2 py-2">
      {error && <p className="px-3 text-xs text-amber-200" role="alert">{error}</p>}
      {phase === 'confirmed' && <p className="flex items-center gap-1 px-3 text-xs text-emerald-300" role="status"><Check size={15} />Respuesta privada enviada</p>}
      {picker && <div className="flex justify-center" aria-label="Emojis de respuesta" role="group">
        {emoji.map(value => <button key={value} type="button" className={button + ' text-xl hover:bg-white/15'} aria-label={'Insertar ' + value}
          onClick={() => {
            edit(text + value)
            setPicker(false)
            input.current?.focus()
          }} disabled={text.length + value.length > 4096}>{value}</button>)}
      </div>}
      <div className="flex items-center gap-2">
        <div className="flex min-w-0 flex-1 items-center rounded-full bg-white/10 focus-within:ring-1 focus-within:ring-white/60">
          <button type="button" className={button + ' hover:bg-white/15'} aria-label="Emojis de respuesta" aria-expanded={picker} disabled={busy || checking}
            onClick={() => { onCompose(); setPicker(open => !open) }}><Smile size={21} /></button>
          <input ref={input} className="h-11 min-w-0 flex-1 bg-transparent pr-3 text-base text-white outline-none placeholder:text-slate-300"
            aria-label="Responder en privado" placeholder="Responder en privado" value={text} readOnly={busy || checking}
            maxLength={4096} autoComplete="off" onChange={event => { onCompose(); edit(event.target.value) }} />
        </div>
        <button type="submit" aria-label={checking ? 'Comprobar envío' : 'Enviar respuesta privada'} disabled={busy || !text.trim()}
          className={button + ' bg-emerald-600 hover:bg-emerald-500'}>
          {busy ? <Loader2 size={20} className="motion-safe:animate-spin" /> : checking ? <RefreshCw size={20} /> : <Send size={20} />}
        </button>
      </div>
    </form>
  )
}
