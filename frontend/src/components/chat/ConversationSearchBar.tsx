import { ChevronDown, ChevronUp, Loader2, Search, X } from 'lucide-react'
import type { Message } from '@/types/chat'

interface ConversationSearchBarProps {
  query: string
  result: Message | null
  index: number
  total: number
  loading: boolean
  error: string
  onQuery: (value: string) => void
  onNavigate: (index: number) => void
  onClose: () => void
}

const actionClass = 'inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-xl text-slate-600 hover:bg-slate-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-500 disabled:opacity-30'

export default function ConversationSearchBar({
  query, result, index, total, loading, error, onQuery, onNavigate, onClose,
}: ConversationSearchBarProps) {
  const length = Array.from(query.trim()).length
  const status = error || loading || length === 0 ? '' : length < 2
    ? '2+ caracteres' : total > 0 ? `${index + 1} de ${total}` : 'Sin resultados'
  const canNavigate = !loading && !error && total > 1
  const label = result?.body || result?.media_filename || 'Mensaje multimedia'

  return (
    <div role="search" aria-label="Mensajes de esta conversación" className="shrink-0 border-b border-slate-200 bg-white px-1.5 py-1">
      <div className="flex items-center">
        <label className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-xl bg-slate-100 px-2.5 focus-within:ring-2 focus-within:ring-emerald-500">
          {loading ? <Loader2 aria-label="Buscando" className="h-4 w-4 shrink-0 animate-spin text-emerald-700" />
            : <Search aria-hidden className="h-4 w-4 shrink-0 text-slate-500" />}
          <input
            autoFocus type="search" maxLength={100} value={query} placeholder="Buscar mensajes…" aria-label="Texto a buscar"
            className="min-w-0 flex-1 bg-transparent text-sm text-slate-800 outline-none placeholder:text-slate-500"
            onChange={event => onQuery(event.target.value)}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing || !canNavigate) return
              if (!['Enter', 'ArrowUp', 'ArrowDown'].includes(event.key)) return
              event.preventDefault()
              const next = event.key === 'ArrowUp' || (event.key === 'Enter' && event.shiftKey) ? index - 1 : index + 1
              if (next >= 0 && next < total) onNavigate(next)
            }}
          />
        </label>
        <span role="status" className="max-w-[30%] truncate pl-2 text-xs font-medium tabular-nums text-slate-600" title={status}>
          {status}
          {result && !loading && <span className="sr-only">Coincidencia: {label}</span>}
        </span>
        {total > 1 && <>
          <button type="button" onClick={() => onNavigate(index - 1)} disabled={!canNavigate || index === 0}
            className={actionClass} aria-label="Resultado más reciente" title="Más reciente (↑)">
            <ChevronUp className="h-4 w-4" />
          </button>
          <button type="button" onClick={() => onNavigate(index + 1)} disabled={!canNavigate || index + 1 >= total}
            className={actionClass} aria-label="Resultado anterior" title="Anterior (↓)">
            <ChevronDown className="h-4 w-4" />
          </button>
        </>}
        <button type="button" onClick={onClose} className={actionClass} aria-label="Cerrar búsqueda" title="Cerrar y volver a la posición anterior (Esc)">
          <X className="h-4 w-4" />
        </button>
      </div>
      {error && <div role="alert" className="flex items-center gap-2 px-2 text-xs text-red-700">
        <span className="min-w-0 flex-1 break-words">{error}</span>
        <button type="button" onClick={() => onNavigate(index)} className="min-h-11 shrink-0 px-2 font-semibold text-emerald-700">Reintentar</button>
      </div>}
    </div>
  )
}
