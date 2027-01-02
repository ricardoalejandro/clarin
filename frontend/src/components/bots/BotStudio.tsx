'use client'

import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import dynamic from 'next/dynamic'
import {
  CalendarClock, ArrowRightLeft,
  Brain, CalendarDays, Headphones, MessagesSquare, AlertCircle, ArrowRight, BookOpen, Bot, BotMessageSquare, Check, CheckCircle2, ChevronDown, CircleAlert, FlaskConical, Gauge, KeyRound,
  ListChecks, Loader2, MessageSquareText, PanelLeft, Pause, Play, Plus, RefreshCw, Save, ShieldCheck, Sparkles, Trash2, Workflow, X,
} from 'lucide-react'
import AdminFormDialog from '@/components/admin/AdminFormDialog'
import { useDraftNavigation } from '@/hooks/useDraftNavigation'
import { FollowSettings } from './FollowSettings'
import { followIssue } from './followUp'
import { ReservationNotice, sessionIssue } from './SessionAgenda'
import { Avatar, Badge, BotList, button, card, ChannelFields, Note, primary, ProfileFields, quiet, secondary } from './BotFields'
import { KnowledgeFields } from './KnowledgeFields'
import { RequestGuide } from './RequestGuide'
import { activePolicyRevision, afterRuleEdit, emptyPolicy } from './designProfile'
import { designInputIssue } from './designProposal'
import {
  botLayout, botModelName, dirtyState, editorFor, hasAvailableLine, hasKnowledge, matchesActivation, prepareActivation, profileComplete, profileDiffers, proposalSection, providerName,
  recoverAsNewDraft, type Assistant, type BotEditor, type Section, type Snapshot,
} from './botStudio'
import { OpenAIKeyDialog } from './OpenAIKeyDialog'
import { AgentLimitsDialog } from './AgentLimitsDialog'
import { appliedLimits, type LimitsChange } from './agentLimits'
import { HandoffPanel, ExamplesPanel } from './AgentTraining'
import { AgentAgenda, AgentArticles } from './AgentAgenda'
import { MemorySettings } from './AgentMemory'
import { contextNotice } from './conversationContext'
import { BotConversations } from './BotConversations'
import { AgentExclusionSection } from './AgentExclusions'
import { BotAccessRecovery } from './BotAccessRecovery'
import { InstructionFields } from './InstructionFields'
import { TrialChat } from './TrialChat'
import { DesignChat } from './DesignChat'
import { useBotWorkspace } from './useBotWorkspace'
import { NewAgentSources } from './AgentTransferSections'

const AgentTransferDialog = dynamic(() => import('./AgentTransferDialog'), { ssr: false })

type Props = { account: string; user: string; onLegacy: () => void }
type Dialog = 'openai' | 'library' | 'discard' | 'activate' | 'delete' | 'pause' | 'conversations' | 'limits' | 'catalog' | 'import' | 'export'
const pages = [
  { id: 'profile', label: 'Perfil', short: 'Perfil', icon: Bot },
  { id: 'instructions', label: 'Instrucciones', short: 'Reglas', icon: ListChecks },
  { id: 'knowledge', label: 'Conocimiento', short: 'Base', icon: BookOpen },
  { id: 'examples', label: 'Ejemplos', short: 'Ejemplos', icon: MessagesSquare },
  { id: 'agenda', label: 'Agenda', short: 'Agenda', icon: CalendarDays },
  { id: 'memory', label: 'Memoria', short: 'Memoria', icon: Brain },
  { id: 'follow', label: 'Seguimiento', short: 'Seguimiento', icon: CalendarClock },
  { id: 'handoff', label: 'Atención humana', short: 'Equipo', icon: Headphones },
  { id: 'channel', label: 'WhatsApp', short: 'Canal', icon: MessageSquareText },
  { id: 'design', label: 'Configurar con IA', short: 'IA', icon: Sparkles },
  { id: 'test', label: 'Prueba', short: 'Prueba', icon: FlaskConical },
] as const

function Consumption({ data }: { data: Snapshot }) {
  return <div className="space-y-2">
    <details className="group">
      <summary className="flex cursor-pointer list-none items-center gap-1.5 rounded-md py-1 text-xs font-medium text-slate-700 hover:text-emerald-800 focus-visible:outline-emerald-700">
        <Gauge aria-hidden size={15} />Consultas de hoy
        <span className="ml-auto text-[11px] font-normal text-slate-500">UTC</span>
        <ChevronDown size={14} aria-hidden className="motion-safe:transition-transform group-open:rotate-180" />
      </summary>
      <div className="space-y-1 py-2 text-xs leading-4 text-slate-600">
        <p>WhatsApp comparte el cupo diario con las pruebas, la configuración por chat y la lectura de imágenes.</p>
        <p>Hasta {data.limits?.private_minute ?? 5} consultas privadas por minuto. El cupo se renueva a las 00:00 UTC.</p>
      </div>
    </details>
    <progress aria-label="Cupo diario de la cuenta" className="block h-1.5 w-full overflow-hidden rounded-full accent-emerald-600 [&::-webkit-progress-bar]:bg-slate-200 [&::-webkit-progress-value]:rounded-full [&::-webkit-progress-value]:bg-emerald-600" max={data.account_limit} value={data.state.requests} />
    <div className="flex flex-wrap justify-between gap-1 text-[11px] tabular-nums text-slate-500">
      <span>{data.state.requests} de {data.account_limit}</span>
      <span title="Pruebas, configuración por chat y lectura de imágenes">Privadas {data.state.trials}/{data.trial_limit}</span>
    </div>
  </div>
}

function EmptyLibrary({ data }: { data: Snapshot }) {
  const steps = ['Diseña la personalidad', 'Añade conocimientos', 'Prueba con OpenAI', 'Conecta WhatsApp']
  return <div className="p-4">
    <p className="mb-4 text-[13px] font-semibold leading-5 text-slate-800">Tu primer agente</p>
    <ol className="space-y-4">
      {steps.map((step, i) => <li key={step} className="flex items-center gap-2.5 text-xs leading-5 text-slate-600">
        <span className={'grid h-6 w-6 shrink-0 place-items-center rounded-full text-[11px] font-semibold ' + (i === 0 ? 'bg-emerald-700 text-white' : 'bg-slate-100 text-slate-600')}>{i + 1}</span>{step}
      </li>)}
    </ol>
    <p className="mt-5 text-xs leading-5 text-slate-500">{data.state.configured ? 'Tu clave está guardada.' : 'Puedes empezar sin clave.'} Los borradores no responden a clientes.</p>
  </div>
}

function focusEditorPanel(panel: HTMLDivElement, section: Section) {
  const activities = section === 'agenda' ? panel.querySelector<HTMLElement>('[data-agent-activities]') : null
  const target = activities ?? panel
  panel.scrollTop = activities ? panel.scrollTop + activities.getBoundingClientRect().top - panel.getBoundingClientRect().top - 12 : 0
  target.focus({ preventScroll: true })
}

export function BotStudio({ account, user, onLegacy }: Props) {
  const host = useRef<HTMLDivElement>(null)
  const fields = useRef<HTMLDivElement>(null)
  const focusLink = useRef<Section | null>(null)
  const [width, setWidth] = useState(0)
  const layout = botLayout(width)
  const { snapshot, busy, load, mutate, denied, interrupted, error, setError, stale, accessFailure } = useBotWorkspace(account, user)
  const [editing, setEditing] = useState<BotEditor>()
  const [section, setSection] = useState<Section>('profile')
  const [side, setSide] = useState<'design' | 'test'>()
  const [designPending, setDesignPending] = useState(false)
  const [designPrompt, setDesignPrompt] = useState<{ text: string }>()
  const [acceptedPolicy, setAcceptedPolicy] = useState('')
  const [instructionPending, setInstructionPending] = useState(false)
  const [casePending, setCasePending] = useState(false)
  const [limitsPending, setLimitsPending] = useState(false)
  const [designSession, setDesignSession] = useState(0)
  const returningFromDevices = useRef(false)
  const [dialog, setDialog] = useState<Dialog>()
  const [example, setExample] = useState<{question:string}>()
  const [notice, setNotice] = useState('')
  const deferred = useRef<(() => void) | undefined>(undefined)
  const data = snapshot?.state
  const bot = editing ? data?.bots.find(item => item.id === editing.id) : data?.bots[0]
  const editor = editing || editorFor(bot)
  const draft = editor.profile
  const dirty = dirtyState(editor, bot)
  const live = bot?.publication
  const complete = profileComplete(draft)
  const hasChanges = live?.active && bot?.revision !== live.revision
  const activePage = layout.chat && (section === 'test' || section === 'design') ? 'profile' : section
  const testing = activePage === 'test' || activePage === 'design'
  const chat = layout.chat ? (side || (editor.id ? 'test' : 'design')) : activePage
  const unsaved = dirty.any || designPending
  const saving = !!busy
  const blocked = saving || stale
  const prepared = snapshot && prepareActivation(editor, bot, snapshot)
  const version = { revision: editor.revision, key_revision: data?.key_revision, publication_id: live?.id || null }
  const newAllowed = !!snapshot && snapshot.state.bots.length < snapshot.max_bots
  const sourceRevision = activePolicyRevision(draft)
  const reviewPolicy = !!sourceRevision && sourceRevision !== (bot && activePolicyRevision(bot.profile))
  const verifiedPolicy = !reviewPolicy || acceptedPolicy === sourceRevision
  const followError = followIssue(draft.follow_up)
  const scheduleIssue = sessionIssue(draft.sessions)
  const draftIssue = designInputIssue(draft)
  const canSave = !blocked && !followError && !scheduleIssue && !draftIssue && verifiedPolicy && dirty.profile && !!draft.name.trim() && (!!editor.id || newAllowed)
  const keyAvailable = snapshot?.encryption_ready && snapshot.state.configured
  const showChannel = bot?.tested && bot.revision === editor.revision
  const channelUnchanged = live?.active && !hasChanges && !dirty.channel && live.ready
  const compact = layout.compact
  const tight = !!snapshot?.limits && width < 420
  const actionSize = tight ? ' !flex-col !gap-0.5 !px-1.5 !text-[11px]' : compact ? ' !gap-1.5 !px-2' : ''

  useLayoutEffect(() => {
    const element = host.current
    if (!element) return
    const observer = new ResizeObserver(([entry]) => setWidth(entry.contentRect.width))
    setWidth(element.getBoundingClientRect().width)
    observer.observe(element)
    return () => observer.disconnect()
  }, [])

  useLayoutEffect(() => {
    if (denied || interrupted) {
      setDialog(undefined)
      if (denied) {
        setEditing(undefined)
        setDesignPending(false)
        setSide(undefined)
        setSection('profile')
      }
      setNotice('')
      deferred.current = undefined
      returningFromDevices.current = false
      return
    }
    if (!editing && data?.bots[0]) setEditing(editorFor(data.bots[0]))
  }, [denied, interrupted, data, editing])

  const pending = designPending || instructionPending || casePending || limitsPending
  const exit = useDraftNavigation((dirty.any || pending) && !denied, editing, pending)

  // Refresh device availability after linking in another tab without resetting
  // the editor, the selected audience, or either of the private conversations.
  useEffect(() => {
    const refreshLines = () => {
      if (!returningFromDevices.current || document.hidden || busy || denied || stale || dialog === 'limits') return
      returningFromDevices.current = false
      void load()
    }
    window.addEventListener('focus', refreshLines)
    document.addEventListener('visibilitychange', refreshLines)
    return () => {
      window.removeEventListener('focus', refreshLines)
      document.removeEventListener('visibilitychange', refreshLines)
    }
  }, [load, busy, denied, stale, dialog])

  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => setNotice(''), 4200)
    return () => window.clearTimeout(timer)
  }, [notice])

  useEffect(() => {
    const panel = fields.current
    if (panel && focusLink.current === activePage) focusEditorPanel(panel, activePage)
    else if (panel) panel.scrollTop = 0
    focusLink.current = null
  }, [activePage, editor.id])

  function openLinkedSection(section: 'instructions' | 'examples' | 'agenda') {
    if (section === activePage && fields.current) return focusEditorPanel(fields.current, section)
    focusLink.current = section
    setSection(section)
  }

  const reset = useCallback((selected?: Assistant, page: Section = 'profile') => {
    setExample(undefined)
    setEditing(editorFor(selected))
    setSide(undefined)
    setDesignPending(false)
    setDesignPrompt(undefined)
    setAcceptedPolicy('')
    setDesignSession(session => session + 1)
    returningFromDevices.current = false
    setSection(page)
    setError('')
    setNotice('')
    setDialog(undefined)
  }, [setError])

  function close() {
    setDialog(undefined)
    if (!stale) setError('')
    deferred.current = undefined
  }
  function protect(action: () => void) {
    if (busy) return
    if (!unsaved) { action(); return }
    deferred.current = action
    setDialog('discard')
  }
  function pick(next: Assistant) {
    if (next.id === editor.id) { close(); return }
    protect(() => reset(next))
  }
  function refresh() {
    protect(async () => {
      const next = await load()
      if (next) reset(next.state.bots.find(item => item.id === editor.id) || next.state.bots[0], section)
    })
  }
  async function recoverAccess() {
    if (!interrupted || saving) return
    const next = await load()
    if (!next) return
    const id = interrupted.savedId || editor.id
    const current = next.state.bots.find(item => item.id === id)
    if (id && !current) {
      if (unsaved && interrupted.action !== 'delete') {
        setEditing(recoverAsNewDraft(editor, bot))
        return
      }
      reset(next.state.bots[0])
      setError('El agente ya no figura en esta cuenta. Se actualizó la lista.')
      return
    }
    const replacement = interrupted.action === 'activate' && current?.publication?.active && current.publication.id !== live?.id
      ? current.publication : null
    const published = replacement && matchesActivation(replacement, editor.revision, prepared?.settings)
    if (current) {
      // A PUT can have succeeded even when the browser never received its
      // response. Adopt the matching revision without discarding local edits.
      const latest = editorFor(current)
      const keepDraft = !interrupted.savedId && dirty.profile && profileDiffers(current.profile, editor.profile)
      setEditing({
        ...(keepDraft ? editor : latest),
        channel: dirty.channel && !published ? editor.channel : latest.channel,
      })
    }
    if (current && (interrupted.action === 'activate' || interrupted.action === 'pause')) {
      // Never infer success from the interrupted request. Show the publication
      // actually returned by this account, even if it changed in another tab.
      const active = current.publication?.active
      setSection('channel')
      if (replacement && !published && dirty.channel) {
        const audience = replacement.audience === 'all' ? 'todos los chats privados' : 'solo pruebas'
        setError('La publicación activa usa otra configuración en +' + replacement.phone + ' (' + audience + '). Tu selección se conserva en el borrador.')
        return
      }
      setNotice(active && !current.publication?.ready ? 'La publicación requiere revisar la conexión de WhatsApp.' :
        active ? 'El agente está activo. Revisa la línea y los destinatarios.' :
        'El agente está inactivo. Puedes revisar la configuración antes de activarlo.')
      return
    }
    setNotice(interrupted.action === 'save' && !id
      ? 'Acceso recuperado. Revisa la lista antes de volver a guardar. La creación quedó sin confirmar.'
      : 'Acceso recuperado. Se actualizaron los datos sin repetir operaciones.')
  }
  function show(name: Dialog) {
    if (!stale) setError('')
    setNotice('')
    setDialog(name)
  }

  async function openImported(id: string) {
    const next = await load()
    const saved = next?.state.bots.find(item => item.id === id)
    if (!saved) {
      setDialog(undefined)
      if (next) setError('Se guardó el borrador, pero ya no figura en esta cuenta. Actualiza los agentes.')
      return
    }
    reset(saved)
    setNotice('Borrador guardado. Revisa su contenido y pruébalo antes de publicar.')
  }

  function openChat(mode: 'design' | 'test') {
    setSide(mode)
    if (!layout.chat) setSection(mode)
    requestAnimationFrame(() => host.current?.querySelector<HTMLTextAreaElement>(
      mode === 'test' ? '[aria-label="Pregunta de prueba"]' : '[aria-label="Instrucciones para configurar el asistente"]'
    )?.focus())
  }

  async function save() {
    if (!canSave) return
    // Older clients omit this key to preserve unknown rows. This editor
    // explicitly clears the last row even when undo restores a legacy draft.
    const profile = { ...draft, instructions: draft.instructions ?? [], dialogues: draft.dialogues ?? [],
      event_ids: draft.event_ids ?? [], articles: draft.articles ?? [], sessions: draft.sessions ?? [],
      knowledge_entries: draft.knowledge_entries ?? [],
      ...(bot?.profile.request_policy && !draft.request_policy ? { request_policy: emptyPolicy() } : {}) }
    const response = await mutate({ action: 'save', path: editor.id ? '/' + editor.id : '', method: editor.id ? 'PUT' : 'POST', data: { revision: editor.revision, profile } })
    if (!response?.snapshot) return
    const saved = response.snapshot.state.bots.find(item => item.id === response.result.bot_id)
    if (!saved) { setError('El agente no figura en los datos actualizados. Vuelve a cargar la lista.'); return }
    setEditing({ ...editorFor(saved), channel: editor.channel })
    setNotice(saved.publication?.active ? 'Borrador guardado. WhatsApp sigue con la configuración anterior.' : 'Borrador guardado.')
    if (!hasKnowledge(saved.profile) && saved.profile.topics && saved.profile.boundaries && (saved.profile.personality || saved.profile.voice)) setSection('knowledge')
    else if (complete && !designPending) openChat('test')
  }

  async function saveKey(key?: string) {
    const response = await mutate({ action: 'key', path: '/openai', method: key ? 'PUT' : 'DELETE', data: { key_revision: data?.key_revision, confirmed: true, key } })
    if (!response) return
    setDialog(undefined)
    if (response.snapshot) setNotice(key ? 'Clave cifrada y guardada. Envía una prueba para verificarla.' : 'Clave eliminada. Los agentes quedaron en pausa.')
  }

  async function reloadLimits() {
    const next = await load()
    const current = next?.state.bots.find(item => item.id === editor.id)?.publication
    if (current && editor.channel.limit === String(live?.daily_limit)) {
      setEditing({ ...editor, channel: { ...editor.channel, limit: String(current.daily_limit) } })
    }
    return next
  }

  async function saveLimits(change: LimitsChange) {
    const response = await mutate({ action: 'limits', path: '/limits', method: 'PUT', data: change })
    if (!response?.snapshot) return
    setDialog(undefined)
    if (!appliedLimits(response.snapshot, change)) {
      setError('Los límites cambiaron. Revisa los valores actuales antes de continuar.')
      return
    }
    if (change.agent) {
      setEditing({ ...editor, channel: { ...editor.channel, limit: String(change.agent.daily_limit) } })
    }
    setNotice('Límites actualizados.')
  }

  async function publish(action: 'activate' | 'pause' | 'delete') {
    if (!bot || (action === 'activate' && !prepared?.settings)) return
    const response = await mutate({
      action, path: '/' + bot.id + (action === 'delete' ? '' : '/' + action), method: action === 'delete' ? 'DELETE' : 'POST',
      data: action === 'activate' ? { ...version, limits_revision: snapshot?.limits?.revision, settings: { ...prepared?.settings, confirmed: true } } : version,
    })
    if (!response) return
    setDialog(undefined)
    if (!response.snapshot) return
    if (action === 'delete') reset(response.snapshot.state.bots[0])
    else if (action === 'activate') reset(response.snapshot.state.bots.find(item => item.id === bot.id), 'channel')
    setNotice(action === 'delete' ? 'Asistente eliminado.' : action === 'pause' ? 'Asistente en pausa.' : 'Asistente activo en la línea elegida.')
  }

  const library = data && <>
    <div className="flex shrink-0 items-center justify-between gap-2 border-b border-slate-100 px-3 py-3">
      <h2 className="flex items-center gap-2 pl-1 text-sm font-semibold text-slate-900">Agentes<span className="rounded-md bg-slate-100 px-1.5 py-0.5 text-xs font-medium text-slate-600">{data.bots.length}</span></h2>
      <button type="button" className={secondary + ' !px-2'} aria-label="Nuevo agente" title={newAllowed ? 'Nuevo agente' : 'Límite de agentes alcanzado'} disabled={blocked || !newAllowed || !editor.id} onClick={() => protect(() => reset())}><Plus size={17} /></button>
    </div>
    <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
      {!!data.bots.length && !editor.id && <div className="mx-2 mt-2 flex items-center gap-2 rounded-xl border border-emerald-200 bg-emerald-50 p-2.5 text-[13px] font-semibold text-emerald-900"><Avatar name={draft.name} avatar={draft.avatar} small /><span className="truncate">{draft.name || 'Nuevo agente'}</span></div>}
      {!!data.bots.length && <BotList bots={data.bots} selected={bot} onSelect={pick} />}
      {!data.bots.length && snapshot && <EmptyLibrary data={snapshot} />}
      {!newAllowed && <p className="px-4 py-2 text-xs text-slate-500">Alcanzaste el máximo de agentes.</p>}
    </div>
    {snapshot && <div className="mt-auto shrink-0 border-t border-slate-100 bg-slate-50/70 px-4 py-4"><Consumption data={snapshot} /></div>}
  </>

  const canActivate = !!prepared?.settings && !channelUnchanged && !designPending
  const reviewLimit = !!snapshot?.limits && !!live && editor.channel.limit !== String(live.daily_limit) &&
    !dirtyState({ ...editor, channel: { ...editor.channel, limit: String(live.daily_limit) } }, bot).channel
  return <div ref={host} className={'flex h-full min-h-0 min-w-0 flex-col text-[13px] text-slate-700 ' + (compact ? 'gap-2' : 'gap-4')} data-bot-studio="">
    <header className={'flex shrink-0 flex-wrap items-center ' + (tight ? 'gap-1' : 'gap-1.5')}>
      <div className="mr-auto flex min-w-0 items-center gap-2.5">
        {!compact && <span className="grid h-11 w-11 shrink-0 place-items-center rounded-2xl bg-emerald-700 text-white shadow-sm"><BotMessageSquare size={23} aria-hidden /></span>}
        <div>
          <h1 className={'font-semibold tracking-tight text-slate-900 ' + (tight && width < 355 ? 'max-w-[72px] text-base leading-[18px]' : 'text-xl')}>Clarín Agents</h1>
          {!compact && <p className="mt-0.5 text-xs text-slate-500">Agentes para WhatsApp</p>}
        </div>
      </div>
      {!interrupted && <button type="button" className={quiet + (compact ? ' !px-2' : '')} title="Flujos clásicos" aria-label="Flujos clásicos" disabled={saving} onClick={() => protect(onLegacy)}><Workflow size={16} />{width >= 700 && 'Flujos clásicos'}</button>}
      {!interrupted && <button type="button" className={quiet + ' !px-2'} aria-label="Actualizar agentes" title="Actualizar agentes" onClick={refresh} disabled={saving}><RefreshCw size={16} className={busy === 'load' ? 'motion-safe:animate-spin' : ''} /></button>}
      {snapshot?.limits && !denied && !interrupted && <button type="button" className={secondary + actionSize} disabled={saving} onClick={() => show('limits')}>
        <Gauge size={16} aria-hidden />Límites
      </button>}
      {!!data && !denied && !interrupted && <button type="button" title={data.configured ? 'Gestionar clave de OpenAI' : 'Conectar OpenAI'} aria-label={data.configured ? 'OpenAI · Clave compartida de la cuenta' : 'Conectar OpenAI'} className={(data.configured ? secondary : primary) + actionSize} disabled={blocked} onClick={() => show('openai')}>
        {(width >= 318 || tight) && <KeyRound size={16} />}{!compact && !data.configured && 'Conectar '}OpenAI{data.configured && layout.chat && ' · Clave compartida'}
        {data.configured && !tight && width >= 318 && <span className={'h-2 w-2 rounded-full ' + (keyAvailable ? 'bg-emerald-500' : 'bg-amber-500')} />}
      </button>}
    </header>
    {interrupted && <BotAccessRecovery attempt={interrupted} checking={saving} onCheck={recoverAccess} />}
    {!data || !snapshot || denied ? !interrupted && <div className={card + ' flex-1 items-center justify-center gap-4 p-4 text-center'}>
      {saving ? <><Loader2 className="motion-safe:animate-spin text-emerald-700" size={26} /><p role="status">Cargando agentes…</p></> :
        <><ShieldCheck size={28} className="text-slate-500" />
          <div><h2 className="text-base font-semibold text-slate-900">{denied ? 'Acceso restringido' : 'No se pudieron cargar los agentes'}</h2><p role="alert" className="mt-1 max-w-md leading-5">{error}</p></div>
          <button type="button" className={secondary} onClick={() => void load()}>Volver a intentar</button></>}
    </div> : <div className={interrupted ? 'hidden' : 'contents'} inert={!!interrupted}>
      {!layout.library && <div className="flex min-w-0 shrink-0 items-center gap-2">
        <button type="button" disabled={saving} onClick={() => show('library')} className={secondary + ' min-w-0 flex-1 !shrink !justify-start'}>
          <PanelLeft size={16} className="shrink-0" /><span className="flex-1 truncate text-left">{bot?.profile.name || 'Nuevo agente'}</span>
          <Badge bot={bot} /><ChevronDown className="shrink-0" size={15} />
        </button>
        {editor.id && <button type="button" disabled={blocked || !newAllowed} aria-label="Nuevo agente" title="Nuevo agente" onClick={() => protect(() => reset())} className={secondary + ' !px-2'}><Plus size={18} /></button>}
      </div>}
      {editor.recoveredRevision !== undefined && !dialog && <div role="status" className="shrink-0 rounded-xl bg-amber-50 px-3 py-2 text-xs leading-5 text-amber-900">
        El agente ya no figura en esta cuenta. Conservamos tus cambios en un borrador nuevo.
        {!newAllowed && ' Alcanzaste el máximo de agentes.'}
      </div>}
      {(error || notice || !snapshot.encryption_ready) && !dialog && <div role={error ? 'alert' : 'status'} className={'flex shrink-0 items-center gap-2 rounded-xl border px-3 py-2 text-xs leading-5 ' +
        (error ? 'border-rose-200 bg-rose-50 text-rose-800' : notice ? 'border-emerald-200 bg-emerald-50 text-emerald-900' : 'border-amber-200 bg-amber-50 text-amber-900')}>
        {error || !notice ? <AlertCircle className="shrink-0" size={16} /> : <CheckCircle2 className="shrink-0" size={16} />}
        <span className="min-w-0 flex-1">{error || notice || 'El servidor debe habilitar el cifrado para usar OpenAI. Puedes editar borradores.'}</span>
        {stale ? <button type="button" onClick={refresh} disabled={saving} className="min-h-11 font-semibold underline">Actualizar</button> :
          (error || notice) && <button type="button" onClick={() => { setError(''); setNotice('') }} aria-label="Cerrar aviso" className="-my-2 grid h-11 w-11 shrink-0 place-items-center"><X size={15} /></button>}
      </div>}
      <div className="grid min-h-0 flex-1 gap-3" style={{ gridTemplateRows: testing ? 'auto minmax(0,1fr)' : 'minmax(0,1fr)', gridTemplateColumns: layout.library ? 'clamp(216px, 20%, 272px) minmax(0, 1fr) clamp(312px, 30%, 430px)' : layout.chat ? 'minmax(0, 1fr) minmax(302px, 39%)' : 'minmax(0, 1fr)' }}>
        {layout.library && <aside className={card}>{library}</aside>}
        <div className={card}>
          {!testing && (layout.library || !!bot) && <div className={'flex shrink-0 items-center gap-2 px-4 ' + (compact ? 'py-1' : 'py-3')}>
            {layout.library && <>
              <Avatar name={draft.name} avatar={draft.avatar} small />
              <h2 className="min-w-0 truncate text-[15px] font-semibold text-slate-900">{draft.name || 'Nuevo agente'}</h2>
              <Badge bot={bot} />
            </>}
            {!layout.library && <span className="min-w-0 text-xs text-slate-500">
              {live?.active ? <><strong className="block truncate font-semibold text-slate-800">{live.name}</strong>{providerName(live.provider)} · +{live.phone}</> : 'Borrador'}
            </span>}
            <div className="ml-auto flex shrink-0 items-center gap-1">
              {bot && <button type="button" disabled={blocked} className={quiet + ' !px-2 text-xs'}
                aria-label="Importar o exportar agente" title="Importar o exportar agente" onClick={() => show('export')}>
                <ArrowRightLeft size={16} aria-hidden />{(width >= 1420 || (!live?.active && width >= 520)) && 'Archivo'}
              </button>}
              {live?.active && live.ready && <button type="button" disabled={blocked} className={secondary + ' !px-2 text-xs'}
                aria-label="Conversaciones del agente" title="Conversaciones del agente" onClick={() => show('conversations')}>
                <MessageSquareText size={15} aria-hidden />{width >= 520 && 'Conversaciones'}
              </button>}
              {live?.active ? <button type="button" disabled={blocked} className={secondary + ' !px-2 text-xs'} onClick={() => show('pause')}><Pause size={14} />Pausar</button> :
                bot && <button disabled={blocked} type="button" aria-label="Eliminar agente" title="Eliminar agente" onClick={() => show('delete')} className={quiet + ' !px-2 hover:!bg-rose-50 hover:!text-rose-700'}><Trash2 size={16} /></button>}
            </div>
          </div>}
          <nav className={'grid shrink-0 gap-1 border-b border-slate-100 p-1.5 ' + (layout.chat ? 'grid-cols-10' : 'grid-cols-12')} aria-label="Configurar agente">
            {pages.filter(item => !layout.chat || (item.id !== 'test' && item.id !== 'design')).map(item =>
              <button key={item.id} type="button" aria-label={item.label} title={item.label} onClick={() => item.id === 'test' || item.id === 'design' ? openChat(item.id) : setSection(item.id)} aria-current={activePage === item.id ? 'page' : undefined}
                className={'flex min-h-11 min-w-0 items-center justify-center rounded-xl font-semibold transition-colors focus-visible:outline-emerald-700 ' +
                  (layout.chat
                    ? (item.id === 'follow' || item.id === 'channel' ? 'col-span-3 ' : 'col-span-2 ')
                    : (item.id === 'design' || item.id === 'test' || item.id === 'channel' ? 'col-span-4 ' : 'col-span-3 ')) +
                  (width < 730 || (layout.chat && width < 1560) ? 'flex-col gap-1 text-[10px]' : 'gap-1.5 px-1 text-xs') +
                  (activePage === item.id ? ' bg-emerald-50 text-emerald-800 ring-1 ring-inset ring-emerald-100' : ' text-slate-600 hover:bg-slate-50')}>
                <item.icon className="shrink-0" size={15} aria-hidden />{width < 770 || (layout.chat && width < 1650) ? item.short : item.label}
              </button>)}
          </nav>
          <div className={testing ? 'hidden' : 'min-h-0 flex-1 overflow-y-auto overscroll-contain'} ref={fields} tabIndex={-1}>
            <fieldset disabled={saving && busy !== 'design'} className={'min-w-0 space-y-4 ' + (compact ? 'p-3' : 'p-5')}>
              {live?.active && (layout.library || !live.ready || hasChanges) && <Note icon={live.ready ? Check : CircleAlert} warn={!live.ready || !!hasChanges}>
                {!hasChanges && layout.library && <><strong>{live.name}</strong> en {providerName(live.provider)} · +{live.phone} · {botModelName(live.model || snapshot.model)}.</>}
                {!live.ready && ' Revisa la conexión y los permisos de la línea.'}
                {hasChanges && <span className="block font-medium">Tus cambios todavía no se aplican en WhatsApp. {activePage!=='channel' && <button type="button" onClick={()=>setSection('channel')} className="font-semibold underline">Revisar publicación</button>}</span>}
              </Note>}
              {activePage === 'profile' && !editor.id && newAllowed && !stale && <NewAgentSources catalog={data.catalog_enabled === true}
                onStart={mode => protect(() => { reset(); if (mode !== 'blank') show(mode) })} />}
              {activePage === 'profile' && <ProfileFields profile={draft} snapshot={snapshot} wide={width >= 1300 || (!layout.chat && width >= 620)}
                onDesign={layout.chat ? undefined : () => openChat('design')} onChange={patch => setEditing({ ...editor, profile: { ...draft, ...patch } })} />}
              {activePage === 'instructions' && !interrupted && <>
                <RequestGuide profile={draft} previous={bot?.profile} review={reviewPolicy} accepted={verifiedPolicy}
                  onAccept={approved => setAcceptedPolicy(approved ? sourceRevision : '')}
                  onAgenda={() => openLinkedSection('agenda')}
                  onDesign={text => { setDesignPrompt({ text }); openChat('design') }} />
                <InstructionFields key={editor.id} instructions={draft.instructions || []}
                onPending={setInstructionPending} suspendDialog={exit.confirming}
                disabled={stale || saving && busy !== 'design'} onDesign={() => openChat('design')}
                onChange={instructions => setEditing({ ...editor, profile: afterRuleEdit(draft, instructions) })} />
              </>}
              {activePage === 'knowledge' && <>
                <KnowledgeFields key={editor.id} profile={draft} onAgenda={() => setSection('agenda')} onChange={patch => setEditing({ ...editor, profile: { ...draft, ...patch } })} />
                <AgentArticles imagesOnly key={editor.id} account={account} user={user} keyRevision={keyAvailable ? data.key_revision : undefined}
                  profile={draft} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})} />
              </>}
              {activePage === 'agenda' && <AgentAgenda key={editor.id} keyRevision={keyAvailable ? data.key_revision : undefined} account={account} user={user} profile={draft}
                onConfigure={openLinkedSection} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})} />}
              {activePage === 'handoff' && <HandoffPanel profile={draft} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})} />}
              {activePage === 'examples' && <ExamplesPanel profile={draft} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})} onTry={question => {
                if (dirty.profile || !bot) {setError('Guarda los cambios antes de probar el ejemplo.');return}
                setExample({question}); openChat('test')
              }} />}
              {activePage === 'follow' && <FollowSettings profile={draft} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})}
                onManage={live?.active && live.ready ? ()=>show('conversations') : undefined}/>}
              {activePage === 'memory' && <MemorySettings profile={draft} onChange={patch => setEditing({...editor,profile:{...draft,...patch}})}
                onManage={live?.active && live.ready ? ()=>show('conversations') : undefined}/>}
              {activePage === 'channel' && !interrupted && <ChannelFields bot={bot} snapshot={snapshot} draft={editor.channel}
                onLimits={snapshot.limits ? () => show('limits') : undefined}
                exclusions={<AgentExclusionSection key={[account, user, editor.id].join(':')} account={account} user={user} bot={bot?.id || ''} name={bot?.profile.name}
                  pilot={editor.channel.audience === 'pilot' ? editor.channel.recipients : ''} onAccessFailure={accessFailure} />}
                onDevices={() => { returningFromDevices.current = true }} onRefresh={() => { returningFromDevices.current = false; void load() }}
                onChange={patch => setEditing({ ...editor, channel: { ...editor.channel, ...patch } })} />}
            </fieldset>
          </div>
          {!testing && <footer className="flex shrink-0 flex-wrap items-center gap-x-2 gap-y-1 border-t border-slate-100 bg-slate-50/70 p-3">
            {activePage === 'channel' && reviewLimit ? <>
              <span className="min-w-[90px] flex-1 text-xs leading-4 text-slate-600">Ajusta el cupo sin publicar el borrador.</span>
              <button type="button" disabled={saving} className={primary} onClick={() => show('limits')}>
                <Gauge size={15} aria-hidden />Revisar límites
              </button>
            </> : activePage === 'channel' && !dirty.profile ? <>
              <span className="min-w-[90px] flex-1 text-xs leading-4 text-slate-600">{designPending ? 'Revisa el chat de configuración.' : channelUnchanged ? 'Publicación al día' : prepared?.error || 'Listo para confirmar'}</span>
              <button type="button" disabled={blocked || !canActivate} className={primary} onClick={() => show('activate')}>
                <Play size={15} />{live?.active ? 'Actualizar' : editor.channel.audience === 'pilot' ? 'Activar para pruebas' : 'Activar'}
              </button>
            </> : <>
              {followError || scheduleIssue || draftIssue || !verifiedPolicy ? <button type="button" className="min-h-11 min-w-[72px] flex-1 text-left text-xs font-medium leading-4 text-amber-800 hover:underline"
                onClick={() => {
                  if (scheduleIssue && !followError) return openLinkedSection('agenda')
                  setSection(followError ? 'follow' : draftIssue?.section ?? 'instructions')
                  if (fields.current) fields.current.scrollTop = 0
                }}>{followError ? 'Revisa el seguimiento' : scheduleIssue || draftIssue?.message || 'Revisa las solicitudes antes de guardar'}</button>
                : dirty.profile && !draft.name.trim() && activePage !== 'profile'
                ? <button type="button" className="min-h-11 min-w-[72px] flex-1 text-left text-xs font-medium leading-4 text-emerald-700 hover:underline"
                  onClick={() => setSection('profile')}>Añade un nombre en Perfil para guardar</button>
                : <span className="min-w-[76px] flex-1 text-xs leading-4 text-slate-500">{dirty.profile ? 'Sin guardar' : bot ? bot.tested ? 'Prueba completada' : 'Borrador guardado' : 'Borrador'}</span>}
              {(!dirty.profile && bot) ? <button type="button" className={primary} disabled={blocked} onClick={() => {
                if (!complete) {
                  setSection(hasKnowledge(draft) ? 'profile' : 'knowledge')
                  requestAnimationFrame(() => fields.current?.querySelector<HTMLTextAreaElement>('textarea:placeholder-shown')?.focus())
                } else if (!keyAvailable) show('openai')
                else if (!showChannel) openChat('test')
                else setSection('channel')
              }}>{!complete ? 'Completar' : !keyAvailable ? 'Configurar OpenAI' : showChannel ? (!live?.active && !hasAvailableLine(data.lines, bot.id) ? 'Vincular WhatsApp' : 'Ver canal') : 'Probar'}<ArrowRight size={15} /></button> :
                <button type="button" disabled={!canSave} className={primary} onClick={() => void save()}>
                  {busy === 'save' ? <Loader2 size={15} className="motion-safe:animate-spin" /> : <Save size={15} />}Guardar{editor.recoveredRevision !== undefined ? ' como nuevo' : !compact && ' borrador'}
                </button>}
            </>}
          </footer>}
        </div>
        <div className={layout.chat || testing ? 'flex min-h-0 min-w-0 flex-col gap-2 [&>section]:flex-1' : 'hidden'}>
          {layout.chat && <div className="flex shrink-0 items-center gap-1 rounded-2xl border border-slate-200 bg-white p-1 shadow-sm" role="group" aria-label="Chats privados del agente">
            {pages.filter(page => page.id === 'design' || page.id === 'test').map(page =>
              <button type="button" key={page.id} aria-pressed={chat === page.id} onClick={() => openChat(page.id)}
                className={button + ' flex-1 !shrink !gap-1.5 !px-1 !text-xs ' + (chat === page.id ? 'bg-emerald-50 text-emerald-800' : 'text-slate-600 hover:bg-slate-50')}>
                <page.icon size={15} aria-hidden />{page.id === 'design' ? page.label : 'Probar agente'}
                {page.id === 'design' && designPending && <span aria-label="Cambios pendientes" className="h-1.5 w-1.5 rounded-full bg-amber-500" />}
              </button>)}
          </div>}
          {/* Keep unsent instructions when adding the first key. A rotation or removal starts a fresh conversation. */}
          <DesignChat key={designSession + ':' + Math.max(1, data.key_revision)} visible={chat === 'design'} profile={draft} busy={saving} stale={stale}
            sending={busy === 'design'} snapshot={snapshot} onKey={() => show('openai')} onPending={setDesignPending}
            onReview={({section, row, field, answer}) => {
              setSection(section)
              const owner = fields.current
              if (!owner) return
              owner.scrollTop = 0
              requestAnimationFrame(() => {
                if (owner !== fields.current || !owner.isConnected) return
                const item = row && Array.from(owner.querySelectorAll<HTMLElement>('[data-design-row]'))
                  .find(el => el.dataset.designRow === row)
                const control = item
                  ? section === 'examples' ? item.querySelectorAll('textarea')[answer ? 1 : 0] : item.querySelector('button')
                  : !row && field && Array.from(owner.querySelectorAll<HTMLElement>('[data-design-field]'))
                    .find(el => el.dataset.designField === field)
                if (control) {
                  control.scrollIntoView({block:'center'})
                  control.focus({preventScroll:true})
                } else {
                  owner.focus({preventScroll:true})
                }
              })
            }}
            revision={editor.revision} recoveredRevision={editor.recoveredRevision} prompt={designPrompt}
            onAsk={(profile, question, history, design) => mutate({ action: 'design', method: 'POST', path: '/design', design,
              data: { key_revision: data.key_revision, profile, question, history, ...(editor.id ? { bot_id: editor.id, revision: editor.revision } : {}) } })}
            onApply={profile => {
              setEditing({ ...editor, profile })
              setSection(proposalSection(profile, draft))
              if (fields.current) fields.current.scrollTop = 0
            }} />
          <TrialChat account={account} user={user} key={editor.id + ':' + editor.revision + ':' + data.key_revision + ':' + (draft.model || snapshot.model)} visible={chat === 'test'} bot={bot} profile={draft}
            onCasePending={setCasePending} suspendDialog={exit.confirming}
            busy={saving} stale={stale} sending={busy === 'test'} dirty={dirty.profile || editor.revision !== bot?.revision} snapshot={snapshot} onKey={() => show('openai')} onAccessFailure={accessFailure}
            example={example} onExampleUsed={()=>setExample(undefined)}
            onAsk={(question, history, context) => mutate({ action: 'test', method: 'POST', path: '/' + editor.id + '/test', data: { ...version, question, history, ...context } })}
            onChannel={activePage === 'channel' ? undefined : () => setSection('channel')} />
        </div>
      </div>
      {(dialog === 'catalog' || dialog === 'import' || dialog === 'export') &&
        <AgentTransferDialog key={account + ':' + user} snapshot={snapshot} mode={dialog} bot={bot} user={user}
          unsaved={unsaved || pending} onAccessFailure={accessFailure} onClose={close} onSaved={openImported} />}
      {dialog === 'library' && <AdminFormDialog open title="Mis agentes" description="Selecciona un borrador o una publicación." icon={Bot} size="password" onClose={close}
        footer={<button type="button" className={secondary} onClick={close}>Cerrar</button>} bodyClassName="!p-0">{library}</AdminFormDialog>}
      {dialog === 'openai' && <OpenAIKeyDialog snapshot={snapshot} busy={saving} error={error} onClose={close} onSave={key => void saveKey(key)} />}
      {dialog === 'limits' && snapshot.limits && <AgentLimitsDialog limits={snapshot.limits} snapshot={snapshot} bot={bot}
        agentLimit={editor.channel.limit} busy={saving} stale={stale} error={error} suspended={exit.confirming}
        onPending={setLimitsPending} onClose={close} onReload={reloadLimits} onSave={saveLimits} />}
      {dialog === 'conversations' && live?.active && live.ready &&
        <BotConversations account={account} user={user} live={live} bot={editor.id} onClose={close} onAccessFailure={accessFailure} />}
    {exit.confirming && <AdminFormDialog open size="role" icon={CircleAlert}
      title="¿Salir sin guardar?" description="Hay cambios pendientes en el agente." onClose={exit.stay}
      footer={<>
        <button type="button" className={quiet} onClick={exit.stay}>Seguir editando</button>
        <button type="button" className={button + ' bg-rose-700 text-white hover:bg-rose-800'} onClick={exit.leave}>Salir sin guardar</button>
      </>}>
      <p className="text-sm leading-6">{casePending ? 'Si sales, perderás el caso de prueba y los demás cambios sin guardar.' : 'Si sales, perderás las ediciones sin guardar y las propuestas del chat.'}</p>
    </AdminFormDialog>}
    {dialog && ['discard', 'delete', 'activate', 'pause'].includes(dialog) && <AdminFormDialog open size="role"
        title={dialog === 'discard' ? '¿Descartar los cambios?' : dialog === 'pause' ? '¿Pausar el agente?' : dialog === 'delete' ? '¿Eliminar el agente?' : 'Confirmar publicación'}
        description={dialog === 'discard' ? 'Se perderán los cambios sin guardar y las propuestas del chat.' : bot?.profile.name}
        icon={dialog === 'activate' ? Play : dialog === 'pause' ? Pause : CircleAlert} busy={saving} onClose={close}
        footer={<>
          <button type="button" className={quiet} onClick={close} disabled={saving}>Cancelar</button>
          <button type="button" className={dialog === 'activate' ? primary : button + ' bg-rose-700 text-white hover:bg-rose-800'} disabled={blocked && dialog !== 'discard'} onClick={() => {
            if (dialog === 'discard') { const fn = deferred.current; close(); fn?.() }
            else if (dialog === 'delete' || dialog === 'activate' || dialog === 'pause') void publish(dialog)
          }}>
            {saving && <Loader2 size={16} className="motion-safe:animate-spin" />}
            {dialog === 'discard' ? 'Descartar' : dialog === 'pause' ? 'Pausar' : dialog === 'delete' ? 'Eliminar' : editor.channel.audience === 'pilot' ? 'Activar para pruebas' : 'Activar en todos los chats privados'}
          </button>
        </>}>
        {dialog === 'activate' && prepared?.settings && <div className="space-y-3 text-[13px] leading-5 text-slate-700">
          <Note icon={MessageSquareText} warn={prepared.settings.audience === 'all'}>
            <strong>{prepared.line?.name} · {providerName(prepared.settings.provider)} · +{prepared.settings.phone}</strong><br />
            {prepared.settings.audience === 'pilot' ? 'Solo responderá a ' + prepared.settings.pilot_phones.map(phone => '+' + phone).join(', ') + '.' : prepared.settings.allow_private_ids ? 'Responderá en chats privados, incluidos los verificados sin número visible cuando no haya números excluidos.' : 'Responderá a los mensajes de texto de chats privados con número verificado.'}
          </Note>
          <ReservationNotice profile={draft} />
          <p>Clarín envía a OpenAI el perfil, la información vigente y la pregunta del cliente. {contextNotice(draft.conversation_context)}</p>
          {draft.follow_up?.enabled && <Note icon={CalendarClock}>Seguimiento activo. El agente podrá iniciar mensajes autorizados, incluso en Sugerencia. Cada revisión cuenta dentro del límite diario.</Note>}
          <p>{draft.memory_enabled && 'También guarda y comparte las preferencias explícitas durante 7 días. '}Los grupos y los archivos quedan excluidos.</p>
          <p>OpenAI cobra por el uso de <strong>{botModelName(draft.model || snapshot.model)}</strong>. El límite es de <strong>{prepared.settings.daily_limit} consultas diarias</strong> para este agente. Revisa posibles errores de la IA en Chats.</p>
          {live?.active && !draft.memory_enabled && <Note icon={Brain} warn>Al publicar con las preferencias desactivadas se eliminarán las que este agente haya guardado.</Note>}
          <p>El agente siempre pedirá confirmación antes de pasar el chat al equipo.</p>
          {live?.active && <p>Los cambios se aplicarán en WhatsApp al +{live.phone}.</p>}
        </div>}
        {dialog === 'pause' && <p className="text-sm leading-6">Dejará de responder en +{live?.phone}. Se conservarán el perfil, el canal y los chats. Los envíos ya entregados al proveedor no se pueden cancelar.</p>}
        {dialog === 'delete' && <p className="text-sm leading-6">Se eliminarán el perfil, sus casos de prueba y la configuración de canal. Se conservarán la clave de la cuenta y las conversaciones. Esta acción no se puede deshacer.</p>}
        {dialog === 'discard' && <p className="text-sm leading-6">Puedes cancelar para volver al borrador.</p>}
        {error && <p className="mt-3 text-sm text-rose-700" role="alert">{error}</p>}
      </AdminFormDialog>}
    </div>}
  </div>
}
