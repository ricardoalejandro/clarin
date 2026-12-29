import type { DocumentTemplate } from '@/types/document'
import { DOCUMENT_EXPORT_PROFILES, documentExportGeometry, renderDocumentSnapshot } from '@/lib/fabric/export'
import { previewDocument } from './designPreview'

const maxBytes = 8 * 1024 * 1024
const maxPixels = 16_000_000
const maxSide = 8192

export const studioImageFormats = {
  original: { label: 'Original', ratio: '', frame: undefined },
  square: { label: 'Cuadrado', ratio: '1:1', frame: { width: 1080, height: 1080 } },
  portrait: { label: 'Vertical', ratio: '4:5', frame: { width: 1080, height: 1350 } },
  story: { label: 'Historia', ratio: '9:16', frame: { width: 1080, height: 1920 } },
} as const
export type StudioImageFormat = keyof typeof studioImageFormats

export type StudioImageOwner = { account: string; user: string; scope: string; sessionScope: string }
export type StudioIdentity = {
  user?: { id: string; account_id: string; is_admin?: boolean; is_super_admin?: boolean; permissions?: string[] }
  session?: { scope: string; account_id: string }
}

export function canSaveStudioImage(owner: StudioImageOwner, identity?: StudioIdentity) {
  const user = identity?.user
  if (!user || user.id !== owner.user || user.account_id !== owner.account || !owner.sessionScope ||
      identity.session?.scope !== owner.sessionScope || identity.session.account_id !== owner.account) return false
  const permissions = Array.isArray(user.permissions) ? user.permissions : []
  return user.is_admin === true || user.is_super_admin === true || permissions.includes('*')
    || (permissions.includes('meta') && permissions.includes('meta.publish'))
}

export function fitsStudioImage(width: number, height: number) {
  return [width, height].every(side => Number.isInteger(side) && side > 0 && side <= maxSide)
    && width * height <= maxPixels
}

export function studioImageGeometry(width: number, height: number, format: StudioImageFormat = 'original') {
  const frame = studioImageFormats[format].frame
  if (frame) {
    // Scale both axes together. The page stays inside the output canvas even
    // when the template is landscape and the output is a vertical story.
    const multiplier = Math.min(frame.width / width, frame.height / height)
    return documentExportGeometry(width, height, { multiplier })
  }
  const print = documentExportGeometry(width, height, DOCUMENT_EXPORT_PROFILES.print)
  return documentExportGeometry(width, height, { multiplier: Math.min(
    print.multiplier, maxSide / width, maxSide / height, Math.sqrt(maxPixels / (width * height)),
  ) })
}

export function studioImageSize(bytes: number) {
  const mebibyte = 1024 * 1024
  if (bytes < mebibyte) return Math.ceil(bytes / 1024).toLocaleString('es-PE') + ' KiB'
  return (bytes / mebibyte).toLocaleString('es-PE', { maximumFractionDigits: 2 }) + ' MiB'
}

// Render from the captured, unsaved page. Never export an example, a generated
// CRM document, raw JSON or a screenshot of the interactive editor.
export async function prepareStudioImage(template: DocumentTemplate, signal: AbortSignal, format: StudioImageFormat = 'original') {
  const { snapshot } = previewDocument(template, 'markers')
  const frame = studioImageFormats[format].frame
  let geometry = studioImageGeometry(snapshot.width, snapshot.height, format)
  for (const quality of [0.95, 0.89, 0.82]) {
    signal.throwIfAborted()
    const { width, height } = frame ?? geometry
    if (!fitsStudioImage(width, height)) break
    const blob = await renderDocumentSnapshot(snapshot, {
      format: 'jpeg', quality, multiplier: geometry.multiplier, signal, ...(frame && { jpegFrame: frame }),
    })
    signal.throwIfAborted()
    if (blob.type !== 'image/jpeg' || !blob.size) throw new Error('No se pudo generar el JPEG.')
    if (blob.size <= maxBytes) {
      // Do not disclose template titles, IDs or filenames of source assets.
      const stamp = new Date().toISOString().slice(0, 19).replace(/\D/g, '')
      return { blob, width, height, name: 'diseno-' + stamp + '.jpg' }
    }
    if (frame) continue // Fixed formats retry quality only, never their dimensions.
    // Keep the original aspect ratio and retry only the local rasterization.
    geometry = documentExportGeometry(snapshot.width, snapshot.height, {
      multiplier: geometry.multiplier * Math.sqrt(maxBytes / blob.size) * 0.95,
    })
  }
  throw new Error('No se pudo ajustar la imagen a 8 MiB y 16 MP.')
}
