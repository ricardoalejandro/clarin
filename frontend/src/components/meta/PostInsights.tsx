'use client'

import { useId, useState, type ReactNode } from 'react'
import { BarChart3, ChevronDown, RefreshCw } from 'lucide-react'
import { Spinner } from './Controls'
import { dateLabel, type Page, type Platform, type Report } from './model'
import { messageFor, type Studio } from './useStudio'

type PostStats = {
  platform: Platform
  page_id: string
  instagram_id: string
  post_id: string
  period: 'lifetime'
  checked_at: string
  metrics: Record<string, number>
}

const labels = {
  instagram: [
    ['views', 'Visualizaciones'],
    ['viewers', 'Cuentas únicas estimadas'],
    ['total_interactions', 'Interacciones netas'],
    ['saved', 'Veces que se guardó'],
    ['shares', 'Veces que se compartió'],
  ],
  facebook: [
    ['post_media_view', 'Visualizaciones totales'],
    ['post_total_media_view_unique', 'Espectadores únicos'],
    ['post_reactions_like_total', 'Me gusta y Me importa'],
    ['post_reactions_love_total', 'Me encanta'],
    ['post_reactions_wow_total', 'Me asombra'],
  ],
} as const

function Summary({ stats }: { stats: PostStats }) {
  const instagram = stats.platform === 'instagram'
  const rows = labels[stats.platform].filter(([key]) => Number.isSafeInteger(stats.metrics[key]) && stats.metrics[key] >= 0)
  return <>
    <p className="font-medium text-slate-800">{instagram ? 'Actividad orgánica' : 'Actividad en Facebook'}</p>
    {rows.length ? <>
      <dl className="divide-y divide-slate-200/70">
        {rows.map(([key, name]) => <div key={key} className="flex flex-wrap items-baseline justify-between gap-x-2 py-1.5">
          <dt className="min-w-0 text-slate-600">{name}</dt>
          <dd className="font-semibold tabular-nums text-slate-900">{stats.metrics[key].toLocaleString('es-PE')}</dd>
        </div>)}
      </dl>
      <p className="text-slate-600">Desde la publicación.{!instagram && ' Los totales pueden incluir anuncios.'}</p>
    </> : <p className="text-slate-600">Meta aún no ofrece estadísticas para esta publicación.</p>}
    <p className="text-slate-500">Consulta del <time dateTime={stats.checked_at}>{dateLabel(stats.checked_at, true)}</time></p>
  </>
}

interface Props {
  page: Page
  generation: string
  post: Report
  platform: Platform
  studio: Studio
  expanded: boolean
  toggle: () => void
  action?: ReactNode
}

export function PostInsights({ studio, generation, page, platform, post, expanded, toggle, action }: Props) {
  const id = useId()
  const instagram = platform === 'instagram' ? page.instagram_id : ''
  const scope = [generation, platform, page.id, instagram, post.id].join('/')
  const [answer, setAnswer] = useState<{ scope: string; stats?: PostStats; error?: string }>()
  const { stats, error } = answer?.scope === scope ? answer : {}
  const busy = studio.busy.has('post-insights')
  const read = async () => {
    if (busy || studio.busy.has('recent')) return
    setAnswer(undefined)
    try {
      const res = await studio.request<{ generation: string; insights: PostStats }>('post-insights', '/insights',
        { generation, platform, page_id: page.id, instagram_id: instagram, post_id: post.id })
      const value = res.insights
      if (res.generation !== generation || !value || value.platform !== platform || value.page_id !== page.id ||
        value.post_id !== post.id || value.instagram_id !== instagram || value.period !== 'lifetime' ||
        !value.metrics || !Number.isFinite(Date.parse(value.checked_at))) {
        throw new Error('Actualiza las publicaciones y vuelve a consultar las estadísticas.')
      }
      setAnswer({ scope, stats: value })
    } catch (err) { setAnswer({ scope, error: messageFor(err) }) }
  }
  return <div className="min-w-0">
    <div className="flex flex-wrap items-center justify-between gap-x-2">
      <button type="button" aria-expanded={expanded} aria-controls={expanded ? id : undefined}
        className="inline-flex min-h-10 items-center gap-1.5 rounded-lg px-1 text-xs font-medium text-emerald-800 hover:bg-emerald-50 disabled:opacity-60"
        disabled={!expanded && (busy || studio.busy.has('recent'))}
        onClick={() => { toggle(); if (!expanded) void read() }}>
        <BarChart3 size={15} aria-hidden />Estadísticas
        <ChevronDown size={14} aria-hidden className={expanded ? 'rotate-180' : ''} />
      </button>
      {action}
    </div>
    {expanded && <div id={id} aria-live="polite" aria-busy={busy}
      className="space-y-1.5 rounded-xl bg-slate-50 p-3 text-xs leading-5 [overflow-wrap:anywhere]">
      {busy ? <div className="flex items-center gap-2 text-slate-600"><Spinner />Consultando en Meta…</div> :
        error ? <p className="text-amber-900">{error}</p> : stats && <Summary stats={stats} />}
      {!busy && <button type="button" disabled={studio.busy.has('recent')} onClick={() => void read()}
        className="inline-flex min-h-9 items-center gap-1.5 font-medium text-emerald-800 hover:underline">
        <RefreshCw size={13} aria-hidden />{error ? 'Volver a consultar' : 'Actualizar estadísticas'}
      </button>}
    </div>}
  </div>
}
