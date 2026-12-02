'use client'

import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useParams } from 'next/navigation'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import { approvalID } from '@/lib/mcpApprovalPath'
import { canApprove, canDecide, mcpRequest, stateLabels, type ApprovalResult } from '@/components/settings/accountMCP'

const control = 'min-h-11 rounded-lg border border-slate-300 px-4 text-sm font-semibold disabled:opacity-50'
function Review({ id, scope }: { id: string; scope: string }) {
  const [snapshot, setSnapshot] = useState<ApprovalResult | null>(null)
  const [loading, setLoading] = useState(true), [busy, setBusy] = useState(false), [error, setError] = useState('')
  const [now, setNow] = useState(Date.now), [generation, refresh] = useState(0)
  const pending = useRef<AbortController | null>(null)
  const path = '/api/mcp/chat-approvals/' + id
  useEffect(() => {
    const controller = new AbortController()
    setLoading(true); setSnapshot(null)
    void mcpRequest<ApprovalResult>(path, scope, controller.signal).then(result => {
      if (controller.signal.aborted || getAuthScope() !== scope) return
      if (result.approval?.id !== id) throw new Error('No se pudo verificar la solicitud.')
      setSnapshot(result); setNow(Date.now())
    }).catch(e => { if (!controller.signal.aborted && getAuthScope() === scope) setError(e.message) })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [scope, id, path, generation])
  useEffect(() => () => pending.current?.abort(), [])
  useEffect(() => {
    if (snapshot?.approval.state !== 'pending') return
    const expiry = Date.parse(snapshot.approval.expires_at)
    if (Number.isFinite(expiry)) {
      const timer = window.setTimeout(() => setNow(Date.now()), Math.max(0, expiry - Date.now() + 10))
      return () => window.clearTimeout(timer)
    }
  }, [snapshot])
  async function decide(decision: 'approve' | 'cancel') {
    if (busy || loading || !snapshot || !canDecide(snapshot.approval, snapshot.csrf_token, Date.now()) || pending.current || getAuthScope() !== scope) return
    if (decision === 'approve' && !canApprove(snapshot.approval, snapshot.csrf_token, Date.now())) return
    const controller = new AbortController()
    pending.current = controller
    setBusy(true); setError('')
    try {
      const result = await mcpRequest<ApprovalResult>(path + '/decision', scope, controller.signal, 'POST', { decision }, snapshot.csrf_token)
      if (controller.signal.aborted || getAuthScope() !== scope) return
      if (result.approval?.id !== id || result.approval.state === 'pending') throw new Error()
      setSnapshot(result)
    } catch {
      if (!controller.signal.aborted && getAuthScope() === scope) {
        setError('No se pudo verificar el resultado de la acción. Se consultará el estado antes de volver a habilitar los controles.')
        setSnapshot(null); setLoading(true); refresh(n => n + 1)
      }
    } finally {
      if (!controller.signal.aborted) { pending.current = null; setBusy(false) }
    }
  }
  const a = snapshot?.approval
  const expired = Boolean(a && a.state === 'pending' && Date.parse(a.expires_at) <= now)
  const approveAllowed = Boolean(a && canApprove(a, snapshot?.csrf_token, now))
  const permitted = Boolean(a && canDecide(a, snapshot?.csrf_token, now))
  return <section aria-label="Revisión de envío MCP" className="mx-auto w-full max-w-2xl space-y-4 overflow-y-auto rounded-xl bg-white p-4 text-slate-900 sm:p-6">
    <h1 className="text-xl font-semibold">Revisar envío de WhatsApp</h1>
    {error && <p role="alert" className="text-sm text-red-700">{error}</p>}
    {loading && <p role="status">Consultando la solicitud…</p>}
    {a && <section className="space-y-4 text-sm">
      <dl className="space-y-2 rounded-xl border border-slate-200 p-4">
        <dt className="text-slate-600">Cuenta autorizada</dt>
        <dd className="break-words"><strong>{a.account_name || 'Cuenta sin nombre'}</strong><span className="block break-all text-xs text-slate-600">ID de cuenta <code className="select-all">{a.account_id}</code></span></dd>
        <dt className="text-slate-600">Destino</dt>
        <dd className="break-words">
          <strong>{a.chat_name || 'Conversación sin nombre'} · {a.kind === 'group' ? 'Grupo' : a.kind === 'direct' ? 'Chat individual' : 'Tipo sin verificar'}</strong>
          <span className="block break-all text-xs text-slate-600">ID de chat <code className="select-all">{a.chat_id}</code></span>
          {approvalID.test(a.chat_id) && <a href={'/dashboard/chats?open=' + a.chat_id} target="_blank" rel="noopener noreferrer" className="inline-flex min-h-11 items-center font-medium text-emerald-800 underline">Abrir esta conversación en otra pestaña</a>}
        </dd>
        <dt className="text-slate-600">Dispositivo de envío</dt><dd className="break-all">{a.device_name || 'Sin nombre'}</dd>
        <dt className="text-slate-600">Conexión solicitante</dt><dd className="break-all">{a.client_name}</dd>
        <dt className="text-slate-600">Vencimiento</dt><dd>{new Date(a.expires_at).toLocaleString('es-PE')}</dd>
      </dl>
      {a.reply_unavailable && <p role="alert" className="text-amber-800">La cita cambió o ya no está disponible. Cancela esta solicitud para preparar otra.</p>}
      {a.sender_unavailable && a.state === 'pending' && <p role="alert" className="text-amber-800">Ya no se puede verificar la sesión de WhatsApp del dispositivo que seleccionaste. Cancela esta solicitud y revisa el dispositivo antes de preparar otro envío.</p>}
      {a.reply_to && !a.reply_unavailable && <div className="rounded-lg border-l-4 border-emerald-600 bg-emerald-50 p-3">
        <h2 className="font-semibold">En respuesta a {a.reply_to.author || 'un mensaje del chat'}</h2>
        <p dir="auto" className="mt-1 whitespace-pre-wrap [overflow-wrap:anywhere]">{a.reply_to.body || ('Adjunto · ' + a.reply_to.type)}</p>
      </div>}
      {a.body && <div><h2 className="mb-1 font-semibold">Texto del mensaje</h2><pre dir="auto" className="whitespace-break-spaces break-words rounded-lg border bg-slate-50 p-3 font-sans [overflow-wrap:anywhere]">{a.body}</pre></div>}
      <p role="status">Estado del envío · <strong>{expired ? 'Vencido' : stateLabels[a.state] || 'Desconocido'}</strong></p>
      {a.state === 'uncertain' && <p>Verifica la conversación en Clarín antes de preparar otro envío.</p>}
      {permitted && !approveAllowed && !a.reply_unavailable && !a.sender_unavailable && <p role="alert" className="text-amber-800">No se ha podido verificar la cuenta, el chat o el texto. Puedes cancelar la solicitud.</p>}
      {permitted && <>{approveAllowed && <p>Al aprobar, Clarín enviará este texto al chat indicado.</p>}<div className="flex flex-wrap gap-2">
        <button className={control + ' border-emerald-700 bg-emerald-700 text-white'} disabled={busy || loading || !approveAllowed} onClick={() => void decide('approve')}>{busy ? 'Procesando…' : 'Aprobar y enviar'}</button>
        <button className={control} disabled={busy || loading} onClick={() => void decide('cancel')}>Cancelar envío</button>
      </div></>}
    </section>}
    {!loading && <button className={control} disabled={busy} onClick={() => { setError(''); setLoading(true); refresh(n => n + 1) }}>Actualizar estado</button>}
  </section>
}
export default function ApprovalPage() {
  const { id } = useParams<{id: string}>()
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (!approvalID.test(id)) return <p role="alert">Solicitud no disponible.</p>
  if (scope === 'server' || isAuthIdentityChanging(scope)) return null
  return <Review key={scope + ':' + id} scope={scope} id={id} />
}
