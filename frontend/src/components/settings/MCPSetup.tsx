import { useEffect, useId, useRef, useState } from 'react'
import { BookUser, RefreshCw, Check, Copy, ExternalLink, MessageCircle, MessagesSquare, ShieldCheck } from 'lucide-react'
import { ContactToolSummary } from './MCPContactFields'
import { connectionAccess, connectionScopes, type Connection, type ConnectionGoal } from './accountMCP'

export const primary = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl bg-emerald-700 px-4 text-sm font-semibold text-white hover:bg-emerald-800 disabled:cursor-not-allowed disabled:opacity-50'
export const secondary = 'inline-flex min-h-11 items-center justify-center gap-2 rounded-xl border border-slate-200 bg-white px-3 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50'
export const field = 'mt-1.5 min-h-11 w-full min-w-0 rounded-xl border border-slate-300 bg-white px-3 text-sm text-slate-900 focus:border-emerald-600 focus:ring-2 focus:ring-emerald-100'
const goals = [
  { id: 'chatgpt', icon: MessagesSquare, title: 'Gestionar WhatsApp desde ChatGPT',
    text: 'Consulta chats o envía mensajes por WhatsApp. Puedes añadir permisos de Contactos.', example: 'Resume los mensajes de hoy.' },
  { id: 'dot', icon: MessageCircle, title: 'Hablar con Dot por WhatsApp',
    text: 'Hasta 20 integrantes pueden hablar con Dot. También puedes habilitar avisos privados para ese equipo.', example: 'Dot, ayúdame a redactar una propuesta.' },
  { id: 'contacts', icon: BookUser, title: 'Gestionar Clarín desde ChatGPT',
    text: 'Trabaja con los contactos de esta cuenta sin vincular una línea, usar Dot ni dar acceso a tus chats.', example: 'Busca a Ana y añade una observación.' },
] as const

export function GoalPicker({ value, onChange }: { value: ConnectionGoal; onChange: (goal: ConnectionGoal) => void }) {
  const group = useId()
  return <fieldset className="min-w-0">
    <legend className="mb-3 text-lg font-semibold text-slate-900">¿Qué quieres hacer?</legend>
    <div className="grid gap-3 [@container(min-width:768px)]:grid-cols-3">
    {goals.map(({ id, icon: Icon, title, text, example }) => {
      const active = value === id
      return <label key={id} className={'flex min-w-0 cursor-pointer flex-col gap-2 rounded-2xl border p-3 transition-colors has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-emerald-600 has-[:focus-visible]:ring-offset-2 motion-reduce:transition-none [@container(min-width:500px)]:p-4 ' +
        (active ? 'border-emerald-600 bg-emerald-50/60 ring-1 ring-emerald-600' : 'border-slate-200 bg-white hover:border-slate-400')}>
        <span className="flex min-w-0 items-center gap-2">
          <Icon aria-hidden size={19} className={'shrink-0 ' + (active ? 'text-emerald-700' : 'text-slate-500')}/>
          <span className="min-w-0 flex-1 font-semibold text-slate-900">{title}</span>
          <input aria-label={title} aria-describedby={group + id} type="radio" name={group} className="h-4 w-4 shrink-0 accent-emerald-700" checked={active} onChange={() => onChange(id)} />
        </span>
        <span id={group + id} className="flex flex-1 flex-col gap-2 text-[13px] leading-5 text-slate-600">
          <span>{text}</span>
          <span className="mt-auto border-l-2 border-emerald-300 pl-2 font-medium text-slate-800">«{example}»</span>
        </span>
      </label>
    })}
    </div>
  </fieldset>
}

export function Progress({ step, contactsOnly }: { step: 1 | 2 | 3 | 4; contactsOnly?: boolean }) {
  return <ol aria-label="Pasos de conexión" className="flex items-start gap-1 text-[11px] [@container(min-width:360px)]:text-xs">
    {['Objetivo', contactsOnly ? 'Permisos' : 'WhatsApp', 'ChatGPT', 'Prueba'].map((label, i) => <li key={label} aria-current={step === i + 1 ? 'step' : undefined}
      className={'flex min-w-0 flex-col items-center gap-1.5 last:flex-none [@container(min-width:440px)]:flex-row [@container(min-width:440px)]:gap-2 ' +
      (i < 3 ? 'flex-1 ' : '') + (step > i ? 'font-semibold text-emerald-800' : 'text-slate-600')}>
      <span className={'grid h-6 w-6 shrink-0 place-items-center rounded-full font-semibold ' + (step > i ? 'bg-emerald-700 text-white' : 'bg-slate-100 text-slate-600')}>
        {step > i + 1 ? <Check size={14} aria-label="Completado" /> : i + 1}
      </span>
      {label}
      {i < 3 && <span aria-hidden className="hidden h-px flex-1 bg-slate-200 [@container(min-width:440px)]:block" />}
    </li>)}
  </ol>
}

function CopyValue({ label, value }: { label: string; value: string }) {
  const [result, setResult] = useState<'idle' | 'copied' | 'manual'>('idle')
  const code = useRef<HTMLElement>(null)
  const generation = useRef(0)
  useEffect(() => {
    setResult('idle')
    return () => { generation.current++ }
  }, [value])
  useEffect(() => {
    if (result !== 'copied') return
    const id = setTimeout(() => setResult('idle'), 3000)
    return () => clearTimeout(id)
  }, [result])
  async function copy() {
    const current = ++generation.current
    try {
      await navigator.clipboard.writeText(value)
      if (current === generation.current) setResult('copied')
    } catch {
      if (current !== generation.current) return
      if (code.current) window.getSelection()?.selectAllChildren(code.current)
      setResult('manual')
    }
  }
  return <div className="min-w-0">
    <p className="mb-1 text-xs font-semibold text-slate-700">{label}</p>
    <div className="flex flex-wrap items-center gap-x-2 rounded-xl border border-slate-200 bg-slate-50 px-3">
      <code ref={code} className="min-w-0 flex-[1_1_10rem] select-all break-all py-2.5 text-xs text-slate-800">{value}</code>
      <button type="button" onClick={copy} aria-label={'Copiar ' + label} className="inline-flex min-h-11 items-center gap-1.5 text-xs font-semibold text-emerald-800 hover:underline">
        {result === 'copied' ? <Check size={15}/> : <Copy size={15}/>}<span aria-live="polite">{result === 'copied' ? 'Copiado' : 'Copiar'}</span>
      </button>
    </div>
    {result === 'manual' && <p className="mt-1 text-xs text-amber-800" role="status">Copia el texto seleccionado con el menú de tu dispositivo.</p>}
  </div>
}

export function PluginsLink() {
  return <a href="https://chatgpt.com/plugins" target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 font-semibold text-emerald-800 underline underline-offset-2">
    Complementos de ChatGPT <ExternalLink size={14} aria-label="Abre otra pestaña"/>
  </a>
}

// The MCP authorization server accepts its canonical public origin only (backend/internal/mcp/oauth.go).
export function isMCPPreview(origin = window.location.origin) {
  return origin !== 'https://clarin.naperu.cloud'
}

export function ConnectionName({ name, onName }: { name: string; onName: (value: string) => void }) {
  return <label className="block font-medium">Nombre de la conexión
    <input className={field} value={name} onChange={e => onName(e.target.value)} maxLength={100} placeholder="Ej. Ventas" required />
  </label>
}

export function RegisterFields({ name, redirect, onName, onRedirect, invalid }: {
  name: string; redirect: string; onName?: (value: string) => void; onRedirect: (value: string) => void; invalid: boolean
}) {
  const hint = useId()
  return <div className="space-y-3">
    <h3 className="text-lg font-semibold text-slate-900">Prepara la conexión en ChatGPT</h3>
    {isMCPPreview() ? <div className="space-y-2 rounded-xl bg-amber-50 p-3 text-sm text-amber-950">
      <p><strong>Entorno de prueba.</strong> ChatGPT solo puede vincular la instalación pública de Clarín. Para recorrer estos pasos aquí, usa un nombre y una URL de ejemplo. No uses el ID de prueba en ChatGPT.</p>
      <button type="button" className={secondary} onClick={() => onRedirect('https://chatgpt.com/connector/oauth/ejemplo')}>Usar URL de ejemplo</button>
    </div> : <>
    <p>Abre <PluginsLink /> y elige crear un complemento. Selecciona <strong>OAuth manual</strong> y pega esta dirección en el campo del servidor MCP.</p>
    <CopyValue label="URL del servidor MCP" value={window.location.origin + '/mcp'}/>
    </>}
    {onName ? <ConnectionName name={name} onName={onName}/> : <p>Conexión · <strong><bdi>{name}</bdi></strong></p>}
    <label className="block font-medium">URL de retorno de ChatGPT
      <input className={field} type="url" value={redirect} onChange={e => onRedirect(e.target.value)} placeholder="https://chatgpt.com/connector/oauth/…" autoComplete="off"
        spellCheck={false} aria-invalid={invalid} aria-describedby={hint} required />
    </label>
    <p id={hint} className={'text-[13px] ' + (invalid ? 'text-amber-800' : 'text-slate-600')}>{invalid
      ? 'Copia la URL completa que genera ChatGPT. Debe empezar por https://chatgpt.com/connector/oauth/ y terminar con el identificador, sin parámetros.'
      : isMCPPreview() ? 'La URL de ejemplo solo se guarda en esta cuenta de prueba.' : 'ChatGPT te muestra esta dirección al configurar OAuth. Cópiala aquí y deja esa pestaña abierta. Al crear la conexión recibirás el ID para terminar allí.'}</p>
  </div>
}

export function ConnectionSetup({ connection, session, onRefresh, locked }: {
  connection: Connection; session: boolean; onRefresh: () => void; locked: boolean
}) {
  const profile = connectionAccess(connection).profile
  return <div className="space-y-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h4 className="font-semibold text-slate-900">{session ? 'Datos de conexión' : 'Termina de vincular ChatGPT'}</h4>
      {!isMCPPreview() && <PluginsLink/>}
    </div>
    {isMCPPreview() ? <p className="rounded-xl bg-amber-50 p-3 text-amber-950">Este ID es de prueba. La autorización desde ChatGPT solo está disponible en la instalación pública.</p> :
    <p>En el mismo complemento, pega el ID de cliente y deja vacío el secreto. Revisa los permisos y autoriza el acceso a esta cuenta en Clarín.</p>}
    <CopyValue label="ID de cliente" value={connection.oauth_client_id || connection.id} />
    <CopyValue label="Permisos de ChatGPT" value={connectionScopes(connection)}/>
    {!!connection.contact_tools?.length && <div className="space-y-1 rounded-xl border border-slate-200 bg-white p-3">
      <ContactToolSummary tools={connection.contact_tools}/>
      {!connection.contacts_connected && <p className="text-[13px] text-amber-900">
        {session ? 'La sesión actual aún no tiene estos permisos. Reconecta el complemento en ChatGPT y autoriza Contactos.' : 'Al vincular el complemento, revisa y autoriza Contactos.'}
      </p>}
    </div>}
    {!isMCPPreview() && <details>
      <summary className="cursor-pointer py-2 text-[13px] font-medium text-slate-700">Servidor y opciones de OAuth</summary>
      <div className="space-y-2 py-1">
        <CopyValue label="URL del servidor MCP" value={window.location.origin + '/mcp'}/>
        <p className="text-[13px] text-slate-600">Usa esta misma URL para el recurso. Si aparecen esas opciones, elige <code>none</code> para la autenticación del cliente y <code>S256</code> para PKCE.</p>
      </div>
    </details>}
    {!connection.events_enabled && <div className="space-y-2 rounded-xl bg-emerald-50 p-3 text-emerald-950">
      <p className="flex items-center gap-2 font-semibold"><ShieldCheck size={17}/> Prueba sin hacer cambios</p>
      <p>Una vez conectado, selecciona el complemento en ChatGPT y prueba esta pregunta.</p>
      <p className="font-medium">{connection.contact_tools?.includes('search_contacts')
        ? '«Busca contactos con el nombre Ana en Clarín. Solo consulta sus datos.»'
        : profile === 'contacts'
        ? '«¿Qué herramientas de Contactos ofrece este complemento de Clarín? Solo enuméralas, sin ejecutarlas.»'
        : profile === 'send_only'
        ? '«¿Qué línea de WhatsApp está conectada? No envíes nada.»'
        : '«Muéstrame los tres chats más recientes de Clarín, sin enviar mensajes.»'}</p>
    </div>}
    <div className="flex flex-wrap items-center justify-between gap-x-3">
      <span className="text-[13px] text-slate-600" role="status">{session ? 'Hay una sesión activa en Clarín.' : 'Aún no se detecta una sesión activa.'}</span>
      <button type="button" className={secondary} disabled={locked} onClick={onRefresh}>Comprobar sesión <RefreshCw size={15} aria-hidden/></button>
    </div>
  </div>
}
