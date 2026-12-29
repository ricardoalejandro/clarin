'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import {
  ArrowUpRight, BarChart3, ChevronRight, CircleDollarSign, Eye, FolderKanban,
  Grid2X2, Megaphone, MousePointer2, Play, Save, Search, ShieldCheck, Users, X,
} from 'lucide-react'
import { useDebouncedValue } from '@/lib/useDebouncedValue'
import { accountFromRow } from './adSteps'
import { firstGuidedProblem } from './adGuidance'
import { AdRecovery } from './AdRecovery'
import { AdFields } from './AdFields'
import { AdResultView } from './AdResultView'
import { blankArguments, category, creationArguments, creationNotice, fieldTitle, firstMissing, pausedCreation, sortTools, toolTitle, workflow } from './ads'
import { InlineError, NetworkIcon, Spinner, field, panel, subtle } from './Controls'
import { expired, modeLabels, parseArguments, type AdDraft, type AdResult, type Fields, type SaveRequest, type Tool } from './model'
import { StudioDialog, studioField, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { messageFor, type Studio } from './useStudio'

export function emptyAd(tool: Tool, context: Fields = {}): AdDraft {
  return { id: crypto.randomUUID(), revision: 0, dirty: false, name: tool.name, title: '', raw: JSON.stringify(blankArguments(tool, context), null, 2), json: false }
}

function Intro({ connect, connected, loading }: { connect: () => void; connected: boolean; loading: boolean }) {
  return <section className={panel + ' mx-auto grid max-w-4xl overflow-hidden [@container(min-width:730px)]:grid-cols-[1.15fr_1fr]'}>
    <div className="flex flex-col items-start justify-center gap-4 p-6 sm:p-9">
      <NetworkIcon platform="ads" />
      <h2 className="text-xl font-semibold tracking-tight">Publicidad en Meta</h2>
      <p className="text-sm leading-6 text-slate-600">Consulta tus resultados, prepara campañas y decide cuándo activarlas. Meta mostrará las herramientas disponibles para tus cuentas.</p>
      <p className="flex items-center gap-2 text-[13px] font-medium text-emerald-800"><ShieldCheck size={17} aria-hidden />Cada activación requiere tu confirmación.</p>
      <button type="button" disabled={loading} className={studioPrimary} onClick={connect}>{loading ? <><Spinner />Consultando herramientas</> :
        <>{connected ? 'Revisar conexión' : 'Conectar Meta Ads'} <ArrowUpRight size={16} aria-hidden /></>}</button>
    </div>
    <div aria-hidden className="flex min-h-52 flex-col justify-center gap-3 bg-gradient-to-br from-slate-100 via-blue-50 to-indigo-100/80 px-8 py-7">
      {[[FolderKanban, 'Campañas'], [Users, 'Públicos'], [BarChart3, 'Rendimiento']].map(([Glyph, label], i) => {
        const Icon = Glyph as typeof Users
        return <div key={i} className={'flex w-[91%] items-center gap-3 rounded-2xl border border-white bg-white/95 p-3 shadow-[0_10px_26px_-16px_rgba(52,73,116,.32)] ' + (i === 1 ? 'self-end' : '')}>
          <span className={'flex size-9 items-center justify-center rounded-xl ' + ['bg-blue-50 text-blue-600','bg-violet-50 text-violet-600','bg-emerald-50 text-emerald-700'][i]}><Icon size={18} /></span>
          <span className="text-[13px] font-medium text-slate-700">{String(label)}</span>
          <ChevronRight className="ml-auto text-slate-300" size={17} />
        </div>
      })}
    </div>
  </section>
}

function CatalogPicker({ tools, selected, select, close }: { tools: Tool[]; selected: string; select: (tool: Tool) => void; close: () => void }) {
  const [search, setSearch] = useState('')
  const [term] = useDebouncedValue(search)
  const [group, setGroup] = useState('')
  const categories = [...new Set(tools.map(category))]
  const normalize = (s: string) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g,'')
  const filtered = tools.filter(t => (!group || category(t) === group) && normalize(toolTitle(t.name, t) + ' ' + t.name + ' ' + category(t)).includes(normalize(term.trim())))
  return <StudioDialog title="Herramientas de publicidad" caption="Según tu autorización y los activos disponibles en Meta." wide onClose={close}>
    <div className="relative">
      <Search className="absolute left-3 top-3.5 text-slate-500" size={16} />
      <input type="search" autoFocus aria-label="Buscar herramientas" value={search} onChange={e => setSearch(e.target.value)} className={studioField + ' !pl-9'} placeholder="Buscar por nombre o función…" />
    </div>
    <div className="my-3 flex gap-1 overflow-x-auto pb-1" aria-label="Categorías">
      {['', ...categories].map(key => <button key={key} type="button" aria-pressed={key === group} onClick={() => setGroup(key)}
        className={'min-h-10 shrink-0 rounded-full px-3 text-xs font-medium ' + (group === key ? 'bg-emerald-50 text-emerald-800' : 'text-slate-500 hover:bg-slate-50')}>{key || 'Todas'}</button>)}
    </div>
    <div key={group + term} className="max-h-[min(49dvh,440px)] overflow-y-auto overscroll-contain" aria-busy={search !== term}>
      {!filtered.length && <p className="py-10 text-center text-sm text-slate-500">No hay herramientas con ese nombre en tu conexión.</p>}
      {filtered.map(tool => <button type="button" key={tool.name} aria-pressed={tool.name === selected}
        disabled={search !== term} onClick={() => select(tool)}
        className={'flex w-full items-center gap-2 rounded-xl px-3 py-2.5 text-left ' + (tool.name === selected ? 'bg-emerald-50' : 'hover:bg-slate-50')}>
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-medium text-slate-900">{toolTitle(tool.name, tool)}</div>
          <div className="mt-0.5 truncate text-xs text-slate-500">{category(tool)} · {tool.name}</div>
        </div>
        <span className={'max-w-[35%] text-right text-xs ' + (tool.mode === 'spend' || tool.mode === 'delete' ? 'text-amber-800' : 'text-slate-500')}>{modeLabels[tool.mode]}</span>
        <ChevronRight size={15} className="shrink-0 text-slate-400" aria-hidden />
      </button>)}
    </div>
  </StudioDialog>
}

interface Props {
  studio: Studio
  draft?: AdDraft
  edit: (d: AdDraft) => void
  choose: (d: AdDraft) => void
  discard: () => void
  context: Fields
  setContext: (value: Fields) => void
  submit: (req: SaveRequest) => Promise<void>
  connect: () => void
}

export function AdsWorkspace({ studio, draft, edit, choose, context, setContext, submit, connect, discard }: Props) {
  const [chooser, setChooser] = useState(false)
  const [error, setError] = useState('')
  const [output, setOutput] = useState<{ id: string; raw: string; data: AdResult }>()
  const results = useRef<HTMLDivElement>(null)
  const data = studio.overview!
  const grant = data.connections.find(item => item.provider === 'ads')
  const current = studio.catalogs.ads
  const tools = useMemo(() => sortTools(current?.catalog.tools || []), [current])
  const busy = studio.busy.has('query') || studio.busy.has('save')
  const active = tools.find(row => row.name === draft?.name)
  const raw = draft?.raw
  const parsed = useMemo(() => raw ? parseArguments(raw) : undefined, [raw])
  const args = useMemo(() => active && parsed ? creationArguments(active, parsed) : undefined, [active, parsed])
  const pause = active && args && pausedCreation(active.name) ? creationNotice(args) : undefined
  const valid = grant && !expired(grant) && current?.connection.generation === grant.generation
  const write = !!(valid && grant.can_write && data.can_publish)
  useEffect(() => {
    if (!draft && tools.length) edit(emptyAd(tools[0], context))
  }, [draft, tools, edit, context])
  useEffect(() => { setOutput(undefined); setError('') }, [draft?.id])
  const recovery = draft && (draft.needsReview || draft.dirty && (!valid || !active)) ?
    <AdRecovery key={draft.id} draft={draft} busy={busy} ready={data.ready} available={!!(valid && active)}
      edit={edit} discard={discard} submit={submit} /> : null
  if (!valid || !tools.length) return <div className="space-y-4">{recovery}
    <Intro connect={connect} connected={!!grant} loading={studio.busy.has('catalog:ads')} /></div>
  const select = (tool: Tool, defaults: Fields = context) => {
    setChooser(false)
    if (tool.name !== active?.name || defaults !== context) choose(emptyAd(tool, defaults))
  }
  const catalog = <button type="button" disabled={busy} className={studioSecondary + ' !text-[13px]'} onClick={() => setChooser(true)}>
    <Grid2X2 size={16} aria-hidden />Todas las herramientas
  </button>
  const showResult = !recovery && output && !draft?.incomplete && output.id === draft?.id && output.raw === draft?.raw
  async function run(review = false) {
    if (!draft || !active || !grant || busy) return
    setError('')
    if (draft.incomplete) {
      setError('Completa el JSON de «' + fieldTitle(Object.keys(draft.incomplete)[0]) + '» o deja el campo en blanco.')
      return
    }
    if (!args) { setError('Revisa los parámetros JSON.'); return }
    if (review && pause?.problem) return
    const missing = firstMissing(active, args)
    if (missing && (review || active.mode === 'read')) { setError('Completa el campo «' + fieldTitle(missing) + '».'); return }
    if (review || active.mode === 'read') {
      const problem = firstGuidedProblem(active, args)
      if (problem) { setError(problem); return }
    }
    const request = { action: active.name, generation: grant.generation, arguments: args }
    if (args !== parsed) edit({ ...draft, raw: JSON.stringify(args, null, 2), dirty: true })
    try {
      if (active.mode === 'read') {
        const response = await studio.request<{output: AdResult}>('query', '/query', request)
        setOutput({ id: draft.id, raw: draft.raw, data: response.output })
        requestAnimationFrame(() => {
          const box = results.current?.getBoundingClientRect()
          if (box && box.top > window.innerHeight - 170) results.current?.scrollIntoView({ block: 'start' })
        })
      } else await submit({
        ...request, id: draft.id, revision: draft.revision, title: draft.title.trim() || toolTitle(active.name, active),
        provider: 'ads', review,
      })
    } catch (e) { setError(messageFor(e)) }
  }

  const shortcuts = ['ads_get_ad_entities', 'ads_boost_ig_post', 'ads_get_ad_account_custom_audiences', 'ads_library_search', 'ads_insights_performance_trend']
    .map(name => tools.find(tool => name === tool.name)).filter((v): v is Tool => !!v)

  return <div className="space-y-4">
    <section className={panel + ' p-4 sm:p-5'}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5"><NetworkIcon platform="ads" />
          <div><h2 className="text-base font-semibold tracking-tight text-slate-900">Meta Ads</h2>
            <p className="text-xs text-slate-500">{tools.filter(t => !t.name.startsWith('clarin_')).length} herramientas MCP · {write ? 'Lectura y gestión' : 'Solo lectura'}</p></div>
        </div>
        {catalog}
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-1.5">
        {workflow.map(([name, label], i) => {
          const tool = tools.find(row => row.name === name)
          if (!tool) return null
          return <button key={name} type="button" disabled={busy} aria-pressed={active?.name === name}
            onClick={() => select(tool)} className={'flex min-h-11 items-center gap-2 rounded-xl px-2.5 text-[13px] font-medium transition-colors motion-reduce:transition-none ' +
              (active?.name === name ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50')}>
            <span className={'flex size-5 items-center justify-center rounded-full text-[11px] ' + (active?.name === name ? 'bg-emerald-700 text-white' : 'bg-slate-100 text-slate-600')}>
              {i === workflow.length - 1 ? <Play size={10} fill="currentColor" /> : i + 1}</span>{label}
          </button>
        })}
      </div>
      {!!context.account_id && <button className="mt-2 inline-flex min-h-9 max-w-full items-center gap-2 rounded-lg bg-blue-50 px-3 text-xs text-blue-900"
        type="button" onClick={() => setContext({})} title="Olvidar selección para los próximos formularios">
        <span className="truncate">Cuenta · {String(context.account_id)}</span><X size={14} aria-hidden />
      </button>}
    </section>
    <div className="grid items-start gap-4 [@container(min-width:870px)]:grid-cols-[minmax(0,1.2fr)_minmax(320px,1fr)]">
      {recovery ?? (draft && active ? <section className={panel + ' overflow-hidden'}>
        <div className="border-b border-slate-100 p-4 sm:p-5">
          <h3 className="font-semibold text-slate-900">{toolTitle(active.name, active)}</h3>
          <details className="mt-1 text-xs leading-5 text-slate-500"><summary className="cursor-pointer break-all">{active.name}</summary>
            <p className="mt-1 whitespace-pre-line text-[13px] leading-5 [overflow-wrap:anywhere]">{active.description}</p></details>
          {active.name === 'ads_create_upload_url' && <p className="mt-3 rounded-xl bg-slate-50 p-3 text-[13px] leading-5 text-slate-700">
            Esta herramienta solo solicita un enlace temporal. Indica el nombre, el tipo MIME y el tamaño del archivo en bytes.
            Completa la carga fuera de Clarín siguiendo las instrucciones de Meta. Los archivos privados del editor no se envían.
          </p>}
          {active.name === 'ads_get_ad_preview' && <p className="mt-3 rounded-xl bg-slate-50 p-3 text-[13px] leading-5 text-slate-700">
            Si Meta devuelve un enlace de vista previa verificado, ábrelo con tu sesión de Facebook.
            Por seguridad, el HTML se muestra como texto. Si no aparece el enlace, revisa el anuncio en el Administrador de anuncios de Meta.
          </p>}
        </div>
        <fieldset disabled={busy} className="min-w-0 space-y-3 p-4 sm:p-5">
          {active.mode !== 'read' && <label className={field}>Título en Clarín
            <input className={studioField + ' mt-1'} maxLength={120} value={draft.title} onChange={event => edit({ ...draft, dirty: true, title: event.target.value })} placeholder={toolTitle(active.name, active)} /></label>}
          <AdFields key={draft.id} tool={active} draft={draft} edit={d => {
            setError('')
            edit({ ...draft, ...d, dirty: draft.dirty || (d.raw !== undefined && active.mode !== 'read') })
          }} />
          {pause && (pause.problem ? <InlineError message={pause.text} /> :
            <p className="flex gap-2 rounded-xl bg-emerald-50 p-3 text-[13px] leading-5 text-emerald-900"><ShieldCheck size={17} className="mt-0.5 shrink-0" aria-hidden />{pause.text}</p>)}
          {active.mode === 'spend' && <p className="flex gap-2 rounded-xl bg-amber-50 p-3 text-[13px] leading-5 text-amber-900">
            <CircleDollarSign size={17} className="mt-0.5 shrink-0" aria-hidden />Esta acción puede iniciar un gasto o cambiar tus límites. Revisa la cuenta, el presupuesto y la vigencia.</p>}
          {active.mode === 'audience' && <p className={subtle}>Usa datos autorizados y preparados en el formato que exige Meta. No pegues teléfonos ni correos en texto plano.</p>}
          {active.mode !== 'read' && !write && <button type="button" className="text-left text-[13px] font-medium text-emerald-800" onClick={connect}>Revisa el permiso de gestión para enviar cambios.</button>}
          <InlineError message={error} />
        </fieldset>
        <div className="flex flex-wrap items-center justify-end gap-2 border-t border-slate-100 px-4 py-3">
          {active.mode === 'read' ? <button type="button" className={studioPrimary} onClick={() => void run()} disabled={busy}>{busy ? <Spinner /> : <Search size={16} aria-hidden />}Consultar</button> :
            <>
              <button type="button" className={studioQuiet} disabled={busy || !data.ready} onClick={() => void run()}><Save size={16} aria-hidden />Guardar borrador</button>
              <button type="button" className={studioPrimary} disabled={busy || !write || pause?.problem} onClick={() => void run(true)}>{busy ? <Spinner /> : <Eye size={16} aria-hidden />}Revisar</button>
            </>}
        </div>
      </section> : <div className={panel + ' p-5 text-sm'}>Elige una herramienta disponible en tu conexión.</div>)}
      <div ref={results} className="min-w-0 scroll-mt-4 space-y-4">
        {showResult && <div className={panel + ' p-4'}><AdResultView output={output.data} action={active?.name} useRow={active?.name === 'ads_get_ad_accounts' ? row => {
          const next = accountFromRow(row)
          if (!next) { setError('Comprueba el identificador de la cuenta en Meta antes de continuar.'); return }
          setContext(next)
          const tool = tools.find(row => row.name === 'ads_get_ad_entities') || tools.find(row => row.name === 'ads_create_campaign')
          if (tool) select(tool, next)
        } : undefined} /></div>}
        {!!shortcuts.length && <section className={panel + ' p-4'}>
          <h3 className="mb-2 text-sm font-semibold text-slate-900">Accesos rápidos</h3>
          {shortcuts.map(tool => {
            const Icon = tool.name.includes('audience') ? Users : tool.name.includes('boost') ? Megaphone : tool.name.includes('library') ? Search : BarChart3
            return <button type="button" key={tool.name} onClick={() => select(tool)} disabled={busy} aria-pressed={tool.name === active?.name}
              className={'flex min-h-12 w-full items-center gap-2.5 rounded-xl p-2 text-left text-[13px] ' + (active?.name === tool.name ? 'bg-emerald-50 text-emerald-800' : 'hover:bg-slate-50')}>
              <Icon size={17} className="shrink-0 text-slate-500" aria-hidden />{toolTitle(tool.name, tool)}<ChevronRight size={15} className="ml-auto shrink-0 text-slate-400" aria-hidden />
            </button>
          })}
        </section>}
        {!showResult && <p className={subtle + ' flex gap-2 px-2'}><MousePointer2 className="mt-0.5 shrink-0" size={16} aria-hidden />Elige una cuenta en los resultados para reutilizar su identificador en los siguientes formularios.</p>}
      </div>
    </div>
    {chooser && <CatalogPicker tools={tools} selected={draft?.name || ''} select={select} close={() => setChooser(false)} />}
  </div>
}
