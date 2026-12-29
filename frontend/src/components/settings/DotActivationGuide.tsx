import { useEffect, useId, useState } from 'react'
import { Check, CircleCheck, Copy, MessageCircle, RefreshCw, TriangleAlert } from 'lucide-react'
import { connectionEventSettings, connectionEventStatus, dotLabel, dotLineIssue, eventDeliveryErrorLabel, normalizedEventPhone, noticesEnabled, type Connection } from './accountMCP'
import { dotInstructions } from './dotInstructions'
import { PluginsLink, primary, secondary } from './MCPSetup'

type Props = {
  connection: Connection
  lineConnected?: boolean
  session?: boolean
  onRefresh?: () => void
  refreshing?: boolean
  checkResult?: string
}

const action = ' max-w-full py-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700'

function ending(phone?: string) {
  if (!phone) return ''
  const number = normalizedEventPhone(phone.startsWith('+') ? phone : '+' + phone)
  return number ? ' (··· ' + number.slice(-3) + ')' : ''
}

function CopyPrompt({ prompt, recovery = false }: { prompt: string; recovery?: boolean }) {
  const [expanded, setExpanded] = useState(false)
  const preview = useId()
  const [copy, setCopy] = useState<'idle' | 'busy' | 'done' | 'failed'>('idle')
  useEffect(() => {
    if (copy !== 'done') return
    const timer = window.setTimeout(() => setCopy('idle'), 3000)
    return () => window.clearTimeout(timer)
  }, [copy])

  async function copyPrompt() {
    setCopy('busy')
    try {
      await navigator.clipboard.writeText(prompt)
      setCopy('done')
    } catch {
      setExpanded(true)
      setCopy('failed')
    }
  }

  return <div className="mt-2 flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white p-3">
    <div className="min-w-0 flex-[1_1_16rem]">
      <p className="font-semibold text-slate-900">{recovery ? 'Mensaje para renovar la suscripción' : 'Instrucciones para Dot'}</p>
      <p className="text-[13px] text-slate-600">{recovery
        ? 'Pégalo en el mismo Dot con la conexión actual. El mensaje omite los datos del equipo.'
        : 'Incluyen permisos, nombres, números y correos guardados. Pégalas en tu conversación con Dot.'}</p>
    </div>
    <button type="button" disabled={copy === 'busy'} onClick={copyPrompt}
      className={primary + action}>
      {copy === 'done' ? <Check className="h-4 w-4 shrink-0" aria-hidden="true" /> : <Copy className="h-4 w-4 shrink-0" aria-hidden="true" />}
      <span aria-live="polite">{copy === 'busy' ? 'Copiando…' : copy === 'done' ? 'Mensaje copiado' : 'Copiar mensaje'}</span>
    </button>
    <button type="button" className={secondary + action} aria-expanded={expanded} aria-controls={preview}
      onClick={() => setExpanded(value => !value)}>{expanded ? 'Ocultar mensaje' : 'Ver mensaje'}</button>
    <p id={preview} hidden={!expanded} className="min-w-0 basis-full select-all whitespace-pre-wrap border-t border-slate-200 pt-3 text-[13px] text-slate-800">{expanded ? prompt : null}</p>
    {copy === 'failed' && <p role="alert" className="basis-full text-sm text-amber-900">No se pudo copiar. Selecciona el mensaje de arriba y cópialo manualmente.</p>}
  </div>
}

function localTime(at?: string) {
  if (!at || !Number.isFinite(Date.parse(at))) return ''
  return new Date(at).toLocaleString('es-PE', {dateStyle: 'short', timeStyle: 'medium'})
}

export function DotActivationGuide({ connection, lineConnected, session, onRefresh, refreshing, checkResult }: Props) {
  const status = connectionEventStatus(connection)
  if (status === 'disabled') return null
  if (connection.status !== 'active' || !connection.allow_send) {
    return <p className="text-sm text-slate-600">{connection.status === 'blocked'
      ? 'Reactiva esta conexión para volver a vincular tu Dot.'
      : 'Para vincular tu Dot necesitas una conexión activa con permiso de envío.'}</p>
  }

  const settings = connectionEventSettings(connection)
  const { phones, groupMentions } = settings
  const notices = noticesEnabled(settings)
  const multi = phones.length > 1
  const subscribed = status === 'active'
  const evidence = connection.events_check
  const reason = evidence?.state
  const lineIssue = dotLineIssue(reason)
  const mismatch = reason === 'session_mismatch'
  const offline = reason === 'offline' || lineConnected === false
  const failed = checkResult === 'failed'
  const ready = !failed && subscribed && !offline
  const warning = failed || offline || mismatch || status === 'error' || !!lineIssue
  const Icon = ready ? CircleCheck : warning ? TriangleAlert : MessageCircle
  const needsSetup = !failed && !subscribed && !offline && !lineIssue &&
    ((!evidence && status === 'pending') || ['missing', 'permission', 'expired', 'changed', 'error'].includes(reason ?? ''))
  const prompt = !refreshing && !failed && !offline && (mismatch || ((ready || needsSetup) && phones.length > 0))
    ? <CopyPrompt key={[connection.id, connection.events_revision, connection.notice_revision, connection.notice_members_revision, connection.contact_revision, mismatch].join('-')}
        prompt={dotInstructions(connection)} recovery={mismatch} />
    : null
  const headline = failed ? 'No se pudo comprobar la suscripción'
    : ready ? 'Suscripción activa · Prueba tu WhatsApp'
    : subscribed ? 'Dot sigue vinculado'
    : mismatch ? 'Dot sigue suscrito con una sesión anterior'
    : reason === 'expired' ? 'Renueva la suscripción de Dot'
    : warning ? 'Revisa la conexión de Dot' : 'Recepción de mensajes en Dot'
  const checked = checkResult && !failed && !refreshing && checkResult !== 'checking'
  const delivered = localTime(evidence?.last_delivered_at)
  const expires = localTime(evidence?.expires_at)
  return <section aria-label="Guía de Dot" className="min-w-0 space-y-3 text-sm leading-5 text-slate-700 [overflow-wrap:anywhere]">
    <h4 aria-live="polite" className="flex items-start gap-2 text-base font-semibold text-slate-900">
      <Icon aria-hidden className={'mt-0.5 h-5 w-5 shrink-0 ' + (warning ? 'text-amber-700' : 'text-emerald-700')} />
      {headline}
    </h4>
    {failed ? <p role="alert">No pudimos actualizar los datos. Vuelve a intentarlo antes de cambiar tu conexión.</p> : <>
      {session === false && !subscribed && !mismatch && !lineIssue && <p className="text-amber-900">No hay una sesión activa de ChatGPT. Vincula esta conexión y autoriza el acceso para que Dot pueda responder.</p>}
      {lineIssue ? <>
        <p>{lineIssue}</p>
        <p>Después de guardar, vuelve a autorizar esta conexión en ChatGPT y solicita la suscripción de Dot. Comprueba aquí que esté activa antes de probar con un mensaje nuevo.</p>
      </>
        : offline && <p className="text-amber-900">La línea del asistente está desconectada. Vuelve a conectarla en Dispositivos y comprueba el estado aquí.</p>}
      {status === 'error' && <p className="text-amber-900">{eventDeliveryErrorLabel(connection.events_last_error)}</p>}
      {mismatch && !offline && <>
        <p className="rounded-xl bg-amber-50 p-3 text-amber-950">ChatGPT tiene una autorización más reciente. Con esa sesión, Dot no puede abrir los mensajes que llegan a la anterior.</p>
        <p>En <PluginsLink />, abre el complemento vinculado a «<bdi>{connection.name}</bdi>» de Clarín. En ChatGPT puede tener otro nombre. Pulsa <strong>Reconectar</strong> una sola vez. Revisa los permisos y confirma con <strong>Autorizar y actualizar Dot</strong> para conservar el mismo destino.</p>
        <p>Si prefieres usar la sesión actual, pide al mismo Dot que vuelva a suscribirse con este mensaje.</p>
        {prompt}
        <p>Después, pulsa <strong>Comprobar suscripción</strong>. Cuando figure como activa, prueba con un mensaje nuevo de WhatsApp.</p>
      </>}
      {needsSetup && <>
        {reason === 'permission' && session !== false && <p>Falta el permiso para recibir mensajes en Dot. Revisa los permisos en ChatGPT y autoriza la recepción.</p>}
        {reason === 'changed' && <p>La autorización anterior corresponde a otra configuración. Acepta los cambios en ChatGPT para recibir mensajes con los permisos actuales.</p>}
        {reason === 'expired' && <p>La suscripción venció{expires && ' el ' + expires}. La tarea de ChatGPT puede seguir activa. Pide a Dot que renueve la suscripción y prueba con un mensaje nuevo.</p>}
        {reason === 'error' && <p>La entrega se detuvo. Para volver a recibir mensajes nuevos, pide a Dot que renueve la suscripción.</p>}
        {reason === 'missing' && <p>Clarín aún no registra una suscripción vigente de Dot para esta conexión.</p>}
        {!evidence && <p>No se ha podido confirmar la suscripción de Dot. Comprueba el estado antes de solicitarla de nuevo.</p>}
        <p className="text-[13px] text-slate-600">{multi ? 'Guardamos los ' + phones.length + ' números.' : 'Tu número ya está guardado.'} Clarín filtra el remitente antes de notificar a Dot.</p>
      </>}
      {ready && <p>
        {multi ? 'Desde cualquiera de los ' + phones.length + ' números autorizados' : 'Desde tu número autorizado' + ending(phones[0])}, escribe <strong>«Hola, Dot. ¿Me recibes?»</strong> al WhatsApp del asistente{ending(connection.sender_phone || connection.line_phone)}. Comprueba si llega la respuesta en ese mismo chat.
      </p>}
      {notices && !mismatch && !lineIssue && <p className="rounded-xl bg-emerald-50 p-3 text-[13px] text-emerald-950">Para usar avisos privados, actualiza la conexión en ChatGPT y autoriza <code>mcp:send:authorized_outbound</code>. La comprobación de la suscripción solo verifica la recepción.</p>}
      {ready && prompt}
      {needsSetup && <ol className="list-decimal space-y-3 pl-5 marker:font-semibold marker:text-emerald-800">
        {(!session || reason === 'permission' || reason === 'changed') && <li>En <PluginsLink />, abre el complemento vinculado a «<bdi>{connection.name}</bdi>» de Clarín y pulsa <strong>Actualizar</strong>. En ChatGPT puede tener otro nombre.</li>}
        <li>Abre tu Dot, selecciona esa conexión y pega este mensaje tal como está.{multi && ' Basta con enviarlo una vez para toda la lista.'}
          {prompt}
        </li>
        <li>Revisa la cuenta y los permisos en Clarín. Pulsa <strong>Autorizar conexión</strong> cuando se te solicite y comprueba aquí la suscripción.</li>
      </ol>}
      {(ready || needsSetup) && groupMentions && <p><strong>Para probarlo en un grupo habilitado</strong>, usa un número autorizado. Escribe @, selecciona al asistente en la lista de WhatsApp y envía tu pregunta. La respuesta citará tu mensaje en ese mismo grupo. Todos los miembros podrán verla.</p>}
      {(ready || needsSetup) && <p className="text-[13px] text-slate-600">Actualiza el complemento en ChatGPT para usar las herramientas nuevas. Si vinculaste a Dot antes de añadir los perfiles, revisa los permisos al reconectar y confirma en Clarín si quieres compartir los nombres y correos con el Dot ya suscrito.</p>}
    </>}
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      {checked && <div role="status" className="basis-full rounded-xl border border-slate-200 bg-white p-3 text-[13px]">
        <p className="font-semibold text-slate-900">Comprobado el {localTime(evidence?.checked_at) || localTime(checkResult)} · {!evidence && status === 'pending' ? 'Suscripción sin confirmar' : dotLabel(connection, lineConnected)}</p>
        {subscribed && expires && <p>Vigente hasta el {expires}.</p>}
        {delivered && !mismatch && <p>ChatGPT aceptó la última notificación registrada el {delivered}. Esto no confirma que Dot haya respondido.</p>}
        <p>Se consultó el registro de Clarín. La comprobación no envía mensajes ni ejecuta tu Dot.</p>
      </div>}
      {onRefresh && <button type="button" onClick={onRefresh} disabled={refreshing}
        className={secondary + action}>
        <RefreshCw aria-hidden className={'h-4 w-4 shrink-0 ' + (refreshing ? 'motion-safe:animate-spin' : '')} />
        {refreshing ? 'Comprobando…' : 'Comprobar suscripción'}
      </button>}
      {!mismatch && !lineIssue && <details className="min-w-0 sm:ml-auto">
        <summary className="min-h-11 cursor-pointer rounded-md py-3 font-medium text-emerald-800 focus-visible:outline-2 focus-visible:outline-emerald-700">{subscribed ? '¿No recibes la respuesta?' : '¿Sigue pendiente?'}</summary>
        <div className="max-w-prose space-y-2 pb-1">
          <p>Usa un número autorizado y envía un mensaje nuevo. {groupMentions ? 'En grupos, selecciona la mención en WhatsApp. Escribir el nombre como texto no basta.' : 'Solo se reciben mensajes de chats individuales.'}</p>
          <p>Tu Dot debe admitir suscripciones (MCP Events). Si cambiaste la lista, las menciones o el estado de recepción, acepta el permiso de recepción <code>mcp:events</code> junto con el de envío y vuelve a pedir la suscripción.</p>
          <p>Solo un Dot puede recibir mensajes por conexión. Para cambiarlo, detén la suscripción anterior en ChatGPT.</p>
        </div>
      </details>}
    </div>
  </section>
}
