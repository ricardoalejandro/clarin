import type { Post } from './model'

type Placement = Pick<Post, 'platform' | 'format'>
export interface MediaSize { width: number; height: number; duration?: number }

export function publicationSpecs({ platform, format }: Placement): string {
  if (platform === 'facebook') {
    return format === 'reel' ? 'El reel de la página será público. Usa vídeo vertical 9:16, de 3 a 90 s y al menos 540 × 960 px.' : ''
  }
  switch (format) {
    case 'story': return 'Se recomienda 9:16. Si usas vídeo, elige uno de 3 a 60 s.'
    case 'reel': return 'Se recomienda 9:16 para evitar recortes. Duración de 3 s a 15 min.'
    case 'photo': return 'Usa una foto entre 4:5 y 1,91:1. También puedes elegir el formato cuadrado en Plantillas.'
    case 'carousel': return 'La primera imagen define el encuadre. Usa la misma proporción en todos los archivos.'
    default: return ''
  }
}

// This advisory only uses metadata of the media actually previewed, never a
// request to a remote URL just because somebody typed, pasted or opened it.
export function previewWarning(post: Placement, size?: MediaSize): string {
  if (!size || size.width <= 0 || size.height <= 0) return ''
  const { width, height, duration } = size
  const ratio = width / height
  const { platform, format } = post
  if (format === 'reel' || format === 'story') {
    const max = format === 'story' ? 60 : platform === 'facebook' ? 90 : 900
    if (duration !== undefined && Number.isFinite(duration) && (duration < 3 || duration > max)) {
      return max === 900 ? 'Elige un vídeo de entre 3 segundos y 15 minutos.' : 'Elige un vídeo de entre 3 y ' + max + ' segundos.'
    }
    if (platform === 'facebook' && (Math.abs(ratio - 9/16) > 0.005 || width < 540 || height < 960)) {
      return 'Facebook requiere vídeo vertical 9:16 de al menos 540 × 960 px.'
    }
    if (platform === 'instagram' && Math.abs(ratio - 9/16) > 0.01) return 'Instagram puede recortar los bordes. Para conservar el encuadre, usa 9:16.'
  }
  if (platform === 'instagram' && format === 'photo' && (ratio < 0.8 || ratio > 1.91)) {
    return 'Instagram puede rechazar esta proporción. En Plantillas puedes guardar una copia cuadrada o vertical 4:5.'
  }
  return ''
}
