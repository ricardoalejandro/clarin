import { useId, useRef } from 'react'
import { ExternalLink, Plus, Search, Send, X } from 'lucide-react'
import {
  accessProfile, eventDraftMembers, eventDraftPhones, eventPhoneProblem, filePolicyPayload, MAX_DOT_PHONES, noticesEnabled, validMCPRedirect,
  type Access, type EventSettingsDraft, type FilePolicyDraft, type Sender,
} from './accountMCP'
import { field, secondary } from './MCPSetup'
import { MCPNoticeFields } from './MCPNoticeFields'

function Permissions({ access, onChange }: { access: Access; onChange: (value: Access) => void }) {
  const group = useId()
  const read = access.profile === 'read' || access.profile === 'read_send'
  const send = access.profile === 'send_only' || access.profile === 'read_send'
  const options = [
    { label: 'Consultar chats', icon: Search, checked: read, change: () => accessProfile(!read, send),
      example: '«Resume mis conversaciones de ayer». ChatGPT podrá leer los chats disponibles en tu cuenta.' },
    { label: 'Enviar mensajes', icon: Send, checked: send, change: () => accessProfile(read, !send),
      example: '«Envía el presupuesto a Ana». ChatGPT podrá iniciar un chat o enviar un archivo desde la línea elegida.' },
  ]
  return <fieldset className="min-w-0">
    <legend className="mb-1.5 font-semibold text-slate-900">Permisos de ChatGPT</legend>
    <div className="divide-y divide-slate-200 rounded-xl border border-slate-200 bg-white">
      {options.map(({ label, icon: Icon, checked, change, example }, i) => <label key={label}
        className="flex min-h-11 cursor-pointer items-start gap-2.5 px-3 py-2.5">
        <input type="checkbox" className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700" aria-label={label} aria-describedby={group + i}
          checked={checked} onChange={() => onChange({ ...access, profile: change() })}/>
        <span className="min-w-0">
          <span className="flex items-center gap-1.5 font-medium text-slate-900">{label}<Icon aria-hidden size={14} className="text-slate-500"/></span>
          <span id={group + i} className="mt-0.5 block text-[13px] text-slate-600">{example}</span>
        </span>
      </label>)}
    </div>
    {!send && !read && <p role="status" className="mt-2 text-[13px] text-amber-800">Selecciona al menos un permiso para continuar.</p>}
  </fieldset>
}

export function AccessFields({ access, senders, senderListAvailable, onChange, editing, dot, multi }: {
  access: Access; senders: Sender[]; senderListAvailable: boolean; onChange: (value: Access) => void; editing?: boolean; dot?: boolean; multi?: boolean
}) {
  const current = senders.some(s => s.epoch_id === access.epoch)
  const send = access.profile === 'send_only' || access.profile === 'read_send'
  const missingLine = access.epoch !== '' && !current
  return <>
    {!dot && !multi && <Permissions access={access} onChange={onChange}/>}
    {access.profile !== 'none' && <div className="space-y-1">
      <label className="block text-sm font-medium text-slate-900">{dot ? 'WhatsApp del asistente' : send ? 'Enviar desde' : 'Línea para consultar por período'}
        <select className={field} value={access.epoch} required={send} disabled={!senders.length && !missingLine} onChange={e => onChange({ ...access, epoch: e.target.value })}>
          <option value="">{send ? 'Selecciona una línea conectada' : 'Sin línea para consultas por período'}</option>
          {missingLine && <option value={access.epoch} disabled>Línea configurada fuera de la lista</option>}
          {senders.map(s => <option key={s.epoch_id} value={s.epoch_id}>{s.name} · {s.phone}</option>)}
        </select>
      </label>
      {!send && <p className="text-[13px] text-slate-600">Es opcional. Elige una línea si quieres consultar mensajes por fecha y hora.</p>}
      {send && senderListAvailable && !senders.length && <div className="mt-2 rounded-xl bg-amber-50 p-3 text-sm text-amber-950">
        <p>Conecta una línea de WhatsApp Web y pulsa Actualizar.</p>
        <a className="inline-flex min-h-11 items-center gap-1 font-semibold underline" href="/dashboard/settings?tab=devices" target="_blank" rel="noopener noreferrer">Abrir Dispositivos <ExternalLink size={14}/></a>
      </div>}
      {missingLine && senders.length > 0 && <p className="text-[13px] text-amber-800">La línea anterior ya no está disponible. Selecciona la línea que quieres utilizar.</p>}
      {!dot && !multi && access.profile === 'send_only' && <p className="text-[13px] text-slate-600">ChatGPT puede consultar la línea y el estado de sus envíos, sin leer el historial.</p>}
      {send && senders.length > 0 && !multi && <p className="text-[13px] text-slate-600">
        {dot ? 'Aquí llegarán los mensajes para Dot. ' : ''}Los envíos son directos. La cuenta admite hasta 50 por minuto entre todas las conexiones.
      </p>}
      {editing && multi && <p className="text-[13px] text-slate-600">Las respuestas de Dot se envían al chat de origen.</p>}
    </div>}
  </>
}

export function EventSettingsFields({ settings, access, senders, onChange, locked, required }: {
  settings: EventSettingsDraft; access: Access; senders: Sender[]; onChange: (value: EventSettingsDraft) => void; locked: boolean; required?: boolean
}) {
  const helpId = useId(), phoneHelpId = useId(), phoneId = useId(), groupHelpId = useId()
  const input = useRef<HTMLInputElement>(null)
  const canEnable = (access.profile === 'send_only' || access.profile === 'read_send') && senders.some(s => s.epoch_id === access.epoch)
  const problem = eventPhoneProblem(settings, access, senders)
  const notices = noticesEnabled(settings)
  const names = settings.phones.map((_, i) => settings.names?.[i] || '')
  const pending = settings.pending ?? ''
  const phones = eventDraftPhones(settings)
  const hasEntry = pending.trim().length > 0
  const canAdd = !locked && hasEntry && !problem && phones.length > settings.phones.length &&
    (!settings.pendingName?.trim() || phones.length === settings.phones.length + 1)
  const full = settings.phones.length >= MAX_DOT_PHONES
  function add() {
    if (!canAdd) return
    onChange({ ...settings, phones, names: eventDraftMembers(settings).map(m => m.name), pending: '', pendingName: '' })
    input.current?.focus()
  }
  function updateMember(index: number, phone: string, name: string) {
    const phones = [...settings.phones]
    phones[index] = phone
    names[index] = name
    onChange({ ...settings, names, phones, consent: false })
  }
  return <fieldset className="min-w-0 space-y-2 border-t border-slate-200 pt-3" disabled={locked}>
    <legend className="pr-2 text-sm font-semibold text-slate-900">{required ? '¿Quién puede escribirle a Dot?' : 'Dot en WhatsApp'}</legend>
    {!required && <label className="flex min-h-11 cursor-pointer items-center gap-2.5 text-sm font-medium text-slate-900">
      <input type="checkbox" className="h-4 w-4 shrink-0 accent-emerald-700" checked={settings.enabled}
        disabled={!canEnable && !settings.enabled} aria-describedby={helpId}
        onChange={e => onChange({ ...settings, enabled: e.target.checked })} />
      <span>Activar Dot en WhatsApp</span>
    </label>}
    <div id={helpId} className="space-y-1 text-[13px] text-slate-600">
      <p>{!settings.enabled && !canEnable
        ? 'Marca «Enviar mensajes» y elige una línea conectada para que Dot pueda responder.'
        : 'Solo los números de esta lista podrán hablar con Dot. La línea del asistente debe ser diferente.'}</p>
      {settings.enabled && <p>Con cada mensaje, Dot recibirá el número verificado y un identificador de quien lo envió. {notices
        ? 'Para los avisos, Dot podrá consultar los nombres del equipo sin ver el directorio de teléfonos.'
        : 'No se comparte la lista de números autorizados.'}</p>}
    </div>
    {settings.enabled && <>
      <div className="flex flex-wrap items-center justify-between gap-1">
        <p className="font-medium text-slate-900">Integrantes autorizados</p>
        <span aria-live="polite" aria-atomic="true" className="rounded-full bg-emerald-50 px-2 py-0.5 text-xs font-semibold tabular-nums text-emerald-800">
          {problem ? settings.phones.length : phones.length} de {MAX_DOT_PHONES}
        </span>
      </div>
      <div className="flex flex-wrap items-end gap-2">
        <div className="min-w-0 flex-[1_1_12rem] text-[13px]">
        <label htmlFor={phoneId}>Número con código de país</label>
        <input ref={input} id={phoneId} className={field + ' disabled:bg-slate-100'} type="tel" autoComplete="off"
          placeholder="+1 202 555 0101" value={pending} disabled={full} aria-invalid={!!problem && canEnable && (hasEntry || full)} aria-describedby={phoneHelpId}
          onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); add() } }}
          onPaste={e => {
            // A single-line input otherwise strips line breaks before React sees them.
            const text = e.clipboardData.getData('text/plain')
            if (!/[\r\n\t]/.test(text)) return
            e.preventDefault()
            const { selectionStart, selectionEnd } = e.currentTarget
            const inserted = text.trim().replace(/[\r\n\t]+/g, ', ')
            onChange({ ...settings, pending: pending.slice(0, selectionStart ?? pending.length) + inserted + pending.slice(selectionEnd ?? pending.length), consent: false })
          }}
          onChange={e => onChange({ ...settings, pending: e.target.value, consent: false })}/>
        </div>
        <label className="min-w-0 flex-[1_1_10rem] text-[13px]">Nombre
          <input className={field + ' disabled:bg-slate-100'} autoComplete="off" placeholder={notices ? 'Ej. Andrea' : 'Opcional sin avisos'}
            value={settings.pendingName ?? ''} disabled={full}
            onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); add() } }}
            onChange={e => onChange({ ...settings, pendingName: e.target.value, consent: false })} />
        </label>
        <button type="button" className={secondary} disabled={!canAdd} onClick={add}><Plus aria-hidden size={15}/> Añadir número</button>
      </div>
      <p id={phoneHelpId} aria-live="polite" className={'text-[13px] ' + (problem && (hasEntry || settings.phones.length) ? 'text-amber-900' : 'text-slate-600')}>
        {problem && (hasEntry || settings.phones.length || !canEnable) ? problem : full ? 'Lista completa. Quita un número para añadir otro.'
          : 'Usa + y el código de país. Puedes pegar varios números separados por comas o saltos de línea.'}
      </p>
      {!!settings.phones.length && <ul aria-label="Números autorizados" className="divide-y divide-slate-200 rounded-xl border border-slate-200 bg-white">
        {settings.phones.map((phone, index) => <li key={index} className="flex items-center gap-1 p-1.5">
          <div className="flex min-w-0 flex-1 flex-wrap gap-1.5">
            <input className={field + ' !mt-0 flex-[1_1_11rem] tabular-nums'} type="tel" autoComplete="off" aria-label={'WhatsApp del integrante ' + (index + 1)}
              value={phone} onChange={e => updateMember(index, e.target.value, names[index])}/>
            <input className={field + ' !mt-0 flex-[1_1_10rem]'} autoComplete="off" aria-label={'Nombre del integrante ' + (index + 1)}
              placeholder={notices ? 'Nombre' : 'Nombre opcional'} value={names[index]} onChange={e => updateMember(index, phone, e.target.value)}/>
          </div>
          <button className="grid h-11 w-11 shrink-0 place-items-center rounded-xl text-slate-500 hover:bg-rose-50 hover:text-rose-700" type="button"
            aria-label={'Quitar ' + phone} onClick={() => {
              onChange({ ...settings, phones: settings.phones.filter((_, i) => i !== index), names: names.filter((_, i) => i !== index) })
              requestAnimationFrame(() => input.current?.focus())
            }}><X size={16} aria-hidden/></button>
        </li>)}
      </ul>}
      <MCPNoticeFields settings={settings} onChange={onChange} canEnable={canEnable}/>
      <label className="flex min-h-11 cursor-pointer items-start gap-2.5 py-2">
        <input type="checkbox" aria-label="Responder a menciones en grupos" aria-describedby={groupHelpId} className="mt-0.5 h-4 w-4 shrink-0 accent-emerald-700"
          checked={!!settings.groupMentions} onChange={e => onChange({ ...settings, groupMentions: e.target.checked })}/>
        <span className="min-w-0">
          <span className="block font-medium text-slate-900">Responder a menciones en grupos</span>
          <span id={groupHelpId} className="mt-0.5 block text-[13px] text-slate-600">Requiere que tu cuenta tenga los grupos habilitados. Dot solo responderá si un número de la lista lo menciona con @ en el grupo. Todos los miembros verán la respuesta.</span>
        </span>
      </label>
      {!required && <p className="text-[13px] text-slate-600">Si cambias los números o las menciones, vuelve a autorizar la conexión en ChatGPT y pide a Dot una nueva suscripción. Si habilitas o cambias avisos, actualiza también el permiso de envío de avisos.</p>}
    </>}
  </fieldset>
}

export function FilePolicyFields({ policy, onChange, defaultOrigins, redirect }: {
  policy: FilePolicyDraft; onChange: (value: FilePolicyDraft) => void; defaultOrigins?: string[]; redirect: string
}) {
  const invalidList = policy.source === 'custom' && !filePolicyPayload(policy)
  return <details className="min-w-0 space-y-2 border-t border-slate-200" open={policy.mode === 'trusted' || invalidList || undefined}>
    <summary className="cursor-pointer py-3 text-[13px] font-medium text-slate-700">Opciones avanzadas de adjuntos{policy.mode === 'trusted' ? ' · Descarga de confianza' : ''}</summary>
    {validMCPRedirect(redirect) && <p className="text-xs text-slate-600">El retorno OAuth usa <code>{new URL(redirect.trim()).hostname}</code>. Los archivos pueden alojarse en otro dominio.</p>}
    <label className="block text-sm">Modo de descarga
      <select className={field} value={policy.mode} onChange={e => {
        const mode = e.target.value as FilePolicyDraft['mode']
        onChange({ ...policy, mode, source: mode === 'trusted' && invalidList ? 'blocked' : policy.source })
      }}>
        <option value="restricted">Restringido a dominios autorizados</option>
        <option value="trusted">De confianza</option>
      </select>
    </label>
    {policy.mode === 'trusted'
      ? <p role="note" className="rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-sm text-amber-950"><strong>Esta conexión podrá descargar archivos de cualquier dominio HTTPS público.</strong> Un enlace equivocado podría traer un archivo de terceros. Se mantienen los límites de tamaño y formato y el bloqueo de redes privadas.</p>
      : <>
        <label className="block text-sm">Dominios autorizados para adjuntos
          <select className={field} value={policy.source} onChange={e => onChange({ ...policy, source: e.target.value as FilePolicyDraft['source'] })}>
            <option value="inherit">Usar los dominios configurados en Clarín</option>
            <option value="custom">Elegir dominios para esta conexión</option>
            <option value="blocked">Bloquear todas las descargas</option>
          </select>
        </label>
        {policy.source === 'inherit' && defaultOrigins && <p className="break-all text-xs text-slate-600">{defaultOrigins.length ? defaultOrigins.join(' · ') : 'Clarín no tiene dominios de archivos autorizados.'}</p>}
        {policy.source === 'custom' && <label className="block text-sm">Un dominio HTTPS por línea
          <textarea rows={3} className={field + ' resize-y py-2 font-mono'} value={policy.domains} placeholder="https://files.oaiusercontent.com" aria-invalid={invalidList}
            onChange={e => onChange({ ...policy, domains: e.target.value })} />
          {invalidList && <span className="block text-xs text-amber-800">Introduce de 1 a 32 nombres de dominio exactos. Omite rutas, comodines, puertos y parámetros.</span>}
        </label>}
      </>}
  </details>
}
