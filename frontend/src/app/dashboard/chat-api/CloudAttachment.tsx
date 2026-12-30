'use client'

import { useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { AlertCircle, Loader2, Paperclip, RefreshCw, SendHorizontal, Trash2, X } from 'lucide-react'
import {
  checkCloudAttachment, cloudAttachmentAccept, cloudAttachmentKey, cloudCaptionError, cloudCaptionLimit, cloudFileHint,
  type CloudAttachmentDraft, type createCloudAttachments,
} from '@/lib/cloudAttachments'
import { transferredFiles } from '@/utils/chatAttachments'
import type { Chat } from '@/types/chat'
import panel from '@/components/chat/ChatPanel.module.css'
import ChatAvatar from '@/components/chat/ChatAvatar'
import AttachmentPreview from './AttachmentPreview'

export type CloudAttachmentProps = {
  chat: Chat
  name: string
  line: string
  files: ReturnType<typeof createCloudAttachments>
  disabled: boolean
  onSend: (draft: CloudAttachmentDraft) => void
}

export default function CloudAttachment({ chat, name, line, files, disabled, onSend }: CloudAttachmentProps) {
  const key = cloudAttachmentKey(chat)
  const draft = useSyncExternalStore(files.subscribe, () => files.get(key), () => undefined)
  const trigger = useRef<HTMLButtonElement>(null)
  const picker = useRef<HTMLInputElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)
  const caption = useRef<HTMLTextAreaElement>(null)
  const generation = useRef(0)
  const [open, setOpen] = useState(false)
  const [checking, setChecking] = useState(false)
  const [issue, setIssue] = useState('')
  const [discard, setDiscard] = useState(false)
  const [dragging, setDragging] = useState(false)
  const sending = draft?.phase === 'sending'
  const unknown = draft?.phase === 'unknown'
  const length = Array.from(draft?.body.trim() || '').length
  const captionError = cloudCaptionError(draft?.body || '')
  const visible = open && (!!draft || checking || !!issue)
  const canConfirm = !!draft && !disabled && !sending && !captionError && !checking && !discard && !issue

  const close = useCallback(() => {
    generation.current++
    setIssue('')
    setDiscard(false)
    setChecking(false)
    setOpen(false)
  }, [])

  const choose = useCallback(async (selection: File[]) => {
    if (!selection.length || disabled) return
    const token = ++generation.current
    setOpen(true)
    setIssue('')
    if (files.get(key)) {
      setIssue('Ya hay un adjunto pendiente. Quita el actual antes de elegir otro.')
      return
    }
    if (selection.length !== 1) {
      setIssue('Elige un solo archivo por envío.')
      return
    }
    setChecking(true)
    const result = await checkCloudAttachment(selection[0])
    if (token !== generation.current) return
    setChecking(false)
    if ('error' in result) setIssue(result.error)
    else files.stage(key, result)
  }, [disabled, files, key])

  useLayoutEffect(() => () => { generation.current++ }, [])
  useLayoutEffect(() => {
    if (!visible || !dialog.current) return
    const element = dialog.current
    const previous = trigger.current
    element.showModal()
    return () => {
      element.close()
      if (previous?.isConnected) previous.focus({ preventScroll: true })
    }
  }, [visible])
  useLayoutEffect(() => {
    if (visible && !checking && !issue && !unknown && !sending && window.matchMedia('(pointer: fine)').matches) {
      caption.current?.focus({ preventScroll: true })
    }
  }, [visible, checking, issue, unknown, sending])

  // Only accept files over the active thread. Text-only clipboard events,
  // chat searches, templates and other dashboard panels keep their handlers.
  useEffect(() => {
    const thread = trigger.current?.closest<HTMLElement>('[data-cloud-thread]')
    if (!thread) return
    const drag = (event: DragEvent) => {
      if (!event.dataTransfer?.types.includes('Files')) return
      event.preventDefault()
      event.dataTransfer.dropEffect = disabled || visible ? 'none' : 'copy'
      if (!disabled && !visible) setDragging(true)
    }
    const leave = (event: DragEvent) => {
      if (!(event.relatedTarget instanceof Node) || !thread.contains(event.relatedTarget)) setDragging(false)
    }
    const transfer = (event: ClipboardEvent | DragEvent) => {
      const data = 'clipboardData' in event ? event.clipboardData : event.dataTransfer
      setDragging(false)
      if (!data) return
      const selection = transferredFiles(data)
      if (!selection.length) return
      event.preventDefault()
      if (!visible && !disabled) void choose(selection)
    }
    thread.addEventListener('dragover', drag)
    thread.addEventListener('dragleave', leave)
    thread.addEventListener('drop', transfer)
    thread.addEventListener('paste', transfer)
    return () => {
      thread.removeEventListener('dragover', drag)
      thread.removeEventListener('dragleave', leave)
      thread.removeEventListener('drop', transfer)
      thread.removeEventListener('paste', transfer)
    }
  }, [choose, disabled, visible])

  const remove = () => {
    if (!draft || sending) return
    if (unknown && !discard) { setDiscard(true); return }
    files.remove(key, draft)
    close()
  }

  return <>
    <input hidden ref={picker} accept={cloudAttachmentAccept} type="file" aria-label="Elegir archivo" onChange={event => {
      const selected = Array.from(event.currentTarget.files || [])
      event.currentTarget.value = ''
      void choose(selected)
    }} />
    <button ref={trigger} type="button" className={panel.action + ' relative'} aria-haspopup="dialog"
      disabled={disabled && !draft} aria-label={draft ? 'Revisar adjunto' : 'Adjuntar archivo'}
      title={draft ? 'Revisar adjunto pendiente' : cloudFileHint} onClick={() => {
        if (!draft) { picker.current?.click(); return }
        setIssue('')
        setOpen(true)
      }}>
      {sending ? <Loader2 className="animate-spin" size={20} /> : <Paperclip size={21} strokeWidth={1.8} />}
      {draft && !sending && <span aria-hidden className={'absolute right-1.5 top-1.5 size-2.5 rounded-full ring-2 ring-white ' +
        (draft.error ? 'bg-amber-600' : 'bg-emerald-600')} />}
    </button>
    {dragging && <div role="status" className="pointer-events-none absolute inset-x-1 bottom-full z-10 mb-2 grid min-h-32 place-content-center justify-items-center gap-2 rounded-2xl border-2 border-dashed border-emerald-700 bg-emerald-50/95 p-4 text-center text-sm font-medium text-emerald-900 shadow-lg">
      <Paperclip size={25} />Suelta el archivo para revisarlo
    </div>}
    {visible && <dialog ref={dialog} aria-labelledby="cloud-attachment-title" onCancel={event => { event.preventDefault(); close() }}
      onClick={event => { if (event.target === dialog.current) close() }}
      className="m-auto w-[calc(100%-1rem)] max-w-lg overflow-hidden rounded-2xl bg-white text-left text-neutral-900 shadow-2xl backdrop:bg-slate-950/35">
      <section className="flex max-h-[min(92dvh,var(--app-height,92dvh))] flex-col">
        <header className="flex shrink-0 items-center gap-2.5 border-b border-neutral-200 px-3 py-2.5 sm:px-5">
          <ChatAvatar chat={chat} name={name} compact />
          <div className="min-w-0 flex-1">
            <h2 id="cloud-attachment-title" className="text-base font-semibold">{draft ? 'Revisar adjunto' : 'Adjuntar archivo'}</h2>
            <p className="truncate text-[13px] text-neutral-600">{name} · {line}</p>
          </div>
          <button type="button" className={panel.headerAction} aria-label="Volver al chat" onClick={close}><X size={20} /></button>
        </header>
        <div className="min-h-0 space-y-3 overflow-y-auto overscroll-contain p-3 sm:p-5">
          {checking && <p role="status" className="flex items-center gap-2 py-5 text-sm"><Loader2 className="animate-spin" size={18} />Revisando archivo…</p>}
          {draft && <>
            <AttachmentPreview file={draft.file} kind={draft.kind} />
            {draft.kind === 'audio' ? <p className="text-sm text-neutral-600">Los audios se envían sin texto.</p> :
              <label className="block">
                <span className="mb-1 flex items-center justify-between gap-1 text-[13px]">
                  <span className="font-medium">Texto opcional</span>
                  <span id="cloud-caption-count" className={'tabular-nums ' + (captionError ? 'font-bold text-red-700' : 'text-neutral-600')}>{length} / {cloudCaptionLimit}</span>
                </span>
                <textarea ref={caption} rows={2} value={draft.body} aria-label="Texto del adjunto" aria-describedby="cloud-caption-count"
                  aria-invalid={!!captionError} readOnly={sending || unknown} placeholder="Escribe un mensaje"
                  onChange={event => files.edit(key, draft, event.target.value)} onKeyDown={event => {
                    if (event.key !== 'Enter' || (!event.ctrlKey && !event.metaKey) || event.nativeEvent.isComposing) return
                    event.preventDefault()
                    if (!event.repeat && canConfirm) onSend(draft)
                  }}
                  className="block min-h-16 w-full resize-none rounded-xl border border-neutral-300 bg-white px-3 py-2 text-base focus:border-emerald-700 focus:outline-none focus:ring-1 focus:ring-emerald-700 read-only:bg-neutral-50" />
                {captionError && <span role="alert" className="mt-1 block text-sm text-red-700">{captionError}</span>}
              </label>}
          </>}
          {(issue || draft?.error || discard) && <div role="alert" className="flex items-start gap-2 rounded-xl bg-amber-50 px-3 py-2.5 text-sm leading-5 text-amber-950">
            <AlertCircle size={17} className="mt-0.5 shrink-0" />
            <p>{discard ? 'El archivo pudo llegar. Si lo quitas, perderás la opción de comprobar este envío.' : <>
              {issue || draft?.error}
              {unknown && !issue && <span className="mt-1 block">Comprueba el mismo envío para evitar una copia.</span>}
            </>}</p>
          </div>}
        </div>
        <footer className="flex shrink-0 flex-wrap items-center justify-between gap-1.5 border-t border-neutral-200 px-3 py-2.5 sm:px-5 sm:py-3">
          {draft && !sending ? <button type="button" aria-label={discard ? 'Descartar adjunto' : 'Quitar archivo'}
            className="inline-flex min-h-11 items-center gap-1.5 rounded-full px-2.5 text-sm font-medium text-neutral-700 hover:bg-neutral-100" onClick={remove}>
            <Trash2 size={16} />{discard ? 'Descartar' : 'Quitar'}
          </button> : <button type="button" className="min-h-11 px-2 text-sm font-medium" onClick={close}>{sending ? 'Volver al chat' : 'Cancelar'}</button>}
          {discard || issue || !draft ? <button type="button" className="min-h-11 rounded-full bg-neutral-100 px-4 text-sm font-semibold" onClick={() => {
            if (!draft) close()
            else { setIssue(''); setDiscard(false) }
          }}>{discard ? 'Conservar' : 'Entendido'}</button> :
            <button type="button" disabled={!canConfirm} aria-label={unknown ? 'Comprobar envío' : 'Enviar archivo'} onClick={() => onSend(draft)}
              className="inline-flex min-h-11 items-center justify-center gap-2 rounded-full bg-[#008764] px-4 text-sm font-semibold text-white hover:bg-[#007857] focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700 disabled:cursor-not-allowed disabled:bg-neutral-200 disabled:text-neutral-600">
              {sending ? <Loader2 className="animate-spin" size={17} /> : unknown ? <RefreshCw size={17} /> : <SendHorizontal size={17} />}
              {sending ? 'Enviando…' : unknown ? 'Comprobar' : 'Enviar'}
            </button>}
        </footer>
      </section>
    </dialog>}
  </>
}
