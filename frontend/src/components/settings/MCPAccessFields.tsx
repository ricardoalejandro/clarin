import { useId } from 'react'
import { ExternalLink } from 'lucide-react'
import {
  eventSettingsProblem, filePolicyPayload, profileLabels, validMCPRedirect,
  type Access, type AccessProfile, type EventSettingsDraft, type FilePolicyDraft, type Sender,
} from './accountMCP'
import { field } from './MCPSetup'

export function AccessFields({ access, senders, senderListAvailable, onChange, editing, dot }: {
  access: Access; senders: Sender[]; senderListAvailable: boolean; onChange: (value: Access) => void; editing?: boolean; dot?: boolean
}) {
  const current = senders.some(s => s.epoch_id === access.epoch)
  const send = access.profile !== 'read'
  const missingLine = access.epoch !== '' && !current
  return <>
    {editing && <label className="block text-sm">Permiso de la conexión
      <select className={field} value={access.profile} onChange={e => onChange({ ...access, profile: e.target.value as AccessProfile })}>
        {Object.entries(profileLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
    </label>}
    <div className="space-y-1">
      <label className="block text-sm">{dot ? 'WhatsApp del asistente' : send ? 'Enviar desde' : 'Línea para consultar por período'}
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
      {!dot && access.profile === 'send_only' && <p className="text-sm text-slate-600">ChatGPT puede consultar la línea y el estado de sus envíos, sin leer el historial.</p>}
      {access.profile === 'read_send' && <p className="text-sm text-slate-600">ChatGPT consultará el historial por período y enviará mensajes desde esta línea.</p>}
      {send && senders.length > 0 && <p className="text-xs text-slate-600">Los envíos son directos. La cuenta admite hasta 50 por minuto entre todas las conexiones.</p>}
    </div>
  </>
}

export function EventSettingsFields({ settings, access, senders, onChange, locked, required }: {
  settings: EventSettingsDraft; access: Access; senders: Sender[]; onChange: (value: EventSettingsDraft) => void; locked: boolean; required?: boolean
}) {
  const helpId = useId(), phoneHelpId = useId()
  const canEnable = access.profile !== 'read' && senders.some(s => s.epoch_id === access.epoch)
  const problem = eventSettingsProblem(settings, access, senders)
  return <fieldset className="min-w-0 space-y-2 border-t border-slate-200 pt-3" disabled={locked}>
    <legend className="pr-2 text-sm font-semibold text-slate-900">{required ? 'Tu WhatsApp personal' : 'Mensajes hacia Dot'}</legend>
    {!required && <label className="flex min-h-11 cursor-pointer items-center gap-3 text-sm font-medium text-slate-900">
      <input type="checkbox" className="h-4 w-4 shrink-0 accent-emerald-700" checked={settings.enabled}
        disabled={!canEnable && !settings.enabled} aria-describedby={helpId}
        onChange={e => onChange({ ...settings, enabled: e.target.checked })} />
      <span>Recibir mis mensajes en Dot</span>
    </label>}
    <p id={helpId} className="text-xs text-slate-600">{required ? 'Solo este número podrá escribirle a Dot. Los grupos y los demás contactos quedan fuera.' : 'Clarín verifica el número antes de crear o enviar eventos. Los mensajes de otros números no llegan a Dot.'}</p>
    {!canEnable && !required && <p className="text-xs text-amber-800">Selecciona un permiso de envío y una línea conectada para activar la recepción.</p>}
    {settings.enabled && <>
      <label className="block text-sm">{required ? 'Tu número con código de país' : 'Número autorizado'}
        <input className={field} type="tel" inputMode="tel" autoComplete="tel" placeholder="+51900000000" maxLength={64}
          value={settings.phone} required aria-invalid={!!problem && canEnable && !!settings.phone.trim()} aria-describedby={phoneHelpId}
          onChange={e => onChange({ ...settings, phone: e.target.value })} />
      </label>
      <p id={phoneHelpId} className={'text-xs ' + (problem && settings.phone.trim() ? 'text-amber-800' : 'text-slate-600')}>{settings.phone.trim() ? problem ?? 'Solo este número podrá enviar mensajes a Dot a través de esta conexión.' : 'Escribe tu número personal con + y código de país. Debe ser distinto del número del asistente.'}</p>
      {!required && <p className="text-xs text-slate-600">Después de guardar te mostraremos cómo autorizar esta conexión y qué escribirle a Dot.</p>}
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
