import type { TaskWorkSummary } from '@/types/task'

export default function TaskSummaryView({ summary }: { summary: TaskWorkSummary | null }) {
  if (!summary) return <p role="status" className="p-6 text-sm text-slate-600">Cargando resumen…</p>

  const statusGroups = summary.by_status || []
  const maxStatus = Math.max(1, ...statusGroups.map(item => item.count))
  const workload = summary.by_owner || []
  const maxWork = Math.max(1, ...workload.map(item => item.count))
  const completion = summary.total ? Math.round((summary.done / summary.total) * 100) : 0
  const progress = Math.round(summary.progress || 0)
  const indicators = [
    ['Total', summary.total, 'text-slate-900'],
    ['Completadas', summary.done, 'text-emerald-700'],
    ['En curso', summary.active, 'text-blue-700'],
    ['Vencidas', summary.overdue, 'text-rose-700'],
  ] as const

  return <div data-task-summary className="min-w-0 space-y-3 pb-5 [container-type:inline-size]">
    <dl aria-label="Indicadores de tareas" className="grid min-w-0 grid-cols-2 gap-2 [@container(min-width:680px)]:grid-cols-5 [@container(min-width:680px)]:gap-3">
      {indicators.map(([label, value, color]) => <div key={label} className="min-w-0 rounded-2xl border border-slate-200 bg-white px-3.5 py-3 [@container(min-width:680px)]:p-4">
        <dt className="text-xs font-semibold text-slate-600">{label}</dt>
        <dd className={`mt-1 text-xl font-bold tabular-nums [overflow-wrap:anywhere] [@container(min-width:680px)]:text-2xl ${color}`}>{value || 0}</dd>
      </div>)}
      <div className="col-span-2 flex min-w-0 items-center gap-3 rounded-2xl border border-slate-200 bg-white px-3.5 py-3 [@container(min-width:680px)]:col-span-1 [@container(min-width:680px)]:block [@container(min-width:680px)]:p-4">
        <dt className="text-xs font-semibold text-slate-600">Progreso medio</dt>
        <dd className="flex min-w-0 flex-1 items-center gap-3 text-base font-bold tabular-nums text-violet-700 [@container(min-width:680px)]:mt-1 [@container(min-width:680px)]:text-2xl">
          <span aria-hidden className="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-violet-100 [@container(min-width:680px)]:order-last">
            <span className="block h-full rounded-full bg-violet-600" style={{ width: `${progress}%` }} />
          </span>
          {progress}%
        </dd>
      </div>
    </dl>

    <div className="grid min-w-0 grid-cols-1 gap-3 [@container(min-width:590px)]:grid-cols-2 [@container(min-width:890px)]:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_230px]">
      <section className="min-w-0 rounded-2xl border border-slate-200 bg-white p-4">
        <h3 className="text-sm font-semibold text-slate-900">Distribución por estado</h3>
        <div className="mt-4 space-y-4">
          {!statusGroups.length && <p className="text-xs text-slate-600">Sin tareas en esta vista.</p>}
          {statusGroups.map(status => <div key={status.id}>
            <div className="mb-1.5 flex flex-wrap justify-between gap-x-2 gap-y-1 text-xs">
              <span className="min-w-0 font-medium text-slate-700 [overflow-wrap:anywhere]">{status.name}</span>
              <span className="ml-auto font-bold tabular-nums text-slate-700">{status.count}</span>
            </div>
            <div aria-hidden className="h-2 rounded-full bg-slate-100">
              <div className="h-full rounded-full" style={{ width: `${(status.count / maxStatus) * 100}%`, backgroundColor: status.color }} />
            </div>
          </div>)}
        </div>
      </section>
      <section className="min-w-0 rounded-2xl border border-slate-200 bg-white p-4">
        <h3 className="text-sm font-semibold text-slate-900">Carga del equipo</h3>
        <div className="mt-4 space-y-4">
          {!workload.length && <p className="text-xs text-slate-600">Sin tareas asignadas en esta vista.</p>}
          {workload.map(item => <div key={item.id}>
            <div className="mb-1.5 flex flex-wrap justify-between gap-x-2 gap-y-1 text-xs">
              <span className="min-w-0 font-medium text-slate-700 [overflow-wrap:anywhere]">{item.name}</span>
              <span className={`ml-auto font-bold tabular-nums ${item.overdue ? 'text-rose-700' : 'text-slate-700'}`}>
                {item.count}{item.overdue ? ` · ${item.overdue} ${item.overdue === 1 ? 'vencida' : 'vencidas'}` : ''}
              </span>
            </div>
            <div aria-hidden className="h-2 rounded-full bg-slate-100">
              <div className={`h-full rounded-full ${item.overdue ? 'bg-rose-500' : 'bg-blue-500'}`} style={{ width: `${(item.count / maxWork) * 100}%` }} />
            </div>
          </div>)}
        </div>
      </section>
      <section className="flex min-w-0 items-center justify-center gap-4 rounded-2xl bg-slate-900 p-4 text-white [@container(min-width:590px)]:col-span-2 [@container(min-width:890px)]:col-span-1 [@container(min-width:890px)]:flex-col [@container(min-width:890px)]:text-center">
        <div className="flex size-20 shrink-0 items-center justify-center rounded-full p-2 [@container(min-width:890px)]:size-28 [@container(min-width:890px)]:p-3"
          style={{ background: `conic-gradient(#34d399 ${completion * 3.6}deg,#334155 0deg)` }}>
          <span className="flex size-full items-center justify-center rounded-full bg-slate-900 text-lg font-bold tabular-nums [@container(min-width:890px)]:text-2xl">{completion}%</span>
        </div>
        <div>
          <h3 className="text-sm font-semibold">Tareas completadas</h3>
          <p className="mt-1 text-xs leading-5 text-slate-300">{summary.owners === 1 ? '1 responsable' : `${summary.owners || 0} responsables`}</p>
        </div>
      </section>
    </div>
  </div>
}
