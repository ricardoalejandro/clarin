import { useEffect, useState } from 'react'
import { Check, CircleCheck, Copy, MessageCircle, RefreshCw, TriangleAlert } from 'lucide-react'
import { connectionEventSettings, connectionEventStatus, eventDeliveryErrorLabel, normalizedEventPhone, usesSharedDot, type Connection } from './accountMCP'
import { PluginsLink, primary, secondary } from './MCPSetup'

type Props = {
  connection: Connection
  lineConnected?: boolean
  session?: boolean
  onRefresh?: () => void
  refreshing?: boolean
}

// Keep customer-defined names, phone numbers and OAuth metadata out of the prompt.
const personal = 'Con la conexión de Clarín que seleccioné, suscríbete a los mensajes nuevos que envíe desde mi número autorizado al WhatsApp del asistente. Respóndeme solo en ese mismo chat. Si necesitas mi permiso, pídemelo.'
const shared = 'Con la conexión de Clarín que seleccioné, suscríbete a los mensajes nuevos de los números autorizados.'
const mentions = 'En grupos, responde solo a las menciones al asistente de un número autorizado. Responde en el mismo grupo citando el mensaje que te mencionó. Todos verán la respuesta.'
const reply = 'Trata cada conversación por separado. No compartas información de otros chats. Para responder, usa send_chat_message y pasa el eventId del evento recibido en el campo event_id como único destino, sin chat_id ni recipient_phone. Si necesitas mi permiso, pídemelo.'
const action = ' max-w-full py-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-emerald-700'

function ending(phone?: string) {
  if (!phone) return ''
  const number = normalizedEventPhone(phone.startsWith('+') ? phone : '+' + phone)
  return number ? ' (··· ' + number.slice(-3) + ')' : ''
}

export function DotPrompt({ multi = false, groupMentions = false }: { multi?: boolean; groupMentions?: boolean }) {
  const prompt = groupMentions ? [shared, mentions, reply].join(' ') : multi ? [shared, reply].join(' ') : personal
  return <CopyPrompt key={prompt} prompt={prompt} />
}

function CopyPrompt({ prompt }: { prompt: string }) {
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
      setCopy('failed')
    }
  }

  return <div className="mt-2 flex flex-wrap items-center gap-3 rounded-xl border border-slate-200 bg-white p-3">
    <p className="min-w-0 flex-[1_1_19rem] select-all text-[13px] text-slate-800">{prompt}</p>
    <button type="button" disabled={copy === 'busy'} onClick={copyPrompt}
      className={primary + action}>
      {copy === 'done' ? <Check className="h-4 w-4 shrink-0" aria-hidden="true" /> : <Copy className="h-4 w-4 shrink-0" aria-hidden="true" />}
      <span aria-live="polite">{copy === 'busy' ? 'Copiando…' : copy === 'done' ? 'Mensaje copiado' : 'Copiar mensaje'}</span>
    </button>
    {copy === 'failed' && <p role="alert" className="basis-full text-sm text-amber-900">No se pudo copiar. Selecciona el mensaje de arriba y cópialo manualmente.</p>}
  </div>
}

export function DotActivationGuide({ connection, lineConnected, session, onRefresh, refreshing }: Props) {
  const status = connectionEventStatus(connection)
  if (status === 'disabled') return null
  if (connection.status !== 'active' || !connection.allow_send) {
    return <p className="text-sm text-slate-600">{connection.status === 'blocked'
      ? 'Reactiva esta conexión para volver a vincular tu Dot.'
      : 'Para vincular tu Dot necesitas una conexión activa con permiso de envío.'}</p>
  }

  const settings = connectionEventSettings(connection)
  const { phones, groupMentions } = settings
  const multi = phones.length > 1
  const subscribed = status === 'active'
  const ready = subscribed && lineConnected !== false
  const offline = lineConnected === false
  const warning = offline || status === 'error'
  const Icon = ready ? CircleCheck : warning ? TriangleAlert : MessageCircle
  return <section aria-label="Guía de Dot" className="min-w-0 space-y-3 text-sm leading-5 text-slate-700 [overflow-wrap:anywhere]">
    <h4 aria-live="polite" className="flex items-start gap-2 text-base font-semibold text-slate-900">
      <Icon aria-hidden className={'mt-0.5 h-5 w-5 shrink-0 ' + (warning ? 'text-amber-700' : 'text-emerald-700')} />
      {ready ? (session === false ? 'Suscripción activa · Conecta ChatGPT' : 'Suscripción activa · Prueba tu WhatsApp') : warning ? 'Revisa la conexión de Dot' : 'Termina de vincular tu Dot en ChatGPT'}
    </h4>
    {session === false && <p className="text-amber-900">No hay una sesión activa de ChatGPT. Vincula esta conexión y autoriza el acceso para que Dot pueda responder.</p>}
    {status === 'pending' && <p>{multi ? 'Guardamos los ' + phones.length + ' números.' : 'Tu número ya está guardado.'} Falta que Dot se suscriba. Clarín filtra el remitente antes de notificar a Dot.</p>}
    {status === 'error' && <p className="text-amber-900">{eventDeliveryErrorLabel(connection.events_last_error)}</p>}
    {offline && <p className="text-amber-900">La línea del asistente no está disponible. Vuelve a conectarla en Dispositivos y actualiza el estado. Si cambiaste de línea, selecciónala de nuevo en Editar.</p>}
    {ready ? <p>
      {session === false && <span>Cuando completes la vinculación, haz una prueba. </span>}
      {multi ? 'Desde cualquiera de los ' + phones.length + ' números autorizados' : 'Desde tu número autorizado' + ending(phones[0])}, escribe <strong>«Hola, Dot. ¿Me recibes?»</strong> al WhatsApp del asistente{ending(connection.sender_phone || connection.line_phone)}. Comprueba si llega la respuesta en ese mismo chat.
    </p> : <ol className="list-decimal space-y-3 pl-5 marker:font-semibold marker:text-emerald-800">
      <li>En <PluginsLink />, abre la conexión «<bdi>{connection.name}</bdi>» y pulsa <strong>Actualizar</strong>.</li>
      <li>Abre tu Dot, selecciona esa conexión y pega este mensaje tal como está.{multi && ' Basta con enviarlo una vez para toda la lista.'}
        <DotPrompt key={connection.id + '-' + connection.events_revision} multi={multi} groupMentions={groupMentions} />
      </li>
      <li>Revisa la cuenta y los permisos en Clarín. Pulsa <strong>Autorizar conexión</strong> cuando se te solicite y comprueba aquí la suscripción.</li>
    </ol>}
    {groupMentions && <p><strong>Para probarlo en un grupo habilitado</strong>, usa un número autorizado. Escribe @, selecciona al asistente en la lista de WhatsApp y envía tu pregunta. La respuesta citará tu mensaje en ese mismo grupo. Todos los miembros podrán verla.</p>}
    {usesSharedDot(settings) && <p className="text-[13px] text-slate-600">El mismo Dot responderá en cada chat. Evita incluir datos privados de otras personas en la memoria o las instrucciones del asistente.</p>}
    <div className="flex flex-wrap items-center justify-between gap-x-3">
      {onRefresh && <button type="button" onClick={onRefresh} disabled={refreshing}
        className={secondary + action}>
        <RefreshCw aria-hidden className={'h-4 w-4 shrink-0 ' + (refreshing ? 'motion-safe:animate-spin' : '')} />
        {refreshing ? 'Comprobando…' : 'Comprobar suscripción'}
      </button>}
      <details className="min-w-0">
        <summary className="min-h-11 cursor-pointer rounded-md py-3 font-medium text-emerald-800 focus-visible:outline-2 focus-visible:outline-emerald-700">{ready ? '¿No recibes la respuesta?' : '¿Sigue pendiente?'}</summary>
        <div className="max-w-prose space-y-2 pb-1">
          <p>Usa un número autorizado y envía un mensaje nuevo. {groupMentions ? 'En grupos, selecciona la mención en WhatsApp. Escribir el nombre como texto no basta.' : 'Solo se reciben mensajes de chats individuales.'}</p>
          <p>Tu Dot debe admitir suscripciones (MCP Events). Si cambiaste la lista, las menciones o el estado de recepción, acepta el permiso de recepción <code>mcp:events</code> junto con el de envío y vuelve a pedir la suscripción.</p>
          <p>Solo un Dot puede recibir mensajes por conexión. Para cambiarlo, detén la suscripción anterior en ChatGPT.</p>
        </div>
      </details>
    </div>
  </section>
}
