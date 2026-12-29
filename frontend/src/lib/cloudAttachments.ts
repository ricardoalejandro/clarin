import type { Chat } from '@/types/chat'

const MiB = 1024 * 1024
const formats = {
  jpg: { mime: 'image/jpeg', kind: 'image', limit: 5 },
  jpeg: { mime: 'image/jpeg', kind: 'image', limit: 5 },
  png: { mime: 'image/png', kind: 'image', limit: 5 },
  pdf: { mime: 'application/pdf', kind: 'document', limit: 32 },
  mp4: { mime: 'video/mp4', kind: 'video', limit: 16 },
  mp3: { mime: 'audio/mpeg', kind: 'audio', limit: 16 },
} as const
export const cloudAttachmentAccept = Object.keys(formats).map(ext => '.' + ext).join(',')
export const cloudCaptionLimit = 1024
export const cloudFileHint = 'JPG o PNG hasta 5 MiB, PDF hasta 32 MiB, MP4 o MP3 hasta 16 MiB.'

type FileKind = typeof formats[keyof typeof formats]['kind']
export type CloudFile = { file: File; kind: FileKind }
type FileCheck = { error: string } | CloudFile

const mp4Hint = 'Usa vídeo MP4 con códec H.264 y una pista de audio AAC o sin audio.'
const imageHint = 'Usa una imagen de hasta 16 megapíxeles y 8192 píxeles por lado.'
const unreadable = 'No se pudo leer el archivo. Vuelve a elegirlo.'

function fourCC(bytes: Uint8Array, start: number) {
  return String.fromCharCode(bytes[start], bytes[start + 1], bytes[start + 2], bytes[start + 3])
}

// Read only the ISO base media headers. Never scan compressed bytes for
// a codec string — a poster, title or video frame could contain it too.
function compatibleMP4(bytes: Uint8Array) {
  const data = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  type Box = { start: number; end: number }
  function children(parent: Box, wanted: string) {
    const result: Box[] = []
    let cursor = parent.start
    for (let count = 0; cursor + 8 <= parent.end && count < 4096; count++) {
      const type = fourCC(bytes, cursor + 4)
      let size = data.getUint32(cursor) || parent.end - cursor
      let header = 8
      if (size === 1) {
        if (cursor + 16 > parent.end || data.getUint32(cursor + 8) !== 0) return []
        size = data.getUint32(cursor + 12)
        header = 16
      }
      if (size < header || cursor + size > parent.end) return []
      if (type === wanted) result.push({ start: cursor + header, end: cursor + size })
      cursor += size
    }
    return result
  }
  const movie = children({ start: 0, end: bytes.length }, 'moov')[0]
  if (!movie || fourCC(bytes, 4) !== 'ftyp') return false
  let videos = 0
  let audio = 0
  for (const track of children(movie, 'trak')) {
    const media = children(track, 'mdia')[0]
    if (!media) return false
    const handler = children(media, 'hdlr')[0]
    if (!handler || handler.start + 12 > handler.end) return false
    const type = fourCC(bytes, handler.start + 8)
    if (type !== 'vide' && type !== 'soun') continue
    const info = children(media, 'minf')[0]
    const table = info && children(info, 'stbl')[0]
    const formats = table && children(table, 'stsd')[0]
    if (!formats || formats.start + 16 > formats.end || data.getUint32(formats.start + 4) !== 1) return false
    const codec = fourCC(bytes, formats.start + 12)
    if (type === 'vide') {
      if (++videos > 1 || (codec !== 'avc1' && codec !== 'avc3')) return false
    } else if (++audio > 1 || codec !== 'mp4a') return false
  }
  return videos === 1
}

function jpegDimensions(bytes: Uint8Array) {
  if (bytes[0] !== 0xff || bytes[1] !== 0xd8) return
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  let start = 2
  while (start + 8 < bytes.length && bytes[start] === 0xff) {
    const marker = bytes[start + 1]
    if (marker === 0xff) { start++; continue }
    const length = view.getUint16(start + 2)
    if (length < 2 || start + length + 2 > bytes.length) return
    if (marker === 0xc0 || marker === 0xc1 || marker === 0xc2) {
      return [view.getUint16(start + 7), view.getUint16(start + 5)]
    }
    start += length + 2
  }
}

function looksLikeMP3(bytes: Uint8Array) {
  if (fourCC(bytes, 0).startsWith('ID3')) return bytes.length >= 10
  return bytes.length > 4 && bytes[0] === 255 && (bytes[1] & 0xe6) === 0xe2
}

export async function checkCloudAttachment(file: File): Promise<FileCheck> {
  if (!file.size) return { error: 'El archivo está vacío.' }
  const basename = file.name.slice(0, file.name.lastIndexOf('.'))
  if (file.name.trim() !== file.name || /^[. ]*$/.test(basename) || Array.from(file.name).length > 150 ||
      new TextEncoder().encode(file.name).length > 255 || /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}"\\/]/u.test(file.name)) {
    return { error: 'Elige un nombre de hasta 150 caracteres y 255 bytes, sin comillas dobles, barras ni caracteres invisibles.' }
  }
  const ext = /^.+\.([a-z0-9]+)$/i.exec(file.name)?.[1].toLowerCase()
  const format = ext && Object.hasOwn(formats, ext) ? formats[ext as keyof typeof formats] : undefined
  if (!format) return { error: cloudFileHint }
  if (file.size > format.limit * MiB) return { error: 'El máximo para este archivo es ' + format.limit + ' MiB.' }
  const mime = file.type.split(';')[0].trim().toLowerCase()
  const mismatch = { error: 'El contenido del archivo no coincide con su formato.' }
  if (mime && mime !== format.mime && mime !== 'application/octet-stream' && !(format.kind === 'audio' && mime === 'audio/mp3')) return mismatch
  try {
    const input = format.kind === 'document' || format.kind === 'audio' ? file.slice(0, 16) : file
    const bytes = new Uint8Array(await input.arrayBuffer())
    if (format.kind === 'image') {
      const data = new DataView(bytes.buffer)
      const dimensions = ext === 'png'
        ? bytes.length >= 24 && data.getUint32(0) === 0x89504e47 && data.getUint32(4) === 0x0d0a1a0a && fourCC(bytes, 12) === 'IHDR'
          ? [data.getUint32(16), data.getUint32(20)] : undefined
        : jpegDimensions(bytes)
      if (!dimensions || !dimensions[0] || !dimensions[1]) return mismatch
      if (Math.max(...dimensions) > 8192 || dimensions[0] * dimensions[1] > 16_777_216) return { error: imageHint }
      if (ext === 'png' ? fourCC(bytes, bytes.length - 8) !== 'IEND' || data.getUint32(bytes.length - 4) !== 0xae426082
        : data.getUint16(bytes.length - 2) !== 0xffd9) return mismatch
      if (typeof createImageBitmap === 'function') {
        const image = await createImageBitmap(file, { resizeWidth: 32, resizeHeight: 32 })
        image.close()
      }
    } else if (format.kind === 'document') {
      if (fourCC(bytes, 0) !== '%PDF' || bytes[4] !== 45) return mismatch
      const end = await file.slice(-1024).arrayBuffer()
      if (!new TextDecoder().decode(end).trimEnd().endsWith('%%EOF')) return mismatch
    } else if (format.kind === 'audio') {
      if (!looksLikeMP3(bytes)) return mismatch
    } else if (!compatibleMP4(bytes)) return { error: mp4Hint }
    return { file, kind: format.kind }
  } catch {
    return { error: unreadable }
  }
}

export function cloudFileSize(bytes: number) {
  const divisor = bytes >= MiB ? MiB : 1024
  const value = (bytes / divisor).toLocaleString('es', { maximumFractionDigits: 1 })
  return bytes < 1024 ? bytes + ' B' : value + (divisor === MiB ? ' MiB' : ' KiB')
}

export function cloudOutcomeUncertain(status?: number, code?: string) {
  return !status || status === 408 || status >= 500 || code === 'send_outcome_pending'
    || code === 'send_operation_conflict' || code === 'meta_send_state_unknown'
}

export function cloudCaptionError(text: string) {
  const value = text.trim()
  if (Array.from(value).length > cloudCaptionLimit) return 'Acorta el texto antes de enviar.'
  if (/\p{Cc}/u.test(value.replace(/[\n\r\t]/g, ''))) return 'Quita los caracteres de control del texto.'
}

export type CloudAttachmentDraft = CloudFile & {
  body: string
  phase: 'draft' | 'sending' | 'unknown' | 'failed'
  error?: string
  operationID?: string
}

export type CloudAttachmentInput = {
  type: 'attachment'
  chat_id: string
  file: File
  body: string
  client_operation_id: string
}

export function cloudAttachmentForm(input: CloudAttachmentInput, deviceID: string) {
  const form = new FormData()
  form.append('chat_id', input.chat_id)
  form.append('device_id', deviceID)
  form.append('client_operation_id', input.client_operation_id)
  if (input.body) form.append('body', input.body)
  form.append('file', input.file)
  return form
}

export function cloudAttachmentKey(chat: Pick<Chat, 'id' | 'device_id'>) {
  return JSON.stringify([chat.id, chat.device_id])
}

// Owned by one mounted actor. Keep File objects in memory only, never in
// browser storage, references shared between sessions or serialized drafts.
export function createCloudAttachments() {
  const drafts = new Map<string, CloudAttachmentDraft>()
  const listeners = new Set<() => void>()
  const replace = (key: string, previous: CloudAttachmentDraft | undefined, next?: CloudAttachmentDraft) => {
    if (drafts.get(key) !== previous) return false
    if (!next) drafts.delete(key)
    else drafts.set(key, next)
    for (const notify of listeners) notify()
    return true
  }
  return {
    get: (key: string) => drafts.get(key),
    subscribe(listener: () => void) {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
    stage: (key: string, item: CloudFile) => replace(key, undefined, { ...item, body: '', phase: 'draft' }),
    edit(key: string, draft: CloudAttachmentDraft, body: string) {
      if (draft.operationID || draft.kind === 'audio') return
      replace(key, draft, { ...draft, body, error: undefined, phase: 'draft' })
    },
    remove(key: string, draft: CloudAttachmentDraft) {
      if (draft.phase !== 'sending') replace(key, draft)
    },
    begin(key: string, draft: CloudAttachmentDraft) {
      const body = draft.body.trim()
      if (draft.phase === 'sending' || drafts.get(key) !== draft || cloudCaptionError(body) ||
          (draft.kind === 'audio' && body)) return
      const sending: CloudAttachmentDraft = {
        ...draft, body, phase: 'sending', error: undefined, operationID: draft.operationID || crypto.randomUUID(),
      }
      if (!replace(key, draft, sending)) return
      return {
        operationID: sending.operationID!,
        finish(error?: string, unknown = false) {
          if (!error) return replace(key, sending)
          const locked = unknown || draft.phase === 'unknown'
          return replace(key, sending, { ...sending, phase: locked ? 'unknown' : 'failed', error,
            operationID: locked ? sending.operationID : undefined })
        },
      }
    },
  }
}
