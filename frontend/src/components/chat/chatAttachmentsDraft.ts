import { validateChatAttachment, type ChatMediaType } from '@/utils/chatAttachments'
import type { MentionRange } from '@/utils/chatMentions'
import { compressImageStandard } from '@/utils/imageCompression'

export const PHOTO_BATCH_LIMIT = 60
export const PHOTO_BATCH_MIB = 512

export type PreparedPhoto = {
  ready: Promise<File>
  result?: File
  thumbnail?: Blob
  prioritize: () => void
  cancel: () => void
}

export type Attachment = {
  id: string
  file: File
  type: ChatMediaType
  previewUrl: string
  caption: string
  mentions: MentionRange[]
  audioAsDocument?: boolean
  photo?: PreparedPhoto
}
export type AttachmentDraft = {
  items: Attachment[]
  index: number
  // Independent from every caption, including the one that inherits it.
  composer: { text: string; mentions: MentionRange[] }
}

// Decoding several phone originals in parallel can exhaust the tab. Work is
// local to the panel. Each item follows its draft through moves and retries.
export class PhotoPreparation {
  private running = false
  private waiting: (() => Promise<void>)[] = []

  private async drain() {
    if (this.running) return
    this.running = true
    try {
      let next
      while ((next = this.waiting.shift())) await next()
    } finally {
      this.running = false
    }
  }

  prepare(file: File): PreparedPhoto {
    const controller = new AbortController()
    let finish!: (result: File) => void
    const run = async () => {
      const result = await compressImageStandard(file, controller.signal, thumb => {
        if (!controller.signal.aborted) task.thumbnail = thumb
      }).catch(() => file)
      if (!controller.signal.aborted) task.result = result
      finish(result)
    }
    const task: PreparedPhoto = {
      ready: new Promise(resolve => { finish = resolve }),
      // A send in another conversation or a reordered first photo should
      // not have to wait for every picture in an unrelated draft.
      prioritize: () => {
        const index = this.waiting.indexOf(run)
        if (index > 0) this.waiting.unshift(...this.waiting.splice(index, 1))
      },
      cancel: () => {
        controller.abort()
        const index = this.waiting.indexOf(run)
        if (index >= 0) this.waiting.splice(index, 1)
        finish(file)
      },
    }
    this.waiting.push(run)
    void this.drain()
    return task
  }
}

export function releaseAttachment(item: Attachment) {
  item.photo?.cancel()
  if (item.previewUrl) URL.revokeObjectURL(item.previewUrl)
}

type DraftResult = { draft: AttachmentDraft } | { error: string }

export function appendAttachments(
  draft: AttachmentDraft | null, files: File[], documents: boolean, preparation: PhotoPreparation,
  text: string, mentions: MentionRange[],
): DraftResult {
  const existing = draft?.items || []
  if (!files.length) return { error: 'No encontramos archivos para adjuntar.' }
  if (existing.length + files.length > PHOTO_BATCH_LIMIT) {
    return { error: `Puedes enviar hasta ${PHOTO_BATCH_LIMIT} fotos por vez. Añade las demás en otro envío. No se agregó esta selección.` }
  }
  const bytes = existing.reduce((total, item) => total + item.file.size, 0) + files.reduce((total, file) => total + file.size, 0)
  if (bytes > PHOTO_BATCH_MIB * 1024 * 1024) {
    return { error: `La selección supera los ${PHOTO_BATCH_MIB} MB por envío. Elige menos fotos. No se agregó esta selección.` }
  }
  const additions: { file: File; type: ChatMediaType }[] = []
  for (const file of files) {
    const result = validateChatAttachment(file, documents)
    if (!result.ok) return { error: `${file.name} · ${result.error} No se agregó esta selección.` }
    // Some system clipboards provide an extension but no MIME type. Keep
    // these photos on the same standard compression path as selected photos.
    if (result.mediaType === 'image' && !file.type) {
      const type = /\.webp$/i.test(file.name) ? 'image/webp' : /\.png$/i.test(file.name) ? 'image/png' : 'image/jpeg'
      additions.push({ file: new File([file], file.name, { type, lastModified: file.lastModified }), type: 'image' })
    } else additions.push({ file, type: result.mediaType })
  }
  if (existing.length + additions.length > 1 &&
    (existing.some(item => item.type !== 'image') || additions.some(item => item.type !== 'image'))) {
    return { error: 'Solo puedes combinar fotos JPG, PNG o WebP. Envía los demás archivos por separado. No se agregó esta selección.' }
  }
  const items = [...existing]
  for (const { file, type } of additions) {
    const inherit = !items.length && type !== 'audio'
    items.push({
      id: crypto.randomUUID(), type, file,
      previewUrl: ['image', 'video', 'gif'].includes(type) ? URL.createObjectURL(file) : '',
      photo: type === 'image' ? preparation.prepare(file) : undefined,
      caption: inherit ? text : '', mentions: inherit ? mentions : [],
    })
  }
  return { draft: { items, index: existing.length, composer: draft?.composer ?? { text, mentions } } }
}

export function movePhoto(draft: AttachmentDraft, from: number, to: number): AttachmentDraft {
  const items = [...draft.items]
  if (!items[from] || !items[to] || from === to) return draft
  items.splice(to, 0, ...items.splice(from, 1))
  return { ...draft, items, index: to }
}

export function changeSelected(draft: AttachmentDraft, patch: Partial<Pick<Attachment, 'caption' | 'mentions' | 'audioAsDocument'>>): AttachmentDraft {
  return { ...draft, items: draft.items.map((item, index) => index === draft.index ? { ...item, ...patch } : item) }
}
