'use client'

import { useMemo } from 'react'
import EmojiPickerReact, { EmojiStyle, type PickerProps } from 'emoji-picker-react'
import spanishEmojiData from 'emoji-picker-react/dist/data/emojis-es-mx'

// A supported joined emoji occupies one glyph. Keep the image fallback on
// devices that can only render its separate parts.
function supportsNativeEmoji() {
  if (typeof CanvasRenderingContext2D === 'undefined') return false
  const context = document.createElement('canvas').getContext('2d')
  if (!context) return false
  context.font = '20px sans-serif'
  return context.measureText('👩‍💻').width < context.measureText('👩💻').width
}

export default function LocalizedEmojiPicker({
  searchPlaceHolder = 'Buscar emoji...',
  searchClearButtonLabel = 'Limpiar búsqueda',
  preferNative = false,
  ...props
}: PickerProps & { preferNative?: boolean }) {
  const native = useMemo(() => preferNative && supportsNativeEmoji(), [preferNative])
  return (
    <EmojiPickerReact
      {...props}
      {...(native ? { emojiStyle: EmojiStyle.NATIVE } : {})}
      emojiData={spanishEmojiData}
      searchPlaceHolder={searchPlaceHolder}
      searchClearButtonLabel={searchClearButtonLabel}
    />
  )
}
