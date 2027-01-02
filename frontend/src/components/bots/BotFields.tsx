'use client'

import { Portrait, characters, CharacterPicker } from './AgentIdentity'
import { channelLimitError, dailyMax, legacyAgentMax } from './agentLimits'
import type { ReactNode } from 'react'
import { Bot, BriefcaseBusiness, Check, ChevronRight, ExternalLink, MessageCircleHeart, MessageSquareText, QrCode, RefreshCw, ShieldCheck, Smile, Sparkles, UserRoundCheck, Zap, type LucideIcon } from 'lucide-react'
import { botStatus, lineReason, modelChoices, parsePilot, providerName, starterProfiles, type Assistant, type ChannelDraft, type Profile, type Snapshot } from './botStudio'

export const button = 'inline-flex min-h-11 min-w-11 shrink-0 items-center justify-center gap-2 rounded-xl px-3 text-[13px] font-semibold transition-colors motion-reduce:transition-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-emerald-600 focus-visible:ring-offset-2 disabled:cursor-not-allowed disabled:opacity-50'
export const primary = button + ' bg-emerald-700 text-white shadow-sm hover:bg-emerald-800 disabled:hover:bg-emerald-700'
export const quiet = button + ' text-slate-600 hover:bg-slate-100 hover:text-slate-900'
export const secondary = button + ' border border-slate-200 bg-white text-slate-700 shadow-sm hover:border-slate-300 hover:bg-slate-50'
export const input = 'block w-full min-w-0 rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-sm leading-[1.45] text-slate-900 shadow-sm transition-colors placeholder:text-slate-400 focus:border-emerald-600 focus:outline-none focus:ring-[3px] focus:ring-emerald-600/10 disabled:bg-slate-50 disabled:text-slate-500'
export const card = 'flex min-h-0 min-w-0 flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-sm'

export function Badge({ bot }: { bot?: Assistant }) {
  const status = botStatus(bot)
  return <span className={'inline-flex shrink-0 items-center gap-1.5 rounded-full px-2 py-1 text-[11px] font-semibold leading-none ' + status.style}>
    <span className="h-1.5 w-1.5 rounded-full bg-current" />{status.label}
  </span>
}

export function Avatar({ name, avatar, small = false }: { name: string; avatar?: Profile['avatar']; small?: boolean }) {
  if (avatar && avatar !== 'initials' && Object.hasOwn(characters, avatar)) return <Portrait id={avatar} small={small} />
  const initials = name.match(/[\p{L}\p{N}]+/gu)?.slice(0, 2).map(item => Array.from(item)[0]).join('') || ''
  const palette = [
    'bg-emerald-50 text-emerald-800 ring-emerald-100', 'bg-indigo-50 text-indigo-700 ring-indigo-100',
    'bg-sky-50 text-sky-800 ring-sky-100', 'bg-orange-50 text-orange-800 ring-orange-100',
  ]
  const color = palette[(initials.toUpperCase().codePointAt(0) || 0) % palette.length]
  return <span aria-hidden className={'inline-flex shrink-0 items-center justify-center rounded-xl font-semibold uppercase tracking-wide ring-1 ring-inset ' + color + (small ? ' h-9 w-9 text-xs' : ' h-11 w-11 text-sm')}>
    {initials || <Bot size={20} />}
  </span>
}

export function Note({ icon: Icon, children, warn = false }: { icon: LucideIcon; children: ReactNode; warn?: boolean }) {
  return <div className={'flex items-start gap-2.5 rounded-xl px-3 py-3 text-xs leading-[1.55] ' + (warn ? 'bg-amber-50 text-amber-900' : 'bg-slate-50 text-slate-600')}>
    <Icon size={16} className="mt-0.5 shrink-0" aria-hidden /> <div className="min-w-0 [overflow-wrap:anywhere]">{children}</div>
  </div>
}

function Choice({ active, onSelect, icon: Icon, label, hint }: { active: boolean; onSelect: () => void; icon: LucideIcon; label: string; hint?: string }) {
  return <button type="button" aria-pressed={active} onClick={onSelect}
    className={'flex min-h-11 min-w-0 flex-wrap items-center justify-center gap-x-1.5 gap-y-1 rounded-xl border p-2 text-xs font-semibold transition-colors focus-visible:outline-emerald-700 motion-reduce:transition-none ' +
      (active ? 'border-emerald-600 bg-emerald-50 text-emerald-800 ring-1 ring-inset ring-emerald-600/15' : 'border-slate-200 text-slate-600 hover:bg-slate-50')}>
    <Icon aria-hidden size={15} />{label}
    {hint && <span className="w-full text-[11px] font-normal">{hint}</span>}
  </button>
}

export function TextField({ field, label, hint, value, max, rows, onChange, optional = false }: {
  field?: keyof Profile; label: string; hint: string; value: string; max: number; rows: number; onChange: (value: string) => void; optional?: boolean
}) {
  const count = Array.from(value.trim()).length
  return <label className="block space-y-1.5">
    <span className="flex items-center justify-between gap-2">
      <span className="font-semibold text-slate-800">{label}{optional && <span className="ml-1.5 text-xs font-normal text-slate-500">Opcional</span>}</span>
      <span className="text-[11px] font-normal tabular-nums text-slate-500" aria-hidden>{count}/{max}</span>
    </span>
    <textarea data-design-field={field} className={input + ' min-h-20 resize-y'} rows={rows} aria-invalid={count > max} value={value} onChange={e => onChange(e.target.value)} placeholder={hint} />
  </label>
}

const tones = [
  { value: 'friendly', icon: Smile, label: 'Cercano' },
  { value: 'professional', icon: BriefcaseBusiness, label: 'Profesional' },
  { value: 'concise', icon: Zap, label: 'Directo' },
] as const

export function ProfileFields({ profile, snapshot, onChange, onDesign, wide }: {
  profile: Profile; snapshot: Snapshot; onChange: (fields: Partial<Profile>) => void; onDesign?: () => void; wide: boolean
}) {
  return <>
    {onDesign && <button type="button" className="flex min-h-11 w-full items-center gap-2.5 rounded-xl border border-emerald-200 bg-emerald-50 px-3 py-2.5 text-left text-emerald-900 hover:bg-emerald-100" onClick={onDesign}>
      <Sparkles size={17} className="shrink-0" /><span className="flex-1 font-semibold">Configurar por chat</span><ChevronRight size={15} />
    </button>}
    {profile.voice && <details className="group rounded-xl border border-emerald-100 bg-emerald-50/60 px-3 text-emerald-950">
      <summary className="flex min-h-11 cursor-pointer list-none items-center gap-2 text-xs font-semibold">
        <MessageCircleHeart size={16} className="shrink-0 text-emerald-700" aria-hidden />
        <span className="flex-1">Personalidad interna · Nueva Acrópolis</span>
        <span className="group-open:hidden">Ver estilo</span>
        <ChevronRight size={14} aria-hidden className="group-open:rotate-90" />
      </summary>
      <p className="pb-3 text-xs leading-5">Versión {profile.voice.split('@')[1]}. Se presenta al saludar, atiende la consulta desde el primer mensaje y usa un tono cálido con emojis discretos. Puedes complementar el estilo aquí. Las reglas de atención y los datos de la filial se editan por separado.</p>
    </details>}
    {!profile.voice && !profile.personality && !profile.topics && !profile.boundaries && <div className="grid grid-cols-3 items-center gap-1.5 rounded-xl bg-slate-50 p-2.5">
      <span className="col-span-3 mb-0.5 text-xs font-medium text-slate-600">Empezar con un ejemplo</span>
      {starterProfiles.map(item => <button key={item.title} type="button" className={button + ' border border-slate-200 bg-white !px-1 text-xs text-slate-700 hover:border-emerald-500 hover:text-emerald-800'} onClick={() => onChange(item.profile)}>{item.title}</button>)}
    </div>}
    <label className="block space-y-1.5 font-semibold text-slate-800">Nombre del agente
      <input data-design-field="name" autoComplete="off" className={input + ' min-h-11 font-normal'} aria-invalid={Array.from(profile.name.trim()).length > 64} placeholder="Ej. Luna · Atención al cliente" value={profile.name} onChange={e => onChange({ name: e.target.value })} />
    </label>
    <CharacterPicker profile={profile} change={onChange} />
    <fieldset className="min-w-0">
      <legend className="mb-1.5 font-semibold text-slate-800">Modelo del agente</legend>
      <div className={'grid gap-2 ' + (wide ? 'grid-cols-4' : 'grid-cols-2')}>
        {modelChoices(snapshot).map(({ id, name, detail }) => {
          const selected = (profile.model || snapshot.model) === id
          return <label key={id} className={'relative flex min-h-14 cursor-pointer flex-col justify-center rounded-xl border px-2.5 py-2 text-xs focus-within:ring-2 focus-within:ring-emerald-600 focus-within:ring-offset-1 ' +
            (selected ? 'border-emerald-600 bg-emerald-50 text-emerald-900' : 'border-slate-200 text-slate-800 hover:bg-slate-50')}>
            <input className="sr-only" type="radio" name="bot-model" value={id} checked={selected} onChange={() => onChange({ model: id })} />
            <span className="flex items-center justify-between gap-1 font-semibold">{name}{selected && <Check size={13} className="shrink-0" aria-hidden />}</span>
            <span className={'mt-1 text-[11px] ' + (selected ? 'text-emerald-800' : 'text-slate-500')}>{detail}</span>
          </label>
        })}
      </div>
      <p className="mt-1.5 text-xs leading-5 text-slate-500">Una clave para todos los agentes de esta cuenta. El <a className="font-medium text-emerald-700 underline underline-offset-2" target="_blank" rel="noopener noreferrer" href="https://openai.com/api/pricing/">coste de OpenAI</a> varía según el modelo.</p>
    </fieldset>
    <fieldset>
      <legend className="mb-1.5 font-semibold text-slate-800">Tono de voz</legend>
      <div className={'grid gap-2 max-[460px]:[&>button]:flex-col max-[460px]:[&>button]:px-0.5 ' +
        (profile.voice ? (wide ? 'grid-cols-4' : 'grid-cols-2') : 'grid-cols-3')}>
        {profile.voice && <Choice active={profile.tone === 'inherit'} onSelect={() => onChange({ tone: 'inherit' })} icon={MessageCircleHeart} label="Heredado" />}
        {tones.map(tone => <Choice key={tone.value} active={profile.tone === tone.value} onSelect={() => onChange({ tone: tone.value })} icon={tone.icon} label={tone.label} />)}
      </div>
      {profile.voice && <p className="mt-1.5 text-xs leading-5 text-slate-500">
        {profile.tone === 'inherit' ? 'Se usa el tono de Nueva Acrópolis.' : 'Tu elección de tono tiene prioridad sobre el estilo de la base.'}
      </p>}
    </fieldset>
    <TextField field="personality" label={profile.voice ? 'Matices de tu filial' : 'Personalidad'} optional={!!profile.voice} hint={profile.voice ? 'Añade preferencias de trato para esta filial.' : 'Cómo se presenta, qué lenguaje usa y cómo guía cada conversación.'} value={profile.personality} onChange={personality => onChange({ personality })} max={1000} rows={3} />
    <TextField field="topics" label="Qué puede responder" hint="Ej. Horarios de atención, sedes y requisitos de inscripción." value={profile.topics} onChange={topics => onChange({ topics })} max={1500} rows={3} />
    <TextField field="boundaries" label="Cuándo derivar al equipo" hint="Ej. Si piden un descuento, un reembolso o confirmar una reserva." value={profile.boundaries} onChange={boundaries => onChange({ boundaries })} max={1500} rows={3} />
    <Note icon={UserRoundCheck}>El agente siempre pide confirmación antes de pasar la consulta al equipo. Personaliza la pregunta y el aviso en Atención humana.</Note>
  </>
}

const states: Record<string, string> = {
  queued: 'En espera', processing: 'Revisando', generating: 'Generando respuesta', sending: 'Enviando', sent: 'Enviado',
  handoff: 'Derivado al equipo', skipped: 'Sin envío', limit: 'Límite alcanzado', provider_error: 'Error del proveedor', uncertain: 'Envío sin confirmar',
}

export function Activity({ bot }: { bot: Assistant }) {
  const u = bot.usage
  return <section className="rounded-xl border border-slate-200 px-3 py-3 text-xs">
    <div className="flex flex-wrap items-center justify-between gap-1">
      <h3 className="font-semibold text-slate-800">Actividad de hoy · UTC</h3>
      <span className="text-slate-500">{u.requests} consultas</span>
    </div>
    <div className="mt-3 grid grid-cols-3 gap-2">
      {[[u.sent, 'Respuestas'], [u.handoffs, 'Derivaciones'], [u.incidents, 'Incidencias']].map(([n, label]) =>
        <div key={label} className="min-w-0"><p className="text-lg font-semibold tabular-nums text-slate-900">{n}</p><p className="break-words text-[11px] text-slate-500">{label}</p></div>)}
    </div>
    {u.last_at && <p className="mt-3 flex flex-wrap items-center gap-x-1 border-t border-slate-100 pt-2 text-slate-600">
      {states[u.last_state] || 'Última actividad'} · {new Date(u.last_at).toLocaleString('es-PE', { dateStyle: 'short', timeStyle: 'short' })}
    </p>}
    {u.incidents > 0 && <p className="mt-2 text-amber-800">Revisa los chats y el límite de solicitudes. Los envíos sin confirmar no se repiten.</p>}
  </section>
}

export function ChannelFields({ bot, snapshot, draft, onChange, onDevices, onRefresh, exclusions, onLimits }: {
  exclusions: ReactNode
  onLimits?: () => void
  bot?: Assistant; snapshot: Snapshot; draft: ChannelDraft; onChange: (draft: Partial<ChannelDraft>) => void
  onDevices: () => void; onRefresh: () => void
}) {
  const { lines } = snapshot.state
  const line = lines.find(item => item.device_id === draft.device)
  const pilot = parsePilot(draft.recipients, line?.phone || '')
  const limitError = channelLimitError(draft.limit, snapshot)
  const max = snapshot.limits ? dailyMax : legacyAgentMax
  return <>
    <fieldset className="min-w-0">
      <legend className="mb-2 font-semibold text-slate-800">1. Número desde el que responde</legend>
      {!lines.some(item => item.provider === 'whatsapp_web' && item.ready) && <div className="mb-2 rounded-xl bg-slate-50 p-3 text-xs leading-5 text-slate-600">
        <h3 className="flex items-center gap-2 font-semibold text-slate-800"><QrCode size={16} aria-hidden />Vincula tu WhatsApp por QR</h3>
        <p className="mt-1.5">En una computadora, pulsa <strong>Agregar</strong> en Dispositivos. <strong>QR WhatsApp Web</strong> ya está seleccionado. Escribe un nombre y pulsa <strong>Crear y Conectar</strong>. Si la línea ya existe, abre su QR.</p>
        <p className="mt-1.5">En tu teléfono abre WhatsApp → Dispositivos vinculados → Vincular un dispositivo. Escanea el código y vuelve aquí. Puedes usar QR sin WABA.</p>
      </div>}
      {!!lines.length && <div className="max-h-56 space-y-1.5 overflow-y-auto overscroll-contain py-0.5">
        {lines.map(item => {
          const selected = draft.device === item.device_id
          const reason = lineReason(item, bot?.id || '')
          const Icon = item.provider === 'whatsapp_web' ? QrCode : MessageSquareText
          return <label key={item.device_id} className={'flex min-w-0 items-center gap-2 rounded-xl border p-3 focus-within:ring-2 focus-within:ring-inset focus-within:ring-emerald-600 ' +
            (reason ? 'border-slate-200 bg-slate-50 text-slate-500' : selected ? 'cursor-pointer border-emerald-600 bg-emerald-50/70 text-emerald-900' : 'cursor-pointer border-slate-200 text-slate-800 hover:bg-slate-50')}>
            <input className="sr-only" type="radio" name="bot-device" checked={selected} disabled={!!reason} onChange={() => onChange({ device: item.device_id, privateIDs: false })} />
            <Icon aria-hidden size={18} className="shrink-0" />
            <span className="min-w-0 flex-1">
              <span className="block truncate font-semibold">{item.name || providerName(item.provider)}</span>
              <span className="mt-0.5 block text-xs">{providerName(item.provider)} {item.phone && '· +' + item.phone}</span>
              {reason && <span className="mt-1 block text-xs text-amber-800">{reason}</span>}
            </span>
            <span className={'flex h-5 w-5 shrink-0 items-center justify-center rounded-full border ' + (selected && !reason ? 'border-emerald-700 bg-emerald-700 text-white' : 'border-slate-300')}>
              {selected && !reason && <Check size={13} aria-hidden />}
            </span>
          </label>
        })}
      </div>}
      <div className="mt-1 flex flex-wrap items-center justify-between gap-1">
        <a className={(lines.length ? quiet : secondary) + ' !px-2 !text-xs !text-emerald-800'} href="/dashboard/settings?tab=devices" target="_blank" rel="noopener noreferrer" onClick={onDevices}>
          Abrir Dispositivos<ExternalLink size={14} aria-hidden />
        </a>
        <button className={quiet + ' !px-2 !text-xs'} type="button" onClick={onRefresh}><RefreshCw size={14} aria-hidden />Actualizar líneas</button>
      </div>
    </fieldset>
    <fieldset>
      <legend className="mb-1.5 font-semibold text-slate-800">2. A quién responde</legend>
      <div className="grid grid-cols-2 gap-2">
        <Choice label="Solo pruebas" hint="De 1 a 10 números" icon={ShieldCheck} active={draft.audience === 'pilot'} onSelect={() => onChange({ audience: 'pilot', privateIDs: false })} />
        <Choice label="Todos" hint="Chats privados" icon={MessageCircleHeart} active={draft.audience === 'all'} onSelect={() => onChange({ audience: 'all' })} />
      </div>
    </fieldset>
    {draft.audience === 'pilot' ? <label className="block space-y-1.5 font-semibold text-slate-800">Números de prueba
      <span className="block text-xs font-normal leading-5 text-slate-600">Indica el número de <strong>otro teléfono</strong>. Una vez activado, escribe desde ese teléfono a {line?.phone ? <strong>+{line.phone}</strong> : 'la línea elegida'} para probarlo. Las excepciones tienen prioridad.</span>
      <textarea value={draft.recipients} rows={2} maxLength={250} onChange={e => onChange({ recipients: e.target.value })} className={input + ' resize-y font-normal'} placeholder="+51 900 000 001, +51 900 000 002" />
      <span className={'block text-xs font-normal leading-5 ' + (draft.recipients && pilot.error ? 'text-rose-700' : 'text-slate-500')}>{draft.recipients && pilot.error || 'Hasta 10 números con código de país, separados por comas.'}</span>
    </label> : <Note icon={ShieldCheck} warn>Atenderá los mensajes privados de texto, salvo las excepciones, en {line?.phone ? <strong>+{line.phone}</strong> : 'esta línea'}. No inicia conversaciones ni envía mensajes masivos.</Note>}
    {draft.audience === 'all' && line?.provider === 'whatsapp_web' && (
      <label className="flex cursor-pointer items-start gap-3 rounded-xl border border-slate-200 bg-white p-3 hover:border-emerald-300 focus-within:ring-2 focus-within:ring-emerald-100">
        <input type="checkbox" checked={!!draft.privateIDs} onChange={e => onChange({ privateIDs: e.target.checked })} className="mt-0.5 size-4 shrink-0 accent-emerald-700" />
        <span className="text-sm font-semibold text-slate-800">Incluir chats sin número visible
          <span className="mt-1 block text-xs font-normal leading-5 text-slate-600">Solo si WhatsApp verifica la identidad del chat. Cuando hay números excluidos, estos chats quedan en manos del equipo.</span>
        </span>
      </label>
    )}
    {exclusions}
    <div>
      <label className="flex flex-wrap items-center justify-between gap-2 text-slate-800">
        <span className="min-w-32 flex-1 font-semibold">Consultas diarias a OpenAI
          <span className="mt-1 block text-xs font-normal text-slate-600">{snapshot.limits ? 'Cuenta compartida · ' + snapshot.account_limit + ' al día' : 'Entre 1 y ' + max} · Reinicio a las 00:00 UTC</span>
        </span>
        <input type="number" min={1} max={max} step={1} inputMode="numeric" aria-label="Consultas diarias a OpenAI" aria-invalid={!!limitError}
          className={input + ' max-w-28 tabular-nums'} value={draft.limit} onChange={e => onChange({ limit: e.target.value })} />
      </label>
      {limitError && <p role="alert" className="mt-1 text-xs text-rose-700">{limitError}</p>}
      {onLimits && <button type="button" className={quiet + ' -mb-2 -ml-2 !px-2 !text-emerald-700'} onClick={onLimits}>Configurar límites<ChevronRight size={14} aria-hidden /></button>}
    </div>
    <Note icon={UserRoundCheck}>Solo mensajes nuevos de texto en chats privados. Si responde una persona o hay una derivación, el agente dejará ese chat en manos del equipo. Puedes reanudarlo desde Chats.{line?.provider === 'whatsapp_cloud_api' && ' En Chat API se respeta la ventana de atención de Meta.'}</Note>
    {bot && <Activity bot={bot} />}
  </>
}

export function BotList({ bots, selected, onSelect }: { bots: Assistant[]; selected?: Assistant; onSelect: (bot: Assistant) => void }) {
  return <div className="space-y-1 p-2">
    {bots.map(bot => {
      const active = selected?.id === bot.id
      const live = bot.publication
      return <button key={bot.id} type="button" onClick={() => onSelect(bot)} aria-current={active ? 'true' : undefined}
        className={'flex w-full min-w-0 items-center gap-2.5 rounded-xl border p-2.5 text-left transition-colors focus-visible:outline-emerald-700 motion-reduce:transition-none ' +
          (active ? 'border-emerald-200 bg-emerald-50/70' : 'border-transparent hover:bg-slate-50')}>
        <Avatar name={bot.profile.name} avatar={bot.profile.avatar} small />
        <span className="min-w-0 flex-1">
          <span className="block truncate text-[13px] font-semibold text-slate-900" title={bot.profile.name}>{bot.profile.name}</span>
          <span className="mt-1 flex flex-wrap items-center gap-1.5">
            <Badge bot={bot} />
            <span title={live ? providerName(live.provider) : undefined} className="text-[11px] text-slate-500">{live ? live.provider === 'whatsapp_web' ? 'QR' : 'Chat API' : 'v' + bot.revision}</span>
          </span>
        </span>
        {active && <ChevronRight size={14} className="shrink-0 text-emerald-700" aria-hidden />}
      </button>
    })}
  </div>
}
