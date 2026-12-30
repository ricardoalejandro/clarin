'use client'

import { useState } from 'react'
import { ArrowUpRight, Check, ChevronRight, CircleAlert, Copy, KeyRound, Link2Off, LockKeyhole, RefreshCw, ShieldCheck } from 'lucide-react'
import { NetworkIcon, InlineError, Spinner, field, panel, subtle, iconButton } from './Controls'
import { StudioDialog, studioField, studioPrimary, studioQuiet, studioSecondary } from './StudioDialog'
import { dateLabel, expired, providerLabels, type Connection, type Provider } from './model'
import { messageFor, type Studio } from './useStudio'

type Action = { provider: Provider; disconnect?: boolean }

export function Connections({ studio, unsaved }: { studio: Studio; unsaved: boolean }) {
  const data = studio.overview!
  const [action, setAction] = useState<Action>()
  const [copied, setCopied] = useState(false)
  const current = (p: Provider) => data.connections.find(row => row.provider === p)
  return <div className="mx-auto max-w-5xl space-y-5">
    <div>
      <h2 className="text-lg font-semibold tracking-tight text-slate-900">Mis conexiones</h2>
      <p className={subtle}>Cada autorización pertenece a tu usuario en esta cuenta de Clarín.</p>
    </div>
    <div className="grid gap-4 [@container(min-width:730px)]:grid-cols-2">
      {(['social', 'ads'] as const).map(p => {
        const conn = current(p)
        const isExpired = conn && expired(conn)
        const pending = studio.busy.has('catalog:' + p)
        const ready = data.ready && (p === 'ads' || data.social_ready)
        return <section key={p} className={panel + ' flex flex-col gap-4 p-5'}>
          <div className="flex items-center justify-between gap-2">
            {p === 'ads' ? <NetworkIcon platform="ads" /> :
              <div className="flex -space-x-1.5"><NetworkIcon platform="facebook" /><span className="rounded-full ring-2 ring-white"><NetworkIcon platform="instagram" /></span></div>}
            <span className={'rounded-full px-2.5 py-1 text-xs font-medium ' + (!conn ? 'bg-slate-100 text-slate-600' : isExpired ? 'bg-amber-50 text-amber-800' : 'bg-emerald-50 text-emerald-800')}>
              {!conn ? 'Sin conectar' : isExpired ? 'Renovar acceso' : conn.can_write && data.can_publish ? 'Gestión solicitada' : 'Solo lectura'}
            </span>
          </div>
          <div>
            <h3 className="mb-1 font-semibold text-slate-900">{providerLabels[p]}</h3>
            <p className={subtle}>{p === 'ads' ? 'Campañas, anuncios, públicos e informes con el servidor MCP oficial de Meta.' :
              'Publica desde tus páginas de Facebook y sus cuentas profesionales de Instagram con la API oficial de Meta.'}</p>
          </div>
          {!!conn && <dl className="space-y-1.5 rounded-xl bg-slate-50 p-3.5 text-[13px]">
            {[
              ['Método', conn.connection_type === 'oauth' ? 'Inicio de sesión con Meta' : 'Token de acceso'],
              ['Última consulta', dateLabel(conn.updated_at)],
              ['Vencimiento', conn.expires_at ? dateLabel(conn.expires_at, true) : 'Según Meta'],
            ].map(([label, value]) => <div key={label} className="flex flex-wrap justify-between gap-x-3">
              <dt className="text-slate-500">{label}</dt><dd>{value}</dd></div>)}
          </dl>}
          {!ready && <p className="flex items-start gap-2 text-[13px] leading-5 text-amber-800">
            <CircleAlert size={16} className="mt-0.5 shrink-0" aria-hidden />
            {!data.ready ? 'Falta la clave de cifrado en el servidor.' : 'Falta la clave privada de la aplicación de Facebook.'}
          </p>}
          <div className="mt-auto flex flex-wrap items-center gap-2">
            <button type="button" onClick={() => setAction({ provider: p })} disabled={!ready || pending}
              aria-label={(conn ? 'Renovar ' : 'Conectar ') + providerLabels[p]} className={conn ? studioSecondary : studioPrimary}>
              {conn ? 'Renovar' : 'Conectar'} <ChevronRight size={15} aria-hidden />
            </button>
            {conn && <>
              <button type="button" className={iconButton} aria-label={'Actualizar ' + providerLabels[p]} title="Actualizar permisos y catálogo"
                disabled={pending || !ready || isExpired} onClick={async () => {
                  try { await studio.catalog(conn, true); studio.setNotice({ type: 'ok', text: 'Se actualizó la conexión.' }) }
                  catch (e) { studio.setNotice({ type: 'error', text: messageFor(e) }) }
                }}>{pending ? <Spinner /> : <RefreshCw size={16} aria-hidden />}</button>
              <button type="button" className={studioQuiet + ' ml-auto !px-2 !text-rose-700'} disabled={pending}
                aria-label={'Desconectar ' + providerLabels[p]} onClick={() => setAction({ provider: p, disconnect: true })}>
                <Link2Off size={15} aria-hidden />Desconectar
              </button>
            </>}
          </div>
        </section>
      })}
    </div>
    <div className="flex items-start gap-2.5 text-[13px] leading-5 text-slate-600">
      <ShieldCheck size={18} className="mt-0.5 shrink-0 text-emerald-700" aria-hidden />
      <p>Las credenciales se cifran en el servidor. Cada publicación, cambio o activación requiere una revisión antes de enviarse a Meta.</p>
    </div>
    <details className={panel + ' text-[13px] leading-5'}>
      <summary className="cursor-pointer px-4 py-3 font-medium">Configuración del servidor y permisos</summary>
      <div className="space-y-2 px-4 pb-4 text-slate-600">
        <p>Configura <code>META_STUDIO_ENCRYPTION_KEY</code> en el servidor. Para iniciar sesión con Meta registra esta dirección de retorno en Facebook Login for Business.</p>
        {data.callback ? <div className="flex items-center gap-1 rounded-xl bg-slate-50 pl-3"><code className="min-w-0 flex-1 break-all">{data.callback}</code>
          <button type="button" className={iconButton} aria-label="Copiar dirección" onClick={async () => {
            try { await navigator.clipboard.writeText(data.callback!); setCopied(true) } catch { setCopied(false) }
          }}>{copied ? <Check size={16} /> : <Copy size={16} />}</button></div> : <p>Define la dirección pública HTTPS de Clarín para habilitar la autorización.</p>}
        <p>Para páginas e Instagram se necesitan <code>META_SOCIAL_APP_ID</code> y <code>META_SOCIAL_APP_SECRET</code>. La publicación requiere permisos de creación de contenido.</p>
        <p>Para publicidad habilita el caso de uso de Ads MCP en tu aplicación y configura <code>META_ADS_APP_ID</code>. Concede <code>ads_mcp_management</code> y <code>ads_read</code> o <code>ads_management</code>.</p>
        <a className="inline-flex min-h-11 items-center gap-1 font-medium text-emerald-800" target="_blank" rel="noopener noreferrer"
          href="https://developers.facebook.com/documentation/ads-commerce/ads-ai-connectors/ads-mcp-server/ads-mcp-server-get-started">Documentación de Meta <ArrowUpRight size={14} aria-hidden /></a>
      </div>
    </details>
    {action && <ConnectionDialog action={action} current={current(action.provider)} studio={studio} unsaved={unsaved} close={() => setAction(undefined)} />}
  </div>
}

function ConnectionDialog({ action, current, studio, unsaved, close }: { action: Action; current?: Connection; studio: Studio; unsaved: boolean; close: () => void }) {
  const { provider, disconnect } = action
  const data = studio.overview!
  const [manual, setManual] = useState(!data.oauth[provider])
  const [token, setToken] = useState('')
  const [write, setWrite] = useState(data.can_publish && !!current?.can_write)
  const [advanced, setAdvanced] = useState(false)
  const [facebookStats, setFacebookStats] = useState(false)
  const [instagramStats, setInstagramStats] = useState(false)
  const [error, setError] = useState('')
  const [accepted, setAccepted] = useState(false)
  const busy = studio.busy.has('authorization')
  const usingLogin = !manual && !disconnect
  const canSelectStats = provider === 'social' && usingLogin && !data.social_configured_scope
  const businessPermissions = <>Meta pide <code>business_management</code> para consultar Instagram{write && <> y <code>ads_read</code> para publicar</>}.</>
  const submit = async () => {
    if (busy) return
    setError('')
    const ref = { provider, generation: current?.generation }
    const path = disconnect ? '/disconnect' : manual ? '/connect' : '/oauth'
    const insights = canSelectStats && (facebookStats || instagramStats) ?
      { facebook: facebookStats, instagram: instagramStats } : undefined
    try {
      await studio.authorize(path, disconnect ? ref : { ...ref, write, ...(manual ? { token: token.trim() } : { advanced, insights }) })
      if (!usingLogin) close()
    } catch (e) { setError(messageFor(e)) }
    finally { setToken('') }
  }
  return <StudioDialog title={(disconnect ? 'Desconectar ' : current ? 'Renovar ' : 'Conectar ') + providerLabels[provider]}
    busy={busy} onClose={close} footer={<>
      <button type="button" className={studioQuiet} disabled={busy} onClick={close}>Cancelar</button>
      <button type="button" disabled={busy || (!disconnect && manual && !token.trim()) || (!!current && !accepted) || (usingLogin && unsaved)}
        className={studioPrimary + (disconnect ? ' !bg-rose-700' : '')} onClick={submit}>
        {busy ? <Spinner /> : usingLogin ? <ArrowUpRight size={16} aria-hidden /> : null}
        {disconnect ? 'Desconectar' : manual ? 'Verificar y guardar' : 'Continuar con Meta'}
      </button>
    </>}>
    <div className="space-y-4">
      {!disconnect && <>
        <p className={subtle}>{manual ? 'El token se verificará antes de guardar el acceso.' : 'Selecciona tus activos en la ventana de Meta. Al terminar volverás a Clarín.'}</p>
        <label className="flex min-h-11 items-start gap-2.5 rounded-xl border border-slate-200 p-3 text-sm">
          <input className="mt-0.5 size-4 shrink-0 accent-emerald-700" type="checkbox" disabled={!data.can_publish || busy} checked={write} onChange={e => setWrite(e.target.checked)} />
          <span className="font-medium">{provider === 'social' ? 'Permitir publicaciones' : 'Permitir cambios y activación de anuncios'}
            <span className={'block ' + subtle}>{data.can_publish ? 'Si lo dejas desmarcado, tendrás acceso de lectura.' : 'Tu rol en Clarín solo permite consultas.'}</span></span>
        </label>
        {provider === 'ads' && usingLogin && <label className="flex min-h-11 items-start gap-2.5 text-[13px]">
          <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-emerald-700" disabled={busy} checked={advanced} onChange={e => setAdvanced(e.target.checked)} />
          Incluir permisos adicionales de negocio, páginas, Instagram y {write ? 'catálogos' : 'consulta'}
        </label>}
        {provider === 'social' && (manual || data.social_configured_scope ?
          <p className={subtle + ' [overflow-wrap:anywhere]'}>
            {manual ? 'Si te asignaron la página desde Business Manager, revisa los permisos del token.' :
              'Tu aplicación define los permisos en Meta. Revísalos si te asignaron la página desde Business Manager.'}
            {' '}{businessPermissions}
          </p> :
          <label className="flex min-h-11 items-start gap-2.5 rounded-xl border border-slate-200 p-3 text-sm">
            <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-emerald-700" disabled={busy} checked={advanced} onChange={e => setAdvanced(e.target.checked)} />
            <span className="min-w-0 font-medium">Me asignaron la página desde Business Manager
              <span className={'mt-1 block font-normal [overflow-wrap:anywhere] ' + subtle}>
                {businessPermissions} Esta conexión solo se usa para contenido orgánico.
              </span>
            </span>
          </label>)}
        {provider === 'social' && <details className="rounded-xl border border-slate-200 px-3 text-[13px] leading-5">
          <summary className="cursor-pointer py-3 font-medium text-slate-800">Estadísticas de publicaciones
            <span className="ml-1.5 text-xs font-normal text-slate-500">
              {facebookStats || instagramStats ? [facebookStats && 'Facebook', instagramStats && 'Instagram'].filter(Boolean).join(' y ') : 'Opcional'}
            </span>
          </summary>
          <div className="space-y-2 pb-3 text-slate-600 [overflow-wrap:anywhere]">
            {canSelectStats ? <>
              <p>Elige qué datos de tus publicaciones recientes quieres consultar. Puedes publicar sin estos permisos.</p>
              {([
                ['Facebook', 'read_insights', facebookStats, setFacebookStats],
                ['Instagram', 'instagram_manage_insights', instagramStats, setInstagramStats],
              ] as const).map(([name, scope, selected, select]) => <label key={name} className="flex min-h-11 items-start gap-2.5">
                <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-emerald-700" disabled={busy} checked={selected}
                  onChange={e => select(e.target.checked)} />
                <span className="min-w-0"><strong className="font-medium text-slate-800">Estadísticas de {name}</strong>
                  <code className="block text-xs text-slate-500">{scope}</code>
                </span>
              </label>)}
            </> : <p>Para ver estadísticas, comprueba que {manual ? 'el token' : 'la configuración de tu aplicación'} incluya
              {' '}<code>read_insights</code> para Facebook o <code>instagram_manage_insights</code> para Instagram.</p>}
            <p>Facebook exige acceso de análisis a la página. Si tu rol se asignó en Business Manager, Instagram puede exigir permisos publicitarios adicionales que Clarín no solicita para estas estadísticas.</p>
          </div>
        </details>}
        {manual && <label className={field}>
          Token de acceso
          <input autoComplete="off" spellCheck={false} className={studioField + ' mt-1.5'} type="password" value={token} maxLength={8192}
            onChange={e => setToken(e.target.value)} disabled={busy} placeholder="Pega aquí tu token de Meta" />
          <span className={'mt-1.5 block ' + subtle}>{provider === 'ads' ? 'Usa un token de usuario o de usuario del sistema con rol Employee.' :
            'Usa un token de usuario de la aplicación configurada para Facebook e Instagram.'}</span>
        </label>}
        {data.oauth[provider] && <button type="button" className={studioQuiet + ' !px-0 text-emerald-800'} disabled={busy} onClick={() => {
          setManual(value => !value); setToken(''); setError(''); setAdvanced(false)
          setFacebookStats(false); setInstagramStats(false)
        }}><KeyRound size={15} />{manual ? 'Usar inicio de sesión con Meta' : 'Usar un token de acceso'}</button>}
      </>}
      {current && <label className="flex items-start gap-2 rounded-xl bg-amber-50 p-3 text-[13px] leading-5 text-amber-900">
        <input type="checkbox" className="mt-0.5 size-4 shrink-0 accent-amber-700" disabled={busy} checked={accepted} onChange={e => setAccepted(e.target.checked)} />
        Entiendo que se cancelarán las operaciones pendientes con esta autorización. Las acciones que Meta ya recibió pueden completarse.
      </label>}
      {usingLogin && unsaved && <p className="text-[13px] text-amber-800">Guarda los borradores antes de salir a Meta para conservar los cambios.</p>}
      {disconnect && <p className={subtle}>Para revocar también el permiso en Meta, abre las integraciones de tu cuenta de Facebook.</p>}
      <InlineError message={error} />
      <p className="flex items-center gap-2 text-xs text-slate-500"><LockKeyhole size={14} />Solo tu usuario en esta cuenta.</p>
    </div>
  </StudioDialog>
}
