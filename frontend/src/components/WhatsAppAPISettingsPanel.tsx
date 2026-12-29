'use client'

import Link from 'next/link'
import { useCallback, useEffect, useRef, useState } from 'react'
import {
  AlertCircle, ArrowUpRight, Check, CheckCircle2, ChevronDown, CircleDashed,
  ContactRound, Copy, ExternalLink, FileText, History, Loader2, MessageCircle,
  Plus, RefreshCw, ShieldCheck, Smartphone, Unplug, XCircle,
} from 'lucide-react'
import { matchesInboxEvent } from '@/components/chat/chatInboxSession'
import { apiGet, apiPost, subscribeWebSocket } from '@/lib/api'
import { isImportable, isImporting, observeSync, quietSync, syncLabel, syncPollDelay, waitForCompanion, type WhatsAppSync } from '@/lib/cloudCoexistence'
import { CloudTemplateEditor } from '@/components/settings/CloudTemplateEditor'
import { useCloudSignup } from '@/components/settings/useCloudSignup'
import { StudioDialog, studioPrimary, studioQuiet, studioSecondary } from '@/components/meta/StudioDialog'

interface Overview {
  cloud_channel_count: number
  template_count: number
  approved_templates: number
  webhook_event_count: number
  open_window_count: number
}

interface CloudConfiguration {
  ready: boolean
  embedded_signup_ready: boolean
  app_id?: string
  configuration_id?: string
  graph_version: string
  webhook_url?: string
  webhook_verify_configured: boolean
  webhook_signature_configured: boolean
  token_encryption_configured: boolean
  missing: string[]
}

interface CloudChannel {
  id: string
  name?: string
  phone?: string
  status?: string
  waba_id?: string
  phone_number_id?: string
  api_display_phone?: string
  api_webhook_status?: string
  api_billing_status?: string
  api_sending_enabled: boolean
  api_templates_enabled: boolean
}

interface Template {
  id: string
  device_id?: string
  name: string
  language: string
  category: string
  status: string
  updated_at: string
}

interface WebhookEvent {
  id: string
  event_type: string
  phone_number_id: string
  processed: boolean
  error_message?: string
  received_at: string
}

interface ConversationWindow {
  chat_id: string
  jid: string
  name?: string
  customer_service_window_expires_at?: string
  can_reply: boolean
}


type Section = 'Números' | 'Plantillas' | 'Actividad'
type Notice = { type: 'success' | 'error'; text: string }
type Action = 'import' | 'pause' | 'templates/sync' | 'refresh'
type Modal =
  | { type: 'signup' }
  | { type: 'template'; channel: CloudChannel }
  | { type: 'pause'; channel: CloudChannel }
  | { type: 'import'; channel: CloudChannel; item: WhatsAppSync }

const status: Record<string, string> = {
  draft: 'Borrador', pending: 'En revisión', approved: 'Aprobada', rejected: 'Rechazada', paused: 'En pausa',
  submitting: 'Enviando', failed: 'Error al enviar', unknown: 'Sin confirmar', disabled: 'Desactivada',
}
const date = (value?: string) => value
  ? new Date(value).toLocaleString('es-PE', { day: '2-digit', month: 'short', hour: '2-digit', minute: '2-digit' }) : '—'

const channelName = (channel: CloudChannel) => channel.api_display_phone || channel.phone || channel.name || 'Número de WhatsApp'
const empty = 'px-4 py-8 text-center text-sm text-slate-500'
const panel = 'min-w-0 overflow-hidden rounded-2xl border border-slate-200 bg-white'
const smallAction = 'inline-flex min-h-10 items-center gap-1.5 rounded-lg px-2 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 disabled:opacity-50'
const pageTabs: Section[] = ['Números', 'Plantillas', 'Actividad']

function ImportStatus({ item, select, disabled }: { item: WhatsAppSync; select: () => void; disabled: boolean }) {
  const contacts = item.kind === 'smb_app_state_sync'
  const Icon = contacts ? ContactRound : History
  const active = isImporting(item)
  const accessible = isImportable(item)
  return <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 py-3">
    <Icon className="size-[17px] shrink-0 text-slate-500" />
    <div className="min-w-[9rem] flex-1">
      <p className="text-[13px] font-medium text-slate-800">{contacts ? 'Contactos' : 'Historial de mensajes'}</p>
      <div className="mt-0.5 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-slate-500">
        {item.state === 'complete' && !item.pending && !item.errors && <Check className="size-3.5 text-emerald-700" />}
        <span>{syncLabel(item)}</span>
        {accessible && <span>hasta {date(item.deadline)}</span>}
        {item.received > 0 && <span>· {item.received.toLocaleString('es-PE')} recibidos</span>}
        {item.skipped > 0 && <span>· {item.skipped} omitidos</span>}
        {!!item.errors && <span className="text-amber-800">· {item.errors} lotes con error</span>}
      </div>
      {active && !contacts && item.progress > 0 && <progress aria-label="Importando historial" className="mt-2 block h-1 w-full max-w-64 accent-emerald-700" max={100} value={item.progress} />}
      {quietSync(item) && <p className="mt-1 text-xs leading-5 text-slate-600">Usa «Actualizar» para consultar si llegaron más datos.</p>}
    </div>
    {accessible && <button type="button" disabled={disabled} onClick={select} className={smallAction + ' text-emerald-700'} aria-label={contacts ? 'Importar contactos' : 'Importar historial'}>Importar<ArrowUpRight size={14} /></button>}
  </div>
}

export default function WhatsAppAPISettingsPanel({ accountID, canChats }: { accountID: string; canChats: boolean }) {
  const [overview, setOverview] = useState<Overview | null>(null)
  const [configuration, setConfiguration] = useState<CloudConfiguration | null>(null)
  const [channels, setChannels] = useState<CloudChannel[]>([])
  const [sync, setSync] = useState<WhatsAppSync[]>([])
  const [templates, setTemplates] = useState<Template[]>([])
  const [events, setEvents] = useState<WebhookEvent[]>([])
  const [windows, setWindows] = useState<ConversationWindow[]>([])
  const [loading, setLoading] = useState(true)
  const [working, setWorking] = useState('')
  const [section, setSection] = useState<Section>('Números')
  const [message, setMessage] = useState<Notice>()
  const [modal, setModal] = useState<Modal>()
  const [contacts, setContacts] = useState(false)
  const [history, setHistory] = useState(false)
  const [copied, setCopied] = useState(false)
  const controller = useRef<AbortController | null>(null)
  const locked = useRef(false)
  const load = useCallback(async () => {
    controller.current?.abort()
    const session = new AbortController()
    controller.current = session
    const options = { signal: session.signal }
    setLoading(true)
    const [config, counts, lines, requests, list, recent, conversations] = await Promise.all([
      apiGet<{ configuration: CloudConfiguration }>('/api/whatsapp-api/configuration', options),
      apiGet<{ overview: Overview }>('/api/whatsapp-api/overview', options),
      apiGet<{ channels: CloudChannel[] }>('/api/whatsapp-api/connections', options),
      apiGet<{ sync: WhatsAppSync[] }>('/api/whatsapp-api/coexistence', options),
      apiGet<{ templates: Template[] }>('/api/whatsapp-api/templates', options),
      ...(section === 'Actividad' ? [
        apiGet<{ events: WebhookEvent[] }>('/api/whatsapp-api/webhook-events?limit=20', options),
        canChats ? apiGet<{ windows: ConversationWindow[] }>('/api/whatsapp-api/windows?limit=20', options) : undefined,
      ] as const : [undefined, undefined] as const),
    ] as const)
    if (session.signal.aborted) return
    if (config.success) setConfiguration(config.data?.configuration || null)
    if (counts.success) setOverview(counts.data?.overview || null)
    if (lines.success) setChannels(lines.data?.channels || [])
    if (requests.success) setSync(current => observeSync(current, requests.data?.sync || []))
    if (list.success) setTemplates(list.data?.templates || [])
    if (recent?.success) setEvents(recent.data?.events || [])
    if (conversations?.success) setWindows(conversations.data?.windows || [])
    if ([config, counts, lines, requests, list, recent, conversations].some(result => result && !result.success)) {
      setMessage({ type: 'error', text: 'Faltan datos de la conexión. Actualiza para volver a consultarlos.' })
    }
    setLoading(false)
  }, [section, canChats])

  useEffect(() => {
    void load()
    return () => controller.current?.abort()
  }, [load])
  useEffect(() => {
    let refresh: number | undefined
    const cancel = subscribeWebSocket(event => {
      if (!matchesInboxEvent(accountID, event)) return
      const msg = event as { event?: string; data?: { provider?: string } }
      if (msg.event !== 'device_status' || msg.data?.provider !== 'whatsapp_cloud_api') return
      window.clearTimeout(refresh)
      refresh = window.setTimeout(() => { void load() }, 100)
    })
    return () => { cancel(); window.clearTimeout(refresh) }
  }, [load, accountID])
  useEffect(() => {
    const delay = syncPollDelay(sync)
    if (!delay || section !== 'Números' || loading) return
    const session = new AbortController()
    let busy = false
    const timer = window.setInterval(async () => {
      if (document.hidden || busy) return
      if (!syncPollDelay(sync)) {
        setSync(current => [...current])
        return
      }
      busy = true
      const response = await apiGet<{ sync: WhatsAppSync[] }>('/api/whatsapp-api/coexistence', { signal: session.signal })
      busy = false
      if (!response.success || session.signal.aborted) return
      const next = response.data?.sync || []
      if (sync.some(item => next.find(row => row.device_id === item.device_id)?.lifecycle !== item.lifecycle)) {
        void load()
      } else setSync(current => observeSync(current, next))
    }, delay)
    return () => { window.clearInterval(timer); session.abort() }
  }, [sync, section, loading, load])

  const signup = useCloudSignup(accountID, configuration, notice => {
    setModal(undefined)
    setMessage(notice)
    void load()
  })
  const close = () => {
    if (signup.saving || locked.current) return
    signup.cancel()
    setModal(undefined)
  }
  const run = async (channel: CloudChannel, action: Action, item?: WhatsAppSync) => {
    if (locked.current) return
    locked.current = true
    setWorking(channel.id)
    setMessage(undefined)
    const response = await apiPost<{ warning?: string }>(`/api/whatsapp-api/connections/${channel.id}/${action}`, {
      confirm: action === 'pause' || action === 'import',
      contacts: item?.kind === 'smb_app_state_sync',
      history: item?.kind === 'history',
    })
    locked.current = false
    setWorking('')
    setModal(undefined)
    if (response.success) {
      const success = { import: 'Solicitud en cola. Puedes seguir trabajando.', pause: 'Se desconectó la línea de Clarín.', refresh: 'Conexión verificada.', 'templates/sync': 'Plantillas actualizadas.' }
      setMessage({ type: 'success', text: response.data?.warning || success[action] })
    } else setMessage({ type: 'error', text: response.error || 'No se pudo completar la acción.' })
    void load()
  }
  const active = channels.filter(line => line.api_sending_enabled)
  const showSetup = () => {
    setContacts(false)
    setHistory(false)
    signup.prepare()
    setModal({ type: 'signup' })
  }
  const syncByDevice = (line: CloudChannel) => sync.filter(item => item.device_id === line.id)
  return (
    <div className="[container-type:inline-size] space-y-4 text-sm text-slate-700">
      <header className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <div className="flex items-center gap-2">
            <h3 className="text-lg font-semibold tracking-tight text-slate-950">WhatsApp Business</h3>
            <button type="button" className="inline-flex size-9 items-center justify-center rounded-full text-slate-500 hover:bg-slate-100" title="Actualizar" aria-label="Actualizar" disabled={loading}
              onClick={() => { setMessage(undefined); void load() }}><RefreshCw className={loading ? 'animate-spin' : ''} size={15} /></button>
          </div>
          <p className="text-[13px] leading-5 text-slate-500">Usa el mismo número en tu teléfono y en Chat API.</p>
        </div>
        {canChats && active.length > 0 && <Link href="/dashboard/chat-api" className={studioSecondary}><MessageCircle size={16} />Abrir Chat API</Link>}
      </header>
      <div className="flex gap-4 overflow-x-auto border-b border-slate-200 sm:gap-6" aria-label="Secciones de WhatsApp">
        {pageTabs.map(tab => <button key={tab} type="button" aria-label={tab} onClick={() => setSection(tab)} aria-pressed={section === tab}
          className={`flex min-h-11 items-center gap-1.5 border-b-2 text-[13px] font-medium transition-colors ${tab === section ? 'border-emerald-700 text-emerald-800' : 'border-transparent text-slate-500 hover:text-slate-800'}`}>
          {tab}
          {tab !== 'Actividad' && <span className="hidden rounded-full bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600 sm:inline">{tab === 'Números' ? channels.length : templates.length}</span>}
        </button>)}
      </div>
      {message && <div role={message.type === 'error' ? 'alert' : 'status'}
        className={`flex items-start gap-2 rounded-xl p-3 text-[13px] ${message.type === 'error' ? 'bg-amber-50 text-amber-900' : 'bg-emerald-50 text-emerald-900'}`}>
        {message.type === 'error' ? <AlertCircle className="mt-0.5 size-4 shrink-0" /> : <CheckCircle2 className="mt-0.5 size-4 shrink-0" />}
        <span className="min-w-0 break-words">{message.text}</span>
      </div>}
      {section === 'Números' && <>
        <section className={panel}>
          <div className="flex flex-wrap items-center gap-3 p-4 sm:p-5">
            <div className="relative flex size-11 shrink-0 items-center justify-center rounded-[15px] bg-emerald-50 text-emerald-700">
              <Smartphone size={23} strokeWidth={1.7} />
              <MessageCircle size={18} strokeWidth={2} className="absolute -right-0.5 bottom-1 rounded-full bg-emerald-50 fill-emerald-700 text-emerald-50" />
            </div>
            <div className="min-w-[min(12rem,100%)] flex-1">
              <h4 className="font-semibold text-slate-900">Coexistencia con Meta</h4>
              <p className="mt-1 text-xs leading-5 text-slate-500">{!configuration && loading ? 'Comprobando requisitos…' : configuration?.ready ? 'Configuración lista · Facturación directa de Meta' : 'Completa la configuración antes de conectar tu línea.'}</p>
            </div>
            <button type="button" className={studioPrimary} onClick={showSetup} disabled={!configuration?.ready || !accountID || !!working}>
              <Plus size={16} />Conectar número
            </button>
          </div>
          {configuration && <details className="group border-t border-slate-100 bg-slate-50/70 px-4 sm:px-5" open={!configuration.ready}>
            <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-xs font-medium text-slate-600">
              <ShieldCheck size={16} className={configuration.ready ? 'text-emerald-700' : 'text-amber-700'} />
              Configuración del servidor <ChevronDown size={15} className="ml-auto group-open:rotate-180" />
            </summary>
            <div className="grid gap-2 pb-4 text-xs leading-5">
              {!configuration.ready && <p className="break-words text-amber-900">Faltan ajustes en el servidor. Pide al administrador que revise {configuration.missing.join(', ')}.</p>}
              {configuration.webhook_url && <div className="flex items-center gap-2">
                <span className="min-w-0 flex-1 break-all">Webhook · {configuration.webhook_url}</span>
                <button type="button" aria-label="Copiar webhook" className={smallAction} onClick={async () => {
                  try { await navigator.clipboard.writeText(configuration.webhook_url!); setCopied(true) }
                  catch { setMessage({ type: 'error', text: 'No se pudo copiar el enlace. Selecciónalo para copiarlo.' }) }
                }}>{copied ? <Check size={16} /> : <Copy size={16} />}</button>
              </div>}
              <div className="flex flex-wrap gap-x-4 gap-y-1">
                {['Cifrado', 'Firma del webhook', 'Verificación'].map((label, index) => {
                  const ready = [configuration.token_encryption_configured, configuration.webhook_signature_configured, configuration.webhook_verify_configured][index]
                  return <span key={label} className="inline-flex items-center gap-1">{ready ? <Check className="text-emerald-700" size={14} /> : <CircleDashed size={14} />} {label}</span>
                })}
              </div>
            </div>
          </details>}
        </section>
        {channels.map(channel => {
          const items = syncByDevice(channel)
          const waiting = items.some(waitForCompanion)
          const disconnected = items.some(item => item.lifecycle !== 'connected')
          return <article key={channel.id} className={panel}>
            <div className="flex flex-wrap items-center justify-between gap-3 p-4 sm:px-5">
              <div className="min-w-0">
                <h4 className="truncate font-semibold text-slate-900">{channel.name || 'WhatsApp'}</h4>
                <p className="mt-1 text-[13px] tabular-nums text-slate-500">{channelName(channel)}</p>
              </div>
              <span className={channel.api_sending_enabled && !disconnected ? 'text-xs font-medium text-emerald-700' : 'text-xs font-medium text-amber-800'}>
                {waiting ? 'Esperando a WhatsApp' : disconnected ? 'Desconectado' : channel.api_sending_enabled ? 'Envío activo' : 'Envío pendiente'}
              </span>
            </div>
            {waiting && <p className="mx-4 mb-3 rounded-xl bg-amber-50 px-3 py-2.5 text-[13px] leading-5 text-amber-950 sm:mx-5" role="status">
              Si cambiaste de teléfono, termina de configurar WhatsApp Business. El envío está en pausa hasta que WhatsApp confirme la reconexión.
            </p>}
            {!disconnected && <div className="mx-4 divide-y divide-slate-100 border-t border-slate-100 sm:mx-5">
              {items.map(item => <ImportStatus key={item.kind} item={item} disabled={!channel.api_sending_enabled || !!working}
                select={() => setModal({ type: 'import', item, channel })} />)}
            </div>}
            <div className="flex flex-wrap items-center gap-1 border-t border-slate-100 bg-slate-50/60 p-1.5 sm:px-3">
              {disconnected ? <button type="button" disabled={!configuration?.ready} className={smallAction} onClick={showSetup}><ExternalLink size={15} />Volver a conectar con Meta</button> : <>
                <button type="button" disabled={!!working} className={smallAction} onClick={() => void run(channel, 'refresh')}>
                  {working === channel.id ? <Loader2 className="animate-spin" size={14} /> : <RefreshCw size={14} />}Verificar conexión
                </button>
                <button type="button" disabled={!!working} className={smallAction} onClick={() => void run(channel, 'templates/sync')}>
                  <FileText size={14} />Sincronizar plantillas
                </button>
              </>}
              {(!disconnected || waiting) && <button type="button" disabled={!!working} className={smallAction + ' sm:ml-auto'} onClick={() => setModal({ type: 'pause', channel })}>
                <Unplug size={14} />Desconectar
              </button>}
            </div>
          </article>
        })}
      </>}
      {section === 'Plantillas' && <>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-[13px] text-slate-500">{overview?.approved_templates ?? 0} aprobadas · {templates.length} registradas</span>
          {active.length === 1 && <button type="button" className={studioPrimary} onClick={() => setModal({ type: 'template', channel: active[0] })}>
            <Plus size={16} />Nueva plantilla
          </button>}
        </div>
        {active.length === 0 && <p className="text-[13px] text-slate-600">Conecta un número para enviar plantillas a Meta.</p>}
        {channels.map(channel => <div key={channel.id} className="flex flex-wrap items-center gap-2">
          <span className="min-w-0 flex-1 truncate text-[13px] font-medium">{channelName(channel)}</span>
          {channel.api_sending_enabled && <>
            <button type="button" disabled={!!working} className={smallAction} onClick={() => void run(channel, 'templates/sync')}><RefreshCw size={14} />Sincronizar</button>
            {active.length > 1 && <button type="button" className={studioSecondary} onClick={() => setModal({ type: 'template', channel })}><Plus size={16} />Nueva plantilla</button>}
          </>}
        </div>)}
        <div className={panel + ' divide-y divide-slate-100'}>
          {!templates.length && <p className={empty}>Todavía no hay plantillas.</p>}
          {templates.map(t => <div key={t.id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
            <div className="min-w-0">
              <p className="break-all font-medium text-slate-900">{t.name}</p>
              <p className="mt-0.5 text-xs text-slate-500">{channels.find(line => line.id === t.device_id)?.name || 'Local'} · {t.language} · {t.category === 'UTILITY' ? 'Utilidad' : t.category} · {date(t.updated_at)}</p>
            </div>
            <span className={`rounded-full px-2 py-1 text-xs font-medium ${t.status === 'approved' ? 'bg-emerald-50 text-emerald-800' : t.status === 'rejected' ? 'bg-rose-50 text-rose-800' : 'bg-slate-100 text-slate-700'}`}>{status[t.status] || t.status}</span>
          </div>)}
        </div>
      </>}
      {section === 'Actividad' && <>
        {canChats && <section className={panel + ' divide-y divide-slate-100'}>
          <h4 className="px-4 py-3 font-semibold">Ventanas de atención · {overview?.open_window_count ?? 0} abiertas</h4>
          {!windows.length && <p className={empty}>Aún no hay conversaciones.</p>}
          {windows.map(item => <Link key={item.chat_id} href={'/dashboard/chat-api?open=' + item.chat_id} className="flex items-center justify-between gap-2 px-4 py-3 hover:bg-slate-50">
            <span className="min-w-0">
              <span className="block truncate font-medium">{item.name || (item.jid.endsWith('@bsuid') ? 'Usuario de WhatsApp' : item.jid.split('@')[0])}</span>
              <span className="text-xs text-slate-500">{item.can_reply ? 'Hasta ' + date(item.customer_service_window_expires_at) : 'Cerrada'}</span>
            </span><ArrowUpRight size={16} />
          </Link>)}
        </section>}
        <section className={panel + ' divide-y divide-slate-100'}>
          <h4 className="px-4 py-3 font-semibold">Webhooks recientes · {overview?.webhook_event_count ?? 0} en total</h4>
          {!events.length && <p className={empty}>Aún no se han recibido eventos.</p>}
          {events.map(event => <div key={event.id} className="flex items-center justify-between gap-3 px-4 py-3">
            <div className="min-w-0"><p className="truncate font-medium">{event.event_type}</p><p className="text-xs text-slate-500">{event.phone_number_id} · {date(event.received_at)}</p>
            {event.error_message && <p className="mt-1 break-words text-xs text-rose-700">{event.error_message}</p>}</div>
            {event.processed ? <CheckCircle2 className="size-4 text-emerald-700" aria-label="Procesado" /> : <XCircle className="size-4 text-amber-700" aria-label="Pendiente" />}
          </div>)}
        </section>
      </>}
      {modal?.type === 'signup' && <StudioDialog title="Conectar con Meta" caption="WhatsApp Business · Coexistencia" onClose={close} busy={signup.saving}
        footer={<>
          <button type="button" className={studioQuiet} disabled={signup.saving} onClick={close}>Cancelar</button>
          <button type="button" className={studioPrimary} disabled={signup.connecting || signup.library === 'loading'}
            onClick={() => signup.library === 'ready' ? signup.start(contacts, history) : signup.prepare()}>
            {signup.connecting || signup.library === 'loading' ? <Loader2 className="animate-spin" size={16} /> : <ExternalLink size={16} />}
            {signup.library === 'error' ? 'Reintentar' : signup.library === 'loading' ? 'Cargando Meta…' :
              signup.saving ? 'Conectando…' : signup.connecting ? 'Esperando a Meta…' : 'Continuar con Meta'}
          </button>
        </>}>
        <p className="leading-6 text-slate-700">Tu número seguirá activo en el teléfono. Meta desconectará los dispositivos vinculados y deberás volver a enlazar los compatibles.</p>
        {signup.library === 'error' && <p role="alert" className="mt-3 rounded-xl bg-amber-50 p-3 text-[13px] leading-5 text-amber-900">No se pudo cargar Meta. Revisa tu conexión y los permisos del navegador. Si persiste, recarga esta página e inténtalo de nuevo.</p>}
        <fieldset className="mt-4 grid gap-1" disabled={signup.connecting}>
          <legend className="mb-2 font-semibold">Importar al conectar</legend>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg bg-slate-50 px-3"><input type="checkbox" className="size-4 accent-emerald-700" checked={contacts} onChange={e => setContacts(e.target.checked)} />Contactos de WhatsApp</label>
          <label className="flex min-h-11 cursor-pointer items-center gap-3 rounded-lg bg-slate-50 px-3"><input type="checkbox" className="size-4 accent-emerald-700" checked={history} onChange={e => setHistory(e.target.checked)} />Historial de conversaciones</label>
          <p className="mt-2 text-xs leading-5 text-slate-500">Puedes solicitar cada importación una vez durante las primeras 24 horas. El historial requiere tu autorización en el teléfono.</p>
        </fieldset>
      </StudioDialog>}
      {(modal?.type === 'pause' || modal?.type === 'import') && <StudioDialog title={modal.type === 'pause' ? 'Desconectar de Clarín' : modal.item.kind === 'history' ? 'Importar historial' : 'Importar contactos'}
        onClose={close} busy={!!working} caption={channelName(modal.channel)} footer={<>
          <button type="button" className={studioQuiet} disabled={!!working} onClick={close}>Cancelar</button>
          <button type="button" className={modal.type === 'pause' ? studioPrimary + ' !bg-red-700' : studioPrimary} disabled={!!working}
            onClick={() => void run(modal.channel, modal.type, modal.type === 'import' ? modal.item : undefined)}>
            {working && <Loader2 className="animate-spin" size={16} />}{modal.type === 'pause' ? 'Desconectar' : 'Solicitar a Meta'}
          </button>
        </>}>
        {modal.type === 'pause'
          ? <p className="leading-6">Se detendrán los envíos y la sincronización en Clarín. Se conservarán los mensajes. Para quitar también el acceso en WhatsApp Business, abre Cuenta → Plataforma empresarial → Desconectar.</p>
          : <p className="leading-6">Meta permite una solicitud por tipo durante las primeras 24 horas. Las conversaciones importadas quedarán leídas y no activarán bots.</p>}
      </StudioDialog>}
      {modal?.type === 'template' && <CloudTemplateEditor id={modal.channel.id} name={channelName(modal.channel)} onClose={close}
        onSent={() => { setModal(undefined); setMessage({ type: 'success', text: 'Plantilla enviada a Meta. Sincroniza para consultar su aprobación.' }); void load() }} />}
    </div>
  )
}
