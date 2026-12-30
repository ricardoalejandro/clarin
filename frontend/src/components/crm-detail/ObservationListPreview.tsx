'use client'

import { ExpandableObservationText } from '@/components/observations/ExpandableObservationText'
import ObservationHistoryModal, { type HistoryObservation } from '@/components/ObservationHistoryModal'
import { api } from '@/lib/api'
import { useEffect, useState } from 'react'
import { formatDistanceToNow } from 'date-fns'
import { es } from 'date-fns/locale'
import { Maximize2 } from 'lucide-react'
import type { Observation } from '@/types/contact'

type Entry = Pick<Observation, 'id' | 'type' | 'notes' | 'formatted' | 'created_at'>

function ObservationPreview({ entry }: { entry: Entry }) {
  const text = (entry.notes || '').replace(/^\(sinc\)\s*/i, '')

  return (
    <div className="flex min-w-0 items-start gap-1.5" onClick={event => {
      if (event.target instanceof Element && event.target.closest('a')) event.stopPropagation()
    }}>
      <span className="mt-0.5 shrink-0 text-[10px]">{entry.type === 'call' ? '📞' : entry.type === 'note' ? '📝' : '↕'}</span>
      <ExpandableObservationText text={text} formatted={entry.formatted} className="flex-1 text-[11px] leading-4 text-slate-600"
        aside={<time dateTime={entry.created_at} className="text-[10px] leading-4 text-slate-500">
          {formatDistanceToNow(new Date(entry.created_at), { locale: es, addSuffix: false })}
        </time>} />
    </div>
  )
}

type ListHistoryProps = {
  name: string
  onClose: () => void
  onObservationChange: () => void
} & ({ leadId: string } | { participantId: string; eventId: string; contactId?: string | null })

// A batch only contains the first few items. Keep the open history independent
// so a virtual row refresh cannot replace it with another short preview.
export function ObservationListHistory({ onObservationChange, ...props }: ListHistoryProps) {
  const [entries, setEntries] = useState<HistoryObservation[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [revision, setRevision] = useState(0)
  const reload = () => setRevision(current => current + 1)
  const endpoint = 'participantId' in props
    ? `/api/interactions?participant_id=${encodeURIComponent(props.participantId)}&`
    : `/api/leads/${encodeURIComponent(props.leadId)}/interactions?`

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    async function load() {
      setLoading(true)
      setError('')
      const history = new Map<string, HistoryObservation>()
      const limit = 200
      for (let offset = 0; !signal.aborted; offset += limit) {
        const result = await api<{ success: boolean; interactions: HistoryObservation[] }>(
          `${endpoint}limit=${limit}&offset=${offset}`, { signal },
        )
        if (signal.aborted) return
        const page = result.data?.interactions
        if (!result.success || !result.data?.success || !Array.isArray(page)) {
          setError('No se pudieron consultar las observaciones. Vuelve a intentarlo.')
          setLoading(false)
          return
        }
        const previous = history.size
        for (const item of page) history.set(item.id, item)
        const done = page.length < limit || previous === history.size
        // Show the first page immediately, and only publish the rest once.
        if (offset === 0 || done) {
          setEntries(Array.from(history.values()))
          setLoading(false)
        }
        if (done) return
      }
    }
    void load()
    return () => controller.abort()
  }, [endpoint, revision])

  return <ObservationHistoryModal {...props} isOpen observations={entries} loading={loading}
    errorMessage={error} onRetry={reload} onObservationChange={() => { reload(); onObservationChange() }} />
}

export function ObservationListPreview({ entries, limit = 2, onHistory }: {
  entries: Entry[]
  limit?: number
  onHistory: () => void
}) {
  return (
    <div className="space-y-1">
      {entries.slice(0, limit).map(entry => <ObservationPreview key={entry.id} entry={entry} />)}
      {entries.length > 2 && (
        <button type="button" className="inline-flex min-h-6 items-center gap-1 rounded text-[11px] font-medium text-emerald-700 hover:underline focus-visible:ring-2 focus-visible:ring-emerald-600 [@media(pointer:coarse)]:min-h-11"
          onClick={event => { event.stopPropagation(); onHistory() }}>
          <Maximize2 className="h-3 w-3" aria-hidden /> Ver {entries.length} observaciones
        </button>
      )}
    </div>
  )
}
