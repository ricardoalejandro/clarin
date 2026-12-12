'use client'

import { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import {
  ArrowLeft, Check, ChevronRight, ClipboardCheck, Code2, GitBranch, Loader2,
  MessageCircle, Pencil, Play, Plus, RefreshCw, Save, Trash2, Workflow,
} from 'lucide-react'
import { getAuthScope, isAuthIdentityChanging, subscribeAuthScope } from '@/lib/authScope'
import EditorConfirmDialog from '@/components/documents/EditorConfirmDialog'
import { useContainerWidth } from '@/components/responsive/useContainerWidth'
import type { BotFlow, BotGraph, BotGraphNode, BotSimulationResult, BotSimulationStep } from '@/types/bot'
import { button, primary, secondary, field as control } from './studio'
import { useBotPanelRequest } from './BotAIConnectionRequest'

const template: BotGraph = {
  nodes: [
    { id: 'trigger', type: 'trigger', data: { label: 'Mensaje recibido' } },
    { id: 'reply', type: 'send_message', data: { label: 'Respuesta', message: '¡Hola! Gracias por escribirnos. ¿Cómo podemos ayudarte?' } },
  ],
  edges: [{ id: 'e-trigger-reply', source: 'trigger', target: 'reply' }],
}
const replies = new Set(['message', 'send_message', 'send_whatsapp'])
const triggerNames = new Map([['message_received', 'Al recibir un mensaje'], ['manual', 'Inicio manual']])
const actions = new Map([
  ['trigger', 'Inicio'], ['condition', 'Condición'], ['assign_tag', 'Agregar etiqueta'],
  ['remove_tag', 'Quitar etiqueta'], ['change_stage', 'Cambiar etapa'], ['handoff', 'Pasar a un asesor'],
])
const field = control + ' mt-1.5'
const spinner = <Loader2 className="h-4 w-4 motion-safe:animate-spin" aria-hidden />
const sample = 'Hola, quisiera más información.'
const endpoint = '/api/bots'

type Reply = { success: boolean; bots?: BotFlow[]; bot?: BotFlow; result?: BotSimulationResult }
type Props = { onDirtyChange?: (dirty: boolean) => void }

function draftFor(flow?: BotFlow) {
  return {
    name: flow?.name ?? '', description: flow?.description ?? '',
    trigger_type: flow?.trigger_type || 'message_received',
    graph: JSON.stringify(flow ? flow.graph : template, null, 2),
  }
}

function readGraph(value: string): BotGraph | null {
  try {
    const graph = JSON.parse(value) as BotGraph
    if (!Array.isArray(graph?.nodes) || !Array.isArray(graph.edges)) return null
    const ids = new Set<string>()
    for (const node of graph.nodes) {
      if (typeof node?.id !== 'string' || !node.id.trim() || ids.has(node.id) ||
          typeof node.type !== 'string' || !node.type.trim() ||
          (node.data != null && (typeof node.data !== 'object' || Array.isArray(node.data)))) return null
      ids.add(node.id)
    }
    return graph.edges.every(edge => ids.has(edge?.source) && ids.has(edge?.target)) ? graph : null
  } catch { return null }
}

function replyKey(node: BotGraphNode) {
  return typeof node.data?.message !== 'string' && typeof node.data?.message_template === 'string' ? 'message_template' : 'message'
}

function stepLabel(step: BotSimulationStep) {
  if (replies.has(step.node_type)) return 'Respuesta'
  if (step.node_type === 'condition') return step.output?.matched ? 'Se cumple la condición' : 'No se cumple la condición'
  return actions.get(step.node_type) || step.label || 'Paso personalizado'
}

function StepList({ simulation }: { simulation: BotSimulationResult }) {
  return (
    <div role="status" className="mt-4 space-y-3 text-sm">
      {simulation.steps?.map((step, index) => (
        <div key={step.node_id + index} className="flex min-w-0 items-start gap-2.5">
          <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-slate-100 text-xs font-semibold text-slate-600">{index + 1}</span>
          <div className="min-w-0 flex-1 leading-6 [overflow-wrap:anywhere]">
            <span className="font-medium text-slate-700">{stepLabel(step)}</span>
            {replies.has(step.node_type) && <p className="mt-1 whitespace-pre-wrap rounded-xl rounded-tl-sm bg-emerald-50 px-3 py-2 text-emerald-950">
              {typeof step.output?.message === 'string' && step.output.message || 'Sin texto de respuesta'}
            </p>}
          </div>
        </div>
      ))}
      {simulation.error ? <p role="alert" className="text-rose-700">La prueba se detuvo. Revisa las conexiones del flujo en el editor avanzado.</p> :
        !simulation.steps?.length && <p>Este flujo aún no tiene pasos.</p>}
      <details className="text-xs text-slate-600">
        <summary className="inline-flex min-h-11 cursor-pointer items-center gap-2 font-medium"><Code2 className="h-4 w-4" aria-hidden /> Detalles técnicos</summary>
        <pre className="whitespace-pre-wrap rounded-xl bg-slate-50 p-3 [overflow-wrap:anywhere]">{JSON.stringify(simulation, null, 2)}</pre>
      </details>
    </div>
  )
}

export default function LegacyBotFlows(props: Props) {
  const scope = useSyncExternalStore(subscribeAuthScope, getAuthScope, () => 'server')
  if (isAuthIdentityChanging(scope) || scope === 'server') return null
  return <Flows key={scope} scope={scope} {...props} />
}

function Flows({ scope, onDirtyChange }: Props & { scope: string }) {
  const { ref, width } = useContainerWidth<HTMLDivElement>()
  const split = width >= 780
  const { busy, request } = useBotPanelRequest(scope)
  const [list, setList] = useState<BotFlow[]>()
  const [selection, setSelection] = useState('')
  const [draft, setDraft] = useState<ReturnType<typeof draftFor>>()
  const [notice, setNotice] = useState<{ error?: boolean; text: string }>()
  const [question, setQuestion] = useState(sample)
  const [simulation, setSimulation] = useState<BotSimulationResult>()
  const [confirm, setConfirm] = useState<'discard' | 'delete'>()
  const selected = list?.find(bot => bot.id === selection)
  const current = selected ?? (split && !draft ? list?.[0] : undefined)
  const graph = useMemo(() => draft ? readGraph(draft.graph) : null, [draft])
  const dirty = !!draft && JSON.stringify(draftFor(selected)) !== JSON.stringify(draft)
  useEffect(() => { onDirtyChange?.(dirty) }, [onDirtyChange, dirty])

  const load = useCallback(async () => {
    const result = await request<Reply>('load', endpoint)
    if (!result) return
    const bots = result.data?.bots
    if (!result.success || !result.data?.success || !Array.isArray(bots)) {
      if (result.status === 403) setList(undefined)
      setNotice({ error: true, text: result.status === 403 ? 'Necesitas permiso de Bots para consultar los flujos.' : 'No se pudieron actualizar los flujos. Vuelve a intentarlo.' })
      return
    }
    setList(bots)
    setSelection(previous => bots.some(bot => bot.id === previous) ? previous : '')
    setSimulation(undefined)
    setNotice(undefined)
  }, [request])
  useEffect(() => { void load() }, [load])

  const open = (flow?: BotFlow, edit = false) => {
    setSelection(flow?.id ?? '')
    setDraft(edit ? draftFor(flow) : undefined)
    setSimulation(undefined)
    setQuestion(sample)
    setNotice(undefined)
    setConfirm(undefined)
  }

  const submit = async (action: 'save' | 'delete' | 'publish' | 'simulate') => {
    if (busy || (action !== 'save' && !current)) return
    if (action === 'save' && (!draft?.name.trim() || !graph || !dirty)) return
    setNotice(undefined)
    setSimulation(undefined)
    const base = current ? endpoint + '/' + encodeURIComponent(current.id) : endpoint
    const result = action === 'save' && draft
      ? await request<Reply>(action, base, {
          method: current ? 'PUT' : 'POST',
          body: {
            ...draft, name: draft.name.trim(), graph, channel: current?.channel ?? 'whatsapp',
            trigger_config: current?.trigger_config ?? {}, is_active: current?.is_active ?? false,
          },
        })
      : action === 'delete' ? await request<Reply>(action, base, { method: 'DELETE' })
      : await request<Reply>(action, base + '/' + action, {
          method: 'POST', body: action === 'simulate' ? { message: question.trim() } : {},
        })
    if (!result) return
    setConfirm(undefined)
    if (result.success && result.data?.success) {
      const { bot, result: simulationResult } = result.data
      if (action === 'delete') {
        setList(rows => rows?.filter(bot => bot.id !== current?.id))
        open()
        setNotice({ text: 'Flujo eliminado.' })
        return
      }
      if (action === 'simulate' && simulationResult && simulationResult.flow_id === current?.id) {
        setSimulation(simulationResult)
        return
      }
      if (bot?.id && (!current || current.id === bot.id) && (action === 'save' || action === 'publish')) {
        setList(rows => [bot, ...(rows || []).filter(row => row.id !== bot.id)])
        open(bot)
        setNotice({ text: action === 'save' ? 'Borrador guardado.' : 'Versión ' + bot.published_version + ' publicada para pruebas.' })
        return
      }
    }
    setNotice({ error: true, text: action === 'simulate' ? 'No se pudo probar el flujo. Vuelve a intentarlo.' :
      action === 'save' ? 'No se pudo confirmar el guardado. Conservamos tu borrador.' : 'No se pudo confirmar la operación. Actualiza los flujos.' })
  }

  const textNodes = graph?.nodes.filter(node => replies.has(node.type)) || []
  const panel = (!!current || !!draft) && (
    <section className="min-w-0 rounded-2xl border border-slate-200 bg-white p-4 shadow-sm sm:p-5">
      {draft ? (
        <fieldset disabled={!!busy} className="min-w-0 space-y-4 text-sm font-medium text-slate-800">
          <h3 className="text-base font-semibold text-slate-900">{selected ? 'Editar flujo' : 'Nuevo flujo'}</h3>
          <div className="flex flex-wrap gap-3">
            <label className="min-w-0 flex-[2_1_185px]">Nombre
              <input className={field} maxLength={255} value={draft.name} placeholder="Ej. Saludo de bienvenida"
                onChange={e => setDraft({ ...draft, name: e.target.value })} />
            </label>
            <label className="min-w-0 flex-[1_1_180px]">Inicio
              <select className={field} value={draft.trigger_type} onChange={e => setDraft({ ...draft, trigger_type: e.target.value })}>
                {!triggerNames.has(draft.trigger_type) && <option value={draft.trigger_type}>Personalizado</option>}
                {Array.from(triggerNames, ([id, label]) => <option value={id} key={id}>{label}</option>)}
              </select>
            </label>
          </div>
          <label className="block">Descripción opcional
            <input className={field} value={draft.description} onChange={e => setDraft({ ...draft, description: e.target.value })} />
          </label>
          {graph && textNodes.map((node, index) => {
            const key = replyKey(node)
            const text = node.data?.[key]
            return (
              <label key={node.id} className="block [overflow-wrap:anywhere]">
                {textNodes.length > 1 ? 'Respuesta ' + (index + 1) : 'Respuesta del bot'}
                {typeof node.data?.label === 'string' && node.data.label !== 'Respuesta' && <span className="text-slate-600"> · {node.data.label}</span>}
                <textarea className={field} rows={3} value={typeof text === 'string' ? text : ''}
                  onChange={e => {
                    const nodes = graph.nodes.map(item => item.id === node.id ? { ...item, data: { ...item.data, [key]: e.target.value } } : item)
                    setDraft({ ...draft, graph: JSON.stringify({ ...graph, nodes }, null, 2) })
                  }} />
              </label>
            )
          })}
          {graph && !textNodes.length && <p className="font-normal text-slate-600">Este flujo no tiene respuestas de texto. Puedes ajustar su estructura en el editor avanzado.</p>}
          <details className="border-y border-slate-100">
            <summary className="flex min-h-11 cursor-pointer items-center gap-2 text-slate-600">
              <Code2 className="h-4 w-4" aria-hidden /> Editor avanzado
              <ChevronRight aria-hidden className="ml-auto h-4 w-4 [details[open]_&]:rotate-90" />
            </summary>
            <label className="mb-3 block">Estructura JSON
              <textarea spellCheck={false} rows={12} className={field + ' font-mono text-xs'} value={draft.graph} aria-invalid={!graph}
                onChange={e => setDraft({ ...draft, graph: e.target.value })} />
            </label>
          </details>
          {!graph && <p role="alert" className="text-rose-700">Revisa el JSON del editor avanzado. Cada paso debe tener un identificador único y las conexiones deben apuntar a pasos existentes.</p>}
          <div className="flex flex-wrap justify-end gap-2">
            <button type="button" className={secondary} onClick={() => dirty ? setConfirm('discard') : open(selected)}>Cancelar</button>
            <button type="button" className={primary} disabled={!dirty || !draft.name.trim() || !graph} onClick={() => void submit('save')}>
              {busy ? spinner : <Save className="h-4 w-4" aria-hidden />} Guardar borrador
            </button>
          </div>
        </fieldset>
      ) : current && <>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 flex-[1_1_160px]">
            <h3 className="text-base font-semibold text-slate-900 [overflow-wrap:anywhere]">{current.name}</h3>
            <p className="mt-1 text-xs text-slate-600">{triggerNames.get(current.trigger_type) || 'Inicio personalizado'}</p>
          </div>
          <button type="button" className={secondary} disabled={!!busy} onClick={() => open(current, true)}>
            <Pencil className="h-4 w-4" aria-hidden /> Editar
          </button>
        </div>
        {current.description && <p className="mt-3 whitespace-pre-wrap text-sm text-slate-600 [overflow-wrap:anywhere]">{current.description}</p>}
        <div className="my-4 flex flex-wrap items-center justify-between gap-2 border-y border-slate-100 py-3">
          <div className="space-y-1 text-sm font-medium text-slate-800">
            <p className="flex items-center gap-1.5"><GitBranch aria-hidden className="h-4 w-4 text-slate-500" /> Versión {current.draft_version}</p>
            <p className="text-xs font-normal text-slate-600">{current.is_published ? 'Publicada para pruebas · v' + current.published_version : 'Borrador sin publicar'}</p>
          </div>
          {current.draft_version !== current.published_version && (
            <button type="button" className={secondary} disabled={!!busy} onClick={() => void submit('publish')}>
              {busy === 'publish' ? spinner : <ClipboardCheck className="h-4 w-4" aria-hidden />} Publicar versión
            </button>
          )}
        </div>
        <h4 className="flex items-center gap-2 text-sm font-semibold text-slate-900">
          <MessageCircle aria-hidden className="h-4 w-4 text-emerald-700" /> Probar el borrador
        </h4>
        <p className="mt-1 text-xs leading-5 text-slate-600">Usa datos ficticios. Clarín guarda el mensaje de prueba en el historial de ejecución.</p>
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <input className={field + ' !mt-0 flex-[1_1_190px]'} aria-label="Mensaje de prueba" disabled={!!busy} value={question}
            onChange={e => { setQuestion(e.target.value); setSimulation(undefined) }}
            onKeyDown={e => { if (!e.nativeEvent.isComposing && e.key === 'Enter' && question.trim()) void submit('simulate') }} />
          <button type="button" className={primary} disabled={!!busy || !question.trim()} onClick={() => void submit('simulate')}>
            {busy === 'simulate' ? spinner : <Play className="h-4 w-4" aria-hidden />} Probar
          </button>
        </div>
        {simulation && <StepList simulation={simulation} />}
        <div className="mt-5 flex justify-end border-t border-slate-100 pt-2">
          <button type="button" className={button + ' text-rose-700 hover:bg-rose-50'} disabled={!!busy} onClick={() => setConfirm('delete')}>
            <Trash2 className="h-4 w-4" aria-hidden /> Eliminar flujo
          </button>
        </div>
      </>}
    </section>
  )

  return (
    <div ref={ref} className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 flex-[1_1_220px]">
          <h2 className="flex items-center gap-2 text-base font-semibold text-slate-900"><Workflow className="h-5 w-5 text-emerald-700" aria-hidden /> Flujos clásicos</h2>
          <p className="mt-1 text-sm text-slate-600">Solo para pruebas. Publicar una versión aquí no envía mensajes ni cambia contactos.</p>
        </div>
        {!draft && list && <div className="flex flex-wrap gap-2">
          {!split && current ? <button type="button" className={secondary} disabled={!!busy} onClick={() => open()}>
            <ArrowLeft aria-hidden className="h-4 w-4" /> Ver flujos
          </button> : <>
            <button type="button" className={secondary + ' min-w-11'} disabled={!!busy} onClick={load} aria-label="Actualizar flujos">
              {busy === 'load' ? spinner : <RefreshCw className="h-4 w-4" aria-hidden />}
            </button>
            <button type="button" className={primary} disabled={!!busy} onClick={() => open(undefined, true)}>
              <Plus className="h-4 w-4" aria-hidden /> Nuevo flujo
            </button>
          </>}
        </div>}
      </div>
      {notice && (
        <div role={notice.error ? 'alert' : 'status'} className={'flex flex-wrap items-center gap-2 rounded-xl p-3 text-sm ' +
          (notice.error ? 'bg-rose-50 text-rose-800' : 'bg-emerald-50 text-emerald-800')}>
          {!notice.error && <Check className="h-4 w-4" aria-hidden />} {notice.text}
          {notice.error && !list && <button type="button" className={secondary} disabled={!!busy} onClick={load}>Reintentar</button>}
        </div>
      )}
      {!list && !notice && <p className="flex items-center gap-2 text-sm text-slate-600" role="status">{spinner} Consultando flujos…</p>}
      {list && <div className={split && list.length ? 'grid grid-cols-[minmax(220px,30%)_minmax(0,1fr)] items-start gap-4' : ''}>
        {list.length > 0 && (split || !panel) && <div className="min-w-0 divide-y divide-slate-100 rounded-2xl border border-slate-200 bg-white">
          {list.map(flow => (
            <button type="button" key={flow.id} disabled={!!busy || !!draft} aria-pressed={current?.id === flow.id}
              className={'flex min-h-11 w-full items-center justify-between gap-2 px-4 py-3 text-left first:rounded-t-2xl last:rounded-b-2xl disabled:cursor-not-allowed ' +
                (current?.id === flow.id ? 'bg-emerald-50 text-emerald-900' : 'text-slate-700 hover:bg-slate-50')}
              onClick={() => open(flow)}>
              <span className="min-w-0 space-y-1">
                <span className="block text-sm font-semibold [overflow-wrap:anywhere]">{flow.name}</span>
                <span className="block text-xs text-slate-600">v{flow.draft_version} · {flow.draft_version === flow.published_version ? 'Publicada' : 'Borrador'}</span>
              </span>
              <ChevronRight className="h-4 w-4 shrink-0" aria-hidden />
            </button>
          ))}
        </div>}
        {panel}
        {!list.length && !draft && <div className="flex flex-col items-center gap-2 py-8 text-center">
          <span className="rounded-2xl bg-slate-100 p-3 text-slate-600"><Workflow aria-hidden className="h-6 w-6" /></span>
          <p className="font-semibold text-slate-900">Sin flujos clásicos</p>
          <p className="max-w-sm text-sm text-slate-600">Crea un flujo para ensayar respuestas predefinidas.</p>
        </div>}
      </div>}
      {confirm && <EditorConfirmDialog title={confirm === 'delete' ? '¿Eliminar el flujo?' : '¿Descartar el borrador?'}
        onCancel={() => { if (!busy) setConfirm(undefined) }}
        actions={<>
          <button type="button" className={secondary} disabled={!!busy} onClick={() => setConfirm(undefined)}>Volver</button>
          <button type="button" className={button + ' bg-rose-700 text-white hover:bg-rose-800'} disabled={!!busy}
            onClick={() => confirm === 'delete' ? void submit('delete') : open(selected)}>
            {busy && spinner} {confirm === 'delete' ? 'Eliminar definitivamente' : 'Descartar cambios'}
          </button>
        </>}>
        {confirm === 'delete' ? <p className="[overflow-wrap:anywhere]">Se eliminarán «{current?.name}», sus versiones y su historial de pruebas. Esta acción es permanente.</p> :
          <p>Se perderán los cambios que aún no hayas guardado.</p>}
      </EditorConfirmDialog>}
    </div>
  )
}
