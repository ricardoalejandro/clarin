'use client'

import { renderFormattedText, copyWhatsAppSelection } from '@/lib/whatsappFormat'
import { useEffect, useRef, useState } from 'react'
import { Check, Clock3, Image as Picture, Loader2, Pencil, RefreshCw, Send, Sparkles, Trash2, X } from 'lucide-react'
import { apiBlob } from '@/lib/api'
import { libraryPath } from '@/components/bots/agentImages'
import { botOptions } from '@/components/bots/useBotWorkspace'

export type Suggestion = {
  id: string
  text: string
  expires_at: string
  image_id?: string
  effect?: 'handoff' | 'offer' | 'request'
  editable: boolean
  regenerate: boolean
}
export type SuggestionAction = 'approve' | 'regenerate' | 'discard'
type Props = {
  draft: Suggestion
  account: string
  user: string
  busy: boolean
  compact?: boolean
  onAction: (action: SuggestionAction, text?: string) => void
  onRefresh: () => void
}

const controls = 'inline-flex size-11 shrink-0 items-center justify-center rounded-full text-slate-600 hover:bg-slate-100 disabled:opacity-40 focus-visible:outline-2 focus-visible:outline-emerald-700'
const effectCopy = {
  offer: 'Pedirá permiso para pasar al equipo.',
  handoff: 'Al enviar, el equipo tomará el control.',
  request: 'Se aplicará el paso indicado de la solicitud.',
}

export function AgentSuggestion({ draft, account, user, busy, compact, onAction, onRefresh }: Props) {
  const [editing, setEditing] = useState(false)
  const [text, setText] = useState(draft.text)
  const [image, setImage] = useState('')
  const [imageError, setImageError] = useState(false)
  const [discard, setDiscard] = useState(false)
  const deadline = Date.parse(draft.expires_at)
  const [expired, setExpired] = useState(() => !(deadline > Date.now()))
  const editor = useRef<HTMLTextAreaElement>(null)
  const editButton = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    const timer = window.setTimeout(() => setExpired(true), Math.max(0, deadline - Date.now()))
    return () => window.clearTimeout(timer)
  }, [deadline])
  useEffect(() => {
    if (!draft.image_id || expired) return
    const controller = new AbortController()
    const timer = window.setTimeout(() => { controller.abort(); setImageError(true) }, 12000)
    let src = ''
    void apiBlob(libraryPath + '/' + draft.image_id, {
      signal: controller.signal, headers: botOptions(account, user).headers, authMode: 'passive',
    }).then(response => {
      if (controller.signal.aborted) return
      if (!response.success || !response.blob || !['image/jpeg', 'image/png'].includes(response.blob.type)) {
        setImageError(true)
        return
      }
      src = URL.createObjectURL(response.blob)
      setImage(src)
    }).catch(() => { if (!controller.signal.aborted) setImageError(true) }).finally(() => window.clearTimeout(timer))
    return () => {
      controller.abort()
      window.clearTimeout(timer)
      if (src) URL.revokeObjectURL(src)
    }
  }, [account, user, draft.image_id, expired])
  useEffect(() => {
    if (editing) editor.current?.focus()
    else if (editButton.current?.isConnected && document.activeElement === document.body && text !== draft.text) editButton.current.focus()
  }, [editing])
  const changed = editing && text !== draft.text
  const checked = (action: SuggestionAction) => {
    if (deadline <= Date.now()) { setExpired(true); return }
    if (!busy) onAction(action, action === 'approve' && changed ? text : undefined)
  }
  const overLimit = Array.from(text).length > 1200
  const canSend = !busy && !!text.trim() && !overLimit && (!draft.image_id || !!image || changed)
  const label = changed ? 'Enviar edición' : 'Aprobar y enviar'
  if (expired) return <div role="status" className="mx-2 mb-1 flex items-center justify-between rounded-2xl bg-white px-4 text-xs text-slate-600 shadow-sm">
    La sugerencia venció. No se envió.
    <button type="button" onClick={onRefresh} className="min-h-11 font-medium text-emerald-800">Actualizar</button>
  </div>
  return <section aria-label="Sugerencia del agente" aria-busy={busy}
    className={'mb-1.5 rounded-2xl border border-violet-100 bg-white px-3 pt-2 shadow-sm ' + (compact ? 'mx-1' : 'mx-3')}>
    <div className="flex items-center justify-between gap-2 text-xs">
      <span className="inline-flex items-center gap-1.5 font-semibold text-violet-800"><Sparkles aria-hidden size={15} />Sugerencia</span>
      <span className="inline-flex items-center gap-1 text-slate-500"><Clock3 aria-hidden size={13} />Hasta {new Date(deadline).toLocaleTimeString('es-PE', {hour:'2-digit', minute:'2-digit'})}</span>
    </div>
    <div className="mt-1.5 flex min-w-0 items-start gap-2">
      {draft.image_id && !changed && (image
        ? <img src={image} alt="Imagen que se enviará" className="size-16 shrink-0 rounded-lg bg-slate-50 object-contain" />
        : <span className="flex items-center gap-1 py-2 text-xs text-slate-600"><Picture aria-hidden size={15} />{imageError ? 'Imagen no disponible' : 'Cargando imagen…'}</span>)}
      {editing ? <textarea value={text} ref={editor} aria-label="Editar respuesta sugerida" disabled={busy} rows={3}
        className="max-h-[18dvh] min-w-0 flex-1 resize-none rounded-xl bg-slate-50 px-2 py-1 text-sm leading-5 outline-1 outline-violet-200 focus:outline-violet-500"
        aria-invalid={overLimit} onChange={event => setText(event.target.value)} onKeyDown={event => {
          event.stopPropagation()
          if (event.key === 'Escape' && !event.nativeEvent.isComposing) { setEditing(false); setText(draft.text); editButton.current?.focus() }
        }} />
      : <div onCopy={copyWhatsAppSelection} className="max-h-[min(15dvh,100px)] min-w-0 flex-1 overflow-y-auto overscroll-contain whitespace-pre-wrap text-sm leading-5 text-slate-800 [overflow-wrap:anywhere]">{renderFormattedText(draft.text)}</div>}
    </div>
    {editing && overLimit && <p role="alert" className="mt-1 text-xs text-rose-700">Acorta la respuesta a 1.200 caracteres para enviarla.</p>}
    {(draft.effect || changed) && <p className="mt-1 text-xs text-slate-500">{changed ? 'Se enviará solo el texto editado.' : draft.effect && effectCopy[draft.effect]}</p>}
    {discard ? <div className="flex min-h-11 items-center justify-between gap-1 text-xs">
      <span>¿Descartar esta sugerencia?</span>
      <button type="button" className="min-h-11 px-2 font-medium text-slate-600" disabled={busy} onClick={() => setDiscard(false)}>Cancelar</button>
      <button type="button" className="min-h-11 px-2 font-semibold text-rose-700" disabled={busy} onClick={() => checked('discard')}>Descartar</button>
    </div> : <div className="-ml-2 flex flex-wrap items-center">
      {draft.editable && <button type="button" ref={editButton} disabled={busy} className={controls}
        title={editing ? 'Cancelar edición' : 'Editar sugerencia'} aria-label={editing ? 'Cancelar edición' : 'Editar sugerencia'}
        onClick={() => { setText(draft.text); setEditing(!editing) }}>{editing ? <X size={17} /> : <Pencil size={16} />}</button>}
      {!editing && draft.regenerate && <button type="button" className={controls} disabled={busy}
        aria-label="Regenerar sugerencia" title="Regenerar sugerencia · Consume una consulta" onClick={() => checked('regenerate')}><RefreshCw size={16} /></button>}
      {!editing && <button type="button" disabled={busy} aria-label="Descartar sugerencia" title="Descartar sugerencia" className={controls} onClick={() => setDiscard(true)}><Trash2 size={16} /></button>}
      <button type="button" disabled={!canSend} aria-label={label} className="ml-auto inline-flex min-h-11 items-center text-xs font-semibold text-white disabled:opacity-50" onClick={() => checked('approve')}>
        <span className="inline-flex items-center gap-1.5 rounded-full bg-emerald-700 px-3 py-2 hover:bg-emerald-800">{busy ? <Loader2 size={15} className="motion-safe:animate-spin" /> : changed ? <Send size={15} /> : <Check size={15} />}{compact && !changed ? 'Enviar' : label}</span>
      </button>
    </div>}
  </section>
}
