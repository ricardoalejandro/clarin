'use client'

import { useCallback, useEffect, useRef, useState } from 'react'
import { useDraftNavigation } from '@/hooks/useDraftNavigation'
import { AlertCircle, CheckCircle2, CircleHelp, Clock3, FilePenLine, Infinity as Meta, Megaphone, Plug, RefreshCw, X } from 'lucide-react'
import { Activity, OperationDialog } from './Activity'
import type { Promotion } from './instagramPromotion'
import { confirmedCreativeOrigin, nextAdStep, type CreativeOrigin } from './adSteps'
import { AdsWorkspace, emptyAd } from './AdsWorkspace'
import { Connections } from './Connections'
import { InlineError, Spinner, iconButton, panel, subtle } from './Controls'
import {
  expired, type AdDraft, type Fields, type Operation, type OperationData,
  type Owner, type Platform, type SaveRequest, type Section,
} from './model'
import { localDate } from './model'
import { adaptPost, copyGeneration, localCopy, type SocialEditorDraft } from './postAdaptation'
import { emptySocial, SocialComposer } from './SocialComposer'
import { StudioDialog, studioPrimary, studioSecondary } from './StudioDialog'
import { messageFor, useStudio, type Studio } from './useStudio'

const sections = [
  ['social','Publicaciones', FilePenLine],
  ['ads','Publicidad', Megaphone],
  ['activity','Actividad', Clock3],
  ['connections','Conexiones', Plug],
] as const

type Modal = { data: OperationData; confirming: boolean; opener: Element | null }
type Replace = { title: string; run: (current: Studio) => void }

export function MetaStudio(owner: Owner) {
  const studio = useStudio(owner)
  const data = studio.overview
  const [section, setSection] = useState<Section>('social')
  const [social, setSocial] = useState<SocialEditorDraft>()
  const [ad, setAd] = useState<AdDraft>()
  const [context, setContext] = useState<Fields>({})
  const [creativeOrigin, setCreativeOrigin] = useState<CreativeOrigin>()
  const [modal, setModal] = useState<Modal>()
  const [decisions, setDecisions] = useState(0)
  const [replacing, setReplacing] = useState<Replace>()
  const [help, setHelp] = useState(false)
  const [visited, setVisited] = useState<Set<Section>>(new Set(['social']))
  const [visible, setVisible] = useState(false)
  const view = useRef<HTMLDivElement>(null)
  const scroll = useRef<Partial<Record<Section, number>>>({})
  const connection = data?.connections.find(item => item.provider === section)
  const previousAds = useRef<string | undefined>(undefined)
  const dirty = !!(social?.dirty || ad?.dirty || ad?.incomplete)
  const pendingEditor = modal?.data.operation.provider === 'social' ? social : ad
  const preserveChanges = !!(pendingEditor && pendingEditor.id === modal?.data.operation.id &&
    (pendingEditor.dirty || ('incomplete' in pendingEditor && pendingEditor.incomplete)))
  const requestsPending = studio.busy.has('upload') || studio.busy.has('authorization') || studio.busy.has('save') || studio.busy.has('detail')
  const activeCount = data?.connections.filter(conn => !expired(conn)).length || 0
  const connect = () => change('connections')

  const change = (next: Section) => {
    if (section === next || requestsPending) return
    scroll.current[section] = view.current?.scrollTop || 0
    setVisited(prev => new Set([...prev, next]))
    setSection(next)
    setVisible(false)
  }
  useEffect(() => {
    if (view.current) view.current.scrollTop = scroll.current[section] || 0
    setVisible(true)
  }, [section])
  useEffect(() => {
    if (!social) setSocial(emptySocial())
  }, [social])
  useEffect(() => { studio.ensureCatalog(connection) }, [connection, studio.ensureCatalog])
  const adsConnection = data?.connections.find(conn => conn.provider === 'ads')
  const adsGeneration = adsConnection?.generation
  const step = modal?.data.operation.state === 'completed' && data?.can_publish && modal.data.generation === adsGeneration &&
    adsConnection && !expired(adsConnection) ? nextAdStep(modal.data, studio.catalogs.ads, creativeOrigin) : undefined
  useEffect(() => {
    if (previousAds.current && previousAds.current !== adsGeneration) {
      setAd(current => current?.dirty || current?.incomplete ? { ...localCopy(current), needsReview: true } : undefined)
      setContext({})
      setCreativeOrigin(undefined)
      setModal(undefined)
      setReplacing(undefined)
    }
    previousAds.current = adsGeneration
  }, [adsGeneration])
  const exit = useDraftNavigation(dirty && !!data && !!social && !studio.blocked, social, ad)

  const submit = useCallback(async (body: SaveRequest) => {
    const opener = document.activeElement
    const result = await studio.request<OperationData>('save', '/operations', body)
    const row = result.operation
    if (!row || row.id !== body.id || row.provider !== body.provider || row.revision <= body.revision || row.state !== (body.review ? 'review' : 'draft')) {
      throw new Error('Verifica el estado del borrador en Actividad.')
    }
    studio.update(row)
    if (body.provider === 'social') setSocial(current => current?.id === row.id ?
      { ...current, revision: row.revision, dirty: false, reviewGeneration: body.review ? body.generation : undefined } : current)
    else setAd(current => current?.id === row.id ? { ...current, revision: row.revision, dirty: false } : current)
    if (body.review) setModal({ data: result, confirming: true, opener })
    else studio.setNotice({ type: 'ok', text: 'Borrador guardado en Actividad.' })
  }, [studio.request, studio.update, studio.setNotice])

  const detail = async (op: Operation) => {
    try {
      const opener = document.activeElement
      const result = await studio.request<OperationData>('detail', '/operations/' + op.id)
      if (!result?.operation || result.operation.id !== op.id) throw new Error('No se pudo verificar la operación.')
      studio.update(result.operation)
      if (result.operation.provider === 'social' && data?.can_publish) {
        studio.ensureCatalog(data.connections.find(conn => conn.provider === 'social'))
      }
      if (result.operation.provider === 'ads' && result.operation.state === 'completed' && result.generation === adsGeneration && data?.can_publish) {
        studio.ensureCatalog(adsConnection)
      }
      setModal({ data: result, confirming: false, opener })
    } catch (e) { studio.setNotice({ type: 'error', text: messageFor(e) }) }
  }
  function replace(section: 'social'|'ads', run: Replace['run']) {
    const current = section === 'social' ? social : ad
    if (current?.dirty || (section === 'ads' && ad?.incomplete)) setReplacing({ title: 'Hay cambios sin guardar', run })
    else run(studio)
  }
  function copyPost(source: OperationData, target: Platform) {
    const generation = copyGeneration(source, target, data, studio.catalogs.social)
    if (requestsPending || !generation) return
    setModal(undefined)
    replace('social', current => {
      const post = source.content.post
      if (!post || generation !== copyGeneration(source, target, current.overview, current.catalogs.social)) {
        current.setNotice({ type: 'error', text: 'La conexión o la publicación cambió. Abre de nuevo el detalle en Actividad.' })
        return
      }
      setSocial(adaptPost(post, target, generation, !!current.overview?.media_ready))
      current.setNotice(undefined)
      scroll.current.social = 0
      change('social')
    })
  }
  function resume({ data: { operation: op, content, generation }, confirming }: Modal) {
    setModal(undefined)
    if (confirming) return
    replace(op.provider, () => {
      const revision = { id: op.id, revision: op.revision, title: op.title, dirty: false }
      if (op.provider === 'social' && content.post) setSocial({ ...revision, reviewGeneration: op.state === 'review' ? generation : undefined,
        post: { ...content.post, media: content.post.media || [] }, scheduled: !!op.scheduled_at, schedule: localDate(op.scheduled_at), files: {} })
      if (op.provider === 'ads') setAd({ ...revision, name: op.action, raw: JSON.stringify(content.arguments || {}, null, 2), json: false })
      scroll.current[op.provider] = 0
      change(op.provider)
    })
  }
  function preparePromotion(next: Promotion) {
    if (requestsPending || !data?.can_publish || !adsConnection?.can_write ||
      expired(adsConnection) || next.generation !== adsConnection.generation) return
    replace('ads', () => {
      const draft = emptyAd(next.tool)
      setAd({ ...draft, raw: JSON.stringify(next.input, null, 2), dirty: true })
      setContext({})
      setCreativeOrigin(undefined)
      scroll.current.ads = 0
      change('ads')
    })
  }
  function prepareNext() {
    if (!step || step.generation !== adsGeneration) return
    setModal(undefined)
    replace('ads', () => {
      const next = emptyAd(step.tool, step.context)
      setCreativeOrigin(undefined)
      setContext({ ...step.context, generation: step.generation, draft: next.id })
      setAd(next)
      scroll.current.ads = 0
      change('ads')
    })
  }
  function concluded(op: Operation | undefined, cancelled: boolean) {
    const key = modal?.data.operation.id
    const keep = cancelled && preserveChanges
    setModal(undefined)
    setDecisions(n => n + 1)
    if (social && key === social.id) setSocial(keep ? { ...localCopy(social), reviewGeneration: undefined } : emptySocial(social.post.platform))
    if (ad && key === ad.id) {
      setAd(keep ? localCopy(ad) : undefined)
      setCreativeOrigin(!cancelled && op?.id === key ? confirmedCreativeOrigin(op, adsGeneration, context) : undefined)
      setContext({})
    }
    if (op) studio.update(op)
    else void studio.activity().catch(() => studio.setNotice({ type: 'error', text: 'Actualiza Actividad para comprobar la cancelación.' }))
    const cancelledText = keep ? 'Operación cancelada. Tus cambios siguen en ' + (key === social?.id ? 'Publicaciones' : 'Publicidad') + ' como borrador local.' : 'Operación cancelada.'
    studio.setNotice({ type: 'ok', text: cancelled ? cancelledText : op?.state === 'scheduled' ? 'Publicación programada en Clarín.' : 'Solicitud en cola. Verifica el resultado en Actividad.' })
    change('activity')
  }
  if (studio.blocked) return <div role="alert" className="m-auto max-w-sm p-6 text-sm">Tu sesión o los permisos de Meta han cambiado. Actualiza la página para continuar.</div>
  if (!data || !social) return <div className="m-auto max-w-md p-5 text-sm">
    {studio.loadError ? <div className="space-y-3"><InlineError message={studio.loadError} />
      <button type="button" className={studioSecondary} onClick={() => void studio.load()}>Volver a intentar</button></div> :
      <div role="status" className="flex items-center gap-2 text-slate-600"><Spinner />{studio.busy.has('authorization') ? 'Verificando la conexión…' : 'Abriendo Estudio Meta…'}</div>}
  </div>
  return <section aria-label="Estudio Meta" className="flex min-h-0 min-w-0 flex-1 flex-col bg-slate-50 text-slate-800 [container-type:inline-size] [&_button:focus-visible]:outline [&_button:focus-visible]:outline-2 [&_button:focus-visible]:outline-offset-[-2px] [&_button:focus-visible]:outline-emerald-600">
    <header className="shrink-0 border-b border-slate-200 bg-white px-3 sm:px-5">
      <div className="mx-auto flex max-w-[1250px] flex-wrap items-center justify-between gap-x-4 pt-2 [@container(min-width:1040px)]:pt-0">
        <div className="flex min-w-0 items-center gap-2.5 py-1">
          <span className="flex size-10 shrink-0 items-center justify-center rounded-2xl bg-blue-50 text-[#0866ff]"><Meta size={28} strokeWidth={2.5} aria-hidden /></span>
          <div><h1 className="text-lg font-semibold tracking-tight text-slate-900">Estudio Meta</h1>
            <p className="hidden text-xs text-slate-500 [@container(min-width:480px)]:block">Contenido y campañas</p></div>
        </div>
        <nav aria-label="Herramientas de Meta" className="order-last flex w-full items-center justify-between gap-1 [@container(min-width:510px)]:justify-start [@container(min-width:1040px)]:order-none [@container(min-width:1040px)]:w-auto">
          {sections.map(([key, label, Icon]) => <button type="button" key={key} onClick={() => change(key)} disabled={requestsPending && section !== key}
            aria-current={section === key ? 'page' : undefined}
            className={'relative flex min-h-14 min-w-0 flex-1 flex-col items-center justify-center gap-1 border-b-2 [@container(max-width:359px)]:flex-auto px-0.5 py-2 text-[11px] font-medium transition-colors disabled:opacity-60 motion-reduce:transition-none [@container(min-width:510px)]:flex-none [@container(min-width:510px)]:flex-row [@container(min-width:510px)]:gap-1.5 [@container(min-width:510px)]:px-2 [@container(min-width:510px)]:text-[13px] [@container(min-width:650px)]:px-3.5 [@container(min-width:1040px)]:min-h-[76px] ' +
              (key === section ? 'border-emerald-600 text-emerald-800' : 'border-transparent text-slate-500 hover:text-slate-900')}>
            <Icon size={16} aria-hidden /><span className="[@container(max-width:359px)]:tracking-tight">{label}</span>
          </button>)}
        </nav>
        <div className="flex shrink-0 items-center gap-1">
          <button type="button" title="Ver conexiones" className="hidden min-h-10 items-center gap-2 rounded-full border border-slate-200 px-3 text-xs font-medium hover:bg-slate-50 [@container(min-width:410px)]:flex" onClick={connect}>
            <span className={'size-2 rounded-full ' + (activeCount === 0 ? 'bg-slate-400' : 'bg-emerald-500')} />{activeCount === 0 ? 'Sin conectar' : activeCount === 1 ? '1 conexión' : '2 conexiones'}
          </button>
          <button type="button" aria-label="Cómo funciona el estudio" className={iconButton} onClick={() => setHelp(true)}><CircleHelp size={18} /></button>
        </div>
      </div>
    </header>
    <div ref={view} className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-3 pb-[max(1rem,env(safe-area-inset-bottom))] sm:p-5">
      <div className="mx-auto max-w-[1250px] space-y-4 [container-type:inline-size]">
        {(studio.notice || studio.loadError) && <div className={'flex min-h-11 items-center gap-2 rounded-xl border pl-3 text-[13px] ' +
          (studio.notice?.type === 'ok' ? 'border-emerald-100 bg-emerald-50 text-emerald-900' : 'border-rose-100 bg-rose-50 text-rose-800')}>
          {studio.notice?.type === 'ok' ? <CheckCircle2 size={16} className="shrink-0" /> : <AlertCircle size={16} className="shrink-0" />}
          <p role={studio.notice?.type === 'ok' ? 'status' : 'alert'} className="min-w-0 flex-1">{studio.notice?.text || studio.loadError}</p>
          {studio.loadError ? <button type="button" className={iconButton} onClick={() => void studio.load()} aria-label="Actualizar"><RefreshCw size={16} /></button> :
            <button type="button" className={iconButton} onClick={() => studio.setNotice(undefined)} aria-label="Cerrar aviso"><X size={16} /></button>}
        </div>}
        {!data.ready && section !== 'connections' && <div className={panel + ' flex flex-wrap items-center gap-x-3 px-4 py-2'}>
          <p className={subtle + ' mr-auto'}>Puedes preparar una vista previa. Para guardar o conectar Meta, configura el cifrado en el servidor.</p>
          <button type="button" className="min-h-10 text-[13px] font-medium text-emerald-800" onClick={connect}>Ver configuración</button></div>}
        <div className={'transition-opacity duration-150 motion-reduce:transition-none ' + (visible ? 'opacity-100' : 'opacity-90')}>
          <div hidden={section !== 'social'}><SocialComposer prepare={requestsPending ? undefined : preparePromotion} owner={owner} studio={studio} draft={social} edit={setSocial} connect={connect} submit={submit}
            create={() => replace('social', () => setSocial(emptySocial(social.post.platform)))} /></div>
          {visited.has('ads') && <div hidden={section !== 'ads'}><AdsWorkspace key={adsGeneration} studio={studio} draft={ad} edit={setAd} discard={() => setAd(undefined)}
            choose={next => replace('ads', () => setAd(next))} context={context}
            setContext={value => { setCreativeOrigin(undefined); setContext(value) }} submit={submit} connect={connect} /></div>}
          {visited.has('activity') && <div hidden={section !== 'activity'}><Activity owner={owner} studio={studio} open={detail} active={section === 'activity'} decisions={decisions}
            create={schedule => replace('social', () => {
              setSocial({ ...emptySocial(social.post.platform), scheduled: true, schedule })
              scroll.current.social = 0
              change('social')
            })} /></div>}
          {section === 'connections' && <Connections studio={studio} unsaved={dirty} />}
        </div>
      </div>
    </div>
    {modal && <OperationDialog key={modal.data.operation.id} data={modal.data} owner={owner} studio={studio} allowConfirm={modal.confirming} opener={modal.opener}
      copy={target => copyPost(modal.data, target)} preserveChanges={preserveChanges}
      step={step} prepareNext={prepareNext} close={() => setModal(undefined)} edit={() => resume(modal)} success={concluded} />}
    {exit.confirming && <StudioDialog title="¿Salir sin guardar?" onClose={exit.stay} footer={<>
      <button type="button" className={studioSecondary} onClick={exit.stay}>Seguir editando</button>
      <button type="button" className={studioPrimary} onClick={exit.leave}>Salir sin guardar</button>
    </>}>
      <p>Si sales de Estudio Meta, perderás los cambios sin guardar de Publicaciones y Publicidad.</p>
    </StudioDialog>}
    {replacing && <StudioDialog title={replacing.title} onClose={() => setReplacing(undefined)} footer={<>
      <button type="button" className={studioSecondary} onClick={() => setReplacing(undefined)}>Volver</button>
      <button type="button" className={studioPrimary} onClick={() => { replacing.run(studio); setReplacing(undefined) }}>Descartar cambios</button></>}>
      <p>Si continúas, se perderán los cambios que no guardaste en el editor actual.</p>
    </StudioDialog>}
    {help && <StudioDialog title="Cómo funciona el estudio" onClose={() => setHelp(false)}>
      <ol className="space-y-4 text-sm leading-6 text-slate-600">
        <li><strong className="text-slate-900">1. Conecta tus cuentas.</strong> Elige Facebook e Instagram para contenido orgánico o Meta Ads para publicidad. Tus permisos determinan las acciones disponibles.</li>
        <li><strong className="text-slate-900">2. Prepara el contenido.</strong> Puedes guardar borradores privados y retomarlos desde Actividad.</li>
        <li><strong className="text-slate-900">3. Revisa y confirma.</strong> Las campañas se crean en pausa. Activarlas es un paso independiente que puede generar gasto.</li>
        <li><strong className="text-slate-900">4. Consulta Actividad.</strong> Abre Campañas para reunir publicaciones y anuncios por objetivo. Si una operación queda sin confirmar, verifica el resultado en Meta antes de repetirla.</li>
      </ol>
    </StudioDialog>}
  </section>
}
