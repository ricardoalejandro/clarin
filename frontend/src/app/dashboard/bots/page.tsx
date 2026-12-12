'use client'

import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react'
import { AlertCircle, ArrowLeft, BookOpen, Bot, CalendarDays, Gauge, Copy, Check, ChevronRight, Clock3, FlaskConical, Inbox, KeyRound, Loader2, Pause, Play, Plus, RefreshCw, Save, SlidersHorizontal, Workflow } from 'lucide-react'
import { apiGet } from '@/lib/api'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { useContainerWidth } from '@/components/responsive/useContainerWidth'
import { TaskSelectPicker } from '@/components/task-work/TaskSelectPicker'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import BotAIConnection, { type BotAIProviderStatus, botAIProviderLabel } from '@/components/bots/BotAIConnection'
import BotAIInbox from '@/components/bots/BotAIInbox'
import { useBotPanelRequest } from '@/components/bots/BotAIConnectionRequest'
import LegacyBotFlows from '@/components/bots/LegacyBotFlows'
import { BotSimulator } from '@/components/bots/BotSimulator'
import { BotProfile, BotFollowup } from '@/components/bots/BotPreferences'
import BotUsage from '@/components/bots/BotUsage'
import BotLibrary from '@/components/bots/BotLibrary'
import { BotAvatar } from '@/components/bots/BotStyle'
import { BotEvents } from '@/components/bots/BotEvents'
import { type BotConfig, type StudioData, base, botLines, button, changed, cloneBot, formError, getBotState, ghost, lineName, linesReady, newBot, primary, secondary, subtitle } from '@/components/bots/studio'

const sections = [
  { key: 'profile', name: 'Perfil', Icon: SlidersHorizontal },
  { key: 'events', name: 'Eventos', Icon: CalendarDays },
  { key: 'library', name: 'Biblioteca', Icon: BookOpen },
  { key: 'followup', name: 'Seguimiento', Icon: Clock3 },
  { key: 'inbox', name: 'Revisión', Icon: Inbox },
  { key: 'usage', name: 'Consumo', Icon: Gauge },
] as const
type Section = typeof sections[number]['key']
type View = 'studio' | 'connection' | 'legacy'
type Confirmation = { title: string; message: string; action: string; confirm: () => void }

export default function BotsPage() {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (scope === 'server' || isAuthIdentityChanging(scope)) return null
  return <BotStudio key={scope} scope={scope} />
}

function BotStudio({ scope }: { scope: string }) {
  const { ref, width } = useContainerWidth<HTMLDivElement>()
  const split = width >= 900
  const narrow = width < 560
  const [view, setView] = useState<View>('studio')
  const [section, setSection] = useState<Section>('profile')
  const [testing, setTesting] = useState(false)
  const [data, setData] = useState<StudioData>()
  const [draft, setDraft] = useState<BotConfig>()
  const [saved, setSaved] = useState<BotConfig>()
  const [provider, setProvider] = useState<BotAIProviderStatus>()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [retry, setRetry] = useState(0)
  const [confirm, setConfirm] = useState<Confirmation>()
  const [legacyDirty, setLegacyDirty] = useState(false)
  const [refreshProvider, setRefreshProvider] = useState(0)
  const [reviewCount, setReviewCount] = useState(0)
  const { busy, request } = useBotPanelRequest(scope)
  const revision = useRef(0)
  const panel = useRef<HTMLDivElement>(null)
  const dirty = Boolean(saved && draft && changed(draft, saved))
  const unsaved = dirty || legacyDirty
  const ready = !!provider && botAIProviderLabel(provider) === 'Conectada'

  const select = useCallback((bot: BotConfig) => {
    revision.current++
    setSaved(bot); setDraft(bot); setSection('profile'); setTesting(false)
    setNotice(''); setError(''); setReviewCount(0)
    panel.current?.scrollTo?.(0, 0)
  }, [])
  useEffect(() => {
    const controller = new AbortController()
    const timer = window.setTimeout(() => { controller.abort(); setError('La carga tardó demasiado. Vuelve a intentarlo.') }, 20000)
    void apiGet<StudioData>(base, { signal: controller.signal }).then(res => {
      window.clearTimeout(timer)
      if (controller.signal.aborted) return
      if (!res.success || !res.data?.account_id || !Array.isArray(res.data.bots) || !Array.isArray(res.data.lines)) {
        setError(res.status === 403 ? 'Para gestionar bots de IA necesitas acceso a Chats, Eventos y Bots.' : res.error || 'No se pudieron cargar los bots.')
        return
      }
      setData(res.data)
      select(res.data.bots[0] || newBot(res.data.account_id))
    })
    return () => { window.clearTimeout(timer); controller.abort() }
  }, [retry, select])

  useEffect(() => {
    const controller = new AbortController()
    void apiGet<{ provider: BotAIProviderStatus }>(base + '-provider', { signal: controller.signal }).then(res => {
      if (!controller.signal.aborted) setProvider(res.data?.provider)
    })
    return () => controller.abort()
  }, [refreshProvider])

  // A provider change can pause every bot on the account. Keep the operator's
  // unsaved form, but reconcile server-controlled state and concurrency tokens.
  const connectionChanged = () => {
    setRefreshProvider(n => n + 1)
    const requestRevision = ++revision.current
    void apiGet<StudioData>(base).then(res => {
      if (requestRevision !== revision.current || getAuthScope() !== scope || !res.success || !res.data || res.data.account_id !== data?.account_id) return
      const fresh = res.data
      setData(fresh)
      const match = fresh.bots.find(b => b.id === saved?.id)
      if (match && saved && match.updated_at !== saved.updated_at) {
        if (!dirty) { setSaved(match); setDraft(match) }
        else if (match.enabled === false && saved.enabled && !changed({ ...saved, updated_at: match.updated_at, enabled: false }, match)) {
          setSaved(match)
          setDraft(old => old?.id === match.id ? { ...old, updated_at: match.updated_at, enabled: false } as BotConfig : old)
        } else setError('Otro usuario modificó el bot. Actualiza antes de guardar.')
      }
    })
  }
  useEffect(() => {
    if (!unsaved) return
    const guard = (e: BeforeUnloadEvent) => { e.preventDefault(); e.returnValue = '' }
    window.addEventListener('beforeunload', guard)
    return () => window.removeEventListener('beforeunload', guard)
  }, [unsaved])
  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 4000)
    return () => window.clearTimeout(timer)
  }, [notice])
  useEffect(() => { panel.current?.scrollTo?.(0, 0) }, [section])
  const options = useMemo(() => (data?.bots || []).map(b => {
    const lines = botLines(b, data?.lines ?? [])
    return { value: b.id!, label: b.name, description: lines.map(lineName).join(' · ') || 'Sin líneas de WhatsApp Web',
      leading: <BotAvatar name={b.personality.avatar} />, badge: getBotState(b, ready && linesReady(b, lines)) }
  }), [data, ready])
  const change = (patch: Partial<BotConfig>) => {
    revision.current++
    setDraft(v => v && { ...v, ...patch }); setNotice(''); setError('')
  }
  const guard = (discard: boolean, next: () => void) => {
    if (!discard) return next()
    setConfirm({ title: '¿Descartar los cambios?', message: 'Se perderán las modificaciones que no guardaste.', action: 'Descartar', confirm: next })
  }
  const reload = () => guard(dirty, () => {
    revision.current++
    setError(''); setNotice(''); setData(undefined); setDraft(undefined); setSaved(undefined)
    setRetry(n => n + 1); setRefreshProvider(n => n + 1)
  })
  const write = async (mode: 'save' | 'state') => {
    if (!draft || !data || busy) return
    revision.current++
    setError(''); setNotice('')
    const activating = mode === 'state'
    const endpoint = base + (draft.id ? '/' + draft.id : '') + (activating ? '/state' : '')
    const response = await request<{ bot: BotConfig }>(mode, endpoint, {
      method: activating || !draft.id ? 'POST' : 'PUT',
      body: activating ? { enabled: !draft.enabled, updated_at: draft.updated_at } : draft,
    })
    if (!response) return
    const b = response.data?.bot
    if (!response.success || !b?.id || b.account_id !== data.account_id) {
      setError(response.error || 'No se pudo verificar el cambio. Actualiza antes de repetirlo.')
      setTesting(false)
      return
    }
    const lines = data.lines.map(l => ({ ...l, bot_id: b.device_ids.includes(l.id) ? b.id : l.bot_id === b.id ? '' : l.bot_id }))
    setData({ ...data, lines, bots: draft.id ? data.bots.map(bot => bot.id === b.id ? b : bot) : [b, ...data.bots] })
    setSaved(b); setDraft(b)
    setNotice(activating ? (b.enabled ? 'Bot activo' : 'Bot en pausa') : 'Cambios guardados')
  }

  const save = () => {
    if (!draft) return
    const problem = formError(draft)
    if (problem) {
      setSection(!draft.name.trim() ? 'profile' : 'followup')
      setTesting(false); setError(problem)
      return
    }
    if (draft.enabled) {
      setConfirm({ title: 'Actualizar el bot activo', message: 'El bot usará estos cambios en los próximos mensajes. Se cancelarán las confirmaciones en espera y los seguimientos pendientes.', action: 'Guardar cambios', confirm: () => void write('save') })
    } else void write('save')
  }

  const lines = draft && data ? botLines(draft, data.lines) : []
  const lineReady = !!draft && linesReady(draft, lines)
  const canActivate = ready && lineReady
  const toggle = () => {
    if (!draft?.id) return
    if (!draft.enabled && !ready) { setView('connection'); return }
    if (!draft.enabled && !lineReady) {
      setSection('profile'); setError('Selecciona al menos una línea de WhatsApp Web. Todas deben estar conectadas antes de activar el bot.'); return
    }
    setConfirm(draft.enabled
      ? { title: 'Pausar el bot', action: 'Pausar', message: 'Las respuestas y los seguimientos automáticos se detendrán. Se conservarán las inscripciones.', confirm: () => void write('state') }
      : { title: 'Activar en WhatsApp', action: 'Activar bot', message: 'El bot contestará mensajes nuevos en chats individuales de ' + lines.map(lineName).join(', ') +
        '. Se enviarán a OpenAI los mensajes necesarios y el contexto autorizado. ' +
        (draft.events.length ? 'Se vincularon ' + draft.events.length + ' eventos. Puede inscribir en ' + draft.events.filter(g => g.can_register).length + ' de ellos.' : 'No hay eventos vinculados. Solo atenderá temas autorizados.') +
        (draft.followup_minutes ? ' Se permitirá el seguimiento durante 72 horas.' : ' El seguimiento está desactivado.'), confirm: () => void write('state') })
  }

  const back = () => guard(legacyDirty, () => { setLegacyDirty(false); setView('studio') })
  const status = draft && getBotState(draft, !!canActivate)
  const showTest = split || testing
  return <div ref={ref} className="mx-auto flex h-full min-h-0 w-full max-w-[1500px] flex-col gap-3 text-slate-900">
    {view !== 'studio' ? <>
      <header className="flex shrink-0 flex-wrap items-center gap-2">
        <button type="button" className={secondary} onClick={back}><ArrowLeft size={16} />Bots</button>
        <h1 className="text-lg font-semibold">{view === 'connection' ? 'Conexión de IA' : 'Flujos'}</h1>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto">
        {view === 'legacy' ? <LegacyBotFlows onDirtyChange={setLegacyDirty} /> :
          <div className="mx-auto max-w-3xl rounded-2xl border border-slate-200 bg-white p-4 shadow-sm sm:p-6"><BotAIConnection onChange={connectionChanged} onDirtyChange={setLegacyDirty} /></div>}
      </div>
    </> : <>
      <header className="flex shrink-0 flex-wrap items-center gap-2">
        <div className="mr-auto flex items-center gap-2.5">
          <span className="grid h-10 w-10 shrink-0 place-items-center rounded-xl border border-emerald-100 bg-emerald-50 text-emerald-700"><Bot size={23} /></span>
          <div><h1 className="text-xl font-semibold tracking-tight">Bots</h1>
            {!narrow && <p className="text-xs text-slate-500">Atención con IA en WhatsApp Web</p>}</div>
        </div>
        <button className={ghost} type="button" disabled={!!busy} aria-label="Configurar conexión de IA" onClick={() => setView('connection')}>
          <KeyRound size={16} className={ready ? 'text-emerald-700' : 'text-slate-500'} />
          {narrow ? 'IA' : ready ? 'IA conectada' : 'Conectar IA'}
        </button>
        <button className={ghost} type="button" disabled={!!busy} aria-label="Ver flujos" onClick={() => setView('legacy')}><Workflow size={16} />{!narrow && 'Flujos'}</button>
        {data && !!draft?.id && <button type="button" aria-label="Nuevo bot" disabled={!!busy} className={secondary} onClick={() => guard(dirty, () => select(newBot(data.account_id)))}><Plus size={16} />{!narrow && 'Nuevo bot'}</button>}
      </header>
      {!data || !draft || !saved ? <div className="flex flex-1 flex-col items-center justify-center gap-3 text-center text-sm text-slate-600">
        {error ? <><p role="alert">{error}</p><button onClick={reload} className={secondary}><RefreshCw size={16} />Reintentar</button></> :
          <><Loader2 className="motion-safe:animate-spin" size={20} />Cargando bots…</>}
      </div> : <>
        {!split && <div className="grid shrink-0 grid-cols-2 gap-1 rounded-xl bg-slate-100 p-1">
          <button className={button + (testing ? ' text-slate-600' : ' bg-white shadow-sm')} onClick={() => setTesting(false)} aria-pressed={!testing}><SlidersHorizontal size={15} />Configurar</button>
          <button className={button + (testing ? ' bg-white shadow-sm' : ' text-slate-600')} onClick={() => setTesting(true)} aria-pressed={testing}><FlaskConical size={15} />Probar</button>
        </div>}
        <div className={'grid min-h-0 flex-1 gap-4 ' + (split ? 'grid-cols-[minmax(0,1.38fr)_minmax(350px,1fr)]' : 'grid-cols-1')}>
          <section aria-label="Configuración del bot" className={(split || !testing ? 'flex' : 'hidden') + ' min-h-0 min-w-0 flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm'}>
            <div className="flex flex-shrink-0 items-center gap-1.5 px-3 pt-3 sm:px-5 sm:pt-4">
              <div className="min-w-0 flex-1">
                {options.length && (options.length > 1 || !draft.id)
                  ? <TaskSelectPicker label="Elegir bot" value={draft.id || ''} placeholder="Nuevo bot de IA" searchable={options.length > 6} options={options} disabled={!!busy}
                    onChange={id => { const b = data.bots.find(bot => bot.id === id); if (b) guard(dirty, () => select(b)) }} />
                  : <h2 className="truncate text-base font-semibold tracking-tight" title={saved.name}>{draft.id ? saved.name : 'Nuevo bot de IA'}</h2>}
              </div>
              {draft.id && <button type="button" disabled={!!busy} className={ghost + ' shrink-0 px-2'} title="Duplicar bot" aria-label="Duplicar bot" onClick={() => {
                guard(dirty, () => { select(cloneBot(saved)); setNotice('Copia sin líneas ni seguimiento') })
              }}><Copy size={15} /></button>}
              <span className={'shrink-0 rounded-full px-2.5 py-1 text-xs font-medium ' + (status === 'Activo' ? 'bg-emerald-50 text-emerald-800' : status === 'Revisar conexión' ? 'bg-amber-50 text-amber-800' : 'bg-slate-100 text-slate-600')}>{status}</span>
              <button disabled={!!busy} className={ghost} onClick={reload} title="Volver a cargar" aria-label="Volver a cargar"><RefreshCw size={15} /></button>
            </div>
            <nav className={'grid shrink-0 gap-1 border-b border-slate-100 p-2 ' + (width < 455 ? 'grid-cols-3' : 'grid-cols-[auto_auto_auto_auto_auto_auto]')} aria-label="Secciones del bot">
              {sections.map(({ key, name, Icon }) => <button key={key} type="button" aria-pressed={key === section} onClick={() => setSection(key)}
                className={'flex min-h-11 items-center justify-center gap-1 rounded-xl px-0.5 font-semibold transition-colors ' +
                  (width < 350 ? 'text-[11px] ' : 'text-xs ') +
                  (width >= 455 ? 'flex-col py-1.5 ' : '') +
                  (section === key ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50')}>
                {width >= 455 && <Icon size={16} />}
                <span className="flex items-center gap-1">{name}
                  {key === 'inbox' && reviewCount > 0 && <span className="rounded-full bg-rose-50 px-1 text-[11px] tabular-nums text-rose-700">{reviewCount > 99 ? '99+' : reviewCount}</span>}
                </span>
              </button>)}
            </nav>
            <div className={'min-h-0 flex-1 overflow-y-auto ' + (narrow ? 'p-4' : 'p-5')} ref={panel}>
              <fieldset className="min-w-0" disabled={!!busy}>
                {section === 'profile' && <BotProfile value={draft} lines={data.lines} change={change} next={() => setSection('events')} />}
                {section === 'events' && <BotEvents grants={draft.events} change={events => change({ events })} />}
                {section === 'library' && <BotLibrary key={draft.id || 'new'} value={draft.knowledge_ids} change={knowledge_ids => change({ knowledge_ids })} accountId={draft.account_id} />}
                {section === 'usage' && <BotUsage botId={draft.id} onChange={connectionChanged} />}
                {section === 'followup' && <BotFollowup value={draft} change={change} />}
                <div hidden={section !== 'inbox'}><BotAIInbox botId={draft.id || ''} onCountChange={setReviewCount} /></div>
              </fieldset>
            </div>
            {error && <p role="alert" className="flex shrink-0 gap-2 bg-rose-50 px-4 py-2 text-[13px] text-rose-800"><AlertCircle className="mt-0.5 shrink-0" size={15} />{error}</p>}
            <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-slate-100 px-3 py-3 sm:px-5">
              <span role="status" className={subtitle + ' mr-auto items-center gap-1' + (width < 415 && dirty && !notice ? ' sr-only' : ' flex')}>
                {notice && <Check size={15} className="text-emerald-700" />}
                {notice || (dirty ? 'Sin guardar' : !draft.id ? 'Sin envíos reales' : narrow ? '' : 'Guardado')}
              </span>
              {dirty && <button className={ghost} type="button" disabled={!!busy} onClick={() => guard(true, () => { setDraft(saved); setError('') })}>Descartar</button>}
              {(!draft.id || dirty) ? <button type="button" onClick={save} disabled={!!busy} className={primary}>{busy ? <Loader2 size={16} className="motion-safe:animate-spin" /> : <Save size={16} />} {width < 415 ? 'Guardar' : draft.id ? 'Guardar cambios' : 'Guardar bot'}</button> :
                <button type="button" disabled={!!busy} onClick={toggle} className={draft.enabled ? secondary : primary}>
                  {busy ? <Loader2 size={16} className="motion-safe:animate-spin" /> : draft.enabled ? <Pause size={15} /> : !ready ? <KeyRound size={15} /> : !lineReady ? <ChevronRight size={15} /> : <Play size={15} />}
                  {draft.enabled ? 'Pausar bot' : !ready ? 'Conectar IA' : !lineReady ? 'Revisar líneas' : 'Activar bot'}
                </button>}
            </footer>
          </section>
          <div className={(showTest ? 'flex' : 'hidden') + ' min-h-0 min-w-0 flex-col'}>
            <BotSimulator key={(draft.id || 'new') + draft.updated_at + provider?.revision} scope={scope} id={draft.id} name={saved.name} ready={ready} dirty={dirty} saving={!!busy} save={save} connect={() => setView('connection')} />
          </div>
        </div>
      </>}
    </>}
    {confirm && <EditorConfirmDialog title={confirm.title} onCancel={() => setConfirm(undefined)} actions={<>
      <button type="button" className={secondary} onClick={() => setConfirm(undefined)}>Cancelar</button>
      <button type="button" className={primary} onClick={() => { setConfirm(undefined); confirm.confirm() }}>{confirm.action}</button>
    </>}>{confirm.message}</EditorConfirmDialog>}
  </div>
}
