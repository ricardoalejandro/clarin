/**
 * Client-side image compression utility.
 *
 * Mimics WhatsApp's behavior:
 *  - Standard: max 1600px on the longest side, JPEG quality 0.70  → ~100-300 KB
 *  - HD:       max 2560px on the longest side, JPEG quality 0.85  → ~500 KB-1.5 MB
 *
 * GIFs are NOT compressed (they may be animated).
 * Images already small enough are returned as-is.
 */

export interface CompressOptions {
  /** Maximum pixels on the longest side (default: 1600) */
  maxDimension?: number
  /** JPEG output quality 0-1 (default: 0.70) */
  quality?: number
  /** Skip compression if original file is smaller than this (bytes). Default: 200 KB */
  skipBelowBytes?: number
}

const DEFAULT_OPTIONS: Required<CompressOptions> = {
  maxDimension: 1600,
  quality: 0.70,
  skipBelowBytes: 200 * 1024, // 200 KB
}

/**
 * Compress an image File using the browser Canvas API.
 * Returns a new File (JPEG) or the original if compression isn't needed.
 */
export async function compressImage(
  file: File,
  opts?: CompressOptions,
  signal?: AbortSignal,
  onThumbnail?: (preview: Blob) => void,
): Promise<File> {
  if (signal?.aborted) return file
  const { maxDimension, quality, skipBelowBytes } = { ...DEFAULT_OPTIONS, ...opts }

  // Don't touch GIFs (may be animated) or non-image files
  if (file.type === 'image/gif' || !file.type.startsWith('image/')) {
    return file
  }

  // Skip tiny images — they don't need compression
  if (file.size <= skipBelowBytes && !onThumbnail) {
    return file
  }

  return new Promise<File>((resolve) => {
    const img = new Image()
    const url = URL.createObjectURL(file)

    let finished = false
    let canvas: HTMLCanvasElement | undefined
    const finish = (result: File) => {
      if (finished) return
      finished = true
      clearTimeout(timer)
      signal?.removeEventListener('abort', cancel)
      img.onload = img.onerror = null
      img.removeAttribute('src')
      URL.revokeObjectURL(url)
      if (canvas) canvas.width = canvas.height = 0
      resolve(result)
    }
    const cancel = () => finish(file)
    const timer = setTimeout(cancel, 30_000)
    signal?.addEventListener('abort', cancel, { once: true })
    img.onerror = cancel
    img.onload = async () => {
      try {
        const scale = Math.min(1, maxDimension / Math.max(img.width, img.height))
        canvas = document.createElement('canvas')
        const width = canvas.width = Math.max(1, Math.round(img.width * scale))
        const height = canvas.height = Math.max(1, Math.round(img.height * scale))
        const ctx = canvas.getContext('2d')
        if (!ctx) return cancel()
        ctx.drawImage(img, 0, 0, width, height)

        // Reuse the decoded image for the strip instead of decoding every original twice.
        if (onThumbnail) {
          const thumb = document.createElement('canvas')
          thumb.width = thumb.height = 96
          const side = Math.min(width, height)
          const crop = thumb.getContext('2d')
          if (crop) {
            crop.drawImage(canvas, (width - side) / 2, (height - side) / 2, side, side, 0, 0, 96, 96)
            const blob = await new Promise<Blob | null>(resolve => thumb.toBlob(resolve, 'image/jpeg', 0.7))
            thumb.width = thumb.height = 0
            if (finished) return
            if (blob) onThumbnail(blob)
          }
        }
        if (file.size <= skipBelowBytes) return finish(file)
        canvas.toBlob(blob => {
          if (!blob || blob.size >= file.size || finished) return cancel()
          finish(new File([blob], file.name.replace(/\.[^.]+$/, '') + '.jpg', {
            type: 'image/jpeg',
            lastModified: Date.now(),
          }))
        }, 'image/jpeg', quality)
      } catch {
        cancel()
      }
    }
    img.src = url
  })
}

/**
 * Compress an image with WhatsApp-standard settings (1600px, 70% quality).
 */
export function compressImageStandard(file: File, signal?: AbortSignal, onThumbnail?: (preview: Blob) => void): Promise<File> {
  return compressImage(file, { maxDimension: 1600, quality: 0.70 }, signal, onThumbnail)
}

/**
 * Compress an image with WhatsApp-HD settings (2560px, 85% quality).
 */
export function compressImageHD(file: File): Promise<File> {
  return compressImage(file, { maxDimension: 2560, quality: 0.85 })
}
