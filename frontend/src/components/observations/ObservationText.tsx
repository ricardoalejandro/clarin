import { Fragment } from 'react'
import { renderFormattedText } from '@/lib/whatsappFormat'

type Props = { text: string | null | undefined; formatted?: boolean }

// Imported and historical notes are literal text. The server stores the
// author's explicit choice separately from the original, editable text.
export function ObservationText({ text, formatted }: Props) {
  if (!formatted || !text) return <>{text}</>
  // Keep code inline even inside a clamped paragraph. Never parse HTML.
  const parts = text.split('```')
  return <>{parts.map((part, index) => {
    if (index % 2 === 0) return <Fragment key={index}>{renderFormattedText(part)}</Fragment>
    if (index === parts.length - 1) return <Fragment key={index}>{'```'}{part}</Fragment>
    return <code key={index} className="whitespace-pre-wrap rounded bg-slate-100 px-1 font-mono">{part}</code>
  })}</>
}
