'use client'

import { useEffect, useRef, useState } from 'react'
import type { PDFDocumentLoadingTask, RenderTask } from 'pdfjs-dist'
import { FileAudio2, FileText, Film, ImageIcon, Loader2 } from 'lucide-react'
import { loadPdfRuntime } from '@/lib/pdfRuntime'
import { cloudFileSize, type CloudFile } from '@/lib/cloudAttachments'
import panel from '@/components/chat/ChatPanel.module.css'

function LocalPDF({ file }: { file: File }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const [pages, setPages] = useState<number | null>(null)
  useEffect(() => {
    let closed = false
    let task: PDFDocumentLoadingTask | undefined
    let rendering: RenderTask | undefined
    async function render() {
      const runtime = await loadPdfRuntime()
      if (closed) return
      const data = await file.arrayBuffer()
      if (closed) return
      task = runtime.getDocument({ data, isEvalSupported: false, maxImageSize: 16_000_000, useWorkerFetch: false })
      const document = await task.promise
      if (closed) return
      const first = await document.getPage(1)
      const element = canvas.current
      const context = element?.getContext('2d')
      if (closed || !element || !context) return
      const box = first.getViewport({ scale: 1 })
      const viewport = first.getViewport({ scale: Math.min(1024 / box.width, 720 / box.height) })
      element.width = Math.ceil(viewport.width)
      element.height = Math.ceil(viewport.height)
      rendering = first.render({ canvasContext: context, viewport })
      await rendering.promise
      if (!closed) setPages(document.numPages)
    }
    void render().catch(() => { if (!closed) setPages(0) })
    return () => {
      closed = true
      rendering?.cancel()
      void task?.destroy().catch(() => {})
    }
  }, [file])
  return <>
    <canvas ref={canvas} hidden={!pages} aria-label="Primera página del PDF" className="max-h-[32dvh] max-w-full rounded bg-white shadow-sm" />
    {pages === null ? <Loader2 role="status" aria-label="Cargando PDF" className="animate-spin text-emerald-800" size={20} />
      : pages ? <span className="rounded-full bg-white px-2 py-0.5 text-xs shadow-sm">Página 1 de {pages}</span>
      : <span className="flex items-center gap-2 rounded-lg bg-white p-3 text-sm text-neutral-700"><FileText size={20} />PDF sin vista previa</span>}
  </>
}

function LocalMedia({ file, kind }: CloudFile) {
  const [url, setURL] = useState('')
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const src = URL.createObjectURL(file)
    setURL(src)
    return () => URL.revokeObjectURL(src)
  }, [file])
  if (!url) return null
  if (failed) return <p className="rounded-lg bg-white p-3 text-sm">Este navegador no puede reproducir la vista previa.</p>
  if (kind === 'image') {
    // An object URL stays in this tab and must never pass through an image optimizer.
    // eslint-disable-next-line @next/next/no-img-element
    return <img src={url} alt="Vista previa del adjunto" onError={() => setFailed(true)} className="max-h-[38dvh] max-w-full rounded-lg object-contain shadow-sm" />
  }
  return kind === 'video'
    ? <video controls playsInline preload="metadata" src={url} aria-label="Vista previa del vídeo" onError={() => setFailed(true)}
        className="max-h-[38dvh] max-w-full rounded-lg bg-black shadow-sm" />
    : <audio controls preload="metadata" src={url} aria-label="Vista previa del audio" onError={() => setFailed(true)} className="w-full max-w-sm" />
}

const icons = { image: ImageIcon, video: Film, document: FileText, audio: FileAudio2 }
export default function AttachmentPreview({ file, kind }: CloudFile) {
  const Icon = icons[kind]
  return <div className="overflow-hidden rounded-2xl border border-neutral-200">
    <div className={panel.panel + ' flex min-h-28 w-full flex-col items-center justify-center gap-2 p-3'}>
      {kind === 'document' ? <LocalPDF file={file} /> : <LocalMedia file={file} kind={kind} />}
    </div>
    <div className="flex items-center gap-2 p-3">
      <Icon aria-hidden size={18} className="shrink-0 text-emerald-800" />
      <span dir="auto" title={file.name} className="min-w-0 flex-1 truncate text-sm font-medium">{file.name}</span>
      <span className="shrink-0 text-xs tabular-nums text-neutral-600">{cloudFileSize(file.size)}</span>
    </div>
  </div>
}
