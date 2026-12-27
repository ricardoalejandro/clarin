'use client'

import { useEffect, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import type { Pipeline } from '@/types/contact'

export function useChatPipelines(chatId: string, enabled: boolean) {
  const [pipelines, setPipelines] = useState<Pipeline[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [revision, setRevision] = useState(0)

  useEffect(() => {
    setPipelines([])
    setError('')
    setLoading(enabled)
    if (!enabled) return
    const controller = new AbortController()
    const load = async () => {
      try {
        const response = await fetch('/api/pipelines', {
          headers: { Authorization: 'Bearer ' + (localStorage.getItem('token') || '') },
          signal: controller.signal, cache: 'no-store',
        })
        const data = await response.json().catch(() => null)
        if (!response.ok || !data?.success || !Array.isArray(data.pipelines)) {
          throw new Error(data?.error || 'No se pudieron consultar los pipelines.')
        }
        if (!controller.signal.aborted) setPipelines(data.pipelines)
      } catch (err) {
        if (!controller.signal.aborted) setError(err instanceof Error ? err.message : 'No se pudieron consultar los pipelines.')
      } finally {
        if (!controller.signal.aborted) setLoading(false)
      }
    }
    void load()
    return () => controller.abort()
  }, [chatId, enabled, revision])

  return { pipelines, loading, error, retry: () => setRevision(value => value + 1) }
}

export type OpportunityDestination = { pipelineId: string; stageId: string }
export const accountDestination: OpportunityDestination = { pipelineId: '', stageId: '' }

function initialStages(pipeline?: Pipeline) {
  return (pipeline?.stages || [])
    .filter(stage => !stage.stage_type || stage.stage_type === 'active')
    .sort((left, right) => left.position - right.position)
}

export function validDestination(pipelines: Pipeline[], destination: OpportunityDestination) {
  if (!destination.pipelineId) return !destination.stageId
  return initialStages(pipelines.find(item => item.id === destination.pipelineId))
    .some(stage => stage.id === destination.stageId)
}

export function PipelineFeedback({ catalog }: { catalog: ReturnType<typeof useChatPipelines> }) {
  if (catalog.loading) return <p role="status" className="text-xs text-slate-500">Cargando etapas…</p>
  if (!catalog.error) return null
  return <div role="alert" className="flex items-center gap-2 text-xs text-red-700">
    <span className="min-w-0 flex-1">{catalog.error}</span>
    <button type="button" onClick={catalog.retry} className="inline-flex min-h-11 items-center gap-1 rounded-lg px-2 font-semibold hover:bg-red-50">
      <RefreshCw className="h-3.5 w-3.5" /> Reintentar
    </button>
  </div>
}

export function ChatOpportunityDestination({ catalog, destination, disabled, onChange }: {
  catalog: ReturnType<typeof useChatPipelines>
  destination: OpportunityDestination
  disabled: boolean
  onChange: (value: OpportunityDestination) => void
}) {
  const { pipelines, loading } = catalog
  const current = pipelines.find(item => item.id === destination.pipelineId)
  const stages = initialStages(current)
  const field = 'mt-1 block h-11 w-full rounded-xl border border-slate-300 bg-white px-2 text-sm font-normal text-slate-800 focus:border-emerald-600 focus:ring-2 focus:ring-emerald-100 disabled:bg-slate-50'
  return <>
    <label className="block text-xs font-semibold text-slate-700">Pipeline
      <select value={destination.pipelineId} disabled={disabled || loading} className={field}
        onChange={event => onChange({ pipelineId: event.target.value, stageId: '' })}>
        <option value="">Predeterminado de la cuenta</option>
        {destination.pipelineId && !current && <option value={destination.pipelineId} disabled>Pipeline no disponible</option>}
        {pipelines.map(pipeline => <option key={pipeline.id} value={pipeline.id} disabled={!initialStages(pipeline).length}>{pipeline.name}{initialStages(pipeline).length ? '' : ' · Sin etapas activas'}</option>)}
      </select>
    </label>
    <label className="block text-xs font-semibold text-slate-700">Etapa inicial
      <select value={destination.stageId} disabled={disabled || !current || !stages.length} className={field}
        onChange={event => onChange({ ...destination, stageId: event.target.value })}>
        <option value="">{destination.pipelineId ? 'Elige una etapa activa' : 'Destino de entrada de la cuenta'}</option>
        {stages.map(stage => <option key={stage.id} value={stage.id}>{stage.name}</option>)}
      </select>
    </label>
    <PipelineFeedback catalog={catalog} />
  </>
}
